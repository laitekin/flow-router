package plugin

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
)

// maxEventBytes 单个事件的缓冲上限。超过就放弃修补、原样放行，由后面的行长限制去处理。
const maxEventBytes = 64 << 20

// observer 接收一条流的处理结果，用于统计。
type observer interface {
	verdict(Verdict) // 每条流最多一次，只会是 Clean 或 Affected
	changed()        // 每改动一个事件一次
	failed(error)    // 每条流最多一次，之后的内容不再经过插件
	closed()         // 流被关闭，可能多次，可能和读取并发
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

func (b *filteredBody) Close() error {
	b.obs.closed()
	return b.src.Close()
}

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
	if !ok {
		b.release()
		return
	}
	out, verdict, err := safeFilter(b.filter, ev)
	if err != nil {
		b.raw = true
		b.obs.failed(err)
		b.release()
		return
	}
	if (verdict == Clean || verdict == Affected) && !b.decided {
		b.decided = true
		b.obs.verdict(verdict)
	}
	b.raw = verdict == Clean || verdict == Skipped
	if len(out) == 1 && out[0] == ev {
		b.release() // 没改就保留原始字节
		return
	}
	b.obs.changed()
	b.event, b.line = b.event[:0], 0
	for _, item := range out {
		b.out = appendEvent(b.out, item)
	}
}

func (b *filteredBody) release() {
	b.out = b.event
	b.event, b.line = nil, 0
}

func safeFilter(f StreamFilter, ev Event) (out []Event, verdict Verdict, err error) {
	defer recoverTo(&err)
	return f.Filter(ev)
}

func recoverTo(err *error) {
	if reason := recover(); reason != nil {
		*err = fmt.Errorf("panic: %v", reason)
	}
}

func appendEvent(dst []byte, ev Event) []byte {
	if ev.Name != "" {
		dst = append(append(append(dst, "event: "...), ev.Name...), '\n')
	}
	for _, line := range strings.Split(ev.Data, "\n") {
		dst = append(append(append(dst, "data: "...), line...), '\n')
	}
	return append(dst, '\n')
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
