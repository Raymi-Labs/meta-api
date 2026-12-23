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

## 正式切换前仍要做的事

1. 在源站约束 DDL，确认 B 以后所有增量仍可用。通过受限私网与最小权限复制账号单向追赶，核对真实源 UUID、业务库过滤、复制错误及执行位点。没有连续增量就重新建立基线。复核新机运行预算、备份凭据及面向新 UUID 的 PITR 方案。
2. 逐一核实外部入口、支付回调、Pulse、定时任务、文件写入者和回退路径。当前单机蓝绿模式的主节点锁使用本地文件。生产 `v1.60.7` 的发票邮件任务还会领取队列工作，不能以从节点身份将另一台主机接入生产库试跑。
3. 当前受保护的发布入口拒绝蓝绿模式下的 `migration-stop` 和 `migration-create`。先完成适配和双槽隔离演练，验证停止自动重启、排空、恢复及单写约束。不能改配置伪装成单槽，不能直接停容器绕过检查。
4. 在确认的切换窗口停止接收新请求，保留既有长连接到排空。超过窗口时先评估延期，避免强制截断流式请求或 WebSocket。冻结所有写入，核对双端最终坐标和数据库状态，补齐全部业务文件、加密配置及日志尾部。冻结后再迁移 Redis，按 [Redis 对账工具](../../scripts/server-migration/redis-migration-audit.py) 核对绝对过期时间、nonce 和队列状态。
5. [最终对账](../../scripts/server-migration/mysql-final-audit.py) 以独立验证的 B 的表名和规范化结构摘要为准，保留原来 76 张表的最低覆盖要求。表增删、改名、结构变化或回执数量不一致时停止。非 logs 表核对全量，logs 核对新增行、财务及前缀和全表数量。旧前缀不重新逐行计算，依赖 B 全量审计和连续、唯一的复制链。
6. 验证单写后才可通过受保护入口启用同版应用，核实入口、流式接口、Pulse、静态站、备份和告警。新机尚无业务写入时可保持旧站服务。新应用一旦启动就按可能已写入处理，禁止直接把流量切回旧库。新源须建立独立全备和增量链，验证后再启用保留策略，保留旧源恢复资料。
