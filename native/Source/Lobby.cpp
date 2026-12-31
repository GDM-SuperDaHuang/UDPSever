#include "Lobby.h"
#include "audio/AudioEngine.h"
#include <cstdio>
#include <string_view>

namespace meadow {
using namespace ax;
using std::string;
using std::to_string;
namespace {
using Code = EventKeyboard::KeyCode;
constexpr int ink = 0x101d42, navy = 0x192e59, ocean = 0x284679, skyBlue = 0x86e2ff;
constexpr int gold = 0xffcf39, paper = 0xfffcf0, white = 0xffffff, frost = 0xc1ddff;
constexpr int accent[] = {0, 0xffcb42, 0xff937a, 0x58e5fc, 0xff9bcb, 0x8decb4};

Color3B rgb(int c) { return Color3B(c >> 16, (c >> 8) & 255, c & 255); }
Color4F tint(int c, float a = 1) { return Color4F(Color4B(rgb(c), uint8_t(a * 255))); }

void plate(DrawNode *d, float x, float y, float w, float h, float r, int color, float alpha = 1) {
    Vec2 points[24];
    for (int i = 0; i < 4; i++) {
        Vec2 center(x + (i == 0 || i == 3 ? w - r : r), y + (i < 2 ? h - r : r));
        for (int j = 0; j < 6; j++) {
            float a = (i + j / 5.f) * 1.57079633f;
            points[i * 6 + j] = center + Vec2(std::cos(a), std::sin(a)) * r;
        }
    }
    d->drawSolidPoly(points, 24, tint(color, alpha), 0, {}, true);
}

void chevron(DrawNode *d, float x, float y, float dx, int color) {
    for (int sign : {-1, 1})
        d->drawSegment({x - dx * .5f, y + sign * std::abs(dx)}, {x + dx * .5f, y}, 3.3f, tint(color));
}

void triangle(DrawNode *d, Vec2 a, Vec2 b, Vec2 c, int color) {
    d->drawSolidTriangle(a, b, c, tint(color), tint(color), 0);
}

void sparkle(DrawNode *d, float x, float y, float size) {
    Vec2 center{x, y};
    for (int s : {-1, 1}) {
        triangle(d, center + Vec2(-size, 0), center + Vec2(size, 0),
                 center + Vec2(0, s * size * .27f), white);
        triangle(d, center + Vec2(0, -size * 1.25f), center + Vec2(0, size * 1.25f),
                 center + Vec2(s * size * .27f, 0), white);
    }
}

string number(double n) {
    char result[32];
    std::snprintf(result, sizeof result, "%.3g", n);
    return result;
}
} // namespace

bool Lobby::init(Scene *scene, bool touchLayout) {
    mobile = touchLayout;
    title = Sprite::create("title.png");
    island = Sprite::create("island.png");
    if (!title || !island)
        return false;
    for (auto image : {title, island}) {
        auto dim = image->getContentSize();
        image->setScale(1280 / dim.width, 720 / dim.height);
        image->setPosition(640, 360);
        scene->addChild(image);
    }
    sky = DrawNode::create();
    scene->addChild(sky, 1);
    cat.init(scene, 3, 4);
    ui = Node::create();
    scene->addChild(ui, 7);
    panel = DrawNode::create();
    overlay = DrawNode::create();
    ui->addChild(panel);
    ui->addChild(overlay, 2);
    // Trim the vertical gutters between the five painted portraits.
    auto atlas = Director::getInstance()->getTextureCache()->addImage("portraits.png");
    if (!atlas)
        return false;
    float tile = atlas->getContentSize().width / 5;
    for (int i = 0; i < 5; i++) {
        auto portrait = Sprite::createWithTexture(atlas, Rect(i * tile + 3, 68, tile - 6, 492));
        portrait->setScale(98 / (tile - 6), 103.f / 492);
        portraits[i] = portrait;
        ui->addChild(portrait, 1);
    }
    return true;
}

void Lobby::stopDemo() {
    if (!demo.empty())
        AudioEngine::stopAll();
    demo.clear();
    sounds = {};
    demoFrame = 0;
}

void Lobby::hide() {
    stopDemo();
    cat.hide();
    cancel();
    ui->setVisible(false);
    sky->setVisible(false);
    title->setVisible(false);
    island->setVisible(false);
}

void Lobby::open(Screen next) {
    stopDemo();
    cat.hide();
    effects.reset(0, 0);
    cancel();
    targets.clear();
    screen = next;
    ui->setVisible(true);
    sky->setVisible(true);
    dirty = true;
}

void Lobby::showHeroes() { open(Heroes); }

int Lobby::hit(Vec2 point) const {
    for (const auto &t : targets)
        if (t.area.containsPoint(point))
            return t.action;
    return 0;
}

void Lobby::hover(Vec2 point) {
    int next = hit(point);
    if (next != hot) {
        hot = next;
        dirty = true;
    }
}

bool Lobby::press(Touch *touch) {
    if (pointer != -1)
        return false;
    hover(touch->getLocation());
    if (!hot)
        return false;
    pointer = touch->getID();
    pressed = hot;
    dirty = true;
    return true;
}

void Lobby::cancel() {
    pointer = -1;
    hot = pressed = 0;
    dirty = true;
}

Lobby::Choice Lobby::release(Touch *touch) {
    if (pointer != touch->getID())
        return Stay;
    int action = pressed;
    cancel();
    return action == hit(touch->getLocation()) ? act(action) : Stay;
}

Lobby::Choice Lobby::act(int action) {
    dirty = true;
    if (action == Sound)
        AudioEngine::setEnabled(!AudioEngine::isEnabled());
    else if (action == Start)
        showHeroes();
    else if (action == Help)
        open(Guide);
    else if (action == Back)
        open(Title);
    else if (action == Train)
        return Practice;
    else if (action == Battle)
        return Match;
    else if (action >= Room && action < Room + 3)
        size = 1 + action - Room;
    else if (action >= SkillKey && action < SkillKey + 5) {
        stopDemo();
        skill = action - SkillKey;
        demo.push_back(combat.actor(180, 0, selected, 1));
    } else if (action == Prev || action == Next || (action >= 1 && action <= 5)) {
        stopDemo();
        selected = action == Prev ? (selected + 3) % 5 + 1 : action == Next ? selected % 5 + 1 : action;
    }
    return Stay;
}

Lobby::Choice Lobby::key(Code code) {
    bool enter = code == Code::KEY_ENTER || code == Code::KEY_RETURN;
    if (code == Code::KEY_V)
        return act(Sound);
    if (screen == Title) {
        if (enter || code == Code::KEY_SPACE)
            return act(Start);
        if (code == Code::KEY_F1)
            return act(Help);
        return Stay;
    }
    if (code == Code::KEY_ESCAPE)
        return act(Back);
    if (screen == Guide)
        return enter || code == Code::KEY_F1 ? act(Back) : Stay;
    if (enter)
        return act(Train);
    if (code == Code::KEY_M)
        return act(Battle);
    if (code == Code::KEY_R)
        return act(Room + size % 3);
    if (code == Code::KEY_LEFT_ARROW)
        return act(Prev);
    if (code == Code::KEY_RIGHT_ARROW)
        return act(Next);
    if (code >= Code::KEY_1 && code <= Code::KEY_5)
        return act(int(code) - int(Code::KEY_1) + 1);
    if (code >= Code::KEY_A && code <= Code::KEY_Z) {
        auto index = std::string_view(buttons + 4).find(char('A' + int(code) - int(Code::KEY_A)));
        if (index != string::npos)
            return act(SkillKey + int(index));
    }
    return Stay;
}

void Lobby::label(const string &value, float x, float y, int font, int color, float anchor, bool bold) {
    // System font weights differ on Windows and Web. A small overprint keeps headings consistent.
    for (int i = 0; i <= int(bold); ++i) {
        if (used == labels.size()) {
            auto label = Label::createWithSystemFont(value, "Microsoft YaHei", font * 2);
            label->setScale(.5f);
            ui->addChild(label, 3);
            labels.push_back(label);
        }
        auto l = labels[used++];
        if (l->getSystemFontSize() != font * 2)
            l->setSystemFontSize(font * 2);
        if (l->getString() != value)
            l->setString(value);
        l->setVisible(true);
        l->setAnchorPoint({anchor, .5f});
        l->setPosition(x + i * std::max(1.f, font / 22.f), y);
        l->setColor(rgb(color));
    }
}

void Lobby::keycap(const string &value, float x, float y, float width, int bg, int fg) {
    plate(panel, x - width / 2, y - 14, width, 28, 7, bg);
    label(value, x, y, 16, fg, .5f, true);
}

// Keep the hit box fixed as the button rises and depresses. Return its visual center.
float Lobby::button(int action, float x, float y, float w, float h, int color) {
    targets.push_back({Rect(x, y, w, h), action});
    bool focus = hot == action;
    float lift = !focus ? 0 : pressed == action ? -3 : 3;
    float r = h * .34f;
    bool primary = color == gold;
    plate(panel, x - 3, y - 8, w + 6, h + 11 + lift, r + 3, ink);
    plate(panel, x, y - 4, w, h + 4 + lift, r, primary ? 0xd66311 : color == navy ? ink : 0x2178ab);
    y += lift;
    plate(panel, x, y, w, h, r, focus || primary ? paper : 0x7bc6fb);
    plate(panel, x + 3, y + 3, w - 6, h - 6, r - 3, primary ? 0xffa81a : color);
    plate(panel, x + 4, y + 9, w - 8, h - 13, r - 5, primary ? gold : color);
    plate(panel, x + r, y + h - 8, w - r * 2, 4, 2, white, primary ? .75f : .19f);
    if (focus)
        plate(panel, x + 3, y + 3, w - 6, h - 6, r - 3, white, .16f);
    return y + h / 2;
}

void Lobby::titleScreen() {
    float y = button(Start, 475, 176, 330, 85, gold);
    triangle(panel, {509, y - 16}, {509, y + 16}, {535, y}, ink);
    label("开始游戏", mobile ? 656 : 625, y + 1, 37, ink, .5f, true);
    if (!mobile)
        keycap("Enter", 747, y, 65, ink, paper);
    sparkle(panel, 483, y + 27, 13);
    sparkle(panel, 795, y - 20, 9);
    if (mobile) {
        y = button(Help, 459, 82, 172, 63, navy);
        label("操作指南", 545, y, 24, paper);
        y = button(Sound, 649, 82, 172, 63, navy);
        label(AudioEngine::isEnabled() ? "音效  开" : "音效  关", 735, y, 24, paper);
        return;
    }
    y = button(Help, 486, 96, 148, 46, navy);
    keycap("F1", 516, y, 34, ocean, skyBlue);
    label("操作指南", 579, y, 18, paper);
    y = button(Sound, 648, 96, 146, 46, navy);
    keycap("V", 677, y, 30, ocean, skyBlue);
    label(AudioEngine::isEnabled() ? "音效  开" : "音效  关", 737, y, 18, paper);
}

void Lobby::guideScreen() {
    panel->drawSolidRect({0, 0}, {1280, 720}, tint(ink, .64f));
    plate(panel, 268, 64, 744, 585, 34, ink);
    plate(panel, 272, 74, 736, 571, 31, paper);
    plate(panel, 276, 78, 728, 563, 28, navy);
    label("操作指南", 640, 591, 34, gold, .5f, true);
    static constexpr const char *keyboard[][2] = {
        {"1 – 5   /   ←  →", "切换英雄"},
        {"J   K   L   U   I", "选角时预览技能，对战时施放技能"},
        {"R   /   M", "切换房间人数  /  联机匹配"},
        {"A   D   /   W", "左右移动  /  跳跃"},
        {"S   /   S + W", "下蹲  /  穿过平台"},
        {"Enter   /   B", "单人练习  /  开关陪练攻击"},
        {"Esc", "返回、暂停练习或离开联机对局"}};
    static constexpr const char *touch[][2] = {
        {"选择英雄", "点头像换英雄，点技能看演示"},
        {"开始对战", "选好人数，点单人练习或联机对战"},
        {"左半屏", "按住唤出摇杆，左右拖动移动"},
        {"跳跃", "上推摇杆或点右侧跳跃键"},
        {"下蹲与下落", "下拉蹲下，在平台上再点跳跃键下落"},
        {"右侧按键", "点按施放，数字表示冷却秒数"},
        {"顶部按键", "开关陪练攻击、暂停或离开对局"}};
    auto rows = mobile ? touch : keyboard;
    for (int i = 0; i < 7; i++) {
        float y = 522 - i * 51.f;
        plate(panel, 325, y - 20, 181, 40, 10, ocean);
        label(rows[i][0], 415, y, mobile ? 23 : 20, skyBlue, .5f, true);
        label(rows[i][1], 540, y, mobile ? 23 : 20, paper, 0);
    }
    float y = button(Back, 527, 114, 226, 58, gold);
    label("返回首页", mobile ? 640 : 608, y, mobile ? 25 : 22, ink, .5f, true);
    if (!mobile)
        keycap("Esc", 703, y, 47, ink, paper);
}

void Lobby::roster() {
    float y = button(Back, 34, 637, 137, 49, navy);
    chevron(panel, 57, y, -8, paper);
    label("返回", mobile ? 115 : 93, y, mobile ? 23 : 19, paper);
    if (!mobile)
        keycap("Esc", 138, y, 41, ocean, skyBlue);
    label("选择英雄", 364, 656, 37, ink, .5f, true);
    label("选择英雄", 364, 660, 37, paper, .5f, true);
    for (int side : {-1, 1}) {
        sparkle(panel, 364 + side * 94, 662, 10);
        float x = 340 + side * 278.f;
        int action = side < 0 ? Prev : Next;
        targets.push_back({Rect(x - 30, 350, 60, 80), action});
        panel->drawSolidCircle({x, 390}, 27, 0, 40, tint(ink, .91f));
        panel->drawSolidCircle({x, 390}, 24, 0, 40, tint(hot == action ? gold : paper));
        chevron(panel, x + (pressed == action ? 3 : 1) * side, 390, side * 10.f, ink);
    }
    for (int i = 1; i <= 5; i++) {
        bool on = selected == i;
        float x = 38 + (i - 1) * 123.f;
        float bottom = 31 + (on ? 9 : 0) + (pressed == i ? -3 : hot == i ? 4 : 0);
        targets.push_back({Rect(x, 31, 112, 156), i});
        plate(panel, x - 3, bottom - 6, 118, 155, 16, ink);
        plate(panel, x, bottom, 112, 146, 12, on ? gold : hot == i ? paper : navy);
        auto portrait = portraits[i - 1];
        portrait->setPosition(x + 56, bottom + 87.5f);
        plate(overlay, x + 3, bottom + 117, 26, 25, 7, ink);
        label(to_string(i), x + 16, bottom + 130, 16, paper, .5f, true);
        label(rules.heroes[i].name, x + 56, bottom + 18, 19, on || hot == i ? ink : paper, .5f, true);
        if (on) {
            float cy = bottom + 137;
            overlay->drawSolidCircle({x + 99, cy}, 16, 0, 24, tint(ink));
            overlay->drawSolidCircle({x + 99, cy}, 13, 0, 24, tint(gold));
            overlay->drawSegment({x + 92, cy}, {x + 97, cy - 5}, 2, tint(ink));
            overlay->drawSegment({x + 97, cy - 5}, {x + 106, cy + 5}, 2, tint(ink));
        }
    }
}

void Lobby::details() {
    const auto &h = rules.heroes[selected];
    int color = accent[selected];
    plate(panel, 680, 219, 562, 471, 29, ink);
    plate(panel, 684, 228, 554, 458, 26, paper);
    plate(panel, 688, 232, 546, 450, 23, navy);
    // Name, role and base stats stay in the same place when skills change.
    label(h.name, 716, 636, 39, paper, 0, true);
    float badge = h.name.size() > 6 ? 854 : 815;
    plate(panel, badge, 620, 102, 32, 10, color);
    label(h.role, badge + 51, 636, 18, ink, .5f, true);
    label("生命", 1049, 654, 17, frost);
    label(number(h.hp), 1049, 623, 26, 0x79efc0, .5f, true);
    plate(panel, 1103, 610, 2, 52, 1, ocean);
    label("攻击", 1156, 654, 17, frost);
    label(number(h.attack), 1156, 623, 26, 0xffab8b, .5f, true);
    plate(panel, 714, 593, 493, 2, 1, ocean);
    label("技能预览", 716, 568, 20, paper, 0, true);
    label(mobile ? "点按演示" : "点击或按键演示", 1206, 568, mobile ? 19 : 16, frost, 1);
    for (int k = 0; k < 5; k++) {
        const auto &s = h.skills[k];
        int code = SkillKey + k;
        bool active = k == skill;
        float y = 519 - 49.f * k;
        targets.push_back({Rect(710, y - 22, 500, 44), code});
        float x = pressed == code ? 714 : 710;
        plate(panel, x, y - 21, 500, 42, 11, active ? color : hot == code ? 0x3969a2 : ocean);
        if (!mobile)
            keycap(string(1, buttons[4 + k]), x + 28, y, 36, ink, active ? color : paper);
        label(s.name, x + (mobile ? 20 : 62), y, mobile ? 23 : 20, active ? ink : paper, 0, true);
        label("冷却 " + number(s.cd / 60.) + " 秒", x + 449, y, 17, active ? navy : frost, 1);
        triangle(panel, {x + 469, y - 7}, {x + 469, y + 7}, {x + 480, y}, active ? ink : skyBlue);
    }
    const auto &tip = h.skills[skill].tip;
    auto split = tip.find("。");
    if (split != string::npos) {
        split += string("。").size();
        label(tip.substr(0, split), 716, 282, 18, paper, 0);
        label(tip.substr(split), 716, 256, 18, paper, 0);
    } else
        label(tip, 716, 268, 19, paper, 0);
}

void Lobby::modes() {
    plate(panel, 681, 134, 560, 67, 20, ink);
    label("对战人数", 707, 168, 19, paper, 0, true);
    if (!mobile)
        keycap("R", 813, 168, 32, ocean, skyBlue);
    for (int m = 1; m <= 3; m++) {
        float x = 851 + (m - 1) * 129.f;
        int action = Room + m - 1;
        targets.push_back({Rect(x, 142, 119, 51), action});
        bool on = size == m;
        float y = pressed == action ? 166 : 168;
        plate(panel, x, y - 25, 119, 50, 14, on ? skyBlue : hot == action ? ocean : navy);
        label(to_string(m) + "v" + to_string(m), x + 59, y, 24, on ? ink : paper, .5f, true);
        if (on)
            plate(panel, x + 43, y - 19, 33, 3, 1, ink);
    }
    float y = button(Train, 685, 37, 244, 72, skyBlue);
    label("单人练习", mobile ? 807 : 771, y + 11, mobile ? 27 : 24, ink, .5f, true);
    label(to_string(rules.lives[size]) + " 条命", mobile ? 807 : 771, y - 14, mobile ? 18 : 16, navy);
    if (!mobile)
        keycap("Enter", 874, y, 65, navy, paper);
    y = button(Battle, 953, 37, 284, 72, gold);
    chevron(panel, 992, y, 9, ink);
    chevron(panel, 1004, y, 9, ink);
    label("联机对战", 1092, y, 30, ink, .5f, true);
    if (!mobile)
        keycap("M", 1194, y, 37, ink, gold);
}

void Lobby::heroScreen() {
    roster();
    details();
    modes();
}

void Lobby::layout() {
    title->setVisible(screen != Heroes);
    island->setVisible(screen == Heroes);
    for (auto portrait : portraits)
        portrait->setVisible(screen == Heroes);
    panel->clear();
    overlay->clear();
    targets.clear();
    used = 0;
    if (screen == Title)
        titleScreen();
    else if (screen == Guide)
        guideScreen();
    else
        heroScreen();
    for (size_t i = used; i < labels.size(); ++i)
        labels[i]->setVisible(false);
    dirty = false;
}

void Lobby::preview(int tick) {
    // Use the actual cast, pose, and effect timelines, isolated from practice and online state.
    const auto &s = rules.heroes[selected].skills[skill];
    int duration = std::max(65, s.wind + s.recovery + 30);
    if (!demo.empty()) {
        if (!demoFrame)
            demoStart = tick;
        int frame = tick - demoStart + 1;
        if (frame > duration)
            stopDemo();
        else {
            while (demoFrame < frame) {
                Inputs input{};
                if (!demoFrame)
                    input[0] = 16 << skill;
                combat.step(demo, input, ++demoFrame);
            }
            sounds.update(0, demo.front(), rules, [](const string &path) { AudioEngine::play2d(path); });
        }
    }
    const Player idle = combat.actor(180, 0, selected, 1);
    const Player &p = demo.empty() ? idle : demo.front();
    int f = demo.empty() ? tick : demoFrame;
    constexpr float floor = 239, center = 340, zoom = 8.55f;
    float scale = zoom, x = center, y = floor;
    float bodyScale = float(combat.size(p));
    if (!demo.empty()) {
        // Pull the view back for tall jumps and wide area effects.
        float fit = skill == J ? 7.f : 6.f;
        if (selected == orange && skill == U)
            fit = 2.65f;
        else if (selected == orange && skill == I)
            fit = 4.1f;
        else if (selected == blue && skill == I)
            fit = 3.6f;
        else if (selected == milk && skill == I)
            fit = 5.4f;
        float blend = std::min({1.f, f / 10.f, (duration - f) / 15.f});
        scale += (fit - zoom) * blend;
        scale = std::min(scale, zoom / bodyScale);
        x += float(p.x - p.spawn) * .65f * blend;
        if (!p.casting(orange, U))
            y += float(p.y) * scale;
    }
    float shadow = (scale * bodyScale * 17) / (1 + (y - floor) / 350);
    sky->drawSolidCircle({x, floor - 3}, shadow, 0, 48, 1.f, .135f, tint(ink, .25f));
    cat.draw(models, rules, p, f, selected - 1, x, y, scale * bodyScale, 3, p.stealth > f ? 110 : 255);
    effects.reset(x - float(p.x) * scale, floor, scale);
    if (!demo.empty())
        effects.fighter(p, rules, f, bodyScale, combat.invincible(p, f), cat.pawOffset(p));
}

void Lobby::update(int tick) {
    if (dirty)
        layout();
    sky->clear();
    if (screen == Guide)
        return;
    static constexpr float stars[][2] = {{413, 636}, {774, 486}, {923, 555}, {501, 353}, {885, 413},
                                          {192, 552}, {605, 598}, {59, 273}, {165, 365}, {561, 266}};
    for (int i = screen == Heroes ? 5 : 0; i < 10; i++) {
        float size = std::sin(tick * .044f + i * 2.3f);
        if (size > .1f)
            sparkle(sky, stars[i][0], stars[i][1], 9 * size);
    }
    if (screen == Heroes)
        preview(tick);
}
} // namespace meadow
