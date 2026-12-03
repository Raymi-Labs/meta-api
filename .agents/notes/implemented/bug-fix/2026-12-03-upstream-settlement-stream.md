# Agent Note: 订阅差额与流式输出边界

Status: implemented

## Problem

请求完成后拒绝超额差价会留下可重复预扣的订阅余额。Chat 的元数据帧会提前计时，Gemini 工具数据帧会提前结束客户端读取。

## Decision

个人订阅在最终结算时锁定当前套餐行并扣除可用差额，预扣及 Realtime 足额校验沿用原入口。令牌和请求用量反映实际成本，订阅扣减字段反映套餐实付。轮询和超时清理共用状态区间；SQLite 先用索引选出候选 ID，再按原顺序及数量返回。

OpenAI Chat/Completions 以首个有效输出计时。Gemini 转 Chat 按候选发送独立结束帧，并在所有已开始的候选结束后发送用量。Messages 在确认结束与最终用量后交付终止事件。Redis 滑窗共用请求上下文，仅请求与 Redis 操作均因取消结束时返回 499。

## Existing capabilities and impact

[任务终态与协议](../../implemented/bug-fix/2026-11-21-upstream-relay-corrections.md)规定了轮询资格，此处只调整查询路径。[Vertex 与 Messages](../../implemented/bug-fix/2026-11-26-vertex-gemini-messages.md)规定了 Messages 的交付边界。火山渠道复用已有真实目录接口，Playground 复用已注册的 Chat 路由。

对应上游提交为 `1c0b4d647`（订阅）、`0d0d396f4`（任务）、`5f56c685d`（Gemini）、`b69778632`（首响应）、`f0c94957f`（火山方舟）、`16369071a`（Playground）、`5911c8cca`（Redis）。火山方舟复用现有手动目录并开放自动更新检查。Playground 仅规范化中继上下文中的真实 `/pg/` 路径，鉴权和日志仍能读取请求原址。

## Alternatives considered

全局放宽订阅差额操作会同时放宽发送前的准入检查。整支移植上游会引入另一套前端、插件和流扫描器，并冲突于本地企业付款与 Messages 交付逻辑。

SQLite 将区间条件直接与排序合用时，3 万行样本的普通轮询仍扫描全表，超时清理选择提交时间索引。候选 ID 子查询在这两个入口均命中状态索引。

## Verification

订阅回归覆盖封顶、下一次预扣切换套餐、Realtime 拒绝超额及异步差额。SSE 回归解析真实处理器输出，检查工具参数、重复结束帧、候选截断、用量及纯元数据首响应。Redis 用例区分请求取消、超时与服务端错误。浏览器回归覆盖已保存和新建渠道的手动模型列表。

SQLite 3.50、MySQL 8.0 与 PostgreSQL 15 上验证历史空状态、未知状态、99% 与 100% 进度及超时边界。在 3 万行样本上，SQLite 候选 ID 子查询使用三个状态索引区间，MySQL 使用范围扫描，PostgreSQL 使用 BitmapOr。

## Consequences

实际用量可能超过订阅承担额度，两者在对账时分别读取。首响应耗时与历史版本的对比需考虑旧口径曾计入元数据帧。已有状态索引满足本次查询，无需新增索引或迁移数据。
