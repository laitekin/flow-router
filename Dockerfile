# 一体化镜像：前端 build → 嵌入 Go 二进制 → alpine 运行时
#
# 三阶段构建：
#   1) frontend-builder — node + pnpm 跑 `vite build`，产物在 /web/dist
#   2) go-builder       — 把 dist 拷到 web/dist，go build 通过 //go:embed 嵌入二进制
#   3) runtime          — 极小 alpine 镜像只放一个静态二进制
#
# 由于第二阶段需要 frontend 产物，构建 context 必须是 repo 根目录：
#   docker build -t upstream-ops:dev .
#   或在 docker-compose 里写 context: .

# ---------- Stage 1: 前端 ----------
# 前端产物是纯静态文件（架构无关），固定在 $BUILDPLATFORM 原生编译，
# 避免多架构构建时 Node/pnpm 在 QEMU 模拟 arm64 下死锁或耗时数小时。
FROM --platform=$BUILDPLATFORM node:20-alpine AS frontend-builder
WORKDIR /web

# pnpm-workspace.yaml 用了 allowBuilds: 这种 pnpm 10.4+ 才支持的字段，
# corepack 默认的 pnpm shim 版本可能太旧，显式 pin 一个已知兼容版本。
RUN corepack enable && corepack prepare pnpm@10.4.0 --activate

# 先拷依赖清单走缓存层
COPY frontend/package.json frontend/pnpm-lock.yaml frontend/pnpm-workspace.yaml ./
# 不用 --frozen-lockfile：lockfile 不严格匹配时只警告不报错；
# 在 CI 里如果发现 lockfile 已经稳定可信，可以改回 --frozen-lockfile 锁定可复现性。
RUN pnpm install --no-frozen-lockfile

# 再拷源码，build 产物在 /web/dist
COPY frontend/ ./
RUN pnpm build

# ---------- Stage 2: 后端 ----------
# 在 $BUILDPLATFORM 上使用 Go 原生交叉编译（GOARCH=$TARGETARCH），无需 QEMU。
FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS go-builder
ARG TARGETOS=linux
ARG TARGETARCH=amd64
WORKDIR /src

# 先 go.mod / go.sum 走缓存
COPY go.mod go.sum ./
RUN go mod download

# 然后整份源码
COPY . ./

# 关键：把前端 dist 替换掉占位的 web/dist，让 //go:embed 抓到真东西
RUN rm -rf ./web/dist
COPY --from=frontend-builder /web/dist ./web/dist

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build \
        -trimpath \
        -ldflags="-s -w" \
        -o /out/upstream-ops \
        ./cmd/server

# 装在宿主机上的线路采集器，用 docker cp 取出来
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/flow-probe ./cmd/flow-probe

# ---------- Stage 3: 运行时 ----------
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata wget && \
    mkdir -p /app/data
WORKDIR /app
COPY --from=go-builder /out/upstream-ops /out/flow-probe /usr/local/bin/
EXPOSE 8418
ENTRYPOINT ["upstream-ops"]
