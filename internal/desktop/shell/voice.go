package shell

import (
	"sync"
)

// VoiceSnapshot captures the desktop shell's global live voice, speech, and ASR state.
type VoiceSnapshot struct {
	Active        bool   `json:"active"`
	SessionID     string `json:"sessionId,omitempty"`
	Muted         bool   `json:"muted"`
	SpeechActive  bool   `json:"speechActive"`
	ASRActive     bool   `json:"asrActive"`
	LastSpoken    string `json:"lastSpoken,omitempty"`
	PlayedAudioMS int64  `json:"playedAudioMs"`
	LastCue       string `json:"lastCue,omitempty"`
}

// VoiceController manages mutually exclusive global voice/speech/ASR state for the desktop shell.
type VoiceController struct {
	mu           sync.RWMutex
	snap         VoiceSnapshot
	onPlayCue    func(cue string)
	onStartVoice func(sessionID string)
	onStopVoice  func()
}

// NewVoiceController creates an idle VoiceController.
func NewVoiceController() *VoiceController {
	return &VoiceController{}
}

// SetHooks installs optional audio/MOSS Live hardware hooks without coupling shell to platform audio loops.
func (vc *VoiceController) SetHooks(onPlayCue func(cue string), onStart func(sessionID string), onStop func()) {
	vc.mu.Lock()
	vc.onPlayCue = onPlayCue
	vc.onStartVoice = onStart
	vc.onStopVoice = onStop
	vc.mu.Unlock()
}

// Snapshot returns a value copy of the current voice state.
func (vc *VoiceController) Snapshot() VoiceSnapshot {
	vc.mu.RLock()
	defer vc.mu.RUnlock()
	return vc.snap
}

// StartCall enters active full-duplex call mode (mutually exclusive with standalone ASR).
func (vc *VoiceController) StartCall(sessionID string) {
	vc.mu.Lock()
	vc.snap.Active = true
	vc.snap.SessionID = sessionID
	vc.snap.Muted = false
	vc.snap.ASRActive = false
	cb := vc.onStartVoice
	vc.mu.Unlock()
	if cb != nil {
		cb(sessionID)
	}
}

// StopCall exits active call mode cleanly.
func (vc *VoiceController) StopCall() {
	vc.mu.Lock()
	vc.snap.Active = false
	vc.snap.SessionID = ""
	vc.snap.Muted = false
	cb := vc.onStopVoice
	vc.mu.Unlock()
	if cb != nil {
		cb()
	}
}

// SetMuted toggles microphone mute during an active call.
func (vc *VoiceController) SetMuted(muted bool) {
	vc.mu.Lock()
	vc.snap.Muted = muted
	vc.mu.Unlock()
}

// SetSpeechActive records TTS playback status.
func (vc *VoiceController) SetSpeechActive(active bool) {
	vc.mu.Lock()
	vc.snap.SpeechActive = active
	vc.mu.Unlock()
}

// SetASRActive records push-to-talk dictation status.
func (vc *VoiceController) SetASRActive(active bool) {
	vc.mu.Lock()
	vc.snap.ASRActive = active
	vc.mu.Unlock()
}

// Say records and dispatches a spoken utterance.
func (vc *VoiceController) Say(text string) {
	vc.mu.Lock()
	vc.snap.LastSpoken = text
	vc.snap.SpeechActive = text != ""
	vc.mu.Unlock()
}

// PlayUISound triggers a named kit/audio UI synth cue.
func (vc *VoiceController) PlayUISound(cue string) {
	vc.mu.Lock()
	vc.snap.LastCue = cue
	cb := vc.onPlayCue
	vc.mu.Unlock()
	if cb != nil {
		cb(cue)
	}
}

// StopAllAudio halts active speech/sound playback.
func (vc *VoiceController) StopAllAudio() {
	vc.mu.Lock()
	vc.snap.SpeechActive = false
	vc.mu.Unlock()
}
