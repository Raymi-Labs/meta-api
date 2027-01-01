# Agent Note: 原厂定价正文缺失与同型号歧义

Status: implemented

## Problem

火山方舟公开价格页可返回只含前端数据的 HTML 而无价格表。官网声明的 Markdown 版本使用转义连字符、空首列续行和多行表头。只按原 HTML 解析会漏价。相反，直接在整页搜金额会混入按秒示例和其它套餐。Google 同型号冲突的标准表不应由文档顺序决定胜者。

## Existing capabilities and impact

[定向补价](../../implemented/feature/2026-12-30-official-price-backfill.md)和[自动同步](../../implemented/feature/2026-10-31-official-pricing-sync.md)共享[公开文档获取](../../../../controller/model_public_metadata.go)。[Seedance](../../implemented/bug-fix/2026-11-12-seedance-official-metadata.md)限定版本和计量单位；[Google](../../implemented/bug-fix/2026-11-15-gemini-pricing-migration.md)只读取标准价。两者不改变实际售卖或结算。

## Decision

复用同一批次内的按网址去重。火山网页只有外壳且指向确定的同站导出时读固定 Markdown 地址，保留网页作为来源，准确限定表格与续行。拒绝冲突或不完整的正式价。保持原有人工值、权限和原厂来源边界。

## Alternatives considered

渲染整站引入浏览器依赖；直接按任意页面链接取价扩大出站范围；按表格出现顺序取首个或最后一个会让不同报价相互覆盖。

## Consequences

[火山价目表](../../../../controller/model_cny_reference.go)只在首个请求成功、页面没有表格且声明固定官网 Markdown 版本时补读一次，同批次共用解析结果。解析常规在线和视频 token 计费单价，按原型号连续读取，拒绝跨表拼接、按秒算例和缺少的档位。仍用网页作为展示来源。[Google 标准档](../../../../controller/model_public_pricing.go)的重复表和重复价格字段（包括空值）按型号拒绝，保留其它型号。缺乏依据时不从其它版本借价，文档变化仍可能造成缺项。

## Verification

- [解析与接口回归](../../../../controller/model_price_backfill_test.go)及定向竞态检查覆盖重复表、币种、缺档、续行、共享抓取、来源限定、人工零价、权限和并发编辑。2027-01-02 使用当次获取的火山 HTML 和 Markdown、DeepSeek 原文在本地模拟响应并检查公开投影：两个网页工具、Seed 2.1 Pro 及五个 Seedance 2.x 型号产生有效档位，两款未列出的 1.0 型号不生成价格。Google 现场访问超时，Google 和 OpenAI 按样本回归，不作实时验价结论。
- [管理浏览器回归](../../../../web/scripts/model-price-backfill.browser.mjs)以本地生产构建和模拟数据验证缺价筛选、选中第二页两条、取消不写、确认后的最后一页回退、重置及只读角色无补价操作。未连接生产数据库或修改实际扣费。数据库边界使用 SQLite，MySQL、PostgreSQL 实例未配置。
