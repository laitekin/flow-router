#!/usr/bin/env python3
"""从 ip2region 的原始数据生成 backend/netq/regions.tsv.gz（只留中国大陆）。

用法：scripts/build-ip-regions.py <ip2region 仓库>/data
数据来源：https://github.com/lionsoul2014/ip2region（Apache-2.0 / MIT）
"""
import gzip, ipaddress, pathlib, sys

OUTSIDE = ("香港", "澳门", "台湾")
CARRIERS = (("铁通", "移动"), ("移动", "移动"), ("电信", "电信"), ("联通", "联通"), ("教育", "教育网"), ("大学", "教育网"), ("学院", "教育网"), ("广电", "广电"))

def carrier(raw):
    for word, name in CARRIERS:
        if word in raw:
            return name
    return "其他"

def province(raw):
    if raw in ("0", ""):
        return ""
    for tail in ("省", "市"):
        raw = raw.removesuffix(tail)
    return raw

rows = []
for name in ("ipv4_source.txt", "ipv6_source.txt"):
    merged = []
    for line in open(pathlib.Path(sys.argv[1]) / name, encoding="utf-8"):
        start, end, country, prov, _, isp, *_ = line.rstrip("\n").split("|")
        if country != "中国" or prov.startswith(OUTSIDE):
            continue
        item = [int(ipaddress.ip_address(start)), int(ipaddress.ip_address(end)), province(prov), carrier(isp)]
        if merged and merged[-1][1] + 1 == item[0] and merged[-1][2:] == item[2:]:
            merged[-1][1] = item[1]
        else:
            merged.append(item)
    width = 8 if "v4" in name else 32
    rows += [f"{a:0{width}x}\t{b:0{width}x}\t{p}\t{c}" for a, b, p, c in merged]
out = pathlib.Path(__file__).resolve().parent.parent / "backend/netq/regions.tsv.gz"
with open(out, "wb") as f, gzip.GzipFile(fileobj=f, mode="wb", mtime=0, compresslevel=9) as z:
    z.write(("\n".join(rows) + "\n").encode())
print(len(rows), "段", out.stat().st_size, "字节")
