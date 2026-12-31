#include "Effects.h"

namespace meadow {
namespace {
constexpr float pi = 3.14159265f;
constexpr int white = 0xffffff, gold = 0xffcf4c, cyan = 0x66faff, pink = 0xff9be9;
float sat(float value) {
    return std::clamp(value, 0.f, 1.f);
}
float ease(float t) {
    return t * (2 - t);
}
} // namespace

void Effects::Layer::reset(float x, float y) {
    root->setPosition(x, y);
    while (used)
        sprites[--used]->setVisible(false);
}

ax::Sprite *Effects::Layer::take() {
    if (used == sprites.size()) {
        auto s = ax::Sprite::create();
        root->addChild(s);
        sprites.push_back(s);
    }
    return sprites[used++];
}

void Effects::add(const char *key, ax::Rect rect, float scale) {
    stamps.emplace(key, Stamp{rect, scale});
}

bool Effects::init(ax::Scene *scene) {
    texture = ax::Director::getInstance()->getTextureCache()->addImage("effects.png");
    if (!texture || stamps.empty())
        return false;
    for (auto layer : {&back, &front}) {
        layer->root = ax::Node::create();
        scene->addChild(layer->root, layer == &back ? 2 : 5);
    }
    return true;
}

void Effects::reset(float x, float y, float unit) {
    back.root->setScale(unit);
    front.root->setScale(unit);
    back.reset(x, y);
    front.reset(x, y);
}

void Effects::draw(Layer &layer, std::string_view name, float x, float y, float sx, float sy, int color,
                   float opacity, float degrees) {
    if (opacity < .005f || sx == 0 || sy == 0)
        return;
    const auto it = stamps.find(name);
    if (it == stamps.end())
        return;
    const auto &stamp = it->second;
    auto s = layer.take();
    if (s->getTexture() != texture)
        s->setTexture(texture);
    s->setTextureRect(stamp.rect);
    s->setVisible(true);
    s->setScale(sx / stamp.scale, sy / stamp.scale);
    s->setPosition(x, y);
    s->setRotation(degrees);
    s->setColor(ax::Color3B(color >> 16, color >> 8 & 255, color & 255));
    s->setOpacity(static_cast<uint8_t>(255 * sat(opacity)));
}

void Effects::zone(const Zone &z, bool ward, int f) {
    const float x = float(z.x), y = float(z.y), r = float(z.r), scale = r / 100;
    const int color = ward ? cyan : 0xe7ef65;
    const float fade = sat((z.end - f) / 14.f);
    draw(back, "dome", x, y + .5f * r, scale, scale, ward ? 0x25dcff : 0xc6bd31, fade);
    draw(back, "field", x, y, scale, scale, color, fade);
    const float pulse = 1 - (z.end - f) % 60 / 60.f;
    draw(back, "field", x, y, scale * ease(pulse), scale * ease(pulse), color, .53f * fade * (1 - pulse));
    for (int i = 0; i < 12; ++i) {
        float t = (f + i * 17) % 60 / 60.f;
        float dx = std::sin(i * 12 + f * .013f) * .9f;
        float h = t * r * (.75f - dx * dx * .45f);
        float a = std::sin(t * pi) * fade;
        draw(back, "glow", x + dx * r, y + h, .24f, .24f, color, .62f * a);
        draw(back, "spark", x + dx * r, y + h, .32f, .42f, i % 3 ? color : white, a);
    }
    for (int i = 0; i < 8; ++i) {
        float a = i * pi / 4 + f * .014f;
        float dx = r * .97f * std::cos(a), dy = r * .224f * std::sin(a);
        draw(back, "spark", x + dx, y + dy, .38f, .38f, white, fade);
    }
    if (ward)
        draw(back, "purr", x, y + .60f * r + 3 * std::sin(f * .08f), 1, 1, white, fade);
    else {
        draw(front, "soil", x, y + 6, .87f, .87f, white, fade);
        for (int i = -1; i <= 1; ++i)
            draw(front, "odor", x + i * 9, y + 18 + std::sin(i + f * .1f) * 3, .9f, .9f, white, fade);
    }
}

void Effects::tremor(float x, float y, float reach, float t, bool quake) {
    // Keep the debris on the ground plane even for the arena-wide dragon strike.
    const float radius = reach * std::sqrt(t);
    const float height = std::min(19.f, radius * .23f);
    const float fade = sat(2 * (1 - t));
    draw(back, "wave", x, y, radius / 100, height / 100, gold, fade);
    draw(back, "field", x, y, radius / 100, height / 23, 0xfff8ab, fade);
    draw(back, "glow", x, y + 3, 3, 1, gold, 1 - t);
    for (int side : {-1, 1}) {
        for (int i = 0; i < (quake ? 18 : 9); ++i) {
            float u = sat((t - .012f * i) * 1.3f);
            float dx = (12 + ease(u) * (reach - 12) * (.28f + .72f * (i * 7 % 17) / 16)) * side;
            if (u <= 0 || u >= 1 || x + dx < -35 || x + dx > 515)
                continue;
            float lift = 4 * u * (1 - u) * (9 + (i * 11 + side * 3 + 30) % 30);
            float size = .32f + .15f * (i % 3);
            draw(back, "rock", x + dx, y + lift, size, size, white, 1 - u * u, side * (i * 37 + u * 390));
            if (i % 2 == 0)
                draw(back, "dust", x + dx, y + 9 * u, side * (.5f + u), .3f + u, white, .88f * (1 - u));
        }
    }
}

void Effects::attack(const Player &p, const Rules &rules, int f, float size, ax::Vec2 paw) {
    const auto &e = p.fx;
    const std::string_view type(e.type);
    const float t = float(f - e.start) / (e.end - e.start), fade = sat(2 * (1 - t));
    const float x = float(e.x), y = float(e.y), dir = float(e.face), reach = float(e.r);
    if (type == "hiss") {
        const float s = .54f + .38f * ease(sat(4 * t));
        draw(front, "hiss", x + dir * (24 * size + 15 * t), y + 25 * size + 12 * t, s, s, white, fade,
             dir * -12);
    } else if (type == "palm" || type == "pounce" || type == "kick") {
        const bool kick = type == "kick", heavy = type == "pounce" || p.cast.boosted || p.combo == 3;
        const float length = kick               ? 22
                             : type == "pounce" ? 28
                                                : float(rules.skill(p.id, J).range * 40 * size);
        const float flip = p.combo == 2 ? -1.f : 1.f;
        // Lead from the actual paw. The slash then travels independently to
        // the skill's reach even while the foreleg retracts.
        const bool attached = kick ? p.cast.key == Kick : type == "palm" && p.cast.key == J;
        const float blend = attached ? ease(sat(t * 1.6f)) : 1;
        const float dx =
            dir * ((1 - blend) * (paw.x + 6) * size + blend * length * (.45f + .46f * ease(sat(t * 1.4f))));
        const float dy = size * ((1 - blend) * paw.y + blend * (17 + flip * (5 - 13 * t)));
        const float s = size * (kick ? .54f : heavy ? 1.f : .78f);
        int color = heavy || p.id == tabby ? gold : p.id == calico ? pink : cyan;
        draw(front, "swipe", x + dx - dir * 4, y + dy, dir * s, flip * s, color, fade,
             dir * flip * (t * 65 - 24));
        draw(front, "swipe", x + dx - dir * 5, y + dy, dir * s * .88f, flip * s * .82f, white, fade,
             dir * flip * (t * 65 - 24));
        if (heavy || kick)
            draw(front, "paw", x + dx, y + dy, s * dir, s, 0xffe297, fade, dir * 26);
    } else if (type == "fury") {
        const auto &s = rules.skill(tabby, I);
        const bool farPaw = p.casting(tabby, I) && ((e.start - p.cast.start - s.wind) / s.interval) % 2;
        draw(front, "fury" + std::to_string(int(12 * t)), x + dir * reach * (45.f / 80), y + 17,
             dir * reach / 80, farPaw ? -1.f : 1.f, white, fade);
    } else if (type == "slam" || type == "quake") {
        tremor(x, y, reach, t, type == "quake");
    } else {
        const bool sound = type == "sound", pull = type == "suction", cleanse = type == "cleanse";
        const int color = sound ? pink : pull ? 0xcf97ff : cleanse ? cyan : gold;
        const float inner = cleanse ? std::min(37.f, reach) : 0.f;
        const float r = inner + (reach - inner) * (pull ? 1 - t : std::sqrt(t));
        const float cy = y + 4;
        draw(back, "wave", x, cy, r / 100, r / 100, color, fade);
        const float trail = pull ? std::min(reach, r + 9) : r * .86f;
        draw(back, "wave", x, cy, trail / 100, trail / 100, color, .46f * fade);
        for (int j = 0; j < 12; ++j) {
            float a = j * pi / 6 + (pull ? t * 2 : t * .32f);
            float dx = std::cos(a), dy = std::sin(a);
            float bx = x + r * dx, by = cy + r * dy;
            if (sound && j % 3 == 0)
                draw(front, "sound", bx, by, 1, 1, white, fade * sat(t * 6), 9 * dx);
            else if (cleanse)
                draw(front, j % 2 ? (j % 3 ? "bits" : "code") : "paw", bx, by, j % 2 ? 1.f : .62f,
                     j % 2 ? 1.f : .62f, j % 2 ? white : cyan, fade);
            else if (pull)
                draw(back, "speed", bx, by, .52f, 1.2f, 0xffeeff, fade, 156 - a * 180 / pi);
            else {
                draw(back, "glow", bx, by, .42f, .42f, color, fade);
                draw(back, "spark", bx, by, .52f, .62f, white, fade);
            }
        }
    }
}

void Effects::aura(const Player &p, const Rules &rules, int f, float size) {
    const float x = float(p.x), y = float(p.y);
    const bool rage = p.rage > f, healing = p.immune > f || p.chew > f, hidden = p.stealth > f;
    if (rage || healing || hidden || p.dragon > f || p.boost > f || p.enlarged) {
        const int color = healing ? 0x62ffcf : rage ? 0xff6522 : hidden ? pink : gold;
        draw(back, "glow", x, y + 13 * size, 1.38f * size, size, color, hidden ? .23f : .66f);
        for (int j = 0; j < 8; j++) {
            float t = (f + j * 17) % 45 / 45.f;
            float dx = (j % 2 ? -1 : 1) * size * (14 + 10 * t + 4 * std::sin(6 * t + j));
            float glow = std::sin(t * pi);
            draw(back, "spark", x + dx, y + 39 * size * t, .25f, rage ? .65f : .38f, color, glow);
            draw(back, "spark", x + dx, y + 39 * size * t, .12f, .2f, white, glow);
        }
    }
    if (p.healAt + 22 > f) {
        float t = (f - p.healAt) / 22.f;
        draw(front, "heal", x - 23 * size, y + 19 * size + t * 15, 1, 1, white, sat(3 - t * 3));
    }
    const auto &c = p.cast;
    if (p.casting(calico, U)) {
        float t = (f - c.start) % 38 / 38.f;
        draw(front, "sleep", x + p.face * (18 + 9 * t), y + 22 + 15 * t, .7f + t, .7f + t, white,
             std::sin(t * pi));
    }
    if (p.casting(calico, I) || c.key == L) {
        auto &s = rules.skill(p.id, c.key);
        int elapsed = f - c.start - s.wind;
        if (elapsed < 0) {
            float t = 1.f + float(elapsed) / s.wind;
            draw(back, "glow", x, y + 6, 1.5f, .58f, pink, t);
            for (int j = 0; j < 3; ++j)
                draw(back, "speed", x - p.face * (42 - 21 * t), y + 5 + j * 7, .4f, .8f, pink, t,
                     p.face * j * 9.f);
        } else if (c.key == L || elapsed < s.dash) {
            for (int j = 0; j < 5; ++j) {
                float span = std::min(float(std::abs(p.x - c.x)), 26.f + (j * 13 + f * 3) % 32);
                draw(back, "speed", x - p.face * span * .5f, y + 5 + j * 5, p.face * span / 64, .74f,
                     j % 2        ? white
                     : c.key == L ? cyan
                                  : pink,
                     .88f);
            }
        }
    }
}

void Effects::damage(float x, float y, double amount, int hurt) {
    auto value = "-" + std::to_string(std::round(amount * 100) / 100);
    while (value.back() == '0')
        value.pop_back();
    if (value.back() == '.')
        value.pop_back();
    float scale = 1 + .16f * std::sin(pi * sat((18 - hurt) / 7.f));
    float dx = 6.2f * scale;
    x -= (value.size() - 1) * dx / 2;
    for (char digit : value) {
        draw(front, std::string_view(&digit, 1), x, y + (18 - hurt) * .72f, scale, scale, white,
             sat(hurt / 4.f));
        x += dx;
    }
}

void Effects::fighter(const Player &p, const Rules &rules, int f, float size, bool shield, ax::Vec2 paw) {
    if (p.ward.end > f)
        zone(p.ward, true, f);
    if (p.odor.end > f)
        zone(p.odor, false, f);
    if (p.casting(orange, U)) {
        const int age = f - p.cast.start;
        const int intro = std::min(24, rules.skill(orange, U).wind / 5);
        const int fall = int(std::round(intro * 19.f / 24));
        const float t = fall ? sat(float(age) / fall) : 1;
        const float height = 255 * (1 - t * (.25f + .75f * t));
        const float x = float(p.cast.x), y = float(p.cast.landing);
        draw(back, "rack", x, y + height + 57, float(p.face), 1);
        if (age < fall) {
            for (int side : {-1, 1})
                for (int i = 0; i < 4; ++i)
                    draw(back, "speed", x + side * (33 + i * 3), y + height + 30 + i * 15, .7f, .7f,
                         i % 2 ? white : gold, .75f, 90);
        } else if (age - fall < 37) {
            tremor(x, y, 84, (age - fall) / 37.f, false);
        }
        return;
    }
    const float x = float(p.x), y = float(p.y);
    if (shield)
        draw(back, "guard", x, y + 15 * size, size, .94f * size);
    aura(p, rules, f, size);
    if (p.fx.end > f && f >= p.fx.start)
        attack(p, rules, f, size, paw);
    if (p.hurt > 9) {
        float t = (18 - p.hurt) / 9.f;
        float bx = x + p.face * 15 * size, by = y + 11 * size;
        float scale = .30f + .23f * std::sin(pi * t);
        draw(front, "impact", bx, by, scale, scale, white, sat(2 - 2 * t), 32 * t);
        for (int j = 0; j < 7; ++j) {
            float a = j * (2 * pi / 7) + .4f;
            float r = 10 + (20 + j % 3 * 5) * ease(t);
            draw(front, "speed", bx + r * std::cos(a), by + r * std::sin(a), .24f, .78f, j % 2 ? gold : white,
                 1 - t, -a * 180 / pi);
        }
    }
}
} // namespace meadow
