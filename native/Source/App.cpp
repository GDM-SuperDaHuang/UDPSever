#include "axmol.h"
#include "Online.h"
#include "Effects.h"
#include "CatRig.h"
#include <rapidjson/document.h>
#include <map>
#include <cstdlib>
#include <cstdio>
#ifndef __EMSCRIPTEN__
#include <filesystem>
#endif
#include <string>
#include <string_view>
using namespace ax;
using namespace meadow;
namespace {
using Code = EventKeyboard::KeyCode;
using std::string;
using std::to_string;
constexpr char gameTitle[] = "基米斗";
constexpr int ink = 0x182644, navy = 0x263958, cream = 0xfff9e5, sun = 0xffcd54, ice = 0xbbe6f2,
              mint = 0x5ce5b2, red = 0xff8277;
constexpr int colors[] = {0, 0xffcc68, 0xff9677, 0x6edced, 0xffa3bf, 0x94e6ad};
constexpr float unit = 1280.f / 520, ground = 76 * unit;
Color3B rgb(int c) { return Color3B((c >> 16) & 255, (c >> 8) & 255, c & 255); }
Color4F tint(int c, float a = 1) {
    return Color4F(float(c >> 16 & 255) / 255, float(c >> 8 & 255) / 255, float(c & 255) / 255, a);
}
float px(double x) { return float(x + 20) * unit; }
struct Button {
    Rect area;
    int action;
};
enum Action { Practice = 10, Match, Pause, Back, Spar, Again, Room1 = 20, Use = 30 };
class Arena final : public Scene {
    enum Page { Select, Wait, Play, Result, Error };
    Page page = Select;
    int drawnPage = -1, drawnHero = 0, drawnRoom = 0, drawnSkill = 0;
    bool drawnPaused = false;
    Rules rules;
    Combat sim{rules};
    Team practice;
    std::unique_ptr<Online> online;
    InputBuffer controls;
    int selected = 1, room = 1, keyboard = 0, frame = 0, clockTick = 0, skill = 0;
    bool spar = false, paused = false;
    double target = -1, acc = 0, elapsed = 0;
    std::map<int, int> touches;
    CatModels models;
    std::vector<Button> buttonsUI;
    std::vector<Rect> healthBars;
    Sprite *background = nullptr;
    Node *ledges = nullptr;
    DrawNode *base = nullptr, *top = nullptr;
    CatRig cats[6], ghosts[6][3];
    Effects effects;
    std::vector<Label *> labels;
    size_t nextLabel = 0;
    string notice;
    float pan = 0;
    int captureStep = 0;
    Team &players() { return online ? online->players : practice; }
    int slot() const { return online ? online->slot : 0; }
    void rect(DrawNode *d, float x, float y, float w, float h, int c, float opacity = 1) {
        if (w > 0 && h > 0)
            d->drawSolidRect({x, y}, {x + w, y + h}, tint(c, opacity));
    }
    void healthBar(const Player &p, float x, float y, float w, float h) {
        x = std::round(x);
        y = std::round(y);
        rect(top, x, y, w, h, 0x502d42);
        if (p.maxHP <= 0)
            return;
        // Keep a sliver visible for both near-empty and near-full bars.
        float fill = p.hp <= 0 ? 0.f : p.hp >= p.maxHP ? w
            : std::clamp(std::round(float(w * p.hp / p.maxHP)), 2.f, w - 1);
        rect(top, x, y, fill, h, p.team ? red : mint);
        rect(top, x, y + h - 2, fill, 2, 0xffffff, .42f);
        rect(top, x, y, fill, 1, ink, .32f);
        // Mark 50 HP per cell. Only thin out ticks for unusually high HP caps.
        const double cells = std::min(p.maxHP / 50., std::floor(w / 3.));
        for (int i = 1; i < cells; ++i) {
            float dx = float(std::round(w * i / cells - .5));
            if (dx + 1 >= w)
                break;
            rect(top, x + dx, y, 1, h, ink, i % 2 == 0 ? .92f : .54f);
        }
    }
    void box(DrawNode *d, float x, float y, float w, float h, int c, float opacity = 1) {
        constexpr float b = 6;
        rect(d, x + b, y, w - 2 * b, h, c, opacity);
        rect(d, x, y + b, b, h - 2 * b, c, opacity);
        rect(d, x + w - b, y + b, b, h - 2 * b, c, opacity);
    }
    void text(string value, float x, float y, int size, int color = cream, float anchor = .5f) {
        if (nextLabel == labels.size()) {
            auto l = Label::createWithSystemFont(value, "Microsoft YaHei", size * 2);
            l->setScale(.5f);
            addChild(l, 10);
            labels.push_back(l);
        }
        auto l = labels[nextLabel++];
        l->setVisible(true);
        if (l->getSystemFontSize() != size * 2)
            l->setSystemFontSize(size * 2);
        if (l->getString() != value)
            l->setString(value);
        l->setAnchorPoint({anchor, .5f});
        l->setPosition(x, y);
        l->setColor(rgb(color));
    }
    void button(int code, float x, float y, float w, float h, string title, int fill, int fg, int size = 20) {
        buttonsUI.push_back({Rect(x, y, w, h), code});
        box(top, x, y - 4, w, h, ink);
        box(top, x, y, w, h, fill);
        rect(top, x + 7, y + h - 3, w - 14, 3, 0xffffff, .23f);
        text(title, x + w / 2, y + h / 2, size, fg);
    }
    void selectCats() {
        for (int i = 1; i <= 5; ++i) {
            const bool on = i == selected;
            auto actor = sim.actor(0, 0, i, 1);
            cats[i - 1].draw(models, rules, actor, clockTick, i - 1, 188 + (i - 1) * 226,
                             on ? 388 : 374, on ? 3.65f : 3.35f, 3);
        }
    }
    void selectScreen() {
        rect(base, 0, 0, 1280, 720, ink, .19f);
        text(gameTitle, 640, 644, 56, ink);
        text(gameTitle, 640, 648, 56, cream);
        box(base, 493, 565, 294, 40, ink, .94f);
        text("选择英雄    /    1 – 5  或  ← →", 640, 586, 19, cream);
        for (int i = 1; i <= 5; i++) {
            bool on = i == selected;
            auto &h = rules.heroes[i];
            float x = 82 + (i - 1) * 226, y = on ? 280 : 266;
            int col = colors[i];
            buttonsUI.push_back({Rect(x, y, 212, 266), i});
            box(base, x, y - 7, 212, 266, ink, .6f);
            box(base, x, y, 212, 266, on ? sun : ink);
            box(base, x + 4, y + 4, 204, 258, on ? cream : navy);
            box(base, x + 10, y + 91, 192, 162, on ? 0xffe3a3 : 0xd5e9ed);
            base->drawSolidCircle({x + 106, y + 172}, 72, 0, 48, tint(col, .65f));
            box(top, x + 15, y + 217, 34, 31, ink);
            text(to_string(i), x + 32, y + 233, 18, cream);
            text(h.name, x + 106, y + 62, 27, on ? ink : cream);
            text(h.role + "   /   " + to_string(int(h.hp)) + " HP", x + 106, y + 26, 17, on ? navy : ice);
        }
        auto &h = rules.heroes[selected];
        box(base, 82, 131, 1116, 109, ink, .96f);
        for (int k = 0; k < 5; k++) {
            auto &s = h.skills[k];
            button(Use + k, 96 + k * 220, 186, 205, 43, string(1, buttons[k + 4]) + "   " + s.name,
                   k == skill ? colors[selected] : navy, k == skill ? ink : cream, 18);
        }
        auto &s = h.skills[skill];
        text(s.tip, 640, 157, s.tip.size() > 110 ? 15 : 18, cream);
        for (int m = 1; m <= 3; m++)
            button(Room1 + m - 1, 82 + (m - 1) * 100, 45, 90, 58, to_string(m) + "v" + to_string(m),
                   room == m ? ice : navy, room == m ? ink : cream, 24);
        button(Practice, 398, 45, 383, 58, "单人练习  ·  " + to_string(rules.lives[room]) + " 命      Enter",
               mint, ink, 23);
        button(Match, 799, 45, 399, 58, "联机匹配    " + to_string(room) + "v" + to_string(room) + "      M",
               sun, ink, 23);
    }
    void start(bool multiplayer) {
        drawnPage = -1;
        clearInput();
        online.reset();
        practice.clear();
        paused = false;
        target = -1;
        frame = 0;
        acc = 0;
        pan = 0;
        if (multiplayer) {
            online = std::make_unique<Online>(sim, room, selected);
            page = Wait;
        } else {
            practice = {sim.actor(208, 0, selected, rules.lives[room]),
                        sim.actor(258, 1, tabby, rules.lives[room])};
            page = Play;
        }
    }
    void clearInput() {
        keyboard = 0;
        touches.clear();
        controls = {};
    }
    void input() {
        int mask = keyboard;
        for (auto &entry : touches)
            mask |= entry.second;
        controls.update(mask);
    }
    void action(int key) {
        if (key == Back) {
            clearInput();
            online.reset();
            page = Select;
            pan = 0;
            return;
        }
        if (page == Select) {
            if (key >= 1 && key <= 5)
                selected = key;
            if (key >= Use && key < Use + 5)
                skill = key - Use;
            if (key >= Room1 && key < Room1 + 3)
                room = 1 + key - Room1;
            if (key == Practice || key == Match)
                start(key == Match);
        } else if (page == Play) {
            if (!online && key == Pause) {
                paused = !paused;
                clearInput();
            }
            if (!online && key == Spar)
                spar = !spar;
        } else if (key == Again)
            start(bool(online));
    }
    void key(Code key, bool down) {
        int letter = int(key) - int(Code::KEY_A);
        char ch = letter >= 0 && letter < 26 ? char('A' + letter) : 0;
        auto index = ch ? std::string_view(buttons).find(ch) : string::npos;
        if (page == Play && !paused && index != string::npos) {
            if (down)
                keyboard |= 1 << index;
            else
                keyboard &= ~(1 << index);
            input();
            return;
        }
        if (!down)
            return;
        if (key == Code::KEY_F3) {
            auto d = Director::getInstance();
            d->setStatsDisplay(!d->isStatsDisplay());
            return;
        }
        if (key == Code::KEY_ESCAPE) {
            action(page == Play && !online ? Pause : Back);
            return;
        }
        if (key == Code::KEY_RETURN || key == Code::KEY_ENTER) {
            action(page == Select ? Practice : paused ? Pause : Again);
            return;
        }
        if (page == Select) {
            if (index != string::npos && index >= 4)
                skill = int(index) - 4;
            if (key >= Code::KEY_1 && key <= Code::KEY_5)
                selected = int(key) - int(Code::KEY_1) + 1;
            if (key == Code::KEY_LEFT_ARROW)
                selected = (selected + 3) % 5 + 1;
            if (key == Code::KEY_RIGHT_ARROW)
                selected = selected % 5 + 1;
            if (ch == 'M')
                action(Match);
            if (ch == 'R')
                room = room % 3 + 1;
        } else if (page == Play) {
            if (ch == 'B')
                action(Spar);
            if (ch == 'P')
                action(Pause);
            if (ch == 'H' && !online && paused)
                action(Back);
        }
    }
    void waiting() {
        box(base, 284, 185, 712, 350, ink, .95f);
        text(online->phase == Online::Ready ? "对战即将开始" : "正在寻找对手", 640, 477, 38, sun);
        text(to_string(room) + "v" + to_string(room) + "   /   " + rules.heroes[selected].name, 640, 417, 24,
             ice);
        if (online->phase == Online::Ready) {
            for (int i = 0; i < room * 2; i++)
                cats[i].draw(models, rules, players()[i], clockTick, i, 640 + (i - room + .5f) * 104, 300,
                             1.95f, 3);
            text(to_string(online->countdown), 640, 270, 24, cream);
        } else {
            for (int i = 0; i < 3; i++)
                base->drawSolidCircle({600.f + i * 40, 342.f + float(std::sin(elapsed * 5 - i) * 8)}, 8, 0,
                                      16, tint(mint));
        }
        button(Back, 517, 204, 246, 46, "取消匹配    Esc", navy, cream);
    }
    void dash(const Player &p, int i, int age, float scale) {
        const auto &s = rules.skill(p.id, L);
        const auto &c = p.cast;
        for (int n = 3; n >= 1; --n) {
            const int past = age - n * 2;
            if (past < s.wind)
                continue;
            const double t = double(past - s.wind + 1) / std::max(1, s.recovery);
            double travel = s.distance * 40 * t;
            if (travel >= (p.x - c.x) * p.face)
                continue;
            double y = (c.y + 20 * t) * (1 - t) + c.landing * t;
            auto &ghost = ghosts[i][n - 1];
            if (!ghost.initialized())
                ghost.init(this, 2);
            ghost.draw(models, rules, p, c.start + past, i, px(c.x + p.face * travel),
                       ground - pan + float(y) * unit, unit * scale, 2, 118 - n * 28);
        }
    }
    void fighter(const Player &p, int i, int f, bool mine, bool ally) {
        if (p.state == Out || (!ally && p.stealth > f))
            return;
        float x = px(p.x), y = ground - pan + unit * float(p.y), scale = float(sim.size(p));
        auto c = p.cast;
        if (!p.hp) {
            text("复活 " + to_string((p.until - f + 59) / 60), x, y + 30, 18, ink);
            return;
        }
        auto floor = rules.floor(p.x, p.y);
        base->drawSolidCircle({x, ground - pan + unit * float(floor)},
                              std::max(15.f, 39.f - float(p.y - floor) * .3f), 0, 32, 1.f, .14f,
                              tint(ink, .35f));
        if (c.key == L)
            dash(p, i, f-c.start, scale);
        if (p.casting(orange, U)) {
            y = ground-pan+unit*float(c.landing);
            scale = 1;
        }
        cats[i].draw(models, rules, p, f, i, x, y, unit * scale, mine ? 4 : 3, p.stealth > f ? 105 : 255);
        effects.fighter(p, rules, f, scale, sim.invincible(p, f), cats[i].pawOffset(p));
        float hx = std::clamp(x, 56.f, 1224.f), hy = std::min(595.f, y + 105 * scale);
        if (p.casting(orange, U)) {
            hx += x < 640 ? 155 : -155;
            hy = y + 185;
        }
        // Keep the two bars distinct during a grab, pounce or stare.
        const float barHeight = p.hurt ? 85.f : 48.f;
        for (size_t row = 0; row < healthBars.size(); ++row) {
            Rect area(hx - 55, hy, 110, barHeight);
            auto overlap = std::find_if(healthBars.begin(), healthBars.end(),
                                        [&](const Rect &b) { return area.intersectsRect(b); });
            if (overlap == healthBars.end())
                break;
            hy = overlap->getMaxY() + 1;
            if (hy + barHeight > 640)
                hy = std::min_element(healthBars.begin(), healthBars.end(),
                                      [](const Rect &a, const Rect &b) { return a.getMinY() < b.getMinY(); })
                         ->getMinY() - barHeight - 1;
        }
        healthBars.emplace_back(hx - 55, hy, 110.f, barHeight);
        rect(top, std::round(hx) - 50, std::round(hy), 100, 14, ink);
        healthBar(p, hx - 47, hy + 3, 94, 8);
        static const string status[] = {"", "僵直", "掩埋", "抓取", "吸附", "击飞", "倒地", "起身"};
        string name = mine ? "我" : "P" + to_string(i + 1);
        string label;
        if (p.state)
            label = status[p.state];
        else if (c.key == Kick)
            label = "反击";
        else if (c.key != None)
            label = rules.skill(p.id, c.key).name;
        else if (p.rage > f)
            label = rules.skill(tabby, U).name;
        else if (p.boost > f || p.immune > f || p.stealth > f || p.protection > f)
            label = p.boost > f ? "强化" : p.immune > f ? "免控" : p.stealth > f ? "隐身" : "保护";
        if (!label.empty())
            name += " " + label;
        float half = 22.f + label.size() / 3 * 8;
        hx = std::clamp(hx, half, 1280 - half);
        box(top, hx - half, hy + 17, half * 2, 24, ink, .92f);
        text(name, hx, hy + 29, 15, mine ? sun : cream);
        if (c.key < Kick && rules.skill(p.id, c.key).wind > f - c.start)
            rect(top, hx - 47, hy - 5, 94.f * (f - c.start) / rules.skill(p.id, c.key).wind, 3, sun);
        if (p.hurt > 0)
            effects.damage((hx - px(0)) / unit, (hy + 61 - ground + pan) / unit, p.damage, p.hurt);
    }
    void play() {
        auto &a = players();
        int me = slot();
        auto &mine = a[me];
        float peak =
            mine.casting(orange, U) ? 185.f + float(mine.cast.landing) : float(mine.y + 52 * sim.size(mine));
        pan = std::clamp(ground + unit * peak - 604, 0.f, 133.f);
        effects.reset(px(0), ground - pan);
        healthBars.clear();
        background->setPosition(640, 360 - pan);
        ledges->setVisible(true);
        ledges->setPosition(0, -pan);
        int sample = frame;
        auto &remote = online ? online->remote(sample) : a;
        for (int i = 0; i < int(a.size()); i++)
            fighter(i == me ? a[i] : remote[i], i, i == me ? frame : sample, i == me, a[i].team == mine.team);
        for (int i = 0; i < int(a.size()); i++) {
            auto &p = a[i];
            int side = p.team;
            int col = side ? red : mint;
            float x = side ? 1254.f - 156.f - (int(a.size()) - 1 - i) * 164 : 26.f + i * 164;
            box(top, x, 649, 156, 52, ink, .95f);
            text((i == me ? "我  " : "P" + to_string(i + 1) + "  ") + rules.heroes[p.id].name, x + 10, 682,
                 17, i == me ? sun : cream, 0);
            text("×" + to_string(p.lives()), x + 145, 682, 18, col, 1);
            healthBar(p, x + 10, 658, 136, 7);
        }
        if (online) {
            char timer[20];
            std::snprintf(timer, sizeof timer, "%02d:%02d", online->remaining / 60, online->remaining % 60);
            box(top, 555, 645, 170, 60, ink);
            text(timer, 640, 675, 29, online->remaining <= 10 ? red : cream);
            button(Back, 1114, 591, 140, 43, "离开    Esc", navy, cream, 17);
        } else if (a.size() == 2) {
            button(Spar, 386, 651, 218, 48, spar ? "陪练攻击  开    B" : "陪练攻击  关    B",
                   spar ? mint : navy, spar ? ink : cream, 18);
            button(Pause, 617, 651, 120, 48, "暂停   P", navy, cream, 18);
            button(Back, 752, 651, 143, 48, "换英雄", navy, cream, 18);
        }
        box(top, 22, 22, 318, 88, ink, .93f);
        text("A  D    移动        W    跳跃", 181, 83, 19, cream);
        text("S    蹲下        S + W    下落", 181, 48, 18, ice);
        for (int k = 0; k < 5; k++) {
            float x = 354 + 181 * k;
            auto &s = rules.heroes[mine.id].skills[k];
            int cd = std::max(0, mine.ready[k] - frame);
            buttonsUI.push_back({Rect(x, 22, 171, 88), Use + k});
            box(top, x, 22, 171, 88, ink, .96f);
            int col = cd ? navy : colors[mine.id];
            box(top, x + 8, 65, 155, 37, col);
            text(string(1, buttons[4 + k]) + (cd ? "     " + to_string((cd + 59) / 60) + " s" : ""), x + 85,
                 84, 21, cd ? ice : ink);
            text(s.name, x + 85, 46, 17, cd ? ice : cream);
            if (cd)
                rect(top, x + 10, 23, 151.f * (1 - float(cd) / std::max(1, s.cd)), 3, sun);
        }
        if (mine.state == Out)
            text("已淘汰  ·  观战中", 640, 590, 23, ink);
    }
    void overlay() {
        rect(top, 0, 0, 1280, 720, ink, .43f);
        box(top, 300, 181, 680, 355, ink);
        if (page == Error) {
            text("连接中断", 640, 448, 36, sun);
            text(notice, 640, 373, 23, cream);
        } else if (paused) {
            text("练习暂停", 640, 448, 38, sun);
            text("按 Esc 继续", 640, 371, 23, cream);
        } else {
            int win = Combat::winner(players());
            text(win < 0 ? "平局" : win == players()[slot()].team ? "胜利！" : "惜败", 640, 455, 48, sun);
            int left[2]{};
            for (auto &p : players())
                left[p.team] += p.lives();
            text("蓝队余命   " + to_string(left[0]) + "     /     " + to_string(left[1]) + "   红队余命", 640,
                 364, 25, cream);
        }
        button(Back, 348, 238, 271, 61, paused ? "返回选角   H" : "返回选角", navy, cream);
        button(paused ? Pause : Again, 652, 238, 276, 61,
               paused          ? "继续练习"
               : page == Error ? "重新连接"
                               : "再来一局",
               sun, ink);
    }
    void drawPage() {
        // Retain geometry, labels and hit targets on pages with no UI changes.
        if (page == drawnPage && paused == drawnPaused) {
            if (page == Result || page == Error || (page == Play && paused))
                return;
            if (page == Select && selected == drawnHero && room == drawnRoom && skill == drawnSkill)
                return selectCats();
        }
        drawnPage = page;
        drawnPaused = paused;
        drawnHero = selected;
        drawnRoom = room;
        drawnSkill = skill;
        base->clear();
        top->clear();
        if (page != Play || paused)
            effects.reset(0, 0);
        for (auto &trail : ghosts)
            for (auto &s : trail)
                s.hide();
        nextLabel = 0;
        buttonsUI.clear();
        for (auto &s : cats)
            s.hide();
        ledges->setVisible(false);
        background->setPosition(640, 360);
        if (page == Select) {
            selectScreen();
            selectCats();
        } else if (page == Wait)
            waiting();
        else if (page == Play && !paused)
            play();
        else
            overlay();
        for (size_t i = nextLabel; i < labels.size(); i++)
            labels[i]->setVisible(false);
    }

  public:
    bool init() override {
        if (!Scene::init())
            return false;
        constexpr char config[] =
#include "rules.inc"
            ;
        constexpr char animationTable[] =
#include "clips.inc"
            ;
        if (!rules.load(config))
            return false;
        rapidjson::Document doc;
        doc.Parse(animationTable);
        if (!doc.IsArray())
            return false;
        if (!loadModels(models))
            return false;
        for (auto &raw : doc.GetArray())
            effects.add(raw["key"].GetString(),
                        Rect(raw["x"].GetInt(), raw["y"].GetInt(), raw["w"].GetInt(), raw["h"].GetInt()),
                        float(raw["scale"].GetInt()));
        background = Sprite::create("meadow.png");
        ledges = Node::create();
        if (!background || !ledges || !effects.init(this, unit))
            return false;
        auto skyBand = LayerColor::create(Color4B(66, 180, 246, 255));
        addChild(skyBand, -1);
        background->setScale(1280.f / 1040, 720.f / 586);
        addChild(background);
        addChild(ledges);
        // The atlas contains three grass variants. The top of the turf is
        // 24 pixels below each crop's top edge, independent of arena geometry.
        const Rect tiles[] = {{164, 312, 204, 72}, {420, 222, 200, 72}, {672, 312, 204, 72}};
        size_t tile = 0;
        for (const auto &p : rules.platforms) {
            const auto &src = tiles[tile++ % 3];
            auto ledge = Sprite::create("platforms.png", src);
            if (!ledge)
                return false;
            ledge->setAnchorPoint({0, 2.f / 3});
            ledge->setPosition(px(p.left), ground + float(p.height) * unit);
            ledge->setScale(float(p.right - p.left) * unit / src.size.width, 720.f / 586);
            ledges->addChild(ledge);
        }
        base = DrawNode::create();
        top = DrawNode::create();
        addChild(base, 1);
        addChild(top, 6);
        for (auto &cat : cats)
            cat.init(this, 3);
        auto kb = EventListenerKeyboard::create();
        kb->onKeyPressed = [this](Code k, Event *) { key(k, true); };
        kb->onKeyReleased = [this](Code k, Event *) { key(k, false); };
        _eventDispatcher->addEventListenerWithSceneGraphPriority(kb, this);
        auto pointer = EventListenerTouchOneByOne::create();
        pointer->onTouchBegan = [this](Touch *t, Event *) {
            for (auto b : buttonsUI)
                if (b.area.containsPoint(t->getLocation())) {
                    if (page == Play && !paused && b.action >= Use) {
                        touches[t->getID()] = 16 << (b.action - Use);
                        input();
                    } else
                        action(b.action);
                    return true;
                }
            return false;
        };
        pointer->onTouchEnded = pointer->onTouchCancelled = [this](Touch *t, Event *) {
            touches.erase(t->getID());
            input();
        };
        _eventDispatcher->addEventListenerWithSceneGraphPriority(pointer, this);
        scheduleUpdate();
        return true;
    }
    void update(float dt) override {
        elapsed += dt;
        clockTick = int(elapsed * 60);
#ifndef __EMSCRIPTEN__
        static const char *preview = std::getenv("MEADOW_PREVIEW");
        // Simulate each preview from frame one so the captured strike doesn't
        // depend on rendering speed or how long a previous PNG took to write.
        struct Shot {
            const char *name;
            int hero;
            Key key;
            int ticks;
            Key follow = None;
            bool walk = false;
            bool six = false;
        };
        static constexpr Shot shots[] = {{"select", 0, None, 0},
                                         {"practice", orange, None, 23},
                                         {"ward", blue, I, 52},
                                         {"fury", tabby, I, 13},
                                         {"slam", tabby, K, 29},
                                         {"sound", milk, U, 27},
                                         {"suction", milk, I, 26},
                                         {"cleanse", blue, U, 22},
                                         {"odor", blue, K, 60},
                                         {"dash", calico, L, 14},
                                         {"pounce", calico, I, 43},
                                         {"hiss", orange, K, 15},
                                         {"ladder", orange, U, 34},
                                         {"climb", orange, U, 149},
                                         {"quake", orange, I, 56},
                                         {"rage", tabby, U, 18},
                                         {"chew", milk, K, 48},
                                         {"strike", orange, J, 5},
                                         {"boost", orange, K, 18, J},
                                         {"stealth", calico, K, 21},
                                         {"counter", calico, U, 17, Kick},
                                         {"gold", orange, U, 217},
                                         {"walk-hiss", orange, K, 9, None, true},
                                         {"walk-dragon", orange, I, 50, None, true},
                                         {"walk-rage", tabby, U, 5, None, true},
                                         {"walk-rage-late", tabby, U, 97, None, true},
                                         {"walk-chew", milk, K, 13, None, true},
                                         {"walk-stealth", calico, K, 12, None, true},
                                         {"walk-pounce", calico, I, 43, None, true},
                                         {"walk-cleanse", blue, U, 16, None, true},
                                         {"walk-ward", blue, I, 35, None, true},
                                         {"walk-expired", tabby, U, 368, None, true},
                                         { "six-rigs",
                                           orange,
                                           K,
                                           20,
                                           None,
                                           false,
                                           true }};
        if (preview && captureStep > 0) {
            auto shot = shots[captureStep];
            selected = shot.hero;
            start(false);
            if (shot.six) {
                practice.clear();
                const int ids[] = {orange, tabby, milk, calico, blue, tabby};
                for (int i = 0; i < 6; ++i)
                    practice.push_back(sim.actor(40 + i * 80, i >= 3, ids[i], 3));
            }
            if (shot.key == J || shot.follow != None)
                practice[1].x = practice[0].x + 43;
            for (int n = 0; n < shot.ticks; ++n) {
                Inputs input{};
                if (n == 0 && shot.key != None)
                    input[0] = 16 << shot.key;
                if (n == 0 && shot.six)
                    input = {16 << K, 16 << U, 16 << K, 16 << U, 16 << I, 16 << I};
                if (n == 13 && shot.follow == J)
                    input[0] = 16 << J;
                if (n == 1 && shot.follow == Kick)
                    input[1] = 16 << J;
                if (shot.walk && n > 0 && n >= shot.ticks - 8)
                    input[0] |= 4; // Walk left out of the cast or its lingering effect.
                sim.step(practice, input, ++frame);
            }
            dt = 0;
        }
#endif
        if (online && (page == Wait || page == Play)) {
            online->tick(controls);
            frame = online->frame;
            if (online->phase == Online::Failed) {
                notice = online->error;
                page = Error;
            }
            if (online->phase == Online::Playing)
                page = Play;
            if (online->phase == Online::Finished)
                page = Result;
        } else if (page == Play && !paused) {
            acc += std::min(dt, .1f);
            while (acc >= 1. / 60) {
                acc -= 1. / 60;
                frame++;
                int ai = spar ? sim.bot(practice, frame, target) : 0;
                sim.step(practice, {controls.read(), ai}, frame);
                if (practice.front().finished) {
                    page = Result;
                    break;
                }
            }
        }
        drawPage();
#ifndef __EMSCRIPTEN__
        // Optional rendered smoke test, run by tools/preview.ps1.
        if (preview && captureStep >= 0 && clockTick > 20) {
            const int step = captureStep;
            if (step > 0) {
                for (size_t i = 0; i < practice.size(); ++i) {
                    if (!cats[i].checkPose(practice[i], rules, frame, i == 0 && shots[step].walk)) {
                        Director::getInstance()->end();
                        return;
                    }
                }
            }
            captureStep = -1;
            utils::captureScreen(
                [this, step](bool ok, std::string_view) {
                    if (step + 1 == std::size(shots) || !ok) {
                        Director::getInstance()->end();
                        return;
                    }
                    captureStep = step + 1;
                },
                string(preview) + "/" + shots[step].name + ".png");
        }
#endif
    }
};
class Game final : public Application {
  public:
    void initGfxContextAttrs() override {
        GfxContextAttrs graphics = {8, 8, 8, 8, 24, 8, 0};
        RenderView::setGfxContextAttrs(graphics);
    }
    bool applicationDidFinishLaunching() override {
        auto d = Director::getInstance();
        auto view = RenderViewImpl::createWithRect(gameTitle, Rect(0, 0, 1280, 720));
        if (!view)
            return false;
        d->setRenderView(view);
        view->setDesignResolutionSize(1280, 720, ResolutionPolicy::SHOW_ALL);
        d->setAnimationInterval(1.f / 60);
        d->setStatsDisplay(false);
        auto scene = utils::createInstance<Arena>();
        if (!scene)
            return false;
        d->runWithScene(scene);
        return true;
    }
    void applicationDidEnterBackground() override { Director::getInstance()->stopAnimation(); }
    void applicationWillEnterForeground() override { Director::getInstance()->startAnimation(); }
    void applicationWillQuit() override {}
};
} // namespace
#ifdef __EMSCRIPTEN__
static std::unique_ptr<Game> app;
void axmol_wasm_app_exit() { app.reset(); }
int main() {
    app = std::make_unique<Game>();
    return app->run();
}
#else
int WINAPI WinMain(HINSTANCE, HINSTANCE, LPSTR, int) {
    wchar_t path[32768]{};
    if (!GetModuleFileNameW(nullptr, path, 32768))
        return 1;
    std::filesystem::current_path(std::filesystem::path(path).parent_path());
    Game game;
    return game.run();
}
#endif
