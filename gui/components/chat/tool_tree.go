package chat

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

const (
	treeTrunkX           float32 = 11
	treeThinkingGutterW  float32 = 22
	treeBranchGutterW    float32 = 34
	treeSubBranchGutterW float32 = 22
	treeHeaderMidY       float32 = 13.5
	treeSubHeaderMidY    float32 = 12
)

var (
	toolTreeSansShimmer = style.Of(
		agentLabelAttrs,
		style.FontSize(12.5),
	)
	toolTreeSans12Shimmer = style.Of(
		agentLabelAttrs,
	)
	toolTreeMono12Shimmer = style.Of(
		agentMonoAttrs,
		style.FontSize(12),
	)
)

// TreeSpineProps controls how a thinking or tool row connects to the vertical process spine.
type TreeSpineProps struct {
	Enabled      bool
	ConnectAbove bool
	ConnectBelow bool
	ActiveBranch bool
}

// FileChangeTreeItem represents one consecutive file-edit tool call inside FileChangeTree.
type FileChangeTreeItem struct {
	Seq        int64
	ActionText string
	Preview    ToolPreviewData
	DurationMs int64
	Running    bool
	Denied     bool
	Open       bool
	Status     FileEditStatus
}

// FileChangeTreeProps configures a 2-level consecutive file-edit branch group in ChatFeed
// (converging FileEditCard).
type FileChangeTreeProps struct {
	FirstSeq      int64
	Items         []FileChangeTreeItem
	WorkspaceRoot string
	HasWorkspace  bool
	Spine         TreeSpineProps
	Open          bool
	ShowAll       bool
	Zh            bool
	OnToggleGroup func()
	OnToggleAll   func()
	OnToggleItem  func(seq int64)
	OnCopyText    func(string)
	OnOpenFile    func(path string)
	OnOpenDiff    func(path string)
	OnAcceptItem  func(seq int64)
	OnRejectItem  func(seq int64)
}

// spineOpaqueColor pre-blends fg onto bg at alpha and returns an opaque color (A=255)
// so adjacent or intersecting spine strokes never darken from alpha double-blending.
func spineOpaqueColor(bg, fg style.Color, alpha float32) style.Color {
	a := max(0, min(alpha, 1))
	mix := func(b, f uint8) uint8 {
		return uint8(math.Round(float64(b)*(1-float64(a)) + float64(f)*float64(a)))
	}
	return style.RGB(mix(bg.R, fg.R), mix(bg.G, fg.G), mix(bg.B, fg.B))
}

func spineNeutralColor(p design.Palette) style.Color {
	if p.Dark {
		return spineOpaqueColor(p.Page, p.Ink, 0.20)
	}
	return spineOpaqueColor(p.Page, p.Ink, 0.14)
}

// easeCubicBezier evaluates a standard CSS cubic-bezier(x1, y1, x2, y2) easing curve at progress t in [0, 1].
func easeCubicBezier(t, x1, y1, x2, y2 float64) float64 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	sample := func(u, p1, p2 float64) float64 {
		om := 1 - u
		return 3*om*om*u*p1 + 3*om*u*u*p2 + u*u*u
	}
	lo, hi := 0.0, 1.0
	for range 12 {
		mid := (lo + hi) * 0.5
		if sample(mid, x1, x2) < t {
			lo = mid
		} else {
			hi = mid
		}
	}
	return sample((lo+hi)*0.5, y1, y2)
}

func sampleBranchCurve(x, topY, curveTopY, midY, endX, u float32) (float32, float32) {
	u = max(0, min(u, 1))
	l1 := max(0, curveTopY-topY)
	rad := midY - curveTopY
	l2 := rad * 1.5708
	l3 := max(0, endX-(x+rad))
	total := l1 + l2 + l3
	if total <= 0.001 {
		return endX, midY
	}
	d := u * total
	if d <= l1 && l1 > 0 {
		return x, topY + d
	}
	d -= l1
	if d <= l2 && l2 > 0 {
		t := d / l2
		omt := 1 - t
		px := omt*omt*x + 2*omt*t*x + t*t*(x+rad)
		py := omt*omt*curveTopY + 2*omt*t*midY + t*t*midY
		return px, py
	}
	d -= l2
	if l3 > 0 {
		return x + rad + min(d, l3), midY
	}
	return endX, midY
}

func renderSpineHeaderGutter(p design.Palette, spine TreeSpineProps, iconName string, streaming, bodyOpen bool) {
	iconCol := p.Muted
	if streaming {
		iconCol = p.Water
	}
	connectBelow := spine.ConnectBelow || bodyOpen
	trunkCol := spineNeutralColor(p)
	if streaming {
		trunkCol = spineOpaqueColor(p.Page, p.Water, 0.34)
	}
	if iconName == "" {
		iconName = "bolt"
	}
	myui.Box().
		Style(
			style.Width(treeThinkingGutterW),
			style.NoShrink(true),
			style.Align(style.Center),
			style.Justify(style.Center),
		).
		Draw(func(pt *myui.Painter, r myui.Rect) {
			x := r.X + treeTrunkX
			midY := r.Y + r.H*0.5
			if spine.ConnectAbove && midY-9 > r.Y {
				var top myui.Path
				top.Cap(myui.ButtCap).MoveTo(x, r.Y).LineTo(x, midY-9)
				pt.StrokePath(&top, 1.5, trunkCol)
			}
			if connectBelow && r.Y+r.H > midY+9 {
				var bot myui.Path
				bot.Cap(myui.ButtCap).MoveTo(x, midY+9).LineTo(x, r.Y+r.H)
				pt.StrokePath(&bot, 1.5, trunkCol)
			}
		}).
		Children(func() {
			design.Icon(iconName, 13, iconCol)
		})
}

// ProcessStepHeaderProps configures a synthesized trunk-aligned root header for a tool-call
// run that was not preceded by an AssistantThinking block.
type ProcessStepHeaderProps struct {
	Seq     int64
	Icon    string
	Heading string
	Working bool
	Spine   TreeSpineProps
}

// ProcessStepHeader renders a trunk-aligned step header row at x=11 so tool branches
// always hang cleanly from a visible parent slot instead of floating in empty space.
func ProcessStepHeader(p design.Palette, props ProcessStepHeaderProps) {
	myui.Row().
		Label(fmt.Sprintf("chat-step-header-%d", props.Seq)).
		Style(style.Width(style.Percent(100)), style.MinHeight(26), style.Align(style.Stretch)).
		Children(func() {
			renderSpineHeaderGutter(p, props.Spine, props.Icon, props.Working, false)
			myui.Row().
				Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Padding(1, 6, 1, 6)).
				Children(func() {
					if props.Working {
						agentShimmerText(props.Heading, toolTreeSansShimmer, p.Muted, p.Ink, true).Style(style.Translate(0, -1))
					} else {
						design.Text(props.Heading, design.RoleMuted, p, style.SingleLine(true), style.Translate(0, -1))
					}
				})
		})
}

func renderThinkingBodyGutter(p design.Palette, connectBelow, streaming bool) {
	trunkCol := spineNeutralColor(p)
	if streaming {
		trunkCol = spineOpaqueColor(p.Page, p.Water, 0.34)
	}
	myui.Box().
		Style(style.Width(treeThinkingGutterW), style.NoShrink(true)).
		Draw(func(pt *myui.Painter, r myui.Rect) {
			if r.H <= 0 {
				return
			}
			x := r.X + treeTrunkX
			endY := r.Y + r.H
			if !connectBelow && r.H > 4 {
				endY = r.Y + r.H - 4
			}
			var line myui.Path
			line.Cap(myui.ButtCap).MoveTo(x, r.Y).LineTo(x, endY)
			pt.StrokePath(&line, 1.5, trunkCol)
		})
}

func renderSpineThinkingBlock(p design.Palette, props ThinkingBlockProps, heading, body string) {
	myui.Column().
		Label(fmt.Sprintf("chat-thinking-%d", props.Seq)).
		Style(style.Width(style.Percent(100))).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.MinHeight(28), style.Align(style.Stretch)).
				Children(func() {
					renderSpineHeaderGutter(p, props.Spine, "idea", props.Streaming, props.Open && body != "")
					myui.Row().
						Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Padding(1, 6, 1, 2), style.Gap(4)).
						Children(func() {
							myui.ButtonBase().
								Label(fmt.Sprintf("chat-thinking-toggle-%d", props.Seq)).
								Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(5), style.Padding(2, 6, 2, 4), style.Radius(5), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
								OnClick(func() {
									if props.OnToggle != nil {
										props.OnToggle()
									}
								}).
								Children(func() {
									if props.Streaming {
										agentShimmerText(heading, toolTreeSansShimmer, p.Muted, p.Ink, true).Style(style.Translate(0, -1))
									} else {
										design.Text(heading, design.RoleMuted, p, style.SingleLine(true), style.Translate(0, -1))
									}
									if body != "" {
										chev := "chevronRight"
										if props.Open {
											chev = "chevronDown"
										}
										design.Icon(chev, 11, p.Faint)
									}
								})
							myui.Box().Style(style.Grow(1))
							if props.Open && body != "" && props.OnCopy != nil {
								thinkIcon, thinkTone := "copy", design.CompactToneDefault
								if props.Copied {
									thinkIcon, thinkTone = "check", design.CompactToneAccent
								}
								design.CompactIconButton(thinkIcon, locales.ChatCopyThinking(), thinkTone, p).
									Label(fmt.Sprintf("chat-thinking-copy-%d", props.Seq)).
									OnClick(func() { props.OnCopy(body) })
							}
						})
				})
			if props.Open && body != "" {
				myui.Row().
					Style(style.Width(style.Percent(100)), style.Align(style.Stretch)).
					Children(func() {
						renderThinkingBodyGutter(p, props.Spine.ConnectBelow, props.Streaming)
						myui.Column().
							Style(style.Grow(1), style.MinWidth(0), style.Padding(2, 8, 8, 6), style.Gap(4)).
							Children(func() {
								design.Text(body, design.RoleBody, p, style.TextColor(p.Muted), style.FixedLineHeight(19.5)).Selectable()
							})
					})
			}
		})
}

func renderToolBranchGutter(p design.Palette, spine TreeSpineProps, kind ToolPreviewKind, running, failed, denied bool) {
	trunkCol := spineNeutralColor(p)
	if spine.ActiveBranch || running {
		trunkCol = spineOpaqueColor(p.Page, p.Water, 0.34)
	}
	branchCol := spineNeutralColor(p)
	branchW := float32(1.5)
	switch {
	case running:
		branchCol = spineOpaqueColor(p.Page, p.Water, 0.42)
		branchW = 1.5
	case failed:
		branchCol = spineOpaqueColor(p.Page, p.Berry, 0.65)
	case denied:
		branchCol = spineOpaqueColor(p.Page, p.WarnInk, 0.65)
	}

	myui.Box().
		Style(style.Width(treeBranchGutterW), style.NoShrink(true)).
		Draw(func(pt *myui.Painter, r myui.Rect) {
			x := r.X + treeTrunkX
			midY := r.Y + min(treeHeaderMidY, r.H*0.5)
			if r.H >= treeHeaderMidY*2 {
				midY = r.Y + treeHeaderMidY
			}
			topY := r.Y
			if !spine.ConnectAbove {
				topY = r.Y + 4
			}
			curveTopY := midY - 7
			if curveTopY < topY {
				curveTopY = topY
			}
			endX := r.X + 23.5

			if spine.ConnectBelow {
				// Continuous opaque trunk + opaque fork (zero alpha-overlap darkening).
				var trunk myui.Path
				trunk.Cap(myui.ButtCap).MoveTo(x, topY).LineTo(x, r.Y+r.H)
				pt.StrokePath(&trunk, 1.5, trunkCol)

				var fork myui.Path
				fork.Cap(myui.ButtCap).Join(myui.RoundJoin)
				fork.MoveTo(x, curveTopY).QuadTo(x, midY, x+(midY-curveTopY), midY).LineTo(endX, midY)
				pt.StrokePath(&fork, branchW, branchCol)
			} else {
				// Single unbroken L-curve from topY through the smooth elbow to endX — zero joint seam.
				var curve myui.Path
				curve.Cap(myui.ButtCap).Join(myui.RoundJoin)
				curve.MoveTo(x, topY)
				if curveTopY > topY {
					curve.LineTo(x, curveTopY)
				}
				curve.QuadTo(x, midY, x+(midY-curveTopY), midY).LineTo(endX, midY)
				pt.StrokePath(&curve, branchW, branchCol)
			}

			// Status node at (r.X+28, midY).
			cx, cy := r.X+28, midY
			var node myui.Path
			switch {
			case running:
				ph := agentPhase(pt, 1800*time.Millisecond)
				// Smooth cubic-bezier(0.4, 0, 0.2, 1) light streak gliding strictly along this final
				// running branch segment (flush stroked ribbon, zero protruding extra dots).
				arrival := float32(0)
				if ph > 0 {
					const travelEnd = 0.78
					if ph <= travelEnd {
						raw := ph / travelEnd
						head := float32(easeCubicBezier(raw, 0.4, 0.0, 0.2, 1.0))
						tailRaw := max(0.0, raw-0.28)
						tail := float32(easeCubicBezier(tailRaw, 0.4, 0.0, 0.2, 1.0))
						if head-tail > 0.01 {
							// Soft fade-in at segment top and smooth fade-out as it merges into the node.
							env := float32(math.Sin(raw * math.Pi))
							const segs = 7
							for i := range segs {
								f0 := float32(i) / float32(segs)
								f1 := float32(i+1) / float32(segs)
								u0 := tail + (head-tail)*f0
								u1 := tail + (head-tail)*f1
								x0, y0 := sampleBranchCurve(x, topY, curveTopY, midY, endX, u0)
								x1, y1 := sampleBranchCurve(x, topY, curveTopY, midY, endX, u1)
								var seg myui.Path
								seg.Cap(myui.RoundCap).MoveTo(x0, y0).LineTo(x1, y1)
								alpha := float32(0.14+0.78*f1*f1) * env
								pt.StrokePath(&seg, 1.7, p.Water.Alpha(alpha))
							}
						}
					}
					const arriveStart = 0.62
					if ph >= arriveStart {
						w := (ph - arriveStart) / (1.0 - arriveStart)
						// Smooth ease-out swell and settle on the single status dot halo.
						arrival = float32(math.Sin(easeCubicBezier(w, 0.22, 1.0, 0.36, 1.0) * math.Pi))
					}
				}
				var halo myui.Path
				halo.Circle(cx, cy, 4.6+1.1*arrival)
				pt.FillPath(&halo, p.Water.Alpha(0.14+0.14*arrival))
				node.Circle(cx, cy, 2.8)
				pt.FillPath(&node, p.Water)
			case failed:
				node.Circle(cx, cy, 3.0)
				pt.FillPath(&node, p.Berry)
			case denied:
				node.Circle(cx, cy, 3.0)
				pt.FillPath(&node, p.WarnInk)
			case kind == ToolPreviewTodo:
				node.Circle(cx, cy, 2.8)
				pt.FillPath(&node, p.Leaf)
			default:
				node.Circle(cx, cy, 2.5)
				pt.FillPath(&node, p.Faint)
			}
		})
}

func renderSubBranchGutter(p design.Palette, connectBelow, running, failed bool) {
	trunkCol := spineNeutralColor(p)
	branchCol := trunkCol
	if running {
		branchCol = spineOpaqueColor(p.Page, p.Water, 0.45)
	} else if failed {
		branchCol = spineOpaqueColor(p.Page, p.Berry, 0.65)
	}
	myui.Box().
		Style(style.Width(treeSubBranchGutterW), style.NoShrink(true)).
		Draw(func(pt *myui.Painter, r myui.Rect) {
			x := r.X + 6
			midY := r.Y + min(treeSubHeaderMidY, r.H*0.5)
			if r.H >= treeSubHeaderMidY*2 {
				midY = r.Y + treeSubHeaderMidY
			}
			curveTopY := midY - 5.5
			if curveTopY < r.Y {
				curveTopY = r.Y
			}

			if connectBelow {
				var trunk myui.Path
				trunk.Cap(myui.ButtCap).MoveTo(x, r.Y).LineTo(x, r.Y+r.H)
				pt.StrokePath(&trunk, 1.25, trunkCol)

				var fork myui.Path
				fork.Cap(myui.ButtCap).Join(myui.RoundJoin)
				fork.MoveTo(x, curveTopY).QuadTo(x, midY, x+(midY-curveTopY), midY).LineTo(r.X+17, midY)
				pt.StrokePath(&fork, 1.3, branchCol)
			} else {
				var curve myui.Path
				curve.Cap(myui.ButtCap).Join(myui.RoundJoin)
				curve.MoveTo(x, r.Y)
				if curveTopY > r.Y {
					curve.LineTo(x, curveTopY)
				}
				curve.QuadTo(x, midY, x+(midY-curveTopY), midY).LineTo(r.X+17, midY)
				pt.StrokePath(&curve, 1.3, branchCol)
			}
		})
}

func renderToolSubagentAction(
	p design.Palette,
	seq int64,
	pv ToolPreviewData,
	threadID string,
	onOpenSubagent func(string),
) {
	if pv.Kind == ToolPreviewSubagent && threadID != "" && onOpenSubagent != nil {
		tid := threadID
		design.CompactIconButton("log", locales.ChatSubagentTranscript(), design.CompactToneDefault, p).
			Label(fmt.Sprintf("chat-subagent-open-%d", seq)).
			OnClick(func() { onOpenSubagent(tid) })
	}
}

// FileChangeTree renders a consecutive batch of file-edit tool calls as a 2-level tree branch.
// Preserves chat-edit-group-%d, chat-edit-group-toggle-%d, chat-edit-group-more-%d, chat-tool-%d,
// and chat-tool-toggle-%d labels.
func FileChangeTree(p design.Palette, props FileChangeTreeProps) {
	if len(props.Items) == 0 {
		return
	}

	var totalAdded, totalRemoved int
	var anyRunning, anyFailed, anyDenied bool
	uniquePaths := make(map[string]bool, len(props.Items))
	var firstRelPath string
	for _, it := range props.Items {
		totalAdded += it.Preview.Added
		totalRemoved += it.Preview.Removed
		if it.Running {
			anyRunning = true
		}
		if it.Preview.Failed {
			anyFailed = true
		}
		if it.Denied {
			anyDenied = true
		}
		rel := RelativizeWorkspacePath(it.Preview.FilePath, props.WorkspaceRoot)
		if rel != "" {
			if firstRelPath == "" {
				firstRelPath = rel
			}
			uniquePaths[rel] = true
		}
	}
	fileCount := len(uniquePaths)
	if fileCount == 0 {
		fileCount = len(props.Items)
	}

	var heading string
	switch {
	case anyRunning:
		heading = design.PickLocale(props.Zh, fmt.Sprintf("正在修改 %d 个文件…", fileCount), fmt.Sprintf("Editing %d files…", fileCount))
	case fileCount == 1 && firstRelPath != "":
		shortRel := MiddleTruncatePath(firstRelPath, 44)
		heading = design.PickLocale(props.Zh, fmt.Sprintf("已修改 %s（%d 处）", shortRel, len(props.Items)), fmt.Sprintf("Edited %s (%d edits)", shortRel, len(props.Items)))
	default:
		heading = design.PickLocale(props.Zh, fmt.Sprintf("已修改 %d 个文件", fileCount), fmt.Sprintf("Edited %d files", fileCount))
	}

	iconCol := p.Faint
	switch {
	case anyDenied:
		iconCol = p.WarnInk
	case anyFailed:
		iconCol = p.Berry
	case anyRunning:
		iconCol = p.Water
	}

	myui.Row().
		Label(fmt.Sprintf("chat-edit-group-%d", props.FirstSeq)).
		Style(style.Width(style.Percent(100)), style.Align(style.Stretch), style.Overflow(style.Clip)).
		Children(func() {
			if props.Spine.Enabled {
				renderToolBranchGutter(p, props.Spine, ToolPreviewEdit, anyRunning, anyFailed, anyDenied)
			}
			myui.Column().
				Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).
				Children(func() {
					// Group header row.
					myui.Row().
						Style(style.MinHeight(26), style.Padding(0.5, 6, 0.5, 0), style.Gap(4), style.Align(style.Center), style.Width(style.Percent(100))).
						Children(func() {
							myui.ButtonBase().
								Label(fmt.Sprintf("chat-edit-group-toggle-%d", props.FirstSeq)).
								Style(
									style.Direction(style.Horizontal),
									style.Grow(1),
									style.MinWidth(0),
									style.Padding(2, 6, 2, 4),
									style.Gap(6),
									style.Align(style.Center),
									style.Radius(5),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									if props.OnToggleGroup != nil {
										props.OnToggleGroup()
									}
								}).
								Children(func() {
									design.Icon("edit", 13, iconCol)
									myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
										if anyRunning {
											agentShimmerText(heading, toolTreeSansShimmer, p.Muted, p.Ink, true)
										} else {
											design.Text(heading, design.RoleMuted, p, style.TextColor(p.Ink), style.SingleLine(true))
										}
									})
									myui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
										if totalAdded > 0 {
											myui.Textf("+%d", totalAdded).Style(agentMonoAttrs, style.TextColor(p.OkInk))
										}
										if totalRemoved > 0 {
											myui.Textf("−%d", totalRemoved).Style(agentMonoAttrs, style.TextColor(p.Berry))
										}
										if anyRunning {
											design.Text(locales.ChatRunning(), design.RoleCaption, p, style.TextColor(p.Water), style.SingleLine(true))
										} else if anyDenied {
											design.Icon("lock", 11.5, p.WarnInk)
										} else if anyFailed {
											design.Icon("warn", 11.5, p.Berry)
										}
										chev := "chevronRight"
										if props.Open {
											chev = "chevronDown"
										}
										design.Icon(chev, 11, p.Faint)
									})
								})
						})

					if !props.Open {
						return
					}

					visible, hidden := partitionEditGroupItems(props.Items, props.ShowAll)
					hasTailToggle := len(hidden) > 0 || (props.ShowAll && len(props.Items) > 5)

					myui.Column().
						Style(style.Width(style.Percent(100)), style.MinWidth(0), style.PaddingLeft(6), style.PaddingBottom(4)).
						Children(func() {
							for i, it := range visible {
								item := it
								connectSubBelow := i < len(visible)-1 || hasTailToggle
								renderEditGroupSubRow(p, props, item, connectSubBelow)
							}
							if hasTailToggle {
								renderEditGroupMoreRow(p, props, hidden)
							}
						})
				})
		})
}

func partitionEditGroupItems(items []FileChangeTreeItem, showAll bool) (visible, hidden []FileChangeTreeItem) {
	if showAll || len(items) <= 5 {
		return items, nil
	}
	visible = make([]FileChangeTreeItem, 0, 5)
	hidden = make([]FileChangeTreeItem, 0, len(items)-4)
	for i, it := range items {
		if i < 4 || it.Running || it.Open {
			visible = append(visible, it)
		} else {
			hidden = append(hidden, it)
		}
	}
	return visible, hidden
}

func renderEditGroupSubRow(p design.Palette, props FileChangeTreeProps, it FileChangeTreeItem, connectBelow bool) {
	pv := it.Preview
	rawPath := pv.FilePath
	if rawPath == "" {
		_, rawPath = FormatToolNaturalSummary(it.ActionText, pv, props.Zh)
	}
	relPath := RelativizeWorkspacePath(rawPath, props.WorkspaceRoot)
	displayPath := MiddleTruncatePath(relPath, 60)

	myui.Row().
		Group().
		Label(fmt.Sprintf("chat-tool-%d", it.Seq)).
		Style(style.Width(style.Percent(100)), style.Align(style.Stretch), style.Overflow(style.Clip)).
		Children(func() {
			renderSubBranchGutter(p, connectBelow, it.Running, pv.Failed)
			myui.Column().
				Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).
				Children(func() {
					myui.Row().
						Style(style.MinHeight(24), style.Padding(0.5, 6, 0.5, 0), style.Gap(4), style.Align(style.Center), style.Width(style.Percent(100))).
						Children(func() {
							myui.ButtonBase().
								Label(fmt.Sprintf("chat-tool-toggle-%d", it.Seq)).
								Style(
									style.Direction(style.Horizontal),
									style.Grow(1),
									style.MinWidth(0),
									style.Padding(1.5, 5, 1.5, 4),
									style.Gap(6),
									style.Align(style.Center),
									style.Radius(5),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									if props.OnToggleItem != nil {
										props.OnToggleItem(it.Seq)
									}
								}).
								Children(func() {
									switch {
									case pv.IsDelete:
										design.Icon("delete", 12, p.Berry)
									case pv.IsWrite:
										design.Icon("add", 12, p.OkInk)
									default:
										design.FileIcon(relPath, false, false, 12, p)
									}
									myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
										textCol := p.Muted
										if it.Open {
											textCol = p.Ink
										} else if pv.Failed {
											textCol = p.Faint
										}
										if it.Running {
											agentShimmerText(displayPath, toolTreeMono12Shimmer, p.Muted, p.Ink, true)
										} else {
											design.Text(displayPath, design.RoleCode, p, style.TextColor(textCol), style.SingleLine(true))
										}
									})
									myui.Row().Style(style.Align(style.Center), style.Gap(5), style.NoShrink(true)).Children(func() {
										RenderToolHeaderChips(p, pv, props.Zh)
										if it.Running {
											design.Text(locales.ChatRunning(), design.RoleCaption, p, style.TextColor(p.Water), style.SingleLine(true))
										} else if it.Denied {
											design.Icon("lock", 11, p.WarnInk)
										} else if pv.Failed {
											design.Icon("warn", 11, p.Berry)
										}
									})
								})
						})

					if it.Open {
						ToolPreviewBody(p, ToolUseBarProps{
							Seq:          it.Seq,
							ActionText:   it.ActionText,
							Preview:      pv,
							DurationMs:   it.DurationMs,
							Running:      it.Running,
							Denied:       it.Denied,
							HasWorkspace: props.HasWorkspace,
							Open:         true,
							Zh:           props.Zh,
							OnCopyText:   props.OnCopyText,
							OnOpenFile:   props.OnOpenFile,
							OnOpenDiff:   props.OnOpenDiff,
						})
					}
				})
		})
}

func renderEditGroupMoreRow(p design.Palette, props FileChangeTreeProps, hidden []FileChangeTreeItem) {
	var label string
	if len(hidden) > 0 {
		hints := make([]string, 0, 2)
		seen := make(map[string]bool, 2)
		for _, it := range hidden {
			base := filepath.Base(strings.TrimSpace(it.Preview.FilePath))
			if base == "" || base == "." || base == "/" || seen[base] {
				continue
			}
			seen[base] = true
			hints = append(hints, base)
			if len(hints) >= 2 {
				break
			}
		}
		if len(hints) > 0 {
			hintStr := strings.Join(hints, ", ")
			if len(hidden) > len(hints) {
				hintStr += ", …"
			}
			label = design.PickLocale(props.Zh, fmt.Sprintf("… 其余 %d 个文件（%s）", len(hidden), hintStr), fmt.Sprintf("… %d more files (%s)", len(hidden), hintStr))
		} else {
			label = design.PickLocale(props.Zh, fmt.Sprintf("… 其余 %d 个文件", len(hidden)), fmt.Sprintf("… %d more files", len(hidden)))
		}
	} else {
		label = design.PickLocale(props.Zh, "收起其余文件", "Show fewer files")
	}

	myui.Row().
		Style(style.Width(style.Percent(100)), style.Align(style.Stretch), style.Overflow(style.Clip)).
		Children(func() {
			renderSubBranchGutter(p, false, false, false)
			myui.Row().
				Style(style.Grow(1), style.MinWidth(0), style.MinHeight(24), style.Padding(0.5, 6, 0.5, 0), style.Align(style.Center)).
				Children(func() {
					myui.ButtonBase().
						Label(fmt.Sprintf("chat-edit-group-more-%d", props.FirstSeq)).
						Style(
							style.Direction(style.Horizontal),
							style.Padding(1.5, 6, 1.5, 4),
							style.Radius(5),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							if props.OnToggleAll != nil {
								props.OnToggleAll()
							}
						}).
						Children(func() {
							myui.Text(label).Style(
								agentCaptionAttrs,
								style.FontSize(11.5),
								style.TextColor(p.Faint),
							)
						})
				})
		})
}
