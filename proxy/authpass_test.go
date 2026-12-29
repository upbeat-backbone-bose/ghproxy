package proxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ghproxy/config"

	"github.com/infinite-iroha/touka"
)

// newAuthPassCtx 构造带 token 查询参数的上下文。
func newAuthPassCtx(t *testing.T) (*touka.Context, *httptest.ResponseRecorder) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x?token=abc", nil)
	c, _ := touka.CreateTestContextWithRequest(rec, req)
	return c, rec
}

func TestAuthPassThrough_Disabled(t *testing.T) {
	c, _ := newAuthPassCtx(t)
	req := &http.Request{Header: http.Header{}}
	cfg := &config.Config{Auth: config.AuthConfig{PassThrough: false, Method: "parameters"}}

	AuthPassThrough(c, cfg, req)

	if got := req.Header.Get("Authorization"); got != "" {
		t.Fatalf("PassThrough=false 时不应设置 Authorization, 实际 = %q", got)
	}
}

func TestAuthPassThrough_ParametersAuthDisabled(t *testing.T) {
	c, _ := newAuthPassCtx(t)
	req := &http.Request{Header: http.Header{}}
	cfg := &config.Config{Auth: config.AuthConfig{PassThrough: true, Method: "parameters", Enabled: false}}

	AuthPassThrough(c, cfg, req)

	if got := req.Header.Get("Authorization"); got != "token abc" {
		t.Fatalf("Authorization = %q, 期望 %q", got, "token abc")
	}
}

func TestAuthPassThrough_ParametersAuthEnabled_Conflict(t *testing.T) {
	c, rec := newAuthPassCtx(t)
	req := &http.Request{Header: http.Header{}}
	cfg := &config.Config{Auth: config.AuthConfig{PassThrough: true, Method: "parameters", Enabled: true, Token: "tok"}}

	AuthPassThrough(c, cfg, req)

	if rec.Code != 500 {
		t.Fatalf("状态码 = %d, 期望 500", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Conflict Auth Method") {
		t.Fatalf("响应体缺少 Conflict Auth Method: %s", rec.Body.String())
	}
	if got := req.Header.Get("Authorization"); got != "" {
		t.Fatalf("冲突时不应设置 Authorization, 实际 = %q", got)
	}
}

func TestAuthPassThrough_HeaderEnabled(t *testing.T) {
	c, _ := newAuthPassCtx(t)
	req := &http.Request{Header: http.Header{}}
	cfg := &config.Config{Auth: config.AuthConfig{PassThrough: true, Method: "header", Enabled: true, Token: "tok"}}

	AuthPassThrough(c, cfg, req)

	if got := req.Header.Get("Authorization"); got != "token abc" {
		t.Fatalf("Authorization = %q, 期望 %q", got, "token abc")
	}

	c2, _ := newAuthPassCtx(t)
	req2 := &http.Request{Header: http.Header{}}
	cfg2 := &config.Config{Auth: config.AuthConfig{PassThrough: true, Method: "header", Enabled: false}}

	AuthPassThrough(c2, cfg2, req2)

	if got := req2.Header.Get("Authorization"); got != "" {
		t.Fatalf("header 鉴权未启用时不应设置 Authorization, 实际 = %q", got)
	}
}

func TestAuthPassThrough_UnknownMethod(t *testing.T) {
	c, rec := newAuthPassCtx(t)
	req := &http.Request{Header: http.Header{}}
	cfg := &config.Config{Auth: config.AuthConfig{PassThrough: true, Method: ""}}

	AuthPassThrough(c, cfg, req)

	if rec.Code != 500 {
		t.Fatalf("状态码 = %d, 期望 500", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Invalid Auth Method") {
		t.Fatalf("响应体缺少 Invalid Auth Method: %s", rec.Body.String())
	}
}
