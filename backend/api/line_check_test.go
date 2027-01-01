package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/crypto"
	"github.com/bejix/upstream-ops/backend/netq"
	"github.com/bejix/upstream-ops/backend/plaza"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestLineCheckOverHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	asked := 0
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path != "/api/v1/auth/me":
			w.WriteHeader(404)
		case r.Header.Get("Authorization") == "Bearer good-token-of-7":
			_, _ = io.WriteString(w, `{"code":0,"data":{"id":7,"email":"a@x","status":"active"}}`)
		case r.Header.Get("Authorization") == "Bearer token-of-disabled":
			_, _ = io.WriteString(w, `{"code":0,"data":{"id":8,"status":"disabled"}}`)
		default:
			w.WriteHeader(401)
			_, _ = io.WriteString(w, `{"code":401,"message":"no"}`)
		}
	}))
	defer site.Close()
	db, cleanup, err := storage.OpenTestDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	cipher, err := crypto.NewCipher("test-secret")
	if err != nil {
		t.Fatal(err)
	}
	key, _ := cipher.Encrypt("k")
	sites := storage.NewSub2APISites(db)
	if err := sites.Save(&storage.Sub2APISite{BaseURL: site.URL, AdminKeyCipher: key}); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := netq.New(storage.NewNetq(db), nil, log)
	r := gin.New()
	registerLineCheck(r, &Deps{Netq: svc, Plaza: plaza.New(sites, storage.NewSub2APIChanges(db), cipher, log), Log: log})
	call := func(method, path, token, body string) (int, string) {
		req := httptest.NewRequest(method, "/public/line-check"+path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Eo-Connecting-Ip", "117.136.5.5")
		req.Header.Set("X-Real-IP", "43.1.1.1")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	const good = "good-token-of-7"
	if code, _ := call("GET", "/plan", good, ""); code != 404 {
		t.Fatalf("off by default, got %d", code)
	}
	if _, err := svc.SaveCheckSettings(storage.NetqCheckSettings{Enabled: true, MainURL: "https://api.example.com", DirectURL: "https://direct.example.com", PortalURL: "https://hub.example.com"}); err != nil {
		t.Fatal(err)
	}
	// 直连地址等于服务器真实地址，没登录的一个字都不能看到
	for _, token := range []string{"", "short", "someone-elses-token", "token-of-disabled"} {
		for _, path := range []string{"GET /plan", "POST /result", "POST /command"} {
			method, p, _ := strings.Cut(path, " ")
			if code, body := call(method, p, token, `{"main":{"warm":[1]}}`); code != 401 || strings.Contains(body, "direct.example") {
				t.Errorf("%s with %q → %d %s", path, token, code, body)
			}
		}
	}
	asked = 0
	for range 3 {
		if code, body := call("GET", "/plan", good, ""); code != 200 || !strings.Contains(body, "https://direct.example.com") {
			t.Fatalf("plan → %d %s", code, body)
		}
	}
	if asked > 1 {
		t.Errorf("asked sub2api %d times for the same login", asked)
	}
	if code, body := call("POST", "/result", good, `{"colo":"HKG","main":{"cold":900,"warm":[320,330]},"direct":{"cold":500,"warm":[180,190]},"user_id":99,"steps":{"main":{"dns":1}}}`); code != 200 {
		t.Fatalf("result → %d %s", code, body)
	}
	if code, _ := call("POST", "/result", good, `{"main":`+strings.Repeat(" ", maxCheckBytes)+`{}}`); code != 400 {
		t.Errorf("huge body → %d", code)
	}
	out, err := svc.Checks(1)
	if err != nil || len(out.List) != 1 || out.List[0].UserID != 7 || out.List[0].Email != "a@x" || out.List[0].IP != "117.136.5.5" || out.List[0].Place == "大陆以外" || out.List[0].RouteName != "香港" || len(out.List[0].Detail.Steps) != 0 {
		t.Fatalf("saved = %+v %v", out, err)
	}

	_, body := call("POST", "/command", good, "")
	var cmd struct{ Data netq.CheckCommand }
	if json.Unmarshal([]byte(body), &cmd) != nil || cmd.Data.Code == "" {
		t.Fatalf("command = %s", body)
	}
	if code, body := call("GET", "/run/"+cmd.Data.Code+".sh", "", ""); code != 200 || !strings.HasPrefix(body, "#!/bin/sh") {
		t.Fatalf("script → %d %s", code, body)
	}
	if code, body := call("GET", "/run/22222222.sh", "", ""); code != 200 || body != "echo '这条命令不存在或已经过期，请重新要一条'\n" {
		t.Fatalf("unknown code → %d %s", code, body)
	}
	if _, body := call("POST", "/run/"+cmd.Data.Code, "", "main.try=0,0.1,0.2,0.5,200\ndirect.try=0,0.1,0.2,0.4,200"); !strings.HasPrefix(body, "已收到，编号 "+cmd.Data.Code) {
		t.Fatalf("report → %s", body)
	}
	last := 0
	for range 70 {
		last, _ = call("GET", "/run/33333333.sh", "", "")
	}
	if last != 429 {
		t.Errorf("guessing codes is not slowed down: %d", last)
	}
}
