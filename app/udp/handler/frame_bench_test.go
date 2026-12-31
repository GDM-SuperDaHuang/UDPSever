package handler

import (
	"context"
	"net"
	"testing"

	"google.golang.org/protobuf/proto"

	"udpGo/common/constValue"
	"udpGo/pkg/protocol"
	"udpGo/protobuf/pbGo"
	"udpGo/transport"
)

type benchSender struct{ packets int }

func (s *benchSender) Send(_ *net.UDPAddr, _ uint8, _ uint64, _ uint32, _ []byte) error {
	s.packets++
	return nil
}

func benchRoom() *Match {
	m := &Match{
		cfg: Config{}.withDefaults(), id: 1, startFrame: 1,
		slotByUID: make(map[uint64]int), sender: &benchSender{},
		inputCh: make(chan inputMsg, 6),
	}
	for i := range 6 {
		uid := uint64(i + 1)
		addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 40000 + i}
		m.slotByUID[uid] = i
		m.players = append(m.players, &Player{Uid: uid, RemoteAddr: addr})
	}
	return m
}

// One normal input datagram from protobuf decoding through the room queue.
func BenchmarkInputDispatch(b *testing.B) {
	m := benchRoom()
	h := New(Config{Logger: discardLogger()})
	defer h.Shutdown(context.Background())
	h.manager.mu.Lock()
	h.manager.matches[m.id] = m
	h.manager.mu.Unlock()
	body, err := proto.Marshal(&pbGo.InputReq{MatchID: m.id, Inputs: []*pbGo.FrameInput{
		{Frame: 1004, Input: 8}, {Frame: 1003, Input: 8}, {Frame: 1002, Input: 8}, {Frame: 1001, Input: 8},
	}})
	if err != nil {
		b.Fatal(err)
	}
	req := &transport.Request{
		Header: protocol.MessageHeader{Uid: 1, MsgType: constValue.MsgTypeInput},
		Body:   body, From: m.players[0].RemoteAddr,
	}
	b.ReportAllocs()
	for b.Loop() {
		h.Handle(b.Context(), req, m.sender)
		select {
		case <-m.inputCh:
		default:
			b.Fatal("input not routed")
		}
	}
}

// Six inputs, one commit and one marshaled broadcast. No timers or socket I/O.
func BenchmarkSixPlayerFrame(b *testing.B) {
	m := benchRoom()
	pending := make(map[uint32]*pendingFrame)
	ring := make([]frameRecord, m.cfg.RingSize)
	var inputs [4]frameInput
	var f uint32
	b.ReportAllocs()
	for b.Loop() {
		f++
		for i := range inputs {
			inputs[i] = frameInput{frame: f + 2 - uint32(i), input: 8}
		}
		for _, p := range m.players {
			m.handleInput(inputMsg{uid: p.Uid, seq: f, addr: p.RemoteAddr, inputs: inputs[:]}, f-1, ring, pending)
		}
		m.commitFrame(f, ring, pending)
		m.broadcastSync(f, m.collectRecent(f, ring))
	}
	if m.sender.(*benchSender).packets != 6*b.N {
		b.Fatal("unexpected packet count")
	}
}
