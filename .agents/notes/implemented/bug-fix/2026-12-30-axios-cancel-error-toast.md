# Agent Note: 忽略客户端主动取消的请求错误提示与带取消信号 GET 隔离

Status: implemented

## Problem

在控制台切换页面（例如从「个人总览」点击侧栏进入「账户管理」）或刷新加载中的面板时，卸载或重查会通过 `AbortController.abort()` 中止在途 Axios 请求，Axios 抛出 `CanceledError`（`code: 'ERR_CANCELED'`、`name: 'CanceledError'`、`message: 'canceled'`）。旧实现存在三层缺口：

1. [apiCore.js](../../../../web/src/helpers/apiCore.js) 响应错误拦截器未排除取消错误，只要调用方未传 `skipErrorHandler: true`（如[个人总览](../../../../web/src/pages/PersonalOverview/index.jsx)与[调用日历](../../../../web/src/components/dashboard/UsageCalendar.jsx)），就会触发全局 `showError(error)`；且 `CancelToken` 取消产生的 `CanceledError` 不携带 `error.config`，会导致全局加载计数 `globalLoading.pending` 泄漏。
2. [toast.jsx](../../../../web/src/helpers/toast.jsx) 与 [utils.jsx](../../../../web/src/helpers/utils.jsx) 的 `showError` 未忽略取消错误，因 `CanceledError.name !== 'AxiosError'` 直接进入 `错误：{{message}}`，弹出「错误：canceled」；且 `AxiosError` 无响应体时直接访问 `error.response.status` 存在空指针风险。
3. `apiCore.js` 的在途 GET 合并（`inFlightGetRequests`）未排除带 `signal` 或 `cancelToken` 的请求。调用方未传 `disableDuplicate: true`（如账户管理中的 [OpenRouterAccountDashboard.jsx](../../../../web/src/pages/UpstreamAccounts/components/OpenRouterAccountDashboard.jsx) 或单行渠道测试）时，同步 `abort()` 早于 `.finally()` 清理缓存，紧邻重试或并发请求会复用已中止的 Promise，导致未取消的新请求误报 `canceled`。

## Decision

1. [requestCancel.js](../../../../web/src/helpers/requestCancel.js) 提供零依赖纯函数 `isRequestCanceled(error)`，按 Axios 取消标记（`__CANCEL__ === true`、`code === 'ERR_CANCELED'`、`name === 'CanceledError'`）与 Fetch `AbortError` 统一判定客户端取消，避免 `toast.jsx` / `utils.jsx` 引入 `axios` 破坏分包边界。
2. [apiCore.js](../../../../web/src/helpers/apiCore.js) 响应错误拦截器在释放全局加载计数后，若满足 `axios.isCancel(error) || isRequestCanceled(error) || error?.config?.skipErrorHandler` 直接返回 `Promise.reject(error)`，不再调用 `showError`。`markGlobalLoadingStarted` 在请求已提前取消（`config.cancelToken?.reason || config.signal?.aborted`）时不递增计数，对在途 `cancelToken`（通过 `subscribe`/`unsubscribe`，兜底 `promise.then().cancel()`）和 `signal` 注册收尾回调，并在正常完成、失败或任一取消来源触发时统一解除所有监听，既避免 `CancelToken` 缺失 `error.config` 导致进度条计数泄漏，也避免长期复用 Token 残留监听。`patchAPIInstance` 对携带 `signal` 或 `cancelToken` 的 GET 请求跳过 `inFlightGetRequests` 合并，防止单个取消信号污染同 URL 的其他请求或紧邻重试。
3. [toast.jsx](../../../../web/src/helpers/toast.jsx) 与 [utils.jsx](../../../../web/src/helpers/utils.jsx) 的 `showError` 入口静默忽略 `isRequestCanceled(error)`，并将 `error.response.status` 改为可选链 `error.response?.status`，保证无响应体的网络/超时 `AxiosError` 正常提示而不抛 `TypeError`。
4. [PersonalOverview/index.jsx](../../../../web/src/pages/PersonalOverview/index.jsx) 与 [UsageCalendar.jsx](../../../../web/src/components/dashboard/UsageCalendar.jsx) 保持不设 `skipErrorHandler: true`，依赖全局取消过滤抑制切页中止弹窗，同时保留会话过期（HTTP 401）时的清缓存与跳登录页行为。[OpenRouterAccountDashboard.jsx](../../../../web/src/pages/UpstreamAccounts/components/OpenRouterAccountDashboard.jsx) 与 [useChannelsData.jsx](../../../../web/src/hooks/channels/useChannelsData.jsx) 在带 `signal` 请求上显式传 `disableDuplicate: true` 并过滤 `isRequestCanceled(error)`。

## Alternatives considered

- 在「个人总览」和「调用日历」额外传 `skipErrorHandler: true`：虽然可避免切页取消与 503 双重提示，但会同时跳过 `toast.jsx` 中 HTTP 401 的登录过期清理与跳 `/login?expired=true` 逻辑，导致会话在页内过期时失去自动登出跳转；因此放弃该做法，统一由全局拦截器精确排除取消错误。
- 在 `showError` 中按字符串匹配 `error.message === 'canceled'`：可能误吞后端或业务逻辑返回的同名文本；按取消错误对象结构字段判断更准确且不误伤正常错误。

## Consequences

- 收益：客户端主动取消请求（切页卸载、重复刷新、React StrictMode 双挂载）不再触发「错误：canceled」Toast 或污染同 URL 的并发/重试请求，`AbortController` 与 `CancelToken` 提前/在途取消均能保持全局进度条计数归零；真实 HTTP/网络错误（含个人总览/调用日历的 401 过期跳登录、429、500、无响应网络错误）维持原有提示与跳转行为。
- 代价：带 `signal` 或 `cancelToken` 的 GET 请求不再参与同 URL 在途去重，并发控制由调用方自身的取消信号或请求序号负责；普通 GET 去重行为不变。

## Verification

- 单元测试：[api-cancel.test.mjs](../../../../web/scripts/api-cancel.test.mjs) 覆盖 `isRequestCanceled`、`AbortController`（在途与提前取消）与 `CancelToken`（提前与在途取消）的拦截过滤及全局进度计数归零、HTTP 500 提示与 HTTP 401 清用户并跳 `/login?expired=true`、带 `signal`/`cancelToken` 的 GET 去重隔离与普通 GET 保留去重，以及 `toast.jsx`/`utils.jsx` 的 `showError` 行为；与 [api-language.test.mjs](../../../../web/scripts/api-language.test.mjs)、[personal-overview.test.jsx](../../../../web/scripts/personal-overview.test.jsx)、[usage-calendar.test.jsx](../../../../web/scripts/usage-calendar.test.jsx) 一并执行通过。
- 浏览器回归：[navigation-cancel-toast.browser.mjs](../../../../web/scripts/navigation-cancel-toast.browser.mjs) 在 `React.StrictMode` 下验证：① 点击侧栏「账户管理」前捕获个人总览与调用日历仍在途的 `month`/`tokens`/`activity` 具体请求对象，点击后逐一确认三者均以 `net::ERR_ABORTED` 中止且零 Toast；② 切入「账户管理 → OpenRouter」捕获仍在途的 finance 请求对象，切离页签确认该具体请求以 `net::ERR_ABORTED` 中止，切回后数据正常渲染且零 Toast / 零错误横幅；③ 个人总览收到 HTTP 401 时清空 `localStorage.user` 并跳转 `/login?expired=true`。同步回归 [personal-overview.browser.mjs](../../../../web/scripts/personal-overview.browser.mjs) 与 [usage-calendar.browser.mjs](../../../../web/scripts/usage-calendar.browser.mjs)。
- 静态与构建校验：`make verify-notes`、ESLint、Prettier、前端生产构建（`vite build`）。未做真实生产后端全量端到端点击。
