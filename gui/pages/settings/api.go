package settings

import (
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// DefaultMonoFonts is the curated monospace preset order (also the fallback list).
var DefaultMonoFonts = []string{
	"Maple Mono NF CN",
	"JetBrainsMono Nerd Font",
	"JetBrains Maple Mono",
	"Sarasa Mono SC",
	"JetBrains Mono",
	"SF Mono",
	"Menlo",
	"IBM Plex Mono",
	"Fira Code",
	"Monaco",
}

// MonoFontOption is one row in the searchable monospace font picker.
type MonoFontOption struct {
	Value     string
	Installed bool
}

// FieldSource resolves a stable, caller-owned draft signal for a keyed form field.
// Panels with a dynamic number of inputs (provider connections, skills, ...) call it
// during render; the owner must return the same signal for the same key every frame.
type FieldSource func(key string) *myui.Signal[string]

// BoolSource is the bool counterpart of FieldSource.
type BoolSource func(key string) *myui.Signal[bool]

// SaveBarProps configures the sticky dirty/save/undo bar shared by every form panel.
type SaveBarProps struct {
	Zh     bool
	Dirty  bool
	Busy   bool
	Error  string // shown in berry on the left; keeps the bar visible
	Notice string // shown in leaf on the left once a save lands
	TestID string // label prefix; defaults to "settings"
	OnSave func()
	OnUndo func()
}

// KeyRowProps configures one secret-key field (provider key, GitHub token, memory key ...).
type KeyRowProps struct {
	AutoFocus   bool
	Zh          bool
	Title       string
	Hint        string
	Status      protocol.KeyStatus
	Draft       *myui.Signal[string]
	Placeholder string
	TestID      string // input label; defaults to "settings-key"
	Removing    bool   // saved key staged for removal
	OnRemove    func(removing bool)
	Last        bool
}

// ReadinessCardProps configures the per-page "what works / what is missing" card.
type ReadinessCardProps struct {
	Zh                 bool
	Features           []protocol.Feature
	All                map[protocol.Feature]protocol.Readiness
	CollapseSameReason bool
	SelfTab            string // fix links that point at this tab are hidden
	OnFix              func(tab string, missing protocol.Missing)
}

// UnsavedSwitchDialogProps configures the guard shown when leaving a dirty panel.
type UnsavedSwitchDialogProps struct {
	Zh          bool
	Open        *myui.Signal[bool]
	TargetLabel string // destination panel name, shown in the body
	OnSave      func() // save, then switch
	OnDiscard   func() // drop edits, then switch
	OnStay      func() // close and stay
}

// RingTones lists the selectable Dynamic Island avatar ring colors in swatch order.
var RingTones = []string{"auto", "leaf", "wheat", "berry", "water"}

// IslandPreviewStripProps configures the live notch preview.
type IslandPreviewStripProps struct {
	Zh        bool
	Enabled   bool
	Style     string // "full" | "compact" | "minimal"
	HidePaths bool
	Agents    []IslandAgent
	Policies  map[string]IslandAgentPolicy
}

// MemorySourcesPanelProps configures the pure Memory sources panel.
// Every draft is a caller-owned signal resolved by key through Fields / Flags.
type MemorySourcesPanelProps struct {
	Zh      bool
	Sources []protocol.MemorySource // saved state; a kind with no entry is "unset"
	Fields  FieldSource             // MemorySourceKey(kind, "url"|"user"|"key")
	Flags   BoolSource              // MemorySourceKey(kind, "enabled"|"read"|"write"|"everything"|"open"|"removeKey")
	Dirty   bool
	Busy    bool
	Error   string
	Notice  string
	OnSave  func()
	OnUndo  func()
}

// GitHubTokenPanelProps configures the pure GitHub access panel (gh CLI status + token form).
type GitHubTokenPanelProps struct {
	Zh bool

	// gh CLI status.
	GhInstalled bool
	GhAuthed    bool
	GhUser      string
	GhVersion   string
	Reason      string                  // server explanation shown as a hint under the mode chip
	AuthMode    protocol.GitHubAuthMode // token | gh | none; derived when empty
	Refreshing  bool
	OnRefresh   func()

	// Token form.
	Status          protocol.KeyStatus
	TokenDraft      *myui.Signal[string]
	Removing        *myui.Signal[bool] // saved token staged for removal
	OnOpenTokenPage func()             // opens github.com/settings/tokens
	Dirty           bool
	Busy            bool
	Error           string
	Notice          string
	OnSave          func()
	OnUndo          func()
}

// ModelsPolicyPanelProps configures the pure Models (scene binding + fallback policy) panel.
//
// Picker state is caller-owned: PickerOpen / PickerQuery are keyed "<scene>:bind" for the
// primary-binding picker and "<scene>:fallback" for the fallback picker. A nil source keeps the
// corresponding picker closed.
type ModelsPolicyPanelProps struct {
	Zh        bool
	Providers []protocol.Provider
	Readiness map[protocol.Feature]protocol.Readiness

	// Bindings holds the primary binding of each scene; absent means "not set".
	// BindingsFromStatus derives it from a protocol.ProviderStatus.
	Bindings map[protocol.ProviderScene]protocol.ProviderBinding
	// Policies carries the ordered fallbacks (and the orchestrator web-search flag) per scene.
	Policies []protocol.ProviderScenePolicy

	PickerOpen  BoolSource
	PickerQuery FieldSource

	// AdvancedOpen enables progressive disclosure on the Models page when non-nil:
	// only the 3 core daily scenes (Orchestrator, Vision, Image) render by default, and clicking
	// "高级路由 ▾" expands the remaining 7 granular sub-scenes & fallback chains.
	AdvancedOpen *myui.Signal[bool]

	// WebSearchOn is the caller-owned orchestrator `webSearch` toggle.
	WebSearchOn *myui.Signal[bool]

	// Deep Web Search block.
	SearchEngine       protocol.WebSearchEngine
	SearchKeyStatus    protocol.KeyStatus
	SearchKeyDraft     *myui.Signal[string]
	SearchKeyRemoving  bool
	SearchBaseURLDraft *myui.Signal[string]
	SearchBaseURLSet   bool // a base URL is already saved/drafted: show the field even for non-searxng engines

	Dirty  bool
	Busy   bool
	Error  string
	Notice string

	OnVerifyProvider  func(id, picker string)
	UndoScene         protocol.ProviderScene
	OnUndoSwitch      func()
	OnBind            func(scene protocol.ProviderScene, b protocol.ProviderBinding)
	OnClearBinding    func(scene protocol.ProviderScene)
	OnFallbackAdd     func(scene protocol.ProviderScene, b protocol.ProviderBinding)
	OnFallbackMove    func(scene protocol.ProviderScene, index, delta int) // delta is -1 (up) or +1 (down)
	OnFallbackRemove  func(scene protocol.ProviderScene, index int)
	OnSelectEngine    func(engine protocol.WebSearchEngine)
	OnRemoveSearchKey func(removing bool)
	OnSave            func()
	OnUndo            func()
	OnFix             func(tab string, missing protocol.Missing)
}

// AvatarPresets lists the 15 selectable user avatar presets ("user" is the owner portrait; the
// other 14 are the role portraits). "monogram" and uploads are handled separately.
var AvatarPresets = []string{
	"user", "architect", "backend", "collector", "designer", "docs", "frontend", "fullstack",
	"orchestrator", "pages", "product", "reviewer", "scout", "slides", "tester",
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

// DataAboutExtrasProps configures the Data & About body.
type DataAboutExtrasProps struct {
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

// ModelProvidersPanelProps configures the pure Model Providers settings panel.
//
// Every signal is caller-owned: per-provider drafts are resolved through FieldSource /
// BoolSource keyed by the provider ID, and the panel never allocates signals while rendering.
type ModelProvidersPanelProps struct {
	Zh        bool
	Providers []protocol.Provider
	Readiness map[protocol.Feature]protocol.Readiness

	// KeyDrafts, BaseURLDrafts, NameDrafts and CustomModelDrafts are keyed by provider ID.
	// EnabledDrafts is the per-provider enable switch (keyed by provider ID).
	KeyDrafts         FieldSource
	BaseURLDrafts     FieldSource
	NameDrafts        FieldSource
	CustomModelDrafts FieldSource
	EnabledDrafts     BoolSource

	// AddOpen expands the provider kind picker under the Add Provider button.
	// When nil the picker is always shown.
	AddOpen *myui.Signal[bool]

	// ExpandedID enables compact accordion mode when non-nil: only the provider matching
	// ExpandedID.Get() expands its inline key/URL editor drawer (nil renders all cards open).
	ExpandedID *myui.Signal[string]

	FocusID      string
	FailedID     string
	RemovingKeys map[string]bool // provider ID -> saved key staged for removal
	VerifyingID  string          // provider currently being verified ("" = none)

	Dirty  bool
	Busy   bool
	Error  string
	Notice string

	OnAddProvider    func(kind protocol.ProviderKind)
	OnRemoveProvider func(id string)
	OnRemoveKey      func(id string, removing bool)
	OnToggleEnabled  func(id string, enabled bool)
	OnAddModel       func(id, modelID string)
	OnRemoveModel    func(id, modelID string)
	OnVerify         func(id string)
	OnSave           func()
	OnUndo           func()
	OnFix            func(tab string, missing protocol.Missing)
}

// SkillSource says where a skill comes from; it decides the filter tab and whether it is editable.
type SkillSource string

const (
	SkillSourceInstalled SkillSource = "installed" // provided by an agent runtime, read-only
	SkillSourceBuiltIn   SkillSource = "builtin"   // ships with VibeValley, read-only
	SkillSourceCustom    SkillSource = "custom"    // user-authored, editable
)

// SkillItem is the light view-model of one skill row / detail.
type SkillItem struct {
	ID          string
	Name        string
	Description string
	Body        string // Markdown
	Source      SkillSource
	Enabled     bool
	Users       []string // names of agents that use the skill
}

// SkillsCatalogPanelProps configures the pure Skills master/detail panel.
// Selection, filter, search and editor drafts are caller-owned.
type SkillsCatalogPanelProps struct {
	Zh     bool
	Skills []SkillItem

	Filter   string // "installed" | "builtin" | "custom"; defaults to "installed"
	OnFilter func(filter string)
	Search   *myui.Signal[string]

	SelectedID string
	OnSelect   func(id string)

	Creating bool // detail shows an empty custom editor
	OnNew    func()

	Fields FieldSource // custom editor drafts: "name", "desc", "body"

	Busy   bool
	Error  string
	Notice string

	OnToggle func(id string, enabled bool)
	OnSave   func()
	OnCancel func() // leaves the "new skill" editor
	OnDelete func(id string)

	PreviewWidth float32 // markdown wrap width of the detail; defaults to 560
}

// NavItem defines one 2nd-level indented Settings sidebar destination.
// Every item's ID maps uniquely to a real settings panel so active highlight never drifts.
type NavItem struct {
	ID    string
	Label string // accessibility / test label
	Icon  string
	Text  string
	Badge string // optional compact right-aligned count / status meta
}

// NavGroup defines one 1st-level Settings mental domain containing indented 2nd-level items.
type NavGroup struct {
	ID    string
	Icon  string
	Title string
	Items []NavItem
}

// SidebarProps configures the two-level indented Settings navigation sidebar component.
type SidebarProps struct {
	ActiveTab           string
	ActiveTabFn         func() string
	Groups              []NavGroup
	GroupsFn            func() []NavGroup
	CollapsedDomains    map[string]bool
	CollapsedDomainsFn  func() map[string]bool
	ScrollState         *myui.ScrollState
	OnToggleDomain      func(domainID string)
	RenderSearchBox     func()
	RenderSearchResults func() bool
	OnSelectTab         func(id string)
	OnOpenShortcuts     func()
}

// AppearancePanelProps configures the pure Appearance settings panel.
// Optional blocks (Motion, UI Scale, Mono font picker, Terminal size, specimen) render only
// when their callbacks/signals are supplied, so a Theme-only host keeps working.
type AppearancePanelProps struct {
	Zh bool

	ThemeChoice   string // "light" | "dark" | "system"
	OnSelectTheme func(id string)

	MotionChoice   string // "on" | "off" | "system"
	OnSelectMotion func(id string)

	UIScale         int // 90 | 100 | 110 | 125 (percent)
	OnSelectUIScale func(percent int)

	MonoFont         string
	InstalledFonts   []string             // host-installed monospace families (empty = presets only)
	FontPickerOpen   *myui.Signal[bool]   // caller-owned
	FontQuery        *myui.Signal[string] // caller-owned search text
	PreviewFont      *myui.Signal[string] // caller-owned focus preview family ("" = none)
	FontListScroll   *myui.ScrollState
	OnSelectMonoFont func(family string)

	TerminalFontSize         int // pt
	OnSelectTerminalFontSize func(pt int)

	Error string
}

// IslandAgent is one agent row in the Dynamic Island per-agent policy table.
type IslandAgent struct {
	ID   string
	Name string
	Code string // short code badge, e.g. "SK"
	Role string // avatar role tint, e.g. "backend"
}

// IslandAgentPolicy is the per-agent Dynamic Island display policy.
type IslandAgentPolicy struct {
	Visibility       string // "pinned" | "normal" | "alertsOnly" | "muted" (empty = normal)
	RingTone         string // "auto" | "leaf" | "wheat" | "berry" | "water" (empty = auto)
	ShowRuntimeBadge bool
}

// GeneralPanelProps configures the pure General settings panel.
type GeneralPanelProps struct {
	Zh bool

	Locale          string // "zh" | "en"
	StartupLanding  string // "workbench" | "farm"
	OnSelectLocale  func(id string)
	OnSelectStartup func(id string)
}

// IslandPanelProps configures the pure Dynamic Island settings panel.
// All toggle signals must be owned outside render (never allocated per frame).
type IslandPanelProps struct {
	Zh bool

	IslandEnabled        *myui.Signal[bool]
	IslandTriggerMode    string // "always" | "active" | "alerts"
	IslandCompactStyle   string // "full" | "compact" | "minimal"
	IslandHidePaths      *myui.Signal[bool]
	OnSelectTriggerMode  func(id string)
	OnSelectCompactStyle func(id string)

	// Agents + AgentPolicies drive the typed AgentPolicyRow table and the live preview strip.
	Agents          []IslandAgent
	AgentPolicies   map[string]IslandAgentPolicy
	OnAgentVis      func(agentID, visibility string)
	OnAgentRingTone func(agentID, tone string)
	OnAgentBadge    func(agentID string, show bool)

	// OmitAgentTable hides the inline per-agent table when Teammates is rendered on its own sub-pane.
	OmitAgentTable bool

	// RenderAgentPolicies is an optional host slot rendered after the typed table.
	RenderAgentPolicies func()
}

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

// Page owns all desktop Settings UI state, sub-panel caches, and async RPC tasks
// on the MyGo main thread with zero mutexes.
type Page struct {
	RemoteURLInput   *myui.Signal[string]
	RemoteTokenInput *myui.Signal[string]
	remote           remoteAccess
	rev              *myui.Signal[uint64]

	extra  *settingsExtraState
	outbox *connectorOutboxUIState
	ux     *setupUXState
}

// BuildMonoFontOptions puts genuinely installed fonts first (curated order, then alphabetical)
// followed by uninstalled preset fallbacks. Without a host font list only presets are returned.
func BuildMonoFontOptions(hostFonts []string, current string) []MonoFontOption {
	return buildMonoFontOptionsImpl(hostFonts, current)
}

// FilterMonoFonts keeps options whose name contains query (case-insensitive, whitespace-insensitive).
func FilterMonoFonts(opts []MonoFontOption, query string) []MonoFontOption {
	return filterMonoFontsImpl(opts, query)
}

// SaveBar renders `<TestID>-savebar` with `<TestID>-save` / `<TestID>-undo` buttons.
// It renders nothing when the form is clean and there is no message to show.
func SaveBar(p design.Palette, props SaveBarProps) {
	saveBarImpl(p, props)
}

// KeyRow renders the saved-key status chip, a password input for a replacement key and
// a stage/undo removal button. Real secrets never travel back to the UI; only KeyStatus does.
func KeyRow(p design.Palette, props KeyRowProps) {
	keyRowImpl(p, props)
}

// ReadinessCard renders `readiness` with one `readiness-row-ready` / `readiness-row-lacking`
// row per feature (or per shared missing reason) and a `readiness-fix` jump link.
func ReadinessCard(p design.Palette, props ReadinessCardProps) {
	readinessCardImpl(p, props)
}

// UnsavedSwitchDialog renders the `settings-unsaved-switch` modal with save / discard / stay actions.
func UnsavedSwitchDialog(p design.Palette, props UnsavedSwitchDialogProps) {
	unsavedSwitchDialogImpl(p, props)
}

// IslandPreviewStrip renders `settings-island-preview`: the dark notch pill in the chosen
// compact style, honoring per-agent ring tone, pin/mute order, hide-paths and enabled dimming.
func IslandPreviewStrip(p design.Palette, props IslandPreviewStripProps) {
	islandPreviewStripImpl(p, props)
}

// IslandPanel renders the Dynamic Island settings panel with live notch stage and concise <=5-char labels.
func IslandPanel(p design.Palette, props IslandPanelProps) {
	islandPanelImpl(p, props)
}

// MemorySourceKey builds the FieldSource / BoolSource key of one memory-source draft field.
// Fields: "url", "user", "key" (strings); "enabled", "read", "write", "everything",
// "open" (card expanded) and "removeKey" (saved key staged for removal) (bools).
func MemorySourceKey(kind protocol.MemorySourceKind, field string) string {
	return memorySourceKeyImpl(kind, field)
}

// MemorySourcesPanel renders the Nowledge Mem and EverOS memory-source cards and their SaveBar.
func MemorySourcesPanel(p design.Palette, props MemorySourcesPanelProps) {
	memorySourcesPanelImpl(p, props)
}

// GitHubTokenPanel renders the GitHub access page: how pull requests are delivered,
// the local gh CLI state with a refresh button, and the personal access token form.
func GitHubTokenPanel(p design.Palette, props GitHubTokenPanelProps) {
	gitHubTokenPanelImpl(p, props)
}

// BindingsFromStatus lifts the per-scene primary bindings out of a provider status snapshot.
func BindingsFromStatus(s protocol.ProviderStatus) map[protocol.ProviderScene]protocol.ProviderBinding {
	return bindingsFromStatusImpl(s)
}

// ModelsPolicyPanel renders the Models routing form: readiness, core default scenes (with progressive
// disclosure for granular sub-scenes when AdvancedOpen != nil), and Deep Web Search.
func ModelsPolicyPanel(p design.Palette, props ModelsPolicyPanelProps) {
	modelsPolicyPanelImpl(p, props)
}

// AppearancePanel renders Theme, Motion, UI Scale, the searchable monospace font picker with
// focus preview, terminal font size and the live UI + `0O1lI` code specimen card.
// Every block beyond Theme is opt-in through its props so minimal hosts keep working.
func AppearancePanel(p design.Palette, props AppearancePanelProps) {
	appearancePanelImpl(p, props)
}

// GeneralPanel renders the concise General settings card (Language & Default Startup).
func GeneralPanel(p design.Palette, props GeneralPanelProps) {
	generalPanelImpl(p, props)
}

// Sidebar renders the 216px two-level indented Settings navigation tree:
// 5 top-level mental domains with collapsible indented sub-items along a crisp vertical guide rail.
func Sidebar(p design.Palette, props SidebarProps) {
	sidebarImpl(p, props)
}

// Monogram returns the uppercase initial used by the monogram avatar for name (or "U" when empty).
func Monogram(name string) string {
	return monogramImpl(name)
}

// inputs and an avatar grid (monogram, 15 presets, upload tile, clear-custom action).
func ProfilePanel(p design.Palette, props ProfilePanelProps) {
	profilePanelImpl(p, props)
}

// DataAboutExtras renders `settings-updates-panel`: Version, the `vibevalley` CLI install /
// replace / remove row, the storage backend and every data path with Copy & Reveal callbacks.
func DataAboutExtras(p design.Palette, props DataAboutExtrasProps) {
	dataAboutExtrasImpl(p, props)
}

// ModelProvidersPanel renders the Model Providers form: readiness, Active / Idle provider
// groups, the Add Provider picker and the sticky save bar. Root label `settings-providers`.
func ModelProvidersPanel(p design.Palette, props ModelProvidersPanelProps) {
	modelProvidersPanelImpl(p, props)
}

// SkillItemFromProtocol maps a protocol.Skill: BuiltIn skills are read-only, the rest are custom.
func SkillItemFromProtocol(s protocol.Skill) SkillItem {
	return skillItemFromProtocolImpl(s)
}

// SkillsCatalogPanel renders the Skills page: a filterable list on the left and, on the right,
// a read-only Markdown preview for installed / built-in skills or an editor for custom ones.
func SkillsCatalogPanel(p design.Palette, props SkillsCatalogPanelProps) {
	skillsCatalogPanelImpl(p, props)
}

// DefaultNavGroups returns the canonical 5-domain × 2-level indented Settings navigation tree
// using the active locale (all Chinese titles <= 4 characters).
func DefaultNavGroups() []NavGroup {
	return defaultNavGroupsImpl()
}

// NavGroupsForLocale returns the 5-domain × 2-level indented Settings tree for zh or en.
func NavGroupsForLocale(zh bool) []NavGroup {
	return navGroupsForLocaleImpl(zh)
}

// VoicePanel renders the Voice settings page: readiness, call / MOSS verification,
// bound models and the persona + greeting form.
func VoicePanel(p design.Palette, props VoicePanelProps) {
	voicePanelImpl(p, props)
}

// New constructs a Settings page initialized with defaults.
func New() *Page {
	return newImpl()
}
