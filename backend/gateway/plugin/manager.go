package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bejix/upstream-ops/backend/kv"
	"github.com/bejix/upstream-ops/backend/storage"
	"gorm.io/gorm"
)

const (
	// reloadPeriod 定期对齐数据库，让另一个实例（蓝绿发布时的旧实例）也跟上改动。
	reloadPeriod = 5 * time.Second
	// maxDoneInFlight 同时进行的 done 通知数，超出的丢弃。
	maxDoneInFlight = 32
)

var (
	ErrNotFound = errors.New("插件不存在")
	ErrBuiltin  = errors.New("内置插件不能这样操作")
)

// InvalidError 提交的内容有问题，可以直接展示给用户。
type InvalidError struct{ Err error }

func (e *InvalidError) Error() string { return e.Err.Error() }
func (e *InvalidError) Unwrap() error { return e.Err }

func invalid(format string, args ...any) error { return &InvalidError{fmt.Errorf(format, args...)} }

// Repository 插件的持久化。
type Repository interface {
	List() ([]storage.GatewayPlugin, error)
	Update(key string, rev *storage.GatewayPluginRevision, change func(*storage.GatewayPlugin) error) error
	Delete(key string) error
	Revisions(key string) ([]storage.GatewayPluginRevision, error)
	Revision(key string, id uint) (*storage.GatewayPluginRevision, error)
}

// Cipher 加密插件配置。
type Cipher interface {
	Encrypt(string) (string, error)
	Decrypt(string) (string, error)
}

// Deps 管理器的依赖。
type Deps struct {
	Repo    Repository
	Cipher  Cipher
	KV      kv.Store
	Log     *slog.Logger // 可为 nil
	Builtin []Plugin
}

// Status 管理页展示的插件状态。
type Status struct {
	Manifest
	Builtin    bool            `json:"builtin"`
	RevisionID uint            `json:"revision_id,omitempty"`
	Enabled    bool            `json:"enabled"`
	EnabledAt  *time.Time      `json:"enabled_at,omitempty"`
	Bindings   []Binding       `json:"bindings"`
	Values     map[string]any  `json:"values"`      // 配置的当前值，不含密文
	SecretsSet []string        `json:"secrets_set"` // 已经填过的密文项
	LoadError  string          `json:"load_error,omitempty"`
	Stats      Stats           `json:"stats"`
	Upstreams  []UpstreamStats `json:"upstreams"`
	Logs       []LogLine       `json:"logs"`
}

// Settings 可以修改的部分。Config 为 nil 表示不改配置。
type Settings struct {
	Enabled  bool
	Bindings []Binding
	Config   map[string]any
}

// CheckResult 上传前的检查结果。
type CheckResult struct {
	Manifest
	Tests int `json:"tests"` // 自带测试的数量，全部通过
	// CurrentVersion 已安装的版本，空表示首次安装。
	CurrentVersion string `json:"current_version,omitempty"`
	// Enabled 为 true 时安装后会立即替换正在运行的版本。
	Enabled bool `json:"enabled"`
	// NewNetwork 比已安装版本多出来的访问主机。
	NewNetwork []string `json:"new_network"`
}

// loaded 已经打开的插件；代码版本和配置都没变时直接复用。
type loaded struct {
	revisionID   uint
	configCipher string
	plugin       Plugin
	hooks        Hooks
}

// Manager 管理全部插件。转发路径只读内存快照。
type Manager struct {
	Deps
	log       *slog.Logger
	active    atomic.Pointer[[]*active]
	doneSlots chan struct{}

	mu     sync.Mutex // 串行化修改和重新加载
	opened map[string]*loaded
	code   map[uint]*Script // 按代码版本缓存编译结果

	statesMu sync.Mutex
	states   map[string]*state

	stop     chan struct{}
	stopOnce sync.Once
}

func NewManager(deps Deps) *Manager {
	log := deps.Log
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if deps.KV == nil {
		deps.KV = kv.NewMemory()
	}
	return &Manager{
		Deps: deps, log: log, doneSlots: make(chan struct{}, maxDoneInFlight),
		opened: map[string]*loaded{}, code: map[uint]*Script{}, states: map[string]*state{}, stop: make(chan struct{}),
	}
}

// Start 加载插件并开始定期对齐。加载失败不影响启动，之后会重试。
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

func (m *Manager) state(id string) *state {
	m.statesMu.Lock()
	defer m.statesMu.Unlock()
	s := m.states[id]
	if s == nil {
		s = newState(id, m.log)
		m.states[id] = s
	}
	return s
}

func (m *Manager) resetState(id string) {
	m.statesMu.Lock()
	defer m.statesMu.Unlock()
	delete(m.states, id)
}

// Reload 从数据库重建快照；读不到数据库时保留当前快照。
func (m *Manager) Reload() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reload()
}

func (m *Manager) reload() error {
	rows, err := m.Repo.List()
	if err != nil {
		return err
	}
	list := []*active{}
	opened := map[string]*loaded{}
	inUse := map[uint]bool{}
	for _, row := range rows {
		inUse[row.RevisionID] = true
		if !row.Enabled {
			continue
		}
		prev := m.opened[row.PluginKey]
		if prev != nil && prev.revisionID != row.RevisionID {
			m.resetState(row.PluginKey) // 换了代码，旧的报错和统计不再有意义
		}
		st := m.state(row.PluginKey)
		cur, bindings, err := m.open(row, prev, st)
		st.setLoadError(err)
		if err != nil {
			if prev == nil || prev.revisionID != row.RevisionID || prev.configCipher != row.ConfigCipher {
				m.log.Error("load gateway plugin failed, running without it", "plugin", row.PluginKey, "err", err)
			}
			continue
		}
		opened[row.PluginKey] = cur
		list = append(list, &active{manifest: cur.plugin.Manifest(), hooks: cur.hooks, bindings: bindings, state: st})
	}
	for id := range m.code {
		if !inUse[id] {
			delete(m.code, id)
		}
	}
	m.opened = opened
	m.active.Store(&list)
	return nil
}

func (m *Manager) open(row storage.GatewayPlugin, prev *loaded, st *state) (*loaded, []Binding, error) {
	bindings, err := row.Bindings()
	if err != nil {
		return nil, nil, err
	}
	if prev != nil && prev.revisionID == row.RevisionID && prev.configCipher == row.ConfigCipher {
		return prev, bindings, nil
	}
	p, err := m.load(row)
	if err != nil {
		return nil, nil, err
	}
	saved, err := m.savedConfig(row)
	if err != nil {
		return nil, nil, err
	}
	manifest := p.Manifest()
	config, err := resolveConfig(manifest.Config, saved)
	if err != nil {
		return nil, nil, err
	}
	hooks, err := p.Open(Host{Config: config, KV: newKV(m.KV, manifest.ID), Fetch: newFetch(manifest.Network), Log: st.write})
	if err != nil {
		return nil, nil, err
	}
	return &loaded{revisionID: row.RevisionID, configCipher: row.ConfigCipher, plugin: p, hooks: hooks}, bindings, nil
}

// load 取得插件本体：内置的直接用，上传的按版本编译并缓存。
func (m *Manager) load(row storage.GatewayPlugin) (Plugin, error) {
	if row.RevisionID == 0 {
		if p := m.builtin(row.PluginKey); p != nil {
			return p, nil
		}
		return nil, errors.New("这个版本的 Flow Router 没有该内置插件")
	}
	if s := m.code[row.RevisionID]; s != nil {
		return s, nil
	}
	rev, err := m.Repo.Revision(row.PluginKey, row.RevisionID)
	if err != nil {
		return nil, fmt.Errorf("读取代码：%w", err)
	}
	s, err := Compile(rev.Source)
	if err != nil {
		return nil, err
	}
	m.code[row.RevisionID] = s
	return s, nil
}

func (m *Manager) builtin(id string) Plugin {
	for _, p := range m.Builtin {
		if p.Manifest().ID == id {
			return p
		}
	}
	return nil
}

func (m *Manager) savedConfig(row storage.GatewayPlugin) (map[string]any, error) {
	if row.ConfigCipher == "" {
		return map[string]any{}, nil
	}
	raw, err := m.Cipher.Decrypt(row.ConfigCipher)
	if err != nil {
		return nil, fmt.Errorf("解密配置：%w", err)
	}
	return parseConfig(raw)
}

// find 找到数据库记录和插件本体；从没启用过的内置插件返回空记录。
func (m *Manager) find(id string) (storage.GatewayPlugin, Plugin, error) {
	rows, err := m.Repo.List()
	if err != nil {
		return storage.GatewayPlugin{}, nil, err
	}
	row := storage.GatewayPlugin{PluginKey: id}
	if i := slices.IndexFunc(rows, func(r storage.GatewayPlugin) bool { return r.PluginKey == id }); i >= 0 {
		row = rows[i]
	} else if m.builtin(id) == nil {
		return row, nil, ErrNotFound
	}
	p, err := m.load(row)
	return row, p, err
}

// List 返回全部插件：内置的在前，上传的按安装顺序。
func (m *Manager) List() ([]Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rows, err := m.Repo.List()
	if err != nil {
		return nil, err
	}
	out := []Status{}
	for _, p := range m.Builtin {
		row := storage.GatewayPlugin{PluginKey: p.Manifest().ID}
		if i := slices.IndexFunc(rows, func(r storage.GatewayPlugin) bool { return r.PluginKey == row.PluginKey }); i >= 0 {
			row = rows[i]
		}
		out = append(out, m.status(row, p, nil))
	}
	for _, row := range rows {
		if row.RevisionID != 0 {
			p, err := m.load(row)
			out = append(out, m.status(row, p, err))
		}
	}
	return out, nil
}

func (m *Manager) status(row storage.GatewayPlugin, p Plugin, loadErr error) Status {
	st := Status{
		Builtin: row.RevisionID == 0, RevisionID: row.RevisionID, Enabled: row.Enabled, EnabledAt: row.EnabledAt,
		Bindings: []Binding{}, Values: map[string]any{}, SecretsSet: []string{}, Upstreams: []UpstreamStats{}, Logs: []LogLine{},
	}
	if loadErr != nil { // 代码读不出来也要能看到、能停用、能删除
		st.Manifest = Manifest{ID: row.PluginKey, Name: row.PluginKey, Hooks: []Hook{}}
	} else {
		st.Manifest = p.Manifest()
		if st.Hooks == nil {
			hooks, _ := p.Open(Host{})
			st.Hooks = hooks.list()
		}
	}
	if list, err := row.Bindings(); err != nil {
		loadErr = err
	} else {
		st.Bindings = append(st.Bindings, list...)
	}
	if saved, err := m.savedConfig(row); err != nil {
		loadErr = err
	} else {
		st.Values, st.SecretsSet = publicConfig(st.Config, saved)
	}
	m.state(row.PluginKey).fill(&st)
	if !row.Enabled {
		st.LoadError = ""
	}
	if loadErr != nil {
		st.LoadError = loadErr.Error()
	}
	return st
}

// Save 修改开关、范围和配置，本实例立即生效；进行中的流按开始时的状态走完。
func (m *Manager) Save(id string, in Settings) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, p, err := m.find(id)
	if err != nil && (in.Enabled || errors.Is(err, ErrNotFound)) {
		return err
	}
	bindings := []Binding{}
	for _, b := range in.Bindings {
		if b.Kind == BindAll {
			b.ID = 0
		}
		if !slices.Contains([]string{BindAll, BindGroup, BindMonitor, BindProvider}, b.Kind) {
			return invalid("不支持的生效范围 %q", b.Kind)
		}
		if !slices.Contains(bindings, b) {
			bindings = append(bindings, b)
		}
	}
	config := row.ConfigCipher
	if p != nil {
		if err := m.checkSettings(row, p, in, bindings); err != nil {
			return err
		}
		if in.Config != nil {
			saved, err := m.savedConfig(row)
			if err != nil {
				return err
			}
			if config, err = m.encryptConfig(mergeConfig(p.Manifest().Config, saved, in.Config)); err != nil {
				return err
			}
		}
	}
	if err := m.Repo.Update(id, nil, func(row *storage.GatewayPlugin) error {
		row.Enabled, row.ConfigCipher = in.Enabled, config
		return row.SetBindings(bindings)
	}); err != nil {
		return err
	}
	m.log.Info("gateway plugin changed", "plugin", id, "enabled", in.Enabled, "bindings", bindings)
	return m.reload()
}

func (m *Manager) checkSettings(row storage.GatewayPlugin, p Plugin, in Settings, bindings []Binding) error {
	manifest := p.Manifest()
	saved, err := m.savedConfig(row)
	if err != nil {
		return err
	}
	if in.Config != nil {
		saved = mergeConfig(manifest.Config, saved, in.Config)
	}
	if _, err := resolveConfig(manifest.Config, saved); err != nil && (in.Enabled || !errors.Is(err, ErrMissingConfig)) {
		return &InvalidError{err}
	}
	if !in.Enabled {
		return nil
	}
	if len(bindings) == 0 {
		return invalid("启用前请先选择用在哪里")
	}
	hooks, err := p.Open(Host{})
	if err != nil {
		return &InvalidError{err}
	}
	upstreamOnly := !slices.ContainsFunc(bindings, func(b Binding) bool { return b.Kind == BindAll || b.Kind == BindGroup })
	if reflect.DeepEqual(hooks.list(), []Hook{HookAdmit}) && upstreamOnly {
		return invalid("准入检查发生在选择上游之前，请选「全部请求」或网关组")
	}
	return nil
}

func (m *Manager) encryptConfig(values map[string]any) (string, error) {
	if len(values) == 0 {
		return "", nil
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return "", err
	}
	return m.Cipher.Encrypt(string(raw))
}

// Check 检查代码并运行自带测试，不安装。
func (m *Manager) Check(source string) (*CheckResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, result, err := m.check(source)
	return result, err
}

func (m *Manager) check(source string) (*Script, *CheckResult, error) {
	s, err := Compile(source)
	if err != nil {
		return nil, nil, &InvalidError{err}
	}
	if err := s.RunTests(); err != nil {
		return nil, nil, &InvalidError{err}
	}
	out := &CheckResult{Manifest: s.manifest, Tests: s.Tests(), NewNetwork: append([]string{}, s.manifest.Network...)}
	row, old, err := m.find(s.manifest.ID)
	if errors.Is(err, ErrNotFound) {
		return s, out, nil
	}
	if row.ID == 0 { // 只有读数据库失败才会走到这里
		return nil, nil, err
	}
	out.Enabled = row.Enabled
	if old != nil { // 旧代码已经加载不了时照样允许更新
		out.CurrentVersion = old.Manifest().Version
		out.NewNetwork = slices.DeleteFunc(out.NewNetwork, func(h string) bool { return slices.Contains(old.Manifest().Network, h) })
	}
	if row.Enabled {
		saved, err := m.savedConfig(row)
		if err != nil {
			return nil, nil, err
		}
		if _, err := resolveConfig(s.manifest.Config, saved); err != nil {
			return nil, nil, invalid("新版本的配置和现有的对不上（%w）。请先停用插件，更新并填好配置后再启用", err)
		}
	}
	return s, out, nil
}

// Install 安装或更新上传的插件，返回插件 ID。已启用的立即换成新代码，开关、范围和配置保留。
func (m *Manager) Install(source string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, _, err := m.check(source)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(source))
	rev := &storage.GatewayPluginRevision{Version: s.manifest.Version, SHA256: hex.EncodeToString(sum[:]), Source: source}
	if err := m.Repo.Update(s.manifest.ID, rev, func(*storage.GatewayPlugin) error { return nil }); err != nil {
		return "", err
	}
	m.log.Info("gateway plugin installed", "plugin", s.manifest.ID, "version", rev.Version, "sha256", rev.SHA256, "network", s.manifest.Network)
	return s.manifest.ID, m.reload()
}

// Activate 切换到已保存的某个版本，用于回退。
func (m *Manager) Activate(id string, revisionID uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	rev, err := m.revision(id, revisionID)
	if err != nil {
		return err
	}
	if _, _, err := m.check(rev.Source); err != nil {
		return err
	}
	if err := m.Repo.Update(id, nil, func(row *storage.GatewayPlugin) error {
		row.RevisionID = revisionID
		return nil
	}); err != nil {
		return err
	}
	m.log.Info("gateway plugin version switched", "plugin", id, "version", rev.Version, "revision_id", revisionID)
	return m.reload()
}

func (m *Manager) revision(id string, revisionID uint) (*storage.GatewayPluginRevision, error) {
	if strings.HasPrefix(id, builtinPrefix) {
		return nil, ErrBuiltin
	}
	rev, err := m.Repo.Revision(id, revisionID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return rev, err
}

// Revision 读取一个版本，含代码。
func (m *Manager) Revision(id string, revisionID uint) (*storage.GatewayPluginRevision, error) {
	return m.revision(id, revisionID)
}

// Revisions 从新到旧列出保存的版本。
func (m *Manager) Revisions(id string) ([]storage.GatewayPluginRevision, error) {
	if strings.HasPrefix(id, builtinPrefix) {
		return nil, ErrBuiltin
	}
	return m.Repo.Revisions(id)
}

// Delete 删除上传的插件，连同配置和全部版本。
func (m *Manager) Delete(id string) error {
	if strings.HasPrefix(id, builtinPrefix) {
		return ErrBuiltin
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, _, err := m.find(id); errors.Is(err, ErrNotFound) {
		return err
	}
	if err := m.Repo.Delete(id); err != nil {
		return err
	}
	m.resetState(id)
	m.log.Info("gateway plugin deleted", "plugin", id)
	return m.reload()
}
