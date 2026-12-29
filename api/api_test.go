package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ghproxy/config"

	"github.com/infinite-iroha/touka"
)

func testConfig() *config.Config {
	return &config.Config{
		Server:    config.ServerConfig{SizeLimit: 125, Cors: "nil"},
		Whitelist: config.WhitelistConfig{Enabled: true},
		Blacklist: config.BlacklistConfig{Enabled: true},
		RateLimit: config.RateLimitConfig{Enabled: true, RatePerMinute: 60},
		GitClone:  config.GitCloneConfig{Mode: "cache"},
		Shell:     config.ShellConfig{Editor: true},
		Docker:    config.DockerConfig{Enabled: true, Target: "ghcr"},
	}
}

// doAPIRequest 执行一次 /api 请求并返回记录器。
func doAPIRequest(engine *touka.Engine, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	return rec
}

// decodeJSON 解析响应体为 map。
func decodeJSON(t *testing.T, body string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("解析 JSON 失败: %v (body=%s)", err, body)
	}
	return out
}

// assertNoCacheHeaders 断言 nocache 中间件生效。
func assertNoCacheHeaders(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "no-store") {
		t.Fatalf("Cache-Control = %q, 期望包含 no-store", got)
	}
	if got := rec.Header().Get("Pragma"); got != "no-cache" {
		t.Fatalf("Pragma = %q, 期望 %q", got, "no-cache")
	}
	if got := rec.Header().Get("Expires"); got != "0" {
		t.Fatalf("Expires = %q, 期望 %q", got, "0")
	}
}

func TestInitHandleRouter_AllEndpoints(t *testing.T) {
	cfg := testConfig()
	r := touka.New()
	InitHandleRouter(cfg, r, "9.9.9")

	tests := []struct {
		path   string
		fields map[string]any
	}{
		{path: "/api/size_limit", fields: map[string]any{"MaxResponseBodySize": float64(125)}},
		{path: "/api/whitelist/status", fields: map[string]any{"Whitelist": true}},
		{path: "/api/blacklist/status", fields: map[string]any{"Blacklist": true}},
		{path: "/api/cors/status", fields: map[string]any{"Cors": "nil"}},
		{path: "/api/healthcheck", fields: map[string]any{"Status": "OK", "Author": "WJQSERVER-STUDIO"}},
		{path: "/api/ok", fields: map[string]any{"Status": "OK", "Author": "WJQSERVER-STUDIO"}},
		{path: "/api/version", fields: map[string]any{"Version": "9.9.9", "Author": "WJQSERVER-STUDIO"}},
		{path: "/api/rate_limit/status", fields: map[string]any{"RateLimit": true}},
		{path: "/api/rate_limit/limit", fields: map[string]any{"RatePerMinute": float64(60)}},
		{path: "/api/smartgit/status", fields: map[string]any{"enabled": true}},
		{path: "/api/shell_nest/status", fields: map[string]any{"enabled": true}},
		{path: "/api/oci_proxy/status", fields: map[string]any{"enabled": true, "target": "ghcr"}},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			rec := doAPIRequest(r, tt.path)
			if rec.Code != http.StatusOK {
				t.Fatalf("状态码 = %d, 期望 200 (body=%s)", rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("Content-Type"); !strings.Contains(got, "application/json") {
				t.Fatalf("Content-Type = %q, 期望包含 application/json", got)
			}
			assertNoCacheHeaders(t, rec)

			got := decodeJSON(t, rec.Body.String())
			for k, want := range tt.fields {
				if got[k] != want {
					t.Fatalf("字段 %q = %#v, 期望 %#v (body=%s)", k, got[k], want, rec.Body.String())
				}
			}
		})
	}
}

func TestInitHandleRouter_UnknownPath(t *testing.T) {
	cfg := testConfig()
	r := touka.New()
	InitHandleRouter(cfg, r, "9.9.9")

	rec := doAPIRequest(r, "/api/not-exist")
	if rec.Code == http.StatusOK {
		t.Fatalf("未知接口不应返回 200, 实际 = %d", rec.Code)
	}
}
