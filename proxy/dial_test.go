package proxy

import (
	"net/http"
	"net/url"
	"testing"

	"ghproxy/config"

	xproxy "golang.org/x/net/proxy"
)

func TestInitTransport_Disabled(t *testing.T) {
	tr := &http.Transport{}
	initTransport(&config.Config{Outbound: config.OutboundConfig{Enabled: false}}, tr)

	if tr.Proxy != nil {
		t.Fatal("出站代理未启用时 tr.Proxy 应为 nil")
	}
	if tr.DialContext != nil {
		t.Fatal("出站代理未启用时 tr.DialContext 应为 nil")
	}
}

func TestInitTransport_HTTPProxy(t *testing.T) {
	tr := &http.Transport{}
	initTransport(&config.Config{Outbound: config.OutboundConfig{
		Enabled: true,
		Url:     "http://127.0.0.1:7890",
	}}, tr)

	if tr.Proxy == nil {
		t.Fatal("HTTP 代理模式下 tr.Proxy 应被设置")
	}
}

func TestInitTransport_EmptyURL(t *testing.T) {
	tr := &http.Transport{}
	initTransport(&config.Config{Outbound: config.OutboundConfig{Enabled: true, Url: ""}}, tr)

	if tr.Proxy == nil {
		t.Fatal("URL 为空时应回退到 ProxyFromEnvironment")
	}
}

func TestInitTransport_Socks5(t *testing.T) {
	for _, raw := range []string{"socks5://127.0.0.1:1080", "socks5://u:p@127.0.0.1:1080"} {
		tr := &http.Transport{}
		initTransport(&config.Config{Outbound: config.OutboundConfig{Enabled: true, Url: raw}}, tr)

		if tr.Proxy != nil {
			t.Fatalf("%s: SOCKS5 模式下 tr.Proxy 应为 nil", raw)
		}
		if tr.DialContext == nil {
			t.Fatalf("%s: SOCKS5 模式下 tr.DialContext 应被设置", raw)
		}
	}
}

func TestInitTransport_Invalid(t *testing.T) {
	for _, raw := range []string{"%zz", "ftp://x"} {
		tr := &http.Transport{}
		initTransport(&config.Config{Outbound: config.OutboundConfig{Enabled: true, Url: raw}}, tr)

		if tr.Proxy == nil {
			t.Fatalf("%s: 非法代理地址应回退到 ProxyFromEnvironment", raw)
		}
	}
}

func TestNewProxyDial_AndParseAuth(t *testing.T) {
	d := newProxyDial("socks5://127.0.0.1:1080, ftp://x, socks5://u:p@127.0.0.1:1081")
	if d == nil {
		t.Fatal("newProxyDial 返回 nil")
	}

	u, err := url.Parse("socks5://u@h:1")
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}
	auth := parseAuth(u)
	if auth == nil {
		t.Fatal("parseAuth 应返回非 nil")
	}
	if auth.User != "u" || auth.Password != "" {
		t.Fatalf("parseAuth = %+v, 期望 User=u Password 为空", auth)
	}

	u2, err := url.Parse("socks5://u:p@h:1")
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}
	auth2 := parseAuth(u2)
	if auth2 == nil {
		t.Fatal("parseAuth 应返回非 nil")
	}
	if auth2.User != "u" || auth2.Password != "p" {
		t.Fatalf("parseAuth = %+v, 期望 User=u Password=p", auth2)
	}

	u3, err := url.Parse("socks5://h:1")
	if err != nil {
		t.Fatalf("url.Parse: %v", err)
	}
	if auth3 := parseAuth(u3); auth3 != nil {
		t.Fatalf("无 userinfo 时 parseAuth 应返回 nil, 实际 = %+v", auth3)
	}
}

func TestCreateSocksDialer(t *testing.T) {
	d, err := createSocksDialer("127.0.0.1:1080", &xproxy.Auth{User: "u", Password: "p"}, xproxy.Direct)
	if err != nil {
		t.Fatalf("createSocksDialer: %v", err)
	}
	if d == nil {
		t.Fatal("createSocksDialer 返回 nil")
	}
}
