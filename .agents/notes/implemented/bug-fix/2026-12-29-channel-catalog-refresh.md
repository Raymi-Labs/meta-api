# Agent Note: 模型与厂商目录并发刷新

Status: implemented

## Problem

[渠道模型分组](../feature/2026-12-27-channel-model-groups.md)、[模型广场](./2026-11-06-pricing-vendor-visibility.md)和[令牌模型选择](../feature/2026-10-27-token-model-groups.md)分开读取模型与厂商。刷新时另一请求能读到正在构建的切片，竞态检测在模型、厂商和更新时间三处报错。两次读取跨越刷新还可能让同一响应中的厂商编号与模型不匹配。

## Decision

[定价缓存](../../../../model/pricing.go)沿用刷新写锁和一分钟有效期。模型、厂商和端点在局部变量中构建完成后一起发布。读者一次取得一份只读目录。单独获取模型或厂商的原有入口继续可用。

[渠道模型分组](../feature/2026-12-27-channel-model-groups.md)、[模型广场](./2026-11-06-pricing-vendor-visibility.md)和[令牌模型选择](../feature/2026-10-27-token-model-groups.md)从同一版本的模型与厂商信息建立关联。[渠道分组](../../../../controller/group.go)仍按每次请求查询本人渠道及可用分组，[模型广场](../../../../controller/pricing.go)只返回可见模型涉及的厂商与协议。

## Alternatives considered

- 给两个读取函数分别加锁可以消除单次读取竞态，但不能保证两个调用之间没有刷新。
- 让读取者在整个刷新期间等待读锁可以保证一致性，但强制刷新期间已有的有效目录也无法继续提供服务。

## Consequences

未过期的目录在强制刷新时仍可读取，进行中的请求可以使用已经取得的旧目录。新旧两份数据短暂共存。调用方必须保持共享字段只读，不能将用户的权限筛选结果写回。角色规则和常规缓存有效期保持原状。[渠道分组查询](./2026-12-30-channel-group-visibility.md)单独读取当前启用关系，新出现的模型在快照中缺失时会提前刷新。

## Verification

使用隔离 SQLite 数据库并发读取与强制刷新，修复前 Go 竞态检测报告模型、厂商和更新时间三处冲突，相同测试修复后通过。[目录并发回归](../../../../controller/pricing_vendor_visibility_test.go)验证厂商与端点相符，旧目录不会随新目录改变。模型可见性、令牌厂商与[渠道转交](../../../../router/channel_model_groups_test.go)的竞态检测重复五轮通过。
