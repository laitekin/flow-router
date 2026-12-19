package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bejix/upstream-ops/backend/gateway/protocol"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

func imageTestPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func imageFormTestBody(t *testing.T, duplicateModel bool) ([]byte, string) {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for key, value := range map[string]string{"model": "gpt-image-2.6", "n": "2", "size": "4096x4096", "prompt": "Apply the marked changes."} {
		if err := w.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if duplicateModel {
		_ = w.WriteField("model", "other-model")
	}
	for _, key := range []string{"image", "markup", "mask"} {
		p, err := w.CreateFormFile(key, key+".png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Write(imageTestPNG(t)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes(), w.FormDataContentType()
}

func imageForwardFixture(t *testing.T, handler http.HandlerFunc, retries bool) *healthFixture {
	t.Helper()
	f := newHealthFixture(t)
	up := httptest.NewServer(handler)
	t.Cleanup(up.Close)
	routes, err := f.svc.Routes.ListByGroupID(f.group.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range routes {
		if route.ID != f.routeA {
			continue
		}
		p, err := f.svc.Providers.FindByID(route.GatewayProviderID)
		if err != nil {
			t.Fatal(err)
		}
		p.BaseURL = up.URL
		if err := f.svc.Providers.Update(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.db.Model(f.group).Updates(map[string]any{
		"models_json":        `[{"id":"gpt-image-2.6"}]`,
		"model_mapping_json": `{"gpt-image-2.6":"gpt-image-2.6-flare"}`,
		"retry_enabled":      retries, "retry_count": 3, "failover_enabled": false,
	}).Error; err != nil {
		t.Fatal(err)
	}
	return f
}

func callImageFixture(f *healthFixture, path string, body []byte, ct string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	c.Request.Header.Set("Authorization", "Bearer test-health-key")
	c.Request.Header.Set("Content-Type", ct)
	f.svc.runtime().HandleForward(c, path, protocol.KindOpenAIChat)
	return w
}

func TestImageMultipartForwardingPreservesUploadsAndRoutesModel(t *testing.T) {
	var calls atomic.Int32
	f := imageForwardFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/v1/images/edits" {
			t.Errorf("path %s", r.URL.Path)
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		defer r.MultipartForm.RemoveAll()
		if r.FormValue("model") != "gpt-image-2.6-flare" || r.FormValue("n") != "2" || r.FormValue("size") != "4096x4096" {
			t.Errorf("fields %v", r.MultipartForm.Value)
		}
		if len(r.MultipartForm.File["image[]"]) != 2 || len(r.MultipartForm.File["mask"]) != 1 || len(r.MultipartForm.File["markup"]) != 0 {
			t.Errorf("files %v", r.MultipartForm.File)
		}
		for _, files := range r.MultipartForm.File {
			for _, file := range files {
				in, err := file.Open()
				if err != nil {
					t.Error(err)
					continue
				}
				data, _ := io.ReadAll(in)
				in.Close()
				if !bytes.Equal(data, imageTestPNG(t)) {
					t.Error("upload bytes changed")
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"b64_json":"aGVsbG8="},{"b64_json":"aGVsbG8="}]}`)
	}, false)
	body, ct := imageFormTestBody(t, false)
	w := callImageFixture(f, "/v1/images/edits", body, ct)
	if w.Code != 200 || calls.Load() != 1 {
		t.Fatalf("%d %s calls=%d", w.Code, w.Body.String(), calls.Load())
	}
	var usage storage.GatewayUsageLog
	if err := f.db.Where("gateway_group_id = ?", f.group.ID).First(&usage).Error; err != nil {
		t.Fatal(err)
	}
	if usage.RequestedModel != "gpt-image-2.6" || usage.UpstreamModel != "gpt-image-2.6-flare" {
		t.Fatalf("models lost: %+v", usage)
	}
	form, err := parseImageMultipart("/v1/images/edits", ct, body)
	if err != nil {
		t.Fatal(err)
	}
	billing := billingInputFromRequest("/v1/images/edits", form.metadata)
	if billing.RequestCount != 2 || billing.SizeTier != "4096x4096" {
		t.Fatalf("billing metadata lost: %+v", billing)
	}
}

func TestImageMultipartRejectsAmbiguousModelBeforeUpstream(t *testing.T) {
	f := imageForwardFixture(t, func(w http.ResponseWriter, r *http.Request) { t.Error("invalid request reached upstream") }, false)
	body, ct := imageFormTestBody(t, true)
	w := callImageFixture(f, "/v1/images/edits", body, ct)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "duplicate image field") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}

func TestImageFailuresRetryOnlyOnceWithGroupOptIn(t *testing.T) {
	for _, tc := range []struct {
		name                string
		status              int
		body                string
		enabled, alwaysFail bool
		hits                int
	}{
		{"text_reply", 400, `{"error":{"code":"upstream_text_reply","type":"invalid_request_error"}}`, true, false, 2},
		{"upstream_502", 502, `{"error":{"type":"upstream_error"}}`, true, false, 2},
		{"bounded", 502, `{"error":{"type":"upstream_error"}}`, true, true, 2},
		{"disabled", 502, `{"error":{"type":"upstream_error"}}`, false, true, 1},
		{"bad_file", 400, `{"error":{"code":"unsupported_file_field","param":"file"}}`, true, true, 1},
		{"auth", 403, `{"error":{"message":"permission denied"}}`, true, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			f := imageForwardFixture(t, func(w http.ResponseWriter, r *http.Request) {
				n := hits.Add(1)
				w.Header().Set("Content-Type", "application/json")
				if n == 1 || tc.alwaysFail {
					w.WriteHeader(tc.status)
					io.WriteString(w, tc.body)
					return
				}
				io.WriteString(w, `{"data":[{"b64_json":"aGVsbG8="}]}`)
			}, tc.enabled)
			w := callImageFixture(f, "/v1/images/generations", []byte(`{"model":"gpt-image-2.6","prompt":"A blue square"}`), "application/json")
			if int(hits.Load()) != tc.hits {
				t.Fatalf("upstream calls=%d want %d", hits.Load(), tc.hits)
			}
			want := tc.status
			if tc.hits == 2 && !tc.alwaysFail {
				want = 200
			}
			if w.Code != want {
				t.Fatalf("status=%d want=%d body=%s", w.Code, want, w.Body.String())
			}
			var logs []storage.GatewayUsageLog
			f.db.Where("gateway_group_id = ?", f.group.ID).Order("attempt").Find(&logs)
			if len(logs) != tc.hits {
				t.Fatalf("missing attempt audit: %d", len(logs))
			}
		})
	}
}

func TestImageTimeoutNeverReplayed(t *testing.T) {
	if retryableImageResponse("/v1/images/generations", 502, []byte(`{"error":{"type":"upstream_error"}}`), context.DeadlineExceeded) {
		t.Fatal("uncertain timeout must not replay generation")
	}
	if retryableImageResponse("/v1/chat/completions", 400, []byte(`{"error":{"code":"upstream_text_reply"}}`), nil) {
		t.Fatal("image policy escaped images endpoints")
	}
}

func TestImageMultipartNonImageMarkupIsPreserved(t *testing.T) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	_ = w.WriteField("model", "gpt-image-2.6")
	p, _ := w.CreateFormFile("markup", "annotations.json")
	io.WriteString(p, `{"x":1}`)
	_ = w.Close()
	form, err := parseImageMultipart("/v1/images/edits", w.FormDataContentType(), b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	raw, ct, err := form.rewrite("gpt-image-2.6")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/v1/images/edits", bytes.NewReader(raw))
	req.Header.Set("Content-Type", ct)
	if err = req.ParseMultipartForm(1 << 20); err != nil {
		t.Fatal(err)
	}
	defer req.MultipartForm.RemoveAll()
	if len(req.MultipartForm.File["markup"]) != 1 {
		t.Fatal("non-image annotation was silently reinterpreted")
	}
	var meta map[string]any
	if err = json.Unmarshal(form.metadata, &meta); err != nil {
		t.Fatal(err)
	}
}
