package proxy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"ghproxy/config"
	"ghproxy/weakcache"

	"github.com/WJQSERVER-STUDIO/go-utils/limitreader"
	"github.com/go-json-experiment/json"
	"github.com/infinite-iroha/touka"
)

var (
	dockerhubTarget = "registry-1.docker.io"
	ghcrTarget      = "ghcr.io"
)

// cache 用于存储认证令牌, 避免重复获取
var cache *weakcache.Cache[string]

// imageInfo 结构体用于存储镜像的相关信息
type imageInfo struct {
	User  string
	Repo  string
	Image string
}

// InitWeakCache 初始化弱引用缓存
func InitWeakCache() *weakcache.Cache[string] {
	// 使用默认过期时间和容量为100创建一个新的弱引用缓存
	cache = weakcache.NewCache[string](weakcache.DefaultExpiration, 100)
	return cache
}

var (
	authEndpoint = "/"
	passTypeMap  = map[string]struct{}{
		"manifests": {},
		"blobs":     {},
		"tags":      {},
		"index":     {},
	}
)

var (
	builtinRegistryHosts = map[string]struct{}{
		"registry-1.docker.io": {},
		"docker.io":            {},
		"ghcr.io":              {},
	}
	builtinRedirectHosts = map[string]struct{}{
		"production.cloudfront.docker.com":            {},
		"pkg-containers.githubusercontent.com":        {},
		"objects.githubusercontent.com":               {},
		"release-assets.githubusercontent.com":        {},
		"github-registry-files.githubusercontent.com": {},
	}
	builtinAuthRealmHosts = map[string]struct{}{
		"auth.docker.io":       {},
		"ghcr.io":              {},
		"registry-1.docker.io": {},
		"docker.io":            {},
	}
)

// validRegistryHost 校验 registry host[:port] 语法：
// 非空、不含 @ / ? #、不含 ..、仅 [a-z0-9.-] 加可选合法端口。
func validRegistryHost(host string) bool {
	if host == "" || host != strings.TrimSpace(host) {
		return false
	}
	h := strings.ToLower(host)
	if strings.ContainsAny(h, "@/?#") || strings.Contains(h, "..") {
		return false
	}
	hostPart := h
	if i := strings.LastIndexByte(h, ':'); i >= 0 {
		portStr := h[i+1:]
		hostPart = h[:i]
		if portStr == "" {
			return false
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return false
		}
	}
	if hostPart == "" {
		return false
	}
	for _, ch := range hostPart {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '-' {
			continue
		}
		return false
	}
	return true
}

// registryTargetAllowed 判断 Docker registry 目标主机是否在允许范围内：
// 内置 registry ∪ 配置中 host 形态的 docker.target ∪ docker.allowedRegistries。
func registryTargetAllowed(cfg *config.Config, host string) bool {
	if !validRegistryHost(host) {
		return false
	}
	h := strings.ToLower(host)
	if _, ok := builtinRegistryHosts[h]; ok {
		return true
	}
	if cfg == nil {
		return false
	}
	if target := strings.ToLower(strings.TrimSpace(cfg.Docker.Target)); validRegistryHost(target) &&
		(strings.Contains(target, ".") || strings.Contains(target, ":")) && target == h {
		return true
	}
	for _, allowed := range cfg.Docker.AllowedRegistries {
		a := strings.ToLower(strings.TrimSpace(allowed))
		if validRegistryHost(a) && a == h {
			return true
		}
	}
	return false
}

// configuredRegistryTargetHost 返回配置里 host 形态的目标 registry。
func configuredRegistryTargetHost(cfg *config.Config) string {
	if cfg == nil {
		return ""
	}
	target := strings.ToLower(strings.TrimSpace(cfg.Docker.Target))
	switch target {
	case "ghcr":
		return "ghcr.io"
	case "dockerhub":
		return "registry-1.docker.io"
	case "":
		return ""
	default:
		if validRegistryHost(target) && (strings.Contains(target, ".") || strings.Contains(target, ":")) {
			return target
		}
		return ""
	}
}

// dockerRedirectAllowed 校验 registry 302/307 Location 是否允许跟随。
func dockerRedirectAllowed(cfg *config.Config, u *url.URL) bool {
	if u == nil || strings.ToLower(u.Scheme) != "https" || u.User != nil {
		return false
	}
	hostname := strings.ToLower(u.Hostname())
	if hostname == "" {
		return false
	}
	fullHost := strings.ToLower(u.Host)
	port := u.Port()
	if _, ok := builtinRedirectHosts[hostname]; ok {
		return port == "" || port == "443"
	}
	allowedHost := func(entry string) bool {
		e := strings.ToLower(strings.TrimSpace(entry))
		if !validRegistryHost(e) {
			return false
		}
		if strings.Contains(e, ":") {
			return fullHost == e
		}
		return hostname == e && (port == "" || port == "443")
	}
	if cfg != nil {
		for _, allowed := range cfg.Docker.AllowedRegistries {
			if allowedHost(allowed) {
				return true
			}
		}
		if targetHost := configuredRegistryTargetHost(cfg); targetHost != "" {
			if allowedHost(targetHost) {
				return true
			}
		}
	}
	return false
}

// dockerAuthRealmAllowed 校验认证挑战返回的 realm 是否指向允许的认证主机。
func dockerAuthRealmAllowed(cfg *config.Config, u *url.URL) bool {
	if u == nil || strings.ToLower(u.Scheme) != "https" || u.User != nil {
		return false
	}
	hostname := strings.ToLower(u.Hostname())
	if hostname == "" {
		return false
	}
	if _, ok := builtinAuthRealmHosts[hostname]; ok {
		return true
	}
	hostPart := func(entry string) string {
		e := strings.ToLower(strings.TrimSpace(entry))
		if !validRegistryHost(e) {
			return ""
		}
		if i := strings.LastIndexByte(e, ':'); i >= 0 {
			return e[:i]
		}
		return e
	}
	if cfg != nil {
		for _, allowed := range cfg.Docker.AllowedRegistries {
			if h := hostPart(allowed); h != "" && hostname == h {
				return true
			}
		}
		if targetHost := configuredRegistryTargetHost(cfg); targetHost != "" {
			if h := hostPart(targetHost); h != "" && hostname == h {
				return true
			}
		}
	}
	return false
}

// dockerTokenCacheKey 将 registry 纳入缓存键，避免不同 registry 之间复用/投毒 token。
func dockerTokenCacheKey(target string, img *imageInfo) string {
	image := ""
	if img != nil {
		image = img.Image
	}
	return strings.ToLower(target) + "/" + image
}

// 处理路径各种情况
func OciWithImageRouting(cfg *config.Config) touka.HandlerFunc {
	return func(c *touka.Context) {
		if !cfg.Docker.Enabled {
			ErrorPage(c, NewErrorWithStatusLookup(403, "Docker proxy is not enabled"))
			return
		}
		var (
			p1               string
			p2               string
			p3               string
			p4               string
			target           string
			user             string
			repo             string
			extpath          string
			p1IsTarget       bool
			ignorep3         bool
			imageNameForAuth string
			finalreqUrl      string
			iInfo            *imageInfo
		)
		ociPath := c.Param("path")
		if ociPath == authEndpoint {
			emptyJSON := "{}"
			c.Header("Content-Type", "application/json")
			c.Header("Content-Length", fmt.Sprint(len(emptyJSON)))

			c.Header("Docker-Distribution-API-Version", "registry/2.0")

			c.Status(200)
			c.Writer.Write([]byte(emptyJSON))
			return
		}

		// 根据/分割 /:target/:user/:repo/*ext
		ociPath = ociPath[1:]
		i := strings.IndexByte(ociPath, '/')
		if i <= 0 {
			ErrorPage(c, NewErrorWithStatusLookup(404, "Not Found"))
			return
		}
		p1 = ociPath[:i]

		// 开始判断p1是否为target
		if strings.Contains(p1, ".") || strings.Contains(p1, ":") {
			p1IsTarget = true
			if p1 == "docker.io" {
				target = dockerhubTarget
			} else {
				target = p1
			}
		} else {
			switch cfg.Docker.Target {
			case "ghcr":
				target = ghcrTarget
			case "dockerhub":
				target = dockerhubTarget
			case "":
				ErrorPage(c, NewErrorWithStatusLookup(500, "Default Docker Target is not configured in config file"))
				return
			default:
				target = cfg.Docker.Target
			}
		}

		if !registryTargetAllowed(cfg, target) {
			ErrorPage(c, NewErrorWithStatusLookup(403, "Docker registry target not allowed"))
			return
		}

		ociPath = ociPath[i+1:]
		i = strings.IndexByte(ociPath, '/')
		if i <= 0 {
			ErrorPage(c, NewErrorWithStatusLookup(404, "Not Found"))
			return
		}
		p2 = ociPath[:i]
		ociPath = ociPath[i+1:]

		// 若p2和passTypeMap匹配
		if !p1IsTarget {
			if _, ok := passTypeMap[p2]; ok {
				ignorep3 = true
				switch cfg.Docker.Target {
				case "ghcr":
					target = ghcrTarget
				case "dockerhub":
					target = dockerhubTarget
				case "":
					ErrorPage(c, NewErrorWithStatusLookup(500, "Default Docker Target is not configured in config file"))
					return
				default:
					target = cfg.Docker.Target
				}
				user = "library"
				repo = p1
				extpath = "/" + p2 + "/" + ociPath
			}
		}

		if !ignorep3 {
			i = strings.IndexByte(ociPath, '/')
			if i <= 0 {
				ErrorPage(c, NewErrorWithStatusLookup(404, "Not Found"))
				return
			}
			p3 = ociPath[:i]

			ociPath = ociPath[i+1:]
			p4 = ociPath

			if p1IsTarget {
				if _, ok := passTypeMap[p3]; ok {
					user = "library"
					repo = p2
					extpath = "/" + p3 + "/" + p4
				} else {
					user = p2
					repo = p3
					extpath = "/" + p4
				}
			} else {
				switch cfg.Docker.Target {
				case "ghcr":
					target = ghcrTarget
				case "dockerhub":
					target = dockerhubTarget
				case "":
					ErrorPage(c, NewErrorWithStatusLookup(500, "Default Docker Target is not configured in config file"))
					return
				default:
					target = cfg.Docker.Target
				}
				user = p1
				repo = p2
				extpath = "/" + p3 + "/" + p4
			}
		}

		imageNameForAuth = user + "/" + repo
		finalreqUrl = "https://" + target + "/v2/" + imageNameForAuth + extpath
		if query := c.GetReqQueryString(); query != "" {
			finalreqUrl += "?" + query
		}
		finalreqUrl = stripProxyAuthQuery(finalreqUrl, cfg)

		iInfo = &imageInfo{
			User:  user,
			Repo:  repo,
			Image: imageNameForAuth,
		}

		requestPath := c.GetRequestURIPath()
		if listCheck(cfg, c, "oci", user, repo, requestPath) {
			return
		}
		if authCheck(c, cfg, "oci", requestPath) {
			return
		}

		GhcrRequest(c.Request.Context(), c, finalreqUrl, iInfo, cfg, target)
	}
}

// GhcrRequest 执行对Docker注册表的HTTP请求, 处理认证和重定向
func GhcrRequest(ctx context.Context, c *touka.Context, u string, image *imageInfo, cfg *config.Config, target string) {
	var (
		method string
		req    *http.Request
		resp   *http.Response
		err    error
	)

	method = c.Request.Method
	ghcrclient := c.GetHTTPC()
	bodyByte, err := c.GetReqBodyFull()
	if err != nil {
		if errors.Is(err, touka.ErrBodyTooLarge) {
			ErrorPage(c, NewErrorWithStatusLookup(413, "Request body too large"))
			return
		}
		HandleError(c, fmt.Sprintf("Failed to read request body: %v", err))
		return
	}

	// 构建初始请求
	rb := ghcrclient.NewRequestBuilder(method, u)
	rb.NoDefaultHeaders()                 // 不使用默认头部, 以便完全控制
	rb.SetBody(bytes.NewBuffer(bodyByte)) // 设置请求体
	rb.WithContext(ctx)                   // 设置请求上下文

	req, err = rb.Build()
	if err != nil {
		HandleError(c, fmt.Sprintf("Failed to create request: %v", err))
		return
	}

	// 复制客户端请求的头部到代理请求
	copyHeader(c.Request.Header, req.Header)
	stripProxyAuthHeader(cfg, req.Header)

	// 确保 Accept 头部被正确设置
	if acceptHeader, ok := c.Request.Header["Accept"]; ok {
		req.Header["Accept"] = acceptHeader
	}

	// 设置 Host 头部为上游目标
	req.Header.Set("Host", target)

	// 尝试从缓存中获取并使用认证令牌
	if image != nil && image.Image != "" {
		token, exist := cache.Get(dockerTokenCacheKey(target, image))
		if exist {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}

	// 发送初始请求
	resp, err = ghcrclient.Do(req)
	if err != nil {
		HandleError(c, fmt.Sprintf("Failed to send request: %v", err))
		return
	}

	// 处理 401 Unauthorized 或 404 Not Found 响应, 尝试重新认证并重试
	if resp.StatusCode == 401 || resp.StatusCode == 404 {
		// 对于 /v2/ 的请求不进行重试, 因为它通常用于发现认证端点
		shouldRetry := string(c.GetRequestURIPath()) != "/v2/"
		originalStatusCode := resp.StatusCode
		c.Debugf("Initial request failed with status %d. Retry eligibility: %t", originalStatusCode, shouldRetry)

		if shouldRetry {
			if image == nil || image.Image == "" {
				_ = resp.Body.Close() // 终止流程, 关闭当前响应体
				ErrorPage(c, NewErrorWithStatusLookup(originalStatusCode, "Unauthorized"))
				return
			}
			// 获取新的认证令牌
			token := ChallengeReq(target, image, ctx, c, cfg)

			if token != "" {
				c.Debugf("Successfully obtained auth token. Retrying request.")
				_ = resp.Body.Close() // 在发起重试请求前, 关闭旧的响应体

				// 更新kv
				c.Debugf("Update Cache Token: %s", token)
				cache.Put(dockerTokenCacheKey(target, image), token)

				// 重新构建并发送请求
				rb_retry := ghcrclient.NewRequestBuilder(method, u)
				rb_retry.NoDefaultHeaders()
				rb_retry.SetBody(bytes.NewBuffer(bodyByte))
				rb_retry.WithContext(ctx)

				req_retry, err_retry := rb_retry.Build()
				if err_retry != nil {
					HandleError(c, fmt.Sprintf("Failed to create retry request: %v", err_retry))
					return
				}

				copyHeader(c.Request.Header, req_retry.Header) // 复制原始头部
				stripProxyAuthHeader(cfg, req_retry.Header)
				if acceptHeader, ok := c.Request.Header["Accept"]; ok {
					req_retry.Header["Accept"] = acceptHeader
				}

				req_retry.Header.Set("Host", target)                   // 设置 Host 头部
				req_retry.Header.Set("Authorization", "Bearer "+token) // 使用新令牌

				c.Debugf("Executing retry request. Method: %s, URL: %s", req_retry.Method, req_retry.URL.String())

				resp_retry, err_retry := ghcrclient.Do(req_retry)
				if err_retry != nil {
					HandleError(c, fmt.Sprintf("Failed to send retry request: %v", err_retry))
					return
				}
				c.Debugf("Retry request completed with status code: %d", resp_retry.StatusCode)
				resp = resp_retry // 更新响应为重试后的响应
			} else {
				c.Warnf("Failed to obtain auth token. Cannot retry.")
				// 获取令牌失败, 将继续处理原始的401/404响应, 其响应体仍然打开
			}
		}
	}

	// 透明地处理 302 Found 或 307 Temporary Redirect 重定向
	if resp.StatusCode == http.StatusFound || resp.StatusCode == http.StatusTemporaryRedirect {
		location := resp.Header.Get("Location")
		if location == "" {
			_ = resp.Body.Close() // 终止流程, 关闭当前响应体
			HandleError(c, "Redirect response missing Location header")
			return
		}

		redirectURL, err := url.Parse(location)
		if err != nil {
			_ = resp.Body.Close() // 终止流程, 关闭当前响应体
			HandleError(c, fmt.Sprintf("Failed to parse redirect location: %v", err))
			return
		}

		// 如果 Location 是相对路径, 则根据原始请求的 URL 解析为绝对路径
		if !redirectURL.IsAbs() {
			originalURL := resp.Request.URL
			redirectURL = originalURL.ResolveReference(redirectURL)
			c.Debugf("Resolved relative redirect to absolute URL: %s", redirectURL.String())
		}

		if !dockerRedirectAllowed(cfg, redirectURL) {
			_ = resp.Body.Close()
			ErrorPage(c, NewErrorWithStatusLookup(403, "Registry redirect not allowed"))
			return
		}

		c.Debugf("Handling redirect. Status: %d, Final Location: %s", resp.StatusCode, redirectURL.String())
		_ = resp.Body.Close() // 明确关闭重定向响应的响应体, 因为我们将发起新请求

		// 创建并发送重定向请求, 通常使用 GET 方法
		redirectReq, err := http.NewRequestWithContext(ctx, "GET", redirectURL.String(), nil)
		if err != nil {
			HandleError(c, fmt.Sprintf("Failed to create redirect request: %v", err))
			return
		}
		redirectReq.Header.Set("User-Agent", c.Request.UserAgent()) // 复制 User-Agent

		c.Debugf("Executing redirect request to: %s", redirectURL.String())
		redirectResp, err := ghcrclient.Do(redirectReq)
		if err != nil {
			HandleError(c, fmt.Sprintf("Failed to execute redirect request to %s: %v", redirectURL.String(), err))
			return
		}
		c.Debugf("Redirect request to %s completed with status %d", redirectURL.String(), redirectResp.StatusCode)
		resp = redirectResp // 更新响应为重定向后的响应
	}

	// 如果最终响应是 404, 则读取响应体并返回自定义错误页面
	if resp.StatusCode == 404 {
		defer resp.Body.Close() // 使用defer确保在函数返回前关闭响应体
		bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if err != nil {
			c.Warnf("Failed to read upstream 404 response body: %v", err)
		} else {
			c.Warnf("Upstream 404 response body: %s", string(bodyBytes))
		}
		ErrorPage(c, NewErrorWithStatusLookup(404, "Page Not Found (From Upstream)"))
		return
	}

	var (
		bodySize      int
		contentLength string
		sizelimit     int
	)

	// 获取配置中的大小限制并转换单位 (MB -> Byte)
	sizelimit = cfg.Server.SizeLimit * 1024 * 1024
	contentLength = resp.Header.Get("Content-Length")
	if contentLength != "" {
		var err error
		bodySize, err = strconv.Atoi(contentLength)
		if err != nil {
			c.Warnf("%s %s %s %s %s Content-Length header is not a valid integer: %v", c.ClientIP(), c.Request.Method, c.Request.URL.Path, c.UserAgent(), c.Request.Proto, err)
			bodySize = -1 // 无法解析则设置为 -1
		}
		// 如果内容大小超出限制, 返回 301 重定向到原始上游URL
		if err == nil && bodySize > sizelimit {
			finalURL := resp.Request.URL.String()
			_ = resp.Body.Close() // 明确关闭响应体, 因为我们将重定向而不是流式传输
			c.Redirect(301, finalURL)
			c.Warnf("%s %s %s %s %s Final-URL: %s Size-Limit-Exceeded: %d", c.ClientIP(), c.Request.Method, c.Request.URL.Path, c.UserAgent(), c.Request.Proto, finalURL, bodySize)
			return
		}
	}

	// 将上游响应头部复制到客户端响应
	c.SetHeaders(resp.Header)
	// 设置客户端响应状态码
	c.Status(resp.StatusCode)

	bodyReader := resp.Body

	// 如果启用了带宽限制, 则使用限速读取器
	if cfg.RateLimit.BandwidthLimit.Enabled {
		bodyReader = limitreader.NewRateLimitedReader(bodyReader, bandwidthLimit, int(bandwidthBurst), ctx)
	}
	// 复制是同步的（WriteStream 内部即 iox.Copy），复制结束后关闭上游响应体，
	// 否则连接不会被回收到连接池。
	defer bodyReader.Close()

	// 复制失败必须记日志：WriteStream 的错误只进 Context.Errors，
	// 而引擎只在错误页路径才输出它，正常转发里等于静默丢失。
	prefix := streamLogPrefix(c, u)

	// 根据 Content-Length 设置响应体流（与 SetBodyStream 的语义保持一致：
	// 长度已知则显式写出，非法或未知则删除该头改用 chunked）。
	if contentLength != "" {
		if bodySize >= 0 {
			c.SetHeader("Content-Length", strconv.Itoa(bodySize))
		} else {
			c.DelHeader("Content-Length")
		}
		written, err := c.WriteStream(bodyReader)
		logStreamError(c, prefix, written, err)
		return
	}
	c.DelHeader("Content-Length")
	written, err := c.WriteStream(bodyReader)
	logStreamError(c, prefix, written, err)
}

// AuthToken 用于解析认证响应中的令牌
type AuthToken struct {
	Token string `json:"token"`
}

// ChallengeReq 执行认证挑战流程, 获取新的认证令牌
func ChallengeReq(target string, image *imageInfo, ctx context.Context, c *touka.Context, cfg *config.Config) (token string) {
	var resp401 *http.Response
	var req401 *http.Request
	var err error
	ghcrclient := c.GetHTTPC()

	// 对 /v2/ 端点发送 GET 请求以触发认证挑战
	rb401 := ghcrclient.NewRequestBuilder("GET", "https://"+target+"/v2/")
	rb401.NoDefaultHeaders()
	rb401.WithContext(ctx)
	req401, err = rb401.Build()
	if err != nil {
		HandleError(c, fmt.Sprintf("Failed to create request: %v", err))
		return
	}
	req401.Header.Set("Host", target) // 设置 Host 头部

	resp401, err = ghcrclient.Do(req401)
	if err != nil {
		HandleError(c, fmt.Sprintf("Failed to send request: %v", err))
		return
	}
	defer resp401.Body.Close() // 确保响应体关闭

	// 解析 Www-Authenticate 头部, 获取认证领域和参数
	bearer, err := parseBearerWWWAuthenticateHeader(resp401.Header.Get("Www-Authenticate"))
	if err != nil {
		c.Errorf("Failed to parse Www-Authenticate header: %v", err)
		return
	}

	realmURL, err := url.Parse(bearer.Realm)
	if err != nil {
		c.Errorf("Failed to parse auth realm: %v", err)
		return
	}
	if !dockerAuthRealmAllowed(cfg, realmURL) {
		c.Errorf("Auth realm not allowed: %s", bearer.Realm)
		return
	}

	// 构建认证范围 (scope), 通常是 repository:<image_name>:pull
	scope := fmt.Sprintf("repository:%s:pull", image.Image)

	// 使用解析到的 Realm 和 Service, 以及 scope 请求认证令牌
	getAuthRB := ghcrclient.NewRequestBuilder("GET", realmURL.String()).
		NoDefaultHeaders().
		WithContext(ctx).
		SetHeader("Host", bearer.Service).
		AddQueryParam("service", bearer.Service).
		AddQueryParam("scope", scope)

	getAuthReq, err := getAuthRB.Build()
	if err != nil {
		c.Errorf("Failed to create request: %v", err)
		return
	}

	authResp, err := ghcrclient.Do(getAuthReq)
	if err != nil {
		c.Errorf("Failed to send request: %v", err)
		return
	}
	defer authResp.Body.Close() // 确保响应体关闭

	// 读取认证响应体
	bodyBytes, err := io.ReadAll(io.LimitReader(authResp.Body, 64*1024))
	if err != nil {
		c.Errorf("Failed to read auth response body: %v", err)
		return
	}

	// 解码 JSON 响应以获取令牌
	var authToken AuthToken
	err = json.Unmarshal(bodyBytes, &authToken)
	if err != nil {
		c.Errorf("Failed to decode auth response body: %v", err)
		return
	}
	token = authToken.Token // 提取令牌

	return token
}
