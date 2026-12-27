# Agent Note: 后台多角色与细粒度权限（Admin RBAC）

Status: implemented

## Problem

原有权限模型仅依赖 `users.role` 的四个静态整型等级（`Guest=0`、`Common=1`、`Admin=10`、`Root=100`），导致所有 `Admin(10)` 账号共享几乎全部后台运维、用户、财务与日志权限（含直接改余额、发兑换码、人工补单、审提现、增删渠道、导出与删除全站历史日志），且 Cookie Session 缓存 `role` 使撤权无法立即生效。团队协作需要支持按岗位自定义后台角色、允许单名员工绑定多个角色并集生效，同时确保权限变更和撤销在多节点与单节点下实时生效。

## Existing capabilities and impact

- **原有角色与鉴权**：[constants.go](../../../common/constants.go) 定义四级整型角色；[auth.go](../../../middleware/auth.go) 提供 `UserAuth` / `AdminAuth` / `RootAuth`；[appeal.go](../../../middleware/appeal.go) 的 `TicketAccountAuth` 针对工单接口复核账号状态。
- **原有前端菜单控制**：[SettingsSidebarModulesAdmin.jsx](../../../web/src/pages/Setting/Operation/SettingsSidebarModulesAdmin.jsx) 仅做侧边栏全局显隐，不提供接口鉴权或按员工分权。
- **相关笔记审计**：检索 `.agents/notes/` 活跃笔记，未发现重复的后台 RBAC 决策笔记；本次实现延续 [2026-11-18-support-tickets.md](./2026-11-18-support-tickets.md) 的工单查库边界与 [2026-11-11-enterprise-workspace.md](./2026-11-11-enterprise-workspace.md) 的企业动钱限 Root 边界。
- **受影响入口**：[admin_permission.go](../../../constant/admin_permission.go)、[admin_role.go](../../../model/admin_role.go)、[user.go](../../../model/user.go)、[model_permission.go](../../../model/model_permission.go)、[redemption.go](../../../model/redemption.go)、[admin_rbac.go](../../../middleware/admin_rbac.go)、[auth.go](../../../middleware/auth.go)、[admin_role.go](../../../controller/admin_role.go)、[user.go](../../../controller/user.go)、[passkey.go](../../../controller/passkey.go)、[ticket.go](../../../controller/ticket.go)、[api-router.go](../../../router/api-router.go)、[ticket-router.go](../../../router/ticket-router.go)、[enterprise-router.go](../../../router/enterprise-router.go)、[invite-tier-router.go](../../../router/invite-tier-router.go)、[adminPermissions.js](../../../web/src/helpers/adminPermissions.js)、[RoleSetting.jsx](../../../web/src/components/settings/RoleSetting.jsx)、[AssignUserRolesModal.jsx](../../../web/src/components/table/users/modals/AssignUserRolesModal.jsx)、[SiderBar.jsx](../../../web/src/components/layout/SiderBar.jsx)、[App.jsx](../../../web/src/App.jsx)。

## Decision

1. **保留 `users.role` 账户层级 + 独立多角色 RBAC 表**：
   - `Root (100)` 始终拥有全部权限，独占角色与成员分配、`/console/setting` 核心系统设置、渠道明文 Key（`POST /api/channel/:id/key`）、企业入账/调账/人工结算预留/归档/总开关、现金记账写入、邀请实名证件明文解密及钱包兑换码免限额。
   - 新增三库兼容表 `admin_roles`（角色定义与 JSON `TEXT` 权限数组，含 `is_system` 与 `enabled`）与 `user_admin_roles`（用户-角色多对多关联，权限取已启用角色的并集），在 `migrateDB()` 中通过 `MigrateAdminRBAC` 建表并幂等初始化 6 个内置模板（`legacy_admin`、`support`、`channel_ops`、`finance`、`operations`、`readonly`）。
   - 为用户分配至少一个后台角色时自动同步 `users.role = 10`，清空全部角色时自动恢复为 `users.role = 1`，保留 `myRole <= target.Role` 的跨员工保护（同时为 [passkey.go](../../../controller/passkey.go) 补齐同级/上级保护）。
   - 升级时通过 `options` 表的 `AdminRBACLegacyBackfilled` 一次性标记，将历史存量 `role = 10` 且无绑定的管理员自动绑定 `legacy_admin`；后续若被 Root 清空角色，重启不再重复回填。
2. **默认拒绝、实时失效与全链路解耦**：
   - 定义 9 大域 40 个细粒度权限码（含渠道域本人/全站范围拆分，见 [2026-12-26-channel-owner-scope.md](./2026-12-26-channel-owner-scope.md)），区分只读、常规写和高危资金/删除操作，并在保存时通过 `NormalizeAdminPermissions` 自动补齐前置读权限依赖。
   - 后台路由统一改用 `middleware.RequireAdminPermission(...)` / `RequireAnyAdminAccess()`；鉴权按数据库最新 `status`、`role` 和已启用角色权限并集实时校验，并通过本地缓存版本 + Redis 版本键 `admin_rbac:ver` / `admin_rbac:u:<id>` 实现单节点及多节点即时失效（停用角色、撤权或封禁后，旧 Session 下一次请求即被 403 拦截；刚获授角色的已登录员工也无需重登）。
   - 事务内表探测通过当前 `tx` 执行 `hasAdminRBACTables(tx)`，避免单连接 SQLite 事务死锁；未迁移 RBAC 表的隔离旧单测自动回退至既有角色判断。“表不存在”的探测结果只缓存 30 秒，避免从节点先于主节点迁移启动时永久停留在旧角色回退；表出现后立即丢弃回退期间的缓存。单用户失效同时递增本地版本，角色成员变更同时递增 Redis 共享版本，防止并发请求把变更前读到的权限写回缓存。存量回填标记用 GORM 结构体条件查询 `options`，由方言引用保留字 `key`（MySQL 下手写 `key = ?` 会使启动迁移失败）；可选内置模板与自定义角色重名时跳过并记日志，仅 `legacy_admin` 缺失会阻断迁移。
   - 增加字段与业务边界守卫：`PUT /api/user/` 对没有 `user.quota` 的操作者忽略额度字段，并通过 `EditWithoutQuota` 不写 `quota` / `transferable_quota` 列（表单携带的是加载时的旧值，拒绝会误伤正常资料编辑，回写旧值会覆盖期间的消耗）；`POST /api/user/manage`、批量接口与 IP 黑名单批量处置接口按动作拆分 `user.manage` / `user.delete`（仅 `user.risk` 不能通过黑名单批量删除或禁用用户）；`/api/admin/ticket/unread` 按调用者权限裁剪三类待办计数；`sk-xxx-渠道ID` 与 `/api/token/channels` 绑定 `relay.specify_channel`；`AdminOnly` 模型可见与调用绑定 `relay.admin_models`；企业可配置模型候选同样按 `relay.admin_models` 计算；订阅套餐列表（低敏元数据）允许 `subscription.read`、`redemption.read`、`user.read` 任一读取，供兑换码编辑与用户订阅弹窗使用；工单指派与通知绑定 `ticket.write`；上游模型更新通知绑定 `channel.read`。
3. **前端按权限裁剪与角色管理界面**：
   - 登录响应与 `GET /api/user/self` 下发 `is_root`、`admin_roles`、`admin_permissions`；前端通过 `adminPermissions.js` 与 `<PermissionRoute>` 控制路由、侧边栏、顶栏待办通知及各共享视图降级（无 `dashboard.read` / `log.read` / `billing.read` 的员工在看板、日志与钱包账单中自动保持本人视角；无 `log.export` 不显示全站导出；无 `user.quota` 禁用余额编辑；无 `user.read` 时日志中的用户名不再请求用户详情；钱包账单仅在具备对应写权限时显示补单、提现审核、发票审核/重发/同步、异常单标记与处置按钮；独立页面向通知钩子传入空状态时不回退读取 localStorage 用户）。
   - Root 在「系统设置 → 角色与权限」（`/console/setting?tab=roles`）管理角色、套用模板、配置带高危标注与读写联动的权限矩阵、查看/移除成员；在「用户管理」支持按后台角色筛选并通过多选弹窗直接分配角色；拥有 `invite.read` / `invite.manage` 的非 Root 员工通过独立入口 `/console/invite-admin` 使用邀请层级管理。

## Alternatives considered

- **仅收紧固定 `Admin(10)` 权限集（不建角色表）** — 改动更小、无新增表，但无法把客服、渠道运维、财务审核等岗位相互隔离，无法满足多员工分权目标。
- **废弃 `users.role` 整型并以 `role_id` 外键全面重写** — 模型表面单一，但侵入登录、中继、企业、工单与上游同步点，回归风险和三库回滚成本过高。
- **在 `users` 表新增单角色列 `admin_role_id`** — 查询更直接，但员工兼岗会产生角色组合爆炸，且修改 `users` 核心表不利于多库兼容与回滚；独立关联表 `user_admin_roles` 零侵入 `users` 结构并支持多角色并集。
- **复用 `SidebarModulesAdmin` 承载权限控制** — 已有配置界面，但该键是全站菜单显隐开关，不具备按角色隔离和后端接口鉴权语义。

## Consequences

- **收益**：超级管理员可按岗位自由组合角色并随时启停或调整权限；员工兼岗无需创建组合角色；权限变更、停用或撤权实时生效；高敏操作（改余额、删用户、人工补单、发兑换码、导出/删全站日志、指定渠道）与日常客服/观测职责彻底分离；存量管理员升级零中断。
- **代价与运维注意**：新增 `admin_roles` 与 `user_admin_roles` 两张表及 37 个权限码；后续新增后台路由必须显式挂载 `middleware.RequireAdminPermission(...)` 或 `RootAuth()` 并同步权限目录与前端路由守卫，不可直接挂裸 `AdminAuth()`；前端新增 62 条多语言文案需同步维护 18 个 locale 文件。

## Verification

- Go 后端：`go build ./...`、`go test ./constant/... ./middleware/...`、`go test ./router/...`（含 [admin_rbac_test.go](../../../router/admin_rbac_test.go) 覆盖一次性存量回填、多角色并集、读写依赖展开、未授权路由拒绝、待办计数裁剪、无 `user.quota` 时额度不变且旧表单值不覆盖消耗、仅 `user.risk` 无法经 IP 黑名单删除/禁用用户、Passkey 跨级保护、模型权限解耦、停用角色与清空角色对旧 Session 的实时撤销、Root 独占边界）及钱包兑换码/模型权限相关单测全部通过。
- 前端：`node --test web/scripts/admin-permissions.test.mjs`、`bun run test:enterprise-navigation`、`bun run test:auth-redirect`、`bun run check:language-resources`（全部 18 种站点语言）与生产构建 `bunx vite build` 均通过。
- 尚未在真实 MySQL 5.7/8.0 与 PostgreSQL 9.6 实例上执行线上迁移演练（所有查询与建表均使用三库兼容的 GORM 标准写法，待 CI/预发环境按常规流程复核）。
