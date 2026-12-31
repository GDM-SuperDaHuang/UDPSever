package handler

import (
	"context"
	"log/slog"
	"net"
	"slices"
	"time"

	"google.golang.org/protobuf/proto"

	"udpGo/common/constValue"
	"udpGo/protobuf/pbGo"
	"udpGo/transport"
)

type readyMsg struct {
	seq  uint32
	uid  uint64
	addr *net.UDPAddr
}

// frameInput 业务层内部的单帧输入（从 pbGo.FrameInput 拆出，避免跨 goroutine 持有 protobuf 对象）。
type frameInput struct {
	frame uint32
	input uint32
}

type inputMsg struct {
	seq, recoverFrom uint32
	uid              uint64
	addr             *net.UDPAddr
	inputs           []frameInput
}

// frameRecord 一帧权威输入；只由所属 Match 的 goroutine 读写。
type frameRecord struct {
	frame  uint32
	inputs []uint32
	filled []bool // 是否收到了该位置的明确输入（区分"没收到"与"输入为 0"）
	valid  bool
	wire   pbGo.SyncFrame
}

// 只在对局协程内借用，广播和补帧在修改下一帧前同步完成 Marshal。
// Inputs 与环形缓冲共享，迟到补全也会直接反映到下一次编码中。
func (r *frameRecord) toPB() *pbGo.SyncFrame {
	r.wire.Inputs = r.inputs
	r.wire.Frame = r.frame
	return &r.wire
}

// pendingFrame 尚未到提交时刻的帧输入收集桶。
type pendingFrame struct {
	seq    []uint32
	inputs []uint32
	filled []bool
}

// Match 对应 udp.txt 中的 Match：一局对战，独占一个 goroutine 运行。
//
// 生命周期：
//  1. 下发 MatchResq（MatchID / StartFrame / ServerTime / StartTime / DurationSeconds）；
//  2. 准备阶段：收集 ReadyReq，全员准备则广播 ReadyResq(全员信息)；
//     到 StartTime-1s 仍未全员准备则广播 ReadyResq(全员空位置) 并结束；
//  3. 等待 StartTime；
//  4. 战斗阶段：固定 60Hz 推进帧号，在固定提交时刻合并 所有玩家输入并广播 FrameSyncPacket，
//     保存最近 64 帧；对已提交帧的迟到输入补全后直接广播转发。
type Match struct {
	manager *MatchManager
	logger  *slog.Logger
	cfg     Config

	id         uint32
	startFrame uint32
	serverTime int64 // 毫秒时间戳
	startTime  int64 // 毫秒时间戳，约定战斗开始时间

	players   []*Player // 下标即 Slot
	slotByUID map[uint64]int
	sender    transport.Sender

	readyCh chan readyMsg
	inputCh chan inputMsg
	endCh   chan endMsg

	removed bool // 是否已从 manager 索引移除（受 manager.mu 保护，见 MatchManager.removeMatch）

	// 以下字段仅由 Match 协程访问
	readyFailed    bool
	lastReadyBcast time.Time            // 最近一次 ReadyResq 广播时间，用于重发限流
	sparePending   *pendingFrame        // 已提交的输入桶，留给下一帧复用
	syncPacket     pbGo.FrameSyncPacket // 只借给同步编码，复用帧指针列表
	stableFrame    uint32
	results        map[int]endMsg
}

func (m *Match) run(ctx context.Context) {
	defer m.manager.removeMatch(m)
	m.logger.Info("match created",
		"players", len(m.players), "startFrame", m.startFrame,
		"serverTime", m.serverTime, "startTime", m.startTime)

	m.sendMatchResq()
	if !m.waitReady(ctx) {
		return
	}
	if !m.waitStartTime(ctx) {
		return
	}
	m.runBattle(ctx)
}

func (m *Match) resq() *pbGo.MatchResq {
	return &pbGo.MatchResq{
		MatchID:         m.id,
		StartFrame:      m.startFrame,
		ServerTime:      time.Now().UnixMilli(),
		StartTime:       m.startTime,
		DurationSeconds: uint32((m.cfg.MatchDuration + time.Second - 1) / time.Second),
		MaxLives:        m.maxLives(),
	}
}

func (m *Match) hasPlayer(uid uint64) bool {
	_, ok := m.slotByUID[uid]
	return ok
}

func (m *Match) postReady(msg readyMsg) {
	select {
	case m.readyCh <- msg:
	default:
		m.logger.Warn("ready queue full, drop ReadyReq", "uid", msg.uid)
	}
}

func (m *Match) postInput(msg inputMsg) {
	select {
	case m.inputCh <- msg:
	default:
		m.logger.Warn("input queue full, drop InputReq", "uid", msg.uid)
	}
}

func (m *Match) playerSender(p *Player) transport.Sender {
	if p.sender != nil {
		return p.sender
	}
	return m.sender
}

func (m *Match) sendMatchResq() {
	body, err := proto.Marshal(m.resq())
	if err != nil {
		m.logger.Error("marshal MatchResq failed", "err", err)
		return
	}
	for _, p := range m.players {
		sender := m.playerSender(p)
		if sender == nil || p.RemoteAddr == nil {
			continue
		}
		if err := sender.Send(p.RemoteAddr, constValue.MsgTypeMatch, 0, p.matchSeq, body); err != nil {
			m.logger.Warn("send MatchResq failed", "uid", p.Uid, "addr", p.RemoteAddr, "err", err)
		}
	}
}

// broadcast 把同一个 protobuf 消息编码一次后发给全部玩家。
// 服务器主动推送：Header.Uid=0，Sequence=0。
func (m *Match) broadcast(msgType uint8, msg proto.Message) {
	body, err := proto.Marshal(msg)
	if err != nil {
		m.logger.Error("marshal broadcast failed", "msgType", msgType, "err", err)
		return
	}
	broadcast := transport.NewBroadcast(msgType, body)
	for _, p := range m.players {
		sender := m.playerSender(p)
		if sender == nil || p.RemoteAddr == nil {
			continue
		}
		if err := broadcast.SendTo(sender, p.RemoteAddr); err != nil {
			m.logger.Debug("broadcast send failed", "uid", p.Uid, "addr", p.RemoteAddr, "msgType", msgType, "err", err)
		}
	}
}

// waitReady 准备阶段。
// 全员准备好 -> 广播 所有位置都有 PlayerInfo 的 ReadyResq，返回 true；
// 到 StartTime-ReadyAhead 仍未全员准备 -> 广播 全员空位置的 ReadyResq（全部为 false），返回 false。
func (m *Match) waitReady(ctx context.Context) bool {
	deadline := time.UnixMilli(m.startTime).Add(-m.cfg.ReadyAhead)
	wait := time.Until(deadline)
	if wait < 0 {
		wait = 0
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()

	ready := make([]bool, len(m.players))
	readyCount := 0
	markReady := func(msg readyMsg) bool {
		slot, ok := m.slotByUID[msg.uid]
		if !ok || !m.players[slot].updateAddr(msg.addr, msg.seq) || ready[slot] {
			return false
		}
		ready[slot] = true
		readyCount++
		return readyCount == len(m.players)
	}

	for {
		select {
		case msg := <-m.readyCh:
			if markReady(msg) {
				m.broadcastReady(true)
				m.logger.Info("all players ready", "startTime", m.startTime)
				return true
			}
		case <-timer.C:
			// 截止时间到：先把同时到达的 ReadyReq 处理完再判定
			for {
				select {
				case msg := <-m.readyCh:
					if markReady(msg) {
						m.broadcastReady(true)
						m.logger.Info("all players ready at deadline", "startTime", m.startTime)
						return true
					}
				default:
					// 先从索引摘除，避免准备失败的瞬间玩家重发 MatchReq 拿到旧对局的 MatchResq
					m.readyFailed = true
					m.manager.removeMatch(m)
					m.broadcastReady(false)
					m.logger.Info("ready timeout, match cancelled", "readyCount", readyCount)
					return false
				}
			}
		case <-ctx.Done():
			return false
		}
	}
}

const readyRetryInterval = 200 * time.Millisecond

// uint32 自增序号允许回绕，假设乱序跨度小于半个序号空间。
func newer(seq, prev uint32) bool { return int32(seq-prev) > 0 }

// 旧包仍可能补全输入，但不能把回包地址改回旧端口。
func (p *Player) updateAddr(addr *net.UDPAddr, seq uint32) bool {
	if addr == nil {
		return true
	}
	if !sameIP(p.RemoteAddr, addr) {
		return false
	}
	if !p.hasAddrSeq || seq == p.addrSeq || newer(seq, p.addrSeq) {
		p.RemoteAddr, p.addrSeq, p.hasAddrSeq = addr, seq, true
	}
	return true
}

func readyResult(id uint32, count int, players []*Player) *pbGo.ReadyResq {
	r := &pbGo.ReadyResq{MatchID: id, PlayerInfos: make([]*pbGo.PlayerInfo, count)}
	for i := range r.PlayerInfos {
		info := &pbGo.PlayerInfo{}
		if i < len(players) {
			info.Uid = int64(players[i].Uid)
			info.HeroType = players[i].heroType
		}
		r.PlayerInfos[i] = info
	}
	return r
}

func sendPush(logger *slog.Logger, sender transport.Sender, addr *net.UDPAddr, kind uint8, msg proto.Message) {
	if sender == nil || addr == nil {
		return
	}
	body, err := proto.Marshal(msg)
	if err == nil {
		err = sender.Send(addr, kind, 0, 0, body)
	}
	if err != nil {
		logger.Debug("send push failed", "msgType", kind, "err", err)
	}
}

func (m *Match) broadcastReady(success bool) {
	m.lastReadyBcast = time.Now()
	var players []*Player
	if success {
		players = m.players
	}
	m.broadcast(constValue.MsgTypeReady, readyResult(m.id, len(m.players), players))
}

func (m *Match) resendReady(msg readyMsg) {
	slot, ok := m.slotByUID[msg.uid]
	if !ok || !m.players[slot].updateAddr(msg.addr, msg.seq) || time.Since(m.lastReadyBcast) < readyRetryInterval {
		return
	}
	m.broadcastReady(true)
}

func (m *Match) waitStartTime(ctx context.Context) bool {
	wait := time.Until(time.UnixMilli(m.startTime))
	if wait <= 0 {
		return true
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			return true
		case msg := <-m.readyCh:
			m.resendReady(msg)
		case <-ctx.Done():
			return false
		}
	}
}

// runBattle 固定 60Hz 帧调度。
//
// 帧号与时间的关系（index 为相对帧序号，帧号 frame = startFrame + index）：
//
//	第 index 帧的输入收集窗口：[frameAt(index), frameAt(index+1))
//	第 index 帧的提交时刻：   frameAt(index+1)
//
// 到提交时刻时，把窗口内收集到的 所有玩家输入合并成权威帧（没收到输入的位置填 0），
// 写入 64 帧环形缓冲并广播 FrameSyncPacket（server_frame + 最近 4 帧，按帧号升序）。
func (m *Match) runBattle(ctx context.Context) {
	rate := uint64(constValue.FrameRate)
	startAt := time.UnixMilli(m.startTime)
	frameAt := func(index uint64) time.Time {
		return startAt.Add(time.Duration(index * uint64(time.Second) / rate))
	}
	endAt := startAt.Add(m.cfg.MatchDuration)

	ring := make([]frameRecord, m.cfg.RingSize) // 最近 RingSize(64) 帧权威输入
	pending := make(map[uint32]*pendingFrame)   // 未到提交时刻的输入收集桶
	latestFrame := m.startFrame - 1             // 最新已提交帧号（StartFrame >= 1）
	m.stableFrame = latestFrame
	nextIndex := uint64(0) // 下一个待提交帧的相对序号

	m.logger.Info("battle started", "startTime", m.startTime, "endTime", endAt.UnixMilli())

	// Go 1.25 的 Timer.Reset 可直接重置未到期的定时器。始终按绝对提交时刻唤醒。
	timer := time.NewTimer(time.Until(frameAt(1)))
	defer timer.Stop()
	for {
		// 提交前先处理已入队的输入，避免提交时刻 timer 与 inputCh 同时就绪时，
		// 窗口内已到达的输入被当成"迟到帧"先按 0 提交广播。
	drain:
		for i := 0; i < 64; i++ {
			select {
			case msg := <-m.inputCh:
				m.handleInput(msg, latestFrame, ring, pending)
			default:
				break drain
			}
		}
		now := time.Now()
		until := now
		if until.After(endAt) {
			until = endAt
		}
		// 每补满一个历史窗口就广播，避免更早的帧被覆盖或跳过。
		batch := 0
		for !frameAt(nextIndex + 1).After(until) {
			if ctx.Err() != nil {
				return
			}
			latestFrame = m.startFrame + uint32(nextIndex)
			m.commitFrame(latestFrame, ring, pending)
			nextIndex++
			batch++
			if batch == m.cfg.HistoryFrames {
				m.broadcastSync(latestFrame, m.collectRecent(latestFrame, ring))
				batch = 0
			}
		}
		if batch > 0 {
			m.broadcastSync(latestFrame, m.collectRecent(latestFrame, ring))
		}
		if !now.Before(endAt) {
			m.finish(latestFrame, pbGo.EndResq_TIMEOUT, nil, m.collectRecent(latestFrame, ring))
			return
		}

		nextWake := frameAt(nextIndex + 1)
		if endAt.Before(nextWake) {
			nextWake = endAt
		}
		timer.Reset(time.Until(nextWake))
		select {
		case <-ctx.Done():
			return
		case msg := <-m.inputCh:
			m.handleInput(msg, latestFrame, ring, pending)
		case msg := <-m.endCh:
			if m.players[msg.slot].updateAddr(msg.addr, msg.seq) {
				if m.maxLives() == 0 {
					m.finish(latestFrame, pbGo.EndResq_CLIENT, nil, nil)
					return
				}
				if m.agreeResult(msg, latestFrame) {
					m.finish(msg.frame, pbGo.EndResq_ELIMINATION, msg.lives, nil)
					return
				}
			}
		case msg := <-m.readyCh:
			m.resendReady(msg)
		case <-timer.C:
		}
	}
}

// commitFrame 在固定提交时刻把 pending 中同一帧号的 所有玩家输入合并为权威帧。
func (m *Match) commitFrame(frame uint32, ring []frameRecord, pending map[uint32]*pendingFrame) {
	rec := &ring[frame%uint32(len(ring))]
	rec.valid = true
	rec.frame = frame
	pf := pending[frame]
	if rec.inputs == nil {
		rec.inputs = make([]uint32, len(m.players))
		rec.filled = make([]bool, len(m.players))
	}
	rec.wire.LateMask = 0
	for slot := range m.players {
		rec.inputs[slot] = 0
		rec.filled[slot] = false
		if pf != nil && pf.filled[slot] {
			rec.inputs[slot] = pf.inputs[slot]
			rec.filled[slot] = true
		} else {
			rec.wire.LateMask |= 1 << slot
		}
	}
	// runBattle 逐帧提交，已提交帧的迟到输入只写入 ring。
	if pf != nil {
		delete(pending, frame)
		m.sparePending = pf
	}
	// 缺失的输入在移出环形缓冲前仍可补全，明确收到的零输入则已经确定。
	if frame-m.stableFrame > uint32(len(ring)) {
		m.stableFrame = frame - uint32(len(ring))
	}
	for m.stableFrame < frame {
		next := m.stableFrame + 1
		record := &ring[next%uint32(len(ring))]
		if !record.valid || record.frame != next || slices.Contains(record.filled, false) {
			break
		}
		m.stableFrame = next
	}
}

// collectRecent 取截至 latest 的最近 HistoryFrames 帧（按帧号升序），不足则返回已有帧。
func (m *Match) collectRecent(latest uint32, ring []frameRecord) []*pbGo.SyncFrame {
	n := m.cfg.HistoryFrames
	from := int64(latest) - int64(n) + 1
	if from < int64(m.startFrame) {
		from = int64(m.startFrame)
	}
	return m.collectRange(uint32(from), latest, ring)
}

// 返回值只在下一次 collectRange 前有效，补发、结算和广播均在本协程内先完成编码。
func (m *Match) collectRange(first, latest uint32, ring []frameRecord) []*pbGo.SyncFrame {
	out := m.syncPacket.Frames[:0]
	if cap(out) < m.cfg.HistoryFrames {
		out = make([]*pbGo.SyncFrame, 0, m.cfg.HistoryFrames)
	}
	for f := int64(first); f <= int64(latest); f++ {
		rec := &ring[uint32(f)%uint32(len(ring))]
		if !rec.valid || rec.frame != uint32(f) {
			continue
		}
		out = append(out, rec.toPB())
	}
	m.syncPacket.Frames = out
	return out
}

func (m *Match) broadcastSync(serverFrame uint32, frames []*pbGo.SyncFrame) {
	pkt := &m.syncPacket
	pkt.MatchID, pkt.ServerFrame, pkt.StableFrame = m.id, serverFrame, m.stableFrame
	pkt.Frames = frames
	m.broadcast(constValue.MsgTypeFrameSync, pkt)
}

// handleInput 处理一条 InputReq（当前帧 + 历史冗余帧）。
//   - 帧号 > 最新已提交帧：放入 pending，等固定提交时刻统一合并提交；
//   - 帧号 <= 最新已提交帧：迟到/冗余输入，若该位置缺失则补全到 64 帧缓冲，
//     非零修正按连续历史窗口合并后立即广播。
func (m *Match) handleInput(msg inputMsg, latestFrame uint32, ring []frameRecord, pending map[uint32]*pendingFrame) {
	slot, ok := m.slotByUID[msg.uid]
	if !ok {
		return
	}
	p := m.players[slot]
	if !p.updateAddr(msg.addr, msg.seq) {
		return
	}
	p.lastInput = latestFrame
	if f := msg.recoverFrom; f != 0 && f >= m.startFrame && f <= latestFrame &&
		latestFrame-f < uint32(len(ring)) && time.Since(p.lastRecovery) >= time.Second/constValue.FrameRate {
		end := min(uint64(latestFrame), uint64(f)+uint64(m.cfg.HistoryFrames)-1)
		frames := m.collectRange(f, uint32(end), ring)
		if len(frames) > 0 {
			p.lastRecovery = time.Now()
			sendPush(m.logger, m.playerSender(p), p.RemoteAddr, constValue.MsgTypeFrameSync,
				&pbGo.FrameSyncPacket{MatchID: m.id, ServerFrame: latestFrame, Frames: frames})
		}
	}

	var changed [maxInputsPerReq]uint32
	updatedOld := changed[:0]
	for i := range msg.inputs {
		fi := &msg.inputs[i]
		f := fi.frame
		if f < m.startFrame {
			continue
		}
		if f <= latestFrame {
			if latestFrame-f >= uint32(len(ring)) {
				continue // 超出 64 帧保留窗口，丢弃
			}
			rec := &ring[f%uint32(len(ring))]
			if !rec.valid || rec.frame != f {
				continue
			}
			if rec.filled[slot] {
				continue // 该玩家此帧输入已存在，不重复广播
			}
			rec.inputs[slot] = fi.input
			rec.filled[slot] = true
			// 迟到的零值也要确认，以便推进 stableFrame，但并未改变广播过的输入。
			if fi.input != 0 {
				updatedOld = append(updatedOld, f)
			}
			continue
		}
		// 未提交帧：限制超前范围，避免被异常帧号撑爆 pending
		if f-latestFrame > m.cfg.MaxPendingAhead {
			continue
		}
		pf := pending[f]
		if pf == nil {
			pf, m.sparePending = m.sparePending, nil
			if pf == nil {
				n := len(m.players)
				pf = &pendingFrame{seq: make([]uint32, n), inputs: make([]uint32, n), filled: make([]bool, n)}
			} else {
				// 只有 filled 的位置才读取 inputs 和 seq。
				clear(pf.filled)
			}
			pending[f] = pf
		}
		if pf.filled[slot] && !newer(msg.seq, pf.seq[slot]) {
			continue
		}
		pf.seq[slot] = msg.seq
		pf.inputs[slot] = fi.input
		pf.filled[slot] = true
	}

	// 一个请求中的修正可以乱序且不连续。窗口内带上中间帧，保持旧客户端所需的连续性。
	slices.Sort(updatedOld)
	for len(updatedOld) > 0 {
		n := 1
		for n < len(updatedOld) && updatedOld[n]-updatedOld[0] < uint32(m.cfg.HistoryFrames) {
			n++
		}
		m.broadcastSync(latestFrame, m.collectRange(updatedOld[0], updatedOld[n-1], ring))
		updatedOld = updatedOld[n:]
	}
}
