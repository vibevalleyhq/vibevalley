package chat

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// ---------------------------------------------------------------------------
// ThoughtChain
// ---------------------------------------------------------------------------

// ThoughtChainKind selects which process-tree step a ThoughtChainItem renders.
type ThoughtChainKind string

const (
	ThoughtChainThinking ThoughtChainKind = "thinking"
	ThoughtChainTool     ThoughtChainKind = "tool"
	ThoughtChainFiles    ThoughtChainKind = "files"
)

// ThoughtChainItem is one step inside ThoughtChain. Populate Thinking, Tool, or Files
// matching Kind (when Kind is empty, the first non-nil payload is used).
type ThoughtChainItem struct {
	Kind     ThoughtChainKind
	Thinking *ThinkingBlockProps
	Tool     *ToolUseBarProps
	Files    *FileChangeTreeProps
}

// ThoughtChainProps configures ThoughtChain: a declarative vertical process-tree container
// that automatically links ThinkingBlock, ToolUseBar, and FileChangeTree nodes along the
// continuous x = 11px vector spine with curved quadratic Bezier forks.
type ThoughtChainProps struct {
	Label        string
	Items        []ThoughtChainItem
	ConnectAbove bool
	ConnectBelow bool
}

var (
	thoughtChainRootStyle = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Gap(0),
		style.Overflow(style.Clip),
	)
)

func thoughtChainItemActive(it ThoughtChainItem) bool {
	switch thoughtChainResolvedKind(it) {
	case ThoughtChainThinking:
		return it.Thinking != nil && it.Thinking.Streaming
	case ThoughtChainTool:
		return it.Tool != nil && it.Tool.Running
	case ThoughtChainFiles:
		if it.Files == nil {
			return false
		}
		for _, f := range it.Files.Items {
			if f.Running {
				return true
			}
		}
	}
	return false
}

func thoughtChainResolvedKind(it ThoughtChainItem) ThoughtChainKind {
	if it.Kind != "" {
		return it.Kind
	}
	switch {
	case it.Thinking != nil:
		return ThoughtChainThinking
	case it.Tool != nil:
		return ThoughtChainTool
	case it.Files != nil:
		return ThoughtChainFiles
	default:
		return ""
	}
}

// ThoughtChain renders a declarative vertical process-tree connecting ThinkingBlock, ToolUseBar,
// and FileChangeTree steps along the x = 11px spine with automatic TreeSpineProps linking.
func ThoughtChain(p design.Palette, props ThoughtChainProps) myui.Element {
	lbl := props.Label
	if lbl == "" {
		lbl = "thought-chain"
	}
	// Precompute whether any item at or below index i is active so the spine highlights down to it.
	activeAtOrBelow := make([]bool, len(props.Items))
	running := false
	for i := len(props.Items) - 1; i >= 0; i-- {
		if thoughtChainItemActive(props.Items[i]) {
			running = true
		}
		activeAtOrBelow[i] = running
	}

	return myui.Column().Label(lbl).BaseStyle(thoughtChainRootStyle).Children(func() {
		for i, it := range props.Items {
			spine := TreeSpineProps{
				Enabled:      true,
				ConnectAbove: props.ConnectAbove || i > 0,
				ConnectBelow: props.ConnectBelow || i < len(props.Items)-1,
				ActiveBranch: activeAtOrBelow[i],
			}
			switch thoughtChainResolvedKind(it) {
			case ThoughtChainThinking:
				if it.Thinking != nil {
					cp := *it.Thinking
					cp.Spine = spine
					ThinkingBlock(p, cp)
				}
			case ThoughtChainTool:
				if it.Tool != nil {
					cp := *it.Tool
					cp.Spine = spine
					ToolUseBar(p, cp)
				}
			case ThoughtChainFiles:
				if it.Files != nil {
					cp := *it.Files
					cp.Spine = spine
					FileChangeTree(p, cp)
				}
			}
		}
	})
}

// ---------------------------------------------------------------------------
// AgentWorkspace
// ---------------------------------------------------------------------------

// WorkspaceTab identifies one segmented tab in AgentWorkspace.
type WorkspaceTab string

const (
	WorkspaceTabFiles    WorkspaceTab = "files"
	WorkspaceTabChanges  WorkspaceTab = "changes"
	WorkspaceTabTerminal WorkspaceTab = "terminal"
	WorkspaceTabPreview  WorkspaceTab = "preview"
)

// AgentWorkspaceProps configures the companion AgentWorkspace frame.
type AgentWorkspaceProps struct {
	ActiveTab    WorkspaceTab
	ChangesCount int
	ActivePath   string
	Collapsed    bool
	Zh           bool
	OnSelectTab  func(WorkspaceTab)
	OnToggle     func()
	Body         func()
}

var (
	agentWorkspaceRoot = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Radius(design.DefaultRadii.LG),
		style.BorderWidth(1),
		style.Overflow(style.Clip),
	)
	agentWorkspaceHeader = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Padding(6, 8, 6, 8),
		style.Gap(8),
	)
	agentWorkspaceTabGroup = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Padding(2, 2, 2, 2),
		style.Gap(2),
		style.Radius(design.DefaultRadii.MD),
		style.BorderWidth(1),
	)
	agentWorkspaceTabBtn = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(5),
		style.Height(24),
		style.PaddingX(8),
		style.Radius(design.DefaultRadii.SM),
		style.Cursor(style.CursorPointer),
	)
	agentWorkspaceCountBadge = style.Of(
		style.Padding(0.5, 5, 0.5, 5),
		style.Radius(design.DefaultRadii.Full),
		style.NoShrink(true),
	)
	agentWorkspaceBreadcrumb = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Gap(6),
		style.Padding(5, 10, 5, 10),
		style.BorderWidth(1, 0, 0, 0),
	)
	agentWorkspaceBodySlot = style.Of(
		style.Width(style.Percent(100)),
		style.Grow(1),
		style.MinWidth(0),
		style.BorderWidth(1, 0, 0, 0),
	)
)

type workspaceTabSpec struct {
	tab   WorkspaceTab
	icon  string
	label string
	zh    string
}

var workspaceTabs = [...]workspaceTabSpec{
	{tab: WorkspaceTabFiles, icon: "folder", label: "Files", zh: "文件"},
	{tab: WorkspaceTabChanges, icon: "diff", label: "Changes", zh: "变更"},
	{tab: WorkspaceTabTerminal, icon: "terminal", label: "Terminal", zh: "终端"},
	{tab: WorkspaceTabPreview, icon: "web", label: "Preview", zh: "预览"},
}

// AgentWorkspace renders a companion agent workspace frame with a segmented tab header
// (Files, Changes with count badge, Terminal, Preview), active path breadcrumb, collapse action,
// and body slot.
func AgentWorkspace(p design.Palette, props AgentWorkspaceProps) myui.Element {
	active := props.ActiveTab
	if active == "" {
		active = WorkspaceTabFiles
	}
	return myui.Column().
		Label("agent-workspace").
		BaseStyle(agentWorkspaceRoot, style.Background(p.Elevated), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().
				BaseStyle(agentWorkspaceHeader, style.Background(p.Side)).
				Children(func() {
					myui.Row().
						BaseStyle(agentWorkspaceTabGroup, style.Background(p.Page), style.BorderColor(p.Line)).
						Children(func() {
							for _, spec := range workspaceTabs {
								sp := spec
								isActive := sp.tab == active
								bg := style.Transparent
								fg := p.Muted
								weight := design.FontWeightRegular
								if isActive {
									bg = p.Elevated
									fg = p.Ink
									weight = design.FontWeightMedium
								}
								btn := myui.ButtonBase().
									Label("agent-workspace-tab-"+string(sp.tab)).
									BaseStyle(
										agentWorkspaceTabBtn,
										style.Background(bg),
										style.Hover(style.Background(p.Hover)),
										style.FocusVisible(style.BorderColor(p.Focus)),
									)
								if props.OnSelectTab != nil {
									btn = btn.OnClick(func() { props.OnSelectTab(sp.tab) })
								}
								btn.Children(func() {
									design.Icon(sp.icon, 12, fg)
									myui.Text(design.PickLocale(props.Zh, sp.zh, sp.label)).Style(
										agentCaptionAttrs,
										style.FontWeight(weight),
										style.TextColor(fg),
									)
									if sp.tab == WorkspaceTabChanges && props.ChangesCount > 0 {
										myui.Box().
											Label("agent-workspace-changes-count").
											BaseStyle(agentWorkspaceCountBadge, style.Background(p.Water.Alpha(0.16))).
											Children(func() {
												myui.Text(strconv.Itoa(props.ChangesCount)).Style(
													agentMonoAttrs,
													style.TextColor(p.Water),
												)
											})
									}
								})
							}
						})
					agentSpacer()
					toggleIcon := "chevronDown"
					toggleTip := design.PickLocale(props.Zh, "收起工作区", "Collapse workspace")
					if props.Collapsed {
						toggleIcon = "chevronRight"
						toggleTip = design.PickLocale(props.Zh, "展开工作区", "Expand workspace")
					}
					btn := design.CompactIconButton(toggleIcon, toggleTip, design.CompactToneDefault, p).
						Label("agent-workspace-collapse")
					if props.OnToggle != nil {
						btn.OnClick(props.OnToggle)
					}
				})

			if props.Collapsed {
				return
			}

			if props.ActivePath != "" {
				myui.Row().
					Label("agent-workspace-breadcrumb").
					BaseStyle(agentWorkspaceBreadcrumb, style.Background(p.Page), style.BorderColor(p.Line)).
					Children(func() {
						design.FileIcon(props.ActivePath, false, false, 13, p)
						design.MiddlePathText(
							props.ActivePath,
							agentMonoAttrs,
							style.Grow(1),
							style.MinWidth(0),
							style.TextColor(p.Muted),
						)
					})
			}

			if props.Body != nil {
				myui.Column().
					Label("agent-workspace-body").
					BaseStyle(agentWorkspaceBodySlot, style.Background(p.Page), style.BorderColor(p.Line)).
					Children(props.Body)
			}
		})
}

// ThinkingMode selects the visual indicator style for AgentLoading.
type ThinkingMode string

// AgentLoadingMode is the canonical alias for ThinkingMode.
type AgentLoadingMode = ThinkingMode

const (
	ThinkingWave     ThinkingMode = "wave"
	ThinkingSpin     ThinkingMode = "spin"
	ThinkingStars    ThinkingMode = "stars"
	ThinkingInfinity ThinkingMode = "infinity"
	ThinkingTimer    ThinkingMode = "timer"

	AgentLoadingWave     AgentLoadingMode = ThinkingWave
	AgentLoadingSpin     AgentLoadingMode = ThinkingSpin
	AgentLoadingStars    AgentLoadingMode = ThinkingStars
	AgentLoadingInfinity AgentLoadingMode = ThinkingInfinity
	AgentLoadingTimer    AgentLoadingMode = ThinkingTimer
)

// AgentLoadingProps configures the canonical AgentLoading live indicator.
type AgentLoadingProps struct {
	Mode       AgentLoadingMode
	Label      string
	Stage      string
	Detail     string
	ElapsedSec int
	Active     bool
	// TestLabel overrides the default "agent-loading-<mode>" label (e.g. "chat-working-indicator").
	TestLabel string
	OnCancel  func()
}

// AgentContextItem is one entry inside a context segment's token breakdown.
type AgentContextItem struct {
	Label  string
	Tokens int
}

// AgentContextSegment is one slice of the stacked context-window bar.
type AgentContextSegment struct {
	ID     string
	Label  string
	Tokens int
	// Color overrides the palette-assigned slice color.
	Color style.Color
	// Hatched paints diagonal stripes, used for deferred (not yet loaded) context.
	Hatched bool
	Items   []AgentContextItem
}

// AgentQuota is one rolling-window quota meter (5-hour, weekly). Ratio is 0..1.
type AgentQuota struct {
	Label      string
	Ratio      float32
	ValueLabel string
	ResetLabel string
	Tone       design.TagTone
}

var (
	agentGroupBtnBase = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(5),
		style.Padding(2, 6),
		style.Radius(design.DefaultRadii.SM),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Cursor(style.CursorPointer),
	)
	agentBreakdownBase = style.Of(
		style.Width(style.Percent(100)),
		style.Padding(6, 10),
		style.Gap(4),
		style.Radius(design.DefaultRadii.MD),
	)
	agentLegendRow = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.Wrap(true),
		style.Gap(4),
	)
	agentLoadingRow = style.Of(
		style.Direction(style.Horizontal),
		style.Gap(8),
		style.Align(style.Center),
		style.MinWidth(0),
	)
)

// AgentLoading renders a frameless live loading indicator supporting Wave, Spin, Stars, Infinity,
// and Timer modes with p.Water active glyph motion, agentShimmerText, optional stage badge,
// tabular 0:14 elapsed timer, and configurable TestLabel (e.g. "chat-working-indicator").
// Honors design.MotionDisabled().
func AgentLoading(props AgentLoadingProps, p design.Palette) myui.Element {
	mode := props.Mode
	if mode == "" {
		mode = ThinkingWave
	}
	label := props.Label
	if label == "" {
		label = "Thinking…"
	}
	elemLabel := props.TestLabel
	if elemLabel == "" {
		elemLabel = "agent-loading-" + string(mode)
	}
	return myui.Row().Role(myui.RoleStatus).Label(elemLabel).BaseStyle(agentLoadingRow).Children(func() {
		agentThinkingGlyph(mode, props.Active, p)
		agentShimmerText(label, agentLabelAttrs, p.Muted, p.Ink, props.Active)
		if props.Stage != "" {
			design.Tag(props.Stage, design.TagToneInfo, p)
		}
		if props.Detail != "" {
			agentCaption(props.Detail, p.Faint).Style(style.MinWidth(0))
		}
		if mode == ThinkingTimer || props.ElapsedSec > 0 {
			s := max(0, props.ElapsedSec)
			myui.Text(fmt.Sprintf("%d:%02d", s/60, s%60)).Role(myui.RoleTimer).Style(
				style.NoShrink(true), agentMonoAttrs, style.TextColor(p.Faint),
			)
		}
		if props.OnCancel != nil {
			design.CompactIconButton("stop", "Cancel", design.CompactToneDefault, p).
				Label("agent-loading-cancel").
				OnClick(props.OnCancel)
		}
	})
}

func agentSegmentColor(i int, seg AgentContextSegment, p design.Palette) style.Color {
	if seg.Color.IsSet() {
		return seg.Color
	}
	if seg.Hatched {
		return p.Faint
	}
	pal := [...]style.Color{p.Accent, p.Water, p.VioletInk, p.Leaf, p.Wheat}
	return pal[i%len(pal)]
}

func agentSegmentID(seg AgentContextSegment) string {
	if seg.ID != "" {
		return seg.ID
	}
	return seg.Label
}

// agentContextBar paints the stacked, optionally hatched, context-window bar.
func agentContextBar(segs []AgentContextSegment, limit int, p design.Palette) myui.Element {
	return myui.Box().Role(myui.RoleMeter).Label("limits-context-bar").Style(style.Width(style.Percent(100)), style.Height(8)).
		Draw(func(pt *myui.Painter, r myui.Rect) {
			rad := r.H * 0.5
			pt.Fill(r, p.Hover, rad)
			total := limit
			if total <= 0 {
				for _, s := range segs {
					total += s.Tokens
				}
			}
			if total <= 0 {
				return
			}
			pt.Clip(r, rad, func() {
				x := r.X
				for i, s := range segs {
					w := r.W * float32(s.Tokens) / float32(total)
					if w < 1 || x >= r.X+r.W {
						continue
					}
					w = min(w, r.X+r.W-x)
					box := myui.Rect{X: x, Y: r.Y, W: max(w-1.5, 1), H: r.H}
					col := agentSegmentColor(i, s, p)
					if s.Hatched {
						pt.Fill(box, col.Alpha(0.14), 0)
						pt.Clip(box, 0, func() {
							for sx := box.X - box.H; sx < box.X+box.W; sx += 4 {
								pt.Line(sx, box.Y+box.H, sx+box.H, box.Y, 1, col.Alpha(0.7))
							}
						})
					} else {
						pt.Fill(box, col, 0)
					}
					x += w
				}
			})
		})
}

func agentContextLegend(segs []AgentContextSegment, limit int, exp *myui.Signal[string], p design.Palette) {
	myui.Row().Style(agentLegendRow).Children(func() {
		for i, seg := range segs {
			id := agentSegmentID(seg)
			col := agentSegmentColor(i, seg, p)
			myui.ButtonBase().Label("limits-seg-"+id).Role(myui.RoleDisclosure).Style(
				agentGroupBtnBase, style.Hover(style.Background(p.Hover)),
				style.FocusVisible(style.BorderColor(p.Focus)),
				style.Background(func() style.Color {
					if exp.Get() == id {
						return p.Selected
					}
					return style.Transparent
				}),
			).OnClick(func() {
				if exp.Peek() == id {
					exp.Set("")
					return
				}
				exp.Set(id)
			}).Children(func() {
				myui.Box().Style(style.Width(8), style.Height(8), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
					if seg.Hatched {
						pt.Fill(r, col.Alpha(0.3), 2)
						pt.Border(r, col, 1, 2)
						return
					}
					pt.Fill(r, col, 2)
				})
				agentLabel(seg.Label, p.Ink)
				agentCaption(agentFmtTokens(seg.Tokens), p.Muted)
			})
		}
	})
	for _, seg := range segs {
		id := agentSegmentID(seg)
		myui.Show(func() bool { return exp.Get() == id }, func() {
			agentContextBreakdown(seg, id, limit, p)
		})
	}
}

func agentContextBreakdown(seg AgentContextSegment, id string, limit int, p design.Palette) {
	myui.Column().Label("limits-breakdown-"+id).BaseStyle(agentBreakdownBase, style.Background(p.Side)).Children(func() {
		if len(seg.Items) == 0 {
			agentCaption("No per-item breakdown reported", p.Faint)
		}
		for _, it := range seg.Items {
			myui.Row().BaseStyle(agentFullRow).Children(func() {
				agentLabel(it.Label, p.Muted).Style(style.Grow(1), style.MinWidth(0))
				if limit > 0 {
					agentCaption(fmt.Sprintf("%.1f%%", 100*float64(it.Tokens)/float64(limit)), p.Faint)
				}
				agentCaption(agentFmtTokens(it.Tokens), p.Ink)
			})
		}
	})
}

func agentQuotaMeter(q AgentQuota, p design.Palette) {
	ratio := min(max(q.Ratio, 0), 1)
	col := p.Leaf
	switch {
	case q.Tone != "":
		_, col = p.TagColors(q.Tone)
	case ratio >= 0.9:
		col = p.Berry
	case ratio >= 0.75:
		col = p.WarnInk
	}
	myui.Column().Role(myui.RoleMeter).Label("limits-quota-"+q.Label).Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
		myui.Row().BaseStyle(agentFullRow).Children(func() {
			agentLabel(q.Label, p.Ink).Style(style.Grow(1), style.MinWidth(0))
			agentCaption(q.ValueLabel, p.Muted)
		})
		myui.Box().Style(style.Width(style.Percent(100)), style.Height(5)).Draw(func(pt *myui.Painter, r myui.Rect) {
			pt.Fill(r, p.Hover, r.H*0.5)
			if ratio > 0 {
				pt.Fill(myui.Rect{X: r.X, Y: r.Y, W: max(r.W*ratio, r.H), H: r.H}, col, r.H*0.5)
			}
		})
		if q.ResetLabel != "" {
			agentCaption(q.ResetLabel, p.Faint)
		}
	})
}

// agentThinkingGlyphSize returns the glyph box width for a mode (height is always 16).
func agentThinkingGlyphSize(mode ThinkingMode) float32 {
	switch mode {
	case ThinkingInfinity:
		return 30
	case ThinkingStars:
		return 22
	default:
		return 18
	}
}

func agentThinkingPeriod(mode ThinkingMode) time.Duration {
	switch mode {
	case ThinkingSpin:
		return 900 * time.Millisecond
	case ThinkingStars:
		return 2400 * time.Millisecond
	case ThinkingInfinity:
		return 2200 * time.Millisecond
	case ThinkingTimer:
		return 6 * time.Second
	default:
		return 1100 * time.Millisecond
	}
}

// agentThinkingGlyph is the frameless GPU-drawn indicator for one ThinkingMode. When inactive,
// or with motion disabled, it paints a still pose and requests no frames.
// Active motion uses p.Water per VibeValley's semantic active-indicator convention.
func agentThinkingGlyph(mode ThinkingMode, active bool, p design.Palette) myui.Element {
	col := p.Muted
	if active {
		col = p.Water
	}
	return myui.Box().Style(style.Width(agentThinkingGlyphSize(mode)), style.Height(16), style.NoShrink(true)).
		Draw(func(pt *myui.Painter, r myui.Rect) {
			ph := 0.28
			if active {
				ph = agentPhase(pt, agentThinkingPeriod(mode))
			}
			switch mode {
			case ThinkingSpin:
				agentDrawSpin(pt, r, ph, col)
			case ThinkingStars:
				agentDrawStars(pt, r, ph, col)
			case ThinkingInfinity:
				agentDrawInfinity(pt, r, ph, col)
			case ThinkingTimer:
				agentDrawClock(pt, r, ph, col)
			default:
				agentDrawWave(pt, r, ph, col)
			}
		})
}

func agentDrawWave(pt *myui.Painter, r myui.Rect, ph float64, col style.Color) {
	const bars = 5
	const barW, gap = 2.4, 1.8
	startX := r.X + (r.W-(barW*bars+gap*(bars-1)))*0.5
	cy := r.Y + r.H*0.5
	for i := range bars {
		k := 0.5 + 0.5*math.Sin(2*math.Pi*ph+float64(i)*0.95)
		h := float32(3 + 10*k)
		pt.Fill(myui.Rect{X: startX + float32(i)*(barW+gap), Y: cy - h*0.5, W: barW, H: h}, col.Alpha(float32(0.5+0.5*k)), 1.2)
	}
}

func agentDrawSpin(pt *myui.Painter, r myui.Rect, ph float64, col style.Color) {
	cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
	rad := min(r.W, r.H)*0.5 - 2
	var track myui.Path
	track.Circle(cx, cy, rad)
	pt.StrokePath(&track, 1.8, col.Alpha(0.16))
	head := 2 * math.Pi * ph
	const segs = 14
	const sweep = math.Pi * 1.15
	for i := range segs {
		a0 := head - sweep*float64(i+1)/segs
		a1 := head - sweep*float64(i)/segs
		var seg myui.Path
		seg.MoveTo(cx+rad*float32(math.Cos(a0)), cy+rad*float32(math.Sin(a0)))
		seg.LineTo(cx+rad*float32(math.Cos(a1)), cy+rad*float32(math.Sin(a1)))
		pt.StrokePath(&seg, 1.9, col.Alpha(1-float32(i)/segs))
	}
}

// agentFourStar appends a concave four-point sparkle to path.
func agentFourStar(path *myui.Path, cx, cy, rad float32) {
	path.MoveTo(cx, cy-rad)
	path.QuadTo(cx, cy, cx+rad, cy)
	path.QuadTo(cx, cy, cx, cy+rad)
	path.QuadTo(cx, cy, cx-rad, cy)
	path.QuadTo(cx, cy, cx, cy-rad)
	path.Close()
}

func agentDrawStars(pt *myui.Painter, r myui.Rect, ph float64, col style.Color) {
	type sparkle struct{ x, y, rad, off float32 }
	for _, s := range [...]sparkle{{0.40, 0.60, 6.4, 0}, {0.80, 0.28, 3.6, 0.33}, {0.14, 0.22, 2.7, 0.66}} {
		k := float32(0.5 + 0.5*math.Sin(2*math.Pi*(ph+float64(s.off))))
		var star myui.Path
		agentFourStar(&star, r.X+r.W*s.x, r.Y+r.H*s.y, s.rad*(0.55+0.45*k))
		pt.FillPath(&star, col.Alpha(0.45+0.55*k))
	}
}

// agentLissajous returns the figure-8 curve point for parameter u scaled into r.
func agentLissajous(r myui.Rect, u float64) (float32, float32) {
	sx, sy := r.W*0.5-2.5, r.H*0.5-2.5
	return r.X + r.W*0.5 + sx*float32(math.Sin(u)), r.Y + r.H*0.5 + sy*float32(math.Sin(2*u))
}

func agentDrawInfinity(pt *myui.Painter, r myui.Rect, ph float64, col style.Color) {
	const pts = 56
	line := make([][2]float32, 0, pts+1)
	for i := 0; i <= pts; i++ {
		x, y := agentLissajous(r, 2*math.Pi*float64(i)/pts)
		line = append(line, [2]float32{x, y})
	}
	pt.StrokePolyline(line, 1.3, col.Alpha(0.16))
	head := 2 * math.Pi * ph
	const trail = 18
	for i := trail; i >= 0; i-- {
		x, y := agentLissajous(r, head-float64(i)*0.12)
		k := 1 - float32(i)/trail
		var dot myui.Path
		dot.Circle(x, y, 0.7+1.5*k)
		pt.FillPath(&dot, col.Alpha(0.06+0.94*k*k))
	}
}

func agentDrawClock(pt *myui.Painter, r myui.Rect, ph float64, col style.Color) {
	cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
	var ring myui.Path
	ring.Circle(cx, cy, min(r.W, r.H)*0.5-2)
	pt.StrokePath(&ring, 1.4, col)
	a := 2*math.Pi*ph - math.Pi/2
	var hand myui.Path
	hand.MoveTo(cx, cy).LineTo(cx+4.4*float32(math.Cos(a)), cy+4.4*float32(math.Sin(a)))
	pt.StrokePath(&hand, 1.4, col)
}

// AgentStepState is the lifecycle of one step in a plan, task stream or search trail.
type AgentStepState string

const (
	AgentStepPending AgentStepState = "pending"
	AgentStepRunning AgentStepState = "running"
	AgentStepDone    AgentStepState = "done"
	AgentStepFailed  AgentStepState = "failed"
)

var (
	agentBlockCardBase = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(12, 14),
		style.Gap(10),
		style.Radius(design.DefaultRadii.LG),
		style.BorderWidth(1),
	)
	agentPillBase = style.Of(
		style.Direction(style.Horizontal),
		style.Padding(6, 10),
		style.Gap(8),
		style.Align(style.Center),
		style.Radius(design.DefaultRadii.MD),
		style.BorderWidth(1),
	)
	agentTitleAttrs = style.Of(
		design.FontSans(),
		style.FontSize(design.DefaultTypography.SizeSM.Size),
		style.LineHeight(design.DefaultTypography.SizeSM.LineHeight),
		style.FontWeight(design.FontWeightMedium),
		style.SingleLine(true),
	)
	agentLabelAttrs = style.Of(
		design.FontSans(),
		style.FontSize(design.DefaultTypography.SizeXS.Size),
		style.LineHeight(design.DefaultTypography.SizeXS.LineHeight),
		style.FontWeight(design.FontWeightRegular),
		style.SingleLine(true),
	)
	agentBodyAttrs = style.Of(
		design.FontSans(),
		style.FontSize(design.DefaultTypography.SizeXS.Size),
		style.LineHeight(design.DefaultTypography.SizeXS.LineHeight),
	)
	agentCaptionAttrs = style.Of(
		design.FontSans(),
		style.FontSize(design.DefaultTypography.Size2XS.Size),
		style.LineHeight(design.DefaultTypography.Size2XS.LineHeight),
		style.FontFeatures("tnum"),
		style.SingleLine(true),
	)
	agentMonoAttrs = style.Of(
		design.FontMono(),
		style.FontSize(design.DefaultTypography.Size2XS.Size),
		style.LineHeight(design.DefaultTypography.Size2XS.LineHeight),
		style.FontFeatures("tnum"),
		style.SingleLine(true),
	)
	agentFullRow = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Gap(8),
	)
	agentSpineRowBase = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Stretch),
		style.Gap(8),
	)
)

// agentCard mounts a bordered, elevated card column used by the agent block suite.
func agentCard(label string, p design.Palette, children func()) myui.Element {
	return myui.Column().Label(label).BaseStyle(
		agentBlockCardBase,
		style.Background(p.Elevated),
		style.BorderColor(p.Line),
	).Children(children)
}

func agentTitle(s string, c style.Color) myui.Element {
	return myui.Text(s).Style(agentTitleAttrs, style.TextColor(c))
}

func agentLabel(s string, c style.Color) myui.Element {
	return myui.Text(s).Style(agentLabelAttrs, style.TextColor(c))
}

func agentBody(s string, c style.Color, maxLines int) myui.Element {
	return myui.Text(s).Style(agentBodyAttrs, style.TextColor(c), style.MaxLines(maxLines))
}

func agentCaption(s string, c style.Color) myui.Element {
	return myui.Text(s).Style(agentCaptionAttrs, style.TextColor(c))
}

func agentMono(s string, c style.Color) myui.Element {
	return myui.Text(s).Style(agentMonoAttrs, style.TextColor(c))
}

// agentSpacer grows to push following siblings to the row end.
func agentSpacer() myui.Element {
	return myui.Box().Style(style.Grow(1), style.MinWidth(0))
}

// agentPhase returns the animation phase in [0,1) for a period and requests the next frame.
// With motion disabled it returns 0 and schedules nothing.
func agentPhase(pt *myui.Painter, period time.Duration) float64 {
	if design.MotionDisabled() {
		return 0
	}
	pt.AnimationFrame()
	ms := period.Milliseconds()
	if ms <= 0 {
		return 0
	}
	return float64(pt.Now().UnixMilli()%ms) / float64(ms)
}

// agentShimmerText renders single-line text with a bright band that travels across the glyphs
// while active. Layout comes from an invisible Text; the visible glyphs are GPU-painted per rune.
func agentShimmerText(label string, attrs style.Attr, base, hi style.Color, active bool) myui.Element {
	return myui.Row().Style(style.MinWidth(0), style.Align(style.Center)).Draw(func(pt *myui.Painter, r myui.Rect) {
		lay := pt.ShapeText(label, attrs, 0)
		y := r.Y + (r.H-lay.Height)*0.5
		if !active || design.MotionDisabled() {
			pt.Text(lay, r.X, y, base)
			return
		}
		center := -0.25 + 1.5*agentPhase(pt, 1600*time.Millisecond)
		n := float64(max(len(lay.Runes)-1, 1))
		pt.TextColored(lay, r.X, y, base, func(i int) (style.Color, bool) {
			d := float64(i)/n - center
			k := float32(math.Exp(-d * d / (2 * 0.1 * 0.1)))
			return base.Mix(hi, k), true
		})
	}).Children(func() {
		myui.Text(label).Style(attrs, style.TextColor(style.Transparent))
	})
}

// agentStepNode draws a 14px lifecycle glyph: hollow dot, pulsing ring, check or cross.
func agentStepNode(state AgentStepState, p design.Palette) myui.Element {
	return myui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		agentDrawStepNode(pt, state, r, p)
	})
}

func agentDrawStepNode(pt *myui.Painter, state AgentStepState, r myui.Rect, p design.Palette) {
	cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
	var ring myui.Path
	switch state {
	case AgentStepDone:
		ring.Circle(cx, cy, 6)
		pt.FillPath(&ring, p.Leaf)
		var tick myui.Path
		tick.MoveTo(cx-2.6, cy+0.1).LineTo(cx-0.7, cy+2.1).LineTo(cx+2.7, cy-2)
		pt.StrokePath(&tick, 1.5, p.OnAccent)
	case AgentStepFailed:
		ring.Circle(cx, cy, 6)
		pt.FillPath(&ring, p.Berry)
		var x myui.Path
		x.MoveTo(cx-2.2, cy-2.2).LineTo(cx+2.2, cy+2.2).MoveTo(cx+2.2, cy-2.2).LineTo(cx-2.2, cy+2.2)
		pt.StrokePath(&x, 1.5, p.OnAccent)
	case AgentStepRunning:
		pulse := float32(0.6)
		if ph := agentPhase(pt, 1200*time.Millisecond); ph > 0 {
			pulse = float32(0.5 + 0.5*math.Sin(ph*2*math.Pi))
		}
		var halo myui.Path
		halo.Circle(cx, cy, 6.2)
		pt.FillPath(&halo, p.Accent.Alpha(0.12+0.18*pulse))
		ring.Circle(cx, cy, 3.4)
		pt.FillPath(&ring, p.Accent)
	default:
		ring.Circle(cx, cy, 4.6)
		pt.StrokePath(&ring, 1.3, p.Faint)
	}
}

// agentSpineRow lays out one timeline row: a 14px node gutter whose connector line runs to the
// next row (omitted for the last row) beside the body column.
func agentSpineRow(state AgentStepState, last bool, p design.Palette, body func()) myui.Element {
	return myui.Row().BaseStyle(agentSpineRowBase).Children(func() {
		myui.Box().Style(style.Width(14), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
			if !last {
				pt.Fill(myui.Rect{X: r.X + r.W*0.5 - 0.5, Y: r.Y + 16, W: 1, H: max(0, r.H-16)}, p.Line, 0)
			}
			agentDrawStepNode(pt, state, myui.Rect{X: r.X, Y: r.Y + 2, W: r.W, H: 14}, p)
		})
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3), style.PaddingBottom(8)).Children(body)
	})
}

// agentDiffStats renders compact "+added −removed" counters in semantic colors.
func agentDiffStats(added, removed int, p design.Palette) myui.Element {
	return myui.Row().Style(style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
		myui.Text(fmt.Sprintf("+%d", added)).Style(agentMonoAttrs, style.TextColor(p.OkInk))
		myui.Text(fmt.Sprintf("−%d", removed)).Style(agentMonoAttrs, style.TextColor(p.Berry))
	})
}

// agentFmtTokens shortens a token count: 842, 12.4k, 1.2M.
func agentFmtTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 10_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// agentFmtDuration formats elapsed time as compact h / m / s (<1s returns "").
func agentFmtDuration(d time.Duration) string {
	return FormatDuration(d.Milliseconds())
}
