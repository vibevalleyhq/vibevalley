package chat

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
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

// ContextCategoryItem represents one category slice in OAR's ReadContextBreakdown.
type ContextCategoryItem struct {
	ID     string
	Label  string
	Tokens int64
}

// AgentUsageSlice summarizes per-agent token & cost attribution from OAR's FoldSessionUsage.
type AgentUsageSlice struct {
	AgentName    string
	Runtime      string
	InputTokens  int64
	CachedTokens int64
	OutputTokens int64
	CostMicros   int64
	Unattributed bool
}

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
						Label("oar-context-compact-" + id).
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

// CrewMemberItem describes one subagent node in OAR's heterogeneous Crew / SessionGraph.
type CrewMemberItem struct {
	ID          string
	Name        string
	Role        string
	Runtime     string
	Model       string
	Attribution string // "nested", "attributed", "opaque", "none"
	Status      string // "running", "queued", "completed", "failed", "cancelled"
	Depth       int
	Tokens      int64
	DurationMs  int64
	Summary     string
}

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
}

func crewAttributionBadge(tier string) (string, design.TagTone) {
	switch strings.ToLower(strings.TrimSpace(tier)) {
	case "nested":
		return "nested", design.TagToneOk
	case "attributed":
		return "attributed", design.TagToneInfo
	case "opaque":
		return "opaque", design.TagToneNeutral
	default:
		return "root", design.TagToneNeutral
	}
}

func crewStatusVisual(p design.Palette, status string, zh bool) (dot style.Color, label string) {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "running", "working":
		return p.Water, design.PickLocale(zh, "运行中", "running")
	case "queued", "pending":
		return p.Wheat, design.PickLocale(zh, "排队中", "queued")
	case "completed", "done":
		return p.Leaf, design.PickLocale(zh, "已完成", "done")
	case "failed", "error":
		return p.Berry, design.PickLocale(zh, "失败", "failed")
	case "cancelled", "stopped":
		return p.Faint, design.PickLocale(zh, "已停止", "stopped")
	default:
		return p.Muted, status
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
		switch strings.ToLower(m.Status) {
		case "running", "working":
			runningCount++
		case "completed", "done":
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
					isRunning := strings.EqualFold(m.Status, "running") || strings.EqualFold(m.Status, "working")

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

								if isRunning && props.OnSteer != nil {
									design.CompactIconButton("send", design.PickLocale(props.Zh, "追加引导 (Steer)", "Steer subagent"), design.CompactToneDefault, p).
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
									if strings.TrimSpace(m.Model) != "" || m.DurationMs > 0 {
										meta := strings.TrimSpace(m.Model)
										if m.DurationMs > 0 {
											dur := fmt.Sprintf("%.1fs", float64(m.DurationMs)/1000.0)
											if meta != "" {
												meta += " · " + dur
											} else {
												meta = dur
											}
										}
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
