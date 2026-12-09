package host

import (
	"bytes"
	"encoding/json"
	"fmt"
	"vibevalley.dev/vibevalley/internal/protocol"
	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
)

type HostIslandSettings struct {
	IslandEnabled       bool                             `json:"islandEnabled"`
	IslandTriggerMode   HostIslandTriggerMode            `json:"islandTriggerMode"`
	IslandCompactStyle  HostIslandCompactStyle           `json:"islandCompactStyle"`
	IslandRedactDetails bool                             `json:"islandRedactDetails"`
	IslandAgentPolicies map[string]HostIslandAgentPolicy `json:"islandAgentPolicies"`
}

func (s HostIslandSettings) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		IslandEnabled       bool                             `json:"islandEnabled"`
		IslandTriggerMode   HostIslandTriggerMode            `json:"islandTriggerMode"`
		IslandCompactStyle  HostIslandCompactStyle           `json:"islandCompactStyle"`
		IslandRedactDetails bool                             `json:"islandRedactDetails"`
		IslandAgentPolicies map[string]HostIslandAgentPolicy `json:"islandAgentPolicies"`
	}{
		IslandEnabled:       s.IslandEnabled,
		IslandTriggerMode:   s.IslandTriggerMode,
		IslandCompactStyle:  s.IslandCompactStyle,
		IslandRedactDetails: s.IslandRedactDetails,
		IslandAgentPolicies: protocol.NonNilMap(s.IslandAgentPolicies),
	})
}

// HostInfo is what the native host is and the settings it keeps (host.info), flattening HostIslandSettings.
type HostInfo struct {
	Version          string             `json:"version"`
	TitleBar         HostTitleBar       `json:"titleBar"`
	MonoFont         string             `json:"monoFont"`
	MonoFonts        []string           `json:"monoFonts"`
	TerminalFontSize float32            `json:"terminalFontSize"`
	UiFontSize       float32            `json:"uiFontSize"`
	Theme            HostThemeChoice    `json:"theme"`
	Motion           HostMotionChoice   `json:"motion"`
	Island           HostIslandSettings `json:"-"`
	Capabilities     []HostCapability   `json:"capabilities"`
}

func (h HostInfo) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Version             string                           `json:"version"`
		TitleBar            HostTitleBar                     `json:"titleBar"`
		MonoFont            string                           `json:"monoFont"`
		MonoFonts           []string                         `json:"monoFonts"`
		TerminalFontSize    float32                          `json:"terminalFontSize"`
		UiFontSize          float32                          `json:"uiFontSize"`
		Theme               HostThemeChoice                  `json:"theme"`
		Motion              HostMotionChoice                 `json:"motion"`
		IslandEnabled       bool                             `json:"islandEnabled"`
		IslandTriggerMode   HostIslandTriggerMode            `json:"islandTriggerMode"`
		IslandCompactStyle  HostIslandCompactStyle           `json:"islandCompactStyle"`
		IslandRedactDetails bool                             `json:"islandRedactDetails"`
		IslandAgentPolicies map[string]HostIslandAgentPolicy `json:"islandAgentPolicies"`
		Capabilities        []HostCapability                 `json:"capabilities"`
	}{
		Version:             h.Version,
		TitleBar:            h.TitleBar,
		MonoFont:            h.MonoFont,
		MonoFonts:           protocol.NonNilSlice(h.MonoFonts),
		TerminalFontSize:    h.TerminalFontSize,
		UiFontSize:          h.UiFontSize,
		Theme:               h.Theme,
		Motion:              h.Motion,
		IslandEnabled:       h.Island.IslandEnabled,
		IslandTriggerMode:   h.Island.IslandTriggerMode,
		IslandCompactStyle:  h.Island.IslandCompactStyle,
		IslandRedactDetails: h.Island.IslandRedactDetails,
		IslandAgentPolicies: protocol.NonNilMap(h.Island.IslandAgentPolicies),
		Capabilities:        protocol.NonNilSlice(h.Capabilities),
	})
}

func (h *HostInfo) UnmarshalJSON(data []byte) error {
	var raw struct {
		Version             string                           `json:"version"`
		TitleBar            HostTitleBar                     `json:"titleBar"`
		MonoFont            string                           `json:"monoFont"`
		MonoFonts           []string                         `json:"monoFonts"`
		TerminalFontSize    float32                          `json:"terminalFontSize"`
		UiFontSize          float32                          `json:"uiFontSize"`
		Theme               HostThemeChoice                  `json:"theme"`
		Motion              HostMotionChoice                 `json:"motion"`
		IslandEnabled       bool                             `json:"islandEnabled"`
		IslandTriggerMode   HostIslandTriggerMode            `json:"islandTriggerMode"`
		IslandCompactStyle  HostIslandCompactStyle           `json:"islandCompactStyle"`
		IslandRedactDetails bool                             `json:"islandRedactDetails"`
		IslandAgentPolicies map[string]HostIslandAgentPolicy `json:"islandAgentPolicies"`
		Capabilities        []HostCapability                 `json:"capabilities"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*h = HostInfo{
		Version:          raw.Version,
		TitleBar:         raw.TitleBar,
		MonoFont:         raw.MonoFont,
		MonoFonts:        raw.MonoFonts,
		TerminalFontSize: raw.TerminalFontSize,
		UiFontSize:       raw.UiFontSize,
		Theme:            raw.Theme,
		Motion:           raw.Motion,
		Island: HostIslandSettings{
			IslandEnabled:       raw.IslandEnabled,
			IslandTriggerMode:   raw.IslandTriggerMode,
			IslandCompactStyle:  raw.IslandCompactStyle,
			IslandRedactDetails: raw.IslandRedactDetails,
			IslandAgentPolicies: raw.IslandAgentPolicies,
		},
		Capabilities: raw.Capabilities,
	}
	return nil
}

type HostFontSettings struct {
	MonoFont         string  `json:"monoFont"`
	TerminalFontSize float32 `json:"terminalFontSize"`
	UiFontSize       float32 `json:"uiFontSize"`
}

type HostOpenedTerminal struct {
	TerminalId string `json:"terminalId"`
}

type HostSavedFile struct {
	Saved bool `json:"saved"`
}

type HostFileBytes struct {
	Data string `json:"data"`
	Kind string `json:"type"`
	Name string `json:"name"`
}

type HostAssetsDir struct {
	Path string `json:"path"`
}

type HostHex struct {
	Hex string `json:"hex"`
}

type UpdateManual string

const (
	UpdateManualDiskImage    UpdateManual = "diskImage"
	UpdateManualTranslocated UpdateManual = "translocated"
	UpdateManualReadOnly     UpdateManual = "readOnly"
	UpdateManualNoBuild      UpdateManual = "noBuild"
)

var AllUpdateManuals = []UpdateManual{
	UpdateManualDiskImage,
	UpdateManualTranslocated,
	UpdateManualReadOnly,
	UpdateManualNoBuild,
}

func ParseUpdateManual(s string) (UpdateManual, bool) {
	switch UpdateManual(s) {
	case UpdateManualDiskImage, UpdateManualTranslocated, UpdateManualReadOnly, UpdateManualNoBuild:
		return UpdateManual(s), true
	default:
		return "", false
	}
}

func (m *UpdateManual) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "UpdateManual", ParseUpdateManual, m)
}

type UpdateFailureKind string

const (
	UpdateFailureKindNetwork    UpdateFailureKind = "network"
	UpdateFailureKindRateLimit  UpdateFailureKind = "rateLimit"
	UpdateFailureKindIntegrity  UpdateFailureKind = "integrity"
	UpdateFailureKindSignature  UpdateFailureKind = "signature"
	UpdateFailureKindPermission UpdateFailureKind = "permission"
	UpdateFailureKindInstall    UpdateFailureKind = "install"
	UpdateFailureKindUnknown    UpdateFailureKind = "unknown"
)

var AllUpdateFailureKinds = []UpdateFailureKind{
	UpdateFailureKindNetwork,
	UpdateFailureKindRateLimit,
	UpdateFailureKindIntegrity,
	UpdateFailureKindSignature,
	UpdateFailureKindPermission,
	UpdateFailureKindInstall,
	UpdateFailureKindUnknown,
}

func ParseUpdateFailureKind(s string) (UpdateFailureKind, bool) {
	switch UpdateFailureKind(s) {
	case UpdateFailureKindNetwork,
		UpdateFailureKindRateLimit,
		UpdateFailureKindIntegrity,
		UpdateFailureKindSignature,
		UpdateFailureKindPermission,
		UpdateFailureKindInstall,
		UpdateFailureKindUnknown:
		return UpdateFailureKind(s), true
	default:
		return "", false
	}
}

func (k *UpdateFailureKind) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "UpdateFailureKind", ParseUpdateFailureKind, k)
}

type UpdateStateTag string

const (
	UpdateStateTagDisabled    UpdateStateTag = "disabled"
	UpdateStateTagIdle        UpdateStateTag = "idle"
	UpdateStateTagChecking    UpdateStateTag = "checking"
	UpdateStateTagDownloading UpdateStateTag = "downloading"
	UpdateStateTagVerifying   UpdateStateTag = "verifying"
	UpdateStateTagReady       UpdateStateTag = "ready"
	UpdateStateTagInstalling  UpdateStateTag = "installing"
	UpdateStateTagManual      UpdateStateTag = "manual"
	UpdateStateTagFailed      UpdateStateTag = "failed"
)

type UpdateStateDisabled struct {
	Version string `json:"version"`
}

type UpdateStateIdle struct {
	Version   string `json:"version"`
	CheckedAt *int64 `json:"checkedAt,omitempty"`
}

type UpdateStateChecking struct {
	Version string `json:"version"`
}

type UpdateStateDownloading struct {
	Version         string  `json:"version"`
	Next            string  `json:"next"`
	Percent         uint8   `json:"percent"`
	DownloadedBytes uint64  `json:"downloadedBytes"`
	TotalBytes      uint64  `json:"totalBytes"`
	SpeedBps        *uint64 `json:"speedBps,omitempty"`
}

type UpdateStateVerifying struct {
	Version string `json:"version"`
	Next    string `json:"next"`
}

type UpdateStateReady struct {
	Version string   `json:"version"`
	Next    string   `json:"next"`
	Notes   []string `json:"notes"`
	NewFarm bool     `json:"newFarm"`
	Page    string   `json:"page"`
}

type UpdateStateInstalling struct {
	Version string `json:"version"`
	Next    string `json:"next"`
}

type UpdateStateManual struct {
	Version string       `json:"version"`
	Next    string       `json:"next"`
	Why     UpdateManual `json:"why"`
	Page    string       `json:"page"`
}

type UpdateStateFailed struct {
	Version string             `json:"version"`
	Why     string             `json:"why"`
	Kind    *UpdateFailureKind `json:"kind,omitempty"`
	Page    *string            `json:"page,omitempty"`
}

// UpdateState is internally tagged by "_tag" (camelCase).
type UpdateState struct {
	Tag         UpdateStateTag
	Disabled    *UpdateStateDisabled
	Idle        *UpdateStateIdle
	Checking    *UpdateStateChecking
	Downloading *UpdateStateDownloading
	Verifying   *UpdateStateVerifying
	Ready       *UpdateStateReady
	Installing  *UpdateStateInstalling
	Manual      *UpdateStateManual
	Failed      *UpdateStateFailed
}

func (u UpdateState) MarshalJSON() ([]byte, error) {
	switch u.Tag {
	case UpdateStateTagDisabled:
		if u.Disabled == nil {
			return nil, fmt.Errorf("UpdateState(disabled): nil payload")
		}
		return json.Marshal(struct {
			Tag     UpdateStateTag `json:"_tag"`
			Version string         `json:"version"`
		}{Tag: u.Tag, Version: u.Disabled.Version})
	case UpdateStateTagIdle:
		if u.Idle == nil {
			return nil, fmt.Errorf("UpdateState(idle): nil payload")
		}
		return json.Marshal(struct {
			Tag       UpdateStateTag `json:"_tag"`
			Version   string         `json:"version"`
			CheckedAt *int64         `json:"checkedAt,omitempty"`
		}{Tag: u.Tag, Version: u.Idle.Version, CheckedAt: u.Idle.CheckedAt})
	case UpdateStateTagChecking:
		if u.Checking == nil {
			return nil, fmt.Errorf("UpdateState(checking): nil payload")
		}
		return json.Marshal(struct {
			Tag     UpdateStateTag `json:"_tag"`
			Version string         `json:"version"`
		}{Tag: u.Tag, Version: u.Checking.Version})
	case UpdateStateTagDownloading:
		if u.Downloading == nil {
			return nil, fmt.Errorf("UpdateState(downloading): nil payload")
		}
		return json.Marshal(struct {
			Tag             UpdateStateTag `json:"_tag"`
			Version         string         `json:"version"`
			Next            string         `json:"next"`
			Percent         uint8          `json:"percent"`
			DownloadedBytes uint64         `json:"downloadedBytes"`
			TotalBytes      uint64         `json:"totalBytes"`
			SpeedBps        *uint64        `json:"speedBps,omitempty"`
		}{
			Tag:             u.Tag,
			Version:         u.Downloading.Version,
			Next:            u.Downloading.Next,
			Percent:         u.Downloading.Percent,
			DownloadedBytes: u.Downloading.DownloadedBytes,
			TotalBytes:      u.Downloading.TotalBytes,
			SpeedBps:        u.Downloading.SpeedBps,
		})
	case UpdateStateTagVerifying:
		if u.Verifying == nil {
			return nil, fmt.Errorf("UpdateState(verifying): nil payload")
		}
		return json.Marshal(struct {
			Tag     UpdateStateTag `json:"_tag"`
			Version string         `json:"version"`
			Next    string         `json:"next"`
		}{Tag: u.Tag, Version: u.Verifying.Version, Next: u.Verifying.Next})
	case UpdateStateTagReady:
		if u.Ready == nil {
			return nil, fmt.Errorf("UpdateState(ready): nil payload")
		}
		return json.Marshal(struct {
			Tag     UpdateStateTag `json:"_tag"`
			Version string         `json:"version"`
			Next    string         `json:"next"`
			Notes   []string       `json:"notes"`
			NewFarm bool           `json:"newFarm"`
			Page    string         `json:"page"`
		}{
			Tag:     u.Tag,
			Version: u.Ready.Version,
			Next:    u.Ready.Next,
			Notes:   protocol.NonNilSlice(u.Ready.Notes),
			NewFarm: u.Ready.NewFarm,
			Page:    u.Ready.Page,
		})
	case UpdateStateTagInstalling:
		if u.Installing == nil {
			return nil, fmt.Errorf("UpdateState(installing): nil payload")
		}
		return json.Marshal(struct {
			Tag     UpdateStateTag `json:"_tag"`
			Version string         `json:"version"`
			Next    string         `json:"next"`
		}{Tag: u.Tag, Version: u.Installing.Version, Next: u.Installing.Next})
	case UpdateStateTagManual:
		if u.Manual == nil {
			return nil, fmt.Errorf("UpdateState(manual): nil payload")
		}
		return json.Marshal(struct {
			Tag     UpdateStateTag `json:"_tag"`
			Version string         `json:"version"`
			Next    string         `json:"next"`
			Why     UpdateManual   `json:"why"`
			Page    string         `json:"page"`
		}{Tag: u.Tag, Version: u.Manual.Version, Next: u.Manual.Next, Why: u.Manual.Why, Page: u.Manual.Page})
	case UpdateStateTagFailed:
		if u.Failed == nil {
			return nil, fmt.Errorf("UpdateState(failed): nil payload")
		}
		return json.Marshal(struct {
			Tag     UpdateStateTag     `json:"_tag"`
			Version string             `json:"version"`
			Why     string             `json:"why"`
			Kind    *UpdateFailureKind `json:"kind,omitempty"`
			Page    *string            `json:"page,omitempty"`
		}{Tag: u.Tag, Version: u.Failed.Version, Why: u.Failed.Why, Kind: u.Failed.Kind, Page: u.Failed.Page})
	default:
		return nil, fmt.Errorf("UpdateState: invalid _tag %q", u.Tag)
	}
}

func (u *UpdateState) UnmarshalJSON(data []byte) error {
	var tag struct {
		Tag UpdateStateTag `json:"_tag"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Tag {
	case UpdateStateTagDisabled:
		var v UpdateStateDisabled
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Disabled: &v}
		return nil
	case UpdateStateTagIdle:
		var v UpdateStateIdle
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Idle: &v}
		return nil
	case UpdateStateTagChecking:
		var v UpdateStateChecking
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Checking: &v}
		return nil
	case UpdateStateTagDownloading:
		var v UpdateStateDownloading
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Downloading: &v}
		return nil
	case UpdateStateTagVerifying:
		var v UpdateStateVerifying
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Verifying: &v}
		return nil
	case UpdateStateTagReady:
		var v UpdateStateReady
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Ready: &v}
		return nil
	case UpdateStateTagInstalling:
		var v UpdateStateInstalling
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Installing: &v}
		return nil
	case UpdateStateTagManual:
		var v UpdateStateManual
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Manual: &v}
		return nil
	case UpdateStateTagFailed:
		var v UpdateStateFailed
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Failed: &v}
		return nil
	default:
		return fmt.Errorf("UpdateState: invalid _tag %q", tag.Tag)
	}
}

type HostDevToolsVisibility struct {
	Visible bool `json:"visible"`
}

type HostInspectorFrame struct {
	Inspecting bool                           `json:"inspecting"`
	Selection  *vdpproto.VdpUiInspectAtResult `json:"selection"`
}

type HostFarmKey string

const (
	HostFarmKeyDown HostFarmKey = "down"
	HostFarmKeyX    HostFarmKey = "x"
)

var AllHostFarmKeys = []HostFarmKey{HostFarmKeyDown, HostFarmKeyX}

func ParseHostFarmKey(s string) (HostFarmKey, bool) {
	switch HostFarmKey(s) {
	case HostFarmKeyDown, HostFarmKeyX:
		return HostFarmKey(s), true
	default:
		return "", false
	}
}

func (k *HostFarmKey) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostFarmKey", ParseHostFarmKey, k)
}

// ---------------------------------------------------------------------------
// HostOp (adjacently tagged: { "op": "host.*", "payload"?: ... })
// ---------------------------------------------------------------------------

type HostOpName string

const (
	HostOpInfo             HostOpName = "host.info"
	HostOpUpdateState      HostOpName = "host.updateState"
	HostOpUpdateCheck      HostOpName = "host.updateCheck"
	HostOpUpdateInstall    HostOpName = "host.updateInstall"
	HostOpCliState         HostOpName = "host.cliState"
	HostOpCliInstall       HostOpName = "host.cliInstall"
	HostOpCliRemove        HostOpName = "host.cliRemove"
	HostOpCliReplace       HostOpName = "host.cliReplace"
	HostOpFont             HostOpName = "host.font"
	HostOpNotify           HostOpName = "host.notify"
	HostOpTray             HostOpName = "host.tray"
	HostOpLocale           HostOpName = "host.locale"
	HostOpReveal           HostOpName = "host.reveal"
	HostOpTheme            HostOpName = "host.theme"
	HostOpMotion           HostOpName = "host.motion"
	HostOpIsland           HostOpName = "host.island"
	HostOpOpenTerminal     HostOpName = "host.openTerminal"
	HostOpOpenUrl          HostOpName = "host.openUrl"
	HostOpOpenFile         HostOpName = "host.openFile"
	HostOpPickFile         HostOpName = "host.pickFile"
	HostOpPickFolder       HostOpName = "host.pickFolder"
	HostOpSaveFile         HostOpName = "host.saveFile"
	HostOpSpeechState      HostOpName = "host.speechState"
	HostOpSpeechStart      HostOpName = "host.speechStart"
	HostOpSpeechStop       HostOpName = "host.speechStop"
	HostOpAsrState         HostOpName = "host.asrState"
	HostOpAsrStart         HostOpName = "host.asrStart"
	HostOpAsrStop          HostOpName = "host.asrStop"
	HostOpVoiceState       HostOpName = "host.voiceState"
	HostOpVoiceStart       HostOpName = "host.voiceStart"
	HostOpVoiceStop        HostOpName = "host.voiceStop"
	HostOpVoiceMute        HostOpName = "host.voiceMute"
	HostOpVoiceSay         HostOpName = "host.voiceSay"
	HostOpPlayAudio        HostOpName = "host.playAudio"
	HostOpPlaySound        HostOpName = "host.playSound"
	HostOpStopAudio        HostOpName = "host.stopAudio"
	HostOpReadFile         HostOpName = "host.readFile"
	HostOpAssetsDir        HostOpName = "host.assetsDir"
	HostOpSha256           HostOpName = "host.sha256"
	HostOpRandomBytes      HostOpName = "host.randomBytes"
	HostOpQr               HostOpName = "host.qr"
	HostOpAppletList       HostOpName = "host.appletList"
	HostOpAppletInstall    HostOpName = "host.appletInstall"
	HostOpAppletUninstall  HostOpName = "host.appletUninstall"
	HostOpAppletOpen       HostOpName = "host.appletOpen"
	HostOpCaptureWebView   HostOpName = "host.captureWebView"
	HostOpVdpDiscover      HostOpName = "host.vdpDiscover"
	HostOpVdpCall          HostOpName = "host.vdpCall"
	HostOpCodeCommitFiles  HostOpName = "host.codeCommitFiles"
	HostOpCodeSearchFiles  HostOpName = "host.codeSearchFiles"
	HostOpVideoDefaultRoot HostOpName = "host.videoDefaultRoot"
	HostOpVideoScan        HostOpName = "host.videoScan"
	HostOpVideoInit        HostOpName = "host.videoInit"
	HostOpVideoReadFile    HostOpName = "host.videoReadFile"
	HostOpVideoWriteFile   HostOpName = "host.videoWriteFile"
	HostOpVideoExportFrame HostOpName = "host.videoExportFrame"
	HostOpVideoExportMp4   HostOpName = "host.videoExportMp4"
)

// HostOp represents every host.* bridge call answered by the native shell, decoded once at the boundary.
type HostOp struct {
	Op               HostOpName
	Font             *HostFontPayload
	Notify           *HostNotifyPayload
	Tray             *HostTrayPayload
	Locale           *protocol.Locale
	Reveal           *string
	Theme            *HostThemeChoice
	Motion           *HostMotionChoice
	Island           *HostIslandPayload
	OpenTerminal     *HostOpenTerminalPayload
	OpenUrl          *HostOpenUrlPayload
	OpenFile         *HostOpenFilePayload
	SaveFile         *HostSaveFilePayload
	IdPayload        *HostIdPayload // SpeechState/Start/Stop, AsrState/Start/Stop, VoiceState/Start/Stop
	VoiceMute        *HostVoiceMutePayload
	VoiceSay         *HostVoiceSayPayload
	PlayAudio        *HostPlayAudioPayload
	PlaySound        *HostPlaySoundPayload
	ReadFile         *HostReadFilePayload
	Sha256           *HostSha256Payload
	RandomBytes      *HostRandomBytesPayload
	Qr               *HostQrPayload
	AppletInstall    *HostAppletInstallPayload
	AppletId         *HostAppletIdPayload // AppletUninstall, AppletOpen
	CaptureWebView   *HostCaptureWebViewPayload
	VdpDiscover      *HostVdpDiscoverPayload
	VdpCall          *HostVdpCallPayload
	CodeCommitFiles  *HostCodeCommitFilesPayload
	CodeSearchFiles  *HostCodeSearchFilesPayload
	VideoScan        *HostVideoScanPayload
	VideoInit        *HostVideoInitPayload
	VideoReadFile    *HostVideoReadFilePayload
	VideoWriteFile   *HostVideoWriteFilePayload
	VideoExportFrame *HostVideoExportFramePayload
	VideoExportMp4   *HostVideoExportMp4Payload
}

// IsKnownHostOp reports whether op is a registered host.* endpoint in protocol.HostEndpoints.
func IsKnownHostOp(op string) bool {
	_, ok := protocol.HostEndpoint(op)
	return ok
}

func (o HostOp) OpName() string { return string(o.Op) }

func (o HostOp) MarshalJSON() ([]byte, error) {
	marshalUnit := func() ([]byte, error) {
		return json.Marshal(struct {
			Op HostOpName `json:"op"`
		}{Op: o.Op})
	}
	marshalWith := func(payload any) ([]byte, error) {
		return json.Marshal(struct {
			Op      HostOpName `json:"op"`
			Payload any        `json:"payload"`
		}{Op: o.Op, Payload: payload})
	}
	switch o.Op {
	case HostOpInfo, HostOpUpdateState, HostOpUpdateCheck, HostOpUpdateInstall,
		HostOpCliState, HostOpCliInstall, HostOpCliRemove, HostOpCliReplace,
		HostOpPickFile, HostOpPickFolder, HostOpStopAudio, HostOpAssetsDir,
		HostOpAppletList, HostOpVideoDefaultRoot:
		return marshalUnit()
	case HostOpFont:
		if o.Font == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.Font)
	case HostOpNotify:
		if o.Notify == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.Notify)
	case HostOpTray:
		if o.Tray == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.Tray)
	case HostOpLocale:
		if o.Locale == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(*o.Locale)
	case HostOpReveal:
		if o.Reveal == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(*o.Reveal)
	case HostOpTheme:
		if o.Theme == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(*o.Theme)
	case HostOpMotion:
		if o.Motion == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(*o.Motion)
	case HostOpIsland:
		if o.Island == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.Island)
	case HostOpOpenTerminal:
		if o.OpenTerminal == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.OpenTerminal)
	case HostOpOpenUrl:
		if o.OpenUrl == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.OpenUrl)
	case HostOpOpenFile:
		if o.OpenFile == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.OpenFile)
	case HostOpSaveFile:
		if o.SaveFile == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.SaveFile)
	case HostOpSpeechState, HostOpSpeechStart, HostOpSpeechStop,
		HostOpAsrState, HostOpAsrStart, HostOpAsrStop,
		HostOpVoiceState, HostOpVoiceStart, HostOpVoiceStop:
		if o.IdPayload == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.IdPayload)
	case HostOpVoiceMute:
		if o.VoiceMute == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VoiceMute)
	case HostOpVoiceSay:
		if o.VoiceSay == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VoiceSay)
	case HostOpPlayAudio:
		if o.PlayAudio == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.PlayAudio)
	case HostOpPlaySound:
		if o.PlaySound == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.PlaySound)
	case HostOpReadFile:
		if o.ReadFile == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.ReadFile)
	case HostOpSha256:
		if o.Sha256 == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.Sha256)
	case HostOpRandomBytes:
		if o.RandomBytes == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.RandomBytes)
	case HostOpQr:
		if o.Qr == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.Qr)
	case HostOpAppletInstall:
		if o.AppletInstall == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.AppletInstall)
	case HostOpAppletUninstall, HostOpAppletOpen:
		if o.AppletId == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.AppletId)
	case HostOpCaptureWebView:
		if o.CaptureWebView == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.CaptureWebView)
	case HostOpVdpDiscover:
		if o.VdpDiscover == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VdpDiscover)
	case HostOpVdpCall:
		if o.VdpCall == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VdpCall)
	case HostOpCodeCommitFiles:
		if o.CodeCommitFiles == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.CodeCommitFiles)
	case HostOpCodeSearchFiles:
		if o.CodeSearchFiles == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.CodeSearchFiles)
	case HostOpVideoScan:
		if o.VideoScan == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VideoScan)
	case HostOpVideoInit:
		if o.VideoInit == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VideoInit)
	case HostOpVideoReadFile:
		if o.VideoReadFile == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VideoReadFile)
	case HostOpVideoWriteFile:
		if o.VideoWriteFile == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VideoWriteFile)
	case HostOpVideoExportFrame:
		if o.VideoExportFrame == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VideoExportFrame)
	case HostOpVideoExportMp4:
		if o.VideoExportMp4 == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VideoExportMp4)
	default:
		return nil, fmt.Errorf("HostOp: invalid op %q", o.Op)
	}
}

func (o *HostOp) UnmarshalJSON(data []byte) error {
	var env struct {
		Op      string          `json:"op"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return err
	}
	decoded, err := HostOpFromWire(env.Op, env.Payload)
	if err != nil {
		return err
	}
	*o = decoded
	return nil
}

type HostOpDecodeErrorKind string

const (
	HostOpDecodeErrorUnknownOp         HostOpDecodeErrorKind = "unknownOp"
	HostOpDecodeErrorUnexpectedPayload HostOpDecodeErrorKind = "unexpectedPayload"
	HostOpDecodeErrorInvalidPayload    HostOpDecodeErrorKind = "invalidPayload"
)

// HostOpDecodeError is the typed decode error returned by HostOpFromWire.
type HostOpDecodeError struct {
	Kind    HostOpDecodeErrorKind
	Op      string
	Message string
}

func (e *HostOpDecodeError) Error() string {
	switch e.Kind {
	case HostOpDecodeErrorUnknownOp:
		return fmt.Sprintf("the host has no op %s", e.Op)
	case HostOpDecodeErrorUnexpectedPayload:
		return fmt.Sprintf("%s takes no payload", e.Op)
	default:
		return e.Message
	}
}

// HostOpFromWire decodes a host.* op name and raw JSON payload into a typed HostOp.
func HostOpFromWire(op string, payload json.RawMessage) (HostOp, error) {
	expectEmpty := func() error {
		if protocol.IsEmptyOrNullJSONObject(payload) {
			return nil
		}
		return &HostOpDecodeError{Kind: HostOpDecodeErrorUnexpectedPayload, Op: op}
	}
	optObj := func() []byte {
		if protocol.IsNullJSON(payload) {
			return []byte("{}")
		}
		return payload
	}
	decodeWith := func(label string, raw []byte, dst any) error {
		if len(bytes.TrimSpace(raw)) == 0 {
			raw = []byte("null")
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			msg := err.Error()
			if label != "" {
				msg = fmt.Sprintf("%s: %s", label, msg)
			}
			return &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: msg}
		}
		return nil
	}
	decodeMsg := func(msg string, raw []byte, dst any) error {
		if len(bytes.TrimSpace(raw)) == 0 {
			raw = []byte("null")
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			return &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: msg}
		}
		return nil
	}

	switch HostOpName(op) {
	case HostOpInfo, HostOpUpdateState, HostOpUpdateCheck, HostOpUpdateInstall,
		HostOpCliState, HostOpCliInstall, HostOpCliRemove, HostOpCliReplace,
		HostOpPickFile, HostOpPickFolder, HostOpStopAudio, HostOpAssetsDir,
		HostOpAppletList, HostOpVideoDefaultRoot:
		if err := expectEmpty(); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpName(op)}, nil
	case HostOpFont:
		var v HostFontPayload
		if err := decodeWith("font", optObj(), &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpFont, Font: &v}, nil
	case HostOpNotify:
		var v HostNotifyPayload
		if err := decodeWith("notify", optObj(), &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpNotify, Notify: &v}, nil
	case HostOpTray:
		var raw struct {
			Title *string   `json:"title"`
			Lines *[]string `json:"lines"`
		}
		if err := decodeWith("", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Title == nil || raw.Lines == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "missing title or lines"}
		}
		return HostOp{Op: HostOpTray, Tray: &HostTrayPayload{Title: *raw.Title, Lines: *raw.Lines}}, nil
	case HostOpLocale:
		var v protocol.Locale
		if err := decodeMsg("locale is zh or en", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpLocale, Locale: &v}, nil
	case HostOpReveal:
		var v string
		if err := decodeMsg("reveal takes an absolute path", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpReveal, Reveal: &v}, nil
	case HostOpTheme:
		var v HostThemeChoice
		if err := decodeMsg("theme is light, dark or system", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpTheme, Theme: &v}, nil
	case HostOpMotion:
		var v HostMotionChoice
		if err := decodeMsg("motion is off, on or system", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpMotion, Motion: &v}, nil
	case HostOpIsland:
		if protocol.IsNullJSON(payload) {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "island: expected object"}
		}
		var v HostIslandPayload
		if err := decodeWith("island", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpIsland, Island: &v}, nil
	case HostOpOpenTerminal:
		var raw struct {
			Cwd     *string `json:"cwd"`
			Title   *string `json:"title"`
			Command *string `json:"command"`
		}
		if err := decodeWith("openTerminal", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Cwd == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "openTerminal: missing field cwd"}
		}
		return HostOp{Op: HostOpOpenTerminal, OpenTerminal: &HostOpenTerminalPayload{Cwd: *raw.Cwd, Title: raw.Title, Command: raw.Command}}, nil
	case HostOpOpenUrl:
		var raw struct {
			Url *string `json:"url"`
		}
		if err := decodeWith("openUrl", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Url == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "openUrl: missing field url"}
		}
		return HostOp{Op: HostOpOpenUrl, OpenUrl: &HostOpenUrlPayload{Url: *raw.Url}}, nil
	case HostOpOpenFile:
		var raw struct {
			Path     *string `json:"path"`
			Worktree *string `json:"worktree"`
		}
		if err := decodeWith("openFile", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Path == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "openFile: missing field path"}
		}
		return HostOp{Op: HostOpOpenFile, OpenFile: &HostOpenFilePayload{Path: *raw.Path, Worktree: raw.Worktree}}, nil
	case HostOpSaveFile:
		var raw struct {
			Path *string `json:"path"`
			Name *string `json:"name"`
		}
		if err := decodeWith("saveFile", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Path == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "saveFile: missing field path"}
		}
		return HostOp{Op: HostOpSaveFile, SaveFile: &HostSaveFilePayload{Path: *raw.Path, Name: raw.Name}}, nil
	case HostOpSpeechState, HostOpSpeechStart, HostOpSpeechStop,
		HostOpAsrState, HostOpAsrStart, HostOpAsrStop,
		HostOpVoiceState, HostOpVoiceStart, HostOpVoiceStop:
		label := op[len("host."):]
		var v HostIdPayload
		if err := decodeWith(label, optObj(), &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpName(op), IdPayload: &v}, nil
	case HostOpVoiceMute:
		var raw struct {
			ID    *string `json:"id"`
			Muted *bool   `json:"muted"`
		}
		if err := decodeMsg("voiceMute requires a boolean muted value", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Muted == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "voiceMute requires a boolean muted value"}
		}
		return HostOp{Op: HostOpVoiceMute, VoiceMute: &HostVoiceMutePayload{ID: raw.ID, Muted: *raw.Muted}}, nil
	case HostOpVoiceSay:
		var raw struct {
			ID   *string `json:"id"`
			Text *string `json:"text"`
		}
		if err := decodeMsg("voiceSay requires a text value", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Text == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "voiceSay requires a text value"}
		}
		return HostOp{Op: HostOpVoiceSay, VoiceSay: &HostVoiceSayPayload{ID: raw.ID, Text: *raw.Text}}, nil
	case HostOpPlayAudio:
		var raw struct {
			Path     *string  `json:"path"`
			Position *float64 `json:"position"`
		}
		if err := decodeMsg("playAudio requires a file path", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Path == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "playAudio requires a file path"}
		}
		return HostOp{Op: HostOpPlayAudio, PlayAudio: &HostPlayAudioPayload{Path: *raw.Path, Position: raw.Position}}, nil
	case HostOpPlaySound:
		var v HostPlaySoundPayload
		if err := decodeWith("playSound", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpPlaySound, PlaySound: &v}, nil
	case HostOpReadFile:
		var raw struct {
			Path *string `json:"path"`
		}
		if err := decodeWith("readFile", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Path == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "readFile: missing field path"}
		}
		return HostOp{Op: HostOpReadFile, ReadFile: &HostReadFilePayload{Path: *raw.Path}}, nil
	case HostOpSha256:
		var v HostSha256Payload
		if err := decodeWith("sha256", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpSha256, Sha256: &v}, nil
	case HostOpRandomBytes:
		var v HostRandomBytesPayload
		if err := decodeWith("randomBytes", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpRandomBytes, RandomBytes: &v}, nil
	case HostOpQr:
		var v HostQrPayload
		if err := decodeWith("qr", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpQr, Qr: &v}, nil
	case HostOpAppletInstall:
		var v HostAppletInstallPayload
		if err := decodeWith("appletInstall", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpAppletInstall, AppletInstall: &v}, nil
	case HostOpAppletUninstall:
		var v HostAppletIdPayload
		if err := decodeWith("appletUninstall", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpAppletUninstall, AppletId: &v}, nil
	case HostOpAppletOpen:
		var v HostAppletIdPayload
		if err := decodeWith("appletOpen", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpAppletOpen, AppletId: &v}, nil
	case HostOpCaptureWebView:
		var v HostCaptureWebViewPayload
		if err := decodeWith("captureWebView", optObj(), &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpCaptureWebView, CaptureWebView: &v}, nil
	case HostOpVdpDiscover:
		var v HostVdpDiscoverPayload
		if err := decodeWith("vdpDiscover", optObj(), &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpVdpDiscover, VdpDiscover: &v}, nil
	case HostOpVdpCall:
		var v HostVdpCallPayload
		if err := decodeWith("vdpCall", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpVdpCall, VdpCall: &v}, nil
	case HostOpCodeCommitFiles:
		var raw struct {
			CommitId *string `json:"commitId"`
		}
		if err := decodeWith("codeCommitFiles", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.CommitId == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "codeCommitFiles: missing field commitId"}
		}
		return HostOp{Op: HostOpCodeCommitFiles, CodeCommitFiles: &HostCodeCommitFilesPayload{CommitId: *raw.CommitId}}, nil
	case HostOpCodeSearchFiles:
		var raw struct {
			Query *string `json:"query"`
		}
		if err := decodeWith("codeSearchFiles", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Query == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "codeSearchFiles: missing field query"}
		}
		return HostOp{Op: HostOpCodeSearchFiles, CodeSearchFiles: &HostCodeSearchFilesPayload{Query: *raw.Query}}, nil
	case HostOpVideoScan:
		var raw struct {
			Root *string `json:"root"`
		}
		if err := decodeWith("videoScan", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Root == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "videoScan: missing field root"}
		}
		return HostOp{Op: HostOpVideoScan, VideoScan: &HostVideoScanPayload{Root: *raw.Root}}, nil
	case HostOpVideoInit:
		var v HostVideoInitPayload
		if err := decodeWith("videoInit", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpVideoInit, VideoInit: &v}, nil
	case HostOpVideoReadFile:
		var raw struct {
			Root *string `json:"root"`
			Path *string `json:"path"`
		}
		if err := decodeWith("videoReadFile", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Root == nil || raw.Path == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "videoReadFile: missing root or path"}
		}
		return HostOp{Op: HostOpVideoReadFile, VideoReadFile: &HostVideoReadFilePayload{Root: *raw.Root, Path: *raw.Path}}, nil
	case HostOpVideoWriteFile:
		var raw struct {
			Root    *string `json:"root"`
			Path    *string `json:"path"`
			Content *string `json:"content"`
		}
		if err := decodeWith("videoWriteFile", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Root == nil || raw.Path == nil || raw.Content == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "videoWriteFile: missing root, path, or content"}
		}
		return HostOp{Op: HostOpVideoWriteFile, VideoWriteFile: &HostVideoWriteFilePayload{Root: *raw.Root, Path: *raw.Path, Content: *raw.Content}}, nil
	case HostOpVideoExportFrame:
		var raw struct {
			Root     *string  `json:"root"`
			Entry    *string  `json:"entry"`
			TimeSecs *float64 `json:"timeSecs"`
			Dark     bool     `json:"dark"`
			OutPath  *string  `json:"outPath"`
		}
		if err := decodeWith("videoExportFrame", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Root == nil || raw.Entry == nil || raw.TimeSecs == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "videoExportFrame: missing root, entry, or timeSecs"}
		}
		return HostOp{Op: HostOpVideoExportFrame, VideoExportFrame: &HostVideoExportFramePayload{
			Root: *raw.Root, Entry: *raw.Entry, TimeSecs: *raw.TimeSecs, Dark: raw.Dark, OutPath: raw.OutPath,
		}}, nil
	case HostOpVideoExportMp4:
		var raw struct {
			Root    *string  `json:"root"`
			Entry   *string  `json:"entry"`
			Fps     *float64 `json:"fps"`
			Width   *uint32  `json:"width"`
			Height  *uint32  `json:"height"`
			Dark    bool     `json:"dark"`
			OutPath *string  `json:"outPath"`
		}
		if err := decodeWith("videoExportMp4", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Root == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "videoExportMp4: missing field root"}
		}
		return HostOp{Op: HostOpVideoExportMp4, VideoExportMp4: &HostVideoExportMp4Payload{
			Root: *raw.Root, Entry: raw.Entry, Fps: raw.Fps, Width: raw.Width, Height: raw.Height, Dark: raw.Dark, OutPath: raw.OutPath,
		}}, nil
	default:
		return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorUnknownOp, Op: op}
	}
}
