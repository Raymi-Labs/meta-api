# Agent Note: 单机蓝绿平滑更新与可配置优雅排空

Status: implemented

## Problem

生产单机上的正式更新入口 [scripts/newapi-release](../../../../scripts/newapi-release) 此前通过 `docker compose up -d --no-deps --force-recreate` 原地重建唯一的 `new-api-master` 容器（宿主机独占 `127.0.0.1:3000`）。虽然在线备份与临时 MySQL schema 预检期间旧服务保持在线，但在切换容器阶段仍须先停旧容器释放端口再启动新容器，造成数秒至十余秒的 502 空窗期；同时 [main.go](../../../../main.go) 将 `httpServer.Shutdown` 宽限硬编码为 30 秒，Docker 未显式配置长排空时更早强杀，导致在途长流式 SSE 响应中断，且 `BATCH_UPDATE_ENABLED` 与数据看板缓存在停机时缺乏同步刷盘屏障（[model/log.go](../../../../model/log.go) 还通过异步协程调用 `LogQuotaData`）。此外，线上存在两处直连 `127.0.0.1:3000` 的入口（文档站公开 API 片段与 Meta Pulse WireGuard 私网 `systemd-socket-proxyd`），且全仓 20+ 项仅靠 `common.IsMasterNode` 门控的后台任务（含 Codex OAuth 单次 `refresh_token` 轮换与 H3 视频恢复）缺少跨进程互斥，双容器共存期间直接双跑会引发上游令牌失效或重复扣费。

## Decision

[应用连接预算](../bug-fix/2026-12-23-relay-mysql-pressure.md)按双槽共存计算 MySQL 默认池上限，首次切换时旧进程的配置仍然有效。

在保留既有单容器模式（默认 `NEWAPI_DEPLOY_MODE=single`）与全部现有回归测试 100% 兼容的前提下，分三层落地显式开启的单机蓝绿平滑更新能力：

1. **Go 应用侧优雅停机、刷盘与主节点租约防双跑**：
   - [main.go](../../../../main.go) 新增 `resolveShutdownTimeout` 解析 `SHUTDOWN_TIMEOUT`（单位秒，缺省 `30s`；非数字或非正数告警并回退 `30s`；大于 `3600` 或纯数字正溢出告警并钳制为 `3600s`），并由 `shutdownApplication` 按严格顺序收尾：`httpServer.Shutdown(grace)` → 取消并释放主节点租约（独立 3s 超时）→ `model.FlushBatchUpdater()` → `model.FlushQuotaDataCache()`（未开启导出时调用 `model.StopQuotaDataUpdater()`）→ `grouphealth.Flush` / `routeinsight.Flush`（5s 超时）→ `model.CloseDB()`。
   - [model/utils.go](../../../../model/utils.go) 与 [model/usedata.go](../../../../model/usedata.go) 分别增加执行互斥锁（`batchUpdateExecMu` / `quotaDataSaveExecMu`）与停机停止屏障（`batchUpdaterStopped` / `quotaDataUpdaterStopped`），导出 `FlushBatchUpdater()`、`FlushQuotaDataCache()` 与 `StopQuotaDataUpdater()`；全局锁序固定为 `quotaDataSaveExecMu` → `CacheQuotaDataLock`。[model/log.go](../../../../model/log.go) 在 `RecordConsumeLog` 中同步调用 `LogQuotaData`，确保增量在 HTTP 请求排空结束前进入内存缓冲。[common/custom-event.go](../../../../common/custom-event.go) 移除值接收者 `CustomEvent` 上无效且触发 `go vet` `copylocks` 的冗余 `sync.Mutex`。
   - 新增 [common/master_lease.go](../../../../common/master_lease.go) 与 Unix 围栏 [common/master_lease_fence_unix.go](../../../../common/master_lease_fence_unix.go)（`//go:build linux || darwin`，Windows 构建走 no-op stub）：基于既有 `go-redis/v8` 实现 `SET NX PX 45s` + 10s Lua CAS `PEXPIRE` 续租 + 2s 待命轮询 + owner-checked Lua `DEL` 释放的进程级主节点租约；无 Redis 或单机模式立即同步 `sync.Once` 激活，非 Master 节点不启动。为隔离无取消通道的旧后台调度协程，蓝绿模式额外支持通过 `MASTER_LEASE_FENCE_FILE` 挂载同一宿主机 `flock` 文件锁（`O_NOFOLLOW|O_CLOEXEC` + `LOCK_EX|LOCK_NB`），确保新槽须等旧进程真正退出释放内核文件描述符后才接管 Master 调度；[main.go](../../../../main.go) 在配置了 `MASTER_LEASE_FENCE_FILE` 但未处于 Redis Master 模式时直接 `FatalLog` 拦截误配。
   - [main.go](../../../../main.go) 仅保留每节点必启且具备本地通道或跨进程幂等保护的任务直接启动（缓存/选项同步、路由观测、额度通知、公告邮件、路由中断、数据看板与批更新、`StartCashAccountingService`、`StartCashReportSnapshotTask`、`StartOpenRouterFinanceSnapshotTask`、`StartSlowTTFTBaselineTask`、`StartInviteCommissionSettlementTask` 及同步适配注入），将其余 20+ 项进程无关的 Master 维护/巡检/结算/轮询/凭据刷新/H3 恢复任务统一收拢到 `startMasterSchedulers()` 经主节点租约激活。

2. **受保护发布引擎 [scripts/newapi-release](../../../../scripts/newapi-release) 的 Opt-in 蓝绿模式**：
   - 扩展 `load_source_config()` 纯数据严格白名单（继续强制 `NEWAPI_IMAGE_REPOSITORY` 与 `NEWAPI_GITHUB_REPOSITORY` 必填，原两键配置默认走 `single`），新增可选键 `NEWAPI_DEPLOY_MODE`（`single|blue-green`）、`NEWAPI_BLUE_PORT`（`3001`）、`NEWAPI_GREEN_PORT`（`3002`）、`NEWAPI_NGINX_UPSTREAM_SNIPPET`（`/etc/nginx/snippets/newapi-upstream-server.conf`）、`NEWAPI_INFLIGHT_TIMEOUT`（`1800`）与 `NEWAPI_DRAIN_TIMEOUT`（`315`）；同名环境变量优先，校验三端口（网关、蓝、绿）互异且合法。新增内嵌 Python 均使用独立 heredoc 标签，避免破坏 [test_backup_manifest.py](../../../../scripts/server-release/test_backup_manifest.py) 对 `backup_manifest` 的静态提取。
   - 采用单 `docker-compose.yml` 双槽服务（`new-api-blue` / `new-api-green`，使用字面量不可变镜像，禁止 `$` 变量插值以兼容 [image-retain.py](../../../../scripts/server-storage/image-retain.py)），以 Nginx upstream 片段作为权威活跃槽来源，并在 `umask 077` 下经 `dir_fd + O_NOFOLLOW + O_EXCL + fchmod 0644 + fsync + rename` 原子写入含 `max_fails=0` 的单后端片段。
   - `update` 与 `rollback` 在蓝绿模式下均按统一状态机执行：备份/预检（`update`）→ 校验企业回执能力 → 仅更新待命槽 Compose 镜像并 `--force-recreate` 拉起 → 直连待命槽验活（镜像 ID、重启数 0、日志门禁、连续两次 `/api/status` 返回 `success: true`）→ 原子写 Nginx snippet、`nginx -t`、`nginx -s reload` → 通过统一网关 `HEALTH_URL` 验证 HTTP 200、`success: true` 及回环代理输出的 `X-Newapi-Upstream` 确已指向新槽 → 置 `BG_CUTOVER_COMMITTED=1`、持久化含 `DEPLOY_MODE`/`ACTIVE_SLOT`/`STANDBY_SLOT` 的 `state.env` 并忽略 `HUP` → 对旧槽设 `--restart=no`，按[切流后排空规则](../bug-fix/2026-12-23-blue-green-inflight-drain.md)等待入站连接结束，再兼容 Docker 27 `--time`/`--timeout` 执行 `NEWAPI_DRAIN_TIMEOUT` 优雅停止 → 检查退出日志、新槽及网关 → 封存含 `nginx-upstream-before.conf`/`nginx-upstream-after.conf` 与槽位元数据的恢复包。
   - 切流提交前任何失败或 `HUP`/`INT`/`TERM` 信号均还原 Nginx 片段（若已改写）、恢复 Compose 与 `state.env`，确认旧路由后排空并停止待命槽，无法确认时保留可能已接流量的候选，绝不重建或重启旧槽；切流提交后遇 `INT`/`TERM` 或旧槽排空超时绝不逆切新槽，仅确保旧槽禁用自启并尝试停止、保留未封存目录与诊断日志并非零退出。
   - `rollback` 支持活跃槽离线时的无感恢复；`start`/`restart` 仅操作当前活跃槽；`stop --yes` 同时清理任何异常运行中的待命槽；`status` 保留全部既有键并追加蓝绿字段，双活或槽位漂移时输出 `release_state=drifted`；`init` 从 Nginx 片段对齐活跃槽；`migration-stop`/`migration-create` 在蓝绿模式下显式拒绝。

3. **Nginx 模板、CI 门禁与运维手册**：
   - 新增 [scripts/server-release/blue-green/newapi-blue-green.nginx.conf](../../../../scripts/server-release/blue-green/newapi-blue-green.nginx.conf)（`include` 位于 `keepalive 64;` 之前，提供 `127.0.0.1:3000` 回环代理与 `X-Newapi-Upstream` 内部验证头，透明覆盖 `pulse-newapi-api.service` 的 `systemd-socket-proxyd 127.0.0.1:3000` 而不改 systemd 单元）、[newapi-upstream-server.conf](../../../../scripts/server-release/blue-green/newapi-upstream-server.conf) 与 [docker-compose.blue-green.example.yml](../../../../scripts/server-release/blue-green/docker-compose.blue-green.example.yml)。
   - 更新 [deploy/docs-site/public-api.conf](../../../../deploy/docs-site/public-api.conf) 改为经 `http://nan_cluster$uri` 与 HTTP/1.1 keepalive 回源，并将模板纳入 [.github/workflows/release.yml](../../../../.github/workflows/release.yml) 的 `meta-api-management` 压缩包；[.github/workflows/release-safety.yml](../../../../.github/workflows/release-safety.yml) 增补 [exercise-blue-green.py](../../../../scripts/server-release/exercise-blue-green.py) 入口检查。
   - 在 [docs/installation/one-click-update.md](../../../../docs/installation/one-click-update.md)、[docs/DOCS_SITE.md](../../../../docs/DOCS_SITE.md) 与 [docs/FEATURE_MAP.md](../../../../docs/FEATURE_MAP.md) 补齐蓝绿配置、两阶段端口交接启用/撤回单容器手册及客观边界。

## Existing notes audit

- [发布入口保护](../../implemented/process/2026-10-21-release-entrypoint-safety.md)：部分重叠（已互链）；继续复用单一发布锁、在线备份、MySQL 双轮预检、信号恢复与 `release-safety.yml` 门禁，新增 opt-in 蓝绿部署路径，不翻转既有单容器在线更新或退役决定。
- [同版本快速恢复](../../implemented/process/2026-10-21-fast-container-restart.md)：部分重叠；蓝绿模式下 `restart` / `start` 继续仅针对既有活跃槽容器执行同版本恢复且不拉镜像不改配置。
- [公司更新源与管理命令](../../implemented/process/2026-10-27-server-management-cli.md)：部分重叠（已互链）；复用 `/etc/meta-api/release.conf` 纯数据白名单与 `meta-api` 薄命令入口（`scripts/meta-api` 与 `company-release.conf` 默认保持零改动兼容）。
- [部署目录迁移](../../implemented/process/2026-10-27-deployment-directory.md)：相邻独立决定；沿用 `/opt/meta-api` 与 `/opt/newapi` 兼容目录探测和 `name: newapi`。
- [同版本全机迁移](../../implemented/process/2026-10-26-ovh-production-cutover.md)：相邻独立决定；通过 Nginx 接管宿主机 `127.0.0.1:3000` 复用既有 `pulse-newapi-api.socket` / `.service`，不改动 WireGuard 或 systemd socket 单元。
- [蓝绿模式受保护迁移入口](../../implemented/process/2026-12-25-blue-green-migration-entrypoints.md)：后续扩展；在保留本决定常规蓝绿发布状态机的基础上，将 `migration-stop` 与 `migration-create` 从显式拒绝扩展为原生支持蓝绿双槽单写停机与活跃槽创建。
- [磁盘维护与镜像保留](../../implemented/process/2026-10-17-server-storage-maintenance.md)：相邻约束；双槽 Compose 使用字面量不可变镜像以满足 `image-retain.py` 禁止变量插值的保护规则。

## Alternatives considered

- **维持单容器仅调长 `SHUTDOWN_TIMEOUT`**：改动极小，但新旧容器争抢同一 `3000` 端口，旧容器排空越久反而导致新请求 502 断服窗口越长，无法消除停服。
- **使用 Compose 环境变量模板（如 `${BLUE_IMAGE}`）管理双槽镜像**：可减少改写 Compose 文件，但会触发 `scripts/server-storage/image-retain.py` 禁止镜像行 `$` 插值的安全校验，也降低离线恢复包自包含性；采用单 Compose 双服务字面量镜像。
- **逐个给 20+ 项 Master 后台任务分别补分布式锁**：粒度最细，但需修改 20+ 业务文件，与上游同步冲突面极大且容易遗漏后续新增后台任务；采用进程级 Redis Master 租约配合单机文件锁围栏集中治理。
- **把待命槽固定配置为 `NODE_TYPE=slave`**：无需租约代码，但切流且旧槽退出后全站将失去 Master 后台任务调度，且启动期跳过幂等迁移校验，故不采用。
- **仅靠 Redis 租约而不加单机文件锁围栏**：旧槽 `httpServer.Shutdown` 返回并释放 Redis key 后，极短时间内残留的无取消通道旧调度协程仍可能与新槽重叠直到进程退出；通过 Linux/Darwin `flock` 文件锁围栏将接管严格延迟到旧进程退出内核自动释放 fd 之后。
- **引入多机滚动更新或编排器（K8s / Swarm）**：天然无单机内存峰值，但当前生产为单机 Docker Compose + 宿主机 Nginx，运维成本和迁移风险远超当前收益；单机蓝绿在既有架构上收益最高且不阻碍未来横向扩容。

## Verification

- **Go 单元与并发竞态验证（含跨平台编译）**：
  - `go test -race -count=1 . ./common/...`：退出码 0（覆盖 [main_shutdown_test.go](../../../../main_shutdown_test.go) 的 `SHUTDOWN_TIMEOUT` 边界、真实 `http.Server` 在途 SSE 排空与严格收尾顺序，以及 [common/master_lease_test.go](../../../../common/master_lease_test.go) 的 `miniredis` 获锁、移交、崩溃 TTL 接管、续租防重、角色/无 Redis 降级与跨进程 `flock` 围栏）。
  - `go test -race -count=1 ./model -run 'Test.*BatchUpdate|Test.*Flush|Test.*QuotaData'`：退出码 0（覆盖 [model/utils_flush_test.go](../../../../model/utils_flush_test.go) 12 并发写协程 × 500 增量竞态刷盘零丢失）。
  - `GOOS=windows GOARCH=amd64 GOPROXY=off go build` 与 `GOOS=linux GOARCH=amd64 GOPROXY=off go build`：退出码均为 0。
- **发布脚本、打包策略与镜像保留回归**：
  - `bash -n scripts/newapi-release scripts/meta-api scripts/server-release/retired-entrypoint.sh scripts/server-release/release-test-harness.bash`：退出码 0。
  - `python3 -B -m unittest discover -s scripts/server-release -p 'test_*.py' -v`：macOS 跳过 1 项 Linux `renameat2` 测试后全绿，Debian/glibc Linux 上 **110/110** 全部通过（含 [test_blue_green.py](../../../../scripts/server-release/test_blue_green.py) 覆盖蓝绿配置、交替切槽、0644 原子写入与软链拒绝、切流前后故障/信号恢复、离线回退与双活清理）。
  - `python3 -B -m unittest discover -s scripts/release -p 'test_*.py' -v`（29 项）与 `python3 -B -m unittest discover -s scripts/server-storage -p 'test_image_retain.py' -v`（6 项）：退出码均为 0。
  - `python3 -B scripts/server-release/exercise-blue-green.py --help` 与 `make verify-notes`：退出码均为 0。
- **隔离真实 Docker + Nginx 蓝绿演练**：
  - 在隔离 Linux VM（Docker 27.3.1 + Nginx 1.26.3）执行 `python3 -B scripts/server-release/exercise-blue-green.py --execute --fixture-image meta-bg-local-python:fixture`：蓝→绿更新期间 73 个短请求 0 失败、3/3 条在途 SSE 在旧槽收 `SIGTERM` 后完整读到 `[DONE]`；绿→蓝回退期间 109 个短请求 0 失败、3/3 条在途 SSE 完整读到 `[DONE]`；演练容器、网络、临时 Nginx 进程与临时 VM 已全部清理。
  - 演练验证的是真实容器/信号/Nginx 传输生命周期，数据库与镜像拉取使用隔离 fixture，不替代生产同 schema MySQL 迁移验收；本次未访问或修改生产服务器。

## Consequences

- **收益**：启用单机蓝绿后，常规代码更新与向后兼容升级的 `meta-api update` / `meta-api rollback` 不再出现停旧起新的 502 空窗期；常规在 `SHUTDOWN_TIMEOUT`（蓝绿默认示例 `300s`）内结束的 SSE 流式请求可完整排空，且 `FlushBatchUpdater` / `FlushQuotaDataCache` 在关库前完成最终落盘；Master 独占后台任务在预热和排空期由租约与文件锁围栏保护不双跑；未启用蓝绿的既有单容器部署保持完全向后兼容。
- **代价与客观边界**：
  - 超过排空宽限（`SHUTDOWN_TIMEOUT` / Nginx `worker_shutdown_timeout` / `NEWAPI_DRAIN_TIMEOUT`）的超长 SSE 流，以及已 hijack 的 WebSocket 连接（`http.Server.Shutdown` 不等待已劫持连接）在排空上限到期时仍会断开，不宣称无限时长连接不断流。
  - 蓝绿共存期新旧版本共享同一 MySQL schema，不兼容 DDL 或锁大表迁移仍须分阶段兼容发布；MySQL、Redis、Nginx 主进程和宿主机内核重启不在应用蓝绿无感范围内。
  - 切换重叠窗口内宿主机短暂同时运行两槽应用容器（稳态时待命槽已退出），需预留双槽内存与数据库连接池峰值余量；进程内按周期同步的缓存和未落盘统计桶存在短时双视图，属最终一致边界。
  - `MASTER_LEASE_FENCE_FILE` 文件锁围栏仅支持 Linux/Darwin 生产容器环境（Windows 交叉编译使用 no-op stub，若在 Windows 上误配该变量将无法获锁，生产勿在 Windows 启用）。
  - 本次仅完成仓库内代码、发布工具、模板、文档与隔离演练验证，生产环境尚未切换；实际启用须先发布含新停机与租约逻辑的应用镜像，并经单独授权后按 [one-click-update.md](../../../../docs/installation/one-click-update.md#单机蓝绿平滑更新) 两阶段端口交接手册执行。
