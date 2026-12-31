#include "axmol.h"
#include "audio/AudioEngine.h"
#include "Online.h"
#include "Effects.h"
#include "Lobby.h"
#include "Music.h"
#include "SkillSounds.h"
#include "CatRig.h"
#include <rapidjson/document.h>
#include <map>
#include <cstdlib>
#include <cstdio>
#ifdef __EMSCRIPTEN__
#include <emscripten.h>
#else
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
enum Action { Pause, Back, Spar, Again, Use };
class Arena final : public Scene {
    enum Page { Menu, Wait, Play, Result, Error };
    Page page = Menu;
    int drawnPage = -1;
    bool drawnPaused = false;
    Rules rules;
    Combat sim{rules};
    Team practice;
    std::unique_ptr<Online> online;
    InputBuffer controls;
    int keyboard = 0, padMask = 0, frame = 0, clockTick = 0;
    bool spar = false, paused = false, mobile = false;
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
    Lobby lobby{rules, sim, models, effects};
    Music music;
    bool backgrounded = false;
    SkillSounds sounds;
    std::vector<Label *> labels;
    size_t nextLabel = 0;
    string notice;
    float pan = 0;
    int captureStep = 0;
    Team &players() { return online ? online->players : practice; }
    int slot() const { return online ? online->slot : 0; }
    Vec2 gamePoint(Vec2 point) const {
#ifdef __EMSCRIPTEN__
        // Axmol maps the canvas bounding box to 1280x720 with a bottom-left origin.
        // Undo the shell's clockwise rotation when the browser stays in portrait.
        if (mobile && EM_ASM_INT({ return Module['pad'].rotated(); }))
            return {(720.f - point.y) * (1280.f / 720.f), point.x * (720.f / 1280.f)};
#endif
        return point;
    }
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
    void choose(Lobby::Choice choice) {
        if (choice != Lobby::Stay)
            start(choice == Lobby::Match);
    }
    void start(bool multiplayer) {
        lobby.hide();
        int selected = lobby.hero(), room = lobby.room();
        drawnPage = -1;
        clearInput();
        AudioEngine::stopAll();
        sounds = {};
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
        keyboard = padMask = 0;
        touches.clear();
        controls = {};
    }
    void input() {
        int mask = keyboard | padMask;
        for (auto &entry : touches)
            mask |= entry.second;
        controls.update(mask);
    }
    void action(int key) {
        if (key == Back) {
            clearInput();
            AudioEngine::stopAll();
            online.reset();
            page = Menu;
            paused = false;
            lobby.showHeroes();
            pan = 0;
            return;
        }
        if (page == Play) {
            if (!online && key == Pause) {
                paused = !paused;
                if (paused)
                    AudioEngine::pauseAll();
                else
                    AudioEngine::resumeAll();
                clearInput();
            }
            if (!online && key == Spar)
                spar = !spar;
        } else if (key == Again && (page == Result || page == Error))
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
        if (page == Menu) {
            choose(lobby.key(key));
            return;
        }
        if (key == Code::KEY_ESCAPE) {
            action(page == Play && !online ? Pause : Back);
            return;
        }
        if (key == Code::KEY_RETURN || key == Code::KEY_ENTER) {
            action(paused ? Pause : Again);
            return;
        }
        if (page == Play) {
            if (ch == 'B')
                action(Spar);
            if (ch == 'P')
                action(Pause);
            if (ch == 'H' && !online && paused)
                action(Back);
        }
    }
    void waiting() {
        int selected = lobby.hero(), room = lobby.room();
        string mode = to_string(room) + "v" + to_string(room);
        rect(base, 0, 0, 1280, 720, ink, .32f);
        box(base, 205, 140, 870, 440, ink);
        box(base, 211, 151, 858, 423, cream);
        box(base, 215, 155, 850, 415, ink);
        if (online->phase == Online::Ready) {
            text(mode + "   ·   对战即将开始", 640, 510, 34, sun);
            text("VS", 640, 383, 30, cream);
            for (int i = 0; i < room * 2; i++) {
                const auto &p = players()[i];
                float x = (i < room ? 431 : 849) + (i % room - (room - 1) * .5f) * 111;
                box(base, x - 52, 328, 104, 107, i < room ? 0xa8dffc : 0xffbcb1);
                cats[i].draw(models, rules, p, clockTick, i, x, 345, 1.95f, 3);
                text(i == slot() ? "我" : "P" + to_string(i + 1), x, 458, 18, i == slot() ? sun : ice);
                text(rules.heroes[p.id].name, x, 302, 19, i == slot() ? sun : cream);
            }
            text(to_string(online->countdown), 640, 298, 32, sun);
        } else {
            box(base, 271, 279, 294, 236, 0xcaeff7);
            cats[0].draw(models, rules, sim.actor(0, 0, selected, 1), clockTick, selected - 1,
                         418, 314, 4.7f, 3);
            text("正在寻找对手", 790, 471, 37, sun);
            text(mode + "   /   " + rules.heroes[selected].name, 790, 408, 24, cream);
            text("本场需要 " + to_string(room * 2) + " 名玩家", 790, 361, 19, ice);
            for (int i = 0; i < 3; i++)
                base->drawSolidCircle({755.f + i * 35, 305.f + float(std::sin(elapsed * 5 - i) * 8)}, 8, 0,
                                      16, tint(mint));
        }
        button(Back, 507, mobile ? 178 : 188, 266, mobile ? 70 : 55, mobile ? "取消匹配" : "取消匹配    Esc", navy, cream,
               mobile ? 25 : 20);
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
                ghost.init(this, 2, 1);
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
        effects.reset(px(0), ground - pan, unit);
        healthBars.clear();
        background->setPosition(640, 360 - pan);
        ledges->setVisible(true);
        ledges->setPosition(0, -pan);
        int sample = frame;
        auto &remote = online ? online->remote(sample) : a;
        for (int i = 0; i < int(a.size()); i++) {
            const auto &p = i == me ? a[i] : remote[i];
            sounds.update(i, p, rules, [](const string &file) { AudioEngine::play2d(file); });
            fighter(p, i, i == me ? frame : sample, i == me, a[i].team == mine.team);
        }
        for (int i = 0; i < int(a.size()); i++) {
            auto &p = a[i];
            int side = p.team;
            int col = side ? red : mint;
            float x = side ? 1254.f - 156.f - (int(a.size()) - 1 - i) * 164 : 26.f + i * 164;
            box(top, x, 649, 156, 52, ink, .95f);
            text((i == me ? "我  " : "P" + to_string(i + 1) + "  ") + rules.heroes[p.id].name, x + 10, 682,
                 mobile ? 20 : 17, i == me ? sun : cream, 0);
            text("×" + to_string(p.lives()), x + 145, 682, mobile ? 21 : 18, col, 1);
            healthBar(p, x + 10, 658, 136, 7);
        }
        if (online) {
            char timer[20];
            std::snprintf(timer, sizeof timer, "%02d:%02d", online->remaining / 60, online->remaining % 60);
            box(top, 555, 645, 170, 60, ink);
            text(timer, 640, 675, 29, online->remaining <= 10 ? red : cream);
        }
        if (mine.state == Out)
            text("已淘汰  ·  观战中", 640, 590, 23, ink);
#ifdef __EMSCRIPTEN__
        if (mobile) {
            // The web controls live in CSS pixels, independently of the 16:9 arena.
            EM_ASM({
                Module['pad'].update($0, HEAP32.subarray($1 >> 2, ($1 >> 2) + 5), $2, $3, $4);
            }, frame, mine.ready, spar, mine.hp > 0 && mine.state != Out, mine.crouch && mine.platform);
            return;
        }
#endif
        if (online)
            button(Back, 1114, 591, 140, 43, "离开    Esc", navy, cream, 17);
        else if (a.size() == 2) {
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
    }
    void overlay() {
        rect(top, 0, 0, 1280, 720, ink, .43f);
        box(top, 300, 181, 680, 355, ink);
        if (page == Error) {
            text("连接中断", 640, 448, 36, sun);
            text(notice, 640, 373, 23, cream);
        } else if (paused) {
            text("练习暂停", 640, 448, 38, sun);
            text(mobile ? "点击「继续练习」返回对局" : "按 Esc 继续", 640, 371, 23, cream);
        } else {
            int win = Combat::winner(players());
            text(win < 0 ? "平局" : win == players()[slot()].team ? "胜利！" : "惜败", 640, 455, 48, sun);
            int left[2]{};
            for (auto &p : players())
                left[p.team] += p.lives();
            text("蓝队余命   " + to_string(left[0]) + "     /     " + to_string(left[1]) + "   红队余命", 640,
                 364, 25, cream);
        }
        button(Back, 348, 238, 271, mobile ? 78 : 61, paused && !mobile ? "返回选角   H" : "返回选角",
               navy, cream, mobile ? 25 : 20);
        button(paused ? Pause : Again, 652, 238, 276, mobile ? 78 : 61,
               paused          ? "继续练习"
               : page == Error ? "重新连接"
                               : "再来一局",
               sun, ink, mobile ? 25 : 20);
    }
    void drawPage() {
#ifdef __EMSCRIPTEN__
        if (mobile && (page != drawnPage || paused != drawnPaused)) {
            if (page == Play && !paused) {
                const auto &hero = rules.heroes[players()[slot()].id];
                for (int k = J; k <= I; ++k) {
                    const auto &s = hero.skills[k];
                    EM_ASM({ Module['pad'].skill($0, UTF8ToString($1), $2); }, k, s.name.c_str(), s.cd);
                }
                EM_ASM({ Module['pad'].show($0, $1, $2, $3); }, bool(online), Pause, Back, Spar);
            } else {
                EM_ASM({ Module['pad'].hide(); });
                clearInput();
            }
        }
#endif
        // Retain geometry, labels and hit targets on pages with no UI changes.
        if (page == drawnPage && paused == drawnPaused) {
            if (page == Result || page == Error || (page == Play && paused))
                return;
            if (page == Menu)
                return lobby.update(clockTick);
        }
        drawnPage = page;
        drawnPaused = paused;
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
        if (page == Menu) {
            lobby.update(clockTick);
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
    void onEnter() override {
        Scene::onEnter();
        if (AudioEngine::lazyInit())
            music.init();
    }
    void onExit() override {
        // Director may close the audio context before the scene's final release.
        music.shutdown();
        Scene::onExit();
    }
    void setBackgrounded(bool hidden) {
        backgrounded = hidden;
        music.update(page == Play, paused || backgrounded);
    }
#ifdef __EMSCRIPTEN__
    void padInput(int mask, int command) {
        if (!mobile || page != Play || paused)
            return;
        if (command == Pause || command == Back || command == Spar)
            return action(command);
        // Forward both edges immediately so InputBuffer retains taps between frames.
        padMask = mask;
        input();
    }
#endif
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
        if (AudioEngine::lazyInit())
            for (const auto &hero : rules.heroes)
                for (const auto &s : hero.skills)
                    if (!s.sound.empty())
                        AudioEngine::preload(s.sound);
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
        if (!background || !ledges || !effects.init(this))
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
#ifdef __EMSCRIPTEN__
        mobile = EM_ASM_INT({ return !!Module['pad']; });
#endif
        if (!lobby.init(this, mobile))
            return false;
        auto kb = EventListenerKeyboard::create();
        kb->onKeyPressed = [this](Code k, Event *e) {
            if (!static_cast<EventKeyboard *>(e)->isRepeat())
                key(k, true);
        };
        kb->onKeyReleased = [this](Code k, Event *) { key(k, false); };
        _eventDispatcher->addEventListenerWithSceneGraphPriority(kb, this);
        auto mouse = EventListenerMouse::create();
        mouse->onMouseMove = [this](EventMouse *e) {
            if (page == Menu)
                lobby.hover(gamePoint(e->getLocation()));
            return false;
        };
        _eventDispatcher->addEventListenerWithSceneGraphPriority(mouse, this);
        auto pointer = EventListenerTouchOneByOne::create();
        pointer->onTouchBegan = [this](Touch *t, Event *) {
            const auto point = gamePoint(t->getLocation());
            if (page == Menu)
                return lobby.press(t->getID(), point);
            if (page != drawnPage || paused != drawnPaused)
                return false;
            for (auto b : buttonsUI)
                if (b.area.containsPoint(point)) {
                    if (page == Play && !paused && b.action >= Use) {
                        touches[t->getID()] = 16 << (b.action - Use);
                        input();
                    } else
                        action(b.action);
                    return true;
                }
            return false;
        };
        pointer->onTouchMoved = [this](Touch *t, Event *) {
            if (page == Menu)
                lobby.hover(gamePoint(t->getLocation()));
        };
        pointer->onTouchEnded = [this](Touch *t, Event *) {
            if (page == Menu)
                choose(lobby.release(t->getID(), gamePoint(t->getLocation())));
            else {
                touches.erase(t->getID());
                input();
            }
        };
        pointer->onTouchCancelled = [this](Touch *t, Event *) {
            lobby.cancel();
            touches.erase(t->getID());
            input();
        };
        _eventDispatcher->addEventListenerWithSceneGraphPriority(pointer, this);
#ifdef __EMSCRIPTEN__
        for (auto event : {EVENT_COME_TO_BACKGROUND, EVENT_COME_TO_FOREGROUND}) {
            auto listener = EventListenerCustom::create(event, [this](EventCustom *e) {
                setBackgrounded(e->getEventName() == EVENT_COME_TO_BACKGROUND);
            });
            _eventDispatcher->addEventListenerWithSceneGraphPriority(listener, this);
        }
#endif
        for (const auto &event : {RenderViewImpl::EVENT_WINDOW_UNFOCUSED, string(EVENT_COME_TO_BACKGROUND)}) {
            auto listener = EventListenerCustom::create(event, [this](EventCustom *) {
                lobby.cancel();
                clearInput();
            });
            _eventDispatcher->addEventListenerWithSceneGraphPriority(listener, this);
        }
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
        static constexpr Shot shots[] = {{"title", 0, None, 0},
                                         {"guide", 0, None, 0},
                                         {"select", 0, None, 0},
                                         {"preview", 0, None, 0},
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
        if (preview && captureStep > 0 && !shots[captureStep].hero) {
            if (captureStep == 1)
                key(Code::KEY_F1, true);
            if (captureStep == 2) {
                key(Code::KEY_ESCAPE, true);
                key(Code::KEY_ENTER, true);
            }
            if (captureStep == 3) {
                key(Code::KEY_3, true);
                key(Code::KEY_R, true);
                key(Code::KEY_K, true);
            }
        }
        if (preview && captureStep > 0 && shots[captureStep].hero) {
            auto shot = shots[captureStep];
            lobby.key(Code(int(Code::KEY_1) + shot.hero - 1));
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
        music.update(page == Play, paused || backgrounded);
        drawPage();
#ifndef __EMSCRIPTEN__
        // Optional rendered smoke test, run by tools/preview.ps1.
        if (preview && captureStep >= 0 && clockTick > 20) {
            const int step = captureStep;
            if (!music.checkLoop(shots[step].hero != 0)) {
                AXLOGE("Unexpected music in preview: {}", shots[step].name);
                Director::getInstance()->end();
                return;
            }
            if (shots[step].hero) {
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
    void applicationDidEnterBackground() override {
        auto director = Director::getInstance();
        if (auto scene = static_cast<Arena *>(director->getRunningScene()))
            scene->setBackgrounded(true);
        director->stopAnimation();
    }
    void applicationWillEnterForeground() override {
        auto director = Director::getInstance();
        if (auto scene = static_cast<Arena *>(director->getRunningScene()))
            scene->setBackgrounded(false);
        director->startAnimation();
    }
    void applicationWillQuit() override {}
};
} // namespace
#ifdef __EMSCRIPTEN__
extern "C" EMSCRIPTEN_KEEPALIVE void meadow_touch(int mask, int command) {
    auto scene = static_cast<Arena *>(Director::getInstance()->getRunningScene());
    if (scene)
        scene->padInput(mask, command);
}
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
