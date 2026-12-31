# udpGo — 基于 gnet 的 UDP 帧同步服务器

支持 1v1、2v2、3v3 的 UDP 帧同步对战游戏。

- **底层传输**：`gnet v2`（`github.com/panjf2000/gnet/v2`）事件循环收包 + 同端口发送通道；
- **业务层**：匹配、准备、固定 60Hz 帧调度、输入合并、广播、最近 64 帧保留；
- **协议分发**：`protobuf/protoHandlerInit/method.go` 维护 `协议号 -> 方法名`，业务层按方法名反射调用（与 `gameServerGo` 的 `protoHandlerInit` 用法一致）；
- **分层**：底层只认字节和消息头，不认识 protobuf 与 Match；业务层只认 `transport.Request` / `transport.Sender`，不接触 gnet 与 socket。

## 目录结构

```
udpGo/
├── config/room_durations.json     # 各房间类型的人数、时长和每人命数
├── cmd/bridge/                    # 独立 Go 桥接器，托管网页并转发 WebSocket ↔ UDP
├── native/                        # C++ 客户端（Windows 和 WebAssembly）
│   ├── assets/                    # 骨骼、图集和场景素材
│   ├── tools/rules/               # Go 配置编译工具
│   ├── config/skills.json         # C++ 版英雄属性、技能和动画
│   └── config/arena.json          # C++ 版平台位置和本地练习命数
├── internal/inputwire/            # UDP 服和 WebSocket 桥共用的常规输入包解析
├── pkg/protocol/                  # 【最底层】线协议编解码（只依赖标准库）
│   ├── message.go                 #   MessageHeader / Message、Encode / Decode
│   └── message_test.go
├── transport/                     # 【传输层】基于 gnet 的 UDP 服务器（不认识 protobuf / 业务）
│   ├── handler.go                 #   Request / Sender / Handler 接口
│   ├── sender.go                  #   通过复制监听 socket 句柄发包（源端口 = 监听端口）
│   ├── sender_windows.go          #   Windows: WSASendTo
│   ├── sender_unix.go             #   Unix: syscall.Sendto
│   ├── server.go                  #   gnet EventHandler、魔数校验、解包、分发
│   └── server_test.go
├── protobuf/
│   ├── proto/input.proto          # 业务协议（帧同步）
│   ├── proto/login.proto
│   ├── pbGo/                      # protoc 生成代码
│   └── protoHandlerInit/method.go # 协议号 -> 处理方法名 映射 + 推送协议号
├── common/constValue/protocol.go  # 业务层协议号 / 帧率 / 默认魔数常量
├── app/udp/                       # 【业务层入口】
│   ├── main.go                    # 组装 transport + handler
│   ├── config.go                  # 命令行参数
│   └── handler/
│       ├── handler.go             # Handler：按 method.go 反射分发，实现 transport.Handler
│       ├── match_handler.go       # 1 MatchHandler
│       ├── ready_handler.go       # 2 ReadyReqHandler
│       ├── input_handler.go       # 3 InputHandler
│       ├── match_manager.go       # 匹配队列、对局索引、每局一个 goroutine
│       ├── match.go               # 单局状态机：MatchResq -> 准备 -> 60Hz 帧循环
│       ├── config.go              # 业务参数
│       └── match_test.go
└── cmd/udpclient/main.go          # 端到端验证客户端（模拟 6 个玩家）
```

依赖方向（单向，无环）：

```
app/udp  ──►  app/udp/handler  ──►  transport  ──►  pkg/protocol
                    │                   ▲
                    ├──► protobuf/pbGo  │（handler 只依赖 transport 的接口）
                    └──► protoHandlerInit
```

## 快速开始

### Docker Compose 部署

网页版入口为 [基米斗](https://www.youdianqu.top/jmd/)。Nginx 在 Docker 宿主机上处理 HTTPS 和 WSS，Bridge 镜像自带网页资源。两个容器通过 `cat_pk_game_network` 通信，无需将网页复制到 `/var/games`。

#### 在服务器上启动

将 [docker-compose.yml](docker-compose.yml) 和 [config/room_durations.json](config/room_durations.json) 按目录结构放到服务器上。确认容器用户 `nobody` 能读取房间配置。在 Compose 文件所在目录执行下面的命令。若使用已有的 Swarm 网络，该网络需要允许独立容器接入。

```sh
docker network inspect cat_pk_game_network >/dev/null 2>&1 || docker network create cat_pk_game_network
```

使用 Harbor 上已发布的镜像时，按需执行 `docker login harbor.youdianqu.top`，然后运行 `docker compose pull`。使用离线包时，解压后执行 `docker image load -i udpgo-images.tar`，可跳过登录和拉取。两种方式准备好镜像后都执行以下命令。

```sh
docker compose up -d --pull never
docker compose ps
curl -fsSI http://127.0.0.1:8181/
```

#### 接入宿主机 Nginx

将 [app/udp/nginx.conf](app/udp/nginx.conf) 中“基米斗”一段的三个 `location` 放到 `www.youdianqu.top` 监听 443 的 `server` 内。若使用离线包，可执行 `sudo install -D -m 0644 jmd.locations /etc/nginx/snippets/jmd.locations`，再在同一 `server` 中添加一行 `include /etc/nginx/snippets/jmd.locations;`。两种方式只选一种，保留官网和其他游戏的配置。

- `/jmd` 跳转到 `/jmd/`。Nginx 去掉前缀后将页面和资源转给 `127.0.0.1:8181`。
- 客户端连接 `wss://www.youdianqu.top/play`。Nginx 先校验域名和浏览器来源，再按 Bridge 的本机 HTTP 地址转发握手。保留根路径 `/play` 和来源校验，否则联机可能失败。

```sh
sudo nginx -t && sudo nginx -s reload
curl -fsSI https://www.youdianqu.top/jmd/
curl -fsSI https://www.youdianqu.top/jmd/CloudMeadow.wasm
```

两次请求应返回 200，WASM 的类型应为 `application/wasm`。打开两个浏览器窗口选同一 1v1 房间并匹配，开发者工具中的 `/play` 握手应返回 101。排查问题时执行 `docker compose logs --tail=100`。

Compose 将 TCP 8181 和 UDP 9000 绑定到宿主机回环地址，网页对战只通过 Nginx 进入。远程 Windows 原生客户端需要 UDP 直连，可将 `127.0.0.1:9000:9000/udp` 中的地址改为宿主机的指定网卡 IPv4，限制允许访问的来源后重新部署。只修改房间配置时运行 `docker compose restart udpgo-udp`，重启会中断当前对局。

#### 从源码构建镜像

在仓库根目录可以分别构建两个镜像。仅构建 UDP 服务时无需准备 Web 客户端。构建 Bridge 前，请运行 [native/build-web.cmd](native/build-web.cmd) 或将 `CloudMeadow-web.zip` 解压到 `native/release/web/`。

```sh
docker build -f app/udp/Dockerfile -t harbor.youdianqu.top/person/udp1.0:latest .
docker build -f cmd/bridge/Dockerfile -t harbor.youdianqu.top/person/udpbridge1.0:latest .
```

更新网页后需要重新构建 Bridge 镜像。要制作离线镜像包，在构建机上执行下列命令，将生成的文件与 Compose 文件和房间配置一起复制到同架构的服务器。

```sh
docker image save -o udpgo-images.tar harbor.youdianqu.top/person/udp1.0:latest harbor.youdianqu.top/person/udpbridge1.0:latest
```

运行 `docker compose down` 可停止并移除容器，外部网络会保留。

### C++ 客户端联机

Windows 版通过 UDP 直连。WebAssembly 版通过同源 WebSocket `/play` 和 `cloudmeadow.v1` 二进制子协议连接 Go 桥接器，每个浏览器有独立的 UID、序号和 UDP 套接字。

本地运行时，在仓库根目录执行 `go run ./app/udp`，再打开 Windows 客户端，或在生成 WebAssembly 发布文件后另开终端执行 `go run ./cmd/bridge`，访问 [本机游戏](http://127.0.0.1:8181/)。桥接器默认读取 `native/release/web/`，可用 `-root` 指定其他发布目录。Windows 也可双击 `native/start-web.cmd` 在 8090 端口启动。选相同的房间人数，按 M 匹配。详细操作见 [客户端说明](native/README.md)。

| 环境变量 | 用途 |
| --- | --- |
| `UDP_HOST`、`UDP_PORT` | 目标 UDP 游戏服，默认 `127.0.0.1:9000` |
| `PORT` | Go 桥接器的 HTTP 和 WebSocket 监听端口，默认 8181 |
| `MEADOW_LAN` | 可选的本机私有 IPv4 地址，允许同一子网访问，默认仅本机 |

修改协议源文件 `protobuf/proto/input.proto` 后，运行 `generatePb.bat` 更新 Go 消息，同步检查 `native/Source/Online.cpp` 的字段编解码，再重新构建相关程序。

匹配时 `MatchReq.heroType` 取 1 至 5，依次为橘猫、狸花猫、牛奶猫、三花猫和蓝猫。未指定或越界时使用橘猫。服务端在首次入队时锁定选择，通过 `ReadyResq` 下发阵容，席位前后两半分别为蓝队、红队。客户端按相同输入模拟伤害、隐身、控制和复活。隐身只控制画面可见性。

### 空中平台

长按 W 跳上两侧草台，再向中间跳到高台。站在平台时可以移动、下蹲和施放技能。走出边缘会落下，按住 S 再按 W 可以穿过平台下落。

跳跃时平台和角色保持原有显示比例。只有自己操控的角色接近画面上沿时，本机镜头才会上下跟随。队友和对手的跳跃不会带动本机镜头。高低差较大时，贴近角色的计分板和技能栏会暂时变淡。

场地左右边界对齐屏幕两侧。普通角色的中心可在 0 到 480 之间移动，橘猫放大后只给增加的半个身宽留出空间。不同宽高比的客户端使用相同的战斗坐标。

[native/config/arena.json](native/config/arena.json) 中的 `platforms` 同时控制绘制和碰撞。`left` 与 `right` 是 0 到 480 之间的水平坐标，`height` 是离地高度。修改后重新构建客户端，并确保所有参战客户端加载了相同的配置。

### 调整房间人数、命数和时长

| 房间 | 模式 | 每人总命数 | 时长 |
| --- | --- | --- | --- |
| 1 | 1v1 | 3 | 90 秒 |
| 2 | 2v2 | 4 | 150 秒 |
| 3 | 3v3 | 5 | 240 秒 |

编辑 [config/room_durations.json](config/room_durations.json)，按房间类型修改 `playerCount`、`maxLives` 和 `durationSeconds`。在仓库根目录执行 `go run ./app/udp` 即可读取该文件。在其他目录启动时用 `-room-config` 指定文件路径。服务器通过 `MatchResq` 下发本局命数和时长。练习为单人对陪练，按选中的房间使用客户端 `arena.json` 中的 `practiceLives`。

命数包含开局的一条命。每次阵亡只扣自己的命，尚有余命时按角色配置复活，耗尽后观战。任一队全部耗尽即负，同帧双方耗尽为平局。到时按两队余命总数比较，相同则平局。

联机沿用客户端模拟战斗的帧同步机制。客户端只在 `stable_frame` 覆盖淘汰帧后上报结算，服务端收到过半活跃席位一致的帧号和余命后广播结果。3 秒未发送输入的席位不参与确认。超时结算使用服务器截止帧的状态。旧版服务端未下发命数时，客户端使用练习命数，在补帧窗口结束后本地结算。

### 调整英雄属性和技能

编辑 [native/config/skills.json](native/config/skills.json)，按 `heroType` 找到角色。每只猫的 `stats` 控制基础属性，`skills` 控制 J、K、L、U、I。修改后重新构建客户端。练习和联机使用同一套参数。联机前请让所有玩家加载相同版本，进行中的对局不会自动更新。

| `stats` 字段 | 初始值 | 含义 |
| --- | ---: | --- |
| `hp` | 100 | 基础生命上限，必须大于 0。出生和复活时恢复至该数值 |
| `attack` | 25 | 基础攻击力。技能伤害为攻击力乘以技能伤害百分比，再计算增伤、减伤 |
| `moveSpeed` | 2.1 | 普通移动速度，每帧移动的距离，40 个距离单位为一个身位 |
| `crouchSpeed` | 0.82 | 蹲行速度，单位同上 |
| `jumpSpeed` | 5.7 | 起跳初速度，单位为距离单位每帧，起跳当帧即受重力影响 |
| `respawnSeconds` | 3 | 阵亡后等待复活的秒数，换算后至少为 1 帧 |
| `respawnProtectionSeconds` | 2 | 复活后的保护秒数，可填 0 取消保护，主动攻击会提前解除保护 |

以上属性均为非负数。比如把橘猫的 `hp` 改为 `160`、`attack` 改为 `30`，使用 150% 伤害的 J 时，未计算增减伤的伤害为 45。橘猫 U 先保留当前血量比例，再按新上限额外治疗。比如半血 80/160 时，`healthMultiplier` 为 2 会将血量调整为 160/320，`heal` 为 25 再恢复 80 点，最终为 240/320。复活时回到 160/160。

每位英雄可以分别设置 `animations.idle.fps`、`animations.walk.fps`、`animations.crouch.fps`，数值须大于 0 且不超过 60。待机一轮为 8 个动画帧，步行一轮为 12 个动画帧，下蹲和起身各为 4 个动画帧，Spine 在战斗帧间插值。步行设为 12 时每秒循环一次，设为 24 时每秒循环两次，角色移动速度不变。

例如把橘猫 J 的 `windupSeconds` 设为 `0.5`、`recoverySeconds` 设为 `0.25`、`cooldownSeconds` 设为 `null`，就会在出招 30 帧后命中，冷却自动变为 0.75 秒。

| 字段 | 含义 |
| --- | --- |
| `windupSeconds` | 前摇，填 0 即刻生效 |
| `recoverySeconds` | 生效后占用的时间，包含突进、连击、假寐、吸附或结界等持续动作。填 0 时仍保留命中帧 |
| `cooldownSeconds` | 从出招起计时，填 `null` 自动取前摇与后摇之和。冷却结束后仍需等当前动作结束 |
| `damage`、`heal` | 分别是基础攻击力和最大生命值的百分数，例如 150 表示 150% |
| `range`、`distance` | 作用半径与位移距离，单位为身位 |
| `stunSeconds`、`durationSeconds`、`intervalSeconds` | 僵直、独立效果持续时间和触发间隔。连击从前摇结束时开始，次数由后摇与间隔决定 |
| `…Multiplier` | 倍率，例如 1.5 表示 1.5 倍 |
| `name`、`tip` | 技能名与说明，说明可用 `{damage}` 等占位符引用本技能数值 |

所有时间按每秒 60 帧四舍五入。只修改已有字段，触发间隔必须大于零。三花猫 I 的 `dashSeconds` 包含在后摇内。运行 `native/build.ps1 -Test` 可验证 C++ 回放和联机逻辑。

### Go 服务与模拟客户端

```bash
# 编译
go build ./...

# 启动服务器（默认 :9000，魔数 0x55AA，准备 5s，StartTime 前 1s 截止准备）
go run ./app/udp

# 另开一个终端：模拟 6 个玩家走完 匹配 -> 准备 -> 60Hz 帧同步
go run ./cmd/udpclient -addr 127.0.0.1:9000 -players 6 -battle 2s

# 验证准备超时：6 人中 5 人准备，StartTime-1s 广播 ReadyResq（6 个空位置）
go run ./app/udp -start-delay 2s -ready-ahead 1s
go run ./cmd/udpclient -addr 127.0.0.1:9000 -notready

# 单元测试 / 端到端测试
go test ./... -count=1
```

服务器参数：

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-addr` | `0.0.0.0:9000` | UDP 监听地址 |
| `-magic` | `0x55AA` | 消息魔数，不匹配的数据报直接丢弃 |
| `-max-body` | `0` | 消息体上限，0 使用协议上限（65507-15） |
| `-multicore` | `false` | gnet 多核（多 event loop） |
| `-loops` | `0` | event loop 数量，0 自动 |
| `-reuseport` | `false` | `SO_REUSEPORT` |
| `-start-delay` | `5s` | `MatchResq` 下发到 `StartTime` 的准备时间 |
| `-ready-ahead` | `1s` | `StartTime` 前多久截止准备 |
| `-match-duration` | `10m` | 一局战斗持续时长，到点结束并清理对局 |
| `-wait-timeout` | `30s` | 匹配队列单人最长等待时间 |
| `-log-level` | `info` | `debug` / `info` / `warn` / `error` |

## 线协议（底层）

对应 `udp.txt` 的 `MessageHeader` / `Message`。大端序，消息头固定 **15 字节**，无对齐填充：

```
 0        2   3              11           15
 +--------+---+--------------+------------+------------------+
 | Magic  |Msg|     Uid      |  Sequence  |   Body (protobuf)|
 | 2 byte |1B |    8 byte    |   4 byte   |      N byte      |
 +--------+---+--------------+------------+------------------+
```

- `Magic uint16`：游戏标识，传输层校验，不匹配丢弃；
- `MsgType uint8`：消息类型；
- `Uid uint64`：发送者身份（客户端填自己的 uid；服务器主动推送填 0）；
- `Sequence uint32`：客户端自增序列号。服务器对请求的**直接响应原样带回**（`MatchResq` 回带对应 `MatchReq` 的 Sequence），广播推送填 0；同一玩家在一局内使用统一递增序号，允许 uint32 回绕。未提交输入按帧和玩家分别比较序号，旧包仍可填补空位；
- `Body`：protobuf 编码；UDP 数据报边界即消息边界，消息头里没有长度字段。

消息类型（`MsgType`）：

| MsgType | 方向 | 请求/响应体 | 说明 |
| --- | --- | --- | --- |
| 1 | C→S | `MatchReq` | 匹配请求 |
| 1 | S→C | `MatchResq` | 匹配成功，单播回给 6 名玩家（回带各自请求的 Sequence） |
| 2 | C→S | `ReadyReq` | 准备确认 |
| 2 | S→C | `ReadyResq` | 准备结果广播 |
| 3 | C→S | `InputReq` | 帧输入上报（当前帧 + 历史冗余帧） |
| 4 | S→C | `FrameSyncPacket` | 帧同步广播（`protoHandlerInit.FrameSyncPush`） |

请求与响应共用同一个 `MsgType`，通过方向区分。`protoHandlerInit.ProtoIdToMethodMap` 只映射客户端请求（1/2/3）到处理方法名，必须大写：

```go
var ProtoIdToMethodMap = map[uint16]string{
	1: "MatchHandler",
	2: "ReadyReqHandler",
	3: "InputHandler",
}
```

### 底层实现要点

gnet 的 UDP 服务端每个数据报都会创建一个临时 `Conn`，`OnTraffic` 返回后即回收，因此：

1. **收包**：`transport.Server.OnTraffic` 在 event loop 中读取数据报 → `protocol.Decode` → 校验 `Magic` → 组装 `transport.Request` → 调用 `Handler.Handle`。业务 `Handle` 只做解析与投递，禁止阻塞；
2. **回包/广播**：`OnBoot` 时通过 `eng.DupListener("udp", addr)` 复制监听 socket 句柄，之后所有 `Sender.Send` 都通过该句柄 `sendto`，**源端口与监听端口一致**（`cmd/udpclient` 使用 connected UDP socket，只有同端口回包才能收到，测试已覆盖）。发送是并发安全的，可在 Match goroutine 中直接调用。热路径 `OnTraffic` 通过 `atomic.Pointer` 无锁读取 `sender`/`ctx`；`Server.mu` 只保护 `Start`/`Stop`/`OnBoot`/`OnShutdown` 的冷路径字段（`engine`/`booted`/`bootErr`）；
3. **panic 隔离**：传输层与业务分发层都有 `recover`，业务异常不会拖垮 gnet event loop。

## 业务流程

时间统一使用 **Unix 毫秒时间戳**（`ServerTime` / `StartTime`）；帧间隔按 `index * 1e9 / 60 ns` 绝对计算，不累积误差。

### 1. 匹配（`MatchHandler`）

- 玩家以 `Uid` 标识，`MatchReq` 携带的源地址作为回包/广播地址；
- 同一玩家重复 `MatchReq`：已在等待队列且未超时则刷新地址/Sequence；已超时则按新请求重新入队并重置等待计时；已在对局中则幂等重发 `MatchResq`（对局已到结束时间则按新请求重新入队）；
- 按入队顺序凑满 6 人创建一局（`MatchID` 从 1 自增，Slot 0~5 对应入队顺序），**每局启动一个独立 goroutine**；
- 创建时确定 `MatchID`、`StartFrame`（默认 1）、`StartTime = now + StartDelay`。每次发送或重发 `MatchResq` 时刷新 `ServerTime`，开战时间保持不变；
- 等待超过 `WaitTimeout` 的玩家由后台定时清理（无需等待后续匹配请求）；

### 2. 准备（`ReadyReqHandler` + `ReadyResq`）

- **协议升级需要同步更新客户端**。`ReadyReq.MatchID` 必填，服务器按 `MatchID` 和 `Uid` 校验。客户端只处理当前对局的 `ReadyResq` 和 `FrameSyncPacket`，两者均携带 `MatchID`；
- 准备截止时间 = `StartTime - ReadyAhead`（默认 `StartTime` 前 1s）：
  - 截止前 6 人全部 `ReadyReq`：立即广播 `ReadyResq`，`playerInfos` 固定 6 个位置，每个位置为对应 `PlayerInfo{Uid}`；之后若客户端因丢包重发 `ReadyReq`，会限流重发一次 `ReadyResq`；
  - 到截止时间仍未全员准备：广播 `ReadyResq`，6 个位置全部为空 `PlayerInfo{}`（全部 false/null），本局立即移出匹配索引。取消结果保留 5 秒，原玩家可从同一 IP 重发带原 MatchID 的 ReadyReq 获取单播结果，每人每 200ms 最多一次；
- 示例客户端每隔 250ms 重试未收到结果的准备请求。同 IP 重试可刷新端口。只有准备成功才进入战斗阶段。

### 3. 帧同步（`InputHandler` + `FrameSyncPacket`）

帧号 `frame = StartFrame + index`，第 `index` 帧：

```
输入收集窗口：[StartTime + index*dt, StartTime + (index+1)*dt)     dt = 1s/60
固定提交时刻： StartTime + (index+1)*dt
```

- 客户端通常上报当前帧加 3 帧历史输入。卡顿后会补上未发送的新帧，每包最多 16 帧。重复渲染同一逻辑帧时，客户端只在缺帧请求变化或到达重试时间时再次发送。
- UDP 服和 WebSocket 桥使用 `internal/inputwire` 解析常规输入包。字段乱序、扩展字段等情况交给生成的 protobuf 解码器。修改输入字段时应同步运行 `go test ./internal/inputwire`。
- **未提交帧（`frame > 最新已提交帧`）**：按 `(frame, slot)` 收集进 `pending`，同一位置仅接受序号更新的输入；超前超过 `MaxPendingAhead`（默认 8 帧）或小于 `StartFrame` 的帧丢弃；
- 固定提交时合并各席位输入，没收到的位置暂填 0，存入 64 帧环形缓冲。`SyncFrame.late_mask` 的第 i 位记录提交时席位 i 是否缺失，迟到补齐不会修改该标记。
- 客户端默认提前 2 帧。自己的输入在相隔不超过 6 帧的两次提交中迟到时，目标提前量增加 2 帧。连续 180 次按时后下调 1 帧，最低为 2 帧。预测最多超前连续确认帧 8 帧。旧客户端忽略新字段，新客户端连接旧服务器时维持默认提前量。
- 调度延迟时每补满 `HistoryFrames` 帧立即广播，剩余帧再广播一次。只提交截止时间不晚于战斗结束时刻的帧。
- 客户端发现缺帧时，在 `InputReq.recover_from` 中填写首个缺失帧号，0 表示不请求。战斗期间服务器从最近 64 帧中向请求者单播从该帧开始的最多 4 帧，每人每帧间隔最多回复一次。超出保留窗口或战斗结束后无法补发。
- 常规 `FrameSyncPacket` 携带最新提交帧号和最近 4 帧权威输入，按帧号升序排列。开局不足 4 帧时只带已有帧。每个 `SyncFrame.inputs` 按房间席位排列。
- 对 64 帧内缺失的输入，迟到零值仅更新确认状态。非零修正按同一请求合并，每包覆盖最多 4 个连续帧并立即广播，`server_frame` 仍为最新提交帧号。重复输入和已过期输入不再广播。
- 广播统一由 Match goroutine 完成，状态（`pending`、环形缓冲、玩家地址）只由该 goroutine 读写，无锁、无数据竞争；
- 战斗到达 `MatchDuration` 后对局结束，从索引中移除（`uid -> match`、`matchID -> match`），玩家可重新匹配。

### 时序示意

```
客户端                                服务器 (每局一个 goroutine)
  | -- MatchReq(uid, seq) ------------> | 入队，凑满 6 人创建 Match
  | <-- MatchResq(MatchID,StartFrame,  | 单播给 6 人，回带各自 seq
  |      ServerTime, StartTime) ------- |
  | -- ReadyReq(MatchID) --------------> | 记录就绪
  | <-- ReadyResq(6 x PlayerInfo) ----- | 全员就绪立即广播；或到 StartTime-1s 广播 6 个空位置并取消
  |                                     |
  |        ... 等待 StartTime ...        |
  |                                     |
  | -- InputReq(frame k, k-1, k-2, k-3)>| 未来帧进 pending；已提交帧补齐后合并广播非零修正
  | <-- FrameSyncPacket(server_frame,   | 每 1/60s 在固定提交时刻广播最近 4 帧
  |      frames[<=4]) ------------------ |
```

## 扩展新协议

1. 在 `protobuf/proto/*.proto` 增加消息并执行 `generatePb.bat`；
2. 在 `protobuf/protoHandlerInit/method.go` 的 `ProtoIdToMethodMap` 增加 `协议号: "方法名"`（方法名必须大写，与 Go 方法同名）；
3. 在 `app/udp/handler` 增加方法：

```go
func (h *Handler) XxxHandler(_ context.Context, req *transport.Request, sender transport.Sender) {
	cliReq := &pbGo.XxxReq{}
	if err := proto.Unmarshal(req.Body, cliReq); err != nil {
		return
	}
	// 业务处理；回包：
	// body, _ := proto.Marshal(&pbGo.XxxResq{...})
	// _ = sender.Send(req.From, msgType, 0, req.Header.Sequence, body)
}
```

底层 `pkg/protocol` 与 `transport` 无需任何改动。

## 已知约定与边界

- `Uid == 0` 的请求视为无效直接丢弃；
- 同一 `Uid` 的 `MatchReq` / `ReadyReq` / `InputReq` 必须来自与登记时相同的 IP（端口可变，兼容 NAT 端口漂移），否则丢弃；用于降低伪造 Uid 劫持地址/注入输入的风险，完整的身份认证仍需协议层配合；
- `InputReq.MatchID` 必须与玩家当前所在对局一致，单条请求最多处理 16 帧输入；
- 服务器不保证 UDP 可靠送达：丢包时该帧缺失位置为 0，客户端依靠 4 帧冗余重发，由服务器"迟到补全 + 直接广播"恢复；
- `MatchDuration` 到点强制结束对局（协议未定义结束消息，客户端可依据 `server_frame` 停止推进或由业务后续扩展结束推送）。
