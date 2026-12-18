package shell

import (
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// VoiceSnapshot captures the desktop shell's global live voice, speech, and ASR state.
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

// VoiceController manages mutually exclusive global voice/speech/ASR state for the desktop shell.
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
	vc.mu.RLock()
	defer vc.mu.RUnlock()
	return vc.snap
}

// StartCall enters active full-duplex call mode (mutually exclusive with standalone ASR).
func (vc *VoiceController) StartCall(sessionID string) {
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
	vc.mu.Lock()
	vc.snap.Muted = muted
	vc.mu.Unlock()
}

// ApplyRemoteStatus updates the controller from a typed server VoiceCallStatus payload.
func (vc *VoiceController) ApplyRemoteStatus(st protocol.VoiceCallStatus, minInboxSeq int64) bool {
	if st.State == "" {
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
	vc.mu.Unlock()
}

// StopAllAudio halts active speech/sound playback.
func (vc *VoiceController) StopAllAudio() {
	vc.mu.Lock()
	vc.snap.SpeechActive = false
	vc.mu.Unlock()
}

// SyncVoiceFromInbox synchronizes Shell.Voice with the latest InboxSlice projection.
func (s *Shell) SyncVoiceFromInbox() bool {
	if s == nil || s.Voice == nil || s.Bridge == nil {
		return false
	}
	return s.Voice.SyncFromInbox(s.Bridge.Inbox())
}

// StartVoiceCall initiates a full-duplex MOSS Live voice session and syncs RPC status.
func (s *Shell) StartVoiceCall(contextLabel string) {
	if s == nil || s.Voice == nil {
		return
	}
	s.Voice.StartCall("voice-live")
	s.BumpChrome()
	s.SyncIsland()
	if s.Bridge == nil {
		return
	}
	status, _ := s.Bridge.Status()
	if status != bridge.ConnReady {
		return
	}
	req := protocol.VoiceCallStartInput{
		Context: strings.TrimSpace(contextLabel),
	}
	s.RunServerAction("voice-call-start", 20*time.Second, protocol.EndpointVoiceCallStart.Op(), req, func(reply bridge.CallReply, err error) {
		if err != nil {
			s.Voice.StopCall()
			s.NotifyError("", err)
			s.BumpChrome()
			s.SyncIsland()
			return
		}
		if len(reply.Payload) > 0 {
			var st protocol.VoiceCallStatus
			if json.Unmarshal(reply.Payload, &st) == nil && st.State != "" {
				s.Voice.ApplyRemoteStatus(st, reply.Seq)
				s.BumpChrome()
				s.SyncIsland()
			}
		}
	})
}

// StopVoiceCall hangs up an active MOSS Live voice session cleanly.
func (s *Shell) StopVoiceCall(reason string) {
	if s == nil || s.Voice == nil {
		return
	}
	s.Voice.StopCall()
	s.BumpChrome()
	s.SyncIsland()
	if s.Bridge == nil {
		return
	}
	status, _ := s.Bridge.Status()
	if status != bridge.ConnReady {
		return
	}
	req := protocol.VoiceCallStopInput{Reason: strings.TrimSpace(reason)}
	s.RunServerAction("voice-call-stop", 5*time.Second, protocol.EndpointVoiceCallStop.Op(), req, func(reply bridge.CallReply, err error) {
		if err == nil && len(reply.Payload) > 0 {
			var st protocol.VoiceCallStatus
			if json.Unmarshal(reply.Payload, &st) == nil && st.State != "" {
				s.Voice.ApplyRemoteStatus(st, reply.Seq)
				s.BumpChrome()
				s.SyncIsland()
			}
		}
	})
}

// ToggleVoiceCall starts or stops a full-duplex MOSS Live session.
func (s *Shell) ToggleVoiceCall(contextLabel string) {
	if s == nil || s.Voice == nil {
		return
	}
	if s.Voice.Snapshot().Active {
		s.StopVoiceCall("user toggle")
	} else {
		s.StartVoiceCall(contextLabel)
	}
}

// SetVoiceMuted updates microphone mute state locally and on the live MOSS session.
func (s *Shell) SetVoiceMuted(muted bool) {
	if s == nil || s.Voice == nil {
		return
	}
	s.Voice.SetMuted(muted)
	s.BumpChrome()
	s.SyncIsland()
	if s.Bridge == nil {
		return
	}
	status, _ := s.Bridge.Status()
	if status != bridge.ConnReady {
		return
	}
	req := protocol.VoiceCallMuteInput{Muted: muted}
	s.RunServerAction("voice-call-mute", 5*time.Second, protocol.EndpointVoiceCallMute.Op(), req, func(reply bridge.CallReply, err error) {
		if err == nil && len(reply.Payload) > 0 {
			var st protocol.VoiceCallStatus
			if json.Unmarshal(reply.Payload, &st) == nil && st.State != "" {
				s.Voice.ApplyRemoteStatus(st, reply.Seq)
				s.BumpChrome()
				s.SyncIsland()
			}
		}
	})
}

// ToggleVoiceMute toggles microphone mute when a voice call is active.
func (s *Shell) ToggleVoiceMute() {
	if s == nil || s.Voice == nil {
		return
	}
	snap := s.Voice.Snapshot()
	if !snap.Active {
		return
	}
	s.SetVoiceMuted(!snap.Muted)
}

// EmergencyStopComputerAndVoiceTask trips the global hardware computer KillSwitch immediately.
func (s *Shell) EmergencyStopComputerAndVoiceTask() {
	if s == nil {
		return
	}
	s.requestComputerAction("trip")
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

func (s *Shell) renderLiveVoiceStrip(p design.Palette) {
	myui.Dynamic(func() {
		_ = s.ChromeRev.Get()
		_ = s.InboxSeq.Get()
		route := s.RouteSig.Get()
		if route == RouteInbox {
			return
		}
		snap := s.Voice.Snapshot()
		var inbox *protocol.InboxSlice
		if s.Bridge != nil {
			inbox = s.Bridge.Inbox()
		}
		inboxActive := inbox != nil && (inbox.Call == protocol.CallStateConnecting || inbox.Call == protocol.CallStateLive)
		if !snap.Active && !inboxActive {
			return
		}
		isEn := s.Locale == protocol.LocaleEn
		phaseText := VoiceTurnPhaseSummary(snap, isEn)
		subtitle := strings.TrimSpace(snap.Said)
		if snap.TurnPhase == "user_speaking" && strings.TrimSpace(snap.Heard) != "" {
			subtitle = strings.TrimSpace(snap.Heard)
		} else if subtitle == "" {
			subtitle = strings.TrimSpace(snap.Heard)
		}

		dotColor := p.Leaf
		if snap.State == protocol.CallStateConnecting || (inbox != nil && inbox.Call == protocol.CallStateConnecting) {
			dotColor = p.Wheat
		} else if snap.Muted {
			dotColor = p.Idle
		} else if snap.ActiveTask != "" || snap.TurnPhase == "delegating" {
			dotColor = p.Accent
		}

		muteLabel := locales.CommonMute()
		if snap.Muted {
			muteLabel = locales.InboxUnmute()
		}

		myui.Row().
			Label("shell-live-voice-strip").
			Style(
				style.NoShrink(true),
				style.Width(style.Percent(100)),
				style.Padding(6, 14),
				style.Gap(10),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Background(p.OkSoft),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Accent.Alpha(0.28)),
			).
			Children(func() {
				myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
					design.StatusDot(7, dotColor)
					design.Icon("call", 13, p.Ink)
					design.Tag(phaseText, design.TagToneInfo, p)
					if snap.MicSilentWarning && !snap.Muted {
						warnTxt := "未检测到麦克风声音"
						if isEn {
							warnTxt = "Microphone silent"
						}
						design.Tag(warnTxt, design.TagToneWait, p)
					}
					if subtitle != "" {
						design.Ellipsis(subtitle, design.RoleMuted, p, style.MinWidth(0))
					}
				})
				myui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					design.ActionButton(muteLabel, design.ButtonSecondary, p).
						Label("shell-voice-mute").
						OnClick(func() { s.SetVoiceMuted(!snap.Muted) })
					design.ActionButton(locales.InboxEndCall(), design.ButtonDanger, p).
						Label("shell-voice-end").
						OnClick(func() { s.StopVoiceCall("shell strip hangup") })
				})
			})
	})
}
