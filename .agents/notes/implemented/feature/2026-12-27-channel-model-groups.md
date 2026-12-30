# Agent Note: 渠道运维查看模型厂商与分组

Status: implemented

## Problem

[渠道归属](./2026-12-26-channel-owner-scope.md)已经限制渠道列表。列表和编辑器却按分组名前缀猜厂商，同一分组实际支持多家厂商时会漏掉匹配，刚获授权的运维也难以查到模型分组。此前全站管理员指派单条渠道也必须先开启批量操作。

## Decision

1. [分组接口](../../../../controller/group.go)只在 `GET /api/group/?with_models=true` 且有全站或本人渠道查看权限时附带模型关联。保留配置里的分组名单，包含尚无模型的空组。厂商名和模型来自[同一次目录刷新](../bug-fix/2026-12-29-channel-catalog-refresh.md)，按[当前启用关系](../bug-fix/2026-12-30-channel-group-visibility.md)返回模型名、厂商名、可见关联及可确认的空组。原分组名称和倍率查询的响应保持不变。
2. 沿用[模型广场](../../../../controller/pricing.go)的模型可见规则。全站可读者可查所有已配置分组中可见的模型。本人范围可查账号能看到的模型分组，还可查[本人启用渠道](../../../../model/channel_owner.go)提供的具体模型和分组组合。转交后重新查询时，原归属人不再因旧的定价缓存获得内部关联。一个模型的归属不代表有权查看整个内部组。
3. [渠道页](../../../../web/src/components/table/channels/ChannelsFilters.jsx)提供「模型分组」查询，点分组后使用已有渠道搜索。列表、渠道编辑和标签编辑共享[分组数据](../../../../web/src/hooks/channels/useChannelGroupCatalog.js)。编辑器只过滤候选项，保留其他厂商和历史分组的选择。
4. 仅 Root 或有全站渠道管理权限的账号可从归属人列单条指派。复用批量指派的接口和人员范围，打开弹窗时单独记录目标，避免改动其余勾选渠道。手机端展开、部分标签的可操作范围和仅改分组时的模型保留规则见[筛选与标签保存](../bug-fix/2026-12-29-channel-group-edit-scope.md)。

## Alternatives considered

- 分组名推断无需加载目录，但通用分组可以同时承载多家厂商，改名也不应改变对应关系。
- [令牌分组选择器](./2026-11-07-token-group-multi-picker.md)已有厂商筛选，直接传入所有渠道分组构造令牌会受个人用组授权和令牌分组数量限制。
- 下载完整模型广场数据可以直接复用接口，但渠道页只需模型、厂商和分组，价格、示例及多语言说明会增加载荷。

## Consequences

查询目录不要求已获指派渠道，也不授予查看其他人渠道、调整倍率或修改系统分组的权限。渠道与标签选择器和列表筛选对已确认的空分组按已知前缀归类，打开编辑器时自动刷新共享目录。「模型分组」弹窗只展示真实启用模型，见[空分组归类与自动刷新](../bug-fix/2026-12-30-channel-empty-group-vendor-fallback.md)。目录请求失败时可重试。

## Verification

- [路由测试](../../../../router/channel_model_groups_test.go)覆盖未指派、仅本人只读、公共组、内部组、隐藏及停用模型、转交、撤权、非渠道角色及旧接口兼容。
- [归属查询](../../../../model/channel_owner_test.go)在 SQLite、隔离的 MySQL 5.7 和 8.0、PostgreSQL 15 上检查启用状态和转交。
- [分组单测](../../../../web/scripts/channel-model-groups.test.mjs)覆盖多厂商共享、去重、搜索、空组和旧响应。[浏览器回归](../../../../web/scripts/channel-model-groups.browser.mjs)使用模拟接口验证移动端、失败重试、筛选、跨厂商保存、标签编辑以及单条与批量指派的请求范围。
