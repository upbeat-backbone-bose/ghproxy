package proxy

import (
	"testing"

	"ghproxy/config"
)

// restoreHTTPClients 保存并恢复 initHTTPClient / initGitHTTPClient / InitReq 写入的包级变量。
func restoreHTTPClients(t *testing.T) {
	t.Helper()
	oldClient, oldGitClient := client, gitclient
	oldTr, oldGitTr := tr, gittr
	t.Cleanup(func() {
		client, gitclient = oldClient, oldGitClient
		tr, gittr = oldTr, oldGitTr
	})
}

func TestInitHTTPClient_Modes(t *testing.T) {
	restoreHTTPClients(t)
	cases := []struct {
		name string
		cfg  *config.Config
	}{
		{name: "空模式", cfg: &config.Config{}},
		{name: "auto", cfg: &config.Config{Httpc: config.HttpcConfig{Mode: "auto"}}},
		{name: "advanced", cfg: &config.Config{Httpc: config.HttpcConfig{Mode: "advanced", MaxIdleConns: 5}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := initHTTPClient(tc.cfg)
			if c == nil {
				t.Fatal("initHTTPClient 返回 nil")
			}
		})
	}
}

func TestInitHTTPClient_InvalidModePanics(t *testing.T) {
	restoreHTTPClients(t)
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("期望 panic")
		}
		msg, ok := r.(string)
		if !ok {
			t.Fatalf("panic 值类型 = %T, 期望 string", r)
		}
		if msg != "unknown httpc mode: bogus" {
			t.Fatalf("panic 文案 = %q", msg)
		}
	}()
	initHTTPClient(&config.Config{Httpc: config.HttpcConfig{Mode: "bogus"}})
}

func TestInitGitHTTPClient_Modes(t *testing.T) {
	restoreHTTPClients(t)
	for _, forceH2C := range []bool{true, false} {
		cfg := &config.Config{
			Httpc:    config.HttpcConfig{Mode: "auto"},
			GitClone: config.GitCloneConfig{Mode: "cache", ForceH2C: forceH2C},
		}
		initGitHTTPClient(cfg)
		if gitclient == nil {
			t.Fatalf("ForceH2C=%v 时 gitclient 应非 nil", forceH2C)
		}
	}
}

func TestInitGitHTTPClient_InvalidModePanics(t *testing.T) {
	restoreHTTPClients(t)
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("期望 panic")
		}
		msg, ok := r.(string)
		if !ok {
			t.Fatalf("panic 值类型 = %T, 期望 string", r)
		}
		if msg != "unknown httpc mode: bogus" {
			t.Fatalf("panic 文案 = %q", msg)
		}
	}()
	initGitHTTPClient(&config.Config{
		Httpc:    config.HttpcConfig{Mode: "bogus"},
		GitClone: config.GitCloneConfig{Mode: "cache"},
	})
}

func TestInitReq_CacheAndInvalidRateLimit(t *testing.T) {
	restoreHTTPClients(t)
	c, err := InitReq(&config.Config{GitClone: config.GitCloneConfig{Mode: "cache"}})
	if err != nil {
		t.Fatalf("InitReq: %v", err)
	}
	if c == nil {
		t.Fatal("InitReq 返回 nil client")
	}
	if gitclient == nil {
		t.Fatal("GitClone.Mode=cache 时 gitclient 应非 nil")
	}

	_, err = InitReq(&config.Config{RateLimit: config.RateLimitConfig{
		BandwidthLimit: config.BandwidthLimitConfig{
			Enabled:     true,
			TotalLimit:  "10mbps",
			TotalBurst:  "2mbps",
			SingleLimit: "bad",
		},
	}})
	if err == nil {
		t.Fatal("非法带宽限制应返回错误")
	}
}
