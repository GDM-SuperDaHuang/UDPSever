package main

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"google.golang.org/protobuf/proto"

	"udpGo/pkg/protocol"
	pb "udpGo/protobuf/pbGo"
)

func datagram(t *testing.T, kind byte, body proto.Message) []byte {
	t.Helper()
	buf := make([]byte, protocol.HeaderSize)
	protocol.EncodeHeader(buf, protocol.MessageHeader{Magic: 0x55aa, MsgType: kind})
	buf, err := proto.MarshalOptions{}.MarshalAppend(buf, body)
	if err != nil {
		t.Fatal(err)
	}
	return buf
}

func TestRelay(t *testing.T) {
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	server := httptest.NewServer(relay(udp.LocalAddr().(*net.UDPAddr)))
	defer server.Close()
	url := "ws" + server.URL[4:] + "/play"
	dialer := websocket.Dialer{Subprotocols: []string{wasmProtocol}}
	if conn, res, err := dialer.Dial(url, http.Header{"Origin": {"http://unrelated.invalid"}}); err == nil || res == nil || res.StatusCode != 403 {
		if conn != nil {
			conn.Close()
		}
		t.Fatalf("cross-origin handshake: %v, %v", res, err)
	}
	if conn, res, err := websocket.DefaultDialer.Dial(url, http.Header{"Origin": {server.URL}}); err == nil || res == nil || res.StatusCode != 400 {
		if conn != nil {
			conn.Close()
		}
		t.Fatal("missing protocol accepted")
	}
	ws, _, err := dialer.Dial(url, http.Header{"Origin": {server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	deadline := time.Now().Add(3 * time.Second)
	udp.SetReadDeadline(deadline)
	ws.SetReadDeadline(deadline)
	kind, hello, err := ws.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	want := &pb.InputReq{MatchID: 7, RecoverFrom: 2, Inputs: []*pb.FrameInput{{Frame: 5, Input: 17}}}
	h, err := protocol.DecodeHeader(hello)
	if err != nil || kind != websocket.BinaryMessage || len(hello) != 15 || h.Magic != 0x55aa || h.MsgType != 0 || h.Sequence != 0 {
		t.Fatalf("hello: %x", hello)
	}
	uid := h.Uid
	raw := datagram(t, 3, want)
	raw[3], raw[14] = 255, 99 // client cannot choose its identity or sequence
	if uid == 0 || uid >= 1<<46 {
		t.Fatal("invalid uid", uid)
	}
	for seq := uint32(1); seq <= 2; seq++ {
		if err := ws.WriteMessage(kind, raw); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 2048)
		n, peer, err := udp.ReadFromUDP(buf)
		if err != nil {
			t.Fatal(err)
		}
		h, err := protocol.DecodeHeader(buf[:n])
		if err != nil || h.Uid != uid || h.Sequence != seq || h.MsgType != 3 || h.Magic != 0x55aa {
			t.Fatalf("bad header: %+v", h)
		}
		got := new(pb.InputReq)
		if err := proto.Unmarshal(buf[15:n], got); err != nil || !proto.Equal(got, want) {
			t.Fatalf("input: %s", got)
		}
		reply := datagram(t, 4, &pb.FrameSyncPacket{MatchID: 7, ServerFrame: 5})
		if _, err := udp.WriteToUDP(reply, peer); err != nil {
			t.Fatal(err)
		}
		k, data, err := ws.ReadMessage()
		if err != nil || k != kind {
			t.Fatalf("read frame: %d %v", k, err)
		}
		if !bytes.Equal(data, reply) {
			t.Fatalf("frame changed: %x", data)
		}
	}
	if err := ws.WriteMessage(kind, []byte("bad")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.ReadMessage(); !websocket.IsCloseError(err, websocket.ClosePolicyViolation) {
		t.Fatalf("bad request: %v", err)
	}
}

func TestMatchMembership(t *testing.T) {
	s := session{uid: 123}
	end := datagram(t, 5, &pb.EndResq{MatchID: 8, Reason: pb.EndResq_ELIMINATION})
	vote := datagram(t, 5, &pb.EndReq{RoomInfo: &pb.RoomInfo{MatchID: 8}, ResultFrame: 9, Lives: []uint32{0, 3}})
	if s.request(websocket.TextMessage, vote) != nil {
		t.Fatal("accepted text request")
	}
	for _, uid := range []int64{456, 123} {
		ready := datagram(t, 2, &pb.ReadyResq{MatchID: 8, PlayerInfos: []*pb.PlayerInfo{{Uid: uid}}})
		if !bytes.Equal(s.reply(ready), ready) {
			t.Fatal("roster changed")
		}
		reply := s.reply(end)
		request := s.request(websocket.BinaryMessage, vote)
		if uid != 123 {
			if reply != nil || request != nil {
				t.Fatal("accepted unrelated match")
			}
		} else if request == nil || !bytes.Equal(reply, end) {
			t.Fatal("missing result")
		}
	}
	if s.reply(datagram(t, 5, &pb.EndResq{MatchID: 9})) != nil {
		t.Fatal("unexpected match")
	}
}
