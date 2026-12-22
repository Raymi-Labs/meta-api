# Agent Note: Relay 峰谷 DNS 调度与故障切换

Status: implemented

## Problem

两个洛杉矶 relay 需要按北京时间高峰和非高峰时段承接同一组域名。手动切换 Cloudflare 记录容易错过窗口；直接按时间切换又可能把流量送到不可用节点，部分记录漂移还会造成域名间行为不一致。现有监控展示整机流量和链路状态，但不负责对多个业务域名做端到端 HTTPS 检查或调整 DNS。

## Existing capabilities and impact

- [现有 relay-monitor](../../implemented/feature/2026-10-17-public-relay-monitor.md) 在旧 relay 上采集整机流量、资源与到源站 ICMP，并通过 Nginx 提供只读页面；它不探测两台主机上每个 SNI/Host 组合的 `/api/status`，也不修改 Cloudflare。新控制器作为独立运维入口，不改原监控数据、页面权限或采集进程。
- [功能地图](../../../../docs/FEATURE_MAP.md) 列出 relay-monitor 和 DNS 调度入口，覆盖控制脚本、配置、systemd、Nginx edge 模板和操作手册。
- 控制器只管理 `meta-api.com`、`meta-api.vip`、`cn.meta-api.vip` 的 A 记录；业务应用路由、数据库、鉴权与计费均不改变。Nginx edge 固定用 `Host` 和 TLS SNI `ai.meta-api.vip` 访问 OVH 源站，同时保留客户端域名到 `X-Forwarded-Host`。

## Decision

`scripts/relay-dns-failover/` 使用 Python 标准库完成并发直连 HTTPS 探测、Cloudflare DNS 读取与差异 PATCH、原子状态文件和 `flock` 排他锁。峰值窗口使用 `Asia/Shanghai` 半开区间 `[09:00, 21:00)`。节点的全部配置域名都健康才算节点健康；连续失败 2 次才自动切换，目标节点连续成功 3 次才切回。缺少上轮状态时，三条记录均完整指向健康备用节点也遵循恢复阈值。正常时段边界在计划节点健康的首个 tick 切换；双故障时自动模式保持当前 DNS。每条记录独立校正内容、TTL 60 与 `proxied=false`。

手动覆盖优先于双故障保护，支持按分钟过期及切回自动模式。即时 `--force` 在 DNS 操作全部成功后才保存覆盖，离线预设覆盖使用 `--no-apply`。只有写操作获取本机锁，以免只读命令创建属于操作人的锁文件。`--dry-run` 从状态快照、真实探测和 Cloudflare 读取结果生成预览。OVH 控制主机上的 systemd timer 每分钟整分触发。两台 relay 使用 edge Nginx 模板，分别配置 DNS-01 TLS 证书并采集本机 `ens3` 流量及到 OVH 的 ICMP。控制器从环境变量或受保护文件读取 Token，仅将其发送到原 Cloudflare 请求，API 重定向按失败处理。

## Alternatives considered

- **复用 relay-monitor 结果来切 DNS** — 可以少做一套探测，但现有指标不验证三个域名分别到达正确的 HTTPS 虚拟主机，也没有两节点的同步状态；ICMP 或整机指标不能代替 SNI/Host 应用健康证据。
- **只按时间用 cron/脚本更新 DNS** — 部署简单，但不能在两个节点同时异常时保护记录，也不能以连续失败/成功阈值避免短暂抖动，且难以检测并只修复局部记录漂移。
- **由两台 relay 各自运行控制器** — 可避免单机停机，但现有 `flock` 仅覆盖本机；两个独立状态可能同时决定并写 DNS，因此当前版本限定一个控制主机，避免引入分布式租约或额外协调服务。

## Consequences

调度器自动处理峰谷切换、双故障保持、探测迟滞和逐条记录漂移修复；一个控制器和原子状态降低并发写入及失败后状态错配的概率。DNS TTL、递归解析器和客户端缓存会延迟部分用户看到的切换；Cloudflare 多记录 PATCH 没有事务保证，途中失败时记录可能短暂不一致，后续 tick 继续修复。`/api/status` 验证 TLS、域名路由和基础应用状态，不代表模型调用能力或容量。手动覆盖可能指向不健康节点，双节点均不可用时则保留当前 DNS。单机锁不能协调其他控制主机，因此只启用一个 timer；若单控制主机可用性不再满足运行要求，需引入分布式租约或协调服务后再扩展控制器。

两台 relay 均使用 DNS-01 续期三个托管域名的证书，即使公网流量由另一台 relay 承接，也可完成验证。`meta-api.vip` 的同名 Cloudflare Load Balancer 优先于调度器管理的 A 记录。只有运维人员在 Cloudflare 停用或移除该负载均衡器后，这个域名的权威应答才会跟随底层 A 记录。

## Verification

- 本地与 OVH 均使用 Python 3.14.4，均通过 `python3 -B -m unittest discover -s scripts/relay-dns-failover -p 'test_*.py' -v`（36/36）；独立 Opus 代码审查通过。
- OVH `147.135.39.173` 将 `68.166.252.187` 加入 `/etc/nginx/snippets/newapi-trusted-ingress.conf` 和 `/etc/nginx/conf.d/ai-meta-api-com-ratelimit.conf`；`nginx -t` 与 graceful reload 通过，且 `/var/log/nginx/access.log` 中恢复真实客户端 IP。
- 新 relay `68.166.252.187` 运行 Ubuntu 26.04 和 Nginx 1.28，启用 BBR、UFW 22/80/443 与 `relay-monitor`（`ens3` 到 `147.135.39.173`，约 22.1 ms RTT、0% 丢包）。Certbot 4.0 DNS-01 为三个域名签发的证书有效至 2027-03-12，并配置 reload deploy hook。三个域名的直连 HTTPS 检查均通过：`/api/status` 返回 200 JSON，`/` 返回 Meta API 前端 HTML，`/login` 返回 200 且无重定向，`/v1/models` 返回 401，`/relay-monitor/` 返回 200；HTTP 端口返回 301 与 444 anti-spoof 响应。
- 旧 relay `155.103.118.155`（Ubuntu 26.04，Certbot 4.0.0）对 `meta-api.com`、`meta-api.vip`、`cn.meta-api.vip` 的三张证书分别执行了 `certbot reconfigure`。三份续期配置均设为 `authenticator = dns-cloudflare`，使用专用凭据文件 `/etc/letsencrypt/cloudflare-meta-api.ini`。原续期配置备份在 `/root/letsencrypt-renewal-backup-20261212/`，同机其他站点的证书与 INI 文件均保留原样。三张证书均通过 Let's Encrypt staging 模拟续期。`certbot.timer` 运行中，已启用的 deploy hook `/etc/letsencrypt/renewal-hooks/deploy/reload-nginx.sh` 负责在续期成功后重载 Nginx。
- OVH 已部署 `/opt/relay-dns-failover/relay_dns_switch.py`、加固后的 `relay-dns-switch.service` 和 `relay-dns-switch.timer`（`OnCalendar=*:*:00`）。`--dry-run` 验证两台 relay 在三个域名上均健康。timer 已启用，并在峰值窗口将三个域名的底层 Cloudflare A 记录更新为 `68.166.252.187`（`ttl=60`、`proxied=false`）。
- 峰值窗口查询 Cloudflare 权威 DNS，`meta-api.com` 和 `cn.meta-api.vip` 均直接返回托管 A 记录 `68.166.252.187`（TTL 60 秒）。`meta-api.vip` 由 Cloudflare Load Balancer 应答（TTL 30 秒）。
