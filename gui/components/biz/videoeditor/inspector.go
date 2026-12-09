package videoeditor

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

// InspectorOutlineRow represents one flattened scene-graph node row in the Dolly Inspector.
type InspectorOutlineRow struct {
	ID          string
	Kind        string
	Summary     string
	Depth       int
	X           float64
	Y           float64
	W           float64
	H           float64
	Opacity     float64
	Rotation    float64
	FillHex     string
	TextOrLabel string
}

// InspectorActivityEntry represents one timestamped activity log item in the Dolly Inspector.
type InspectorActivityEntry struct {
	Message string
	AtSecs  float64
}

// InspectorProps configures the pure business videoeditor InspectorPanel component.
type InspectorProps struct {
	ActiveTab      string // "inspector" | "code" | "activity"
	OnSelectTab    func(next string)
	OutlineSearch  *myui.Signal[string]
	PropFillInput  *myui.Signal[string]
	PropTextInput  *myui.Signal[string]
	ReadRows       func() []InspectorOutlineRow
	SelectedNodeID string
	OnSelectNode   func(row InspectorOutlineRow)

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
}

// InspectorPanel renders the right-hand Dolly Inspector pane (Nodes / Script / Activity tabs).
func InspectorPanel(p design.Palette, props InspectorProps) {
	myui.Column().
		Label("video-inspector-pane").
		Style(
			style.Width(332),
			style.NoShrink(true),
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
					components.SegmentedControlBlock([]components.SegmentedOption{
						{ID: "inspector", Label: locales.VideoInspector(), TestLabel: "Dolly Inspector", Icon: "indent"},
						{ID: "code", Label: locales.VideoScript(), TestLabel: "Dolly Script", Icon: "terminal"},
						{ID: "activity", Label: locales.VideoActivity(), TestLabel: "Dolly Activity", Icon: "log"},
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

func renderInspectorNodesTab(p design.Palette, props InspectorProps) {
	myui.Dynamic(func() {
		q := ""
		if props.OutlineSearch != nil {
			q = strings.TrimSpace(strings.ToLower(props.OutlineSearch.Get()))
		}
		var rows []InspectorOutlineRow
		if props.ReadRows != nil {
			rows = props.ReadRows()
		}
		filtered := make([]InspectorOutlineRow, 0, len(rows))
		var selectedRow *InspectorOutlineRow
		for i := range rows {
			r := rows[i]
			if q != "" && !strings.Contains(strings.ToLower(r.ID+" "+r.Kind+" "+r.Summary), q) {
				continue
			}
			filtered = append(filtered, r)
			if r.ID == props.SelectedNodeID {
				cp := r
				selectedRow = &cp
			}
		}
		if selectedRow == nil && len(filtered) > 0 {
			cp := filtered[0]
			selectedRow = &cp
		}

		myui.Column().Label("video-inspector-nodes").Style(style.Grow(1), style.MinHeight(0)).Children(func() {
			if props.OutlineSearch != nil {
				myui.Box().Style(style.Padding(8, 10, 8, 10), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line), style.NoShrink(true)).Children(func() {
					components.SearchField(props.OutlineSearch, locales.VideoFilterSceneNodes(), p)
				})
			}

			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(8), style.Gap(2), style.Width(style.Percent(100))).Children(func() {
					for _, row := range filtered {
						r := row
						isSel := selectedRow != nil && selectedRow.ID == r.ID
						bg := style.Transparent
						if isSel {
							bg = p.Selected
						}
						myui.ButtonBase().
							Label("dolly-node-"+r.ID).
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Padding(5, 8, 5, float32(8+min(r.Depth, 5)*12)),
								style.Gap(6),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.Radius(5),
								style.Background(bg),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								if props.OnSelectNode != nil {
									props.OnSelectNode(r)
								}
							}).
							Children(func() {
								myui.Text(r.Kind+" · "+r.ID).Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Font(design.DefaultTypography.Mono),
									style.FontSize(11.5),
									style.FontWeight(400),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
								if r.Summary != "" {
									myui.Text(r.Summary).Style(
										style.Font(design.DefaultTypography.Mono),
										style.FontSize(10),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								}
							})
					}
				})
			}).Style(style.Grow(1), style.MinHeight(0))

			if selectedRow != nil {
				sel := *selectedRow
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
						myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
							myui.Textf("%s (%s)", sel.Kind, sel.ID).Style(
								style.Font(design.DefaultTypography.Mono),
								style.FontSize(12),
								style.FontWeight(500),
								style.TextColor(p.Ink),
							)
							components.PillBadge(fmt.Sprintf("depth %d", sel.Depth), p)
						})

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

						if props.PropFillInput != nil {
							myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
								myui.Text("Fill").Style(style.Width(48), style.Font(design.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
								components.TextField(props.PropFillInput, "#7B5CE8", p).Label("video-prop-fill-input").Style(style.Grow(1), style.Height(24))
								components.ActionButton(locales.VideoApply(), components.ButtonSecondary, p).
									Label("video-prop-apply-fill").
									Style(style.Height(24), style.PaddingX(8)).
									OnClick(func() {
										hex := strings.TrimSpace(props.PropFillInput.Get())
										if hex != "" && props.OnApplyFill != nil {
											props.OnApplyFill(sel, hex)
										}
									})
							})
						}

						if props.PropTextInput != nil {
							myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
								myui.Text("Text").Style(style.Width(48), style.Font(design.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
								components.TextField(props.PropTextInput, locales.VideoNodeText(), p).Label("video-prop-text-input").Style(style.Grow(1), style.Height(24))
								components.ActionButton(locales.VideoSet(), components.ButtonSecondary, p).
									Label("video-prop-apply-text").
									Style(style.Height(24), style.PaddingX(8)).
									OnClick(func() {
										if props.OnApplyText != nil {
											props.OnApplyText(sel, props.PropTextInput.Get())
										}
									})
							})
						}
					})
			}
		})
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
				myui.Text(props.ActiveFile).Style(
					style.Font(design.DefaultTypography.Mono),
					style.FontSize(11.5),
					style.TextColor(p.Muted),
				)
				components.ActionButtonWithIcon("play", locales.VideoEvaluate(), components.ButtonSecondary, p).
					Label("video-eval-script").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(func() {
						if props.OnEvaluateScript != nil {
							props.OnEvaluateScript()
						}
					})
			})

		components.ScrollContainer(p, func() {
			myui.Box().Style(style.Padding(10)).Children(func() {
				widgets.CodeBlock(p, widgets.CodeBlockOptions{
					Language:        lang,
					Code:            props.ActiveScript,
					Highlight:       widgets.ShikiHighlight,
					ShowLineNumbers: true,
					OnCopy: func(code string) {
						if props.OnCopyScript != nil {
							props.OnCopyScript(code)
						}
					},
				})
			})
		}).Style(style.Grow(1), style.MinHeight(0))
	})
}

func renderInspectorActivityTab(p design.Palette, props InspectorProps) {
	myui.Column().Label("video-activity-tab").Style(style.Grow(1), style.MinHeight(0), style.Padding(10), style.Gap(8)).Children(func() {
		if props.ExportDigest != "" {
			components.Card(p, func() {
				myui.Text(locales.VideoLatestExportDigest()).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(p.Ink),
				)
				myui.Textf("SHA256: %s… (%d bytes)", props.ExportDigest[:min(16, len(props.ExportDigest))], props.ExportBytes).Style(
					style.Font(design.DefaultTypography.Mono),
					style.FontSize(11),
					style.TextColor(p.OkInk),
				)
			})
		}

		components.ScrollContainer(p, func() {
			myui.Column().Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				for idx, entry := range props.ActivityLogs {
					e := entry
					myui.ButtonBase().
						Label(fmt.Sprintf("video-activity-%d", idx)).
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Padding(8),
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
								props.OnSeekActivity(e.AtSecs)
							}
						}).
						Children(func() {
							myui.Text(e.Message).Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.TextColor(p.Ink),
							)
							myui.Textf("t=%.2fs", e.AtSecs).Style(
								style.Font(design.DefaultTypography.Mono),
								style.FontSize(10.5),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						})
				}
			})
		}).Style(style.Grow(1), style.MinHeight(0))
	})
}
