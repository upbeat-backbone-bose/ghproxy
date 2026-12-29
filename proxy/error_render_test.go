package proxy

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/infinite-iroha/touka"
)

// failingSubFS 在 Sub 时返回错误，用于触发 InitErrPagesFS 的错误分支。
// 注意：os.DirFS 不实现 fs.SubFS，fs.Sub 对合法路径不会返回错误，
// 因此必须用实现了 SubFS 且 Sub 返回错误的文件系统才能覆盖该分支。
type failingSubFS struct{}

func (failingSubFS) Open(name string) (fs.File, error) {
	return nil, fs.ErrNotExist
}

func (failingSubFS) Sub(name string) (fs.FS, error) {
	return nil, errors.New("sub failed")
}

func TestNewErrorWithStatusLookup_KnownAndUnknown(t *testing.T) {
	known := NewErrorWithStatusLookup(404, "x")
	if known.StatusCode != 404 {
		t.Fatalf("StatusCode = %d, 期望 404", known.StatusCode)
	}
	if known.StatusDesc != "Not Found" {
		t.Fatalf("StatusDesc = %q, 期望 %q", known.StatusDesc, "Not Found")
	}
	if known.StatusText != "页面未找到" {
		t.Fatalf("StatusText = %q, 期望 %q", known.StatusText, "页面未找到")
	}
	if known.ErrorMessage != "x" {
		t.Fatalf("ErrorMessage = %q, 期望 %q", known.ErrorMessage, "x")
	}

	unknown := NewErrorWithStatusLookup(418, "y")
	if unknown.StatusCode != 418 {
		t.Fatalf("StatusCode = %d, 期望 418", unknown.StatusCode)
	}
	if unknown.StatusDesc != "" {
		t.Fatalf("StatusDesc = %q, 期望空字符串", unknown.StatusDesc)
	}
	if unknown.ErrorMessage != "y" {
		t.Fatalf("ErrorMessage = %q, 期望 %q", unknown.ErrorMessage, "y")
	}
}

func TestErrPageUnwarper(t *testing.T) {
	src := &GHProxyErrors{
		StatusCode:   403,
		StatusDesc:   "Forbidden",
		StatusText:   "权限不足",
		HelpInfo:     "您没有权限访问此资源。",
		ErrorMessage: "denied",
	}
	got := ErrPageUnwarper(src)
	if got.StatusCode != 403 || got.StatusDesc != "Forbidden" || got.StatusText != "权限不足" ||
		got.HelpInfo != "您没有权限访问此资源。" || got.ErrorMessage != "denied" {
		t.Fatalf("ErrPageUnwarper 结果不匹配: %+v", got)
	}
}

func TestToCacheKey_StableAndDistinct(t *testing.T) {
	d := ErrorPageData{StatusCode: 404, StatusDesc: "Not Found", ErrorMessage: "msg"}
	k1, err := d.ToCacheKey()
	if err != nil {
		t.Fatalf("ToCacheKey: %v", err)
	}
	k2, err := d.ToCacheKey()
	if err != nil {
		t.Fatalf("ToCacheKey: %v", err)
	}
	if k1 != k2 {
		t.Fatalf("相同输入得到不同缓存键: %q != %q", k1, k2)
	}
	if len(k1) != 64 {
		t.Fatalf("缓存键长度 = %d, 期望 64 (sha256 hex)", len(k1))
	}
	if strings.TrimLeft(k1, "0123456789abcdef") != "" {
		t.Fatalf("缓存键 %q 不是小写十六进制", k1)
	}

	d2 := d
	d2.ErrorMessage = "other"
	k3, err := d2.ToCacheKey()
	if err != nil {
		t.Fatalf("ToCacheKey: %v", err)
	}
	if k3 == k1 {
		t.Fatalf("不同 ErrorMessage 得到相同缓存键 %q", k3)
	}
}

func TestInitErrPagesFS_Error(t *testing.T) {
	old := errPagesFs
	defer func() { errPagesFs = old }()

	if err := InitErrPagesFS(failingSubFS{}); err == nil {
		t.Fatal("期望 InitErrPagesFS 返回错误, 实际为 nil")
	}
}

func TestErrorPage_RenderAndCache(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	c, _ := touka.CreateTestContextWithRequest(rec, req)

	ErrorPage(c, NewErrorWithStatusLookup(404, "msg"))

	if rec.Code != 404 {
		t.Fatalf("状态码 = %d, 期望 404", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("Content-Type = %q, 期望包含 text/html", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{"404", "Not Found", "页面未找到", "msg"} {
		if !strings.Contains(body, want) {
			t.Fatalf("响应体缺少 %q, 实际: %s", want, body)
		}
	}

	// 渲染结果必须进入错误页缓存，否则第二次调用只是重新渲染，缓存分支形同虚设。
	key, err := ErrPageUnwarper(NewErrorWithStatusLookup(404, "msg")).ToCacheKey()
	if err != nil {
		t.Fatalf("ToCacheKey: %v", err)
	}
	cached, ok := errorPageCache.Get(key)
	if !ok {
		t.Fatal("错误页渲染结果未写入缓存")
	}
	if string(cached) != body {
		t.Fatalf("缓存内容与响应体不一致:\n缓存: %s\n响应: %s", string(cached), body)
	}

	// 第二次调用应命中缓存，内容保持一致。
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/x", nil)
	c2, _ := touka.CreateTestContextWithRequest(rec2, req2)
	ErrorPage(c2, NewErrorWithStatusLookup(404, "msg"))
	if rec2.Body.String() != body {
		t.Fatalf("缓存分支响应体不一致:\n第一次: %s\n第二次: %s", body, rec2.Body.String())
	}
}

func TestErrorPage_SkippedWhenWrittenOrCanceled(t *testing.T) {
	t.Run("已写入响应", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		c, _ := touka.CreateTestContextWithRequest(rec, req)
		c.Status(http.StatusOK)

		ErrorPage(c, NewErrorWithStatusLookup(404, "msg"))

		if rec.Body.Len() != 0 {
			t.Fatalf("已写入响应后不应再写错误页, 实际响应体: %q", rec.Body.String())
		}
	})

	t.Run("请求已取消", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/x", nil).WithContext(ctx)
		c, _ := touka.CreateTestContextWithRequest(rec, req)

		ErrorPage(c, NewErrorWithStatusLookup(404, "msg"))

		if rec.Body.Len() != 0 {
			t.Fatalf("请求已取消时不应写错误页, 实际响应体: %q", rec.Body.String())
		}
	})
}

func TestHandleErrorAndUnifiedErrorHandler(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	c, _ := touka.CreateTestContextWithRequest(rec, req)

	HandleError(c, "boom")

	if rec.Code != 500 {
		t.Fatalf("HandleError 状态码 = %d, 期望 500", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "boom") {
		t.Fatalf("HandleError 响应体缺少 boom: %s", rec.Body.String())
	}

	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/x", nil)
	c2, _ := touka.CreateTestContextWithRequest(rec2, req2)

	UnifiedToukaErrorHandler(c2, 502, errors.New("bad gw"))

	if rec2.Code != 502 {
		t.Fatalf("UnifiedToukaErrorHandler 状态码 = %d, 期望 502", rec2.Code)
	}
	if !strings.Contains(rec2.Body.String(), "bad gw") {
		t.Fatalf("UnifiedToukaErrorHandler 响应体缺少 bad gw: %s", rec2.Body.String())
	}
}
