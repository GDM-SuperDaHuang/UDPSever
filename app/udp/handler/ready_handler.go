package handler

import (
	"context"

	"udpGo/protobuf/pbGo"
)

// ReadyReqHandler 协议 2：准备 ReadyReq。
// 只把准备事件投递给玩家所在的 Match，ReadyResq 由 Match 协程统一广播。
func (h *Handler) ReadyReqHandler(_ context.Context, player *PlayerContext, req *pbGo.ReadyReq) {
	if player.Uid == 0 || req.MatchID == 0 {
		return
	}
	h.manager.MarkReady(req.MatchID, player.Uid, player.Sequence, player.RemoteAddr, player.sender)
}
