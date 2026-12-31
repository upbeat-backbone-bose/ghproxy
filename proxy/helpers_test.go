package proxy

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"ghproxy/config"

	"github.com/WJQSERVER-STUDIO/httpc"
	"github.com/fenthope/reco"
	"github.com/infinite-iroha/touka"
)

// upstreamRecord 记录假上游收到的一次请求。
type upstreamRecord struct {
	Method string
	Host   string
	Path   string
	Query  string
	Header http.Header
	Body   string
}

// upstreamRecorder 记录假上游收到的所有请求，供断言使用。
type upstreamRecorder struct {
	mu      sync.Mutex
	records []upstreamRecord
}

func (u *upstreamRecorder) add(r upstreamRecord) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.records = append(u.records, r)
}

func (u *upstreamRecorder) all() []upstreamRecord {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := make([]upstreamRecord, len(u.records))
	copy(out, u.records)
	return out
}

func (u *upstreamRecorder) count() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.records)
}

// newFakeUpstream 启动一个本地 TLS 假上游，并记录它收到的请求。
// 假上游只监听回环地址，测试中所有出站请求都被客户端重定向到这里，不会访问真实外网。
func newFakeUpstream(t *testing.T, h http.HandlerFunc) (*httptest.Server, *upstreamRecorder) {
	t.Helper()
	rec := &upstreamRecorder{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rec.add(upstreamRecord{
			Method: r.Method,
			Host:   r.Host,
			Path:   r.URL.Path,
			Query:  r.URL.RawQuery,
			Header: r.Header.Clone(),
			Body:   string(body),
		})
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, rec
}

// newTestProxyClient 构造只连接指定测试服务器的 httpc 客户端。
// DialContext 忽略请求中的目标地址，一律连到 srv，因此测试不会访问真实外网。
func newTestProxyClient(t *testing.T, srv *httptest.Server) *httpc.Client {
	t.Helper()
	addr := srv.Listener.Addr().String()
	tr := &http.Transport{
		// 明确禁用环境代理，避免宿主环境的 HTTP_PROXY 影响出站请求。
		Proxy: func(*http.Request) (*url.URL, error) { return nil, nil },
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	tr.Protocols = protocols
	return httpc.New(httpc.WithTransport(tr), httpc.WithFollowRedirects(false))
}

// useProxyClients 把包级 client / gitclient 换成测试客户端，测试结束后恢复。
// 依赖包级单例的测试不能并行执行。
func useProxyClients(t *testing.T, c *httpc.Client) {
	t.Helper()
	oldClient, oldGitClient := client, gitclient
	client = c
	gitclient = c
	t.Cleanup(func() {
		client = oldClient
		gitclient = oldGitClient
	})
}

// newBaseTestEngine 创建一个不含路由的测试引擎。
func newBaseTestEngine(t *testing.T, cfg *config.Config, c *httpc.Client) *touka.Engine {
	t.Helper()
	r := touka.New()
	r.SetHTTPClient(c)
	r.SetForwardByClientIP(cfg.Server.TrustProxyHeaders)
	// 测试期间压制 info/warn 日志，避免污染测试输出。
	r.SetLoggerCfg(reco.Config{
		Level:  reco.LevelError,
		Mode:   reco.ModeText,
		Output: io.Discard,
		Async:  false,
	})
	limitMB := cfg.Server.MaxRequestBodySize
	if limitMB <= 0 {
		limitMB = 32
	}
	r.SetGlobalMaxRequestBodySize(limitMB * 1024 * 1024)
	return r
}

// newProxyTestEngine 创建与 main.go 路由一致的测试引擎。
func newProxyTestEngine(t *testing.T, cfg *config.Config, c *httpc.Client) *touka.Engine {
	t.Helper()
	r := newBaseTestEngine(t, cfg, c)

	r.GET("/github.com/:user/:repo/releases/*filepath", func(c *touka.Context) {
		c.Set("matcher", "releases")
		RoutingHandler(cfg)(c)
	})
	r.GET("/github.com/:user/:repo/archive/*filepath", func(c *touka.Context) {
		c.Set("matcher", "releases")
		RoutingHandler(cfg)(c)
	})
	r.HandleFunc([]string{"GET", "HEAD"}, "/github.com/:user/:repo/blob/*filepath", func(c *touka.Context) {
		c.Set("matcher", "blob")
		RoutingHandler(cfg)(c)
	})
	r.HandleFunc([]string{"GET", "HEAD"}, "/github.com/:user/:repo/raw/*filepath", func(c *touka.Context) {
		c.Set("matcher", "raw")
		RoutingHandler(cfg)(c)
	})
	r.GET("/github.com/:user/:repo/info/*filepath", func(c *touka.Context) {
		c.Set("matcher", "clone")
		RoutingHandler(cfg)(c)
	})
	r.GET("/github.com/:user/:repo/git-upload-pack", func(c *touka.Context) {
		c.Set("matcher", "clone")
		RoutingHandler(cfg)(c)
	})
	r.POST("/github.com/:user/:repo/git-upload-pack", func(c *touka.Context) {
		c.Set("matcher", "clone")
		RoutingHandler(cfg)(c)
	})
	r.HandleFunc([]string{"GET", "HEAD"}, "/raw.githubusercontent.com/:user/:repo/*filepath", func(c *touka.Context) {
		c.Set("matcher", "raw")
		RoutingHandler(cfg)(c)
	})
	r.ANY("/v2/*path", OciWithImageRouting(cfg))
	r.NoRoute(NoRouteHandler(cfg))

	return r
}

// doRequest 用给定引擎执行一次请求并返回记录器。
func doRequest(engine *touka.Engine, method, target string, body io.Reader, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, body)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	return rec
}
