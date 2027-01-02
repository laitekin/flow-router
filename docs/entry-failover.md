# 入口故障切换

`api` 和 `cn` 平时都解析到优化入口机，再转到源站。入口机坏了，用这份步骤让 `api` 直接走源站。
本仓库是公开的，所以这里不写 IP：源站地址就是 `direct` 域名解析到的那个。

## 先确认是入口机坏了

在任意一台境外机器上跑，`<源站 IP>` 换成上面说的地址：

```bash
curl -m 8 -sS -o /dev/null -w '入口 %{http_code}\n' https://api.latekin.cloud/health
```

```bash
curl -m 8 -sS -o /dev/null -w '源站 %{http_code}\n' --resolve api.latekin.cloud:443:<源站 IP> https://api.latekin.cloud/health
```

- 入口不通、源站 200：往下切换。
- 两个都不通：是源站的问题，切换没有用。
- 两个都通，只有国内用户说不通：多半是线路或 IP 被封，同样可以切换。

## 切换

1. Cloudflare 后台 → `latekin.cloud` → DNS → `api` 的 A 记录，内容改成源站 IP，保持灰云（DNS only），TTL 60 秒。
2. 一两分钟后重跑第一条命令，应为 200。源站本来就有 `api` 的证书，不用另外申请。
3. 源站直连也慢时，把这条记录的橙云打开，改走 Cloudflare。

切换期间国内会变慢，三家运营商都没有优化线路。已经建立的连接会断，客户端重试即可。

**`cn` 不能照搬**：源站没有配置这个域名，指过去会直接断开。用 `cn` 的用户请他们先改用 `api`。

## 切回来

1. 确认入口机正常：`curl -m 8 -sS --resolve api.latekin.cloud:443:<入口机 IP> https://api.latekin.cloud/health`
2. 把 `api` 的 A 记录改回入口机 IP，灰云，TTL 60 秒。
3. 源站可以一直留着，慢慢等旧连接走完。

切走太久（超过一个月）时，留意入口机的证书：它靠域名指向自己才能续期。
