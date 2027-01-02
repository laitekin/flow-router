# 线路质量：安装采集器

「线路质量」页面的数据来自 `flow-probe`，一个装在宿主机上的小程序。它只读 Caddy 的访问日志和内核里的连接状态，
不经手用户请求，停掉它不影响任何人。flow-router 在容器里看不到宿主机的连接，所以它要单独装。

## 安装

程序在 flow-router 的镜像里，取出来即可（`flow-router-blue` 换成正在运行的容器）：

```bash
docker cp flow-router-blue:/usr/local/bin/flow-probe /usr/local/bin/flow-probe
install -d -m 700 /etc/flow-probe
(umask 077; docker exec flow-router-blue upstream-ops -netq-token > /etc/flow-probe/token)
install -m 644 deploy/flow-probe/flow-probe.service /etc/systemd/system/
systemctl daemon-reload && systemctl enable --now flow-probe
```

第一次启动会从现有日志里补上最近 7 天的请求。这些旧请求有入口、地区和中断情况，没有延迟。

- 看状态：`systemctl status flow-probe`，出错时在 `journalctl -u flow-probe`。
- 连不上 flow-router 时先存在 `/var/lib/flow-probe`，恢复后自动补发。
- 卸载：`systemctl disable --now flow-probe`。

更新：换掉 `/usr/local/bin/flow-probe`（先备份旧的），再 `systemctl restart flow-probe`。先更新 flow-router，再更新采集器。

## 让 Cloudflare 告诉我们用户那一段的延迟

经过 Cloudflare 的请求，服务器只看得到 Cloudflare 节点。用户到节点的往返延迟要由 Cloudflare 写进请求头：

Cloudflare 后台 → 域名 → Rules → Transform Rules → Modify Request Header → 新建规则

- 匹配：All incoming requests（或只选 API 的域名）
- 操作：Set dynamic，名称 `X-User-Rtt`，值 `to_string(cf.timings.client_tcp_rtt_msec)`

加好后不用重启任何东西。HTTP/3 连接的值是 0，会被忽略。没有这条规则时，页面只显示「入口到服务器」这一段。

## 拨测、路由和提醒

采集器每 30 秒向各省公共 DNS（三家运营商各 5 个，加上 Cloudflare 和 Google 两个参照点）各发 5 个 ping，3 分钟汇总一次。
拨测谁由 flow-router 下发，改 `backend/netq/probes.go` 里的名单即可，不用动服务器。每个目标每两小时记一次路由，线路变差时立刻加记。
它用内核的普通 ping 套接字，不需要特权，要求 `net.ipv4.ping_group_range` 包含 caddy 的用户组。

判断只和自己比：

- 平时的样子 = 过去 7 天同一时段（前后一小时）的中位数。所以刚装上的第一天只记录，不判断；每晚都有的拥塞算平时。
- 一个目标变差 = 往返超过平时的 1.5 倍且多出 60 毫秒，或丢包比平时多 15 个百分点。
- 一家运营商变差 = 多数目标变差，并且连续 3 个窗口。从坏掉到提醒大约 10 到 13 分钟。
- 真实用户变慢 = 同一家运营商、同一个入口，至少两个人、并且一半以上的人比自己平时慢，而拨测正常。

原因靠对照得出：参照点也变差，是服务器自己的网络；三家一起变差，是机房去国内的线路；只有一两家，是那家运营商；拨测正常但用户变慢，是 Cloudflare 绕路。

提醒走右下角弹窗和通知渠道，通知渠道要在设置里勾选「线路变差和恢复」。恢复后稳定近半小时才说恢复；同一条线路两小时内只提醒一次，变得更严重除外。

## 从用户那边测速

服务器看不到「如果他换一个入口会怎样」，这要从用户自己的网络测。有两个来源，都要先在「线路质量 → 测速 → 设置」里填地址并开启：

- **门户自动测**：登录用户打开门户后在后台测两个入口各要多久，每人每天最多一次，用户可以关掉。代码在 sub2hub-portal。
- **诊断命令**：给说「卡」的用户一行命令（macOS / Linux / Windows），测延迟、丢包和路由，结果按编号回到「测速记录」。只测网络，不读文件，不用密钥，24 小时过期，最多用 5 次。

推荐哪个入口：一个人至少测过 3 次、七成以上一致，差距不小于 30 毫秒且 15%，才算他的结论；一家运营商至少 2 个人、每人一票。
开着代理测的、不在大陆测的不算。

门户的反向代理要把 `/bff/line-check/*` 转给这里的 `/public/line-check/*`，写法见 sub2hub-portal 的 `docs/line-check.md`。
直连入口的地址只告诉登录了的用户和持有有效诊断编号的人。

## 统计哪些请求

只统计真的在用模型的请求：对话、生成图片等 POST，以及 Codex 的 WebSocket 连接。
查用量（`/v1/usage`）、模型列表、账单、数 token 和搜索不算。这些请求多半是客户端挂着自动发的，条数多，
连接又大半时间空闲，量出来的延迟偏高，几个挂机的 IP 就能把整家运营商拉成「一般」。

规则在采集器里（`backend/netq/collect/logs.go` 的 `inference`），改了要更新采集器才生效；已经存下的旧请求不会重新筛。

## 存什么、存多久

每次请求一行：时间、入口、地区、运营商、延迟、重传、是不是中断、是哪个用户。不存密钥、网址和内容。
完整 IP 留 7 天，之后截到网段；30 天后整行删除。拨测结果留 30 天，路由留 90 天，事件一直留着。测速和诊断结果留 90 天，其中的完整 IP 同样只留 7 天。

地区和运营商来自内置的表，由 `scripts/build-ip-regions.py` 从 [ip2region](https://github.com/lionsoul2014/ip2region) 生成，不查询任何外部服务。
