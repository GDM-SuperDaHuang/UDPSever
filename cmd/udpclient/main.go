// udpclient 是一个端到端验证客户端：模拟 N 个（默认 6 个）UDP 玩家走完
// 匹配 -> 准备 -> 60Hz 帧同步 的完整流程，并校验服务器广播内容。
//
// 用法示例：
//
//	go run ./cmd/udpclient -addr 127.0.0.1:9000 -players 6 -battle 2s
//	go run ./cmd/udpclient -addr 127.0.0.1:9000 -notready          # 验证准备超时广播全 false
package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/proto"

	"udpGo/common/constValue"
	"udpGo/pkg/protocol"
	"udpGo/protobuf/pbGo"
)

type simClient struct {
	slot        int
	playerCount int
	uid         uint64
	magic       uint16
	conn        *net.UDPConn
	seq         atomic.Uint32
	matchID     atomic.Uint32
	nextFrame   uint32
	received    map[uint32]bool

	matchCh chan *pbGo.MatchResq
	readyCh chan *pbGo.ReadyResq

	mu              sync.Mutex
	framePackets    int
	fullMatchFrames map[uint32]bool // 收到过的、全部 Slot 输入全部与上报值一致的权威帧数量
	lastServerFrame uint32
	firstPacket     *pbGo.FrameSyncPacket
	lastPacket      *pbGo.FrameSyncPacket // 最后一个收到的包（可能是旧帧补发）
	lastCommitPkt   *pbGo.FrameSyncPacket // 最后一个正常提交包（最后一帧 == server_frame）
	badPackets      int
	recvErr         error

	done chan struct{}
	once sync.Once
}

func newSimClient(slot, playerCount int, serverAddr *net.UDPAddr, magic uint16) (*simClient, error) {
	// connected UDP：只有服务器监听端口发来的回包才会被内核接收，
	// 同时验证了服务端广播源端口与监听端口一致。
	conn, err := net.DialUDP("udp4", nil, serverAddr)
	if err != nil {
		return nil, err
	}
	c := &simClient{
		playerCount: playerCount,
		slot:        slot,
		uid:         uint64(10001 + slot),
		magic:       magic,
		conn:        conn,
		matchCh:     make(chan *pbGo.MatchResq, 4),
		readyCh:     make(chan *pbGo.ReadyResq, 4),
		done:        make(chan struct{}),
	}
	go c.readLoop()
	return c, nil
}

func (c *simClient) close() {
	c.once.Do(func() {
		close(c.done)
		_ = c.conn.Close()
	})
}

func (c *simClient) send(msgType uint8, msg proto.Message) error {
	body, err := proto.Marshal(msg)
	if err != nil {
		return err
	}
	seq := c.seq.Add(1)
	pkt, err := protocol.Encode(&protocol.Message{
		Header: protocol.MessageHeader{Magic: c.magic, MsgType: msgType, Uid: c.uid, Sequence: seq},
		Body:   body,
	})
	if err != nil {
		return err
	}
	_, err = c.conn.Write(pkt)
	return err
}

func (c *simClient) readLoop() {
	buf := make([]byte, 2048)
	for {
		_ = c.conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		n, err := c.conn.Read(buf)
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				select {
				case <-c.done:
					return
				default:
					continue
				}
			}
			select {
			case <-c.done:
				return
			default:
			}
			c.mu.Lock()
			if c.recvErr == nil {
				c.recvErr = err
			}
			c.mu.Unlock()
			return
		}
		msg, err := protocol.Decode(buf[:n], 0)
		if err != nil || msg.Header.Magic != c.magic {
			c.mu.Lock()
			c.badPackets++
			c.mu.Unlock()
			continue
		}
		switch msg.Header.MsgType {
		case constValue.MsgTypeMatch:
			resq := &pbGo.MatchResq{}
			if proto.Unmarshal(msg.Body, resq) == nil {
				select {
				case c.matchCh <- resq:
				default:
				}
			}
		case constValue.MsgTypeReady:
			resq := &pbGo.ReadyResq{}
			if proto.Unmarshal(msg.Body, resq) == nil && resq.MatchID != 0 && resq.MatchID == c.matchID.Load() {
				select {
				case c.readyCh <- resq:
				default:
				}
			}
		case constValue.MsgTypeFrameSync:
			pkt := &pbGo.FrameSyncPacket{}
			if proto.Unmarshal(msg.Body, pkt) == nil && pkt.MatchID != 0 && pkt.MatchID == c.matchID.Load() {
				c.mu.Lock()
				c.framePackets++
				c.lastServerFrame = max(c.lastServerFrame, pkt.ServerFrame)
				if c.firstPacket == nil {
					c.firstPacket = pkt
				}
				c.lastPacket = pkt
				if len(pkt.Frames) > 0 && pkt.Frames[len(pkt.Frames)-1].Frame == pkt.ServerFrame {
					c.lastCommitPkt = pkt
				}
				for _, sf := range pkt.Frames {
					if len(sf.Inputs) != c.playerCount {
						continue
					}
					if sf.Frame >= c.nextFrame {
						c.received[sf.Frame] = true
					}
					all := true
					for slot := range sf.Inputs {
						if sf.Inputs[slot] != expectedInput(slot, sf.Frame) {
							all = false
							break
						}
					}
					if all {
						c.fullMatchFrames[sf.Frame] = true
					}
				}
				for c.received[c.nextFrame] {
					delete(c.received, c.nextFrame)
					c.nextFrame++
				}
				c.mu.Unlock()
			}
		}
	}
}

func expectedInput(slot int, frame uint32) uint32 {
	return uint32(slot*7+int(frame%13)) % 16
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "FAIL: "+format+"\n", args...)
	os.Exit(1)
}

func main() {
	var (
		addr        = flag.String("addr", "127.0.0.1:9000", "服务器地址")
		magic       = flag.Uint("magic", uint(constValue.DefaultMagic), "消息魔数")
		players     = flag.Int("players", constValue.DefaultPlayerCount, "单局模拟人数，需与房间 playerCount 一致")
		roomType    = flag.Uint("room-type", 0, "匹配房间类型")
		notReady    = flag.Bool("notready", false, "最后一名玩家不发送 ReadyReq，验证准备超时广播全 false")
		battle      = flag.Duration("battle", 2*time.Second, "StartTime 之后观察帧同步的时长")
		waitTimeout = flag.Duration("timeout", 15*time.Second, "等待匹配/准备响应的超时时间")
	)
	flag.Parse()
	if *players < 2 {
		fail("players(%d) < 2", *players)
	}

	serverAddr, err := net.ResolveUDPAddr("udp4", *addr)
	if err != nil {
		fail("resolve addr: %v", err)
	}

	clients := make([]*simClient, 0, *players)
	for i := 0; i < *players; i++ {
		c, err := newSimClient(i, *players, serverAddr, uint16(*magic))
		if err != nil {
			fail("dial: %v", err)
		}
		clients = append(clients, c)
	}
	defer func() {
		for _, c := range clients {
			c.close()
		}
	}()

	// ---------- 1. 匹配 ----------
	fmt.Printf("发送 MatchReq: %d 名玩家\n", len(clients))
	for _, c := range clients {
		if err := c.send(constValue.MsgTypeMatch, &pbGo.MatchReq{RoomType: uint32(*roomType)}); err != nil {
			fail("uid=%d send MatchReq: %v", c.uid, err)
		}
	}

	group := clients
	var firstMatch *pbGo.MatchResq
	matchDeadline := time.Now().Add(*waitTimeout)
	for _, c := range group {
		remaining := time.Until(matchDeadline)
		if remaining <= 0 {
			fail("等待 MatchResq 超时")
		}
		select {
		case resq := <-c.matchCh:
			if resq.MatchID == 0 || resq.StartFrame == 0 || resq.StartTime <= 0 {
				fail("uid=%d 非法 MatchResq: %v", c.uid, resq)
			}
			c.nextFrame = resq.StartFrame
			c.received = make(map[uint32]bool)
			c.fullMatchFrames = make(map[uint32]bool)
			c.matchID.Store(resq.MatchID)
			if firstMatch == nil {
				firstMatch = resq
			} else if resq.MatchID != firstMatch.MatchID || resq.StartFrame != firstMatch.StartFrame ||
				resq.StartTime != firstMatch.StartTime {
				fail("uid=%d MatchResq 不一致: %v vs %v", c.uid, resq, firstMatch)
			}
		case <-time.After(remaining):
			fail("uid=%d 等待 MatchResq 超时", c.uid)
		}
	}
	fmt.Printf("MatchResq 一致: MatchID=%d StartFrame=%d ServerTime=%d StartTime=%d (准备时间 %dms)\n",
		firstMatch.MatchID, firstMatch.StartFrame, firstMatch.ServerTime, firstMatch.StartTime,
		firstMatch.StartTime-firstMatch.ServerTime)

	// ---------- 2. 准备 ----------
	readyCount := len(group)
	if *notReady {
		readyCount = len(group) - 1
	}
	fmt.Printf("发送 ReadyReq: %d/%d 名玩家\n", readyCount, len(group))
	for i := 0; i < readyCount; i++ {
		if err := clients[i].send(constValue.MsgTypeReady, &pbGo.ReadyReq{MatchID: firstMatch.MatchID}); err != nil {
			fail("uid=%d send ReadyReq: %v", clients[i].uid, err)
		}
	}

	readyDeadline := time.UnixMilli(firstMatch.StartTime).Add(2 * time.Second)
	if limit := time.Now().Add(*waitTimeout); limit.Before(readyDeadline) {
		readyDeadline = limit
	}
	var readyResq *pbGo.ReadyResq
	retry := time.NewTicker(250 * time.Millisecond)
	timeout := time.NewTimer(time.Until(readyDeadline))
	for i, c := range group {
	waitReady:
		for {
			select {
			case resq := <-c.readyCh:
				if len(resq.PlayerInfos) != len(group) {
					fail("uid=%d ReadyResq 位置数错误", c.uid)
				}
				if readyResq == nil {
					readyResq = resq
				} else if !proto.Equal(readyResq, resq) {
					fail("准备结果不一致")
				}
				break waitReady
			case <-retry.C:
				for j := i; j < readyCount; j++ {
					if err := group[j].send(constValue.MsgTypeReady, &pbGo.ReadyReq{MatchID: firstMatch.MatchID}); err != nil {
						fail("重发 ReadyReq: %v", err)
					}
				}
			case <-timeout.C:
				fail("uid=%d 等待 ReadyResq 超时", c.uid)
			}
		}
	}
	retry.Stop()
	timeout.Stop()

	readyUIDs := 0
	for _, info := range readyResq.PlayerInfos {
		if info != nil && info.Uid != 0 {
			readyUIDs++
		}
	}
	if *notReady {
		if readyUIDs != 0 {
			fail("未全员准备时应广播 全部空位置，实际有 %d 个非空: %v", readyUIDs, readyResq.PlayerInfos)
		}
		fmt.Printf("准备超时校验通过: ReadyResq 所有位置为空(false)\n")
		// 再观察一小段时间，确认不会开始广播帧
		time.Sleep(300 * time.Millisecond)
		for _, c := range group {
			c.mu.Lock()
			n := c.framePackets
			c.mu.Unlock()
			if n != 0 {
				fail("uid=%d 准备失败后仍收到 %d 个 FrameSyncPacket", c.uid, n)
			}
		}
		fmt.Println("OK")
		return
	}
	if readyUIDs != len(group) {
		fail("全员准备时应广播 全员 PlayerInfo，实际非空=%d: %v", readyUIDs, readyResq.PlayerInfos)
	}
	// Slot 由服务器按到达顺序分配（多 event loop 下到达顺序不固定），客户端从 ReadyResq 里读取自己的 Slot
	slotOfUID := make(map[uint64]int, len(group))
	for slot, info := range readyResq.PlayerInfos {
		uid := uint64(info.Uid)
		if _, dup := slotOfUID[uid]; dup {
			fail("ReadyResq 中 uid=%d 重复", uid)
		}
		slotOfUID[uid] = slot
	}
	for _, c := range group {
		slot, ok := slotOfUID[c.uid]
		if !ok {
			fail("uid=%d 不在 ReadyResq 中: %v", c.uid, readyResq.PlayerInfos)
		}
		c.slot = slot
	}
	fmt.Printf("ReadyResq 校验通过: 所有玩家全部就绪，Slot 分配: %v\n", slotOfUID)

	// ---------- 3. 60Hz 上报输入 ----------
	startAt := time.UnixMilli(firstMatch.StartTime)
	if d := time.Until(startAt); d > 0 {
		fmt.Printf("等待 StartTime，还有 %dms...\n", d.Milliseconds())
		time.Sleep(d)
	}
	fmt.Printf("战斗开始，60Hz 上报输入，观察 %s...\n", *battle)

	battleEnd := startAt.Add(*battle)
	sendErrCount := 0
	// sendFrame 在第 k 个逻辑帧窗口开始时上报该帧输入（附带最近 3 帧历史冗余）
	sendFrame := func(k uint64) {
		frame := firstMatch.StartFrame + uint32(k)
		for _, c := range group {
			inputs := make([]*pbGo.FrameInput, 0, 4)
			for i := uint32(0); i < 4; i++ {
				if frame < firstMatch.StartFrame+i {
					continue
				}
				f := frame - i
				inputs = append(inputs, &pbGo.FrameInput{Frame: f, Input: expectedInput(c.slot, f)})
			}
			req := &pbGo.InputReq{MatchID: firstMatch.MatchID, Inputs: inputs}
			c.mu.Lock()
			if c.nextFrame <= c.lastServerFrame {
				if c.lastServerFrame-c.nextFrame >= 64 {
					fail("uid=%d 缺帧 %d 已超出补帧窗口", c.uid, c.nextFrame)
				}
				req.RecoverFrom = c.nextFrame
			}
			c.mu.Unlock()
			if err := c.send(constValue.MsgTypeInput, req); err != nil {
				sendErrCount++
			}
		}
	}

	sendFrame(0)
	ticker := time.NewTicker(time.Second / constValue.FrameRate)
	defer ticker.Stop()
	k := uint64(1)
	for now := range ticker.C {
		if !now.Before(battleEnd) {
			break
		}
		sendFrame(k)
		k++
	}

	// 多等 100ms 收尾包
	time.Sleep(100 * time.Millisecond)

	// ---------- 4. 校验广播 ----------
	minPackets := 0
	minFullMatch := -1
	var lastFrames uint32
	for _, c := range group {
		c.mu.Lock()
		pkts, last, bad, recvErr := c.framePackets, c.lastServerFrame, c.badPackets, c.recvErr
		lastPkt := c.lastCommitPkt
		fullMatch := len(c.fullMatchFrames)
		next := c.nextFrame
		c.mu.Unlock()
		if recvErr != nil {
			fail("uid=%d 读包错误: %v", c.uid, recvErr)
		}
		if bad != 0 {
			fail("uid=%d 收到 %d 个坏包", c.uid, bad)
		}
		if next <= last {
			fail("uid=%d 缺少第 %d 帧，最新帧 %d", c.uid, next, last)
		}
		if pkts == 0 {
			fail("uid=%d 没有收到任何 FrameSyncPacket", c.uid)
		}
		if minPackets == 0 || pkts < minPackets {
			minPackets = pkts
		}
		if minFullMatch < 0 || fullMatch < minFullMatch {
			minFullMatch = fullMatch
		}
		if lastFrames == 0 || last < lastFrames {
			lastFrames = last
		}
		// 最后一个正常提交包应为最近 4 帧（按帧号升序，连续，最后一帧 = server_frame）
		if lastPkt == nil {
			fail("uid=%d 没有收到正常提交的 FrameSyncPacket", c.uid)
		}
		if lastPkt != nil {
			if len(lastPkt.Frames) == 0 || len(lastPkt.Frames) > 4 {
				fail("uid=%d 最后一包帧数=%d", c.uid, len(lastPkt.Frames))
			}
			prev := uint32(0)
			for j, sf := range lastPkt.Frames {
				if len(sf.Inputs) != c.playerCount {
					fail("uid=%d SyncFrame(frame=%d) 输入位置数=%d", c.uid, sf.Frame, len(sf.Inputs))
				}
				if j > 0 && sf.Frame != prev+1 {
					fail("uid=%d 历史帧不连续: %d -> %d", c.uid, prev, sf.Frame)
				}
				prev = sf.Frame
			}
			if lastPkt.Frames[len(lastPkt.Frames)-1].Frame != lastPkt.ServerFrame {
				fail("uid=%d 最后一帧 %d != server_frame %d", c.uid, lastPkt.Frames[len(lastPkt.Frames)-1].Frame, lastPkt.ServerFrame)
			}
		}
		fmt.Printf("  uid=%d slot=%d: 收到 FrameSyncPacket=%d 最新 server_frame=%d 全 Slot 匹配帧=%d\n",
			c.uid, c.slot, pkts, last, fullMatch)
	}

	expectedFrames := int((*battle) * constValue.FrameRate / time.Second)
	if int64(lastFrames)-int64(firstMatch.StartFrame)+1 < int64(expectedFrames)-10 {
		fail("server_frame 推进过慢: last=%d, start=%d, 期望约 %d 帧", lastFrames, firstMatch.StartFrame, expectedFrames)
	}
	if minFullMatch < expectedFrames/2 {
		fail("全部 Slot 输入与上报值完全一致的权威帧过少: min=%d, 期望约 %d", minFullMatch, expectedFrames)
	}
	if sendErrCount > 0 {
		fmt.Printf("WARN: 发送失败 %d 次\n", sendErrCount)
	}
	fmt.Printf("OK: 所有玩家收到一致的帧同步广播，最新 server_frame=%d，包数最少=%d\n", lastFrames, minPackets)
}
