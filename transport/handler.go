// Package transport 是 UDP 底层传输层：基于 gnet 接收数据报、校验魔数，
// 并把解码后的消息交给业务层注册的 Handler。
//
// 这一层不认识 protobuf，也不认识 Match / 帧同步等业务概念；
// 业务层只需要实现 Handler 接口并通过 Sender 回包即可。
package transport

import (
	"context"
	"net"

	"udpGo/pkg/protocol"
)

// Request 一条已通过魔数校验、解码完成的 UDP 请求。
// Body 是独立拷贝，Handler 内可以安全地同步解析；Handle 返回后不要再持有 Body。
type Request struct {
	Header protocol.MessageHeader
	Body   []byte
	From   *net.UDPAddr
}

// Sender 发送接口。实现必须并发安全，可在任意 goroutine 中调用
// （例如 Match 协程在固定帧提交时刻广播 FrameSyncPacket）。
type Sender interface {
	Send(addr *net.UDPAddr, msgType uint8, uid uint64, sequence uint32, body []byte) error
}

// Handler 业务层入口。
// Handle 在 gnet 事件循环中被同步调用：只做轻量解析 / 投递，禁止阻塞。
type Handler interface {
	Handle(ctx context.Context, req *Request, sender Sender)
}
