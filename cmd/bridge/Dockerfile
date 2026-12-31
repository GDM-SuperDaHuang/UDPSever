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
COPY cmd/bridge ./cmd/bridge
RUN go build -trimpath -ldflags="-s -w" -o /out/bridge ./cmd/bridge

FROM alpine:3.24 AS bridge
WORKDIR /app
COPY --from=builder /out/bridge .
# 先运行 native/build-web.cmd，复制 C++ WebAssembly 发布目录。
COPY native/release/web/ ./native/release/web/
USER nobody
ENTRYPOINT ["/app/bridge"]
