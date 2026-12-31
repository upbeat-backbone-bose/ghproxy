package proxy

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"ghproxy/config"

	"github.com/infinite-iroha/touka"
)

// testLogger 捕获 touka 的日志调用，用于断言日志等级与文案。
type testLogger struct {
	mu      sync.Mutex
	records []testLogRecord
}

type testLogRecord struct {
	level string
	msg   string
}

func (l *testLogger) record(level, format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.records = append(l.records, testLogRecord{level: level, msg: fmt.Sprintf(format, args...)})
}

func (l *testLogger) Debugf(format string, args ...any) { l.record("DEBUG", format, args...) }
func (l *testLogger) Infof(format string, args ...any)  { l.record("INFO", format, args...) }
func (l *testLogger) Warnf(format string, args ...any)  { l.record("WARN", format, args...) }
func (l *testLogger) Errorf(format string, args ...any) { l.record("ERROR", format, args...) }
func (l *testLogger) Fatalf(format string, args ...any) { l.record("FATAL", format, args...) }
func (l *testLogger) Panicf(format string, args ...any) { l.record("PANIC", format, args...) }

func (l *testLogger) snapshot() []testLogRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]testLogRecord, len(l.records))
	copy(out, l.records)
	return out
}

// TestProxyPathHeadForwardsMethod 校验代理路径的 HEAD 请求：
// 方法透传给上游（上游无正文）、上游响应头原样返回、客户端不收到正文。
func TestProxyPathHeadForwardsMethod(t *testing.T) {
	srv, rec := newFakeUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Length", "5")
		w.WriteHeader(http.StatusOK)
	})
	c := newTestProxyClient(t, srv)
	useProxyClients(t, c)

	cfg := &config.Config{Server: config.ServerConfig{SizeLimit: 1}}
	r := newProxyTestEngine(t, cfg, c)

	resp := doRequest(r, http.MethodHead, "/raw.githubusercontent.com/u/r/main/VERSION", nil, nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200 (body=%s)", resp.Code, resp.Body.String())
	}
	if got := resp.Header().Get("Content-Length"); got != "5" {
		t.Errorf("Content-Length = %q, 期望上游的 5", got)
	}
	if resp.Body.Len() != 0 {
		t.Errorf("HEAD 响应不应有正文, 实际 %d 字节", resp.Body.Len())
	}

	records := rec.all()
	if len(records) == 0 {
		t.Fatal("上游未收到请求")
	}
	if got := records[0].Method; got != http.MethodHead {
		t.Errorf("上游收到的���法 = %q, 期望 HEAD（方法应透传给上游）", got)
	}
}

// TestMethodNotAllowedAddsAllowAndStopsChain 校验 405 响应：
//   - 按 RFC 9110 §15.5.6 带 Allow 头；
//   - 客户端用错方法属于请求方问题，不占用 ERROR 通道；
//   - 中止处理链：NoRoute 不应再被执行（否则会多记一条误导的 Invalid URL 警告）。
func TestMethodNotAllowedAddsAllowAndStopsChain(t *testing.T) {
	lg := &testLogger{}
	r := touka.New()
	r.SetLogger(lg)
	r.SetErrorHandler(UnifiedToukaErrorHandler)
	r.HandleFunc([]string{"GET", "HEAD"}, "/api/version", func(c *touka.Context) {
		c.String(http.StatusOK, "ok")
	})

	noRouteCalled := false
	r.NoRoute(func(c *touka.Context) {
		noRouteCalled = true
		NoRouteHandler(&config.Config{})(c)
	})

	resp := doRequest(r, http.MethodPost, "/api/version", nil, nil)
	if resp.Code != http.StatusMethodNotAllowed {
		t.Fatalf("状态码 = %d, 期望 405", resp.Code)
	}
	if got, want := resp.Header().Get("Allow"), "GET, HEAD"; got != want {
		t.Errorf("Allow = %q, 期望 %q", got, want)
	}
	if noRouteCalled {
		t.Error("405 之后 NoRoute 仍被执行了（处理链未中止）")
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

// TestOptionsDoesNotLogInvalidURL 校验 OPTIONS 请求不再产生误导的 Invalid URL 警告。
//
// touka 的 OPTIONS 分支自己写 Allow 并写状态码，但不会中止处理链，
// NoRoute 随后仍会被执行；此时响应已经开始，NoRoute 必须直接返回。
func TestOptionsDoesNotLogInvalidURL(t *testing.T) {
	lg := &testLogger{}
	r := touka.New()
	r.SetLogger(lg)
	r.SetErrorHandler(UnifiedToukaErrorHandler)
	// 用根路径 "/"：只有它归一化后为空，NoRoute 才会记出 "Invalid URL" 警告
	r.HandleFunc([]string{"GET", "HEAD"}, "/", func(c *touka.Context) {
		c.String(http.StatusOK, "ok")
	})
	r.NoRoute(func(c *touka.Context) {
		NoRouteHandler(&config.Config{})(c)
	})

	resp := doRequest(r, http.MethodOptions, "/", nil, nil)
	if resp.Code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200", resp.Code)
	}
	if got, want := resp.Header().Get("Allow"), "GET, HEAD"; got != want {
		t.Errorf("Allow = %q, 期望 %q", got, want)
	}

	for _, record := range lg.snapshot() {
		if strings.Contains(record.msg, "Invalid URL") {
			t.Errorf("OPTIONS 之后仍产生了误导的 Invalid URL 日志: %s", record.msg)
		}
	}
}
