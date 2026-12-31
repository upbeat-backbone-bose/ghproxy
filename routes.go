package main

import (
	"ghproxy/config"
	"ghproxy/proxy"
	"net/http"
	"strings"

	"github.com/fenthope/bauth"
	"github.com/infinite-iroha/touka"
)

// registerProxyRoutes 注册代理相关的路由。
//
// 抽出成独立函数是为了让测试能复用真实路由表：
// HEAD 支持（RFC 9110 §9.1：支持 GET 的资源应当支持 HEAD）与
// 405 响应的 Allow 头（§15.5.6）都必须以真实注册方式为准。
//
// HEAD 的取舍：
//   - 静态页与 /api/* 支持 HEAD；
//   - blob / raw / raw.githubusercontent.com / gist 这类资源路径支持 HEAD
//     （上游支持 HEAD，处理器本身就把方法透传给上游，见 proxy/chunkreq.go）；
//   - releases / archive 资产路径与 git 协议路径（info/refs、git-upload-pack）
//     暂不支持 HEAD：前者上游对 HEAD 的支持不一致，后者 HEAD 没有语义。
func registerProxyRoutes(cfg *config.Config, r *touka.Engine) {
	r.HandleFunc([]string{"GET"}, "/github.com/:user/:repo/releases/*filepath", func(c *touka.Context) {
		// 规范化路径: 移除前导斜杠, 简化后续处理
		filepath := c.Param("filepath")
		if len(filepath) > 0 && filepath[0] == '/' {
			filepath = filepath[1:]
		}

		isValidDownload := false

		// 检查两种合法的下载链接格式
		// 情况 A: "download/..."
		if strings.HasPrefix(filepath, "download/") {
			isValidDownload = true
		} else {
			// 情况 B: ":tag/download/..."
			slashIndex := strings.IndexByte(filepath, '/')
			// 确保 tag 部分存在 (slashIndex > 0)
			if slashIndex > 0 {
				pathAfterTag := filepath[slashIndex+1:]
				if strings.HasPrefix(pathAfterTag, "download/") {
					isValidDownload = true
				}
			}
		}

		// 根据匹配结果执行最终操作
		if isValidDownload {
			c.Set("matcher", "releases")
			proxy.RoutingHandler(cfg)(c)
		} else {
			// 任何不符合下载链接格式的 'releases' 路径都被视为浏览页面并拒绝
			proxy.ErrorPage(c, proxy.NewErrorWithStatusLookup(400, "unsupported releases page, only download links are allowed"))
			return
		}
	})

	r.HandleFunc([]string{"GET"}, "/github.com/:user/:repo/archive/*filepath", func(c *touka.Context) {
		c.Set("matcher", "releases")
		proxy.RoutingHandler(cfg)(c)
	})

	r.HandleFunc([]string{"GET", "HEAD"}, "/github.com/:user/:repo/blob/*filepath", func(c *touka.Context) {
		c.Set("matcher", "blob")
		proxy.RoutingHandler(cfg)(c)
	})

	r.HandleFunc([]string{"GET", "HEAD"}, "/github.com/:user/:repo/raw/*filepath", func(c *touka.Context) {
		c.Set("matcher", "raw")
		proxy.RoutingHandler(cfg)(c)
	})

	r.HandleFunc([]string{"GET"}, "/github.com/:user/:repo/info/*filepath", func(c *touka.Context) {
		c.Set("matcher", "clone")
		proxy.RoutingHandler(cfg)(c)
	})
	r.HandleFunc([]string{"GET"}, "/github.com/:user/:repo/git-upload-pack", func(c *touka.Context) {
		c.Set("matcher", "clone")
		proxy.RoutingHandler(cfg)(c)
	})
	r.HandleFunc([]string{"POST"}, "/github.com/:user/:repo/git-upload-pack", func(c *touka.Context) {
		c.Set("matcher", "clone")
		proxy.RoutingHandler(cfg)(c)
	})

	r.HandleFunc([]string{"GET", "HEAD"}, "/raw.githubusercontent.com/:user/:repo/*filepath", func(c *touka.Context) {
		c.Set("matcher", "raw")
		proxy.RoutingHandler(cfg)(c)
	})

	r.HandleFunc([]string{"GET", "HEAD"}, "/gist.githubusercontent.com/:user/*filepath", func(c *touka.Context) {
		c.Set("matcher", "gist")
		proxy.NoRouteHandler(cfg)(c)
	})

	r.ANY("/api.github.com/repos/:user/:repo/*filepath", func(c *touka.Context) {
		c.Set("matcher", "api")
		proxy.RoutingHandler(cfg)(c)
	})

	r.ANY("/v2/*path",
		r.UseIf(cfg.Docker.Auth, func() touka.HandlerFunc {
			return bauth.BasicAuthForStatic(cfg.Docker.Credentials, "GHProxy Docker Proxy")
		}),
		proxy.OciWithImageRouting(cfg),
	)

	r.HandleFunc([]string{"GET", "HEAD"}, "/v2", func(c *touka.Context) {
		// 重定向到 /v2/
		c.Redirect(http.StatusMovedPermanently, "/v2/")
	})

	r.NoRoute(func(c *touka.Context) {
		proxy.NoRouteHandler(cfg)(c)
	})
}
