# 基米斗 · Axmol C++ 版

Windows x64 和 WebAssembly 客户端共用 Axmol 2.11.9 LTS 和 60 Hz 战斗逻辑。Windows 版直接运行 CloudMeadow.exe，保留同目录下的 DLL、Content 和 axslc。练习模式可离线运行。没有安装 Visual Studio 的电脑可能需要 Microsoft Visual C++ x64 运行库。

## 背景音乐

- [music/lobby/bgm.mp3](assets/music/lobby/bgm.mp3) 在首页、选角、技能预览、匹配等待和结算时循环播放。切换英雄、演示技能或取消匹配不会让音乐从头播放。
- [music/battle/into.mp3](assets/music/battle/into.mp3) 在练习或联机对局正式开始时循环播放。暂停练习时音乐暂停，继续时从原位置播放。
- 首页的「声音」开关同时控制音乐和技能音效。浏览器可能需要首次点击、触摸或按键后才能播放声音。

替换音乐时保留上述文件名和目录，再重新构建。Windows 版会复制到 `Content/music/`，网页和手机浏览器共用的版本会打包进 `CloudMeadow.data`。

## 调整数值

Windows 和 WebAssembly 共用 `native/config/` 下的配置。

- [skills.json](config/skills.json) 按 `heroType` 设置英雄属性、技能和动画帧率。
- 技能音效按角色存放在 [native/assets/sounds/](assets/sounds/) 下。可选的 `sound` 字段填写相对 `native/assets/` 的路径，例如 `"sound": "sounds/orange/ha_7.ogg"`。支持 Ogg Vorbis、PCM WAV 和 MP3。Windows 版将音效复制到 `Content/sounds/`，网页版将其打包进 `CloudMeadow.data`。两端都会预载音效，默认在施放开始时播放一次。设置 `"soundAfterWindup": true` 后，音效在前摇结束时播放，前摇被打断则不播放。
- [arena.json](config/arena.json) 设置平台位置和各房间的练习命数。联机命数和时长由 Go 服务端下发。

修改后运行 `native/build.ps1` 构建 Windows 版，或双击 `native/build-web.cmd` 构建 WebAssembly 版。请勿使用 `-SkipExport`，它会沿用上次编译的规则。不同版本一起联机时，请确保参战客户端的战斗和地图数值一致。

## 在浏览器里运行

在源码目录双击 `native/start-web.cmd`。脚本打开 [本机游戏](http://127.0.0.1:8090/)，点击「开始游戏」进入选角，选好后按 Enter 练习或按 M 匹配。请使用支持 WebGL 2 的浏览器。脚本会复用本机 9000 端口的 Go 服，端口空闲时会编译并启动本机测试服。结束时双击 `native/stop-web.cmd`，它只关闭脚本启动的进程。浏览器后台标签页可能暂停渲染，同机联机时请并排打开两个可见窗口。

修改代码或素材后双击 `native/build-web.cmd`，等待出现 Ready 提示，再刷新页面。构建依赖 Axmol 2.11.9、Emscripten、CMake、Ninja 和 Go 1.25。本机使用 D:/Work/emsdk 下的 Emscripten 4.0.11。其他位置可以设置 EMSDK 或使用以下命令。

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File native/build-web.ps1 -Sdk D:/Work/emsdk
```

构建结果位于 `native/release/web/` 和 `native/CloudMeadow-web.zip`。独立部署时解压并用 HTTP 服务托管整个目录，保留 index.html、CloudMeadow.js、CloudMeadow.wasm 和 CloudMeadow.data 的相对路径。WASM 的响应类型为 `application/wasm`。不要通过 file 协议双击 HTML。只需要练习模式时，可在解压后的目录运行 `python -m http.server 8091 --bind 127.0.0.1`，再访问 http://127.0.0.1:8091/。

静态包不含对战服务。浏览器通过同源 `/play` WebSocket 使用 `cloudmeadow.v1` 子协议，由独立的 Go 桥接器转发到 UDP 游戏服。源码启动脚本需要 Go 1.25，会编译 `native/build-web/meadow-bridge.exe`。`CloudMeadow.js` 是 Emscripten 生成的加载器，游戏逻辑由 C++ 编译到 WebAssembly。

如需单独部署，在仓库根目录执行 `go build -o meadow-bridge.exe ./cmd/bridge`。把程序放在解压后的 `index.html` 旁，在该目录用 PowerShell 启动。请另外启动 UDP 游戏服，或设置 `UDP_HOST` 和 `UDP_PORT` 指向已有游戏服。

```powershell
$env:PORT = '8090'
.\meadow-bridge.exe -root .
```

默认只监听本机。需要同一子网访问时，在启动前将 `MEADOW_LAN` 设置为主机的私有 IPv4 地址。此版本用于本机和可信局域网，外网部署还需要配置域名、HTTPS、WSS 和相应的 Host 与 Origin 校验。

## 局域网浏览器联机

要强制重新编译网页版，双击 `native/rebuild-web.cmd`。它会重新编译 `native/config/` 下的配置并加载 `native/assets/` 下的美术资源，重新编译全部游戏 C++ 源文件，复用引擎缓存，更新 `native/release/web/` 和 `native/CloudMeadow-web.zip`。脚本不会启动或重启服务。已开服时，构建成功后让所有玩家按 Ctrl + F5 刷新页面。未开服时，按下方步骤启动。

1. 主机双击 `native/start-lan.cmd`，把打开的网页地址发给同一局域网的玩家。例如主机 IPv4 为 192.168.2.81 时，访问 `http://192.168.2.81:8090/`。其他电脑只需浏览器，无需拷贝游戏或启动服务器。
2. 每人选择英雄，选相同人数的房间，按 M 或点击「联机对战」。1v1 需要 2 人，2v2 需要 4 人，3v3 需要 6 人。系统自动匹配，没有房间码。保持游戏窗口可见。
3. 双击 `native/stop-web.cmd` 停止脚本启动的服务。双击 `native/start-web.cmd` 可切回仅本机访问。切换模式会重启网页服务并断开当前浏览器连接，独立启动的 Go 服务会保留。

局域网模式只接受所选网卡同一 IPv4 子网内的连接，同时保留本机 127.0.0.1 入口。自动选择时使用有 IPv4 网关的以太网或无线网卡。多网卡或无网关时可在仓库根目录指定主机的实际内网 IPv4。

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File native/web.ps1 start -LanAddress 192.168.2.81
```

如果其他电脑打不开，检查地址是否已变化、设备是否使用了访客 Wi-Fi 或开启了客户端隔离，以及主机是否允许同一子网访问 TCP 8090。浏览器通过该端口加载游戏并收发 WebSocket 消息，无需在路由器上配置端口转发。请只在可信的局域网中使用。

## 操作

### 手机浏览器

手机和主机连到同一局域网，在主机双击 `native/start-lan.cmd`，用支持 WebGL 2 和多点触控的手机浏览器打开脚本显示的地址。

触屏版始终采用横屏布局，保持 16∶9 比例并尽量放大。首次点按游戏画面时，网页会尝试全屏并锁定横屏。如果浏览器仍处于竖屏，网页会自动旋转画面和操作区，此时将手机逆时针转 90° 即可。屏幕比例较宽时，两侧会留出空白，仍可在左侧空白区域操作摇杆。

- 左半屏按住任意位置唤出摇杆，左右拖动移动，上推跳跃，下拉蹲下，松手收起。可以一边移动一边用另一只手点按技能。
- 右侧点猫爪普攻，点双箭头突进，另外三个技能随英雄变化。冷却时显示剩余秒数和进度环。长按跳跃键能跳得更高。在平台上下拉摇杆并点跳跃键可穿过平台。
- 练习时可以开关陪练攻击、暂停或换英雄。联机时点「离开」返回选角。暂停、切换到后台或旋转屏幕后，重新按住左半屏即可移动。

### 键盘和鼠标

- 首页点击「开始游戏」或按 Enter、空格进入选角。点击「操作指南」或按 F1 查看按键，V 开关音乐和音效。
- 点击头像、左右箭头或按 1 到 5、左右方向键切换英雄。点击技能或按 J、K、L、U、I 预览动作、效果和冷却时间。可反复演示，预览不消耗对局资源。
- 点击人数或按 R 切换房间。点击「单人练习」或按 Enter 对战狸花猫，房间人数决定练习命数。点击「联机对战」或按 M 开始匹配。选角时按 Esc 返回首页，本次运行会保留英雄和房间选择。
- A、D 移动，W 跳跃，S 下蹲，S + W 穿过平台。J 普攻，K、U、I 专属技能，L 突进。
- 练习中 B 开关陪练攻击，P 或 Esc 暂停。点击「换英雄」或在练习暂停后按 H 返回选角。联机中 Esc 取消或离开。结算时 Enter 再来一局。
- F3 开关 Axmol 统计显示。战斗逻辑每秒 60 步，显示帧率由实际运行情况决定。

## 联机

在仓库根目录运行 `go run ./app/udp`，再打开两个客户端选择相同的 1v1 房间并按 M。2v2 和 3v3 分别需要四人和六人。Windows 客户端直接通过 IPv4 UDP 连接，默认地址为 127.0.0.1、端口为 9000。连接其他测试服时在 PowerShell 中设置环境变量 UDP_HOST 和 UDP_PORT 后启动客户端或桥接服务。客户端与服务端使用相同的协议版本，所有玩家应使用同一版技能和地图配置。

本版本沿用 Go 服的客户端模拟和过半活跃席位结算机制。它没有新增服务端战斗复算或账号认证，适用于受信任的测试环境。结束匹配时本地关闭套接字，原服务器按自身超时规则清理席位。

## 从源码构建 Windows 版

在仓库根目录运行以下命令。需要 Axmol Hub 已安装 2.11.9 LTS、Visual Studio 2022 C++ 桌面开发工具、CMake 和 Go 1.25。可用 AX_ROOT 指定引擎根目录。

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File native/build.ps1 -Test -Preview
```

构建脚本读取 Hub 默认引擎路径，使用 `go run ./tools/rules` 在 `native/` 内将技能秒数换算为 60 Hz 帧数，生成 `Content/rules.json`。骨骼、皮肤和特效图集保存在 `assets/`，直接作为源素材维护。平台位置、尺寸和动画帧率由 C++ 读取配置。CMake 启用 Spine C++ 4.2 扩展，生成 `native/build/CloudMeadow.sln`。只改 C++ 时可加 `-SkipExport`。

`-Test` 会逐帧比对连续模拟和从快照回滚后的 C++ 回放，并在本机 UDP 18946 端口短暂运行独立的 Go 测试服。`-Preview` 会运行发布程序，依次截图首页、操作指南、选角和技能预览，再检查技能后迈步、骨骼变换回退重采样和六人同屏。截图保存在 `native/build/preview/`。

## 移植范围

- Source/Combat.cpp 实现五名英雄的战斗、命数、平台、控制和陪练。Source/Online.cpp 实现现有 input.proto 使用的消息字段、输入冗余、补帧、预测、回滚和结算。协议字段发生变化时需要同步更新。
- Source/CatRig.cpp 为每个席位和冲刺残影创建独立的 Spine 骨架，按本地或远端战斗帧从初始姿势叠加动作并求解四肢 IK。Source/CatSkin.cpp 根据骨骼变换组合独立皮肤部件，实时绘制四肢、尾巴、围巾和气泡。角色位移、伤害和命中判定由 Combat 决定。
- 当前支持 Windows x64、桌面浏览器和手机浏览器。手机与桌面共用 WebAssembly 发布包，未生成原生手机应用或抖音小游戏项目。正式分发前请核对第三方组件和美术资源许可。
