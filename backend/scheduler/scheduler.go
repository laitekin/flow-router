// Package scheduler 用 robfig/cron 触发周期性扫描。
package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/bejix/upstream-ops/backend/captcha"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/kv"
	"github.com/bejix/upstream-ops/backend/monitor"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/robfig/cron/v3"
)

// Scheduler 周期性任务调度器。
type Scheduler struct {
	cfg           config.SchedulerConfig
	log           *slog.Logger
	cron          *cron.Cron
	monitor       *monitor.Service
	balanceAlerts balanceAlertTicker
	cacheWrites   cacheWriteScanner
	netq          netqTicker
	monLogs       *storage.MonitorLogs
	rates         *storage.Rates
	notifies      *storage.Notifications
	announcements *storage.UpstreamAnnouncements
	captchas      *storage.Captchas
	cipher        *crypto.Cipher
	gatewayResort gatewayRateResortService
	proxy         config.ProxyConfig
	// kv 用于任务锁：多实例共用一个数据库时同一任务只在一个实例上跑；nil 时不加锁
	kv kv.Store
}

// jobLockTTL 任务锁的兜底过期时间：任务本身 5 分钟超时，正常结束会主动释放；
// 持锁实例崩溃时最多这么久后别的实例能接手。
const jobLockTTL = 10 * time.Minute

// SetKV 注入任务锁后端（Redis 时跨实例互斥，内存时只防同一进程内任务重叠）。
func (s *Scheduler) SetKV(store kv.Store) { s.kv = store }

// locked 包一层分布式锁：拿不到锁说明别的实例（或上一轮）正在跑，本轮跳过。
// kv 出错时照常执行，宁可重复也不漏跑。
func (s *Scheduler) locked(name string, fn func()) func() {
	return func() {
		if s.kv == nil {
			fn()
			return
		}
		release, ok, err := kv.Lock(context.Background(), s.kv, "sched:lock:"+name, jobLockTTL)
		if err != nil {
			s.log.Warn("scheduler lock unavailable, running anyway", "job", name, "err", err)
			fn()
			return
		}
		if !ok {
			s.log.Debug("scheduler job skipped: held by another run", "job", name)
			return
		}
		defer release()
		fn()
	}
}

// balanceAlertTicker 余额分级提醒的每分钟节拍（紧急渠道加密采样 + 直连渠道预算估算）。
type balanceAlertTicker interface {
	Tick(ctx context.Context, refresh func(ctx context.Context, channelIDs []uint))
}

// SetBalanceAlerts 接入余额分级提醒节拍；须在 Start 之前调用。
func (s *Scheduler) SetBalanceAlerts(t balanceAlertTicker) { s.balanceAlerts = t }

// cacheWriteScanner 每分钟看一遍 sub2api 的用量，找出换号池造成的大缓存写。
type cacheWriteScanner interface {
	ScanCacheWrites(ctx context.Context)
}

// SetCacheWrites 接入大缓存写扫描；须在 Start 之前调用。
func (s *Scheduler) SetCacheWrites(c cacheWriteScanner) { s.cacheWrites = c }

// netqTicker 线路质量：每分钟认出请求是谁发的，并清理过期数据。
type netqTicker interface {
	Tick(ctx context.Context)
}

// SetNetq 接入线路质量；须在 Start 之前调用。
func (s *Scheduler) SetNetq(n netqTicker) { s.netq = n }

// gatewayRateResortService 倍率扫描后重排开启了「渠道分组价格倍率重排」的网关组。
type gatewayRateResortService interface {
	ResortRoutesOnRateScan(ctx context.Context)
}

// New 构造调度器。
func New(
	cfg config.SchedulerConfig,
	m *monitor.Service,
	monLogs *storage.MonitorLogs,
	rates *storage.Rates,
	notifies *storage.Notifications,
	announcements *storage.UpstreamAnnouncements,
	captchas *storage.Captchas,
	cipher *crypto.Cipher,
	gatewayResort gatewayRateResortService,
	proxy config.ProxyConfig,
	log *slog.Logger,
) *Scheduler {
	return &Scheduler{
		cfg:           cfg,
		log:           log,
		cron:          cron.New(cron.WithSeconds()),
		monitor:       m,
		monLogs:       monLogs,
		rates:         rates,
		notifies:      notifies,
		announcements: announcements,
		captchas:      captchas,
		cipher:        cipher,
		gatewayResort: gatewayResort,
		proxy:         proxy,
	}
}

// Start 注册 cron 任务并启动。
func (s *Scheduler) Start() error {
	if s.cfg.BalanceCron != "" {
		if _, err := s.cron.AddFunc(s.cfg.BalanceCron, s.locked("balance", s.runBalance)); err != nil {
			return err
		}
	}
	if s.balanceAlerts != nil {
		if _, err := s.cron.AddFunc("23 * * * * *", s.locked("balance_alerts", s.runBalanceAlerts)); err != nil {
			return err
		}
	}
	if s.cacheWrites != nil {
		if _, err := s.cron.AddFunc("41 * * * * *", s.locked("cache_writes", s.runCacheWrites)); err != nil {
			return err
		}
	}
	if s.netq != nil {
		if _, err := s.cron.AddFunc("53 * * * * *", s.locked("netq", s.runNetq)); err != nil {
			return err
		}
	}
	if s.cfg.RateCron != "" {
		if _, err := s.cron.AddFunc(s.cfg.RateCron, s.locked("rates", s.runRates)); err != nil {
			return err
		}
	}
	if s.cfg.Retention.Cron != "" && s.hasRetention() {
		if _, err := s.cron.AddFunc(s.cfg.Retention.Cron, s.locked("retention", s.runRetention)); err != nil {
			return err
		}
	}
	s.cron.Start()
	s.log.Info("scheduler started",
		"balanceCron", s.cfg.BalanceCron,
		"rateCron", s.cfg.RateCron,
		"retentionCron", s.cfg.Retention.Cron,
		"concurrency", s.cfg.Concurrency,
	)
	return nil
}

// Stop 停止调度器。
func (s *Scheduler) Stop() {
	if s.cron != nil {
		<-s.cron.Stop().Done()
	}
}

func (s *Scheduler) runBalanceAlerts() {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s.balanceAlerts.Tick(ctx, s.monitor.RefreshBalances)
}

func (s *Scheduler) runCacheWrites() {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s.cacheWrites.ScanCacheWrites(ctx)
}

func (s *Scheduler) runNetq() {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s.netq.Tick(ctx)
}

func (s *Scheduler) runBalance() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	s.monitor.ScanAllBalances(ctx)
	if s.captchas != nil && s.cipher != nil {
		if _, err := captcha.RefreshAllBalancesWithProxy(ctx, s.captchas, s.cipher, s.log, s.proxy); err != nil {
			s.log.Warn("refresh captcha balances failed", "err", err)
		}
	}
}

func (s *Scheduler) runRates() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if s.monitor != nil {
		s.monitor.ScanAllRates(ctx)
	}
	if s.gatewayResort != nil {
		s.gatewayResort.ResortRoutesOnRateScan(ctx)
	}
}

func (s *Scheduler) hasRetention() bool {
	r := s.cfg.Retention
	return r.MonitorLogsDays > 0 ||
		r.BalanceSnapshotsDays > 0 ||
		r.NotificationLogsDays > 0 ||
		r.AnnouncementsDays > 0
}

// runRetention 按配置删除过期历史。任一表失败不影响其它，全部错误写日志。
func (s *Scheduler) runRetention() {
	r := s.cfg.Retention
	now := time.Now()

	if r.MonitorLogsDays > 0 {
		cutoff := now.AddDate(0, 0, -r.MonitorLogsDays)
		n, err := s.monLogs.DeleteBefore(cutoff)
		if err != nil {
			s.log.Warn("retention monitor_logs failed", "err", err)
		} else if n > 0 {
			s.log.Info("retention monitor_logs deleted", "rows", n, "before", cutoff)
		}
	}

	if r.BalanceSnapshotsDays > 0 {
		cutoff := now.AddDate(0, 0, -r.BalanceSnapshotsDays)
		n, err := s.rates.DeleteBalanceSnapshotsBefore(cutoff)
		if err != nil {
			s.log.Warn("retention balance_snapshots failed", "err", err)
		} else if n > 0 {
			s.log.Info("retention balance_snapshots deleted", "rows", n, "before", cutoff)
		}

		n, err = s.rates.DeleteCostSnapshotsBefore(cutoff)
		if err != nil {
			s.log.Warn("retention cost_snapshots failed", "err", err)
		} else if n > 0 {
			s.log.Info("retention cost_snapshots deleted", "rows", n, "before", cutoff)
		}
	}

	if r.NotificationLogsDays > 0 {
		cutoff := now.AddDate(0, 0, -r.NotificationLogsDays)
		n, err := s.notifies.DeleteLogsBefore(cutoff)
		if err != nil {
			s.log.Warn("retention notification_logs failed", "err", err)
		} else if n > 0 {
			s.log.Info("retention notification_logs deleted", "rows", n, "before", cutoff)
		}
	}

	if r.AnnouncementsDays > 0 && s.announcements != nil {
		cutoff := now.AddDate(0, 0, -r.AnnouncementsDays)
		n, err := s.announcements.DeleteBefore(cutoff)
		if err != nil {
			s.log.Warn("retention announcements failed", "err", err)
		} else if n > 0 {
			s.log.Info("retention announcements deleted", "rows", n, "before", cutoff)
		}
	}
}
