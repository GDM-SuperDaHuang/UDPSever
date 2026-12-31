#include "Online.h"
#include "FrameSync.h"
#ifdef __EMSCRIPTEN__
#include <emscripten.h>
// Carry the same binary messages over the browser's same-origin relay.
EM_JS(void, openRelay, (), {
    const url = new URL('/play',location.href);
    url.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:';
    const socket = new WebSocket(url,'cloudmeadow.v1');
    socket.binaryType = 'arraybuffer';
    socket.queue = [];
    socket.onmessage = event => {
        if (!(event.data instanceof ArrayBuffer) || socket.queue.length >= 256) {
            socket.close();
            return;
        }
        socket.queue.push(new Uint8Array(event.data));
    };
    Module['relay'] = socket;
});
EM_JS(void, closeRelay, (), {
    Module['relay'].close();
    delete Module['relay'];
});
EM_JS(int, sendRelay, (const char *packet,int size), {
    const socket = Module['relay'];
    if (socket.readyState !== 1) return 0;
    socket.send(HEAPU8.subarray(packet,packet+size));
    return 1;
});
EM_JS(int, readRelay, (char *out,int size), {
    const socket = Module['relay'];
    const packet = socket.queue.shift();
    if (!packet) return socket.readyState >= 2 ? -1 : 0;
    if (packet.length > size) return -1;
    HEAPU8.set(packet,out);
    return packet.length;
});
#else
#include <winsock2.h>
#include <ws2tcpip.h>
#endif
#include <climits>
#include <chrono>
#include <random>
#include <stdexcept>
#include <string_view>
#include <cstdlib>
namespace meadow {
namespace {
using Bytes = std::string;
using View = std::string_view;
using Number = uint64_t;
using Time = int64_t;
Time nowMs() {
    return std::chrono::duration_cast<std::chrono::milliseconds>(
               std::chrono::steady_clock::now().time_since_epoch())
        .count();
}
void check(bool ok) {
    if (!ok)
        throw std::invalid_argument("invalid frame");
}
// Wire types used in protobuf/proto/input.proto. Fixed-width unknown fields are skipped.
Bytes var(Number v) {
    Bytes b;
    while (v >= 128) {
        b += char((v & 127) | 128);
        v >>= 7;
    }
    b += char(v);
    return b;
}
Bytes field(int id, Number n) { return var(id * 8) + var(n); }
Bytes nested(int id, const Bytes &b) { return var(id * 8 + 2) + var(b.size()) + b; }
Number take(View &v) {
    Number n = 0;
    for (int shift = 0; shift <= 63; shift += 7) {
        check(!v.empty());
        unsigned b = (unsigned char)v.front();
        v.remove_prefix(1);
        check(shift < 63 || b <= 1);
        n |= Number(b & 127) << shift;
        if (b < 128)
            return n;
    }
    throw std::invalid_argument("varint");
}
// The normal four-frame history stays inline. Longer fields, such as the six-player
// roster, still accept the same wire format without a new protocol limit.
class Parts {
    std::array<View, 4> local;
    std::vector<View> large;
    size_t count = 0;

  public:
    void push_back(View part) {
        if (count < local.size())
            local[count] = part;
        else {
            if (large.empty())
                large.assign(local.begin(), local.end());
            large.push_back(part);
        }
        ++count;
    }
    size_t size() const { return count; }
    const View *begin() const { return large.empty() ? local.data() : large.data(); }
    const View *end() const { return begin() + count; }
    View operator[](size_t i) const { return begin()[i]; }
};
struct Message {
    Number value[7]{};
    Parts parts[7];
    explicit Message(View v) {
        while (!v.empty()) {
            Number tag = take(v), k = tag >> 3;
            check(k != 0);
            int wire = int(tag & 7);
            if (!wire) {
                Number n = take(v);
                if (k < 7)
                    value[k] = n;
                continue;
            }
            check(wire == 2 || wire == 1 || wire == 5);
            Number n = wire == 2 ? take(v) : wire == 1 ? 8 : 4;
            check(n <= v.size());
            if (wire == 2 && k < 7)
                parts[k].push_back(v.substr(0, n));
            v.remove_prefix(n);
        }
    }
    int number(int k, int limit = 100000000) const {
        check(value[k] <= Number(limit));
        return int(value[k]);
    }
    Inputs packed(int k, int size, int limit) const {
        Inputs a{};
        int i = 0;
        for (auto v : parts[k])
            while (!v.empty()) {
                Number n = take(v);
                check(i < size && n <= Number(limit));
                a[i++] = int(n);
            }
        check(i == size);
        return a;
    }
};
} // namespace
struct Online::Impl {
    Online &ui;
    Combat &sim;
    int room, hero, first = 0, seconds = 0, lives = 0, received = 0, latest = 0, stable = 0, dirty = INT_MAX;
    uint32_t match = 0, seq = 0;
    Number uid = 0;
    Time start = 0, retry = 0, last = 0, vote = 0;
#ifndef __EMSCRIPTEN__
    SOCKET sock = INVALID_SOCKET;
    bool started = false;
#endif
    sync::History history;
    sync::Prediction prediction;
    sync::InputSender inputs;
    Bytes packet, inputBody;
    Impl(Online &ui, Combat &sim, int room, int hero) : ui(ui), sim(sim), room(room), hero(hero) {
#ifdef __EMSCRIPTEN__
        openRelay();
#else
        WSADATA data{};
        if (WSAStartup(MAKEWORD(2, 2), &data) != 0) {
            fail("网络初始化失败");
            return;
        }
        started = true;
        const char *host = std::getenv("UDP_HOST");
        const char *port = std::getenv("UDP_PORT");
        addrinfo hints{}, *addr = nullptr;
        hints.ai_family = AF_INET;
        hints.ai_socktype = SOCK_DGRAM;
        if (getaddrinfo(host ? host : "127.0.0.1", port ? port : "9000", &hints, &addr)) {
            fail("服务器地址无效");
            return;
        }
        sock = socket(AF_INET, SOCK_DGRAM, IPPROTO_UDP);
        u_long enabled = 1;
        bool ok = sock != INVALID_SOCKET && connect(sock, addr->ai_addr, int(addr->ai_addrlen)) == 0 &&
                  ioctlsocket(sock, FIONBIO, &enabled) == 0;
        freeaddrinfo(addr);
        if (!ok) {
            fail("连接初始化失败");
            return;
        }
        std::random_device rd;
        uid = ((Number(rd()) << 32) | rd()) % ((Number(1) << 46) - 1) + 1;
#endif
        last = nowMs();
    }
    ~Impl() {
#ifdef __EMSCRIPTEN__
        closeRelay();
#else
        if (sock != INVALID_SOCKET)
            closesocket(sock);
        if (started)
            WSACleanup();
#endif
    }
    void fail(std::string reason) {
        ui.phase = Failed;
        ui.error = reason;
    }
    bool sendPacket(int type, const Bytes &body) {
        auto &b = packet;
        b = "\x55\xaa";
        b += char(type);
        for (int i = 7; i >= 0; i--)
            b += char(uid >> (i * 8));
        seq++;
        for (int i = 3; i >= 0; i--)
            b += char(seq >> (i * 8));
        b += body;
#ifdef __EMSCRIPTEN__
        return sendRelay(b.data(), int(b.size())) != 0;
#else
        return send(sock, b.data(), int(b.size()), 0) == int(b.size());
#endif
    }
    void simulate(int f) {
        auto &row = history.get(f);
        history.before(f) = ui.players;
        row.simulated = true;
        row.used = row.actual;
        if (!row.confirmed)
            for (int i = 0; i < room * 2; i++)
                row.used[i] = i == ui.slot ? row.mine : ui.players[i].previous & 15;
        sim.step(ui.players, row.used, f);
    }
    void advance(int target, InputBuffer &controls) {
        if (dirty <= ui.frame) {
            ui.players = history.before(dirty);
            for (int i = dirty; i <= ui.frame; i++)
                simulate(i);
            dirty = INT_MAX;
            ui.rollbacks++;
        }
        while (ui.frame < std::min(target, received + sync::predictionLimit)) {
            int f = ++ui.frame;
            history.get(f).mine = controls.read();
            simulate(f);
        }
    }
    void accept(int server, int safe, const Parts &frames) {
        check(server >= first && server <= first + seconds * 60 + 60);
        if (server - ui.frame > sync::rollbackWindow || server - latest > sync::rollbackWindow)
            return fail("超出补帧窗口");
        latest = std::max(latest, server);
        stable = std::max(stable, std::min(server, safe));
        for (auto raw : frames) {
            Message m(raw);
            int f = m.number(1);
            if (f < first || f > server || f <= ui.frame - sync::rollbackWindow)
                continue;
            auto input = m.packed(2, room * 2, 511);
            auto &row = history.get(f);
            if (f == server)
                prediction.observe(f, (m.value[3] & (Number(1) << ui.slot)) != 0);
            for (int i = 0; i < room * 2; i++)
                if (input[i])
                    row.actual[i] = input[i];
            row.confirmed = true;
            if (row.simulated && row.used != row.actual)
                dirty = std::min(dirty, f);
        }
        while (const auto *next = history.find(received + 1)) {
            if (!next->confirmed)
                break;
            received++;
        }
    }
    void receive(int type, View bytes, Time now) {
        Message m(bytes);
        if (type == 1 && !match) {
            check(m.value[1] && m.value[1] <= UINT32_MAX && m.value[4] >= m.value[3] &&
                  m.value[4] - m.value[3] <= 60000);
            int f = m.number(2), duration = m.number(5, 86400), hp = m.number(6, 100000);
            check(f && duration && hp);
            match = uint32_t(m.value[1]);
            first = f;
            seconds = duration;
            lives = hp;
            start = now + Time(m.value[4] - m.value[3]);
            retry = 0;
            return;
        }
        if (!match)
            return;
        if (type == 2 && m.value[2] == match && ui.phase == Queue) {
            int count = room * 2;
            check(int(m.parts[1].size()) == count);
            Team players;
            int slot = -1;
            for (int i = 0; i < count; i++) {
                Message info(m.parts[1][i]);
                if (info.value[1] == uid)
                    slot = i;
                players.push_back(sim.actor(480. * (i + 1) / (count + 1), i >= room,
                                            std::max(1, info.number(2, 5)), lives));
            }
            if (slot < 0)
                return fail("准备超时，请重新匹配");
            ui.players = std::move(players);
            ui.slot = slot;
            ui.phase = Ready;
            ui.frame = latest = received = stable = first - 1;
            last = start;
            ui.remaining = seconds;
            return;
        }
        if (ui.players.empty())
            return;
        if (type == 4 && m.value[3] == match) {
            accept(m.number(1), m.number(4), m.parts[2]);
            last = now;
        } else if (type == 5 && m.value[1] == match) {
            if (m.value[3] == 3) {
                auto left = m.packed(4, room * 2, lives);
                for (int i = 0; i < room * 2; i++)
                    ui.players[i].deaths = lives - left[i];
            } else if (m.value[3] == 1) {
                int end = m.number(2);
                accept(end, 0, m.parts[5]);
                if (ui.phase == Failed || received < end)
                    return fail("结算缺帧");
                InputBuffer none;
                advance(end, none);
                if (end < ui.frame) {
                    if (ui.frame - end > sync::rollbackWindow)
                        return fail("无法恢复终局");
                    ui.players = history.before(end + 1);
                }
                ui.frame = end;
                ui.remaining = 0;
            } else
                return fail("对局结束");
            ui.phase = Finished;
        }
    }
    void tick(InputBuffer &controls) {
        if (ui.phase >= Finished)
            return;
        Time now = nowMs();
        char buffer[4096];
        for (int i = 0; i < 128; i++) {
#ifdef __EMSCRIPTEN__
            int n = readRelay(buffer, sizeof buffer);
            if (n < 0)
                return fail("联机连接断开，请使用联机启动脚本");
            if (!n)
                break;
#else
            int n = recv(sock, buffer, sizeof buffer, 0);
            if (n < 0) {
                if (WSAGetLastError() == WSAECONNRESET)
                    return fail("服务器未响应，请检查 UDP 地址");
                break;
            }
#endif
            if (n < 15 || buffer[0] != 0x55 || (unsigned char)buffer[1] != 0xaa)
                continue;
#ifdef __EMSCRIPTEN__
            if (buffer[2] == 0 && !uid) {
                for (int j = 3; j < 11; j++)
                    uid = uid * 256 + (unsigned char)buffer[j];
                continue;
            }
#endif
            try {
                receive(buffer[2], View(buffer + 15, n - 15), now);
            } catch (const std::invalid_argument &) {
                continue;
            }
            if (ui.phase >= Finished)
                return;
        }
        if (ui.phase == Queue) {
            if (match && now > start + 1000)
                return fail("准备超时");
            if (!match && now - last > 32000)
                return fail("匹配超时");
            if (uid && now >= retry) {
                if (match)
                    sendPacket(2, field(1, match));
                else
                    sendPacket(1, field(1, room) + field(2, hero));
                retry = now + (match ? 250 : 800);
            }
            return;
        }
        ui.countdown = std::max(0, int((start - now + 999) / 1000));
        if (now < start)
            return;
        ui.phase = Playing;
        if (latest - received > sync::retained)
            return fail("超出补帧窗口");
        if (now - last > 3000)
            return fail("服务器帧超时");
        int clockFrame = first + int((now - start) * 60 / 1000);
        advance(prediction.target(clockFrame, latest, received), controls);
        ui.remaining = std::max(0, seconds - (latest - first + 1) / 60);
        int result = ui.players.front().finished;
        if (result && result <= stable && result <= received && now >= vote) {
            Bytes left;
            for (auto &p : ui.players)
                left += var(p.lives());
            sendPacket(5, nested(1, field(1, match)) + field(2, result) + nested(3, left));
            vote = now + 120;
        }
        inputs.flush(first, ui.frame, latest, received, now, [&](int from, int end, int gap) {
            inputBody.clear();
            inputBody += field(1, match);
            if (gap)
                inputBody += field(2, gap);
            for (int f = end; f >= from; --f)
                inputBody += nested(4, field(1, f) + field(2, history.get(f).mine));
            return sendPacket(3, inputBody);
        });
    }
};
Online::Online(Combat &sim, int room, int hero) { net = std::make_unique<Impl>(*this, sim, room, hero); }
Online::~Online() = default;
void Online::tick(InputBuffer &controls) { net->tick(controls); }
const Team &Online::remote(int &sample) const {
    sample = frame;
    if (phase == Playing) {
        int f = std::min(frame, net->received) - 3;
        auto row = net->history.find(f + 1);
        if (row && row->simulated) {
            sample = f;
            return net->history.before(f + 1);
        }
    }
    return players;
}
} // namespace meadow
