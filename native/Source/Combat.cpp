#include "Combat.h"
#include <rapidjson/document.h>
namespace meadow {
bool Rules::load(const std::string &json) {
    rapidjson::Document doc;
    if (doc.Parse(json.c_str()).HasParseError() || !doc.IsObject() || !doc.HasMember("heroes") ||
        !doc["heroes"].IsArray() || doc["heroes"].Size() != 5)
        return false;
    for (auto &raw : doc["heroes"].GetArray()) {
        int id = raw["heroType"].GetInt();
        if (id < 1 || id > 5)
            return false;
        auto &h = heroes[id];
        h.name = raw["name"].GetString();
        h.role = raw["role"].GetString();
        auto &a = raw["stats"];
        h.hp = a["hp"].GetDouble();
        h.attack = a["attack"].GetDouble();
        h.moveSpeed = a["moveSpeed"].GetDouble();
        h.crouchSpeed = a["crouchSpeed"].GetDouble();
        h.jumpSpeed = a["jumpSpeed"].GetDouble();
        h.respawn = a["respawn"].GetInt();
        h.protection = a["respawnProtection"].GetInt();
        h.crouchFps = raw["animations"]["crouch"]["fps"].GetDouble();
        h.walkFps = raw["animations"]["walk"]["fps"].GetFloat();
        h.idleFps = raw["animations"]["idle"]["fps"].GetFloat();
        for (int k = 0; k < 5; k++) {
            char key[] = {buttons[k + 4], 0};
            auto &obj = raw["skills"][key];
            auto &s = h.skills[k];
            s.name = obj["name"].GetString();
            s.tip = obj["tip"].GetString();
            s.sound = obj.HasMember("sound") ? obj["sound"].GetString() : "";
            s.soundAfterWindup = obj.HasMember("soundAfterWindup") && obj["soundAfterWindup"].GetBool();
#define READ(field)                                                                                          \
    if (obj.HasMember(#field))                                                                               \
    s.field = static_cast<decltype(s.field)>(obj[#field].GetDouble())
            READ(wind);
            READ(recovery);
            READ(cd);
            READ(stun);
            READ(duration);
            READ(interval);
            READ(dash);
            READ(backStun);
            READ(kicks);
            READ(immunity);
            READ(comboWindow);
            READ(damage);
            READ(range);
            READ(distance);
            READ(healthMultiplier);
            READ(heal);
            READ(sizeMultiplier);
            READ(speedMultiplier);
            READ(jumpMultiplier);
            READ(thirdDamage);
            READ(attackMultiplier);
            READ(frontDamage);
            READ(backDamage);
            READ(damageMultiplier);
#undef READ
        }
    }
    platforms.clear();
    for (auto &p : doc["platforms"].GetArray())
        platforms.push_back({p["left"].GetDouble(), p["right"].GetDouble(), p["height"].GetDouble()});
    for (int i = 1; i <= 3; i++)
        lives[i] = doc["practiceLives"][std::to_string(i).c_str()].GetInt();
    return true;
}
double Rules::floor(double x, double y) const {
    double top = 0;
    for (auto &p : platforms)
        if (x >= p.left && x <= p.right && y >= p.height)
            top = std::max(top, p.height);
    return top;
}
static int dir(int mask) { return !!(mask & 8) - !!(mask & 4); }
static int toward(const Player &p, double x) { return x == p.x ? p.face : x > p.x ? 1 : -1; }
static double sq(double x) { return x * x; }
static bool inside(const Zone &z, const Player &q) {
    return z.end && sq(z.x - q.x) + sq(z.y - q.y) <= sq(z.r);
}
static bool covered(const Team &a, const Player &q) {
    for (auto &p : a)
        if (p.team == q.team && inside(p.ward, q))
            return true;
    return false;
}
void Player::control(State s, int end, int owner) {
    state = s;
    until = end;
    source = owner;
    walking = crouch = false;
    buffer = 0;
    if (s != Stun) {
        cast = {};
        ward = {};
        vy = 0;
    }
}
void Player::heal(double percent, int f) {
    if (hp && hp < maxHP) {
        hp = std::min(maxHP, hp + maxHP * percent / 100);
        healAt = f;
    }
}
Player Combat::actor(double x, int team, int id, int lives) const {
    Player p;
    p.id = id;
    p.x = p.spawn = x;
    p.face = p.spawnFace = team ? -1 : 1;
    p.team = team;
    p.maxLives = lives;
    p.hp = p.maxHP = r.heroes[id].hp;
    return p;
}
double Combat::clamp(const Player &p, double x) const {
    double inset = std::clamp((size(p) - 1) * 20, 0., 240.);
    return std::clamp(x, inset, 480 - inset);
}
bool Combat::withinReach(const Player &p, const Player &q, double range) const {
    return sq(p.x - q.x) + sq(p.y - q.y) <= sq(range + (size(q) - 1) * 20);
}
bool Combat::invincible(const Player &p, int f) const {
    auto c = p.cast;
    return !p.hp || p.protection > f || p.state == Down || p.state == Rise || c.key == Kick ||
           (c.key == L && f >= c.start + r.skill(p.id, L).wind) ||
           (p.casting(orange, U) && f < c.start + r.skill(orange, U).wind) ||
           (p.casting(milk, I) && f >= c.start + r.skill(milk, I).wind);
}
void Combat::move(Player &p, int input, int f, double speed) {
    const auto &base = r.heroes[p.id];
    int d = dir(input);
    bool drop = p.platform && (input & 3) == 3 && (p.previous & 3) != 3;
    if (drop || ((input & 1) && !(p.previous & 1)))
        p.buffer = 6;
    if (!p.airborne())
        p.jumpScale = p.dragon > f ? r.skill(orange, I).jumpMultiplier : 1;
    if (p.buffer && !p.airborne()) {
        if (p.platform && (input & 2)) {
            p.y--;
            p.vy = -1.5;
        } else
            p.vy = base.jumpSpeed;
        p.buffer = 0;
    }
    if (p.buffer)
        p.buffer--;
    double from = p.y;
    p.vy -= p.vy > 0 && !(input & 1) ? .54 : .26;
    p.y += p.vy * p.jumpScale;
    p.crouch = p.vy <= 0 && (input & 2) && p.y <= r.floor(p.x, from);
    p.walking = d != 0;
    if (d)
        p.face = d;
    double factor = (p.chew > f ? r.skill(milk, K).speedMultiplier : 1) *
                    (p.dragon > f ? r.skill(orange, I).speedMultiplier : 1);
    p.x = clamp(p, p.x + d * (p.crouch ? base.crouchSpeed : base.moveSpeed) * speed * factor);
    double floor = r.floor(p.x, from);
    p.platform = 0;
    if (p.y <= floor)
        p.land(floor);
    p.crouch = !p.airborne() && (input & 2);
    p.previous = input;
}
void Combat::down(Player &p, int f) {
    p.control(Down, f + 48);
    p.land(r.floor(p.x, p.y));
    p.flight = {};
}
static void cleanup(Team &a) {
    for (auto &p : a)
        if (p.source >= 0) {
            auto &owner = a[p.source];
            if ((p.state == Lure && !owner.odor.end) || (p.state == Caught && owner.cast.key != Kick) ||
                (p.state == Pull && !owner.casting(milk, I)))
                p.release();
        }
    for (int i = 0; i < int(a.size()); i++)
        if (a[i].cast.key == Kick) {
            auto &t = a[a[i].cast.target];
            if (t.state != Caught || t.source != i)
                a[i].cast = {};
        }
}
void Combat::reset(Player &p, int f, bool dead) {
    int deaths = p.deaths;
    p = actor(p.spawn, p.team, p.id, p.maxLives);
    p.deaths = deaths;
    if (dead) {
        p.deaths++;
        p.hp = 0;
        if (p.lives())
            p.control(Dead, f + r.heroes[p.id].respawn);
        else
            p.control(Out, f);
    } else
        p.protection = f + r.heroes[p.id].protection;
}
void Combat::prepare(Player &p, int f) {
    if (p.hurt)
        p.hurt--;
    if (p.state == Out)
        return;
    if (p.state && f >= p.until) {
        switch (p.state) {
        case Dead:
            reset(p, f, false);
            break;
        case Air:
            p.x = clamp(p, p.flight.x + p.flight.dir * 60);
            p.y = p.flight.landing;
            down(p, f);
            break;
        case Down:
            p.control(Rise, f + 30);
            break;
        default:
            p.release();
        }
    }
    if (f >= p.odor.end)
        p.odor = {};
    if (f >= p.ward.end)
        p.ward = {};
    if (f >= p.cast.end)
        p.cast = {};
    if (f >= p.fx.end)
        p.fx = {};
    auto &chew = r.skill(milk, K);
    if (p.chew && f <= p.chew && (f - p.chew + chew.duration) % chew.interval == 0)
        p.heal(chew.heal, f);
}
void Combat::begin(Player &p, int input, int f) {
    if (!(input & ~15) || p.cast.key != None || !p.hp)
        return;
    for (int i = 0; i < 5; i++) {
        Key k = Key(i);
        if (!(input & (16 << i)) || f < p.ready[i] || (p.state && !(p.id == blue && k == U && p.ordinary())))
            continue;
        auto &s = r.skill(p.id, k);
        if (dir(input) && !p.state)
            p.face = dir(input);
        if (k != J)
            p.stealth = 0;
        if (k == J || (k == K && (p.id == tabby || p.id == blue)) ||
            (k == U && (p.id == milk || p.id == calico)) || (k == I && p.id != blue))
            p.protection = 0;
        if (k == J && p.id == tabby) {
            p.combo = f < p.comboEnd ? p.combo % 3 + 1 : 1;
            p.comboEnd = f + s.cd + s.comboWindow;
        }
        bool boosted = k == J && p.boost > f;
        if (boosted)
            p.boost = 0;
        p.ready[i] = f + s.cd;
        double dx = k == L || (k == I && (p.id == milk || p.id == calico)) ? s.distance * 40 * p.face : 0;
        p.cast = {k,      f, f + s.wind + std::max(1, s.recovery), p.x, p.y, r.floor(clamp(p, p.x + dx), p.y),
                  boosted};
        p.buffer = 0;
        break;
    }
}
void Combat::travel(Player &p, int input, int f) {
    p.walking = p.crouch = false;
    if (p.state == Air) {
        auto a = p.flight;
        double t = 1 - (p.until - f) / 30.;
        p.x = clamp(p, a.x + a.dir * 60 * t);
        p.y = a.y * (1 - t) + a.landing * t + 144 * t * (1 - t);
        return;
    }
    if (p.state == Lure && !p.casting(blue, U)) {
        if (p.airborne())
            move(p, 0, f);
        p.crouch = !p.airborne();
        return;
    }
    if (p.state && p.state != Stun)
        return;
    if (p.state)
        input = 0;
    auto c = p.cast;
    if (c.key == None)
        return move(p, input, f);
    int age = f - c.start;
    auto arc = [&](double t, double height) {
        p.y = c.y * (1 - t) + c.landing * t + 4 * height * t * (1 - t);
        p.platform = t == 1 ? c.landing : 0;
    };
    if (c.key == L) {
        auto &s = r.skill(p.id, L);
        p.vy = 0;
        double t = double(std::max(0, age - s.wind + 1)) / std::max(1, s.recovery);
        p.x = clamp(p, c.x + p.face * s.distance * 40 * t);
        arc(t, 5);
    } else if (p.casting(orange, I) || p.casting(orange, U) || p.casting(milk, I)) {
        auto &s = r.skill(p.id, c.key);
        p.vy = 0;
        double t = s.wind ? std::min(1., double(age) / s.wind) : 1;
        if (p.id == milk)
            p.x = clamp(p, c.x + p.face * s.distance * 40 * t);
        arc(t, p.id == milk ? 28 : 62);
    } else if (p.casting(calico, I)) {
        auto &s = r.skill(calico, I);
        p.vy = 0;
        int elapsed = age - s.wind;
        p.crouch = elapsed < 0;
        if (elapsed >= 0) {
            double t = std::min(1., (elapsed + 1.) / s.dash);
            p.x = clamp(p, c.x + p.face * s.distance * 40 * t);
            arc(t, 12);
        }
    } else if (p.casting(tabby, I))
        move(p, input & (p.face > 0 ? 8 : 4), f, r.skill(tabby, I).speedMultiplier);
    else if (p.casting(milk, U))
        move(p, input & 12, f, r.skill(milk, U).speedMultiplier);
    else {
        move(p, 0, f);
        p.crouch = p.casting(blue, K) || p.casting(blue, I);
    }
}
constexpr int launch = -1, knock = -2;
void Combat::execute(Team &a, int i, int f) {
    auto &p = a[i];
    auto c = p.cast;
    if (c.key == None)
        return;
    int count = int(a.size()), age = f - c.start;
    auto hit = [&](int j, double percent, int cc, bool melee = false) {
        double amount =
            r.heroes[p.id].attack * percent / 100 * (p.rage > f ? r.skill(tabby, U).attackMultiplier : 1);
        hits.push_back({i, j, amount, cc, melee});
    };
    if (c.key == Kick) {
        auto &s = r.skill(calico, U);
        if (age && age % s.interval == 0) {
            p.effect("kick", f, 10);
            hit(c.target, s.damage, age == s.kicks * s.interval ? launch : 0);
        }
        return;
    }
    auto &s = r.skill(p.id, c.key);
    int t = age - s.wind;
    // Record the cue before a first-frame hit can end the cast.
    if (!s.sound.empty() && age == (s.soundAfterWindup ? s.wind : 0))
        p.soundAt[c.key] = f;
    if (t < 0 || c.key == L)
        return;
    if (c.key == J) {
        if (t)
            return;
        bool hidden = p.stealth > f;
        p.stealth = 0;
        p.effect("palm", f, 11);
        auto &sneak = r.skill(calico, K);
        auto &power = r.skill(orange, K);
        for (int j = 0; j < count; j++) {
            auto &q = a[j];
            if (q.team == p.team || (q.x - p.x) * p.face < 0 || !withinReach(p, q, s.range * 40 * size(p)) ||
                std::abs(q.y - p.y) > 30 * size(q))
                continue;
            bool back = hidden && (p.x - q.x) * q.face < 0;
            double damage = hidden         ? (back ? sneak.backDamage : sneak.frontDamage)
                            : c.boosted    ? power.damage
                            : p.combo == 3 ? s.thirdDamage
                                           : s.damage;
            hit(j, damage, back ? sneak.backStun : c.boosted ? power.stun : s.stun, true);
        }
        return;
    }
    auto enemy = [&](int j) {
        return a[j].team != p.team && !invincible(a[j], f) && withinReach(p, a[j], s.range * 40);
    };
    if (p.casting(tabby, I) && t % s.interval == 0) {
        p.effect("fury", f, std::min(12, s.interval), s.range * 40);
        for (int j = 0; j < count; j++)
            if (enemy(j) && (a[j].x - p.x) * p.face >= 0)
                hit(j, s.damage, s.stun, true);
    } else if (p.casting(milk, U) && t % s.interval == 0) {
        p.effect("sound", f, s.interval, s.range * 40);
        for (int j = 0; j < count; j++)
            if (enemy(j))
                hit(j, s.damage, s.stun);
    } else if (p.casting(calico, I) && t < s.dash) {
        int first = -1;
        for (int j = 0; j < count; j++)
            if (enemy(j) && (a[j].x - c.x) * p.face >= 0 && (first < 0 || (a[j].x - a[first].x) * p.face < 0))
                first = j;
        if (first >= 0) {
            hit(first, s.damage, knock, true);
            p.cast = {};
            p.land(r.floor(p.x, p.y));
            p.effect("pounce", f, 12);
        }
    } else if (!t) {
        switch (p.id) {
        case orange:
            if (c.key == K) {
                p.boost = f + s.duration;
                p.effect("hiss", f, 32);
            } else if (c.key == U) {
                double ratio = p.hp / p.maxHP;
                p.enlarged = true;
                p.maxHP = r.heroes[orange].hp * s.healthMultiplier;
                p.hp = p.maxHP * ratio;
                if (s.heal)
                    p.heal(s.heal, f);
                p.x = clamp(p, p.x);
                p.effect("gold", f, 30, 60);
            } else {
                p.dragon = f + s.duration;
                p.effect("quake", f, 24, 480);
                // The original quake also affects allies.
                for (int j = 0; j < count; j++)
                    if (j != i)
                        hit(j, s.damage, knock);
            }
            break;
        case tabby:
            if (c.key == K) {
                p.effect("slam", f, 22, s.range * 40);
                for (int j = 0; j < count; j++)
                    if (enemy(j))
                        hit(j, s.damage, launch);
            } else if (c.key == U)
                p.rage = f + s.duration;
            break;
        case milk:
            if (c.key == K)
                p.chew = f + s.duration;
            if (c.key == I) {
                p.effect("suction", f, 20, s.range * 40);
                for (int j = 0; j < count; j++)
                    if (enemy(j) && a[j].state != Air && a[j].state != Caught)
                        a[j].control(Pull, c.end, i);
            }
            break;
        case calico:
            if (c.key == K)
                p.stealth = f + s.duration;
            break;
        case blue:
            if (c.key == K)
                p.odor = {p.x, p.y, s.range * 40, f + s.duration};
            if (c.key == I)
                p.ward = {p.x, p.y, s.range * 40, c.end};
            if (c.key == U) {
                p.effect("cleanse", f, 24, s.range * 40);
                for (auto &q : a)
                    if (q.hp && q.team == p.team && withinReach(p, q, s.range * 40)) {
                        if (q.ordinary())
                            q.release();
                        q.heal(s.heal, f);
                        q.immune = f + s.immunity;
                    }
            }
            break;
        }
    }
}
void Combat::resolve(Team &a, const Hit &h, int f) {
    auto &p = a[h.from];
    auto &q = a[h.to];
    if (invincible(q, f))
        return;
    auto &counter = r.skill(calico, U);
    if (h.melee && p.hp && p.state != Caught && q.casting(calico, U) && f >= q.cast.start + counter.wind) {
        int end = f + counter.kicks * counter.interval + 1;
        q.cast = {Kick, f, end};
        q.cast.target = h.from;
        q.face = toward(q, p.x);
        p.control(Caught, end, h.to);
        return;
    }
    q.damage = covered(a, q) ? h.damage * r.skill(blue, I).damageMultiplier : h.damage;
    q.hurt = 18;
    q.stealth = 0;
    q.hp = std::max(0., q.hp - q.damage);
    if (!q.hp) {
        double x = q.x, y = q.y, amount = q.damage;
        reset(q, f, true);
        q.x = x;
        q.land(r.floor(x, y));
        q.damage = amount;
        q.hurt = 18;
        cleanup(a);
        return;
    }
    if (q.state == Air)
        return;
    if (h.cc == launch) {
        int d = toward(p, q.x);
        q.control(Air, f + 30);
        q.flight = {q.x, q.y, r.floor(clamp(q, q.x + d * 60), q.y), d};
        q.platform = 0;
    } else if (h.cc == knock)
        down(q, f);
    else if (h.cc && f >= q.immune && (!q.state || q.state == Stun))
        q.control(Stun, std::max(q.until, f + h.cc));
}
void Combat::zones(Team &a, int f) {
    for (auto &q : a) {
        if (!q.hp)
            continue;
        if (!invincible(q, f) && f >= q.immune && (!q.state || q.state == Stun)) {
            for (int i = 0; i < int(a.size()); i++)
                if (a[i].team != q.team && inside(a[i].odor, q)) {
                    q.control(Lure, a[i].odor.end, i);
                    q.face = toward(q, a[i].odor.x);
                    q.crouch = !q.airborne();
                    break;
                }
        }
        if (q.state == Caught || q.state == Pull) {
            auto &owner = a[q.source];
            int side = q.state == Pull ? toward(owner, q.x) : owner.face;
            q.x = clamp(q, owner.x + side * (q.state == Pull ? 34 : 23));
            q.face = -side;
            q.y = owner.y;
            q.vy = 0;
            q.platform = owner.platform;
        }
    }
}
int Combat::winner(const Team &a) {
    int n[2]{};
    for (auto &p : a)
        n[p.team] += p.lives();
    return n[0] == n[1] ? -1 : n[0] > n[1] ? 0 : 1;
}
void Combat::step(Team &a, const Inputs &inputs, int f) {
    if (a.empty() || a.front().finished)
        return;
    auto &ward = r.skill(blue, I);
    for (auto &p : a)
        if (p.nextHeal && f == p.nextHeal && covered(a, p))
            p.heal(ward.heal, f);
    for (auto &p : a)
        prepare(p, f);
    cleanup(a);
    for (int i = 0; i < int(a.size()); i++) {
        auto &p = a[i];
        int input = inputs[i];
        if (p.casting(blue, I) && (input & 13)) {
            p.cast = {};
            p.ward = {};
        }
        begin(p, input, f);
        travel(p, input, f);
        p.previous = input;
    }
    // Resolve simultaneous blows after all players have moved.
    hits.clear();
    for (int i = 0; i < int(a.size()); i++)
        execute(a, i, f);
    for (auto &h : hits)
        resolve(a, h, f);
    cleanup(a);
    zones(a, f);
    bool alive[2]{}, elimination = false;
    for (auto &p : a) {
        p.walkBlend = std::clamp(p.walkBlend + (p.walking && !p.airborne() ? .2 : -.2), 0., 1.);
        if (p.airborne() || p.cast.key != None || p.state)
            p.crouchTicks = 0;
        else if (p.crouch)
            p.crouchTicks++;
        else if (p.crouchTicks)
            p.crouchTicks = std::min(p.crouchTicks, int(std::ceil(240 / r.heroes[p.id].crouchFps))) - 1;
        if (!p.hp || !covered(a, p))
            p.nextHeal = 0;
        else if (p.nextHeal <= f)
            p.nextHeal = f + ward.interval;
        if (p.lives())
            alive[p.team] = true;
        if (p.state == Out && p.until == f)
            elimination = true;
    }
    if (elimination && (!alive[0] || !alive[1]))
        for (auto &p : a)
            p.finished = f;
}
int Combat::bot(const Team &a, int f, double &target) const {
    auto &p = a[0];
    auto &b = a[1];
    if (!p.hp || p.stealth > f)
        return 0;
    double dx = p.x - b.x, dy = p.y - b.y;
    if (!b.airborne()) {
        target = -1;
        double best = 1e9;
        if (p.platform > b.y)
            for (auto &ledge : r.platforms)
                if (ledge.height > b.y && ledge.height <= b.y + 60 && ledge.height <= p.platform) {
                    double x = std::clamp(b.x, ledge.left + 10, ledge.right - 10),
                           cost = std::abs(x - b.x) + std::abs(p.x - x) * .25;
                    if (cost < best) {
                        best = cost;
                        target = x;
                    }
                }
    }
    if (std::abs(dy) <= 28 && target < 0)
        return std::hypot(dx, dy) > r.skill(b.id, J).range * 40 || dx * b.face < 0 ? (dx > 0 ? 8 : 4) : 16;
    double d = (target < 0 ? p.x : target) - b.x;
    int ai = std::abs(d) > 4 ? (d > 0 ? 8 : 4) : 0;
    if (b.airborne()) {
        if (b.vy > 0)
            ai |= 1;
    } else if (!(b.previous & 1)) {
        if (target >= 0 && std::abs(d) < 56)
            ai |= 1;
        else if (dy < -24 && b.platform)
            ai |= 3;
    }
    return ai;
}
} // namespace meadow
