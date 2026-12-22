# Relay DNS 调度与自动故障切换

该目录提供 Cloudflare 灰云 A 记录的峰谷调度控制器，以及部署在两台 relay 上的 Nginx edge 模板。控制器使用 Python 3.10+ 标准库，不需要 pip 包。

## 架构与决策

- `peak`：`68.166.252.187`，北京时间 09:00–20:59 使用；`offpeak`：`155.103.118.155`，北京时间 21:00–次日 08:59 使用。
- 只管理 `meta-api.com`、`meta-api.vip`、`cn.meta-api.vip` 三条 Cloudflare A 记录。受管记录始终为 `proxied=false`，目标 TTL 为 60 秒。
- 每轮从每个 relay IP 直连 443，以各个域名作为 TLS SNI 和 HTTP Host 请求 `/api/status`。证书按系统信任根完整校验；每个节点上的所有域名均返回 HTTP 200 且 JSON `success` 严格等于 `true` 才算健康。
- timer 在每分钟的 `:00` 触发，精度为 2 秒。正常运行时，09:00 和 21:00 的首次健康探测即可触发时段切换。连续失败 2 次才触发故障切换，计划节点恢复后须连续成功 3 次才切回。首次运行或状态文件丢失、损坏时，若三条记录的 IP、TTL 和代理状态都与健康备用节点一致，也等待计划节点连续成功 3 次。
- 自动模式在两个节点本轮都不健康时保持 DNS。每条记录独立对照 IP、TTL、代理状态，仅修复有差异的记录。Cloudflare 请求失败时返回非零且保留原状态文件。若多条 PATCH 只完成一部分，下一轮会重新读取实际记录并按当时的目标修复余下漂移。
- 会写入的操作共用 `flock` 锁，范围覆盖探测、Cloudflare 读取/写入和状态提交。**只在一台指定控制主机启用 timer**，因为该锁仅在本机有效。

## OVH 源站信任前提

edge 必须把上游 `Host` 固定为 `ai.meta-api.vip`，并使用相同名称发送 TLS SNI 与验证证书。OVH 地址 `147.135.39.173` 按 Host 选择业务虚拟主机：`Host: meta-api.com` 会落到 `docs.meta-api.com` 默认 SSL vhost，`Host: ai.meta-api.vip` 才进入 New API 应用 vhost。模板保留客户端域名在 `X-Forwarded-Host`，同时把 `X-Forwarded-For` 设置为直接客户端地址。

上线前须从 relay 主机确认 `ai.meta-api.vip` 的证书链能由系统 CA 验证，并确认 `/api/status` 对每个公开域名均满足健康响应契约。Nginx 模板包含 WebSocket 升级、HTTP/1.1 upstream keepalive、流式无缓冲和长连接超时设置。源站返回以 `https://ai.meta-api.vip/` 开头的 `Location` 时，edge 将其改写到客户端访问的 relay 域名。80 端口只为三个受管域名生成 HTTPS 跳转。

## Cloudflare Token 与证书

Token 只通过控制机的 `CF_API_TOKEN` 环境变量或 `--token-file` 读取，不放进 JSON 或命令行参数，也不会写入状态文件/输出。为两个 Cloudflare Zone 授予最小权限：Zone Read 与 DNS Edit。systemd 环境文件应限制为 root 和服务组可读：

```sh
sudo groupadd --system relay-dns-switch
sudo useradd --system --gid relay-dns-switch --home-dir /nonexistent --shell /usr/sbin/nologin relay-dns-switch
sudo install -d -o root -g relay-dns-switch -m 0750 /etc/relay-dns-switch
sudo install -o root -g root -m 0644 config.example.json /etc/relay-dns-switch/config.json
sudo install -o root -g relay-dns-switch -m 0640 cloudflare.env /etc/relay-dns-switch/cloudflare.env
```

`cloudflare.env` 内容为 `CF_API_TOKEN=<token>`。请在安全终端中创建该文件，不要把真实 Token 放进 shell 历史、工单或仓库。若手动命令使用 `--token-file`，文件只写 Token 值，设为 `root:relay-dns-switch`、权限 `0640`。控制器遇到 Cloudflare API 重定向会立即报错，只向原请求发送凭据。

DNS-01 证书需在**两台** relay 上分别签发并配置续期。模板按域名默认引用 `/etc/letsencrypt/live/<domain>/`。可以为三个域名单独签发，也可使用覆盖全部名称的 SAN 证书并把三个 server block 指向同一证书目录。若 Certbot 使用 Cloudflare DNS 插件，应为其单独建立仅 DNS Edit 的凭据文件；不要复用或复制调度控制器 Token。确认自动续期 timer 已启用，并配置续期成功后 `nginx -t && systemctl reload nginx` 的 deploy hook。

## 部署

1. 两台 relay 安装系统 CA、带 HTTP/2 模块的 Nginx 1.28、Python 3.10+ 与 Certbot DNS-01 插件，签发证书。将 `nginx-relay-edge.conf` 放到 Nginx 的 `http {}` include 路径。如果现有配置也使用名为 `SSL` 的共享会话缓存，统一其大小后再运行 `sudo nginx -t`，通过后 reload。
2. 两台 relay 各自在本机运行 `relay-monitor.timer`。在各自的 `relay-monitor.service` drop-in 的 `[Service]` 节中设置 `Environment=MONITOR_TARGET=147.135.39.173` 和 `Environment=MONITOR_INTERFACE=ens3`，让该机采集到 OVH 的 ICMP 与 `ens3` 流量。重载 systemd 配置后，分别确认 `meta-api.com` 和 `meta-api.vip` 的 `/relay-monitor/` 读到本机 `/var/lib/relay-monitor/` 的数据，并验证三个域名的 `/api/status`。[监控部署说明](../relay-monitor/README.md)
3. 选定的控制主机需要 Python 3.10+、系统 CA 和系统 `tzdata` 包，供 `zoneinfo.ZoneInfo("Asia/Shanghai")` 读取时区。在该机安装控制器和示例配置。

   ```sh
   sudo install -d -o root -g root -m 0755 /opt/relay-dns-failover
   sudo install -o root -g root -m 0755 relay_dns_switch.py /opt/relay-dns-failover/relay_dns_switch.py
   sudo install -d -o root -g root -m 0755 /etc/systemd/system
   sudo install -o root -g root -m 0644 relay-dns-switch.service /etc/systemd/system/relay-dns-switch.service
   sudo install -o root -g root -m 0644 relay-dns-switch.timer /etc/systemd/system/relay-dns-switch.timer
   sudo systemctl daemon-reload
   sudo systemctl enable --now relay-dns-switch.timer
   ```

   服务用 `StateDirectory=relay-dns-switch` 建立 `/var/lib/relay-dns-switch/`，锁文件和 JSON 状态均由该服务用户保护。`config.example.json` 可直接复制；若 Cloudflare Zone ID 已知，可在每个 domain 对象加 `zone_id`，否则控制器按 Zone 名查询。

## 验证与操作

在控制机目录执行：

```sh
sudo -u relay-dns-switch /opt/relay-dns-failover/relay_dns_switch.py --config /etc/relay-dns-switch/config.json --status
sudo systemd-run --wait --pipe --collect --property=User=relay-dns-switch \
  --property=EnvironmentFile=/etc/relay-dns-switch/cloudflare.env \
  /opt/relay-dns-failover/relay_dns_switch.py --config /etc/relay-dns-switch/config.json --dry-run
sudo systemctl start relay-dns-switch.service
sudo systemctl show relay-dns-switch.service -p Result -p ExecMainStatus
sudo journalctl -u relay-dns-switch.service --since '10 minutes ago' --no-pager
```

`--status` 显示最近一次已保存的状态。`--dry-run` 执行真实探测和 Cloudflare DNS 读取，输出决策与计划 PATCH。两种只读命令都跳过锁文件，读取原子快照。若与 timer 同时运行，预览可能读到该轮提交前的状态。

手动 `--force` 应以服务用户 `relay-dns-switch` 身份运行，包括 `--no-apply`，以便 timer 后续仍能写锁和状态。以下 transient systemd unit 以该用户运行并读取受保护的 EnvironmentFile。`--force peak|offpeak` 优先于健康判断，即使两台都不健康也会尝试将 DNS 切到指定节点。

```sh
sudo systemd-run --wait --pipe --collect --unit=relay-dns-force-peak \
  --property=User=relay-dns-switch --property=Group=relay-dns-switch \
  --property=EnvironmentFile=/etc/relay-dns-switch/cloudflare.env \
  --property=StateDirectory=relay-dns-switch --property=StateDirectoryMode=0750 \
  /opt/relay-dns-failover/relay_dns_switch.py --config /etc/relay-dns-switch/config.json --force peak --duration-minutes 30
sudo systemd-run --wait --pipe --collect --unit=relay-dns-force-auto \
  --property=User=relay-dns-switch --property=Group=relay-dns-switch \
  --property=EnvironmentFile=/etc/relay-dns-switch/cloudflare.env \
  --property=StateDirectory=relay-dns-switch --property=StateDirectoryMode=0750 \
  /opt/relay-dns-failover/relay_dns_switch.py --config /etc/relay-dns-switch/config.json --force auto
```

`--force peak|offpeak` 可用 `--duration-minutes N` 指定过期时间，省略时持续到 `--force auto`。`--force auto` 清除覆盖并立即恢复自动调度。即时 `--force` 只有在 Cloudflare 读取和所需 PATCH 全部成功后才保存新的覆盖或清除操作。若 API 不可达，命令以非零退出，原有覆盖继续生效。

API 故障期间需要预设或清除覆盖时，可以只改本地状态。以下命令由服务用户执行，无需 Token。下一次成功的 timer 运行按届时仍有效的覆盖调整 DNS。

```sh
sudo -u relay-dns-switch /opt/relay-dns-failover/relay_dns_switch.py \
  --config /etc/relay-dns-switch/config.json --force peak --duration-minutes 30 --no-apply
```

## 回退

先停止并禁用 timer，避免控制器重新覆盖 DNS：

```sh
sudo systemctl disable --now relay-dns-switch.timer
```

确认应恢复到哪台健康 relay 后，在 Cloudflare 将三条 A 记录统一指向该节点，设置 TTL 60、关闭代理；逐条读回确认，再移除两台 relay 的 edge Nginx include、运行 `nginx -t` 并 reload。保留状态文件用于审计；停用控制器不要求删除状态或监控数据。切换记录可能受 DNS 缓存影响，外部解析和 HTTPS 结果均需单独确认。

本工具只控制 DNS 与提供 Nginx 配置模板，不发布应用、不访问或修改远端主机，也不代替生产切流审批。
