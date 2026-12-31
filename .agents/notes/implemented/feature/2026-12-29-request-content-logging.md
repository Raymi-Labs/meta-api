# Agent Note: Request and Model Response Content Logging for User Tagging

Status: implemented

## Problem

Operators need to inspect and batch-analyze real conversation prompts and model outputs to build user profiles and assign user tags later (e.g. coding, translation, creative writing, customer support, tool usage). Previously, the gateway only stored billing/failure metadata in `logs` and encrypted safety snippets on upstream policy refusals in `content_safety_evidences`; neither captured normal conversation inputs or model responses.

Writing full payloads directly into `logs` or synchronously into the primary business database would bloat the high-traffic `logs` table, degrade dashboards/exports/Pulse queries, fill the business server's disk, and couple live relay availability to a secondary log storage server.

## Existing capabilities and impact

- **Usage logs (`logs` table / `LOG_DB`)**: [model/log.go](../../../../model/log.go), [controller/log.go](../../../../controller/log.go), [controller/log_export.go](../../../../controller/log_export.go), [model/log_user_view.go](../../../../model/log_user_view.go), [service/log_retention_task.go](../../../../service/log_retention_task.go), and [UsageLogsTable.jsx](../../../../web/src/components/table/usage-logs/UsageLogsTable.jsx). Reuses `readUsageLogFilters`, `csvExportRange`, `AcquireLogExportLock`, and admin usage-log query semantics; regular user views (`/api/log/self*`, `/api/log/token`, `/api/usage/public_token/logs`) are untouched and never expose content logs.
- **Log operation settings**: [OperationSetting.jsx](../../../../web/src/components/settings/OperationSetting.jsx) and [SettingsContentLog.jsx](../../../../web/src/pages/Setting/Operation/SettingsContentLog.jsx), backed by Root-only `/api/option/` ([controller/option.go](../../../../controller/option.go), [model/option.go](../../../../model/option.go)) and [atomic option publication](../../../../model/content_log_option.go).
- **Content safety evidence**: [service/content_safety_evidence.go](../../../../service/content_safety_evidence.go) remains strictly scoped to encrypted violation snippets; not reused as a general tagging corpus.
- **Relay request/response pipeline**: [controller/relay.go](../../../../controller/relay.go) reuses `common.GetBodyStorage(c)` for request bodies and wraps `c.Writer` alongside [group_health_writer.go](../../../../controller/group_health_writer.go) with original delta capture before OpenAI thinking conversion.
- **Admin RBAC**: [constant/admin_permission.go](../../../../constant/admin_permission.go), [model/admin_role.go](../../../../model/admin_role.go), and [adminPermissions.js](../../../../web/src/helpers/adminPermissions.js). Respects and extends [后台多角色与细粒度权限](2026-12-26-admin-rbac-roles.md) and [公开政策与隐私选择](2026-10-25-public-policies.md).

## Decision

1. **Isolated storage with optional secondary-server offloading (`CONTENT_LOG_SQL_DSN`)**:
   - Extracted content records live in a dedicated `request_content_logs` table ([model/request_content_log.go](../../../../model/request_content_log.go)), keyed by unique `request_id` with composite indexes on `(user_id, created_at)`, `(group_name, created_at)`, `(model_name, created_at)`, and `created_at`. Payload JSON columns use `mediumtext` on MySQL and `text` on PostgreSQL and SQLite, with `Silent` GORM sessions so user prompts/responses never leak into SQL logs.
   - `model.InitContentLogDB()` (called in [main.go](../../../../main.go) after `InitLogDB`) checks optional `CONTENT_LOG_SQL_DSN`:
     - When set (e.g. pointing to a legacy/secondary server over WireGuard), it opens an isolated small connection pool (`CONTENT_LOG_SQL_MAX_OPEN_CONNS`, default 16) and migrates `request_content_logs` **only** on `CONTENT_LOG_DB`, never creating the table on the primary business `DB`. Startup and runtime failures fail soft (reporting sanitized status errors with credentials scrubbed and retrying lazily every 30s) so main relay traffic and boot never fail.
     - When unset, `CONTENT_LOG_DB` falls back to `LOG_DB` (which itself respects `LOG_SQL_DSN` or falls back to `DB`).

2. **Cross-protocol readable extraction & bounded streaming assembly**:
   - [service/content_log_extract.go](../../../../service/content_log_extract.go) extracts unified readable JSON (`ExtractedRequestContent` and `ExtractedResponseContent`) plus compact previews across OpenAI Chat (`/v1/chat/completions`, `/pg/chat/completions`), OpenAI Completions (`/v1/completions`), Claude Messages (`/v1/messages`), OpenAI Responses (`/v1/responses`, `/v1/responses/compact`), and Gemini GenerateContent (excluding `:embedContent` / `:batchEmbedContents`).
   - All `base64` / `data:*;base64,...` media payloads are stripped to placeholders (`[image omitted]`, `[audio omitted]`, etc.) with counts preserved in `media_summary`.
   - With a positive character limit, long request histories obey `max_request_chars` by capping the system prompt (up to `min(max/4, 4096)` runes) and prioritizing the opening user turn plus newest messages so downstream tagging always sees active intent.
   - [service/content_log_capture.go](../../../../service/content_log_capture.go) wraps `c.Writer` in `ContentCaptureWriter` **only** when the request passes pre-filtering (enabled, supported protocol, user/group/model filter, sampling rate, and daily cap peek). For SSE streams it parses frames incrementally into a bounded `contentStreamAccumulator` (ignoring keepalive pings, assembling text/reasoning/tool calls); for non-stream responses it caps raw buffering and handles gzip. `BeginAttempt()` resets capture state across channel failovers, `FlushError()` and `Unwrap()` preserve streaming write deadlines, and nil `relayInfo.ChannelMeta` on pre-channel errors is handled safely.

3. **Volume controls, async persistence, and TTL retention**:
   - [setting/operation_setting/content_log_setting.go](../../../../setting/operation_setting/content_log_setting.go) defines the complete content log policy with `enabled: false` by default, plus `sample_rate` (1–100, default 100), `max_records_per_user_per_day` (default 50, 0 = unlimited; tracked per UTC day via Redis or process memory when Redis is disabled, with no debit on a full queue), `max_request_chars` / `max_response_chars` (default 32768, 1024–262144 or [0 to disable character trimming on either side](2026-12-30-content-log-unlimited.md)), `retention_days` (default 14, 0–365), `record_only_success` (default true), `include_system_prompt` (default true), `include_reasoning` (default true), and include/exclude user, group, and model filters. Auto-group requests defer group matching until final group resolution.
   - Persistence runs through a bounded non-blocking async channel (1024 entries, 128 MiB of queued JSON, `2` workers, `5s` per-write timeout, drained via `FlushContentLogWriter` on shutdown) with atomic queue/written/dropped/failed counters.
   - Master-node hourly task `service.StartContentLogRetentionTask()` deletes rows older than `retention_days` using cross-DB `SELECT id ... LIMIT` + `DELETE WHERE id IN` batches.

4. **Strict RBAC boundary and admin UI**:
   - Adds high-risk permission `log.content_read` (`PermLogContentRead`, depends on `log.read`) in [constant/admin_permission.go](../../../../constant/admin_permission.go) and [adminPermissions.js](../../../../web/src/helpers/adminPermissions.js). Explicitly excluded from `LegacyAdminDefaultPermissionCodes()` and pre-RBAC fallback non-root permissions so **only Root holds it by default** unless Root explicitly grants it to a role.
   - Endpoints in [router/api-router.go](../../../../router/api-router.go) and [controller/log_content.go](../../../../controller/log_content.go):
     - `GET /api/log/content/status` (`RootAuth`): storage mode, dialect, connectivity, row counts/timestamps, and async writer counters.
     - `DELETE /api/log/content/` (`RootAuth`): manual cleanup before `target_timestamp` with admin audit log.
     - `GET /api/log/content/:request_id` (`PermLogContentRead`): structured conversation detail.
     - `GET /api/log/content/export` (`PermLogContentRead`): filtered NDJSON (`application/x-ndjson`) export (31-day window, default 5000 / max 50000 rows, 128 MB cap, temp-file atomic delivery).
   - Admin `GET /api/log/` ([controller/log.go](../../../../controller/log.go)) attaches transient `has_content: true` via a 1-second-bounded indexed `request_id IN` lookup only when the caller holds `log.content_read` (degrading silently if `CONTENT_LOG_DB` is offline).
   - UI adds [SettingsContentLog.jsx](../../../../web/src/pages/Setting/Operation/SettingsContentLog.jsx) under Operation Settings, translated across all 17 site languages. The [frontend export decision](../simplification/2026-12-31-remove-content-log-export-ui.md) superseded the original JSONL download and full JSON copy actions, and the [frontend view removal decision](../simplification/2026-12-31-remove-content-log-view-ui.md) subsequently removed the usage-log viewing triggers and `RequestContentLogModal.jsx` for all roles.

## Alternatives considered

- **Store content inside `logs.other` JSON column** — Strongest argument: zero new tables or lookups, immediately present on existing log rows. Rejected because `logs` is scanned heavily by pagination, dashboards, Pulse, and billing summaries; adding 32–64 KB per row would degrade buffer-pool performance and consume primary server disk.
- **Move entire `LOG_SQL_DSN` (`logs` table) to the secondary server** — Strongest argument: already supported via `LOG_SQL_DSN` without new DB code. Rejected because `logs` is synchronously written on every request and read by `pulse_reader`, dashboards, and primary PITR backups; separating `CONTENT_LOG_SQL_DSN` (with fallback to `LOG_DB`) isolates secondary-server disk and failure completely from live billing/observability.
- **AES-GCM encrypt payloads at rest (like `content_safety_evidences`)** — Strongest argument: limits exposure if DB credentials leak. Rejected because downstream user tagging requires convenient SQL/JSONL batch analysis directly on the dedicated log server; plaintext JSON on an isolated DB with strict `log.content_read` RBAC and short TTL fits the tagging workflow better.
- **Write local daily JSONL files on disk** — Strongest argument: minimal DB load and direct batch-script consumption. Rejected because local files still consume business-server disk without extra shipping infrastructure and prevent fast single-request lookup in Usage Logs.
- **Save raw wire JSON / raw SSE frames** — Strongest argument: full wire fidelity for protocol debugging. Rejected because multi-turn coding payloads and base64 images inflate storage dramatically and raw SSE frames add noise for tagging; unified extracted text is compact and protocol-agnostic.

## Consequences

[Messages 输入计数](./2026-12-31-claude-count-tokens-and-relay-headers.md)仅查询输入规模，排除在对话内容采集范围外。

The [capture and export safeguards](../bug-fix/2026-12-30-content-log-isolation.md) supersede the initial plan to switch to memory counters during a Redis outage. A fresh counter cannot enforce a quota already consumed by another worker or node. Export requires an associated usage record and deduplicates retries.

- **Benefits**:
  - Operators can collect clean, cross-protocol conversation corpora bounded per user per day and export to JSONL through the authorized API or query `request_content_logs` on a secondary server for user tagging without consuming primary server disk.
  - Zero overhead when disabled (`enabled: false`), non-blocking async writes when enabled, and fail-soft degradation if a dedicated secondary DB goes offline.
  - Strict separation from user-facing log endpoints and default-deny RBAC (`log.content_read` Root-only by default).
- **Costs and limits**:
  - Per-user daily caps fall back to per-instance memory counters if Redis is disabled; multi-node deployments need Redis for exact cross-node daily caps.
  - Asynchronous queue drops records under extreme sustained DB outages (visible in `dropped_total` on status endpoint) by design so live API latency stays unaffected.
  - Non-conversation endpoints (images, audio, embeddings, rerank, realtime websockets) are intentionally excluded in this iteration.
  - Revisit if full raw-wire replay or in-app user tagging CRUD tables are needed later.

## Verification

- `go build ./...` passes cleanly.
- `go test -race ./setting/operation_setting ./model ./service ./controller ./router` (targeted suites):
  - `setting/operation_setting/content_log_setting_test.go`: defaults, option bounds validation, user/group/model matching.
  - `model/request_content_log_test.go`: dedicated `CONTENT_LOG_SQL_DSN` isolation from primary `DB`, unreachable fail-soft + password redaction, idempotent insert, keyset walk, batched delete, and MySQL (`mediumtext` + `ON DUPLICATE KEY UPDATE`) / PostgreSQL (`text` + `ON CONFLICT`) dialect checks.
  - `service/content_log_test.go`: request extraction & base64 stripping across OpenAI Chat, Claude Messages, OpenAI Responses, Gemini; multi-turn truncation budget preserving opening + latest turns; SSE incremental accumulation across all 4 protocols + gzip non-stream; per-user daily cap, retry `BeginAttempt()` reset, `RecordOnlySuccess`, and async flush.
  - `router/log_content_test.go`: RBAC isolation across regular user, `legacy_admin`, custom `log.content_read` role, and Root; `has_content` gating; NDJSON export; manual cleanup; end-to-end `controller.Relay` capture (non-stream, SSE stream, pre-channel nil-`ChannelMeta` failure, and disabled bypass).
- `cd web && bun run check:language-resources && bun run build`: 36/36 language coverage tests pass across all 17 site locales and production Vite bundle builds cleanly.
- `make verify-notes`: passes directory, format, and archive integrity checks.
