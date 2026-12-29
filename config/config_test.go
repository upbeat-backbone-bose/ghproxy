package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigValidate_Auth(t *testing.T) {
	cases := []struct {
		name    string
		auth    AuthConfig
		wantErr bool
	}{
		{"enabled empty method", AuthConfig{Enabled: true, Method: ""}, true},
		{"enabled unsupported method", AuthConfig{Enabled: true, Method: "none", Token: "x"}, true},
		{"enabled header no token", AuthConfig{Enabled: true, Method: "header", Token: ""}, true},
		{"enabled header ok", AuthConfig{Enabled: true, Method: "header", Token: "x"}, false},
		{"enabled parameters ok", AuthConfig{Enabled: true, Method: "parameters", Token: "x"}, false},
		{"disabled empty method", AuthConfig{Enabled: false, Method: ""}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{Auth: tc.auth}
			err := cfg.Validate()
			if (err != nil) != tc.wantErr {
				t.Fatalf("Validate() error = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

func TestLoadShippedConfigs(t *testing.T) {
	for _, path := range []string{"../config/config.toml", "../deploy/config.toml"} {
		cfg, err := LoadConfig(path)
		if err != nil {
			t.Fatalf("LoadConfig(%s): %v", path, err)
		}
		if cfg == nil {
			t.Fatalf("LoadConfig(%s) 返回 nil", path)
		}
	}
}

func TestLoadConfigRejectsInvalidAuth(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[auth]\nenabled = true\n"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := LoadConfig(path)
	if err == nil {
		t.Fatalf("LoadConfig 应拒绝 enabled=true 但缺少 method 的配置")
	}
	if cfg != nil {
		t.Fatalf("失败时应返回 nil 配置")
	}
	if !strings.Contains(err.Error(), "invalid auth.method") {
		t.Fatalf("错误信息 = %q, 期望包含 invalid auth.method", err.Error())
	}
}
