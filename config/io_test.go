package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultConfigValues(t *testing.T) {
	c := DefaultConfig()

	if c.Server.Port != 8080 {
		t.Fatalf("Server.Port = %d, 期望 8080", c.Server.Port)
	}
	if c.Server.Host != "0.0.0.0" {
		t.Fatalf("Server.Host = %q, 期望 %q", c.Server.Host, "0.0.0.0")
	}
	if c.Server.SizeLimit != 125 {
		t.Fatalf("Server.SizeLimit = %d, 期望 125", c.Server.SizeLimit)
	}
	if c.Server.Cors != "*" {
		t.Fatalf("Server.Cors = %q, 期望 %q", c.Server.Cors, "*")
	}
	if c.Server.TrustProxyHeaders {
		t.Fatal("Server.TrustProxyHeaders 默认应为 false")
	}
	if c.Server.MaxRequestBodySize != 32 {
		t.Fatalf("Server.MaxRequestBodySize = %d, 期望 32", c.Server.MaxRequestBodySize)
	}
	if c.Pages.Mode != "internal" {
		t.Fatalf("Pages.Mode = %q, 期望 %q", c.Pages.Mode, "internal")
	}
	if c.Pages.Theme != "hub" {
		t.Fatalf("Pages.Theme = %q, 期望 %q", c.Pages.Theme, "hub")
	}
	if c.Auth.Method != "parameters" {
		t.Fatalf("Auth.Method = %q, 期望 %q", c.Auth.Method, "parameters")
	}
	if c.Auth.Token != "token" {
		t.Fatalf("Auth.Token = %q, 期望 %q", c.Auth.Token, "token")
	}
	if c.Docker.Target != "dockerhub" {
		t.Fatalf("Docker.Target = %q, 期望 %q", c.Docker.Target, "dockerhub")
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("默认配置应通过校验: %v", err)
	}
}

func TestLoadConfigCreatesDefaultFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")

	c, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if c == nil {
		t.Fatal("LoadConfig 返回 nil 配置")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("配置文件未被自动创建: %v", err)
	}
	if c.Server.Port != 8080 || c.Server.SizeLimit != 125 || c.Pages.Theme != "hub" {
		t.Fatalf("自动生成的配置字段不符: %+v", c.Server)
	}
}

func TestWriteConfigAndReloadTOML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")

	c := DefaultConfig()
	c.Server.Port = 9999
	if err := c.WriteConfig(path); err != nil {
		t.Fatalf("WriteConfig: %v", err)
	}

	loaded, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if loaded.Server.Port != 9999 {
		t.Fatalf("Server.Port = %d, 期望 9999", loaded.Server.Port)
	}
}

func TestFileExists(t *testing.T) {
	dir := t.TempDir()

	existing := filepath.Join(dir, "a.toml")
	if err := os.WriteFile(existing, []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件: %v", err)
	}
	ok, got := FileExists(existing)
	if !ok {
		t.Fatal("已存在的文件应返回 true")
	}
	if got != existing {
		t.Fatalf("返回路径 = %q, 期望 %q", got, existing)
	}

	ok, got = FileExists(filepath.Join(dir, "x.toml"))
	if ok {
		t.Fatal("不存在的文件应返回 false")
	}
	if got != "" {
		t.Fatalf("不存在时返回路径 = %q, 期望空字符串", got)
	}

	// 只存在 .wanf 时，查找同名 .toml 应回退到 .wanf 路径。
	wanfPath := filepath.Join(dir, "b.wanf")
	if err := os.WriteFile(wanfPath, []byte("x"), 0o644); err != nil {
		t.Fatalf("写入文件: %v", err)
	}
	ok, got = FileExists(filepath.Join(dir, "b.toml"))
	if !ok {
		t.Fatal("存在同名 .wanf 时应返回 true")
	}
	if !strings.HasSuffix(got, "b.wanf") {
		t.Fatalf("返回路径 = %q, 期望以 b.wanf 结尾", got)
	}
}

func TestLoadConfigInvalidTOML(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[server"), 0o644); err != nil {
		t.Fatalf("写入文件: %v", err)
	}

	c, err := LoadConfig(path)
	if err == nil {
		t.Fatal("非法 TOML 应返回错误")
	}
	if c != nil {
		t.Fatalf("出错时不应返回配置, 实际 = %+v", c)
	}
}

func TestWriteConfigAndReloadWANF(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.wanf")

	c := DefaultConfig()
	c.Server.Port = 7777
	if err := c.WriteConfig(path); err != nil {
		t.Fatalf("WriteConfig: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("wanf 文件未生成: %v", err)
	}
	if info.Size() == 0 {
		t.Fatal("wanf 文件内容为空")
	}

	loaded, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if loaded.Server.Port != 7777 {
		t.Fatalf("Server.Port = %d, 期望 7777", loaded.Server.Port)
	}
}

func TestLoadConfigWANFRejectsInvalidAuth(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.wanf")
	content := "auth {\n  enabled = true\n}\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写入文件: %v", err)
	}

	c, err := LoadConfig(path)
	if err == nil {
		t.Fatal("启用鉴权但缺少 method 时应返回错误")
	}
	if c != nil {
		t.Fatalf("出错时不应返回配置, 实际 = %+v", c)
	}
	if !strings.Contains(err.Error(), "invalid auth.method") {
		t.Fatalf("错误 = %v, 期望包含 %q", err, "invalid auth.method")
	}
}
