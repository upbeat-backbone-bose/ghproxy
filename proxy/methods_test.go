package proxy

import "testing"

// TestAllowedMethodsForPath 固化 405 响应的 Allow 方法表。
//
// 真实路由表由 main 包的 TestAllowHeaderMatchesRouter 用 touka 的 OPTIONS
// 分支交叉校验；这里的用例补充说明各条规则的意图与边界。
func TestAllowedMethodsForPath(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		// 静态页（GET + HEAD）
		{"/", "GET, HEAD"},
		{"/script.js", "GET, HEAD"},
		{"/style.css", "GET, HEAD"},
		{"/bootstrap.min.css", "GET, HEAD"},
		{"/bootstrap.bundle.min.js", "GET, HEAD"},
		{"/favicon.ico", "GET, HEAD"},

		// /api/*（GET + HEAD）
		{"/api/version", "GET, HEAD"},
		{"/api/healthcheck", "GET, HEAD"},
		{"/api/oci_proxy/status", "GET, HEAD"},

		// OCI 与 GitHub API 用 r.ANY 注册
		// "/v2" 同时命中精确路由与 "/v2/*path" 通配路由，允许方法与 ANY 一致
		{"/v2", anyMethods},
		{"/v2/library/alpine/manifests/latest", anyMethods},
		{"/api.github.com/repos/u/r/issues", anyMethods},

		// 资源路径（GET + HEAD）
		{"/raw.githubusercontent.com/u/r/main/VERSION", "GET, HEAD"},
		{"/gist.githubusercontent.com/u/abc", "GET, HEAD"},
		{"/github.com/u/r/blob/main/x", "GET, HEAD"},
		{"/github.com/u/r/raw/main/x", "GET, HEAD"},

		// 暂不支持 HEAD 的路径
		{"/github.com/u/r/info/refs", "GET"},
		{"/github.com/u/r/archive/main.tar.gz", "GET"},
		{"/github.com/u/r/releases/download/v1/a.tar.gz", "GET"},
		{"/github.com/u/r/git-upload-pack", "GET, POST"},

		// 未命中任何路由：404 场景不需要 Allow 头
		{"/nope", ""},
		{"/", "GET, HEAD"},
	}

	for _, tc := range cases {
		if got := AllowedMethodsForPath(tc.path); got != tc.want {
			t.Errorf("AllowedMethodsForPath(%q) = %q, 期望 %q", tc.path, got, tc.want)
		}
	}
}
