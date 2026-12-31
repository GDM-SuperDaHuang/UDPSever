package transport

import (
	"context"
	"net"
	"testing"

	"github.com/panjf2000/gnet/v2"

	"udpGo/pkg/protocol"
)

// Isolate the transport callback from socket I/O and business message decoding.
type benchDatagram struct {
	gnet.Conn
	data []byte
	from *net.UDPAddr
}

func (c *benchDatagram) InboundBuffered() int         { return len(c.data) }
func (c *benchDatagram) RemoteAddr() net.Addr         { return c.from }
func (c *benchDatagram) Next(n int) ([]byte, error)   { return c.data[:n], nil }
func (c *benchDatagram) Read(dst []byte) (int, error) { return copy(dst, c.data), nil }

type countRequests int

func (n *countRequests) Handle(_ context.Context, req *Request, _ Sender) {
	if len(req.Body) == 30 && req.Header.Uid == 1 && req.From.Port == 40000 {
		*n++
	}
}

func BenchmarkOnTraffic(b *testing.B) {
	var count countRequests
	srv := NewServer(Config{Magic: 0x55aa}, &count, discardTestLogger())
	srv.sender.Store(&udpSender{})
	data, err := protocol.Encode(&protocol.Message{
		Header: protocol.MessageHeader{Magic: 0x55aa, Uid: 1, MsgType: 3},
		Body:   make([]byte, 30),
	})
	if err != nil {
		b.Fatal(err)
	}
	c := &benchDatagram{data: data, from: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 40000}}
	b.ReportAllocs()
	for b.Loop() {
		srv.OnTraffic(c)
	}
	if int(count) != b.N {
		b.Fatal("missing requests")
	}
}
