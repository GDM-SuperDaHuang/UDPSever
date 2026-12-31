package main

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"udpGo/app/udp/handler"
	"udpGo/common/constValue"
)

type appConfig struct {
	Addr          string
	Magic         uint16
	MaxBodySize   int
	Multicore     bool
	NumEventLoop  int
	ReusePort     bool
	StartDelay    time.Duration
	ReadyAhead    time.Duration
	MatchDuration time.Duration
	Rooms         map[uint32]handler.RoomConfig
	WaitTimeout   time.Duration
	LogLevel      slog.Level
}

//go:embed config/room_durations.json
var defaultRooms []byte

func loadRooms(path string) (map[uint32]handler.RoomConfig, error) {
	data := defaultRooms
	if path != "" {
		var err error
		data, err = os.ReadFile(path)
		if err != nil {
			return nil, err
		}
	}
	var settings map[uint32]struct {
		PlayerCount     int     `json:"playerCount"`
		DurationSeconds uint32  `json:"durationSeconds"`
		MaxLives        *uint32 `json:"maxLives"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, err
	}
	if len(settings) == 0 {
		return nil, fmt.Errorf("empty room configuration")
	}
	rooms := make(map[uint32]handler.RoomConfig, len(settings))
	for id, room := range settings {
		if room.PlayerCount < 2 || room.PlayerCount%2 != 0 {
			return nil, fmt.Errorf("roomType %d: playerCount must be positive and even, got %d", id, room.PlayerCount)
		}
		sec := room.DurationSeconds
		if sec == 0 || uint64(sec)*constValue.FrameRate > 1<<32-1 {
			return nil, fmt.Errorf("roomType %d: invalid duration %d seconds", id, sec)
		}
		// Accept older room files without the field, but reject an explicit zero.
		lives := uint32(3)
		if id >= 1 && id <= 3 {
			lives = id + 2
		}
		if room.MaxLives != nil {
			lives = *room.MaxLives
			if lives == 0 {
				return nil, fmt.Errorf("roomType %d: maxLives must be positive", id)
			}
		}
		rooms[id] = handler.RoomConfig{PlayerCount: room.PlayerCount, Duration: time.Duration(sec) * time.Second, MaxLives: lives}
	}
	return rooms, nil
}

func parseConfig() appConfig {
	var (
		c        appConfig
		magic    uint
		logLevel string
	)
	flag.StringVar(&c.Addr, "addr", "0.0.0.0:9000", "UDP 监听地址")
	flag.UintVar(&magic, "magic", uint(constValue.DefaultMagic), "消息魔数 Magic (0~65535)")
	flag.IntVar(&c.MaxBodySize, "max-body", 0, "消息体最大字节数，0 使用协议上限")
	flag.BoolVar(&c.Multicore, "multicore", false, "是否启用 gnet 多核 (多 event loop)")
	flag.IntVar(&c.NumEventLoop, "loops", 0, "gnet event loop 数量，0 自动")
	flag.BoolVar(&c.ReusePort, "reuseport", false, "是否开启 SO_REUSEPORT")
	flag.DurationVar(&c.StartDelay, "start-delay", 5*time.Second, "MatchResq 下发到 StartTime 的准备时间")
	flag.DurationVar(&c.ReadyAhead, "ready-ahead", time.Second, "StartTime 前多久截止准备")
	roomFile := flag.String("room-config", "", "房间人数、时长和每人命数的 JSON 文件，默认使用内嵌的 app/udp/config/room_durations.json")
	flag.DurationVar(&c.MatchDuration, "match-duration", 10*time.Minute, "未配置 roomType 0 时的默认时长")
	flag.DurationVar(&c.WaitTimeout, "wait-timeout", 30*time.Second, "匹配队列单人最长等待时间")
	flag.StringVar(&logLevel, "log-level", "info", "日志级别: debug/info/warn/error")
	flag.Parse()
	rooms, err := loadRooms(*roomFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid room config:", err)
		os.Exit(2)
	}
	c.Rooms = rooms

	if magic > 0xFFFF {
		fmt.Fprintf(os.Stderr, "invalid -magic %d: must be in 0..65535\n", magic)
		os.Exit(2)
	}
	c.Magic = uint16(magic)
	c.LogLevel = parseLogLevel(logLevel)
	if c.StartDelay <= c.ReadyAhead {
		fmt.Printf("warning: start-delay(%s) <= ready-ahead(%s), ready-ahead will be adjusted\n", c.StartDelay, c.ReadyAhead)
	}
	return c
}

func parseLogLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func newLogger(level slog.Level) *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
}
