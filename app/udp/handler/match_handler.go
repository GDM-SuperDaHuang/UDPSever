package handler

import (
	"context"

	"udpGo/protobuf/pbGo"
)

// MatchHandler 协议 1：匹配请求 MatchReq。
// 房间满员后创建 Match（独立 goroutine），由 Match 下发 MatchResq。
func (h *Handler) MatchHandler(_ context.Context, player *PlayerContext, req *pbGo.MatchReq) {
	if player.Uid == 0 {
		h.logger.Warn("MatchHandler invalid uid 0", "from", player.RemoteAddr)
		return
	}
	h.manager.enqueueRoom(req.RoomType, req.HeroType, player.Uid, player.RemoteAddr, player.Sequence, player.sender)
}
