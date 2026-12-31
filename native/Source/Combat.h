#pragma once
#include <algorithm>
#include <array>
#include <cmath>
#include <string>
#include <vector>
namespace meadow {
enum Key { J, K, L, U, I, Kick, None };
enum State { Normal, Stun, Lure, Caught, Pull, Air, Down, Rise, Dead, Out };
constexpr char buttons[] = "WSADJKLUI";
constexpr int orange = 1, tabby = 2, milk = 3, calico = 4, blue = 5;
struct Skill {
    std::string name, tip, sound;
    bool soundAfterWindup = false;
    int wind = 0, recovery = 0, cd = 0, stun = 0, duration = 0, interval = 0, dash = 0, backStun = 0,
        kicks = 0, immunity = 0, comboWindow = 0;
    double damage = 0, range = 0, distance = 0, healthMultiplier = 1, heal = 0, sizeMultiplier = 1,
           speedMultiplier = 1, jumpMultiplier = 1, thirdDamage = 0, attackMultiplier = 1, frontDamage = 0,
           backDamage = 0, damageMultiplier = 1;
};
struct Hero {
    std::string name, role;
    double hp, attack, moveSpeed, crouchSpeed, jumpSpeed, crouchFps;
    float walkFps, idleFps;
    int respawn, protection;
    Skill skills[5];
};
struct Platform {
    double left, right, height;
};
struct Rules {
    Hero heroes[6]{};
    std::vector<Platform> platforms;
    int lives[4]{};
    bool load(const std::string &json);
    double floor(double x, double y) const;
    const Skill &skill(int id, Key k) const { return heroes[id].skills[k]; }
};
struct Zone {
    double x = 0, y = 0, r = 0;
    int end = 0;
};
struct Cast {
    Key key = None;
    int start = 0, end = 0;
    double x = 0, y = 0, landing = 0;
    bool boosted = false;
    int target = -1;
};
struct Player {
    int id = 1, team = 0, face = 1, spawnFace = 1, maxLives = 3, deaths = 0;
    double spawn = 0, x = 0, y = 0, vy = 0, platform = 0, jumpScale = 1, hp = 0, maxHP = 0, damage = 0,
           walkBlend = 0;
    bool enlarged = false, walking = false, crouch = false;
    int previous = 0, buffer = 0, crouchTicks = 0, hurt = 0, healAt = -100;
    State state = Normal;
    int until = 0, source = -1, combo = 0, comboEnd = 0, protection = 0, immune = 0, rage = 0, boost = 0,
        dragon = 0, chew = 0, stealth = 0, nextHeal = 0, finished = 0;
    int ready[5]{};
    std::array<int, 5> soundAt{};
    Zone odor, ward;
    Cast cast;
    struct {
        double x = 0, y = 0, landing = 0;
        int dir = 0;
    } flight;
    struct {
        const char *type = "";
        int start = 0, end = 0;
        double x = 0, y = 0, r = 0;
        int face = 1;
    } fx;
    int lives() const { return maxLives - deaths; }
    bool airborne() const { return y > 0 && !platform; }
    bool ordinary() const { return state == Lure || state == Stun; }
    bool casting(int hero, Key k) const { return id == hero && cast.key == k; }
    void land(double h) {
        y = platform = h;
        vy = 0;
    }
    void release() {
        state = Normal;
        until = 0;
        source = -1;
        flight = {};
    }
    void control(State s, int end, int owner = -1);
    void heal(double percent, int f);
    void effect(const char *type, int f, int duration, double r = 0) {
        fx = {type, f, f + duration, x, y, r, face};
    }
};
using Team = std::vector<Player>;
using Inputs = std::array<int, 6>;
struct InputBuffer {
    int held = 0, taps = 0;
    void update(int value) {
        taps |= value & ~held & (~15 | 1);
        held = value;
    }
    int read() {
        int value = (held & 15) | taps;
        taps = 0;
        return value;
    }
};
class Combat {
    const Rules &r;
    struct Hit {
        int from, to;
        double damage;
        int cc;
        bool melee;
    };
    std::vector<Hit> hits;
    double clamp(const Player &p, double x) const;
    bool withinReach(const Player &p, const Player &q, double range) const;
    void reset(Player &p, int f, bool dead);
    void prepare(Player &p, int f);
    void begin(Player &p, int input, int f);
    void move(Player &p, int input, int f, double speed = 1);
    void travel(Player &p, int input, int f);
    void execute(Team &team, int i, int f);
    void resolve(Team &team, const Hit &hit, int f);
    void zones(Team &team, int f);
    void down(Player &p, int f);

  public:
    explicit Combat(const Rules &rules) : r(rules) {}
    Player actor(double x, int team, int id, int lives) const;
    bool invincible(const Player &p, int f) const;
    double size(const Player &p) const { return p.enlarged ? r.skill(orange, U).sizeMultiplier : 1; }
    void step(Team &team, const Inputs &inputs, int f);
    static int winner(const Team &team);
    int bot(const Team &team, int f, double &target) const;
};
} // namespace meadow
