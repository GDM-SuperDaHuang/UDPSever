#include "Music.h"
#include "audio/AudioDecoder.h"
#include "audio/AudioDecoderManager.h"
#include "audio/AudioEngine.h"
#include "audio/oal_port.h"
#include "platform/FileUtils.h"
#include <memory>
#include <vector>
#ifdef __EMSCRIPTEN__
#include <emscripten.h>
#endif

namespace meadow {
namespace {
// Axmol streams large clips on a worker thread. The single-threaded Web build
// can instead loop these two short, predecoded buffers in the existing OpenAL context.
ALuint loadTrack(const char *file) {
    using namespace ax;
    auto path = FileUtils::getInstance()->fullPathForFilename(file);
    std::unique_ptr<AudioDecoder, decltype(&AudioDecoderManager::destroyDecoder)> decoder(
        AudioDecoderManager::createDecoder(path), AudioDecoderManager::destroyDecoder);
    if (!decoder || !decoder->open(path) || decoder->getSourceFormat() != AUDIO_SOURCE_FORMAT::PCM_16) {
        AXLOGE("Cannot decode music: {}", file);
        return 0;
    }
    const auto frames = decoder->getTotalFrames();
    std::vector<char> pcm(decoder->framesToBytes(frames));
    const auto count = decoder->readFixedFrames(frames, pcm.data());
    if (!count)
        return 0;
    ALuint buffer = 0;
    alGenBuffers(1, &buffer);
    auto format = decoder->getChannelCount() == 1 ? AL_FORMAT_MONO16 : AL_FORMAT_STEREO16;
    alBufferData(buffer, format, pcm.data(), decoder->framesToBytes(count), decoder->getSampleRate());
    if (alGetError() != AL_NO_ERROR) {
        AXLOGE("Cannot buffer music: {}", file);
        if (buffer)
            alDeleteBuffers(1, &buffer);
        return 0;
    }
    return buffer;
}
} // namespace

void Music::init() {
    alGenSources(1, &source);
    if (!source) {
        AXLOGE("Cannot create music source");
        return;
    }
#ifdef __EMSCRIPTEN__
    // Emscripten tries touchstart, but some browsers only grant audio playback
    // on release. Resume the shared OpenAL context while the gesture is active.
    EM_ASM({
        Module['resumeAudioOnTouch'] = () => {
            const ctx = AL.currentCtx && AL.currentCtx.audioCtx;
            if (ctx && (ctx.state === 'suspended' || ctx.state === 'interrupted'))
                ctx.resume().catch(() => {});
        };
        window.addEventListener('touchend', Module['resumeAudioOnTouch'], true);
    });
#endif
    alSourcei(source, AL_LOOPING, AL_TRUE);
    lobby = loadTrack("music/lobby/bgm.mp3");
    battle = loadTrack("music/battle/into.mp3");
}

void Music::update(bool inBattle, bool paused) {
    if (!source)
        return;
    ALuint next = inBattle ? battle : lobby;
    if (next != current) {
        alSourceStop(source);
        alSourcei(source, AL_BUFFER, next);
        // The battle recording is louder. Leave room for skill cues in both mixes.
        alSourcef(source, AL_GAIN, inBattle ? .30f : .70f);
        current = next;
        playing = false;
    }
    bool audible = current && !paused && ax::AudioEngine::isEnabled();
    if (audible == playing)
        return;
    if (audible)
        alSourcePlay(source);
    else
        alSourcePause(source);
    playing = audible;
}

#ifndef __EMSCRIPTEN__
bool Music::checkLoop(bool inBattle) const {
    // Headless render tests can run without an audio device.
    if (!alcGetCurrentContext())
        return true;
    ALint state = 0, loop = 0, buffer = 0;
    alGetSourcei(source, AL_SOURCE_STATE, &state);
    alGetSourcei(source, AL_LOOPING, &loop);
    alGetSourcei(source, AL_BUFFER, &buffer);
    return state == AL_PLAYING && loop == AL_TRUE && buffer != 0 &&
           ALuint(buffer) == (inBattle ? battle : lobby);
}
#endif

void Music::shutdown() {
    if (!source)
        return;
#ifdef __EMSCRIPTEN__
    EM_ASM({
        window.removeEventListener('touchend', Module['resumeAudioOnTouch'], true);
        delete Module['resumeAudioOnTouch'];
    });
#endif
    alDeleteSources(1, &source);
    if (lobby)
        alDeleteBuffers(1, &lobby);
    if (battle)
        alDeleteBuffers(1, &battle);
    source = lobby = battle = current = 0;
    playing = false;
}

Music::~Music() { shutdown(); }
} // namespace meadow
