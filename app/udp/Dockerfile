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
COPY app/udp ./app/udp
COPY transport ./transport
RUN go build -trimpath -ldflags="-s -w" -o /out/udp ./app/udp

FROM alpine:3.24 AS udp
WORKDIR /app
COPY --from=builder /out/udp .
USER nobody
ENTRYPOINT ["/app/udp"]
