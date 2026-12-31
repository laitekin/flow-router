package plugin

import (
	"log/slog"
	"sync"
	"time"
)

const (
	// 连续失败这么多次就暂停一会儿，避免坏插件拖慢每个请求
	breakerFailures = 5
	breakerPause    = time.Minute
	keepLogs        = 30
)

// Stats 插件的运行情况，从本实例启动或换版本起算。
type Stats struct {
	Calls       int64      `json:"calls"`    // 处理过的请求（每个挂载点各算一次）
	Changed     int64      `json:"changed"`  // 其中有改动或拒绝的
	Failures    int64      `json:"failures"` // 出错后按没有插件继续的
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
	LastError   string     `json:"last_error,omitempty"`
	LastErrorAt *time.Time `json:"last_error_at,omitempty"`
	// PausedUntil 连续失败后暂停到什么时候。
	PausedUntil *time.Time `json:"paused_until,omitempty"`
}

// UpstreamStats 会判断「这条流有没有毛病」的插件，按上游给出的统计。
type UpstreamStats struct {
	Kind          string `json:"kind"`
	ID            uint   `json:"id"`
	Checked       int64  `json:"checked"`        // 检查过的流
	Affected      int64  `json:"affected"`       // 有毛病的流
	ChangedEvents int64  `json:"changed_events"` // 改动的事件
	// CleanStreak 最近连续多少条流是正常的；一直增长说明上游可能已修好。
	CleanStreak    int64      `json:"clean_streak"`
	LastAffectedAt *time.Time `json:"last_affected_at,omitempty"`
}

// LogLine 插件写的日志或报错。
type LogLine struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

type breaker struct {
	failures int
	until    time.Time
}

// state 一个插件的统计、日志和熔断状态。
type state struct {
	id  string
	log *slog.Logger

	mu        sync.Mutex
	stats     Stats
	upstreams map[Binding]*UpstreamStats
	breakers  map[Hook]*breaker
	logs      []LogLine
	loadError string
}

func newState(id string, log *slog.Logger) *state {
	return &state{id: id, log: log, upstreams: map[Binding]*UpstreamStats{}, breakers: map[Hook]*breaker{}}
}

func (s *state) breaker(hook Hook) *breaker {
	b := s.breakers[hook]
	if b == nil {
		b = &breaker{}
		s.breakers[hook] = b
	}
	return b
}

// begin 记一次调用；熔断期间返回 false。
func (s *state) begin(hook Hook) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if now.Before(s.breaker(hook).until) {
		return false
	}
	s.stats.Calls++
	s.stats.LastUsedAt = &now
	return true
}

func (s *state) succeed(hook Hook, changed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.breaker(hook).failures = 0
	if changed {
		s.stats.Changed++
	}
}

func (s *state) fail(hook Hook, err error) {
	s.log.Warn("gateway plugin failed, continuing without it", "plugin", s.id, "hook", hook, "err", err)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.stats.Failures++
	s.stats.LastError = string(hook) + "：" + err.Error()
	s.stats.LastErrorAt = &now
	s.appendLog(now, "出错 "+s.stats.LastError)
	b := s.breaker(hook)
	b.failures++
	if b.failures >= breakerFailures {
		b.failures = 0
		b.until = now.Add(breakerPause)
		until := b.until
		s.stats.PausedUntil = &until
		s.appendLog(now, "连续出错，"+string(hook)+" 暂停 1 分钟")
	}
}

func (s *state) appendLog(at time.Time, text string) {
	s.logs = append(s.logs, LogLine{At: at, Text: text})
	if len(s.logs) > keepLogs {
		s.logs = append([]LogLine(nil), s.logs[len(s.logs)-keepLogs:]...)
	}
}

func (s *state) write(text string) {
	s.log.Info("gateway plugin log", "plugin", s.id, "text", text)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.appendLog(time.Now(), text)
}

func (s *state) upstream(key Binding, fn func(*UpstreamStats)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.upstreams[key]
	if u == nil {
		u = &UpstreamStats{Kind: key.Kind, ID: key.ID}
		s.upstreams[key] = u
	}
	fn(u)
}

func (s *state) setLoadError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadError = ""
	if err != nil {
		s.loadError = err.Error()
	}
}

// fill 把当前状态写进 Status。
func (s *state) fill(st *Status) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st.Stats = s.stats
	if p := st.Stats.PausedUntil; p != nil && time.Now().After(*p) {
		st.Stats.PausedUntil = nil
	}
	for _, u := range s.upstreams {
		st.Upstreams = append(st.Upstreams, *u)
	}
	st.Logs = append(st.Logs, s.logs...)
	st.LoadError = s.loadError
}
