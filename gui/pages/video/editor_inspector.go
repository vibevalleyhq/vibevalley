package video

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

// InspectorOutlineRow represents one flattened scene-graph node row in the Motion Inspector.
type InspectorOutlineRow struct {
	ID           string
	Kind         string
	Summary      string
	SourceLoc    string
	TrackSummary string
	Depth        int
	X            float64
	Y            float64
	W            float64
	H            float64
	Opacity      float64
	Rotation     float64
	FillHex      string
	TextOrLabel  string
}

// InspectorProjectSummary carries quiet metadata shown when no specific element is selected.
type InspectorProjectSummary struct {
	Width        int
	Height       int
	RenderWidth  int
	RenderHeight int
	FPS          int
	DurationSecs float64
	SceneCount   int
	AudioLabel   string
}

// InspectorActivityEntry represents one timestamped activity log item in the Motion Inspector.
type InspectorActivityEntry struct {
	Message string
	AtSecs  float64
}

// InspectorProps configures the Motion Studio InspectorPanel component.
type InspectorProps struct {
	ActiveTab          string // "inspector" | "code" | "activity"
	OnSelectTab        func(next string)
	OutlineSearch      *myui.Signal[string]
	PropFillInput      *myui.Signal[string]
	PropTextInput      *myui.Signal[string]
	Rev                *myui.Signal[uint64]
	ReadRows           func() []InspectorOutlineRow
	SelectedNodeID     string
	ReadSelectedNodeID func() string
	FoldedNodes        map[string]bool
	OnToggleFold       func(id string)
	OnSelectNode       func(row InspectorOutlineRow)
	OnClearSelection   func()
	Project            InspectorProjectSummary

	OnStepX        func(row InspectorOutlineRow, delta float64)
	OnStepY        func(row InspectorOutlineRow, delta float64)
	OnStepWH       func(row InspectorOutlineRow, delta float64)
	OnStepOpacity  func(row InspectorOutlineRow, delta float64)
	OnStepRotation func(row InspectorOutlineRow, delta float64)
	OnApplyFill    func(row InspectorOutlineRow, hex string)
	OnApplyText    func(row InspectorOutlineRow, text string)

	ActiveFile       string
	ScriptLang       string
	ActiveScript     string
	OnEvaluateScript func()
	OnCopyScript     func(code string)

	ExportDigest   string
	ExportBytes    int
	ActivityLogs   []InspectorActivityEntry
	OnSeekActivity func(atSecs float64)

	NodesScroll    *myui.ScrollState
	ScriptScroll   *myui.ScrollState
	ActivityScroll *myui.ScrollState
}

// InspectorPanel renders the right-hand Motion Inspector pane (Elements / Script / Activity tabs).
func InspectorPanel(p design.Palette, props InspectorProps) {
	myui.Column().
		Label("video-inspector-pane").
		Style(
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Background(p.Elevated),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().
				Style(
					style.Height(40),
					style.PaddingX(10),
					style.Align(style.Center),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
					style.NoShrink(true),
				).
				Children(func() {
					design.SegmentedControlBlock([]design.SegmentedOption{
						{ID: "inspector", Label: locales.VideoInspector(), TestLabel: "Motion Inspector", Icon: "indent"},
						{ID: "code", Label: locales.VideoScript(), TestLabel: "Motion Script", Icon: "terminal"},
						{ID: "activity", Label: locales.VideoActivity(), TestLabel: "Motion Activity", Icon: "log"},
					}, props.ActiveTab, func(next string) {
						if props.OnSelectTab != nil {
							props.OnSelectTab(next)
						}
					}, p)
				})

			switch props.ActiveTab {
			case "code":
				renderInspectorScriptTab(p, props)
			case "activity":
				renderInspectorActivityTab(p, props)
			default:
				renderInspectorNodesTab(p, props)
			}
		})
}

type visibleTreeRow struct {
	row         InspectorOutlineRow
	hasChildren bool
	folded      bool
}

func renderInspectorNodesTab(p design.Palette, props InspectorProps) {
	computeNodes := func(track bool) ([]visibleTreeRow, *InspectorOutlineRow) {
		if track && props.Rev != nil {
			_ = props.Rev.Get()
		}
		q := ""
		if props.OutlineSearch != nil {
			if track {
				q = strings.TrimSpace(strings.ToLower(props.OutlineSearch.Get()))
			} else {
				q = strings.TrimSpace(strings.ToLower(props.OutlineSearch.Peek()))
			}
		}
		selID := props.SelectedNodeID
		if props.ReadSelectedNodeID != nil {
			selID = props.ReadSelectedNodeID()
		}
		var rows []InspectorOutlineRow
		if props.ReadRows != nil {
			rows = props.ReadRows()
		}
		visible := make([]visibleTreeRow, 0, len(rows))
		var selectedRow *InspectorOutlineRow
		closedDepth := -1
		for i := range rows {
			r := rows[i]
			if r.ID == selID && selID != "" {
				cp := r
				selectedRow = &cp
			}
			hasKids := i+1 < len(rows) && rows[i+1].Depth > r.Depth
			if q != "" {
				if !strings.Contains(strings.ToLower(r.ID+" "+r.Kind+" "+r.Summary+" "+r.SourceLoc), q) {
					continue
				}
				visible = append(visible, visibleTreeRow{row: r, hasChildren: hasKids})
				continue
			}
			if closedDepth >= 0 && r.Depth > closedDepth {
				continue
			}
			closedDepth = -1
			folded := hasKids && props.FoldedNodes != nil && props.FoldedNodes[r.ID]
			visible = append(visible, visibleTreeRow{row: r, hasChildren: hasKids, folded: folded})
			if folded {
				closedDepth = r.Depth
			}
		}
		return visible, selectedRow
	}

	myui.Column().Label("video-inspector-nodes").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		if props.OutlineSearch != nil {
			myui.Box().Style(style.Padding(8, 10, 8, 10), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line), style.NoShrink(true)).Children(func() {
				design.SearchField(props.OutlineSearch, locales.VideoFilterSceneNodes(), p)
			})
		}

		nodesSV := design.ScrollContainer(p, func() {
			myui.Dynamic(func() {
				visible, selectedRow := computeNodes(true)
				myui.Column().Style(style.Padding(6, 8, 8, 8), style.Gap(1), style.Width(style.Percent(100))).Children(func() {
					for _, item := range visible {
						r := item.row
						isSel := selectedRow != nil && selectedRow.ID == r.ID
						bg := style.Transparent
						if isSel {
							bg = p.Selected
						}
						indentPx := float32(6 + min(r.Depth, 5)*14)
						myui.Row().
							Style(
								style.Width(style.Percent(100)),
								style.Padding(0, 4, 0, indentPx),
								style.Gap(2),
								style.Align(style.Center),
								style.Radius(5),
								style.Background(bg),
								style.Hover(style.Background(p.Hover)),
							).
							Children(func() {
								if item.hasChildren && props.OnToggleFold != nil {
									chevIcon := "collapse"
									if item.folded {
										chevIcon = "expand"
									}
									myui.ButtonBase().
										Label("motion-fold-"+r.ID).
										Style(
											style.Width(16),
											style.Height(22),
											style.Align(style.Center),
											style.Justify(style.Center),
											style.Cursor(style.CursorPointer),
											style.NoShrink(true),
										).
										OnClick(func() {
											props.OnToggleFold(r.ID)
										}).
										Children(func() {
											design.Icon(chevIcon, 10, p.Faint)
										})
								} else {
									myui.Box().Style(style.Width(10), style.Height(16), style.NoShrink(true))
								}

								myui.ButtonBase().
									Label("motion-node-"+r.ID).
									Style(
										style.Direction(style.Horizontal),
										style.Grow(1),
										style.MinWidth(0),
										style.Padding(4, 4, 4, 2),
										style.Gap(6),
										style.Align(style.Center),
										style.Justify(style.SpaceBetween),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										if props.OnSelectNode != nil {
											props.OnSelectNode(r)
										}
									}).
									Children(func() {
										myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(5), style.Align(style.Center)).Children(func() {
											design.Text(r.Kind, design.RoleCaption, p, style.TextColor(p.Faint), style.SingleLine(true), style.NoShrink(true))
											design.Text(r.ID, design.RoleCode, p, style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
										})
										if r.Summary != "" {
											design.Text(design.TruncateRunes(r.Summary, 16), design.RoleCaption, p, style.TextColor(p.Faint), style.SingleLine(true), style.NoShrink(true))
										}
									})
							})
					}
				})
			})
		})
		if props.NodesScroll != nil {
			nodesSV.TrackScroll(props.NodesScroll)
		}
		nodesSV.Style(style.Grow(1), style.MinHeight(0))

		// Quiet Project Summary when no element is selected; Selected Element Card when selected.
		myui.Show(func() bool {
			_, sel := computeNodes(true)
			return sel == nil && props.Project.Width > 0
		}, func() {
			pr := props.Project
			totalFrames := max(1, int(pr.DurationSecs*float64(max(1, pr.FPS))))
			myui.Column().
				Label("video-project-summary-card").
				Style(
					style.NoShrink(true),
					style.Padding(10, 12, 12, 12),
					style.Gap(5),
					style.Background(p.Page),
					style.BorderWidth(1, 0, 0, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					renderInspectorKV(p, "Canvas", fmt.Sprintf("1080p · %d×%d", pr.Width, pr.Height))
					if isNative4K(pr.RenderWidth, pr.RenderHeight) {
						renderInspectorKV(p, "Preview", fmt.Sprintf("4K · %d×%d · %dfps", pr.RenderWidth, pr.RenderHeight, pr.FPS))
					} else if pr.RenderWidth > 0 && pr.RenderHeight > 0 {
						renderInspectorKV(p, "Preview", fmt.Sprintf("%d×%d · %dfps", pr.RenderWidth, pr.RenderHeight, pr.FPS))
					} else {
						renderInspectorKV(p, "Frame Rate", fmt.Sprintf("%dfps", pr.FPS))
					}
					renderInspectorKV(p, "Duration", fmt.Sprintf("%s · %d frames", FormatTimecode(pr.DurationSecs, pr.FPS), totalFrames))
					renderInspectorKV(p, "Scenes", fmt.Sprintf("%d", pr.SceneCount))
					if pr.AudioLabel != "" {
						renderInspectorKV(p, "Audio", pr.AudioLabel)
					}
				})
		})

		myui.Show(func() bool {
			_, sel := computeNodes(true)
			return sel != nil
		}, func() {
			myui.Column().
				Label("video-selected-node-card").
				Style(
					style.NoShrink(true),
					style.Padding(10, 12, 12, 12),
					style.Gap(6),
					style.Background(p.Page),
					style.BorderWidth(1, 0, 0, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Dynamic(func() {
						_, selectedRow := computeNodes(true)
						if selectedRow == nil {
							return
						}
						sel := *selectedRow
						myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
							design.Text(fmt.Sprintf("%s · %s", sel.Kind, sel.ID), design.RoleCode, p, style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
							if props.OnClearSelection != nil {
								design.CompactIconButton("close", "Clear selection", design.CompactToneDefault, p).
									Label("video-clear-node-selection").
									OnClick(props.OnClearSelection)
							}
						})
						if sel.SourceLoc != "" {
							design.Text(sel.SourceLoc, design.RoleCaption, p, style.TextColor(p.Faint), style.SingleLine(true))
						}
						if sel.TrackSummary != "" {
							myui.Box().Style(style.Padding(3, 6), style.Radius(4), style.Background(p.Side)).Children(func() {
								design.Text(sel.TrackSummary, design.RoleCaption, p, style.TextColor(p.Accent), style.SingleLine(true))
							})
						}

						PropStepper(p, PropStepperProps{
							Label:     "X",
							ValueText: fmt.Sprintf("%.0f", sel.X),
							BaseID:    "video-prop-x",
							OnStep: func(delta float64) {
								if props.OnStepX != nil {
									props.OnStepX(sel, delta)
								}
							},
						})
						PropStepper(p, PropStepperProps{
							Label:     "Y",
							ValueText: fmt.Sprintf("%.0f", sel.Y),
							BaseID:    "video-prop-y",
							OnStep: func(delta float64) {
								if props.OnStepY != nil {
									props.OnStepY(sel, delta)
								}
							},
						})
						PropStepper(p, PropStepperProps{
							Label:     "W / H",
							ValueText: fmt.Sprintf("%.0f×%.0f", sel.W, sel.H),
							BaseID:    "video-prop-wh",
							OnStep: func(delta float64) {
								if props.OnStepWH != nil {
									props.OnStepWH(sel, delta)
								}
							},
						})
						PropStepper(p, PropStepperProps{
							Label:     "Opacity",
							ValueText: fmt.Sprintf("%.2f", sel.Opacity),
							BaseID:    "video-prop-opacity",
							OnStep: func(delta float64) {
								if props.OnStepOpacity != nil {
									props.OnStepOpacity(sel, delta)
								}
							},
						})
						PropStepper(p, PropStepperProps{
							Label:     "Rotate",
							ValueText: fmt.Sprintf("%.0f°", sel.Rotation),
							BaseID:    "video-prop-rot",
							OnStep: func(delta float64) {
								if props.OnStepRotation != nil {
									props.OnStepRotation(sel, delta)
								}
							},
						})
					})

					if props.PropFillInput != nil {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							design.Text("Fill", design.RoleCode, p, style.TextColor(p.Faint), style.Width(44))
							design.TextField(props.PropFillInput, "#7B5CE8", p).Label("video-prop-fill-input").Style(style.Grow(1), style.Height(24))
							design.ActionButton(locales.VideoApply(), design.ButtonSecondary, p).
								Label("video-prop-apply-fill").
								Style(style.Height(24), style.PaddingX(8)).
								OnClick(func() {
									hex := strings.TrimSpace(props.PropFillInput.Peek())
									_, sel := computeNodes(false)
									if hex != "" && sel != nil && props.OnApplyFill != nil {
										props.OnApplyFill(*sel, hex)
									}
								})
						})
					}

					if props.PropTextInput != nil {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							design.Text("Text", design.RoleCode, p, style.TextColor(p.Faint), style.Width(44))
							design.TextField(props.PropTextInput, locales.VideoNodeText(), p).Label("video-prop-text-input").Style(style.Grow(1), style.Height(24))
							design.ActionButton(locales.VideoSet(), design.ButtonSecondary, p).
								Label("video-prop-apply-text").
								Style(style.Height(24), style.PaddingX(8)).
								OnClick(func() {
									_, sel := computeNodes(false)
									if sel != nil && props.OnApplyText != nil {
										props.OnApplyText(*sel, props.PropTextInput.Peek())
									}
								})
						})
					}
				})
		})
	})
}

func renderInspectorKV(p design.Palette, k, v string) {
	myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
		design.Text(k, design.RoleCaption, p, style.TextColor(p.Faint), style.SingleLine(true))
		design.Text(v, design.RoleCode, p, style.TextColor(p.Ink), style.SingleLine(true))
	})
}

func renderInspectorScriptTab(p design.Palette, props InspectorProps) {
	lang := props.ScriptLang
	if lang == "" || lang == "go" {
		lang = "javascript"
	}
	myui.Column().Label("video-script-tab").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		myui.Row().
			Style(
				style.NoShrink(true),
				style.Padding(8, 10, 8, 10),
				style.Gap(6),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
			).
			Children(func() {
				design.Text(props.ActiveFile, design.RoleCode, p, style.TextColor(p.Muted))
				design.ActionButtonWithIcon("play", locales.VideoEvaluate(), design.ButtonSecondary, p).
					Label("video-eval-script").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(func() {
						if props.OnEvaluateScript != nil {
							props.OnEvaluateScript()
						}
					})
			})

		scriptSV := design.ScrollContainer(p, func() {
			myui.Box().Style(style.Padding(10)).Children(func() {
				widgets.CodeBlock(p, widgets.CodeBlockOptions{
					Language:        lang,
					Code:            props.ActiveScript,
					ShowLineNumbers: true,
					OnCopy:          props.OnCopyScript,
				})
			})
		})
		if props.ScriptScroll != nil {
			scriptSV.TrackScroll(props.ScriptScroll)
		}
		scriptSV.Style(style.Grow(1), style.MinHeight(0))
	})
}

func renderInspectorActivityTab(p design.Palette, props InspectorProps) {
	myui.Column().Label("video-activity-tab").Style(style.Grow(1), style.MinHeight(0), style.Padding(10), style.Gap(8)).Children(func() {
		if props.ExportDigest != "" {
			design.NoticeStrip("check", fmt.Sprintf("%s · %s (%d B)", locales.VideoLatestExportDigest(), props.ExportDigest[:min(12, len(props.ExportDigest))], props.ExportBytes), "", design.TagToneOk, nil, p)
		}
		actSV := design.ScrollContainer(p, func() {
			myui.Column().Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				for i, entry := range props.ActivityLogs {
					idx := i
					item := entry
					myui.ButtonBase().
						Label(fmt.Sprintf("video-activity-%d", idx)).
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Padding(7, 9, 7, 9),
							style.Gap(8),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
							style.Radius(6),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							if props.OnSeekActivity != nil {
								props.OnSeekActivity(item.AtSecs)
							}
						}).
						Children(func() {
							design.Text(item.Message, design.RoleBody, p, style.Grow(1), style.MinWidth(0))
							design.Text(fmt.Sprintf("t=%.2fs", item.AtSecs), design.RoleCaption, p, style.TextColor(p.Faint), style.SingleLine(true), style.NoShrink(true))
						})
				}
			})
		})
		if props.ActivityScroll != nil {
			actSV.TrackScroll(props.ActivityScroll)
		}
		actSV.Style(style.Grow(1), style.MinHeight(0))
	})
}
