package main

import (
	"crypto/rand"
	"errors"
	"math/big"
	"net"
	"net/http"
	"slices"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"google.golang.org/protobuf/proto"

	c "udpGo/common/constValue"
	"udpGo/internal/inputwire"
	"udpGo/pkg/protocol"
	pb "udpGo/protobuf/pbGo"
)

const (
	wasmProtocol = "cloudmeadow.v1"
	writeTimeout = 5 * time.Second
)

// Each browser has its own connected UDP socket, identity and sequence space.
type session struct {
	uid uint64
	seq uint32
	// Written by the UDP reader and checked by both readers.
	match atomic.Uint32
}

func relay(target *net.UDPAddr) http.HandlerFunc {
	upgrader := websocket.Upgrader{
		Subprotocols: []string{wasmProtocol},
		CheckOrigin: func(r *http.Request) bool {
			return r.Header.Get("Origin") == "http://"+r.Host
		},
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if !slices.Contains(websocket.Subprotocols(r), wasmProtocol) {
			http.Error(w, "Expected "+wasmProtocol, http.StatusBadRequest)
			return
		}
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		ws.SetReadLimit(2048)
		udp, err := net.DialUDP("udp4", nil, target)
		if err != nil {
			closeWS(ws, websocket.CloseInternalServerErr, "UDP unavailable")
			return
		}
		defer udp.Close()
		id, err := rand.Int(rand.Reader, big.NewInt(1<<46-1))
		if err != nil {
			return
		}
		s := &session{uid: id.Uint64() + 1}
		if err := s.hello(ws); err != nil {
			return
		}
		// Only the UDP reader writes data frames. Closing either socket
		// unblocks the other reader when a peer leaves.
		go func() {
			defer ws.Close()
			buf := make([]byte, protocol.MaxDatagramSize)
			for {
				n, err := udp.Read(buf)
				if err != nil {
					if !errors.Is(err, net.ErrClosed) {
						closeWS(ws, websocket.CloseInternalServerErr, "UDP unavailable")
					}
					return
				}
				data := s.reply(buf[:n])
				if data == nil {
					continue
				}
				ws.SetWriteDeadline(time.Now().Add(writeTimeout))
				if ws.WriteMessage(websocket.BinaryMessage, data) != nil {
					return
				}
			}
		}()
		for {
			kind, raw, err := ws.ReadMessage()
			if err != nil {
				return
			}
			packet := s.request(kind, raw)
			if packet == nil {
				closeWS(ws, websocket.ClosePolicyViolation, "Invalid request")
				return
			}
			udp.SetWriteDeadline(time.Now().Add(writeTimeout))
			if _, err := udp.Write(packet); err != nil {
				closeWS(ws, websocket.CloseInternalServerErr, "UDP unavailable")
				return
			}
		}
	}
}

func closeWS(ws *websocket.Conn, code int, reason string) {
	ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, reason), time.Now().Add(time.Second))
}

func (s *session) hello(ws *websocket.Conn) error {
	ws.SetWriteDeadline(time.Now().Add(writeTimeout))
	buf := make([]byte, protocol.HeaderSize)
	protocol.EncodeHeader(buf, protocol.MessageHeader{Magic: c.DefaultMagic, Uid: s.uid})
	return ws.WriteMessage(websocket.BinaryMessage, buf)
}

func (s *session) request(kind int, raw []byte) []byte {
	h, err := protocol.DecodeHeader(raw)
	if kind != websocket.BinaryMessage || err != nil || h.Magic != c.DefaultMagic {
		return nil
	}
	var body proto.Message
	switch h.MsgType {
	case c.MsgTypeMatch:
		body = &pb.MatchReq{}
	case c.MsgTypeReady:
		body = &pb.ReadyReq{}
	case c.MsgTypeInput:
		if _, ok := inputwire.Parse(raw[protocol.HeaderSize:]); !ok {
			body = &pb.InputReq{}
		}
	case c.MsgTypeEnd:
		body = &pb.EndReq{}
	default:
		return nil
	}
	// Validate the body before replacing the untrusted header.
	if body != nil && proto.Unmarshal(raw[protocol.HeaderSize:], body) != nil {
		return nil
	}
	if end, ok := body.(*pb.EndReq); ok {
		match := s.match.Load()
		if match == 0 || end.GetRoomInfo().GetMatchID() != match || end.ResultFrame == 0 || len(end.Lives) == 0 {
			return nil
		}
	}
	s.seq++
	protocol.EncodeHeader(raw, protocol.MessageHeader{Magic: c.DefaultMagic, MsgType: h.MsgType, Uid: s.uid, Sequence: s.seq})
	return raw
}

func (s *session) reply(packet []byte) []byte {
	h, err := protocol.DecodeHeader(packet)
	if err != nil || h.Magic != c.DefaultMagic {
		return nil
	}
	var body proto.Message
	switch h.MsgType {
	case c.MsgTypeMatch:
		body = &pb.MatchResq{}
	case c.MsgTypeReady:
		body = &pb.ReadyResq{}
	case c.MsgTypeFrameSync:
		// The WASM client already parses and validates the server's frames.
		return packet
	case c.MsgTypeEnd:
		body = &pb.EndResq{}
	default:
		return nil
	}
	if proto.Unmarshal(packet[protocol.HeaderSize:], body) != nil {
		return nil
	}
	switch data := body.(type) {
	case *pb.ReadyResq:
		// A reused UDP port may still receive the previous occupant's packets.
		for _, p := range data.PlayerInfos {
			if p.Uid == int64(s.uid) {
				s.match.Store(data.MatchID)
				break
			}
		}
	case *pb.EndResq:
		if data.MatchID == 0 || data.MatchID != s.match.Load() {
			return nil
		}
	}
	return packet
}
