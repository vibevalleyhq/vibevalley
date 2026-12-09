package chat

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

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
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(design.DefaultTypography.SizeSM.Size),
		style.LineHeight(design.DefaultTypography.SizeSM.LineHeight),
		style.FontWeight(design.FontWeightSemibold),
		style.SingleLine(true),
	)
	agentLabelAttrs = style.Of(
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(design.DefaultTypography.SizeXS.Size),
		style.LineHeight(design.DefaultTypography.SizeXS.LineHeight),
		style.FontWeight(design.FontWeightMedium),
		style.SingleLine(true),
	)
	agentBodyAttrs = style.Of(
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(design.DefaultTypography.SizeXS.Size),
		style.LineHeight(design.DefaultTypography.SizeXS.LineHeight),
	)
	agentCaptionAttrs = style.Of(
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(design.DefaultTypography.Size2XS.Size),
		style.LineHeight(design.DefaultTypography.Size2XS.LineHeight),
		style.FontFeatures("tnum"),
		style.SingleLine(true),
	)
	agentMonoAttrs = style.Of(
		style.Font(design.DefaultTypography.Mono),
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

// agentFmtDuration formats elapsed time compactly: 340ms, 8.4s, 1m 12s.
func agentFmtDuration(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	default:
		return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
}
