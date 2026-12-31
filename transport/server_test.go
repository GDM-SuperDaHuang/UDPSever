package transport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"udpGo/pkg/protocol"
)

// echoHandler 测试用：把收到的 body 原样回给发送方。
type echoHandler struct {
	calls atomic.Int64
}

func (h *echoHandler) Handle(_ context.Context, req *Request, sender Sender) {
	h.calls.Add(1)
	_ = sender.Send(req.From, req.Header.MsgType+10, 0, req.Header.Sequence, req.Body)
}

func TestBroadcastReusesOnlySameSender(t *testing.T) {
	addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1234}
	first, other := &udpSender{magic: 17, closed: true}, &udpSender{magic: 42, closed: true}
	b := NewBroadcast(4, []byte("sync"))
	var previous []byte
	for i, s := range []*udpSender{first, first, other} {
		if err := b.SendTo(s, addr); !errors.Is(err, errSenderClosed) {
			t.Fatal(err)
		}
		if i == 1 && &previous[0] != &b.packet[0] {
			t.Fatal("same sender should reuse the datagram")
		}
		msg, err := protocol.Decode(b.packet, 0)
		if err != nil || msg.Header != (protocol.MessageHeader{Magic: s.magic, MsgType: 4}) || string(msg.Body) != "sync" {
			t.Fatalf("incorrect datagram: %v %v", msg, err)
		}
		previous = b.packet
	}
}

func freeUDPPort(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("reserve udp port: %v", err)
	}
	addr := pc.LocalAddr().String()
	_ = pc.Close()
	return addr
}

func discardTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
}

func startEchoServer(addr string) (*Server, context.CancelFunc, chan error) {
	srv := NewServer(Config{Addr: addr, Magic: 0x55AA}, &echoHandler{}, discardTestLogger())
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Start(ctx) }()
	return srv, cancel, errCh
}

func stopServer(cancel context.CancelFunc, errCh chan error) error {
	cancel()
	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
		return nil
	case <-time.After(5 * time.Second):
		return errors.New("server did not stop")
	}
}

// echoRoundTrip 重试发包直到收到回包或超时；若服务器提前退出则返回其错误。
// 返回的 consumed 表示是否已从 errCh 取走结果（取走后调用方无需再等 errCh）。
func echoRoundTrip(conn *net.UDPConn, pkt []byte, errCh chan error, timeout time.Duration) (msg *protocol.Message, consumed bool, err error) {
	deadline := time.Now().Add(timeout)
	buf := make([]byte, 1024)
	for time.Now().Before(deadline) {
		select {
		case serr := <-errCh:
			return nil, true, fmt.Errorf("server exited early: %w", serr)
		default:
		}
		if _, werr := conn.Write(pkt); werr != nil {
			return nil, false, fmt.Errorf("write: %w", werr)
		}
		_ = conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		n, rerr := conn.Read(buf)
		if rerr == nil {
			msg, derr := protocol.Decode(buf[:n], 0)
			return msg, false, derr
		}
	}
	return nil, false, errors.New("no echo reply before timeout")
}

func TestServerEchoFromSamePortAndMagicFilter(t *testing.T) {
	pkt, _ := protocol.Encode(&protocol.Message{
		Header: protocol.MessageHeader{Magic: 0x55AA, MsgType: 1, Uid: 42, Sequence: 7},
		Body:   []byte("hello"),
	})

	// 预留端口后要关闭再让服务器绑定，期间端口可能被客户端临时端口占用；
	// 这类偶发冲突与服务器逻辑无关，重试即可。
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		addr := freeUDPPort(t)
		_, cancel, errCh := startEchoServer(addr)

		serverAddr, _ := net.ResolveUDPAddr("udp4", addr)
		// connected UDP：只有源端口等于服务器监听端口时才能收到回包
		conn, err := net.DialUDP("udp4", nil, serverAddr)
		if err != nil {
			lastErr = err
			_ = stopServer(cancel, errCh)
			continue
		}

		msg, consumed, err := echoRoundTrip(conn, pkt, errCh, 1500*time.Millisecond)
		if err != nil {
			_ = conn.Close()
			if consumed {
				cancel()
			} else {
				_ = stopServer(cancel, errCh)
			}
			lastErr = err
			continue
		}
		if msg.Header.Magic != 0x55AA || msg.Header.MsgType != 11 || msg.Header.Sequence != 7 || string(msg.Body) != "hello" {
			_ = conn.Close()
			_ = stopServer(cancel, errCh)
			t.Fatalf("unexpected reply: %+v body=%q", msg.Header, msg.Body)
		}

		// 错误魔数必须被丢弃
		bad, _ := protocol.Encode(&protocol.Message{
			Header: protocol.MessageHeader{Magic: 0x1234, MsgType: 1, Uid: 42, Sequence: 8},
			Body:   []byte("bad"),
		})
		if _, err := conn.Write(bad); err != nil {
			t.Fatalf("write bad magic: %v", err)
		}
		_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		buf := make([]byte, 1024)
		if n, err := conn.Read(buf); err == nil {
			t.Fatalf("bad magic packet should be dropped, got %d bytes", n)
		}
		_ = conn.Close()

		if err := stopServer(cancel, errCh); err != nil {
			t.Fatalf("stop server: %v", err)
		}
		return
	}
	t.Fatalf("no echo reply from server after retries: %v", lastErr)
}

func TestServerStopsWithPreCanceledContext(t *testing.T) {
	addr := freeUDPPort(t)
	srv := NewServer(Config{Addr: addr, Magic: 0x55AA}, &echoHandler{}, discardTestLogger())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Start(ctx) }()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("Start returned: %v", err)
		}
	case <-time.After(3 * time.Second):
		_ = srv.Stop(context.Background())
		t.Fatalf("Start did not return with pre-canceled ctx")
	}
}

// TestServerWildcardAddrReplies 覆盖 ":port" 通配监听（Go 会创建 IPv6 双栈 socket）下 IPv4 客户端的回包。
func TestServerWildcardAddrReplies(t *testing.T) {
	pkt, _ := protocol.Encode(&protocol.Message{
		Header: protocol.MessageHeader{Magic: 0x55AA, MsgType: 1, Uid: 42, Sequence: 7},
		Body:   []byte("hello"),
	})

	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		pc, err := net.ListenPacket("udp4", "0.0.0.0:0")
		if err != nil {
			t.Fatalf("reserve port: %v", err)
		}
		port := pc.LocalAddr().(*net.UDPAddr).Port
		_ = pc.Close()
		addr := fmt.Sprintf(":%d", port)

		_, cancel, errCh := startEchoServer(addr)

		serverAddr, _ := net.ResolveUDPAddr("udp4", fmt.Sprintf("127.0.0.1:%d", port))
		conn, err := net.DialUDP("udp4", nil, serverAddr)
		if err != nil {
			lastErr = err
			_ = stopServer(cancel, errCh)
			continue
		}

		msg, consumed, err := echoRoundTrip(conn, pkt, errCh, 1500*time.Millisecond)
		_ = conn.Close()
		if err != nil {
			if consumed {
				cancel()
			} else {
				_ = stopServer(cancel, errCh)
			}
			lastErr = err
			continue
		}
		if msg.Header.MsgType != 11 || string(msg.Body) != "hello" {
			_ = stopServer(cancel, errCh)
			t.Fatalf("unexpected reply: %+v body=%q", msg.Header, msg.Body)
		}
		if err := stopServer(cancel, errCh); err != nil {
			t.Fatalf("stop server: %v", err)
		}
		return
	}
	t.Fatalf("no echo reply for wildcard listen addr after retries: %v", lastErr)
}
