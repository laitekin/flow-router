package main

import (
	"context"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/gateway"
	"github.com/bejix/upstream-ops/backend/storage"
	"gorm.io/gorm"
)

const (
	simModel  = "gpt-6.3-astra"
	simSecret = "gatewaysim-local-only"
)

// variant 一个被测组合：某个版本的程序 + 冷却设置。各用各的数据库和端口。
type variant struct {
	label    string
	bin      string
	isNew    bool
	cooldown int
	index    int

	scenes  map[*scenario]*scene
	cmd     *exec.Cmd
	dir     string
	cleanup []func()
	once    sync.Once
}

// scene 某个场景在某个组合里的现场：独立的组、密钥、线路和假上游。
type scene struct {
	url, key string
	cooldown int
	pools    []*pool
	db       *gorm.DB
	groupID  uint

	mu     sync.Mutex
	all    []outcome
	nextID int
}

func (s *scene) note(o outcome) {
	s.mu.Lock()
	s.all = append(s.all, o)
	s.mu.Unlock()
}

func (s *scene) talk() *conversation {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	return &conversation{sc: s, id: fmt.Sprintf("conv-%d-%d", s.groupID, s.nextID)}
}

func (v *variant) start(ctx context.Context, list []*scenario, dbURL, redis, logDir string) error {
	dir, err := os.MkdirTemp("", "gatewaysim-")
	if err != nil {
		return err
	}
	v.dir = dir
	v.cleanup = append(v.cleanup, func() { _ = os.RemoveAll(dir) })

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	env := []string{
		"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "TZ=Asia/Shanghai",
		"APP_SECRET=" + simSecret, "AUTH_ENABLED=false", "SERVER_MODE=release", fmt.Sprintf("SERVER_PORT=%d", port),
	}
	dbCfg := storage.DBConfig{Driver: storage.DBDriverSQLite, Path: filepath.Join(dir, "sim.db")}
	env = append(env, "DATABASE_PATH="+dbCfg.Path)
	if dbURL != "" {
		if dbCfg, err = v.createDatabase(dbURL); err != nil {
			return err
		}
		env = append(env, "DATABASE_DRIVER=postgres", "DATABASE_URL="+dbCfg.DSN)
	}
	if redis != "" {
		env = append(env, fmt.Sprintf("REDIS_URL=%s/%d", strings.TrimRight(redis, "/"), 8+v.index))
	}
	db, err := storage.Open(dbCfg)
	if err != nil {
		return err
	}
	v.cleanup = append(v.cleanup, func() {
		if sqlDB, e := db.DB(); e == nil {
			_ = sqlDB.Close()
		}
	})
	if err := storage.AutoMigrate(db); err != nil {
		return err
	}
	v.scenes = map[*scenario]*scene{}
	for i, s := range list {
		sc, err := v.seed(db, s, i)
		if err != nil {
			return fmt.Errorf("seed %s: %w", s.name, err)
		}
		sc.url = base
		v.scenes[s] = sc
	}

	if simTLS {
		certPath := filepath.Join(dir, "upstream.pem")
		var certs []byte
		for _, sc := range v.scenes {
			for _, p := range sc.pools {
				certs = append(certs, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: p.srv.Certificate().Raw})...)
			}
		}
		if err := os.WriteFile(certPath, certs, 0o600); err != nil {
			return err
		}
		env = append(env, "SSL_CERT_FILE="+certPath)
	}
	cfg := fmt.Sprintf("pricing:\n  enabled: false\ngateway:\n  firstTokenMaxTimeoutSeconds: %d\n  forwardTimeoutSeconds: 60\n  streamIdleTimeoutSeconds: 20\n", simFirstToken)
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		return err
	}
	var logs io.Writer = io.Discard
	if logDir != "" {
		f, err := os.Create(filepath.Join(logDir, fmt.Sprintf("server-%d.log", v.index)))
		if err != nil {
			return err
		}
		v.cleanup = append(v.cleanup, func() { _ = f.Close() })
		logs = f
	}
	v.cmd = exec.Command(v.bin, "-config", cfgPath)
	v.cmd.Dir, v.cmd.Env, v.cmd.Stdout, v.cmd.Stderr = dir, env, logs, logs
	if err := v.cmd.Start(); err != nil {
		return err
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if resp, err := httpClient.Get(base + "/healthz"); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("server did not become healthy")
}

// createDatabase 为本组合新建一个库，结束时删掉；只碰自己建的 gatewaysim_ 库。
func (v *variant) createDatabase(admin string) (storage.DBConfig, error) {
	u, err := url.Parse(admin)
	if err != nil {
		return storage.DBConfig{}, err
	}
	if host := u.Hostname(); host != "127.0.0.1" && host != "localhost" {
		return storage.DBConfig{}, fmt.Errorf("refusing non-local database host %q", host)
	}
	conn, err := storage.Open(storage.DBConfig{Driver: storage.DBDriverPostgres, DSN: admin})
	if err != nil {
		return storage.DBConfig{}, err
	}
	name := fmt.Sprintf("gatewaysim_%d_%d", os.Getpid(), v.index)
	if err := conn.Exec("CREATE DATABASE " + name).Error; err != nil {
		return storage.DBConfig{}, err
	}
	v.cleanup = append([]func(){func() {
		_ = conn.Exec("DROP DATABASE IF EXISTS " + name + " WITH (FORCE)").Error
		if sqlDB, e := conn.DB(); e == nil {
			_ = sqlDB.Close()
		}
	}}, v.cleanup...)
	u.Path = "/" + name
	return storage.DBConfig{Driver: storage.DBDriverPostgres, DSN: u.String()}, nil
}

func (v *variant) seed(db *gorm.DB, s *scenario, i int) (*scene, error) {
	sc := &scene{db: db, key: fmt.Sprintf("sk-sim-%d-%d", v.index, i), cooldown: v.cooldown}
	groups, keys := storage.NewGatewayGroups(db), storage.NewGatewayKeys(db)
	routes, providers := storage.NewGatewayRoutes(db), storage.NewGatewayProviders(db)
	cipher, err := crypto.NewCipher(simSecret)
	if err != nil {
		return nil, err
	}
	secret, err := cipher.Encrypt("sim-upstream-key")
	if err != nil {
		return nil, err
	}
	// 与线上 GPT 组一致：低价优先、不原地重试、最多切 12 次。
	group := &storage.GatewayGroup{
		Name: fmt.Sprintf("sim-%d", i), Status: storage.GatewayGroupStatusActive, ModelsMode: "manual", ModelsJSON: fmt.Sprintf(`[{"id":%q}]`, simModel),
		RateSortDirection: "asc", RetryEnabled: true, FailoverEnabled: true, FailoverMax: 12, FailoverOn4xx: s.failoverOn4xx, FirstTokenTimeoutSec: simFirstToken,
	}
	if err := groups.Create(group); err != nil {
		return nil, err
	}
	if err := db.Model(group).Updates(map[string]any{"cooldown_seconds": v.cooldown, "retry_count": 0}).Error; err != nil {
		return nil, err
	}
	sc.groupID = group.ID
	var rows []storage.GatewayRoute
	for n := range s.pools {
		p := newPool(string(rune('A' + n)))
		sc.pools = append(sc.pools, p)
		v.cleanup = append(v.cleanup, func() { p.srv.CloseClientConnections(); p.srv.Close() })
		provider := &storage.GatewayProvider{Name: fmt.Sprintf("sim-%d-%s", i, p.name), BaseURL: p.srv.URL, APIKeyCipher: secret, Enabled: true}
		if err := providers.Create(provider); err != nil {
			return nil, err
		}
		rows = append(rows, storage.GatewayRoute{SourceKind: storage.GatewayRouteSourceProvider, GatewayProviderID: provider.ID, Enabled: true,
			RateConvertMode: "custom", RateConvertValue: 0.038 + float64(n)*0.002})
	}
	if err := routes.SaveForGroup(group.ID, rows); err != nil {
		return nil, err
	}
	return sc, keys.Create(&storage.GatewayKey{GroupID: group.ID, Name: sc.key, KeyHash: gateway.HashAPIKey(sc.key), KeyPrefix: gateway.KeyPrefix(sc.key), Status: storage.GatewayKeyStatusActive})
}

func (v *variant) stop() {
	v.once.Do(func() {
		if v.cmd != nil && v.cmd.Process != nil {
			_ = v.cmd.Process.Kill()
			_, _ = v.cmd.Process.Wait()
		}
		for _, f := range v.cleanup {
			f()
		}
	})
}
