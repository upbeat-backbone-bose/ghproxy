package proxy

import (
	"net/http"
	"strings"
	"testing"

	"ghproxy/config"
)

func TestNormalizeNoRoutePath(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{in: "/github.com/u/r", want: "github.com/u/r"},
		{in: "//https://github.com/u/r", want: "github.com/u/r"},
		{in: "/http://github.com/u/r", want: "github.com/u/r"},
		{in: "/HTTPS://github.com/u/r", want: "github.com/u/r"},
		{in: "/", want: ""},
		{in: "", want: ""},
	}
	for _, tt := range tests {
		got := normalizeNoRoutePath(tt.in)
		if got != tt.want {
			t.Fatalf("normalizeNoRoutePath(%q) = %q, 期望 %q", tt.in, got, tt.want)
		}
	}
}

func TestNoRouteHandler_Flow(t *testing.T) {
	srv, rec := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1}}
	r := newBaseTestEngine(t, cfg, c)
	r.NoRoute(NoRouteHandler(cfg))

	t.Run("raw 路径", func(t *testing.T) {
		resp := doRequest(r, http.MethodGet, "/github.com/u/r/raw/main/x", nil, nil)
		if resp.Code != http.StatusOK {
			t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
		}
		if got := resp.Body.String(); got != "ok" {
			t.Fatalf("响应体 = %q, 期望 %q", got, "ok")
		}
	})

	t.Run("带 scheme 的 blob 路径", func(t *testing.T) {
		resp := doRequest(r, http.MethodGet, "/https://github.com/u/r/blob/main/README.md", nil, nil)
		if resp.Code != http.StatusOK {
			t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
		}
		records := rec.all()
		if len(records) == 0 {
			t.Fatal("上游未收到请求")
		}
		last := records[len(records)-1]
		if last.Host != "raw.githubusercontent.com" {
			t.Fatalf("上游 Host = %q, 期望 %q", last.Host, "raw.githubusercontent.com")
		}
		if last.Path != "/u/r/main/README.md" {
			t.Fatalf("上游路径 = %q, 期望 %q", last.Path, "/u/r/main/README.md")
		}
	})

	t.Run("空路径", func(t *testing.T) {
		resp := doRequest(r, http.MethodGet, "/", nil, nil)
		if resp.Code != http.StatusBadRequest {
			t.Fatalf("状态码 = %d, 期望 400 (body=%s)", resp.Code, resp.Body.String())
		}
		if !strings.Contains(resp.Body.String(), "Invalid URL Format") {
			t.Fatalf("响应体缺少 Invalid URL Format: %s", resp.Body.String())
		}
	})

	t.Run("无法匹配的上游域名", func(t *testing.T) {
		resp := doRequest(r, http.MethodGet, "/evil.com/u/r/raw/main/x", nil, nil)
		if resp.Code != http.StatusNotFound {
			t.Fatalf("状态码 = %d, 期望 404 (body=%s)", resp.Code, resp.Body.String())
		}
		if !strings.Contains(resp.Body.String(), "no matcher found for the given path") {
			t.Fatalf("响应体缺少匹配失败提示: %s", resp.Body.String())
		}
	})
}
