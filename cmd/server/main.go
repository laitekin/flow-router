package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/bejix/upstream-ops/backend/api"
	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/balancealert"
	"github.com/bejix/upstream-ops/backend/channel"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/gateway"
	"github.com/bejix/upstream-ops/backend/gateway/plugin"
	"github.com/bejix/upstream-ops/backend/kv"
	"github.com/bejix/upstream-ops/backend/logger"
	"github.com/bejix/upstream-ops/backend/monitor"
	"github.com/bejix/upstream-ops/backend/netq"
	"github.com/bejix/upstream-ops/backend/notify"
	"github.com/bejix/upstream-ops/backend/plaza"
	"github.com/bejix/upstream-ops/backend/runtimeconfig"
	"github.com/bejix/upstream-ops/backend/scheduler"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/bejix/upstream-ops/web"
	"github.com/gin-gonic/gin"

	// 注册 connector 实现。
	_ "github.com/bejix/upstream-ops/backend/connector/newapi"
	_ "github.com/bejix/upstream-ops/backend/connector/sub2api"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "migrate-db" {
		os.Exit(runMigrateDB(os.Args[2:]))
	}
	configPath := flag.String("config", "", "path to config.yaml (optional; env vars also supported)")
	printNetqToken := flag.Bool("netq-token", false, "print the token flow-probe uses to report, then exit")
	flag.Parse()

	cfg, usedConfigPath, err := config.LoadWithPath(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config failed: %v\n", err)
		os.Exit(1)
	}
	resolvedConfigPath := config.ResolvePath(*configPath, usedConfigPath)

	if *printNetqToken {
		fmt.Println(netq.IngestToken(cfg.Security.AppSecret))
		return
	}

	log := logger.New(cfg.Log.Level, cfg.Log.Format)
	log.Info("starting UpstreamOps", "port", cfg.Server.Port, "mode", cfg.Server.Mode)

	if _, err := os.Stat(resolvedConfigPath); errors.Is(err, os.ErrNotExist) {
		if err := config.Save(resolvedConfigPath, cfg); err != nil {
			log.Error("create config failed", "path", resolvedConfigPath, "err", err)
			os.Exit(1)
		}
		log.Info("config created", "path", resolvedConfigPath)
	}

	cipher, err := crypto.NewCipher(cfg.Security.AppSecret)
	if err != nil {
		log.Error("init cipher failed (set APP_SECRET)", "err", err)
		os.Exit(1)
	}

	// Auth：默认禁用（AUTH_ENABLED=false），所有 /api/* 免 token；
	// 显式开启时账号/密码必填，token secret 缺省回退到 AppSecret。
	var authSvc *auth.Service
	if cfg.Auth.Enabled {
		tokenSecret := cfg.Auth.TokenSecret
		if tokenSecret == "" {
			tokenSecret = cfg.Security.AppSecret
		}
		authSvc, err = auth.New(
			cfg.Auth.Username,
			cfg.Auth.Password,
			tokenSecret,
			time.Duration(cfg.Auth.SessionTTLHours)*time.Hour,
		)
		if err != nil {
			log.Error("init auth failed (set ADMIN_USERNAME / ADMIN_PASSWORD or AUTH_ENABLED=false)", "err", err)
			os.Exit(1)
		}
		log.Info("auth enabled", "username", cfg.Auth.Username)
	} else {
		log.Warn("auth disabled — all /api/* endpoints are open; set AUTH_ENABLED=true for production exposure")
	}

	db, err := storage.Open(cfg.Database.ToStorageConfig())
	if err != nil {
		log.Error("open database failed", "err", err)
		os.Exit(1)
	}
	if err := storage.AutoMigrate(db); err != nil {
		log.Error("auto migrate failed", "err", err)
		os.Exit(1)
	}
	warnIfLegacySQLiteLeftBehind(log, cfg.Database, db)

	// 可选 Redis：缓存 / 节流 / 任务锁。未配置或连不上时回落进程内内存，不影响启动。
	kvStore := kv.Open(context.Background(), cfg.Redis.ToKV(), log)
	defer kvStore.Close()
	log.Info("kv backend ready", "backend", kvStore.Backend())

	channels := storage.NewChannels(db)
	authSessions := storage.NewAuthSessions(db)
	captchas := storage.NewCaptchas(db)
	notifies := storage.NewNotifications(db)
	announcements := storage.NewUpstreamAnnouncements(db)
	rates := storage.NewRates(db)
	monLogs := storage.NewMonitorLogs(db)
	gatewayGroups := storage.NewGatewayGroups(db)
	gatewayKeys := storage.NewGatewayKeys(db)
	gatewayRoutes := storage.NewGatewayRoutes(db)
	gatewayProviders := storage.NewGatewayProviders(db)
	gatewayUsage := storage.NewGatewayUsageLogs(db)
	modelPrices := storage.NewModelPriceOverrides(db)

	channelSvc := channel.NewService(channels, authSessions, captchas, rates, monLogs, cipher)
	channelSvc.UpdateProxyConfig(cfg.Proxy)
	channelSvc.UpdateUpstreamConfig(cfg.Upstream)
	gatewaySvc := gateway.NewService(gatewayGroups, gatewayKeys, gatewayRoutes, gatewayUsage, modelPrices, channels, channelSvc, cipher, log)
	gatewaySvc.SetProviders(gatewayProviders)
	gatewaySvc.SetKV(kvStore)
	gatewaySvc.Plugins = plugin.NewManager(plugin.Deps{
		Repo: storage.NewGatewayPlugins(db), Cipher: cipher, KV: kvStore, Log: log, Builtin: plugin.Builtin(),
	})
	gatewaySvc.Plugins.Start()
	defer gatewaySvc.Plugins.Stop()
	// 密钥 / 分组的任何写入都让鉴权缓存立即失效（Redis 时所有实例同时生效）
	if err := storage.OnGatewayAuthChange(db, gatewaySvc.InvalidateAuthCache); err != nil {
		log.Error("register auth cache invalidation failed", "err", err)
		os.Exit(1)
	}
	gatewaySvc.UpdateProxyConfig(cfg.Proxy)
	gatewaySvc.UpdateUpstreamConfig(cfg.Upstream)
	gatewaySvc.UpdateGatewayConfig(cfg.Gateway)
	gatewaySvc.StartPricing(cfg.Pricing)
	defer gatewaySvc.Stop()
	dispatcher := notify.NewDispatcher(notifies, cipher, log, notify.PolicyFromConfig(cfg.App.NotificationPrefix, cfg.Notifications))
	dispatcher.UpdateProxyConfig(cfg.Proxy)
	monitorSvc := monitor.NewService(channels, announcements, rates, monLogs, channelSvc, dispatcher, log)
	// 余额分级提醒：监控刷新余额后评估、网关实时上报耗尽、调度器每分钟节拍
	balanceAlerts := balancealert.New(balancealert.Deps{
		States:     storage.NewBalanceAlerts(db),
		Channels:   channels,
		Providers:  gatewayProviders,
		Rates:      rates,
		Usage:      gatewayUsage,
		Groups:     gatewayGroups,
		Routes:     gatewayRoutes,
		Dispatcher: dispatcher,
		Gateway:    gatewaySvc,
		Log:        log,
	})
	monitorSvc.SetBalanceEvaluator(balanceAlerts)
	gatewaySvc.BalanceAlerts = balanceAlerts
	plazaSvc := plaza.New(storage.NewSub2APISites(db), storage.NewSub2APIChanges(db), cipher, log)
	netqSvc := netq.New(storage.NewNetq(db), plazaSvc.UsageFeed, log)
	netqSvc.UseNotify(dispatcher.Dispatch)
	plazaSvc.UseUserChanges(storage.NewSub2APIUserChanges(db))
	plazaSvc.UseCacheWrites(storage.NewCacheWrites(db), dispatcher.Dispatch)
	plazaSvc.UseCosts(storage.NewSub2APICosts(db), func(model string) plaza.ListPrice {
		p := gatewaySvc.Pricing.Resolve(model)
		return plaza.ListPrice{Input: p.InputPricePerToken, Output: p.OutputPricePerToken, CacheRead: p.CacheReadPricePerToken, CacheWrite: p.CacheCreationPricePerToken,
			Guess: !gatewaySvc.Pricing.Known(model)}
	})

	schedulerFactory := func(scfg config.SchedulerConfig, pcfg config.ProxyConfig) *scheduler.Scheduler {
		sch := scheduler.New(scfg, monitorSvc, monLogs, rates, notifies, announcements, captchas, cipher, gatewaySvc, pcfg, log)
		sch.SetKV(kvStore)
		sch.SetBalanceAlerts(balanceAlerts)
		sch.SetCacheWrites(plazaSvc)
		sch.SetNetq(netqSvc)
		return sch
	}
	sch := schedulerFactory(cfg.Scheduler, cfg.Proxy)
	if err := sch.Start(); err != nil {
		log.Error("start scheduler failed", "err", err)
		os.Exit(1)
	}
	defer sch.Stop()

	runtimeMgr := runtimeconfig.New(
		resolvedConfigPath,
		cfg.Security.AppSecret,
		log,
		dispatcher,
		channelSvc,
		gatewaySvc,
		authSvc,
		sch,
		cfg.Proxy,
		cfg.Upstream,
		cfg.Gateway,
		schedulerFactory,
	)

	gin.SetMode(cfg.Server.Mode)
	router := gin.New()
	router.Use(gin.Recovery())
	if len(cfg.Server.TrustedProxies) > 0 {
		_ = router.SetTrustedProxies(cfg.Server.TrustedProxies)
	}

	// 仅在嵌入了真实前端产物时挂载静态 handler。
	// 本地 `go run` 跑出来的二进制 dist 是空占位，此时由 vite dev server 接管 :3010。
	var frontendFS fs.FS
	if web.HasFrontend() {
		frontendFS = web.DistFS()
		log.Info("frontend embedded, serving SPA on /")
	} else {
		log.Info("no embedded frontend, run vite dev server separately for UI")
	}

	api.Register(router, &api.Deps{
		DB:            db,
		Cipher:        cipher,
		Runtime:       runtimeMgr,
		Channels:      channels,
		Sessions:      authSessions,
		Captchas:      captchas,
		Notifies:      notifies,
		Announcements: announcements,
		Rates:         rates,
		MonLogs:       monLogs,
		ChannelSvc:    channelSvc,
		Monitor:       monitorSvc,
		Dispatcher:    dispatcher,
		Gateway:       gatewaySvc,
		GatewayGroups: gatewayGroups,
		GatewayKeys:   gatewayKeys,
		GatewayUsage:  gatewayUsage,
		ModelPrices:   modelPrices,
		BalanceAlerts: balanceAlerts,
		Plaza:         plazaSvc,
		Netq:          netqSvc,
		NetqToken:     netq.IngestToken(cfg.Security.AppSecret),
		KV:            kvStore,
		Log:           log,
		Frontend:      frontendFS,
	})

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Server.Port),
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("http server error", "err", err)
			os.Exit(1)
		}
	}()
	log.Info("http server listening", "addr", srv.Addr)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	shutdownTimeout := cfg.Server.ShutdownTimeout()
	log.Info("shutdown signal received", "timeout", shutdownTimeout)

	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Error("http shutdown error", "err", err)
	}
	log.Info("bye")
}
