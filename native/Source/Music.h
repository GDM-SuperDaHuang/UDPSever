#pragma once

namespace meadow {
// One looping source independent of the short sounds managed by AudioEngine.
class Music {
    unsigned int source = 0, lobby = 0, battle = 0, current = 0;
    bool playing = false;

  public:
    Music() = default;
    Music(const Music &) = delete;
    Music &operator=(const Music &) = delete;
    ~Music();
    void init();
    void shutdown();
    void update(bool inBattle, bool paused);
#ifndef __EMSCRIPTEN__
    bool checkLoop(bool inBattle) const;
#endif
};
} // namespace meadow
