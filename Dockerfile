# 从仓库根目录构建，Compose 分别选择 udp 和 bridge 两个目标。
FROM golang:1.25-alpine AS builder
WORKDIR /src
ARG GOPROXY=https://goproxy.cn,direct
ENV CGO_ENABLED=0 GOOS=linux
COPY go.mod go.sum ./
RUN go mod download
COPY common ./common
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
COPY app/udp/config/room_durations.json ./config/
USER nobody
EXPOSE 9000/udp
HEALTHCHECK --interval=10s --timeout=3s CMD netstat -lun | grep -q ':9000 '
ENTRYPOINT ["/app/udp"]
CMD ["-room-config", "/app/config/room_durations.json"]

FROM alpine:3.24 AS bridge
WORKDIR /app
COPY --from=bridge-build /out/bridge .
# 先运行 native/build-web.cmd，复制 C++ WebAssembly 发布目录。
COPY native/release/web/ ./native/release/web/
USER nobody
ENV UDP_HOST=udpgo-udp
EXPOSE 8080/tcp
HEALTHCHECK --interval=10s --timeout=3s CMD wget -qO /dev/null http://127.0.0.1:8080/
ENTRYPOINT ["/app/bridge"]
CMD ["-docker"]
