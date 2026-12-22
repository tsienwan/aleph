# 第一阶段：构建前端
# 基础镜像按摘要固定：同一个 Dockerfile 每次拉到的都是同一份。升级时把标签和摘要一起换掉。
FROM node:24-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
# 不跑依赖包自带的安装脚本：构建只需要它们的文件
RUN npm ci --ignore-scripts
COPY web/ ./
RUN npm run build

# 第二阶段：构建程序（前端嵌进二进制）
FROM golang:1.26-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
COPY web/embed.go ./web/
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /aleph ./cmd/aleph
# 数据目录归运行用户所有；挂上数据卷时，卷会沿用这个归属
RUN mkdir /data && chown 65534:65534 /data && chmod 700 /data

# 运行镜像：Aleph 的静态二进制，加上把浏览器放不了的视频转成 mp4 用的 ffmpeg，用非 root 用户运行。
# 不想要 ffmpeg 时可以把这一段换成 FROM scratch 再拷根证书，视频转换会自动关掉。
FROM alpine:3.22@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f
RUN apk add --no-cache ca-certificates ffmpeg
COPY --from=build /aleph /aleph
COPY --from=build --chown=65534:65534 /data /data
USER 65534:65534
EXPOSE 8660
VOLUME /data
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s CMD ["/aleph", "-check"]
# 对外的地址用 -public-url 给出（见 docker-compose.yml 里的 command）
ENTRYPOINT ["/aleph", "-addr", "0.0.0.0:8660", "-data", "/data"]
