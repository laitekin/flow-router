#!/usr/bin/env bash
# 在本机演练网关调度：把当前代码和对照版本都编译出来，跑同一套故障场景。
# 用法：scripts/simulate.sh [对照版本，默认 origin/main] [-only 场景名 …]
# 可选环境变量：SIM_DB（本机 PostgreSQL 连接串）、SIM_REDIS（如 redis://127.0.0.1:6379）、
#               SIM_RACE=1（用数据竞争检测版）、SIM_LOGS（保存 server 日志的目录）
set -euo pipefail
cd "$(dirname "$0")/.."
base=origin/main
if [[ $# -gt 0 && $1 != -* ]]; then base=$1; shift; fi
work=$(mktemp -d)
trap 'git worktree remove --force "$work/base" >/dev/null 2>&1 || true; rm -rf "$work"' EXIT
git worktree add -q --detach "$work/base" "$base"
race=(); [[ -n ${SIM_RACE:-} ]] && race=(-race)
(cd "$work/base" && go build -o "$work/old" ./cmd/server)
go build "${race[@]}" -o "$work/new" ./cmd/server
go build -o "$work/sim" ./scripts/gatewaysim
args=(-old "$work/old" -new "$work/new")
[[ -n ${SIM_DB:-} ]] && args+=(-db "$SIM_DB")
[[ -n ${SIM_REDIS:-} ]] && args+=(-redis "$SIM_REDIS")
[[ -n ${SIM_LOGS:-} ]] && args+=(-logs "$SIM_LOGS")
"$work/sim" "${args[@]}" "$@"
