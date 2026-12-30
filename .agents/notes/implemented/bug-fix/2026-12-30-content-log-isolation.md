# Agent Note: 内容日志采集边界与独立库故障处理

Status: implemented

## Problem

[请求与返回内容日志](../feature/2026-12-29-request-content-logging.md)初版分开保存启用开关与白名单。名单过长时，开关可能单独生效。导出遗漏厂商与日志类型。独立库握手可能阻塞启动和列表。流式转换、最终错误、排队和计数还会影响保留的数据及每日上限。

## Decision

- [设置页面](../../../../web/src/pages/Setting/Operation/SettingsContentLog.jsx)等待完整读取后，通过 Root 的选项接口一次提交 `content_log_setting.bundle`。后端[校验完整字段](../../../../setting/operation_setting/content_log_setting.go)，在同一[事务](../../../../model/content_log_option.go)内保存原扁平字段。每个节点在读取与发布期间同本地写入互斥，按完整配置替换快照。校验或写入失败保留旧配置，重载遇到残缺的已存配置则关闭采集。
- [JSONL 导出](../../../../controller/log_content.go)复用[使用日志筛选](../../../../model/log_admin_query.go)。按日志 ID 倒序分批查询，使用请求 ID 和用户 ID 关联正文。同一请求有多条匹配的重试记录时只导出一次。
- [独立库](../../../../model/request_content_log.go)只有精确的 `local` 或 `sqlite://` 前缀指定 SQLite。启动和重连在后台进行，状态锁只保护连接切换。每次最多一个连接任务，失败后再次访问可在 30 秒冷却期后重试。握手超时为 3 秒，连接与迁移共用 15 秒上下文。列表不等待初始化。关闭后的旧连接任务不能覆盖新连接。
- [中继](../../../../controller/relay.go)写出错误后再取实际 HTTP 状态，已提交的 200 流仍可标记失败。关闭思考采集时，[OpenAI 转换](../../../../relay/channel/openai/relay-openai.go)保留原字段供采集识别，客户端仍收到正常转换后的数据。[提取器](../../../../service/content_log_extract.go)分别跟踪文本、思考和各工具参数中的媒体头，跨事件跳过 Base64，在生成预览前过滤。
- [写入队列](../../../../service/content_log_capture.go)的条数、[排队正文字节数](../feature/2026-12-30-content-log-unlimited.md)、投递与关闭受同一把锁保护。只有预留到位置才计入本地额度。启用 Redis 时由工作线程按入队的 UTC 日期原子检查、递增并设置过期时间。无法确认配额时跳过受限采集，继续模型中继。

## Alternatives considered

先保存白名单再开启可以复用单项写入，但其他节点仍可能读到过渡状态。独立查询正文能减少跨库查询，却缺少使用日志类型和厂商的完整语义。Redis 出错后改用内存计数能继续采集，但无法得知其他节点和本进程已经使用的额度。

## Consequences

正文导出依赖仍保留的使用日志。独立库失联、队列满或限额存储异常时会漏采。已入队并获得额度的任务即使后续写库失败也可能占用日上限。未启用 Redis 时每日计数只在当前进程有效。

## Verification

- [设置回归](../../../../model/content_log_option_test.go)模拟事务失败、残缺重载和并发写入。[界面测试](../../../../web/scripts/usage-log-settings.test.mjs)验证一次提交及保存失败。[路由测试](../../../../router/content_log_policy_test.go)比较列表与导出，覆盖转换开关和超长白名单。
- [存储回归](../../../../model/request_content_log_test.go)覆盖本机 SQLite 隔离、MySQL 账号前缀、握手停顿与分批去重。本地临时 MySQL 5.7 和 PostgreSQL 16 实例另行验证建表、重复迁移、配置重载、长中文正文、去重、导出和清理。
- [服务回归](../../../../service/content_log_policy_test.go)覆盖跨事件媒体、思考、队列满、Redis 断开和并发停机。[端到端中继](../../../../router/log_content_test.go)核对计价失败状态、正常流式回复及权限隔离。
- 对照未修改的 v1.66.0 复现了 Responses 流式测试同时修改进程级超时与 Gin 模式的竞态。涉及全局设置的用例按顺序运行，队列关闭、采集配置写入等用例内部的并发场景保留。
