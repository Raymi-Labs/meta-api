# Agent Note: 渠道空分组按前缀归类与编辑器自动刷新

Status: implemented

## Problem

[渠道模型分组](../feature/2026-12-27-channel-model-groups.md)根据启用模型归类，能正确处理多厂商共用分组。但刚创建的 `Claude · awsb` 尚无模型，在渠道列表、渠道编辑和标签编辑中选中 Anthropic 后找不到。页面还会复用打开时的目录，其他标签页新建的分组要刷新页面才能看到。

## Decision

[共享目录](../../../../web/src/hooks/channels/useChannelGroupCatalog.js)在每次打开添加渠道、编辑渠道或编辑标签时刷新一次，加载时保留同一账号的旧选项。请求序号阻止较早的响应覆盖更新后的目录。独立编辑器仍自行读取。

[分组目录](../../../../web/src/components/table/channels/channelModelGroups.js)保留仅含真实模型的视图，另为[列表](../../../../web/src/components/table/channels/ChannelsFilters.jsx)和[渠道与标签选择器](../../../../web/src/components/table/channels/modals/editor/ChannelGroupSection.jsx)合并空组选项。只对[接口确认的空组](./2026-12-30-channel-group-visibility.md)取第一个中点前的名称或整串名称。优先匹配已有厂商，再通过[分类别名](../../../../web/src/helpers/channelCategory.js)匹配已有同义厂商或标准名称，例如 Claude 对应 Anthropic、Gemini 对应 Google。未知前缀只在「全部厂商」下可选。模型分组弹窗的行数和厂商计数仍来自可见模型。

## Alternatives considered

- 要求用户每次清空厂商筛选，容易让人误以为新分组配置没有生效。
- 在每个厂商下列出所有空组，会让 Anthropic 下混入其他厂商的大量测试分组。
- 把空组写入模型视图会让模型分组弹窗出现有计数却没有任何模型的厂商。

## Consequences

新分组可以在编辑器打开后直接选择。每次打开多一次分组请求，失败时可重试并保留已选分组。自定义厂商尚无模型且无法识别前缀时，需先从「全部厂商」选择。保存标签时沿用[仅改分组保留模型](./2026-12-29-channel-group-edit-scope.md)的规则。

## Verification

[分组测试](../../../../web/scripts/channel-model-groups.test.mjs)覆盖名称和别名、跨厂商共享、未知前缀、真实模型优先和旧响应。[浏览器回归](../../../../web/scripts/channel-model-groups.browser.mjs)覆盖编辑器重开、旧响应晚到、快速搜索、标签保存和模型分组计数。
