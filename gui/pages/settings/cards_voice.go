package settings

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// --- shared helpers for voice / memory / github / skills panels (unexported, vms prefix) ---

// vmsChip renders one status chip (icon + text) with a stable test label.
func vmsChip(p design.Palette, icon, text string, tone design.TagTone, label string) {
	el := design.TagWithIcon(icon, text, tone, p)
	if label != "" {
		el.Label(label)
	}
}

// vmsBusyChip renders a "working…" chip: spinner + text on a soft water tint.
func vmsBusyChip(p design.Palette, text, label string) {
	myui.Row().
		Label(label).
		Style(
			style.Height(24),
			style.PaddingX(8),
			style.Gap(6),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.SM),
			style.Background(p.Water.Alpha(0.14)),
		).
		Children(func() {
			design.Spinner(12, p.Water)
			caption(p, text, 12, design.FontWeightRegular, p.Water)
		})
}

// vmsTextArea renders a multi-line input over a caller-owned signal.
func vmsTextArea(p design.Palette, value *myui.Signal[string], placeholder, label string, minLines, maxLines int) {
	if value == nil {
		return
	}
	ta := myui.TextAreaBase(value)
	ta.Lines(minLines, maxLines)
	if placeholder != "" {
		ta.Placeholder(placeholder)
	}
	if label != "" {
		ta.Label(label)
	}
	ta.Style(
		style.Width(style.Percent(100)),
		style.PaddingX(10),
		style.PaddingY(8),
		style.Radius(design.DefaultRadii.MD),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Hover(style.BorderColor(p.Faint)),
		style.Focused(style.BorderColor(p.Focus)),
		style.TextColor(p.Ink),
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(13),
		style.FontWeight(design.FontWeightRegular),
	)
}

// vmsControls lays out right-aligned controls of a Row (chips + buttons).
func vmsControls(body func()) {
	myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true), style.Justify(style.End)).Children(body)
}

// --- Voice ---

// MossVerifyState is the outcome of the MOSS connectivity check.
type MossVerifyState struct {
	Busy    bool   // check in flight
	Checked bool   // a result (OK or Error) is available
	OK      bool   // last check passed
	Error   string // last failure reason, shown on the problem chip
}

// VoicePanelProps configures the pure Voice settings panel.
// Drafts are caller-owned signals; the panel never allocates form state.
type VoicePanelProps struct {
	Zh bool

	// Readiness card. Features defaults to call/live/speech/transcription/speakers/voiceDesign.
	Features  []protocol.Feature
	Readiness map[protocol.Feature]protocol.Readiness
	OnFix     func(tab string, missing protocol.Missing)

	// Call verification.
	CallState    protocol.CallState // zero value is treated as idle
	CallReason   string             // reason shown when CallState is error
	CallBusy     bool
	OnVerifyCall func()

	// MOSS verification.
	Moss         MossVerifyState
	OnVerifyMoss func()

	// Bound models (read-only summary; empty means unbound).
	SpeechModel        string
	TranscriptionModel string
	Voices             []string // first few catalog voices

	// VoiceSettings form.
	PersonaDraft  *myui.Signal[string]
	GreetingDraft *myui.Signal[string]
	Defaults      protocol.VoiceSettings
	Dirty         bool
	Busy          bool
	Error         string
	Notice        string
	OnSave        func()
	OnUndo        func()
	OnReset       func() // optional: called after the drafts were reset to Defaults
}

// DefaultVoiceFeatures lists the readiness features shown on the Voice page.
func DefaultVoiceFeatures() []protocol.Feature {
	return []protocol.Feature{
		protocol.FeatureCall,
		protocol.FeatureLive,
		protocol.FeatureSpeech,
		protocol.FeatureTranscription,
		protocol.FeatureSpeakers,
		protocol.FeatureVoiceDesign,
	}
}

func vmsCallChip(p design.Palette, props VoicePanelProps) {
	zh := props.Zh
	switch props.CallState {
	case protocol.CallStateConnecting:
		vmsBusyChip(p, tr(zh, "Connecting…", "连接中…"), "voice-call-state")
	case protocol.CallStateEnding:
		vmsBusyChip(p, tr(zh, "Ending…", "挂断中…"), "voice-call-state")
	case protocol.CallStateLive:
		vmsChip(p, "check", tr(zh, "Live", "通话中"), design.TagToneOk, "voice-call-state")
	case protocol.CallStateError:
		txt := tr(zh, "Call failed", "通话失败")
		if r := strings.TrimSpace(props.CallReason); r != "" {
			txt += " · " + r
		}
		vmsChip(p, "cross", txt, design.TagToneBad, "voice-call-state")
	default:
		vmsChip(p, "audio", tr(zh, "Idle", "空闲"), design.TagToneNeutral, "voice-call-state")
	}
}

func vmsMossChip(p design.Palette, props VoicePanelProps) {
	zh := props.Zh
	switch {
	case props.Moss.Busy:
		vmsBusyChip(p, tr(zh, "Checking…", "检查中…"), "moss-checking")
	case props.Moss.Checked && props.Moss.OK:
		vmsChip(p, "check", tr(zh, "MOSS is reachable", "MOSS 连接正常"), design.TagToneOk, "moss-ok")
	case props.Moss.Checked:
		txt := props.Moss.Error
		if strings.TrimSpace(txt) == "" {
			txt = tr(zh, "MOSS check failed", "MOSS 检查失败")
		}
		vmsChip(p, "cross", txt, design.TagToneBad, "moss-problem")
	}
}

func vmsBindingTag(p design.Palette, zh bool, model, label string) {
	if strings.TrimSpace(model) == "" {
		design.Tag(tr(zh, "Unbound", "未绑定"), design.TagToneNeutral, p).Label(label)
		return
	}
	design.Tag(model, design.TagToneInfo, p).Label(label)
}

// VoicePanel renders the Voice settings page: readiness, call / MOSS verification,
// bound models and the persona + greeting form.
func VoicePanel(p design.Palette, props VoicePanelProps) {
	zh := props.Zh
	features := props.Features
	if len(features) == 0 {
		features = DefaultVoiceFeatures()
	}
	myui.Column().
		Label("settings-voice-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			ReadinessCard(p, ReadinessCardProps{
				Zh:                 zh,
				Features:           features,
				All:                props.Readiness,
				CollapseSameReason: true,
				SelfTab:            "voice",
				OnFix:              props.OnFix,
			})

			Group(p, tr(zh, "Verification", "连通性验证"), tr(zh, "Checks that need the network", "需要联网的检查"), func() {
				Row(p, tr(zh, "Voice call", "语音通话"), tr(zh, "Start a test call with the voice agent", "与语音代理发起一次测试通话"), false, func() {
					vmsControls(func() {
						vmsCallChip(p, props)
						design.ActionButtonWithIcon("plug", tr(zh, "Verify call", "验证通话"), design.ButtonSecondary, p).
							Label("voice-call-verify").
							OnClick(func() {
								if props.OnVerifyCall != nil && !props.CallBusy && props.CallState != protocol.CallStateConnecting {
									props.OnVerifyCall()
								}
							})
					})
				})
				Row(p, "MOSS", tr(zh, "Verify the MOSS account and key", "验证 MOSS 账号与密钥"), true, func() {
					vmsControls(func() {
						vmsMossChip(p, props)
						design.ActionButtonWithIcon("plug", tr(zh, "Verify MOSS", "验证 MOSS"), design.ButtonSecondary, p).
							Label("voice-moss-verify").
							OnClick(func() {
								if props.OnVerifyMoss != nil && !props.Moss.Busy {
									props.OnVerifyMoss()
								}
							})
					})
				})
			})

			Group(p, tr(zh, "Models", "语音模型"), "", func() {
				Row(p, tr(zh, "Speech model", "语音合成模型"), tr(zh, "Speaks the agent's replies", "朗读代理的回复"), false, func() {
					vmsBindingTag(p, zh, props.SpeechModel, "voice-binding-speech")
				})
				last := len(props.Voices) == 0
				Row(p, tr(zh, "Transcription model", "语音转写模型"), tr(zh, "Turns your speech into text", "把你的语音转成文字"), last, func() {
					vmsBindingTag(p, zh, props.TranscriptionModel, "voice-binding-transcription")
				})
				if !last {
					FormBlock(p, tr(zh, "Voices", "可用声音"), "", true, func() {
						myui.Row().Label("voice-catalog").Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
							shown := props.Voices
							if len(shown) > 8 {
								shown = shown[:8]
							}
							for _, v := range shown {
								design.Tag(v, design.TagToneNeutral, p)
							}
							if len(props.Voices) > len(shown) {
								caption(p, tr(zh, "+"+strconv.Itoa(len(props.Voices)-len(shown))+" more", "另有 "+strconv.Itoa(len(props.Voices)-len(shown))+" 个"), 12, 400, p.Muted)
							}
						})
					})
				}
			})

			Group(p, tr(zh, "Persona", "人设"), tr(zh, "Opening words and personality of the voice agent", "语音代理的开场白与性格"), func() {
				FormBlock(p, tr(zh, "Persona", "人设"), tr(zh, "Describe how the voice agent should sound and behave.", "描述语音代理的说话方式与行为。"), false, func() {
					vmsTextArea(p, props.PersonaDraft, "", "voice-persona", 5, 12)
				})
				InputRow(p, tr(zh, "Greeting", "开场白"), tr(zh, "The first sentence spoken when a call connects.", "通话接通后说的第一句话。"), "", "voice-greeting", props.GreetingDraft, false)
				Row(p, tr(zh, "Reset to default", "恢复默认"), tr(zh, "Replace persona and greeting with the built-in defaults", "用内置默认值替换人设与开场白"), true, func() {
					myui.Dynamic(func() {
						atDefaults := true
						if props.PersonaDraft != nil && props.PersonaDraft.Get() != props.Defaults.Persona {
							atDefaults = false
						}
						if props.GreetingDraft != nil && props.GreetingDraft.Get() != props.Defaults.Greeting {
							atDefaults = false
						}
						variant := design.ButtonSecondary
						if atDefaults {
							variant = design.ButtonGhost
						}
						design.ActionButton(tr(zh, "Reset to default", "恢复默认"), variant, p).
							Label("voice-reset").
							OnClick(func() {
								if atDefaults {
									return
								}
								if props.PersonaDraft != nil {
									props.PersonaDraft.Set(props.Defaults.Persona)
								}
								if props.GreetingDraft != nil {
									props.GreetingDraft.Set(props.Defaults.Greeting)
								}
								if props.OnReset != nil {
									props.OnReset()
								}
							})
					})
				})
			})

			SaveBar(p, SaveBarProps{
				Zh: zh, Dirty: props.Dirty, Busy: props.Busy, Error: props.Error, Notice: props.Notice,
				TestID: "voice", OnSave: props.OnSave, OnUndo: props.OnUndo,
			})
		})
}
