#import <AVFoundation/AVFoundation.h>
#import <Foundation/Foundation.h>
#import <string.h>

static dispatch_queue_t audioQueue;
static AVAudioPlayer *filePlayer;
static AVAudioEngine *pcmEngine;
static AVAudioPlayerNode *pcmPlayer;
static AVAudioFormat *pcmFormat;
static NSUInteger queuedFrames;
static NSUInteger completedFrames;
static NSUInteger generation;
static AVAudioEngine *captureEngine;
static id<NSObject> captureConfigObserver;
static bool captureDuplexMode;
static double captureDuplexRate;
static unsigned int captureDuplexChannels;

// Fixed-capacity ring buffer (5 seconds @ 16 kHz mono PCM16 = 160,000 bytes).
// Overwrites oldest complete 20 ms (640-byte) frames on overflow instead of fatally killing the call.
enum {
    VV_CAPTURE_FRAME_BYTES = 640,
    VV_CAPTURE_RING_CAP = 16000 * 2 * 5,
};

static NSLock *captureLock;
static unsigned char captureRing[VV_CAPTURE_RING_CAP];
static size_t captureHead;
static size_t captureLen;
static unsigned long long captureDroppedBytes;

static dispatch_queue_t queue(void) {
    static dispatch_once_t once;
    dispatch_once(&once, ^{ audioQueue = dispatch_queue_create("dev.vibevalley.audio", DISPATCH_QUEUE_SERIAL); });
    return audioQueue;
}

static void init_capture_lock(void) {
    static dispatch_once_t once;
    dispatch_once(&once, ^{ captureLock = [[NSLock alloc] init]; });
}

static void ring_reset(void) {
    init_capture_lock();
    [captureLock lock];
    captureHead = 0;
    captureLen = 0;
    captureDroppedBytes = 0;
    [captureLock unlock];
}

static void ring_write_locked(const unsigned char *src, size_t n) {
    if (n == 0) return;
    if (n >= VV_CAPTURE_RING_CAP) {
        size_t keep = VV_CAPTURE_RING_CAP - (VV_CAPTURE_RING_CAP % VV_CAPTURE_FRAME_BYTES);
        size_t skip = n - keep;
        captureDroppedBytes += captureLen + skip;
        memcpy(captureRing, src + skip, keep);
        captureHead = 0;
        captureLen = keep;
        return;
    }
    if (captureLen + n > VV_CAPTURE_RING_CAP) {
        size_t overflow = (captureLen + n) - VV_CAPTURE_RING_CAP;
        // Drop whole 20 ms frames so uplink frame boundaries remain aligned.
        size_t drop = ((overflow + VV_CAPTURE_FRAME_BYTES - 1) / VV_CAPTURE_FRAME_BYTES) * VV_CAPTURE_FRAME_BYTES;
        if (drop > captureLen) drop = captureLen;
        captureHead = (captureHead + drop) % VV_CAPTURE_RING_CAP;
        captureLen -= drop;
        captureDroppedBytes += drop;
    }
    size_t tail = (captureHead + captureLen) % VV_CAPTURE_RING_CAP;
    size_t first = VV_CAPTURE_RING_CAP - tail;
    if (first >= n) {
        memcpy(captureRing + tail, src, n);
    } else {
        memcpy(captureRing + tail, src, first);
        memcpy(captureRing, src + first, n - first);
    }
    captureLen += n;
}

static void failure(char *buffer, size_t capacity, NSString *message) {
    if (capacity) snprintf(buffer, capacity, "%s", message.UTF8String ?: "audio operation failed");
}

static bool ensure_mic_permission(char *error, size_t capacity) {
    AVAuthorizationStatus status = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
    if (status == AVAuthorizationStatusNotDetermined) {
        if (![[NSBundle mainBundle] objectForInfoDictionaryKey:@"NSMicrophoneUsageDescription"]) {
            failure(error, capacity, @"microphone capture requires the packaged app's usage description");
            return false;
        }
        dispatch_semaphore_t answered = dispatch_semaphore_create(0);
        [AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio completionHandler:^(BOOL granted) { dispatch_semaphore_signal(answered); }];
        if (dispatch_semaphore_wait(answered, dispatch_time(DISPATCH_TIME_NOW, 30 * NSEC_PER_SEC)) != 0) {
            failure(error, capacity, @"microphone permission was not answered");
            return false;
        }
        status = [AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio];
    }
    if (status != AVAuthorizationStatusAuthorized) {
        failure(error, capacity, @"microphone permission was denied");
        return false;
    }
    return true;
}

static void stop_pcm(void) {
    generation++;
    [filePlayer stop];
    filePlayer = nil;
    if (pcmPlayer) {
        [pcmPlayer stop];
    }
    if (pcmEngine && pcmEngine != captureEngine) {
        [pcmEngine stop];
    } else if (pcmEngine && pcmEngine == captureEngine && pcmPlayer) {
        [captureEngine detachNode:pcmPlayer];
    }
    pcmPlayer = nil;
    pcmEngine = nil;
    pcmFormat = nil;
    queuedFrames = 0;
    completedFrames = 0;
}

static void stop(void) {
    stop_pcm();
}

static void teardown_capture_locked(void) {
    if (captureConfigObserver) {
        [[NSNotificationCenter defaultCenter] removeObserver:captureConfigObserver];
        captureConfigObserver = nil;
    }
    if (captureEngine) {
        if (pcmPlayer) {
            [pcmPlayer stop];
        }
        [captureEngine.inputNode removeTapOnBus:0];
        [captureEngine stop];
        if (pcmEngine == captureEngine) {
            pcmPlayer = nil;
            pcmEngine = nil;
            pcmFormat = nil;
            queuedFrames = 0;
            completedFrames = 0;
            generation++;
        }
        captureEngine = nil;
    }
}

static bool build_capture_engine_locked(bool withDuplexPlayback, double playRate, unsigned int playChannels, char *error, size_t capacity) {
    AVAudioEngine *engine = [[AVAudioEngine alloc] init];
    AVAudioInputNode *input = engine.inputNode;
    NSError *voiceProblem = nil;
    if (![input setVoiceProcessingEnabled:YES error:&voiceProblem]) {
        failure(error, capacity, voiceProblem.localizedDescription);
        return false;
    }

    AVAudioPlayerNode *player = nil;
    AVAudioFormat *outFormat = nil;
    if (withDuplexPlayback) {
        outFormat = [[AVAudioFormat alloc] initStandardFormatWithSampleRate:playRate channels:playChannels];
        if (!outFormat) {
            failure(error, capacity, @"invalid PCM format");
            return false;
        }
        player = [[AVAudioPlayerNode alloc] init];
        // Attach playback BEFORE starting VPIO so CoreAudio builds one unified full-duplex AEC graph.
        [engine attachNode:player];
        [engine connect:player to:engine.mainMixerNode format:outFormat];
    }

    AVAudioFormat *source = [input outputFormatForBus:0];
    if (source.sampleRate <= 0 || source.channelCount == 0) {
        failure(error, capacity, @"no microphone input is available");
        return false;
    }
    // macOS VoiceProcessingIO exposes a 9-channel (or 3-channel on MacBook Pro) discrete bus;
    // AVAudioConverter silently outputs all zeros when downmixing discrete multi-channel buses to mono.
    // Extract channel 0 into a mono buffer at the hardware rate before resampling to 16 kHz.
    AVAudioFormat *monoSource = [[AVAudioFormat alloc] initStandardFormatWithSampleRate:source.sampleRate channels:1];
    AVAudioFormat *format = [[AVAudioFormat alloc] initStandardFormatWithSampleRate:16000 channels:1];
    AVAudioConverter *converter = [[AVAudioConverter alloc] initFromFormat:monoSource toFormat:format];
    if (!converter) {
        failure(error, capacity, @"microphone format conversion is unavailable");
        return false;
    }

    // Pre-allocate scratch buffers once per engine build so the real-time audio tap avoids per-callback heap churn.
    __block AVAudioFrameCount monoCap = 4096;
    __block AVAudioPCMBuffer *mono = [[AVAudioPCMBuffer alloc] initWithPCMFormat:monoSource frameCapacity:monoCap];
    __block AVAudioFrameCount outCap = (AVAudioFrameCount)ceil(monoCap * 16000.0 / source.sampleRate) + 64;
    __block AVAudioPCMBuffer *output = [[AVAudioPCMBuffer alloc] initWithPCMFormat:format frameCapacity:outCap];
    __block NSMutableData *pcmScratch = [NSMutableData dataWithLength:outCap * 2];

    [input installTapOnBus:0 bufferSize:1024 format:source block:^(AVAudioPCMBuffer *buffer, AVAudioTime *when) {
        @autoreleasepool {
            if (!buffer.floatChannelData || buffer.frameLength == 0) return;
            AVAudioFrameCount frames = buffer.frameLength;
            if (frames > monoCap) {
                monoCap = frames;
                mono = [[AVAudioPCMBuffer alloc] initWithPCMFormat:monoSource frameCapacity:monoCap];
                outCap = (AVAudioFrameCount)ceil(monoCap * 16000.0 / source.sampleRate) + 64;
                output = [[AVAudioPCMBuffer alloc] initWithPCMFormat:format frameCapacity:outCap];
                [pcmScratch setLength:outCap * 2];
            }
            mono.frameLength = frames;
            memcpy(mono.floatChannelData[0], buffer.floatChannelData[0], frames * sizeof(float));
            output.frameLength = 0;

            __block bool supplied = false;
            NSError *problem = nil;
            AVAudioConverterOutputStatus result = [converter convertToBuffer:output error:&problem withInputFromBlock:^AVAudioBuffer *(AVAudioPacketCount packets, AVAudioConverterInputStatus *inputStatus) {
                if (supplied) {
                    *inputStatus = AVAudioConverterInputStatus_NoDataNow;
                    return nil;
                }
                supplied = true;
                *inputStatus = AVAudioConverterInputStatus_HaveData;
                return mono;
            }];
            if (result == AVAudioConverterOutputStatus_Error || output.frameLength == 0) {
                return;
            }
            size_t outBytes = (size_t)output.frameLength * 2;
            if (pcmScratch.length < outBytes) {
                [pcmScratch setLength:outBytes];
            }
            unsigned char *dst = (unsigned char *)pcmScratch.mutableBytes;
            const float *samples = output.floatChannelData[0];
            for (AVAudioFrameCount i = 0; i < output.frameLength; i++) {
                float value = fmaxf(-1.0f, fminf(1.0f, samples[i]));
                int16_t sample = (int16_t)lrintf(value * 32767.0f);
                dst[i * 2] = (unsigned char)(sample & 0xff);
                dst[i * 2 + 1] = (unsigned char)(((uint16_t)sample >> 8) & 0xff);
            }
            [captureLock lock];
            ring_write_locked(dst, outBytes);
            [captureLock unlock];
        }
    }];

    NSError *problem = nil;
    if (![engine startAndReturnError:&problem]) {
        [input removeTapOnBus:0];
        failure(error, capacity, problem.localizedDescription);
        return false;
    }

    if (player) {
        [player play];
        pcmEngine = engine;
        pcmPlayer = player;
        pcmFormat = outFormat;
        queuedFrames = 0;
        completedFrames = 0;
        generation++;
    }
    captureEngine = engine;
    captureDuplexMode = withDuplexPlayback;
    captureDuplexRate = playRate;
    captureDuplexChannels = playChannels;

    // Hot-recover when the user plugs/unplugs AirPods, Bluetooth headsets, or USB microphones.
    __weak AVAudioEngine *weakEngine = engine;
    captureConfigObserver = [[NSNotificationCenter defaultCenter]
        addObserverForName:AVAudioEngineConfigurationChangeNotification
                    object:engine
                     queue:nil
                usingBlock:^(NSNotification *note) {
                    dispatch_async(queue(), ^{ @autoreleasepool {
                        AVAudioEngine *strongEngine = weakEngine;
                        if (!strongEngine || captureEngine != strongEngine) return;
                        bool duplex = captureDuplexMode;
                        double rate = captureDuplexRate;
                        unsigned int channels = captureDuplexChannels;
                        teardown_capture_locked();
                        char ignored[256];
                        build_capture_engine_locked(duplex, rate, channels, ignored, sizeof(ignored));
                    }});
                }];
    return true;
}

bool vv_audio_play(const char *path, double position, char *error, size_t capacity) {
    __block bool ok = false;
    dispatch_sync(queue(), ^{ @autoreleasepool {
        NSError *problem = nil;
        AVAudioPlayer *next = [[AVAudioPlayer alloc] initWithContentsOfURL:[NSURL fileURLWithPath:[NSString stringWithUTF8String:path]] error:&problem];
        if (!next) { failure(error, capacity, problem.localizedDescription); return; }
        if (position > next.duration) { failure(error, capacity, @"audio position exceeds duration"); return; }
        next.currentTime = position;
        if (![next prepareToPlay]) { failure(error, capacity, @"audio output is unavailable"); return; }
        stop();
        if (![next play]) { failure(error, capacity, @"audio playback could not start"); return; }
        filePlayer = next;
        ok = true;
    }});
    return ok;
}

bool vv_audio_play_data(const unsigned char *bytes, size_t length, char *error, size_t capacity) {
    __block bool ok = false;
    dispatch_sync(queue(), ^{ @autoreleasepool {
        NSData *data = [NSData dataWithBytes:bytes length:length];
        NSError *problem = nil;
        AVAudioPlayer *next = [[AVAudioPlayer alloc] initWithData:data error:&problem];
        if (!next) { failure(error, capacity, problem.localizedDescription); return; }
        if (![next prepareToPlay]) { failure(error, capacity, @"audio output is unavailable"); return; }
        stop();
        if (![next play]) { failure(error, capacity, @"audio playback could not start"); return; }
        filePlayer = next;
        ok = true;
    }});
    return ok;
}

void vv_audio_state(bool *playing, double *queued) {
    dispatch_sync(queue(), ^{
        *playing = filePlayer.isPlaying || (pcmPlayer.isPlaying && queuedFrames > 0);
        *queued = pcmEngine && !pcmEngine.isRunning && queuedFrames > 0 ? -1 : (pcmFormat ? (double)queuedFrames / pcmFormat.sampleRate : 0);
    });
}

void vv_audio_stop(void) { dispatch_sync(queue(), ^{ @autoreleasepool { stop(); } }); }

bool vv_call_audio_start(double rate, unsigned int channels, char *error, size_t capacity) {
    if (!ensure_mic_permission(error, capacity)) return false;
    __block bool ok = false;
    dispatch_sync(queue(), ^{ @autoreleasepool {
        if (captureEngine) {
            failure(error, capacity, @"microphone capture is already active");
            return;
        }
        stop_pcm();
        ring_reset();
        ok = build_capture_engine_locked(true, rate, channels, error, capacity);
    }});
    return ok;
}

bool vv_pcm_start(double rate, unsigned int channels, char *error, size_t capacity) {
    __block bool ok = false;
    dispatch_sync(queue(), ^{ @autoreleasepool {
        // Fast barge-in path: reuse the shared VPIO captureEngine + pcmPlayer when format matches.
        if (captureEngine && pcmEngine == captureEngine && pcmPlayer && pcmFormat &&
            pcmFormat.sampleRate == rate && pcmFormat.channelCount == channels) {
            generation++;
            [pcmPlayer stop];
            queuedFrames = 0;
            completedFrames = 0;
            [pcmPlayer play];
            ok = true;
            return;
        }
        stop_pcm();
        AVAudioFormat *format = [[AVAudioFormat alloc] initStandardFormatWithSampleRate:rate channels:channels];
        if (!format) { failure(error, capacity, @"invalid PCM format"); return; }
        AVAudioPlayerNode *player = [[AVAudioPlayerNode alloc] init];
        if (captureEngine) {
            // Share the active VPIO engine so macOS acoustic echo cancellation has the playback reference.
            [captureEngine attachNode:player];
            [captureEngine connect:player to:captureEngine.mainMixerNode format:format];
            if (!captureEngine.isRunning) {
                NSError *problem = nil;
                if (![captureEngine startAndReturnError:&problem]) {
                    [captureEngine detachNode:player];
                    failure(error, capacity, problem.localizedDescription);
                    return;
                }
            }
            [player play];
            pcmEngine = captureEngine;
            pcmPlayer = player;
            pcmFormat = format;
            ok = true;
            return;
        }
        AVAudioEngine *engine = [[AVAudioEngine alloc] init];
        [engine attachNode:player];
        [engine connect:player to:engine.mainMixerNode format:format];
        NSError *problem = nil;
        if (![engine startAndReturnError:&problem]) { failure(error, capacity, problem.localizedDescription); return; }
        [player play];
        pcmEngine = engine;
        pcmPlayer = player;
        pcmFormat = format;
        ok = true;
    }});
    return ok;
}

bool vv_pcm_append(const unsigned char *bytes, size_t length, char *error, size_t capacity) {
    __block bool ok = false;
    dispatch_sync(queue(), ^{ @autoreleasepool {
        if (!pcmPlayer) { failure(error, capacity, @"PCM playback has not started"); return; }
        unsigned int channels = pcmFormat.channelCount;
        if (length % (channels * 2) != 0) { failure(error, capacity, @"PCM chunk contains a partial sample frame"); return; }
        NSUInteger frames = length / (channels * 2);
        if (frames == 0) { ok = true; return; }
        // Bound pending playback to five seconds; the caller must apply backpressure.
        if (frames + queuedFrames > pcmFormat.sampleRate * 5) { failure(error, capacity, @"PCM playback queue is full"); return; }
        AVAudioPCMBuffer *buffer = [[AVAudioPCMBuffer alloc] initWithPCMFormat:pcmFormat frameCapacity:(AVAudioFrameCount)frames];
        buffer.frameLength = (AVAudioFrameCount)frames;
        for (NSUInteger frame = 0; frame < frames; frame++) {
            for (unsigned int channel = 0; channel < channels; channel++) {
                NSUInteger i = (frame * channels + channel) * 2;
                int16_t sample = (int16_t)((uint16_t)bytes[i] | ((uint16_t)bytes[i + 1] << 8));
                buffer.floatChannelData[channel][frame] = (float)sample / 32768.0f;
            }
        }
        queuedFrames += frames;
        NSUInteger current = generation;
        [pcmPlayer scheduleBuffer:buffer completionCallbackType:AVAudioPlayerNodeCompletionDataPlayedBack completionHandler:^(AVAudioPlayerNodeCompletionCallbackType type) {
            dispatch_async(queue(), ^{ if (current == generation) { queuedFrames -= frames; completedFrames += frames; } });
        }];
        ok = true;
    }});
    return ok;
}

bool vv_capture_start(char *error, size_t capacity) {
    if (!ensure_mic_permission(error, capacity)) return false;
    __block bool ok = false;
    dispatch_sync(queue(), ^{ @autoreleasepool {
        if (captureEngine) { failure(error, capacity, @"microphone capture is already active"); return; }
        ring_reset();
        ok = build_capture_engine_locked(false, 0, 0, error, capacity);
    }});
    return ok;
}

long vv_capture_read(unsigned char *bytes, size_t capacity) {
    if (!captureLock) return 0;
    [captureLock lock];
    size_t length = capacity < captureLen ? capacity : captureLen;
    // MOSS accepts complete 20 ms frames at 16 kHz.
    length -= length % VV_CAPTURE_FRAME_BYTES;
    if (length > 0) {
        size_t first = VV_CAPTURE_RING_CAP - captureHead;
        if (first >= length) {
            memcpy(bytes, captureRing + captureHead, length);
        } else {
            memcpy(bytes, captureRing + captureHead, first);
            memcpy(bytes + first, captureRing, length - first);
        }
        captureHead = (captureHead + length) % VV_CAPTURE_RING_CAP;
        captureLen -= length;
    }
    [captureLock unlock];
    return (long)length;
}

void vv_capture_stop(void) {
    dispatch_sync(queue(), ^{ @autoreleasepool {
        teardown_capture_locked();
        captureDuplexMode = false;
        ring_reset();
    }});
}

unsigned long long vv_pcm_completed(void) {
    __block unsigned long long frames = 0;
    dispatch_sync(queue(), ^{ frames = completedFrames; });
    return frames;
}
