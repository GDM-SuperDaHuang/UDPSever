#pragma once
#include "Combat.h"

namespace meadow {
class SkillSounds {
    int played[6][5]{};

  public:
    template <typename Play>
    void update(int slot, const Player &p, const Rules &rules, Play play) {
        // The cue survives skipped render frames. Keep playback outside rollback snapshots.
        for (int k = J; k <= I; ++k) {
            if (p.soundAt[k] <= played[slot][k])
                continue;
            played[slot][k] = p.soundAt[k];
            play(rules.skill(p.id, Key(k)).sound);
        }
    }
};
} // namespace meadow
