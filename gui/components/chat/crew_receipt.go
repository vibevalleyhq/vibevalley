package chat

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

// SubagentReportReceiptProps configures the feed receipt card rendered when an OAR Crew
// subagent finishes a background turn and delivers `[subagent ...]` into the parent session.
type SubagentReportReceiptProps struct {
	Seq      int64
	Envelope sessionmodel.SubagentReportEnvelope
	Expanded bool
	Zh       bool
	OnToggle func()
}

// SubagentReportReceipt renders a calm left-aligned subagent turn handoff receipt card
// instead of mimicking a right-aligned human user bubble.
func SubagentReportReceipt(p design.Palette, props SubagentReportReceiptProps) myui.Element {
	env := props.Envelope
	title := strings.TrimSpace(env.Name)
	if title == "" {
		title = env.ID
	} else if env.ID != "" && env.ID != title {
		title = fmt.Sprintf("%s (%s)", title, env.ID)
	}
	outcomeTone := design.TagToneOk
	outcomeLbl := design.PickLocale(props.Zh, "已完成", "completed")
	switch env.Outcome {
	case "failed":
		outcomeTone = design.TagToneBad
		outcomeLbl = design.PickLocale(props.Zh, "失败", "failed")
	case "aborted":
		outcomeTone = design.TagToneNeutral
		outcomeLbl = design.PickLocale(props.Zh, "已中断", "aborted")
	}
	body := strings.TrimSpace(env.Body)
	if body == "" && env.Reason != "" {
		body = strings.TrimSpace(env.Reason)
	}

	return myui.Row().
		Label(fmt.Sprintf("chat-crew-receipt-%d", props.Seq)).
		Style(style.Width(style.Percent(100)), style.Justify(style.Center), style.Padding(4, 20, 4, 20)).
		Children(func() {
			myui.Column().
				Style(
					style.Width(style.Percent(100)),
					style.MaxWidth(760),
					style.Radius(design.DefaultRadii.LG),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					hdr := myui.Row().
						Style(
							style.Width(style.Percent(100)),
							style.Padding(7, 12, 7, 12),
							style.Gap(8),
							style.Align(style.Center),
						)
					if body != "" && props.OnToggle != nil {
						hdr.Style(style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
							OnClick(props.OnToggle)
					}
					hdr.Children(func() {
						design.EngineLogo(env.Runtime, 15, p)
						badgeText := design.PickLocale(props.Zh, "队友交卷回执", "Subagent report")
						design.Text(badgeText+" · "+title, design.RoleBody, p, style.FontWeight(design.FontWeightMedium), style.SingleLine(true))
						if env.Runtime != "" {
							design.Tag(env.Runtime, design.TagToneNeutral, p)
						}
						if env.Turn > 0 {
							design.Tag(fmt.Sprintf("Turn %d", env.Turn), design.TagToneNeutral, p)
						}
						design.Tag(outcomeLbl, outcomeTone, p)
						myui.Box().Style(style.Grow(1))
						if body != "" {
							if !props.Expanded {
								firstLine, _, _ := strings.Cut(body, "\n")
								design.Ellipsis(TruncateRunes(strings.TrimSpace(firstLine), 42), design.RoleCaption, p, style.TextColor(p.Muted), style.MaxWidth(240))
							}
							chev := "expand"
							if props.Expanded {
								chev = "choose"
							}
							design.Icon(chev, 10, p.Muted)
						}
					})

					if props.Expanded && body != "" {
						myui.Box().
							Label(fmt.Sprintf("chat-crew-receipt-body-%d", props.Seq)).
							Style(
								style.Width(style.Percent(100)),
								style.Padding(8, 12, 10, 12),
								style.Background(p.Page),
								style.BorderWidth(1, 0, 0, 0),
								style.BorderColor(p.Line),
							).
							Children(func() {
								design.Text(body, design.RoleBody, p, style.TextColor(p.Ink), style.Wrap(true), style.LineHeight(1.55)).Selectable()
							})
					}
				})
		})
}

// CrewSteerBanner renders the active targeted steer / follow-up strip at the top of PromptInput.
func CrewSteerBanner(p design.Palette, memberLabel, runtimeID string, isRunning, zh bool, onCancel func()) {
	if strings.TrimSpace(memberLabel) == "" {
		return
	}
	verb := design.PickLocale(zh, "正在向队友继续追问", "Follow-up to crew member")
	if isRunning {
		verb = design.PickLocale(zh, "正在向运行中队友实时插话 (Steer)", "Steering active crew member")
	}
	myui.Row().
		Label("chat-crew-steer-banner").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(5, 10, 5, 12),
			style.Gap(7),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Selected),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
				if runtimeID != "" {
					design.EngineLogo(runtimeID, 13.5, p)
				} else {
					design.Icon("agents", 12, p.Accent)
				}
				design.Ellipsis(verb+" · "+memberLabel, design.RoleCaption, p, style.TextColor(p.Accent), style.FontWeight(design.FontWeightMedium), style.Grow(1), style.MinWidth(0))
			})
			if onCancel != nil {
				design.CompactIconButton("close", locales.CommonCancel(), design.CompactToneDefault, p).
					Label("chat-crew-steer-cancel").
					OnClick(onCancel)
			}
		})
}
