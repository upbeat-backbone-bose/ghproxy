package proxy

import (
	"net/http"
	"strings"
	"testing"

	"ghproxy/config"

	"github.com/WJQSERVER-STUDIO/httpc"
	"github.com/infinite-iroha/touka"
)

// countPath 统计假上游收到的指定路径请求次数。
func countPath(rec *upstreamRecorder, path string) int {
	n := 0
	for _, r := range rec.all() {
		if r.Path == path {
			n++
		}
	}
	return n
}

// newDockerEngine 创建只挂载 OCI 路由的测试引擎。
func newDockerEngine(t *testing.T, cfg *config.Config, c *httpc.Client) *touka.Engine {
	t.Helper()
	r := newBaseTestEngine(t, cfg, c)
	r.ANY("/v2/*path", OciWithImageRouting(cfg))
	return r
}

func TestValidRegistryHost(t *testing.T) {
	tests := []struct {
		host string
		want bool
	}{
		{host: "example.com:5000", want: true},
		{host: "127.0.0.1", want: true},
		{host: ":5000", want: false},
		{host: "example.com:70000", want: false},
		{host: "example.com:", want: false},
		{host: "a..b", want: false},
		{host: "a@b", want: false},
		{host: " host", want: false},
		{host: "", want: false},
	}
	for _, tt := range tests {
		if got := validRegistryHost(tt.host); got != tt.want {
			t.Fatalf("validRegistryHost(%q) = %v, 期望 %v", tt.host, got, tt.want)
		}
	}
}

func TestConfiguredRegistryTargetHost(t *testing.T) {
	tests := []struct {
		target string
		want   string
	}{
		{target: "ghcr", want: "ghcr.io"},
		{target: "dockerhub", want: "registry-1.docker.io"},
		{target: "", want: ""},
		{target: "Example.COM", want: "example.com"},
		{target: "foo", want: ""},
		{target: "registry.local:5000", want: "registry.local:5000"},
	}
	for _, tt := range tests {
		cfg := &config.Config{Docker: config.DockerConfig{Target: tt.target}}
		if got := configuredRegistryTargetHost(cfg); got != tt.want {
			t.Fatalf("configuredRegistryTargetHost(%q) = %q, 期望 %q", tt.target, got, tt.want)
		}
	}
}

func TestInitWeakCache(t *testing.T) {
	old := cache
	t.Cleanup(func() { cache = old })

	c := InitWeakCache()
	if c == nil {
		t.Fatal("InitWeakCache 返回 nil")
	}
	c.StopCleanup()
}

func TestOciWithImageRouting_Disabled(t *testing.T) {
	srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {})
	c := newTestProxyClient(t, srv)

	cfg := &config.Config{Docker: config.DockerConfig{Enabled: false}}
	engine := newDockerEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/v2/", nil, nil)

	if resp.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d, 期望 403 (body=%s)", resp.Code, resp.Body.String())
	}
	if !strings.Contains(resp.Body.String(), "Docker proxy is not enabled") {
		t.Fatalf("响应体缺少未启用提示: %s", resp.Body.String())
	}
}

func TestOciWithImageRouting_Discovery(t *testing.T) {
	srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {})
	c := newTestProxyClient(t, srv)

	cfg := &config.Config{Docker: config.DockerConfig{Enabled: true, Target: "dockerhub"},
		Server: config.ServerConfig{SizeLimit: 125}}
	engine := newDockerEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/v2/", nil, nil)

	if resp.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
	}
	if got := resp.Body.String(); got != "{}" {
		t.Fatalf("响应体 = %q, 期望 %q", got, "{}")
	}
	if got := resp.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, 期望 %q", got, "application/json")
	}
	if got := resp.Header().Get("Docker-Distribution-API-Version"); got != "registry/2.0" {
		t.Fatalf("Docker-Distribution-API-Version = %q, 期望 %q", got, "registry/2.0")
	}
}

func TestOciWithImageRouting_Errors(t *testing.T) {
	t.Run("未配置默认 target", func(t *testing.T) {
		srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {})
		c := newTestProxyClient(t, srv)

		cfg := &config.Config{Docker: config.DockerConfig{Enabled: true, Target: ""}}
		engine := newDockerEngine(t, cfg, c)

		resp := doRequest(engine, http.MethodGet, "/v2/library/alpine/manifests/latest", nil, nil)
		if resp.Code != http.StatusInternalServerError {
			t.Fatalf("状态码 = %d, 期望 500 (body=%s)", resp.Code, resp.Body.String())
		}
		if !strings.Contains(resp.Body.String(), "Default Docker Target is not configured") {
			t.Fatalf("响应体缺少 target 未配置提示: %s", resp.Body.String())
		}
	})

	t.Run("registry 不在白名单", func(t *testing.T) {
		srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {})
		c := newTestProxyClient(t, srv)

		cfg := &config.Config{Docker: config.DockerConfig{Enabled: true, Target: "dockerhub"},
			Server: config.ServerConfig{SizeLimit: 125}}
		engine := newDockerEngine(t, cfg, c)

		resp := doRequest(engine, http.MethodGet, "/v2/evil.com/library/alpine/manifests/latest", nil, nil)
		if resp.Code != http.StatusForbidden {
			t.Fatalf("状态码 = %d, 期望 403 (body=%s)", resp.Code, resp.Body.String())
		}
		if !strings.Contains(resp.Body.String(), "Docker registry target not allowed") {
			t.Fatalf("响应体缺少 registry 白名单提示: %s", resp.Body.String())
		}
	})

	t.Run("路径不完整", func(t *testing.T) {
		srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {})
		c := newTestProxyClient(t, srv)

		cfg := &config.Config{Docker: config.DockerConfig{Enabled: true, Target: "dockerhub"},
			Server: config.ServerConfig{SizeLimit: 125}}
		engine := newDockerEngine(t, cfg, c)

		resp := doRequest(engine, http.MethodGet, "/v2/library", nil, nil)
		if resp.Code != http.StatusNotFound {
			t.Fatalf("状态码 = %d, 期望 404 (body=%s)", resp.Code, resp.Body.String())
		}
		if !strings.Contains(resp.Body.String(), "Not Found") {
			t.Fatalf("响应体缺少 Not Found: %s", resp.Body.String())
		}
	})
}

func TestOciWithImageRouting_ProxyAndAuthChallenge(t *testing.T) {
	srv, rec := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"token":"tok123"}`))
		case r.URL.Path == "/v2/":
			w.Header().Set("Www-Authenticate", `Bearer realm="https://auth.docker.io/token",service="registry.docker.io"`)
			w.WriteHeader(http.StatusUnauthorized)
		default:
			if r.Header.Get("Authorization") == "Bearer tok123" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("manifest-ok"))
				return
			}
			w.Header().Set("Www-Authenticate", `Bearer realm="https://auth.docker.io/token",service="registry.docker.io"`)
			w.WriteHeader(http.StatusUnauthorized)
		}
	})
	c := newTestProxyClient(t, srv)

	oldCache := cache
	t.Cleanup(func() { cache = oldCache })
	cache := InitWeakCache()
	defer cache.StopCleanup()

	cfg := &config.Config{Docker: config.DockerConfig{Enabled: true, Target: "dockerhub"},
		Server: config.ServerConfig{SizeLimit: 125}}
	engine := newDockerEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/v2/library/alpine/manifests/latest", nil, nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
	}
	if got := resp.Body.String(); got != "manifest-ok" {
		t.Fatalf("响应体 = %q, 期望 %q", got, "manifest-ok")
	}
	if countPath(rec, "/token") != 1 {
		t.Fatalf("/token 被请求 %d 次, 期望 1 次", countPath(rec, "/token"))
	}

	// 第二次请求应命中 token 缓存，不再请求 /token。
	resp2 := doRequest(engine, http.MethodGet, "/v2/library/alpine/manifests/latest", nil, nil)
	if resp2.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp2.Code, resp2.Body.String())
	}
	if countPath(rec, "/token") != 1 {
		t.Fatalf("token 缓存未生效, /token 被请求 %d 次", countPath(rec, "/token"))
	}
}

func TestOciWithImageRouting_RedirectAnd404(t *testing.T) {
	t.Run("允许的重定向", func(t *testing.T) {
		srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/blob" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("blobdata"))
				return
			}
			w.Header().Set("Location", "https://production.cloudfront.docker.com/blob")
			w.WriteHeader(http.StatusTemporaryRedirect)
		})
		c := newTestProxyClient(t, srv)

		oldCache := cache
		t.Cleanup(func() { cache = oldCache })
		cache := InitWeakCache()
		defer cache.StopCleanup()

		cfg := &config.Config{Docker: config.DockerConfig{Enabled: true, Target: "dockerhub"},
			Server: config.ServerConfig{SizeLimit: 125}}
		engine := newDockerEngine(t, cfg, c)

		resp := doRequest(engine, http.MethodGet, "/v2/library/alpine/manifests/latest", nil, nil)
		if resp.Code != http.StatusOK {
			t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
		}
		if got := resp.Body.String(); got != "blobdata" {
			t.Fatalf("响应体 = %q, 期望 %q", got, "blobdata")
		}
	})

	t.Run("不允许的重定向", func(t *testing.T) {
		srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "https://evil.example/x")
			w.WriteHeader(http.StatusTemporaryRedirect)
		})
		c := newTestProxyClient(t, srv)

		oldCache := cache
		t.Cleanup(func() { cache = oldCache })
		cache := InitWeakCache()
		defer cache.StopCleanup()

		cfg := &config.Config{Docker: config.DockerConfig{Enabled: true, Target: "dockerhub"},
			Server: config.ServerConfig{SizeLimit: 125}}
		engine := newDockerEngine(t, cfg, c)

		resp := doRequest(engine, http.MethodGet, "/v2/library/alpine/manifests/latest", nil, nil)
		if resp.Code != http.StatusForbidden {
			t.Fatalf("状态码 = %d, 期望 403 (body=%s)", resp.Code, resp.Body.String())
		}
		if !strings.Contains(resp.Body.String(), "Registry redirect not allowed") {
			t.Fatalf("响应体缺少重定向拒绝提示: %s", resp.Body.String())
		}
	})

	t.Run("上游 404", func(t *testing.T) {
		srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/token" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"token":"tok123"}`))
				return
			}
			if r.URL.Path == "/v2/" {
				w.Header().Set("Www-Authenticate", `Bearer realm="https://auth.docker.io/token",service="registry.docker.io"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		})
		c := newTestProxyClient(t, srv)

		oldCache := cache
		t.Cleanup(func() { cache = oldCache })
		cache := InitWeakCache()
		defer cache.StopCleanup()

		cfg := &config.Config{Docker: config.DockerConfig{Enabled: true, Target: "dockerhub"},
			Server: config.ServerConfig{SizeLimit: 125}}
		engine := newDockerEngine(t, cfg, c)

		resp := doRequest(engine, http.MethodGet, "/v2/library/alpine/manifests/latest", nil, nil)
		if resp.Code != http.StatusNotFound {
			t.Fatalf("状态码 = %d, 期望 404 (body=%s)", resp.Code, resp.Body.String())
		}
		if !strings.Contains(resp.Body.String(), "Page Not Found (From Upstream)") {
			t.Fatalf("响应体缺少上游 404 提示: %s", resp.Body.String())
		}
	})
}
