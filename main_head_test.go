package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"ghproxy/api"
	"ghproxy/config"
	"ghproxy/proxy"

	"github.com/infinite-iroha/touka"
)

// capturingLogger 捕获 touka 的日志调用，用于断言日志等级与文案。
type capturingLogger struct {
	mu      sync.Mutex
	records []capturedRecord
}

type capturedRecord struct {
	level string
	msg   string
}

func (l *capturingLogger) record(level, format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.records = append(l.records, capturedRecord{level: level, msg: fmt.Sprintf(format, args...)})
}

func (l *capturingLogger) Debugf(format string, args ...any) { l.record("DEBUG", format, args...) }
func (l *capturingLogger) Infof(format string, args ...any)  { l.record("INFO", format, args...) }
func (l *capturingLogger) Warnf(format string, args ...any)  { l.record("WARN", format, args...) }
func (l *capturingLogger) Errorf(format string, args ...any) { l.record("ERROR", format, args...) }
func (l *capturingLogger) Fatalf(format string, args ...any) { l.record("FATAL", format, args...) }
func (l *capturingLogger) Panicf(format string, args ...any) { l.record("PANIC", format, args...) }

func (l *capturingLogger) snapshot() []capturedRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]capturedRecord, len(l.records))
	copy(out, l.records)
	return out
}

// newTestEngine 用真实的路由注册方式搭一个引擎：
// 静态页走 setupPages，/api/* 走 api.InitHandleRouter，代理路径走 registerProxyRoutes。
func newTestEngine(t *testing.T, lg *capturingLogger) *touka.Engine {
	t.Helper()

	cfg := &config.Config{}
	cfg.Pages.Mode = "internal"
	cfg.Pages.Theme = "bootstrap"
	cfg.Server.SizeLimit = 125
	cfg.Server.Cors = "*"

	r := touka.Default()
	r.SetLogger(lg)
	r.SetErrorHandler(proxy.UnifiedToukaErrorHandler)
	setupPages(cfg, r)
	api.InitHandleRouter(cfg, r, "0.0.9")
	registerProxyRoutes(cfg, r)
	return r
}

// TestHeadMatchesGetHeaders 校验 HEAD 与 GET 的响应头一致、且不返回正文。
//
// RFC 9110 §9.1：支持 GET 的资源应当支持 HEAD；
// §9.3.2：HEAD 的响应头应当与 GET 相同。
func TestHeadMatchesGetHeaders(t *testing.T) {
	lg := &capturingLogger{}
	r := newTestEngine(t, lg)

	paths := []string{
		"/", "/script.js", "/style.css",
		"/bootstrap.min.css", "/bootstrap.bundle.min.js", "/favicon.ico",
		"/api/version", "/api/healthcheck", "/api/ok", "/api/size_limit",
		"/api/whitelist/status", "/api/blacklist/status", "/api/cors/status",
		"/api/rate_limit/status", "/api/rate_limit/limit",
		"/api/smartgit/status", "/api/shell_nest/status", "/api/oci_proxy/status",
	}

	for _, path := range paths {
		getRec := httptest.NewRecorder()
		r.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, path, nil))
		if getRec.Code != http.StatusOK {
			t.Fatalf("GET %s 期望 200, 实际 %d", path, getRec.Code)
		}

		headRec := httptest.NewRecorder()
		r.ServeHTTP(headRec, httptest.NewRequest(http.MethodHead, path, nil))
		if headRec.Code != http.StatusOK {
			t.Errorf("HEAD %s 期望 200, 实际 %d", path, headRec.Code)
			continue
		}
		if headRec.Body.Len() != 0 {
			t.Errorf("HEAD %s 不应返回正文, 实际 %d 字节", path, headRec.Body.Len())
		}
		wantLen := strconv.Itoa(getRec.Body.Len())
		if got := headRec.Header().Get("Content-Length"); got != wantLen {
			t.Errorf("HEAD %s 的 Content-Length 期望 %s(与 GET 正文一致), 实际 %q", path, wantLen, got)
		}
		if got, want := headRec.Header().Get("Content-Type"), getRec.Header().Get("Content-Type"); got != want {
			t.Errorf("HEAD %s 的 Content-Type 期望 %q(与 GET 一致), 实际 %q", path, want, got)
		}
	}
}

// TestMethodNotAllowedHasAllowAndNoErrorLog 校验 405 响应：
//   - 按 RFC 9110 §15.5.6 带 Allow 头；
//   - 客户端用错方法属于请求方问题，不应占用 ERROR 通道；
//   - 不应再出现与真实原因无关的 "Invalid URL" 警告（405 之后 NoRoute 不应再跑）。
func TestMethodNotAllowedHasAllowAndNoErrorLog(t *testing.T) {
	lg := &capturingLogger{}
	r := newTestEngine(t, lg)

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST / 期望 405, 实际 %d", rec.Code)
	}
	if got, want := rec.Header().Get("Allow"), "GET, HEAD"; got != want {
		t.Errorf("405 的 Allow 期望 %q, 实际 %q", want, got)
	}

	for _, record := range lg.snapshot() {
		if record.level == "ERROR" {
			t.Errorf("405 产生了 ERROR 日志: %s", record.msg)
		}
		if strings.Contains(record.msg, "Invalid URL") {
			t.Errorf("405 之后仍产生了误导的 Invalid URL 日志: %s", record.msg)
		}
	}
}

// TestAllowHeaderMatchesRouter 用 touka 自己的 OPTIONS 分支交叉校验 Allow 方法表。
//
// touka 在 OPTIONS 请求里会用真实的路由表给出 Allow 头（engine.go 的
// methodNotAllowedHandler OPTIONS 分支），因此这里可以验证
// proxy.AllowedMethodsForPath 这张表与真实注册方式是否一致：
// 路由变更后若忘了同步这张表，测试会失败。
func TestAllowHeaderMatchesRouter(t *testing.T) {
	lg := &capturingLogger{}
	r := newTestEngine(t, lg)

	paths := []string{
		"/", "/script.js", "/style.css", "/bootstrap.min.css",
		"/bootstrap.bundle.min.js", "/favicon.ico",
		"/api/version", "/api/healthcheck", "/api/ok", "/api/size_limit",
		"/api/whitelist/status", "/api/blacklist/status", "/api/cors/status",
		"/api/rate_limit/status", "/api/rate_limit/limit",
		"/api/smartgit/status", "/api/shell_nest/status", "/api/oci_proxy/status",
		"/raw.githubusercontent.com/u/r/main/VERSION",
		"/gist.githubusercontent.com/u/abc",
		"/github.com/u/r/blob/main/x",
		"/github.com/u/r/raw/main/x",
		"/github.com/u/r/info/refs",
		"/github.com/u/r/git-upload-pack",
		"/github.com/u/r/releases/download/v1/a.tar.gz",
		"/github.com/u/r/archive/main.tar.gz",
	}

	for _, path := range paths {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodOptions, path, nil))

		got := rec.Header().Get("Allow")
		want := proxy.AllowedMethodsForPath(path)
		if !sameMethodSet(got, want) {
			t.Errorf("路径 %s 的 Allow 与真实路由表不一致: 路由返回 %q, AllowedMethodsForPath 返回 %q", path, got, want)
		}
	}

	// r.ANY 注册的路径自己注册了 OPTIONS，请求会直接进处理器，
	// 走不到 touka 的 OPTIONS 分支，因此这部分直接核对真实注册的方法集合。
	// anyMethods 期望值独立写死，不从 proxy 包引用，避免两边一起漂移。
	const wantAnyMethods = "GET, POST, PUT, DELETE, PATCH, HEAD, OPTIONS"
	anyPatterns := []string{"/v2/*path", "/api.github.com/repos/:user/:repo/*filepath"}
	registered := map[string]map[string]bool{}
	for _, ri := range r.GetRouterInfo() {
		if registered[ri.Path] == nil {
			registered[ri.Path] = map[string]bool{}
		}
		registered[ri.Path][ri.Method] = true
	}
	for _, pattern := range anyPatterns {
		methods := make([]string, 0, len(registered[pattern]))
		for m := range registered[pattern] {
			methods = append(methods, m)
		}
		if !sameMethodSet(strings.Join(methods, ", "), wantAnyMethods) {
			t.Errorf("通配路由 %s 的注册方法集 %v 与 ANY 期望 %q 不一致", pattern, methods, wantAnyMethods)
		}
	}
	for _, path := range []string{"/v2", "/v2/library/alpine/manifests/latest", "/api.github.com/repos/u/r/issues"} {
		if got, want := proxy.AllowedMethodsForPath(path), wantAnyMethods; got != want {
			t.Errorf("路径 %s 的 Allow 期望 %q, 实际 %q", path, want, got)
		}
	}
}

// sameMethodSet 比较两个方法列表（逗号分隔）是否表示同一个集合。
func sameMethodSet(a, b string) bool {
	return methodSet(a) == methodSet(b)
}

func methodSet(s string) string {
	if strings.TrimSpace(s) == "" {
		return ""
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}
