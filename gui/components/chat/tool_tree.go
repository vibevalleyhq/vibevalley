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
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(12.5),
		style.SingleLine(true),
	)
	toolTreeSans12Shimmer = style.Of(
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(12),
		style.SingleLine(true),
	)
	toolTreeMono12Shimmer = style.Of(
		style.Font(design.DefaultTypography.Mono),
		style.FontSize(12),
		style.SingleLine(true),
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

// ToolEditGroupItem is a compatibility alias for FileChangeTreeItem.
type ToolEditGroupItem = FileChangeTreeItem

// FileChangeTreeProps configures a 2-level consecutive file-edit branch group in ChatFeed
// (canonical name for ToolEditGroup, converging FileEditCard).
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

// ToolEditGroupProps is a compatibility alias for FileChangeTreeProps.
type ToolEditGroupProps = FileChangeTreeProps

func renderThinkingHeaderGutter(p design.Palette, spine TreeSpineProps, streaming, bodyOpen bool) {
	iconCol := p.Muted
	if streaming {
		iconCol = p.Water
	}
	connectBelow := spine.ConnectBelow || bodyOpen
	trunkCol := p.LineStrong
	if streaming || spine.ActiveBranch {
		trunkCol = p.Water.Alpha(0.45)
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
				top.Cap(myui.RoundCap).MoveTo(x, r.Y).LineTo(x, midY-9)
				pt.StrokePath(&top, 1.5, trunkCol)
			}
			if connectBelow && r.Y+r.H > midY+9 {
				var bot myui.Path
				bot.Cap(myui.RoundCap).MoveTo(x, midY+9).LineTo(x, r.Y+r.H)
				pt.StrokePath(&bot, 1.5, trunkCol)
			}
		}).
		Children(func() {
			design.Icon("idea", 13, iconCol)
		})
}

func renderThinkingBodyGutter(p design.Palette, connectBelow, streaming bool) {
	trunkCol := p.LineStrong
	if streaming {
		trunkCol = p.Water.Alpha(0.45)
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
			line.Cap(myui.RoundCap).MoveTo(x, r.Y).LineTo(x, endY)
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
					renderThinkingHeaderGutter(p, props.Spine, props.Streaming, props.Open && body != "")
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
										agentShimmerText(heading, toolTreeSansShimmer, p.Muted, p.Ink, true)
									} else {
										design.Text(heading, design.RoleMuted, p, style.SingleLine(true))
									}
									if body != "" {
										chev := "next"
										if props.Open {
											chev = "moveDown"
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
	trunkCol := p.LineStrong
	if spine.ActiveBranch || running {
		trunkCol = p.Water.Alpha(0.42)
	}
	branchCol := p.LineStrong
	branchW := float32(1.5)
	switch {
	case running:
		branchCol = p.Water
		branchW = 1.6
	case failed:
		branchCol = p.Berry.Alpha(0.75)
	case denied:
		branchCol = p.WarnInk.Alpha(0.75)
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

			// Vertical trunk segment.
			var trunk myui.Path
			trunk.Cap(myui.RoundCap)
			if spine.ConnectBelow {
				trunk.MoveTo(x, topY).LineTo(x, r.Y+r.H)
				pt.StrokePath(&trunk, 1.5, trunkCol)
			} else if curveTopY > topY {
				trunk.MoveTo(x, topY).LineTo(x, curveTopY)
				pt.StrokePath(&trunk, 1.5, trunkCol)
			}

			// Smooth curved branch fork into status node.
			var fork myui.Path
			fork.Cap(myui.RoundCap).Join(myui.RoundJoin)
			fork.MoveTo(x, curveTopY).QuadTo(x, midY, x+7, midY).LineTo(r.X+23.5, midY)
			pt.StrokePath(&fork, branchW, branchCol)

			// Status node at (r.X+28, midY).
			cx, cy := r.X+28, midY
			var node myui.Path
			switch {
			case running:
				pulse := float32(0.6)
				if ph := agentPhase(pt, 1200*time.Millisecond); ph > 0 {
					pulse = float32(0.5 + 0.5*math.Sin(ph*2*math.Pi))
				}
				var halo myui.Path
				halo.Circle(cx, cy, 5.4)
				pt.FillPath(&halo, p.Water.Alpha(0.14+0.18*pulse))
				node.Circle(cx, cy, 2.8)
				pt.FillPath(&node, p.Water)
			case failed:
				node.Circle(cx, cy, 3.0)
				pt.FillPath(&node, p.Berry)
			case denied:
				node.Circle(cx, cy, 3.0)
				pt.FillPath(&node, p.WarnInk)
			case kind == ToolPreviewTodo:
				node.Circle(cx, cy, 4.6)
				pt.FillPath(&node, p.Leaf)
				var tick myui.Path
				tick.Cap(myui.RoundCap).Join(myui.RoundJoin)
				tick.MoveTo(cx-2.1, cy+0.1).LineTo(cx-0.5, cy+1.7).LineTo(cx+2.2, cy-1.5)
				pt.StrokePath(&tick, 1.3, p.OnAccent)
			default:
				node.Circle(cx, cy, 2.5)
				pt.FillPath(&node, p.Faint)
			}
		})
}

func renderSubBranchGutter(p design.Palette, connectBelow, running, failed bool) {
	branchCol := p.LineStrong
	if running {
		branchCol = p.Water
	} else if failed {
		branchCol = p.Berry.Alpha(0.75)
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

			var trunk myui.Path
			trunk.Cap(myui.RoundCap)
			if connectBelow {
				trunk.MoveTo(x, r.Y).LineTo(x, r.Y+r.H)
				pt.StrokePath(&trunk, 1.25, p.LineStrong)
			} else if curveTopY > r.Y {
				trunk.MoveTo(x, r.Y).LineTo(x, curveTopY)
				pt.StrokePath(&trunk, 1.25, p.LineStrong)
			}

			var fork myui.Path
			fork.Cap(myui.RoundCap).Join(myui.RoundJoin)
			fork.MoveTo(x, curveTopY).QuadTo(x, midY, x+5.5, midY).LineTo(r.X+17, midY)
			pt.StrokePath(&fork, 1.3, branchCol)
		})
}

func renderToolQuickActions(
	p design.Palette,
	seq int64,
	pv ToolPreviewData,
	hasWorkspace bool,
	hoverReveal bool,
	onOpenFile func(string),
	onOpenDiff func(string),
	threadID string,
	onOpenSubagent func(string),
) {
	hasFileActions := pv.FilePath != "" && hasWorkspace && ((!pv.IsDelete && onOpenFile != nil) || (pv.Kind == ToolPreviewEdit && onOpenDiff != nil))
	if hasFileActions {
		fp := pv.FilePath
		attrs := []style.Attr{
			style.Align(style.Center),
			style.Gap(2),
			style.NoShrink(true),
		}
		if hoverReveal {
			attrs = append(attrs,
				style.Opacity(0),
				style.GroupHover(style.Opacity(1)),
				style.FocusWithin(style.Opacity(1)),
			)
		}
		myui.Row().Style(attrs...).Children(func() {
			if !pv.IsDelete && onOpenFile != nil {
				design.CompactIconButton("file", locales.ChatOpenFile(), design.CompactToneDefault, p).
					Label(fmt.Sprintf("chat-tool-open-file-%d", seq)).
					OnClick(func() { onOpenFile(fp) })
			}
			if pv.Kind == ToolPreviewEdit && onOpenDiff != nil {
				design.CompactIconButton("diff", locales.ChatOpenDiff(), design.CompactToneDefault, p).
					Label(fmt.Sprintf("chat-tool-open-diff-%d", seq)).
					OnClick(func() { onOpenDiff(fp) })
			}
		})
	}
	if pv.Kind == ToolPreviewSubagent && threadID != "" && onOpenSubagent != nil {
		tid := threadID
		design.CompactIconButton("log", locales.ChatSubagentTranscript(), design.CompactToneDefault, p).
			Label(fmt.Sprintf("chat-subagent-open-%d", seq)).
			OnClick(func() { onOpenSubagent(tid) })
	}
}

// ToolEditGroup forwards to FileChangeTree until callers switch to the canonical name.
func ToolEditGroup(p design.Palette, props ToolEditGroupProps) {
	FileChangeTree(p, props)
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
		heading = pickLoc(props.Zh, fmt.Sprintf("正在修改 %d 个文件…", fileCount), fmt.Sprintf("Editing %d files…", fileCount))
	case fileCount == 1 && firstRelPath != "":
		shortRel := MiddleTruncatePath(firstRelPath, 44)
		heading = pickLoc(props.Zh, fmt.Sprintf("已修改 %s（%d 处）", shortRel, len(props.Items)), fmt.Sprintf("Edited %s (%d edits)", shortRel, len(props.Items)))
	default:
		heading = pickLoc(props.Zh, fmt.Sprintf("已修改 %d 个文件", fileCount), fmt.Sprintf("Edited %d files", fileCount))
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
											myui.Textf("+%d", totalAdded).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(11), style.FontFeatures("tnum"), style.TextColor(p.OkInk), style.SingleLine(true))
										}
										if totalRemoved > 0 {
											myui.Textf("−%d", totalRemoved).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(11), style.FontFeatures("tnum"), style.TextColor(p.Berry), style.SingleLine(true))
										}
										if anyRunning {
											design.Text(locales.ChatRunning(), design.RoleCaption, p, style.TextColor(p.Water), style.SingleLine(true))
										} else if anyDenied {
											design.Icon("lock", 11.5, p.WarnInk)
										} else if anyFailed {
											design.Icon("warn", 11.5, p.Berry)
										}
										chev := "next"
										if props.Open {
											chev = "moveDown"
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

func partitionEditGroupItems(items []ToolEditGroupItem, showAll bool) (visible, hidden []ToolEditGroupItem) {
	if showAll || len(items) <= 5 {
		return items, nil
	}
	visible = make([]ToolEditGroupItem, 0, 5)
	hidden = make([]ToolEditGroupItem, 0, len(items)-4)
	for i, it := range items {
		if i < 4 || it.Running || it.Open {
			visible = append(visible, it)
		} else {
			hidden = append(hidden, it)
		}
	}
	return visible, hidden
}

func renderEditGroupSubRow(p design.Palette, props ToolEditGroupProps, it ToolEditGroupItem, connectBelow bool) {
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
											myui.Text(displayPath).Style(
												style.Font(design.DefaultTypography.Mono),
												style.FontSize(12),
												style.TextColor(textCol),
												style.SingleLine(true),
											)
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

							renderToolQuickActions(p, it.Seq, pv, props.HasWorkspace, true, props.OnOpenFile, props.OnOpenDiff, "", nil)
						})

					if it.Open {
						ToolPreviewBody(p, ToolCallRowProps{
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

func renderEditGroupMoreRow(p design.Palette, props ToolEditGroupProps, hidden []ToolEditGroupItem) {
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
			label = pickLoc(props.Zh, fmt.Sprintf("… 其余 %d 个文件（%s）", len(hidden), hintStr), fmt.Sprintf("… %d more files (%s)", len(hidden), hintStr))
		} else {
			label = pickLoc(props.Zh, fmt.Sprintf("… 其余 %d 个文件", len(hidden)), fmt.Sprintf("… %d more files", len(hidden)))
		}
	} else {
		label = pickLoc(props.Zh, "收起其余文件", "Show fewer files")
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
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						})
				})
		})
}
