package proxy

import (
	"fmt"
	"ghproxy/config"
	"net/url"

	"github.com/infinite-iroha/touka"
)

func RoutingHandler(cfg *config.Config) touka.HandlerFunc {
	return func(c *touka.Context) {
		var (
			user string
			repo string
		)

		user = c.Param("user")
		repo = c.Param("repo")
		matcher, exists := c.GetString("matcher")
		if !exists {
			ErrorPage(c, NewErrorWithStatusLookup(500, "Matcher Not Found in Context"))
			c.Errorf("Matcher Not Found in Context Path: %s", c.GetRequestURIPath())
			return
		}

		ctx := c.Request.Context()
		requestPath := c.Request.URL.Path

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
			upstreamURL, err = blobUpstreamURL(user, repo, c.Param("filepath"), c.Request.URL.RawQuery)
			if err == nil {
				matcher = "raw"
			}
		} else {
			upstreamURL, err = upstreamURLFromPath(requestPath, c.Request.URL.RawQuery)
		}
		if err != nil {
			ErrorPage(c, NewErrorWithStatusLookup(400, fmt.Sprintf("Invalid upstream URL: %v", err)))
			c.Warnf("%s %s %s %s %s Invalid upstream URL: %v", c.ClientIP(), c.Request.Method, c.Request.URL.Path, c.UserAgent(), c.Request.Proto, err)
			return
		}

		rawPath := stripProxyAuthQuery(upstreamURL.String(), cfg)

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
