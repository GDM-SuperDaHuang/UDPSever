#include "CatRig.h"
#include <rapidjson/document.h>
#include <string_view>

namespace meadow {
namespace {
float clamp01(float t) {
    return std::clamp(t, 0.f, 1.f);
}
float smooth(float t) {
    t = clamp01(t);
    return t * t * (3 - 2 * t);
}
float phase(int age, int duration) {
    return clamp01(float(age) / std::max(1, duration));
}
float cycle(float t) {
    return t - std::floor(t);
}
constexpr float tau = 6.28318530718f;
} // namespace

bool loadModels(CatModels &models) {
    auto texture = ax::Director::getInstance()->getTextureCache()->addImage("skins.png");
    auto json = ax::FileUtils::getInstance()->getStringFromFile("rigs.json");
    rapidjson::Document doc;
    if (!texture || doc.Parse(json.c_str()).HasParseError() || !doc.IsArray() || doc.Size() != 5)
        return false;
    // The original rigs have bone timelines and IK but no atlas slots.
    // CatSkin paints their procedural attachments from the solved transforms.
    spine::SkeletonJson reader(static_cast<spine::Atlas *>(nullptr));
    for (const auto &raw : doc.GetArray()) {
        int id = raw["id"].GetInt();
        if (id < 1 || id > 5 || models[id].data)
            return false;
        auto &model = models[id];
        model.data.reset(reader.readSkeletonData(raw["skeleton"].GetString()));
        if (!model.data) {
            AXLOGE("Spine hero {}: {}", id, reader.getError().buffer());
            return false;
        }
        auto &animations = model.data->getAnimations();
        for (size_t i = 0; i < animations.size(); ++i)
            model.clips.emplace(animations[i]->getName().buffer(), animations[i]);
        model.texture = texture;
        model.density = raw["scale"].GetFloat();
        model.scale = raw["worldScale"].GetFloat();
        for (int i = 0; i < 4; ++i)
            model.colors[i] = raw["colors"][i].GetInt();
        const auto &parts = raw["parts"];
        for (auto part = parts.MemberBegin(); part != parts.MemberEnd(); ++part) {
            const auto &v = part->value;
            model.parts[part->name.GetString()] = {
                {v[0].GetFloat(), v[1].GetFloat(), v[2].GetFloat(), v[3].GetFloat()},
                {v[4].GetFloat(), v[5].GetFloat()}};
        }
    }
    return true;
}

// Bone addresses are stable for this skeleton only. Some accessories are hero-specific.
void CatRig::bindJoints() {
    auto find = [&](const char *name) { return skeleton->findBone(name); };
    auto limb = [&](const std::string &name) {
        return Limb{find(name.c_str()), find((name + "Lower").c_str()), find((name + "Paw").c_str())};
    };
    joints.root = find("root");
    joints.body = find("body");
    joints.hips = find("hips");
    joints.shoulder = find("shoulder");
    joints.head = find("head");
    joints.jaw = find("jaw");
    joints.scarf = find("scarf");
    joints.bell = find("bell");
    joints.ear = find("ear");
    joints.farEar = find("farEar");
    joints.ornament = find("ornament");
    joints.streamer = find("streamer");
    joints.sail = find("sail");
    for (int i = 0; i < 7; ++i)
        joints.tail[i] = find(("tail" + std::to_string(i)).c_str());
    joints.hind = limb("hind");
    joints.hindFar = limb("hindFar");
    joints.front = limb("front");
    joints.frontFar = limb("frontFar");
}

ax::Vec2 CatRig::point(spine::Bone *bone) {
    return {bone->getWorldX(), bone->getWorldY()};
}

void CatRig::apply(const char *key, float t, float weight) {
    if (weight > 0)
        model->clips.at(key)->apply(*skeleton, 0, clamp01(t), false, nullptr, clamp01(weight),
                                    spine::MixBlend_Replace, spine::MixDirection_In);
}

// The combat frame selects the pose on each normalized Spine timeline.
void CatRig::sampleAction(const Player &p, const Rules &rules, int f) {
    const auto &c = p.cast;
    const int age = f - c.start;
    const auto &h = rules.heroes[p.id];
    auto key = c.key;
    const auto &fx = p.fx;
    const int elapsed = f - fx.start;
    const std::string_view effect = fx.end > f ? fx.type : "";
    const bool free = !p.state && !p.walking && !p.crouchTicks && !p.airborne();
    if (p.state == Down || p.state == Rise) {
        const bool down = p.state == Down;
        const float t = 1 - phase(p.until - f, down ? 48 : 30);
        apply(down ? "down" : "rise", t, smooth(down ? t / .07f : (1 - t) / .16f));
        if (down || t < .34f)
            expression = "sleep";
        return;
    }
    if (p.state == Air) {
        apply("jump", 1 - phase(p.until - f, 30));
        return;
    }
    if (p.state == Lure && !p.casting(blue, U)) {
        if (p.airborne())
            apply("jump", .5f - float(p.vy / (2 * h.jumpSpeed)));
        else
            apply("dig", cycle((f - p.until) / 24.f));
        return;
    }
    if (p.state == Pull) {
        apply("stare", (f + 2) % 36 / 36.f);
        return;
    }
    if (key == Kick) {
        int interval = h.skills[U].interval;
        float t = float(age % interval) / interval;
        apply("kick", age < interval ? .34f + .66f * t : t);
        return;
    }
    if (key == None && p.airborne()) {
        apply("jump", .5f - float(p.vy / (2 * h.jumpSpeed)));
        return;
    }
    if (key == None && !free)
        return;
    if (key == None && effect == "pounce")
        return apply("recover", phase(elapsed, 11));
    if (key == None && effect == "kick")
        return apply("U", 1 - phase(elapsed, 10));
    if (key == None && effect == "cleanse" && std::abs(p.x - fx.x) < 1) {
        apply("U", .36f + .64f * phase(elapsed, fx.end - fx.start));
        groom = true;
        return;
    }
    if (key == None && effect == "quake")
        return apply("I", 1, 1 - smooth(elapsed / 10.f));
    if (key == None && effect == "hiss")
        key = K;
    if (key == None || p.casting(tabby, U) || p.casting(milk, K) || p.casting(calico, K)) {
        const int buff = std::max({p.chew, p.stealth, p.rage});
        if (buff > f && free) {
            const int since = f - buff + h.skills[p.id == tabby ? U : K].duration;
            const float start = p.id == tabby ? 0.f : .24f;
            apply(p.id == tabby ? "U" : "K", start + (1 - start) * phase(since, 28), phase(28 - since, 12));
        }
        return;
    }
    const auto &s = h.skills[key];
    int a = (c.key == None ? elapsed : age) - s.wind;
    float pre = phase(age, s.wind), post = phase(a, s.recovery - 1);
    if (key == J) {
        const char *name = p.combo == 3 ? "J3" : p.combo == 2 ? "J2" : "J";
        float t = a < 0 ? .32f * pre : .32f + .68f * post;
        striking = t < .8f;
        farPaw = striking && p.combo == 2;
        apply(name, t, 1 - clamp01(4 * post - 3));
        if (p.id == orange && t < .7f)
            expression = "focus";
    } else if (key == L) {
        apply("L", a < 0 ? .12f * pre : .12f + .88f * post);
    } else if (p.id == orange) {
        if (key == U) {
            const int intro = std::min(24, s.wind / 5);
            if (age < intro)
                apply("brace", phase(age, intro));
            else
                apply("U", phase(age - intro, s.wind - intro));
        } else if (key == I) {
            apply("I", pre);
            if (pre >= .22f)
                expression = "dragon";
        } else {
            apply("K", a < 0 ? .18f * pre : .18f + .82f * phase(a, 31));
        }
    } else if (p.id == tabby) {
        if (key == K)
            apply("K", a < 0 ? .7f * pre : .7f + .3f * post);
        else if (a < 0)
            apply("I", .86f + .14f * pre, pre);
        else {
            const int beat = a % s.interval;
            const float t = float(a % (2 * s.interval)) / (2 * s.interval);
            const bool last = a - beat + s.interval >= s.recovery;
            apply("I", t, last ? (1 - float(beat) / s.interval) / .6f : 1);
            striking = true;
            farPaw = t >= .5f;
        }
    } else if (p.id == milk) {
        if (key == U)
            apply("U", a < 0 ? .52f + .48f * pre : float(a % s.interval) / s.interval, a < 0 ? pre : 1);
        else if (a < 0)
            apply("I", pre);
        else {
            apply("stare", a % 36 / 36.f);
            expression = "stare";
        }
    } else if (p.id == calico) {
        if (key == U) {
            apply("U", std::min(phase(age, 18), phase(c.end - f, 12)));
            expression = "sleep";
        } else if (a < 0) {
            apply("I", pre);
            auto &bodyBone = *joints.body;
            bodyBone.setX(bodyBone.getX() + 3 * std::sin(f * .8f) * pre);
        } else if (a < s.dash)
            apply("pounce", phase(a, s.dash - 1));
        else
            apply("recover", phase(a - s.dash, 14));
    } else if (key == I && a >= 0) {
        apply("purr", a % 54 / 54.f);
        expression = "sleep";
    } else {
        groom = key == U;
        apply(groom ? "U" : key == K ? "K" : "I", groom ? .36f * pre : pre);
    }
}

void CatRig::pose(const Player &p, const Rules &rules, int f) {
    // Reset every channel before layering. A rollback, a held frame or a seek
    // must produce exactly the same bone matrices as an uninterrupted run.
    skeleton->setToSetupPose();
    expression = "face";
    striking = farPaw = groom = false;
    arch = 0;
    const float breath = cycle(f * rules.heroes[p.id].idleFps / 480);
    const float stride = cycle(f * rules.heroes[p.id].walkFps / 120);
    apply("idle", breath);
    strideWeight =
        p.state == Pull || p.state == Lure || p.state == Down || p.state == Rise ? 0 : float(p.walkBlend);
    apply("walk", stride, strideWeight);
    if (!p.state && p.cast.key == None) {
        float crouch =
            p.stealth > f ? 1.f : smooth(float(p.crouchTicks * rules.heroes[p.id].crouchFps / 240));
        apply("crouch", 1, crouch);
        if (crouch > 0 && strideWeight > 0) {
            spine::Bone *paws[] = {joints.hindFar.paw, joints.frontFar.paw, joints.hind.paw, joints.front.paw};
            constexpr float offsets[] = {.5f, .16f, 0, .66f};
            for (int i = 0; i < 4; ++i) {
                auto &b = *paws[i];
                float t = (stride + offsets[i]) * tau;
                b.setX(b.getX() + 2 * crouch * strideWeight * std::cos(t));
                b.setY(b.getY() + 3 * crouch * strideWeight * std::max(0.f, -std::sin(t)));
            }
        }
        if ((f + p.id * 29) % 197 < 5)
            expression = "sleep";
        else if (p.id == calico && !p.walking && std::abs(f % 180 - 35) < 5)
            expression = "wink";
    }
    sampleAction(p, rules, f);
    if (p.state == Stun || p.state == Caught) {
        auto &b = *joints.head;
        b.setRotation(b.getRotation() + 10 + 3 * std::sin(f * .7f));
    }
    if (p.dragon > f && p.state != Down && p.state != Rise)
        expression = "dragon";
    if (p.rage > f && p.state != Down && p.state != Rise && p.state != Pull && p.state != Lure) {
        int left = p.rage - f;
        arch = smooth(std::min((rules.skill(tabby, U).duration - left - 3) / 9.f, left / 10.f));
        auto lower = [&](spine::Bone *b, float value) {
            b->setY(b->getY() + value * arch);
        };
        lower(joints.sail, 24);
        lower(joints.body, 3 + std::sin(tau * breath));
        lower(joints.hips, -4);
        lower(joints.shoulder, -7);
        lower(joints.head, striking ? 3 : -7);
        joints.ear->setRotation(joints.ear->getRotation() + 24 * arch);
        joints.farEar->setRotation(joints.farEar->getRotation() - 14 * arch);
        expression = "angry";
    }
    if (joints.jaw->getRotation() < -6 && std::string_view(expression) == "face")
        expression = "open";
    skeleton->updateWorldTransform(spine::Physics_None);
    groom = groom && point(joints.hindFar.paw).y > 20;
    if (groom)
        expression = "groom";
}

ax::Vec2 CatRig::pawOffset(const Player &p) const {
    return point(p.cast.key == Kick ? joints.hind.paw : farPaw ? joints.frontFar.paw : joints.front.paw) *
           model->scale;
}

#ifndef __EMSCRIPTEN__
bool CatRig::checkPose(const Player &p, const Rules &rules, int f, bool walking) {
    auto snapshot = [&] {
        std::vector<float> transforms;
        auto &bones = skeleton->getBones();
        for (size_t i = 0; i < bones.size(); ++i) {
            auto *b = bones[i];
            transforms.insert(transforms.end(),
                              {b->getWorldX(), b->getWorldY(), b->getA(), b->getB(), b->getC(), b->getD()});
        }
        return transforms;
    };
    const auto before = snapshot();
    if (walking) {
        if (!p.walking || strideWeight <= 0)
            return false;
        const auto paw = point(joints.front.paw);
        pose(p, rules, f + 3);
        if (paw.distance(point(joints.front.paw)) <= .01f)
            return false;
    }
    // Seek through a different pose before rewinding, including all IK chains.
    auto other = p;
    other.state = Down;
    other.until = f + 40;
    pose(other, rules, f + 21);
    pose(p, rules, f);
    return before == snapshot() &&
           std::all_of(before.begin(), before.end(), [](float x) { return std::isfinite(x); });
}
#endif
} // namespace meadow
