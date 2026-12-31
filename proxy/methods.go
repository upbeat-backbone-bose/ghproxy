package proxy

import "strings"

// anyMethods 是 touka 的 r.ANY 注册的方法集合。
// /v2/*path 与 /api.github.com/repos/* 用 r.ANY 注册，Allow 头需要与之对应。
const anyMethods = "GET, POST, PUT, DELETE, PATCH, HEAD, OPTIONS"

// AllowedMethodsForPath 返回给定路径所支持的方法列表，用作 405 响应的 Allow 头。
//
// RFC 9110 §15.5.6 要求 405 响应必须带 Allow 头。touka 只在 OPTIONS 请求里写 Allow
// （methodNotAllowedHandler 的 OPTIONS 分支），非 OPTIONS 的 405 走 errorHandle 时不写，
// 因此这里按本仓的路由注册规则镜像一份。
//
// 路由注册分散在 main.go（静态页与代理路径）和 api/api.go（/api/*），
// main 包的测试会用 touka 自己的 OPTIONS 分支给出的 Allow 交叉校验这张表：
// 路由变更后若忘了同步这张表，测试会失败。
func AllowedMethodsForPath(path string) string {
	switch {
	case path == "/" || path == "/script.js" || path == "/style.css" ||
		path == "/bootstrap.min.css" || path == "/bootstrap.bundle.min.js" || path == "/favicon.ico":
		return "GET, HEAD"
	case strings.HasPrefix(path, "/api/"):
		return "GET, HEAD"
	// "/v2" 同时命中精确路由与 "/v2/*path" 通配路由（touka 的 ANY 注册），
	// 因此允许的方法与 ANY 一致。
	case path == "/v2":
		return anyMethods
	case strings.HasPrefix(path, "/v2/"):
		return anyMethods
	case strings.HasPrefix(path, "/api.github.com/repos/"):
		return anyMethods
	case strings.HasPrefix(path, "/raw.githubusercontent.com/"):
		return "GET, HEAD"
	case strings.HasPrefix(path, "/gist.githubusercontent.com/"):
		return "GET, HEAD"
	case strings.HasPrefix(path, "/github.com/"):
		return githubComMethods(path)
	}
	// 未匹配任何路由：404 场景不需要 Allow 头
	return ""
}

// githubComMethods 返回 /github.com/{user}/{repo}/{kind}/... 形态路径支持的方法。
func githubComMethods(path string) string {
	segs := strings.Split(strings.TrimPrefix(path, "/"), "/")
	// segs: github.com / user / repo / kind / ...
	if len(segs) < 4 {
		return ""
	}
	switch segs[3] {
	case "blob", "raw":
		return "GET, HEAD"
	case "git-upload-pack":
		return "GET, POST"
	case "info", "archive", "releases":
		return "GET"
	}
	return ""
}
