# GHProxy

![GitHub Release](https://img.shields.io/github/v/release/WJQSERVER-STUDIO/ghproxy?display_name=tag&style=flat)
![pull](https://img.shields.io/docker/pulls/ryachueng/ghproxy.svg)
![Docker Image Size (tag)](https://img.shields.io/docker/image-size/ryachueng/ghproxy/latest)
![GitHub go.mod Go version](https://img.shields.io/github/go-mod/go-version/WJQSERVER-STUDIO/ghproxy)
[![Go Report Card](https://goreportcard.com/badge/github.com/WJQSERVER-STUDIO/ghproxy)](https://goreportcard.com/report/github.com/WJQSERVER-STUDIO/ghproxy)

一个基于Go的高性能Github资源代理程序, 同时支持Docker镜像代理与脚本嵌套加速等多种功能

## 项目说明

### 项目特点

- ⚡ **基于 Go 语言实现，跨平台的同时提供高并发性能**
- 🌐 **使用自有[Touka框架](https://github.com/infinite-iroha/touka)作为 HTTP服务端框架**
- 📡 **使用 [Touka-HTTPC](https://github.com/WJQSERVER-STUDIO/httpc) 作为 HTTP 客户端**
- 📥 **支持 Git clone、raw、releases 等文件拉取**
- 🐳 **支持反代Docker, GHCR等镜像仓库**
- 🎨 **支持多个前端主题**
- 🚫 **支持自定义黑名单/白名单**
- 🗄️ **支持 Git Clone 缓存（配合 [Smart-Git](https://github.com/WJQSERVER-STUDIO/smart-git)）**
- 🐳 **支持自托管与Docker容器化部署**
- ⚡ **支持速率限制**
- ⚡ **支持带宽速率限制**
- 🔒 **支持用户鉴权**
- 🐚 **支持 shell 脚本多层嵌套加速**

### 项目相关

[DEMO](https://ghproxy.1888866.xyz)

[TG讨论群组](https://t.me/ghproxy_go)

[GHProxy项目文档](https://wjqserver-docs.pages.dev/docs/ghproxy/) 感谢 [@redbunnys](https://github.com/redbunnys)的维护

[相关文章](https://blog.wjqserver.com/categories/my-program/)

### 使用示例

```bash 
# 下载文件
https://ghproxy.1888866.xyz/raw.githubusercontent.com/WJQSERVER-STUDIO/tools-stable/main/tools-stable-ghproxy.sh
https://ghproxy.1888866.xyz/https://raw.githubusercontent.com/WJQSERVER-STUDIO/tools-stable/main/tools-stable-ghproxy.sh

# 克隆仓库
git clone https://ghproxy.1888866.xyz/github.com/upbeat-backbone-bose/ghproxy.git
git clone https://ghproxy.1888866.xyz/https://github.com/upbeat-backbone-bose/ghproxy.git

# Docker(OCI) 代理
docker pull gh.example.com/ryachueng/ghproxy
docker pull gh.example.com/adguard/adguardhome

docker pull gh.example.com/docker.io/ryachueng/ghproxy
docker pull gh.example.com/docker.io/adguard/adguardhome

docker pull gh.example.com/ghcr.io/openfaas/queue-worker 
```

## 部署说明

可参考文章: https://blog.wjqserver.com/post/ghproxy-deploy-with-smart-git/

### Docker部署

- Docker-cli

```
docker run -p 7210:8080 -v ./ghproxy/log/run:/data/ghproxy/log -v ./ghproxy/log/caddy:/data/caddy/log -v ./ghproxy/config:/data/ghproxy/config  --restart always ryachueng/ghproxy
```

- Docker-Compose (建议使用)

    参看[docker-compose.yml](https://github.com/upbeat-backbone-bose/ghproxy/blob/main/docker/compose/docker-compose.yml)

### 二进制文件部署(不推荐)

一键部署脚本:

```bash
wget -O install.sh https://raw.githubusercontent.com/upbeat-backbone-bose/ghproxy/main/deploy/install.sh && chmod +x install.sh &&./install.sh
```

Dev一键部署脚本:

```bash
wget -O install-dev.sh https://raw.githubusercontent.com/upbeat-backbone-bose/ghproxy/main/deploy/install-dev.sh && chmod +x install-dev.sh && ./install-dev.sh
```

两个脚本里的仓库地址都收敛在脚本顶部的变量区（`BACKEND_REPO` / `FRONTEND_REPO`），换源时只需改这两行。

### 0.0.7 变更说明

- 部署脚本获取版本号改用 `curl -fsSL`，失败时打印地址并立即退出。此前用 `curl -s` 时，网络失败会取到**空版本号**并继续下载，最终报一个与根因无关的 404。
- 仓库地址收敛到脚本顶部变量区，换源只需改两行；`install.sh` 与 `install-dev.sh` 的唯一差异是版本文件（稳定版读 `VERSION`，dev 版读 dev 版本文件）。
- 前端仓地址收敛到 workflow 级 `env.FRONTEND_REPO`。
- 全部 `*.sh` 在仓库中固定为 LF 行尾（`deploy/` 下的脚本此前在 Windows 检出为 CRLF，无法直接执行；仓库与 `raw.githubusercontent` 下发的始终是 LF）。

**升级注意**：无新增配置项，配置文件无需改动。

## 配置说明

参看[项目文档](https://github.com/WJQSERVER-STUDIO/ghproxy/blob/main/docs/config.md)

### 安全默认行为（0.0.4 起）

0.0.4 修复了错误页缓存自死锁、上游 URL/重定向 SSRF、Docker/OCI 代理 SSRF 与鉴权绕过、`X-Forwarded-For` 伪造绕过、鉴权空 method fail-open、请求体无上限缓冲、名单绕过、代理凭据外泄等安全缺陷（详见 [CHANGELOG.md](./CHANGELOG.md) 的 0.0.4 条目）。部署与升级时需注意：

- `[server] trustProxyHeaders = false`（默认）：不信任客户端 `X-Forwarded-For` / `X-Real-IP`，客户端 IP 取自 `RemoteAddr`。仅在受信任反向代理后面才设为 `true`，并让反代清洗/追加这些头。
- `[server] maxRequestBodySize = 32`（MB，默认）：超出请求体上限返回 413；`chunkreq` 的流式转发不经过整包缓冲。
- `[auth] enabled = true` 时必须同时配置合法 `method`（`header` 或 `parameters`）与非空 `token`，否则程序启动失败（`invalid auth.method ...` / `invalid auth.token ...`）。旧版配置中的 `authMethod` / `authToken` 已改名为 `method` / `token`，手工配置需同步修改。
- `[docker] allowedRegistries = []`：额外允许的 registry 目标 `host[:port]`。内置仅允许 `registry-1.docker.io`、`docker.io`、`ghcr.io`；自定义 registry 需显式加入（或作为 host 形态的 `docker.target`）。重定向与认证 realm 同样校验白名单；`/v2/*` 除 `/v2/` 发现端点外纳入名单与鉴权检查（`docker.auth=true` 时整条 `/v2/*` 还需 BasicAuth）。
- 黑/白名单匹配忽略大小写与 repo 的 `.git` 后缀；白名单 repo 级条目不再放行空 repo（gist/user API）。
- 代理自身的鉴权 query（默认 `auth_token`，可用 `auth.key` 自定义）与 header（默认 `GH-Auth`）不会转发到上游，日志不记录 query。
- 上游 301/302 只允许 GitHub 域名白名单、HTTPS、端口空/443：最多跟随 4 次重定向，第 5 次返回 502 `Too many upstream redirects`；目标域名/协议/端口不合法时返回 502 `Upstream redirect not allowed`。
- `[blacklist]` / `[whitelist]` 初始化失败时程序直接退出（`Failed to initialize lists: ...`），不再带病运行。

### 0.0.5 变更说明

0.0.5 修复了三个响应处理缺陷（详见 [CHANGELOG.md](./CHANGELOG.md) 的 0.0.5 条目）：

- shell 编辑器模式：删除 `Content-Length` / `Content-Encoding` 的时机提前到写状态码之前。此前删除发生在 `WriteHeader` 之后不会生效，客户端会按上游声明的长度截断被改写后的响应体。
- smart git（`git-upload-pack`）响应：`Cache-Control` / `Pragma` / `Expires` 禁缓存头提前到写状态码之前，此前同样不生效、从未下发到客户端。
- shell 链接改写：文件末尾没有换行符的最后一行此前会被直接丢弃，现已保留并同样改写其中的链接。

本版同时补充了单元与集成测试（语句覆盖率 21.7% → 79.1%），并在发布流水线前接入 `gofmt` / `go vet` / `go test -race` / 覆盖率基线门禁：门禁不通过则不构建 release、不出包、不推镜像。升级方式与配置项不变，无新增配置。

### 0.0.6 变更说明

0.0.6 修复了带宽限速的配置与可观测性问题（详见 [CHANGELOG.md](./CHANGELOG.md) 的 0.0.6 条目）：

- 带宽限速字段改为**启动期校验**，报错带具体字段名（详见下一节「带宽限制」）。
- 响应体复制失败现在会记日志，不再静默丢失（详见下一节「响应体复制失败的日志」）。

**升级注意**：如果此前开启了 `[rateLimit.bandwidthLimit]`（`enabled = true`），请先确认四个字段符合下表的约束——不合法的配置在 0.0.6 会让进程**启动失败**（此前是运行期才出问题，或行为不符合预期）。未启用带宽限制的用户不受影响。**无新增配置项**。

### 带宽限制（`[rateLimit.bandwidthLimit]`）

**仅在 `enabled = true` 时校验**；开启后，响应体会经过限速读取器（令牌桶）。四个字段的含义与约束如下，**启用时任一字段非法都会让进程启动失败并打印具体字段名**，不会带病运行：

| 字段 | 含义 | 约束 |
|---|---|---|
| `totalLimit` | 全局总速率上限 | `"-1"` 表示不限速；`"0"` 非法 |
| `totalBurst` | 全局令牌桶容量（字节） | 必须是具体字节数；`totalLimit` 非 `"-1"` 时**不小于 32768（32KB）** |
| `singleLimit` | 单连接速率上限 | `"-1"` 表示不限速；`"0"` 非法 |
| `singleBurst` | 单连接令牌桶容量（字节） | 必须是具体字节数；`singleLimit` 非 `"-1"` 时**不小于 32768（32KB）** |

- 速率写法：`"100mbps"`、`"1.5MB/s"`、`"5000"`（无单位时按字节/秒）。
- **不限速写 `-1`，不要写 `0`**。库把 `"0"` 视为未定义值并拒绝，写成 `"0"` 会导致启动失败。
- **`*Burst` 不接受 `-1`**：令牌桶容量必须是一个具体字节数。
- **burst 下限 32KB 的原因**：响应体复制走 32KB 缓冲，限速读取每次按 32768 字节向令牌桶申请令牌，而令牌桶的单次取用上限就是 burst。burst 小于 32KB 时请求会直接失败、响应体一个字节也传不出去（客户端表现为 200 + 空/截断的响应体：上游声明了 `Content-Length` 时连接会提前结束，而不是干净的空响应）。因此把这条约束放在启动期校验，而不是等运行期每个请求都失败。
- 对应 `*Limit` 为 `"-1"`（不限速）时 burst 不生效，不做下限校验。

### 前端页面

参看[GHProxy-Frontend](https://github.com/upbeat-backbone-bose/GHProxy-Frontend)

### 响应体复制失败的日志

流式转发（`chunkreq` / `docker` / `gitreq`）在响应体复制失败时会记日志：客户端断开连接（EPIPE / ECONNRESET / 连接关闭）记 **Warn**，其余（上游中断、限速配置错误等）记 **Error**。状态码在复制前已写出，因此不会再改成错误状态码，也不会向已开始的响应体追加错误页。

## 文档

*   [GHProxy项目文档](https://wjqserver-docs.pages.dev/docs/ghproxy/) 感谢 [@redbunnys](https://github.com/redbunnys)的维护

*   [![Ask DeepWiki](https://deepwiki.com/badge.svg)](https://deepwiki.com/WJQSERVER-STUDIO/ghproxy) 可供参考, AI生成存在幻觉, 不完全可靠, 请注意辨别

## LICENSE

v3.5.2开始, 本项目使用 [WJQserver Studio License 2.1](https://wjqserver-studio.github.io/LICENSE/LICENSE.html) 和 [Mozilla Public License Version 2.0](https://mozilla.org/MPL/2.0/) 双重许可, 您可从中选择一个使用

前端位于单独仓库中, 且各个主题均存在各自的许可证, 本项目许可证并不包括前端

在v2.3.0之前, 本项目使用WJQserver Studio License 1.2

在v1.0.0版本之前,本项目继承于[WJQSERVER-STUDIO/ghproxy-go](https://github.com/WJQSERVER-STUDIO/ghproxy-go)的APACHE2.0 LICENSE VERSION

## 赞助

如果您觉得本项目对您有帮助,欢迎赞助支持,您的赞助将用于Demo服务器开支及开发者时间成本支出,感谢您的支持!

USDT(TRC20): `TNfSYG6F2vkiibd6J6mhhHNWDgWgNdF5hN`

### 捐赠列表

| 赞助人    |金额|
|--------|------|
| starry | 8 USDT (TRC20)   |
