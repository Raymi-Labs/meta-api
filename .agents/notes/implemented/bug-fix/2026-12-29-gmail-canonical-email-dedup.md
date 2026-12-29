# Agent Note: Gmail 邮箱别名限制与注册查重

Status: implemented

## Problem

启用邮箱别名限制会拦截用户名带点的正常邮箱。直接放开点号后，同一 Gmail 可以用不同写法注册多个账号并重复领取新用户额度。仅在发码时查重也有遗漏。两份验证码可能都在首次注册前发出，OAuth 首次建号还会直接写入提供方返回的邮箱。

个人设置还有两个相关问题。发码查重会把改绑者本人判为冲突，提交却允许本人换一种写法。绑定使用整行资料更新会执行付费额度失效逻辑，并可能把并发扣费前的余额写回缓存。

## Decision

[邮箱处理](../../../../common/email_address.go)只对 gmail.com 和 googlemail.com 去除用户名中的点及历史加号后缀，统一为小写 gmail.com 地址。[验证码限流](../../../../middleware/email-verification-rate-limit.go)始终以该收件箱统计邮箱和 IP 加邮箱的请求数，避免反复向一个收件箱发信。其他域名保留点号差异，域名白名单按输入域名单独检查。

启用 EmailAliasRestrictionEnabled 时，[发码](../../../../controller/misc.go)、[密码注册与绑定](../../../../controller/user.go)允许合法点号，拒绝加号别名。[OAuth](../../../../controller/oauth.go)先按第三方 ID 查找老账号，只有新建 Gmail 账号时才应用 Gmail 别名限制与查重。冲突时引导用户先登录已有账号再显式绑定。没有邮箱的第三方登录沿用原有流程。关闭别名限制时，密码注册和绑定恢复完整邮箱查重。

[用户模型](../../../../model/user.go)查询包含软删除账号。数据库通过 LOWER、TRIM、REPLACE 与转义后的 LIKE 筛选候选地址，Go 再按完整域名和规范化结果复核，避免点号相似域名和 MySQL 排序规则误判。查询错误时拒绝发码或写入。注册、绑定和 OAuth 建号共用进程内分片锁，从查重一直持有到写入完成。验证码仍绑定实际发信地址，提交时原子消费。发信失败仅清理本次生成的验证码。登录和找回密码仍遵守[完整地址精确匹配](./2026-11-29-upstream-auth-relay-corrections.md)。

[个人设置](../../../../web/src/components/settings/PersonalSetting.jsx)使用 purpose=bind 发码，服务端按会话排除本人，忽略客户端提供的账号编号。绑定提交须有登录会话、匹配的 New-Api-User 请求头和有效验证码。数据库只更新启用中账号的 email 列，Redis 仅更新已有用户缓存的 Email 字段。页面在发码成功后才开始倒计时，失败后重新获取人机验证凭据。[接口说明](../../../../docs/openapi/api.json)保留旧 GET 入口，推荐 POST 以免验证码写入 URL。

## Alternatives considered

- 关闭别名限制能立即放行点号，同时也让加号别名和 Gmail 插点变体各自获得注册资格。
- 新增规范化邮箱列和唯一索引能支持多节点并发写入，但历史账号可能共用同一收件箱，须先确定存量冲突的处理办法。此次保留原地址和已有账号，无需回填。
- 按规范化邮箱自动关联 OAuth 或找回密码可以省去用户记住原写法的步骤，却会把第三方邮箱声明当作账号身份证明，也无法区分存量重复账号。

## Verification

修复前在隔离测试中复现本人换点号写法被拒和同一 Gmail 经不同第三方 ID 重复建号。[控制器测试](../../../../controller/email_verification_alias_test.go)覆盖并发注册、验证码重放、绑定权限、发信或查询失败、内置与自定义 OAuth 冲突。[找回密码测试](../../../../controller/password_reset_security_test.go)验证仅向完整地址对应的账号发信。两轮定向竞态测试通过。

[数据库测试](../../../../model/user_email_identity_test.go)默认使用 SQLite，EMAIL_IDENTITY_TEST_DSN 可指向独立空库。SQLite、MySQL 5.7 和 8.0、PostgreSQL 16 验证软删除、相似地址、历史别名、原地址重复提交和付费额度保持不变。Redis 模拟测试覆盖缓存余额和频控。[个人设置浏览器回归](../../../../web/scripts/personal-settings.browser.mjs)模拟人机验证和接口，验证限流后再次获取验证码、提交和刷新显示，不向外部邮箱发信。

## Consequences

用户保留原邮箱点号，历史账号不会合并。自建客户端需要同步绑定请求头。单进程锁无法保证多实例并发写入的唯一性，切换多活前需重访数据库约束。MySQL 8.0 的注册查重执行计划显示扫描邮箱覆盖索引，数据量增加时需按查重耗时评估可索引的规范化列。
