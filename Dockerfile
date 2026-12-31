# 从仓库根目录构建，Compose 分别选择 udp 和 bridge 两个目标。
FROM golang:1.25-alpine AS builder
WORKDIR /src
ARG GOPROXY=https://goproxy.cn,direct
ENV CGO_ENABLED=0 GOOS=linux
COPY go.mod go.sum ./
RUN go mod download
COPY common ./common
COPY internal/inputwire ./internal/inputwire
COPY pkg ./pkg
COPY protobuf ./protobuf

FROM builder AS udp-build
COPY app/udp ./app/udp
COPY transport ./transport
RUN go build -trimpath -ldflags="-s -w" -o /out/udp ./app/udp

FROM builder AS bridge-build
COPY cmd/bridge ./cmd/bridge
RUN go build -trimpath -ldflags="-s -w" -o /out/bridge ./cmd/bridge

FROM alpine:3.24 AS udp
WORKDIR /app
COPY --from=udp-build /out/udp .
USER nobody
ENTRYPOINT ["/app/udp"]

FROM alpine:3.24 AS bridge
WORKDIR /app
COPY --from=bridge-build /out/bridge .
# 先运行 native/build-web.cmd，复制 C++ WebAssembly 发布目录。
COPY native/release/web/ ./native/release/web/
USER nobody
ENTRYPOINT ["/app/bridge"]
