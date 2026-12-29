# Agent Note: 渠道测试取消与编辑提交

Status: implemented

## Problem

先打开 A 标签再打开 B，A 的渠道列表迟到会覆盖 B 的测试对象。取消标签测试仍会调用其余渠道。停止 A 批测并启动 B 会让 A 的排队请求恢复，影响 B 的同名模型状态。渠道编辑重复点击能发出两次写入，标签编辑未改也能提交，接口返回失败后看不到原因。

## Decision

[渠道操作](../../../../web/src/hooks/channels/useChannelsData.jsx)分别管理行测试、模型测试和标签测试的取消信号。关闭弹窗、改换标签或因权限改变卸载页面时，中止当前读取，忽略其后到达的结果，停止派发队列中的任务。批测汇总直接使用本轮返回值，视频配置预检和[需确认的工具测试](./2026-12-12-deepseek-tool-channel-test.md)继续单独计数。只有逐个测试模型才有机会确认工具调用。

渠道与标签表单复用[提交保护](../../../../web/src/components/table/channels/modals/editor/useChannelEditorSubmit.js)。提交开始时同步锁定当前表单，直到校验、确认与保存结束。修改权限导致的卸载会让原提交失效。[标签编辑器](../../../../web/src/components/table/channels/modals/EditTagModal.jsx)保留[按改动保存模型](./2026-12-29-channel-group-edit-scope.md)的约定，未修改时跳过请求，仅改共享配额时不写渠道。

## Alternatives considered

- 共用停止标志代码较少，但新测试重置标志会恢复旧任务。仅中断网络连接也无法阻止已进入页面队列的回调。
- 只在按钮添加加载状态能减少连点，仍可能遗漏表单提交和首次渲染前的重复事件。

## Consequences

取消不能撤回供应商已收到的请求。保存过程中不能关闭表单或重复提交。写入失败会显示原因并保留草稿。标签和共享配额仍分两次保存，若第一步成功、第二步失败，页面提示已保存的标签和配额错误，刷新列表并关闭旧表单，防止按旧标签名再次写入。此时需重新打开标签核对配额。

## Verification

[浏览器回归](../../../../web/scripts/channel-model-groups.browser.mjs)模拟迟到的响应、停止后立刻重开、同名模型、权限收窄、表单重复提交、失败重试和部分保存。[工具测试](../../../../web/scripts/deepseek-tool-test.browser.mjs)使用本人渠道测试权限，覆盖单项确认、批量跳过和手机布局。均使用模拟上游。
