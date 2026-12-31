package api

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"ghproxy/config"

	"github.com/infinite-iroha/touka"
)

func newTestEngine(t *testing.T, cfg *config.Config) *touka.Engine {
	t.Helper()
	r := touka.New()
	InitHandleRouter(cfg, r, "0.0.9")
	return r
}

// TestHeadMatchesGet 校验 HEAD 与 GET 的响应头一致、且 HEAD 不返回正文。
//
// RFC 9110 §9.3.2：HEAD 的响应头应当与 GET 相同。
func TestHeadMatchesGet(t *testing.T) {
	r := newTestEngine(t, &config.Config{})

	paths := []string{
		"/api/version", "/api/healthcheck", "/api/ok", "/api/size_limit",
		"/api/whitelist/status", "/api/blacklist/status", "/api/cors/status",
		"/api/rate_limit/status", "/api/rate_limit/limit",
		"/api/smartgit/status", "/api/shell_nest/status", "/api/oci_proxy/status",
	}

	for _, path := range paths {
		getRec := httptest.NewRecorder()
		r.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, path, nil))
		if getRec.Code != http.StatusOK {
			t.Fatalf("GET %s 状态码 = %d, 期望 200", path, getRec.Code)
		}

		headRec := httptest.NewRecorder()
		r.ServeHTTP(headRec, httptest.NewRequest(http.MethodHead, path, nil))
		if headRec.Code != http.StatusOK {
			t.Errorf("HEAD %s 状态码 = %d, 期望 200", path, headRec.Code)
			continue
		}
		if headRec.Body.Len() != 0 {
			t.Errorf("HEAD %s 不应返回正文, 实际 %d 字节", path, headRec.Body.Len())
		}
		wantLen := strconv.Itoa(getRec.Body.Len())
		if got := headRec.Header().Get("Content-Length"); got != wantLen {
			t.Errorf("HEAD %s 的 Content-Length = %q, 期望 %q(与 GET 正文一致)", path, got, wantLen)
		}
		if got, want := headRec.Header().Get("Content-Type"), getRec.Header().Get("Content-Type"); got != want {
			t.Errorf("HEAD %s 的 Content-Type = %q, 期望 %q(与 GET 一致)", path, got, want)
		}
	}
}

// TestHeadMarshalFailure 校验 HEAD 下编码失败时返回 500 而不是静默成功。
func TestHeadMarshalFailure(t *testing.T) {
	r := touka.New()
	r.HandleFunc([]string{"GET", "HEAD"}, "/api/broken", func(c *touka.Context) {
		writeJSON(c, http.StatusOK, map[string]any{"bad": make(chan int)})
	})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/api/broken", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("状态码 = %d, 期望 500", rec.Code)
	}
}
