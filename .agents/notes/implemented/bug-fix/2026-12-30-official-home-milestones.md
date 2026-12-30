# Agent Note: 元衡官网默认显示已确认的服务数据

Status: implemented

## Problem

官网未显式配置两个运营数字时，首页接口只返回模型数。原验收使用注入的预览数据，没覆盖官网实际配置，导致首屏只在浏览按钮显示数量。运营方已确认累计服务 5 万以上用户、运营一年多。

## Existing capabilities and impact

[首页统计](../feature/2026-12-23-home-metrics.md)拥有访客目录口径和默认隐藏规则；[公开首页](../feature/2026-10-24-public-home-redesign.md)负责页面结构，继续复用。仅改变官方站点未配置里程碑时的默认值和年数下限的呈现，不新增请求或用户查询。

## Decision

[首页接口](../../../../controller/misc.go)按服务端 ServerAddress 复用[官方 HTTPS 根地址识别](../../../../common/login_origin.go)，不信任请求 Host。仅在元衡官方站点将 HOME_SERVED_USERS_MIN、HOME_OPERATING_YEARS 的缺省值设为 50000 和 1；继续使用 common.GetEnvOrDefault，正整数可覆盖，非正整数可分别隐藏。其他站点默认无此两项。自定义首页仍优先。

[首屏统计栏](../../../../web/src/pages/Home/EnterpriseHome.jsx)以加号标示两项下限；[模型数](../../../../controller/pricing.go)仍按访客可见范围动态计算，不以固定值兜底。

## Alternatives considered

- 仅在生产注入环境变量改动最小，但相同站点重新部署漏配仍会丢失两项，且原页面只显示整数年。
- 前端全局兜底可兼容旧服务，但会把元衡数据带给其他站点，无法区分接口失败与明确关闭。

## Consequences

两项均为已确认的历史下限，不代表在线人数或连续无故障时长，达到新里程碑后需复核。站点识别依据配置，第三方部署需使用自己的服务地址。

## Verification

[控制器回归](../../../../controller/home_metrics_test.go)覆盖官网主域与旧域、第三方地址与伪造 Host、显式覆盖和关闭、自定义内容。隔离 SQLite 目录包含 246 款公开和 1 款管理员模型，删除一项公开能力后首页模型数变为 245。用控制器响应在本地构建上验证桌面和手机、明暗主题、简繁中英文、登录可见目录、自定义首页和接口失败回退。
