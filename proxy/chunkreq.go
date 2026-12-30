package proxy

import (
	"context"
	"fmt"
	"ghproxy/config"
	"io"
	"net/http"
	"net/url"
	"strconv"

	"github.com/WJQSERVER-STUDIO/go-utils/limitreader"
	"github.com/infinite-iroha/touka"
)

const maxUpstreamRedirects = 5

func ChunkedProxyRequest(ctx context.Context, c *touka.Context, u string, cfg *config.Config, matcher string) {
	chunkedProxyRequest(ctx, c, u, cfg, matcher, 0)
}

func chunkedProxyRequest(ctx context.Context, c *touka.Context, u string, cfg *config.Config, matcher string, depth int) {

	if depth >= maxUpstreamRedirects {
		ErrorPage(c, NewErrorWithStatusLookup(502, "Too many upstream redirects"))
		return
	}

	var (
		req  *http.Request
		resp *http.Response
		err  error
	)

	rb := client.NewRequestBuilder(c.Request.Method, u)
	rb.NoDefaultHeaders()
	rb.SetBody(c.Request.Body)
	rb.WithContext(ctx)

	req, err = rb.Build()
	if err != nil {
		HandleError(c, fmt.Sprintf("Failed to create request: %v", err))
		return
	}

	setRequestHeaders(c, req, cfg, matcher)
	AuthPassThrough(c, cfg, req)

	resp, err = client.Do(req)
	if err != nil {
		HandleError(c, fmt.Sprintf("Failed to send request: %v", err))
		return
	}
	defer resp.Body.Close()
	stop := context.AfterFunc(ctx, func() { resp.Body.Close() })
	defer stop()

	// 错误处理(404)
	if resp.StatusCode == 404 {
		ErrorPage(c, NewErrorWithStatusLookup(404, "Page Not Found (From Github)"))
		return
	}

	// 处理302情况
	if resp.StatusCode == 302 || resp.StatusCode == 301 {
		//c.Debugf("resp header %s", resp.Header)
		finalURL := resp.Header.Get("Location")
		if finalURL != "" {
			err = resp.Body.Close()
			if err != nil {
				c.Errorf("Failed to close response body: %v", err)
			}
			var redirectBase *url.URL
			if resp.Request != nil {
				redirectBase = resp.Request.URL
			}
			redirectURL, redirectErr := allowedUpstreamRedirect(redirectBase, finalURL)
			if redirectErr != nil {
				c.Warnf("%s %s %s %s %s Upstream redirect not allowed: %v", c.ClientIP(), c.Request.Method, c.Request.URL.Path, c.UserAgent(), c.Request.Proto, redirectErr)
				ErrorPage(c, NewErrorWithStatusLookup(502, "Upstream redirect not allowed"))
				return
			}
			c.Infof("Internal Redirecting to %s", redirectURL.String())
			chunkedProxyRequest(ctx, c, redirectURL.String(), cfg, matcher, depth+1)
			return
		}
	}

	// 处理响应体大小限制

	var (
		bodySize      int
		contentLength string
		sizelimit     int
	)
	sizelimit = cfg.Server.SizeLimit * 1024 * 1024
	contentLength = resp.Header.Get("Content-Length")
	if contentLength != "" {
		var err error
		bodySize, err = strconv.Atoi(contentLength)
		if err != nil {
			c.Warnf("%s %s %s %s %s Content-Length header is not a valid integer: %v", c.ClientIP(), c.Request.Method, c.Request.URL.Path, c.UserAgent(), c.Request.Proto, err)
			bodySize = -1
		}
		if err == nil && bodySize > sizelimit {
			finalURL := resp.Request.URL.String()
			err = resp.Body.Close()
			if err != nil {
				c.Errorf("Failed to close response body: %v", err)
			}
			c.Redirect(301, finalURL)
			c.Warnf("%s %s %s %s %s Final-URL: %s Size-Limit-Exceeded: %d", c.ClientIP(), c.Request.Method, c.Request.URL.Path, c.UserAgent(), c.Request.Proto, finalURL, bodySize)
			return
		}
	}

	// 复制响应头，排除需要移除的 header
	c.SetHeaders(resp.Header)
	for key := range respHeadersToRemove {
		c.DelHeader(key)
	}

	// shell 编辑器会改写响应体, 长度与上游不同。
	// Content-Length / Content-Encoding 必须在写状态码之前删除:
	// WriteHeader 之后再改响应头不会生效, 客户端会按上游声明的长度截断响应。
	useShellEditor := MatcherShell(u) && matchString(matcher) && cfg.Shell.Editor
	if useShellEditor {
		c.DelHeader("Content-Length")
		c.DelHeader("Content-Encoding")
	}

	switch cfg.Server.Cors {
	case "*":
		c.Header("Access-Control-Allow-Origin", "*")
	case "":
		c.Header("Access-Control-Allow-Origin", "*")
	case "nil":
		c.Header("Access-Control-Allow-Origin", "")
	default:
		c.Header("Access-Control-Allow-Origin", cfg.Server.Cors)
	}

	c.Status(resp.StatusCode)

	bodyReader := resp.Body

	if cfg.RateLimit.BandwidthLimit.Enabled {
		bodyReader = limitreader.NewRateLimitedReader(bodyReader, bandwidthLimit, int(bandwidthBurst), ctx)
	}

	defer bodyReader.Close()

	if useShellEditor {

		c.Debugf("Use Shell Editor: %s %s %s %s %s", c.ClientIP(), c.Request.Method, u, c.UserAgent(), c.Request.Proto)

		var reader io.Reader

		// processLinks 目前总是返回 nil 错误: 上游读取失败是通过
		// pipeWriter.CloseWithError 传递给读取端的, 会体现在下面的复制错误里。
		reader, _, err = processLinks(bodyReader, c.Request.Host, cfg, c)
		if closer, ok := reader.(io.Closer); ok {
			defer closer.Close()
		}
		if err != nil {
			c.Errorf("%s %s %s %s %s Failed to prepare shell editor stream: %v", c.ClientIP(), c.Request.Method, u, c.UserAgent(), c.Request.Proto, err)
			return
		}
		// 状态码此时已经写出, 复制失败只能记日志, 不能再改状态码或追加错误页。
		written, werr := c.WriteStream(reader)
		logStreamError(c, streamLogPrefix(c, u), written, werr)
	} else {
		// 复制失败必须记日志：状态码此时已经写出，无法再改成错误状态码，
		// 但静默丢失会让客户端只收到 200 + 截断的响应体，排查不到原因。
		prefix := streamLogPrefix(c, u)
		if contentLength != "" {
			c.SetHeader("Content-Length", contentLength)
			written, err := c.WriteStream(bodyReader)
			logStreamError(c, prefix, written, err)
			return
		}
		written, err := c.WriteStream(bodyReader)
		logStreamError(c, prefix, written, err)
	}

}
