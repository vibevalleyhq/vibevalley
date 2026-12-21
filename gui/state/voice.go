package state

import (
	"context"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// VoiceSnapshot captures the client's global live voice, speech, and ASR state.
type VoiceSnapshot struct {
	Active           bool               `json:"active"`
	State            protocol.CallState `json:"state,omitempty"`
	TurnPhase        string             `json:"turnPhase,omitempty"`
	SessionID        string             `json:"sessionId,omitempty"`
	Muted            bool               `json:"muted"`
	MicSilentWarning bool               `json:"micSilentWarning,omitempty"`
	Heard            string             `json:"heard,omitempty"`
	Said             string             `json:"said,omitempty"`
	ActiveTask       string             `json:"activeTask,omitempty"`
	Reason           string             `json:"reason,omitempty"`
	SpeechActive     bool               `json:"speechActive"`
	ASRActive        bool               `json:"asrActive"`
	LastSpoken       string             `json:"lastSpoken,omitempty"`
	PlayedAudioMS    int64              `json:"playedAudioMs"`
	LastCue          string             `json:"lastCue,omitempty"`
}

// VoiceController manages mutually exclusive global voice/speech/ASR state.
type VoiceController struct {
	mu           sync.RWMutex
	snap         VoiceSnapshot
	remoteBacked bool
	lastInboxSeq int64
}

// NewVoiceController creates an idle VoiceController.
func NewVoiceController() *VoiceController {
	return &VoiceController{}
}

// Snapshot returns a value copy of the current voice state.
func (vc *VoiceController) Snapshot() VoiceSnapshot {
	if vc == nil {
		return VoiceSnapshot{}
	}
	vc.mu.RLock()
	defer vc.mu.RUnlock()
	return vc.snap
}

// StartCall enters active full-duplex call mode (mutually exclusive with standalone ASR).
func (vc *VoiceController) StartCall(sessionID string) {
	if vc == nil {
		return
	}
	vc.mu.Lock()
	vc.snap.Active = true
	vc.snap.State = protocol.CallStateLive
	vc.snap.TurnPhase = "listening"
	vc.snap.SessionID = sessionID
	vc.snap.Muted = false
	vc.snap.Reason = ""
	vc.snap.ASRActive = false
	vc.mu.Unlock()
}

// StopCall exits active call mode cleanly.
func (vc *VoiceController) StopCall() {
	if vc == nil {
		return
	}
	vc.mu.Lock()
	vc.snap.Active = false
	vc.snap.State = protocol.CallStateIdle
	vc.snap.TurnPhase = "idle"
	vc.snap.SessionID = ""
	vc.snap.Muted = false
	vc.snap.MicSilentWarning = false
	vc.snap.ActiveTask = ""
	vc.remoteBacked = false
	vc.mu.Unlock()
}

// SetMuted toggles microphone mute during an active call.
func (vc *VoiceController) SetMuted(muted bool) {
	if vc == nil {
		return
	}
	vc.mu.Lock()
	vc.snap.Muted = muted
	vc.mu.Unlock()
}

// ApplyRemoteStatus updates the controller from a typed server VoiceCallStatus payload.
func (vc *VoiceController) ApplyRemoteStatus(st protocol.VoiceCallStatus, minInboxSeq int64) bool {
	if vc == nil || st.State == "" {
		return false
	}
	vc.mu.Lock()
	defer vc.mu.Unlock()
	if minInboxSeq > vc.lastInboxSeq {
		vc.lastInboxSeq = minInboxSeq
	}
	prev := vc.snap
	vc.remoteBacked = st.State != protocol.CallStateIdle
	vc.snap.State = st.State
	vc.snap.Active = st.State == protocol.CallStateConnecting || st.State == protocol.CallStateLive
	vc.snap.TurnPhase = st.TurnPhase
	vc.snap.SessionID = st.SessionId
	vc.snap.Muted = st.Muted
	vc.snap.MicSilentWarning = st.MicSilentWarning
	vc.snap.Heard = st.Heard
	vc.snap.Said = st.Said
	vc.snap.ActiveTask = st.ActiveTask
	vc.snap.Reason = st.Reason
	if vc.snap.Active {
		vc.snap.ASRActive = false
	}
	return vc.snap != prev
}

// SyncFromInbox projects InboxSlice.VoiceCall onto VoiceController without clobbering newer RPC state or offline unit-test state.
func (vc *VoiceController) SyncFromInbox(inbox *protocol.InboxSlice) bool {
	if vc == nil || inbox == nil {
		return false
	}
	vc.mu.Lock()
	if inbox.Seq > 0 && inbox.Seq < vc.lastInboxSeq {
		vc.mu.Unlock()
		return false
	}
	if inbox.Seq == 0 && inbox.VoiceCall == nil {
		vc.mu.Unlock()
		return false
	}
	vc.mu.Unlock()
	if inbox.VoiceCall != nil {
		return vc.ApplyRemoteStatus(*inbox.VoiceCall, inbox.Seq)
	}
	vc.mu.Lock()
	defer vc.mu.Unlock()
	if inbox.Seq > vc.lastInboxSeq {
		vc.lastInboxSeq = inbox.Seq
	}
	if !vc.remoteBacked {
		return false
	}
	prev := vc.snap
	vc.remoteBacked = false
	vc.snap.Active = inbox.Call == protocol.CallStateConnecting || inbox.Call == protocol.CallStateLive
	vc.snap.State = inbox.Call
	if !vc.snap.Active {
		vc.snap.TurnPhase = "idle"
		vc.snap.SessionID = ""
		vc.snap.Muted = false
		vc.snap.MicSilentWarning = false
		vc.snap.ActiveTask = ""
	}
	vc.snap.Reason = inbox.CallReason
	return vc.snap != prev
}

// SetSpeechActive records TTS playback status.
func (vc *VoiceController) SetSpeechActive(active bool) {
	if vc == nil {
		return
	}
	vc.mu.Lock()
	vc.snap.SpeechActive = active
	vc.mu.Unlock()
}

// SetASRActive records push-to-talk dictation status.
func (vc *VoiceController) SetASRActive(active bool) {
	if vc == nil {
		return
	}
	vc.mu.Lock()
	vc.snap.ASRActive = active
	vc.mu.Unlock()
}

// Say records and dispatches a spoken utterance.
func (vc *VoiceController) Say(text string) {
	if vc == nil {
		return
	}
	vc.mu.Lock()
	vc.snap.LastSpoken = text
	vc.snap.SpeechActive = text != ""
	vc.mu.Unlock()
}

// PlayUISound triggers a named audio UI synth cue.
func (vc *VoiceController) PlayUISound(cue string) {
	if vc == nil {
		return
	}
	vc.mu.Lock()
	vc.snap.LastCue = cue
	vc.mu.Unlock()
}

// StopAllAudio halts active speech/sound playback.
func (vc *VoiceController) StopAllAudio() {
	if vc == nil {
		return
	}
	vc.mu.Lock()
	vc.snap.SpeechActive = false
	vc.mu.Unlock()
}

// VoiceTurnPhaseSummary formats a localized status badge for a MOSS Live turn phase.
func VoiceTurnPhaseSummary(snap VoiceSnapshot, isEn bool) string {
	if snap.State == protocol.CallStateConnecting {
		if isEn {
			return "Connecting…"
		}
		return "正在接通…"
	}
	if snap.ActiveTask != "" {
		if isEn {
			return "Running: " + snap.ActiveTask
		}
		return "执行中：" + snap.ActiveTask
	}
	if snap.Muted {
		if isEn {
			return "Muted"
		}
		return "已静音"
	}
	switch snap.TurnPhase {
	case "user_speaking":
		if isEn {
			return "Listening to you…"
		}
		return "你在说…"
	case "thinking":
		if isEn {
			return "Thinking…"
		}
		return "思考中…"
	case "speaking":
		if isEn {
			return "Speaking…"
		}
		return "回复中…"
	case "delegating":
		if isEn {
			return "Operating workbench…"
		}
		return "后台执行中…"
	case "paused":
		if isEn {
			return "Standby"
		}
		return "待机唤醒"
	default:
		if isEn {
			return "Listening"
		}
		return "监听中"
	}
}

// VoiceState returns a value snapshot of the active voice controller state.
func (a *App) VoiceState() VoiceSnapshot {
	if a == nil || a.Voice == nil {
		return VoiceSnapshot{}
	}
	return a.Voice.Snapshot()
}

// SyncVoiceFromInbox synchronizes App.Voice with the latest InboxSlice projection.
func (a *App) SyncVoiceFromInbox() bool {
	if a == nil || a.Voice == nil || a.Store == nil || a.Store.Inbox == nil {
		return false
	}
	inbox := a.Store.Inbox.Peek()
	return a.Voice.SyncFromInbox(&inbox)
}

// StartVoiceCall initiates a full-duplex MOSS Live voice session and syncs RPC status.
func (a *App) StartVoiceCall(contextLabel string) {
	if a == nil || a.Voice == nil {
		return
	}
	a.Voice.StartCall("voice-live")
	a.BumpChrome()
	a.SyncIsland()
	if a.Bridge == nil {
		return
	}
	status, _ := a.Bridge.Status()
	if status != bridge.ConnReady {
		return
	}
	req := protocol.VoiceCallStartInput{Context: strings.TrimSpace(contextLabel)}
	a.RunAsync("voice-call-start", func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, 20*time.Second)
		st, err := a.Bridge.Call(ctx, protocol.OpVoiceCallStart, req)
		cancel()
		a.UpdateOnMain(func() {
			if err != nil {
				a.Voice.StopCall()
				a.NotifyError("", err)
				a.BumpChrome()
				a.SyncIsland()
				return
			}
			if st.State != "" {
				var seq int64
				if a.Store != nil && a.Store.Inbox != nil {
					seq = a.Store.Inbox.Peek().Seq
				}
				a.Voice.ApplyRemoteStatus(st, seq)
				a.BumpChrome()
				a.SyncIsland()
			}
		})
	})
}

// StopVoiceCall hangs up an active MOSS Live voice session cleanly.
func (a *App) StopVoiceCall(reason string) {
	if a == nil || a.Voice == nil {
		return
	}
	a.Voice.StopCall()
	a.BumpChrome()
	a.SyncIsland()
	if a.Bridge == nil {
		return
	}
	status, _ := a.Bridge.Status()
	if status != bridge.ConnReady {
		return
	}
	req := protocol.VoiceCallStopInput{Reason: strings.TrimSpace(reason)}
	a.RunAsync("voice-call-stop", func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
		st, err := a.Bridge.Call(ctx, protocol.OpVoiceCallStop, req)
		cancel()
		a.UpdateOnMain(func() {
			if err == nil && st.State != "" {
				var seq int64
				if a.Store != nil && a.Store.Inbox != nil {
					seq = a.Store.Inbox.Peek().Seq
				}
				a.Voice.ApplyRemoteStatus(st, seq)
				a.BumpChrome()
				a.SyncIsland()
			}
		})
	})
}

// ToggleVoiceCall starts or stops a full-duplex MOSS Live session.
func (a *App) ToggleVoiceCall(contextLabel string) {
	if a == nil || a.Voice == nil {
		return
	}
	if a.Voice.Snapshot().Active {
		a.StopVoiceCall("user toggle")
	} else {
		a.StartVoiceCall(contextLabel)
	}
}

// SetVoiceMuted updates microphone mute state locally and on the live MOSS session.
func (a *App) SetVoiceMuted(muted bool) {
	if a == nil || a.Voice == nil {
		return
	}
	a.Voice.SetMuted(muted)
	a.BumpChrome()
	a.SyncIsland()
	if a.Bridge == nil {
		return
	}
	status, _ := a.Bridge.Status()
	if status != bridge.ConnReady {
		return
	}
	req := protocol.VoiceCallMuteInput{Muted: muted}
	a.RunAsync("voice-call-mute", func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
		st, err := a.Bridge.Call(ctx, protocol.OpVoiceCallMute, req)
		cancel()
		a.UpdateOnMain(func() {
			if err == nil && st.State != "" {
				var seq int64
				if a.Store != nil && a.Store.Inbox != nil {
					seq = a.Store.Inbox.Peek().Seq
				}
				a.Voice.ApplyRemoteStatus(st, seq)
				a.BumpChrome()
				a.SyncIsland()
			}
		})
	})
}

// ToggleVoiceMute toggles microphone mute when a voice call is active.
func (a *App) ToggleVoiceMute() {
	if a == nil || a.Voice == nil {
		return
	}
	snap := a.Voice.Snapshot()
	if !snap.Active {
		return
	}
	a.SetVoiceMuted(!snap.Muted)
}
