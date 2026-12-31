package api

import (
	"encoding/json/v2"
	"ghproxy/config"
	"ghproxy/middleware/nocache"
	"net/http"
	"strconv"

	"github.com/infinite-iroha/touka"
)

func InitHandleRouter(cfg *config.Config, r *touka.Engine, version string) {
	apiRouter := r.Group("/api", nocache.NoCacheMiddleware())
	{
		getHead(apiRouter, "/size_limit", func(c *touka.Context) {
			SizeLimitHandler(cfg, c)
		})
		getHead(apiRouter, "/whitelist/status", func(c *touka.Context) {
			WhiteListStatusHandler(cfg, c)
		})
		getHead(apiRouter, "/blacklist/status", func(c *touka.Context) {
			BlackListStatusHandler(cfg, c)
		})
		getHead(apiRouter, "/cors/status", func(c *touka.Context) {
			CorsStatusHandler(cfg, c)
		})
		getHead(apiRouter, "/healthcheck", func(c *touka.Context) {
			HealthcheckHandler(c)
		})
		getHead(apiRouter, "/ok", func(c *touka.Context) {
			HealthcheckHandler(c)
		})
		getHead(apiRouter, "/version", func(c *touka.Context) {
			VersionHandler(c, version)
		})
		getHead(apiRouter, "/rate_limit/status", func(c *touka.Context) {
			RateLimitStatusHandler(cfg, c)
		})
		getHead(apiRouter, "/rate_limit/limit", func(c *touka.Context) {
			RateLimitLimitHandler(cfg, c)
		})
		getHead(apiRouter, "/smartgit/status", func(c *touka.Context) {
			SmartGitStatusHandler(cfg, c)
		})
		getHead(apiRouter, "/shell_nest/status", func(c *touka.Context) {
			shellNestStatusHandler(cfg, c)
		})
		getHead(apiRouter, "/oci_proxy/status", func(c *touka.Context) {
			ociProxyStatusHandler(cfg, c)
		})
	}
}

// getHead 注册同时支持 GET 与 HEAD 的接口。
//
// HEAD 与 GET 的响应头必须一致（RFC 9110 §9.3.2），
// 处理器内部按请求方法决定是否写正文，见 writeJSON。
func getHead(apiRouter touka.Router, path string, handler touka.HandlerFunc) {
	apiRouter.Handle(http.MethodGet, path, handler)
	apiRouter.Handle(http.MethodHead, path, handler)
}

// countingWriter 只统计写入的字节数。
// 用于在 HEAD 响应里给出与 GET 一致的 Content-Length。
type countingWriter struct{ n int }

func (w *countingWriter) Write(p []byte) (int, error) {
	w.n += len(p)
	return len(p), nil
}

// writeJSON 写 JSON 响应。
//
// HEAD 请求只写响应头、不写正文：直接写正文会被 net/http 拒绝
// （HEAD 响应不允许有正文），写失败还会被记成 ERROR 日志。
// Content-Length 用与 GET 相同的编码器（encoding/json/v2，与 touka 一致）
// 计算，保证与 GET 的正文长度一致。
func writeJSON(c *touka.Context, code int, obj any) {
	if c.Request.Method != http.MethodHead {
		c.JSON(code, obj)
		return
	}
	cw := &countingWriter{}
	if err := json.MarshalWrite(cw, obj); err != nil {
		c.Errorf("failed to marshal JSON: %s", err)
		c.ErrorUseHandle(http.StatusInternalServerError, err)
		return
	}
	c.Writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	c.Writer.Header().Set("Content-Length", strconv.Itoa(cw.n))
	c.Writer.WriteHeader(code)
}

func SizeLimitHandler(cfg *config.Config, c *touka.Context) {
	c.SetHeader("Content-Type", "application/json")
	writeJSON(c, 200, SizeLimitResponse{
		MaxResponseBodySize: cfg.Server.SizeLimit,
	})
}

func WhiteListStatusHandler(cfg *config.Config, c *touka.Context) {
	c.SetHeader("Content-Type", "application/json")
	writeJSON(c, 200, WhitelistStatusResponse{
		Whitelist: cfg.Whitelist.Enabled,
	})
}

func BlackListStatusHandler(cfg *config.Config, c *touka.Context) {
	c.SetHeader("Content-Type", "application/json")
	writeJSON(c, 200, BlacklistStatusResponse{
		Blacklist: cfg.Blacklist.Enabled,
	})
}

func CorsStatusHandler(cfg *config.Config, c *touka.Context) {
	c.SetHeader("Content-Type", "application/json")
	writeJSON(c, 200, CorsStatusResponse{
		Cors: cfg.Server.Cors,
	})
}

func HealthcheckHandler(c *touka.Context) {
	c.SetHeader("Content-Type", "application/json")
	// 复制预定义的固定响应，避免重复分配
	resp := baseHealthcheckResponse
	writeJSON(c, 200, resp)
}

func VersionHandler(c *touka.Context, version string) {
	c.SetHeader("Content-Type", "application/json")
	// 复制预定义的固定响应并填充动态字段
	resp := baseVersionResponse
	resp.Version = version
	writeJSON(c, 200, resp)
}

func RateLimitStatusHandler(cfg *config.Config, c *touka.Context) {
	c.SetHeader("Content-Type", "application/json")
	writeJSON(c, 200, RateLimitStatusResponse{
		RateLimit: cfg.RateLimit.Enabled,
	})
}

func RateLimitLimitHandler(cfg *config.Config, c *touka.Context) {
	c.SetHeader("Content-Type", "application/json")
	writeJSON(c, 200, RateLimitLimitResponse{
		RatePerMinute: cfg.RateLimit.RatePerMinute,
	})
}

func SmartGitStatusHandler(cfg *config.Config, c *touka.Context) {
	c.SetHeader("Content-Type", "application/json")
	writeJSON(c, 200, SmartGitStatusResponse{
		Enabled: cfg.GitClone.Mode == "cache",
	})
}

func shellNestStatusHandler(cfg *config.Config, c *touka.Context) {
	c.SetHeader("Content-Type", "application/json")
	writeJSON(c, 200, ShellNestStatusResponse{
		Enabled: cfg.Shell.Editor,
	})
}

func ociProxyStatusHandler(cfg *config.Config, c *touka.Context) {
	c.SetHeader("Content-Type", "application/json")
	writeJSON(c, 200, OCIDockerResponse{
		Enabled: cfg.Docker.Enabled,
		Target:  cfg.Docker.Target,
	})
}
