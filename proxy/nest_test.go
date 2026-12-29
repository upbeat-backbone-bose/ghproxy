package proxy

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ghproxy/config"

	"github.com/infinite-iroha/touka"
)

// trackingReadCloser 记录 Close 是否被调用。
type trackingReadCloser struct {
	r      io.Reader
	closed bool
}

func (t *trackingReadCloser) Read(p []byte) (int, error) { return t.r.Read(p) }

func (t *trackingReadCloser) Close() error {
	t.closed = true
	return nil
}

// failingReader 第一次返回数据, 之后返回指定错误。
type failingReader struct {
	data   []byte
	err    error
	served bool
	closed bool
}

func (f *failingReader) Read(p []byte) (int, error) {
	if !f.served {
		f.served = true
		return copy(p, f.data), nil
	}
	return 0, f.err
}

func (f *failingReader) Close() error {
	f.closed = true
	return nil
}

func newNestCtx(t *testing.T) *touka.Context {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	c, _ := touka.CreateTestContextWithRequest(httptest.NewRecorder(), req)
	return c
}

func TestEditorMatcher(t *testing.T) {
	matched := []string{
		"https://github.com/x",
		"https://raw.githubusercontent.com/x",
		"https://raw.github.com/x",
		"https://gist.githubusercontent.com/x",
		"https://gist.github.com/x",
	}
	for _, raw := range matched {
		ok, err := EditorMatcher(raw, &config.Config{})
		if err != nil {
			t.Fatalf("EditorMatcher(%q): %v", raw, err)
		}
		if !ok {
			t.Fatalf("EditorMatcher(%q) = false, 期望 true", raw)
		}
	}

	ok, err := EditorMatcher("https://api.github.com/x", &config.Config{})
	if err != nil {
		t.Fatalf("EditorMatcher: %v", err)
	}
	if ok {
		t.Fatal("RewriteAPI=false 时 api.github.com 不应匹配")
	}

	ok, err = EditorMatcher("https://api.github.com/x", &config.Config{Shell: config.ShellConfig{RewriteAPI: true}})
	if err != nil {
		t.Fatalf("EditorMatcher: %v", err)
	}
	if !ok {
		t.Fatal("RewriteAPI=true 时 api.github.com 应匹配")
	}

	ok, err = EditorMatcher("https://example.com/x", &config.Config{Shell: config.ShellConfig{RewriteAPI: true}})
	if err != nil {
		t.Fatalf("EditorMatcher: %v", err)
	}
	if ok {
		t.Fatal("example.com 不应匹配")
	}
}

func TestMatcherShell(t *testing.T) {
	if !MatcherShell("x.sh") {
		t.Fatal("x.sh 应匹配")
	}
	for _, raw := range []string{"x.SH", "sh", "x.sh.txt", ""} {
		if MatcherShell(raw) {
			t.Fatalf("%q 不应匹配", raw)
		}
	}
}

func TestModifyURL(t *testing.T) {
	cfg := &config.Config{}
	got := modifyURL("https://github.com/a/b", "proxy.example", cfg)
	if got != "https://proxy.example/github.com/a/b" {
		t.Fatalf("modifyURL = %q, 期望 %q", got, "https://proxy.example/github.com/a/b")
	}

	// EditorMatcher 只识别 https:// 前缀，http:// 链接不会被改写。
	if got := modifyURL("http://github.com/a/b", "proxy.example", cfg); got != "http://github.com/a/b" {
		t.Fatalf("http:// 链接不应被改写, 实际 = %q", got)
	}

	if got := modifyURL("https://example.com/a", "proxy.example", cfg); got != "https://example.com/a" {
		t.Fatalf("非 GitHub 链接应保持不变, 实际 = %q", got)
	}

	if got := modifyURL("https://api.github.com/x", "proxy.example", cfg); got != "https://api.github.com/x" {
		t.Fatalf("RewriteAPI=false 时 api.github.com 应保持不变, 实际 = %q", got)
	}

	rewrite := &config.Config{Shell: config.ShellConfig{RewriteAPI: true}}
	if got := modifyURL("https://api.github.com/x", "proxy.example", rewrite); got != "https://proxy.example/api.github.com/x" {
		t.Fatalf("RewriteAPI=true 时应改写, 实际 = %q", got)
	}
}

func TestProcessLinks_RewritesAndClosesInput(t *testing.T) {
	input := &trackingReadCloser{r: strings.NewReader(
		"curl https://github.com/u/r\n" +
			"wget https://raw.githubusercontent.com/u/r/f\n" +
			"echo https://gist.github.com/g\n" +
			"plain text line\n" +
			"tail https://github.com/no-newline",
	)}
	c := newNestCtx(t)

	reader, _, err := processLinks(input, "proxy.example", &config.Config{}, c)
	if err != nil {
		t.Fatalf("processLinks: %v", err)
	}
	out, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("读取处理结果: %v", err)
	}
	got := string(out)

	for _, want := range []string{
		"https://proxy.example/github.com/u/r",
		"https://proxy.example/raw.githubusercontent.com/u/r/f",
		"https://proxy.example/gist.github.com/g",
		"plain text line",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("处理结果缺少 %q, 实际:\n%s", want, got)
		}
	}
	if strings.Contains(got, "https://github.com/u/r\n") {
		t.Fatalf("GitHub 链接未被改写:\n%s", got)
	}
	// 文件末尾没有换行符的那一行不能丢, 并且其中的链接同样要改写。
	if !strings.Contains(got, "https://proxy.example/github.com/no-newline") {
		t.Fatalf("末尾无换行的行丢失或未改写:\n%s", got)
	}
	if !input.closed {
		t.Fatal("输入流未被关闭")
	}
}

func TestProcessLinks_ReadErrorPropagated(t *testing.T) {
	input := &failingReader{data: []byte("first line\n"), err: errors.New("read boom")}
	c := newNestCtx(t)

	reader, _, err := processLinks(input, "proxy.example", &config.Config{}, c)
	if err != nil {
		t.Fatalf("processLinks: %v", err)
	}
	out, err := io.ReadAll(reader)
	if err == nil {
		t.Fatalf("期望读取错误, 实际读到: %q", string(out))
	}
	if !strings.Contains(err.Error(), "read boom") {
		t.Fatalf("错误信息应包含 read boom, 实际: %v", err)
	}
	if !input.closed {
		t.Fatal("输入流未被关闭")
	}
}
