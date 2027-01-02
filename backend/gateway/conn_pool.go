// 到上游的连接复用。
package gateway

import (
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	// 闲置多久就不再用。上游通常 60 秒以上才关空闲连接，取一半避免用到正要被关的。
	connIdleLimit = 30 * time.Second
	// 同一上游最多留多少条空闲连接。
	connIdleMax = 128
	// 关闭响应时，最近这么久内收到过数据才算连接正常。
	connQuietLimit = 2 * time.Second
	// 复用的连接在这么久内失败，按连接已失效处理，换新连接重发一次。
	connRetryWithin = 10 * time.Second
)

// connPool 保存用完的上游连接，省掉下次的 TCP 和 TLS 握手。零值可用。
//
// 一条连接同一时间只给一个请求用（一个 Transport 只承载一条连接），不做 HTTP/2 多路复用：
// 对话请求动辄几 MB，挤在同一条连接上会互相拖慢，一条卡住还会连累其他人。
type connPool struct {
	mu   sync.Mutex
	idle map[string][]idleConn // 代理 + 上游地址 → 空闲连接，末尾最新
}

type idleConn struct {
	transport *http.Transport
	since     time.Time
}

func (p *connPool) forProxy(proxy string) http.RoundTripper {
	return &pooledTransport{pool: p, proxy: proxy}
}

// take 取最近用过的一条；没有可用的则返回 nil。顺带丢掉放太久的。
func (p *connPool) take(key string, now time.Time) *http.Transport {
	p.mu.Lock()
	defer p.mu.Unlock()
	list := p.idle[key]
	stale := 0
	for stale < len(list) && now.Sub(list[stale].since) >= connIdleLimit {
		list[stale].transport.CloseIdleConnections()
		stale++
	}
	list = list[stale:]
	if len(list) == 0 {
		delete(p.idle, key)
		return nil
	}
	last := list[len(list)-1].transport
	p.idle[key] = list[:len(list)-1]
	return last
}

func (p *connPool) put(key string, t *http.Transport) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.idle[key]) >= connIdleMax {
		t.CloseIdleConnections()
		return
	}
	if p.idle == nil {
		p.idle = map[string][]idleConn{}
	}
	p.idle[key] = append(p.idle[key], idleConn{transport: t, since: time.Now()})
}

type pooledTransport struct {
	pool  *connPool
	proxy string
}

func (p *pooledTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	key := p.proxy + "|" + req.URL.Scheme + "://" + req.URL.Host
	start := time.Now()
	t := p.pool.take(key, start)
	reused := t != nil
	if !reused {
		t = newUpstreamTransport(p.proxy)
	}
	resp, err := t.RoundTrip(req)
	if err != nil {
		t.CloseIdleConnections()
		// 空闲连接可能刚被上游关掉，这不是上游故障，换一条新连接重发。
		if !reused || req.Context().Err() != nil || time.Since(start) > connRetryWithin || (req.Body != nil && req.GetBody == nil) {
			return nil, err
		}
		retry := req
		if req.GetBody != nil {
			body, bodyErr := req.GetBody()
			if bodyErr != nil {
				return nil, err
			}
			retry = req.Clone(req.Context())
			retry.Body = body
		}
		t = newUpstreamTransport(p.proxy)
		if resp, err = t.RoundTrip(retry); err != nil {
			t.CloseIdleConnections()
			return nil, err
		}
	}
	if resp.StatusCode == http.StatusSwitchingProtocols {
		return resp, nil // WebSocket 独占这条连接，用完即关
	}
	resp.Body = &pooledBody{ReadCloser: resp.Body, lastRead: time.Now(), done: func(healthy bool) {
		if healthy {
			p.pool.put(key, t)
		} else {
			t.CloseIdleConnections()
		}
	}}
	return resp, nil
}

// pooledBody 响应读完或关闭后归还连接。
type pooledBody struct {
	io.ReadCloser
	mu       sync.Mutex
	lastRead time.Time
	finished bool
	closed   bool
	done     func(healthy bool)
}

func (b *pooledBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.mu.Lock()
	if n > 0 || err == io.EOF {
		b.lastRead = time.Now()
	}
	b.finished = b.finished || err == io.EOF
	b.mu.Unlock()
	return n, err
}

// Close 归还连接。流式回复通常在终态事件后就关闭，不等 EOF；只要刚刚还在收数据，连接就是好的。
// 很久没动静才关闭的（首字超时、上游挂死）不再复用。
func (b *pooledBody) Close() error {
	err := b.ReadCloser.Close()
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.closed {
		b.closed = true
		b.done(b.finished || time.Since(b.lastRead) < connQuietLimit)
	}
	return err
}
