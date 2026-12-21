package media

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// VoiceRuntime owns isolated single-owner slots for full-duplex MOSS Live calls,
// ASR dictation, and streamed TTS playback, along with per-instance barge-in
// speech-hold and semantic state observer hooks.
type VoiceRuntime struct {
	live   *OwnerSlot[LiveVoiceState]
	asr    *OwnerSlot[ASRState]
	speech *OwnerSlot[SpeechAudioState]

	userSayMu sync.Mutex
	userSayTx chan string

	stateObsMu sync.RWMutex
	stateObsFn func(LiveVoiceState)

	speechHoldUntilNs atomic.Int64
}

// NewVoiceRuntime constructs a completely isolated VoiceRuntime instance.
func NewVoiceRuntime() *VoiceRuntime {
	return &VoiceRuntime{
		live:   NewOwnerSlot(defaultLiveState, cloneLiveState),
		asr:    NewOwnerSlot(defaultASRState, cloneASRState),
		speech: NewOwnerSlot(defaultSpeechState, cloneSpeechState),
	}
}

// SetLiveStateObserver registers a callback notified on semantic LiveVoiceState changes
// (phase, turn phase, mute, session id, transcripts, and errors; never spammed on 20ms mic RMS ticks).
func (rt *VoiceRuntime) SetLiveStateObserver(fn func(LiveVoiceState)) {
	rt.stateObsMu.Lock()
	rt.stateObsFn = fn
	rt.stateObsMu.Unlock()
}

func (rt *VoiceRuntime) notifyLiveStateObserver() {
	rt.notifyLiveStateObserverSnap(rt.LiveState(""))
}

func (rt *VoiceRuntime) notifyLiveStateObserverSnap(snap LiveVoiceState) {
	rt.stateObsMu.RLock()
	fn := rt.stateObsFn
	rt.stateObsMu.RUnlock()
	if fn != nil {
		fn(snap)
	}
}

// ArmSpeechHold activates the barge-in input hold gate for d (defaults to DefaultSpeechHoldDuration).
// Mutating desktop input actions check WaitForSpeechHoldClear before posting OS mouse/keyboard events.
func (rt *VoiceRuntime) ArmSpeechHold(d time.Duration) {
	if d <= 0 {
		d = DefaultSpeechHoldDuration
	}
	rt.speechHoldUntilNs.Store(time.Now().Add(d).UnixNano())
}

// ClearSpeechHold immediately releases any active barge-in input hold gate.
func (rt *VoiceRuntime) ClearSpeechHold() {
	rt.speechHoldUntilNs.Store(0)
}

// IsSpeechHoldActive reports whether user barge-in speech is currently holding mutating OS inputs.
func (rt *VoiceRuntime) IsSpeechHoldActive() bool {
	until := rt.speechHoldUntilNs.Load()
	return until > 0 && time.Now().UnixNano() < until
}

// WaitForSpeechHoldClear blocks while user barge-in speech is in progress (up to the hold deadline)
// and aborts immediately if ctx is cancelled (e.g. when the user said "停！" and cancelled the delegation).
func (rt *VoiceRuntime) WaitForSpeechHoldClear(ctx context.Context) error {
	for rt.IsSpeechHoldActive() {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		timer := time.NewTimer(25 * time.Millisecond)
		if ctx != nil {
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		} else {
			<-timer.C
		}
	}
	if ctx != nil {
		return ctx.Err()
	}
	return nil
}

// Package-level default runtime shims retained solely for internal/server/voice_*.go callers
// until they migrate onto VoiceService.Runtime().
var (
	defaultRuntimeOnce sync.Once
	defaultRuntimeInst *VoiceRuntime
)

func defaultVoiceRuntime() *VoiceRuntime {
	defaultRuntimeOnce.Do(func() {
		defaultRuntimeInst = NewVoiceRuntime()
	})
	return defaultRuntimeInst
}

// SetLiveStateObserver registers an observer on the default voice runtime.
func SetLiveStateObserver(fn func(LiveVoiceState)) {
	defaultVoiceRuntime().SetLiveStateObserver(fn)
}

// IsSpeechHoldActive reports speech-hold status on the default voice runtime.
func IsSpeechHoldActive() bool {
	return defaultVoiceRuntime().IsSpeechHoldActive()
}

// WaitForSpeechHoldClear waits for speech-hold clearance on the default voice runtime.
func WaitForSpeechHoldClear(ctx context.Context) error {
	return defaultVoiceRuntime().WaitForSpeechHoldClear(ctx)
}

// LiveState returns the live voice state on the default voice runtime.
func LiveState(owner string) LiveVoiceState {
	return defaultVoiceRuntime().LiveState(owner)
}

// StartLive starts a MOSS Live call on the default voice runtime.
func StartLive(port LiveVoicePort, owner string) (LiveVoiceState, error) {
	return defaultVoiceRuntime().StartLive(port, owner)
}

// StopLive terminates the active MOSS Live call on the default voice runtime.
func StopLive(owner *string) LiveVoiceState {
	return defaultVoiceRuntime().StopLive(owner)
}

// MuteLive toggles microphone mute on the default voice runtime.
func MuteLive(owner string, muted bool) LiveVoiceState {
	return defaultVoiceRuntime().MuteLive(owner, muted)
}

// SayLive injects typed user text into the active MOSS Live call on the default voice runtime.
func SayLive(owner, text string) (LiveVoiceState, error) {
	return defaultVoiceRuntime().SayLive(owner, text)
}
