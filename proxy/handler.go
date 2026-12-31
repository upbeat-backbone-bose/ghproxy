package proxy

import (
	"fmt"
	"ghproxy/config"
	"net/url"
	"strings"

	"github.com/infinite-iroha/touka"
)

// normalizeNoRoutePath 归一化 NoRoute 收到的请求路径：
// 去掉前导斜杠、可选 scheme 前缀与多余斜杠。
func normalizeNoRoutePath(urlPath string) string {
	p := strings.TrimLeft(urlPath, "/")
	lower := strings.ToLower(p)
	switch {
	case strings.HasPrefix(lower, "https:"):
		p = p[len("https:"):]
	case strings.HasPrefix(lower, "http:"):
		p = p[len("http:"):]
	}
	return strings.TrimLeft(p, "/")
}

func NoRouteHandler(cfg *config.Config) touka.HandlerFunc {
	return func(c *touka.Context) {
		var ctx = c.Request.Context()

		// 响应已经开始（405 / OPTIONS 等由前面的处理器写过）时不再处理：
		// 否则会记出一条与真实原因无关的 "Invalid URL" 警告。
		if c.Writer.Written() {
			return
		}

		requestPath := c.Request.URL.Path
		p := normalizeNoRoutePath(requestPath)
		if p == "" {
			c.Warnf("%s %s %s %s %s Invalid URL", c.ClientIP(), c.Request.Method, c.Request.URL.Path, c.UserAgent(), c.Request.Proto)
			ErrorPage(c, NewErrorWithStatusLookup(400, fmt.Sprintf("Invalid URL Format: %s", c.Request.URL.Path)))
			return
		}

		rawPath := "https://" + p

		var (
			user    string
			repo    string
			matcher string
		)

		var matcherErr *GHProxyErrors
		user, repo, matcher, matcherErr = Matcher(rawPath, cfg)
		if matcherErr != nil {
			ErrorPage(c, matcherErr)
			return
		}

		if listCheck(cfg, c, matcher, user, repo, requestPath) {
			return
		}

		if authCheck(c, cfg, matcher, requestPath) {
			return
		}

		var (
			upstreamURL *url.URL
			err         error
		)
		if matcher == "blob" {
			prefix := "/github.com/" + user + "/" + repo + "/blob/"
			if strings.HasPrefix("/"+p, prefix) {
				filepath := strings.TrimPrefix("/"+p, prefix)
				upstreamURL, err = blobUpstreamURL(user, repo, filepath, c.Request.URL.RawQuery)
			} else {
				err = fmt.Errorf("invalid blob path")
			}
			if err == nil {
				matcher = "raw"
			}
		} else {
			upstreamURL, err = upstreamURLFromPath("/"+p, c.Request.URL.RawQuery)
		}
		if err != nil {
			ErrorPage(c, NewErrorWithStatusLookup(400, fmt.Sprintf("Invalid upstream URL: %v", err)))
			c.Warnf("%s %s %s %s %s Invalid upstream URL: %v", c.ClientIP(), c.Request.Method, c.Request.URL.Path, c.UserAgent(), c.Request.Proto, err)
			return
		}

		rawPath = stripProxyAuthQuery(upstreamURL.String(), cfg)

		switch matcher {
		case "releases", "blob", "raw", "gist", "api":
			ChunkedProxyRequest(ctx, c, rawPath, cfg, matcher)
		case "clone":
			GitReq(ctx, c, rawPath, cfg, "git")
		default:
			ErrorPage(c, NewErrorWithStatusLookup(500, "Matched But Not Matched"))
			c.Errorf("Matched But Not Matched Path: %s rawPath: %s matcher: %s", c.GetRequestURIPath(), c.Request.URL.Path, matcher)
			return
		}
	}
}
