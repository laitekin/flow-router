#!/usr/bin/env bash
# 本机交叉编译 + 一键秒传无感发版脚本（完全不走 GitHub CI，本机无需开 Docker）
#
# 原理：
#   1) 本机编前端 dist + Go 静态交叉编译出单个 linux/amd64 二进制（约 10~15 秒）
#   2) 若传入 DEPLOY_HOST，则 gzip 压缩后通过 SSH 传给服务器（约 10MB），
#      服务器用 deploy/Dockerfile.prebuilt 1 秒套 alpine:3.20 打镜像，
#      再调用 deploy-zero-downtime.sh 无感蓝绿热切。
#
# 用法：
#   ./scripts/deploy-local-build.sh                                    # 仅本机编译产出 dist/upstream-ops-linux-amd64
#   DEPLOY_HOST=ubuntu@1.2.3.4 ./scripts/deploy-local-build.sh         # 编译 + 秒传 + 生产蓝绿无感切
#   DEPLOY_HOST=ubuntu@1.2.3.4 REMOTE_DIR=/opt/flow-router ./scripts/deploy-local-build.sh

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

TARGET_OS="${TARGET_OS:-linux}"
TARGET_ARCH="${TARGET_ARCH:-amd64}"
SHORT_SHA="$(git rev-parse --short HEAD 2>/dev/null || echo 'nogit')"
TAG_SUFFIX="${TAG_SUFFIX:-local-${SHORT_SHA}-$(date '+%Y%m%d%H%M%S')}"
IMAGE_TAG="flow-router:${TAG_SUFFIX}"
OUT_DIR="$REPO_ROOT/dist"
OUT_BIN="$OUT_DIR/upstream-ops-${TARGET_OS}-${TARGET_ARCH}"

log() { printf '[%s] %s\n' "$(date '+%H:%M:%S')" "$*"; }

# 1. 构建前端
log "构建前端（frontend/dist）..."
if [[ -x "$REPO_ROOT/frontend/node_modules/.bin/vite" ]]; then
    (cd "$REPO_ROOT/frontend" && ./node_modules/.bin/vite build)
elif command -v pnpm >/dev/null 2>&1; then
    (cd "$REPO_ROOT/frontend" && pnpm build)
else
    echo "ERROR: 请先在 frontend/ 安装依赖或安装 pnpm" >&2
    exit 1
fi

# 2. 临时替换 web/dist 供 //go:embed 嵌入，退出时无条件还原工作区
WEB_BACKUP="$(mktemp -d)"
restore_web_dist() {
    rm -rf "$REPO_ROOT/web/dist"
    cp -R "$WEB_BACKUP/dist" "$REPO_ROOT/web/dist"
    rm -rf "$WEB_BACKUP"
}
cp -R "$REPO_ROOT/web/dist" "$WEB_BACKUP/dist"
trap restore_web_dist EXIT

rm -rf "$REPO_ROOT/web/dist"
cp -R "$REPO_ROOT/frontend/dist" "$REPO_ROOT/web/dist"

# 3. Go 原生静态交叉编译
mkdir -p "$OUT_DIR"
log "Go 交叉编译 ${TARGET_OS}/${TARGET_ARCH} -> $OUT_BIN ..."
CGO_ENABLED=0 GOOS="$TARGET_OS" GOARCH="$TARGET_ARCH" go build \
    -trimpath \
    -ldflags="-s -w" \
    -o "$OUT_BIN" \
    ./cmd/server

BIN_SIZE="$(du -h "$OUT_BIN" | awk '{print $1}')"
log "编译完成：${OUT_BIN}（大小 ${BIN_SIZE}）"

if [[ -z "${DEPLOY_HOST:-}" ]]; then
    log "未设置 DEPLOY_HOST，仅完成本地构建。"
    echo "如需直传服务器并无感发版，运行："
    echo "  DEPLOY_HOST=ubuntu@<你的服务器IP> ./scripts/deploy-local-build.sh"
    exit 0
fi

REMOTE_DIR="${REMOTE_DIR:-/opt/flow-router}"
REMOTE_TMP="/tmp/flow-router-prebuilt-${TAG_SUFFIX}"

log "压缩上传二进制至 ${DEPLOY_HOST} 并秒速构建镜像 ${IMAGE_TAG}..."
gzip -c "$OUT_BIN" | ssh "$DEPLOY_HOST" "
    set -euo pipefail
    mkdir -p '$REMOTE_TMP'
    trap 'rm -rf \"$REMOTE_TMP\"' EXIT
    gunzip -c > '$REMOTE_TMP/upstream-ops'
    chmod +x '$REMOTE_TMP/upstream-ops'
    cp '$REMOTE_DIR/deploy/Dockerfile.prebuilt' '$REMOTE_TMP/Dockerfile'
    docker build -q -t '$IMAGE_TAG' '$REMOTE_TMP'
    '$REMOTE_DIR/scripts/deploy-zero-downtime.sh' '$IMAGE_TAG'
"

log "远端无感部署完成！镜像: $IMAGE_TAG"
