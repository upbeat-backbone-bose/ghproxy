package proxy

import (
	"net/http"
	"strings"
	"testing"

	"ghproxy/config"
)

func TestGitReq_BypassMode(t *testing.T) {
	srv, rec := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "x")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("gitok"))
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1}}
	engine := newProxyTestEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodPost, "/github.com/u/r/git-upload-pack", strings.NewReader("payload"), nil)

	if resp.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
	}
	if got := resp.Body.String(); got != "gitok" {
		t.Fatalf("响应体 = %q, 期望 %q", got, "gitok")
	}
	if got := resp.Header().Get("Content-Security-Policy"); got != "" {
		t.Fatalf("Content-Security-Policy 应被移除, 实际 = %q", got)
	}
	records := rec.all()
	if len(records) != 1 {
		t.Fatalf("上游被请求 %d 次, 期望 1 次", len(records))
	}
	if records[0].Method != http.MethodPost {
		t.Fatalf("上游收到的方法 = %q, 期望 POST", records[0].Method)
	}
	if records[0].Body != "payload" {
		t.Fatalf("上游收到的请求体 = %q, 期望 %q", records[0].Body, "payload")
	}
}

func TestGitReq_CORSVariants(t *testing.T) {
	cases := []struct {
		name string
		cors string
		want string
	}{
		{name: "nil 表示不返回该头", cors: "nil", want: ""},
		{name: "自定义来源", cors: "https://example.com", want: "https://example.com"},
		{name: "空串等同通配", cors: "", want: "*"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("gitok"))
			})
			c := newTestProxyClient(t, srv)
			useProxyClients(t, c)

			cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1, Cors: tc.cors}}
			engine := newProxyTestEngine(t, cfg, c)

			resp := doRequest(engine, http.MethodPost, "/github.com/u/r/git-upload-pack", strings.NewReader("payload"), nil)
			if resp.Code != http.StatusOK {
				t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
			}
			if got := resp.Result().Header.Get("Access-Control-Allow-Origin"); got != tc.want {
				t.Fatalf("Access-Control-Allow-Origin = %q, 期望 %q", got, tc.want)
			}
		})
	}
}

func TestGitReq_BodyTooLarge(t *testing.T) {
	srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("gitok"))
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1}}
	engine := newProxyTestEngine(t, cfg, c)
	engine.SetGlobalMaxRequestBodySize(4)

	resp := doRequest(engine, http.MethodPost, "/github.com/u/r/git-upload-pack", strings.NewReader("12345678"), nil)

	if resp.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("状态码 = %d, 期望 413 (body=%s)", resp.Code, resp.Body.String())
	}
	if !strings.Contains(resp.Body.String(), "Request body too large") {
		t.Fatalf("响应体缺少请求体过大提示: %s", resp.Body.String())
	}
}

func TestGitReq_SizeLimitRedirect(t *testing.T) {
	srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("1234"))
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 0}}
	engine := newProxyTestEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodPost, "/github.com/u/r/git-upload-pack", strings.NewReader("payload"), nil)

	if resp.Code != http.StatusMovedPermanently {
		t.Fatalf("状态码 = %d, 期望 301 (body=%s)", resp.Code, resp.Body.String())
	}
	if got := resp.Header().Get("Location"); got != "https://github.com/u/r/git-upload-pack" {
		t.Fatalf("Location = %q, 期望 %q", got, "https://github.com/u/r/git-upload-pack")
	}
}

func TestGitReq_CacheModeRewritesToSmartGit(t *testing.T) {
	srv, rec := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("gitok"))
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{
		Server:   config.ServerConfig{SizeLimit: 1},
		GitClone: config.GitCloneConfig{Mode: "cache", SmartGitAddr: "https://smartgit.test"},
	}
	engine := newProxyTestEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/github.com/u/r/info/refs?service=git-upload-pack", nil, nil)

	if resp.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
	}
	records := rec.all()
	if len(records) != 1 {
		t.Fatalf("上游被请求 %d 次, 期望 1 次", len(records))
	}
	if records[0].Host != "smartgit.test" {
		t.Fatalf("上游 Host = %q, 期望 %q", records[0].Host, "smartgit.test")
	}
	if records[0].Path != "/u/r/info/refs" {
		t.Fatalf("上游路径 = %q, 期望 %q", records[0].Path, "/u/r/info/refs")
	}
	if records[0].Query != "service=git-upload-pack" {
		t.Fatalf("上游 query = %q, 期望 %q", records[0].Query, "service=git-upload-pack")
	}
	// 断言客户端实际收到的响应头快照：smart git 响应必须带禁缓存头。
	if got := resp.Result().Header.Get("Cache-Control"); got != "no-store, no-cache, must-revalidate" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := resp.Result().Header.Get("Pragma"); got != "no-cache" {
		t.Fatalf("Pragma = %q", got)
	}
	if got := resp.Result().Header.Get("Expires"); got != "0" {
		t.Fatalf("Expires = %q", got)
	}
}
