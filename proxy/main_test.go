package proxy

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain 在任何测试执行前初始化错误页模板文件系统。
//
// proxy 包的 parsedTemplateOnce 只解析一次模板（error.go 的 getParsedTemplate），
// 若 errPagesFs 未初始化或内容不对，所有 ErrorPage 断言都会退化到 JSON 分支。
// 因此这里用临时目录构造一个 pages/err/page.tmpl 并提前注册。
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ghproxy-errpages-")
	if err != nil {
		panic(err)
	}
	errDir := filepath.Join(dir, "pages", "err")
	if err := os.MkdirAll(errDir, 0o755); err != nil {
		panic(err)
	}
	tmpl := "{{.StatusCode}}|{{.StatusDesc}}|{{.StatusText}}|{{.HelpInfo}}|{{.ErrorMessage}}"
	if err := os.WriteFile(filepath.Join(errDir, "page.tmpl"), []byte(tmpl), 0o644); err != nil {
		panic(err)
	}
	if err := InitErrPagesFS(os.DirFS(dir)); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
