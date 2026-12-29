package proxy

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ghproxy/auth"
	"ghproxy/config"

	"github.com/infinite-iroha/touka"
)

// writeListFile 生成名单 JSON 文件（白名单键为 whitelist，黑名单键为 blacklist）。
func writeListFile(t *testing.T, path, key string, entries []string) {
	t.Helper()
	quoted := make([]string, 0, len(entries))
	for _, e := range entries {
		quoted = append(quoted, fmt.Sprintf("%q", e))
	}
	body := fmt.Sprintf("{%q: [%s]}", key, strings.Join(quoted, ", "))
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("写入名单文件 %s: %v", path, err)
	}
}

// initLists 初始化全局黑/白名单实例。
func initLists(t *testing.T, cfg *config.Config, whitelist, blacklist []string) {
	t.Helper()
	if cfg.Whitelist.Enabled {
		writeListFile(t, cfg.Whitelist.WhitelistFile, "whitelist", whitelist)
		if err := auth.InitWhitelist(cfg); err != nil {
			t.Fatalf("InitWhitelist: %v", err)
		}
	}
	if cfg.Blacklist.Enabled {
		writeListFile(t, cfg.Blacklist.BlacklistFile, "blacklist", blacklist)
		if err := auth.InitBlacklist(cfg); err != nil {
			t.Fatalf("InitBlacklist: %v", err)
		}
	}
}

// resetLists 在用例结束后把 auth 包的全局名单实例恢复为空名单，
// 避免用例之间通过 auth 包的单例互相影响。
func resetLists(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	wlPath := filepath.Join(dir, "whitelist.json")
	blPath := filepath.Join(dir, "blacklist.json")
	writeListFile(t, wlPath, "whitelist", nil)
	writeListFile(t, blPath, "blacklist", nil)
	cfg := &config.Config{
		Whitelist: config.WhitelistConfig{Enabled: true, WhitelistFile: wlPath},
		Blacklist: config.BlacklistConfig{Enabled: true, BlacklistFile: blPath},
	}
	t.Cleanup(func() {
		_ = auth.InitWhitelist(cfg)
		_ = auth.InitBlacklist(cfg)
	})
}

// newCheckCtx 构造用于 listCheck / authCheck 的上下文。
func newCheckCtx(t *testing.T, target string, headers map[string]string) (*touka.Context, *httptest.ResponseRecorder) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	c, _ := touka.CreateTestContextWithRequest(rec, req)
	return c, rec
}

func TestProxyAuthKeyAndHeaderName(t *testing.T) {
	if got := proxyAuthQueryKey(nil); got != "auth_token" {
		t.Fatalf("proxyAuthQueryKey(nil) = %q, 期望 %q", got, "auth_token")
	}
	if got := proxyAuthHeaderName(nil); got != "GH-Auth" {
		t.Fatalf("proxyAuthHeaderName(nil) = %q, 期望 %q", got, "GH-Auth")
	}

	cfg := &config.Config{}
	if got := proxyAuthQueryKey(cfg); got != "auth_token" {
		t.Fatalf("proxyAuthQueryKey(cfg) = %q, 期望 %q", got, "auth_token")
	}
	if got := proxyAuthHeaderName(cfg); got != "GH-Auth" {
		t.Fatalf("proxyAuthHeaderName(cfg) = %q, 期望 %q", got, "GH-Auth")
	}

	custom := &config.Config{Auth: config.AuthConfig{Key: "k"}}
	if got := proxyAuthQueryKey(custom); got != "k" {
		t.Fatalf("proxyAuthQueryKey(custom) = %q, 期望 %q", got, "k")
	}
	if got := proxyAuthHeaderName(custom); got != "k" {
		t.Fatalf("proxyAuthHeaderName(custom) = %q, 期望 %q", got, "k")
	}
}

func TestListCheck_WhitelistAndBlacklist(t *testing.T) {
	resetLists(t)
	dir := t.TempDir()
	cfg := &config.Config{
		Whitelist: config.WhitelistConfig{Enabled: true, WhitelistFile: filepath.Join(dir, "whitelist.json")},
		Blacklist: config.BlacklistConfig{Enabled: true, BlacklistFile: filepath.Join(dir, "blacklist.json")},
	}
	// bad/repo 与 good/repo 同时在黑名单中；为了让黑名单分支可达，
	// 它们必须先通过白名单检查（名单检查顺序：白名单 → 黑名单）。
	initLists(t, cfg, []string{"Alice", "good/repo", "bad/repo"}, []string{"bad/repo", "good/repo"})

	t.Run("白名单未命中", func(t *testing.T) {
		c, rec := newCheckCtx(t, "/x", nil)
		if !listCheck(cfg, c, "raw", "bob", "repo", "/x") {
			t.Fatal("白名单未命中时应返回 true(已拦截)")
		}
		if rec.Code != 403 {
			t.Fatalf("状态码 = %d, 期望 403", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "Whitelist Blocked repo: bob/repo") {
			t.Fatalf("响应体缺少白名单提示: %s", rec.Body.String())
		}
	})

	t.Run("白名单命中", func(t *testing.T) {
		c, _ := newCheckCtx(t, "/x", nil)
		if listCheck(cfg, c, "raw", "Alice", "Repo", "/x") {
			t.Fatal("白名单命中时应返回 false(放行)")
		}
	})

	t.Run("黑名单命中", func(t *testing.T) {
		c, rec := newCheckCtx(t, "/x", nil)
		if !listCheck(cfg, c, "raw", "bad", "repo", "/x") {
			t.Fatal("黑名单命中时应返回 true(已拦截)")
		}
		if !strings.Contains(rec.Body.String(), "Blacklist Blocked") {
			t.Fatalf("响应体缺少黑名单提示: %s", rec.Body.String())
		}
	})

	t.Run("白名单优先于黑名单", func(t *testing.T) {
		// good/repo 同时出现在白名单和黑名单中：白名单放行后仍会被黑名单拦截。
		c, rec := newCheckCtx(t, "/x", nil)
		if !listCheck(cfg, c, "raw", "good", "repo", "/x") {
			t.Fatal("同时命中两个名单时应返回 true(已拦截)")
		}
		if !strings.Contains(rec.Body.String(), "Blacklist Blocked") {
			t.Fatalf("响应体缺少黑名单提示: %s", rec.Body.String())
		}
	})
}

func TestListCheck_ApiBypass(t *testing.T) {
	resetLists(t)
	dir := t.TempDir()
	cfg := &config.Config{
		Auth:      config.AuthConfig{ForceAllowApi: true, ForceAllowApiPassList: true},
		Whitelist: config.WhitelistConfig{Enabled: true, WhitelistFile: filepath.Join(dir, "whitelist.json")},
	}
	initLists(t, cfg, []string{"alice/repo"}, nil)

	// 对照：bypass 生效时不拦截。
	c, rec := newCheckCtx(t, "/x", nil)
	if listCheck(cfg, c, "api", "bob", "repo", "/x") {
		t.Fatal("api matcher 且两个开关均开启时应跳过名单检查")
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("不应写响应体, 实际: %s", rec.Body.String())
	}

	// 对照：关掉 ForceAllowApiPassList 后同样的请求必须被白名单拦截。
	noBypass := *cfg
	noBypass.Auth.ForceAllowApiPassList = false
	c2, rec2 := newCheckCtx(t, "/x", nil)
	if !listCheck(&noBypass, c2, "api", "bob", "repo", "/x") {
		t.Fatal("关闭 ForceAllowApiPassList 后应被白名单拦截")
	}
	if rec2.Code != 403 {
		t.Fatalf("状态码 = %d, 期望 403", rec2.Code)
	}
	if !strings.Contains(rec2.Body.String(), "Whitelist Blocked repo: bob/repo") {
		t.Fatalf("响应体缺少白名单提示: %s", rec2.Body.String())
	}
}

func TestAuthCheck_ApiRequiresHeader(t *testing.T) {
	cfg := &config.Config{}
	c, rec := newCheckCtx(t, "/x", nil)

	if !authCheck(c, cfg, "api", "/x") {
		t.Fatal("api matcher 未配置 header 鉴权时应返回 true(已拦截)")
	}
	if rec.Code != 403 {
		t.Fatalf("状态码 = %d, 期望 403", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Github API Req without AuthHeader is Not Allowed") {
		t.Fatalf("响应体缺少 api 鉴权提示: %s", rec.Body.String())
	}
}

func TestAuthCheck_HeaderAndParameters(t *testing.T) {
	t.Run("header 鉴权", func(t *testing.T) {
		cfg := &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "header", Token: "tok"}}

		c, rec := newCheckCtx(t, "/x", nil)
		if !authCheck(c, cfg, "raw", "/x") {
			t.Fatal("缺少鉴权头时应返回 true(已拦截)")
		}
		if rec.Code != 401 {
			t.Fatalf("状态码 = %d, 期望 401", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "Unauthorized") {
			t.Fatalf("响应体缺少 Unauthorized: %s", rec.Body.String())
		}

		c2, rec2 := newCheckCtx(t, "/x", map[string]string{"GH-Auth": "tok"})
		if authCheck(c2, cfg, "raw", "/x") {
			t.Fatal("鉴权头正确时应返回 false(放行)")
		}
		if rec2.Body.Len() != 0 {
			t.Fatalf("放行时不应写响应体, 实际: %s", rec2.Body.String())
		}
	})

	t.Run("parameters 鉴权", func(t *testing.T) {
		cfg := &config.Config{Auth: config.AuthConfig{Enabled: true, Method: "parameters", Token: "tok"}}

		c, rec := newCheckCtx(t, "/x?auth_token=bad", nil)
		if !authCheck(c, cfg, "raw", "/x") {
			t.Fatal("错误 token 时应返回 true(已拦截)")
		}
		if rec.Code != 401 {
			t.Fatalf("状态码 = %d, 期望 401", rec.Code)
		}

		c2, rec2 := newCheckCtx(t, "/x?auth_token=tok", nil)
		if authCheck(c2, cfg, "raw", "/x") {
			t.Fatal("正确 token 时应返回 false(放行)")
		}
		if rec2.Body.Len() != 0 {
			t.Fatalf("放行时不应写响应体, 实际: %s", rec2.Body.String())
		}
	})
}
