package desktop

import (
	"strings"

	"github.com/egoist/mygo/style"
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
		if s.Store.Inbox != nil {
			_ = s.Store.Inbox.Get()
		}
		route := s.RouteSig.Get()
		if route == state.RouteInbox {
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
