#pragma once
#include "Combat.h"
#include "axmol.h"
#include <spine/spine.h>
#include <map>

namespace meadow {
// SkeletonData is shared, while posing and IK always operate on a private
// Skeleton. Ghosts, other seats and previews may sample different ticks.
struct CatModel {
    struct Part {
        ax::Rect rect;
        ax::Vec2 pivot;
    };
    std::unique_ptr<spine::SkeletonData> data;
    std::map<std::string, spine::Animation *> clips;
    std::map<std::string, Part> parts;
    ax::Texture2D *texture = nullptr;
    float density, scale;
    int colors[4];
};
using CatModels = std::array<CatModel, 6>;
bool loadModels(CatModels &models);

class CatRig {
    CatModel *model = nullptr;
    std::unique_ptr<spine::Skeleton> skeleton;
    struct Limb {
        spine::Bone *base, *lower, *paw;
    };
    struct Joints {
        spine::Bone *root, *body, *hips, *shoulder, *head, *jaw, *scarf, *bell;
        spine::Bone *ear, *farEar, *ornament, *streamer, *sail;
        spine::Bone *tail[7];
        Limb hind, hindFar, front, frontFar;
    } joints{};
    int paintedFrame = -1, paintedSlot = -1;
    Player paintedPlayer;
    ax::Node *root = nullptr;
    ax::RenderTexture *surface = nullptr;
    int resolution = 2;
    ax::DrawNode *back, *middle, *front;
    ax::Sprite *body, *head, *ear, *farEar, *ornament;
    float arch = 0, strideWeight = 0;
    const char *expression = "face";
    bool striking = false, farPaw = false, groom = false;
    void bindJoints();
    static ax::Vec2 point(spine::Bone *bone);
    void apply(const char *key, float t, float weight = 1);
    void sampleAction(const Player &p, const Rules &rules, int f);
    void pose(const Player &p, const Rules &rules, int f);
    void attach(ax::Sprite *sprite, const char *name, spine::Bone *joint);
    void paint(const Player &p, int f, int slot);
    void leg(ax::DrawNode *layer, const Player &p, const Limb &joint, bool rear, bool distant);

  public:
    void init(ax::Scene *scene, int z, int pixelsPerUnit = 2);
    bool initialized() const { return surface != nullptr; }
    void hide() { if (surface) surface->setVisible(false); }
    void draw(CatModels &models, const Rules &rules, const Player &p, int f, int slot, float x, float y,
              float zoom, int z, int opacity = 255);
    ax::Vec2 pawOffset(const Player &p) const;
#ifndef __EMSCRIPTEN__
    bool checkPose(const Player &p, const Rules &rules, int f, bool walking);
#endif
};
} // namespace meadow
