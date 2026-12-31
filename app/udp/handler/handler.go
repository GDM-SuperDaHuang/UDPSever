// Package handler 是 UDP 业务层：匹配、准备、帧同步。
//
// 与底层的关系：
//   - 通过 transport.Handler 接收已解包、已校验魔数的请求；
//   - 通过 transport.Sender 回包 / 广播，不直接接触 gnet 或 socket；
//   - 协议号 -> 方法名 的映射来自 protobuf/protoHandlerInit，启动时反射注册，
//     与 gameServerGo 的 protoHandlerInit 用法保持一致。
package handler

import (
	"context"
	"log/slog"
	"net"
	"reflect"
	"runtime/debug"

	"google.golang.org/protobuf/proto"

	"udpGo/internal/inputwire"
	"udpGo/protobuf/pbGo"
	"udpGo/protobuf/protoHandlerInit"
	"udpGo/transport"
)

// PlayerContext 仅描述当前数据报的发送者，不持有对局中的 Player 状态。
type PlayerContext struct {
	Uid        uint64
	RemoteAddr *net.UDPAddr
	Sequence   uint32
	sender     transport.Sender
}

type handlerMethod struct {
	fn          reflect.Value
	reqType     reflect.Type
	directInput bool
}

// Handler 业务层入口，实现 transport.Handler。
type Handler struct {
	cfg     Config
	logger  *slog.Logger
	manager *MatchManager
	methods map[uint16]handlerMethod
}

// New 创建业务层处理器。
func New(cfg Config) *Handler {
	cfg = cfg.withDefaults()
	h := &Handler{
		cfg:    cfg,
		logger: cfg.Logger,
	}
	h.manager = NewMatchManager(cfg, h.logger)
	h.methods = h.buildMethodMap()
	return h
}

// buildMethodMap 根据方法的第三个参数确定每个协议的 protobuf 请求类型。
func (h *Handler) buildMethodMap() map[uint16]handlerMethod {
	methods := make(map[uint16]handlerMethod, len(protoHandlerInit.ProtoIdToMethodMap))
	val := reflect.ValueOf(h)
	for id, name := range protoHandlerInit.ProtoIdToMethodMap {
		fn := val.MethodByName(name)
		if !fn.IsValid() {
			h.logger.Error("proto handler method not found", "protoId", id, "method", name)
			continue
		}
		t := fn.Type()
		if t.NumIn() != 3 || t.NumOut() != 0 ||
			t.In(0) != reflect.TypeFor[context.Context]() || t.In(1) != reflect.TypeFor[*PlayerContext]() ||
			t.In(2).Kind() != reflect.Pointer || !t.In(2).Implements(reflect.TypeFor[proto.Message]()) {
			h.logger.Error("invalid proto handler signature", "protoId", id, "method", name)
			continue
		}
		methods[id] = handlerMethod{fn: fn, reqType: t.In(2).Elem(), directInput: name == "InputHandler"}
	}
	return methods
}

// Handle 实现 transport.Handler：按 MsgType 查找处理方法并调用。
func (h *Handler) Handle(ctx context.Context, req *transport.Request, sender transport.Sender) {
	if req == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	method, ok := h.methods[uint16(req.Header.MsgType)]
	if !ok {
		h.logger.Debug("no handler for msgType", "msgType", req.Header.MsgType, "uid", req.Header.Uid)
		return
	}
	defer func() {
		if r := recover(); r != nil {
			h.logger.Error("handler panic",
				"msgType", req.Header.MsgType, "uid", req.Header.Uid,
				"panic", r, "stack", string(debug.Stack()))
		}
	}()
	// 每名玩家每秒上报 60 次，输入协议走静态调用，其余协议仍按注册表分发。
	var msg proto.Message
	if method.directInput {
		if in, ok := inputwire.Parse(req.Body); ok {
			h.manager.routeFrames(req.Header.Uid, req.Header.Sequence, req.From, &in)
			return
		}
		msg = &pbGo.InputReq{}
	} else {
		msg = reflect.New(method.reqType).Interface().(proto.Message)
	}
	if err := proto.Unmarshal(req.Body, msg); err != nil {
		h.logger.Warn("unmarshal failed", "msgType", req.Header.MsgType, "uid", req.Header.Uid, "err", err)
		return
	}
	player := &PlayerContext{
		Uid: req.Header.Uid, RemoteAddr: req.From,
		Sequence: req.Header.Sequence, sender: sender,
	}
	if method.directInput {
		h.InputHandler(ctx, player, msg.(*pbGo.InputReq))
		return
	}
	method.fn.Call([]reflect.Value{reflect.ValueOf(ctx), reflect.ValueOf(player), reflect.ValueOf(msg)})
}

// Shutdown 停止所有 Match 协程，等待它们退出。
func (h *Handler) Shutdown(ctx context.Context) error {
	return h.manager.Stop(ctx)
}
