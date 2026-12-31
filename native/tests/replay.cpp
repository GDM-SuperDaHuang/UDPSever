#include "Combat.h"
#include "FrameSync.h"
#include <fstream>
#include <iostream>
#include <cstdint>
#include <tuple>
using namespace meadow;

static auto state(const Player &p) {
    return std::tie(p.x, p.y, p.hp, p.vy, p.maxHP, p.face, p.state, p.cast.key, p.until,
                    p.deaths, p.finished, p.immune, p.stealth, p.combo, p.ward.end, p.odor.end,
                    p.platform, p.crouchTicks, p.ready[0], p.ready[4]);
}

static bool testFrameSync() {
    for (int gap : {4, 5, 6, 16, 17, 64}) {
        sync::History history;
        sync::InputSender sender;
        InputBuffer keys;
        auto ignore = [](int, int, int) { return true; };
        sender.flush(1, 5, 2, 2, 0, ignore);
        keys.update(16);
        keys.update(0);
        for (int f = 6; f <= 5 + gap; ++f)
            history.get(f).mine = keys.read();
        int count = 0, taps = 0, next = 6;
        bool valid = true;
        auto collect = [&](int from, int end, int recover) {
            ++count;
            valid &= from == next && end - from < 16 && recover == 0;
            for (int f = from; f <= end; ++f)
                taps += history.get(f).mine == 16;
            next = end + 1;
            return true;
        };
        sender.flush(1, 5 + gap, 2 + gap, 2 + gap, 100, collect);
        sender.flush(1, 5 + gap, 2 + gap, 2 + gap, 108, collect);
        if (!valid || taps != 1 || next != 6 + gap || count != (gap + 15) / 16)
            return false;
        bool requested = false;
        sender.flush(1, 5 + gap, 3 + gap, 2 + gap, 109, [&](int from, int end, int recover) {
            requested = end - from == 3 && recover == 3 + gap;
            return true;
        });
        if (!requested)
            return false;
    }
    sync::History history;
    history.get(1).confirmed = true;
    history.get(1).mine = 16;
    history.get(129).mine = 8;
    if (!history.find(1) || history.find(1)->mine != 16)
        return false;
    auto &reused = history.get(257);
    if (history.find(1) || reused.confirmed || reused.mine)
        return false;
    sync::Prediction prediction;
    prediction.observe(10, true);
    prediction.observe(10, true);
    prediction.observe(9, true);
    if (prediction.target(11, 10, 10) != 13)
        return false;
    for (int f = 11; f <= 18; ++f)
        prediction.observe(f, true);
    if (prediction.target(19, 18, 18) != 26 || prediction.target(19, 18, 14) != 22)
        return false;
    for (int f = 19; f < 1100; ++f)
        prediction.observe(f, false);
    return prediction.target(1100, 1099, 1099) == 1102;
}

int main() {
    if (!testFrameSync()) {
        std::cerr << "Frame sync regression\n";
        return 1;
    }
    std::ifstream stream("Content/rules.json");
    Rules rules;
    if (!rules.load(std::string(std::istreambuf_iterator<char>(stream), {})))
        return 2;
    uint32_t seed = 0x55aa;
    auto random = [&](int n) {
        seed = seed * 1664525u + 1013904223u;
        return int(seed % n);
    };
    for (int trial = 0; trial < 15; trial++) {
        Combat combat(rules);
        Team players;
        int count = 2 + 2 * (trial % 3);
        for (int i = 0; i < count; i++)
            players.push_back(combat.actor(200 + i * 9, i >= count / 2, (trial + i) % 5 + 1, trial % 3 + 1));

        // Compare uninterrupted play with replay from snapshots after speculative inputs.
        for (int start = 0; start < 1700; start += 50) {
            const Team snapshot = players;
            Team replay = snapshot;
            Combat predictor(rules);
            Inputs inputs[50]{};
            std::vector<Team> expected;
            for (int j = 0; j < 50; j++) {
                const int f = start + j;
                for (int i = 0; i < count; i++) {
                    inputs[j][i] = !f ? 16 << ((trial + i) % 5) : f % 6 == 0 ? 16 << random(5) :
                        random(13) == 0 ? random(16) : f % 9 < 4 ? (i < count / 2 ? 8 : 4) : 0;
                }
                combat.step(players, inputs[j], f + 1);
                expected.push_back(players);
                predictor.step(replay, {}, f + 1);
            }
            replay = snapshot;
            for (int j = 0; j < 50; j++) {
                predictor.step(replay, inputs[j], start + j + 1);
                for (int i = 0; i < count; i++) {
                    if (state(replay[i]) != state(expected[j][i]) || !std::isfinite(replay[i].hp) ||
                        replay[i].hp < 0 || replay[i].hp > replay[i].maxHP) {
                        std::cerr << "Replay diverged: trial " << trial << ", frame " << start + j + 1
                                  << ", player " << i << '\n';
                        return 1;
                    }
                }
            }
        }
    }
    std::cout << "25500 matching replay frames across 15 battles\n";
}
