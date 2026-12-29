package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"ghproxy/config"
	"ghproxy/proxy"

	"github.com/infinite-iroha/touka"
)

// TestMain 初始化测试所需的全局 logger。
// setupPages / loadEmbeddedPages 等函数会调用全局 logger，
// logger 为 nil 时会 panic，因此必须在任何测试前初始化。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ghproxy-main-test-")
	if err != nil {
		panic(err)
	}
	logPath := filepath.Join(dir, "test.log")
	setupLogger(&config.Config{Log: config.LogConfig{
		Level:       "error",
		LogFilePath: logPath,
		MaxLogSize:  10,
	}})

	code := m.Run()

	if logger != nil {
		logger.Close()
	}
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestLoadEmbeddedPages(t *testing.T) {
	pages, assets, err := loadEmbeddedPages(&config.Config{Pages: config.PagesConfig{Theme: "design"}})
	if err != nil {
		t.Fatalf("loadEmbeddedPages: %v", err)
	}
	data, err := fs.ReadFile(pages, "index.html")
	if err != nil {
		t.Fatalf("读取 design/index.html: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("design/index.html 内容为空")
	}
	if _, err := fs.ReadFile(assets, "bootstrap.min.css"); err != nil {
		t.Fatalf("读取 assets/bootstrap.min.css: %v", err)
	}

	// 非法主题回落到 design。
	pages2, _, err := loadEmbeddedPages(&config.Config{Pages: config.PagesConfig{Theme: "bogus"}})
	if err != nil {
		t.Fatalf("loadEmbeddedPages(bogus): %v", err)
	}
	data2, err := fs.ReadFile(pages2, "index.html")
	if err != nil {
		t.Fatalf("回落主题后读取 index.html: %v", err)
	}
	if len(data2) == 0 {
		t.Fatal("回落主题的 index.html 内容为空")
	}
}

func TestSetInternalRoute(t *testing.T) {
	r := touka.New()
	cfg := &config.Config{Pages: config.PagesConfig{Theme: "design"}}

	if err := setInternalRoute(cfg, r); err != nil {
		t.Fatalf("setInternalRoute: %v", err)
	}

	for _, path := range []string{"/", "/favicon.ico", "/bootstrap.min.css", "/script.js", "/style.css"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s 状态码 = %d, 期望 200", path, rec.Code)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=3600, must-revalidate" {
		t.Fatalf("Cache-Control = %q", got)
	}
}

func TestSetupPagesModes(t *testing.T) {
	t.Run("internal", func(t *testing.T) {
		r := touka.New()
		setupPages(&config.Config{Pages: config.PagesConfig{Mode: "internal", Theme: "design"}}, r)

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("状态码 = %d, 期望 200", rec.Code)
		}
	})

	t.Run("非法模式回退 internal", func(t *testing.T) {
		r := touka.New()
		setupPages(&config.Config{Pages: config.PagesConfig{Mode: "bogus", Theme: "design"}}, r)

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("状态码 = %d, 期望 200", rec.Code)
		}
	})

	t.Run("external 但静态目录为空时回退 internal", func(t *testing.T) {
		r := touka.New()
		setupPages(&config.Config{Pages: config.PagesConfig{Mode: "external", Theme: "design", StaticDir: ""}}, r)

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("状态码 = %d, 期望 200", rec.Code)
		}
	})

	t.Run("external 使用静态目录", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("EXT"), 0o644); err != nil {
			t.Fatalf("写入静态文件: %v", err)
		}
		r := touka.New()
		setupPages(&config.Config{Pages: config.PagesConfig{Mode: "external", Theme: "design", StaticDir: dir}}, r)

		// http.FileServer 对 /index.html 会做规范化重定向，这里直接请求目录根。
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("状态码 = %d, 期望 200", rec.Code)
		}
		if got := rec.Body.String(); got != "EXT" {
			t.Fatalf("响应体 = %q, 期望 %q", got, "EXT")
		}
	})
}

func TestPageCacheAndViaHeaders(t *testing.T) {
	r := touka.New()
	r.GET("/p", pageCacheHeader(), func(c *touka.Context) {
		c.String(http.StatusOK, "ok")
	})
	r.GET("/v", viaHeader(), func(c *touka.Context) {
		c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodGet, "/p", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=3600, must-revalidate" {
		t.Fatalf("Cache-Control = %q", got)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/v", nil)
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, req2)
	via := rec2.Header().Get("Via")
	if !strings.HasPrefix(via, "1.1 ") {
		t.Fatalf("Via = %q, 期望以 %q 开头", via, "1.1 ")
	}
}

func TestSetupApi(t *testing.T) {
	r := touka.New()
	setupApi(&config.Config{}, r, "1.2.3")

	req := httptest.NewRequest(http.MethodGet, "/api/version", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "1.2.3") {
		t.Fatalf("响应体缺少版本号: %s", rec.Body.String())
	}
}

func TestInitReq(t *testing.T) {
	old := httpClient
	t.Cleanup(func() { httpClient = old })

	InitReq(&config.Config{})
	if httpClient == nil {
		t.Fatal("InitReq 后 httpClient 应非 nil")
	}
}

func TestSetMemLimit(t *testing.T) {
	// debug.SetMemoryLimit(-1) 只读取当前上限而不修改它。
	// 内存上限是进程级设置，测试结束后要还原原值。
	prev := debug.SetMemoryLimit(-1)
	defer debug.SetMemoryLimit(prev)

	// MemLimit 为 0 时不应改动内存上限。
	setMemLimit(&config.Config{Server: config.ServerConfig{MemLimit: 0}})
	if got := debug.SetMemoryLimit(-1); got != prev {
		t.Fatalf("MemLimit=0 时内存上限 = %d, 期望保持 %d", got, prev)
	}

	// MemLimit 为 1 时应设置为 1MB。
	setMemLimit(&config.Config{Server: config.ServerConfig{MemLimit: 1}})
	if got := debug.SetMemoryLimit(-1); got != 1024*1024 {
		t.Fatalf("MemLimit=1 时内存上限 = %d, 期望 %d", got, 1024*1024)
	}
}

func TestLoadlist(t *testing.T) {
	if err := loadlist(&config.Config{}); err != nil {
		t.Fatalf("未启用名单时应返回 nil, 实际 = %v", err)
	}

	cfg := &config.Config{Whitelist: config.WhitelistConfig{
		Enabled:       true,
		WhitelistFile: filepath.Join(t.TempDir(), "missing-whitelist.json"),
	}}
	err := loadlist(cfg)
	if err == nil {
		t.Fatal("名单文件不存在时应返回错误")
	}
	if !strings.Contains(err.Error(), "failed to read whitelist") {
		t.Fatalf("错误 = %v, 期望包含 %q", err, "failed to read whitelist")
	}
}

func TestInitializeErrorPages(t *testing.T) {
	initializeErrorPages()

	// 初始化后 proxy 包应能用嵌入的错误页模板渲染出 HTML 页面
	// （模板未注册时只会回落到 JSON）。
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	c, _ := touka.CreateTestContextWithRequest(rec, req)
	proxy.ErrorPage(c, proxy.NewErrorWithStatusLookup(404, "boot-check"))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 404", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("Content-Type = %q, 期望包含 text/html（错误页模板未初始化）", ct)
	}
	if !strings.Contains(rec.Body.String(), "boot-check") {
		t.Fatalf("响应体缺少错误信息: %s", rec.Body.String())
	}
}

func TestLoadConfigSetsGlobals(t *testing.T) {
	oldCfgfile := cfgfile
	defer func() { cfgfile = oldCfgfile }()

	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[server]\nport = 9090\n"), 0o644); err != nil {
		t.Fatalf("写入配置文件: %v", err)
	}
	cfgfile = path

	loadConfig()

	if cfg == nil {
		t.Fatal("loadConfig 后 cfg 应非 nil")
	}
	if cfg.Server.Port != 9090 {
		t.Fatalf("Server.Port = %d, 期望 9090", cfg.Server.Port)
	}
}
