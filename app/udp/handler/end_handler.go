package handler

import (
	"context"
	"net"
	"slices"
	"strings"
	"time"

	"udpGo/common/constValue"
	"udpGo/protobuf/pbGo"
)

type endMsg struct {
	slot  int
	addr  *net.UDPAddr
	seq   uint32
	frame uint32
	lives []uint32
}

func (m *Match) maxLives() uint32 {
	return m.cfg.Rooms[m.players[0].roomType].MaxLives
}

// 战斗由客户端逐帧模拟。活跃席位过半报告相同的稳定帧和余命才结算。
func (m *Match) agreeResult(msg endMsg, latest uint32) bool {
	if msg.frame < m.startFrame || msg.frame > m.stableFrame || len(msg.lives) != len(m.players) {
		return false
	}
	var alive [2]bool
	limit := m.maxLives()
	for i, n := range msg.lives {
		if n > limit {
			return false
		}
		if n > 0 {
			alive[i/(len(m.players)/2)] = true
		}
	}
	if alive[0] && alive[1] {
		return false
	}
	if m.results == nil {
		m.results = make(map[int]endMsg)
	}
	m.results[msg.slot] = msg
	m.players[msg.slot].lastInput = latest
	active, agree := 0, 0
	for i, p := range m.players {
		if latest-max(p.lastInput, m.startFrame-1) > 3*constValue.FrameRate {
			continue
		}
		active++
		r := m.results[i]
		if r.frame == msg.frame && slices.Equal(r.lives, msg.lives) {
			agree++
		}
	}
	return agree > active/2
}

func (h *Handler) EndHandler(_ context.Context, player *PlayerContext, req *pbGo.EndReq) {
	id := req.GetRoomInfo().GetMatchID()
	if id == 0 || player.RemoteAddr == nil {
		return
	}
	mgr := h.manager
	mgr.mu.Lock()
	match := mgr.playerMatch[player.Uid]
	mgr.mu.Unlock()
	if match == nil || match.id != id || time.Now().UnixMilli() < match.startTime || len(req.Lives) > len(match.players) {
		return
	}
	// 地址由对局协程校验和更新，重复请求不阻塞 UDP 事件循环。
	select {
	case match.endCh <- endMsg{slot: match.slotByUID[player.Uid], addr: cloneAddr(player.RemoteAddr), seq: player.Sequence, frame: req.ResultFrame, lives: slices.Clone(req.Lives)}:
	default:
	}
}

func (m *Match) finish(latestFrame uint32, reason pbGo.EndResq_Reason, lives []uint32, frames []*pbGo.SyncFrame) {
	m.manager.removeMatch(m)
	m.broadcast(constValue.MsgTypeEnd, &pbGo.EndResq{
		MatchID:  m.id,
		EndFrame: latestFrame,
		Reason:   reason,
		Lives:    lives,
		Frames:   frames,
	})
	m.logger.Info("battle finished", "reason", strings.ToLower(reason.String()), "latestFrame", latestFrame)
}
