package host

import (
	"encoding/json"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type HostVideoEngineKind string

const (
	HostVideoEngineKindStandalone HostVideoEngineKind = "standalone"
	HostVideoEngineKindDollyTsx   HostVideoEngineKind = "dollyTsx"
)

var AllHostVideoEngineKinds = []HostVideoEngineKind{
	HostVideoEngineKindStandalone,
	HostVideoEngineKindDollyTsx,
}

func ParseHostVideoEngineKind(s string) (HostVideoEngineKind, bool) {
	switch HostVideoEngineKind(s) {
	case HostVideoEngineKindStandalone, HostVideoEngineKindDollyTsx:
		return HostVideoEngineKind(s), true
	default:
		return "", false
	}
}

func (k *HostVideoEngineKind) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostVideoEngineKind", ParseHostVideoEngineKind, k)
}

// HostVideoFileKind intentionally uses PascalCase wire values matching Rust wire_types! without rename_all.
type HostVideoFileKind string

const (
	HostVideoFileKindManifest HostVideoFileKind = "Manifest"
	HostVideoFileKindScript   HostVideoFileKind = "Script"
	HostVideoFileKindSpec     HostVideoFileKind = "Spec"
	HostVideoFileKindAudio    HostVideoFileKind = "Audio"
	HostVideoFileKindAsset    HostVideoFileKind = "Asset"
	HostVideoFileKindOther    HostVideoFileKind = "Other"
)

var AllHostVideoFileKinds = []HostVideoFileKind{
	HostVideoFileKindManifest,
	HostVideoFileKindScript,
	HostVideoFileKindSpec,
	HostVideoFileKindAudio,
	HostVideoFileKindAsset,
	HostVideoFileKindOther,
}

func ParseHostVideoFileKind(s string) (HostVideoFileKind, bool) {
	switch HostVideoFileKind(s) {
	case HostVideoFileKindManifest,
		HostVideoFileKindScript,
		HostVideoFileKindSpec,
		HostVideoFileKindAudio,
		HostVideoFileKindAsset,
		HostVideoFileKindOther:
		return HostVideoFileKind(s), true
	default:
		return "", false
	}
}

func (k *HostVideoFileKind) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostVideoFileKind", ParseHostVideoFileKind, k)
}

type HostVideoSceneEntry struct {
	ID           string  `json:"id"`
	Label        string  `json:"label"`
	File         string  `json:"file"`
	StartSecs    float64 `json:"startSecs"`
	DurationSecs float64 `json:"durationSecs"`
}

type HostVideoAudioTrack struct {
	ID        string  `json:"id"`
	Label     string  `json:"label"`
	File      string  `json:"file"`
	StartSecs float64 `json:"startSecs"`
	Gain      float64 `json:"gain"`
}

type HostVideoProjectFile struct {
	Path       string            `json:"path"`
	Name       string            `json:"name"`
	Kind       HostVideoFileKind `json:"kind"`
	Bytes      uint64            `json:"bytes"`
	ModifiedMs uint64            `json:"modifiedMs"`
}

type HostVideoProject struct {
	Root         string                 `json:"root"`
	Name         string                 `json:"name"`
	HasManifest  bool                   `json:"hasManifest"`
	EngineKind   HostVideoEngineKind    `json:"engineKind"`
	Width        uint32                 `json:"width"`
	Height       uint32                 `json:"height"`
	Fps          float64                `json:"fps"`
	DurationSecs float64                `json:"durationSecs"`
	Entry        string                 `json:"entry"`
	ActiveEntry  *string                `json:"activeEntry,omitempty"`
	AudioWav     *string                `json:"audioWav,omitempty"`
	Scenes       []HostVideoSceneEntry  `json:"scenes"`
	AudioTracks  []HostVideoAudioTrack  `json:"audioTracks"`
	Files        []HostVideoProjectFile `json:"files"`
}

func (p HostVideoProject) MarshalJSON() ([]byte, error) {
	engine := p.EngineKind
	if engine == "" {
		engine = HostVideoEngineKindStandalone
	}
	return json.Marshal(struct {
		Root         string                 `json:"root"`
		Name         string                 `json:"name"`
		HasManifest  bool                   `json:"hasManifest"`
		EngineKind   HostVideoEngineKind    `json:"engineKind"`
		Width        uint32                 `json:"width"`
		Height       uint32                 `json:"height"`
		Fps          float64                `json:"fps"`
		DurationSecs float64                `json:"durationSecs"`
		Entry        string                 `json:"entry"`
		ActiveEntry  *string                `json:"activeEntry,omitempty"`
		AudioWav     *string                `json:"audioWav,omitempty"`
		Scenes       []HostVideoSceneEntry  `json:"scenes"`
		AudioTracks  []HostVideoAudioTrack  `json:"audioTracks"`
		Files        []HostVideoProjectFile `json:"files"`
	}{
		Root:         p.Root,
		Name:         p.Name,
		HasManifest:  p.HasManifest,
		EngineKind:   engine,
		Width:        p.Width,
		Height:       p.Height,
		Fps:          p.Fps,
		DurationSecs: p.DurationSecs,
		Entry:        p.Entry,
		ActiveEntry:  p.ActiveEntry,
		AudioWav:     p.AudioWav,
		Scenes:       protocol.NonNilSlice(p.Scenes),
		AudioTracks:  protocol.NonNilSlice(p.AudioTracks),
		Files:        protocol.NonNilSlice(p.Files),
	})
}

type HostVideoProjectSummary struct {
	Root        string `json:"root"`
	Name        string `json:"name"`
	HasManifest bool   `json:"hasManifest"`
	ModifiedMs  uint64 `json:"modifiedMs"`
}

type HostVideoDefaultRoot struct {
	Root     string                    `json:"root"`
	Projects []HostVideoProjectSummary `json:"projects"`
}

func (r HostVideoDefaultRoot) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Root     string                    `json:"root"`
		Projects []HostVideoProjectSummary `json:"projects"`
	}{Root: r.Root, Projects: protocol.NonNilSlice(r.Projects)})
}

type HostVideoScanPayload struct {
	Root string `json:"root"`
}

type HostVideoInitPayload struct {
	Root *string `json:"root,omitempty"`
	Name *string `json:"name,omitempty"`
}

type HostVideoReadFilePayload struct {
	Root string `json:"root"`
	Path string `json:"path"`
}

type HostVideoFileContent struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Bytes   int    `json:"bytes"`
}

type HostVideoWriteFilePayload struct {
	Root    string `json:"root"`
	Path    string `json:"path"`
	Content string `json:"content"`
}

type HostVideoWriteResult struct {
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
	Sha256 string `json:"sha256"`
}

type HostVideoExportFramePayload struct {
	Root     string  `json:"root"`
	Entry    string  `json:"entry"`
	TimeSecs float64 `json:"timeSecs"`
	Dark     bool    `json:"dark"`
	OutPath  *string `json:"outPath,omitempty"`
}

type HostVideoExportMp4Payload struct {
	Root    string   `json:"root"`
	Entry   *string  `json:"entry,omitempty"`
	Fps     *float64 `json:"fps,omitempty"`
	Width   *uint32  `json:"width,omitempty"`
	Height  *uint32  `json:"height,omitempty"`
	Dark    bool     `json:"dark"`
	OutPath *string  `json:"outPath,omitempty"`
}

type HostVideoExportResult struct {
	Saved        bool     `json:"saved"`
	OutPath      *string  `json:"outPath,omitempty"`
	Bytes        int      `json:"bytes"`
	Sha256       *string  `json:"sha256,omitempty"`
	Frames       *uint32  `json:"frames,omitempty"`
	DurationSecs *float64 `json:"durationSecs,omitempty"`
}

type HostLiveVoicePhase string

const (
	HostLiveVoicePhaseIdle         HostLiveVoicePhase = "idle"
	HostLiveVoicePhaseConnecting   HostLiveVoicePhase = "connecting"
	HostLiveVoicePhaseLive         HostLiveVoicePhase = "live"
	HostLiveVoicePhaseReconnecting HostLiveVoicePhase = "reconnecting"
	HostLiveVoicePhaseStopping     HostLiveVoicePhase = "stopping"
)

var AllHostLiveVoicePhases = []HostLiveVoicePhase{
	HostLiveVoicePhaseIdle,
	HostLiveVoicePhaseConnecting,
	HostLiveVoicePhaseLive,
	HostLiveVoicePhaseReconnecting,
	HostLiveVoicePhaseStopping,
}

func ParseHostLiveVoicePhase(s string) (HostLiveVoicePhase, bool) {
	switch HostLiveVoicePhase(s) {
	case HostLiveVoicePhaseIdle, HostLiveVoicePhaseConnecting, HostLiveVoicePhaseLive, HostLiveVoicePhaseReconnecting, HostLiveVoicePhaseStopping:
		return HostLiveVoicePhase(s), true
	default:
		return "", false
	}
}

func (p *HostLiveVoicePhase) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostLiveVoicePhase", ParseHostLiveVoicePhase, p)
}

type HostLiveVoiceTurnPhase string

const (
	HostLiveVoiceTurnPhaseIdle         HostLiveVoiceTurnPhase = "idle"
	HostLiveVoiceTurnPhaseListening    HostLiveVoiceTurnPhase = "listening"
	HostLiveVoiceTurnPhaseUserSpeaking HostLiveVoiceTurnPhase = "userSpeaking"
	HostLiveVoiceTurnPhaseThinking     HostLiveVoiceTurnPhase = "thinking"
	HostLiveVoiceTurnPhaseSpeaking     HostLiveVoiceTurnPhase = "speaking"
	HostLiveVoiceTurnPhaseDelegating   HostLiveVoiceTurnPhase = "delegating"
)

var AllHostLiveVoiceTurnPhases = []HostLiveVoiceTurnPhase{
	HostLiveVoiceTurnPhaseIdle,
	HostLiveVoiceTurnPhaseListening,
	HostLiveVoiceTurnPhaseUserSpeaking,
	HostLiveVoiceTurnPhaseThinking,
	HostLiveVoiceTurnPhaseSpeaking,
	HostLiveVoiceTurnPhaseDelegating,
}

func ParseHostLiveVoiceTurnPhase(s string) (HostLiveVoiceTurnPhase, bool) {
	switch HostLiveVoiceTurnPhase(s) {
	case HostLiveVoiceTurnPhaseIdle,
		HostLiveVoiceTurnPhaseListening,
		HostLiveVoiceTurnPhaseUserSpeaking,
		HostLiveVoiceTurnPhaseThinking,
		HostLiveVoiceTurnPhaseSpeaking,
		HostLiveVoiceTurnPhaseDelegating:
		return HostLiveVoiceTurnPhase(s), true
	default:
		return "", false
	}
}

func (p *HostLiveVoiceTurnPhase) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostLiveVoiceTurnPhase", ParseHostLiveVoiceTurnPhase, p)
}

type HostLiveVoiceState struct {
	Phase            HostLiveVoicePhase                    `json:"phase"`
	Muted            bool                                  `json:"muted"`
	MicLevel         float64                               `json:"micLevel"`
	Problem          *string                               `json:"problem"`
	Heard            string                                `json:"heard"`
	Said             string                                `json:"said"`
	TurnPhase        HostLiveVoiceTurnPhase                `json:"turnPhase"`
	ReconnectAttempt uint32                                `json:"reconnectAttempt"`
	MicSilentWarning bool                                  `json:"micSilentWarning"`
	Trajectory       *protocol.SessionTrajectoryProjection `json:"trajectory,omitempty"`
}

type HostAsrPhase string

const (
	HostAsrPhaseIdle       HostAsrPhase = "idle"
	HostAsrPhaseConnecting HostAsrPhase = "connecting"
	HostAsrPhaseListening  HostAsrPhase = "listening"
	HostAsrPhaseFinishing  HostAsrPhase = "finishing"
	HostAsrPhasePolishing  HostAsrPhase = "polishing"
)

var AllHostAsrPhases = []HostAsrPhase{
	HostAsrPhaseIdle,
	HostAsrPhaseConnecting,
	HostAsrPhaseListening,
	HostAsrPhaseFinishing,
	HostAsrPhasePolishing,
}

func ParseHostAsrPhase(s string) (HostAsrPhase, bool) {
	switch HostAsrPhase(s) {
	case HostAsrPhaseIdle, HostAsrPhaseConnecting, HostAsrPhaseListening, HostAsrPhaseFinishing, HostAsrPhasePolishing:
		return HostAsrPhase(s), true
	default:
		return "", false
	}
}

func (p *HostAsrPhase) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostAsrPhase", ParseHostAsrPhase, p)
}

type HostAsrState struct {
	Phase    HostAsrPhase `json:"phase"`
	MicLevel float64      `json:"micLevel"`
	Text     string       `json:"text"`
	Partial  string       `json:"partial"`
	RawText  *string      `json:"rawText,omitempty"`
	Problem  *string      `json:"problem"`
}

type HostSpeechAudioPhase string

const (
	HostSpeechAudioPhaseIdle     HostSpeechAudioPhase = "idle"
	HostSpeechAudioPhasePlaying  HostSpeechAudioPhase = "playing"
	HostSpeechAudioPhaseDraining HostSpeechAudioPhase = "draining"
	HostSpeechAudioPhaseStopping HostSpeechAudioPhase = "stopping"
)

var AllHostSpeechAudioPhases = []HostSpeechAudioPhase{
	HostSpeechAudioPhaseIdle,
	HostSpeechAudioPhasePlaying,
	HostSpeechAudioPhaseDraining,
	HostSpeechAudioPhaseStopping,
}

func ParseHostSpeechAudioPhase(s string) (HostSpeechAudioPhase, bool) {
	switch HostSpeechAudioPhase(s) {
	case HostSpeechAudioPhaseIdle, HostSpeechAudioPhasePlaying, HostSpeechAudioPhaseDraining, HostSpeechAudioPhaseStopping:
		return HostSpeechAudioPhase(s), true
	default:
		return "", false
	}
}

func (p *HostSpeechAudioPhase) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostSpeechAudioPhase", ParseHostSpeechAudioPhase, p)
}

type HostSpeechAudioState struct {
	Phase   HostSpeechAudioPhase `json:"phase"`
	Problem *string              `json:"problem"`
}

type HostPhoneCallLog struct {
	Call     protocol.InboxItem `json:"call"`
	Answered bool               `json:"answered"`
}

type HostViewParams struct {
	View           *string                `json:"view,omitempty"`
	Locale         *protocol.Locale       `json:"locale,omitempty"`
	Motion         *HostMotionChoice      `json:"motion,omitempty"`
	Route          *string                `json:"route,omitempty"`
	Role           *string                `json:"role,omitempty"`
	AssetsDir      *string                `json:"assetsDir,omitempty"`
	GlobalShell    *bool                  `json:"globalShell,omitempty"`
	ConnectionMode *DesktopConnectionMode `json:"connectionMode,omitempty"`
}

type HostChatPaneParams struct {
	TabId     uint64  `json:"tabId"`
	Cwd       string  `json:"cwd"`
	Repo      *string `json:"repo,omitempty"`
	SessionId string  `json:"sessionId"`
	Runtime   string  `json:"runtime"`
	Title     *string `json:"title,omitempty"`
}

type HostFarmFormParams struct {
	Repo       string  `json:"repo"`
	Station    *uint32 `json:"station,omitempty"`
	Session    *string `json:"session,omitempty"`
	Issue      *string `json:"issue,omitempty"`
	Kind       string  `json:"kind"`
	HelperId   *string `json:"helperId,omitempty"`
	HelperName *string `json:"helperName,omitempty"`
	HelperRole *string `json:"helperRole,omitempty"`
	AgentId    *string `json:"agentId,omitempty"`
}

type HostFarmCalls struct {
	Open    bool                 `json:"open"`
	Narrow  bool                 `json:"narrow"`
	Ringing *protocol.InboxItem  `json:"ringing"`
	Missed  []protocol.InboxItem `json:"missed"`
	Log     []HostPhoneCallLog   `json:"log"`
}

func (c HostFarmCalls) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Open    bool                 `json:"open"`
		Narrow  bool                 `json:"narrow"`
		Ringing *protocol.InboxItem  `json:"ringing"`
		Missed  []protocol.InboxItem `json:"missed"`
		Log     []HostPhoneCallLog   `json:"log"`
	}{
		Open:    c.Open,
		Narrow:  c.Narrow,
		Ringing: c.Ringing,
		Missed:  protocol.NonNilSlice(c.Missed),
		Log:     protocol.NonNilSlice(c.Log),
	})
}

type HostFarmPhoneParams struct {
	Unfolded bool          `json:"unfolded"`
	Calls    HostFarmCalls `json:"calls"`
}

type HostDevToolsParams struct {
	Detached bool `json:"detached"`
}

type HostTitleBar struct {
	Top  uint32 `json:"top"`
	Left uint32 `json:"left"`
}

type HostCapability string

const (
	HostCapabilityNotify         HostCapability = "notify"
	HostCapabilityTray           HostCapability = "tray"
	HostCapabilityLocale         HostCapability = "locale"
	HostCapabilityReveal         HostCapability = "reveal"
	HostCapabilityTheme          HostCapability = "theme"
	HostCapabilityMotion         HostCapability = "motion"
	HostCapabilityIsland         HostCapability = "island"
	HostCapabilityFont           HostCapability = "font"
	HostCapabilityOpenTerminal   HostCapability = "openTerminal"
	HostCapabilityOpenUrl        HostCapability = "openUrl"
	HostCapabilityOpenFile       HostCapability = "openFile"
	HostCapabilityAssetsDir      HostCapability = "assetsDir"
	HostCapabilityPlayAudio      HostCapability = "playAudio"
	HostCapabilityReadFile       HostCapability = "readFile"
	HostCapabilityCommandLine    HostCapability = "commandLine"
	HostCapabilityPickFile       HostCapability = "pickFile"
	HostCapabilityPickFolder     HostCapability = "pickFolder"
	HostCapabilitySaveFile       HostCapability = "saveFile"
	HostCapabilityUpdate         HostCapability = "update"
	HostCapabilityMossVoice      HostCapability = "mossVoice"
	HostCapabilityApplet         HostCapability = "applet"
	HostCapabilityCaptureWebView HostCapability = "captureWebView"
	HostCapabilityVdp            HostCapability = "vdp"
)

var AllHostCapabilities = []HostCapability{
	HostCapabilityNotify, HostCapabilityTray, HostCapabilityLocale, HostCapabilityReveal, HostCapabilityTheme,
	HostCapabilityMotion, HostCapabilityIsland, HostCapabilityFont, HostCapabilityOpenTerminal, HostCapabilityOpenUrl,
	HostCapabilityOpenFile, HostCapabilityAssetsDir, HostCapabilityPlayAudio, HostCapabilityReadFile, HostCapabilityCommandLine,
	HostCapabilityPickFile, HostCapabilityPickFolder, HostCapabilitySaveFile, HostCapabilityUpdate, HostCapabilityMossVoice,
	HostCapabilityApplet, HostCapabilityCaptureWebView, HostCapabilityVdp,
}

func ParseHostCapability(s string) (HostCapability, bool) {
	switch HostCapability(s) {
	case HostCapabilityNotify, HostCapabilityTray, HostCapabilityLocale, HostCapabilityReveal, HostCapabilityTheme,
		HostCapabilityMotion, HostCapabilityIsland, HostCapabilityFont, HostCapabilityOpenTerminal, HostCapabilityOpenUrl,
		HostCapabilityOpenFile, HostCapabilityAssetsDir, HostCapabilityPlayAudio, HostCapabilityReadFile, HostCapabilityCommandLine,
		HostCapabilityPickFile, HostCapabilityPickFolder, HostCapabilitySaveFile, HostCapabilityUpdate, HostCapabilityMossVoice,
		HostCapabilityApplet, HostCapabilityCaptureWebView, HostCapabilityVdp:
		return HostCapability(s), true
	default:
		return "", false
	}
}

func (c *HostCapability) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostCapability", ParseHostCapability, c)
}
