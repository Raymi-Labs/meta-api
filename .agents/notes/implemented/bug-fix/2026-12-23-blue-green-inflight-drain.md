# Agent Note: 蓝绿切流后按旧槽连接排空

Status: implemented

## Problem

切流后旧应用立即收到 SIGTERM，五分钟宽限用尽时有十个 Messages 请求仍在等响应头。旧进程退出码为零，Nginx 对这些请求返回 502。旧 worker 的退出时限也只有 310 秒。

## Decision

[受保护发布入口](../../../../scripts/newapi-release)在更新和在线回滚前检查 Nginx 退出时限及旧槽连接探针。旧 worker 需覆盖网关验活、连接等待、Docker 停止及 30 秒余量。首次切换须按[升级手册](../../../../docs/installation/one-click-update.md#已有蓝绿部署升级管理工具)提前应用足够长的时限。

网关确认新槽、提交状态并禁用旧槽自动重启后，在旧容器内读取 IPv4 和 IPv6 中本地端口 3000 的已建立连接。连续两次为零后发 SIGTERM，读取失败不能代替零。等待上限默认 1800 秒，超时记入历史后仍有原来的 HTTP 宽限。中断恢复共用同一截止时间。候选可能已接流量但切流未提交时，先确认恢复原路由，再排空候选。回源未能确认时保留候选供排查。

正常停机检查退出状态和本次 HTTP 排空超时日志，然后复核新槽镜像、运行状态、重启次数、直连健康和网关实际回源。提交后失败报告错误、保留新路由和诊断，不自动逆切。

## Existing notes audit

[蓝绿发布](../process/2026-12-09-single-host-blue-green-release.md)定义切流边界、主节点租约和封存。本次扩展同一流程。迁移停写复用连接统计，仍须冻结入口并确认连接为零。单容器和显式停机沿用原流程。

## Alternatives considered

- 只延长应用宽限无法改变已运行旧镜像的环境，Nginx 也会按独立时限关闭连接。
- 每次固定等待半小时会拖延空闲时的发布和主节点移交。
- 新增应用接口不能覆盖旧版本的首次升级，也需要另行解决入口权限。

## Consequences

连接数包括空闲长连接，双槽共存和持锁可能延长。磁盘配置无法证明旧 worker 已加载新时限。超出整个窗口的请求和已被劫持的 WebSocket 仍可能断开。

## Verification

[状态机测试](../../../../scripts/server-release/test_blue_green.py)覆盖连接反复归零、读取失败、超时、信号恢复、回源失败、退出码为零但 HTTP 超时，以及新槽后续重启和网关异常。[隔离演练](../../../../scripts/server-release/exercise-blue-green.py)使用真实 Docker、Compose、Nginx 和模拟应用、数据库。旧引擎对延迟响应头的 POST 返回 502。修正后更新及回滚各有 3 条 SSE 和 1 个延迟 POST 在 SIGTERM 前完整结束，两轮共 546 次短请求无失败。未在生产执行切流。
