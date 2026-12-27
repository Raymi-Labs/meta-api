# Agent Note: 蓝绿部署模式下的受保护迁移入口

Status: implemented

## Problem

生产主机按 [单机蓝绿平滑更新](../../implemented/process/2026-12-09-single-host-blue-green-release.md) 启用 `NEWAPI_DEPLOY_MODE=blue-green` 后，[scripts/newapi-release](../../../../scripts/newapi-release) 的 `migration-stop` 与 `migration-create` 仍显式拒绝蓝绿模式。向 RISE-4 做同版本整机迁移时，若无法经受保护发布入口完成源端双槽单写停机与目标端蓝绿建槽，只能退回临时伪装单槽或手工操作 Docker，绕过共用发布锁、待命槽互斥检查、自动重启禁用与 schema 指纹核验。

## Decision

在保持单容器模式（`NEWAPI_DEPLOY_MODE=single`）既有契约和回归测试不变的前提下，为 [scripts/newapi-release](../../../../scripts/newapi-release) 的 `migration-stop` 与 `migration-create` 实现原生 `blue-green` 模式支持，并在 [scripts/server-release/exercise-migration.py](../../../../scripts/server-release/exercise-migration.py) 增加 `--deploy-mode blue-green` 隔离演练能力：

1. **权威活跃槽与共用发布锁**：
   - 两个迁移子命令继续在 `acquire_lock` 持锁后通过 `select_active_slot` 从受检的 `NGINX_UPSTREAM_SNIPPET` 确定权威活跃槽与待命槽，不以 `state.env` 覆盖现场路由。
   - `migration-stop` 检测到 `state.env` 存在时必须确认 `bg_state_aligned`，拒绝在槽位漂移状态下停机；Compose 文件存在时同步核验 `bg_verify_compose_identity` 绑定活跃槽与待命槽容器。
2. **`migration-stop` 的双槽单写与排空门禁**：
   - 保留 `--ingress-frozen`、完整 64 位容器 ID 与 `sha256:` 镜像 ID、无 `BACKUP LOCK` 及间隔 1 秒的两次入站连接归零检查。
   - 检查待命槽快照（`bg_container_snapshot`）：待命槽处于 `running`、`restarting` 或无法确认时直接拒绝，不静默清理异常双活；待命槽处于 `exited`/`created` 且重启策略非 `no` 时，先在私有收据（`0600`）中同时记录活跃槽与待命槽的原重启策略，禁用待命槽自动重启并复核其仍为非运行态，再禁用活跃槽自动重启。
   - 蓝绿模式下通过 `bg_timeout_flag stop` 兼容 Docker 27/28+ 超时参数并使用 `DRAIN_TIMEOUT` 优雅停止活跃槽；停止后核验活跃槽为 `exited 0 false no 0`、停止日志不含 `HTTP shutdown exceeded grace period:`，且待命槽仍保持 `missing` 或 `exited/created` 并维持 `restart=no`。任何失败或中断均不自动重启任何槽位。
3. **`migration-create` 的蓝绿建槽与单槽激活约束**：
   - 保留无 `state.env`、本地不可变 `@sha256:` 镜像、目标 MySQL 在线且无 `BACKUP LOCK`、单业务 InnoDB 库与 `schema_fingerprint` 一致校验。
   - 蓝绿模式下要求活跃槽与待命槽容器均不存在（`missing`），并通过 `docker compose config --format json` 管道校验双槽服务名、容器名及不可变镜像摘要均与目标一致（不打印可能含秘密的 Compose 内容）。
   - 仅以 `--no-start --no-deps --no-build --pull never --no-recreate` 创建当前活跃槽，复核活跃槽为 `created`、待命槽仍为 `missing`、MySQL 容器身份与启动时间未变，且保持 `state.env` 未初始化；切流解除只读后沿用 `newapi-restart` 与 `newapi-release init`。
4. **测试配置隔离**：
   - [scripts/server-release/test_migration.py](../../../../scripts/server-release/test_migration.py) 与 [scripts/server-release/exercise-migration.py](../../../../scripts/server-release/exercise-migration.py) 显式在临时目录生成私有 `release.conf` 并传入 `NEWAPI_RELEASE_CONFIG`，避免在已部署 `/etc/meta-api/release.conf` 的真实主机上运行演练或测试时误继承宿主机配置。

## Existing notes audit

- [单机蓝绿平滑更新](../../implemented/process/2026-12-09-single-host-blue-green-release.md)：部分重叠（已互链）；原决定首次落地蓝绿模式时拒绝迁移子命令，本决定在不改变常规蓝绿 `update`/`rollback` 状态机的前提下补齐受保护迁移入口。
- [OVH 同版本全机迁移](../../implemented/process/2026-10-26-ovh-production-cutover.md)：部分重叠（已互链）；延续单写、私有重启策略收据、schema 指纹与不自动重启原则，扩展至双槽架构。
- [RISE-4 主机防护与同版本迁移准备](../../implemented/process/2026-12-24-rise4-preparation.md)：部分重叠（已互链）；落实其后果段要求的蓝绿迁移入口适配与双槽隔离演练前置条件。

## Alternatives considered

- **切流前把配置临时改为 `NEWAPI_DEPLOY_MODE=single` 伪装单槽**：实现成本最低，但会跳过待命槽运行态与重启策略核验，偏离生产双槽 Compose/Nginx 拓扑，违反 [RISE-4 迁移说明](../../../../docs/installation/rise4-migration.md) 的禁止伪装约束。
- **直接用 `newapi-release stop --yes` 代替 `migration-stop`**：可停掉双槽，但缺少 `--ingress-frozen`、精确容器/镜像 ID 绑定、两次入站连接归零检查、无快照 `BACKUP LOCK` 检查及原重启策略私有收据，不足以作为停写对账前门禁。
- **目标端 `migration-create` 同时创建蓝绿两个容器**：虽可提前生成待命容器，但增加了未初始化阶段的静态容器面且与稳态仅活跃槽受 `newapi-restart` 启动的最小化原则冲突，因此仅创建活跃槽、由后续首次常规蓝绿发布按需创建待命槽。

## Verification

- **本机回归（macOS，恢复默认 `SIGHUP` 信号处理器）**：
  - `bash -n scripts/newapi-release` 通过。
  - `scripts/server-release` 全部 120 项单测通过（跳过 1 项 Linux `renameat2` 测试），含 `BlueGreenMigrationTests` 新增的蓝绿 `migration-stop`/`migration-create` 正常路径、双活拒绝、待命槽自启禁用、槽位漂移、HTTP 停机超时、Compose 漂移与干跑零变更回归。
  - `scripts/server-migration` 70 项单测通过（跳过 9 项 Linux/Docker 可选测试）；`make verify-notes` 通过。
- **真实 Linux 宿主机（RISE-4，Ubuntu 26.04.1）全量测试与 138 表隔离双槽演练**：
  - `scripts/server-release` 120/120 项全部通过（0 跳过），`scripts/server-migration` `test_pulse_*.py` 13/13 项全部通过（含真实 `socat` 与 `systemd-analyze`）。
  - 在 RISE-4 隔离网络运行 `exercise-migration.py --execute --deploy-mode blue-green`，使用生产同版不可变镜像 `ghcr.io/raymi-labs/meta-api@sha256:d2088d2e253dbc5f6d2770bd8132e44ae048ac587ab3d988725165d6de47d297`（`main-9ee5529`）、MySQL `8.0.46` 与 138 表纯结构副本，全部 11 项检查通过（含 `standby-absent-after-create`、`standby-restart-disabled`、`active-connection-rejected`、`clean-stop`、`mysql-identity-unchanged`、`release-state-unset`），演练后无残留临时容器或网络，目标 `/opt/newapi/docker-compose.yml` 仍通过 `check-preparation.py`。
  - 演练使用纯结构副本和隔离容器，证明受保护迁移入口与双槽生命周期，不替代生产切流窗口的真实数据停写对账与入口切换验收。

## Consequences

- **收益**：蓝绿生产源站与目标机均可通过受保护 `newapi-release migration-stop` / `migration-create` 完成同版本停写与初始建槽，保留共用发布锁、双槽单写约束、自动重启禁用收据和 schema 指纹门禁；单容器模式保持完全兼容。
- **边界与代价**：`migration-stop` 遇到运行中或重启中的待命槽会主动拒绝并要求先排查双活根因；目标端仅创建活跃槽，首次切流后的常规蓝绿更新仍依赖 `NGINX_UPSTREAM_SNIPPET` 指向的活跃端口。相关操作清单见 [RISE-4 迁移说明](../../../../docs/installation/rise4-migration.md)。

复制期间生产版本变化时，按[表结构重新验收](2026-12-28-rise4-schema-transition.md)重放固定镜像序列，原始备份和导入回执继续保留。
