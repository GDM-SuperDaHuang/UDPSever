package handler

import (
	"log/slog"
	"time"
)

type RoomConfig struct {
	PlayerCount int
	Duration    time.Duration
	MaxLives    uint32
}

// Config 业务层配置（匹配 / 准备 / 帧调度参数）。
type Config struct {
	Rooms           map[uint32]RoomConfig // 按 roomType 设置人数和战斗时长
	StartDelay      time.Duration         // MatchResq 下发到 StartTime 之间的准备时间
	ReadyAhead      time.Duration         // StartTime 前多久截止准备（超时未全员准备则广播全 false）
	MatchDuration   time.Duration         // 一局战斗持续时长
	WaitTimeout     time.Duration         // 匹配队列单人最长等待时间
	StartFrame      uint32                // 每局起始帧号（必须 >= 1）
	HistoryFrames   int                   // FrameSyncPacket 携带的权威帧数量（最新 1 帧 + 历史帧，默认 4）
	RingSize        int                   // 服务器保留的最近帧数（环形缓冲，默认 64）
	MaxPendingAhead uint32                // 允许客户端超前提交的最大帧数
	InputQueueSize  int                   // 每个 Match 的输入队列长度
	ReadyQueueSize  int                   // 每个 Match 的准备队列长度
	Logger          *slog.Logger
}

func (c Config) withDefaults() Config {
	if c.StartDelay <= 0 {
		c.StartDelay = 5 * time.Second
	}
	if c.ReadyAhead <= 0 {
		c.ReadyAhead = time.Second
	}
	if c.MatchDuration <= 0 {
		c.MatchDuration = 10 * time.Minute
	}
	if c.WaitTimeout <= 0 {
		c.WaitTimeout = 30 * time.Second
	}
	if c.StartFrame == 0 {
		c.StartFrame = 1
	}
	if c.HistoryFrames <= 0 {
		c.HistoryFrames = 4
	}
	if c.RingSize <= 0 {
		c.RingSize = 64
	}
	if c.RingSize < c.HistoryFrames {
		c.RingSize = c.HistoryFrames
	}
	if c.MaxPendingAhead == 0 {
		c.MaxPendingAhead = 8
	}
	if c.InputQueueSize <= 0 {
		c.InputQueueSize = 1024
	}
	if c.ReadyQueueSize <= 0 {
		c.ReadyQueueSize = 16
	}
	if c.Logger == nil {
		c.Logger = slog.Default()
	}
	// 准备阶段至少要留出一点时间，配置不合理时兜底
	if c.StartDelay <= c.ReadyAhead {
		c.ReadyAhead = c.StartDelay / 2
	}
	return c
}
