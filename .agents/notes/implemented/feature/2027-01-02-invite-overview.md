# Agent Note: 邀请注册页复用官网数据与静态立绘

Status: implemented

## Problem

邀请页需要展示首页统计和两个客户端。截图中的数字会过期，返佣有分档，不能把示例比例当成全站承诺。手机上要能看清人物和注册入口。

## Decision

延续[邀请立绘](../../implemented/feature/2026-10-22-invite-brand-character.md)，本页改为完全静态。沿用[公开首页](../../implemented/feature/2026-12-23-home-metrics.md)的数据、数值格式与下载入口。官网默认首页接口仅在请求邀请展示时附带普通用户的直接邀请比例，不读取邀请码或个人身份，不改结算逻辑。无数据时不影响注册。直邀返佣不是被邀请人的新人奖励。[邀请绑定](../../../../model/invite_binding.go)可能不成立，公开数据也没有个体资格，不在注册前承诺到账。

[邀请注册表单](../../../../web/src/components/auth/RegisterForm.jsx)仅在带邀请码且有快捷注册选项时，把同一组协议与 Turnstile 移到快捷入口下方。已配置的 Google 排在 GitHub 前面，DOM 顺序与键盘顺序相同；不新增认证渠道，不默认同意。邮箱注册仍使用同一组勾选和验证回调。用户名只在本地检查非空和 20 字符上限，唯一性以提交结果为准。背景只复用[首页静态 SVG](../../../../web/src/components/common/WorldMapArt.jsx)，不挂载首页动效。

## Alternatives considered

不套用旧版动画工作区，不固定广告数字，不把用户登录后的私人档位或完整奖励规则拉到公开页。

## Consequences

普通注册、分享横幅与邀请码绑定保持原样。邀请页多一次公开读取。

## Verification

[后端用例](../../../../controller/home_metrics_test.go)覆盖旧版、分档、禁用、非官网、自定义首页和普通请求不带比例。[浏览器用例](../../../../web/scripts/invite-promotion.browser.mjs)以 7.5% 和 257 款验证展示不依赖样图，覆盖窄屏、外语、深色、普通注册、带码提交、OAuth 入口及接口失败。已校验 Google、GitHub 顺序及双协议独立勾选、用户名超长与恢复、普通注册页导航恢复；[Turnstile 浏览器回归](../../../../web/scripts/turnstile-auth.browser.mjs)覆盖带码 OAuth、发码与注册使用和重置验证。使用模拟注册接口，未请求真实验证码或创建账号。
