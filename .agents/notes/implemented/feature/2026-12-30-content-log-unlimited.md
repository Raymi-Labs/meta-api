# Agent Note: 对话日志按需取消正文字符上限

Status: implemented

## Problem

[对话采集](2026-12-29-request-content-logging.md)原来只接受正数。长历史在分析前就丢失中间消息，增加正数上限仍会截断。仅放开保存校验会让重载和流式拼接回退到默认长度。PostgreSQL 的 varchar(1048576) 也会拒绝部分大记录。

## Decision

- [运营设置](../../../../web/src/pages/Setting/Operation/SettingsContentLog.jsx)与[配置快照](../../../../setting/operation_setting/content_log_setting.go)分别识别请求和回复的显式 0，表示取消对应的字符上限。保留 1024–262144 的正数范围及新安装默认 32768。空白或缺字段不能开启不限模式。沿用 Root 整组保存和[隔离及导出边界](../bug-fix/2026-12-30-content-log-isolation.md)。
- [正文提取](../../../../service/content_log_extract.go)在请求不限时保留已提取的系统提示和各轮消息。回复不限时普通与流式路径均跳过字符裁剪。预览仅读取必要前缀。保留媒体剥离、思考和系统提示开关、工具参数及错误摘要的独立保护。
- [中继采集](../../../../service/content_log_capture.go)仍对超过 8 MiB 的原始请求跳过提取，普通回复缓存和 gzip 解压最多 2 MiB。不限字符时流式文本和思考合计最多缓存 8 MiB，触发保护时标记截断。队列同时按 1024 条和 128 MiB JSON 总量判断是否可投递，满时计入丢弃，不占用新的日额度，工作线程出队即释放预算。
- [正文列](../../../../model/request_content_log.go)按实际存储连接选择类型。MySQL 沿用 MEDIUMTEXT，SQLite 沿用 TEXT，PostgreSQL 自动扩为 TEXT。详情、JSONL 和 SQL 查询继续读取相同的 JSON。

## Alternatives considered

把最大正数写到线上可立即生效，但仍会丢弃超长上下文。移除所有内存保护会让异常长流或下游积压耗尽业务进程。新增并行开关需要处理新旧字段优先级，也会使旧版的整组校验失败。

## Consequences

长上下文增加磁盘、网络和内存用量。字节级保护、工具参数和存储引擎限制仍可能导致不完整记录。历史截断不可恢复。所有采集节点先升级再保存 0，回退前恢复正数，否则旧版会拒绝整组配置并停采。PostgreSQL 回退前另需检查超长记录并保留宽列，防止旧迁移收窄字段。

## Verification

[设置测试](../../../../web/scripts/usage-log-settings.test.mjs)和[重载测试](../../../../model/content_log_option_test.go)覆盖两项独立配置、拒绝空值与整组持久化。[采集测试](../../../../service/content_log_test.go)和[权限与导出测试](../../../../router/log_content_test.go)覆盖长历史、流式分片、普通回复、gzip、队列字节、SQLite 异步写入及超长 JSONL。隔离 MySQL 8.0.46（utf8mb4_unicode_ci）和 PostgreSQL 16 从 v1.71.0 表结构重复迁移，核对旧记录、从 65536 切到 0、120 万字符的读回与导出。
