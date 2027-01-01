package collect

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bejix/upstream-ops/backend/netq"
)

const (
	sampleEvery = 2 * time.Second
	uploadEvery = 10 * time.Second
	batchSize   = 500
	// 连不上 flow-router 时最多攒这么多批，约等于好几天的量
	maxSpooled = 20_000
)

type Config struct {
	Logs     []string // Caddy 访问日志
	Port     uint16   // 对外的端口
	URL      string   // flow-router 的上报地址
	Token    string
	StateDir string        // 读到哪了、还没送出去的批次
	Backfill time.Duration // 第一次运行时往回补多久
	Version  string
	Log      *slog.Logger
}

type Collector struct {
	cfg     Config
	tails   map[string]*tail
	conns   connTable
	fresh   []arrival // 刚结束的请求，等连接数据
	pending []netq.Sample
	prober  *prober
	http    *http.Client
	warned  map[string]string // 同样的错误只说一次
}

type arrival struct {
	sample netq.Sample
	peer   netip.AddrPort
}

func New(cfg Config) *Collector {
	return &Collector{cfg: cfg, tails: map[string]*tail{}, conns: connTable{}, prober: newProber(cfg.Log), warned: map[string]string{}, http: &http.Client{Timeout: 20 * time.Second}}
}

func (c *Collector) warn(what string, err error) {
	if err == nil {
		if c.warned[what] != "" {
			c.cfg.Log.Info("recovered", "what", what)
			delete(c.warned, what)
		}
		return
	}
	if c.warned[what] != err.Error() {
		c.warned[what] = err.Error()
		c.cfg.Log.Warn("failed, will retry", "what", what, "err", err)
	}
}

// Run 一直跑到 ctx 结束。任何一步出错都只记下来，下一轮再试。
func (c *Collector) Run(ctx context.Context) error {
	if err := os.MkdirAll(c.spoolDir(), 0o700); err != nil {
		return err
	}
	c.start()
	go c.prober.run(ctx)
	sample, upload := time.NewTicker(sampleEvery), time.NewTicker(uploadEvery)
	defer sample.Stop()
	defer upload.Stop()
	for {
		select {
		case <-ctx.Done():
			c.readLogs()
			c.match(time.Time{})
			c.spool()
			c.savePositions()
			return nil
		case now := <-sample.C:
			sockets, err := readSockets(c.cfg.Port)
			c.warn("read sockets", err)
			c.conns.add(now, sockets)
			c.readLogs()
			c.match(now)
		case <-upload.C:
			c.spool()
			c.savePositions()
			c.warn("upload", c.upload(ctx))
		}
	}
}

func (c *Collector) positionsFile() string { return filepath.Join(c.cfg.StateDir, "positions.json") }
func (c *Collector) spoolDir() string      { return filepath.Join(c.cfg.StateDir, "spool") }

func (c *Collector) start() {
	last := map[string]position{}
	raw, err := os.ReadFile(c.positionsFile())
	firstRun := errors.Is(err, os.ErrNotExist)
	if err == nil {
		_ = json.Unmarshal(raw, &last)
	}
	for _, path := range c.cfg.Logs {
		var at *position
		if p, ok := last[path]; ok {
			at = &p
		}
		t, err := openTail(path, at)
		c.warn("open "+path, err)
		if err == nil {
			c.tails[path] = t
		}
		if firstRun && c.cfg.Backfill > 0 {
			n := 0
			err := Backfill(path, time.Now().Add(-c.cfg.Backfill), func(s netq.Sample) { c.take(s); n++ })
			c.warn("backfill "+path, err)
			c.cfg.Log.Info("backfilled", "log", path, "requests", n)
		}
	}
	c.spool()
	c.savePositions()
}

func (c *Collector) take(s netq.Sample) {
	c.pending = append(c.pending, s)
	if len(c.pending) >= batchSize {
		c.spool()
	}
}

func (c *Collector) readLogs() {
	for _, path := range c.cfg.Logs {
		t := c.tails[path]
		if t == nil {
			var err error
			if t, err = openTail(path, nil); err != nil {
				c.warn("open "+path, err)
				continue
			}
			c.tails[path] = t
		}
		c.warn("read "+path, t.read(func(line []byte) {
			s, peer, ok := parseLine(line)
			if !ok {
				return
			}
			c.fresh = append(c.fresh, arrival{s, peer})
		}))
	}
}

// match 给结束了一会儿的请求配上连接数据。now 为零值时不等了，全部处理。
func (c *Collector) match(now time.Time) {
	c.fresh = slices.DeleteFunc(c.fresh, func(a arrival) bool {
		end := time.UnixMilli(a.sample.AtMS + a.sample.DurationMS)
		if !now.IsZero() && now.Sub(end) < settle {
			return false
		}
		c.conns.fill(a.peer, &a.sample)
		c.take(a.sample)
		return true
	})
}

func (c *Collector) savePositions() {
	at := map[string]position{}
	for path, t := range c.tails {
		at[path] = t.position()
	}
	raw, _ := json.Marshal(at)
	tmp := c.positionsFile() + ".tmp"
	err := os.WriteFile(tmp, raw, 0o600)
	if err == nil {
		err = os.Rename(tmp, c.positionsFile())
	}
	c.warn("save positions", err)
}

// spool 先落盘再送，flow-router 重启或断线都不会丢。
func (c *Collector) spool() {
	windows, traces := c.prober.take()
	if len(c.pending)+len(windows)+len(traces) == 0 {
		return
	}
	body, err := c.encode(netq.Batch{Samples: c.pending, Windows: windows, Traces: traces})
	if err == nil {
		name := filepath.Join(c.spoolDir(), fmt.Sprintf("%020d.json.gz", time.Now().UnixNano()))
		if err = os.WriteFile(name+".tmp", body, 0o600); err == nil {
			err = os.Rename(name+".tmp", name)
		}
	}
	c.warn("spool", err)
	if err == nil || len(c.pending) > 20*batchSize {
		c.pending = nil
	}
}

func (c *Collector) encode(b netq.Batch) ([]byte, error) {
	b.Version = c.cfg.Version
	b.Host, _ = os.Hostname()
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	if err := json.NewEncoder(z).Encode(b); err != nil {
		return nil, err
	}
	err := z.Close()
	return buf.Bytes(), err
}

func (c *Collector) upload(ctx context.Context) error {
	files, err := filepath.Glob(filepath.Join(c.spoolDir(), "*.json.gz"))
	if err != nil {
		return err
	}
	slices.Sort(files)
	for len(files) > maxSpooled {
		_ = os.Remove(files[0])
		files = files[1:]
	}
	if len(files) == 0 {
		body, err := c.encode(netq.Batch{})
		if err != nil {
			return err
		}
		_, err = c.send(ctx, body)
		return err
	}
	for _, name := range files {
		body, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		if refused, err := c.send(ctx, body); err != nil {
			if !refused {
				return err
			}
			// 这一批内容有问题，留着也送不出去
			c.cfg.Log.Warn("batch refused, dropped", "err", err)
		}
		if err := os.Remove(name); err != nil {
			return err
		}
	}
	return nil
}

// send refused 表示对方明确说内容不对，重试没有意义。
func (c *Collector) send(ctx context.Context, body []byte) (refused bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.URL, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	resp, err := c.http.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 300 {
		var plan netq.Plan
		// 旧版本的 flow-router 不回计划，那就不拨测
		if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&plan) == nil {
			c.prober.setPlan(plan)
		}
		return false, nil
	}
	text, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
	return resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusRequestEntityTooLarge,
		fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(text)))
}
