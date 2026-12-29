# Agent Note: DeepSeek 网页工具的单项渠道测试

Status: implemented

## Problem

渠道模型测试把网页工具的计费名作为聊天模型上送，得到「不支持的模型」。直接把默认测试切到工具又会让巡检、待禁用复核和批量测试产生额外供应商费用。

## Decision

渠道 `GET /api/channel/test/:id?model=…` 根据正式选渠使用的两个环境变量识别虚拟名。命中返回 `success:false`、`test_kind:deepseek_tool_confirmation` 和零次出站，旧客户端不能误判通过。仅模型行的单项按钮可弹出费用确认。相同 URL 的管理员 POST 表达实际调用意图，不能传空模型或借此测试普通推理。后端复核 DeepSeek 渠道类型、已配置模型和唯一的工具映射；测试不读取调用者提供的搜索词、网址、流式设置或端点覆盖。

搜索使用 `DeepSeek`、一条结果，抓取使用 DeepSeek 官方文档首页。测试使用所选渠道的可用密钥，复用正式工具的代理、基址、并发/RPM 准入、响应上限及结果校验。最长 30 秒，不跟随重定向、不重试。只返回测试状态、耗时和安全诊断，不返回上游正文。不给站内用户预扣、结算或记录消费，不把网页响应时间、成功或失败用于推理渠道的启停及健康判断。

批量与标签按跳过统计，巡检、单密钥及多密钥待禁用复核遇到工具不出站、不改变状态。用户令牌测试沿用原有归属、角色、模型和分组校验，之后只提示正确的正式调用路径，不借用管理员免站内扣费的测试。

## Existing notes audit

[独立工具](../feature/2026-12-11-deepseek-web-tools.md)定义正式中继；这里补测试授权。[视频预检](../feature/2026-10-21-video-free-preflight.md)的预检不冒充真实调用原则保留，视频无付费测试。[渠道健康补样](2026-10-31-uptime-channel-probe-history.md)适用于常规推理测试，不扩展网页测试结论到推理模型。其他价格、供应商及历史采集笔记不改变本次接口。

## Alternatives considered

给聊天适配器换 URL 可以少动入口，但仍发送 model/messages、依赖 token usage，且无法区分自动巡检和付费确认。只做本地检查则不能识别上游是否真正支持该接口。

## Consequences

关闭测试窗口时会撤销尚未完成的工具确认，见[渠道测试取消](./2026-12-29-channel-operation-lifecycle.md)。

管理员确认可能发生一次上游计费；已通过仅代表该渠道的该项样本成功，不证明用户令牌获授权或正式结算正确。前后端需一起部署，旧前端不会发出确认 POST。无需改数据库或固定价格。

## Verification

`go test ./common ./middleware ./controller ./router -count=1` 覆盖真实管理路由权限、空名/未配置/冲突别名、密钥选择、满载、响应错误、零站内扣费与正式账单回归。`node web/scripts/deepseek-tool-test.browser.mjs` 使用隔离页面模拟后台，验证取消、单项、别名、批量、标签、手机确认框和普通聊天。`bun web/scripts/video-preflight.test.mjs` 验证成功、失败、预检、跳过四类统计。未对真实供应商发起付费验证。
