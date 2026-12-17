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

// FailureRecoveryBannerProps configures OAR's structured FailureDetail + FailureAdvice recovery card.
type FailureRecoveryBannerProps struct {
	ID               string
	Class            string // "rate_limit", "quota", "auth", "billing", "context_length", "overloaded", "model_unavailable", "network", "timeout", "runtime_exited", "unknown"
	Reason           string
	HTTPStatus       int
	RateLimitType    string // e.g. "5h_window", "weekly_window", "tpm", "rpm"
	Credential       string // e.g. "oauth_token", "api_key", "session_login"
	ResetsAt         string
	RetryAfterSec    int
	AdviceAction     string // "retry_backoff", "wait_until_reset", "reauthenticate", "top_up_billing", "compact_or_recycle", "switch_model", "switch_runtime", "abort"
	Retryable        bool
	Zh               bool
	OnPrimaryAction  func(action string)
	OnSecondaryRetry func()
	OnDismiss        func()
}

func failureClassVisuals(p design.Palette, class string, zh bool) (icon, title string, bg, border, ink style.Color, tone design.TagTone) {
	switch strings.ToLower(strings.TrimSpace(class)) {
	case "rate_limit":
		return "clock", design.PickLocale(zh, "触发速率限制", "Rate Limit Reached"), p.WarnSoft, p.Wheat, p.WarnInk, design.TagToneWarn
	case "quota":
		return "spend", design.PickLocale(zh, "配额窗口已耗尽", "Usage Quota Exhausted"), p.BadSoft, p.Berry, p.Berry, design.TagToneBad
	case "auth":
		return "key", design.PickLocale(zh, "认证已失效或未登录", "Authentication Required"), p.BadSoft, p.Berry, p.Berry, design.TagToneBad
	case "billing":
		return "spend", design.PickLocale(zh, "账户余额不足", "Billing Balance Exhausted"), p.BadSoft, p.Berry, p.Berry, design.TagToneBad
	case "context_length":
		return "memory", design.PickLocale(zh, "超出上下文窗口上限", "Context Window Exceeded"), p.WarnSoft, p.Wheat, p.WarnInk, design.TagToneWarn
	case "overloaded":
		return "bolt", design.PickLocale(zh, "上游服务高负载", "Provider Overloaded"), p.WarnSoft, p.Wheat, p.WarnInk, design.TagToneWarn
	case "model_unavailable":
		return "runtimes", design.PickLocale(zh, "当前模型不可用", "Model Unavailable"), p.WarnSoft, p.Wheat, p.WarnInk, design.TagToneWarn
	case "network", "timeout":
		return "web", design.PickLocale(zh, "网络连接或请求超时", "Network or Timeout Failure"), p.WarnSoft, p.Wheat, p.WarnInk, design.TagToneWarn
	case "runtime_exited":
		return "terminal", design.PickLocale(zh, "运行时子进程异常退出", "Runtime Process Exited"), p.BadSoft, p.Berry, p.Berry, design.TagToneBad
	default:
		return "warn", design.PickLocale(zh, "回合执行失败", "Turn Execution Failed"), p.BadSoft, p.Berry, p.Berry, design.TagToneBad
	}
}

func failureAdviceLabel(action string, zh bool) (btnIcon, btnLabel, hint string) {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "compact_or_recycle":
		return "collapse", design.PickLocale(zh, "压缩上下文", "Compact Context"), design.PickLocale(zh, "建议执行 /compact 或开启新会话", "Recommended: /compact or recycle session")
	case "reauthenticate":
		return "key", design.PickLocale(zh, "重新认证", "Sign In"), design.PickLocale(zh, "建议刷新 OAuth 令牌或检查 API Key", "Recommended: refresh OAuth login or API key")
	case "top_up_billing":
		return "spend", design.PickLocale(zh, "查看配额设置", "Check Billing"), design.PickLocale(zh, "建议充值余额或切换其他引擎", "Recommended: top up credits or switch runtime")
	case "switch_model":
		return "shuffle", design.PickLocale(zh, "切换模型", "Switch Model"), design.PickLocale(zh, "建议切换到当前账号可用的替代模型", "Recommended: switch to an available model")
	case "switch_runtime":
		return "runtimes", design.PickLocale(zh, "切换引擎", "Switch Runtime"), design.PickLocale(zh, "当前引擎配额受限，建议改派其他引擎", "Recommended: dispatch turn to an alternate runtime")
	case "wait_until_reset":
		return "clock", design.PickLocale(zh, "重置后重试", "Queue on Reset"), design.PickLocale(zh, "等待配额窗口重置后继续执行", "Recommended: wait for rate-limit window reset")
	case "retry_backoff":
		return "retry", design.PickLocale(zh, "退避重试", "Retry Turn"), design.PickLocale(zh, "瞬态故障，可安全退避重试", "Transient failure; safe to retry with backoff")
	default:
		return "retry", design.PickLocale(zh, "重试", "Retry"), design.PickLocale(zh, "需人工检查失败原因", "Inspect error details before retrying")
	}
}

// FailureRecoveryBanner renders an actionable OAR failure & recovery banner with structured rate-limit/auth/context pills.
func FailureRecoveryBanner(p design.Palette, props FailureRecoveryBannerProps) {
	id := props.ID
	if id == "" {
		id = "default"
	}
	icon, title, bg, border, ink, tone := failureClassVisuals(p, props.Class, props.Zh)
	action := strings.TrimSpace(props.AdviceAction)
	if action == "" {
		switch props.Class {
		case "context_length":
			action = "compact_or_recycle"
		case "auth":
			action = "reauthenticate"
		case "model_unavailable":
			action = "switch_model"
		case "quota":
			action = "switch_runtime"
		default:
			action = "retry_backoff"
		}
	}
	btnIcon, btnLabel, hint := failureAdviceLabel(action, props.Zh)

	myui.Column().
		Label("oar-failure-banner-"+id).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(11, 13, 11, 13),
			style.Gap(8),
			style.Radius(design.DefaultRadii.LG),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Wrap(true), style.Gap(6)).Children(func() {
				design.Icon(icon, 14, ink)
				design.Text(title, design.RoleHeading, p, style.TextColor(ink))
				if props.HTTPStatus > 0 {
					design.Tag(fmt.Sprintf("HTTP %d", props.HTTPStatus), tone, p)
				}
				if rl := strings.TrimSpace(props.RateLimitType); rl != "" {
					design.Tag(rl, design.TagToneNeutral, p)
				}
				if cred := strings.TrimSpace(props.Credential); cred != "" {
					design.TagWithIcon("lock", cred, design.TagToneNeutral, p)
				}
				if props.RetryAfterSec > 0 {
					retryTxt := fmt.Sprintf(design.PickLocale(props.Zh, "%ds 后可重试", "Retry in %ds"), props.RetryAfterSec)
					design.TagWithIcon("clock", retryTxt, design.TagToneWait, p)
				} else if rst := strings.TrimSpace(props.ResetsAt); rst != "" {
					design.TagWithIcon("clock", TruncateRunes(rst, 26), design.TagToneWait, p)
				}
				myui.Box().Style(style.Grow(1))
				if props.OnDismiss != nil {
					design.CompactIconButton("close", design.PickLocale(props.Zh, "关闭提示", "Dismiss"), design.CompactToneDefault, p).
						Label("oar-failure-dismiss-" + id).
						OnClick(props.OnDismiss)
				}
			})

			if reason := strings.TrimSpace(props.Reason); reason != "" {
				design.Text(TruncateRunes(reason, 280), design.RoleBody, p, style.TextColor(p.Ink), style.Wrap(true))
			}

			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Wrap(true), style.Gap(8)).Children(func() {
				design.Text(hint, design.RoleCaption, p, style.TextColor(p.Muted), style.Grow(1), style.MinWidth(140))
				myui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
					if props.OnSecondaryRetry != nil && action != "retry_backoff" && props.Retryable {
						design.ActionButton(design.PickLocale(props.Zh, "直接重试", "Retry Now"), design.ButtonGhost, p).
							Label("oar-failure-retry-" + id).
							Style(style.Height(27)).
							OnClick(props.OnSecondaryRetry)
					}
					if props.OnPrimaryAction != nil {
						actCopy := action
						design.ActionButtonWithIcon(btnIcon, btnLabel, design.ButtonSecondary, p).
							Label("oar-failure-primary-" + id).
							Style(style.Height(27)).
							OnClick(func() { props.OnPrimaryAction(actCopy) })
					}
				})
			})
		})
}

type (
	ContextCategoryItem = sessionmodel.ContextCategoryItem
	AgentUsageSlice     = sessionmodel.AgentUsageSlice
)

// ContextBreakdownCardProps configures OAR's context breakdown, per-agent attribution, and OS process-tree resources card.
type ContextBreakdownCardProps struct {
	ID           string
	RuntimeID    string
	Model        string
	UsedTokens   int64
	WindowTokens int64
	Categories   []ContextCategoryItem
	AgentUsage   []AgentUsageSlice
	RSSMB        float64
	ProcessCount int
	CanCompact   bool
	Zh           bool
	OnCompact    func()
}

func contextCategoryColor(p design.Palette, idx int) style.Color {
	palette := []style.Color{
		p.Accent,
		p.Water,
		p.Leaf,
		p.Wheat,
		p.Berry.Alpha(0.78),
		p.Ink.Alpha(0.42),
	}
	return palette[idx%len(palette)]
}

// ContextBreakdownCard renders OAR's native context breakdown bar, category legend, per-agent usage table, and live OS RSS/process footer.
func ContextBreakdownCard(p design.Palette, props ContextBreakdownCardProps) {
	id := props.ID
	if id == "" {
		id = "default"
	}
	window := max(int64(1), props.WindowTokens)
	used := props.UsedTokens
	if used <= 0 {
		for _, c := range props.Categories {
			if c.Tokens > 0 {
				used += c.Tokens
			}
		}
	}
	pct := int(min(100, max(0, (used*100)/window)))

	myui.Column().
		Label("oar-context-card-"+id).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12, 14, 12, 14),
			style.Gap(10),
			style.Radius(design.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Header: runtime emblem, title, model tag, % used/window, optional Compact CTA
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Wrap(true), style.Gap(8)).Children(func() {
				if props.RuntimeID != "" {
					design.EngineLogo(props.RuntimeID, 16, p)
				}
				design.Text(design.PickLocale(props.Zh, "上下文构成与归因", "Context & Attribution"), design.RoleHeading, p)
				if m := strings.TrimSpace(props.Model); m != "" {
					design.Tag(TruncateRunes(m, 26), design.TagToneNeutral, p)
				}
				myui.Box().Style(style.Grow(1))
				myui.Textf("%d%% · %s / %s", pct, design.FormatCompactTokens(used), design.FormatCompactTokens(window)).
					Style(design.FontMono(), style.FontSize(11.5), style.TextColor(p.Ink), style.SingleLine(true))
				if props.CanCompact && props.OnCompact != nil {
					design.ActionButtonWithIcon("collapse", design.PickLocale(props.Zh, "压缩", "Compact"), design.ButtonGhost, p).
						Label("oar-context-compact-"+id).
						Style(style.Height(25), style.PaddingX(8)).
						OnClick(props.OnCompact)
				}
			})

			// Segmented horizontal stacked bar
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.Height(8),
					style.Radius(4),
					style.Background(p.Hover),
					style.Overflow(style.Clip),
					style.Gap(1),
				).
				Children(func() {
					if len(props.Categories) == 0 && used > 0 {
						wPct := float32(min(100, max(2, pct)))
						myui.Box().Style(style.Width(style.Percent(wPct)), style.Height(style.Percent(100)), style.Background(p.Accent))
						return
					}
					for idx, cat := range props.Categories {
						if cat.Tokens <= 0 {
							continue
						}
						segPct := float32(cat.Tokens) * 100.0 / float32(window)
						if segPct < 1.2 {
							segPct = 1.2
						}
						if segPct > 100 {
							segPct = 100
						}
						myui.Box().
							Tooltip(fmt.Sprintf("%s: %s", cat.Label, design.FormatCompactTokens(cat.Tokens))).
							Style(style.Width(style.Percent(segPct)), style.Height(style.Percent(100)), style.Background(contextCategoryColor(p, idx)))
					}
				})

			// Category legend pills
			if len(props.Categories) > 0 {
				myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(10), style.Align(style.Center)).Children(func() {
					for idx, cat := range props.Categories {
						col := contextCategoryColor(p, idx)
						catPct := (cat.Tokens * 100) / window
						myui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
							design.StatusDot(7, col)
							design.Text(TruncateRunes(cat.Label, 22), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
							myui.Textf("%s (%d%%)", design.FormatCompactTokens(cat.Tokens), catPct).
								Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Ink), style.SingleLine(true))
						})
					}
				})
			}

			// Per-agent SessionUsage attribution table
			if len(props.AgentUsage) > 0 {
				design.Divider(p)
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
					design.Text(design.PickLocale(props.Zh, "按智能体归因 (SessionUsage)", "Per-Agent Attribution"), design.RoleCaption, p, style.TextColor(p.Muted))
					for idx, ag := range props.AgentUsage {
						name := strings.TrimSpace(ag.AgentName)
						if ag.Unattributed || name == "" {
							name = design.PickLocale(props.Zh, "未归因子调用 (unattributed)", "unattributed")
						}
						myui.Row().
							Label(fmt.Sprintf("oar-context-agent-%s-%d", id, idx)).
							Style(
								style.Width(style.Percent(100)),
								style.Padding(5, 8, 5, 8),
								style.Gap(8),
								style.Align(style.Center),
								style.Radius(design.DefaultRadii.SM),
								style.Background(p.Side),
							).
							Children(func() {
								if ag.Runtime != "" {
									design.EngineLogo(ag.Runtime, 14, p)
								} else {
									design.Icon("agents", 13, p.Muted)
								}
								design.Ellipsis(name, design.RoleCode, p, style.Grow(1), style.MinWidth(0))
								myui.Textf("in %s · out %s", design.FormatCompactTokens(ag.InputTokens), design.FormatCompactTokens(ag.OutputTokens)).
									Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Muted), style.NoShrink(true), style.SingleLine(true))
								if ag.CachedTokens > 0 {
									myui.Textf("cache %s", design.FormatCompactTokens(ag.CachedTokens)).
										Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.OkInk), style.NoShrink(true), style.SingleLine(true))
								}
								if ag.CostMicros > 0 {
									myui.Textf("$%.3f", float64(ag.CostMicros)/1_000_000.0).
										Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Ink), style.NoShrink(true), style.SingleLine(true))
								}
							})
					}
				})
			}

			// Live OS Process-Tree Resources footer (SessionResources)
			if props.ProcessCount > 0 || props.RSSMB > 0 {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
					design.Icon("terminal", 12, p.Faint)
					design.Text(design.PickLocale(props.Zh, "进程树资源", "Process tree"), design.RoleCaption, p, style.TextColor(p.Muted))
					myui.Textf("RSS %.1f MB · %d procs", props.RSSMB, max(1, props.ProcessCount)).
						Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Muted), style.SingleLine(true))
				})
			}
		})
}

// CrewMemberItem aliases sessionmodel.CrewMemberItem across OAR and UI layers.
type CrewMemberItem = sessionmodel.CrewMemberItem

// SubagentCrewCardProps configures OAR's heterogeneous multi-runtime Crew & SessionGraph card.
type SubagentCrewCardProps struct {
	ID            string
	Title         string
	MaxConcurrent int
	Members       []CrewMemberItem
	ExpandedSig   *myui.Signal[string]
	Zh            bool
	OnInspect     func(memberID string)
	OnSteer       func(memberID string)
	OnStop        func(memberID string)
	OnCollapse    func()
}

func crewAttributionBadge(tier sessionmodel.AttributionTier) (string, design.TagTone) {
	switch tier {
	case sessionmodel.AttributionNested:
		return "nested", design.TagToneOk
	case sessionmodel.AttributionAttributed:
		return "attributed", design.TagToneInfo
	case sessionmodel.AttributionOpaque:
		return "opaque", design.TagToneNeutral
	default:
		return "root", design.TagToneNeutral
	}
}

func crewStatusVisual(p design.Palette, status sessionmodel.CrewMemberStatus, zh bool) (dot style.Color, label string) {
	switch status {
	case sessionmodel.CrewStatusRunning:
		return p.Water, design.PickLocale(zh, "运行中", "running")
	case sessionmodel.CrewStatusQueued:
		return p.Wheat, design.PickLocale(zh, "排队中", "queued")
	case sessionmodel.CrewStatusDone:
		return p.Leaf, design.PickLocale(zh, "已完成", "done")
	case sessionmodel.CrewStatusFailed:
		return p.Berry, design.PickLocale(zh, "失败", "failed")
	case sessionmodel.CrewStatusStopped:
		return p.Faint, design.PickLocale(zh, "已停止", "stopped")
	default:
		return p.Muted, string(status)
	}
}

// SubagentCrewCard renders a heterogeneous OAR Crew / SessionGraph roster with engine logos,
// AttributionTier pills, collapsible SubagentReport summaries, and live Steer / Stop actions.
func SubagentCrewCard(p design.Palette, props SubagentCrewCardProps) {
	id := props.ID
	if id == "" {
		id = "default"
	}
	expandedSig := props.ExpandedSig
	if expandedSig == nil {
		initID := ""
		for _, m := range props.Members {
			if strings.TrimSpace(m.Summary) != "" {
				initID = m.ID
				break
			}
		}
		expandedSig = myui.NewSignal(initID)
	}

	runningCount, doneCount := 0, 0
	for _, m := range props.Members {
		switch m.Status {
		case sessionmodel.CrewStatusRunning:
			runningCount++
		case sessionmodel.CrewStatusDone:
			doneCount++
		}
	}
	title := strings.TrimSpace(props.Title)
	if title == "" {
		title = design.PickLocale(props.Zh, "异构子智能体编队 (OAR Crew)", "Heterogeneous Subagent Crew")
	}

	myui.Column().
		Label("oar-crew-card-"+id).
		Style(
			style.Width(style.Percent(100)),
			style.Radius(design.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
			// Header bar
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.Padding(10, 14, 10, 14),
					style.Gap(8),
					style.Align(style.Center),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					design.Icon("agents", 14, p.Accent)
					design.Ellipsis(title, design.RoleHeading, p, style.Grow(1), style.MinWidth(0))
					if runningCount > 0 {
						design.Tag(fmt.Sprintf(design.PickLocale(props.Zh, "%d 运行中", "%d running"), runningCount), design.TagToneInfo, p)
					}
					design.CountPill(fmt.Sprintf("%d/%d", doneCount, len(props.Members)), runningCount > 0, p)
					if props.MaxConcurrent > 0 {
						design.Tag(fmt.Sprintf("max %d", props.MaxConcurrent), design.TagToneNeutral, p)
					}
					if props.OnCollapse != nil {
						design.CompactIconButton("collapse", design.PickLocale(props.Zh, "收起编队面板", "Collapse crew panel"), design.CompactToneDefault, p).
							Label("oar-crew-collapse-" + id).
							OnClick(props.OnCollapse)
					}
				})

			if len(props.Members) == 0 {
				myui.Box().Style(style.Padding(14)).Children(func() {
					design.Text(design.PickLocale(props.Zh, "当前无活跃子智能体", "No subagents spawned in this crew"), design.RoleMuted, p)
				})
				return
			}

			myui.Dynamic(func() {
				expandedID := expandedSig.Get()
				for idx, member := range props.Members {
					m := member
					memberID := m.ID
					if memberID == "" {
						memberID = fmt.Sprintf("m-%d", idx)
					}
					isExpanded := expandedID == memberID
					dotCol, statusLbl := crewStatusVisual(p, m.Status, props.Zh)
					tierLbl, tierTone := crewAttributionBadge(m.Attribution)
					isRunning := m.Status == sessionmodel.CrewStatusRunning

					if idx > 0 {
						design.Divider(p)
					}

					myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
						myui.Row().
							Style(
								style.Width(style.Percent(100)),
								style.Padding(9, 14, 9, 14),
								style.Gap(8),
								style.Align(style.Center),
							).
							Children(func() {
								myui.ButtonBase().
									Label("oar-crew-member-"+memberID).
									Style(
										style.Direction(style.Horizontal),
										style.Grow(1),
										style.MinWidth(0),
										style.Gap(8),
										style.Align(style.Center),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										if expandedSig.Peek() == memberID {
											expandedSig.Set("")
										} else {
											expandedSig.Set(memberID)
										}
										if props.OnInspect != nil {
											props.OnInspect(memberID)
										}
									}).
									Children(func() {
										design.EngineLogo(m.Runtime, 16, p)
										displayName := strings.TrimSpace(m.Name)
										if displayName == "" {
											displayName = memberID
										}
										design.Ellipsis(displayName, design.RoleBody, p, style.FontWeight(design.FontWeightSemibold), style.MinWidth(0))
										if role := strings.TrimSpace(m.Role); role != "" {
											design.Ellipsis(role, design.RoleCaption, p, style.TextColor(p.Muted), style.MinWidth(0))
										}
										if m.Attribution != "" {
											design.Tag(tierLbl, tierTone, p)
										}
										if m.Depth > 1 {
											design.Tag(fmt.Sprintf("d%d", m.Depth), design.TagToneNeutral, p)
										}
									})

								if m.Tokens > 0 {
									myui.Text(design.FormatCompactTokens(m.Tokens)).
										Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Muted), style.NoShrink(true), style.SingleLine(true))
								}
								myui.Row().Style(style.Align(style.Center), style.Gap(5), style.NoShrink(true)).Children(func() {
									design.StatusDot(6, dotCol)
									design.Text(statusLbl, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
								})

								canMessage := m.Status != sessionmodel.CrewStatusStopped
								if canMessage && props.OnSteer != nil {
									steerTip := design.PickLocale(props.Zh, "继续追问该队友 (Follow-up)", "Send follow-up to subagent")
									if isRunning {
										steerTip = design.PickLocale(props.Zh, "追加引导 (Steer)", "Steer subagent")
									}
									design.CompactIconButton("send", steerTip, design.CompactToneDefault, p).
										Label("oar-crew-steer-" + memberID).
										OnClick(func() { props.OnSteer(memberID) })
								}
								if isRunning && props.OnStop != nil {
									design.CompactIconButton("stop", design.PickLocale(props.Zh, "终止任务", "Stop subagent"), design.CompactToneDanger, p).
										Label("oar-crew-stop-" + memberID).
										OnClick(func() { props.OnStop(memberID) })
								}
							})

						if isExpanded && (strings.TrimSpace(m.Summary) != "" || strings.TrimSpace(m.Model) != "") {
							myui.Column().
								Label("oar-crew-report-"+memberID).
								Style(
									style.Width(style.Percent(100)),
									style.Padding(0, 14, 10, 38),
									style.Gap(4),
								).
								Children(func() {
									meta := strings.TrimSpace(m.Model)
									if dur := FormatDuration(m.DurationMs); dur != "" {
										if meta != "" {
											meta += " · " + dur
										} else {
											meta = dur
										}
									}
									if meta != "" {
										design.Text(meta, design.RoleCode, p, style.TextColor(p.Muted), style.SingleLine(true))
									}
									if sum := strings.TrimSpace(m.Summary); sum != "" {
										myui.Box().
											Style(
												style.Width(style.Percent(100)),
												style.Padding(7, 10, 7, 10),
												style.Radius(design.DefaultRadii.MD),
												style.Background(p.Page),
												style.BorderWidth(1),
												style.BorderColor(p.Line),
											).
											Children(func() {
												design.Text(TruncateRunes(sum, 320), design.RoleBody, p, style.TextColor(p.Ink), style.Wrap(true))
											})
									}
								})
						}
					})
				}
			})
		})
}

// RuntimeLifecycleCardProps configures OAR's official vendor install plan, version-floor report, and headless login card.
type RuntimeLifecycleCardProps struct {
	RuntimeID         string
	RuntimeLabel      string
	Installed         bool
	InstalledVersion  string
	BinaryPath        string
	SuggestedVersion  string
	MeetsSuggestion   bool
	UpgradeSuggested  bool
	VersionReason     string
	InstallKind       string // "plan" or "unsupported"
	InstallCommand    string
	InstallSource     string
	UnsupportedReason string
	UnsupportedDetail string
	UpgradeCommand    string
	AuthStatus        string // "", "authenticated", "unauthenticated", "pending_login"
	LoginURL          string
	DeviceCode        string
	ShowPasteCode     bool
	PasteCodeSig      *myui.Signal[string]
	BusyAction        string // "" | "install" | "upgrade" | "login" | "logout"
	ActionMessage     string
	ActionIsError     bool
	Zh                bool
	OnInstall         func()
	OnUpgrade         func()
	OnLogin           func()
	OnCancelLogin     func()
	OnLogout          func()
	OnCopyCommand     func(cmd string)
	OnOpenSource      func(url string)
	OnOpenLoginURL    func(url string)
	OnCopyDeviceCode  func(code string)
	OnSubmitAuthCode  func(code string)
}

// RuntimeLifecycleCard renders OAR's official vendor install/upgrade command plan, suggested minimum CLI version check,
// and headless OAuth URL / device-code / paste-code challenge flow.
func RuntimeLifecycleCard(p design.Palette, props RuntimeLifecycleCardProps) {
	rtID := strings.TrimSpace(props.RuntimeID)
	if rtID == "" {
		rtID = "runtime"
	}
	label := strings.TrimSpace(props.RuntimeLabel)
	if label == "" {
		label = rtID
	}

	pasteSig := props.PasteCodeSig
	if pasteSig == nil {
		pasteSig = myui.NewSignal("")
	}

	primaryCmd := strings.TrimSpace(props.InstallCommand)
	cmdHeading := design.PickLocale(props.Zh, "官方安装命令 (OAR InstallPlan)", "Official Vendor Install Plan")
	if props.Installed && strings.TrimSpace(props.UpgradeCommand) != "" {
		primaryCmd = strings.TrimSpace(props.UpgradeCommand)
		cmdHeading = design.PickLocale(props.Zh, "原生升级命令 (OAR Upgrade)", "Official Native Upgrade Command")
	}

	borderCol := p.Line
	if !props.Installed || props.UpgradeSuggested {
		borderCol = p.Wheat
	}

	myui.Column().
		Label("oar-lifecycle-card-"+rtID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12, 16, 14, 16),
			style.Gap(10),
			style.Radius(design.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(borderCol),
		).
		Children(func() {
			// Header: runtime emblem + lifecycle status + version floor pill
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Wrap(true), style.Gap(8)).Children(func() {
				design.EngineLogo(rtID, 18, p)
				design.Text(design.PickLocale(props.Zh, "生命周期与版本基线", "Lifecycle & Version Baseline"), design.RoleHeading, p)
				if !props.Installed {
					design.TagWithIcon("download", design.PickLocale(props.Zh, "未安装", "Not installed"), design.TagToneWarn, p)
				} else if props.UpgradeSuggested {
					verText := fmt.Sprintf(design.PickLocale(props.Zh, "建议升级 >= %s", "Suggested >= %s"), props.SuggestedVersion)
					design.TagWithIcon("update", verText, design.TagToneWarn, p)
				} else if props.SuggestedVersion != "" && props.MeetsSuggestion {
					verText := fmt.Sprintf(design.PickLocale(props.Zh, "满足基线 >= %s", "Meets >= %s"), props.SuggestedVersion)
					design.TagWithIcon("check", verText, design.TagToneOk, p)
				} else if props.Installed {
					design.TagWithIcon("check", design.PickLocale(props.Zh, "已就绪", "Installed"), design.TagToneOk, p)
				}

				switch props.AuthStatus {
				case "authenticated":
					design.TagWithIcon("lock", design.PickLocale(props.Zh, "已认证", "Authenticated"), design.TagToneOk, p)
				case "unauthenticated":
					design.TagWithIcon("key", design.PickLocale(props.Zh, "需登录", "Sign-in needed"), design.TagToneWarn, p)
				case "pending_login":
					design.TagWithIcon("wait", design.PickLocale(props.Zh, "等待授权", "Awaiting OAuth"), design.TagToneInfo, p)
				}

				myui.Box().Style(style.Grow(1))
				if src := strings.TrimSpace(props.InstallSource); src != "" && props.OnOpenSource != nil {
					srcCopy := src
					myui.ButtonBase().
						Label("oar-lifecycle-source-"+rtID).
						Tooltip(srcCopy).
						Style(
							style.Direction(style.Horizontal),
							style.Align(style.Center),
							style.Gap(4),
							style.Padding(3, 7, 3, 7),
							style.Radius(6),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() { props.OnOpenSource(srcCopy) }).
						Children(func() {
							design.Icon("link", 11, p.Muted)
							design.Text(design.PickLocale(props.Zh, "官方文档", "Vendor Docs"), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
						})
				}
			})

			// Installed binary & version floor reason
			if props.InstalledVersion != "" || props.SuggestedVersion != "" || props.VersionReason != "" {
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3)).Children(func() {
					var parts []string
					if v := strings.TrimSpace(props.InstalledVersion); v != "" {
						parts = append(parts, design.PickLocale(props.Zh, "当前版本: ", "Installed: ")+v)
					}
					if sv := strings.TrimSpace(props.SuggestedVersion); sv != "" {
						parts = append(parts, design.PickLocale(props.Zh, "OAR 推荐基线: >= ", "OAR floor: >= ")+sv)
					}
					if bp := strings.TrimSpace(props.BinaryPath); bp != "" {
						parts = append(parts, bp)
					}
					if len(parts) > 0 {
						design.Ellipsis(strings.Join(parts, " · "), design.RoleCode, p, style.TextColor(p.Muted), style.Width(style.Percent(100)))
					}
					if reason := strings.TrimSpace(props.VersionReason); reason != "" {
						toneCol := p.Muted
						if props.UpgradeSuggested {
							toneCol = p.WarnInk
						}
						design.Text(TruncateRunes(reason, 220), design.RoleCaption, p, style.TextColor(toneCol), style.Wrap(true))
					}
				})
			}

			// Official Vendor Install / Upgrade Command box
			if primaryCmd != "" {
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
					design.Text(cmdHeading, design.RoleCaption, p, style.TextColor(p.Muted))
					myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
						myui.Box().
							Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Padding(7, 10, 7, 10),
								style.Radius(design.DefaultRadii.MD),
								style.Background(p.Page),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
							).
							Children(func() {
								design.Ellipsis(primaryCmd, design.RoleCode, p, style.MinWidth(0))
							})
						if props.OnCopyCommand != nil {
							cmdCopy := primaryCmd
							design.ActionButtonWithIcon("copy", design.PickLocale(props.Zh, "复制命令", "Copy"), design.ButtonSecondary, p).
								Label("oar-lifecycle-copy-"+rtID).
								Style(style.Height(28), style.NoShrink(true)).
								OnClick(func() { props.OnCopyCommand(cmdCopy) })
						}
						isBusy := strings.TrimSpace(props.BusyAction) != ""
						if !props.Installed && props.InstallKind == "plan" && props.OnInstall != nil {
							lbl := design.PickLocale(props.Zh, "一键安装", "Install")
							if props.BusyAction == "install" {
								lbl = design.PickLocale(props.Zh, "安装中…", "Installing…")
							}
							btn := design.ActionButtonWithIcon("download", lbl, design.ButtonPrimary, p).
								Label("oar-lifecycle-install-"+rtID).
								Style(style.Height(28), style.NoShrink(true))
							if isBusy {
								btn.Disabled(true)
							}
							btn.OnClick(props.OnInstall)
						} else if props.Installed && strings.TrimSpace(props.UpgradeCommand) != "" && props.OnUpgrade != nil {
							lbl := design.PickLocale(props.Zh, "升级", "Upgrade")
							if props.BusyAction == "upgrade" {
								lbl = design.PickLocale(props.Zh, "升级中…", "Upgrading…")
							}
							variant := design.ButtonSecondary
							if props.UpgradeSuggested {
								variant = design.ButtonPrimary
							}
							btn := design.ActionButtonWithIcon("update", lbl, variant, p).
								Label("oar-lifecycle-upgrade-"+rtID).
								Style(style.Height(28), style.NoShrink(true))
							if isBusy {
								btn.Disabled(true)
							}
							btn.OnClick(props.OnUpgrade)
						}
					})
				})
			} else if props.InstallKind == "unsupported" && strings.TrimSpace(props.UnsupportedDetail) != "" {
				myui.Row().
					Style(style.Width(style.Percent(100)), style.Padding(7, 10, 7, 10), style.Gap(6), style.Align(style.Center), style.Radius(design.DefaultRadii.MD), style.Background(p.Side)).
					Children(func() {
						design.Icon("info", 12.5, p.Muted)
						design.Text(TruncateRunes(props.UnsupportedDetail, 220), design.RoleCaption, p, style.TextColor(p.Muted), style.Grow(1), style.MinWidth(0), style.Wrap(true))
					})
			}

			// Auth lifecycle controls (Sign in / Cancel / Sign out) + status feedback
			if props.Installed && (props.OnLogin != nil || props.OnLogout != nil || props.OnCancelLogin != nil) {
				isBusy := strings.TrimSpace(props.BusyAction) != ""
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Wrap(true), style.Gap(8)).Children(func() {
					if props.AuthStatus == "pending_login" && props.OnCancelLogin != nil {
						design.ActionButtonWithIcon("close", design.PickLocale(props.Zh, "取消登录", "Cancel Sign-in"), design.ButtonGhost, p).
							Label("oar-lifecycle-cancel-login-" + rtID).
							Style(style.Height(26)).
							OnClick(props.OnCancelLogin)
					} else if props.AuthStatus == "authenticated" && props.OnLogout != nil {
						lbl := design.PickLocale(props.Zh, "退出登录", "Sign out")
						if props.BusyAction == "logout" {
							lbl = design.PickLocale(props.Zh, "退出中…", "Signing out…")
						}
						btn := design.ActionButtonWithIcon("lock", lbl, design.ButtonGhost, p).
							Label("oar-lifecycle-logout-" + rtID).
							Style(style.Height(26))
						if isBusy {
							btn.Disabled(true)
						}
						btn.OnClick(props.OnLogout)
					} else if props.OnLogin != nil {
						lbl := design.PickLocale(props.Zh, "登录账号", "Sign in")
						if props.BusyAction == "login" {
							lbl = design.PickLocale(props.Zh, "拉起登录中…", "Starting sign-in…")
						}
						btn := design.ActionButtonWithIcon("key", lbl, design.ButtonSecondary, p).
							Label("oar-lifecycle-login-btn-" + rtID).
							Style(style.Height(26))
						if isBusy {
							btn.Disabled(true)
						}
						btn.OnClick(props.OnLogin)
					}
					if msg := strings.TrimSpace(props.ActionMessage); msg != "" {
						col := p.OkInk
						if props.ActionIsError {
							col = p.Berry
						}
						design.Text(TruncateRunes(msg, 160), design.RoleCaption, p, style.TextColor(col), style.Grow(1), style.MinWidth(0), style.Wrap(true))
					}
				})
			} else if msg := strings.TrimSpace(props.ActionMessage); msg != "" {
				col := p.OkInk
				if props.ActionIsError {
					col = p.Berry
				}
				design.Text(TruncateRunes(msg, 180), design.RoleCaption, p, style.TextColor(col), style.Width(style.Percent(100)), style.Wrap(true))
			}

			// Headless OAuth / Device-Code Login Challenge section
			hasChallenge := strings.TrimSpace(props.LoginURL) != "" || strings.TrimSpace(props.DeviceCode) != "" || props.ShowPasteCode
			if hasChallenge {
				design.Divider(p)
				myui.Column().
					Label("oar-lifecycle-login-"+rtID).
					Style(style.Width(style.Percent(100)), style.Gap(8)).
					Children(func() {
						design.Text(
							design.PickLocale(props.Zh, "无头登录挑战 (Headless RuntimeLogin)", "Headless OAuth / Device-Code Login"),
							design.RoleCaption, p, style.TextColor(p.Muted),
						)
						if strings.TrimSpace(props.LoginURL) != "" || strings.TrimSpace(props.DeviceCode) != "" {
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Wrap(true), style.Gap(8)).Children(func() {
								if dc := strings.TrimSpace(props.DeviceCode); dc != "" {
									myui.Row().
										Style(
											style.Height(28),
											style.PaddingX(10),
											style.Gap(6),
											style.Align(style.Center),
											style.Radius(design.DefaultRadii.MD),
											style.Background(p.Side),
											style.BorderWidth(1),
											style.BorderColor(p.Accent),
										).
										Children(func() {
											design.Icon("key", 11.5, p.Accent)
											myui.Text(dc).Style(design.FontMono(), style.FontSize(12), style.FontWeight(design.FontWeightSemibold), style.TextColor(p.Ink), style.SingleLine(true))
										})
									if props.OnCopyDeviceCode != nil {
										dcCopy := dc
										design.ActionButtonWithIcon("copy", design.PickLocale(props.Zh, "复制设备码", "Copy Code"), design.ButtonGhost, p).
											Label("oar-lifecycle-copy-code-" + rtID).
											Style(style.Height(28)).
											OnClick(func() { props.OnCopyDeviceCode(dcCopy) })
									}
								}
								if u := strings.TrimSpace(props.LoginURL); u != "" {
									if props.OnOpenLoginURL != nil {
										uCopy := u
										design.ActionButtonWithIcon("open", design.PickLocale(props.Zh, "打开授权链接", "Open Auth URL"), design.ButtonSecondary, p).
											Label("oar-lifecycle-open-auth-" + rtID).
											Style(style.Height(28)).
											OnClick(func() { props.OnOpenLoginURL(uCopy) })
									} else {
										design.Ellipsis(u, design.RoleCode, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Water))
									}
								}
							})
						}

						if props.ShowPasteCode {
							submitCode := func() {
								code := strings.TrimSpace(pasteSig.Peek())
								if code == "" || props.OnSubmitAuthCode == nil {
									return
								}
								props.OnSubmitAuthCode(code)
							}
							// Mounted directly outside myui.Dynamic so typing preserves focus/caret/IME.
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
								inp := design.TextField(
									pasteSig,
									design.PickLocale(props.Zh, "粘贴浏览器返回的授权码 (Authorization Code)...", "Paste OAuth authorization code..."),
									p,
								)
								inp.Label("oar-lifecycle-auth-input-"+rtID).
									Style(style.Grow(1), style.MinWidth(0), style.Height(29), design.FontMono(), style.FontSize(12))
								inp.OnSubmit(submitCode)
								design.ActionButton(design.PickLocale(props.Zh, "提交授权码", "Verify Code"), design.ButtonPrimary, p).
									Label("oar-lifecycle-auth-submit-"+rtID).
									Style(style.Height(29), style.NoShrink(true)).
									OnClick(submitCode)
							})
						}
					})
			}
		})
}

// RuntimeInventoryItem represents one discovered Skill, Slash Command, MCP Server, or Tool in OAR's zero-turn inventory.
type RuntimeInventoryItem struct {
	Name        string
	Description string
	Scope       string // "project" or "user"
	Badge       string // e.g. argumentHint, "stdio" / "http", or "builtin" / "mcp"
	Path        string
	Enabled     *bool
}

// RuntimeInventoryCatalog wraps one category tab in RuntimeInventoryCard.
type RuntimeInventoryCatalog struct {
	Status  string // "ok", "unsupported", "unavailable", "loading"
	View    string // "discovered", "full", "registered", "mcp-only", "context"
	Partial bool
	Reason  string
	Items   []RuntimeInventoryItem
}

// RuntimeInventoryCardProps configures OAR's 4-tab native inventory explorer (Skills, Commands, MCP, Tools).
type RuntimeInventoryCardProps struct {
	RuntimeID    string
	ActiveTabSig *myui.Signal[string]
	Skills       RuntimeInventoryCatalog
	Commands     RuntimeInventoryCatalog
	MCP          RuntimeInventoryCatalog
	Tools        RuntimeInventoryCatalog
	Zh           bool
	OnRefresh    func()
	OnSelectItem func(tab string, item RuntimeInventoryItem)
}

func inventoryCatalogForTab(props RuntimeInventoryCardProps, tab string) RuntimeInventoryCatalog {
	switch tab {
	case "commands":
		return props.Commands
	case "mcp":
		return props.MCP
	case "tools":
		return props.Tools
	default:
		return props.Skills
	}
}

// RuntimeInventoryCard renders OAR's zero-turn native Skills / Commands / MCP / Tools catalog with scope & completeness badges.
func RuntimeInventoryCard(p design.Palette, props RuntimeInventoryCardProps) {
	rtID := strings.TrimSpace(props.RuntimeID)
	if rtID == "" {
		rtID = "runtime"
	}
	tabSig := props.ActiveTabSig
	if tabSig == nil {
		tabSig = myui.NewSignal("skills")
	}

	type tabSpec struct {
		id    string
		icon  string
		label string
		count int
	}
	tabs := []tabSpec{
		{id: "skills", icon: "skill", label: design.PickLocale(props.Zh, "技能 Skills", "Skills"), count: len(props.Skills.Items)},
		{id: "commands", icon: "command", label: design.PickLocale(props.Zh, "命令 Commands", "Commands"), count: len(props.Commands.Items)},
		{id: "mcp", icon: "plug", label: "MCP", count: len(props.MCP.Items)},
		{id: "tools", icon: "terminal", label: design.PickLocale(props.Zh, "工具 Tools", "Tools"), count: len(props.Tools.Items)},
	}

	myui.Column().
		Label("oar-inventory-card-"+rtID).
		Style(
			style.Width(style.Percent(100)),
			style.Radius(design.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Dynamic(func() {
				activeTab := tabSig.Get()
				if activeTab == "" {
					activeTab = "skills"
				}
				cat := inventoryCatalogForTab(props, activeTab)

				// Top header with 4 tabs + View completeness pill + Refresh button
				myui.Row().
					Style(
						style.Width(style.Percent(100)),
						style.Padding(9, 12, 9, 12),
						style.Gap(6),
						style.Align(style.Center),
						style.Wrap(true),
						style.Background(p.Side),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).
					Children(func() {
						for _, tb := range tabs {
							tCopy := tb
							isActive := tCopy.id == activeTab
							bg, border, fg := style.Transparent, style.Transparent, p.Muted
							if isActive {
								bg, border, fg = p.Elevated, p.Line, p.Ink
							}
							myui.ButtonBase().
								Label(fmt.Sprintf("oar-inventory-tab-%s-%s", rtID, tCopy.id)).
								AccessSelected(isActive).
								Style(
									style.Direction(style.Horizontal),
									style.Height(26),
									style.PaddingX(9),
									style.Gap(5),
									style.Align(style.Center),
									style.Radius(design.DefaultRadii.MD),
									style.Background(bg),
									style.BorderWidth(1),
									style.BorderColor(border),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() { tabSig.Set(tCopy.id) }).
								Children(func() {
									design.Icon(tCopy.icon, 11.5, fg)
									design.Text(tCopy.label, design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
									myui.Textf("%d", tCopy.count).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
								})
						}

						myui.Box().Style(style.Grow(1))
						if v := strings.TrimSpace(cat.View); v != "" {
							tone := design.TagToneNeutral
							if v == "full" || v == "discovered" {
								tone = design.TagToneOk
							}
							design.Tag(v, tone, p)
						}
						if cat.Partial {
							design.Tag(design.PickLocale(props.Zh, "部分读取", "partial"), design.TagToneWarn, p)
						}
						if props.OnRefresh != nil {
							design.CompactIconButton("refresh", design.PickLocale(props.Zh, "重新扫描资产", "Rescan inventory"), design.CompactToneDefault, p).
								Label("oar-inventory-refresh-" + rtID).
								OnClick(props.OnRefresh)
						}
					})

				// Tab body
				switch cat.Status {
				case "loading":
					myui.Box().Style(style.Padding(16)).Children(func() {
						design.Text(design.PickLocale(props.Zh, "正在扫描本地资产目录...", "Scanning native runtime inventory..."), design.RoleMuted, p)
					})
					return
				case "unsupported", "unavailable":
					msg := strings.TrimSpace(cat.Reason)
					if msg == "" {
						msg = design.PickLocale(props.Zh, "该引擎暂不暴露独立静态目录扫描", "This runtime does not expose static zero-turn discovery for this category")
					}
					myui.Row().Style(style.Width(style.Percent(100)), style.Padding(14, 16, 14, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
						design.Icon("info", 13, p.Faint)
						design.Text(TruncateRunes(msg, 220), design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.Wrap(true))
					})
					return
				}

				if len(cat.Items) == 0 {
					myui.Box().Style(style.Padding(14, 16, 14, 16)).Children(func() {
						design.Text(design.PickLocale(props.Zh, "未在项目或用户目录发现条目", "No entries discovered in project or user scope"), design.RoleMuted, p)
					})
					return
				}

				limit := min(len(cat.Items), 12)
				for idx := range limit {
					it := cat.Items[idx]
					if idx > 0 {
						design.Divider(p)
					}
					row := myui.Row().
						Label(fmt.Sprintf("oar-inventory-item-%s-%s-%d", rtID, activeTab, idx)).
						Style(
							style.Width(style.Percent(100)),
							style.Padding(9, 14, 9, 14),
							style.Gap(8),
							style.Align(style.Center),
						)
					if props.OnSelectItem != nil {
						tabCopy, itemCopy := activeTab, it
						row.Style(style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
							OnClick(func() { props.OnSelectItem(tabCopy, itemCopy) })
					}
					row.Children(func() {
						if it.Enabled != nil {
							dotCol := p.Leaf
							if !*it.Enabled {
								dotCol = p.Faint
							}
							design.StatusDot(6, dotCol)
						}
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
								name := it.Name
								if activeTab == "commands" && !strings.HasPrefix(name, "/") {
									name = "/" + name
								}
								design.Ellipsis(name, design.RoleCode, p, style.FontWeight(design.FontWeightSemibold), style.MinWidth(0))
								if b := strings.TrimSpace(it.Badge); b != "" {
									design.Tag(TruncateRunes(b, 20), design.TagToneNeutral, p)
								}
								if sc := strings.TrimSpace(it.Scope); sc != "" {
									scTone := design.TagToneNeutral
									if sc == "project" {
										scTone = design.TagToneInfo
									}
									design.Tag(sc, scTone, p)
								}
							})
							sub := strings.TrimSpace(it.Description)
							if sub == "" {
								sub = strings.TrimSpace(it.Path)
							}
							if sub != "" {
								design.Ellipsis(sub, design.RoleCaption, p, style.TextColor(p.Muted), style.Width(style.Percent(100)))
							}
						})
					})
				}
				if len(cat.Items) > limit {
					design.Divider(p)
					myui.Box().Style(style.Padding(8, 14, 8, 14)).Children(func() {
						myui.Textf(design.PickLocale(props.Zh, "其余 %d 项已折叠", "+%d more entries"), len(cat.Items)-limit).
							Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Muted))
					})
				}
			})
		})
}

// SubagentReportReceiptProps configures the feed receipt card rendered for a strongly-typed
// `subagent/report` session event produced by an OAR Crew subagent.
type SubagentReportReceiptProps struct {
	Seq      int64
	Report   sessionmodel.SubagentReport
	Expanded bool
	Zh       bool
	OnToggle func()
}

// SubagentReportReceipt renders a calm left-aligned subagent turn handoff receipt card.
func SubagentReportReceipt(p design.Palette, props SubagentReportReceiptProps) myui.Element {
	rep := props.Report
	title := strings.TrimSpace(rep.Name)
	if title == "" {
		title = rep.MemberID
	} else if rep.MemberID != "" && rep.MemberID != title {
		title = fmt.Sprintf("%s (%s)", title, rep.MemberID)
	}
	outcomeTone := design.TagToneOk
	outcomeLbl := design.PickLocale(props.Zh, "已完成", "completed")
	switch rep.Outcome {
	case sessionmodel.SubagentOutcomeFailed:
		outcomeTone = design.TagToneBad
		outcomeLbl = design.PickLocale(props.Zh, "失败", "failed")
	case sessionmodel.SubagentOutcomeAborted:
		outcomeTone = design.TagToneNeutral
		outcomeLbl = design.PickLocale(props.Zh, "已中断", "aborted")
	}
	body := strings.TrimSpace(rep.Body)
	if body == "" && rep.Reason != nil {
		body = strings.TrimSpace(*rep.Reason)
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
						design.EngineLogo(rep.Runtime, 15, p)
						badgeText := design.PickLocale(props.Zh, "队友交卷回执", "Subagent report")
						design.Text(badgeText+" · "+title, design.RoleBody, p, style.FontWeight(design.FontWeightMedium), style.SingleLine(true))
						if rep.Runtime != "" {
							design.Tag(rep.Runtime, design.TagToneNeutral, p)
						}
						if rep.Turn > 0 {
							design.Tag(fmt.Sprintf("Turn %d", rep.Turn), design.TagToneNeutral, p)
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
