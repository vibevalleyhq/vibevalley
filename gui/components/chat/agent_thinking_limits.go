package chat

import (
	"math"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// ThinkingMode selects the visual indicator style for AgentThinking.
type ThinkingMode string

const (
	ThinkingWave  ThinkingMode = "wave"
	ThinkingSpin  ThinkingMode = "spin"
	ThinkingStars ThinkingMode = "stars"
	ThinkingTimer ThinkingMode = "timer"
)

// AgentThinkingProps configures the R2 AgentThinking status block.
type AgentThinkingProps struct {
	Mode       ThinkingMode
	Label      string
	Detail     string
	ElapsedSec int
	Active     bool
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

// AgentLimitsProps configures the R2 AgentLimitsCard usage summary.
type AgentLimitsProps struct {
	Title     string
	PlanLabel string
	Items     []AgentLimitItem
	OnUpgrade func()
}

// AgentThinking renders an agent reasoning indicator supporting 4 modes:
// wave, spin, stars, and timer. Honors design.MotionDisabled().
func AgentThinking(props AgentThinkingProps, p design.Palette) myui.Element {
	mode := props.Mode
	if mode == "" {
		mode = ThinkingWave
	}
	label := props.Label
	if label == "" {
		label = "Thinking…"
	}
	return myui.Row().Role(myui.RoleStatus).Label("agent-thinking-"+string(mode)).BaseStyle(
		agentPillBase,
		style.Background(p.Side),
		style.BorderColor(p.Line),
	).Children(func() {
		switch mode {
		case ThinkingSpin:
			design.Spinner(14, p.Accent)
		case ThinkingStars:
			thinkingStarsGlyph(props.Active, p)
		case ThinkingTimer:
			design.Icon("clock", design.IconSizeSM, p.Accent)
		default:
			thinkingWaveGlyph(props.Active, p)
		}
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
			myui.Text(label).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(design.DefaultTypography.SizeXS.Size),
				style.LineHeight(design.DefaultTypography.SizeXS.LineHeight),
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			if props.Detail != "" {
				myui.Text(props.Detail).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(design.DefaultTypography.Size2XS.Size),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
			}
		})
		if mode == ThinkingTimer || props.ElapsedSec > 0 {
			myui.Textf("%ds", max(0, props.ElapsedSec)).Style(
				style.NoShrink(true),
				style.Font(design.DefaultTypography.Mono),
				style.FontSize(design.DefaultTypography.Size2XS.Size),
				style.FontFeatures("tnum"),
				style.TextColor(p.Muted),
				style.SingleLine(true),
			)
		}
	})
}

func thinkingWaveGlyph(active bool, p design.Palette) {
	myui.Box().Style(style.Width(18), style.Height(14), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		phase := 0.0
		if active && !design.MotionDisabled() {
			phase = float64(myui.Current().Now().UnixMilli()%900) / 900.0 * 2 * math.Pi
			pt.AnimationFrame()
		}
		const bars = 3
		barW := float32(3)
		gap := float32(3)
		startX := r.X + (r.W-(barW*bars+gap*(bars-1)))*0.5
		cy := r.Y + r.H*0.5
		for i := range bars {
			h := float32(6 + 4*math.Sin(phase+float64(i)*1.1))
			pt.Fill(myui.Rect{X: startX + float32(i)*(barW+gap), Y: cy - h*0.5, W: barW, H: h}, p.Accent, 1.5)
		}
	})
}

func thinkingStarsGlyph(active bool, p design.Palette) {
	myui.Box().Style(style.Width(16), style.Height(16), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		pulse := float32(0.85)
		if active && !design.MotionDisabled() {
			phase := float64(myui.Current().Now().UnixMilli()%1200) / 1200.0 * 2 * math.Pi
			pulse = float32(0.55 + 0.45*math.Sin(phase))
			pt.AnimationFrame()
		}
		cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
		var star myui.Path
		star.MoveTo(cx, cy-6)
		star.LineTo(cx+2, cy-2)
		star.LineTo(cx+6, cy)
		star.LineTo(cx+2, cy+2)
		star.LineTo(cx, cy+6)
		star.LineTo(cx-2, cy+2)
		star.LineTo(cx-6, cy)
		star.LineTo(cx-2, cy-2)
		star.Close()
		pt.FillPath(&star, p.Accent.Alpha(pulse))
	})
}

// AgentLimitsCard renders a quota and token-budget overview card with semantic Meter bars.
func AgentLimitsCard(props AgentLimitsProps, p design.Palette) myui.Element {
	title := props.Title
	if title == "" {
		title = "Usage & Limits"
	}
	return myui.Column().Label("agent-limits-card").BaseStyle(
		agentBlockCardBase,
		style.Background(p.Elevated),
		style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0)).Children(func() {
				myui.Text(title).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(design.DefaultTypography.SizeSM.Size),
					style.FontWeight(design.FontWeightSemibold),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
				if props.PlanLabel != "" {
					design.Chip(props.PlanLabel, design.ChipOptions{Tone: design.TagToneInfo, Soft: true}, p)
				}
			})
			if props.OnUpgrade != nil {
				design.LinkButton("Manage", design.LinkButtonOptions{TrailingIcon: "next"}, p).
					Label("agent-limits-upgrade").
					OnClick(props.OnUpgrade)
			}
		})
		for _, item := range props.Items {
			it := item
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
						myui.Text(it.UsedLabel).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(design.DefaultTypography.Size2XS.Size),
							style.FontFeatures("tnum"),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
						if it.ResetLabel != "" {
							myui.Text(it.ResetLabel).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(design.DefaultTypography.Size2XS.Size),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						}
					})
				}
			})
		}
	})
}
