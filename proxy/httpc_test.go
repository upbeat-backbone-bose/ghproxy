package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"ghproxy/config"
)

// 上游返回 3xx 时，代理必须拿到 3xx 自己处理，不能让 httpc 自动跟随。
//
// 背景：httpc v0.10.1 起 Do() 默认 followRedirect=true，会在内部把 301/302/307
// 跟完再返回结果。这样一来：
//   - chunkreq.go 的 301/302 分支拿不到 Location（ghproxy 的核心加速逻辑失效）；
//   - docker.go 的 302/307 分支不再触发；
//   - gitreq.go 透传给 git 客户端的状态码变成 200/404，git 握手路径被改写。
//
// httpc v0.9.x 没有跟随逻辑（直接 RoundTrip），所以升级时必须用
// WithFollowRedirects(false) 显式保持旧语义。这个测试就是防止它被再次改掉的护栏。
func TestHTTPClient_DoesNotFollowRedirect(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path == "/redirect" {
			w.Header().Set("Location", "/final")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("final"))
	}))
	defer srv.Close()

	c := initHTTPClient(&config.Config{Server: config.ServerConfig{Debug: false}})

	resp, err := c.NewRequestBuilder(http.MethodGet, srv.URL+"/redirect").Execute()
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusFound {
		t.Fatalf("状态码 = %d, 期望 %d（上游 302 必须原样返回，不能被 httpc 跟随）",
			resp.StatusCode, http.StatusFound)
	}
	if got := resp.Header.Get("Location"); got != "/final" {
		t.Fatalf("Location = %q, 期望 %q", got, "/final")
	}
	if hits != 1 {
		t.Fatalf("上游被请求 %d 次, 期望 1 次（跟随了重定向就会是 2 次）", hits)
	}
}
