// Package constValue 存放业务层常量（协议号、默认魔数等）。
package constValue

import "udpGo/protobuf/protoHandlerInit"

const (
	// 与 protobuf/protoHandlerInit/method.go 中的协议号保持一致。
	// 请求与响应共用同一个 MsgType，通过方向区分：
	//   MsgTypeMatch    客户端->服务器 MatchReq   ；服务器->客户端 MatchResq
	//   MsgTypeReady    客户端->服务器 ReadyReq   ；服务器->客户端 ReadyResq（广播）
	//   MsgTypeInput    客户端->服务器 InputReq
	//   MsgTypeFrameSync 服务器->客户端 FrameSyncPacket（广播）
	MsgTypeMatch     uint8 = 1
	MsgTypeReady     uint8 = 2
	MsgTypeInput     uint8 = 3
	MsgTypeEnd       uint8 = 5 // EndReq / EndResq
	MsgTypeFrameSync uint8 = uint8(protoHandlerInit.FrameSyncPush)

	// 与 input.proto 中的 PlayerInfo.heroType 一致。0 表示未指定。
	HeroOrangeTabby uint32 = 1
	HeroTabby       uint32 = 2
	HeroMilk        uint32 = 3
	HeroCalico      uint32 = 4
	HeroBlue        uint32 = 5

	// DefaultPlayerCount 未配置 roomType 0 时兼容旧客户端
	DefaultPlayerCount = 6
	// FrameRate 逻辑帧率 60Hz
	FrameRate = 60
	// DefaultMagic 默认消息魔数
	DefaultMagic uint16 = 0x55AA
)
