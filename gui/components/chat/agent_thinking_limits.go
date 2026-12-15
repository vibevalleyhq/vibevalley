package chat

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// ThinkingMode selects the visual indicator style for AgentLoading / AgentThinking.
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

// AgentLoadingProps configures the canonical AgentLoading live indicator, converging
// AgentThinking, ComposerLoader strip, and feed working indicator.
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

// AgentThinkingProps configures the frameless AgentThinking status line (forwarded to AgentLoading).
type AgentThinkingProps struct {
	Mode       ThinkingMode
	Label      string
	Detail     string
	ElapsedSec int
	Active     bool
}

// ReasoningBlockProps configures ReasoningBlock: open with a shimmering header while Streaming,
// collapsed to "Thought for 8.4s" once settled.
type ReasoningBlockProps struct {
	// ID suffixes the toggle label (reasoning-toggle-<ID>) when several blocks share a screen.
	ID        string
	Streaming bool
	Duration  time.Duration
	Title     string
	// Text is a plain-text fallback body; Body is the markdown slot and wins when set.
	Text string
	Body func()
	// Expanded is caller-owned; nil makes a local signal that starts open while Streaming.
	Expanded *myui.Signal[bool]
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

// AgentLimitItem describes one quota/usage meter inside AgentLimitsCard.
type AgentLimitItem struct {
	Label      string
	UsedLabel  string
	ResetLabel string
	Used       float32
	Limit      float32
	Tone       design.TagTone
}

// AgentLimitsProps configures the R2 AgentLimitsCard usage summary. Items keeps the original
// meter list; ContextSegments and Quotas add the stacked context bar and quota meters.
type AgentLimitsProps struct {
	Title     string
	PlanLabel string
	Items     []AgentLimitItem
	OnUpgrade func()

	ContextTitle    string
	ContextLimit    int
	ContextSegments []AgentContextSegment
	// Expanded is caller-owned: the ID of the segment whose breakdown is open ("" for none).
	Expanded *myui.Signal[string]
	Quotas   []AgentQuota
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

// AgentThinking forwards to AgentLoading while preserving the legacy "agent-thinking-<mode>" label.
func AgentThinking(props AgentThinkingProps, p design.Palette) myui.Element {
	mode := props.Mode
	if mode == "" {
		mode = ThinkingWave
	}
	return AgentLoading(AgentLoadingProps{
		Mode:       mode,
		Label:      props.Label,
		Detail:     props.Detail,
		ElapsedSec: props.ElapsedSec,
		Active:     props.Active,
		TestLabel:  "agent-thinking-" + string(mode),
	}, p)
}

// ReasoningBlock renders the model's reasoning: open with a shimmering "Thinking…" header while
// streaming, collapsed to a "Thought for 8.4s" disclosure when settled. Body is the markdown slot.
func ReasoningBlock(props ReasoningBlockProps, p design.Palette) myui.Element {
	exp := props.Expanded
	if exp == nil {
		exp = myui.NewSignal(props.Streaming)
	}
	title := props.Title
	if title == "" {
		if props.Streaming {
			title = "Thinking…"
		} else if dur := agentFmtDuration(props.Duration); dur != "" {
			title = "Thought for " + dur
		} else {
			title = "Thought"
		}
	}
	toggle := "reasoning-toggle"
	if props.ID != "" {
		toggle += "-" + props.ID
	}
	return myui.Column().Label("reasoning-block").Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4), style.Align(style.Start)).Children(func() {
		myui.ButtonBase().Label(toggle).Role(myui.RoleDisclosure).Style(
			agentGroupBtnBase, style.Padding(2, 2), style.Hover(style.Background(p.Hover)),
			style.FocusVisible(style.BorderColor(p.Focus)),
		).OnClick(func() { exp.Set(!exp.Peek()) }).Children(func() {
			design.IconReactive(func() string {
				if exp.Get() {
					return "moveDown"
				}
				return "next"
			}, design.IconSizeXS, func() style.Color { return p.Faint })
			if props.Streaming {
				agentShimmerText(title, agentLabelAttrs, p.Muted, p.Ink, true)
			} else {
				agentLabel(title, p.Muted)
			}
		})
		myui.Show(exp, func() {
			ruleCol := p.Line
			if props.Streaming {
				ruleCol = p.Water.Alpha(0.55)
			}
			myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(10)).Children(func() {
				myui.Box().Style(style.Width(2), style.NoShrink(true), style.Background(ruleCol), style.Radius(1))
				myui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					switch {
					case props.Body != nil:
						props.Body()
					case props.Text != "":
						agentBody(props.Text, p.Muted, 0)
					}
				})
			})
		})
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

func agentContextLegend(props AgentLimitsProps, exp *myui.Signal[string], p design.Palette) {
	myui.Row().Style(agentLegendRow).Children(func() {
		for i, seg := range props.ContextSegments {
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
	for _, seg := range props.ContextSegments {
		id := agentSegmentID(seg)
		myui.Show(func() bool { return exp.Get() == id }, func() {
			agentContextBreakdown(seg, id, props.ContextLimit, p)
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

func agentLimitItemMeter(it AgentLimitItem, p design.Palette) {
	tone := it.Tone
	if tone == "" {
		ratio := float32(0)
		if it.Limit > 0 {
			ratio = it.Used / it.Limit
		}
		switch {
		case ratio >= 0.9:
			tone = design.TagToneBad
		case ratio >= 0.75:
			tone = design.TagToneWait
		default:
			tone = design.TagToneOk
		}
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3)).Children(func() {
		design.Meter(it.Used, it.Limit, it.Label, tone, p)
		if it.UsedLabel != "" || it.ResetLabel != "" {
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				agentCaption(it.UsedLabel, p.Muted)
				if it.ResetLabel != "" {
					agentCaption(it.ResetLabel, p.Faint)
				}
			})
		}
	})
}

func agentContextSummary(props AgentLimitsProps, p design.Palette) {
	used := 0
	for _, s := range props.ContextSegments {
		if !s.Hatched {
			used += s.Tokens
		}
	}
	heading := props.ContextTitle
	if heading == "" {
		heading = "Context window"
	}
	summary := agentFmtTokens(used)
	if props.ContextLimit > 0 {
		summary = fmt.Sprintf("%s / %s · %d%%", summary, agentFmtTokens(props.ContextLimit), 100*used/props.ContextLimit)
	}
	myui.Row().BaseStyle(agentFullRow).Children(func() {
		agentLabel(heading, p.Ink).Style(style.Grow(1))
		agentCaption(summary, p.Muted)
	})
}

// AgentLimitsCard renders the usage overview: a stacked context-window bar (Messages, System,
// MCP, Skills, hatched Deferred) with a click-to-expand token breakdown per group, rolling
// 5-hour and weekly quota meters with reset text, and the original Items meter list.
func AgentLimitsCard(props AgentLimitsProps, p design.Palette) myui.Element {
	title := props.Title
	if title == "" {
		title = "Usage & Limits"
	}
	exp := props.Expanded
	if exp == nil {
		exp = myui.NewSignal("")
	}
	return agentCard("agent-limits-card", p, func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0)).Children(func() {
				agentTitle(title, p.Ink)
				if props.PlanLabel != "" {
					design.Tag(props.PlanLabel, design.TagToneInfo, p)
				}
			})
			if props.OnUpgrade != nil {
				design.LinkButton("Manage", design.LinkButtonOptions{TrailingIcon: "next"}, p).
					Label("agent-limits-upgrade").
					OnClick(props.OnUpgrade)
			}
		})
		if len(props.ContextSegments) > 0 {
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
				agentContextSummary(props, p)
				agentContextBar(props.ContextSegments, props.ContextLimit, p)
				agentContextLegend(props, exp, p)
			})
		}
		for _, q := range props.Quotas {
			agentQuotaMeter(q, p)
		}
		for _, item := range props.Items {
			agentLimitItemMeter(item, p)
		}
	})
}
