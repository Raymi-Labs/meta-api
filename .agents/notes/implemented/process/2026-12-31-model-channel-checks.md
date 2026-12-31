# Agent Note: 按模型查找渠道检测方法

Status: implemented

## Problem

同一句“测一下渠道”可能指单次连通、模型协议准入或上次故障的定向复测。单凭渠道号无法得知当前模型，跨会话沿用旧线路和旧命令容易测错对象，也容易把模拟回归或一次成功写成通过准入。

## Existing capabilities and impact

[渠道测试入口](../../../../web/src/hooks/channels/useChannelsData.jsx)通过[受限管理路由](../../../../router/api-router.go)调用[单次测试](../../../../controller/channel-test.go)，按模型和端点生成样本。[中继路由](../../../../router/relay-router.go)处理真实调用，是否经过预期渠道要看[消费日志](../../../../model/log.go)。

检索了模型验收、渠道检测、准入复测、实测脚本和测试清单。[Claude 专用脚本](../testing/2026-12-31-claude-channel-acceptance.md)与 [K3 实测](../testing/2026-09-29-kimi-live-acceptance.md)分别覆盖具体模型，保留各自验收规则。模型健康探测、运营定价与视频预检各有独立用途。现有记录缺少跨模型的选择入口。

Claude 与 K3 的记录只在检测范围选择上与本页部分重叠，已互链。其他命中项与选择检测方法无关，原有实现与决策均保留。

## Decision

[模型渠道检测索引](../../../../docs/channel/model-checks.md)是统一维护入口。[项目指引](../../../../AGENTS.md)、[Claude 指引](../../../../CLAUDE.md)和[功能地图](../../../../docs/FEATURE_MAP.md)都指向该索引。每个条目指向实际工具或分项清单，标明对外调用范围、证据边界和未自动化部分。新脚本、模型与用例差异随对应条目更新。

## Alternatives considered

- 只保留个人会话记忆。对当次问题很快，但在其他客户端、工作树或工具变更后难以查证具体命令。
- 按渠道 ID 固定一套检测。对单模型静态线路很方便，遇到模型映射调整、多模型渠道或同一模型的其他供应商时容易误选。

## Verification

检查三个入口和索引内的相对链接。Claude 的 17 种命令预览与 `make verify-claude-channel-check` 十组回归均通过。K3 的 `TestKimiRetestThreeProtocolsOverLocalHTTP` 覆盖三协议。MiMo 语音脚本用环回模拟服务验证四个模型的调用顺序和产物。GPT‑6.3 Astra 按客户清单核对 25 项，尚无整套脚本。以上验证没有调用付费渠道。

## Consequences

没有明确范围的普通检测先快测，完整准入和故障复测各自匹配对应样本，避免自动扩大费用。调用成本、协议支持和脚本参数变化时需要同步更新索引。索引不保存用户样本、实际密钥或固定渠道映射。
