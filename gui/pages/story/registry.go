package story

import (
	"fmt"
	"math"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/git"
	"vibevalley.dev/vibevalley/gui/components/workspace"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/chart"
	"vibevalley.dev/vibevalley/pkg/pinyin"
)

// Group identifies one of the 8 Story sidebar categories.
type Group string

const (
	GroupFlows       Group = "flows"
	GroupFoundations Group = "foundations"
	GroupInputs      Group = "inputs"
	GroupSelection   Group = "selection"
	GroupNavigation  Group = "navigation"
	GroupFeedback    Group = "feedback"
	GroupData        Group = "data"
	GroupAgentic     Group = "agentic"
	GroupArtifacts   Group = "artifacts"
)

// GroupMeta describes a sidebar category's display metadata.
type GroupMeta struct {
	ID    Group
	Code  string
	Title string
}

// AllGroups returns the canonical Story categories in display order.
func AllGroups() []GroupMeta {
	return []GroupMeta{
		{ID: GroupFlows, Code: "00", Title: "State Flows · 全状态叙事板"},
		{ID: GroupFoundations, Code: "01", Title: "Foundations"},
		{ID: GroupInputs, Code: "02", Title: "Inputs & Actions"},
		{ID: GroupSelection, Code: "03", Title: "Selection & Toggles"},
		{ID: GroupNavigation, Code: "04", Title: "Navigation & Overlays"},
		{ID: GroupFeedback, Code: "05", Title: "Feedback & Display"},
		{ID: GroupData, Code: "06", Title: "Data & Chart Cards"},
		{ID: GroupAgentic, Code: "07", Title: "Agentic & Work Streams"},
		{ID: GroupArtifacts, Code: "08", Title: "Rich Artifacts & Native Surfaces"},
	}
}

// Status indicates a component's alignment state against the Go component registry.
type Status uint8

const (
	StatusReady Status = iota
	StatusConverge
	StatusMissing
)

// String returns a concise human-readable label for Status.
func (s Status) String() string {
	switch s {
	case StatusReady:
		return "Ready"
	case StatusConverge:
		return "Converge"
	default:
		return "Planned"
	}
}

// Dataset toggles between realistic demo fixtures and break-ui worst-case stress fixtures.
type Dataset uint8

const (
	DataDemo Dataset = iota
	DataWorstCase
)

// ThemeMode selects single-theme or side-by-side dual-theme rendering in the stage.
type ThemeMode uint8

const (
	ThemeLight ThemeMode = iota
	ThemeDark
	ThemeDual
)

// SurfaceKind selects one of VibeValley's 4 elevation backdrops on the component stage.
type SurfaceKind uint8

const (
	SurfaceRail SurfaceKind = iota
	SurfaceSide
	SurfacePage
	SurfaceElevated
)

// Variant renders one cell of a story's variant matrix (e.g. tone x size x state).
type Variant struct {
	Name   string
	Render func(p design.Palette, k *Knobs, d Dataset)
}

// FlowTransition documents one user or system action that transitions a FlowState
// artboard to another FlowState in the same StorySpec.
type FlowTransition struct {
	Trigger string // Action description, e.g. "点击机器胶囊" / "按下 Enter 批准"
	Target  string // Target FlowState.ID
	Kind    string // "user" (default) | "system" | "error"
}

// FlowState defines one static pure-mock artboard inside a Figma-style State Flow Board.
type FlowState struct {
	ID          string
	Title       string
	Subtitle    string
	Badge       string
	Tone        design.TagTone
	Width       float32 // Optional artboard preferred width (0 = fluid 520..680)
	Transitions []FlowTransition
	Render      func(p design.Palette, d Dataset)
}

// StorySpec registers one interactive component story or multi-state flow board in the catalog.
type StorySpec struct {
	ID       string // kebab-case ID (e.g. "segmented-control")
	Title    string
	Group    Group
	Ring     int    // 0=design, 1=widgets, 2=components/chart, 3=shell/page
	GoPath   string // e.g. "gui/design.SegmentedControl"
	Status   Status
	Summary  string
	Snippet  string
	Keywords []string
	Knobs    func(k *Knobs)
	Render   func(p design.Palette, k *Knobs, d Dataset)
	Variants []Variant
	Flow     []FlowState
}

var (
	registryOnce sync.Once
	registryAll  []StorySpec
	registryByID map[string]StorySpec
)

func initRegistry() {
	registryOnce.Do(func() {
		groups := [][]StorySpec{
			stories00Flows(),
			stories01Foundations(),
			stories02Inputs(),
			stories03Selection(),
			stories04Navigation(),
			stories05Feedback(),
			stories06Data(),
			stories07Agentic(),
			stories07AgenticExisting(),
			stories07AgenticMore(),
			stories07AgenticGallery(),
			stories07OarComponents(),
			stories08Artifacts(),
		}
		total := 0
		for _, g := range groups {
			total += len(g)
		}
		registryAll = make([]StorySpec, 0, total)
		registryByID = make(map[string]StorySpec, total)
		for _, g := range groups {
			for _, spec := range g {
				if spec.Snippet == "" {
					spec.Snippet = defaultSnippet(spec)
				}
				registryAll = append(registryAll, spec)
				registryByID[spec.ID] = spec
			}
		}
	})
}

func defaultSnippet(s StorySpec) string {
	return "// " + s.Title + " (" + s.ID + ")\n// Symbol: " + s.GoPath
}

// All returns every registered StorySpec in canonical group order.
func All() []StorySpec {
	initRegistry()
	return registryAll
}

// ByID looks up a registered story by its kebab-case ID.
func ByID(id string) (StorySpec, bool) {
	initRegistry()
	spec, ok := registryByID[id]
	return spec, ok
}

// ByGroup returns all stories belonging to a specific category.
func ByGroup(g Group) []StorySpec {
	initRegistry()
	var out []StorySpec
	for _, s := range registryAll {
		if s.Group == g {
			out = append(out, s)
		}
	}
	return out
}

// Filter returns stories matching query (substring, fuzzy subsequence, or pinyin.Match)
// and ringFilter (-1 for all rings, or 0/1/2/3).
func Filter(query string, ringFilter int) []StorySpec {
	initRegistry()
	q := strings.TrimSpace(strings.ToLower(query))
	out := make([]StorySpec, 0, len(registryAll))
	for _, s := range registryAll {
		if ringFilter >= 0 && s.Ring != ringFilter {
			continue
		}
		if q != "" && !matchesStory(s, q) {
			continue
		}
		out = append(out, s)
	}
	return out
}

func matchesStory(s StorySpec, q string) bool {
	if matchesToken(s.ID, q) || matchesToken(s.Title, q) || matchesToken(s.GoPath, q) || matchesToken(s.Summary, q) {
		return true
	}
	for _, kw := range s.Keywords {
		if matchesToken(kw, q) {
			return true
		}
	}
	return false
}

func matchesToken(haystack, query string) bool {
	if haystack == "" {
		return false
	}
	low := strings.ToLower(haystack)
	if strings.Contains(low, query) {
		return true
	}
	if pinyin.Match(haystack, query) {
		return true
	}
	return fuzzySubsequence(low, query)
}

func fuzzySubsequence(haystack, needle string) bool {
	if len(needle) < 2 {
		return false
	}
	hr := []rune(haystack)
	nr := []rune(needle)
	ni := 0
	for _, r := range hr {
		if r == nr[ni] {
			ni++
			if ni == len(nr) {
				return true
			}
		}
	}
	return false
}

// KnobKind identifies the value type of a live inspector knob.
type KnobKind uint8

const (
	KnobBool KnobKind = iota
	KnobEnum
	KnobString
	KnobFloat
)

// KnobEntry stores one live myui.Signal knob and its inspector metadata.
type KnobEntry struct {
	Key       string
	Label     string
	Kind      KnobKind
	BoolSig   *myui.Signal[bool]
	EnumSig   *myui.Signal[string]
	EnumOpts  []string
	StringSig *myui.Signal[string]
	FloatSig  *myui.Signal[float32]
	FloatMin  float32
	FloatMax  float32
	FloatStep float32
}

// Knobs holds per-story reactive signals created once and shared between the live stage
// and the right-hand inspector without rebuilding subtrees.
type Knobs struct {
	Entries    []KnobEntry
	byKey      map[string]int
	LayerStack *design.LayerStack
	OnLayerOps func()
}

// NewKnobs initializes an empty per-story Knobs container.
func NewKnobs(layers *design.LayerStack, onLayerOps func()) *Knobs {
	if layers == nil {
		layers = design.NewLayerStack()
	}
	return &Knobs{
		byKey:      make(map[string]int, 8),
		LayerStack: layers,
		OnLayerOps: onLayerOps,
	}
}

// Bool declares or retrieves a boolean signal knob.
func (k *Knobs) Bool(key, label string, def bool) *myui.Signal[bool] {
	if idx, ok := k.byKey[key]; ok {
		return k.Entries[idx].BoolSig
	}
	sig := myui.NewSignal(def)
	k.byKey[key] = len(k.Entries)
	k.Entries = append(k.Entries, KnobEntry{
		Key:     key,
		Label:   label,
		Kind:    KnobBool,
		BoolSig: sig,
	})
	return sig
}

// Enum declares or retrieves a string-enum signal knob.
func (k *Knobs) Enum(key, label, def string, opts ...string) *myui.Signal[string] {
	if idx, ok := k.byKey[key]; ok {
		return k.Entries[idx].EnumSig
	}
	sig := myui.NewSignal(def)
	k.byKey[key] = len(k.Entries)
	k.Entries = append(k.Entries, KnobEntry{
		Key:      key,
		Label:    label,
		Kind:     KnobEnum,
		EnumSig:  sig,
		EnumOpts: opts,
	})
	return sig
}

// String declares or retrieves a free-text string signal knob.
func (k *Knobs) String(key, label, def string) *myui.Signal[string] {
	if idx, ok := k.byKey[key]; ok {
		return k.Entries[idx].StringSig
	}
	sig := myui.NewSignal(def)
	k.byKey[key] = len(k.Entries)
	k.Entries = append(k.Entries, KnobEntry{
		Key:       key,
		Label:     label,
		Kind:      KnobString,
		StringSig: sig,
	})
	return sig
}

// Float declares or retrieves a bounded float32 signal knob.
func (k *Knobs) Float(key, label string, def, minV, maxV, step float32) *myui.Signal[float32] {
	if idx, ok := k.byKey[key]; ok {
		return k.Entries[idx].FloatSig
	}
	if step <= 0 {
		step = 1
	}
	sig := myui.NewSignal(design.ClampFloat32(def, minV, maxV))
	k.byKey[key] = len(k.Entries)
	k.Entries = append(k.Entries, KnobEntry{
		Key:       key,
		Label:     label,
		Kind:      KnobFloat,
		FloatSig:  sig,
		FloatMin:  minV,
		FloatMax:  maxV,
		FloatStep: step,
	})
	return sig
}

// NotifyLayers pings the inspector probe after a story opens or closes a LayerStack entry.
func (k *Knobs) NotifyLayers() {
	if k != nil && k.OnLayerOps != nil {
		k.OnLayerOps()
	}
}

// RenderInspectorKnobs renders Run-Once interactive controls for every knob in k.
// Must be mounted outside myui.Dynamic (e.g. inside myui.DynamicOn keyed on story ID)
// so string TextField knobs retain focus and caret across signal updates.
func RenderInspectorKnobs(p design.Palette, k *Knobs) {
	if k == nil || len(k.Entries) == 0 {
		myui.Text("No configurable knobs for this story.").Style(
			design.FontSans(),
			style.FontSize(design.DefaultTypography.SizeXS.Size),
			style.TextColor(p.Faint),
		)
		return
	}
	myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
		for i := range k.Entries {
			entry := k.Entries[i]
			switch entry.Kind {
			case KnobBool:
				renderBoolKnob(p, entry)
			case KnobEnum:
				renderEnumKnob(p, entry)
			case KnobString:
				renderStringKnob(p, entry)
			case KnobFloat:
				renderFloatKnob(p, entry)
			}
		}
	})
}

func renderBoolKnob(p design.Palette, e KnobEntry) {
	myui.Row().Style(
		style.Width(style.Percent(100)),
		style.Justify(style.SpaceBetween),
		style.Align(style.Center),
		style.Gap(8),
	).Children(func() {
		myui.Text(e.Label).Style(
			design.FontSans(),
			style.FontSize(design.DefaultTypography.SizeXS.Size),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(p.Ink),
		)
		design.Switch(e.BoolSig, "", p).Label("story-knob-" + e.Key)
	})
}

func renderEnumKnob(p design.Palette, e KnobEntry) {
	myui.Column().Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
		myui.Text(e.Label).Style(
			design.FontSans(),
			style.FontSize(design.DefaultTypography.SizeXS.Size),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(p.Muted),
		)
		myui.Row().Style(style.Wrap(true), style.Gap(4), style.Width(style.Percent(100))).Children(func() {
			for _, opt := range e.EnumOpts {
				val := opt
				myui.ButtonBase().
					Label("story-knob-"+e.Key+"-"+val).
					Style(
						style.Height(24),
						style.PaddingX(8),
						style.Radius(design.DefaultRadii.SM),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Cursor(style.CursorPointer),
						style.BorderWidth(1),
						style.Dynamic(func() style.Attr {
							if e.EnumSig.Get() == val {
								return style.Background(p.Selected)
							}
							return style.Background(p.Card)
						}),
						style.Dynamic(func() style.Attr {
							if e.EnumSig.Get() == val {
								return style.BorderColor(p.Accent)
							}
							return style.BorderColor(p.Line)
						}),
					).
					OnClick(func() { e.EnumSig.Set(val) }).
					Children(func() {
						myui.Text(val).Style(
							design.FontSans(),
							style.FontSize(design.DefaultTypography.Size2XS.Size),
							style.FontWeight(design.FontWeightRegular),
							style.Dynamic(func() style.Attr {
								if e.EnumSig.Get() == val {
									return style.TextColor(p.Accent)
								}
								return style.TextColor(p.Muted)
							}),
						)
					})
			}
		})
	})
}

func renderStringKnob(p design.Palette, e KnobEntry) {
	myui.Column().Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
		myui.Text(e.Label).Style(
			design.FontSans(),
			style.FontSize(design.DefaultTypography.SizeXS.Size),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(p.Muted),
		)
		design.TextField(e.StringSig, e.Label, p).Label("story-knob-" + e.Key)
	})
}

func renderFloatKnob(p design.Palette, e KnobEntry) {
	myui.Column().Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
		myui.Row().Style(
			style.Width(style.Percent(100)),
			style.Justify(style.SpaceBetween),
			style.Align(style.Center),
		).Children(func() {
			myui.Text(e.Label).Style(
				design.FontSans(),
				style.FontSize(design.DefaultTypography.SizeXS.Size),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(p.Muted),
			)
			myui.Dynamic(func() {
				v := e.FloatSig.Get()
				txt := fmt.Sprintf("%.1f", v)
				if math.Abs(float64(v-float32(int(v)))) < 0.01 {
					txt = fmt.Sprintf("%.0f", v)
				}
				myui.Text(txt).Style(design.TabularTextStyle(design.DefaultTypography.SizeXS, design.FontWeightMedium, p.Ink)...)
			})
		})
		myui.Row().Style(style.Gap(6), style.Align(style.Center), style.Width(style.Percent(100))).Children(func() {
			design.CompactIconButton("minus", "Decrease "+e.Label, design.CompactToneDefault, p).
				Label("story-knob-" + e.Key + "-dec").
				OnClick(func() {
					next := design.ClampFloat32(e.FloatSig.Get()-e.FloatStep, e.FloatMin, e.FloatMax)
					e.FloatSig.Set(next)
				})
			myui.Box().Style(
				style.Grow(1),
				style.Height(6),
				style.Radius(3),
				style.Background(p.Line),
				style.Overflow(style.Clip),
			).Children(func() {
				myui.Box().Style(
					style.Height(style.Percent(100)),
					style.Radius(3),
					style.Background(p.Accent),
					style.Dynamic(func() style.Attr {
						span := e.FloatMax - e.FloatMin
						pct := float32(0)
						if span > 0 {
							pct = (e.FloatSig.Get() - e.FloatMin) / span * 100
						}
						return style.Width(style.Percent(design.ClampFloat32(pct, 0, 100)))
					}),
				)
			})
			design.CompactIconButton("add", "Increase "+e.Label, design.CompactToneDefault, p).
				Label("story-knob-" + e.Key + "-inc").
				OnClick(func() {
					next := design.ClampFloat32(e.FloatSig.Get()+e.FloatStep, e.FloatMin, e.FloatMax)
					e.FloatSig.Set(next)
				})
		})
	})
}

// FixtureName returns a realistic or worst-case person/agent name.
func FixtureName(d Dataset) string {
	if d == DataWorstCase {
		return "沈括-Alexander-Bartholomew-von-Humboldt-الرحمن-🚀🔥-ExtremelyLongUnbreakableTeammateIdentifier"
	}
	return "沈括"
}

// FixtureShortName returns a single-character or normal name.
func FixtureShortName(d Dataset) string {
	if d == DataWorstCase {
		return "X"
	}
	return "林徽"
}

// FixtureEmail returns a normal or unbreakable stress email.
func FixtureEmail(d Dataset) string {
	if d == DataWorstCase {
		return "super.long.unbreakable.service-account+vibevalley-production-cluster-eu-west-01@sub.enterprise.example.engineering"
	}
	return "shenkuo@vibevalley.dev"
}

// FixtureTitle returns a normal or overflow-stress heading.
func FixtureTitle(d Dataset) string {
	if d == DataWorstCase {
		return "【紧急 P0】网关 OAuth2 PKCE 令牌轮换与多租户限流改造 + Zero-Downtime Failover Verification Across 128 Shards 🚀"
	}
	return "网关 OAuth2 PKCE 令牌轮换"
}

// FixtureSubtitle returns a normal or stress description.
func FixtureSubtitle(d Dataset) string {
	if d == DataWorstCase {
		return "包含超长路径 /Users/administrator/workspaces/vibevalley-monorepo/internal/server/gateway/rate_limiter_sliding_window_v2.go、CJK 混排、العربية 与极值数字 99,999,999。"
	}
	return "覆盖令牌签发、刷新与多租户滑动窗口限流。"
}

// FixtureCount returns a normal or extreme count.
func FixtureCount(d Dataset) int {
	if d == DataWorstCase {
		return 99999
	}
	return 12
}

// FixtureTags returns normal or stress tag labels.
func FixtureTags(d Dataset) []string {
	if d == DataWorstCase {
		return []string{
			"Backend-Infrastructure-Core-Gateway",
			"P0-阻塞🔥",
			"العربية",
			"i18n/zh-Hans-CN",
			"CGO_ENABLED=0",
			"99999+",
		}
	}
	return []string{"Backend", "Gateway", "Security"}
}

// FixtureCode returns Go source code for CodeBlock / DiffView / ViewerSurface stories.
func FixtureCode(d Dataset) string {
	if d == DataWorstCase {
		return `package gateway

// ExtremelyLongCommentLineWithoutNaturalBreakPoints_0123456789_ABCDEFGHIJKLMNOPQRSTUVWXYZ_abcdefghijklmnopqrstuvwxyz_测试中文与Emoji🚀🔥
func VerifySlidingWindowRateLimitAcrossMultiTenantClusters(ctx context.Context, tenantID string, burstLimit, sustainedPerMinute int64) error {
	if tenantID == "" || burstLimit <= 0 {
		return ErrInvalidTenantQuotaConfiguration
	}
	return nil
}
`
	}
	return `package design

// StoryPalette returns VibeValley's warm paper palette.
func StoryPalette(dark bool) Palette {
	if dark {
		return DarkPalette
	}
	return LightPalette
}
`
}

// FixtureDiffPair returns (oldText, newText) for DiffView stories.
func FixtureDiffPair(d Dataset) (string, string) {
	if d == DataWorstCase {
		return "const maxRetries = 3\nconst endpoint = \"https://api.old-cluster.internal/v1/sessions/stream?token=redacted_very_long_query_parameter_segment\"\n",
			"const maxRetries = 12\nconst endpoint = \"https://api.v2-multi-region-failover.vibevalley.dev/v2/sessions/stream?mode=sse&compress=zstd&shard=128\"\nconst enableCircuitBreaker = true\n"
	}
	return "const timeout = 5 * time.Second\nfunc Run() error {\n\treturn nil\n}\n",
		"const timeout = 15 * time.Second\nfunc Run(ctx context.Context) error {\n\treturn ctx.Err()\n}\n"
}

// FixtureMarkdown returns sample Markdown for VvMarkdown stories.
func FixtureMarkdown(d Dataset) string {
	if d == DataWorstCase {
		return "# 超长标题 · " + FixtureTitle(d) + "\n\n" +
			"联系 `" + FixtureEmail(d) + "` 查看 `gui/pages/story/view.go:1-120`。\n\n" +
			"- [x] 零 `Untracked` 信号读取\n- [ ] 极端长度表格与 emoji 🚀🔥\n\n" +
			"```go\n" + FixtureCode(d) + "```\n"
	}
	return "## Story Workbench\n\n" +
		"VibeValley runs **Run-Once** MyGo 1.0 components across Light & Dark paper themes.\n\n" +
		"- Zero `CGO_ENABLED=1` dependencies\n" +
		"- Fine-grained `myui.Signal` reactivity\n" +
		"- Built-in `LayerStack` Esc dismissal\n"
}

// FixtureSampleIssues returns realistic or stress protocol.Issue items.
func FixtureSampleIssues(d Dataset) []protocol.Issue {
	if d == DataWorstCase {
		return []protocol.Issue{
			{Id: "iss_99999", Number: 99999, Title: FixtureTitle(d), Status: protocol.IssueStatusInProgress, Priority: "urgent"},
			{Id: "iss_100000", Number: 100000, Title: "X", Status: protocol.IssueStatusBacklog, Priority: "low"},
		}
	}
	return []protocol.Issue{
		{Id: "iss_42", Number: 42, Title: "网关 OAuth2 PKCE 令牌轮换", Status: protocol.IssueStatusInProgress, Priority: "high"},
		{Id: "iss_43", Number: 43, Title: "补齐 Story 契约测试与预算探针", Status: protocol.IssueStatusInReview, Priority: "medium"},
		{Id: "iss_44", Number: 44, Title: "移动端列表滚动惯性微调", Status: protocol.IssueStatusDone, Priority: "low"},
	}
}

// FixtureTreeNodes returns sample TreeView nodes.
func FixtureTreeNodes(d Dataset) []widgets.TreeItemNode {
	if d == DataWorstCase {
		return []widgets.TreeItemNode{
			{
				ID: "root-worst", Label: "gui/components/extremely-deep-nested-workspace-directory-name-0123456789", Icon: "folder",
				Children: []widgets.TreeItemNode{
					{ID: "leaf-1", Label: "unbreakable_filename_with_many_segments_v2_final_revised.go", Icon: "file"},
					{ID: "leaf-2", Label: "中文文件名与Emoji🚀.md", Icon: "file"},
				},
			},
		}
	}
	return []widgets.TreeItemNode{
		{
			ID: "gui", Label: "gui", Icon: "folder",
			Children: []widgets.TreeItemNode{
				{ID: "design", Label: "design", Icon: "folder", Children: []widgets.TreeItemNode{
					{ID: "tokens", Label: "tokens.go", Icon: "file"},
					{ID: "paper", Label: "paper.go", Icon: "file"},
				}},
				{ID: "story", Label: "pages/story", Icon: "folder", Children: []widgets.TreeItemNode{
					{ID: "view", Label: "view.go", Icon: "file"},
					{ID: "registry", Label: "registry.go", Icon: "file"},
				}},
			},
		},
	}
}

// FixtureGitChanges returns sample git.ChangeItem slices.
func FixtureGitChanges(d Dataset) []git.ChangeItem {
	if d == DataWorstCase {
		return []git.ChangeItem{
			{Path: "gui/pages/story/extremely_long_component_story_file_name_for_overflow_testing.go", Status: "M", Added: 9999, Removed: 4321, Staged: true},
			{Path: "docs/design/06-desktop-architecture-and-topology.md", Status: "A", Added: 1200, Removed: 0},
		}
	}
	return []git.ChangeItem{
		{Path: "gui/shell/desktop/shell.go", Status: "M", Added: 14, Removed: 4, Staged: true},
		{Path: "gui/pages/story/view.go", Status: "A", Added: 320, Removed: 0, Staged: true},
		{Path: "gui/desktop/registry.go", Status: "M", Added: 6, Removed: 0},
	}
}

// FixtureFileTree returns sample workspace.FileTreeNode items.
func FixtureFileTree(d Dataset) []workspace.FileTreeNode {
	if d == DataWorstCase {
		return []workspace.FileTreeNode{
			{ID: "very-long", Label: "very-long-workspace-folder-name-without-spaces-0123456789", IsDir: true, Children: []workspace.FileTreeNode{
				{ID: "very-long/ultra.go", Label: "ultra_long_source_file_name_testing_middle_truncation.go", GitStatus: "M"},
			}},
		}
	}
	return []workspace.FileTreeNode{
		{ID: "gui", Label: "gui", IsDir: true, Children: []workspace.FileTreeNode{
			{ID: "gui/design", Label: "design", IsDir: true, Children: []workspace.FileTreeNode{
				{ID: "gui/design/tokens.go", Label: "tokens.go"},
			}},
			{ID: "gui/pages", Label: "pages", IsDir: true, Children: []workspace.FileTreeNode{
				{ID: "gui/pages/story/view.go", Label: "story/view.go", GitStatus: "A"},
			}},
		}},
		{ID: "AGENTS.md", Label: "AGENTS.md"},
	}
}

func toFloatPtrs(vals []float64) []*float64 {
	out := make([]*float64, len(vals))
	for i, v := range vals {
		out[i] = chart.FloatPtr(v)
	}
	return out
}

// FixtureChartSpec builds a valid kit/chart.ChartSpec for chart card stories.
func FixtureChartSpec(kind chart.ChartType, d Dataset) *chart.ChartSpec {
	labels := []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
	valsA := []float64{24, 38, 31, 52, 47, 63, 58}
	valsB := []float64{18, 22, 29, 34, 41, 39, 46}
	if d == DataWorstCase {
		labels = []string{"2026-W01-Long", "2026-W02-Long", "2026-W03-Long", "2026-W04-Long", "2026-W05-Long"}
		valsA = []float64{0, 99999, 12345, 543210, 42}
		valsB = []float64{100000, 0, 50000, 12000, 88888}
	}
	title := "Weekly Throughput"
	if d == DataWorstCase {
		title = FixtureTitle(d)
	}
	var ck chart.ChartKind
	switch kind {
	case chart.ChartTypeBar:
		ck = chart.ChartKind{
			Type: chart.ChartTypeBar,
			Bar: &chart.BarSpec{
				Categories: labels,
				Series: []chart.BarSeries{
					{Name: "Completed", Data: toFloatPtrs(valsA)},
					{Name: "Reviewed", Data: toFloatPtrs(valsB)},
				},
			},
		}
	case chart.ChartTypeArea:
		ck = chart.ChartKind{
			Type: chart.ChartTypeArea,
			Area: &chart.AreaSpec{
				Categories: labels,
				Series: []chart.LineSeries{
					{Name: "Tokens (k)", Data: toFloatPtrs(valsA)},
					{Name: "Cached (k)", Data: toFloatPtrs(valsB)},
				},
			},
		}
	case chart.ChartTypeCombo:
		ck = chart.ChartKind{
			Type: chart.ChartTypeCombo,
			Combo: &chart.ComboSpec{
				Categories: labels,
				Bars:       []chart.BarSeries{{Name: "Runs", Data: toFloatPtrs(valsA)}},
				Lines:      []chart.ComboLineSeries{{Name: "Pass %", Data: toFloatPtrs(valsB)}},
			},
		}
	case chart.ChartTypeScatter:
		pts := make([]chart.ScatterPoint, len(valsA))
		for i := range valsA {
			pts[i] = chart.ScatterPoint{X: float64(i+1) * 10, Y: valsA[i], Label: chart.StringPtr(labels[i])}
		}
		ck = chart.ChartKind{
			Type: chart.ChartTypeScatter,
			Scatter: &chart.ScatterSpec{
				Series: []chart.ScatterSeries{{Name: "Latency vs Load", Points: pts}},
			},
		}
	case chart.ChartTypeHeatmap:
		ck = chart.ChartKind{
			Type: chart.ChartTypeHeatmap,
			Heatmap: &chart.HeatmapSpec{
				YLabels: []string{"AM", "PM", "Eve"},
				XLabels: labels[:5],
				Values: [][]*float64{
					toFloatPtrs([]float64{12, 24, 38, 19, 44}),
					toFloatPtrs([]float64{30, 52, 41, 63, 28}),
					toFloatPtrs([]float64{8, 15, 22, 31, 49}),
				},
			},
		}
	default:
		ck = chart.ChartKind{
			Type: chart.ChartTypeLine,
			Line: &chart.LineSpec{
				Categories: labels,
				Series: []chart.LineSeries{
					{Name: "Active Agents", Data: toFloatPtrs(valsA)},
					{Name: "Queue Depth", Data: toFloatPtrs(valsB)},
				},
			},
		}
	}
	spec := chart.NewChartSpec(ck)
	spec.Title = chart.StringPtr(title)
	return &spec
}
