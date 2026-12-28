# RISE-4 同版本迁移准备

本阶段的终点是独立验证过的只读副本。源站继续接受请求、执行业务任务和备份。旧机保持唯一生产写入，DNS、回源、Pulse 和支付回调保持不变。每次操作要重查镜像摘要、表结构、生产入口和当前部署模式，不能沿用上次 [OVH 迁移记录](ovh-production-migration.md) 里的地址、身份或表数。

## 先隔离新机

1. 保持原管理连接，追加专用公钥。在第二个独立会话验证公钥和 sudo，准备带超时的 SSH 回退，再禁用 root、密码和键盘交互登录。检查 `sshd -T` 并重新登录，成功后解除回退。启用 [SSH 失败封禁和专用源站转发限制](../../scripts/server-security/README.md)。
2. 宿主机默认拒绝入站和转发。只开放管理 SSH 和对旧机地址放行的独立 WireGuard 端口，两个对端各限制为单一隧道地址，保留 Pulse 的现有路由。Nginx 准备页只监听回环。机房清洗能力和实际 Web 入口另行验收。
3. 使用 [准备配置](../../scripts/server-migration/docker-compose.prepare.yml) 和 [只读检查](../../scripts/server-migration/check-preparation.py)。按现场设置独立的 MySQL server-id，模板值可能与当前源站相同。核验实际 UUID、时区、ROW/FULL、CRC32、持久化、双只读、关闭事件调度、禁止自动启动复制、空业务库和无复制通道。通过运行态检查确认两个依赖在 internal 网络，没有发布端口。
4. 固定生产应用与数据库的镜像摘要。用仅含表结构的副本运行 [同版本迁移演练](../../scripts/server-release/exercise-migration.py)。预检用一个同镜像、无网络、只创建不启动的源容器验证回退兼容性。演练不能挂载业务文件，不能使用生产凭据。检查演练结束后所有临时资源已释放。

## 文件和快照

通过受限传输密钥在隧道内限速复制。校验服务端指纹，临时公钥只允许指定来源、目录和写入操作，设定过期时间。传输目录私有，入库前拒绝链接及异常类型，收尾时撤销临时密钥、核对管理通道。按目标挂载核对属主和权限。只预同步附件、桌面更新、已关闭的日志和已封存的恢复包。恢复包须比对源端清单摘要并逐份运行 `newapi-release verify-backup`。不复制正在使用的 MySQL 数据目录、Redis AOF、旧发布状态、锁、归档 checkpoint 或自动重启策略。

两份成功的独立全备 A 和 B 都必须属于同一个源 UUID 和业务库。通过现有加密备份读回流程取得文件，在源端绑定成功回执、清单、大小及摘要。源端仍保留完整 binlog 时，可以直接复制覆盖 A 到 B 的区间，避免为本次预同步重建整条远端归档链。该方法只证明本次区间，不能替代 [PITR 远端恢复验收](mysql-pitr.md)。

目标端由 root 持有输入和证据目录，目录权限 0700，文件 0600。清单、结果和任何带用户数据的文件只留在受控环境中。

- `input/a` 和 `input/b` 各含 `SUCCESS.json`、`manifest.json`、`mysql.sql.gz`。分别用源端独立取得的清单 SHA-256 核对。
- `input/range` 放置按实际文件名复制的连续 binlog 及 `evidence.json`。源端先读取 UUID、server-id 和固定终点。末文件只复制至固定终点，其他文件完整复制。在拷贝前后复核文件身份、长度和源身份。不可停止业务、刷新或清除 binlog 以方便复制。
- 区间清单含 `source_uuid`、整数 `server_id`、A 的 `start`、固定的 `through` 及按文件名索引的 `files`。坐标含 `file` 和整数 `position`，每个文件项含原始字节的 `size` 和 `sha256`。从独立管理通道取得区间清单的 SHA-256。不能从待验证文件自行生成信任依据。

在目标端使用新的私有工作目录。工具镜像 ID 取已核准的本机 PITR 工具镜像完整 `sha256` ID。下列命令分别执行，任何检查失败即停。

```sh
umask 077
python3 -I -B scripts/server-migration/compare-local-snapshots.py \
  --input "$PRIVATE/input" --work "$PRIVATE/compare-01" \
  --source-uuid "$SOURCE_UUID" --server-id "$SOURCE_ID" \
  --manifest-a "$MANIFEST_A" --manifest-b "$MANIFEST_B" \
  --range-sha256 "$RANGE_SHA256" --image "$TOOLS_IMAGE_ID"
```

工具按清单校验备份、gzip 和锚点，核对所用文件完整副本的摘要，只在工作副本中规范化活动标记。验证 CRC、事务边界、来源与语句范围后，在两个先后创建的无网络临时 MySQL 中分别恢复 A 加增量和独立 B。只回放到 B，允许两份快照之间有经审核的业务表变更。比较表结构、行指纹、账务汇总和数据库对象，核对 B 的基础表数。保留 `result.json`。如果命令退出失败、没有报告或差异非空，不能据此导入。

核对报告中两份清单、源身份、实际首尾坐标和 B 的表清单。复查目标容器 ID、镜像、独立挂载、剩余空间、无应用、无端口和空库双只读。仅允许此时向隔离目标初始化数据。

```sh
python3 -I -B scripts/server-migration/mysql-target-seed.py seed \
  --target-uuid "$TARGET_UUID" --source-uuid "$SOURCE_UUID" \
  --bundle "$PRIVATE/input/b" --manifest-sha256 "$MANIFEST_B" \
  --reference-result "$PRIVATE/compare-01/result.json" \
  --receipt "$PRIVATE/seed-01.json"
```

导入使用受控本地会话，普通客户端只读。导入后检查双只读已恢复，重新进行全库审计，核对成功回执、目标 UUID、业务表数和锚点。部分导入须保留现场并复核只读状态，禁止自动清空或重试。成功的回执只覆盖 B 的时点。

## 增量追平与蓝绿迁移准备

1. **源端约束与只读追平**：确认 B 之后无未审计 DDL，先用 [源端 binlog 审计](../../scripts/server-migration/audit-source-binlog.py) 覆盖 B 锚点到当前源端位点并核对启动复制时的完整规范化结构与 B 完全一致。在源库创建最小权限复制账号（仅 `REPLICATION SLAVE`）时必须在单次会话设置 `SET SESSION sql_log_bin=0;`，避免把临时账号 DDL 写入源端 binlog 审计链。经 WireGuard 加密私网与受限端口转发（目标仅开放 Docker internal 网桥网关至源私网），调用 `mysql-target-seed.py start-replica --source-ddl-audited-and-frozen` 启动单向只读复制，核对真实源 UUID、`REPLICATE_DO_DB=new-api`、`Auto_Position=0`、`skip_replica_start=ON`、双只读及零 IO/SQL 错误。
2. **蓝绿迁移入口**：[受保护发布入口](../../scripts/newapi-release) 已原生支持 `NEWAPI_DEPLOY_MODE=blue-green` 下的 `migration-stop` 与 `migration-create`，不再要求退回单槽或手工停容器。
   - `migration-stop` 在共用发布锁下以 `NGINX_UPSTREAM_SNIPPET` 确定权威活跃槽，校验 `state.env` 未漂移、待命槽非运行态、Compose 容器绑定一致、无快照 `BACKUP LOCK` 且入站连接连续两次归零；先在私有收据中记录原重启策略并确保待命槽重启策略为 `no`，再禁用活跃槽自启并按 `DRAIN_TIMEOUT` 优雅停机，复核退出码 0、无 OOM、无 `HTTP shutdown exceeded grace period:` 日志且待命槽仍为 `no`。
   - `migration-create` 校验无发布状态、蓝绿双槽均不存在、双槽 Compose 镜像均为本地不可变 `@sha256:` 摘要且目标单业务 InnoDB 库结构与源端一致，仅以 `--no-start --no-deps --pull never` 创建当前活跃槽，待命槽保持不存在；切换解除只读后沿用 `newapi-restart` 与 `newapi-release init`。
   - 上线前通过 `exercise-migration.py --execute --deploy-mode blue-green` 配合当前生产同版固定镜像与最新纯结构副本完成隔离双槽演练。
3. **预置目标静态资产与未启用服务**：在保持 RISE-4 公网 80/443/8989 关闭、现行 Nginx 仅监听回环 `127.0.0.1:8080` 且所有新机定时器/Pulse socket 处于 `disabled/inactive` 的前提下，提前同步同版本生产应用镜像、`rclone v1.75.0`、`php8.5-fpm`、`certbot`、现有 Let's Encrypt 证书、静态文档与 LibreSpeed 站点、脱敏重绑新库/Redis 凭据的 `.env.app` 预置文件、蓝绿切流 Compose 模板、受检离线的完整 Nginx 配置（LibreSpeed 源 IP 改为 `15.204.103.111`，维护片段保持 `503`）、`pulse-logdb`/`pulse-newapi-api` 单元、PITR 单元（不复制旧 checkpoint）以及 `relay-dns-switch` 控制器。

### 复制期间发生应用升级

原始 B、独立比对结果和只读导入回执始终对应同一快照。不得为匹配新表数重写这些文件。无升级证明时，最终对账仍严格要求所有表定义与 B 一致。

1. 按源端真实更新次序核对每个不可变镜像，包括中间构建。固定源 UUID、server-id 和当前 binlog 位点，按上文的文件清单和摘要核对完整区间。源端保留期有限，保留私有验证副本。末文件仍在增长时，下一次采集须复核已有前缀，不能将两份重叠文件拼接。
2. 用 `audit-source-binlog.py --directory "$RANGE" --start "$B" --stop "$END" --workers 4` 在隔离副本上审计。位点格式为 `文件名:位置`。默认单进程，可按机器余量使用 1 至 16 个进程。每个文件独立验证 CRC、事务和边界，按文件顺序汇总业务 DDL 原文摘要，保留重复项。工具不验证实时 UUID，仍须与来源清单和复制状态核对。
3. 在隔离机设 `umask 077`。用原始 B 的纯结构副本与同版本、同排序规则 MySQL 执行以下演练。示例只列两个中间版本，每次中间更新都要按顺序追加一个 `--upgrade-via-image`，最后一个镜像用 `--image` 指定。另用当前结构跑一次不带中间版本的同版演练。

```bash
python3 -I -B scripts/server-release/exercise-migration.py --execute --deploy-mode blue-green \
  --schema-file "$BASE_SCHEMA" --mysql-image "$MYSQL_DIGEST" \
  --upgrade-via-image "$FIRST_DIGEST" --upgrade-via-image "$SECOND_DIGEST" \
  --image "$LIVE_DIGEST" > "$PRIVATE_DIR/upgrade.json"
```

4. 仅接受本次 138 表基线新增 `admin_roles`、`user_admin_roles`，并变更 `channels`。核对升级前结构与 B、升级后每张表与两端实际结构、逐条原始 DDL 摘要及顺序，单独保管通过检查的演练文件和 SHA-256。GORM 建表时可能按不同次序声明索引。出现差异先核对具体定义，不对 DDL 排序、不改写摘要。表数一致不足以验收。
5. 只更新离线模板，两槽指向同一生产摘要。核对目标独立凭据和本机端口，保持实际 Compose 无应用。源端再次升级、出现尚未验证的 DDL 或任一证据不匹配时，重新验收或重新建立基线。准备阶段不冻结生产或停止复制。

### 提前审计并缩短停写时间

旧机继续服务、RISE-4 保持只读复制时，先把 B 到当前已提交位点的日志审完。以下两条命令分阶段执行。每次使用新的私有输出路径，启用防覆盖，核对退出状态后再采用回执。每一轮均须独立核对源 UUID、server-id、活跃镜像、原始 B、导入回执、DDL 序列和已审核结构，不在在线库上运行冻结对账。

```bash
umask 077
set -C
python3 -I -B scripts/server-migration/audit-source-binlog.py \
  --directory "$RANGE" --start "$B" --stop "$PREP" --workers 4 \
  > "$PRIVATE_DIR/prepared.json"
```

在已验证的隔离副本上做首次全量审计。通过独立管理通道记录成功回执**文件**的 SHA-256，保存在受控位置，不能用待验文件现场计算的值作信任依据。续审要求同一属主的私有普通文件以及每个文件的 `rotate_to` 记录。旧版回执仍可用于原有对账，首次续审前须用新版工具重审完整区间，不补写字段。

正式维护前再推进一次，排空期间也可推进。设 `END` 为本轮安全终点，最后一轮必须在源端停写并双只读后使用精确冻结坐标。若直接在旧机读日志，使用单进程和低优先级，保留从上轮末文件起的全部文件。每次续审仍从原始 B 绑定，只更换已核准的输入回执、独立指纹、终点与新输出路径。

```bash
umask 077
set -C
ionice -c3 nice -n 19 python3 -I -B scripts/server-migration/audit-source-binlog.py \
  --directory "$RANGE" --start "$B" --stop "$END" --workers 1 \
  --checkpoint "$PRIVATE_DIR/prepared.json" --checkpoint-sha256 "$PREPARED_SHA256" \
  > "$PRIVATE_DIR/extended.json"
```

已封闭的早期文件依赖先前审计和独立指纹。工具从磁盘重读交界文件前缀，核对规范化摘要和所选区间摘要，随后校验新增事件的 CRC、轮换、事务和语句范围。输出仍覆盖 B 至终点。缺交界文件、摘要漂移、事务未结束或来源变化即停，查清原因后可从可信完整副本重审。保留原始区间和回执，续审不能替代 PITR 归档。

冻结后两端各自运行 `mysql-final-audit.py snapshot`，可同时开始，建议各追加 `--workers 6`，按现场 CPU 和 I/O 余量调节（1 至 8，默认 1）。它仅在冻结检查通过后使用独立连接，按 B 的行数优先调度大表，完成后再检查冻结状态。可同时处理已冻结的 Redis 和文件尾部。分别等待每项任务成功，核验两份回执和 `compare` 零差异后才能继续。未完成的长连接仍须自然排空，计时演练不能代替正式验收。

## 正式切换窗口清单一览

1. **前置核对与暂停自动 DNS 调度**：确认 RISE-4 复制追平至实时（`Seconds_Behind_Source=0`、无错误），暂停旧源站上的 `relay-dns-switch.timer`，避免维护期 503 触发误切 DNS。同步记录源端最新业务文件增量。
2. **冻结写入并排空长连接**：在源站将 `newapi-api-maintenance.conf` 切为 `503`（覆盖公网 API、支付回调、webhook 和 docs 公开 API），停止 Pulse 私有 `3000` 入口，等待老 worker、SSE/WebSocket 连接自然排空；超窗口时评估延期，不强杀计费中请求。
3. **受保护蓝绿停写与双端冻结**：在源站运行 `newapi-release migration-stop <ACTIVE_CONTAINER_ID> <IMAGE_ID> --ingress-frozen` 停掉活跃槽并确认双槽均 `restart=no`。将源库设为持久双只读、记录最终 binlog 坐标，在 RISE-4 等待 `SOURCE_POS_WAIT` 追平至精确坐标后 `STOP REPLICA`。同步补齐业务文件差量、日志尾部，并按 [Redis 对账工具](../../scripts/server-migration/redis-migration-audit.py) 完成冻结态 RDB/AOF 迁移与 v2 核对。
4. **最终停写对账**按[提前审计与续审](#提前审计并缩短停写时间)或全量重审取得 B 至冻结坐标的连续 binlog 证据，使用同一份完整审计回执在两端执行[最终对账](../../scripts/server-migration/mysql-final-audit.py)。已验证上述升级时，两个 `snapshot` 命令均追加 `--schema-transition "$PRIVATE_DIR/upgrade.json" --schema-transition-sha256 "$REVIEWED_SHA256" --app-image "$LIVE_DIGEST"`。任一缺失或与原始 B、部署镜像、完整 DDL 序列、实际结构不符时停止。两端的 `compare` 必须为零差异。仍须核对所有非日志表和日志新增范围，旧日志前缀依赖原始 B、连续复制及计数，不会逐行重算。
5. **激活 RISE-4 蓝绿应用与私网**：启用预置的蓝绿 `docker-compose.yml`、`.env.app` 与完整 Nginx（仍保持 `503` 维护页、回环 `127.0.0.1:3000` 就绪），运行 `newapi-release migration-create <IMAGE_DIGEST> <SCHEMA_SHA256>` 创建活跃槽；解除 RISE-4 MySQL 双只读并重建只读账号 `'pulse_reader'@'172.18.0.1'`（仅 `SELECT ON new-api.logs`），执行 `newapi-restart` 启动活跃槽并通过回环验活后执行 `newapi-release init`。先停旧机 `wg0`，再启用 RISE-4 `wg0` 与 Pulse 两个 socket，并把 `104.168.114.150` 上的 `wg-metar` 对端切到 `15.204.103.111:51820` 验收日志查询与私有 API。
6. **放开入口、双跳板同步切流与 DNS 切换**：
   - 在 RISE-4 开放防火墙 `80`/`443`/`8989`（及 Pulse `51820/udp`）并移除 `newapi-api-maintenance.conf` 的 `503`，验证 `nan.meta-api.vip`、`ai.meta-api.vip`、`ai.meta-api.com`、`docs.meta-api.vip`、`docs.meta-api.com` TLS 证书与 `/api/status`。
   - **两台跳板同步切上游（共 5 处 Nginx + 2 处监控）**：
     - `main-meta-api`（`68.166.252.187`）：`/etc/nginx/sites-enabled/meta-api-relay.conf` 上游切为 `15.204.103.111:443`，`/etc/systemd/system/relay-monitor.service.d/target.conf` 改为 `MONITOR_TARGET=15.204.103.111`。
     - `flawless-la-01`（`155.103.118.155`）：`/etc/nginx/sites-enabled/meta-api.vip`、`cn.meta-api.vip`、`edu.meta-api.vip` 切为 `15.204.103.111:443`，`/etc/nginx/conf.d/librespeed.conf` 切为 `15.204.103.111:8989`，`/etc/systemd/system/relay-monitor.service.d/90-newapi-origin.conf` 改为 `MONITOR_TARGET=15.204.103.111`。
   - 分别从两台跳板验收 `meta-api.com`、`meta-api.vip`、`cn.meta-api.vip`、`edu.meta-api.vip` 与 `8990` 测速均命中 RISE-4；更新 Cloudflare 源站记录（`ai.meta-api.vip`、`ai.meta-api.com`、`nan.meta-api.vip`、`docs.meta-api.vip`、`docs.meta-api.com`）指向 `15.204.103.111`。
   - 在 RISE-4 启用 `relay-dns-switch.timer` 与 `certbot.timer`（确认旧机已停用），并撤销临时复制隧道与 `newapi_migrate_rise4` 复制账号（`SET SESSION sql_log_bin=0`）。
7. **新源备份链与回退约束**：新机尚无业务写入前可保持旧站服务；新应用一旦启动即按已产生写入处理，禁止直接把流量切回旧库。在 RISE-4 基于新 UUID 建立独立 PITR 全备与 binlog 归档链，验证后再启用 `newapi-pitr-*`、`newapi-binlog-archive` 与 `newapi-backup-retention` 定时器，过渡期保留旧机及恢复资料。
