#pragma once
#include "axmol.h"
#include "Combat.h"
#include <map>
#include <string_view>

namespace meadow {
// Effects are sampled from the same frame as the fighter, including on rollback.
// Only sprite storage is retained between draws.
class Effects {
    struct Stamp {
        ax::Rect rect;
        float scale;
    };
    struct Layer {
        ax::Node *root = nullptr;
        std::vector<ax::Sprite *> sprites;
        size_t used = 0;
        void reset(float x, float y);
        ax::Sprite *take();
    } back, front;
    ax::Texture2D *texture = nullptr;
    std::map<std::string, Stamp, std::less<>> stamps;
    void draw(Layer &layer, std::string_view name, float x, float y, float sx = 1, float sy = 1,
              int color = 0xffffff, float opacity = 1, float degrees = 0);
    void zone(const Zone &z, bool ward, int f);
    void tremor(float x, float y, float reach, float t, bool quake);
    void attack(const Player &p, const Rules &rules, int f, float size, ax::Vec2 paw);
    void aura(const Player &p, const Rules &rules, int f, float size);

  public:
    void add(const char *key, ax::Rect rect, float scale);
    bool init(ax::Scene *scene);
    void reset(float x, float y, float unit = 1);
    void damage(float x, float y, double amount, int hurt);
    void fighter(const Player &p, const Rules &rules, int f, float size, bool shield, ax::Vec2 paw);
};
} // namespace meadow
