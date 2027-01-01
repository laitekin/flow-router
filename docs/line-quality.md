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

## 让 Cloudflare 告诉我们用户那一段的延迟

经过 Cloudflare 的请求，服务器只看得到 Cloudflare 节点。用户到节点的往返延迟要由 Cloudflare 写进请求头：

Cloudflare 后台 → 域名 → Rules → Transform Rules → Modify Request Header → 新建规则

- 匹配：All incoming requests（或只选 API 的域名）
- 操作：Set dynamic，名称 `X-User-Rtt`，值 `to_string(cf.timings.client_tcp_rtt_msec)`

加好后不用重启任何东西。HTTP/3 连接的值是 0，会被忽略。没有这条规则时，页面只显示「入口到服务器」这一段。

## 存什么、存多久

每次请求一行：时间、入口、地区、运营商、延迟、重传、是不是中断、是哪个用户。不存密钥、网址和内容。
完整 IP 留 7 天，之后截到网段；30 天后整行删除。

地区和运营商来自内置的表，由 `scripts/build-ip-regions.py` 从 [ip2region](https://github.com/lionsoul2014/ip2region) 生成，不查询任何外部服务。
