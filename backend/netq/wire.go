// Package netq 线路质量：用户的请求经过哪个入口、往返要多久、丢了多少包，慢在哪一段。
package netq

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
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

// Batch 一次上报。没有新请求时也会发，当作心跳。
type Batch struct {
	Version string   `json:"version"`
	Host    string   `json:"host"`
	Samples []Sample `json:"samples"`
}

// IngestToken 采集器上报用的密钥，由服务端密钥推出来，不用另外存。
func IngestToken(appSecret string) string {
	mac := hmac.New(sha256.New, []byte(appSecret))
	mac.Write([]byte("netq-ingest-v1"))
	return hex.EncodeToString(mac.Sum(nil))
}
