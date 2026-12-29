package proxy

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"ghproxy/config"

	"github.com/WJQSERVER-STUDIO/httpc"
)

func TestChunkedProxyRequest_Success_StripsHeadersAndCORS(t *testing.T) {
	srv, rec := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Security-Policy", "x")
		w.Header().Set("X-GitHub-Request-Id", "id")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hello"))
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1, Cors: "*"}}
	engine := newProxyTestEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/github.com/u/r/raw/main/x", nil, nil)

	if resp.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
	}
	if got := resp.Body.String(); got != "hello" {
		t.Fatalf("响应体 = %q, 期望 %q", got, "hello")
	}
	if got := resp.Header().Get("Content-Security-Policy"); got != "" {
		t.Fatalf("Content-Security-Policy 应被移除, 实际 = %q", got)
	}
	if got := resp.Header().Get("X-Github-Request-Id"); got != "" {
		t.Fatalf("X-Github-Request-Id 应被移除, 实际 = %q", got)
	}
	if got := resp.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Fatalf("Access-Control-Allow-Origin = %q, 期望 %q", got, "*")
	}
	if got := resp.Header().Get("Content-Length"); got != "5" {
		t.Fatalf("Content-Length = %q, 期望 %q", got, "5")
	}
	if rec.count() != 1 {
		t.Fatalf("上游被请求 %d 次, 期望 1 次", rec.count())
	}
}

func TestChunkedProxyRequest_CORSVariants(t *testing.T) {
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
				_, _ = w.Write([]byte("ok"))
			})
			c := newTestProxyClient(t, srv)
			useProxyClients(t, c)

			cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1, Cors: tc.cors}}
			engine := newProxyTestEngine(t, cfg, c)

			resp := doRequest(engine, http.MethodGet, "/github.com/u/r/raw/main/x", nil, nil)
			if resp.Code != http.StatusOK {
				t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
			}
			if got := resp.Result().Header.Get("Access-Control-Allow-Origin"); got != tc.want {
				t.Fatalf("Access-Control-Allow-Origin = %q, 期望 %q", got, tc.want)
			}
		})
	}
}

func TestChunkedProxyRequest_Upstream404(t *testing.T) {
	srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1}}
	engine := newProxyTestEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/github.com/u/r/raw/main/x", nil, nil)

	if resp.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 404", resp.Code)
	}
	if !strings.Contains(resp.Body.String(), "Page Not Found (From Github)") {
		t.Fatalf("响应体缺少上游 404 提示: %s", resp.Body.String())
	}
}

func TestChunkedProxyRequest_RedirectFollowed(t *testing.T) {
	srv, rec := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/u/r/raw/main/redirect" {
			w.Header().Set("Location", "https://codeload.github.com/u/r/tar")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("final"))
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1}}
	engine := newProxyTestEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/github.com/u/r/raw/main/redirect", nil, nil)

	if resp.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
	}
	if got := resp.Body.String(); got != "final" {
		t.Fatalf("响应体 = %q, 期望 %q", got, "final")
	}
	records := rec.all()
	if len(records) != 2 {
		t.Fatalf("上游被请求 %d 次, 期望 2 次", len(records))
	}
	if records[1].Host != "codeload.github.com" {
		t.Fatalf("第二次请求 Host = %q, 期望 %q", records[1].Host, "codeload.github.com")
	}
}

func TestChunkedProxyRequest_RedirectDisallowed(t *testing.T) {
	srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://evil.example/x")
		w.WriteHeader(http.StatusFound)
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1}}
	engine := newProxyTestEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/github.com/u/r/raw/main/x", nil, nil)

	if resp.Code != http.StatusBadGateway {
		t.Fatalf("状态码 = %d, 期望 502", resp.Code)
	}
	if !strings.Contains(resp.Body.String(), "Upstream redirect not allowed") {
		t.Fatalf("响应体缺少重定向拒绝提示: %s", resp.Body.String())
	}
}

func TestChunkedProxyRequest_TooManyRedirects(t *testing.T) {
	srv, rec := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://github.com/u/r/raw/main/loop")
		w.WriteHeader(http.StatusFound)
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1}}
	engine := newProxyTestEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/github.com/u/r/raw/main/loop", nil, nil)

	if resp.Code != http.StatusBadGateway {
		t.Fatalf("状态码 = %d, 期望 502 (body=%s)", resp.Code, resp.Body.String())
	}
	if !strings.Contains(resp.Body.String(), "Too many upstream redirects") {
		t.Fatalf("响应体缺少重定向次数超限提示: %s", resp.Body.String())
	}
	// maxUpstreamRedirects=5：depth 0..4 各发一次请求，depth 5 直接报错。
	if got := rec.count(); got != 5 {
		t.Fatalf("上游被请求 %d 次, 期望 5 次", got)
	}
}

func TestChunkedProxyRequest_SizeLimitRedirect(t *testing.T) {
	srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("1"))
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 0}}
	engine := newProxyTestEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/github.com/u/r/raw/main/x", nil, nil)

	if resp.Code != http.StatusMovedPermanently {
		t.Fatalf("状态码 = %d, 期望 301 (body=%s)", resp.Code, resp.Body.String())
	}
	if got := resp.Header().Get("Location"); got != "https://github.com/u/r/raw/main/x" {
		t.Fatalf("Location = %q, 期望 %q", got, "https://github.com/u/r/raw/main/x")
	}
}

func TestChunkedProxyRequest_ShellEditor(t *testing.T) {
	srv, _ := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("curl https://github.com/a/b\n"))
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{
		Server: config.ServerConfig{SizeLimit: 1},
		Shell:  config.ShellConfig{Editor: true},
	}
	engine := newProxyTestEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/github.com/u/r/raw/main/x.sh", nil, nil)

	if resp.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
	}
	// 入站 Host 默认为 example.com，shell 链接按该 Host 改写。
	if !strings.Contains(resp.Body.String(), "https://example.com/github.com/a/b") {
		t.Fatalf("响应体缺少改写后的链接: %q", resp.Body.String())
	}
	// 改写后的响应体长度与上游不同，客户端不能收到上游的 Content-Length，
	// 否则真实服务端会按旧长度截断响应。这里断言客户端实际收到的响应头快照。
	if got := resp.Result().Header.Get("Content-Length"); got != "" {
		t.Fatalf("Content-Length 应被删除, 实际 = %q", got)
	}
	if got := resp.Result().Header.Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding 应被删除, 实际 = %q", got)
	}
}

func TestChunkedProxyRequest_UpstreamError(t *testing.T) {
	failing := httpc.New(
		httpc.WithTransport(&http.Transport{
			Proxy: func(*http.Request) (*url.URL, error) { return nil, nil },
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				return nil, errors.New("dial fail")
			},
		}),
		httpc.WithFollowRedirects(false),
	)
	useProxyClients(t, failing)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1}}
	engine := newProxyTestEngine(t, cfg, failing)

	resp := doRequest(engine, http.MethodGet, "/github.com/u/r/raw/main/x", nil, nil)

	if resp.Code != http.StatusInternalServerError {
		t.Fatalf("状态码 = %d, 期望 500 (body=%s)", resp.Code, resp.Body.String())
	}
	if !strings.Contains(resp.Body.String(), "Failed to send request") {
		t.Fatalf("响应体缺少发送失败提示: %s", resp.Body.String())
	}
}

func TestChunkedProxyRequest_StripsAuthQuery(t *testing.T) {
	srv, rec := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{
		Server: config.ServerConfig{SizeLimit: 1},
		Auth:   config.AuthConfig{Enabled: true, Method: "parameters", Token: "secret"},
	}
	engine := newProxyTestEngine(t, cfg, c)

	resp := doRequest(engine, http.MethodGet, "/github.com/u/r/raw/main/x?auth_token=secret", nil, nil)

	if resp.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
	}
	records := rec.all()
	if len(records) != 1 {
		t.Fatalf("上游被请求 %d 次, 期望 1 次", len(records))
	}
	if strings.Contains(records[0].Query, "auth_token") {
		t.Fatalf("代理鉴权参数不应转发给上游, 上游 query = %q", records[0].Query)
	}
}
