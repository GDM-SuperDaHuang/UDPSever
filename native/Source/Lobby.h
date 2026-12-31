#pragma once
#include "CatRig.h"
#include "Effects.h"
#include "SkillSounds.h"

namespace meadow {
// The preview owns its pose and simulation state, sharing the arena's effect layers.
class Lobby {
  public:
    enum Choice { Stay, Practice, Match };
    Lobby(const Rules &rules, Combat &combat, CatModels &models, Effects &effects)
        : rules(rules), combat(combat), models(models), effects(effects) {}
    bool init(ax::Scene *scene, bool touchLayout);
    void showHeroes();
    void hide();
    void update(int tick);
    int hero() const { return selected; }
    int room() const { return size; }
    Choice key(ax::EventKeyboard::KeyCode key);
    void hover(ax::Vec2 point);
    bool press(int id, ax::Vec2 point);
    Choice release(int id, ax::Vec2 point);
    void cancel();

  private:
    enum Screen { Title, Heroes, Guide };
    enum Action { Start = 10, Help, Sound, Back, Prev, Next, Train, Battle, Room = 20, SkillKey = 30 };
    struct Target {
        ax::Rect area;
        int action;
    };
    const Rules &rules;
    Combat &combat;
    CatModels &models;
    CatRig cat;
    Effects &effects;
    Screen screen = Title;
    int selected = orange, size = 1, skill = J;
    int hot = 0, pressed = 0, pointer = -1;
    bool dirty = true, mobile = false;
    std::vector<Target> targets;
    ax::Sprite *title = nullptr, *island = nullptr, *portraits[5]{};
    ax::Node *ui = nullptr;
    ax::DrawNode *sky = nullptr, *panel = nullptr, *overlay = nullptr;
    std::vector<ax::Label *> labels;
    size_t used = 0;
    Team demo;
    SkillSounds sounds;
    int demoStart = 0, demoFrame = 0;

    int hit(ax::Vec2 point) const;
    Choice act(int action);
    void open(Screen next);
    void stopDemo();
    void preview(int tick);
    void layout();
    void titleScreen();
    void guideScreen();
    void heroScreen();
    void roster();
    void details();
    void modes();
    void label(const std::string &value, float x, float y, int font, int color,
               float anchor = .5f, bool bold = false);
    float button(int action, float x, float y, float w, float h, int color);
    void keycap(const std::string &value, float x, float y, float width, int bg, int fg);
};
} // namespace meadow
