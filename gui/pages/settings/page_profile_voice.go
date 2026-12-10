package settings

import (
	"encoding/base64"
	"encoding/json"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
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

	s.RunRPCAsync("setting-get", 5*time.Second, protocol.EndpointSettingGet.Op(), nil, func(reply bridge.CallReply, err error) {
		var writes []func()
		pg.extraMu.Lock()
		pg.extra.settingsLoading = false
		pg.extra.settingsLoaded = true
		if err == nil && len(reply.Payload) > 0 {
			var st protocol.SettingsStatus
			if json.Unmarshal(reply.Payload, &st) == nil {
				writes = pg.applySettingsStatusLocked(&st, false)
			}
		}
		pg.extraMu.Unlock()
		flushWrites(writes)
		s.Bump()
	})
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
		pVal, gVal := st.Voice.Persona, st.Voice.Greeting
		writes = append(writes, func() {
			ex.voicePersona.Set(pVal)
			ex.voiceGreeting.Set(gVal)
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
	s.RunRPCAsync(opName+"-validate", 5*time.Second, protocol.EndpointSettingValidate.Op(), upd, func(vReply bridge.CallReply, vErr error) {
		if vErr != nil {
			if onErr != nil {
				onErr(vErr.Error())
			}
			return
		}
		if len(vReply.Payload) > 0 {
			var v protocol.Validation
			if json.Unmarshal(vReply.Payload, &v) == nil && strings.TrimSpace(v.Problem) != "" {
				if onErr != nil {
					onErr(v.Problem)
				}
				return
			}
		}
		s.RunRPCAsync(opName+"-update", 10*time.Second, protocol.EndpointSettingUpdate.Op(), upd, func(uReply bridge.CallReply, uErr error) {
			if uErr != nil {
				if onErr != nil {
					onErr(uErr.Error())
				}
				return
			}
			var st *protocol.SettingsStatus
			if len(uReply.Payload) > 0 {
				var parsed protocol.SettingsStatus
				if json.Unmarshal(uReply.Payload, &parsed) == nil {
					st = &parsed
				}
			}
			if onOK != nil {
				onOK(st)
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
		s.Bump()
	}
}

func (pg *Page) saveProfile(s *shell.Shell, onSaved func()) {
	pg.extraMu.Lock()
	ex := pg.extra
	name := strings.TrimSpace(ex.profileDisplayName.Peek())
	tagline := strings.TrimSpace(ex.profileTagline.Peek())
	preset := strings.TrimSpace(ex.profileAvatarPreset)
	attachID := strings.TrimSpace(ex.profileAvatarAttachID)
	ex.profileBusy = true
	ex.profileErr = ""
	ex.profileNotice = ""
	pg.extraMu.Unlock()
	if s != nil {
		s.Bump()
	}

	prof := &protocol.UserProfile{
		DisplayName:        &name,
		Tagline:            &tagline,
		AvatarPreset:       &preset,
		AvatarAttachmentId: &attachID,
	}
	pg.validateAndUpdateSettings(s, "profile-save", protocol.SettingsUpdate{Profile: prof}, func(st *protocol.SettingsStatus) {
		var writes []func()
		pg.extraMu.Lock()
		ex.profileBusy = false
		if st != nil {
			writes = pg.applySettingsStatusLocked(st, true)
		} else {
			ex.profileSavedDisplayName = name
			ex.profileSavedTagline = tagline
			ex.profileSavedPreset = preset
			ex.profileSavedAttachID = attachID
		}
		ex.profileNotice = tr(isZhLocale(s), "Profile saved", "个人资料已保存")
		pg.extraMu.Unlock()
		flushWrites(writes)
		if s != nil {
			s.Bump()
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
			s.Bump()
		}
	})
}

func (pg *Page) uploadProfileAvatar(s *shell.Shell) {
	if s == nil || s.Host == nil {
		return
	}
	zh := isZhLocale(s)
	s.Host.PickFilesAsync(tr(zh, "Choose avatar image", "选择头像图片"), false, func(paths []string) {
		if len(paths) == 0 {
			return
		}
		raw, err := os.ReadFile(paths[0])
		if err != nil {
			pg.extraMu.Lock()
			pg.extra.profileErr = err.Error()
			pg.extraMu.Unlock()
			s.Bump()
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
	s.Bump()

	req := protocol.AttachmentUpload{
		Name: name,
		Type: mimeType,
		Data: base64.StdEncoding.EncodeToString(raw),
	}
	s.RunRPCAsync("profile-avatar-upload", 15*time.Second, protocol.EndpointAttachmentCreate.Op(), req, func(reply bridge.CallReply, err error) {
		pg.extraMu.Lock()
		pg.extra.profileUploading = false
		if err != nil {
			pg.extra.profileErr = err.Error()
		} else {
			var att protocol.Attachment
			if len(reply.Payload) > 0 && json.Unmarshal(reply.Payload, &att) == nil && att.Id != "" {
				pg.extra.profileAvatarAttachID = att.Id
				pg.extra.profileAvatarPNG = append([]byte(nil), raw...)
			}
		}
		pg.extraMu.Unlock()
		s.Bump()
	})
}

func (pg *Page) renderProfilePanel(s *shell.Shell, p design.Palette) {
	pg.ensureSettingsStatusLoaded(s)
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
			pg.extraMu.Unlock()
			s.Bump()
		},
		OnUpload: func() {
			pg.uploadProfileAvatar(s)
		},
		OnClearCustom: func() {
			pg.extraMu.Lock()
			ex.profileAvatarAttachID = ""
			ex.profileAvatarPNG = nil
			pg.extraMu.Unlock()
			s.Bump()
		},
		OnSave: func() { pg.saveProfile(s, nil) },
		OnUndo: func() { pg.undoProfile(s) },
	}
	pg.extraMu.Unlock()
	ProfilePanel(p, props)
}

// --- Voice ---

func (pg *Page) isVoiceDirtyLocked(reactive bool) bool {
	ex := pg.extra
	var persona, greeting string
	if reactive {
		persona = ex.voicePersona.Get()
		greeting = ex.voiceGreeting.Get()
	} else {
		persona = ex.voicePersona.Peek()
		greeting = ex.voiceGreeting.Peek()
	}
	return persona != ex.voiceSavedPersona || greeting != ex.voiceSavedGreeting
}

func (pg *Page) undoVoice(s *shell.Shell) {
	pg.extraMu.Lock()
	ex := pg.extra
	persona := ex.voiceSavedPersona
	greeting := ex.voiceSavedGreeting
	ex.voiceErr = ""
	ex.voiceNotice = ""
	pg.extraMu.Unlock()
	ex.voicePersona.Set(persona)
	ex.voiceGreeting.Set(greeting)
	if s != nil {
		s.Bump()
	}
}

func (pg *Page) saveVoice(s *shell.Shell, onSaved func()) {
	pg.extraMu.Lock()
	ex := pg.extra
	persona := ex.voicePersona.Peek()
	greeting := ex.voiceGreeting.Peek()
	ex.voiceBusy = true
	ex.voiceErr = ""
	ex.voiceNotice = ""
	pg.extraMu.Unlock()
	if s != nil {
		s.Bump()
	}

	upd := protocol.SettingsUpdate{
		Voice: &protocol.SettingsUpdateVoice{
			Persona:  &persona,
			Greeting: &greeting,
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
		}
		ex.voiceNotice = tr(isZhLocale(s), "Voice settings saved", "语音设置已保存")
		pg.extraMu.Unlock()
		flushWrites(writes)
		if s != nil {
			s.Bump()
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
			s.Bump()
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

	s.RunRPCAsync("provider-voice-list", 5*time.Second, protocol.EndpointProviderVoiceList.Op(), protocol.ProviderVoiceRequest{
		Connection: connID,
		Revision:   rev,
	}, func(reply bridge.CallReply, err error) {
		pg.extraMu.Lock()
		pg.extra.voiceCatalogLoading = false
		pg.extra.voiceCatalogLoaded = true
		if err == nil && len(reply.Payload) > 0 {
			var listing protocol.ProviderVoiceListing
			if json.Unmarshal(reply.Payload, &listing) == nil {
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
		}
		pg.extraMu.Unlock()
		s.Bump()
	})
}

func (pg *Page) verifyVoiceMoss(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	pg.extraMu.Lock()
	pg.extra.voiceMoss = MossVerifyState{Busy: true}
	pg.extraMu.Unlock()
	s.Bump()

	s.RunRPCAsync("voice-moss-verify", 15*time.Second, protocol.EndpointVoiceMossVerify.Op(), nil, func(reply bridge.CallReply, err error) {
		pg.extraMu.Lock()
		if err != nil {
			pg.extra.voiceMoss = MossVerifyState{Checked: true, OK: false, Error: err.Error()}
		} else {
			var v protocol.Validation
			if len(reply.Payload) > 0 && json.Unmarshal(reply.Payload, &v) == nil && strings.TrimSpace(v.Problem) != "" {
				pg.extra.voiceMoss = MossVerifyState{Checked: true, OK: false, Error: v.Problem}
			} else {
				pg.extra.voiceMoss = MossVerifyState{Checked: true, OK: true}
			}
		}
		pg.extraMu.Unlock()
		s.Bump()
	})
}

func (pg *Page) verifyVoiceCall(s *shell.Shell) {
	if s == nil {
		return
	}
	pg.extraMu.Lock()
	pg.extra.voiceCallBusy = true
	pg.extraMu.Unlock()
	s.Bump()

	if s.Bridge != nil {
		s.RunRPCAsync("voice-call-verify", 5*time.Second, protocol.EndpointSettingGet.Op(), nil, func(reply bridge.CallReply, err error) {
			var writes []func()
			pg.extraMu.Lock()
			pg.extra.voiceCallBusy = false
			if err == nil && len(reply.Payload) > 0 {
				var st protocol.SettingsStatus
				if json.Unmarshal(reply.Payload, &st) == nil {
					writes = pg.applySettingsStatusLocked(&st, false)
				}
			}
			pg.extraMu.Unlock()
			flushWrites(writes)
			s.Bump()
		})
		return
	}
	pg.extraMu.Lock()
	pg.extra.voiceCallBusy = false
	pg.extraMu.Unlock()
	s.Bump()
}

func (pg *Page) renderVoicePanel(s *shell.Shell, p design.Palette) {
	pg.ensureSettingsStatusLoaded(s)
	pg.ensureProviderStatusLoaded(s)
	pg.ensureVoiceCatalogLoaded(s)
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
		Defaults:           defaults,
		Dirty:              dirty,
		Busy:               ex.voiceBusy,
		Error:              ex.voiceErr,
		Notice:             ex.voiceNotice,
		OnSave:             func() { pg.saveVoice(s, nil) },
		OnUndo:             func() { pg.undoVoice(s) },
		OnReset:            func() { s.Bump() },
	}
	pg.extraMu.Unlock()
	VoicePanel(p, props)
}
