package plaza

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/bejix/upstream-ops/backend/storage"
)

// fakeUsers 只管用户的 sub2api：一个普通用户、一个管理员、一把密钥。
type fakeUsers struct {
	mu       sync.Mutex
	requests []string // "METHOD path?query"
	bodies   []string
	idemKeys []string
	hangUp   bool
}

func (f *fakeUsers) last() (string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[len(f.requests)-1], f.bodies[len(f.bodies)-1]
}

func connectedUsers(t *testing.T) (*Service, *fakeUsers) {
	t.Helper()
	f := &fakeUsers{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/admin")
		if r.Header.Get("X-Api-Key") != testKey {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"code":401,"message":"bad key"}`)
			return
		}
		f.mu.Lock()
		f.requests = append(f.requests, r.Method+" "+path+"?"+r.URL.RawQuery)
		f.bodies = append(f.bodies, string(body))
		if k := r.Header.Get("Idempotency-Key"); k != "" {
			f.idemKeys = append(f.idemKeys, k)
		}
		hangUp := f.hangUp && r.Method != http.MethodGet
		f.mu.Unlock()
		if hangUp {
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		ok := func(data string) { io.WriteString(w, `{"code":0,"message":"success","data":`+data+`}`) }
		no := func(status int, reason, message string) {
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(map[string]any{"code": status, "reason": reason, "message": message})
		}
		switch {
		case path == "/groups/all":
			ok(`[{"id":1,"name":"公开","platform":"openai","status":"active","rate_multiplier":0.5},{"id":2,"name":"月卡","platform":"openai","status":"inactive","subscription_type":"subscription","is_exclusive":true}]`)
		case path == "/users" && r.Method == http.MethodPost:
			if strings.Contains(string(body), "taken@") {
				no(http.StatusConflict, "EMAIL_EXISTS", "email already exists")
				return
			}
			ok(`{"id":77,"email":"new@x.com","balance":0}`)
		case path == "/users/7" && r.Method == http.MethodGet, path == "/users/7" && r.Method == http.MethodPut, strings.HasPrefix(path, "/users/7/balance") && r.Method == http.MethodPost:
			ok(`{"id":7,"email":"u@x.com","username":"u","notes":"","role":"user","status":"active","balance":5,"concurrency":3,"rpm_limit":0,"allowed_groups":null,"group_rates":{"1":0.4}}`)
		case path == "/users/1" && r.Method == http.MethodGet:
			ok(`{"id":1,"email":"admin@x.com","role":"admin","balance":0}`)
		case path == "/users/1" && r.Method == http.MethodDelete:
			no(http.StatusBadRequest, "ADMIN_DELETE_FORBIDDEN", "cannot delete admin user")
		case path == "/users/7" && r.Method == http.MethodDelete:
			ok(`{"message":"ok"}`)
		case path == "/users/7/api-keys":
			ok(`{"items":[{"id":9,"name":"我的","key":"sk-0123456789abcdefSECRETTAIL","group_id":1,"status":"active","user":{"email":"u@x.com"},"ip_whitelist":["1.2.3.4"]}],"total":1}`)
		case path == "/api-keys/9":
			ok(`{"api_key":{"key":"sk-0123456789abcdefSECRETTAIL"},"auto_granted_group_access":true,"granted_group_name":"月卡"}`)
		case r.Method == http.MethodGet && path == "/users":
			ok(`{"items":[],"total":0}`)
		default:
			io.WriteString(w, `{"code":0,"message":"success"}`) // sub2api 没有内容时不带 data
		}
	}))
	t.Cleanup(srv.Close)
	s := newService(t)
	s.UseUserChanges(storage.NewSub2APIUserChanges(openTestDB(t)))
	if _, err := s.Connect(context.Background(), srv.URL, testKey); err != nil {
		t.Fatal(err)
	}
	return s, f
}

func lastChange(t *testing.T, s *Service) UserChangeView {
	t.Helper()
	list, err := s.UserChanges(0, 0)
	if err != nil || len(list) == 0 {
		t.Fatalf("changes = %v, %v", list, err)
	}
	return list[0]
}

func TestUserListPassesOnlyKnownFilters(t *testing.T) {
	s, f := connectedUsers(t)
	_, err := s.Users(context.Background(), url.Values{"search": {"a b&role=admin"}, "attr[3]": {"x"}, "attr[x]": {"y"}, "include_deleted": {"1"}, "status": {"active"}})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := f.last()
	q, _ := url.ParseQuery(strings.SplitN(req, "?", 2)[1])
	if q.Get("search") != "a b&role=admin" || q.Get("attr[3]") != "x" || q.Get("status") != "active" || q.Get("include_subscriptions") != "true" || len(q) != 4 {
		t.Fatalf("query = %v", q)
	}
}

func TestUserKeysNeverLeaveTheServer(t *testing.T) {
	s, _ := connectedUsers(t)
	keys, err := s.UserKeys(context.Background(), 7, nil)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := s.UpdateUserKey(context.Background(), 7, 9, KeyEdit{GroupID: ptr(int64(2))})
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal([]any{keys, moved, lastChange(t, s)})
	if strings.Contains(string(out), "SECRET") || strings.Contains(string(out), "ip_whitelist") {
		t.Fatalf("leaked: %s", out)
	}
	for _, want := range []string{`"key":"sk-0123…TAIL"`, `"granted_group_name":"月卡"`, `"before":1,"after":2`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
	var remote *RemoteError
	if _, err := s.UpdateUserKey(context.Background(), 7, 10, KeyEdit{GroupID: ptr(int64(2))}); !errors.As(err, &remote) {
		t.Fatalf("someone else's key: %v", err)
	}
}

func TestUpdateUserRecordsOnlyWhatChanged(t *testing.T) {
	s, f := connectedUsers(t)
	_, err := s.UpdateUser(context.Background(), 7, UserEdit{
		Email: ptr("u@x.com"), Notes: ptr("常客"), RPMLimit: ptr(0), Concurrency: ptr(8), Password: ptr("hunter22"),
		AllowedGroups: &[]int64{}, GroupRates: map[string]*float64{"1": nil, "2": ptr(0.3)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, body := f.last(); !strings.Contains(body, `"group_rates":{"1":null,"2":0.3}`) || !strings.Contains(body, `"allowed_groups":[]`) || strings.Contains(body, `"role"`) {
		t.Fatalf("body = %s", body)
	}
	change := lastChange(t, s)
	out, _ := json.Marshal(change.Lines)
	want := `[{"field":"notes","before":"","after":"常客"},{"field":"concurrency","before":3,"after":8},{"field":"group_rates","before":{"1":0.4,"2":null},"after":{"1":null,"2":0.3}},{"field":"password"}]`
	if string(out) != want || change.UserEmail != "u@x.com" || change.Error != "" {
		t.Fatalf("lines = %s\nwant    %s", out, want)
	}
	if strings.Contains(change.Detail, "hunter22") {
		t.Fatal("password was stored")
	}
}

func TestBalance(t *testing.T) {
	s, f := connectedUsers(t)
	ctx := context.Background()
	var input *InputError
	for name, in := range map[string]BalanceEdit{
		"too much": {5.01, "subtract", ""}, "zero": {0, "add", ""}, "negative": {-1, "add", ""}, "set": {1, "set", ""},
	} {
		if _, err := s.AdjustBalance(ctx, 7, in, "key-12345"); !errors.As(err, &input) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.AdjustBalance(ctx, 7, BalanceEdit{1, "add", ""}, ""); !errors.As(err, &input) {
		t.Errorf("without a key: %v", err)
	}
	if len(f.idemKeys) != 0 {
		t.Fatal("a refused request reached sub2api")
	}
	if _, err := s.AdjustBalance(ctx, 7, BalanceEdit{2.5, "add", " 补偿 "}, "key-12345"); err != nil {
		t.Fatal(err)
	}
	if len(f.idemKeys) != 1 || f.idemKeys[0] != "key-12345" {
		t.Fatalf("idempotency keys = %v", f.idemKeys)
	}
	if out, _ := json.Marshal(lastChange(t, s).Lines); string(out) != `[{"field":"amount","after":2.5},{"field":"notes","after":"补偿"}]` {
		t.Fatalf("lines = %s", out)
	}
}

func TestUserErrorsAreReadable(t *testing.T) {
	s, f := connectedUsers(t)
	ctx := context.Background()
	results, err := s.DeleteUsers(ctx, []int64{1, 7})
	if err != nil || results[0].Error != reasonText["ADMIN_DELETE_FORBIDDEN"] || results[1].Error != "" {
		t.Fatalf("delete = %+v, %v", results, err)
	}
	_, err = s.CreateUser(ctx, UserEdit{Email: ptr("taken@x.com"), Password: ptr("123456")})
	if err == nil || err.Error() != "这个邮箱已经注册过了" || lastChange(t, s).Error == "" {
		t.Fatalf("create = %v", err)
	}
	if _, err := s.CreateUser(ctx, UserEdit{Email: ptr("new@x.com"), Password: ptr("123456")}); err != nil || lastChange(t, s).UserID != 77 {
		t.Fatalf("create = %v, %+v", err, lastChange(t, s))
	}
	f.hangUp = true
	_, err = s.UpdateUser(ctx, 7, UserEdit{Status: ptr("disabled")})
	if err == nil || !strings.Contains(err.Error(), "不确定有没有改成功") || !strings.Contains(lastChange(t, s).Error, "不确定") {
		t.Fatalf("cut connection = %v", err)
	}
}

func TestChangeWithoutDetailsIsAnEmptyList(t *testing.T) {
	s, _ := connectedUsers(t)
	if err := s.ReorderAttributes(context.Background(), []int64{2, 1}); err != nil {
		t.Fatal(err)
	}
	if out, _ := json.Marshal(lastChange(t, s)); !strings.Contains(string(out), `"lines":[]`) {
		t.Fatalf("change = %s", out)
	}
}

func TestWritesNeedALog(t *testing.T) {
	s, f := connectedUsers(t)
	s.userChanges = nil
	n := len(f.requests)
	if _, err := s.DisableUsers(context.Background(), []int64{7}); err == nil || len(f.requests) != n {
		t.Fatalf("wrote without a log: %v", err)
	}
}

func TestUserGroups(t *testing.T) {
	s, _ := connectedUsers(t)
	groups, err := s.UserGroups(context.Background())
	out, _ := json.Marshal(groups)
	if err != nil || string(out) != `[{"id":1,"name":"公开","platform":"openai","active":true,"is_exclusive":false,"subscription":false,"rate_multiplier":0.5},{"id":2,"name":"月卡","platform":"openai","active":false,"is_exclusive":true,"subscription":true,"rate_multiplier":1}]` {
		t.Fatalf("%s, %v", out, err)
	}
}
