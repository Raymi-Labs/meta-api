# Agent Note: Claude 渠道准入复测

Status: implemented

## Problem

单次生成成功仍可能伴随思考块丢失、流式事件残缺、计数不一致或续聊缓存重写。新增渠道需要用一致的样本、观察窗口和判定口径复测。只看到客户端返回的用量和期望渠道时，无法确认网关实际走了哪条线路或供应商如何扣款。

## Existing capabilities and impact

[模型测试弹窗](../../../../web/src/components/table/channels/modals/ModelTestModal.jsx)通过[管理路由](../../../../router/api-router.go)调用[单次渠道测试](../../../../controller/channel-test.go)。[公开接口](../../../../router/relay-router.go)提供生成和计数，[鉴权](../../../../middleware/auth.go)限制指定渠道权限，[分发](../../../../middleware/distributor.go)在渠道不可用时可能换路。[消费日志](../../../../model/log.go)记录请求 ID、实际渠道及用量。检索了渠道测试、思考签名、输入计数、缓存亲和与实测脚本。沿用[输入计数和响应头](../feature/2026-12-31-claude-count-tokens-and-relay-headers.md)、[思考签名和错误契约](../feature/2026-12-31-gateway-cache-affinity-signature-switch-and-claude-errors.md)；[Kimi 实测](2026-09-29-kimi-live-acceptance.md)面向另一套接口。现有入口没有跨轮对照和定时验收流程。

与输入计数、签名自愈两项的验收边界部分重叠，已互链。原有思考签名兼容修复、渠道健康度探测和其他模型的实测笔记分别管理协议实现、平台监测和其他模型，均保留。本次没有替代旧决定或改变生产配置。

## Decision

[独立脚本](../../../../scripts/claude-channel-check.py)只依赖 Python 标准库。只访问用户指定的 Messages 入口，复用现有令牌权限。默认预览，显式执行时支持快测、完整清单和按项复测。[使用说明](../../../../docs/channel/claude-channel-check.md)列出 26 项口径。脚本用合成对话比对签名回传与删块对照，定时任务共享全局并发上限，逐请求写入脱敏记录并生成中文汇总。按请求 ID 离线关联使用日志，渠道归属、客户端用量与外部账单分别给出证据边界。保留控制台、鉴权、计费及部署流程。

## Alternatives considered

- 在管理端渠道测试中追加整套用例。入口容易发现，但会让当前一次测试触发长时间等待、多次计费和并发，对直接测试供应商的对照组仍需另一套工具。
- 运行时直接查询生产日志。能实时发现换路，但需要给同一进程管理凭据，还无法覆盖外部渠道。按请求 ID 离线核对能隔离两种权限。

## Consequences

维护者可用同一份脚本对照供应商入口和指定渠道，先筛查再复测单项。默认预览不联网。发出请求后，完整模式最多 235 次，含长输入、并发与约 18 分钟定时观察。时间窗口、模型别名和上游限流可能影响结果。脚本不写入 Key、原始消息、思考或签名。若以后需要自动关联路由，应先提供受限的请求级查询权限，避免共用供应商凭据和管理权限。

## Verification

跨模型选择检测范围见[按模型查找渠道检测方法](../process/2026-12-31-model-channel-checks.md)。

`make verify-claude-channel-check` 在环回 HTTP 服务上运行[回归测试](../../../../scripts/test_claude_channel_check.py)。模拟时钟下完整模式 231 次请求，另为 4 次可能的计数重试预留预算。覆盖预览、CLI 子进程、错误签名被接受、流式截断、缓存未命中、计数偏差、限流、输出脱敏和离线日志核对。Python 3.10、3.11、3.12、3.14、3.15 的编译及测试均通过。没有调用真实付费入口。
