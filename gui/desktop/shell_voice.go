package desktop

import (
	"strings"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// EmergencyStopComputerAndVoiceTask trips the global hardware computer KillSwitch immediately.
func (s *Shell) EmergencyStopComputerAndVoiceTask() {
	if s == nil {
		return
	}
	s.requestComputerAction("trip")
}

func (s *Shell) renderLiveVoiceStrip(p design.Palette) {
	myui.Dynamic(func() {
		_ = s.ChromeRev.Get()
		route := s.CurrentRouteReactive()
		if route == state.RouteInbox {
			return
		}
		snap := s.Voice.Snapshot()
		var inbox *protocol.InboxSlice
		if s.Store != nil && s.Store.Inbox != nil {
			v := s.Store.Inbox.Get()
			inbox = &v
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

		warnTxt := ""
		if snap.MicSilentWarning && !snap.Muted {
			warnTxt = "未检测到麦克风声音"
			if isEn {
				warnTxt = "Microphone silent"
			}
		}

		design.LiveVoiceBar(p, design.LiveVoiceBarProps{
			Label:       "shell-live-voice-strip",
			DotColor:    dotColor,
			Background:  p.OkSoft,
			BorderColor: p.Accent.Alpha(0.28),
			PhaseTag:    phaseText,
			WarningTag:  warnTxt,
			Subtitle:    subtitle,
			Actions: func() {
				design.ActionButton(muteLabel, design.ButtonSecondary, p).
					Label("shell-voice-mute").
					OnClick(func() { s.SetVoiceMuted(!snap.Muted) })
				design.ActionButton(locales.InboxEndCall(), design.ButtonDanger, p).
					Label("shell-voice-end").
					OnClick(func() { s.StopVoiceCall("shell strip hangup") })
			},
		})
	})
}
