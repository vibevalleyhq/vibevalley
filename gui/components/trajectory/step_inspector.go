package trajectory

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// StepInspectorProps configures the right-hand step inspector drawer.
type StepInspectorProps struct {
	Row        RowSpec
	GroupLabel string
	// Live is true while the owning run is still running (an unfinished tool call shows "Running").
	Live       bool
	SessionCwd string
	HasPrev    bool
	HasNext    bool
	// Tab is the active tab; nil makes the inspector own it. A tab without content for the
	// current step falls back to Summary.
	Tab         *myui.Signal[InspectorTab]
	ScrollState *myui.ScrollState

	OnPrev  func()
	OnNext  func()
	OnClose func()
	// OnCopy receives text to copy; nil writes to the window clipboard.
	OnCopy func(text string)
	// OnOpenFile / OnOpenDiff receive the target path already resolved against SessionCwd.
	OnOpenFile func(path string, line int64)
	OnOpenDiff func(path string)
	// OnMarkWrong shows the Mark Wrong button for markable rows.
	OnMarkWrong func(seq int64)
}

type inspectorStatus struct {
	label string
	tone  StepTone
}

func inspectorStatusOf(row RowSpec, live bool) inspectorStatus {
	switch {
	case IsErrorStep(row.Step):
		return inspectorStatus{"Failed", ToneBad}
	case row.Step.Type == protocol.SessionEventTypeToolCall:
		if row.Step.Ok == nil {
			if live {
				return inspectorStatus{lblRunning(), ToneWater}
			}
			return inspectorStatus{"Interrupted", ToneMuted}
		}
	}
	return inspectorStatus{"OK", ToneLeaf}
}

// InspectorHasContent reports whether tab has something to show for row.
func InspectorHasContent(row RowSpec, tab InspectorTab) bool {
	switch tab {
	case InspectorPayload:
		return row.PayloadText() != ""
	case InspectorResult:
		return row.ResultText() != "" || strings.TrimSpace(StepText(row.Step)) != ""
	}
	return true
}

func resultTone(row RowSpec, summary string) StepTone {
	switch {
	case IsErrorStep(row.Step):
		return ToneBad
	case strings.HasPrefix(summary, "+0 "):
		return ToneWheat
	case strings.HasPrefix(summary, "+"), strings.HasPrefix(summary, "created"),
		strings.HasPrefix(summary, "test result: ok"), strings.HasPrefix(summary, "PASS "):
		return ToneLeaf
	}
	return ToneMuted
}

func inspectorIconBtn(p design.Palette, id, tip string, icon func() string, disabled bool, onClick func()) myui.Element {
	el := myui.ButtonBase().Label(id).Tooltip(tip).Style(
		style.Width(22), style.Height(22), style.NoShrink(true),
		style.Align(style.Center), style.Justify(style.Center),
		style.Radius(design.DefaultRadii.SM), style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
		style.FocusVisible(style.BorderColor(p.Focus)),
	)
	el.Disabled(disabled)
	el.OnClick(onClick)
	return el.Children(func() {
		myui.Dynamic(func() { design.Icon(icon(), 12, p.Muted) })
	})
}

func staticIcon(name string) func() string { return func() string { return name } }

// codeSection is a titled, copyable monospace/prose block.
func codeSection(p design.Palette, cp *copier, title, text string, mono bool, copyID, copyKey, copyText string) {
	myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
			label(title, 10, 600, p.Muted)
			isCopied := cp.is(copyKey)
			inspectorIconBtn(p, copyID, lblCopy(), func() string {
				if isCopied() {
					return "check"
				}
				return "copy"
			}, false, func() { cp.copy(copyKey, copyText) })
		})
		codeBox(p).Children(func() {
			if mono {
				monoBody(text, 10, p.Ink).Label(copyID + "-text")
			} else {
				body(text, 11, p.Ink).Label(copyID + "-text")
			}
		})
	})
}

func metaRow(p design.Palette, key string, id string, valueFn func() myui.Element) {
	myui.Row().Label(id).Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
		label(key, 10, 400, p.Muted).Style(style.NoShrink(true))
		valueFn()
	})
}

// StepInspector renders the Summary/Payload/Result drawer for one step: kind + token/duration
// pills, file targets resolved against the session cwd, Copy Detail and Mark Wrong.
func StepInspector(p design.Palette, props StepInspectorProps) {
	row := props.Row
	tab := props.Tab
	if tab == nil {
		tab = myui.NewSignal(InspectorSummary)
	}
	cp := newCopier(props.OnCopy)
	badge := StepKindBadge(row.Step)
	tone := StepToneOf(row.Step)
	status := inspectorStatusOf(row, props.Live)
	primary := strings.TrimSpace(StepText(row.Step))
	payload := row.PayloadText()
	result := row.ResultText()
	effective := func() InspectorTab {
		t := tab.Get()
		if !InspectorHasContent(row, t) {
			return InspectorSummary
		}
		return t
	}
	metaLine := fmt.Sprintf("Step #%d", row.Step.Seq)
	if props.GroupLabel != "" {
		metaLine = props.GroupLabel + " · " + metaLine
	}
	target := row.Target()
	fireClick := func(f func()) func() {
		return func() {
			if f != nil {
				f()
			}
		}
	}

	myui.Column().Label("trajectory-inspector").Style(
		style.Width(384), style.MaxWidth(style.Percent(46)), style.MinHeight(0), style.NoShrink(true),
		style.Overflow(style.Clip), style.Radius(design.DefaultRadii.LG),
		style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().Style(
			style.Width(style.Percent(100)), style.NoShrink(true), style.Align(style.Center), style.Justify(style.SpaceBetween),
			style.Gap(8), style.PaddingX(12), style.PaddingY(6), style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line),
		).Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(8)).Children(func() {
				myui.Row().Label("trajectory-inspector-kind").Style(
					style.NoShrink(true), style.Align(style.Center), style.Gap(4), style.PaddingX(6), style.PaddingY(2),
					style.Radius(design.DefaultRadii.SM), style.Background(toneBg(p, tone)),
				).Children(func() {
					design.Icon(badge.Icon, 10, toneFg(p, tone))
					label(badge.Label, 10, 600, toneFg(p, tone))
				})
				labelGrow(metaLine, 10, 500, p.Muted).Label("trajectory-inspector-meta")
			})
			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(2)).Children(func() {
				if target != nil && props.OnOpenFile != nil {
					path := ResolveTargetPath(target.Path, props.SessionCwd)
					var line int64
					if target.Line != nil {
						line = *target.Line
					}
					inspectorIconBtn(p, "trajectory-inspector-open-file", "Open file", staticIcon("file"), false, func() { props.OnOpenFile(path, line) })
				}
				if target != nil && target.CanDiff && props.OnOpenDiff != nil {
					path := ResolveTargetPath(target.Path, props.SessionCwd)
					inspectorIconBtn(p, "trajectory-inspector-open-diff", "Open diff", staticIcon("diff"), false, func() { props.OnOpenDiff(path) })
				}
				inspectorIconBtn(p, "trajectory-inspector-prev", "Previous step", staticIcon("moveUp"), !props.HasPrev, fireClick(props.OnPrev))
				inspectorIconBtn(p, "trajectory-inspector-next", "Next step", staticIcon("moveDown"), !props.HasNext, fireClick(props.OnNext))
				copiedAll := cp.is("all")
				inspectorIconBtn(p, "trajectory-inspector-copy", "Copy detail", func() string {
					if copiedAll() {
						return "check"
					}
					return "copy"
				}, false, func() { cp.copy("all", CopyTextOfStep(row)) })
				if row.Markable && props.OnMarkWrong != nil {
					seq := row.Step.Seq
					inspectorIconBtn(p, "trajectory-inspector-mark", "Mark wrong", staticIcon("warn"), false, func() { props.OnMarkWrong(seq) })
				}
				inspectorIconBtn(p, "trajectory-inspector-close", lblClose(), staticIcon("close"), false, fireClick(props.OnClose))
			})
		})

		myui.Row().Label("trajectory-inspector-tabs").Style(
			style.Width(style.Percent(100)), style.NoShrink(true), style.Align(style.Center), style.Gap(4),
			style.PaddingX(12), style.PaddingTop(4), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line),
		).Children(func() {
			for _, t := range InspectorTabs {
				inspectorTab(p, t, InspectorHasContent(row, t), effective, tab)
			}
		})

		bodySV := myui.ScrollView().Label("trajectory-inspector-body")
		if props.ScrollState != nil {
			bodySV = bodySV.TrackScroll(props.ScrollState)
		}
		bodySV.Style(style.Grow(1), style.MinHeight(0), style.Padding(12), style.Gap(10)).Children(func() {
			myui.Show(func() bool { return effective() == InspectorSummary }, func() {
				inspectorSummaryBody(p, cp, props, status, primary, payload, result, badge.Label)
			})
			myui.Show(func() bool { return effective() == InspectorPayload }, func() {
				if payload != "" {
					codeSection(p, cp, lblPayload(), ClampFullText(payload), true, "trajectory-inspector-copy-payload-tab", "payload", payload)
				} else {
					label("Nothing to show", 11, 400, p.Muted)
				}
			})
			myui.Show(func() bool { return effective() == InspectorResult }, func() {
				text, mono := result, true
				if text == "" {
					text, mono = primary, false
				}
				if text != "" {
					codeSection(p, cp, lblResult(), ClampFullText(text), mono, "trajectory-inspector-copy-result-tab", "result", text)
				} else {
					label("Nothing to show", 11, 400, p.Muted)
				}
			})
		})
	})
}

func inspectorTab(p design.Palette, t InspectorTab, hasContent bool, effective func() InspectorTab, tab *myui.Signal[InspectorTab]) {
	active := func() bool { return effective() == t }
	myui.ButtonBase().Label("trajectory-inspector-tab-"+string(t)).Style(
		style.PaddingX(8), style.PaddingTop(4), style.PaddingBottom(6),
		style.Cursor(style.CursorPointer),
		style.Opacity(func() float32 {
			if hasContent {
				return 1
			}
			return 0.5
		}()),
		style.BorderWidth(0, 0, 2, 0),
		style.BorderColor(func() style.Color {
			if active() {
				return p.Accent
			}
			return style.Transparent
		}),
		style.Hover(style.BorderColor(p.Line)),
		style.FocusVisible(style.BorderColor(p.Focus)),
	).OnClick(func() { tab.Set(t) }).Children(func() {
		design.Text(lblInspectorTab(t), design.RoleCaption, p, style.TextColor(func() style.Color {
			if active() {
				return p.Ink
			}
			return p.Muted
		}), style.SingleLine(true), style.FontWeight(func() style.Weight {
			if active() {
				return 500
			}
			return 400
		}))
	})
}

func inspectorSummaryBody(p design.Palette, cp *copier, props StepInspectorProps, status inspectorStatus, primary, payload, result, badgeLabel string) {
	row := props.Row
	myui.Column().Label("trajectory-inspector-facts").Style(
		style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6), style.Padding(8, 10, 8, 10),
		style.Radius(design.DefaultRadii.MD), style.Background(p.Side),
		style.BorderWidth(1), style.BorderColor(p.Line),
	).Children(func() {
		metaRow(p, "Status", "trajectory-inspector-status", func() myui.Element {
			return label(status.label, 10, 500, toneFg(p, status.tone))
		})
		if row.Step.Type == protocol.SessionEventTypeToolCall {
			if name := row.ToolName(); name != "" {
				metaRow(p, "Tool", "trajectory-inspector-tool", func() myui.Element {
					return myui.Text(name).Style(append(monoAttrs(10, 600, p.Ink), style.SingleLine(true))...)
				})
			}
		}
		if a := row.ArgSummary(); a != "" {
			metaRow(p, lblInput(), "trajectory-inspector-arg", func() myui.Element {
				return myui.Text(a).Style(append(monoAttrs(10, 400, p.Ink), style.SingleLine(true), style.MinWidth(0))...)
			})
		}
		if row.HasTiming {
			metaRow(p, "Timing", "trajectory-inspector-duration", func() myui.Element {
				return label(SecondsText(row.DurationMs), 10, 500, p.Ink)
			})
		}
		if tok := CompactTokenBadge(row.Step); tok != "" {
			metaRow(p, "Tokens", "trajectory-inspector-tokens", func() myui.Element {
				return label(tok, 10, 400, p.Ink)
			})
		}
		if rs := row.ResultSummary(); rs != "" {
			metaRow(p, lblResult(), "trajectory-inspector-result-summary", func() myui.Element {
				return myui.Text(rs).Style(append(monoAttrs(10, 400, toneFg(p, resultTone(row, rs))), style.SingleLine(true), style.MinWidth(0))...)
			})
		}
		if t := row.Target(); t != nil {
			metaRow(p, "File", "trajectory-inspector-target", func() myui.Element {
				full := ResolveTargetPath(t.Path, props.SessionCwd)
				if t.Line != nil {
					full = fmt.Sprintf("%s:%d", full, *t.Line)
				}
				return myui.Text(full).Style(append(monoAttrs(10, 400, p.Ink), style.SingleLine(true), style.MinWidth(0))...)
			})
		}
	})
	if primary != "" {
		codeSection(p, cp, badgeLabel, ClampPreview(primary, SummaryPreviewMaxLines).Text, false, "trajectory-inspector-copy-body", "body", primary)
	}
	if payload != "" {
		codeSection(p, cp, lblPayload(), ClampPreview(payload, SummaryPreviewMaxLines).Text, true, "trajectory-inspector-copy-payload", "payload-s", payload)
	}
	if result != "" {
		codeSection(p, cp, lblResult(), ClampPreview(result, SummaryPreviewMaxLines).Text, true, "trajectory-inspector-copy-result", "result-s", result)
	}
}
