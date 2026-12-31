#include "CatRig.h"

#include <tuple>

namespace meadow {
namespace {
using namespace ax;
constexpr int ink = 0x272039, ivory = 0xfff7df;
Color4F tint(int c) {
    return Color4F(Color4B(c >> 16, (c >> 8) & 255, c & 255, 255));
}
void oval(DrawNode *d, Vec2 o, float w, float h, int color) {
    d->drawSolidCircle(o, w, 0, 20, 1.f, h / w, tint(color));
}
void line(DrawNode *d, Vec2 a, Vec2 b, float width, int color) {
    d->drawSegment(a, b, width, tint(color));
}
Vec2 local(spine::Bone &b, float x, float y) {
    return {b.getWorldX() + b.getA() * x + b.getB() * y, b.getWorldY() + b.getC() * x + b.getD() * y};
}
// Include all pose/paint inputs that can change on a rollback of the same frame.
// Placement, facing, tint and opacity are still applied on every draw.
auto poseInputs(const Player &p) {
    return std::tie(p.id, p.x, p.y, p.vy, p.platform, p.walking, p.walkBlend, p.crouchTicks,
                    p.state, p.until, p.combo, p.cast.key, p.cast.start, p.cast.end, p.fx.type,
                    p.fx.start, p.fx.end, p.fx.x, p.chew, p.stealth, p.dragon, p.rage);
}
} // namespace

void CatRig::init(ax::Scene *scene, int z) {
    // Draw a single live pose at a time. Ghosts need less resolution.
    resolution = z == 2 ? 1 : 2;
    surface = ax::RenderTexture::create(272 * resolution, 192 * resolution);
    surface->getSprite()->setPosition(0, 0);
    surface->getSprite()->setAnchorPoint({132.f / 272, 44.f / 192});
    surface->setVisible(false);
    scene->addChild(surface, z);
    root = ax::Node::create();
    root->setScale(float(resolution));
    surface->addChild(root);
    auto layer = [&] {
        auto d = ax::DrawNode::create();
        root->addChild(d);
        return d;
    };
    auto part = [&] {
        auto s = ax::Sprite::create();
        root->addChild(s);
        return s;
    };
    back = layer();
    body = part();
    middle = layer();
    farEar = part();
    ear = part();
    head = part();
    ornament = part();
    front = layer();
}

void CatRig::attach(ax::Sprite *sprite, const char *name, spine::Bone *joint) {
    auto &part = model->parts.at(name);
    if (sprite->getTexture() != model->texture)
        sprite->setTexture(model->texture);
    sprite->setTextureRect(part.rect);
    sprite->setAnchorPoint(part.pivot);
    sprite->setScale(1 / model->density);
    sprite->setPosition(point(joint));
    sprite->setRotation(-joint->getWorldRotationX());
}

// The lower segment ends on the IK target even when a stretched leg rotates.
// Keep bent knees above the floor in prone and grooming poses.
void CatRig::leg(ax::DrawNode *d, const Player &p, const Limb &joint, bool rear, bool distant) {
    auto base = point(joint.base), knee = point(joint.lower), toe = point(joint.paw);
    const bool raised = groom && rear && distant;
    if (groom || p.state == Down || p.state == Rise)
        knee.y = std::max(knee.y, rear ? 10.f : 7.f);
    const auto *colors = model->colors;
    int coat = raised                   ? colors[2]
               : distant                ? colors[3]
               : rear && p.id == calico ? colors[2]
               : rear && p.id == milk   ? colors[1]
                                        : colors[0];
    const float thigh = (rear ? 16.f : 10.f) + (p.id == tabby    ? 3
                                                : p.id == blue   ? 2
                                                : p.id == calico ? -2
                                                                 : 0);
    const float shin = p.id == tabby ? 11 : p.id == calico ? 7 : 9;
    const float paw = p.id == tabby ? 8 : p.id == orange || p.id == calico ? 6 : 7;
    for (bool edge : {true, false}) {
        const float w = edge ? 3.6f : 0.f;
        line(d, base, knee, thigh + w, edge ? ink : coat);
        line(d, knee, toe, shin + w, edge ? ink : coat);
        if (raised)
            oval(d, toe, 8 + w / 2, 9 + w / 2, edge ? ink : 0xe3f8fa);
        else
            oval(d, toe + Vec2(2, 0), paw + w / 2, 3.7f + w / 2, edge ? ink : distant ? 0xc4b6c2 : ivory);
    }
    if (raised) {
        oval(d, toe + Vec2(0, -2.6f), 4, 3, 0xf9898f);
        for (int dx : {-4, 0, 4})
            oval(d, toe + Vec2(float(dx), dx ? 3.f : 5.f), 1.6f, 2, 0xf9898f);
        return;
    }
    if (distant)
        return;
    oval(d, base + Vec2(0, 1), thigh * .58f, thigh * .6f, coat);
    if (p.id == tabby || p.id == blue || (p.id == orange && rear)) {
        auto &b = *joint.base;
        for (float x : {3.f, 9.f})
            line(d, local(b, x, -thigh * .36f), local(b, x + 1, 0), 2.7f, colors[1]);
    }
    if (p.id == tabby && !rear) {
        auto &b = *joints.front.lower;
        line(d, local(b, 8, -4), local(b, 8, 4), 6, colors[1]);
        line(d, local(b, 9, -4), local(b, 9, 4), 2, 0xffba32);
    }
    for (float x : {3.f, 6.f})
        line(d, toe + Vec2(x, -3), toe + Vec2(x - 1, -1), 1.2f, 0xb09490);
}

void CatRig::paint(const Player &p, int f, int slot) {
    back->clear();
    middle->clear();
    front->clear();
    const auto *coat = model->colors;
    Vec2 tail[8];
    for (int i = 0; i < 7; i++)
        tail[i] = point(joints.tail[i]);
    tail[7] = local(*joints.tail[6], joints.tail[6]->getData().getLength(), 0);
    for (bool edge : {true, false}) {
        for (int i = 0; i < 7; i++) {
            constexpr float blueWidth[] = {13, 16, 18, 19, 19, 18, 16};
            int color = i % 2 ? coat[1] : coat[0];
            float width = 9;
            if (p.id == blue) {
                width = blueWidth[i];
                color = i == 6 ? coat[2] : i == 2 || i == 4 ? coat[3] : coat[0];
            } else if (p.id == calico)
                color = i < 3 ? coat[2] : i < 5 ? coat[1] : ivory;
            else if (p.id == tabby) {
                width = 13 + 6 * arch;
                if (i == 6)
                    color = coat[1];
            } else if (p.id == milk) {
                width = 11;
                color = i == 6 ? ivory : coat[1];
            }
            line(back, tail[i], tail[i + 1], width + (edge ? 3.7f : 0), edge ? ink : color);
        }
    }
    leg(back, p, joints.hindFar, true, true);
    if (!farPaw)
        leg(back, p, joints.frontFar, false, true);
    attach(body, arch > .42f ? "arch" : "body", joints.body);
    leg(middle, p, joints.hind, true, false);
    if (!striking || farPaw)
        leg(middle, p, joints.front, false, false);

    constexpr int scarves[] = {0xee3e32, 0x2353dd, 0x963ce1, 0x009b86, 0xff971a, 0xeb3678};
    const int cloth = scarves[slot];
    auto &scarf = *joints.scarf;
    auto &bell = *joints.bell;
    for (bool edge : {true, false}) {
        const int color = edge ? ink : cloth;
        line(middle, point(joints.scarf), point(joints.bell), edge ? 9 : 6, color);
        line(middle, point(joints.scarf), local(scarf, 19, 1), edge ? 11 : 8, color);
        if (p.id != orange)
            line(middle, point(joints.streamer), local(*joints.streamer, 14, 0), edge ? 9 : 6, color);
        else
            line(middle, local(scarf, 13, 0), local(scarf, 24, -3), edge ? 8 : 5, color);
    }
    auto tip = local(bell, 5, 0);
    oval(middle, tip, 5.4f, 5.4f, ink);
    oval(middle, tip, 3.8f, 3.8f, 0xffc533);
    oval(middle, tip + Vec2(1, 1), 1.3f, 1.3f, ivory);
    for (auto s : {ear, farEar, ornament})
        s->setVisible(p.id != orange);
    if (p.id != orange) {
        attach(farEar, "farEar", joints.farEar);
        attach(ear, "ear", joints.ear);
        attach(ornament, "ornament", joints.ornament);
    }
    attach(head, expression, joints.head);
    if (striking)
        leg(front, p, farPaw ? joints.frontFar : joints.front, false, farPaw);
    if (p.chew > f && !p.state && (p.cast.key == None || p.cast.key == K)) {
        float r = 4 + 10 * std::sin(((p.chew - f) % 48) * (3.14159265f / 48));
        auto o = local(*joints.head, 26 + r, 1);
        oval(front, o, r + 1, r + 1, 0xc13476);
        oval(front, o, r, r, 0xff80b9);
        oval(front, o + Vec2(-.28f * r, .49f * r), .38f * r, .19f * r, 0xffe9fd);
    }
    if (p.state == Lure && !p.airborne() && !p.casting(blue, U)) {
        for (int j = 0; j < 6; ++j) {
            float t = ((f - p.until) % 12 + 24 - j) % 12 / 12.f;
            auto dust = Vec2(40 - j * 3 - 35 * t, 14 * t * (1 - t));
            oval(front, dust, 2, 1.5f, j % 2 ? 0x754130 : 0xdc9551);
        }
    }
}

void CatRig::draw(CatModels &models, const Rules &rules, const Player &p, int f, int slot, float x, float y,
                  float zoom, int z, int opacity) {
    if (model != &models[p.id]) {
        model = &models[p.id];
        skeleton = std::make_unique<spine::Skeleton>(model->data.get());
        bindJoints();
        paintedFrame = -1;
    }
    if (paintedFrame != f || paintedSlot != slot || poseInputs(paintedPlayer) != poseInputs(p)) {
        pose(p, rules, f);
        paint(p, f, slot);
        // Subtract animated root travel before compositing so the entire climb fits.
        root->setPosition((Vec2(132, 44) - point(joints.root)) * float(resolution));
        surface->beginWithClear(0, 0, 0, 0);
        root->visit(Director::getInstance()->getRenderer(), Mat4::IDENTITY, Node::FLAGS_TRANSFORM_DIRTY);
        surface->end();
        paintedFrame = f;
        paintedSlot = slot;
        paintedPlayer = p;
    }
    Vec2 origin = point(joints.root);
    float scale = zoom * model->scale;
    surface->setPosition(x + origin.x * scale * p.face, y + origin.y * scale);
    surface->setRotation(p.state == Air ? 38.f * p.face : 0);
    surface->setScale(scale * p.face / resolution, scale / resolution);
    surface->setLocalZOrder(z);
    surface->getSprite()->setOpacity(opacity);
    surface->getSprite()->setColor(p.hurt > 13 ? Color3B(255, 153, 153) : Color3B::WHITE);
    surface->setVisible(true);
}
} // namespace meadow
