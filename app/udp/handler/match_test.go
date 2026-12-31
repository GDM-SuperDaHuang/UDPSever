package handler

import (
	"context"
	"io"
	"log/slog"
	"net"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"udpGo/common/constValue"
	"udpGo/pkg/protocol"
	"udpGo/protobuf/pbGo"
	"udpGo/protobuf/protoHandlerInit"
	"udpGo/transport"
)

type sentPacket struct {
	addr    *net.UDPAddr
	msgType uint8
	uid     uint64
	seq     uint32
	body    []byte
	at      time.Time
}

type fakeSender struct {
	mu      sync.Mutex
	packets []sentPacket
}

func (f *fakeSender) Send(addr *net.UDPAddr, msgType uint8, uid uint64, sequence uint32, body []byte) error {
	f.mu.Lock()
	f.packets = append(f.packets, sentPacket{
		addr: addr, msgType: msgType, uid: uid, seq: sequence,
		body: append([]byte(nil), body...), at: time.Now(),
	})
	f.mu.Unlock()
	return nil
}

func (f *fakeSender) snapshot() []sentPacket {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]sentPacket, len(f.packets))
	copy(out, f.packets)
	return out
}

func (f *fakeSender) waitFor(t *testing.T, timeout time.Duration, cond func([]sentPacket) bool) []sentPacket {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		pkts := f.snapshot()
		if cond(pkts) {
			return pkts
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for packets (got %d)", len(pkts))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func filterType(pkts []sentPacket, msgType uint8) []sentPacket {
	out := make([]sentPacket, 0, len(pkts))
	for _, p := range pkts {
		if p.msgType == msgType {
			out = append(out, p)
		}
	}
	return out
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func playerAddr(uid uint64) *net.UDPAddr {
	return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 20000 + int(uid)}
}

func sendReq(t *testing.T, h *Handler, sender transport.Sender, msgType uint8, uid uint64, seq uint32, msg proto.Message) {
	t.Helper()
	body, err := proto.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := &transport.Request{
		Header: protocol.MessageHeader{Magic: constValue.DefaultMagic, MsgType: msgType, Uid: uid, Sequence: seq},
		Body:   body,
		From:   playerAddr(uid),
	}
	h.Handle(context.Background(), req, sender)
}

func testInput(slot int, frame uint32) uint32 {
	return uint32(slot*7+int(frame%13)) % 16
}

func shutdownHandler(t *testing.T, h *Handler) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := h.Shutdown(ctx); err != nil {
		t.Errorf("shutdown: %v", err)
	}
}

func TestMethodMap(t *testing.T) {
	h := New(Config{Logger: discardLogger()})
	defer shutdownHandler(t, h)
	if len(h.methods) != len(protoHandlerInit.ProtoIdToMethodMap) {
		t.Fatalf("methods = %d, want %d", len(h.methods), len(protoHandlerInit.ProtoIdToMethodMap))
	}
	for id := range protoHandlerInit.ProtoIdToMethodMap {
		if _, ok := h.methods[id]; !ok {
			t.Fatalf("proto id %d not bound", id)
		}
	}
}

func TestMatchReadyAndFrameSync(t *testing.T) {
	cfg := Config{
		StartDelay:    700 * time.Millisecond,
		ReadyAhead:    250 * time.Millisecond,
		MatchDuration: 450 * time.Millisecond,
		Logger:        discardLogger(),
	}
	h := New(cfg)
	defer shutdownHandler(t, h)
	sender := &fakeSender{}

	// 1. 6 人匹配（其中 uid=1 重复发一次，验证幂等）
	choices := []uint32{0, 2, 3, 4, 5, 99}
	expected := []uint32{1, 2, 3, 4, 5, 1}
	for uid := uint64(1); uid <= 6; uid++ {
		sendReq(t, h, sender, constValue.MsgTypeMatch, uid, 100+uint32(uid), &pbGo.MatchReq{HeroType: choices[uid-1]})
		if uid == 2 {
			sendReq(t, h, sender, constValue.MsgTypeMatch, uid, 102, &pbGo.MatchReq{HeroType: 4})
		}
	}
	sendReq(t, h, sender, constValue.MsgTypeMatch, 1, 101, &pbGo.MatchReq{})

	pkts := sender.waitFor(t, 2*time.Second, func(p []sentPacket) bool {
		return len(filterType(p, constValue.MsgTypeMatch)) >= 7
	})
	var matchResq *pbGo.MatchResq
	seen := make(map[uint64]uint32)
	for _, p := range filterType(pkts, constValue.MsgTypeMatch) {
		if _, ok := seen[addrUID(p.addr)]; ok {
			continue
		}
		r := &pbGo.MatchResq{}
		if err := proto.Unmarshal(p.body, r); err != nil {
			t.Fatalf("unmarshal MatchResq: %v", err)
		}
		if r.MatchID == 0 || r.StartFrame == 0 || r.StartTime <= r.ServerTime {
			t.Fatalf("invalid MatchResq: %+v", r)
		}
		if p.uid != 0 {
			t.Fatalf("server push uid = %d, want 0", p.uid)
		}
		if want := 100 + uint32(addrUID(p.addr)); p.seq != want {
			t.Fatalf("MatchResq seq = %d, want %d (echo request seq)", p.seq, want)
		}
		if matchResq == nil {
			matchResq = r
		} else if r.MatchID != matchResq.MatchID || r.StartFrame != matchResq.StartFrame ||
			r.StartTime != matchResq.StartTime {
			t.Fatalf("MatchResq mismatch: %+v vs %+v", r, matchResq)
		}
		seen[addrUID(p.addr)] = r.MatchID
	}
	if len(seen) != 6 {
		t.Fatalf("MatchResq delivered to %d players, want 6", len(seen))
	}

	// 2. 6 人准备
	for uid := uint64(1); uid <= 6; uid++ {
		sendReq(t, h, sender, constValue.MsgTypeReady, uid, 200+uint32(uid), &pbGo.ReadyReq{MatchID: matchResq.MatchID})
	}
	pkts = sender.waitFor(t, 2*time.Second, func(p []sentPacket) bool {
		return len(filterType(p, constValue.MsgTypeReady)) >= 6
	})
	for _, p := range filterType(pkts, constValue.MsgTypeReady)[:6] {
		r := &pbGo.ReadyResq{}
		if err := proto.Unmarshal(p.body, r); err != nil {
			t.Fatalf("unmarshal ReadyResq: %v", err)
		}
		if len(r.PlayerInfos) != constValue.DefaultPlayerCount {
			t.Fatalf("ReadyResq slots = %d, want 6", len(r.PlayerInfos))
		}
		for slot, info := range r.PlayerInfos {
			if info == nil || info.Uid != int64(slot+1) {
				t.Fatalf("ReadyResq slot %d = %v, want uid %d", slot, info, slot+1)
			}
			if info.HeroType != expected[slot] {
				t.Fatalf("ReadyResq slot %d heroType = %d, want %d", slot, info.HeroType, expected[slot])
			}
		}
	}

	// 3. 到 StartTime 后按 60Hz 上报输入（当前帧 + 3 帧历史）
	startAt := time.UnixMilli(matchResq.StartTime)
	if d := time.Until(startAt); d > 0 {
		time.Sleep(d)
	}
	const inputTicks = 24
	ticker := time.NewTicker(time.Second / constValue.FrameRate)
	defer ticker.Stop()
	deadline := startAt.Add(time.Duration(inputTicks) * time.Second / constValue.FrameRate)
	for now := range ticker.C {
		if now.After(deadline) {
			break
		}
		elapsed := now.Sub(startAt)
		if elapsed < 0 {
			continue
		}
		k := uint64(elapsed) * constValue.FrameRate / uint64(time.Second)
		frame := matchResq.StartFrame + uint32(k)
		for slot := 0; slot < constValue.DefaultPlayerCount; slot++ {
			inputs := make([]*pbGo.FrameInput, 0, 4)
			for i := uint32(0); i < 4; i++ {
				if frame < matchResq.StartFrame+i {
					continue
				}
				f := frame - i
				inputs = append(inputs, &pbGo.FrameInput{Frame: f, Input: testInput(slot, f)})
			}
			sendReq(t, h, sender, constValue.MsgTypeInput, uint64(slot+1), 300+uint32(k),
				&pbGo.InputReq{MatchID: matchResq.MatchID, Inputs: inputs})
		}
	}
	time.Sleep(120 * time.Millisecond)

	// 4. 校验 FrameSyncPacket
	syncPkts := filterType(sender.snapshot(), constValue.MsgTypeFrameSync)
	if len(syncPkts) < inputTicks-3 {
		t.Fatalf("FrameSyncPacket count = %d, want >= %d", len(syncPkts), inputTicks-3)
	}
	var (
		maxServerFrame uint32
		fullMatch      int
		hasHistory4    bool
	)
	for _, p := range syncPkts {
		if p.uid != 0 || p.seq != 0 {
			t.Fatalf("server push header uid=%d seq=%d, want 0/0", p.uid, p.seq)
		}
		pkt := &pbGo.FrameSyncPacket{}
		if err := proto.Unmarshal(p.body, pkt); err != nil {
			t.Fatalf("unmarshal FrameSyncPacket: %v", err)
		}
		if pkt.MatchID != matchResq.MatchID {
			t.Fatal("wrong sync match")
		}
		if pkt.ServerFrame > maxServerFrame {
			maxServerFrame = pkt.ServerFrame
		}
		if len(pkt.Frames) == 0 || len(pkt.Frames) > 4 {
			t.Fatalf("frames len = %d, want 1..4", len(pkt.Frames))
		}
		if len(pkt.Frames) == 4 {
			hasHistory4 = true
		}
		prev := uint32(0)
		for i, sf := range pkt.Frames {
			if len(sf.Inputs) != constValue.DefaultPlayerCount {
				t.Fatalf("frame %d inputs len = %d, want 6", sf.Frame, len(sf.Inputs))
			}
			if i > 0 && sf.Frame != prev+1 {
				t.Fatalf("frames not ascending/contiguous: %d -> %d", prev, sf.Frame)
			}
			prev = sf.Frame
			all := true
			for slot := 0; slot < constValue.DefaultPlayerCount; slot++ {
				if sf.Inputs[slot] != testInput(slot, sf.Frame) {
					all = false
				}
			}
			if all {
				fullMatch++
			}
		}
		// 正常提交包以 server_frame 结束；迟到修正包也可以含多帧。
		last := pkt.Frames[len(pkt.Frames)-1].Frame
		if last > pkt.ServerFrame {
			t.Fatalf("bad FrameSyncPacket: server_frame=%d last=%d frames=%d", pkt.ServerFrame, last, len(pkt.Frames))
		}
	}
	if maxServerFrame < matchResq.StartFrame+inputTicks-3 {
		t.Fatalf("max server_frame = %d, want >= %d", maxServerFrame, matchResq.StartFrame+inputTicks-3)
	}
	if fullMatch == 0 {
		t.Fatalf("no frame matched all 6 slot inputs")
	}
	if !hasHistory4 {
		t.Fatalf("never observed 4-frame history packet")
	}

	// 5. 对局结束后自动清理
	cleanDeadline := time.Now().Add(2 * time.Second)
	for {
		h.manager.mu.Lock()
		n := len(h.manager.matches)
		h.manager.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(cleanDeadline) {
			t.Fatalf("match not cleaned up after battle end")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func addrUID(addr *net.UDPAddr) uint64 {
	return uint64(addr.Port - 20000)
}

func waitMatch(t *testing.T, sender *fakeSender) *pbGo.MatchResq {
	t.Helper()
	packets := sender.waitFor(t, 2*time.Second, func(p []sentPacket) bool { return len(filterType(p, constValue.MsgTypeMatch)) >= 6 })
	r := &pbGo.MatchResq{}
	if err := proto.Unmarshal(filterType(packets, constValue.MsgTypeMatch)[0].body, r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestReadyTimeoutBroadcastsAllFalse(t *testing.T) {
	cfg := Config{
		StartDelay:    500 * time.Millisecond,
		ReadyAhead:    200 * time.Millisecond,
		MatchDuration: 300 * time.Millisecond,
		Logger:        discardLogger(),
	}
	h := New(cfg)
	defer shutdownHandler(t, h)
	sender := &fakeSender{}

	for uid := uint64(1); uid <= 6; uid++ {
		sendReq(t, h, sender, constValue.MsgTypeMatch, uid, 1, &pbGo.MatchReq{})
	}
	matchResq := waitMatch(t, sender)

	// 只有 5 人准备
	for uid := uint64(1); uid <= 5; uid++ {
		sendReq(t, h, sender, constValue.MsgTypeReady, uid, 2, &pbGo.ReadyReq{MatchID: matchResq.MatchID})
	}
	pkts := sender.waitFor(t, 2*time.Second, func(p []sentPacket) bool {
		return len(filterType(p, constValue.MsgTypeReady)) >= 6
	})
	for _, p := range filterType(pkts, constValue.MsgTypeReady)[:6] {
		r := &pbGo.ReadyResq{}
		if err := proto.Unmarshal(p.body, r); err != nil {
			t.Fatalf("unmarshal ReadyResq: %v", err)
		}
		if len(r.PlayerInfos) != constValue.DefaultPlayerCount {
			t.Fatalf("ReadyResq slots = %d, want 6", len(r.PlayerInfos))
		}
		for slot, info := range r.PlayerInfos {
			if info == nil || info.Uid != 0 || info.HeroType != 0 {
				t.Fatalf("slot %d should be empty(false), got %v", slot, info)
			}
		}
	}

	// 失败后重试只向原玩家单播，并保留旧对局 ID。
	sendReq(t, h, sender, constValue.MsgTypeReady, 1, 3, &pbGo.ReadyReq{MatchID: matchResq.MatchID})
	replies := filterType(sender.snapshot(), constValue.MsgTypeReady)
	var retry pbGo.ReadyResq
	if len(replies) != 7 || addrUID(replies[6].addr) != 1 || proto.Unmarshal(replies[6].body, &retry) != nil ||
		retry.MatchID != matchResq.MatchID || len(retry.PlayerInfos) != 6 || retry.PlayerInfos[0].Uid != 0 {
		t.Fatal("missing cancellation retry")
	}
	// 准备失败后不能开始广播帧
	time.Sleep(200 * time.Millisecond)
	if n := len(filterType(sender.snapshot(), constValue.MsgTypeFrameSync)); n != 0 {
		t.Fatalf("got %d FrameSyncPacket after ready timeout, want 0", n)
	}

	// 对局已清理
	deadline := time.Now().Add(2 * time.Second)
	for {
		h.manager.mu.Lock()
		n := len(h.manager.matches)
		h.manager.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("cancelled match not cleaned up")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestHandleInputOldFrameFillAndPending 直接测试帧合并核心逻辑：
// 未到提交时刻进入 pending；已提交帧的迟到输入补全后直接广播；64 帧回绕与超前限制。
func TestHandleInputOldFrameFillAndPending(t *testing.T) {
	sender := &fakeSender{}
	m := &Match{
		logger:     discardLogger(),
		cfg:        Config{}.withDefaults(),
		id:         1,
		startFrame: 10,
		slotByUID:  map[uint64]int{1: 0, 2: 1},
		players: []*Player{
			{Uid: 1, RemoteAddr: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 30001}},
			{Uid: 2, RemoteAddr: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 30002}},
		},
		sender: sender,
	}

	ring := make([]frameRecord, m.cfg.RingSize)
	pending := make(map[uint32]*pendingFrame)
	m.commitFrame(10, ring, pending) // 帧 10 没有任何输入
	latest := uint32(10)

	// 未来帧 11：进入 pending，不立即广播
	m.handleInput(inputMsg{uid: 2, inputs: []frameInput{{frame: 11, input: 7}}}, latest, ring, pending)
	if len(sender.snapshot()) != 0 {
		t.Fatalf("future frame should not broadcast immediately")
	}
	if pf := pending[11]; pf == nil || !pf.filled[1] || pf.inputs[1] != 7 {
		t.Fatalf("frame 11 pending not collected: %+v", pending[11])
	}

	// 已提交帧 10 的迟到输入：补全 slot 0 后直接广播（2 名玩家各收到 1 包）
	m.handleInput(inputMsg{uid: 1, inputs: []frameInput{{frame: 10, input: 5}}}, latest, ring, pending)
	pkts := sender.snapshot()
	if len(pkts) != 2 {
		t.Fatalf("late input should broadcast to 2 players, got %d packets", len(pkts))
	}
	for _, p := range pkts {
		if p.msgType != constValue.MsgTypeFrameSync {
			t.Fatalf("packet msgType = %d, want FrameSync", p.msgType)
		}
		pkt := &pbGo.FrameSyncPacket{}
		if err := proto.Unmarshal(p.body, pkt); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if pkt.ServerFrame != 10 || len(pkt.Frames) != 1 || pkt.Frames[0].Frame != 10 {
			t.Fatalf("unexpected direct-forward packet: %+v", pkt)
		}
		if len(pkt.Frames[0].Inputs) != len(m.players) || pkt.Frames[0].Inputs[0] != 5 || pkt.Frames[0].Inputs[1] != 0 {
			t.Fatalf("unexpected inputs: %v", pkt.Frames[0].Inputs)
		}
	}

	// 同一玩家同一帧重复输入：不重复广播
	m.handleInput(inputMsg{uid: 1, inputs: []frameInput{{frame: 10, input: 5}}}, latest, ring, pending)
	if n := len(sender.snapshot()); n != 2 {
		t.Fatalf("duplicate old input rebroadcast: packets = %d, want 2", n)
	}

	// 提交帧 11：合并 slot 1 的输入，pending 清理
	m.commitFrame(11, ring, pending)
	if len(pending) != 0 {
		t.Fatalf("pending not cleaned after commit: %d", len(pending))
	}
	recent := m.collectRecent(11, ring)
	if len(recent) != 2 || recent[0].Frame != 10 || recent[1].Frame != 11 {
		t.Fatalf("collectRecent = %d frames", len(recent))
	}
	if recent[1].Inputs[0] != 0 || recent[1].Inputs[1] != 7 {
		t.Fatalf("frame 11 inputs = %v", recent[1].Inputs)
	}

	// 超过 64 帧保留窗口的旧帧：丢弃，不广播
	m.handleInput(inputMsg{uid: 1, inputs: []frameInput{{frame: 10, input: 9}}}, 100, ring, pending)
	if n := len(sender.snapshot()); n != 2 {
		t.Fatalf("out-of-window old frame should be dropped, packets = %d", n)
	}

	// 超前过多的帧：丢弃，不进 pending
	m.handleInput(inputMsg{uid: 1, inputs: []frameInput{{frame: 100 + 1 + m.cfg.MaxPendingAhead, input: 1}}}, 100, ring, pending)
	if len(pending) != 0 {
		t.Fatalf("too-far-ahead frame should be dropped, pending = %d", len(pending))
	}

	// 环形缓冲回绕：继续提交到帧 74，frame 10 的槽位被 74 覆盖
	for f := uint32(11); f <= 74; f++ {
		m.commitFrame(f, ring, pending)
	}
	rec := &ring[10%uint32(len(ring))]
	if !rec.valid || rec.frame != 74 {
		t.Fatalf("ring slot 10 not overwritten by frame 74: %+v", rec)
	}
}

func TestWaitingTimeoutReEnqueueResetsTimer(t *testing.T) {
	cfg := Config{WaitTimeout: 200 * time.Millisecond, Logger: discardLogger()}
	h := New(cfg)
	defer shutdownHandler(t, h)
	sender := &fakeSender{}

	sendReq(t, h, sender, constValue.MsgTypeMatch, 1, 1, &pbGo.MatchReq{})
	time.Sleep(260 * time.Millisecond) // 超过 WaitTimeout
	// 超时后重发 MatchReq 应视为新请求重新计时
	sendReq(t, h, sender, constValue.MsgTypeMatch, 1, 2, &pbGo.MatchReq{})
	time.Sleep(100 * time.Millisecond)
	for uid := uint64(2); uid <= 6; uid++ {
		sendReq(t, h, sender, constValue.MsgTypeMatch, uid, uint32(uid), &pbGo.MatchReq{})
	}
	waitMatch(t, sender)
	pkts := sender.snapshot()
	found := false
	for _, p := range filterType(pkts, constValue.MsgTypeMatch) {
		if addrUID(p.addr) == 1 {
			found = true
		}
	}
	if !found {
		t.Fatalf("uid=1 lost after timeout re-enqueue")
	}
}

func TestWaitingPlayersExpireWithoutNewMatchReq(t *testing.T) {
	cfg := Config{WaitTimeout: 150 * time.Millisecond, Logger: discardLogger()}
	h := New(cfg)
	defer shutdownHandler(t, h)
	sender := &fakeSender{}

	for uid := uint64(1); uid <= 5; uid++ {
		sendReq(t, h, sender, constValue.MsgTypeMatch, uid, 1, &pbGo.MatchReq{})
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		h.manager.mu.Lock()
		n := len(h.manager.waiting)
		h.manager.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expired waiting players not cleaned proactively: %d left", n)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestReadyResendOnDuplicateReadyReq(t *testing.T) {
	cfg := Config{
		StartDelay:    900 * time.Millisecond,
		ReadyAhead:    300 * time.Millisecond,
		MatchDuration: 200 * time.Millisecond,
		Logger:        discardLogger(),
	}
	h := New(cfg)
	defer shutdownHandler(t, h)
	sender := &fakeSender{}

	for uid := uint64(1); uid <= 6; uid++ {
		sendReq(t, h, sender, constValue.MsgTypeMatch, uid, 1, &pbGo.MatchReq{})
	}
	matchResq := waitMatch(t, sender)
	for uid := uint64(1); uid <= 6; uid++ {
		sendReq(t, h, sender, constValue.MsgTypeReady, uid, 2, &pbGo.ReadyReq{MatchID: matchResq.MatchID})
	}
	sender.waitFor(t, 2*time.Second, func(p []sentPacket) bool {
		return len(filterType(p, constValue.MsgTypeReady)) >= 6
	})
	// 过限流窗口后模拟 ReadyResq 丢包重发 ReadyReq，应再次广播 ReadyResq
	time.Sleep(250 * time.Millisecond)
	sendReq(t, h, sender, constValue.MsgTypeReady, 1, 3, &pbGo.ReadyReq{MatchID: matchResq.MatchID})
	sender.waitFor(t, 2*time.Second, func(p []sentPacket) bool {
		return len(filterType(p, constValue.MsgTypeReady)) >= 12
	})
}

func TestHandleInputRejectsUnexpectedIP(t *testing.T) {
	sender := &fakeSender{}
	m := &Match{
		logger:     discardLogger(),
		cfg:        Config{}.withDefaults(),
		id:         1,
		startFrame: 10,
		slotByUID:  map[uint64]int{1: 0},
		players: []*Player{
			{Uid: 1, RemoteAddr: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 30001}},
		},
		sender: sender,
	}
	ring := make([]frameRecord, m.cfg.RingSize)
	pending := make(map[uint32]*pendingFrame)
	m.commitFrame(10, ring, pending)
	latest := uint32(10)

	// 不同 IP：丢弃，不更新地址、不进 pending
	m.handleInput(inputMsg{
		uid:    1,
		addr:   &net.UDPAddr{IP: net.IPv4(10, 0, 0, 9), Port: 40000},
		inputs: []frameInput{{frame: 11, input: 7}},
	}, latest, ring, pending)
	if len(pending) != 0 {
		t.Fatalf("spoofed input accepted: %d pending", len(pending))
	}
	if m.players[0].RemoteAddr.Port != 30001 {
		t.Fatalf("spoofed input changed addr: %v", m.players[0].RemoteAddr)
	}

	// 同 IP 不同端口（NAT 端口漂移）：接受并刷新端口
	m.handleInput(inputMsg{
		uid:    1,
		addr:   &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 30002},
		inputs: []frameInput{{frame: 11, input: 7}},
	}, latest, ring, pending)
	if pf := pending[11]; pf == nil || !pf.filled[0] || pf.inputs[0] != 7 {
		t.Fatalf("same-ip input rejected: %+v", pending[11])
	}
	if m.players[0].RemoteAddr.Port != 30002 {
		t.Fatalf("nat port drift not applied: %v", m.players[0].RemoteAddr)
	}
}

func TestBattleCatchupStopsAtEnd(t *testing.T) {
	cfg := Config{MatchDuration: 100 * time.Millisecond, RingSize: 4}.withDefaults()
	mgr := NewMatchManager(cfg, discardLogger())
	defer mgr.Stop(nil)
	s := &fakeSender{}
	mgr.mu.Lock()
	m := mgr.newMatchLocked([]*Player{{Uid: 1, RemoteAddr: playerAddr(1), sender: s}})
	mgr.mu.Unlock()
	// 模拟调度恢复时已经过去 200ms，比赛实际只有 6 帧。
	m.startTime = time.Now().Add(-200 * time.Millisecond).UnixMilli()
	m.runBattle(context.Background())
	var last uint32
	for _, p := range filterType(s.snapshot(), constValue.MsgTypeFrameSync) {
		var pkt pbGo.FrameSyncPacket
		if err := proto.Unmarshal(p.body, &pkt); err != nil {
			t.Fatal(err)
		}
		if pkt.MatchID != m.id || pkt.ServerFrame > 6 || len(pkt.Frames) > 4 {
			t.Fatal(&pkt)
		}
		for _, f := range pkt.Frames {
			if f.Frame > last+1 || f.Frame > 6 {
				t.Fatalf("gap or extra frame after %d: %v", last, &pkt)
			}
			last = max(last, f.Frame)
		}
	}
	if last != 6 {
		t.Fatalf("last frame = %d, want 6", last)
	}
}

func TestReadyMatchIsolationAndPortChange(t *testing.T) {
	h := New(Config{Logger: discardLogger()})
	defer shutdownHandler(t, h)
	mgr := h.manager
	s := &fakeSender{}
	players := make([]*Player, 6)
	for i := range players {
		uid := uint64(i + 1)
		players[i] = &Player{Uid: uid, RemoteAddr: playerAddr(uid), sender: s}
	}
	mgr.mu.Lock()
	m := mgr.newMatchLocked(players)
	mgr.mu.Unlock()
	for _, id := range []uint32{0, m.id + 1} {
		sendReq(t, h, s, constValue.MsgTypeReady, 1, 2, &pbGo.ReadyReq{MatchID: id})
	}
	if len(m.readyCh) != 0 {
		t.Fatal("foreign ReadyReq queued")
	}
	for _, p := range players {
		sendReq(t, h, s, constValue.MsgTypeReady, p.Uid, 2, &pbGo.ReadyReq{MatchID: m.id})
	}
	if !m.waitReady(context.Background()) {
		t.Fatal("not ready")
	}
	m.lastReadyBcast = time.Time{}
	m.resendReady(readyMsg{uid: 1, seq: 3, addr: playerAddr(99)})
	m.resendReady(readyMsg{uid: 1, seq: 2, addr: playerAddr(1)})
	pkts := s.snapshot()
	if len(pkts) != 12 || pkts[6].addr.Port != 20099 || players[0].RemoteAddr.Port != 20099 {
		t.Fatal("ready retry sent to stale port")
	}
	m.serverTime = time.Now().Add(-time.Second).UnixMilli()
	before := time.Now().UnixMilli()
	mgr.Enqueue(1, playerAddr(99), 4, s)
	var reply pbGo.MatchResq
	pkts = s.snapshot()
	if proto.Unmarshal(pkts[len(pkts)-1].body, &reply) != nil || reply.ServerTime < before || reply.StartTime != m.startTime {
		t.Fatal("stale match clock")
	}
}

func TestInputDispatchOwnsQueuedData(t *testing.T) {
	m := benchRoom()
	h := New(Config{Logger: discardLogger()})
	defer shutdownHandler(t, h)
	h.manager.mu.Lock()
	h.manager.matches[m.id] = m
	h.manager.mu.Unlock()
	for _, extra := range [][]byte{nil, {0x38, 0x01}} { // unknown field uses generated decoder
		body := append([]byte{8, 1, 16, 7, 34, 4, 8, 12, 16, 16}, extra...)
		from := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 3333}
		h.Handle(t.Context(), &transport.Request{
			Header: protocol.MessageHeader{Uid: 1, MsgType: constValue.MsgTypeInput, Sequence: 42},
			From:   from, Body: body,
		}, m.sender)
		clear(body)
		clear(from.IP)
		from.Port = 0
		select {
		case msg := <-m.inputCh:
			if msg.seq != 42 || msg.recoverFrom != 7 || msg.addr.Port != 3333 || !msg.addr.IP.IsLoopback() ||
				len(msg.inputs) != 1 || msg.inputs[0] != (frameInput{frame: 12, input: 16}) {
				t.Fatalf("queued input changed after callback: %+v", msg)
			}
		default:
			t.Fatal("input missing from queue")
		}
	}
}

func TestBatchedLateInputsAndTiming(t *testing.T) {
	m := benchRoom()
	sender := &fakeSender{}
	m.sender = sender
	ring := make([]frameRecord, 8)
	pending := make(map[uint32]*pendingFrame)
	for f := uint32(1); f <= 4; f++ {
		m.commitFrame(f, ring, pending)
	}
	for i, p := range m.players {
		value := uint32(0)
		if i == 5 {
			value = 8
		}
		msg := inputMsg{uid: p.Uid, inputs: []frameInput{{4, value}, {1, value}, {2, 0}, {3, value}, {1, 16}}}
		m.handleInput(msg, 4, ring, pending)
		m.handleInput(msg, 4, ring, pending)
	}
	packets := sender.snapshot()
	if len(packets) != 6 {
		t.Fatalf("want one correction per player, got %d", len(packets))
	}
	var pkt pbGo.FrameSyncPacket
	if err := proto.Unmarshal(packets[0].body, &pkt); err != nil || len(pkt.Frames) != 4 || pkt.ServerFrame != 4 {
		t.Fatalf("unexpected batched correction: %v %v", err, &pkt)
	}
	for i, f := range pkt.Frames {
		if f.Frame != uint32(i+1) || f.LateMask != 63 || f.Inputs[5] != []uint32{8, 0, 8, 8}[i] {
			t.Fatalf("frame %d: %v", i, f)
		}
	}
	m.commitFrame(5, ring, pending)
	if m.stableFrame != 4 {
		t.Fatalf("late zero did not confirm: stable=%d", m.stableFrame)
	}
	for f := uint32(6); f <= 9; f++ {
		m.handleInput(inputMsg{uid: 1, inputs: []frameInput{{f, 0}}}, f-1, ring, pending)
		m.commitFrame(f, ring, pending)
	}
	if got := ring[1].toPB().LateMask; got != 62 {
		t.Fatalf("late mask after reuse: %b", got)
	}
}

func TestFrameReuseAfterLateInput(t *testing.T) {
	s := &fakeSender{}
	m := &Match{
		id: 1, startFrame: 1, cfg: Config{RingSize: 2, HistoryFrames: 2}.withDefaults(),
		logger: discardLogger(), sender: s, slotByUID: map[uint64]int{1: 0, 2: 1},
		players: []*Player{{Uid: 1, RemoteAddr: playerAddr(1)}, {Uid: 2, RemoteAddr: playerAddr(2)}},
	}
	ring := make([]frameRecord, m.cfg.RingSize)
	pending := make(map[uint32]*pendingFrame)
	input := func(uid uint64, latest, frame, value uint32) {
		m.handleInput(inputMsg{uid: uid, seq: 1, inputs: []frameInput{{frame: frame, input: value}}}, latest, ring, pending)
	}
	input(1, 0, 1, 8)
	m.commitFrame(1, ring, pending)
	m.broadcastSync(1, m.collectRecent(1, ring))
	input(2, 1, 1, 16) // 修正已广播的第一帧
	input(2, 1, 2, 4)
	m.commitFrame(2, ring, pending)
	m.broadcastSync(2, m.collectRecent(2, ring))
	input(1, 2, 3, 2)
	m.commitFrame(3, ring, pending) // 覆盖第一帧的环形槽
	m.broadcastSync(3, m.collectRecent(3, ring))

	packets := s.snapshot()
	if len(packets) != 8 {
		t.Fatalf("expected 4 broadcasts, got %d packets", len(packets))
	}
	// 重用不能污染已编码的消息，也不能把旧输入带到缺席玩家的位置。
	for i, want := range [][][3]uint32{
		{{1, 8, 0}}, {{1, 8, 16}}, {{1, 8, 16}, {2, 0, 4}}, {{2, 0, 4}, {3, 2, 0}},
	} {
		var pkt pbGo.FrameSyncPacket
		if err := proto.Unmarshal(packets[2*i].body, &pkt); err != nil || len(pkt.Frames) != len(want) {
			t.Fatalf("invalid broadcast %d: %v, %v", i, &pkt, err)
		}
		for j, frame := range pkt.Frames {
			if len(frame.Inputs) != 2 || [3]uint32{frame.Frame, frame.Inputs[0], frame.Inputs[1]} != want[j] {
				t.Fatalf("broadcast %d: got %v, want %v", i, frame, want[j])
			}
		}
	}
}

func TestInputOrderingAndRecovery(t *testing.T) {
	s := &fakeSender{}
	m := &Match{id: 7, startFrame: 1, cfg: Config{}.withDefaults(), logger: discardLogger(), sender: s,
		players: []*Player{{Uid: 1, RemoteAddr: playerAddr(1)}, {Uid: 2, RemoteAddr: playerAddr(2)}}, slotByUID: map[uint64]int{1: 0, 2: 1}}
	ring := make([]frameRecord, m.cfg.RingSize)
	pending := make(map[uint32]*pendingFrame)
	for _, seq := range []uint32{^uint32(0), 0, 2, 1} {
		m.handleInput(inputMsg{uid: 1, seq: seq, inputs: []frameInput{{frame: 1, input: seq}}}, 0, ring, pending)
		if seq == 0 && pending[1].inputs[0] != 0 {
			t.Fatal("sequence wrap ignored")
		}
	}
	if pending[1].inputs[0] != 2 {
		t.Fatal("old input overwrote new input")
	}
	for f := uint32(1); f <= 8; f++ {
		m.commitFrame(f, ring, pending)
	}
	m.handleInput(inputMsg{uid: 1, recoverFrom: 1}, 8, ring, pending)
	packets := s.snapshot()
	var pkt pbGo.FrameSyncPacket
	if len(packets) != 1 || addrUID(packets[0].addr) != 1 || proto.Unmarshal(packets[0].body, &pkt) != nil ||
		pkt.MatchID != 7 || pkt.ServerFrame != 8 || len(pkt.Frames) != 4 || pkt.Frames[0].Frame != 1 || pkt.Frames[3].Frame != 4 || pkt.Frames[0].Inputs[0] != 2 {
		t.Fatal("invalid unicast recovery", &pkt)
	}
}
