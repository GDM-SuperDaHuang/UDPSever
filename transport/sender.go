package transport

import (
	"errors"
	"fmt"
	"net"
	"sync"
	"syscall"

	"udpGo/pkg/protocol"
)

var errSenderClosed = errors.New("transport: sender closed")

// udpSender 通过监听 socket 的复制句柄发包，保证所有回包 / 广播的源地址端口
// 与服务器监听端口一致（客户端使用 connected UDP socket 时只会接收该端口的数据）。
// sendto 针对同一 UDP socket 可被多个 goroutine 并发调用，满足 Sender 的并发安全要求。
type udpSender struct {
	fd    int
	magic uint16
	ipv6  bool // 监听 socket 是否为 IPv6（含 IPv4-mapped 双栈），决定目的地址用哪种 sockaddr

	mu     sync.RWMutex
	closed bool
}

// Broadcast 仅用于一次同步推送（UID、序号均为零）。同一发送器的收件人共享完整数据报。
// 调用方在发送结束前不得修改 body，不可跨 goroutine 共享 Broadcast。
type Broadcast struct {
	kind   uint8
	body   []byte
	sender *udpSender
	packet []byte
}

func NewBroadcast(kind uint8, body []byte) Broadcast {
	return Broadcast{kind: kind, body: body}
}

func (b *Broadcast) SendTo(sender Sender, addr *net.UDPAddr) error {
	s, ok := sender.(*udpSender)
	if !ok {
		return sender.Send(addr, b.kind, 0, 0, b.body)
	}
	if b.sender != s {
		packet, err := s.encode(b.kind, 0, 0, b.body)
		if err != nil {
			return err
		}
		b.sender, b.packet = s, packet
	}
	return s.sendPacket(addr, b.packet)
}

func (s *udpSender) encode(msgType uint8, uid uint64, sequence uint32, body []byte) ([]byte, error) {
	pkt, err := protocol.Encode(&protocol.Message{
		Header: protocol.MessageHeader{
			Magic:    s.magic,
			MsgType:  msgType,
			Uid:      uid,
			Sequence: sequence,
		},
		Body: body,
	})
	if err != nil {
		return nil, fmt.Errorf("transport: encode message: %w", err)
	}
	return pkt, nil
}

func (s *udpSender) Send(addr *net.UDPAddr, msgType uint8, uid uint64, sequence uint32, body []byte) error {
	pkt, err := s.encode(msgType, uid, sequence, body)
	if err != nil {
		return err
	}
	return s.sendPacket(addr, pkt)
}

func (s *udpSender) sendPacket(addr *net.UDPAddr, pkt []byte) error {
	if addr == nil {
		return errors.New("transport: nil remote addr")
	}
	sa, err := udpAddrToSockaddr(addr, s.ipv6)
	if err != nil {
		return err
	}

	// 读锁保护 fd：Close 会等所有在途发送结束后再关闭句柄，避免关闭后 fd 被复用
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		return errSenderClosed
	}
	if err := sendto(s.fd, pkt, sa); err != nil {
		return fmt.Errorf("transport: send to %s: %w", addr, err)
	}
	return nil
}

func (s *udpSender) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	return closeFD(s.fd)
}

// udpAddrToSockaddr 把 *net.UDPAddr 转成与监听 socket 地址族匹配的 syscall.Sockaddr。
// ipv6 为 true 时（IPv6 / 双栈监听 socket）一律使用 SockaddrInet6，
// IPv4 地址会以 IPv4-mapped IPv6（::ffff:a.b.c.d）形式发送；否则只接受 IPv4。
func udpAddrToSockaddr(addr *net.UDPAddr, ipv6 bool) (syscall.Sockaddr, error) {
	if ipv6 {
		ip16 := addr.IP.To16()
		if ip16 == nil {
			return nil, fmt.Errorf("transport: invalid udp addr %v", addr)
		}
		sa := &syscall.SockaddrInet6{Port: addr.Port}
		copy(sa.Addr[:], ip16)
		if addr.Zone != "" {
			if iface, err := net.InterfaceByName(addr.Zone); err == nil {
				sa.ZoneId = uint32(iface.Index)
			}
		}
		return sa, nil
	}
	ip4 := addr.IP.To4()
	if ip4 == nil {
		return nil, fmt.Errorf("transport: invalid udp addr %v", addr)
	}
	sa := &syscall.SockaddrInet4{Port: addr.Port}
	copy(sa.Addr[:], ip4)
	return sa, nil
}
