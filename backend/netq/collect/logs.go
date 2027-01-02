// Package collect 采集器：跟着 Caddy 的访问日志，配上内核里对应连接的延迟和重传。
package collect

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/bejix/upstream-ops/backend/netq"
)

// RTTHeader Cloudflare 转换规则写入的请求头：用户到 Cloudflare 的往返毫秒。
const RTTHeader = "X-User-Rtt"

const maxLine = 1 << 20

var apiPaths = []string{"/v1/", "/v1beta/", "/responses", "/chat/", "/antigravity/"}

// 也是 POST，但不是在等模型回答：数 token、搜索。
var notInference = []string{"/count_tokens", ":countTokens", "/alpha/search"}

// inference 是不是真的在用模型。查用量、模型列表这类轮询不算：客户端挂着就一直发，条数多，
// 连接又大半时间空闲，量出来的延迟偏高，几个挂机的 IP 就能盖过真正在用的人。
func inference(method, uri string, status int) bool {
	path, _, _ := strings.Cut(uri, "?")
	hasPrefix := func(p string) bool { return strings.HasPrefix(path, p) }
	hasSuffix := func(p string) bool { return strings.HasSuffix(path, p) }
	if !slices.ContainsFunc(apiPaths, hasPrefix) || slices.ContainsFunc(notInference, hasSuffix) {
		return false
	}
	// Codex 会用 WebSocket 对话，那是一个 GET，成功时状态是 101
	return method == http.MethodPost || (method == http.MethodGet && status == http.StatusSwitchingProtocols)
}

// accessLine Caddy 一行访问日志里要用的字段。别的（包括密钥和完整网址）解析时就丢掉了。
type accessLine struct {
	TS       float64 `json:"ts"`
	Duration float64 `json:"duration"`
	Size     int64   `json:"size"`
	Status   int     `json:"status"`
	Request  struct {
		RemoteIP   string `json:"remote_ip"`
		RemotePort string `json:"remote_port"`
		ClientIP   string `json:"client_ip"`
		Method     string `json:"method"`
		URI        string `json:"uri"`
		Headers    struct {
			Ray     []string `json:"Cf-Ray"`
			Country []string `json:"Cf-Ipcountry"`
			RTT     []string `json:"X-User-Rtt"`
		} `json:"headers"`
	} `json:"request"`
}

func first(list []string) string {
	if len(list) == 0 {
		return ""
	}
	return list[0]
}

// parseLine 不是推理请求的行返回 ok=false。peer 是对端的「地址:端口」，用来找连接。
func parseLine(line []byte) (s netq.Sample, peer netip.AddrPort, ok bool) {
	var a accessLine
	if json.Unmarshal(line, &a) != nil {
		return s, peer, false
	}
	remote, err := netip.ParseAddr(a.Request.RemoteIP)
	port, portErr := strconv.ParseUint(a.Request.RemotePort, 10, 16)
	if !inference(a.Request.Method, a.Request.URI, a.Status) || err != nil || portErr != nil || a.TS <= 0 {
		return s, peer, false
	}
	client, err := netip.ParseAddr(a.Request.ClientIP)
	if err != nil {
		client = remote
	}
	remote, client = remote.Unmap(), client.Unmap()
	peer = netip.AddrPortFrom(remote, uint16(port))
	s = netq.Sample{
		AtMS: int64((a.TS - a.Duration) * 1000), DurationMS: int64(a.Duration * 1000), Status: a.Status,
		Aborted: a.Status == 0 || a.Status == 499, Bytes: a.Size, IP: client.String(), Entry: netq.EntryDirect,
	}
	// Caddy 只在对端确实是 Cloudflare 时才把真实用户写进 client_ip，所以两者不同就是经了 Cloudflare。
	// 直连用户自己伪造的 Cf- 请求头不会被采信。
	if client != remote {
		s.Entry = netq.EntryCF
		if _, colo, found := strings.Cut(first(a.Request.Headers.Ray), "-"); found && len(colo) <= 8 {
			s.Colo = colo
		}
		if c := first(a.Request.Headers.Country); len(c) == 2 {
			s.Country = c
		}
		if v, err := strconv.ParseFloat(first(a.Request.Headers.RTT), 64); err == nil && v > 0 && v < 10_000 {
			s.EdgeRTT = v
		}
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%f|%f|%s|%s|%d|%d", a.TS, a.Duration, peer, client, a.Status, a.Size))
	s.ID = hex.EncodeToString(sum[:12])
	return s, peer, true
}

// tail 跟着一个日志文件读，文件轮转后自动换到新的。
type tail struct {
	path    string
	file    *os.File
	offset  int64
	partial []byte
}

// position 读到哪了，重启后接着读。
type position struct {
	Inode  uint64 `json:"inode"`
	Offset int64  `json:"offset"`
}

func inode(fi os.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return st.Ino
	}
	return 0
}

// openTail 有上次的位置就接着读，没有就从末尾开始。
func openTail(path string, last *position) (*tail, error) {
	t := &tail{path: path}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	t.file, t.offset = f, fi.Size()
	if last != nil {
		t.offset = 0 // 停着的时候轮转过：新文件从头读
		if last.Inode == inode(fi) && last.Offset <= fi.Size() {
			t.offset = last.Offset
		}
	}
	return t, nil
}

func (t *tail) position() position {
	fi, err := t.file.Stat()
	if err != nil {
		return position{}
	}
	return position{inode(fi), t.offset - int64(len(t.partial))}
}

// read 把新写入的整行交给 each。
func (t *tail) read(each func([]byte)) error {
	if err := t.drain(each); err != nil {
		return err
	}
	now, err := os.Stat(t.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // 正在轮转，下一轮再看
		}
		return err
	}
	open, err := t.file.Stat()
	if err != nil {
		return err
	}
	if inode(now) == inode(open) && now.Size() >= t.offset {
		return nil
	}
	next, err := os.Open(t.path)
	if err != nil {
		return err
	}
	t.file.Close()
	t.file, t.offset, t.partial = next, 0, nil
	return t.drain(each)
}

func (t *tail) drain(each func([]byte)) error {
	buf := make([]byte, 64<<10)
	for {
		n, err := t.file.ReadAt(buf, t.offset)
		t.offset += int64(n)
		chunk := buf[:n]
		for {
			i := bytes.IndexByte(chunk, '\n')
			if i < 0 {
				break
			}
			if len(t.partial) > 0 {
				each(append(t.partial, chunk[:i]...))
				t.partial = nil
			} else {
				each(chunk[:i])
			}
			chunk = chunk[i+1:]
		}
		if len(t.partial)+len(chunk) <= maxLine {
			t.partial = append(t.partial, chunk...)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// Backfill 读一个日志和它已经轮转的旧文件，补上 since 之后的请求。旧请求没有连接数据。
func Backfill(path string, since time.Time, each func(netq.Sample)) error {
	ext := filepath.Ext(path)
	old, err := filepath.Glob(strings.TrimSuffix(path, ext) + "-2*" + ext + "*")
	if err != nil {
		return err
	}
	for _, name := range append(old, path) {
		fi, err := os.Stat(name)
		if err != nil || fi.ModTime().Before(since) {
			continue
		}
		if err := backfillFile(name, since, each); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func backfillFile(name string, since time.Time, each func(netq.Sample)) error {
	f, err := os.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(name, ".gz") {
		if r, err = gzip.NewReader(f); err != nil {
			return err
		}
	}
	lines := bufio.NewScanner(r)
	lines.Buffer(make([]byte, 64<<10), maxLine)
	for lines.Scan() {
		if s, _, ok := parseLine(lines.Bytes()); ok && s.AtMS >= since.UnixMilli() {
			each(s)
		}
	}
	return lines.Err()
}
