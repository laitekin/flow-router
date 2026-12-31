package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/gateway"
	"github.com/bejix/upstream-ops/backend/gateway/plugin"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestGatewayPluginsAPI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, cleanup, err := storage.OpenTestDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	providers := storage.NewGatewayProviders(db)
	provider := &storage.GatewayProvider{Name: "河图", BaseURL: "https://upstream.test", APIKeyCipher: "x"}
	if err := providers.Create(provider); err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	registerGatewayAdmin(r.Group("/api"), &Deps{Gateway: &gateway.Service{
		Channels: storage.NewChannels(db), Providers: providers,
		Plugins: plugin.NewManager(storage.NewGatewayPlugins(db), plugin.Builtin(), nil),
	}})

	call := func(method, path, body string, want int) plugin.Status {
		t.Helper()
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(method, "/api/gateway/plugins"+path, strings.NewReader(body)))
		if rec.Code != want {
			t.Fatalf("%s %s %s: %d %s", method, path, body, rec.Code, rec.Body)
		}
		var out struct{ Items []plugin.Status }
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if len(out.Items) == 0 {
			return plugin.Status{}
		}
		return out.Items[0]
	}

	if st := call("GET", "", "", 200); st.ID != plugin.SSEDedupeID || st.Enabled || st.Targets == nil {
		t.Fatalf("默认应停用：%+v", st)
	}
	path := "/" + plugin.SSEDedupeID
	bound := `[{"source_kind":"provider","source_id":1}]`
	call("PUT", "/nope", `{"enabled":true,"targets":`+bound+`}`, 404)
	call("PUT", path, `{"targets":`+bound+`}`, 400)
	call("PUT", path, `{"enabled":true,"targets":[]}`, 400)
	call("PUT", path, `{"enabled":true,"targets":[{"source_kind":"monitor","source_id":1}]}`, 400)
	call("PUT", path, `{"enabled":true,"targets":[{"source_kind":"bogus","source_id":1}]}`, 400)

	st := call("PUT", path, `{"enabled":true,"targets":`+bound+`}`, 200)
	if !st.Enabled || len(st.Targets) != 1 || st.EnabledAt == nil {
		t.Fatalf("%+v", st)
	}
	// 绑定的上游已删除也能停用，绑定保留
	if err := providers.Delete(provider.ID); err != nil {
		t.Fatal(err)
	}
	if st = call("PUT", path, `{"enabled":false,"targets":`+bound+`}`, 200); st.Enabled || len(st.Targets) != 1 {
		t.Fatalf("%+v", st)
	}
}
