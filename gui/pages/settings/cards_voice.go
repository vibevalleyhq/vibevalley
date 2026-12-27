package settings

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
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
	ta := design.HeadlessTextArea(value)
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
		design.FontSans(),
		style.FontSize(13),
		style.FontWeight(design.FontWeightRegular),
	)
}

// vmsControls lays out right-aligned controls of a Row (chips + buttons).
func vmsControls(body func()) {
	myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true), style.Justify(style.End)).Children(body)
}

// --- Voice ---

// DefaultVoiceFeatures lists the readiness features shown on the Voice page.
func defaultVoiceFeatures() []protocol.Feature {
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
	switch props.CallState {
	case protocol.CallStateConnecting:
		vmsBusyChip(p, locales.SettingsConnecting(), "voice-call-state")
	case protocol.CallStateEnding:
		vmsBusyChip(p, locales.SettingsEnding(), "voice-call-state")
	case protocol.CallStateLive:
		vmsChip(p, "check", locales.SettingsLive2(), design.TagToneOk, "voice-call-state")
	case protocol.CallStateError:
		txt := locales.SettingsCallFailed()
		if r := strings.TrimSpace(props.CallReason); r != "" {
			txt += " · " + r
		}
		vmsChip(p, "cross", txt, design.TagToneBad, "voice-call-state")
	default:
		vmsChip(p, "audio", locales.SettingsIdle(), design.TagToneNeutral, "voice-call-state")
	}
}

func vmsMossChip(p design.Palette, props VoicePanelProps) {
	switch {
	case props.Moss.Busy:
		vmsBusyChip(p, locales.SettingsChecking(), "moss-checking")
	case props.Moss.Checked && props.Moss.OK:
		vmsChip(p, "check", locales.SettingsMossIsReachable(), design.TagToneOk, "moss-ok")
	case props.Moss.Checked:
		txt := props.Moss.Error
		if strings.TrimSpace(txt) == "" {
			txt = locales.SettingsMossCheckFailed()
		}
		vmsChip(p, "cross", txt, design.TagToneBad, "moss-problem")
	}
}

func vmsBindingTag(p design.Palette, model, label string) {
	if strings.TrimSpace(model) == "" {
		design.Tag(locales.SettingsUnbound(), design.TagToneNeutral, p).Label(label)
		return
	}
	design.Tag(model, design.TagToneInfo, p).Label(label)
}

// VoicePanel renders the Voice settings page: readiness, call / MOSS verification,
// bound models and the persona + greeting form.
func voicePanelImpl(p design.Palette, props VoicePanelProps) {
	features := props.Features
	if len(features) == 0 {
		features = defaultVoiceFeatures()
	}
	myui.Column().
		Label("settings-voice-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			ReadinessCard(p, ReadinessCardProps{
				Features:           features,
				All:                props.Readiness,
				CollapseSameReason: true,
				SelfTab:            "voice",
				OnFix:              props.OnFix,
			})

			group(p, locales.SettingsVerification(), "", func() {
				intRow(p, locales.SettingsVoiceCall(), locales.SettingsStartATestCallWith(), false, func() {
					vmsControls(func() {
						vmsCallChip(p, props)
						btnLabel := locales.SettingsVerifyCall()
						btnVariant := design.ButtonSecondary
						if props.CallState == protocol.CallStateLive {
							btnLabel = locales.SettingsEndCall()
							btnVariant = design.ButtonDanger
						}
						design.ActionButtonWithIcon("plug", btnLabel, btnVariant, p).
							Label("voice-call-verify").
							OnClick(func() {
								if props.OnVerifyCall != nil && !props.CallBusy && props.CallState != protocol.CallStateConnecting {
									props.OnVerifyCall()
								}
							})
					})
				})
				intRow(p, "MOSS", locales.SettingsVerifyTheMOSSAccountAnd(), true, func() {
					vmsControls(func() {
						vmsMossChip(p, props)
						design.ActionButtonWithIcon("plug", locales.SettingsVerifyMOSS(), design.ButtonSecondary, p).
							Label("voice-moss-verify").
							OnClick(func() {
								if props.OnVerifyMoss != nil && !props.Moss.Busy {
									props.OnVerifyMoss()
								}
							})
					})
				})
			})

			group(p, locales.SettingsModels2(), "", func() {
				intRow(p, locales.SettingsSpeech(), locales.SettingsSpeaksTheAgentSReplies(), false, func() {
					vmsBindingTag(p, props.SpeechModel, "voice-binding-speech")
				})
				last := len(props.Voices) == 0
				intRow(p, locales.SettingsTranscription(), locales.SettingsTurnsYourSpeechIntoText(), last, func() {
					vmsBindingTag(p, props.TranscriptionModel, "voice-binding-transcription")
				})
				if !last {
					formBlock(p, locales.SettingsVoices(), "", true, func() {
						myui.Row().Label("voice-catalog").Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
							shown := props.Voices
							if len(shown) > 8 {
								shown = shown[:8]
							}
							for _, v := range shown {
								design.Tag(v, design.TagToneNeutral, p)
							}
							if len(props.Voices) > len(shown) {
								caption(p, locales.SettingsMoreCount(len(props.Voices)-len(shown)), 12, 400, p.Muted)
							}
						})
					})
				}
			})

			group(p, locales.SettingsPersona(), "", func() {
				formBlock(p, locales.SettingsPersona2(), locales.SettingsDescribeHowTheVoiceAgent(), false, func() {
					vmsTextArea(p, props.PersonaDraft, "", "voice-persona", 3, 8)
				})
				inputRow(p, locales.SettingsGreeting(), locales.SettingsTheFirstSentenceSpokenWhen(), "", "voice-greeting", props.GreetingDraft, false)
				if props.ActionModelDraft != nil {
					inputRow(
						p,
						locales.SettingsActionModel(),
						locales.SettingsOptionalModelOverrideForBrowser(),
						locales.SettingsInheritPrimaryAssistant(),
						"voice-action-model",
						props.ActionModelDraft,
						false,
					)
				}
				intRow(p, locales.SettingsResetToDefault(), locales.SettingsReplacePersonaAndGreetingWith(), true, func() {
					myui.Dynamic(func() {
						atDefaults := true
						if props.PersonaDraft != nil && props.PersonaDraft.Get() != props.Defaults.Persona {
							atDefaults = false
						}
						if props.GreetingDraft != nil && props.GreetingDraft.Get() != props.Defaults.Greeting {
							atDefaults = false
						}
						if props.ActionModelDraft != nil && props.ActionModelDraft.Get() != props.Defaults.ActionModel {
							atDefaults = false
						}
						variant := design.ButtonSecondary
						if atDefaults {
							variant = design.ButtonGhost
						}
						design.ActionButton(locales.SettingsResetToDefault(), variant, p).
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
								if props.ActionModelDraft != nil {
									props.ActionModelDraft.Set(props.Defaults.ActionModel)
								}
								if props.OnReset != nil {
									props.OnReset()
								}
							})
					})
				})
			})

			SaveBar(p, SaveBarProps{
				Dirty: props.Dirty, Busy: props.Busy, Error: props.Error, Notice: props.Notice, TestID: "voice", OnSave: props.OnSave, OnUndo: props.OnUndo,
			})
		})
}
