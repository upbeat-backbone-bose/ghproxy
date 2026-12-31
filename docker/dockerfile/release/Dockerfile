FROM alpine:latest AS builder

ARG USER=upbeat-backbone-bose
ARG REPO=ghproxy
ARG BRANCH=main
ARG VERSION=""
ARG APPLICATION=ghproxy
ARG TARGETOS
ARG TARGETARCH
ARG TARGETPLATFORM

# 创建文件夹
RUN mkdir -p /data/www
RUN mkdir -p /data/${APPLICATION}/config 
RUN mkdir -p /data/${APPLICATION}/log 

# 安装依赖
RUN apk add --no-cache curl wget tar

# 后端
RUN VERSION="${VERSION:-$(curl -s https://raw.githubusercontent.com/${USER}/${REPO}/${BRANCH}/VERSION)}" && \
    wget -O /data/${APPLICATION}/${APPLICATION}-${TARGETOS}-${TARGETARCH}.tar.gz https://github.com/${USER}/${REPO}/releases/download/$VERSION/${APPLICATION}-${TARGETOS}-${TARGETARCH}.tar.gz && \
    tar -zxvf /data/${APPLICATION}/${APPLICATION}-${TARGETOS}-${TARGETARCH}.tar.gz -C /data/${APPLICATION} && \
    rm -rf /data/${APPLICATION}/${APPLICATION}-${TARGETOS}-${TARGETARCH}.tar.gz

# 拉取配置（必须落在 /data/${APPLICATION}/config/ 下 —— 代码默认读的就是
# configfile = "/data/ghproxy/config/config.toml"，放上一层会被完全忽略，
# 启动时退化成 DefaultConfig()（theme=hub）并现写一份默认配置）
RUN wget -O /data/${APPLICATION}/config/config.toml https://raw.githubusercontent.com/${USER}/${REPO}/${BRANCH}/config/config.toml
RUN wget -O /data/${APPLICATION}/config/blacklist.json https://raw.githubusercontent.com/${USER}/${REPO}/${BRANCH}/config/blacklist.json
RUN wget -O /data/${APPLICATION}/config/whitelist.json https://raw.githubusercontent.com/${USER}/${REPO}/${BRANCH}/config/whitelist.json
RUN wget -O /data/${APPLICATION}/config/ipfilter.json https://raw.githubusercontent.com/${USER}/${REPO}/${BRANCH}/config/ipfilter.json

# 权限
RUN chmod +x /data/${APPLICATION}/${APPLICATION}

FROM alpine:latest

RUN apk upgrade --no-cache && apk add --no-cache curl

ARG APPLICATION=ghproxy
ARG TARGETOS
ARG TARGETARCH
ARG TARGETPLATFORM

COPY --from=builder /data/www /data/www
COPY --from=builder /data/${APPLICATION} /data/${APPLICATION}

# 权限
RUN chmod +x /data/${APPLICATION}/${APPLICATION}

CMD ["/data/ghproxy/ghproxy"]


