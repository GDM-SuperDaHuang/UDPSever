#pragma once
#include "Combat.h"
#include <memory>
#include <cstdint>
namespace meadow {
class Online {
    struct Impl;
    std::unique_ptr<Impl> net;

  public:
    enum Phase { Queue, Ready, Playing, Finished, Failed };
    Phase phase = Queue;
    Team players;
    int slot = 0, frame = 0, remaining = 0, rollbacks = 0, countdown = 0;
    std::string error;
    Online(Combat &, int room, int hero);
    ~Online();
    void tick(InputBuffer &);
    // Render remote actors slightly behind confirmed input to hide prediction corrections.
    const Team &remote(int &sample) const;
};
} // namespace meadow
