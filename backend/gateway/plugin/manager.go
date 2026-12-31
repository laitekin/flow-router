package plugin

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
)

// reloadPeriod 定期对齐数据库，让另一个实例（蓝绿发布时的旧实例）也跟上开关。
const reloadPeriod = 5 * time.Second

// Target 一个上游。
type Target = storage.GatewayPluginTarget

var (
	ErrNotFound  = errors.New("插件不存在")
	ErrNoTargets = errors.New("启用前请至少选择一个上游")
)

// Repository 开关与绑定的存储。
type Repository interface {
	List() ([]storage.GatewayPlugin, error)
	Save(key string, enabled bool, targets []Target) error
}

// TargetStats 某个上游的处理情况，从本实例启动起算。
type TargetStats struct {
	Target
	Checked       int64 `json:"checked"`        // 检查过的流
	Affected      int64 `json:"affected"`       // 有毛病的流
	DroppedEvents int64 `json:"dropped_events"` // 丢掉的事件
	// CleanStreak 最近连续多少条流是正常的；一直增长说明上游可能已修好。
	CleanStreak    int64      `json:"clean_streak"`
	LastAffectedAt *time.Time `json:"last_affected_at,omitempty"`
	LastError      string     `json:"last_error,omitempty"`
}

// Status 管理页展示的插件状态。
type Status struct {
	Manifest
	Enabled   bool          `json:"enabled"`
	EnabledAt *time.Time    `json:"enabled_at,omitempty"`
	Targets   []Target      `json:"targets"`
	Stats     []TargetStats `json:"stats"`
}

type statsKey struct {
	plugin string
	target Target
}

// Manager 维护哪些上游走哪些插件。转发路径只读内存快照。
type Manager struct {
	repo    Repository
	plugins []Plugin
	log     *slog.Logger

	reloadMu sync.Mutex // 保证较旧的读取结果不会覆盖较新的
	active   atomic.Pointer[map[Target][]Plugin]

	statsMu sync.Mutex
	stats   map[statsKey]*TargetStats

	stop     chan struct{}
	stopOnce sync.Once
}

func NewManager(repo Repository, plugins []Plugin, log *slog.Logger) *Manager {
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Manager{repo: repo, plugins: plugins, log: log, stats: map[statsKey]*TargetStats{}, stop: make(chan struct{})}
}

// Start 读取开关并开始定期对齐。读取失败不影响启动，之后会重试。
func (m *Manager) Start() {
	m.reloadAndLog()
	go func() {
		ticker := time.NewTicker(reloadPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-m.stop:
				return
			case <-ticker.C:
				m.reloadAndLog()
			}
		}
	}()
}

func (m *Manager) Stop() { m.stopOnce.Do(func() { close(m.stop) }) }

func (m *Manager) reloadAndLog() {
	if err := m.Reload(); err != nil {
		m.log.Warn("reload gateway plugins failed, keeping the current ones", "err", err)
	}
}

// Reload 从数据库重建快照；失败时保留当前快照。
func (m *Manager) Reload() error {
	m.reloadMu.Lock()
	defer m.reloadMu.Unlock()
	rows, err := m.repo.List()
	if err != nil {
		return err
	}
	active := map[Target][]Plugin{}
	for _, row := range rows {
		p := m.find(row.PluginKey)
		if p == nil || !row.Enabled {
			continue
		}
		targets, err := row.Targets()
		if err != nil {
			return fmt.Errorf("plugin %s targets: %w", row.PluginKey, err)
		}
		for _, target := range targets {
			active[target] = append(active[target], p)
		}
	}
	m.active.Store(&active)
	return nil
}

func (m *Manager) find(id string) Plugin {
	for _, p := range m.plugins {
		if p.Manifest().ID == id {
			return p
		}
	}
	return nil
}

// WrapStream 让绑定到该上游的插件处理响应体。没有插件命中时原样返回。m 可以为 nil。
func (m *Manager) WrapStream(target Target, kind protocol.Kind, body io.ReadCloser) io.ReadCloser {
	if m == nil {
		return body
	}
	active := m.active.Load()
	if active == nil {
		return body
	}
	for _, p := range (*active)[target] {
		manifest := p.Manifest()
		if slices.Contains(manifest.Protocols, protocol.NormalizeKind(kind)) {
			body = newFilteredBody(body, p.NewStreamFilter(), &recorder{m: m, key: statsKey{manifest.ID, target}})
		}
	}
	return body
}

// List 返回全部插件及其状态。
func (m *Manager) List() ([]Status, error) {
	rows, err := m.repo.List()
	if err != nil {
		return nil, err
	}
	out := make([]Status, 0, len(m.plugins))
	for _, p := range m.plugins {
		st := Status{Manifest: p.Manifest(), Targets: []Target{}, Stats: []TargetStats{}}
		for _, row := range rows {
			if row.PluginKey != st.ID {
				continue
			}
			targets, err := row.Targets()
			if err != nil {
				return nil, fmt.Errorf("plugin %s targets: %w", st.ID, err)
			}
			st.Enabled, st.EnabledAt = row.Enabled, row.EnabledAt
			st.Targets = append(st.Targets, targets...)
		}
		m.statsMu.Lock()
		for _, target := range st.Targets {
			if s := m.stats[statsKey{st.ID, target}]; s != nil {
				st.Stats = append(st.Stats, *s)
			}
		}
		m.statsMu.Unlock()
		out = append(out, st)
	}
	return out, nil
}

// Save 改开关与绑定，本实例立即生效，正在进行的流不受影响。
func (m *Manager) Save(id string, enabled bool, targets []Target) error {
	if m.find(id) == nil {
		return ErrNotFound
	}
	unique := make([]Target, 0, len(targets))
	for _, target := range targets {
		if !slices.Contains(unique, target) {
			unique = append(unique, target)
		}
	}
	if enabled && len(unique) == 0 {
		return ErrNoTargets
	}
	if err := m.repo.Save(id, enabled, unique); err != nil {
		return err
	}
	m.log.Info("gateway plugin changed", "plugin", id, "enabled", enabled, "targets", unique)
	return m.Reload()
}

// recorder 把一条流的结果记到对应上游名下。
type recorder struct {
	m   *Manager
	key statsKey
}

func (r *recorder) update(fn func(*TargetStats)) {
	r.m.statsMu.Lock()
	defer r.m.statsMu.Unlock()
	s := r.m.stats[r.key]
	if s == nil {
		s = &TargetStats{Target: r.key.target}
		r.m.stats[r.key] = s
	}
	fn(s)
}

func (r *recorder) verdict(v Verdict) {
	r.update(func(s *TargetStats) {
		s.Checked++
		if v == Clean {
			s.CleanStreak++
			return
		}
		now := time.Now()
		s.Affected++
		s.CleanStreak = 0
		s.LastAffectedAt = &now
	})
}

func (r *recorder) dropped() { r.update(func(s *TargetStats) { s.DroppedEvents++ }) }

func (r *recorder) failed(reason any) {
	r.update(func(s *TargetStats) { s.LastError = fmt.Sprint(reason) })
	r.m.log.Error("gateway plugin panicked, passing the stream through",
		"plugin", r.key.plugin, "source_kind", r.key.target.SourceKind, "source_id", r.key.target.SourceID, "reason", reason)
}
