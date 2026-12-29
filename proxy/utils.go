package proxy

import (
	"fmt"
	"ghproxy/auth"
	"ghproxy/config"
	"net/http"
	"net/url"
	"strings"

	"github.com/infinite-iroha/touka"
)

// proxyAuthQueryKey 返回参数鉴权使用的查询参数名。
func proxyAuthQueryKey(cfg *config.Config) string {
	if cfg != nil && cfg.Auth.Key != "" {
		return cfg.Auth.Key
	}
	return "auth_token"
}

// proxyAuthHeaderName 返回 header 鉴权使用的请求头名。
func proxyAuthHeaderName(cfg *config.Config) string {
	if cfg != nil && cfg.Auth.Key != "" {
		return cfg.Auth.Key
	}
	return "GH-Auth"
}

// stripProxyAuthQuery 从外发上游 URL 中删除代理自身的鉴权查询参数。
// 仅在参数鉴权启用时生效。
func stripProxyAuthQuery(rawURL string, cfg *config.Config) string {
	if cfg == nil || !cfg.Auth.Enabled || cfg.Auth.Method != "parameters" {
		return rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	q := u.Query()
	key := proxyAuthQueryKey(cfg)
	if q.Has(key) {
		q.Del(key)
		u.RawQuery = q.Encode()
		return u.String()
	}
	return rawURL
}

// stripProxyAuthHeader 从外发上游请求头中删除代理自身的鉴权头。
// 仅在 header 鉴权启用时生效。
func stripProxyAuthHeader(cfg *config.Config, h http.Header) {
	if cfg == nil || h == nil || !cfg.Auth.Enabled || cfg.Auth.Method != "header" {
		return
	}
	h.Del(proxyAuthHeaderName(cfg))
}

// upstreamRouteHosts 是允许作为上游目标的 GitHub 域名白名单。
// 上游 URL 只能由解码后的请求路径按这份白名单构造。
var upstreamRouteHosts = map[string]struct{}{
	"github.com":                 {},
	"raw.githubusercontent.com":  {},
	"api.github.com":             {},
	"gist.githubusercontent.com": {},
	"gist.github.com":            {},
}

// upstreamRedirectHosts 是允许内部跟随的 GitHub 重定向目标域名白名单。
var upstreamRedirectHosts = map[string]struct{}{
	"github.com":                            {},
	"raw.githubusercontent.com":             {},
	"gist.github.com":                       {},
	"gist.githubusercontent.com":            {},
	"api.github.com":                        {},
	"codeload.github.com":                   {},
	"objects.githubusercontent.com":         {},
	"release-assets.githubusercontent.com":  {},
	"github-releases.githubusercontent.com": {},
}

// upstreamURLFromPath 仅根据解码后的 URL 路径构造上游地址。
// 路径形如 /github.com/u/r/raw/main/f，第一段必须是白名单内的上游域名。
func upstreamURLFromPath(urlPath, rawQuery string) (*url.URL, error) {
	p := strings.TrimPrefix(urlPath, "/")
	host, rest, found := strings.Cut(p, "/")
	if !found || host == "" {
		return nil, fmt.Errorf("invalid upstream path: %q", urlPath)
	}
	host = strings.ToLower(host)
	if _, ok := upstreamRouteHosts[host]; !ok {
		return nil, fmt.Errorf("upstream host not allowed: %q", host)
	}
	return &url.URL{
		Scheme:   "https",
		Host:     host,
		Path:     "/" + rest,
		RawQuery: rawQuery,
	}, nil
}

// blobUpstreamURL 根据路由参数构造 raw.githubusercontent.com 上游地址。
// 不对整串做 Replace，避免 user 段为 "blob" 时被错误替换。
func blobUpstreamURL(user, repo, filepath, rawQuery string) (*url.URL, error) {
	if user == "" || repo == "" {
		return nil, fmt.Errorf("invalid blob path: missing user or repo")
	}
	return &url.URL{
		Scheme:   "https",
		Host:     "raw.githubusercontent.com",
		Path:     "/" + user + "/" + repo + "/" + strings.TrimPrefix(filepath, "/"),
		RawQuery: rawQuery,
	}, nil
}

// allowedUpstreamRedirect 校验上游重定向 Location 是否指向允许的 GitHub 域名。
func allowedUpstreamRedirect(base *url.URL, location string) (*url.URL, error) {
	if location == "" {
		return nil, fmt.Errorf("empty redirect location")
	}
	if base == nil {
		base = &url.URL{}
	}
	u, err := base.Parse(location)
	if err != nil {
		return nil, fmt.Errorf("invalid redirect location: %w", err)
	}
	if strings.ToLower(u.Scheme) != "https" {
		return nil, fmt.Errorf("redirect scheme not allowed: %q", u.Scheme)
	}
	host := strings.ToLower(u.Hostname())
	if _, ok := upstreamRedirectHosts[host]; !ok {
		return nil, fmt.Errorf("redirect host not allowed: %q", host)
	}
	if port := u.Port(); port != "" && port != "443" {
		return nil, fmt.Errorf("redirect port not allowed: %q", port)
	}
	if u.User != nil {
		return nil, fmt.Errorf("redirect userinfo not allowed")
	}
	return u, nil
}

// listCheckBypassed 判断当前请求是否应跳过名单检查。
// 仅 api matcher 且两个开关都打开时才跳过，其它 matcher 一律不跳过。
func listCheckBypassed(cfg *config.Config, matcher string) bool {
	return matcher == "api" && cfg.Auth.ForceAllowApi && cfg.Auth.ForceAllowApiPassList
}

func listCheck(cfg *config.Config, c *touka.Context, matcher string, user string, repo string, rawPath string) bool {
	if listCheckBypassed(cfg, matcher) {
		return false
	}
	// 白名单检查
	if cfg.Whitelist.Enabled {
		whitelist := auth.CheckWhitelist(user, repo)
		if !whitelist {
			ErrorPage(c, NewErrorWithStatusLookup(403, fmt.Sprintf("Whitelist Blocked repo: %s/%s", user, repo)))
			c.Infof("%s %s %s %s %s Whitelist Blocked repo: %s/%s", c.ClientIP(), c.Request.Method, c.Request.URL.Path, c.UserAgent(), c.Request.Proto, user, repo)
			return true
		}
	}

	// 黑名单检查
	if cfg.Blacklist.Enabled {
		blacklist := auth.CheckBlacklist(user, repo)
		if blacklist {
			ErrorPage(c, NewErrorWithStatusLookup(403, fmt.Sprintf("Blacklist Blocked repo: %s/%s", user, repo)))
			c.Infof("%s %s %s %s %s Blacklist Blocked repo: %s/%s", c.ClientIP(), c.Request.Method, c.Request.URL.Path, c.UserAgent(), c.Request.Proto, user, repo)
			return true
		}
	}

	return false
}

// 鉴权
func authCheck(c *touka.Context, cfg *config.Config, matcher string, rawPath string) bool {
	var err error

	if matcher == "api" && !cfg.Auth.ForceAllowApi {
		if cfg.Auth.Method != "header" || !cfg.Auth.Enabled {
			ErrorPage(c, NewErrorWithStatusLookup(403, "Github API Req without AuthHeader is Not Allowed"))
			c.Infof("%s %s %s AuthHeader Unavailable", c.ClientIP(), c.Request.Method, c.Request.URL.Path)
			return true
		}
	}

	// 鉴权
	if cfg.Auth.Enabled {
		var authcheck bool
		authcheck, err = auth.AuthHandler(c, cfg)
		if !authcheck {
			ErrorPage(c, NewErrorWithStatusLookup(401, fmt.Sprintf("Unauthorized: %v", err)))
			c.Infof("%s %s %s %s %s Auth-Error: %v", c.ClientIP(), c.Request.Method, c.Request.URL.Path, c.UserAgent(), c.Request.Proto, err)
			return true
		}
	}

	return false
}
