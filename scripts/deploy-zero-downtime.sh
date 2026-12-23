#!/usr/bin/env bash
# Flow Router 蓝绿无感发布 / 回滚脚本
#
# 用法：
#   ./scripts/deploy-zero-downtime.sh edge                              # 拉取 ghcr.io/laitekin/flow-router:edge 并无感切换
#   ./scripts/deploy-zero-downtime.sh sha-5018e13                       # 拉取指定 commit 镜像并无感切换
#   ./scripts/deploy-zero-downtime.sh flow-router:local-5018e13         # 使用本地已加载/打包的镜像无感切换
#   ./scripts/deploy-zero-downtime.sh --rollback                        # 无感回滚到上一个版本
#   ./scripts/deploy-zero-downtime.sh --status                          # 查看当前蓝绿槽位与活跃连接
#
# 可选环境变量：
#   APP_DIR=/opt/flow-router            部署根目录（默认取脚本上级目录）
#   DEFAULT_IMAGE_REPO=ghcr.io/laitekin/flow-router
#   DRAIN_MAX_SECONDS=120               切流后等待旧槽位 SSE 长连接自然结束的最长秒数
#   HEALTH_WAIT_SECONDS=60              等待新槽位就绪的最长秒数
#   NO_PULL=1                           强制跳过 docker pull（仅用本地镜像）

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
APP_DIR="${APP_DIR:-$(cd "$SCRIPT_DIR/.." && pwd)}"
COMPOSE_FILE="${COMPOSE_FILE:-$APP_DIR/deploy/docker-compose.bluegreen.yml}"
ENV_FILE="${ENV_FILE:-$APP_DIR/.env}"
STATE_DIR="$APP_DIR/deploy/nginx/state"
SLOTS_ENV="$STATE_DIR/slots.env"
UPSTREAM_CONF="$STATE_DIR/upstream.conf"
ACTIVE_SLOT_FILE="$STATE_DIR/active_slot"
ACTIVE_IMAGE_FILE="$STATE_DIR/active_image"
PREV_IMAGE_FILE="$STATE_DIR/previous_image"
LOCK_FILE="$APP_DIR/.deploy.lock"

DEFAULT_IMAGE_REPO="${DEFAULT_IMAGE_REPO:-ghcr.io/laitekin/flow-router}"
DRAIN_MAX_SECONDS="${DRAIN_MAX_SECONDS:-120}"
HEALTH_WAIT_SECONDS="${HEALTH_WAIT_SECONDS:-60}"
NO_PULL="${NO_PULL:-0}"

log()  { printf '[%s] %s\n' "$(date '+%H:%M:%S')" "$*"; }
fail() { printf '[%s] ERROR: %s\n' "$(date '+%H:%M:%S')" "$*" >&2; exit 1; }

compose_cmd() {
    local args=(-f "$COMPOSE_FILE" --env-file "$ENV_FILE")
    if [[ -f "$SLOTS_ENV" ]]; then
        args+=(--env-file "$SLOTS_ENV")
    fi
    docker compose "${args[@]}" "$@"
}

container_running() {
    [[ "$(docker inspect -f '{{.State.Running}}' "$1" 2>/dev/null || echo false)" == "true" ]]
}

container_image() {
    docker inspect -f '{{.Config.Image}}' "$1" 2>/dev/null || true
}

active_conns_on_8418() {
    local cname="$1"
    local pid
    pid="$(docker inspect -f '{{.State.Pid}}' "$cname" 2>/dev/null || echo 0)"
    if [[ -z "$pid" || "$pid" == "0" ]]; then
        echo 0
        return
    fi
    local out=""
    if out="$(sudo -n nsenter -t "$pid" -n ss -Htn state established '( sport = :8418 )' 2>/dev/null)"; then
        printf '%s' "$out" | awk 'NF {c++} END {print c+0}'
    elif out="$(nsenter -t "$pid" -n ss -Htn state established '( sport = :8418 )' 2>/dev/null)"; then
        printf '%s' "$out" | awk 'NF {c++} END {print c+0}'
    else
        echo -1
    fi
}

show_status() {
    local active_slot active_img prev_img
    active_slot="$(cat "$ACTIVE_SLOT_FILE" 2>/dev/null || echo 'uninitialized')"
    active_img="$(cat "$ACTIVE_IMAGE_FILE" 2>/dev/null || echo '-')"
    prev_img="$(cat "$PREV_IMAGE_FILE" 2>/dev/null || echo '-')"
    echo "Active slot   : $active_slot"
    echo "Active image  : $active_img"
    echo "Previous image: $prev_img"
    echo "--- Containers ---"
    docker ps -a --format 'table {{.Names}}\t{{.Image}}\t{{.Status}}' | grep -E 'NAMES|flow-router-(proxy|blue|green|app-1|postgres|redis)' || true
    for c in flow-router-blue flow-router-green flow-router-app-1; do
        if container_running "$c"; then
            local conns
            conns="$(active_conns_on_8418 "$c")"
            echo "Established :8418 on $c: $conns"
        fi
    done
}

resolve_image_ref() {
    local input="$1"
    if [[ "$input" == *"/"* || "$input" == *":"* ]]; then
        echo "$input"
    else
        echo "${DEFAULT_IMAGE_REPO}:${input}"
    fi
}

pull_image_if_needed() {
    local image="$1"
    if [[ "$NO_PULL" == "1" ]]; then
        docker image inspect "$image" >/dev/null 2>&1 || fail "NO_PULL=1 但本地不存在镜像: $image"
        log "使用本地镜像（NO_PULL=1）: $image"
        return
    fi

    # 没有 registry 前缀（如 flow-router:local-xxx）说明是本地构建的镜像，直接校验本地存在
    local first_seg="${image%%/*}"
    if [[ "$image" != *"/"* ]] || [[ "$first_seg" != *"."* && "$first_seg" != *":"* && "$first_seg" != "localhost" ]]; then
        docker image inspect "$image" >/dev/null 2>&1 || fail "本地不存在镜像: $image"
        log "使用本地镜像: $image"
        return
    fi

    log "拉取远端镜像: $image"
    if docker pull "$image" >/dev/null 2>&1; then
        log "镜像拉取完成: $image"
        return
    fi

    # 若宿主机 ~/.docker/config.json 残留了过期凭证，尝试匿名拉取公开镜像（不修改宿主机配置）
    log "默认凭证拉取失败，尝试匿名拉取公开镜像: $image"
    local tmpdc
    tmpdc="$(mktemp -d)"
    if DOCKER_CONFIG="$tmpdc" docker pull "$image"; then
        rm -rf "$tmpdc"
        log "匿名拉取完成: $image"
        return
    fi
    rm -rf "$tmpdc"
    fail "无法拉取镜像: $image"
}

write_upstream_atomic() {
    local service_name="$1"
    local tmp="$STATE_DIR/upstream.conf.tmp.$$"
    cat >"$tmp" <<EOF
upstream flow_router_backend {
    zone flow_router_backend 64k;
    server ${service_name}:8418 resolve;
    keepalive 64;
}
EOF
    mv -f "$tmp" "$UPSTREAM_CONF"
}

save_slots_env() {
    local blue_img="$1"
    local green_img="$2"
    local tmp="$STATE_DIR/slots.env.tmp.$$"
    cat >"$tmp" <<EOF
FLOW_ROUTER_BLUE_IMAGE=${blue_img}
FLOW_ROUTER_GREEN_IMAGE=${green_img}
EOF
    mv -f "$tmp" "$SLOTS_ENV"
}

wait_container_healthy() {
    local cname="$1"
    local deadline=$((SECONDS + HEALTH_WAIT_SECONDS))
    log "等待容器就绪并探活 /healthz 与 / : $cname（超时 ${HEALTH_WAIT_SECONDS}s）"
    while (( SECONDS < deadline )); do
        if ! container_running "$cname"; then
            log "容器已异常退出: $cname"
            docker logs --tail 40 "$cname" 2>&1 || true
            return 1
        fi
        if docker exec "$cname" wget -qO- http://127.0.0.1:8418/healthz 2>/dev/null | grep -q '"status":"ok"'; then
            if docker exec "$cname" wget -q -O /dev/null http://127.0.0.1:8418/ 2>/dev/null; then
                log "探活通过（/healthz + 前端首页均 200 OK）: $cname"
                return 0
            fi
        fi
        sleep 1
    done
    log "探活超时: $cname"
    docker logs --tail 40 "$cname" 2>&1 || true
    return 1
}

drain_and_stop_container() {
    local cname="$1"
    if ! container_running "$cname"; then
        docker rm -f "$cname" >/dev/null 2>&1 || true
        return 0
    fi

    log "开始优雅排干旧槽位活跃连接: $cname（最长 ${DRAIN_MAX_SECONDS}s）"
    sleep 2
    local deadline=$((SECONDS + DRAIN_MAX_SECONDS))
    local warned_no_ss=0
    while (( SECONDS < deadline )); do
        local conns
        conns="$(active_conns_on_8418 "$cname")"
        if [[ "$conns" == "0" ]]; then
            log "旧槽位活跃连接已归零: $cname"
            break
        elif [[ "$conns" == "-1" ]]; then
            if [[ "$warned_no_ss" == "0" ]]; then
                log "无法读取容器 socket 计数，静默等待 15s 让在途请求完成..."
                warned_no_ss=1
            fi
            sleep 15
            break
        else
            log "旧槽位仍有 ${conns} 个活跃连接（如 SSE 流），继续等待排干..."
            sleep 2
        fi
    done

    log "发送 SIGTERM 优雅停止并清理旧槽位: $cname"
    docker stop -t 120 "$cname" >/dev/null 2>&1 || true
    docker rm -f "$cname" >/dev/null 2>&1 || true
}

# ---- CLI 解析 ----
if [[ $# -lt 1 ]]; then
    echo "用法: $0 <image-or-tag> | --rollback | --status"
    exit 1
fi

case "$1" in
    --status)
        show_status
        exit 0
        ;;
    --rollback)
        [[ -f "$PREV_IMAGE_FILE" ]] || fail "没有可回滚的历史版本记录 ($PREV_IMAGE_FILE)"
        TARGET_IMAGE="$(cat "$PREV_IMAGE_FILE")"
        [[ -n "$TARGET_IMAGE" ]] || fail "历史版本记录为空"
        log "准备无感回滚至: $TARGET_IMAGE"
        ;;
    -h|--help)
        sed -n '2,18p' "$0"
        exit 0
        ;;
    *)
        TARGET_IMAGE="$(resolve_image_ref "$1")"
        ;;
esac

[[ -f "$COMPOSE_FILE" ]] || fail "找不到 compose 文件: $COMPOSE_FILE"
[[ -f "$ENV_FILE" ]] || fail "找不到环境文件: $ENV_FILE"
mkdir -p "$STATE_DIR"

# 互斥锁防止并发发版冲突
exec 9>"$LOCK_FILE"
flock -n 9 || fail "已有另一个发布任务正在执行 ($LOCK_FILE)"

pull_image_if_needed "$TARGET_IMAGE"

# 确保 postgres / redis 在线（不触碰已运行的健康容器）
compose_cmd up -d postgres redis >/dev/null

# 读取当前各槽镜像记录
CUR_BLUE_IMAGE="$(grep -E '^FLOW_ROUTER_BLUE_IMAGE=' "$SLOTS_ENV" 2>/dev/null | cut -d= -f2- || echo "$TARGET_IMAGE")"
CUR_GREEN_IMAGE="$(grep -E '^FLOW_ROUTER_GREEN_IMAGE=' "$SLOTS_ENV" 2>/dev/null | cut -d= -f2- || echo "$TARGET_IMAGE")"

# 分支 1：首次从裸容器 flow-router-app-1 迁移到蓝绿代理架构
if ! container_running "flow-router-proxy"; then
    log "检测到首次部署蓝绿代理架构（flow-router-proxy 尚未运行）"
    LEGACY_IMAGE="$(container_image "flow-router-app-1")"
    TARGET_SLOT="blue"
    TARGET_SERVICE="app-blue"
    TARGET_CONTAINER="flow-router-blue"

    save_slots_env "$TARGET_IMAGE" "$CUR_GREEN_IMAGE"
    log "先启动蓝槽 ($TARGET_CONTAINER, image=$TARGET_IMAGE)，旧容器仍继续承接流量..."
    compose_cmd --profile blue up -d --no-deps --force-recreate "$TARGET_SERVICE"

    if ! wait_container_healthy "$TARGET_CONTAINER"; then
        log "蓝槽启动失败，清理蓝槽并保持现有线上不受影响"
        docker rm -f "$TARGET_CONTAINER" >/dev/null 2>&1 || true
        fail "首次迁移中止"
    fi

    write_upstream_atomic "$TARGET_SERVICE"

    # 离线校验 Nginx 配置无误后再做端口交接（加入 flow-router_default 以启用 127.0.0.11 DNS）
    docker run --rm --network flow-router_default \
        -v "$APP_DIR/deploy/nginx/nginx.conf:/etc/nginx/nginx.conf:ro" \
        -v "$STATE_DIR:/etc/nginx/flow-router:ro" \
        nginx:1.27-alpine nginx -t || {
            docker rm -f "$TARGET_CONTAINER" >/dev/null 2>&1 || true
            fail "Nginx 配置预检失败，已中止迁移"
        }

    log "执行一次性入口交接：释放旧 flow-router-app-1 端口并立即拉起 flow-router-proxy..."
    if docker inspect flow-router-app-1 >/dev/null 2>&1; then
        docker stop -t 15 flow-router-app-1 >/dev/null 2>&1 || true
        docker rm -f flow-router-app-1 >/dev/null 2>&1 || true
    fi
    docker rm -f flow-router-proxy >/dev/null 2>&1 || true
    compose_cmd up -d --no-deps proxy

    # 等待 proxy 端到端通过 /healthz
    for _ in $(seq 1 30); do
        if docker exec flow-router-proxy wget -qO- http://127.0.0.1:8418/healthz 2>/dev/null | grep -q '"status":"ok"'; then
            break
        fi
        sleep 0.5
    done
    docker exec flow-router-proxy wget -qO- http://127.0.0.1:8418/healthz 2>/dev/null | grep -q '"status":"ok"' \
        || fail "flow-router-proxy 端到端健康检查未通过！"

    echo "$TARGET_SLOT" >"$ACTIVE_SLOT_FILE"
    echo "$TARGET_IMAGE" >"$ACTIVE_IMAGE_FILE"
    if [[ -n "$LEGACY_IMAGE" ]]; then
        echo "$LEGACY_IMAGE" >"$PREV_IMAGE_FILE"
    fi

    log "蓝绿代理迁移与首发完成！当前活跃: $TARGET_CONTAINER ($TARGET_IMAGE)"
    [[ -n "$LEGACY_IMAGE" ]] && log "如需无感回滚至旧版，随时执行: $0 --rollback ($LEGACY_IMAGE)"
    exit 0
fi

# 分支 2：标准蓝绿无感热切换（0 停机、0 断流）
ACTIVE_SLOT="$(cat "$ACTIVE_SLOT_FILE" 2>/dev/null || echo '')"
if [[ "$ACTIVE_SLOT" != "blue" && "$ACTIVE_SLOT" != "green" ]]; then
    if container_running "flow-router-blue"; then
        ACTIVE_SLOT="blue"
    elif container_running "flow-router-green"; then
        ACTIVE_SLOT="green"
    else
        ACTIVE_SLOT="green"
    fi
fi

if [[ "$ACTIVE_SLOT" == "blue" ]]; then
    OLD_SLOT="blue"
    OLD_SERVICE="app-blue"
    OLD_CONTAINER="flow-router-blue"
    TARGET_SLOT="green"
    TARGET_SERVICE="app-green"
    TARGET_CONTAINER="flow-router-green"
    save_slots_env "$CUR_BLUE_IMAGE" "$TARGET_IMAGE"
else
    OLD_SLOT="green"
    OLD_SERVICE="app-green"
    OLD_CONTAINER="flow-router-green"
    TARGET_SLOT="blue"
    TARGET_SERVICE="app-blue"
    TARGET_CONTAINER="flow-router-blue"
    save_slots_env "$TARGET_IMAGE" "$CUR_GREEN_IMAGE"
fi

OLD_IMAGE="$(cat "$ACTIVE_IMAGE_FILE" 2>/dev/null || container_image "$OLD_CONTAINER")"
log "无感切换计划: ${OLD_SLOT} (${OLD_IMAGE:-unknown}) -> ${TARGET_SLOT} (${TARGET_IMAGE})"

# 1. 启动备用槽位
compose_cmd --profile "$TARGET_SLOT" up -d --no-deps --force-recreate "$TARGET_SERVICE"

# 2. 探活备用槽位（失败立即回退清理，线上完全无感）
if ! wait_container_healthy "$TARGET_CONTAINER"; then
    log "新槽位探活失败，已清理 $TARGET_CONTAINER，线上继续由 $OLD_CONTAINER 服务"
    docker rm -f "$TARGET_CONTAINER" >/dev/null 2>&1 || true
    fail "发布中止（零影响）"
fi

# 3. 原子切 upstream 并热重载 Nginx
OLD_UPSTREAM_BACKUP="$STATE_DIR/upstream.conf.prev.$$"
cp -f "$UPSTREAM_CONF" "$OLD_UPSTREAM_BACKUP" 2>/dev/null || true
write_upstream_atomic "$TARGET_SERVICE"

if ! docker exec flow-router-proxy nginx -t >/dev/null 2>&1; then
    mv -f "$OLD_UPSTREAM_BACKUP" "$UPSTREAM_CONF" 2>/dev/null || true
    docker rm -f "$TARGET_CONTAINER" >/dev/null 2>&1 || true
    fail "Nginx 语法校验失败，已恢复原 upstream，发布中止"
fi
rm -f "$OLD_UPSTREAM_BACKUP"

log "热重载 flow-router-proxy，毫秒级切流至 $TARGET_SERVICE（在途旧连接留在 $OLD_CONTAINER 继续完成）"
docker exec flow-router-proxy nginx -s reload

# 4. 校验切流后经 proxy 端到端健康
if ! docker exec flow-router-proxy wget -qO- http://127.0.0.1:8418/healthz 2>/dev/null | grep -q '"status":"ok"'; then
    log "WARNING: 切流后 proxy 探活异常，立即自动切回 $OLD_SERVICE！"
    write_upstream_atomic "$OLD_SERVICE"
    docker exec flow-router-proxy nginx -s reload || true
    docker rm -f "$TARGET_CONTAINER" >/dev/null 2>&1 || true
    fail "切流验证失败，已自动回切至 $OLD_CONTAINER"
fi

# 5. 持久化状态
echo "$TARGET_SLOT" >"$ACTIVE_SLOT_FILE"
echo "$TARGET_IMAGE" >"$ACTIVE_IMAGE_FILE"
if [[ -n "$OLD_IMAGE" && "$OLD_IMAGE" != "$TARGET_IMAGE" ]]; then
    echo "$OLD_IMAGE" >"$PREV_IMAGE_FILE"
fi

# 6. 优雅排干并清理旧槽位
drain_and_stop_container "$OLD_CONTAINER"

log "无感部署成功！当前活跃槽位: ${TARGET_SLOT} (${TARGET_IMAGE})"
