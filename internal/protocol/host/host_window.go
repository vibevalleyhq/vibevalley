package host

import (
	"encoding/json"
	"fmt"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type HostThemeChoice string

const (
	HostThemeChoiceLight  HostThemeChoice = "light"
	HostThemeChoiceDark   HostThemeChoice = "dark"
	HostThemeChoiceSystem HostThemeChoice = "system"
)

var AllHostThemeChoices = []HostThemeChoice{
	HostThemeChoiceLight,
	HostThemeChoiceDark,
	HostThemeChoiceSystem,
}

func ParseHostThemeChoice(s string) (HostThemeChoice, bool) {
	switch HostThemeChoice(s) {
	case HostThemeChoiceLight, HostThemeChoiceDark, HostThemeChoiceSystem:
		return HostThemeChoice(s), true
	default:
		return "", false
	}
}

func (c *HostThemeChoice) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostThemeChoice", ParseHostThemeChoice, c)
}

type HostMotionChoice string

const (
	HostMotionChoiceOff    HostMotionChoice = "off"
	HostMotionChoiceOn     HostMotionChoice = "on"
	HostMotionChoiceSystem HostMotionChoice = "system"
)

var AllHostMotionChoices = []HostMotionChoice{
	HostMotionChoiceOff,
	HostMotionChoiceOn,
	HostMotionChoiceSystem,
}

func ParseHostMotionChoice(s string) (HostMotionChoice, bool) {
	switch HostMotionChoice(s) {
	case HostMotionChoiceOff, HostMotionChoiceOn, HostMotionChoiceSystem:
		return HostMotionChoice(s), true
	default:
		return "", false
	}
}

func (c *HostMotionChoice) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostMotionChoice", ParseHostMotionChoice, c)
}

type DesktopConnectionMode string

const (
	DesktopConnectionModeEmbedded DesktopConnectionMode = "embedded"
	DesktopConnectionModeRemote   DesktopConnectionMode = "remote"
)

var AllDesktopConnectionModes = []DesktopConnectionMode{
	DesktopConnectionModeEmbedded,
	DesktopConnectionModeRemote,
}

func ParseDesktopConnectionMode(s string) (DesktopConnectionMode, bool) {
	switch DesktopConnectionMode(s) {
	case DesktopConnectionModeEmbedded, DesktopConnectionModeRemote:
		return DesktopConnectionMode(s), true
	default:
		return "", false
	}
}

func (m *DesktopConnectionMode) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "DesktopConnectionMode", ParseDesktopConnectionMode, m)
}

type DesktopConnectionSource string

const (
	DesktopConnectionSourceEnv     DesktopConnectionSource = "env"
	DesktopConnectionSourceFile    DesktopConnectionSource = "file"
	DesktopConnectionSourceDefault DesktopConnectionSource = "default"
)

var AllDesktopConnectionSources = []DesktopConnectionSource{
	DesktopConnectionSourceEnv,
	DesktopConnectionSourceFile,
	DesktopConnectionSourceDefault,
}

func ParseDesktopConnectionSource(s string) (DesktopConnectionSource, bool) {
	switch DesktopConnectionSource(s) {
	case DesktopConnectionSourceEnv, DesktopConnectionSourceFile, DesktopConnectionSourceDefault:
		return DesktopConnectionSource(s), true
	default:
		return "", false
	}
}

func (s *DesktopConnectionSource) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "DesktopConnectionSource", ParseDesktopConnectionSource, s)
}

type DesktopConnectionSnapshot struct {
	ActiveMode      DesktopConnectionMode   `json:"activeMode"`
	ActiveUrl       *string                 `json:"activeUrl,omitempty"`
	ActiveLabel     *string                 `json:"activeLabel,omitempty"`
	ConfiguredMode  DesktopConnectionMode   `json:"configuredMode"`
	ConfiguredUrl   *string                 `json:"configuredUrl,omitempty"`
	ConfiguredLabel *string                 `json:"configuredLabel,omitempty"`
	TokenHint       *string                 `json:"tokenHint,omitempty"`
	Source          DesktopConnectionSource `json:"source"`
	RestartRequired bool                    `json:"restartRequired"`
}

type ConnectionSaveRequest struct {
	Url        string  `json:"url"`
	Token      *string `json:"token,omitempty"`
	PairCode   *string `json:"pairCode,omitempty"`
	DeviceName *string `json:"deviceName,omitempty"`
	Label      *string `json:"label,omitempty"`
}

type HostSoundName string

const (
	HostSoundNameTap         HostSoundName = "tap"
	HostSoundNameNope        HostSoundName = "nope"
	HostSoundNamePick        HostSoundName = "pick"
	HostSoundNameOpen        HostSoundName = "open"
	HostSoundNameClose       HostSoundName = "close"
	HostSoundNameWater       HostSoundName = "water"
	HostSoundNameSpray       HostSoundName = "spray"
	HostSoundNameWeed        HostSoundName = "weed"
	HostSoundNameHarvest     HostSoundName = "harvest"
	HostSoundNameShovel      HostSoundName = "shovel"
	HostSoundNamePlant       HostSoundName = "plant"
	HostSoundNameRipe        HostSoundName = "ripe"
	HostSoundNameBug         HostSoundName = "bug"
	HostSoundNameCoin        HostSoundName = "coin"
	HostSoundNameLevelUp     HostSoundName = "levelUp"
	HostSoundNameAchievement HostSoundName = "achievement"
	HostSoundNameArrive      HostSoundName = "arrive"
	HostSoundNameRustle      HostSoundName = "rustle"
	HostSoundNameSplash      HostSoundName = "splash"
	HostSoundNameThud        HostSoundName = "thud"
	HostSoundNameWoof        HostSoundName = "woof"
	HostSoundNameYip         HostSoundName = "yip"
	HostSoundNamePant        HostSoundName = "pant"
	HostSoundNameMeow        HostSoundName = "meow"
	HostSoundNameMew         HostSoundName = "mew"
	HostSoundNamePurr        HostSoundName = "purr"
	HostSoundNameVoiceOn     HostSoundName = "voiceOn"
	HostSoundNameRing        HostSoundName = "ring"
	HostSoundNameVoiceOff    HostSoundName = "voiceOff"
)

var AllHostSoundNames = []HostSoundName{
	HostSoundNameTap, HostSoundNameNope, HostSoundNamePick, HostSoundNameOpen, HostSoundNameClose,
	HostSoundNameWater, HostSoundNameSpray, HostSoundNameWeed, HostSoundNameHarvest, HostSoundNameShovel,
	HostSoundNamePlant, HostSoundNameRipe, HostSoundNameBug, HostSoundNameCoin, HostSoundNameLevelUp,
	HostSoundNameAchievement, HostSoundNameArrive, HostSoundNameRustle, HostSoundNameSplash, HostSoundNameThud,
	HostSoundNameWoof, HostSoundNameYip, HostSoundNamePant, HostSoundNameMeow, HostSoundNameMew,
	HostSoundNamePurr, HostSoundNameVoiceOn, HostSoundNameRing, HostSoundNameVoiceOff,
}

func ParseHostSoundName(s string) (HostSoundName, bool) {
	switch HostSoundName(s) {
	case HostSoundNameTap, HostSoundNameNope, HostSoundNamePick, HostSoundNameOpen, HostSoundNameClose,
		HostSoundNameWater, HostSoundNameSpray, HostSoundNameWeed, HostSoundNameHarvest, HostSoundNameShovel,
		HostSoundNamePlant, HostSoundNameRipe, HostSoundNameBug, HostSoundNameCoin, HostSoundNameLevelUp,
		HostSoundNameAchievement, HostSoundNameArrive, HostSoundNameRustle, HostSoundNameSplash, HostSoundNameThud,
		HostSoundNameWoof, HostSoundNameYip, HostSoundNamePant, HostSoundNameMeow, HostSoundNameMew,
		HostSoundNamePurr, HostSoundNameVoiceOn, HostSoundNameRing, HostSoundNameVoiceOff:
		return HostSoundName(s), true
	default:
		return "", false
	}
}

func (n *HostSoundName) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostSoundName", ParseHostSoundName, n)
}

type HostFontPayload struct {
	MonoFont         *string  `json:"monoFont,omitempty"`
	TerminalFontSize *float64 `json:"terminalFontSize,omitempty"`
	UiFontSize       *float64 `json:"uiFontSize,omitempty"`
}

type HostNotifyPayload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type HostTrayPayload struct {
	Title string   `json:"title"`
	Lines []string `json:"lines"`
}

func (p HostTrayPayload) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Title string   `json:"title"`
		Lines []string `json:"lines"`
	}{Title: p.Title, Lines: protocol.NonNilSlice(p.Lines)})
}

type HostIslandTriggerMode string

const (
	HostIslandTriggerModeAlways          HostIslandTriggerMode = "always"
	HostIslandTriggerModeActiveOrWaiting HostIslandTriggerMode = "activeOrWaiting"
	HostIslandTriggerModeAlertsOnly      HostIslandTriggerMode = "alertsOnly"
)

var AllHostIslandTriggerModes = []HostIslandTriggerMode{
	HostIslandTriggerModeAlways,
	HostIslandTriggerModeActiveOrWaiting,
	HostIslandTriggerModeAlertsOnly,
}

func ParseHostIslandTriggerMode(s string) (HostIslandTriggerMode, bool) {
	switch HostIslandTriggerMode(s) {
	case HostIslandTriggerModeAlways, HostIslandTriggerModeActiveOrWaiting, HostIslandTriggerModeAlertsOnly:
		return HostIslandTriggerMode(s), true
	default:
		return "", false
	}
}

func (m *HostIslandTriggerMode) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostIslandTriggerMode", ParseHostIslandTriggerMode, m)
}

type HostIslandCompactStyle string

const (
	HostIslandCompactStyleAvatarsAndAction HostIslandCompactStyle = "avatarsAndAction"
	HostIslandCompactStyleCountDots        HostIslandCompactStyle = "countDots"
	HostIslandCompactStyleMinimalBar       HostIslandCompactStyle = "minimalBar"
)

var AllHostIslandCompactStyles = []HostIslandCompactStyle{
	HostIslandCompactStyleAvatarsAndAction,
	HostIslandCompactStyleCountDots,
	HostIslandCompactStyleMinimalBar,
}

func ParseHostIslandCompactStyle(s string) (HostIslandCompactStyle, bool) {
	switch HostIslandCompactStyle(s) {
	case HostIslandCompactStyleAvatarsAndAction, HostIslandCompactStyleCountDots, HostIslandCompactStyleMinimalBar:
		return HostIslandCompactStyle(s), true
	default:
		return "", false
	}
}

func (s *HostIslandCompactStyle) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostIslandCompactStyle", ParseHostIslandCompactStyle, s)
}

type HostIslandAgentVisibility string

const (
	HostIslandAgentVisibilityPinned     HostIslandAgentVisibility = "pinned"
	HostIslandAgentVisibilityNormal     HostIslandAgentVisibility = "normal"
	HostIslandAgentVisibilityAlertsOnly HostIslandAgentVisibility = "alertsOnly"
	HostIslandAgentVisibilityMuted      HostIslandAgentVisibility = "muted"
)

var AllHostIslandAgentVisibilities = []HostIslandAgentVisibility{
	HostIslandAgentVisibilityPinned,
	HostIslandAgentVisibilityNormal,
	HostIslandAgentVisibilityAlertsOnly,
	HostIslandAgentVisibilityMuted,
}

func ParseHostIslandAgentVisibility(s string) (HostIslandAgentVisibility, bool) {
	switch HostIslandAgentVisibility(s) {
	case HostIslandAgentVisibilityPinned, HostIslandAgentVisibilityNormal, HostIslandAgentVisibilityAlertsOnly, HostIslandAgentVisibilityMuted:
		return HostIslandAgentVisibility(s), true
	default:
		return "", false
	}
}

func (v *HostIslandAgentVisibility) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostIslandAgentVisibility", ParseHostIslandAgentVisibility, v)
}

type HostIslandAgentPolicy struct {
	Visibility       *HostIslandAgentVisibility `json:"visibility,omitempty"`
	RingTone         *string                    `json:"ringTone,omitempty"`
	ShowRuntimeBadge *bool                      `json:"showRuntimeBadge,omitempty"`
}

type HostIslandPayload struct {
	Enabled       *bool                             `json:"enabled,omitempty"`
	TriggerMode   *HostIslandTriggerMode            `json:"triggerMode,omitempty"`
	CompactStyle  *HostIslandCompactStyle           `json:"compactStyle,omitempty"`
	RedactDetails *bool                             `json:"redactDetails,omitempty"`
	AgentPolicies *map[string]HostIslandAgentPolicy `json:"agentPolicies,omitempty"`
}

type HostIslandActivityKind string

const (
	HostIslandActivityKindEditing    HostIslandActivityKind = "editing"
	HostIslandActivityKindRunningCmd HostIslandActivityKind = "runningCmd"
	HostIslandActivityKindThinking   HostIslandActivityKind = "thinking"
	HostIslandActivityKindSearching  HostIslandActivityKind = "searching"
	HostIslandActivityKindAsking     HostIslandActivityKind = "asking"
	HostIslandActivityKindReviewing  HostIslandActivityKind = "reviewing"
	HostIslandActivityKindError      HostIslandActivityKind = "error"
	HostIslandActivityKindWorking    HostIslandActivityKind = "working"
)

var AllHostIslandActivityKinds = []HostIslandActivityKind{
	HostIslandActivityKindEditing,
	HostIslandActivityKindRunningCmd,
	HostIslandActivityKindThinking,
	HostIslandActivityKindSearching,
	HostIslandActivityKindAsking,
	HostIslandActivityKindReviewing,
	HostIslandActivityKindError,
	HostIslandActivityKindWorking,
}

func ParseHostIslandActivityKind(s string) (HostIslandActivityKind, bool) {
	switch HostIslandActivityKind(s) {
	case HostIslandActivityKindEditing,
		HostIslandActivityKindRunningCmd,
		HostIslandActivityKindThinking,
		HostIslandActivityKindSearching,
		HostIslandActivityKindAsking,
		HostIslandActivityKindReviewing,
		HostIslandActivityKindError,
		HostIslandActivityKindWorking:
		return HostIslandActivityKind(s), true
	default:
		return "", false
	}
}

func (k *HostIslandActivityKind) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostIslandActivityKind", ParseHostIslandActivityKind, k)
}

type HostIslandGlanceRow struct {
	Issue            string                 `json:"issue"`
	Number           int64                  `json:"number"`
	Title            string                 `json:"title"`
	Doing            string                 `json:"doing"`
	Tone             string                 `json:"tone"`
	AgentId          *string                `json:"agentId"`
	AgentName        *string                `json:"agentName"`
	AgentCode        *string                `json:"agentCode"`
	AvatarPath       *string                `json:"avatarPath"`
	RuntimeIconPath  *string                `json:"runtimeIconPath"`
	ActivityKind     HostIslandActivityKind `json:"activityKind"`
	ActivityDetail   string                 `json:"activityDetail"`
	SinceMs          *int64                 `json:"sinceMs"`
	NeedsHuman       bool                   `json:"needsHuman"`
	RingTone         *string                `json:"ringTone"`
	ShowRuntimeBadge bool                   `json:"showRuntimeBadge"`
}

type HostIslandGlanceStrip struct {
	Working string `json:"working"`
	Waiting string `json:"waiting"`
	Idle    string `json:"idle"`
}

type HostIslandGlance struct {
	Working      int                    `json:"working"`
	Waiting      int                    `json:"waiting"`
	Strip        HostIslandGlanceStrip  `json:"strip"`
	Rows         []HostIslandGlanceRow  `json:"rows"`
	CompactStyle HostIslandCompactStyle `json:"compactStyle"`
	TriggerMode  HostIslandTriggerMode  `json:"triggerMode"`
}

func (g HostIslandGlance) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Working      int                    `json:"working"`
		Waiting      int                    `json:"waiting"`
		Strip        HostIslandGlanceStrip  `json:"strip"`
		Rows         []HostIslandGlanceRow  `json:"rows"`
		CompactStyle HostIslandCompactStyle `json:"compactStyle"`
		TriggerMode  HostIslandTriggerMode  `json:"triggerMode"`
	}{
		Working:      g.Working,
		Waiting:      g.Waiting,
		Strip:        g.Strip,
		Rows:         protocol.NonNilSlice(g.Rows),
		CompactStyle: g.CompactStyle,
		TriggerMode:  g.TriggerMode,
	})
}

type HostOpenTerminalPayload struct {
	Cwd     string  `json:"cwd"`
	Title   *string `json:"title,omitempty"`
	Command *string `json:"command,omitempty"`
}

type HostOpenUrlPayload struct {
	Url string `json:"url"`
}

type HostOpenFilePayload struct {
	Path     string  `json:"path"`
	Worktree *string `json:"worktree,omitempty"`
}

type HostSaveFilePayload struct {
	Path string  `json:"path"`
	Name *string `json:"name,omitempty"`
}

type HostIdPayload struct {
	ID *string `json:"id,omitempty"`
}

type HostVoiceMutePayload struct {
	ID    *string `json:"id,omitempty"`
	Muted bool    `json:"muted"`
}

type HostVoiceSayPayload struct {
	ID   *string `json:"id,omitempty"`
	Text string  `json:"text"`
}

type HostPlayAudioPayload struct {
	Path     string   `json:"path"`
	Position *float64 `json:"position,omitempty"`
}

type HostPlaySoundPayload struct {
	Name HostSoundName `json:"name"`
}

func (p *HostPlaySoundPayload) UnmarshalJSON(data []byte) error {
	var raw struct {
		Name *HostSoundName `json:"name"`
	}
	if err := protocol.UnmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Name == nil {
		return fmt.Errorf("HostPlaySoundPayload: missing required field name")
	}
	p.Name = *raw.Name
	return nil
}

type HostReadFilePayload struct {
	Path string `json:"path"`
}

type HostSha256Payload struct {
	Text string `json:"text"`
}

func (p *HostSha256Payload) UnmarshalJSON(data []byte) error {
	var raw struct {
		Text *string `json:"text"`
	}
	if err := protocol.UnmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Text == nil {
		return fmt.Errorf("HostSha256Payload: missing required field text")
	}
	p.Text = *raw.Text
	return nil
}

type HostRandomBytesPayload struct {
	Length uint32 `json:"length"`
}

func (p *HostRandomBytesPayload) UnmarshalJSON(data []byte) error {
	var raw struct {
		Length *uint32 `json:"length"`
	}
	if err := protocol.UnmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Length == nil {
		return fmt.Errorf("HostRandomBytesPayload: missing required field length")
	}
	p.Length = *raw.Length
	return nil
}

type HostQrPayload struct {
	Text   string  `json:"text"`
	Border *uint32 `json:"border,omitempty"`
}

func (p *HostQrPayload) UnmarshalJSON(data []byte) error {
	var raw struct {
		Text   *string `json:"text"`
		Border *uint32 `json:"border"`
	}
	if err := protocol.UnmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Text == nil {
		return fmt.Errorf("HostQrPayload: missing required field text")
	}
	p.Text = *raw.Text
	p.Border = raw.Border
	return nil
}

type NoteAppletInfo struct {
	NoteId      string `json:"noteId"`
	NoteType    string `json:"noteType"`
	AppName     string `json:"appName"`
	BundleId    string `json:"bundleId"`
	BundlePath  string `json:"bundlePath"`
	AlwaysOnTop bool   `json:"alwaysOnTop"`
	Installed   bool   `json:"installed"`
}

type HostAppletInstallPayload struct {
	NoteId      string `json:"noteId"`
	NoteType    string `json:"noteType"`
	AppName     string `json:"appName"`
	AlwaysOnTop bool   `json:"alwaysOnTop"`
}

func (p *HostAppletInstallPayload) UnmarshalJSON(data []byte) error {
	var raw struct {
		NoteId      *string `json:"noteId"`
		NoteType    *string `json:"noteType"`
		AppName     *string `json:"appName"`
		AlwaysOnTop bool    `json:"alwaysOnTop"`
	}
	if err := protocol.UnmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.NoteId == nil || raw.NoteType == nil || raw.AppName == nil {
		return fmt.Errorf("HostAppletInstallPayload: missing required noteId, noteType, or appName")
	}
	p.NoteId = *raw.NoteId
	p.NoteType = *raw.NoteType
	p.AppName = *raw.AppName
	p.AlwaysOnTop = raw.AlwaysOnTop
	return nil
}

type HostAppletIdPayload struct {
	NoteId string `json:"noteId"`
}

func (p *HostAppletIdPayload) UnmarshalJSON(data []byte) error {
	var raw struct {
		NoteId *string `json:"noteId"`
	}
	if err := protocol.UnmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.NoteId == nil {
		return fmt.Errorf("HostAppletIdPayload: missing required field noteId")
	}
	p.NoteId = *raw.NoteId
	return nil
}

type AppletRemoveResult struct {
	Removed    bool    `json:"removed"`
	BundlePath *string `json:"bundlePath,omitempty"`
}

type AppletOpenResult struct {
	Opened     bool   `json:"opened"`
	BundlePath string `json:"bundlePath"`
}

type HostCaptureWebViewPayload struct {
	Width  *uint32 `json:"width,omitempty"`
	Height *uint32 `json:"height,omitempty"`
}

func (p *HostCaptureWebViewPayload) UnmarshalJSON(data []byte) error {
	type alias HostCaptureWebViewPayload
	var a alias
	if err := protocol.UnmarshalStrictObject(data, &a); err != nil {
		return err
	}
	*p = HostCaptureWebViewPayload(a)
	return nil
}

type HostVdpDiscoverPayload struct {
	ExtraHomes *[]string `json:"extraHomes,omitempty"`
}

func (p *HostVdpDiscoverPayload) UnmarshalJSON(data []byte) error {
	type alias HostVdpDiscoverPayload
	var a alias
	if err := protocol.UnmarshalStrictObject(data, &a); err != nil {
		return err
	}
	*p = HostVdpDiscoverPayload(a)
	return nil
}

type HostVdpCallPayload struct {
	WsUrl     *string          `json:"wsUrl,omitempty"`
	Port      *uint16          `json:"port,omitempty"`
	Token     *string          `json:"token,omitempty"`
	Method    string           `json:"method"`
	Params    *json.RawMessage `json:"params,omitempty"`
	SessionId *string          `json:"sessionId,omitempty"`
	TimeoutMs *uint64          `json:"timeoutMs,omitempty"`
}

func (p *HostVdpCallPayload) UnmarshalJSON(data []byte) error {
	var raw struct {
		WsUrl     *string          `json:"wsUrl"`
		Port      *uint16          `json:"port"`
		Token     *string          `json:"token"`
		Method    *string          `json:"method"`
		Params    *json.RawMessage `json:"params"`
		SessionId *string          `json:"sessionId"`
		TimeoutMs *uint64          `json:"timeoutMs"`
	}
	if err := protocol.UnmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Method == nil {
		return fmt.Errorf("HostVdpCallPayload: missing required field method")
	}
	*p = HostVdpCallPayload{
		WsUrl:     raw.WsUrl,
		Port:      raw.Port,
		Token:     raw.Token,
		Method:    *raw.Method,
		Params:    raw.Params,
		SessionId: raw.SessionId,
		TimeoutMs: raw.TimeoutMs,
	}
	return nil
}

type HostCapturedImage struct {
	Mime   string `json:"mime"`
	Data   string `json:"data"`
	Width  uint32 `json:"width"`
	Height uint32 `json:"height"`
}

type HostCommandLineState struct {
	Command   string `json:"command"`
	Link      string `json:"link"`
	Installed bool   `json:"installed"`
	OnPath    bool   `json:"onPath"`
	Taken     bool   `json:"taken"`
}

type QrMatrix struct {
	Size int      `json:"size"`
	Rows []string `json:"rows"`
}

func (q QrMatrix) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Size int      `json:"size"`
		Rows []string `json:"rows"`
	}{Size: q.Size, Rows: protocol.NonNilSlice(q.Rows)})
}

type HostLocalFile struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Kind string `json:"type"`
	Size uint64 `json:"size"`
}

type HostLocalFolder struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Git  bool   `json:"git"`
}
