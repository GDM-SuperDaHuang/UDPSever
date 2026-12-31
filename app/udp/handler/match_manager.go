package handler

import (
	"context"
	"log/slog"
	"net"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	"udpGo/common/constValue"
	"udpGo/internal/inputwire"
	"udpGo/protobuf/pbGo"
	"udpGo/transport"
)

// Player 对应 udp.txt 中的 Player：业务层的玩家信息（Uid + 地址）。
type Player struct {
	roomType   uint32
	heroType   uint32
	Uid        uint64
	RemoteAddr *net.UDPAddr

	sender       transport.Sender // 回包用（所有玩家共享同一个底层 Sender）
	matchSeq     uint32           // 该玩家 MatchReq 的序列号，MatchResq 原样带回
	joinedAt     time.Time
	addrSeq      uint32
	hasAddrSeq   bool
	lastRecovery time.Time
	lastInput    uint32
	slot         int // 在 Match 中的位置，等待队列中为 -1
}

// MatchManager 管理匹配队列与所有运行中的 Match。
// 只在取放 map / 队列时持锁；帧调度、广播都在各自的 Match 协程内完成。
type MatchManager struct {
	cfg    Config
	logger *slog.Logger
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu          sync.Mutex
	stopped     bool
	waiting     map[uint32][]*Player // 每种房间独立 FIFO
	waitingSet  map[uint64]*Player
	matches     map[uint32]*Match
	playerMatch map[uint64]*Match
	nextMatchID uint32
	cancelled   map[uint32]*cancelledReady
}

func NewMatchManager(cfg Config, logger *slog.Logger) *MatchManager {
	ctx, cancel := context.WithCancel(context.Background())
	m := &MatchManager{
		cfg:         cfg,
		logger:      logger,
		ctx:         ctx,
		cancel:      cancel,
		waitingSet:  make(map[uint64]*Player),
		waiting:     make(map[uint32][]*Player),
		matches:     make(map[uint32]*Match),
		cancelled:   make(map[uint32]*cancelledReady),
		playerMatch: make(map[uint64]*Match),
	}
	m.wg.Add(1)
	go m.janitor()
	return m
}

func cloneAddr(addr *net.UDPAddr) *net.UDPAddr {
	if addr == nil {
		return nil
	}
	c := *addr
	if addr.IP != nil {
		c.IP = append(net.IP(nil), addr.IP...)
	}
	return &c
}

// sameIP 判断两个地址的 IP 是否一致（忽略端口，兼容 NAT 端口漂移）。
// 任一方 IP 缺失时视为一致，不做限制。
func sameIP(a, b *net.UDPAddr) bool {
	if a == nil || b == nil || len(a.IP) == 0 || len(b.IP) == 0 {
		return true
	}
	return a.IP.Equal(b.IP)
}

// Enqueue 处理 MatchReq：
//   - 已在某个对局中：幂等重发 MatchResq；
//   - 已在等待队列：刷新地址 / 序列号；
//   - 新玩家：入队，满员立即创建 Match 并启动其 goroutine。
func (m *MatchManager) Enqueue(uid uint64, addr *net.UDPAddr, seq uint32, sender transport.Sender) {
	m.enqueueRoom(0, 0, uid, addr, seq, sender)
}

func (m *MatchManager) enqueueRoom(roomType, heroType uint32, uid uint64, addr *net.UDPAddr, seq uint32, sender transport.Sender) {
	if heroType < constValue.HeroOrangeTabby || heroType > constValue.HeroBlue {
		heroType = constValue.HeroOrangeTabby
	}
	room, ok := m.cfg.Rooms[roomType]
	if !ok && roomType == 0 {
		room.PlayerCount = constValue.DefaultPlayerCount
	}
	if room.PlayerCount < 2 {
		return
	}
	if uid == 0 || addr == nil || sender == nil {
		return
	}
	now := time.Now()

	m.mu.Lock()
	if m.stopped {
		m.mu.Unlock()
		return
	}
	// 已在某个对局中：幂等重发 MatchResq。
	// 若对局已到结束时间但 Match 协程尚未完成清理，则视为已结束，按新请求重新入队。
	if match, ok := m.playerMatch[uid]; ok {
		if now.UnixMilli() < match.startTime+match.cfg.MatchDuration.Milliseconds() {
			resq := match.resq()
			m.mu.Unlock()
			m.replyMatchResq(sender, addr, seq, resq)
			return
		}
		delete(m.playerMatch, uid)
	}
	m.expireWaitingLocked(now)
	// 同一 UID 只能排一个队，重试保留首次选择的房间和英雄。
	if p, ok := m.waitingSet[uid]; ok {
		if p.roomType == roomType {
			if !sameIP(p.RemoteAddr, addr) {
				m.mu.Unlock()
				m.logger.Warn("MatchReq from unexpected ip for waiting uid, drop", "uid", uid, "from", addr)
				return
			}
			p.RemoteAddr = cloneAddr(addr)
			p.sender = sender
			p.matchSeq = seq
			m.mu.Unlock()
			return
		}
		m.mu.Unlock()
		return
	}

	p := &Player{
		roomType:   roomType,
		heroType:   heroType,
		Uid:        uid,
		RemoteAddr: cloneAddr(addr),
		sender:     sender,
		matchSeq:   seq,
		joinedAt:   now,
		slot:       -1,
	}
	group := append(m.waiting[roomType], p)
	m.waitingSet[uid] = p
	if len(group) < room.PlayerCount {
		m.waiting[roomType] = group
		waiting := len(group)
		m.mu.Unlock()
		m.logger.Debug("player waiting for match", "uid", uid, "waiting", waiting)
		return
	}

	// 满员：按入队顺序分配 Slot
	delete(m.waiting, roomType)
	for _, gp := range group {
		delete(m.waitingSet, gp.Uid)
	}
	match := m.newMatchLocked(group)
	m.wg.Add(1) // 持锁 Add，避免与 Stop 的 Wait 竞争
	m.mu.Unlock()

	go func() {
		defer m.wg.Done()
		match.run(m.ctx)
	}()
}

// expireWaitingLocked 清理队首已超时的等待玩家，调用方必须持有 m.mu。
func (m *MatchManager) expireWaitingLocked(now time.Time) {
	for room, queue := range m.waiting {
		for len(queue) > 0 && now.Sub(queue[0].joinedAt) > m.cfg.WaitTimeout {
			old := queue[0]
			queue = queue[1:]
			delete(m.waitingSet, old.Uid)
			m.logger.Debug("waiting player expired", "uid", old.Uid)
		}
		if len(queue) == 0 {
			delete(m.waiting, room)
		} else {
			m.waiting[room] = queue
		}
	}
}

// janitor 定期清理等待队列中已超时的玩家（不再依赖新玩家入队触发清理）。
func (m *MatchManager) janitor() {
	defer m.wg.Done()
	interval := m.cfg.WaitTimeout / 2
	if interval > time.Second {
		interval = time.Second
	}
	if interval < 50*time.Millisecond {
		interval = 50 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case now := <-ticker.C:
			m.mu.Lock()
			if !m.stopped {
				m.expireWaitingLocked(now)
				for id, result := range m.cancelled {
					if !now.Before(result.expires) {
						delete(m.cancelled, id)
					}
				}
			}
			m.mu.Unlock()
		}
	}
}

// newMatchLocked 创建 Match 并登记索引，调用方必须持有 m.mu。
func (m *MatchManager) newMatchLocked(group []*Player) *Match {
	m.nextMatchID++
	if m.nextMatchID == 0 {
		m.nextMatchID++
	}
	now := time.Now()
	cfg := m.cfg
	if duration := cfg.Rooms[group[0].roomType].Duration; duration > 0 {
		cfg.MatchDuration = duration
	}
	match := &Match{
		manager:    m,
		logger:     m.logger.With("matchID", m.nextMatchID),
		cfg:        cfg,
		endCh:      make(chan endMsg, len(group)),
		id:         m.nextMatchID,
		startFrame: m.cfg.StartFrame,
		serverTime: now.UnixMilli(),
		startTime:  now.Add(m.cfg.StartDelay).UnixMilli(),
		players:    group,
		slotByUID:  make(map[uint64]int, len(group)),
		sender:     group[0].sender,
		readyCh:    make(chan readyMsg, m.cfg.ReadyQueueSize),
		inputCh:    make(chan inputMsg, m.cfg.InputQueueSize),
	}
	for i, p := range group {
		p.slot = i
		match.slotByUID[p.Uid] = i
	}
	m.matches[match.id] = match
	for _, p := range group {
		m.playerMatch[p.Uid] = match
	}
	return match
}

// 取消后只保留短期重试所需的信息，不保留对局、输入队列或发送器。
type cancelledReady struct {
	expires   time.Time
	addresses map[uint64]*net.UDPAddr
	lastReply map[uint64]time.Time
}

func (m *MatchManager) MarkReady(matchID uint32, uid uint64, seq uint32, addr *net.UDPAddr, sender transport.Sender) {
	m.mu.Lock()
	match := m.playerMatch[uid]
	if match != nil && match.id == matchID {
		m.mu.Unlock()
		match.postReady(readyMsg{uid: uid, seq: seq, addr: cloneAddr(addr)})
		return
	}
	result := m.cancelled[matchID]
	now := time.Now()
	if result == nil || !now.Before(result.expires) || addr == nil || sender == nil ||
		result.addresses[uid] == nil || !sameIP(result.addresses[uid], addr) ||
		now.Sub(result.lastReply[uid]) < readyRetryInterval {
		m.mu.Unlock()
		return
	}
	result.lastReply[uid] = now
	m.mu.Unlock()
	sendPush(m.logger, sender, addr, constValue.MsgTypeReady, readyResult(matchID, len(result.addresses), nil))
}

const maxInputsPerReq = inputwire.MaxFrames

// RouteInput 把 InputReq 投递给对应 Match（校验 MatchID 与玩家归属）。
func (m *MatchManager) RouteInput(matchID uint32, uid uint64, seq uint32, addr *net.UDPAddr, inputs []*pbGo.FrameInput, recoverFrom uint32) {
	var in inputwire.Request
	in.MatchID, in.RecoverFrom = matchID, recoverFrom
	for _, f := range inputs {
		if f == nil {
			continue
		}
		in.Frames[in.Count] = inputwire.Frame{Number: f.Frame, Input: f.Input}
		in.Count++
		if in.Count == maxInputsPerReq {
			break
		}
	}
	m.routeFrames(uid, seq, addr, &in)
}

func (m *MatchManager) routeFrames(uid uint64, seq uint32, addr *net.UDPAddr, in *inputwire.Request) {
	if uid == 0 || in.MatchID == 0 {
		return
	}
	m.mu.Lock()
	match := m.matches[in.MatchID]
	m.mu.Unlock()
	if match == nil || !match.hasPlayer(uid) {
		return
	}
	// 只保留实际输入和独立地址，避免把 gnet 的读缓冲传给房间协程。
	copied := make([]frameInput, in.Count)
	for i, f := range in.Frames[:in.Count] {
		copied[i] = frameInput{frame: f.Number, input: f.Input}
	}
	match.postInput(inputMsg{uid: uid, seq: seq, recoverFrom: in.RecoverFrom, addr: cloneAddr(addr), inputs: copied})
}

// removeMatch Match 结束时清理索引（由 Match 协程调用，可重复调用）。
func (m *MatchManager) removeMatch(match *Match) {
	m.mu.Lock()
	if match.removed {
		m.mu.Unlock()
		return
	}
	match.removed = true
	if match.readyFailed {
		result := &cancelledReady{
			expires:   time.Now().Add(5 * time.Second),
			addresses: make(map[uint64]*net.UDPAddr, len(match.players)),
			lastReply: make(map[uint64]time.Time),
		}
		for _, p := range match.players {
			result.addresses[p.Uid] = cloneAddr(p.RemoteAddr)
		}
		m.cancelled[match.id] = result
	}
	if m.matches[match.id] == match {
		delete(m.matches, match.id)
	}
	for _, p := range match.players {
		if m.playerMatch[p.Uid] == match {
			delete(m.playerMatch, p.Uid)
		}
	}
	m.mu.Unlock()
	match.logger.Info("match removed")
}

// Stop 取消所有 Match 并等待其退出。
func (m *MatchManager) Stop(ctx context.Context) error {
	m.mu.Lock()
	m.stopped = true
	m.cancel()
	m.mu.Unlock()

	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *MatchManager) replyMatchResq(sender transport.Sender, addr *net.UDPAddr, seq uint32, resq *pbGo.MatchResq) {
	if sender == nil || addr == nil || resq == nil {
		return
	}
	body, err := proto.Marshal(resq)
	if err != nil {
		m.logger.Error("marshal MatchResq failed", "err", err)
		return
	}
	if err := sender.Send(addr, constValue.MsgTypeMatch, 0, seq, body); err != nil {
		m.logger.Warn("send MatchResq failed", "addr", addr, "err", err)
	}
}
