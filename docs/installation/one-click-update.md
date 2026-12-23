# 一键更新、回退与恢复

生产环境不要直接长期运行可变的 `latest` 标签。`newapi-update` 会先拉取
`latest`，确认它对应 GitHub `main` 的最新提交，再将 Compose 固定到不可变的
`sha-xxxxxxx` 镜像。

## Meta API 管理入口

公司服务器安装后，直接输入 `meta-api` 打开菜单：状态、更新、启动、重启、停止、回退。
普通 sudo 用户由固定的 `/usr/local/bin/meta-api` 提权；交互变更操作会询问确认，空输入默认取消。
也可直接使用：

```bash
meta-api status
meta-api-update                 # 等同 meta-api update
meta-api start                  # 已运行时只检查健康，不重启
meta-api restart                # 同版本恢复/重启
meta-api stop                   # 确认后仅停止应用
meta-api rollback               # 使用已记录的上一镜像
meta-api-update --dry-run       # 拉取和解析目标，但不部署/备份
meta-api-stop --dry-run         # 只预览
```

`meta-api-start`、`meta-api-restart`、`meta-api-stop`、`meta-api-rollback` 为对应快捷入口。
自动脚本停止须显式 `meta-api stop --yes`。所有变更共用原发布锁，仅操作已核实 ID 的应用；
MySQL/Redis 保持运行。stop 会中断请求，不是更新的前置步骤；停止后先 start 恢复在线再更新。
stop 保留原 restart policy，主机或 Docker daemon 重启可能使应用自动启动，不适合永久退役。

## 安装

从已验证的公司发布源码或 Release 的 `meta-api-management-<版本>.tar.gz` 解包后安装。
应先备份现有脚本与 `/etc/meta-api/release.conf`，安装期间持有 `/run/newapi-release.lock`，
避免与更新/恢复并发。以下在 root shell 内执行：

```bash
# 复用已有锁文件，不删除锁或更改 /run 权限；若被占用则退出并等维护完成。
exec 9>>/run/newapi-release.lock
flock -n 9 || exit 1
bash -n scripts/newapi-release scripts/meta-api
install -m 755 scripts/newapi-release /usr/local/bin/newapi-release.next
mv /usr/local/bin/newapi-release.next /usr/local/bin/newapi-release
install -m 755 scripts/meta-api /usr/local/bin/meta-api.next
mv /usr/local/bin/meta-api.next /usr/local/bin/meta-api
for command in update start restart stop rollback; do
  ln -sfn /usr/local/bin/meta-api "/usr/local/bin/meta-api-$command"
done
install -d -m 755 -o root -g root /etc/meta-api
install -m 644 -o root -g root scripts/server-release/company-release.conf /etc/meta-api/release.conf.next
mv /etc/meta-api/release.conf.next /etc/meta-api/release.conf
flock -u 9
exec 9>&-
meta-api status
meta-api-update --dry-run
```

以下两个仓库键必填，另允许[蓝绿参数](#单机蓝绿平滑更新)，按数据解析而不执行 shell；文件及其父目录必须安全、由 root 管理，
不能由普通用户写入或使用符号链接。缺失默认文件时保留原个人源兼容行为，显式指定
`NEWAPI_RELEASE_CONFIG` 时缺失/无效配置直接报错；显式 `NEWAPI_IMAGE_REPOSITORY` /
`NEWAPI_GITHUB_REPOSITORY` 环境变量仍优先，隔离演练可使用。

```text
NEWAPI_IMAGE_REPOSITORY=ghcr.io/raymi-labs/meta-api
NEWAPI_GITHUB_REPOSITORY=Raymi-Labs/meta-api
```

公司镜像公开，无需在服务器保存个人 GitHub 凭据。新旧命令读取同一配置；迁移只改变未来
更新目标，不重写当前镜像、Compose、数据库、容器名和回滚记录，旧个人镜像仍可作为回滚目标。
安装工具不等于升级应用。状态输出中的 `update_*_repository` 用于核对实际来源。

更新时的“当前运行镜像（current）”是切换前的实际版本，“准备更新到（target）”才是本次目标。
首次从个人镜像更新到公司镜像时，current 仍显示 `nanashiwang/new-api` 属于正常情况；成功后
current 和 Compose 指向公司镜像，旧镜像保留在回退记录中。日志依次显示在线备份、临时库
预检、应用切换、恢复包封存四个阶段。大型数据库备份可能需要数分钟，期间旧服务仍在线。
旧工具的 `mysqldump: [Warning] Using a password on the command line interface can be insecure.`
是密码传参警告，本身不代表备份失败；新工具从容器已有环境读取凭据，不再使用密码命令行参数，
真正的转储错误仍显示并阻止继续更新。

旧命令安装方式继续兼容（已有发布状态时不要重新 init）：

```bash
install -m 755 scripts/newapi-release /usr/local/bin/newapi-release
ln -sfn /usr/local/bin/newapi-release /usr/local/bin/newapi-update
ln -sfn /usr/local/bin/newapi-release /usr/local/bin/newapi-rollback
ln -sfn /usr/local/bin/newapi-release /usr/local/bin/newapi-restart
newapi-release init sha-上一稳定版本
```

默认部署目录为 `/opt/meta-api`，仅有 `/opt/newapi` 时兼容旧部署；两套独立目录同时存在则拒绝隐式选择。现有目录迁移须遵循 [目录迁移说明](deployment-directory.md)，保留旧路径兼容链接。可通过 `NEWAPI_APP_DIR` 等环境变量显式覆盖脚本顶部配置。
恢复包清单和快速恢复需要服务器安装 `python3`；快速恢复另需 GNU `timeout`（coreutils）。

## 应用停止后的快速恢复

```bash
newapi-restart
```

已退出或尚未启动的容器执行 start；运行中或自动重启中的容器执行 restart，
运行中重启会短暂中断连接。操作保留同一个容器的镜像、环境、挂载，
无需拉取镜像、备份数据库或运行迁移预检，也不依赖 Compose 文件/发布状态完整。
它不修改发布版本记录，操作结果追加到发布历史。此入口只恢复既有应用容器，
不重启 MySQL/Redis、不自动创建被删除的容器。

命令先取得与更新/维护共用的锁，显示当前状态和操作；默认给进程30秒退出时间，
Docker start/restart 调用最长等待45秒（另有5秒强制终止客户端宽限），
随后最多120秒检查应用，连续两次健康且启动时间稳定后输出“恢复成功”。
历史重启计数或旧错误日志不会错误阻止恢复。失败返回非零并给出排查命令；
若发布锁被占用，先确认正在进行的任务，不要删除锁文件强行并发执行。
Docker 调用超时只终止客户端，后台操作可能仍在完成，重试前先检查容器状态。

```bash
newapi-restart --dry-run       # 显示将要执行的操作，保持当前运行状态
newapi-release restart        # 等价入口
```

可通过 `NEWAPI_RESTART_STOP_TIMEOUT` 和 `NEWAPI_HEALTH_TIMEOUT` 调整时间上限。
容器缺失、暂停、Docker 不可用或数据库故障会明确报错，需要修复对应原因；
本命令不代替版本回退或数据库恢复。

## 更新最新版本

```bash
newapi-update
```

更新流程包括：部署锁、最新提交校验、完整 MySQL 备份、临时数据库迁移预检、
固定 SHA 部署、有超时上限的健康检查、发布状态原子切换和失败自动恢复。
备份和迁移预检期间旧服务保持在线，不要提前停止应用。更新开始时检查源容器
和状态接口；已离线时在拉取/备份前报错，应先 `newapi-restart` 或使用 `newapi-rollback`，
不能让已停机的服务继续等待长时间备份。回退入口不要求源服务在线。
HUP、INT、TERM 会转为非零退出，并在切换已经开始时尝试恢复旧 Compose、
发布状态及应用。SIGKILL、断电、Docker 卡死和不兼容数据库迁移不受此保障。
如果容器已经是目标镜像，但 Compose 或发布状态被其他命令改乱，更新命令会固定
Compose 并校准回退状态，不会为此重启正常运行的容器。
指定版本时执行：

```bash
newapi-update sha-abcdefg
```

只检查、不修改生产环境：

```bash
newapi-update --dry-run
```

## 恢复包封存与离线校验

数据库转储完成时先生成 `DATABASE_SHA256SUMS`，它只证明 `mysql.sql.gz` 的文件校验值，不表示部署成功或整个恢复包已完整。健康检查、发布状态和部署日志全部完成后，工具再保存最终恢复元数据，并生成覆盖隐藏文件、嵌套文件和最后写入文件的相对路径 `SHA256SUMS`，随即复验。

完整包包括数据库转储、原 Compose、可选 `.env`、原有发布状态、切换前后状态、镜像标识及部署日志。它是应用数据库的逻辑备份和部署恢复材料，不是整个 MySQL 实例或磁盘的备份；账户授权、附件和其他应用数据仍应有独立恢复安排。秘密配置必须经加密后离机保存，解密密码和 salt 独立保管。

封存前失败或中断的目录不生成最终清单，保留可用的转储和诊断材料；不得为了通过保留策略而手工补一个完成标记。应用已经健康运行但封存失败时，命令明确返回失败，不自动回退健康的新版本。

启用[升级恢复包保留任务](../../scripts/server-storage/README.md#升级恢复包保留)后，每五分钟按成功封存时间检查一次。保留最近两份完整升级包，并额外保护 `LAST_BACKUP_DIR` 指向的包。删除前整包校验保留项，跳过未封存目录。该任务独立安装，更新应用镜像不会自动安装它，迁机时需在目标主机重新确认定时器已启用。

从远端下载并解密至一个独立目录后，可离线验证完整文件集合：

```bash
newapi-release verify-backup /实际解密恢复包目录
```

此命令不连接 Docker 或数据库，不要求 root，不修改文件；额外、缺失、变化文件以及符号链接、硬链接、特殊文件均失败。它检查包完整性，不执行数据库恢复，不能代替在隔离 MySQL 中导入全量备份、核对关键账务、验证 binlog 衔接和记录恢复耗时。

旧版本的绝对路径清单不应直接作为新格式的完整恢复包使用。旧备份继续保留，迁移前逐项核对当时的发布结果、转储校验和所需文件；本次工具升级不自动重写旧备份，也不触发新的数据库转储。

## 回退上一版本

```bash
newapi-rollback
```

回退只切换应用镜像，不会自动恢复 MySQL，避免覆盖更新后产生的新业务数据。
数据库备份位于 `/opt/meta-api/backups/one-click/`；历史 `/opt/newapi/backups/one-click/` 通过兼容链接访问同一份数据，仅在确认需要时人工恢复。
如果新版本执行了不向后兼容的数据库迁移，旧镜像可能无法直接运行，此时应先
停止写入，再由管理员评估数据库恢复方案，不能盲目覆盖更新后的业务数据。

回退预演和状态检查：

```bash
newapi-rollback --dry-run
newapi-release status
```

所有更新都应通过这两个命令执行。旧的 `newapi-auto-update.timer` 应保持禁用，
不要再手工修改 Compose 为 `latest`，也不要运行旧的自动更新脚本，避免绕过备份、
迁移预检和健康检查直接覆盖线上版本。

## 已退役入口与验收

源站 `/opt/newapi-cache-release.py`、`/opt/newapi-cache-stage-prepare.py` 和
`/usr/local/bin/newapi-auto-update.sh` 原逻辑封存后，由无副作用的说明脚本替代，
执行返回 78；前两个文件即使通过 `python3` 调用也不会停服、写库或开启演练站点。
配套演练 Nginx 8443 入口停用，源码、SQLite 演练数据、候选镜像保留供审查。
退役阻止已知路径被误执行，不限制 root 故意恢复脚本；不能仅依赖 chmod。

正式更新工具不执行临时渠道 SQL。程序与配置需要联动时，应先设计兼容迁移顺序，
使用与生产一致的数据库引擎、schema 和排序规则验证，再走正式发布流程。
不得将 SQLite 演练或候选分支构建成功当作生产 MySQL 配置迁移通过。

本地/CI 使用隔离目录和 Docker/HTTP 命令替身验证真实 Bash 更新/恢复流程，
覆盖备份、预检、部署、健康检查失败，三种中断信号，离线更新拒绝及离线回退；
恢复入口另覆盖真实命令名、启动/重启、旧故障记录、发布锁冲突、超时、
错误健康响应、持续崩溃、非法参数和只预览：

```bash
python3 -B -m unittest discover -s scripts/server-release -p 'test_*.py' -v
bash -n scripts/newapi-release scripts/meta-api
bash -n scripts/server-release/retired-entrypoint.sh
```

这类运维工具独立安装，不需要切换应用镜像。生产验收应核对安装前后业务容器
ID/启动时间、状态接口、鉴权边界和退役入口的拒绝行为；不能为测试恢复逻辑
而主动停止正在服务的生产容器。

需要真实 Docker 恢复演练时，先确认本机已有 Bun 镜像，再显式运行：

```bash
python3 -B scripts/server-release/exercise-restart.py --execute --fixture-image <本地Bun镜像ID>
```

该脚本只操作随机命名的 HTTP 测试容器及独立网络，无生产挂载，端口只绑定回环地址，
不拉取镜像；覆盖创建后启动、运行中重启、手动停止、SIGKILL 后恢复、锁冲突及预览，
新增菜单入口的 start 幂等性和 stop/start；最后清理测试资源。未改动的 MySQL 快照锁查询在此演练使用独立命令替身，绝不读取生产 MySQL；其真实锁行为由 release-safety 的 MySQL 测试覆盖。命令替身回归与真实 Docker 演练分别验证不同层面的行为。

## 单机蓝绿平滑更新

默认 `single` 不需要 Nginx。蓝绿只在**同一宿主机**运行两个应用容器，共用原 MySQL、Redis、会话密钥及数据。Nginx 当前片段决定活跃槽；磁盘状态用于交叉核对。不要将待命槽设为 slave，也不要整组 `compose up`（会同时启动两槽及依赖）。

| `release.conf` 可选键（同名环境变量优先） | 默认值 / 校验 |
| --- | --- |
| `NEWAPI_DEPLOY_MODE` | `single` 或 `blue-green` |
| `NEWAPI_BLUE_PORT`、`NEWAPI_GREEN_PORT` | `3001`、`3002`；各为 1024–65535，互异且与网关端口不同 |
| `NEWAPI_NGINX_UPSTREAM_SNIPPET` | `/etc/nginx/snippets/newapi-upstream-server.conf`；安全绝对 `.conf` 路径，不能是软链、硬链接或组/其他人可写 |
| `NEWAPI_INFLIGHT_TIMEOUT` | 切流后等旧槽入站连接自然结束的上限，默认 `1800` 秒，范围 1–3600 |
| `NEWAPI_DRAIN_TIMEOUT` | 发送 SIGTERM 后 Docker 等待的上限，默认 `315` 秒，范围 1–3660，需覆盖应用宽限及刷盘 |

仅环境变量：`NEWAPI_BLUE_SERVICE` / `NEWAPI_GREEN_SERVICE`、`NEWAPI_BLUE_CONTAINER` / `NEWAPI_GREEN_CONTAINER` 默认分别为 `new-api-blue` / `new-api-green`；`NEWAPI_NGINX_BIN` 默认 `nginx`。`NEWAPI_HEALTH_URL` 指向**回环 Nginx**（默认 `http://127.0.0.1:3000/api/status`）。除了 HTTP 200、JSON `success: true`，工具还检查模板生成的 `X-Newapi-Upstream`，避免把 reload 前旧 worker 的响应误认作切流成功。外部代理不应公开此头。

### MySQL 连接预算

应用启动时对每个 MySQL 连接池读取一次 `@@GLOBAL.max_connections`。读取失败会记录提示，并按 151 估算。应用不写入数据库服务器参数。调整服务器上限后，已有进程沿用原预算。新实例在受保护更新时重新计算。

- 自动预算按两个应用实例同时运行计算，合计使用约四分之三的连接。每个实例取服务器上限的 3/8，向下取整。未设置 `LOG_SQL_DSN` 时日志与主库共用一个池。主库和独立日志库均使用 MySQL 时，即使地址不同也按可能共用同一服务器计算，每池取所连接服务器上限的 3/16。每池下限 1、上限 1000。空闲连接数默认取自动预算的四分之一，限制在 1 到 100 之间。
- 例如服务器上限为 151 且主库与日志共用连接池，每实例最多 56，两个新实例同时运行时共 112，给其他客户端留 39。首次更新时旧实例仍按旧值运行，切换前应核对实际占用。更多副本、极小的数据库或另有高并发服务时需要单独核算。
- 如需手动控制，请在应用环境中设置 `SQL_MAX_OPEN_CONNS` 与 `SQL_MAX_IDLE_CONNS`。打开连接数按每池生效。正数小于服务器上限时沿用手动值，超过建议预算会告警。未设置、无效、非正数或达到服务器上限时使用自动预算。数据库代理屏蔽查询时，应按实际可用连接数核对回退值。SQLite 和 PostgreSQL 的配置含义保持不变。

观察启动日志中的 `max_open`、`server_limit` 和 `separate_mysql_log_pool`，并对比高峰前后的 `Threads_connected`、`Connection_errors_max_connections` 增量与请求耗时。排队可以限制连接占用，热点用户仍可能等待。

### 一次性启用：分两阶段交接端口

1. **阶段一：原容器保留 3000，先接通蓝槽。** 只在单独授权的维护窗口操作。用现有单容器发布流程预先升级到**含新租约和停机逻辑**的固定镜像。备份原 Compose、状态、`release.conf` 和 Nginx 配置，核实恢复包、兼容 DDL、同引擎和排序规则的预检及内存余量。协调其他发布，人工配置期间持同一发布锁，调用管理命令前先释放（不要嵌套锁）。将[双槽示例](../../scripts/server-release/blue-green/docker-compose.blue-green.example.yml)合入原项目，保留原应用、依赖服务、项目名、网络和卷；**两个示例 SHA 都替换为已核实含本次代码的不可变镜像**，不要在 `image:` 中使用变量。核对 `.env.app` 中数据库、Redis、密钥；同一 Redis 上不同部署使用不同 `MASTER_LEASE_KEY`。预建两槽共享、仅应用可写的本地 `./master-fence/`。应在前述单容器更新前将同一 Redis 键、同一围栏挂载和 `MASTER_LEASE_FENCE_FILE` 配入原单服务，由那次正式更新生效；不会遵守租约的旧进程不能与新 Master 同时运行。
2. 只拉起 `new-api-blue`；核实镜像 ID、重启数、日志及 `127.0.0.1:3001/api/status`。安装[蓝色初始片段](../../scripts/server-release/blue-green/newapi-upstream-server.conf)（root 管理，0644）。**先仅启用**[Nginx 模板](../../scripts/server-release/blue-green/newapi-blue-green.nginx.conf)中 `map` 和 `upstream nan_cluster`，此时不要启用模板的 `listen 127.0.0.1:3000`。已有同名 upstream 就原位修改，不重复定义。主站/API 及[文档站公开片段](../../deploy/docs-site/public-api.conf)直接转发到 `nan_cluster`；所有 SSE 入口使用 HTTP/1.1、不缓冲和足够的空闲超时。在 nginx.conf **主上下文**配置 `worker_shutdown_timeout 2400s;`。`nginx -t` 通过再 reload，从外部分别验证主站、文档 `/api/status` 和 `/api/pricing`；失败时恢复原 Nginx 配置，旧容器仍在 3000 服务。
3. **阶段二：确认释放再监听。** 在维护窗口冻结并排空 Meta Pulse 私网 `10.77.0.1:3000` 直连；该 socket 的 `systemd-socket-proxyd` 指向 `127.0.0.1:3000`。核对旧单容器 ID，禁用其自动重启，经受保护的单容器 `meta-api stop --yes` 优雅停止。确认旧容器已退出、3000 实际释放，才启用模板的回环监听；`nginx -t`、reload，从回环验证蓝槽地址头，从私网验证请求后恢复流量。不需修改 WireGuard/socket/service。初次交接两个监听者并非原子操作，未冻结的直连可能短暂失败。
4. 原子安装安全权限的 `NEWAPI_DEPLOY_MODE=blue-green` 配置，运行 `newapi-release init`（仅在已核实上一不可变镜像时追加 SHA）、`meta-api status`、`meta-api-update --dry-run`。确认 active=blue、standby=green 且后者退出或不存在。后续只经 `meta-api-update` / `meta-api rollback` 切换。

### 已有蓝绿部署升级管理工具

1. 应用镜像和管理工具分开发布。安装同版本管理包，保留站点的 `release.conf`、双槽配置和回源片段。旧管理工具不识别新增的 `NEWAPI_INFLIGHT_TIMEOUT`，使用默认值时无需写入该键。
2. 首次切流前单独检查 Nginx 主配置。若设置了非零 `worker_shutdown_timeout`，至少应覆盖网关验活、连接等待、Docker 停止和 30 秒余量。默认合计 `120 + 1800 + 315 + 30 = 2265` 秒，建议设为 `2400s`。原有 `310s` 配置会被预检拒绝。未设置该时限或设为 0 时无需增加限制。
3. 若要延长时限，在保留原回源的情况下先通过 `nginx -t` 并单独重载。已运行的 worker 沿用旧时限，选择没有超长在途请求的窗口操作，等旧 worker 退出后再切应用。发布工具用 `nginx -T` 检查磁盘配置，无法证明在运行的 worker 已加载它。
4. 执行 `meta-api-update --dry-run` 核对目标。在线切换需要能在旧容器内执行 `sh`、`awk` 并读取 `/proc/net/tcp` 和 `/proc/net/tcp6`。同镜像状态校准不切流，离线回滚不等待已退出的旧容器。

### 正常更新与撤回

- 旧槽在备份和预检期间保持在线。仅待命槽被重建；直连连续两次健康、统一网关确认新 peer 后立即写状态，再禁用旧槽自启并排空。恢复包含切换前后 Nginx 片段、槽位和新槽日志，使用 `newapi-release verify-backup DIRECTORY` 离线校验。
- 提交前失败时恢复原配置并确认旧路由。已经尝试重载的候选也需等待其连接结束。无法确认回源时保留可能还在服务的候选，命令报告错误并保留诊断，须人工检查回源和两槽状态。提交后失败不逆切，检查 `status`、旧槽 restart policy / exit code、`failed-deployment.log`、`old-slot-drain.log`；不能把未封存目录当作完整恢复包。活跃槽已退出仍可按记录 `rollback`，仅回退程序，不还原数据库。`start`/`restart` 只动当前槽；`stop --yes` 同时清理待命槽；双活或槽位漂移时 `status` 报 `drifted`。
- **回到单容器拓扑（区别于版本 rollback）**：备份并预约维护窗口，保持当前蓝绿活跃槽及 `nan_cluster` 公网、文档入口在线。冻结并排空私网直连；只移除 Nginx 的回环 3000 监听，校验、reload，确认旧 worker 和端口都已释放。使用兼容当前 schema 的固定镜像、相同 Redis/围栏/密钥，恢复原单服务到 `127.0.0.1:3000`。核实容器 ID、直连健康、私网后再把 `nan_cluster` 改指单容器，校验、reload，确认各入口。待旧连接排空后禁用两槽自启并停止它们；恢复单容器 Compose 与 `release.conf`（`single`），重新 `init`、`status`。各阶段失败优先恢复仍在线的回源，禁止 Compose down 或回灌数据库。

`SHUTDOWN_TIMEOUT` 单位为秒（缺省 30，非法/非正数回退 30，超过 3600 钳至 3600）。示例中切流后先等连接自然结束，最长 1800 秒。随后应用收到 SIGTERM，宽限为 300 秒，Docker stop 等待 315 秒，Compose grace 为 320 秒。HTTP 排空后释放 Redis 主租约、刷盘、关库；没有取消接口的旧调度器通过共享内核文件锁隔离到进程退出，新槽随后轮询接管（每 2s；崩溃遗留 Redis 键最多等 45s）。两槽必须使用同一 Redis 实例和同一个文件锁 inode，不可删除或轮换锁文件。Redis 故障、磁盘慢、未完成的外部异步操作不能保证无断档或恰好一次。

工具只统计容器本地 3000 端口的已建立 TCP 连接，包含空闲长连接。连续两次为零便提前停止旧槽。读取失败不算零，等到上限后记录 `inflight` 超时并进入正常停机。停机日志出现 `HTTP shutdown exceeded grace period`、容器退出异常或新槽与网关复核失败时，即使已经切流也会报告失败并保留新路由。

超过宽限的 SSE、WebSocket（HTTP Shutdown 不等待已 hijack 的连接）及无限长请求不保证完整；超时请求可能丢失未刷盘统计。共存期本地缓存短时独立，须为双槽内存和连接池峰值留余量。不兼容 DDL、长时间表锁或不可逆数据格式需分阶段兼容迁移；Nginx、Redis、MySQL、宿主机等共享依赖故障不在应用蓝绿保证内。

隔离演练：在非生产机准备本地 Python 3 镜像、Docker Compose 和 Nginx，先查看 `python3 -B scripts/server-release/exercise-blue-green.py --help`；只有显式 `--execute --fixture-image <本地镜像>` 才会创建临时资源。
