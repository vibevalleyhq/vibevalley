package chat

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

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
