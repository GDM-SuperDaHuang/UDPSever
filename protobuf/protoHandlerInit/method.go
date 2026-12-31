package protoHandlerInit

// 必须大写
var ProtoIdToMethodMap = map[uint16]string{
	1: "MatchHandler",
	2: "ReadyReqHandler",
	3: "InputHandler",
	5: "EndHandler",
}

// 推送信息 协议id（服务器主动广播，不属于 请求->处理方法 映射）
const (
	FrameSyncPush uint16 = 4 // 帧同步广播 FrameSyncPacket
)
