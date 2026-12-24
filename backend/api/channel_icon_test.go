package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/bejix/upstream-ops/backend/kv"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

type iconStub struct {
	channelService
	calls int
	icon  string
	err   error
}

func (s *iconStub) SiteIcon(context.Context, uint) (string, error) {
	s.calls++
	return s.icon, s.err
}

func TestChannelIconCachesHitsAndMissesPerSite(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := storage.Open(storage.DBConfig{Driver: "sqlite", Path: filepath.Join(t.TempDir(), "icon.db")})
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AutoMigrate(db); err != nil {
		t.Fatal(err)
	}
	channels := storage.NewChannels(db)
	ch := &storage.Channel{Name: "a", Type: storage.ChannelTypeSub2API, SiteURL: "https://a.example"}
	if err := channels.Create(ch); err != nil {
		t.Fatal(err)
	}
	stub := &iconStub{icon: "data:image/png;base64,AA=="}
	r := gin.New()
	registerChannelOnboard(r.Group("/channels"), &Deps{Channels: channels, ChannelSvc: stub, KV: kv.NewMemory()})
	get := func(want string, calls int) {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/channels/"+strconv.Itoa(int(ch.ID))+"/icon", nil))
		var body struct{ Data string }
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK || body.Data != want || stub.calls != calls {
			t.Fatalf("code=%d body=%s calls=%d, want %q after %d calls", w.Code, w.Body, stub.calls, want, calls)
		}
	}
	get(stub.icon, 1)
	get(stub.icon, 1)
	// 换站点地址后重新取；取不到时返回空串，同样会缓存
	stub.err = errors.New("timeout")
	if err := db.Model(ch).Update("site_url", "https://b.example").Error; err != nil {
		t.Fatal(err)
	}
	get("", 2)
	get("", 2)
}
