package handler

import (
	"context"

	"udpGo/protobuf/pbGo"
)

// InputHandler 协议 3：客户端帧输入上报 InputReq（当前帧 + 历史冗余帧）。
// 只做投递，真正的合并 / 提交 / 广播在 Match 协程中完成。
func (h *Handler) InputHandler(_ context.Context, player *PlayerContext, req *pbGo.InputReq) {
	if player.Uid == 0 || req.MatchID == 0 {
		return
	}
	h.manager.RouteInput(req.MatchID, player.Uid, player.Sequence, player.RemoteAddr, req.Inputs, req.RecoverFrom)
}
