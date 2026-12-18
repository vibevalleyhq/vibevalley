package settings

import (
	"encoding/base64"
	"mime"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) ensureSettingsStatusLoaded(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	pg.extraMu.Lock()
	if pg.extra.settingsLoaded || pg.extra.settingsLoading {
		pg.extraMu.Unlock()
		return
	}
	pg.extra.settingsLoading = true
	pg.extraMu.Unlock()

	shell.RequestServer(s, "setting-get", 5*time.Second, protocol.EndpointSettingGet, nil, func(st protocol.SettingsStatus, err error) {
		var writes []func()
		pg.extraMu.Lock()
		pg.extra.settingsLoading = false
		pg.extra.settingsLoaded = true
		if err == nil {
			writes = pg.applySettingsStatusLocked(&st, false)
		}
		pg.extraMu.Unlock()
		flushWrites(writes)
		s.MarkDirty()
	})
}

func (pg *Page) refreshAfterProviderMutation(s *shell.Shell) {
	pg.extraMu.Lock()
	pg.extra.settingsLoaded = false
	pg.extra.voiceCatalogLoaded = false
	pg.extraMu.Unlock()
	if s != nil && s.Store != nil && s.Store.Catalog != nil {
		s.Store.Catalog.Invalidate(state.CatalogRuntimes)
	}
	pg.ensureSettingsStatusLoaded(s)
}

func (pg *Page) applySettingsStatusLocked(st *protocol.SettingsStatus, force bool) []func() {
	ex := pg.extra
	cp := *st
	ex.settingsStatus = &cp
	var writes []func()

	if force || !pg.isProfileDirtyLocked(false) {
		name, tagline, attachID, preset := "", "", "", "user"
		if st.Profile != nil {
			if st.Profile.DisplayName != nil {
				name = *st.Profile.DisplayName
			}
			if st.Profile.Tagline != nil {
				tagline = *st.Profile.Tagline
			}
			if st.Profile.AvatarAttachmentId != nil {
				attachID = *st.Profile.AvatarAttachmentId
			}
			if st.Profile.AvatarPreset != nil && *st.Profile.AvatarPreset != "" {
				preset = *st.Profile.AvatarPreset
			}
		}
		ex.profileSavedDisplayName = name
		ex.profileSavedTagline = tagline
		ex.profileSavedAttachID = attachID
		ex.profileSavedPreset = preset
		ex.profileAvatarAttachID = attachID
		ex.profileAvatarPreset = preset
		n, tl := name, tagline
		writes = append(writes, func() {
			ex.profileDisplayName.Set(n)
			ex.profileTagline.Set(tl)
		})
	}

	if force || !pg.isVoiceDirtyLocked(false) {
		ex.voiceSavedPersona = st.Voice.Persona
		ex.voiceSavedGreeting = st.Voice.Greeting
		ex.voiceSavedActionModel = st.Voice.ActionModel
		pVal, gVal, mVal := st.Voice.Persona, st.Voice.Greeting, st.Voice.ActionModel
		writes = append(writes, func() {
			ex.voicePersona.Set(pVal)
			ex.voiceGreeting.Set(gVal)
			ex.voiceActionModel.Set(mVal)
		})
	}

	if force || !pg.isMemoryDirtyLocked(false) {
		writes = append(writes, pg.seedMemoryDraftsLocked(st.MemorySources)...)
	}
	return writes
}

func (pg *Page) validateAndUpdateSettings(
	s *shell.Shell,
	opName string,
	upd protocol.SettingsUpdate,
	onOK func(st *protocol.SettingsStatus),
	onErr func(msg string),
) {
	if s == nil || s.Bridge == nil {
		if onOK != nil {
			onOK(nil)
		}
		return
	}
	shell.RequestServer(s, opName+"-validate", 5*time.Second, protocol.EndpointSettingValidate, upd, func(v protocol.Validation, vErr error) {
		if vErr != nil {
			if onErr != nil {
				onErr(vErr.Error())
			}
			return
		}
		if strings.TrimSpace(v.Problem) != "" {
			if onErr != nil {
				onErr(v.Problem)
			}
			return
		}
		shell.RequestServer(s, opName+"-update", 10*time.Second, protocol.EndpointSettingUpdate, upd, func(parsed protocol.SettingsStatus, uErr error) {
			if uErr != nil {
				if onErr != nil {
					onErr(uErr.Error())
				}
				return
			}
			if onOK != nil {
				onOK(&parsed)
			}
		})
	})
}

// --- Profile ---

func (pg *Page) isProfileDirtyLocked(reactive bool) bool {
	ex := pg.extra
	var name, tagline string
	if reactive {
		name = strings.TrimSpace(ex.profileDisplayName.Get())
		tagline = strings.TrimSpace(ex.profileTagline.Get())
	} else {
		name = strings.TrimSpace(ex.profileDisplayName.Peek())
		tagline = strings.TrimSpace(ex.profileTagline.Peek())
	}
	return name != strings.TrimSpace(ex.profileSavedDisplayName) ||
		tagline != strings.TrimSpace(ex.profileSavedTagline) ||
		ex.profileAvatarPreset != ex.profileSavedPreset ||
		ex.profileAvatarAttachID != ex.profileSavedAttachID
}

func (pg *Page) undoProfile(s *shell.Shell) {
	pg.extraMu.Lock()
	ex := pg.extra
	name := ex.profileSavedDisplayName
	tagline := ex.profileSavedTagline
	ex.profileAvatarPreset = ex.profileSavedPreset
	ex.profileAvatarAttachID = ex.profileSavedAttachID
	ex.profileErr = ""
	ex.profileNotice = ""
	pg.extraMu.Unlock()
	ex.profileDisplayName.Set(name)
	ex.profileTagline.Set(tagline)
	if s != nil {
		s.MarkDirty()
	}
}

func (pg *Page) saveProfile(s *shell.Shell, onSaved func()) {
	pg.extraMu.Lock()
	ex := pg.extra
	if ex.profileBusy || !pg.isProfileDirtyLocked(false) {
		pg.extraMu.Unlock()
		return
	}
	name := strings.TrimSpace(ex.profileDisplayName.Peek())
	tagline := strings.TrimSpace(ex.profileTagline.Peek())
	preset := strings.TrimSpace(ex.profileAvatarPreset)
	attachID := strings.TrimSpace(ex.profileAvatarAttachID)
	ex.profileBusy = true
	ex.profileErr = ""
	ex.profileNotice = ""
	pg.extraMu.Unlock()
	if s != nil {
		s.MarkDirty()
	}

	prof := &protocol.UserProfile{
		DisplayName:        &name,
		Tagline:            &tagline,
		AvatarPreset:       &preset,
		AvatarAttachmentId: &attachID,
	}
	pg.validateAndUpdateSettings(s, "profile-save", protocol.SettingsUpdate{Profile: prof}, func(st *protocol.SettingsStatus) {
		pg.extraMu.Lock()
		ex.profileBusy = false
		// Only acknowledge the submitted values. A later edit may already be in the field.
		if st != nil {
			ex.settingsStatus = st
		}
		ex.profileSavedDisplayName = name
		ex.profileSavedTagline = tagline
		ex.profileSavedPreset = preset
		ex.profileSavedAttachID = attachID
		ex.profileNotice = tr(isZhLocale(s), "Profile saved", "个人资料已保存")
		pg.extraMu.Unlock()
		if s != nil {
			s.MarkDirty()
		}
		if onSaved != nil {
			onSaved()
		}
	}, func(msg string) {
		pg.extraMu.Lock()
		ex.profileBusy = false
		ex.profileErr = msg
		pg.extraMu.Unlock()
		if s != nil {
			s.MarkDirty()
		}
	})
}

func (pg *Page) uploadProfileAvatar(s *shell.Shell) {
	if s == nil || s.Host == nil {
		return
	}
	zh := isZhLocale(s)
	s.PickFilesAsync(tr(zh, "Choose avatar image", "选择头像图片"), false, func(paths []string) {
		if len(paths) == 0 {
			return
		}
		raw, err := os.ReadFile(paths[0])
		if err != nil {
			pg.extraMu.Lock()
			pg.extra.profileErr = err.Error()
			pg.extraMu.Unlock()
			s.MarkDirty()
			return
		}
		mimeType := mime.TypeByExtension(filepath.Ext(paths[0]))
		if mimeType == "" {
			mimeType = "image/png"
		}
		pg.uploadProfileAvatarBytes(s, filepath.Base(paths[0]), mimeType, raw)
	})
}

func (pg *Page) uploadProfileAvatarBytes(s *shell.Shell, name, mimeType string, raw []byte) {
	if s == nil || s.Bridge == nil || len(raw) == 0 {
		return
	}
	pg.extraMu.Lock()
	pg.extra.profileUploading = true
	pg.extra.profileErr = ""
	pg.extraMu.Unlock()
	s.MarkDirty()

	req := protocol.AttachmentUpload{
		Name: name,
		Type: mimeType,
		Data: base64.StdEncoding.EncodeToString(raw),
	}
	shell.RequestServer(s, "profile-avatar-upload", 15*time.Second, protocol.EndpointAttachmentCreate, req, func(att protocol.Attachment, err error) {
		pg.extraMu.Lock()
		pg.extra.profileUploading = false
		if err != nil {
			pg.extra.profileErr = err.Error()
		} else if att.Id != "" {
			pg.extra.profileAvatarAttachID = att.Id
			pg.extra.profileAvatarPNG = append([]byte(nil), raw...)
		}
		pg.extraMu.Unlock()
		s.MarkDirty()
	})
}

func (pg *Page) buildProfilePanelProps(s *shell.Shell) ProfilePanelProps {
	zh := isZhLocale(s)
	pg.extraMu.Lock()
	ex := pg.extra
	dirty := pg.isProfileDirtyLocked(false)
	props := ProfilePanelProps{
		Zh:                 zh,
		DisplayName:        ex.profileDisplayName,
		Tagline:            ex.profileTagline,
		AvatarPreset:       ex.profileAvatarPreset,
		AvatarAttachmentID: ex.profileAvatarAttachID,
		AvatarPNG:          ex.profileAvatarPNG,
		CanUpload:          s != nil && s.Host != nil,
		Uploading:          ex.profileUploading,
		Dirty:              dirty,
		Busy:               ex.profileBusy,
		Error:              ex.profileErr,
		Notice:             ex.profileNotice,
		OnSelectPreset: func(preset string) {
			pg.extraMu.Lock()
			ex.profileAvatarPreset = preset
			ex.profileAvatarAttachID = ""
			ex.profileNotice = ""
			if ex.profileAvatarOpen != nil {
				ex.profileAvatarOpen.Set(false)
			}
			pg.extraMu.Unlock()
			pg.saveProfile(s, func() { pg.flashAutosave(s, "") })
		},
		OnUpload: func() {
			pg.uploadProfileAvatar(s)
		},
		OnClearCustom: func() {
			pg.extraMu.Lock()
			ex.profileAvatarAttachID = ""
			ex.profileAvatarPNG = nil
			pg.extraMu.Unlock()
			pg.saveProfile(s, func() { pg.flashAutosave(s, "") })
		},
		OnSave: func() { pg.saveProfile(s, func() { pg.flashAutosave(s, "") }) },
		OnUndo: func() { pg.undoProfile(s) },
	}
	pg.extraMu.Unlock()
	return props
}

func (pg *Page) renderCompactProfileGroup(s *shell.Shell, p design.Palette) {
	props := pg.buildProfilePanelProps(s)
	CompactProfileCard(p, props, pg.extra.profileAvatarOpen)
}

func (pg *Page) renderProfilePanel(s *shell.Shell, p design.Palette) {
	ProfilePanel(p, pg.buildProfilePanelProps(s))
}

// --- Voice ---

func (pg *Page) isVoiceDirtyLocked(reactive bool) bool {
	ex := pg.extra
	var persona, greeting, actionModel string
	if reactive {
		persona = ex.voicePersona.Get()
		greeting = ex.voiceGreeting.Get()
		actionModel = ex.voiceActionModel.Get()
	} else {
		persona = ex.voicePersona.Peek()
		greeting = ex.voiceGreeting.Peek()
		actionModel = ex.voiceActionModel.Peek()
	}
	return persona != ex.voiceSavedPersona || greeting != ex.voiceSavedGreeting || actionModel != ex.voiceSavedActionModel
}

func (pg *Page) undoVoice(s *shell.Shell) {
	pg.extraMu.Lock()
	ex := pg.extra
	persona := ex.voiceSavedPersona
	greeting := ex.voiceSavedGreeting
	actionModel := ex.voiceSavedActionModel
	ex.voiceErr = ""
	ex.voiceNotice = ""
	pg.extraMu.Unlock()
	ex.voicePersona.Set(persona)
	ex.voiceGreeting.Set(greeting)
	ex.voiceActionModel.Set(actionModel)
	if s != nil {
		s.MarkDirty()
	}
}

func (pg *Page) saveVoice(s *shell.Shell, onSaved func()) {
	pg.extraMu.Lock()
	ex := pg.extra
	persona := ex.voicePersona.Peek()
	greeting := ex.voiceGreeting.Peek()
	actionModel := strings.TrimSpace(ex.voiceActionModel.Peek())
	ex.voiceBusy = true
	ex.voiceErr = ""
	ex.voiceNotice = ""
	pg.extraMu.Unlock()
	if s != nil {
		s.MarkDirty()
	}

	upd := protocol.SettingsUpdate{
		Voice: &protocol.SettingsUpdateVoice{
			Persona:     &persona,
			Greeting:    &greeting,
			ActionModel: &actionModel,
		},
	}
	pg.validateAndUpdateSettings(s, "voice-save", upd, func(st *protocol.SettingsStatus) {
		var writes []func()
		pg.extraMu.Lock()
		ex.voiceBusy = false
		if st != nil {
			writes = pg.applySettingsStatusLocked(st, true)
		} else {
			ex.voiceSavedPersona = persona
			ex.voiceSavedGreeting = greeting
			ex.voiceSavedActionModel = actionModel
		}
		ex.voiceNotice = tr(isZhLocale(s), "Voice settings saved", "语音设置已保存")
		pg.extraMu.Unlock()
		flushWrites(writes)
		if s != nil {
			s.MarkDirty()
		}
		if onSaved != nil {
			onSaved()
		}
	}, func(msg string) {
		pg.extraMu.Lock()
		ex.voiceBusy = false
		ex.voiceErr = msg
		pg.extraMu.Unlock()
		if s != nil {
			s.MarkDirty()
		}
	})
}

func (pg *Page) ensureVoiceCatalogLoaded(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	pg.extraMu.Lock()
	if pg.extra.voiceCatalogLoaded || pg.extra.voiceCatalogLoading {
		pg.extraMu.Unlock()
		return
	}
	connID := ""
	rev := pg.extra.providerRevision
	if b, ok := pg.extra.providerBindings[protocol.ProviderSceneSpeech]; ok && b.Connection != "" {
		connID = b.Connection
	} else {
		for _, c := range pg.extra.providerConns {
			if c.Adapter == protocol.ProviderConnectionAdapterMoss {
				connID = c.Id
				break
			}
		}
	}
	if connID == "" {
		connID = "moss"
	}
	pg.extra.voiceCatalogLoading = true
	pg.extraMu.Unlock()

	shell.RequestServer(s, "provider-voice-list", 5*time.Second, protocol.EndpointProviderVoiceList, protocol.ProviderVoiceRequest{
		Connection: connID,
		Revision:   rev,
	}, func(listing protocol.ProviderVoiceListing, err error) {
		pg.extraMu.Lock()
		pg.extra.voiceCatalogLoading = false
		pg.extra.voiceCatalogLoaded = true
		if err == nil && len(listing.Voices) > 0 {
			names := make([]string, 0, len(listing.Voices))
			for _, v := range listing.Voices {
				if strings.TrimSpace(v.Name) != "" {
					names = append(names, v.Name)
				} else if v.Id != "" {
					names = append(names, v.Id)
				}
			}
			pg.extra.voiceCatalog = names
		}
		pg.extraMu.Unlock()
		s.MarkDirty()
	})
}

func (pg *Page) verifyVoiceMoss(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	pg.extraMu.Lock()
	pg.extra.voiceMoss = MossVerifyState{Busy: true}
	pg.extraMu.Unlock()
	s.MarkDirty()

	shell.RequestServer(s, "voice-moss-verify", 15*time.Second, protocol.EndpointVoiceMossVerify, nil, func(v protocol.Validation, err error) {
		pg.extraMu.Lock()
		if err != nil {
			pg.extra.voiceMoss = MossVerifyState{Checked: true, OK: false, Error: err.Error()}
		} else if strings.TrimSpace(v.Problem) != "" {
			pg.extra.voiceMoss = MossVerifyState{Checked: true, OK: false, Error: v.Problem}
		} else {
			pg.extra.voiceMoss = MossVerifyState{Checked: true, OK: true}
		}
		pg.extraMu.Unlock()
		s.MarkDirty()
	})
}

func (pg *Page) verifyVoiceCall(s *shell.Shell) {
	if s == nil {
		return
	}
	s.ToggleVoiceCall("settings-voice-verify")
	s.MarkDirty()
}

func (pg *Page) renderVoicePanel(s *shell.Shell, p design.Palette) {
	zh := isZhLocale(s)

	callState := protocol.CallStateIdle
	callReason := ""
	if s != nil && s.Bridge != nil {
		if inbox := s.Bridge.Inbox(); inbox != nil {
			callState = inbox.Call
			callReason = inbox.CallReason
		}
	}

	pg.extraMu.Lock()
	ex := pg.extra
	var readiness map[protocol.Feature]protocol.Readiness
	var defaults protocol.VoiceSettings
	if ex.settingsStatus != nil {
		readiness = ex.settingsStatus.Readiness
		defaults = ex.settingsStatus.VoiceDefaults
	}
	speechModel := ""
	if b, ok := ex.providerBindings[protocol.ProviderSceneSpeech]; ok {
		speechModel = b.Model
	}
	transModel := ""
	if b, ok := ex.providerBindings[protocol.ProviderSceneTranscription]; ok {
		transModel = b.Model
	}
	voices := append([]string(nil), ex.voiceCatalog...)
	dirty := pg.isVoiceDirtyLocked(false)
	props := VoicePanelProps{
		Zh:                 zh,
		Features:           DefaultVoiceFeatures(),
		Readiness:          readiness,
		OnFix:              func(tab string, _ protocol.Missing) { pg.requestSelectTab(s, tab) },
		CallState:          callState,
		CallReason:         callReason,
		CallBusy:           ex.voiceCallBusy,
		OnVerifyCall:       func() { pg.verifyVoiceCall(s) },
		Moss:               ex.voiceMoss,
		OnVerifyMoss:       func() { pg.verifyVoiceMoss(s) },
		SpeechModel:        speechModel,
		TranscriptionModel: transModel,
		Voices:             voices,
		PersonaDraft:       ex.voicePersona,
		GreetingDraft:      ex.voiceGreeting,
		ActionModelDraft:   ex.voiceActionModel,
		Defaults:           defaults,
		Dirty:              dirty,
		Busy:               ex.voiceBusy,
		Error:              ex.voiceErr,
		Notice:             ex.voiceNotice,
		OnSave:             func() { pg.saveVoice(s, nil) },
		OnUndo:             func() { pg.undoVoice(s) },
		OnReset:            func() { s.MarkDirty() },
	}
	pg.extraMu.Unlock()
	VoicePanel(p, props)
}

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
	PersonaDraft     *myui.Signal[string]
	GreetingDraft    *myui.Signal[string]
	ActionModelDraft *myui.Signal[string]
	Defaults         protocol.VoiceSettings
	Dirty            bool
	Busy             bool
	Error            string
	Notice           string
	OnSave           func()
	OnUndo           func()
	OnReset          func() // optional: called after the drafts were reset to Defaults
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
			renderVoiceVerificationGroup(p, props, zh)
			renderVoiceModelsGroup(p, props, zh)
			renderVoicePersonaGroup(p, props, zh)
			SaveBar(p, SaveBarProps{
				Zh: zh, Dirty: props.Dirty, Busy: props.Busy, Error: props.Error, Notice: props.Notice,
				TestID: "voice", OnSave: props.OnSave, OnUndo: props.OnUndo,
			})
		})
}

func renderVoiceVerificationGroup(p design.Palette, props VoicePanelProps, zh bool) {
	Group(p, tr(zh, "Verification", "连通校验"), "", func() {
		Row(p, tr(zh, "Voice call", "语音通话"), tr(zh, "Start a test call with the voice agent", "发起一次实时语音测试通话"), false, func() {
			vmsControls(func() {
				vmsCallChip(p, props)
				btnLabel := tr(zh, "Verify call", "通话校验")
				btnVariant := design.ButtonSecondary
				if props.CallState == protocol.CallStateLive {
					btnLabel = tr(zh, "End call", "挂断通话")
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
		Row(p, "MOSS", tr(zh, "Verify the MOSS account and key", "校验 MOSS 服务连通性"), true, func() {
			vmsControls(func() {
				vmsMossChip(p, props)
				design.ActionButtonWithIcon("plug", tr(zh, "Verify MOSS", "连通检测"), design.ButtonSecondary, p).
					Label("voice-moss-verify").
					OnClick(func() {
						if props.OnVerifyMoss != nil && !props.Moss.Busy {
							props.OnVerifyMoss()
						}
					})
			})
		})
	})
}

func renderVoiceModelsGroup(p design.Palette, props VoicePanelProps, zh bool) {
	Group(p, tr(zh, "Models", "语音模型"), "", func() {
		Row(p, tr(zh, "Speech", "语音合成"), tr(zh, "Speaks the agent's replies", "朗读回复（TTS）"), false, func() {
			vmsBindingTag(p, zh, props.SpeechModel, "voice-binding-speech")
		})
		last := len(props.Voices) == 0
		Row(p, tr(zh, "Transcription", "语音转写"), tr(zh, "Turns your speech into text", "听写转文字（ASR）"), last, func() {
			vmsBindingTag(p, zh, props.TranscriptionModel, "voice-binding-transcription")
		})
		if !last {
			renderVoiceCatalogBlock(p, props.Voices, zh)
		}
	})
}

func renderVoiceCatalogBlock(p design.Palette, voices []string, zh bool) {
	FormBlock(p, tr(zh, "Voices", "可用音色"), "", true, func() {
		myui.Row().Label("voice-catalog").Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
			shown := voices
			if len(shown) > 8 {
				shown = shown[:8]
			}
			for _, v := range shown {
				design.Tag(v, design.TagToneNeutral, p)
			}
			if extra := len(voices) - len(shown); extra > 0 {
				caption(p, tr(zh, "+"+strconv.Itoa(extra)+" more", "另有 "+strconv.Itoa(extra)+" 个"), 12, 400, p.Muted)
			}
		})
	})
}

func renderVoicePersonaGroup(p design.Palette, props VoicePanelProps, zh bool) {
	Group(p, tr(zh, "Persona", "通话设定"), "", func() {
		FormBlock(p, tr(zh, "Persona", "语音人设"), tr(zh, "Describe how the voice agent should sound and behave.", "通话时的回应节奏与语气"), false, func() {
			vmsTextArea(p, props.PersonaDraft, "", "voice-persona", 3, 8)
		})
		InputRow(p, tr(zh, "Greeting", "开场问候"), tr(zh, "The first sentence spoken when a call connects.", "接通后的第一句问候"), "", "voice-greeting", props.GreetingDraft, false)
		if props.ActionModelDraft != nil {
			InputRow(
				p,
				tr(zh, "Action model", "动作执行模型"),
				tr(zh, "Optional model override for browser and desktop actions (blank reuses primary assistant).", "留空默认复用主对话助手模型，也可单独指定低延迟多模态模型操纵浏览器与桌面。"),
				tr(zh, "Inherit primary assistant", "默认复用主对话助手"),
				"voice-action-model",
				props.ActionModelDraft,
				false,
			)
		}
		Row(p, tr(zh, "Reset to default", "恢复默认"), tr(zh, "Replace persona and greeting with the built-in defaults", "用内置默认值替换人设与开场白"), true, func() {
			myui.Dynamic(func() {
				renderVoiceResetButton(p, props, zh)
			})
		})
	})
}

func voiceDraftsAtDefaults(props VoicePanelProps) bool {
	if props.PersonaDraft != nil && props.PersonaDraft.Get() != props.Defaults.Persona {
		return false
	}
	if props.GreetingDraft != nil && props.GreetingDraft.Get() != props.Defaults.Greeting {
		return false
	}
	if props.ActionModelDraft != nil && props.ActionModelDraft.Get() != props.Defaults.ActionModel {
		return false
	}
	return true
}

func resetVoiceDraftsToDefaults(props VoicePanelProps) {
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
}

func renderVoiceResetButton(p design.Palette, props VoicePanelProps, zh bool) {
	atDefaults := voiceDraftsAtDefaults(props)
	variant := design.ButtonSecondary
	if atDefaults {
		variant = design.ButtonGhost
	}
	design.ActionButton(tr(zh, "Reset to default", "恢复默认"), variant, p).
		Label("voice-reset").
		OnClick(func() {
			if !atDefaults {
				resetVoiceDraftsToDefaults(props)
			}
		})
}

// AvatarPresets lists the 15 selectable user avatar presets ("user" is the owner portrait; the
// other 14 are the role portraits). "monogram" and uploads are handled separately.
var AvatarPresets = []string{
	"user", "architect", "backend", "collector", "designer", "docs", "frontend", "fullstack",
	"orchestrator", "pages", "product", "reviewer", "scout", "slides", "tester",
}

// Monogram returns the uppercase initial used by the monogram avatar for name (or "U" when empty).
func Monogram(name string) string {
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return strings.ToUpper(string(r))
		}
	}
	return "U"
}

// ProfilePanelProps configures the pure Profile settings panel.
type ProfilePanelProps struct {
	Zh bool

	// Drafts are caller-owned signals; the preview reads them live.
	DisplayName *myui.Signal[string]
	Tagline     *myui.Signal[string]

	AvatarPreset       string // draft preset: "user" | role name | "monogram"
	AvatarAttachmentID string // uploaded custom avatar attachment id ("" = none)
	AvatarPNG          []byte // resolved bytes of the custom avatar for display, when known

	CanUpload bool // the host can pick a local file
	Uploading bool

	Dirty  bool
	Busy   bool
	Error  string
	Notice string

	OnSelectPreset func(preset string)
	OnUpload       func()
	OnClearCustom  func()
	OnSave         func()
	OnUndo         func()
}

// profileAvatar renders the user avatar for the current draft: upload first, then monogram, then preset.
func profileAvatar(p design.Palette, props ProfilePanelProps, name string, size float32) {
	switch {
	case props.AvatarAttachmentID != "" && len(props.AvatarPNG) > 0:
		design.Avatar(name, "user", props.AvatarPNG, size, p)
	case props.AvatarPreset == "monogram":
		design.AvatarChip(Monogram(name), size, p.Selected, p.Ink)
	default:
		preset := props.AvatarPreset
		if preset == "" {
			preset = "user"
		}
		design.AgentAvatar(preset, preset, size, p)
	}
}

// CompactProfileCard renders a single-card inline profile bar for the converged `通用偏好` pane:
// clickable avatar (with preset popover), Display Name, and Tagline.
func CompactProfileCard(p design.Palette, props ProfilePanelProps, avatarOpen *myui.Signal[bool]) {
	Group(p, tr(props.Zh, "Profile", "个人资料"), locales.ProfileSaveHint(), func() {
		if props.Error != "" && !props.Dirty {
			Row(p, props.Error, "", false, nil)
		}
		myui.Row().
			Label("settings-profile-panel").
			Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(14), style.Align(style.Center), style.Wrap(true)).
			Children(func() {
				renderCompactProfileAvatar(p, props, avatarOpen)
				renderCompactProfileFields(p, props)
			})
	})
}

func renderCompactProfileAvatar(p design.Palette, props ProfilePanelProps, avatarOpen *myui.Signal[bool]) {
	avatarBtn := myui.ButtonBase().
		Label("profile-avatar-trigger").
		Tooltip(tr(props.Zh, "Change avatar", "更换头像")).
		Style(
			style.Radius(design.DefaultRadii.Full),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
		).
		OnClick(func() {
			if avatarOpen != nil {
				avatarOpen.Set(!avatarOpen.Peek())
			}
		}).
		Children(func() {
			myui.Dynamic(func() {
				name := ""
				if props.DisplayName != nil {
					name = strings.TrimSpace(props.DisplayName.Get())
				}
				profileAvatar(p, props, name, 42)
			})
		})

	if avatarOpen != nil {
		startPlace := myui.Placement{Side: myui.SideBottom, Align: style.Start}
		design.Popover(avatarBtn, avatarOpen, design.PopoverOptions{Width: 312, Placement: &startPlace}, func() {
			renderCompactProfileAvatarPopover(p, props, avatarOpen)
		}, p)
	}
}

func renderCompactProfileAvatarPopover(p design.Palette, props ProfilePanelProps, avatarOpen *myui.Signal[bool]) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Padding(6), style.Gap(8)).Children(func() {
		caption(p, tr(props.Zh, "Choose avatar", "选择头像"), 12, design.FontWeightMedium, p.Ink)
		myui.Row().Label("profile-preset-grid").Style(style.Width(style.Percent(100)), style.Gap(6), style.Wrap(true)).Children(func() {
			avatarTile(p, props, "monogram", tr(props.Zh, "Monogram", "字母头像"), func() {
				design.Text("Aa", design.RoleTitle, p)
			})
			for _, pr := range AvatarPresets {
				preset := pr
				avatarTile(p, props, preset, preset, func() { design.AgentAvatar(preset, preset, 34, p) })
			}
		})
		renderCompactProfileAvatarActions(p, props, avatarOpen)
	})
}

func renderCompactProfileAvatarActions(p design.Palette, props ProfilePanelProps, avatarOpen *myui.Signal[bool]) {
	myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
		if props.CanUpload {
			design.ActionButtonWithIcon("upload", tr(props.Zh, "Upload image", "上传图片"), design.ButtonSecondary, p).
				Label("profile-avatar-upload").
				OnClick(func() {
					avatarOpen.Set(false)
					if props.OnUpload != nil && !props.Uploading && !props.Busy {
						props.OnUpload()
					}
				})
		}
		if props.AvatarAttachmentID != "" {
			design.ActionButton(tr(props.Zh, "Reset", "恢复预设"), design.ButtonGhost, p).
				Label("profile-avatar-clear").
				OnClick(func() {
					avatarOpen.Set(false)
					if props.OnClearCustom != nil && !props.Busy {
						props.OnClearCustom()
					}
				})
		}
	})
}

func renderCompactProfileFields(p design.Palette, props ProfilePanelProps) {
	save := func() {
		if props.OnSave != nil && !props.Busy {
			props.OnSave()
		}
	}
	onFocus := func(focused bool) {
		if !focused {
			save()
		}
	}
	myui.Row().Style(style.Grow(1), style.MinWidth(240), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
		if props.DisplayName != nil {
			inp := design.TextField(props.DisplayName, tr(props.Zh, "Display name", "显示名称"), p)
			inp.Label("profile-display-name").Style(style.Width(156))
			inp.OnSubmit(save).OnFocus(onFocus)
		}
		if props.Tagline != nil {
			inp := design.TextField(props.Tagline, tr(props.Zh, "Optional tagline", "状态签名（可选）"), p)
			inp.Label("profile-tagline").Style(style.Grow(1), style.MinWidth(180))
			inp.OnSubmit(save).OnFocus(onFocus)
		}
		if props.Error != "" && props.Dirty {
			design.Text(locales.ProfileSaveFailed(), design.RoleMuted, p, style.TextColor(p.Berry)).Label("profile-save-error")
			design.ActionButton(locales.ChatRetry(), design.ButtonPrimary, p).Label("profile-save-retry").OnClick(save)
		} else if props.Dirty {
			design.ActionButton(tr(props.Zh, "Save", "保存"), design.ButtonPrimary, p).Label("profile-save").OnClick(save)
		}
	})
}

// StoragePanel renders the dedicated `系统关于 / 本地存储` sub-pane.
func StoragePanel(p design.Palette, props AboutDiagnosticsProps) {
	myui.Column().
		Label("settings-storage-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			Group(p, tr(props.Zh, "Storage", "存储引擎"), "", func() {
				Row(p, tr(props.Zh, "Backend", "存储后端"), tr(props.Zh, "Single local SQLite WAL store; API keys stay local", "单一本地 SQLite WAL 存储；密钥仅存本机"), true, func() {
					design.TagWithIcon("folder", backendLabel(props.Zh, props.StorageBackend), design.TagToneNeutral, p).Label("data-storage-backend")
				})
			})
			if len(props.Paths) > 0 {
				Group(p, tr(props.Zh, "Directories", "本地目录"), "", func() {
					for i, dp := range props.Paths {
						pathRow(p, props, dp, i == len(props.Paths)-1)
					}
				})
			}
		})
}

// VersionCLIPanel renders the concise CLI & version block inside `系统关于 / 版本更新`.
func VersionCLIPanel(p design.Palette, props AboutDiagnosticsProps) {
	myui.Column().
		Label("settings-updates-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			Group(p, tr(props.Zh, "Command Line", "终端工具"), "", func() {
				cliShown := props.CLI.Supported
				Row(p, tr(props.Zh, "Build version", "当前版本"), tr(props.Zh, "Pure Go CGO_ENABLED=0 native build", "纯 Go 无 CGo 原生构建"), !cliShown, func() {
					myui.Box().
						Style(style.PaddingX(8), style.PaddingY(2), style.Radius(design.DefaultRadii.MD), style.BorderWidth(1), style.BorderColor(p.Line), style.Background(p.Side)).
						Children(func() { mono(p, props.Version, 12, p.Ink).Label("about-version") })
				})
				if cliShown {
					cliRow(p, props)
				}
			})
		})
}

// inputs and an avatar grid (monogram, 15 presets, upload tile, clear-custom action).
func ProfilePanel(p design.Palette, props ProfilePanelProps) {
	myui.Column().
		Label("settings-profile-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			if props.Error != "" {
				design.NoticeStrip("warn", props.Error, "", design.TagToneBad, nil, p).Label("profile-error")
			}
			Group(p, tr(props.Zh, "Preview", "预览"), "", func() {
				myui.Dynamic(func() {
					name, line := "", ""
					if props.DisplayName != nil {
						name = strings.TrimSpace(props.DisplayName.Get())
					}
					if props.Tagline != nil {
						line = strings.TrimSpace(props.Tagline.Get())
					}
					shownName, nameColor := name, p.Ink
					if name == "" {
						shownName, nameColor = tr(props.Zh, "Your name", "你的名字"), p.Muted
					}
					shownLine := line
					if line == "" {
						if name == "" {
							shownLine = tr(props.Zh, "Pick an avatar and set a name so agents know who you are", "选个头像、起个名字，让 Agent 认识你")
						} else {
							shownLine = tr(props.Zh, "No tagline yet", "还没有签名")
						}
					}
					myui.Row().
						Label("profile-preview").
						Style(style.Width(style.Percent(100)), style.Padding(14, 16, 14, 16), style.Gap(14), style.Align(style.Center)).
						Children(func() {
							profileAvatar(p, props, name, 44)
							myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
								design.Ellipsis(shownName, design.RoleTitle, p, style.TextColor(nameColor)).Label("profile-preview-name")
								design.Ellipsis(shownLine, design.RoleMuted, p).Label("profile-preview-tagline")
							})
						})
				})
			})

			Group(p, tr(props.Zh, "Identity", "身份"), "", func() {
				Row(p, tr(props.Zh, "Display name", "显示名称"), tr(props.Zh, "Shown in chats, comments and the island", "显示在聊天、评论与灵动岛中"), false, func() {
					if props.DisplayName != nil {
						design.TextField(props.DisplayName, tr(props.Zh, "How agents address you", "Agent 如何称呼你"), p).
							Label("profile-display-name").Style(style.Width(260))
					}
				})
				Row(p, tr(props.Zh, "Tagline", "签名"), tr(props.Zh, "One line about you or how you like to work", "一句话介绍你或你的协作偏好"), true, func() {
					if props.Tagline != nil {
						design.TextField(props.Tagline, tr(props.Zh, "e.g. Ship small, ship often", "例如：小步快跑"), p).
							Label("profile-tagline").Style(style.Width(260))
					}
				})
			})

			Group(p, tr(props.Zh, "Avatar", "头像"), "", func() {
				myui.Column().Label("profile-avatar").Style(style.Width(style.Percent(100)), style.Padding(12, 16, 14, 16), style.Gap(10)).Children(func() {
					myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						caption(p, tr(props.Zh, "Choose a portrait, a monogram, or upload your own", "选一个肖像、字母头像，或上传自己的图片"), 12, 400, p.Muted)
						if props.AvatarAttachmentID != "" {
							design.ActionButtonWithIcon("delete", tr(props.Zh, "Clear custom", "清除自定义"), design.ButtonGhost, p).
								Label("profile-avatar-clear").
								OnClick(func() {
									if props.OnClearCustom != nil && !props.Busy {
										props.OnClearCustom()
									}
								})
						}
					})
					myui.Row().Label("profile-preset-grid").Style(style.Width(style.Percent(100)), style.Gap(8), style.Wrap(true)).Children(func() {
						avatarTile(p, props, "monogram", tr(props.Zh, "Monogram", "字母头像"), func() {
							design.Text("Aa", design.RoleTitle, p)
						})
						for _, preset := range AvatarPresets {
							pr := preset
							avatarTile(p, props, pr, pr, func() { design.AgentAvatar(pr, pr, 36, p) })
						}
						if props.CanUpload {
							up := tr(props.Zh, "Upload", "上传")
							if props.Uploading {
								up = tr(props.Zh, "Uploading…", "上传中…")
							}
							myui.ButtonBase().
								Label("profile-avatar-upload").
								Tooltip(up).
								Style(
									style.Width(44), style.Height(44),
									style.Align(style.Center), style.Justify(style.Center),
									style.Radius(design.DefaultRadii.MD),
									style.BorderWidth(1), style.BorderColor(p.LineStrong),
									style.Hover(style.Background(p.Hover)),
									style.Cursor(style.CursorPointer),
								).
								OnClick(func() {
									if props.OnUpload != nil && !props.Uploading && !props.Busy {
										props.OnUpload()
									}
								}).
								Children(func() { design.Icon("upload", 16, p.Muted) })
						}
					})
				})
			})

			SaveBar(p, SaveBarProps{
				Zh: props.Zh, Dirty: props.Dirty, Busy: props.Busy, Error: "", Notice: props.Notice,
				TestID: "profile", OnSave: props.OnSave, OnUndo: props.OnUndo,
			})
		})
}

func avatarTile(p design.Palette, props ProfilePanelProps, preset, tip string, body func()) {
	selected := props.AvatarAttachmentID == "" && props.AvatarPreset == preset ||
		props.AvatarAttachmentID == "" && props.AvatarPreset == "" && preset == "user"
	bc, bw := p.Line, float32(1)
	if selected {
		bc, bw = p.Accent, 2
	}
	myui.ButtonBase().
		Label("profile-preset-"+preset).
		Tooltip(tip).
		Style(
			style.Width(44), style.Height(44),
			style.Align(style.Center), style.Justify(style.Center),
			style.Radius(design.DefaultRadii.MD),
			style.BorderWidth(bw), style.BorderColor(bc),
			style.Hover(style.BorderColor(p.Faint)),
			style.FocusVisible(style.BorderColor(p.Focus)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			if props.OnSelectPreset != nil && !props.Busy {
				props.OnSelectPreset(preset)
			}
		}).
		Children(body)
}

// CommandLineState describes the installed `vibevalley` CLI shim.
type CommandLineState struct {
	Supported bool   // the platform can install the shim
	Installed bool   // a shim exists on PATH
	Outdated  bool   // the shim points at another build ("replace" is offered)
	Path      string // where the shim lives
	Busy      bool
	Error     string
}

// DataPath is one labeled filesystem location shown with Copy / Reveal actions.
type DataPath struct {
	Key   string // stable id used in test labels, e.g. "home"
	Label string
	Hint  string
	Path  string
}

// AboutDiagnosticsProps configures the Data & About body.
type AboutDiagnosticsProps struct {
	Zh bool

	Version string
	// RenderUpdateRow is an optional host slot rendered under Version (the self-updater UI is host-owned).
	RenderUpdateRow func()

	CLI            CommandLineState
	OnCLIInstall   func()
	OnCLIRemove    func()
	OnCLIReplace   func()
	StorageBackend string // "localFs" | "s3" | "memory" | ""
	Paths          []DataPath
	OnCopy         func(path string)
	OnReveal       func(path string) // nil hides the Reveal buttons
}

func backendLabel(zh bool, backend string) string {
	switch backend {
	case "s3":
		return "S3"
	case "memory":
		return tr(zh, "In memory", "内存")
	default:
		return tr(zh, "Local filesystem", "本地文件系统")
	}
}

// AboutDiagnostics renders `settings-updates-panel`: Version, the `vibevalley` CLI install /
// replace / remove row, the storage backend and every data path with Copy & Reveal callbacks.
func AboutDiagnostics(p design.Palette, props AboutDiagnosticsProps) {
	myui.Column().
		Label("settings-updates-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			Group(p, locales.SettingsDataAbout(), "", func() {
				cliShown := props.CLI.Supported
				Row(p, tr(props.Zh, "Version", "版本"), tr(props.Zh, "The build you are running", "当前运行的版本"), props.RenderUpdateRow == nil && !cliShown, func() {
					myui.Box().
						Style(style.PaddingX(8), style.PaddingY(2), style.Radius(design.DefaultRadii.MD), style.BorderWidth(1), style.BorderColor(p.Line), style.Background(p.Side)).
						Children(func() { mono(p, props.Version, 12, p.Ink).Label("about-version") })
				})
				if props.RenderUpdateRow != nil {
					props.RenderUpdateRow()
				}
				if cliShown {
					cliRow(p, props)
				}
			})
			Group(p, tr(props.Zh, "Storage", "存储"), "", func() {
				Row(p, tr(props.Zh, "Backend", "后端"), tr(props.Zh, "Where notes and attachments are persisted", "笔记与附件的持久化位置"), true, func() {
					design.TagWithIcon("folder", backendLabel(props.Zh, props.StorageBackend), design.TagToneNeutral, p).Label("data-storage-backend")
				})
			})
			if len(props.Paths) > 0 {
				Group(p, tr(props.Zh, "Files", "文件"), "", func() {
					for i, dp := range props.Paths {
						pathRow(p, props, dp, i == len(props.Paths)-1)
					}
				})
			}
		})
}

func cliRow(p design.Palette, props AboutDiagnosticsProps) {
	cli := props.CLI
	hint := tr(props.Zh, "Put `vibevalley` on your PATH to drive the workbench from a terminal", "把 `vibevalley` 放进 PATH，在终端里驱动工作台")
	if cli.Error != "" {
		hint = cli.Error
	} else if cli.Installed && cli.Path != "" {
		hint = cli.Path
	}
	Row(p, tr(props.Zh, "Command line", "命令行工具"), hint, true, func() {
		myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			call := func(fn func()) func() {
				return func() {
					if fn != nil && !cli.Busy {
						fn()
					}
				}
			}
			switch {
			case !cli.Installed:
				design.ActionButton(tr(props.Zh, "Install", "安装"), design.ButtonPrimary, p).
					Label("about-cli-install").OnClick(call(props.OnCLIInstall))
			default:
				design.Tag(tr(props.Zh, "Installed", "已安装"), design.TagToneOk, p).Label("about-cli-status")
				if cli.Outdated {
					design.ActionButton(tr(props.Zh, "Replace", "替换"), design.ButtonSecondary, p).
						Label("about-cli-replace").OnClick(call(props.OnCLIReplace))
				}
				design.ActionButton(tr(props.Zh, "Remove", "移除"), design.ButtonSecondary, p).
					Label("about-cli-remove").OnClick(call(props.OnCLIRemove))
			}
		})
	})
}

func pathRow(p design.Palette, props AboutDiagnosticsProps, dp DataPath, last bool) {
	key := dp.Key
	if key == "" {
		key = dp.Label
	}
	Row(p, dp.Label, dp.Hint, last, func() {
		myui.Row().Style(style.Gap(6), style.Align(style.Center), style.MaxWidth(420), style.MinWidth(0)).Children(func() {
			myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				design.MiddlePathText(dp.Path,
					design.FontMono(), style.FontSize(11), style.TextColor(p.Muted),
				).Label("data-path-" + key)
			})
			design.IconButton("copy", tr(props.Zh, "Copy path", "复制路径"), false, p).
				Label("data-path-copy-" + key).
				OnClick(func() {
					if props.OnCopy != nil {
						props.OnCopy(dp.Path)
					}
				})
			if props.OnReveal != nil {
				design.IconButton("open", tr(props.Zh, "Reveal in Finder", "在访达中显示"), false, p).
					Label("data-path-reveal-" + key).
					OnClick(func() { props.OnReveal(dp.Path) })
			}
		})
	})
}
