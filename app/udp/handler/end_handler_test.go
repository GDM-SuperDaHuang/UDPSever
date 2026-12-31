package handler

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"udpGo/common/constValue"
	"udpGo/protobuf/pbGo"
)

func TestRoomEnd(t *testing.T) {
	for room, n := range map[uint32]int{1: 2, 2: 4, 3: 6, 7: 8} {
		t.Run(map[uint32]string{1: "timeout_1v1", 2: "client_2v2", 3: "client_3v3", 7: "custom_4v4"}[room], func(t *testing.T) {
			h := New(Config{Logger: discardLogger(), StartDelay: 200 * time.Millisecond, ReadyAhead: 50 * time.Millisecond,
				Rooms: map[uint32]RoomConfig{
					1: {PlayerCount: 2, Duration: 100 * time.Millisecond},
					2: {PlayerCount: 4, Duration: 150 * time.Second},
					3: {PlayerCount: 6, Duration: 240 * time.Second},
					7: {PlayerCount: 8, Duration: 12 * time.Second},
				}})
			defer shutdownHandler(t, h)
			s := &fakeSender{}
			join := func(uid uint64, typ uint32) {
				sendReq(t, h, s, constValue.MsgTypeMatch, uid, 1, &pbGo.MatchReq{RoomType: typ})
			}
			otherRoom := uint32(1)
			if room == 1 {
				otherRoom = 2
			}
			join(99, otherRoom)
			for uid := uint64(1); uid < uint64(n); uid++ {
				join(uid, room)
			}
			h.manager.mu.Lock()
			count := len(h.manager.matches)
			h.manager.mu.Unlock()
			if count != 0 {
				t.Fatal("mixed room types")
			}
			join(uint64(n), room)
			wait := func(kind uint8) []sentPacket {
				return s.waitFor(t, 2*time.Second, func(p []sentPacket) bool { return len(filterType(p, kind)) >= n })
			}
			var res pbGo.MatchResq
			if err := proto.Unmarshal(wait(constValue.MsgTypeMatch)[0].body, &res); err != nil {
				t.Fatal(err)
			}
			if want := map[uint32]uint32{1: 1, 2: 150, 3: 240, 7: 12}[room]; res.DurationSeconds != want {
				t.Fatalf("room %d: got duration %d, want %d seconds", room, res.DurationSeconds, want)
			}
			for uid := uint64(1); uid <= uint64(n); uid++ {
				sendReq(t, h, s, constValue.MsgTypeReady, uid, 2, &pbGo.ReadyReq{MatchID: res.MatchID})
			}
			end := func(uid uint64, id uint32) {
				sendReq(t, h, s, constValue.MsgTypeEnd, uid, 3, &pbGo.EndReq{RoomInfo: &pbGo.RoomInfo{MatchID: id}})
			}
			if room != 1 {
				end(1, res.MatchID) // 开局前无效
				wait(constValue.MsgTypeFrameSync)
				end(99, res.MatchID)
				end(1, res.MatchID+1)
				s.waitFor(t, time.Second, func(p []sentPacket) bool { return len(filterType(p, constValue.MsgTypeFrameSync)) >= 2*n })
				end(1, res.MatchID)
				end(1, res.MatchID)
			}
			pkts := wait(constValue.MsgTypeEnd)
			ends := filterType(pkts, constValue.MsgTypeEnd)
			if len(ends) != n || pkts[len(pkts)-n-1].msgType != constValue.MsgTypeFrameSync {
				t.Fatal("expected one end broadcast after final frame")
			}
			var ready pbGo.ReadyResq
			if proto.Unmarshal(filterType(pkts, constValue.MsgTypeReady)[0].body, &ready) != nil || len(ready.PlayerInfos) != n {
				t.Fatal("wrong ready size")
			}
			var packet pbGo.FrameSyncPacket
			if proto.Unmarshal(pkts[len(pkts)-n-1].body, &packet) != nil || len(packet.Frames) == 0 {
				t.Fatal("missing frames")
			}
			wantReason := pbGo.EndResq_CLIENT
			if room == 1 {
				wantReason = pbGo.EndResq_TIMEOUT
			}
			for _, p := range ends {
				var result pbGo.EndResq
				if err := proto.Unmarshal(p.body, &result); err != nil {
					t.Fatal(err)
				}
				if result.MatchID != res.MatchID || result.EndFrame != packet.ServerFrame || result.Reason != wantReason {
					t.Fatalf("unexpected end message %v, want match %d frame %d reason %v", &result, res.MatchID, packet.ServerFrame, wantReason)
				}
			}
			for _, f := range packet.Frames {
				if len(f.Inputs) != n {
					t.Fatalf("expected %d inputs, got %d", n, len(f.Inputs))
				}
			}
			if room == 1 {
				if packet.ServerFrame != 6 || ends[0].at.UnixMilli() < res.StartTime+100 {
					t.Fatal("incorrect timeout frame or deadline")
				}
			}
			h.manager.mu.Lock()
			defer h.manager.mu.Unlock()
			if len(h.manager.matches) != 0 || len(h.manager.playerMatch) != 0 || h.manager.waitingSet[99] == nil {
				t.Fatal("incorrect match cleanup")
			}
		})
	}
}

func TestEliminationRequiresMatchingStableReports(t *testing.T) {
	m := &Match{startFrame: 10, stableFrame: 30, players: []*Player{{}, {}, {}, {}},
		cfg: Config{Rooms: map[uint32]RoomConfig{0: {PlayerCount: 4, MaxLives: 4}}}}
	for _, bad := range []endMsg{
		{frame: 31, lives: []uint32{4, 3, 0, 0}},
		{frame: 9, lives: []uint32{4, 3, 0, 0}},
		{frame: 24, lives: []uint32{0, 0}},
		{frame: 24, lives: []uint32{4, 3, 0, 1}},
		{frame: 24, lives: []uint32{5, 3, 0, 0}},
	} {
		if m.agreeResult(bad, 31) || len(m.results) != 0 {
			t.Fatalf("accepted invalid report: %+v", bad)
		}
	}
	report := endMsg{frame: 24, lives: []uint32{2, 0, 0, 0}}
	for _, slot := range []int{0, 0, 1, 1} {
		report.slot = slot
		if m.agreeResult(report, 31) {
			t.Fatal("duplicate reports or one team ended the match")
		}
	}
	if m.agreeResult(endMsg{slot: 2, frame: 24, lives: []uint32{0, 0, 0, 0}}, 31) {
		t.Fatal("conflicting results counted together")
	}
	report.slot = 3
	if !m.agreeResult(report, 31) {
		t.Fatal("matching majority did not end the match")
	}
}

func TestStableFrameWaitsForMissingInput(t *testing.T) {
	m := &Match{players: []*Player{{}, {}}}
	ring := make([]frameRecord, 4)
	pending := map[uint32]*pendingFrame{1: {inputs: []uint32{0, 0}, filled: []bool{true, false}}, 2: {inputs: []uint32{0, 0}, filled: []bool{true, true}}}
	m.commitFrame(1, ring, pending)
	if m.stableFrame != 0 {
		t.Fatal("missing input was finalized")
	}
	ring[1].filled[1] = true
	m.commitFrame(2, ring, pending)
	if m.stableFrame != 2 {
		t.Fatal("explicit zero input did not finalize")
	}
	for f := uint32(3); f <= 7; f++ {
		m.commitFrame(f, ring, pending)
	}
	if m.stableFrame != 3 {
		t.Fatalf("expired frames: %d", m.stableFrame)
	}
}
