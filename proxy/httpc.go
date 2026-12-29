package proxy

import (
	"ghproxy/config"
	"net/http"
	"time"

	"github.com/WJQSERVER-STUDIO/httpc"
)

var BufferSize int = 32 * 1024 // 32KB

var (
	tr        *http.Transport
	gittr     *http.Transport
	client    *httpc.Client
	gitclient *httpc.Client
)

func InitReq(cfg *config.Config) (*httpc.Client, error) {
	client := initHTTPClient(cfg)
	if cfg.GitClone.Mode == "cache" {
		initGitHTTPClient(cfg)
	}
	err := SetGlobalRateLimit(cfg)
	if err != nil {
		return nil, err
	}
	return client, nil

}

func initHTTPClient(cfg *config.Config) *httpc.Client {
	var proTolcols = new(http.Protocols)
	proTolcols.SetHTTP1(true)
	proTolcols.SetHTTP2(true)
	proTolcols.SetUnencryptedHTTP2(true)

	switch cfg.Httpc.Mode {
	case "auto", "":
		tr = &http.Transport{
			IdleConnTimeout: 30 * time.Second,
			WriteBufferSize: 32 * 1024, // 32KB
			ReadBufferSize:  32 * 1024, // 32KB
			Protocols:       proTolcols,
		}
	case "advanced":
		tr = &http.Transport{
			MaxIdleConns:        cfg.Httpc.MaxIdleConns,
			MaxConnsPerHost:     cfg.Httpc.MaxConnsPerHost,
			MaxIdleConnsPerHost: cfg.Httpc.MaxIdleConnsPerHost,
			WriteBufferSize:     32 * 1024, // 32KB
			ReadBufferSize:      32 * 1024, // 32KB
			Protocols:           proTolcols,
		}
	default:
		panic("unknown httpc mode: " + cfg.Httpc.Mode)
	}

	if cfg.Outbound.Enabled {
		initTransport(cfg, tr)
	}
	// httpc v0.10.1 起 Do() 默认会自动跟随重定向（followRedirect=true）。
	// 本项目必须拿到上游的 3xx 自己处理：chunkreq.go 的 301/302 分支要把
	// Location 改写成走代理的地址，docker.go 的 302/307 分支要自己重发请求，
	// gitreq.go 则要把上游状态码原样透传给 git 客户端。
	// 所以显式关掉自动跟随，保持与 httpc v0.9.x（直接 RoundTrip，不跟随）一致。
	opts := []httpc.Option{
		httpc.WithTransport(tr),
		httpc.WithFollowRedirects(false),
	}
	if cfg.Server.Debug {
		opts = append(opts, httpc.WithDumpLog())
	}
	client = httpc.New(opts...)
	return client
}

func initGitHTTPClient(cfg *config.Config) {
	switch cfg.Httpc.Mode {
	case "auto", "":
		gittr = &http.Transport{
			IdleConnTimeout: 30 * time.Second,
			WriteBufferSize: 32 * 1024, // 32KB
			ReadBufferSize:  32 * 1024, // 32KB
		}
	case "advanced":
		gittr = &http.Transport{
			MaxIdleConns:        cfg.Httpc.MaxIdleConns,
			MaxConnsPerHost:     cfg.Httpc.MaxConnsPerHost,
			MaxIdleConnsPerHost: cfg.Httpc.MaxIdleConnsPerHost,
			WriteBufferSize:     32 * 1024, // 32KB
			ReadBufferSize:      32 * 1024, // 32KB
		}
	default:
		panic("unknown httpc mode: " + cfg.Httpc.Mode)
	}

	if cfg.Outbound.Enabled {
		initTransport(cfg, gittr)
	}

	var opts []httpc.Option // 使用切片来收集选项
	opts = append(opts, httpc.WithTransport(gittr))
	// 同 initHTTPClient：git 协议依赖上游返回的 302（info/refs → smart 协议），
	// 不能让 httpc 自动跟随，否则 git 客户端拿不到重定向。
	opts = append(opts, httpc.WithFollowRedirects(false))
	var protocolsConfig httpc.ProtocolsConfig

	if cfg.GitClone.ForceH2C {
		protocolsConfig.ForceH2C = true
	} else {
		protocolsConfig.Http1 = true
		protocolsConfig.Http2 = true
		protocolsConfig.Http2_Cleartext = true
	}
	opts = append(opts, httpc.WithProtocols(protocolsConfig))

	if cfg.Server.Debug {
		opts = append(opts, httpc.WithDumpLog())
	}

	gitclient = httpc.New(opts...)
}
