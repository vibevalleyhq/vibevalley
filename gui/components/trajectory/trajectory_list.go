package trajectory

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// rowSummary is the one-line text of a step row.
func rowSummary(r RowSpec) string {
	if s := r.CollapsedSummary(); s != "" {
		return firstLine(s, 160)
	}
	step := r.Step
	if step.Type == protocol.SessionEventTypeToolCall || step.Type == protocol.SessionEventTypeToolResult {
		if a := r.ArgSummary(); a != "" {
			return a
		}
	}
	return firstLine(StepText(step), 160)
}

func (c *viewCtl) renderList() {
	p := c.p
	if c.listScroll != nil && c.props.HasMore && c.props.OnLoadOlder != nil {
		myui.Effect(func() {
			y := c.listScroll.Y()
			maxY := c.listScroll.MaxY()
			if c.props.LoadingMore || maxY <= 0 || y < maxY-120 {
				return
			}
			c.props.OnLoadOlder()
		})
	}
	myui.ScrollView().Label("trajectory-list").TrackScroll(c.listScroll).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Children(func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(8)).Children(func() {
			myui.Dynamic(func() {
				gs := c.groups.Get()
				collapsed := c.collapsed.Get()
				filtered := c.filtered.Get()
				if len(gs) == 0 {
					text := "No steps yet"
					if filtered {
						text = "No steps match the current filter"
					}
					label(text, 12, 400, p.Muted).Label("trajectory-empty").Style(style.Padding(16))
					return
				}
				for _, g := range gs {
					c.renderGroup(g, collapsed[g.Key] && !filtered)
				}
			})
		})
	})
}

func (c *viewCtl) renderGroup(g RunGroup, folded bool) {
	p := c.p
	key := g.Key
	myui.Column().Label("trajectory-group-"+key).Style(
		style.Width(style.Percent(100)), style.MinWidth(0), style.Radius(design.DefaultRadii.LG),
		style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line), style.Overflow(style.Clip),
	).Children(func() {
		myui.ButtonBase().Label("trajectory-run-"+key).Style(
			style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(32), style.Align(style.Center),
			style.Gap(8), style.PaddingX(12), style.Background(p.Side), style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover)), style.FocusVisible(style.BorderColor(p.Focus)),
		).OnClick(func() { c.toggleRun(key) }).Children(func() {
			if folded {
				design.Icon("expand", 10, p.Muted)
			} else {
				design.Icon("collapseAll", 10, p.Muted)
			}
			switch {
			case g.Live:
				design.StatusDot(7, p.Water)
			case g.HasError:
				design.Icon("cross", 12, p.Berry)
			default:
				design.Icon("check", 12, p.OkInk)
			}
			label(g.Label, 11, 600, p.Ink)
			if g.Summary != "" {
				labelGrow(g.Summary, 11, 400, p.Muted).Label("trajectory-run-summary-" + key)
			} else {
				myui.Spacer()
			}
			meta := fmt.Sprintf("%s · %s", lblStepsN(int64(g.StepsCount)), SecondsText(g.TookMs))
			if g.ToolsCount > 0 {
				meta += fmt.Sprintf(" · %d tools", g.ToolsCount)
			}
			if g.TokensIn+g.TokensOut > 0 {
				meta += " · " + FormatCompactTokens(g.TokensIn) + "/" + FormatCompactTokens(g.TokensOut)
			}
			col := p.Faint
			if g.Live {
				col = p.Water
				meta += " · live"
			} else if g.HasError {
				col = p.Berry
			}
			myui.Text(meta).Style(append(sans(10, 400, col), style.SingleLine(true), style.NoShrink(true), style.FontFeatures("tnum"))...)
		})
		if !folded {
			for i, r := range g.Rows {
				c.renderStep(r, i < len(g.Rows)-1)
			}
		}
	})
}

func (c *viewCtl) renderStep(r RowSpec, divider bool) {
	p, st := c.p, c.st
	step := r.Step
	seq := step.Seq
	tone := StepToneOf(step)
	badge := StepKindBadge(step)
	bw := float32(0)
	if divider {
		bw = 1
	}
	selected := func() bool { return st.Selected.Get() == seq }
	thread := step.Under != nil
	myui.Column().Label(fmt.Sprintf("trajectory-row-%d", seq)).Style(
		style.Width(style.Percent(100)), style.MinWidth(0),
		style.BorderWidth(0, 0, bw, 0), style.BorderColor(p.Line.Alpha(0.45)),
		style.Background(func() style.Color {
			if selected() {
				return p.Selected
			}
			return style.Transparent
		}),
	).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center)).Children(func() {
			myui.ButtonBase().Label(fmt.Sprintf("trajectory-step-%d", seq)).Style(
				style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0), style.Height(28), style.Align(style.Center),
				style.Gap(8), style.PaddingLeft(func() float32 {
					if thread {
						return 24
					}
					return 12
				}()), style.PaddingRight(4), style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Hover)), style.FocusVisible(style.BorderColor(p.Focus)),
			).OnClick(func() { c.selectStep(seq) }).Children(func() {
				design.Icon(badge.Icon, 12, toneFg(p, tone))
				pill(r.Tag, toneBg(p, tone), toneFg(p, tone))
				if n := r.ToolName(); n != "" && step.Type == protocol.SessionEventTypeToolCall {
					label(n, 11, 600, p.Ink).Style(style.NoShrink(true))
				}
				col := p.Ink
				if IsErrorStep(step) {
					col = p.Berry
				} else if step.Type == protocol.SessionEventTypeAssistantThinking {
					col = p.Muted
				}
				labelGrow(rowSummary(r), 11, 400, col)
				if rs := r.ResultSummary(); rs != "" {
					myui.Text(rs).Style(append(monoAttrs(10, 400, toneFg(p, resultTone(r, rs))), style.SingleLine(true), style.NoShrink(true))...)
				}
				if tok := CompactTokenBadge(step); tok != "" {
					label(tok, 10, 400, p.Faint)
				}
				if r.HasTiming {
					myui.Text(SecondsText(r.DurationMs)).Style(append(sans(10, 400, p.Faint), style.SingleLine(true), style.NoShrink(true), style.FontFeatures("tnum"))...)
				}
			})
			c.renderRowActions(r)
		})
		myui.Show(func() bool { return st.Expanded.Get()[seq] }, func() { c.renderRowDetail(r) })
	})
}

func (c *viewCtl) renderRowActions(r RowSpec) {
	p, seq := c.p, r.Step.Seq
	isOpen := func() bool { return c.st.Expanded.Get()[seq] }
	myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(2), style.PaddingRight(8)).Children(func() {
		inspectorIconBtn(p, fmt.Sprintf("trajectory-expand-%d", seq), "Expand", func() string {
			if isOpen() {
				return "collapseAll"
			}
			return "expand"
		}, false, func() { c.toggleRow(seq) })
		isCopied := c.copier.is(fmt.Sprintf("row-%d", seq))
		inspectorIconBtn(p, fmt.Sprintf("trajectory-copy-%d", seq), "Copy detail", func() string {
			if isCopied() {
				return "check"
			}
			return "copy"
		}, false, func() { c.copier.copy(fmt.Sprintf("row-%d", seq), CopyTextOfStep(r)) })
		if r.Markable {
			inspectorIconBtn(p, fmt.Sprintf("trajectory-mark-%d", seq), "Mark wrong", staticIcon("warn"), false, func() { c.openMarkWrong(seq) })
		}
	})
}

func (c *viewCtl) renderRowDetail(r RowSpec) {
	p := c.p
	step := r.Step
	myui.Column().Label(fmt.Sprintf("trajectory-detail-%d", step.Seq)).Style(
		style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6), style.PaddingLeft(34), style.PaddingRight(12), style.PaddingBottom(8),
	).Children(func() {
		if t := strings.TrimSpace(StepText(step)); t != "" {
			body(ClampPreview(t, SummaryPreviewMaxLines).Text, 11, p.Ink)
		}
		if in := r.PayloadText(); in != "" {
			codeBox(p).Children(func() { monoBody(ClampPreview(in, SummaryPreviewMaxLines).Text, 10, p.Ink) })
		}
		if out := r.ResultText(); out != "" {
			terminalBlock(p, out, 12)
		}
	})
}
