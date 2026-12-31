package transport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/panjf2000/gnet/v2"
	"github.com/panjf2000/gnet/v2/pkg/logging"

	"udpGo/pkg/protocol"
)

// Config UDP 传输层配置。
type Config struct {
	Addr             string // 监听地址，例如 "0.0.0.0:9000" 或 ":9000"
	Magic            uint16 // 消息魔数，不匹配的数据报直接丢弃
	MaxBodySize      int    // 消息体上限，<=0 使用 protocol.MaxBodySize
	Multicore        bool   // 是否启用 gnet 多核（多 event loop）
	NumEventLoop     int    // event loop 数量，0 由 gnet 自动决定
	ReusePort        bool
	ReadBufferCap    int
	SocketRecvBuffer int
	SocketSendBuffer int
}

// Server 基于 gnet 的 UDP 服务器，实现 gnet.EventHandler。
// 生命周期：NewServer -> Start(ctx) 阻塞运行；ctx 取消后自动 Stop 并返回。
type Server struct {
	gnet.BuiltinEventEngine

	cfg     Config
	handler Handler
	logger  *slog.Logger

	// 冷路径字段：只在 Start / Stop / OnBoot / OnShutdown 中访问。
	// mu 保护 engine / booted：OnBoot 在 gnet.Run 所在 goroutine 写入，Stop 可能在 ctx 监听 goroutine 读取。
	// bootErr 只在 OnBoot（gnet.Run 内同步调用）写入、gnet.Run 返回后由同一个 Start goroutine 读取，无需加锁。
	mu            sync.Mutex
	engine        gnet.Engine
	booted        bool
	stopRequested bool // Stop 在 OnBoot 之前被调用：等 OnBoot 后立即关闭引擎
	bootErr       error

	// 热路径字段：OnTraffic 在 gnet event loop 中无锁读取。
	sender atomic.Pointer[udpSender]
	ctx    atomic.Pointer[context.Context]

	doneOnce sync.Once
	done     chan struct{}
}

// NewServer 创建 UDP 服务器。cfg.Addr 为空时默认 ":9000"。
func NewServer(cfg Config, handler Handler, logger *slog.Logger) *Server {
	if cfg.Addr == "" {
		cfg.Addr = ":9000"
	}
	if cfg.MaxBodySize <= 0 || cfg.MaxBodySize > protocol.MaxBodySize {
		cfg.MaxBodySize = protocol.MaxBodySize
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		cfg:     cfg,
		handler: handler,
		logger:  logger,
		done:    make(chan struct{}),
	}
}

// Start 启动 gnet 并阻塞，直到 ctx 取消或引擎异常退出。
func (s *Server) Start(ctx context.Context) error {
	if s.handler == nil {
		return errors.New("transport: nil handler")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	s.setContext(ctx)

	// ctx 取消时优雅停止 gnet
	go func() {
		select {
		case <-ctx.Done():
			stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := s.Stop(stopCtx); err != nil {
				s.logger.Warn("transport stop engine", "err", err)
			}
		case <-s.done:
		}
	}()

	err := gnet.Run(s, "udp://"+s.cfg.Addr, s.options()...)
	s.markDone()

	// OnBoot 是在 gnet.Run 内部同步调用的，和 Start 在同一个 goroutine 上，
	// 因此这里直接读 bootErr 即可（sequenced before），不需要锁。
	if s.bootErr != nil {
		return s.bootErr
	}
	return err
}

// Stop 优雅关闭 gnet 引擎。可重复调用。
func (s *Server) Stop(ctx context.Context) error {
	// Stop 可能在 ctx 监听 goroutine 中被调用，与 gnet.Run goroutine 里的 OnBoot/OnShutdown 并发，
	// 所以 engine / booted 必须加锁读取。
	s.mu.Lock()
	eng, booted := s.engine, s.booted
	if !booted {
		// 引擎尚未 boot（例如 ctx 在启动阶段就被取消）：记录请求，OnBoot 时立即关闭，
		// 避免 Stop 落空导致 gnet.Run 永久阻塞。
		s.stopRequested = true
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	return eng.Stop(ctx)
}

func (s *Server) options() []gnet.Option {
	opts := []gnet.Option{
		gnet.WithMulticore(s.cfg.Multicore),
		gnet.WithLogLevel(logging.WarnLevel),
	}
	if s.cfg.NumEventLoop > 0 {
		opts = append(opts, gnet.WithNumEventLoop(s.cfg.NumEventLoop))
	}
	if s.cfg.ReusePort {
		opts = append(opts, gnet.WithReusePort(true))
	}
	if s.cfg.ReadBufferCap > 0 {
		opts = append(opts, gnet.WithReadBufferCap(s.cfg.ReadBufferCap))
	}
	if s.cfg.SocketRecvBuffer > 0 {
		opts = append(opts, gnet.WithSocketRecvBuffer(s.cfg.SocketRecvBuffer))
	}
	if s.cfg.SocketSendBuffer > 0 {
		opts = append(opts, gnet.WithSocketSendBuffer(s.cfg.SocketSendBuffer))
	}
	return opts
}

// setBootErr 只在 OnBoot（Start goroutine 上的 gnet.Run 内）调用，无需加锁。
func (s *Server) setBootErr(err error) {
	if s.bootErr == nil {
		s.bootErr = err
	}
	s.logger.Error("transport boot failed", "err", err)
}

func (s *Server) markDone() {
	s.doneOnce.Do(func() { close(s.done) })
}

// setContext 保存传给 Handler 的 ctx（冷路径，仅在 Start 中调用一次）。
func (s *Server) setContext(ctx context.Context) {
	s.ctx.Store(&ctx)
}

// loadContext 无锁读取 ctx，未设置时回退到 context.Background()。
func (s *Server) loadContext() context.Context {
	if p := s.ctx.Load(); p != nil && *p != nil {
		return *p
	}
	return context.Background()
}

// OnBoot 引擎就绪：复制监听 socket 句柄，创建与监听端口同源的发送通道。
func (s *Server) OnBoot(eng gnet.Engine) gnet.Action {
	fd, err := eng.DupListener("udp", s.cfg.Addr)
	if err != nil {
		s.setBootErr(fmt.Errorf("transport: dup udp listener: %w", err))
		return gnet.Shutdown
	}

	ipv6, err := socketIsIPv6(fd)
	if err != nil {
		_ = closeFD(fd)
		s.setBootErr(fmt.Errorf("transport: detect udp listener family: %w", err))
		return gnet.Shutdown
	}

	sender := &udpSender{fd: fd, magic: s.cfg.Magic, ipv6: ipv6}
	s.sender.Store(sender)
	s.mu.Lock()
	s.engine = eng
	s.booted = true
	stopRequested := s.stopRequested
	s.mu.Unlock()

	if stopRequested {
		// Start 阶段 ctx 已取消：不再启动事件循环，直接释放发送句柄并退出。
		s.sender.Store(nil)
		_ = sender.Close()
		s.mu.Lock()
		s.booted = false
		s.mu.Unlock()
		s.logger.Info("udp transport stopped before boot")
		return gnet.Shutdown
	}

	s.logger.Info("udp transport listening",
		"addr", s.cfg.Addr, "magic", fmt.Sprintf("0x%04X", s.cfg.Magic), "ipv6", ipv6)
	return gnet.None
}

// OnShutdown 引擎关闭：释放发送 socket。
func (s *Server) OnShutdown(_ gnet.Engine) {
	s.mu.Lock()
	s.booted = false
	s.mu.Unlock()
	if sender := s.sender.Swap(nil); sender != nil {
		_ = sender.Close()
	}
}

// OnTraffic gnet 收到一个 UDP 数据报时触发（仅做底层解包 / 校验 / 分发）。
func (s *Server) OnTraffic(c gnet.Conn) gnet.Action {
	n := c.InboundBuffered()
	if n <= 0 {
		return gnet.None
	}
	if n > protocol.HeaderSize+s.cfg.MaxBodySize {
		s.logger.Debug("drop datagram: too large", "size", n)
		return gnet.None
	}

	buf := make([]byte, n)
	if _, err := c.Read(buf); err != nil {
		s.logger.Debug("drop datagram: read failed", "err", err)
		return gnet.None
	}
	msg, err := protocol.Decode(buf, s.cfg.MaxBodySize)
	if err != nil {
		s.logger.Debug("drop datagram: decode failed", "err", err)
		return gnet.None
	}
	if msg.Header.Magic != s.cfg.Magic {
		s.logger.Debug("drop datagram: bad magic", "magic", msg.Header.Magic)
		return gnet.None
	}
	remote, ok := c.RemoteAddr().(*net.UDPAddr)
	if !ok {
		return gnet.None
	}
	// gnet 的 UDP conn 在 OnTraffic 返回后会被回收，这里拷贝地址
	from := *remote
	if remote.IP != nil {
		from.IP = append(net.IP(nil), remote.IP...)
	}

	sender := s.sender.Load()
	if sender == nil {
		return gnet.None
	}
	s.dispatch(s.loadContext(), &Request{Header: msg.Header, Body: msg.Body, From: &from}, sender)
	return gnet.None
}

// dispatch 隔离业务层 panic，避免拖垮 gnet event loop。
func (s *Server) dispatch(ctx context.Context, req *Request, sender Sender) {
	defer func() {
		if r := recover(); r != nil {
			s.logger.Error("handler panic",
				"msgType", req.Header.MsgType, "uid", req.Header.Uid,
				"panic", r, "stack", string(debug.Stack()))
		}
	}()
	s.handler.Handle(ctx, req, sender)
}
