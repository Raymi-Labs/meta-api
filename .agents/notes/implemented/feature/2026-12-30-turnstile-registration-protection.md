# Agent Note: 注册与防刷入口的 Cloudflare Turnstile 加固

Status: implemented

## Problem

线上出现疑似批量注册小号行为。核查代码与线上公开 `/api/status` 发现，站点已内置 Cloudflare Turnstile 并存有 Site Key，但总开关处于关闭状态；即使直接打开开关，仍有四处实际缺口：

1. 标准 OAuth（Google/GitHub 等）与微信认证完全绕过 Turnstile，且 OAuth/微信首次建号不经过同 IP 与同 `/24` 注册风控（`enforceUserRegisterRisk`）；此外，cookie session 保存的 `oauth_state` 在服务端没有单次消费证明，脚本保留 cookie 即可重复回放同一个 `state`。
2. `POST /api/user/login` 强绑定同一 Turnstile 开关，打开后会拦截日常账号密码登录；同时 [LoginForm.jsx](../../../../web/src/components/auth/LoginForm.jsx) 与 [PasswordResetForm.jsx](../../../../web/src/components/auth/PasswordResetForm.jsx) 失败后不会重置 Turnstile widget，一次错误后二次提交会因一次性 token 已消费而失败。
3. [turnstile-check.go](../../../../middleware/turnstile-check.go) 调 Cloudflare `siteverify` 没有超时控制、未加锁读取全局配置并直接将底层错误返回给匿名调用方；[option.go](../../../../controller/option.go) 开启开关时未检查 `TurnstileSecretKey` 非空，且 `GET /api/option/` 隐藏了公开的 `TurnstileSiteKey`。
4. 主站 `meta-api.com`、`meta-api.vip`、`cn.meta-api.vip` 采用灰云直连跳板承载国内与长流式流量，不能通过全站切 Cloudflare 橙云替代应用内人机校验。

## Decision

在保持灰云直连架构、日常密码登录零摩擦及已登录用户 OAuth 绑定不受影响的前提下，补齐并加固应用内 Cloudflare Turnstile 与注册风控闭环：

1. **后端 Turnstile 中间件（[turnstile-check.go](../../../../middleware/turnstile-check.go)）**
   - 在 `common.OptionMapRWMutex.RLock()` 下读取 `TurnstileCheckEnabled` 与去空白后的 `TurnstileSecretKey`；已启用但密钥为空时默认拒绝（fail-closed）。
   - 使用带 8 秒超时的独立 `http.Client` 与请求上下文调用 Cloudflare `siteverify`；网络错误、非 200 状态或 JSON 解析失败仅记服务端日志，向客户端返回通用可用性提示；校验失败时记录客户端 IP、`hostname` 与 `error-codes`（不记录密钥和 token）用于核查 Cloudflare 域名白名单。
   - 新增 `OAuthStateTurnstileCheck()`：仅当会话存在启用中的登录用户（有效 `id`、`username`、`UserStatusEnabled`）时标记 `oauth_state_mode=bind` 并豁免 Turnstile；匿名、封禁或申诉会话均按匿名认证流程执行 Turnstile 校验并标记 `oauth_state_mode=auth` 与 `turnstile_verified=true`。
2. **路由边界、OAuth 单次证明与注册风控（[api-router.go](../../../../router/api-router.go)、[oauth.go](../../../../controller/oauth.go)、[oauth_turnstile_state.go](../../../../controller/oauth_turnstile_state.go)、[wechat.go](../../../../controller/wechat.go)）**
   - Turnstile 覆盖 `GET /api/verification`、`POST /api/user/register`、`GET /api/reset_password`、`GET /api/oauth/state`（匿名）、`GET /api/oauth/wechat` 与 `POST /api/user/checkin`；`POST /api/user/login` 移除 `TurnstileCheck()`，保留 `CriticalRateLimit()` 与匿名请求体上限。
   - `oauth_state` 使用 `crypto/rand` 生成 24 字符 URL-safe 随机值。匿名请求通过 Turnstile 时，服务端在 Redis（`SET` 10 分钟 TTL，原子 `DEL` 消费；未启用 Redis 时使用进程内存储，达到 10000 条时先清理过期记录，仍满则拒绝签发。Redis 写入失败后用全新的随机值回退到内存，避免超时但实际已写入时出现两份可消费的凭据）登记单次消费证明。
   - `HandleOAuth` 使用常量时间比对校验 `oauth_state`，严格隔离 `bind` 与 `auth` 模式（`mode=bind` 不能用于匿名回调，绑定回调要求 `mode=bind`、有效会话及发起用户一致，禁止将另一标签页发起的匿名登录转为绑定）；匿名回调在 `TurnstileCheckEnabled` 开启时须在调用 `ExchangeToken` 前原子消费单次证明，阻止 cookie 重放与并发竞态。
   - `findOrCreateOAuthUser` 与 `WeChatAuth` 仅在确认创建新账号时接入 `enforceUserRegisterRisk`；已绑定老用户登录直接放行。
3. **后台配置校验与回显（[option.go](../../../../controller/option.go)、[model/option.go](../../../../model/option.go)、[SystemSetting.jsx](../../../../web/src/components/settings/SystemSetting.jsx)）**
   - 保存与加载 `TurnstileSiteKey`/`TurnstileSecretKey` 统一去除首尾空白；开启 `TurnstileCheckEnabled` 要求两项均非空，已开启状态下禁止清空任意一项。
   - 将公开的 `TurnstileSiteKey` 加入 `isVisiblePublicKeyOption`，Root 在系统设置可回显当前 Site Key，`TurnstileSecretKey` 继续不向前端下发。
4. **前端认证表单与 OAuth 发起（[oauthTurnstile.js](../../../../web/src/helpers/oauthTurnstile.js)、[api.js](../../../../web/src/helpers/api.js)、[LoginForm.jsx](../../../../web/src/components/auth/LoginForm.jsx)、[RegisterForm.jsx](../../../../web/src/components/auth/RegisterForm.jsx)、[PasswordResetForm.jsx](../../../../web/src/components/auth/PasswordResetForm.jsx)）**
   - `buildOAuthStatePath` 与 `getOAuthState`/`prepareOAuthState` 透传编码后的 `turnstile` 参数并返回是否成功发起跳转。
   - `LoginForm` 密码登录不检查、不发送 `turnstile`；仅存在可建号的 OAuth/微信入口时显示 Turnstile。验证框与注册页位置一致，位于协议勾选区下方、「继续」按钮上方。点击 OAuth/微信前校验 token，失败或弹窗发起后恢复按钮状态并重置 widget。与[认证同屏表单与独立协议确认](./2026-10-25-auth-form-layout.md)互链保留同屏排版与独立协议确认约束；[Gmail 邮箱别名限制与注册查重](../bug-fix/2026-12-29-gmail-canonical-email-dedup.md)的邮箱查重与个人改绑流程保持不变。
   - `RegisterForm` 所有 OAuth 与微信入口补齐 Turnstile 校验、透传和重置。
   - `PasswordResetForm` 接入 `StatusContext`（保留 `localStorage` 回退）、以 `params` 安全编码邮箱与 `turnstile`、仅发送成功后启动 30 秒倒计时，并在 `finally` 中重置 widget 与 loading 状态。

## Alternatives considered

- **将 `meta-api.com` 全站切 Cloudflare 橙云并配置 WAF 托管质询** — 边缘层无需改业务代码即可拦截异常流量，但 `meta-api.com`、`meta-api.vip`、`cn.meta-api.vip` 依赖 `scripts/relay-dns-failover` 维持 `proxied=false` 的灰云直连以兼顾国内链路并规避 CF 100 秒长流式 524 超时，全站切橙云与既有线路架构冲突，故未采用。
- **保留日常密码登录的 Turnstile 校验** — 改动面更小，但会增加存量用户每次密码登录的交互摩擦并阻塞基于密码的自动化脚本登录，且用户明确要求重点拦截注册与防刷入口、放行日常密码登录。
- **仅在前端对 OAuth 按钮加 Turnstile 校验，不在服务端维护单次状态证明** — 无需 Redis/内存状态管理，但 `gin-contrib/sessions/cookie` 为无状态签名 cookie，脚本通过一次人机验证后保留 cookie 即可无限重放同一 `oauth_state` 批量建号，因此必须增加服务端原子单次消费。

## Verification

- 后端竞态与单元测试：
  - `go test -race -count=1 ./middleware/... ./router/...` 全量通过，覆盖空密钥默认拒绝、8 秒超时与非 200 脱敏、失败日志记录、`OAuthStateTurnstileCheck` 匿名拦截/活跃会话豁免/封禁与申诉会话拦截，以及真实 `SetApiRouter` 路由下 5 个受保护入口拦截与 `POST /api/user/login` 豁免。
  - `go test -count=1 ./controller/...` 全量通过，以及定向竞态测试覆盖 Redis 单次消费、到期、写入失败回退、跨会话绑定隔离及 8 路并发 cookie 重放仅允许 1 次消费且阻断上游 `ExchangeToken`、`mode=bind` 跨流隔离、OAuth 与微信新建账号触发同 IP 风控而老用户登录放行、以及 `TurnstileSiteKey`/`TurnstileSecretKey` 开关校验与可见性隔离。
  - `go test -count=1 ./model -run 'Test.*User|Test.*Option'` 与 `go vet ./middleware/... ./controller/... ./router/... ./model/...` 通过。
- 前端与真实浏览器验收：
  - `bun test scripts/turnstile-auth.test.mjs`、`bun run test:auth-consent`、`bun run test:auth-redirect`、`node --test scripts/canonical-login.test.mjs`、`bun run check:language-resources`（36/36 全语言资源校验）、`eslint`、`prettier --check` 与 `vite build` 全部通过。
  - Headless Chrome 执行 `node scripts/turnstile-auth.browser.mjs`：在 1280px 和 375px 宽度下核对 `/login` 的隐私政策、验证框和「继续」按钮从上到下排列且互不遮挡。密码登录在 Turnstile 未完成时仍能提交且不携带验证令牌，而 GitHub OAuth 必须等待 Turnstile 并在失败后重置 widget 与按钮；`/register` 验证 OAuth（含邀请码）、发验证码与注册提交依次消费并重置 3 轮 token；`/reset` 验证失败不误锁 30 秒倒计时、自动重置后二次提交成功并启动倒计时。
  - Headless Chrome 执行 `node scripts/personal-settings.browser.mjs` 通过，确认已登录用户改绑邮箱的 Turnstile 与限流重试无回归。
- 接口与笔记校验：`docs/openapi/api.json` JSON 校验与 `make verify-notes` 通过。

## Consequences

- **收益**：在不改动灰云直连线路、不影响日常密码登录的前提下，封堵了邮箱注册、发码、找回密码、匿名 OAuth（含 cookie 重放）及微信新建账号的自动化批量注册通道；管理端可核对公开 Site Key 且不会因缺 Secret Key 误开导致全站故障。
- **代价与运维前提**：线上开启 `TurnstileCheckEnabled` 前，运维方必须在 Cloudflare Turnstile 控制台确认当前 Site Key 的允许域名列表已包含统一登录主站 `meta-api.com` 且 Secret Key 有效。先升级应用再开启，回退至旧版前先关闭验证，避免旧版将校验应用于密码登录。生产开关和域名的实际状态以运维核验为准。
- **已知上限与重访条件**：多副本部署若关闭 Redis，OAuth Turnstile 单次证明会回退到单进程内存，跨副本回调会失败（生产需保持 Redis 开启）；同 NAT/办公网出口短时间内超过 2 个新用户同时用 OAuth 首次注册会触发既有 `enforceUserRegisterRisk`（24 小时同 IP 限 2 个），若后续出现明显误伤需统一评估注册风控阈值。
