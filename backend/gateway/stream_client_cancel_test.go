package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/gin-gonic/gin"
)

// 上游迟迟不回响应头时，客户端断开必须立即中止上游，而不是空等到 ForwardTimeout。
func TestForwardStreamAbortsUpstreamWhenClientLeavesBeforeHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for name, firstToken := range map[string]time.Duration{
		"last route without first token timeout": 0,
		"with first token timeout":               30 * time.Second,
	} {
		t.Run(name, func(t *testing.T) {
			started := make(chan struct{})
			upstreamCanceled := make(chan struct{})
			release := make(chan struct{})
			up := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				close(started)
				select {
				case <-r.Context().Done():
					close(upstreamCanceled)
				case <-release:
				}
			}))
			defer up.Close()
			defer close(release)

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c, _ := gin.CreateTestContext(&flushRecorder{ResponseRecorder: httptest.NewRecorder()})
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil).WithContext(ctx)

			done := make(chan streamAttemptResult, 1)
			go func() {
				done <- (&Service{}).forwardStream(
					ctx, c, &upstreamTarget{BaseURL: up.URL, APIKey: "k"}, "/v1/messages", http.MethodPost, http.Header{},
					nil, protocol.KindAnthropic, protocol.KindAnthropic, "m", false, firstToken,
				)
			}()
			<-started
			cancel()

			select {
			case res := <-done:
				if !res.ClientDisconnected || res.Committed || !errors.Is(res.Err, context.Canceled) {
					t.Fatalf("want uncommitted client cancel, got %+v", res)
				}
				if !(*Service)(nil).isClientContextError(res.Err, c) {
					t.Fatalf("error not classified as client cancel: %v", res.Err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("forwardStream kept waiting for headers after the client left")
			}
			select {
			case <-upstreamCanceled:
			case <-time.After(5 * time.Second):
				t.Fatal("upstream request was not aborted")
			}
		})
	}
}

// 已开始输出后客户端断开：仍要读完上游以同步用量，等响应头阶段的监听不能误伤这条路径。
func TestForwardStreamStillDrainsUsageWhenClientLeavesAfterCommit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var finished atomic.Bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":11,\"output_tokens\":1}}}\n\n"))
		w.(http.Flusher).Flush()
		time.Sleep(100 * time.Millisecond)
		cancel()
		time.Sleep(200 * time.Millisecond)
		if r.Context().Err() == nil {
			finished.Store(true)
		}
		_, _ = w.Write([]byte("event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":42}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer up.Close()

	rec := &flushRecorder{ResponseRecorder: httptest.NewRecorder()}
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil).WithContext(ctx)
	res := (&Service{}).forwardStream(
		ctx, c, &upstreamTarget{BaseURL: up.URL, APIKey: "k"}, "/v1/messages", http.MethodPost, http.Header{},
		nil, protocol.KindAnthropic, protocol.KindAnthropic, "m", false, 0,
	)
	if !res.Committed || !finished.Load() {
		t.Fatalf("upstream aborted after commit: committed=%v finished=%v err=%v", res.Committed, finished.Load(), res.StreamErr)
	}
	if res.Tokens.OutputTokens != 42 {
		t.Fatalf("usage not drained: %+v", res.Tokens)
	}
	if !strings.Contains(rec.Body.String(), "message_start") {
		t.Fatalf("body=%s", rec.Body.String())
	}
}
