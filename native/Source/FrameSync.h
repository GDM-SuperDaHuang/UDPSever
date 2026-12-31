#pragma once
#include "Combat.h"
#include <cstdint>

namespace meadow::sync {
constexpr int retained = 64, predictionLimit = 8, rollbackWindow = 128;

struct Row {
    Inputs actual{}, used{};
    int frame = 0, mine = 0;
    bool confirmed = false, simulated = false;
};

// Incoming packets can be ahead of simulation while earlier predictions still need replay.
// Keep two windows of small input rows, but only one of the much larger team snapshots.
class History {
    std::array<Row, rollbackWindow * 2> rows{};
    std::array<Team, rollbackWindow> snapshots;

  public:
    Row &get(int f) {
        auto &row = rows[f % rows.size()];
        if (row.frame != f) {
            row = {};
            row.frame = f;
        }
        return row;
    }
    const Row *find(int f) const {
        if (f < 1)
            return nullptr;
        auto &row = rows[f % rows.size()];
        return row.frame == f ? &row : nullptr;
    }
    Team &before(int f) { return snapshots[f % snapshots.size()]; }
};

// Count each server tick once, including when its correction arrives before the regular packet.
class Prediction {
    int sampled = 0, lastMiss = 0, clean = 0, lead = 2;

  public:
    void observe(int frame, bool missed) {
        if (frame <= sampled)
            return;
        sampled = frame;
        if (missed) {
            clean = 0;
            if (lastMiss && frame - lastMiss <= 6) {
                lead = std::min(predictionLimit, lead + 2);
                lastMiss = 0;
            } else {
                lastMiss = frame;
            }
        } else if (++clean >= 180) {
            // Ease back slowly so occasional jitter does not alternate the target every tick.
            lead = std::max(2, lead - 1);
            clean = 0;
        }
    }
    int target(int clockFrame, int latest, int received) const {
        return std::min(std::max(clockFrame, latest + 1) + lead, received + predictionLimit);
    }
};

// Keep the usual three redundant inputs, plus every new frame after a hitch.
// Go accepts up to 16 inputs per request, and can still repair its last 64 frames.
class InputSender {
    int sent = 0, requested = 0;
    int64_t retryAt = 0;

  public:
    template <typename Send>
    void flush(int first, int frame, int latest, int received, int64_t now, Send send) {
        int gap = received < latest ? received + 1 : 0;
        if (sent == frame && (!gap || gap == requested) && now < retryAt)
            return;
        int from = std::max({first, latest - retained + 1, std::min(sent + 1, frame - 3)});
        while (from <= frame) {
            int end = std::min(from + 15, frame);
            if (!send(from, end, gap))
                return;
            sent = end;
            requested = gap;
            retryAt = now + (gap ? 17 : 50);
            from = end + 1;
        }
    }
};
} // namespace meadow::sync
