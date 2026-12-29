# Agent Note: 渠道分组筛选与标签保存范围

Status: implemented

## Problem

同一标签下的渠道可能各自支持不同模型。[标签接口](../../../../controller/channel.go)只拿其中最长的一份模型列表预填，保存分组时把这份列表一并发回会覆盖其他渠道的模型。快速切换编辑对象时，上个渠道的详情也可能落进新表单。清空分组筛选后，旧搜索可能让列表一直处于加载状态。

## Decision

1. [标签编辑器](../../../../web/src/components/table/channels/modals/EditTagModal.jsx)记录模型初始值，只有用户实际修改且结果非空时才提交模型字段。预填响应不覆盖手动输入。[渠道详情](../../../../web/src/components/table/channels/modals/editor/loadChannelDetails.js)只接受当前编辑会话和渠道编号匹配的结果。
2. [渠道页](../../../../web/src/components/table/channels/index.jsx)按账号、分组和相关权限区分页面状态。[列表、搜索和用量](../../../../web/src/hooks/channels/useChannelsData.jsx)共用请求序号，每次查询清空勾选，只接受最新结果。转交后末页变空就回到有效页。测速和余额只更新当前列表仍存在的渠道。
3. [标签汇总](../../../../web/src/components/table/channels/tagAggregationStatus.js)按完整分组名去重，响应时间只对有正数实测值的渠道求算术平均。归属人、状态以及用量视图的搜索条件可能隐藏同标签成员，[操作判断](../../../../web/src/helpers/adminPermissions.js)在这些情况下关闭整组操作，保留有权限的单条操作。
4. [手机端渠道卡片](../../../../web/src/components/table/channels/ChannelsTable.jsx)提供标签展开和批量勾选，复用桌面端的[渠道归属](../feature/2026-12-26-channel-owner-scope.md)判断和选中渠道去重逻辑。重新打开[模型分组](../feature/2026-12-27-channel-model-groups.md)时重新查询当前账号可用目录。

## Alternatives considered

- 删除预填可防止误写，但主动批量编辑模型时需从头选择，且无法直接沿用原有模型草稿。
- 单独修补清空筛选后的加载标记改动较小，却会遗漏并行请求、失败响应和转交后列表缩页的问题。

## Consequences

保存中重复点击、测试中切换渠道及配额部分保存的处理见[测试取消与编辑提交](./2026-12-29-channel-operation-lifecycle.md)。

沿用现有接口和服务端鉴权。页面收到新的权限范围后清空旧列表、弹窗、草稿与选择，因此尚未保存的编辑需要重新输入。重新查询目录增加一次读取。已经被旧版覆盖的模型需要依据原配置核对，客户端无法推断各渠道原有值。

## Verification

[浏览器回归](../../../../web/scripts/channel-model-groups.browser.mjs)模拟接口延迟与失败，覆盖分组清空、标签仅改分组与主动改模型、权限收窄、末页转交、手机展开及跨归属勾选。[权限测试](../../../../web/scripts/admin-permissions.test.mjs)覆盖部分标签，[聚合测试](../../../../web/scripts/tag-aggregation-status.test.mjs)覆盖名称包含、未测速渠道和不同排列次序。后端另跑模型分组、归属与转交的竞态检测。
