# Agent Note: 在模型管理按公开缺项定向补齐官方参考价

Status: implemented

## Problem

新建档已通知主节点同步，参加同步不代表定价解析成功。全量资料动作同时涉及其他展示字段，不应用它代替勾选补价。仅看原始价格 JSON 或本页会漏掉被公开来源规则过滤的记录。

## Existing capability

[目录建档与同步](../../../../controller/model_capability_sync.go)已经在主节点合并建档信号、定期补偿和按来源失败退避。[模型管理](../../../../web/src/hooks/models/useModelsData.jsx)复用现有筛选、厂商标签和勾选栏；[价格投影](../../../../model/public_pricing_metadata.go)是公开判断依据，不读取本站倍率或渠道售价。

## Decision

沿用主节点建档通知、定时刷新、厂家解析、公开投影和资料同步互斥。管理端按公开广场缺价集合先筛选再分页；按管理员所选精确 ID 与型号取价，仅写空价格、对应自动归属与更新时间。保留已有人工值、不同版本、关闭同步、软删和并发编辑；失败项留在筛选结果。按实际单位解析，独立网页工具与模型内置工具分开。

`GET /api/models/` 和 `/search` 的 `missing_official_price=true` 将未登录访客的广场可见型号投影与后台精确档案按原样 ID 取交集，因来源限制未公开的记录也算缺项；已有人工表即使被过滤也不覆盖。没有精确档案的大小写别名、规则覆盖、软删除记录不通过此入口补建。失败不是永久状态，下一次成功并刷新缓存即离开列表。全选限本页，切换查询时清空旧选择，最后一页清空时回退。

`POST /api/models/fill_official_prices` 要求 model.manage；1–100 对 ID 和模型名，校验当前公开范围及启用状态，抓取前读快照，写入时复核。仅使用厂家公开文档，不请求带凭证的模型清单或社区资料；返回更新、待核实和跳过数，不回传厂家原始错误。CTA 与资料同步复用互斥，后者仍保留原行为。未请求新建权限或调整同步周期。

OpenAI 新版标准卡按明确整单门槛和 30 分钟/12 小时缓存写入四档解析；Google 图像和文本各按实际 token 模态取值，不把每张估算当作 token 单价。DeepSeek Search / Fetch 独立 API 按千次成功请求折算单次。火山常规推理单独识别缓存存储列，不拿批量价；Seedance 保留分辨率、输入有无视频和视频 token 单位，拒绝缺档、条件变化、重复或错误单位，2.5 Flash 不推断能力。

[定价文档兼容](../bug-fix/2027-01-02-price-sheet-format.md)补充火山固定 Markdown 来源、共享表格解析和 Google 重复标准价拒绝；沿用本篇筛选和写入边界。

## Existing notes audit

[官方同步](../../implemented/feature/2026-10-31-official-pricing-sync.md)仍管理全量来源和所有权；[缺价](../../implemented/bug-fix/2026-11-15-official-price-gaps.md)与[厂家来源](../../implemented/bug-fix/2026-11-01-manufacturer-official-pricing.md)继续负责公开语义；[Seedance](../../implemented/bug-fix/2026-11-12-seedance-official-metadata.md)扩展新版表格；[网页工具](../../implemented/feature/2026-12-11-deepseek-web-tools.md)仅定义工具调用与实际结算。本站销售价和渠道策略与此无关。

## Alternatives considered

不另建队列和定时任务，避免重复抓取及失效状态；不直接将实际售价、相似型号或上游聚合价当作厂家报价。全量同步有建档及资料变更副作用，不能用作定向补价。

## Verification

2026-12-30：controller、model、router 三包通过，覆盖公开分组过滤、仅选中、已有零价、关闭同步、并发编辑、缺一来源重试、只读权限拒绝、列表和搜索。DeepSeek 与火山 7 个型号用当天官网下载的 HTML 验证，OpenAI 与 Google 3 个用浏览器核对的可见标准档构造夹具。隔离 SQLite 的 10 项写入、公开投影及前端可展示检查通过，未使用生产数据库；未配置 MySQL 和 PostgreSQL 测试实例。前端 8 项价格/同步测试、17 语言校验、构建和五页预渲染通过。浏览器合成数据验证 13 项筛为 12 项，第二页全选两条补齐后回到 10 项，重置恢复 13 项，读权限不显示补价入口。

## Consequences

不内置永久价格兜底。厂商拒绝访问、结构变化、身份未核实时继续留空，现有编辑入口可人工维护；人工填价会被自动同步保护。管理列表不是实际销售价缺失告警，也不提供缺档全面性保证。新代码是否已部署及线上价格是否生效另行核对。
