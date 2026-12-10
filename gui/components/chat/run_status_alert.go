package chat

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

var (
	runAlertCardStyle = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(10, 12, 10, 12),
		style.Gap(6),
		style.Radius(design.DefaultRadii.LG),
		style.BorderWidth(1),
	)
	runAlertHeaderRowStyle = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Gap(8),
	)
	runAlertCountdownStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(4),
		style.Padding(2, 7, 2, 7),
		style.Radius(design.DefaultRadii.Full),
		style.BorderWidth(1),
		style.NoShrink(true),
	)
	runAlertDetailToggleStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(4),
		style.Padding(2, 4, 2, 0),
		style.Radius(4),
		style.Cursor(style.CursorPointer),
		style.AlignSelf(style.Start),
	)
	runAlertDetailBoxStyle = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(8, 10, 8, 10),
		style.Radius(design.DefaultRadii.MD),
		style.BorderWidth(1),
		style.MaxHeight(180),
		style.Overflow(style.Scroll),
	)
	subagentCardStyle = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(10, 12, 10, 12),
		style.Gap(8),
		style.Radius(design.DefaultRadii.LG),
		style.BorderWidth(1),
	)
	subagentHeaderRowStyle = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
		style.Gap(8),
	)
	subagentStepRowStyle = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Stretch),
		style.Gap(8),
	)
	subagentStepCardStyle = style.Of(
		style.Grow(1),
		style.MinWidth(0),
		style.Padding(7, 9, 7, 9),
		style.Gap(4),
		style.Radius(design.DefaultRadii.MD),
		style.BorderWidth(1),
	)
	subagentTokenPillStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(4),
		style.Padding(2, 6, 2, 6),
		style.Radius(design.DefaultRadii.SM),
		style.BorderWidth(1),
		style.NoShrink(true),
	)
)

// waterPulseDot draws a circular status dot that pulses gently when active and motion is enabled.
func waterPulseDot(size float32, active bool, col style.Color) myui.Element {
	boxSize := size + 6
	return myui.Box().Style(style.Width(boxSize), style.Height(boxSize), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
		if active {
			pulse := float32(0.55)
			if ph := agentPhase(pt, 1200*time.Millisecond); ph > 0 {
				pulse = float32(0.5 + 0.5*math.Sin(ph*2*math.Pi))
			}
			var halo myui.Path
			halo.Circle(cx, cy, size*0.5+2.6)
			pt.FillPath(&halo, col.Alpha(0.14+0.20*pulse))
		}
		var core myui.Path
		core.Circle(cx, cy, size*0.5)
		pt.FillPath(&core, col)
	})
}

// ---------------------------------------------------------------------------
// RunStatusAlert
// ---------------------------------------------------------------------------

// RunStatusAlertProps configures a categorized runtime status alert banner
// (rate limit with live countdown, quota, network, model, or general runtime error).
type RunStatusAlertProps struct {
	Seq            int64
	Kind           ErrorKind
	Badge          string
	Summary        string
	Detail         string
	ConnectionInfo string
	RetryAfterSec  int
	RetryAfterSig  *myui.Signal[int]
	DetailExpanded *myui.Signal[bool]
	ShowSettings   bool
	SettingsLabel  string
	CanRetry       bool
	RetryLabel     string
	Zh             bool
	OnOpenSettings func()
	OnRetry        func()
	OnDismiss      func()
}

func runAlertMeta(kind ErrorKind, zh bool) (badge string, warnTone bool, guidance string) {
	switch kind {
	case ErrorRateLimit:
		return "429 Rate Limit", true, pickLoc(
			zh,
			"请求触发频率限制（429），等待倒计时结束或点击按钮立即重试。",
			"Rate limited (429). Wait for the countdown or retry now.",
		)
	case ErrorQuota:
		return pickLoc(zh, "额度不足", "Quota Limit"), true, pickLoc(
			zh,
			"当前模型额度不足或配额已用尽，请前往 Settings 检查 Provider 账单或切换模型。",
			"Quota or billing limit reached. Open Provider Settings to check key or switch model.",
		)
	case ErrorNetwork:
		return pickLoc(zh, "网络异常", "Network"), true, pickLoc(
			zh,
			"网络连接中断或超时，请确认网络与代理正常后点击重试。",
			"Network connection interrupted or timed out. Check network/proxy and retry.",
		)
	case ErrorModel:
		return pickLoc(zh, "模型错误", "Model Error"), false, pickLoc(
			zh,
			"模型返回异常，请检查模型配置或稍后重试。",
			"The model returned an error. Check provider settings or retry.",
		)
	default:
		return pickLoc(zh, "运行错误", "Runtime Error"), false, ""
	}
}

// RunStatusAlert renders a categorized runtime alert banner with semantic warning/error tone,
// live 429 countdown badge, collapsible raw error detail, Settings, and Retry actions.
// Preserves labels: chat-error-banner-%d, chat-error-retry-%d, chat-error-settings-%d.
func RunStatusAlert(p design.Palette, props RunStatusAlertProps) myui.Element {
	defaultBadge, isWarn, guidance := runAlertMeta(props.Kind, props.Zh)
	badge := strings.TrimSpace(props.Badge)
	if badge == "" {
		badge = defaultBadge
	}
	bg, border, ink, tagTone := p.BadSoft, p.Berry, p.Berry, design.TagToneBad
	if isWarn {
		bg, border, ink, tagTone = p.WarnSoft, p.Wheat, p.WarnInk, design.TagToneWait
	}
	settingsLabel := strings.TrimSpace(props.SettingsLabel)
	if settingsLabel == "" {
		settingsLabel = pickLoc(props.Zh, "设置", "Settings")
	}
	retryLabel := strings.TrimSpace(props.RetryLabel)
	if retryLabel == "" {
		retryLabel = locales.ChatRetry()
	}

	rawDetail := strings.TrimSpace(props.Detail)
	connInfo := strings.TrimSpace(props.ConnectionInfo)
	if rawDetail == "" {
		rawDetail = connInfo
		connInfo = ""
	}
	detailOpen := props.DetailExpanded
	if detailOpen == nil && rawDetail != "" {
		detailOpen = myui.NewSignal(false)
	}

	return myui.Column().
		Role(myui.RoleAlert).
		Label(fmt.Sprintf("chat-error-banner-%d", props.Seq)).
		BaseStyle(runAlertCardStyle, style.Background(bg), style.BorderColor(border)).
		Children(func() {
			myui.Row().BaseStyle(runAlertHeaderRowStyle).Children(func() {
				design.TagWithIcon("warn", badge, tagTone, p)
				renderRunAlertCountdown(p, props, ink, border)
				design.Text(props.Summary, design.RoleMuted, p, style.TextColor(ink), style.Grow(1), style.MinWidth(0))
				if props.ShowSettings && props.OnOpenSettings != nil {
					design.ActionButtonWithIcon("settings", settingsLabel, design.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-error-settings-%d", props.Seq)).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(props.OnOpenSettings)
				}
				if props.CanRetry && props.OnRetry != nil {
					design.ActionButtonWithIcon("retry", retryLabel, design.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-error-retry-%d", props.Seq)).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(props.OnRetry)
				}
				if props.OnDismiss != nil {
					design.CompactIconButton("close", locales.CommonDismiss(), design.CompactToneDefault, p).
						Label(fmt.Sprintf("chat-error-dismiss-%d", props.Seq)).
						OnClick(props.OnDismiss)
				}
			})

			if guidance != "" {
				design.Text(guidance, design.RoleCaption, p, style.TextColor(p.Muted))
			}
			if connInfo != "" {
				design.Text(connInfo, design.RoleCode, p, style.TextColor(p.Muted))
			}
			if rawDetail != "" && detailOpen != nil {
				myui.ButtonBase().
					Label(fmt.Sprintf("chat-error-detail-toggle-%d", props.Seq)).
					Role(myui.RoleDisclosure).
					BaseStyle(runAlertDetailToggleStyle, style.Hover(style.Background(p.Hover))).
					OnClick(func() { detailOpen.Set(!detailOpen.Peek()) }).
					Children(func() {
						design.IconReactive(func() string {
							if detailOpen.Get() {
								return "moveDown"
							}
							return "next"
						}, 10, func() style.Color { return p.Muted })
						myui.Text(func() string {
							if detailOpen.Get() {
								return pickLoc(props.Zh, "隐藏错误详情", "Hide error details")
							}
							return pickLoc(props.Zh, "查看错误详情", "Show error details")
						}).Style(agentCaptionAttrs, style.TextColor(p.Muted))
					})
				myui.Show(detailOpen, func() {
					myui.Box().
						Label(fmt.Sprintf("chat-error-detail-%d", props.Seq)).
						BaseStyle(runAlertDetailBoxStyle, style.Background(p.CodeBg), style.BorderColor(p.Line)).
						Children(func() {
							design.Text(rawDetail, design.RoleCode, p, style.TextColor(p.CodeInk), style.FixedLineHeight(16)).Selectable()
						})
				})
			}
		})
}

func renderRunAlertCountdown(p design.Palette, props RunStatusAlertProps, ink, border style.Color) {
	if props.RetryAfterSig != nil {
		hasCountdown := myui.NewMemo(func() bool { return props.RetryAfterSig.Get() > 0 })
		myui.Show(hasCountdown, func() {
			myui.Row().
				Label(fmt.Sprintf("chat-error-countdown-%d", props.Seq)).
				Role(myui.RoleTimer).
				BaseStyle(runAlertCountdownStyle, style.Background(p.Page), style.BorderColor(border)).
				Children(func() {
					design.Icon("clock", 10.5, ink)
					myui.Text(func() string {
						sec := max(0, props.RetryAfterSig.Get())
						return pickLoc(props.Zh, fmt.Sprintf("%ds 后重试", sec), fmt.Sprintf("Retry in %ds", sec))
					}).Style(agentMonoAttrs, style.TextColor(ink))
				})
		})
		return
	}
	if props.RetryAfterSec > 0 {
		myui.Row().
			Label(fmt.Sprintf("chat-error-countdown-%d", props.Seq)).
			Role(myui.RoleTimer).
			BaseStyle(runAlertCountdownStyle, style.Background(p.Page), style.BorderColor(border)).
			Children(func() {
				design.Icon("clock", 10.5, ink)
				txt := pickLoc(props.Zh, fmt.Sprintf("%ds 后重试", props.RetryAfterSec), fmt.Sprintf("Retry in %ds", props.RetryAfterSec))
				myui.Text(txt).Style(agentMonoAttrs, style.TextColor(ink))
			})
	}
}

// ---------------------------------------------------------------------------
// SubagentTraceCard
// ---------------------------------------------------------------------------

// SubagentTraceCardProps configures an expandable subagent execution trace card.
type SubagentTraceCardProps struct {
	ConversationID string
	Role           string
	Status         string // "running" | "done" | "failed"
	Model          string
	Steps          []ChildStep
	Expanded       *myui.Signal[bool]
	Zh             bool
	OnClose        func()
}

func subagentStepState(step ChildStep) AgentStepState {
	if strings.TrimSpace(step.Error) != "" {
		return AgentStepFailed
	}
	switch strings.ToLower(strings.TrimSpace(step.Kind)) {
	case "running", "in_progress":
		return AgentStepRunning
	case "pending":
		return AgentStepPending
	default:
		return AgentStepDone
	}
}

// SubagentTraceCard renders an expandable subagent execution trace card with role/ID header,
// status indicator, aggregated token count badge, vertical step timeline, and close action.
// Preserves labels: chat-subagent-transcript, chat-subagent-toggle, chat-subagent-close.
func SubagentTraceCard(p design.Palette, props SubagentTraceCardProps) myui.Element {
	exp := props.Expanded
	if exp == nil {
		exp = myui.NewSignal(true)
	}
	var totalIn, totalOut int64
	hasTokens := false
	for _, st := range props.Steps {
		if st.HasTokens {
			hasTokens = true
			totalIn += st.InputTokens
			totalOut += st.OutputTokens
		}
	}
	running := props.Status == "running"
	failed := props.Status == "failed"
	iconCol := p.Accent
	if running {
		iconCol = p.Water
	} else if failed {
		iconCol = p.Berry
	}

	title := strings.TrimSpace(props.Role)
	if title == "" {
		title = locales.ChatSubagentTranscript2() + props.ConversationID
	} else if props.ConversationID != "" {
		title = title + " · " + props.ConversationID
	}

	return myui.Column().
		Label("chat-subagent-transcript").
		BaseStyle(subagentCardStyle, style.Background(p.Side), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().BaseStyle(subagentHeaderRowStyle).Children(func() {
				myui.ButtonBase().
					Label("chat-subagent-toggle").
					Role(myui.RoleDisclosure).
					Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0), style.Cursor(style.CursorPointer)).
					OnClick(func() { exp.Set(!exp.Peek()) }).
					Children(func() {
						design.IconReactive(func() string {
							if exp.Get() {
								return "moveDown"
							}
							return "next"
						}, 11, func() style.Color { return p.Muted })
						if running {
							waterPulseDot(6, true, p.Water)
						} else {
							design.Icon("agents", 13, iconCol)
						}
						design.Text(title, design.RoleCode, p, style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					})
				myui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
					if props.Model != "" {
						design.Tag(props.Model, design.TagToneNeutral, p)
					}
					if props.Status != "" {
						tone := design.TagToneNeutral
						switch props.Status {
						case "running":
							tone = design.TagToneInfo
						case "done":
							tone = design.TagToneOk
						case "failed":
							tone = design.TagToneBad
						}
						design.Tag(props.Status, tone, p)
					}
					if len(props.Steps) > 0 {
						stepLbl := pickLoc(props.Zh, fmt.Sprintf("%d 步", len(props.Steps)), fmt.Sprintf("%d steps", len(props.Steps)))
						agentCaption(stepLbl, p.Muted)
					}
					if hasTokens {
						myui.Row().
							Label("chat-subagent-tokens").
							BaseStyle(subagentTokenPillStyle, style.Background(p.Page), style.BorderColor(p.Line)).
							Children(func() {
								myui.Textf("%s -> %s", FormatTokens(totalIn), FormatTokens(totalOut)).
									Style(agentMonoAttrs, style.TextColor(p.Muted))
							})
					}
					if props.OnClose != nil {
						design.CompactIconButton("close", locales.CommonClose(), design.CompactToneDefault, p).
							Label("chat-subagent-close").
							OnClick(props.OnClose)
					}
				})
			})

			myui.Show(exp, func() {
				if len(props.Steps) == 0 {
					design.Text(locales.ChatNoTranscriptStepsRecorded(), design.RoleMuted, p, style.TextColor(p.Faint))
					return
				}
				myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
					for i, step := range props.Steps {
						renderSubagentTraceStep(p, step, i == len(props.Steps)-1)
					}
				})
			})
		})
}

func renderSubagentTraceStep(p design.Palette, step ChildStep, last bool) {
	st := subagentStepState(step)
	myui.Row().
		Label(fmt.Sprintf("chat-subagent-step-%d", step.StepIndex)).
		BaseStyle(subagentStepRowStyle).
		Children(func() {
			myui.Box().Style(style.Width(14), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
				if !last {
					pt.Fill(myui.Rect{X: r.X + r.W*0.5 - 0.5, Y: r.Y + 18, W: 1, H: max(0, r.H-18)}, p.Line, 0)
				}
				drawWaterStepNode(pt, st, myui.Rect{X: r.X, Y: r.Y + 6, W: r.W, H: 14}, p)
			})
			myui.Column().
				Label(fmt.Sprintf("swarm-transcript-step-%d", step.StepIndex)).
				BaseStyle(subagentStepCardStyle, style.Background(p.Page), style.BorderColor(p.Line), style.MarginBottom(6)).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							myui.Textf("#%d", step.StepIndex).Style(agentMonoAttrs, style.TextColor(p.Faint))
							if step.Kind != "" {
								design.Tag(step.Kind, design.TagToneNeutral, p)
							}
						})
						if step.HasTokens {
							myui.Textf("%s -> %s", FormatTokens(step.InputTokens), FormatTokens(step.OutputTokens)).
								Style(agentMonoAttrs, style.TextColor(p.Faint))
						}
					})
					if step.Content != "" {
						design.Text(step.Content, design.RoleMuted, p, style.TextColor(p.Ink))
					}
					if step.Error != "" {
						design.Text(step.Error, design.RoleCode, p, style.TextColor(p.Berry))
					}
				})
		})
}

// drawWaterStepNode draws a 14px timeline step node using p.Leaf for done,
// pulsing p.Water for running (respecting design.MotionDisabled()), p.Berry for failed,
// and p.Faint hollow ring for pending.
func drawWaterStepNode(pt *myui.Painter, state AgentStepState, r myui.Rect, p design.Palette) {
	cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
	var ring myui.Path
	switch state {
	case AgentStepDone:
		ring.Circle(cx, cy, 5.8)
		pt.FillPath(&ring, p.Leaf)
		var tick myui.Path
		tick.MoveTo(cx-2.5, cy+0.1).LineTo(cx-0.6, cy+2.0).LineTo(cx+2.6, cy-1.9)
		pt.StrokePath(&tick, 1.5, p.OnAccent)
	case AgentStepFailed:
		ring.Circle(cx, cy, 5.8)
		pt.FillPath(&ring, p.Berry)
		var x myui.Path
		x.MoveTo(cx-2.1, cy-2.1).LineTo(cx+2.1, cy+2.1).MoveTo(cx+2.1, cy-2.1).LineTo(cx-2.1, cy+2.1)
		pt.StrokePath(&x, 1.5, p.OnAccent)
	case AgentStepRunning:
		pulse := float32(0.6)
		if ph := agentPhase(pt, 1200*time.Millisecond); ph > 0 {
			pulse = float32(0.5 + 0.5*math.Sin(ph*2*math.Pi))
		}
		var halo myui.Path
		halo.Circle(cx, cy, 6.2)
		pt.FillPath(&halo, p.Water.Alpha(0.14+0.22*pulse))
		ring.Circle(cx, cy, 3.4)
		pt.FillPath(&ring, p.Water)
	default:
		ring.Circle(cx, cy, 4.4)
		pt.StrokePath(&ring, 1.3, p.Faint)
	}
}
