package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"ghproxy/config"

	"github.com/infinite-iroha/touka"
)

// newHeaderCtx 构造一个带指定请求头的 touka 上下文。
func newHeaderCtx(t *testing.T, headers map[string]string) *touka.Context {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	c, _ := touka.CreateTestContextWithRequest(httptest.NewRecorder(), req)
	return c
}

func TestCopyHeader_MultiValue(t *testing.T) {
	src := http.Header{}
	src.Add("X-Multi", "a")
	src.Add("X-Multi", "b")

	dst := http.Header{}
	copyHeader(dst, src)

	got := dst.Values("X-Multi")
	if len(got) != 2 {
		t.Fatalf("X-Multi 值数量 = %d, 期望 2 (%v)", len(got), got)
	}
	if got[0] != "a" || got[1] != "b" {
		t.Fatalf("X-Multi 值 = %v, 期望 [a b]", got)
	}
}

func TestSetRequestHeaders_CustomRaw(t *testing.T) {
	c := newHeaderCtx(t, map[string]string{"X-Foo": "bar"})
	out := &http.Request{Header: http.Header{}}
	cfg := &config.Config{Httpc: config.HttpcConfig{UseCustomRawHeaders: true}}

	setRequestHeaders(c, out, cfg, "raw")

	if got := out.Header.Get("Accept"); got != "*/*" {
		t.Fatalf("Accept = %q, 期望 %q", got, "*/*")
	}
	if got := out.Header.Get("User-Agent"); got != "GHProxy/1.0" {
		t.Fatalf("User-Agent = %q, 期望 %q", got, "GHProxy/1.0")
	}
	if got := out.Header.Get("Transfer-Encoding"); got != "chunked" {
		t.Fatalf("Transfer-Encoding = %q, 期望 %q", got, "chunked")
	}
	if got := out.Header.Get("X-Foo"); got != "" {
		t.Fatalf("自定义 raw 头不应带入 X-Foo, 实际 = %q", got)
	}
}

func TestSetRequestHeaders_DefaultStripsHopHeaders(t *testing.T) {
	c := newHeaderCtx(t, map[string]string{
		"CF-RAY":          "123",
		"Connection":      "keep-alive",
		"Accept-Encoding": "gzip",
		"X-Keep":          "keep",
	})
	out := &http.Request{Header: http.Header{}}
	cfg := &config.Config{}

	setRequestHeaders(c, out, cfg, "raw")

	for _, h := range []string{"CF-RAY", "Connection", "Accept-Encoding"} {
		if got := out.Header.Get(h); got != "" {
			t.Fatalf("%s 应被删除, 实际 = %q", h, got)
		}
	}
	if got := out.Header.Get("X-Keep"); got != "keep" {
		t.Fatalf("X-Keep = %q, 期望 %q", got, "keep")
	}
}

func TestSetRequestHeaders_CloneRemovesCFOnly(t *testing.T) {
	c := newHeaderCtx(t, map[string]string{
		"CF-RAY":     "123",
		"Connection": "keep-alive",
		"X-Keep":     "keep",
	})
	out := &http.Request{Header: http.Header{}}
	cfg := &config.Config{}

	setRequestHeaders(c, out, cfg, "clone")

	if got := out.Header.Get("CF-RAY"); got != "" {
		t.Fatalf("CF-RAY 应被删除, 实际 = %q", got)
	}
	if got := out.Header.Get("Connection"); got != "keep-alive" {
		t.Fatalf("Connection = %q, 期望 %q", got, "keep-alive")
	}
	if got := out.Header.Get("X-Keep"); got != "keep" {
		t.Fatalf("X-Keep = %q, 期望 %q", got, "keep")
	}
}

func TestSetRequestHeaders_StripsProxyAuthHeader(t *testing.T) {
	c := newHeaderCtx(t, map[string]string{
		"GH-Auth": "secret",
		"X-Keep":  "keep",
	})
	out := &http.Request{Header: http.Header{}}
	cfg := &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "header", Token: "tok"}}

	setRequestHeaders(c, out, cfg, "raw")

	if got := out.Header.Get("GH-Auth"); got != "" {
		t.Fatalf("代理鉴权头不应转发给上游, 实际 = %q", got)
	}
	if got := out.Header.Get("X-Keep"); got != "keep" {
		t.Fatalf("X-Keep = %q, 期望 %q", got, "keep")
	}
}
