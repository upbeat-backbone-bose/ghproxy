package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ghproxy/config"

	"github.com/infinite-iroha/touka"
)

// newAuthCtx 构造一个带指定方法、URL 与请求头的 touka 上下文。
func newAuthCtx(t *testing.T, method, target string, headers map[string]string) (*touka.Context, *httptest.ResponseRecorder) {
	t.Helper()
	rec := httptest.NewRecorder()
	req, err := http.NewRequest(method, target, nil)
	if err != nil {
		t.Fatalf("http.NewRequest: %v", err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	c, _ := touka.CreateTestContextWithRequest(rec, req)
	return c, rec
}

// writeList 写名单 JSON 文件。
func writeList(t *testing.T, path, key string, entries []string) {
	t.Helper()
	quoted := make([]string, 0, len(entries))
	for _, e := range entries {
		quoted = append(quoted, `"`+e+`"`)
	}
	body := "{\"" + key + "\": [" + strings.Join(quoted, ", ") + "]}"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("写入名单文件 %s: %v", path, err)
	}
}

// restoreLists 保存并恢复 auth 包的全局名单实例，避免用例之间互相影响。
func restoreLists(t *testing.T) {
	t.Helper()
	oldInstance, oldWhitelist := instance, whitelistInstance
	t.Cleanup(func() {
		instance, whitelistInstance = oldInstance, oldWhitelist
	})
}

func TestAuthHeaderHandler(t *testing.T) {
	restoreLists(t)
	t.Run("未启用鉴权", func(t *testing.T) {
		c, _ := newAuthCtx(t, http.MethodGet, "/x", nil)
		ok, err := AuthHeaderHandler(c, &config.Config{})
		if !ok || err != nil {
			t.Fatalf("未启用鉴权时应返回 (true, nil), 实际 = (%v, %v)", ok, err)
		}
	})

	t.Run("缺少鉴权头", func(t *testing.T) {
		c, _ := newAuthCtx(t, http.MethodGet, "/x", nil)
		ok, err := AuthHeaderHandler(c, &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "header", Token: "tok"}})
		if ok {
			t.Fatal("缺少鉴权头时应返回 false")
		}
		if err == nil || !strings.Contains(err.Error(), "Auth token not found") {
			t.Fatalf("错误 = %v, 期望包含 %q", err, "Auth token not found")
		}
	})

	t.Run("鉴权头错误", func(t *testing.T) {
		c, _ := newAuthCtx(t, http.MethodGet, "/x", map[string]string{"GH-Auth": "bad"})
		ok, err := AuthHeaderHandler(c, &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "header", Token: "tok"}})
		if ok {
			t.Fatal("鉴权头错误时应返回 false")
		}
		if err == nil || !strings.Contains(err.Error(), "Auth token incorrect") {
			t.Fatalf("错误 = %v, 期望包含 %q", err, "Auth token incorrect")
		}
	})

	t.Run("鉴权头正确", func(t *testing.T) {
		c, _ := newAuthCtx(t, http.MethodGet, "/x", map[string]string{"GH-Auth": "tok"})
		ok, err := AuthHeaderHandler(c, &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "header", Token: "tok"}})
		if !ok || err != nil {
			t.Fatalf("鉴权头正确时应返回 (true, nil), 实际 = (%v, %v)", ok, err)
		}
	})

	t.Run("自定义鉴权头名", func(t *testing.T) {
		cfg := &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "header", Token: "tok", Key: "X-Custom"}}

		c, _ := newAuthCtx(t, http.MethodGet, "/x", map[string]string{"GH-Auth": "tok"})
		if ok, _ := AuthHeaderHandler(c, cfg); ok {
			t.Fatal("配置自定义头名后不应接受默认头 GH-Auth")
		}

		c2, _ := newAuthCtx(t, http.MethodGet, "/x", map[string]string{"X-Custom": "tok"})
		if ok, err := AuthHeaderHandler(c2, cfg); !ok || err != nil {
			t.Fatalf("自定义头正确时应返回 (true, nil), 实际 = (%v, %v)", ok, err)
		}
	})
}

func TestAuthParametersHandler(t *testing.T) {
	restoreLists(t)
	t.Run("未启用鉴权", func(t *testing.T) {
		c, _ := newAuthCtx(t, http.MethodGet, "/x", nil)
		ok, err := AuthParametersHandler(c, &config.Config{})
		if !ok || err != nil {
			t.Fatalf("未启用鉴权时应返回 (true, nil), 实际 = (%v, %v)", ok, err)
		}
	})

	t.Run("缺少 token", func(t *testing.T) {
		c, _ := newAuthCtx(t, http.MethodGet, "/x", nil)
		ok, err := AuthParametersHandler(c, &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "parameters", Token: "tok"}})
		if ok {
			t.Fatal("缺少 token 时应返回 false")
		}
		if err == nil || !strings.Contains(err.Error(), "Auth token not found") {
			t.Fatalf("错误 = %v, 期望包含 %q", err, "Auth token not found")
		}
	})

	t.Run("token 错误", func(t *testing.T) {
		c, _ := newAuthCtx(t, http.MethodGet, "/x?auth_token=bad", nil)
		ok, err := AuthParametersHandler(c, &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "parameters", Token: "tok"}})
		if ok {
			t.Fatal("token 错误时应返回 false")
		}
		if err == nil || !strings.Contains(err.Error(), "Auth token invalid") {
			t.Fatalf("错误 = %v, 期望包含 %q", err, "Auth token invalid")
		}
	})

	t.Run("token 正确", func(t *testing.T) {
		c, _ := newAuthCtx(t, http.MethodGet, "/x?auth_token=tok", nil)
		ok, err := AuthParametersHandler(c, &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "parameters", Token: "tok"}})
		if !ok || err != nil {
			t.Fatalf("token 正确时应返回 (true, nil), 实际 = (%v, %v)", ok, err)
		}
	})

	t.Run("自定义参数名", func(t *testing.T) {
		cfg := &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "parameters", Token: "tok", Key: "k"}}

		c, _ := newAuthCtx(t, http.MethodGet, "/x?auth_token=tok", nil)
		if ok, _ := AuthParametersHandler(c, cfg); ok {
			t.Fatal("配置自定义参数名后不应接受默认参数 auth_token")
		}

		c2, _ := newAuthCtx(t, http.MethodGet, "/x?k=tok", nil)
		if ok, err := AuthParametersHandler(c2, cfg); !ok || err != nil {
			t.Fatalf("自定义参数正确时应返回 (true, nil), 实际 = (%v, %v)", ok, err)
		}
	})
}

func TestAuthHandler_Dispatch(t *testing.T) {
	restoreLists(t)
	t.Run("parameters", func(t *testing.T) {
		c, _ := newAuthCtx(t, http.MethodGet, "/x?auth_token=tok", nil)
		ok, err := AuthHandler(c, &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "parameters", Token: "tok"}})
		if !ok || err != nil {
			t.Fatalf("应返回 (true, nil), 实际 = (%v, %v)", ok, err)
		}
	})

	t.Run("header", func(t *testing.T) {
		c, _ := newAuthCtx(t, http.MethodGet, "/x", map[string]string{"GH-Auth": "tok"})
		ok, err := AuthHandler(c, &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "header", Token: "tok"}})
		if !ok || err != nil {
			t.Fatalf("应返回 (true, nil), 实际 = (%v, %v)", ok, err)
		}
	})

	t.Run("未设置 method", func(t *testing.T) {
		c, _ := newAuthCtx(t, http.MethodGet, "/x", nil)
		ok, err := AuthHandler(c, &config.Config{Auth: config.AuthConfig{Enabled: true}})
		if ok {
			t.Fatal("未设置 method 时应返回 false")
		}
		if err == nil || err.Error() != "auth method not set" {
			t.Fatalf("错误 = %v, 期望 %q", err, "auth method not set")
		}
	})

	t.Run("不支持的 method", func(t *testing.T) {
		c, _ := newAuthCtx(t, http.MethodGet, "/x", nil)
		ok, err := AuthHandler(c, &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "bogus"}})
		if ok {
			t.Fatal("不支持的 method 时应返回 false")
		}
		if err == nil || !strings.Contains(err.Error(), "not supported") {
			t.Fatalf("错误 = %v, 期望包含 %q", err, "not supported")
		}
	})
}

func TestListInit(t *testing.T) {
	restoreLists(t)
	dir := t.TempDir()

	t.Run("两个名单都关闭", func(t *testing.T) {
		if err := ListInit(&config.Config{}); err != nil {
			t.Fatalf("ListInit: %v", err)
		}
	})

	t.Run("黑名单文件格式非法", func(t *testing.T) {
		path := filepath.Join(dir, "bad-blacklist.json")
		if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
			t.Fatalf("写入文件: %v", err)
		}
		cfg := &config.Config{Blacklist: config.BlacklistConfig{Enabled: true, BlacklistFile: path}}
		err := ListInit(cfg)
		if err == nil || !strings.Contains(err.Error(), "invalid blacklist format") {
			t.Fatalf("错误 = %v, 期望包含 %q", err, "invalid blacklist format")
		}
	})

	t.Run("黑名单文件不存在", func(t *testing.T) {
		cfg := &config.Config{Blacklist: config.BlacklistConfig{Enabled: true, BlacklistFile: filepath.Join(dir, "missing-blacklist.json")}}
		err := ListInit(cfg)
		if err == nil {
			t.Fatal("文件不存在时应返回错误")
		}
	})

	t.Run("白名单文件不存在", func(t *testing.T) {
		cfg := &config.Config{Whitelist: config.WhitelistConfig{Enabled: true, WhitelistFile: filepath.Join(dir, "missing-whitelist.json")}}
		err := ListInit(cfg)
		if err == nil {
			t.Fatal("文件不存在时应返回错误")
		}
	})

	t.Run("两个名单都可用", func(t *testing.T) {
		blPath := filepath.Join(dir, "blacklist.json")
		wlPath := filepath.Join(dir, "whitelist.json")
		writeList(t, blPath, "blacklist", []string{"bad/repo"})
		writeList(t, wlPath, "whitelist", []string{"alice/repo"})
		cfg := &config.Config{
			Blacklist: config.BlacklistConfig{Enabled: true, BlacklistFile: blPath},
			Whitelist: config.WhitelistConfig{Enabled: true, WhitelistFile: wlPath},
		}
		if err := ListInit(cfg); err != nil {
			t.Fatalf("ListInit: %v", err)
		}
	})
}

func TestReadIPFilterList(t *testing.T) {
	dir := t.TempDir()

	t.Run("未配置文件路径", func(t *testing.T) {
		allow, block, err := ReadIPFilterList(&config.Config{})
		if err != nil {
			t.Fatalf("ReadIPFilterList: %v", err)
		}
		if allow != nil || block != nil {
			t.Fatalf("期望 (nil, nil), 实际 = (%v, %v)", allow, block)
		}
	})

	t.Run("文件不存在时自动创建", func(t *testing.T) {
		path := filepath.Join(dir, "ipfilter.json")
		allow, block, err := ReadIPFilterList(&config.Config{IPFilter: config.IPFilterConfig{IPFilterFile: path}})
		if err != nil {
			t.Fatalf("ReadIPFilterList: %v", err)
		}
		if len(allow) != 0 || len(block) != 0 {
			t.Fatalf("期望两个空列表, 实际 = (%v, %v)", allow, block)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("IP 过滤文件未被自动创建: %v", err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("读取自动创建的文件: %v", err)
		}
		var parsed struct {
			AllowList []string `json:"allow"`
			BlockList []string `json:"block"`
		}
		if err := json.Unmarshal(data, &parsed); err != nil {
			t.Fatalf("自动创建的文件不是合法 JSON: %v", err)
		}
		if len(parsed.AllowList) != 0 || len(parsed.BlockList) != 0 {
			t.Fatalf("自动创建的文件应含空数组: %s", string(data))
		}
	})

	t.Run("读取已有文件", func(t *testing.T) {
		path := filepath.Join(dir, "ipfilter-existing.json")
		content := `{"allow":["1.2.3.4"],"block":["5.6.7.8"]}`
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("写入文件: %v", err)
		}
		allow, block, err := ReadIPFilterList(&config.Config{IPFilter: config.IPFilterConfig{IPFilterFile: path}})
		if err != nil {
			t.Fatalf("ReadIPFilterList: %v", err)
		}
		if len(allow) != 1 || allow[0] != "1.2.3.4" {
			t.Fatalf("allow = %v", allow)
		}
		if len(block) != 1 || block[0] != "5.6.7.8" {
			t.Fatalf("block = %v", block)
		}
	})

	t.Run("文件格式非法", func(t *testing.T) {
		path := filepath.Join(dir, "ipfilter-bad.json")
		if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
			t.Fatalf("写入文件: %v", err)
		}
		_, _, err := ReadIPFilterList(&config.Config{IPFilter: config.IPFilterConfig{IPFilterFile: path}})
		if err == nil || !strings.Contains(err.Error(), "invalid IP filter file format") {
			t.Fatalf("错误 = %v, 期望包含 %q", err, "invalid IP filter file format")
		}
	})

	t.Run("路径是目录", func(t *testing.T) {
		sub := filepath.Join(dir, "a-directory")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatalf("创建目录: %v", err)
		}
		_, _, err := ReadIPFilterList(&config.Config{IPFilter: config.IPFilterConfig{IPFilterFile: sub}})
		if err == nil {
			t.Fatal("路径是目录时应返回错误")
		}
	})
}

func TestCreateEmptyIPFilterFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ipfilter.json")
	if err := CreateEmptyIPFilterFile(path); err != nil {
		t.Fatalf("CreateEmptyIPFilterFile: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取文件: %v", err)
	}
	var parsed struct {
		AllowList []string `json:"allow"`
		BlockList []string `json:"block"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("文件不是合法 JSON: %v", err)
	}
	if parsed.AllowList == nil || len(parsed.AllowList) != 0 {
		t.Fatalf("allow 应为空数组, 实际 = %v", parsed.AllowList)
	}
	if parsed.BlockList == nil || len(parsed.BlockList) != 0 {
		t.Fatalf("block 应为空数组, 实际 = %v", parsed.BlockList)
	}
}

func TestCheckListUninitialized(t *testing.T) {
	oldInstance, oldWhitelist := instance, whitelistInstance
	defer func() {
		instance = oldInstance
		whitelistInstance = oldWhitelist
	}()

	instance = nil
	whitelistInstance = nil

	if CheckBlacklist("alice", "repo") {
		t.Fatal("未初始化时黑名单检查应返回 false")
	}
	if CheckWhitelist("alice", "repo") {
		t.Fatal("未初始化时白名单检查应返回 false")
	}
}

func TestWhitelistUserLevelEntries(t *testing.T) {
	restoreLists(t)
	dir := t.TempDir()
	wlPath := filepath.Join(dir, "whitelist.json")
	blPath := filepath.Join(dir, "blacklist.json")
	writeList(t, wlPath, "whitelist", []string{"alice/*", "bob"})
	writeList(t, blPath, "blacklist", []string{"carol/*"})

	cfg := &config.Config{
		Whitelist: config.WhitelistConfig{Enabled: true, WhitelistFile: wlPath},
		Blacklist: config.BlacklistConfig{Enabled: true, BlacklistFile: blPath},
	}
	if err := ListInit(cfg); err != nil {
		t.Fatalf("ListInit: %v", err)
	}

	if !CheckWhitelist("alice", "anything") {
		t.Fatal("alice/* 应命中白名单")
	}
	if !CheckWhitelist("bob", "anything") {
		t.Fatal("bob 应命中白名单")
	}
	if !CheckBlacklist("carol", "x") {
		t.Fatal("carol/* 应命中黑名单")
	}
	if CheckBlacklist("dave", "x") {
		t.Fatal("dave 不应命中黑名单")
	}
}
