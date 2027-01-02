#!/usr/bin/env python3
"""入口监控：每分钟由 systemd 定时器跑一次，连着几次不对才发邮件，恢复了再说一声。

只在旁边看，不经手用户请求，停了不影响任何人。看三件事：
  api、cn 两个入口的 /health 通不通；线路采集器还在不在上报。

发信用 flow-router 后台里已有的邮件渠道：要启用，并且勾了「线路变差和恢复」。
每次现读现解，不另存邮箱密码；在后台改收件人或关掉，下一分钟就生效。
"""
import argparse, base64, hashlib, http.client, json, os, pathlib, smtplib, socket, ssl, subprocess, sys, time
from email.message import EmailMessage
from email.utils import formatdate, parseaddr

ENTRIES = {"api": "api.latekin.cloud", "cn": "cn.latekin.cloud"}
ORIGIN = "direct.latekin.cloud"  # 解析到源站；不把地址写在代码里
POSTGRES = "flow-router-postgres-1"
STREAK = 3             # 连着几次才算坏，也要连着几次才算好
SILENT = 300           # 采集器多少秒没上报算失联
REMIND = 6 * 3600      # 一直没好，多久再提醒一次
EVENT = "line_degraded"


def healthy(host, ip=None):
    """返回 (通不通, 说明)。给了 ip 就直接连它，不看域名解析到哪。"""
    try:
        raw = socket.create_connection((ip or host, 443), timeout=8)
        with ssl.create_default_context().wrap_socket(raw, server_hostname=host) as tls:
            c = http.client.HTTPConnection(host)
            c.sock = tls
            c.request("GET", "/health", headers={"User-Agent": "entry-watch", "Connection": "close"})
            status = c.getresponse().status
        return status == 200, f"HTTP {status}"
    except (OSError, http.client.HTTPException) as e:
        return False, f"{type(e).__name__}: {e}"[:200]


def query(sql):
    out = subprocess.run(["docker", "exec", POSTGRES, "psql", "-U", "flowrouter", "-d", "flowrouter", "-AtX", "-c", sql],
                         capture_output=True, text=True, timeout=15, check=True)
    return out.stdout.strip()


def collector():
    last = query("SELECT coalesce(max(last_seen), 0) FROM netq_collectors")
    ago = int(time.time() - int(last) / 1000)
    return ago <= SILENT, f"{ago} 秒前上报过"


def step(s, ok, now):
    """记下这一次的结果。返回 'down'、'up' 或 None：这一刻该不该说话。"""
    s["bad"], s["good"] = (0, s.get("good", 0) + 1) if ok else (s.get("bad", 0) + 1, 0)
    if not ok and s["bad"] == 1 and not s.get("told"):
        s["since"] = now
    if not ok and s["bad"] >= STREAK and now - s.get("told", 0) >= REMIND:
        return "down"
    if ok and s["good"] >= STREAK and s.get("told"):
        return "up"
    return None


def wants(raw):
    subs = json.loads(raw or "null") or []
    return not subs or any(not x.get("events") or EVENT in x["events"] for x in subs)


def mailboxes():
    from cryptography.hazmat.primitives.ciphers.aead import AESGCM
    secret = os.environ["APP_SECRET"].encode()
    rows = json.loads(query("SELECT coalesce(json_agg(json_build_array(name, config_cipher, subscriptions)), '[]') "
                            "FROM notification_channels WHERE enabled AND type = 'email'"))
    out = []
    for name, cipher, subs in rows:
        if wants(subs):
            raw = base64.b64decode(cipher)
            out.append((name, json.loads(AESGCM(hashlib.sha256(secret).digest()).decrypt(raw[:12], raw[12:], None))))
    return out


def send(subject, body):
    boxes = mailboxes()
    if not boxes:
        raise RuntimeError("没有启用并勾选「线路变差和恢复」的邮件渠道")
    for name, c in boxes:
        m = EmailMessage()
        m["Subject"], m["From"], m["To"], m["Date"] = subject, c["from"], ", ".join(c["to"]), formatdate(localtime=True)
        m.set_content(body)
        ctx = ssl.create_default_context()
        if c.get("use_tls"):
            smtp = smtplib.SMTP_SSL(c["host"], c["port"], timeout=20, context=ctx)
        else:
            smtp = smtplib.SMTP(c["host"], c["port"], timeout=20)
            smtp.starttls(context=ctx)
        with smtp:
            smtp.login(c["username"], c["password"])
            smtp.send_message(m, from_addr=parseaddr(c["from"])[1], to_addrs=c["to"])
        print(f"sent via {name}: {subject}")


def beijing(t):
    return time.strftime("%m-%d %H:%M", time.gmtime(t + 8 * 3600)) + "（北京时间）"


def compose(down, up, state, notes):
    names = {**{k: f"{h} 入口" for k, h in ENTRIES.items()}, "collector": "线路采集器"}
    lines = [f"{names[k]}：不正常，{notes[k]}，{beijing(state[k]['since'])}开始" for k in down]
    lines += [f"{names[k]}：已恢复，{beijing(state[k]['since'])}开始出问题" for k in up]
    if not down:
        return "【已恢复】" + "、".join(names[k] for k in up), "\n".join(lines)
    if any(k in ENTRIES for k in down):
        ip = None
        try:
            ip = socket.gethostbyname(ORIGIN)
            ok, why = healthy(ENTRIES["api"], ip)
        except OSError as e:
            ok, why = False, str(e)
        if not ok:
            lines += ["", f"源站也不正常（{why}），是源站的问题，切换入口没有用。"]
        elif "api" in down:
            lines += ["", f"源站正常，可以把 api 切过去：Cloudflare 后台 → DNS → api 的 A 记录改成 {ip}，保持灰云，一两分钟生效。",
                      "切过去以后国内会变慢。cn 不能这样切，请用 cn 的用户先改用 api。", "完整步骤在 flow-router 仓库的 docs/entry-failover.md。"]
        else:
            lines += ["", "api 还正常，请用 cn 的用户先改用 api。"]
    if down == ["collector"]:
        lines += ["", "用户请求不受影响，只是线路质量页面没有新数据。到入口机上看：systemctl status flow-probe"]
    return "【入口告警】" + "、".join(names[k] for k in down) + "不正常", "\n".join(lines)


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--state", default=os.path.join(os.environ.get("STATE_DIRECTORY", "/var/lib/entry-watch"), "state.json"))
    p.add_argument("--test", action="store_true", help="发一封测试邮件就退出")
    a = p.parse_args()
    if a.test:
        send("【测试】入口监控已接通", "这是一封测试邮件，不用处理。\n\n以后 api、cn 入口或线路采集器连续约 3 分钟不正常时，会往这里发告警，恢复后再发一封。")
        return
    path = pathlib.Path(a.state)
    try:
        state = json.loads(path.read_text())
    except (OSError, ValueError):
        state = {}
    now, down, up, notes, failed = time.time(), [], [], {}, None
    for name, check in {**{k: (lambda h=h: healthy(h)) for k, h in ENTRIES.items()}, "collector": collector}.items():
        try:
            ok, notes[name] = check()
        except Exception as e:  # 没看成，不算坏也不算好
            print(f"{name}: 没查成：{e}", file=sys.stderr)
            continue
        if not ok:
            print(f"{name}: {notes[name]}")
        what = step(state.setdefault(name, {}), ok, now)
        if what:
            (down if what == "down" else up).append(name)
    if down or up:
        try:
            send(*compose(down, up, state, notes))
            for k in down:
                state[k]["told"] = now
            for k in up:
                state[k].pop("told"), state[k].pop("since", None)
        except Exception as e:  # 没发出去就不算说过，下一分钟再试
            failed = e
    tmp = path.with_suffix(".tmp")
    tmp.write_text(json.dumps(state))
    tmp.replace(path)
    if failed:
        sys.exit(f"发信失败：{failed}")


if __name__ == "__main__":
    main()
