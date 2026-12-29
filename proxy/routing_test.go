package proxy

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"ghproxy/auth"
	"ghproxy/config"

	"github.com/infinite-iroha/touka"
)

func TestRoutingHandler_MatcherMissing(t *testing.T) {
	srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1}}
	r := newBaseTestEngine(t, cfg, c)
	r.GET("/github.com/:user/:repo/raw/*filepath", func(c *touka.Context) {
		RoutingHandler(cfg)(c)
	})

	resp := doRequest(r, http.MethodGet, "/github.com/u/r/raw/main/x", nil, nil)

	if resp.Code != http.StatusInternalServerError {
		t.Fatalf("状态码 = %d, 期望 500 (body=%s)", resp.Code, resp.Body.String())
	}
	if !strings.Contains(resp.Body.String(), "Matcher Not Found in Context") {
		t.Fatalf("响应体缺少 matcher 缺失提示: %s", resp.Body.String())
	}
}

func TestRoutingHandler_WhitelistBlocked(t *testing.T) {
	resetLists(t)
	srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	dir := t.TempDir()
	cfg := &config.Config{
		Server:    config.ServerConfig{SizeLimit: 1},
		Whitelist: config.WhitelistConfig{Enabled: true, WhitelistFile: filepath.Join(dir, "whitelist.json")},
	}
	writeListFile(t, cfg.Whitelist.WhitelistFile, "whitelist", []string{"alice/repo"})
	if err := auth.InitWhitelist(cfg); err != nil {
		t.Fatalf("InitWhitelist: %v", err)
	}

	engine := newProxyTestEngine(t, cfg, c)
	resp := doRequest(engine, http.MethodGet, "/github.com/bob/repo/raw/main/x", nil, nil)

	if resp.Code != http.StatusForbidden {
		t.Fatalf("状态码 = %d, 期望 403 (body=%s)", resp.Code, resp.Body.String())
	}
	if !strings.Contains(resp.Body.String(), "Whitelist Blocked repo: bob/repo") {
		t.Fatalf("响应体缺少白名单提示: %s", resp.Body.String())
	}
}

func TestRoutingHandler_AuthParametersStripsQuery(t *testing.T) {
	srv, rec := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{
		Server: config.ServerConfig{SizeLimit: 1},
		Auth:   config.AuthConfig{Enabled: true, Method: "parameters", Token: "tok"},
	}
	engine := newProxyTestEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/github.com/u/r/raw/main/x", nil, nil)
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("缺少 token 时状态码 = %d, 期望 401 (body=%s)", resp.Code, resp.Body.String())
	}
	if !strings.Contains(resp.Body.String(), "Unauthorized") {
		t.Fatalf("响应体缺少 Unauthorized: %s", resp.Body.String())
	}

	resp2 := doRequest(engine, http.MethodGet, "/github.com/u/r/raw/main/x?auth_token=tok", nil, nil)
	if resp2.Code != http.StatusOK {
		t.Fatalf("带 token 时状态码 = %d, 期望 200 (body=%s)", resp2.Code, resp2.Body.String())
	}
	records := rec.all()
	if len(records) != 1 {
		t.Fatalf("上游被请求 %d 次, 期望 1 次", len(records))
	}
	if strings.Contains(records[0].Query, "auth_token") {
		t.Fatalf("代理鉴权参数不应转发给上游, 上游 query = %q", records[0].Query)
	}
}

func TestRoutingHandler_AuthHeaderStripped(t *testing.T) {
	srv, rec := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{
		Server: config.ServerConfig{SizeLimit: 1},
		Auth:   config.AuthConfig{Enabled: true, Method: "header", Token: "tok"},
	}
	engine := newProxyTestEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/github.com/u/r/raw/main/x", nil, map[string]string{"GH-Auth": "tok"})
	if resp.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
	}
	records := rec.all()
	if len(records) != 1 {
		t.Fatalf("上游被请求 %d 次, 期望 1 次", len(records))
	}
	if got := records[0].Header.Get("GH-Auth"); got != "" {
		t.Fatalf("代理鉴权头不应转发给上游, 实际 = %q", got)
	}
}

func TestRoutingHandler_BlobRewritesAndBlobUser(t *testing.T) {
	srv, rec := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1}}
	engine := newProxyTestEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/github.com/u/r/blob/main/README.md", nil, nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
	}
	records := rec.all()
	if len(records) != 1 {
		t.Fatalf("上游被请求 %d 次, 期望 1 次", len(records))
	}
	if records[0].Host != "raw.githubusercontent.com" {
		t.Fatalf("上游 Host = %q, 期望 %q", records[0].Host, "raw.githubusercontent.com")
	}
	if records[0].Path != "/u/r/main/README.md" {
		t.Fatalf("上游路径 = %q, 期望 %q", records[0].Path, "/u/r/main/README.md")
	}

	// user 段本身就是 "blob" 时不能被整串替换掉。
	resp2 := doRequest(engine, http.MethodGet, "/github.com/blob/r/blob/main/x", nil, nil)
	if resp2.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp2.Code, resp2.Body.String())
	}
	records2 := rec.all()
	if len(records2) != 2 {
		t.Fatalf("上游被请求 %d 次, 期望 2 次", len(records2))
	}
	if records2[1].Path != "/blob/r/main/x" {
		t.Fatalf("上游路径 = %q, 期望 %q", records2[1].Path, "/blob/r/main/x")
	}
}

func TestRoutingHandler_UpstreamHostNotAllowed(t *testing.T) {
	srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1}}
	r := newBaseTestEngine(t, cfg, c)
	r.GET("/evil.com/:user/:repo/raw/*filepath", func(c *touka.Context) {
		c.Set("matcher", "raw")
		RoutingHandler(cfg)(c)
	})

	resp := doRequest(r, http.MethodGet, "/evil.com/u/r/raw/main/x", nil, nil)

	if resp.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 400 (body=%s)", resp.Code, resp.Body.String())
	}
	body := resp.Body.String()
	if !strings.Contains(body, "Invalid upstream URL") {
		t.Fatalf("响应体缺少 Invalid upstream URL: %s", body)
	}
	if !strings.Contains(body, "upstream host not allowed") {
		t.Fatalf("响应体缺少 upstream host not allowed: %s", body)
	}
}

func TestRoutingHandler_MatchedButNotMatched(t *testing.T) {
	srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1}}
	r := newBaseTestEngine(t, cfg, c)
	r.GET("/github.com/:user/:repo/raw/*filepath", func(c *touka.Context) {
		c.Set("matcher", "weird")
		RoutingHandler(cfg)(c)
	})

	resp := doRequest(r, http.MethodGet, "/github.com/u/r/raw/main/x", nil, nil)

	if resp.Code != http.StatusInternalServerError {
		t.Fatalf("状态码 = %d, 期望 500 (body=%s)", resp.Code, resp.Body.String())
	}
	if !strings.Contains(resp.Body.String(), "Matched But Not Matched") {
		t.Fatalf("响应体缺少 Matched But Not Matched: %s", resp.Body.String())
	}
}

func TestRoutingHandler_AuthHeaderMissing(t *testing.T) {
	srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{
		Server: config.ServerConfig{SizeLimit: 1},
		Auth:   config.AuthConfig{Enabled: true, Method: "header", Token: "tok"},
	}
	engine := newProxyTestEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/github.com/u/r/raw/main/x", nil, nil)
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d, 期望 401 (body=%s)", resp.Code, resp.Body.String())
	}
}
