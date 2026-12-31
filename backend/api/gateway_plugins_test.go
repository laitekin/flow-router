package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bejix/upstream-ops/backend/auth"
	"github.com/bejix/upstream-ops/backend/config"
	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/gateway"
	"github.com/bejix/upstream-ops/backend/gateway/plugin"
	"github.com/bejix/upstream-ops/backend/runtimeconfig"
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
	cipher, err := crypto.NewCipher("test-secret-test-secret-test-secret")
	if err != nil {
		t.Fatal(err)
	}
	login, err := auth.New("admin", "password", "secret", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	withLogin := func(svc *auth.Service) *runtimeconfig.Manager {
		return runtimeconfig.New("", "", nil, nil, nil, nil, svc, nil, config.ProxyConfig{}, config.UpstreamConfig{}, config.GatewayConfig{}, nil)
	}
	deps := &Deps{Runtime: withLogin(nil), Gateway: &gateway.Service{
		Plugins: plugin.NewManager(plugin.Deps{Repo: storage.NewGatewayPlugins(db), Cipher: cipher, Builtin: plugin.Builtin()}),
	}}
	r := gin.New()
	registerGatewayAdmin(r.Group("/api"), deps)
	call := func(method, path string, body any, want int) string {
		t.Helper()
		raw, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(method, "/api/gateway/plugins"+path, strings.NewReader(string(raw))))
		if rec.Code != want {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	type obj = map[string]any
	all := []obj{{"kind": "all"}}
	source := obj{"source": "module.exports = { api: 1, id: 'a.b', name: 'n', version: '1', config: [{ key: 'k', type: 'string', secret: true }], hooks: { done() {} } }"}

	// 没开后台登录：内置插件能开关，上传代码不行
	call("PUT", "/"+plugin.SSEDedupeID, obj{"enabled": true, "bindings": all}, 200)
	call("POST", "", source, 403)
	call("POST", "/check", source, 403)
	call("DELETE", "/a.b", nil, 403)

	deps.Runtime = withLogin(login)
	if out := call("POST", "/check", source, 200); !strings.Contains(out, `"hooks":["done"]`) {
		t.Fatal(out)
	}
	call("PUT", "/a.b", obj{"enabled": true, "bindings": all}, 404)
	call("POST", "", obj{"source": "nope("}, 400)
	call("POST", "", source, 200)
	call("PUT", "/a.b", obj{"bindings": all}, 400)
	call("PUT", "/a.b", obj{"enabled": true, "bindings": []obj{}}, 400)
	call("PUT", "/a.b", obj{"enabled": true, "bindings": []obj{{"kind": "bogus"}}}, 400)
	out := call("PUT", "/a.b", obj{"enabled": true, "bindings": all, "config": obj{"k": "s3cret"}}, 200)
	if strings.Contains(out, "s3cret") || !strings.Contains(out, `"secrets_set":["k"]`) {
		t.Fatalf("密文不能返回：%s", out)
	}
	if out := call("GET", "", nil, 200); strings.Contains(out, "s3cret") {
		t.Fatal(out)
	}
	if out := call("GET", "/a.b/revisions", nil, 200); !strings.Contains(out, `"version":"1"`) {
		t.Fatal(out)
	}
	if out := call("GET", "/a.b/revisions/1", nil, 200); !strings.Contains(out, "module.exports") {
		t.Fatal(out)
	}
	call("POST", "/a.b/revisions/1/activate", nil, 200)
	call("POST", "/a.b/revisions/99/activate", nil, 404)
	call("DELETE", "/"+plugin.SSEDedupeID, nil, 400)
	call("DELETE", "/a.b", nil, 200)
	call("GET", "/a.b/revisions/1", nil, 404)
	if out := call("GET", "/guide", nil, 200); !strings.Contains(out, "module.exports") {
		t.Fatal("缺少开发说明")
	}
}
