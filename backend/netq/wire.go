// Package netq 线路质量：用户的请求经过哪个入口、往返要多久、丢了多少包，慢在哪一段。
package netq

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// 请求从哪里进来。
const (
	EntryCF     = "cf"     // 经 Cloudflare
	EntryDirect = "direct" // 直连服务器
)

// Sample 采集器上报的一次请求。只有网络信息，没有密钥、路径和内容。
type Sample struct {
	ID         string `json:"id"` // 同一次请求重复上报时不变
	AtMS       int64  `json:"at"` // 开始时间
	DurationMS int64  `json:"dur"`
	Status     int    `json:"status"`
	Aborted    bool   `json:"aborted,omitempty"` // 没答完用户就断开了
	Bytes      int64  `json:"bytes,omitempty"`
	Entry      string `json:"entry"`
	Colo       string `json:"colo,omitempty"`    // Cloudflare 节点代码，如 AMS
	Country    string `json:"country,omitempty"` // Cloudflare 给出的国家代码
	IP         string `json:"ip"`

	// EdgeRTT 用户到 Cloudflare 的往返毫秒，由 Cloudflare 写在请求头里。
	EdgeRTT float64 `json:"edge_rtt,omitempty"`
	// 下面都来自内核：直连时是用户到服务器，经 Cloudflare 时是节点到服务器。
	TCPRTT    float64 `json:"tcp_rtt,omitempty"`
	TCPMinRTT float64 `json:"tcp_min,omitempty"`
	TCPJitter float64 `json:"tcp_var,omitempty"`
	Segments  int64   `json:"segs,omitempty"` // 请求期间发出的数据包
	Retrans   int64   `json:"retrans,omitempty"`
}

// Target 一个固定拨测目标。
type Target struct {
	Addr string `json:"addr"`
	Name string `json:"name"`
	ISP  string `json:"isp"` // GroupControl 是参照点
}

// Window 几分钟里对一个目标拨测的结果。
type Window struct {
	Target   string  `json:"target"`
	AtMS     int64   `json:"at"` // 开始时间，对齐到 ProbeWindow
	Sent     int     `json:"sent"`
	Received int     `json:"recv"`
	RTT      float64 `json:"rtt,omitempty"` // 中位数，毫秒；一个都没回时是 0
	Max      float64 `json:"max,omitempty"`
}

// Hop 路由上的一跳。IP 为空表示这一跳不回应。
type Hop struct {
	TTL      int     `json:"ttl"`
	IP       string  `json:"ip,omitempty"`
	Sent     int     `json:"sent"`
	Received int     `json:"recv"`
	RTT      float64 `json:"rtt,omitempty"`
}

// 为什么追踪路由。
const (
	TraceRoutine  = "routine"  // 定时的，留作对比
	TraceDegraded = "degraded" // 线路正在变差
)

// Trace 一次路由追踪。
type Trace struct {
	Target string `json:"target"`
	AtMS   int64  `json:"at"`
	Reason string `json:"reason"`
	Hops   []Hop  `json:"hops"`
}

// Batch 一次上报。什么都没有时也会发，当作心跳。
type Batch struct {
	Version string   `json:"version"`
	Host    string   `json:"host"`
	Samples []Sample `json:"samples,omitempty"`
	Windows []Window `json:"windows,omitempty"`
	Traces  []Trace  `json:"traces,omitempty"`
}

// Plan 上报的回应：接下来拨测谁、现在要追踪谁的路由。
type Plan struct {
	Targets  []Target `json:"targets"`
	TraceNow []string `json:"trace_now,omitempty"`
}

const (
	ProbeWindow = 3 * time.Minute // 一个结果覆盖多久
)

// IngestToken 采集器上报用的密钥，由服务端密钥推出来，不用另外存。
func IngestToken(appSecret string) string {
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write([]byte("netq-ingest-v1"))
	return hex.EncodeToString(mac.Sum(nil))
}
