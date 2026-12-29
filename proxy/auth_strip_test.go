package proxy

import (
	"ghproxy/config"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestStripProxyAuthQuery(t *testing.T) {
	cfg := &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "parameters"}}
	got := stripProxyAuthQuery("https://github.com/u/r/raw/main/x?auth_token=secret&foo=bar", cfg)
	u, err := url.Parse(got)
	if err != nil {
		t.Fatalf("parse stripped url: %v", err)
	}
	if u.Query().Has("auth_token") {
		t.Fatalf("auth_token 未被剥离: %s", got)
	}
	if u.Query().Get("foo") != "bar" {
		t.Fatalf("其它查询参数丢失: %s", got)
	}

	custom := &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "parameters", Key: "mykey"}}
	got = stripProxyAuthQuery("https://github.com/u/r/raw/main/x?mykey=secret&a=1", custom)
	if strings.Contains(got, "mykey") {
		t.Fatalf("自定义 key 未被剥离: %s", got)
	}
	if !strings.Contains(got, "a=1") {
		t.Fatalf("其它查询参数丢失: %s", got)
	}

	hcfg := &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "header"}}
	raw := "https://github.com/u/r/raw/main/x?auth_token=secret"
	if got := stripProxyAuthQuery(raw, hcfg); got != raw {
		t.Fatalf("header 鉴权时 URL 不应被改写: %s", got)
	}

	dcfg := &config.Config{Auth: config.AuthConfig{Enabled: false, Method: "parameters"}}
	if got := stripProxyAuthQuery(raw, dcfg); got != raw {
		t.Fatalf("未启用鉴权时 URL 不应被改写: %s", got)
	}
}

func TestStripProxyAuthHeader(t *testing.T) {
	cfg := &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "header"}}
	h := http.Header{}
	h.Set("GH-Auth", "secret")
	h.Set("X-Keep", "1")
	stripProxyAuthHeader(cfg, h)
	if h.Get("GH-Auth") != "" {
		t.Fatalf("GH-Auth 未被剥离")
	}
	if h.Get("X-Keep") != "1" {
		t.Fatalf("其它头不应受影响")
	}

	custom := &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "header", Key: "X-Custom-Auth"}}
	h2 := http.Header{}
	h2.Set("X-Custom-Auth", "secret")
	h2.Set("GH-Auth", "keep")
	stripProxyAuthHeader(custom, h2)
	if h2.Get("X-Custom-Auth") != "" {
		t.Fatalf("自定义鉴权头未被剥离")
	}
	if h2.Get("GH-Auth") != "keep" {
		t.Fatalf("非配置的鉴权头不应被删除")
	}

	disabled := &config.Config{Auth: config.AuthConfig{Enabled: false, Method: "header"}}
	h3 := http.Header{}
	h3.Set("GH-Auth", "secret")
	stripProxyAuthHeader(disabled, h3)
	if h3.Get("GH-Auth") != "secret" {
		t.Fatalf("未启用鉴权时不应修改请求头")
	}
}
