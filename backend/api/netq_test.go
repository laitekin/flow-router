package api

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bejix/upstream-ops/backend/netq"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func TestNetqIngestNeedsItsToken(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, cleanup, err := storage.OpenTestDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	d := &Deps{Netq: netq.New(storage.NewNetq(db), nil, nil), NetqToken: netq.IngestToken("secret")}
	r := gin.New()
	registerNetqIngest(r, d)
	post := func(token, body string) int {
		var buf bytes.Buffer
		z := gzip.NewWriter(&buf)
		_, _ = z.Write([]byte(body))
		z.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/netq/ingest", &buf)
		req.Header.Set("Content-Encoding", "gzip")
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	ok := `{"host":"h","version":"v","samples":[]}`
	for _, tc := range []struct {
		token, body string
		want        int
	}{
		{d.NetqToken, ok, 200}, {"", ok, 401}, {netq.IngestToken("other"), ok, 401}, {d.NetqToken, "{", 400},
		{d.NetqToken, `{"samples":[{"id":"x","ip":"nope","entry":"cf"}]}`, 400},
		{d.NetqToken, `{"host":"` + strings.Repeat("a", maxBatchBytes) + `"}`, 400},
	} {
		if got := post(tc.token, tc.body); got != tc.want {
			t.Errorf("token=%.6s body=%.30s → %d, want %d", tc.token, tc.body, got, tc.want)
		}
	}
}
