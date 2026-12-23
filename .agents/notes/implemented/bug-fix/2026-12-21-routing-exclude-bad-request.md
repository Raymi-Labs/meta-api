# Agent Note: 健康统计排除 400 请求拒绝

Status: implemented

## Problem

同一份不兼容的请求会被不同渠道拒绝。普通上游 400 经通用分类落到未归因失败，在五分钟内三次失败且无成功时就能触发线路避让。精确型号测试收到一次这种响应也会压过近期成功。尝试、影子决策和分组统计在落库时已经失去原始状态，页面无法可靠地拆分这些失败。

## Existing capabilities and impact

[智能路由](../../../../web/src/pages/SmartRouting/RouteInsightTab.jsx)的线路、影子对照和分组概览通过[管理员接口](../../../../controller/route_insight.go)读取不同聚合。分组概览的[最近一小时](2026-12-23-smart-routing-rolling-hour.md)使用分钟汇总，长窗口使用半小时汇总，模型详情、模型对比和令牌选组通过[登录健康接口](../../../../pkg/group_health/query.go)读取授权范围内的小时汇总。两者复用同一采集器，保留各自的访问范围和采样窗口。

## Decision

在健康采集阶段识别 400，逐次尝试、实测、影子对照都跳过该次尝试。只出现 400 的请求不计入影子交付率。分组概览与登录用户的分组健康复用同一排除逻辑，同组重试保留成功或已发生的其他故障。调用日志仍保留原始错误分类，计费与重试策略均保持。

[健康分类](../../../../pkg/group_health/request.go)优先使用原始上游错误状态。上游 400 即使被映射为 502 也排除，反向映射的 429、5xx 仍计故障。没有上游错误状态时取本地或流内事件的错误状态。已确认的历史签名拒绝沿用可信 400 分类。

[请求跟踪](../../../../controller/route_insight_relay.go)在计数和记录影子分歧前跳过 400。[逐次采集](../../../../pkg/route_insight/attempt.go)也跳过同类测试，[渠道测试](../../../../controller/channel-test.go)不向展示历史分发该次结果。分组侧复用已有排除计数，界面使用 `excluded_count`，兼容历史字段 `excluded_user_error_count`。两字段均包含排除的 400，不能据此归责用户。

## Related notes

- 部分收窄[结果不明计失败](../bug-fix/2026-11-07-route-health-counts-unknown.md)、[逐次尝试和影子对照](../feature/2026-11-06-route-attempt-telemetry-shadow.md)的采样范围。无状态码的断流仍参与[有序选路](../feature/2026-11-07-ordered-health-routing.md)。
- [低样本恢复](../bug-fix/2026-11-20-routing-health-recovery.md)及[测试补样](../bug-fix/2026-10-31-uptime-channel-probe-history.md)保留两个测试范围，排除 400 的测试结果。
- [分组结果归因](../bug-fix/2026-10-22-group-health-outcome-accounting.md)与[管理端概览](../simplification/2026-11-07-group-monitor-into-smart-routing.md)保留请求折叠、可见性和既有排除计数。[历史签名拒绝](../bug-fix/2026-12-08-thinking-signature-status.md)继续使用可信的解析标识。
- 其余命中的额度归因、首字延迟、会话绑定、模型目录、告警与已撤回的托管路由方案没有被替代。没有重叠的待实施提案。

## Alternatives considered

- 只排除已知参数名可以保留部分渠道配置故障，但渠道会省略错误码并改写文案，同一错误会因转发链不同而影响不同线路。
- 在全局错误分类中把 400 归为用户错误能减少分支，但会改变使用日志和其他依赖错误归因的业务。统计排除无需推断责任。
- 只改线路表的成功率计算能保留明细，后台快照、影子交付率和分组展示仍会计入相同拒绝。

## Consequences

普通请求拒绝不再触发集中失败或覆盖已有的测试结论。渠道配置错误也可能表现为 400，排查时需要看调用失败日志。旧聚合不含状态码，不回填、不清表，旧样本在各自查询窗口内继续有效。

## Verification

- [转发集成测试](../../../../controller/route_insight_relay_test.go)连续模拟三次 Claude 400，核对原响应、三条失败日志、空线路和影子报告、管理员与登录用户的排除次数及空成功率。混合重试独立核对有效尝试、交付和分歧。
- [线路测试](../../../../pkg/route_insight/route_insight_test.go)、[分组测试](../../../../pkg/group_health/request_classification_test.go)和[探测测试](../../../../controller/channel_health_probe_test.go)覆盖原始状态和映射、流内事件、重试折叠、真实失败、仅有 400 的线路及两种探测范围。
- Go 全量测试、相关竞态检查和静态检查通过。前端健康组件、使用日志查询、语言资源、主站与文档构建通过。在 1440 和 390 像素宽度下，使用本地构建和模拟接口验证仅排除、混合、旧字段、失败提示及刷新恢复。后端集成使用 SQLite 和模拟上游，未对生产发起测试请求。
