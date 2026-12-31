package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"udpGo/app/udp/handler"
	"udpGo/transport"
)

func main() {
	cfg := parseConfig()
	logger := newLogger(cfg.LogLevel)

	// 业务层：匹配 + 准备 + 帧同步
	h := handler.New(handler.Config{
		StartDelay:    cfg.StartDelay,
		ReadyAhead:    cfg.ReadyAhead,
		MatchDuration: cfg.MatchDuration,
		Rooms:         cfg.Rooms,
		WaitTimeout:   cfg.WaitTimeout,
		Logger:        logger,
	})

	// 底层：gnet UDP 传输
	srv := transport.NewServer(transport.Config{
		Addr:         cfg.Addr,
		Magic:        cfg.Magic,
		MaxBodySize:  cfg.MaxBodySize,
		Multicore:    cfg.Multicore,
		NumEventLoop: cfg.NumEventLoop,
		ReusePort:    cfg.ReusePort,
	}, h, logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger.Info("udp server starting",
		"addr", cfg.Addr, "magic", fmt.Sprintf("0x%04X", cfg.Magic),
		"startDelay", cfg.StartDelay, "readyAhead", cfg.ReadyAhead, "matchDuration", cfg.MatchDuration)

	// Start 阻塞运行，ctx 取消后自动优雅关闭 gnet
	startErr := srv.Start(ctx)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.Shutdown(shutdownCtx); err != nil {
		logger.Warn("shutdown handler", "err", err)
	}

	if startErr != nil {
		logger.Error("udp server exited with error", "err", startErr)
		os.Exit(1)
	}
	logger.Info("udp server stopped")
}
