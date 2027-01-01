// flow-probe 装在服务器上的采集器：旁路读 Caddy 日志和内核里的连接状态，报给 flow-router。
// 它不经手用户请求，停了也不影响任何人。
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/bejix/upstream-ops/backend/netq/collect"
)

func main() {
	logs := flag.String("logs", "/var/log/caddy/sub2api.log,/var/log/caddy/sub2api-direct.log", "Caddy 访问日志，逗号分隔")
	port := flag.Uint("port", 443, "对外的端口")
	url := flag.String("url", "http://127.0.0.1:8418/api/netq/ingest", "flow-router 的上报地址")
	tokenFile := flag.String("token-file", "/etc/flow-probe/token", "上报密钥所在的文件")
	state := flag.String("state", "/var/lib/flow-probe", "存放进度和待送数据的目录")
	backfill := flag.Duration("backfill", 7*24*time.Hour, "第一次运行时补上多久以前的请求")
	flag.Parse()

	token, err := os.ReadFile(*tokenFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "读不到上报密钥：", err)
		os.Exit(1)
	}
	version := "dev"
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 7 {
				version = s.Value[:7]
			}
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	log.Info("flow-probe started", "version", version, "logs", *logs)
	err = collect.New(collect.Config{
		Logs: strings.Split(*logs, ","), Port: uint16(*port), URL: *url, Token: strings.TrimSpace(string(token)),
		StateDir: *state, Backfill: *backfill, Version: version, Log: log,
	}).Run(ctx)
	if err != nil {
		log.Error("flow-probe stopped", "err", err)
		os.Exit(1)
	}
}
