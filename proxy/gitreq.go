package proxy

import (
	"context"
	"errors"
	"fmt"
	"ghproxy/config"
	"net/http"
	"strconv"

	"github.com/WJQSERVER-STUDIO/go-utils/limitreader"
	"github.com/infinite-iroha/touka"
)

func GitReq(ctx context.Context, c *touka.Context, u string, cfg *config.Config, mode string) {

	var (
		resp *http.Response
	)

	reqBodyReader, err := c.GetReqBodyBuffer()
	if err != nil {
		if errors.Is(err, touka.ErrBodyTooLarge) {
			ErrorPage(c, NewErrorWithStatusLookup(413, "Request body too large"))
			return
		}
		HandleError(c, fmt.Sprintf("Failed to read request body: %v", err))
		return
	}

	if cfg.GitClone.Mode == "cache" {
		userPath, repoPath, remainingPath, queryParams, err := extractParts(u)
		if err != nil {
			HandleError(c, fmt.Sprintf("Failed to extract parts from URL: %v", err))
			return
		}
		// 构建新url
		var paramStr string
		if len(queryParams) > 0 {
			paramStr = "?" + queryParams.Encode()
		}
		u = cfg.GitClone.SmartGitAddr + userPath + repoPath + remainingPath + paramStr
	}

	if cfg.GitClone.Mode == "cache" {
		rb := gitclient.NewRequestBuilder(c.Request.Method, u)
		rb.NoDefaultHeaders()
		rb.SetBody(reqBodyReader)
		rb.WithContext(ctx)

		req, err := rb.Build()
		if err != nil {
			HandleError(c, fmt.Sprintf("Failed to create request: %v", err))
			return
		}

		setRequestHeaders(c, req, cfg, "clone")
		AuthPassThrough(c, cfg, req)

		resp, err = gitclient.Do(req)
		if err != nil {
			HandleError(c, fmt.Sprintf("Failed to send request: %v", err))
			return
		}
		defer resp.Body.Close()
	} else {
		rb := client.NewRequestBuilder(c.Request.Method, u)
		rb.NoDefaultHeaders()
		rb.SetBody(reqBodyReader)
		rb.WithContext(ctx)

		req, err := rb.Build()
		if err != nil {
			HandleError(c, fmt.Sprintf("Failed to create request: %v", err))
			return
		}

		setRequestHeaders(c, req, cfg, "clone")
		AuthPassThrough(c, cfg, req)

		resp, err = client.Do(req)
		if err != nil {
			HandleError(c, fmt.Sprintf("Failed to send request: %v", err))
			return
		}
		defer resp.Body.Close()
	}

	contentLength := resp.Header.Get("Content-Length")
	if contentLength != "" {
		size, err := strconv.Atoi(contentLength)
		sizelimit := cfg.Server.SizeLimit * 1024 * 1024
		if err != nil {
			c.Warnf("%s %s %s %s %s Content-Length header is not a valid integer: %v", c.ClientIP(), c.Request.Method, c.Request.URL.Path, c.UserAgent(), c.Request.Proto, err)
		}
		if err == nil && size > sizelimit {
			finalURL := resp.Request.URL.String()
			c.Redirect(http.StatusMovedPermanently, finalURL)
			c.Warnf("%s %s %s %s %s Final-URL: %s Size-Limit-Exceeded: %d", c.ClientIP(), c.Request.Method, c.Request.URL.Path, c.UserAgent(), c.Request.Proto, finalURL, size)
			return
		}
	}

	c.SetHeaders(resp.Header)

	headersToRemove := map[string]struct{}{
		"Content-Security-Policy":   {},
		"Referrer-Policy":           {},
		"Strict-Transport-Security": {},
	}

	for header := range headersToRemove {
		c.DelHeader(header)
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

	// 禁缓存头必须在写状态码之前设置: WriteHeader 之后再改响应头不会生效。
	if cfg.GitClone.Mode == "cache" {
		c.SetHeader("Cache-Control", "no-store, no-cache, must-revalidate")
		c.SetHeader("Pragma", "no-cache")
		c.SetHeader("Expires", "0")
	}

	c.Status(resp.StatusCode)

	bodyReader := resp.Body

	if cfg.RateLimit.BandwidthLimit.Enabled {
		bodyReader = limitreader.NewRateLimitedReader(bodyReader, bandwidthLimit, int(bandwidthBurst), ctx)
	}

	// 响应体长度按未知处理，用 chunked 传输：
	// 与原先 SetBodyStream(bodyReader, -1) 删除 Content-Length 的语义保持一致。
	c.DelHeader("Content-Length")

	// 复制失败必须记日志：WriteStream 的错误只进 Context.Errors，
	// 而引擎只在错误页路径才输出它，正常转发里等于静默丢失。
	written, werr := c.WriteStream(bodyReader)
	logStreamError(c, streamLogPrefix(c, u), written, werr)
}
