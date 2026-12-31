// Package protocol 定义 UDP 底层二进制协议（消息头 + 消息体）的编解码。
//
// 这一层只依赖标准库：不感知 gnet、不感知 protobuf、也不感知任何业务概念，
// 对应 udp.txt 中的 MessageHeader / Message。
//
// 线上布局（大端序，消息头固定 15 字节，无对齐填充）：
//
//	Magic(2) | MsgType(1) | Uid(8) | Sequence(4) | Body(N)
//
// 注意：UDP 数据报边界天然就是消息边界，因此消息头里没有 Len 字段。
package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	MagicSize    = 2
	MsgTypeSize  = 1
	UidSize      = 8
	SequenceSize = 4

	// HeaderSize 消息头线上长度：2 + 1 + 8 + 4 = 15 字节。
	HeaderSize = MagicSize + MsgTypeSize + UidSize + SequenceSize

	// MaxDatagramSize IPv4 UDP 单个数据报最大载荷。
	MaxDatagramSize = 65507
	// MaxBodySize 默认消息体上限（不含消息头）。
	MaxBodySize = MaxDatagramSize - HeaderSize
)

var (
	ErrNilMessage     = errors.New("protocol: nil message")
	ErrPacketTooShort = errors.New("protocol: packet too short")
	ErrBodyTooLarge   = errors.New("protocol: body too large")
)

// MessageHeader 消息头，对应 udp.txt 中的 MessageHeader。
type MessageHeader struct {
	Magic    uint16 // 消息标识，防止外来信息干扰，确认是本游戏的包
	MsgType  uint8  // 消息类型，根据 id 解包消息体
	Uid      uint64 // 我是谁
	Sequence uint32 // 客户端自增序列号，服务端原样带回；用于客户端检测 UDP 重复/丢失
}

// Message 整一个消息，对应 udp.txt 中的 Message。
type Message struct {
	Header MessageHeader
	Body   []byte // 消息体（业务层为 protobuf）
}

// EncodeHeader 把消息头编码到 dst（长度必须 >= HeaderSize）。
func EncodeHeader(dst []byte, h MessageHeader) {
	binary.BigEndian.PutUint16(dst[0:2], h.Magic)
	dst[2] = h.MsgType
	binary.BigEndian.PutUint64(dst[3:11], h.Uid)
	binary.BigEndian.PutUint32(dst[11:15], h.Sequence)
}

// DecodeHeader 从 buf 前 HeaderSize 字节解析消息头。
func DecodeHeader(buf []byte) (MessageHeader, error) {
	if len(buf) < HeaderSize {
		return MessageHeader{}, fmt.Errorf("%w: got %d, need %d", ErrPacketTooShort, len(buf), HeaderSize)
	}
	return MessageHeader{
		Magic:    binary.BigEndian.Uint16(buf[0:2]),
		MsgType:  buf[2],
		Uid:      binary.BigEndian.Uint64(buf[3:11]),
		Sequence: binary.BigEndian.Uint32(buf[11:15]),
	}, nil
}

// Encode 把 Message 编码为一个完整的 UDP 数据报。
func Encode(m *Message) ([]byte, error) {
	if m == nil {
		return nil, ErrNilMessage
	}
	if len(m.Body) > MaxBodySize {
		return nil, fmt.Errorf("%w: %d > %d", ErrBodyTooLarge, len(m.Body), MaxBodySize)
	}
	pkt := make([]byte, HeaderSize+len(m.Body))
	EncodeHeader(pkt, m.Header)
	copy(pkt[HeaderSize:], m.Body)
	return pkt, nil
}

// Decode 解析一个完整的 UDP 数据报。
// maxBody <= 0 时使用 MaxBodySize。返回的 Body 是新分配的拷贝，调用方可以长期持有。
func Decode(packet []byte, maxBody int) (*Message, error) {
	if len(packet) < HeaderSize {
		return nil, fmt.Errorf("%w: got %d, need %d", ErrPacketTooShort, len(packet), HeaderSize)
	}
	if maxBody <= 0 || maxBody > MaxBodySize {
		maxBody = MaxBodySize
	}
	bodyLen := len(packet) - HeaderSize
	if bodyLen > maxBody {
		return nil, fmt.Errorf("%w: %d > %d", ErrBodyTooLarge, bodyLen, maxBody)
	}
	msg := &Message{
		Header: MessageHeader{
			Magic:    binary.BigEndian.Uint16(packet[0:2]),
			MsgType:  packet[2],
			Uid:      binary.BigEndian.Uint64(packet[3:11]),
			Sequence: binary.BigEndian.Uint32(packet[11:15]),
		},
	}
	if bodyLen > 0 {
		msg.Body = make([]byte, bodyLen)
		copy(msg.Body, packet[HeaderSize:])
	}
	return msg, nil
}
