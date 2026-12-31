package plugin

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
)

// maxEventBytes 单个事件的缓冲上限。超过就放弃修补、原样放行，由后面的行长限制去处理。
const maxEventBytes = 64 << 20

// observer 接收一条流的处理结果，用于统计。
type observer interface {
	verdict(Verdict) // 每条流最多一次，只会是 Clean 或 Affected
	dropped()
	failed(reason any)
}

// filteredBody 把 SSE 响应体按事件切开交给插件，其余字节原样保留。
type filteredBody struct {
	src     io.Closer
	r       *bufio.Reader
	filter  StreamFilter
	obs     observer
	event   []byte // 正在拼的事件
	line    int    // 当前行在 event 里的起点
	out     []byte // 已放行、还没被读走
	err     error
	raw     bool // 不再经过插件
	decided bool
}

func newFilteredBody(src io.ReadCloser, filter StreamFilter, obs observer) io.ReadCloser {
	return &filteredBody{src: src, r: bufio.NewReaderSize(src, 32*1024), filter: filter, obs: obs}
}

func (b *filteredBody) Close() error { return b.src.Close() }

func (b *filteredBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for len(b.out) == 0 {
		if b.err != nil {
			return 0, b.err
		}
		if b.raw {
			return b.r.Read(p)
		}
		b.fill()
	}
	n := copy(p, b.out)
	b.out = b.out[n:]
	return n, nil
}

// fill 读一行（或半行）；凑齐一个事件时决定去留。
func (b *filteredBody) fill() {
	chunk, err := b.r.ReadSlice('\n')
	b.event = append(b.event, chunk...)
	switch {
	case errors.Is(err, bufio.ErrBufferFull): // 长行，继续拼
		if len(b.event) > maxEventBytes {
			b.raw = true
			b.release()
		}
		return
	case err != nil:
		b.err = err
		if errors.Is(err, io.EOF) && len(b.event) > 0 {
			b.finishEvent() // 末尾没有空行的事件
		} else {
			b.release()
		}
		return
	}
	blank := len(bytes.TrimSpace(b.event[b.line:])) == 0
	b.line = len(b.event)
	if blank {
		b.finishEvent()
	} else if len(b.event) > maxEventBytes {
		b.raw = true
		b.release()
	}
}

func (b *filteredBody) finishEvent() {
	ev, ok := parseEvent(b.event)
	if ok && b.shouldDrop(ev) {
		b.event, b.line = b.event[:0], 0
		b.obs.dropped()
		return
	}
	b.release()
}

func (b *filteredBody) release() {
	b.out = b.event
	b.event, b.line = nil, 0
}

func (b *filteredBody) shouldDrop(ev Event) (drop bool) {
	defer func() {
		if reason := recover(); reason != nil {
			drop, b.raw = false, true
			b.obs.failed(reason)
		}
	}()
	drop, verdict := b.filter.Filter(ev)
	if (verdict == Clean || verdict == Affected) && !b.decided {
		b.decided = true
		b.obs.verdict(verdict)
	}
	b.raw = verdict == Clean || verdict == Skipped
	return drop
}

// parseEvent 解析方式与网关读流时一致。没有 data 的（注释、空行）不算事件。
func parseEvent(raw []byte) (Event, bool) {
	var ev Event
	var data []string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "event:"); ok {
			ev.Name = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(data, strings.TrimSpace(v))
		}
	}
	ev.Data = strings.Join(data, "\n")
	return ev, len(data) > 0
}
