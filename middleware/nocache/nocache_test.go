package nocache

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/infinite-iroha/touka"
)

func TestNoCacheMiddleware(t *testing.T) {
	r := touka.New()

	innerCalled := false
	r.GET("/x", NoCacheMiddleware(), func(c *touka.Context) {
		innerCalled = true
		c.Status(http.StatusNoContent)
		_, _ = c.Writer.Write([]byte("ok"))
	})

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if !innerCalled {
		t.Fatal("中间件未继续执行内层 handler")
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("状态码 = %d, 期望 204", rec.Code)
	}
	if got := rec.Body.String(); got != "ok" {
		t.Fatalf("响应体 = %q, 期望 %q", got, "ok")
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store, no-cache, must-revalidate" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := rec.Header().Get("Pragma"); got != "no-cache" {
		t.Fatalf("Pragma = %q", got)
	}
	if got := rec.Header().Get("Expires"); got != "0" {
		t.Fatalf("Expires = %q", got)
	}
}
