package chat

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

var (
	promptCardBaseStyle = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(12),
		style.Gap(8),
		style.Radius(10),
		style.BorderWidth(1),
	)
	promptOptionBtnBaseStyle = style.Of(
		style.Direction(style.Vertical),
		style.Width(style.Percent(100)),
		style.Padding(8, 10, 8, 10),
		style.Gap(3),
		style.Radius(7),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
	)
	promptDetailBoxBaseStyle = style.Of(
		style.Width(style.Percent(100)),
		style.Padding(8),
		style.Radius(6),
		style.BorderWidth(1),
	)
	promptKeycapBaseStyle = style.Of(
		style.Padding(1, 5, 1, 5),
		style.Radius(4),
		style.BorderWidth(1),
		style.NoShrink(true),
	)
)

// PromptDockProps configures the docked Plan, Permission, and Ask-User Interaction area above Composer.
type PromptDockProps struct {
	Runtime               string
	Prompts               []PendingPrompt
	NonPlanPermCount      int
	SafePermCount         int
	ActiveIndex           int
	OptimisticNotices     []OptimisticPermNotice
	Zh                    bool
	OnSetActiveIndex      func(int)
	OnAllowSafeBatch      func()
	OnDenyAllBatch        func()
	PromptInputSignal     func(key PromptSignalKey) *myui.Signal[string]
	PromptError           func(requestID string) string
	IsDetailExpanded      func(requestID string) bool
	IsDetailCopied        func(requestID string) bool
	OnToggleDetailExpand  func(requestID string)
	OnCopyDetail          func(requestID, detail string)
	OnRespondPermission   func(req PermissionPrompt, decision PermissionDecision, reason string) bool
	OnRespondPlan         func(req PermissionPrompt, approve bool, revision string) bool
	InteractionChoices      func(requestID string) map[string]bool
	OnToggleOption          func(req InteractionPrompt, optionID string)
	OnSubmitInteraction     func(req InteractionPrompt, picked map[string]bool) bool
	OnSubmitQuestionAnswers func(req InteractionPrompt, answers map[string]PromptItemAnswer) bool
	OnCancelInteraction     func(req InteractionPrompt) bool
	RenderPlanMarkdown    func(requestID, markdown string)
	RegisterPermShortcuts bool
}

// OptimisticPermStrip renders transient permission-resolution rows while the server settles.
func OptimisticPermStrip(p design.Palette, items []OptimisticPermNotice, zh bool) {
	for _, it := range items {
		icon, col := "ticked", p.OkInk
		lbl := design.PickLocale(zh, "已允许 · 等待执行", "Allowed · waiting to execute")
		switch it.Decision {
		case PermissionAllowAlways:
			lbl = design.PickLocale(zh, "已总是允许 · 等待执行", "Always allowed · waiting to execute")
		case PermissionDeny:
			icon, col = "cross", p.WarnInk
			lbl = design.PickLocale(zh, "已拒绝 · 等待继续", "Denied · waiting to continue")
		}
		if it.Tool != "" {
			lbl += " · " + it.Tool
		}
		myui.Row().
			Label("chat-perm-optimistic-"+it.RequestID).
			Style(style.Width(style.Percent(100)), style.Padding(5, 10, 5, 10), style.Gap(6), style.Align(style.Center), style.Radius(7), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
			Children(func() {
				design.Icon(icon, 12, col)
				design.Text(lbl, design.RoleMuted, p, style.SingleLine(true))
			})
	}
}

// PromptDock renders pending Plan, Permission, and Ask-User cards with a 1/N pager and keyboard shortcuts.
func PromptDock(p design.Palette, props PromptDockProps) {
	if len(props.Prompts) == 0 {
		if len(props.OptimisticNotices) == 0 {
			return
		}
		myui.Column().
			Style(style.NoShrink(true), style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(2, 12, 2, 12)).
			Children(func() {
				myui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(800), style.Gap(4)).Children(func() {
					OptimisticPermStrip(p, props.OptimisticNotices, props.Zh)
				})
			})
		return
	}
	idx := max(0, min(props.ActiveIndex, len(props.Prompts)-1))
	active := props.Prompts[idx]

	myui.Column().
		Label("chat-prompt-dock").
		Style(style.NoShrink(true), style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(6, 12, 2, 12)).
		Children(func() {
			myui.Column().
				Style(style.Width(style.Percent(100)), style.MaxWidth(800), style.Gap(6)).
				Children(func() {
					OptimisticPermStrip(p, props.OptimisticNotices, props.Zh)
					if len(props.Prompts) > 1 || props.NonPlanPermCount > 1 {
						myui.Row().
							Label("chat-permission-batch").
							Style(style.Width(style.Percent(100)), style.Padding(6, 10, 6, 10), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(8), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
							Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
									design.Icon("lock", 12, p.WarnInk)
									if len(props.Prompts) > 1 {
										pagerLabel := design.PickLocale(props.Zh, fmt.Sprintf("待处理 %d / %d", idx+1, len(props.Prompts)), fmt.Sprintf("Pending %d / %d", idx+1, len(props.Prompts)))
										design.Text(pagerLabel, design.RoleMuted, p, style.TextColor(p.Ink), style.SingleLine(true))
										design.CompactIconButton("previous", "Previous", design.CompactToneDefault, p).
											Label("chat-prompt-prev").
											OnClick(func() {
												if props.OnSetActiveIndex != nil {
													props.OnSetActiveIndex((idx - 1 + len(props.Prompts)) % len(props.Prompts))
												}
											})
										design.CompactIconButton("next", "Next", design.CompactToneDefault, p).
											Label("chat-prompt-next").
											OnClick(func() {
												if props.OnSetActiveIndex != nil {
													props.OnSetActiveIndex((idx + 1) % len(props.Prompts))
												}
											})
									} else {
										myui.Textf("%s (%d)", locales.ChatPendingPermissions(), props.NonPlanPermCount).Style(design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink))
									}
								})
								if props.NonPlanPermCount > 1 {
									myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
										if props.SafePermCount > 0 && props.OnAllowSafeBatch != nil {
											design.ActionButton(fmt.Sprintf("%s (%d)", locales.ChatAllowSafe(), props.SafePermCount), design.ButtonPrimary, p).
												Label("chat-permission-allow-safe").
												Style(style.Height(24), style.PaddingX(8)).
												OnClick(props.OnAllowSafeBatch)
										}
										if props.OnDenyAllBatch != nil {
											design.ActionButton(locales.ChatDenyAll(), design.ButtonGhost, p).
												Label("chat-permission-deny-all").
												Style(style.Height(24), style.PaddingX(8)).
												OnClick(props.OnDenyAllBatch)
										}
									})
								}
							})
					}

					myui.Box().
						Label("chat-prompt-active-host").
						Focusable().
						Style(style.Width(style.Percent(100))).
						OnKey(func(ev myui.KeyEvent) bool {
							return handlePromptDockKey(ev, idx, active, props)
						}).
						Children(func() {
							if active.IsPlan() {
								PlanCard(p, *active.Permission, props)
							} else if active.Permission != nil {
								req := *active.Permission
								if props.RegisterPermShortcuts && props.OnRespondPermission != nil {
									myui.Shortcut(0, myui.KeyY, func() { props.OnRespondPermission(req, PermissionAllowOnce, "") })
									myui.Shortcut(0, myui.KeyA, func() { props.OnRespondPermission(req, PermissionAllowAlways, "") })
									myui.Shortcut(0, myui.KeyN, func() {
										reason := ""
										if props.PromptInputSignal != nil {
											reason = strings.TrimSpace(props.PromptInputSignal(PromptSignalKey{Kind: PromptSigPermDeny, RequestID: req.RequestID}).Peek())
										}
										props.OnRespondPermission(req, PermissionDeny, reason)
									})
								}
								PermissionCard(p, req, props)
							} else if active.Interaction != nil {
								InteractionCard(p, *active.Interaction, props)
							}
						})
				})
		})
}

func handlePromptDockKey(ev myui.KeyEvent, idx int, active PendingPrompt, props PromptDockProps) bool {
	if ev.Mods&(myui.Cmd|myui.Ctrl|myui.Alt) != 0 {
		return false
	}
	if len(props.Prompts) > 1 && props.OnSetActiveIndex != nil {
		if ev.Key == myui.KeyLeft {
			props.OnSetActiveIndex((idx - 1 + len(props.Prompts)) % len(props.Prompts))
			return true
		}
		if ev.Key == myui.KeyRight {
			props.OnSetActiveIndex((idx + 1) % len(props.Prompts))
			return true
		}
	}
	if active.Interaction != nil {
		req := *active.Interaction
		if optIdx, ok := keyDigitIndex(ev.Key); ok && optIdx < len(req.Options) && props.OnToggleOption != nil {
			props.OnToggleOption(req, req.Options[optIdx].ID)
			return true
		}
		if ev.Key == myui.KeyEnter && props.OnSubmitInteraction != nil {
			picked := map[string]bool{}
			if props.InteractionChoices != nil {
				for k, v := range props.InteractionChoices(req.RequestID) {
					if v {
						picked[k] = true
					}
				}
			}
			if len(picked) == 0 && !req.MultiSelect && len(req.Options) > 0 {
				picked[req.Options[0].ID] = true
			}
			return props.OnSubmitInteraction(req, picked)
		}
		if ev.Key == myui.KeyEscape && props.OnCancelInteraction != nil {
			return props.OnCancelInteraction(req)
		}
		return false
	}
	if active.Permission != nil && props.OnRespondPermission != nil {
		req := *active.Permission
		if ev.Key == myui.KeyEnter || (!active.IsPlan() && ev.Key == myui.KeyY) {
			if active.IsPlan() && props.OnRespondPlan != nil {
				return props.OnRespondPlan(req, true, "")
			}
			return props.OnRespondPermission(req, PermissionAllowOnce, "")
		}
		if !active.IsPlan() && ev.Key == myui.KeyA {
			return props.OnRespondPermission(req, PermissionAllowAlways, "")
		}
		if ev.Key == myui.KeyEscape || (!active.IsPlan() && ev.Key == myui.KeyN) {
			reason := ""
			if props.PromptInputSignal != nil {
				kind := PromptSigPermDeny
				if active.IsPlan() {
					kind = PromptSigPlan
				}
				reason = strings.TrimSpace(props.PromptInputSignal(PromptSignalKey{Kind: kind, RequestID: req.RequestID}).Peek())
			}
			if active.IsPlan() && props.OnRespondPlan != nil {
				return props.OnRespondPlan(req, false, reason)
			}
			return props.OnRespondPermission(req, PermissionDeny, reason)
		}
	}
	return false
}

// PlanReviewCardProps configures the pre-execution PlanReviewCard (both inside PromptDock and standalone).
type PlanReviewCardProps struct {
	RequestID          string
	Title              string
	Summary            string
	Plan               string
	Steps              []PlanStep
	Approved           bool
	Error              string
	RevisionSig        *myui.Signal[string]
	ApproveLabel       string
	ReviseLabel        string
	Zh                 bool
	RenderPlanMarkdown func(requestID, markdown string)
	OnApprove          func() bool
	OnRevise           func(revision string) bool
}

// PlanReviewCard renders a pre-execution plan review card with rendered markdown or vertical-spine
// steps, inline revision input, keyboard hints, and Approve & Execute / Revise actions.
// Preserves labels: chat-plan-*, chat-plan-body-*, chat-plan-words-*, chat-plan-keep-*, chat-plan-approve-*.
func PlanReviewCard(p design.Palette, props PlanReviewCardProps) {
	reqID := props.RequestID
	if reqID == "" {
		reqID = "standalone"
	}
	planSig := props.RevisionSig
	if planSig == nil {
		planSig = myui.NewSignal("")
	}
	title := props.Title
	if title == "" {
		title = locales.ChatProposedPlan()
	}
	approveLbl := props.ApproveLabel
	if approveLbl == "" {
		approveLbl = locales.ChatApprovePlan()
	}
	reviseLbl := props.ReviseLabel
	if reviseLbl == "" {
		reviseLbl = locales.ChatKeepPlanning()
	}
	keepPlanning := func() {
		words := strings.TrimSpace(planSig.Get())
		if props.OnRevise != nil && props.OnRevise(words) {
			planSig.Set("")
		}
	}
	borderCol, tagTone := p.Wheat, design.TagToneWait
	if props.Approved {
		borderCol, tagTone = p.Leaf, design.TagToneOk
	}

	myui.Column().
		Label("chat-plan-"+reqID).
		BaseStyle(promptCardBaseStyle, style.Gap(10), style.Background(p.Elevated), style.BorderColor(borderCol), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float})).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
				design.TagWithIcon("log", title, tagTone, p)
				if props.Summary != "" {
					design.Text(props.Summary, design.RoleMuted, p, style.Grow(1), style.MinWidth(0))
				} else {
					agentSpacer()
				}
				if props.Approved {
					design.TagWithIcon("check", design.PickLocale(props.Zh, "已批准", "Approved"), design.TagToneOk, p)
				} else if len(props.Steps) > 0 {
					agentCaption(fmt.Sprintf("%d %s", len(props.Steps), design.PickLocale(props.Zh, "步", "steps")), p.Muted)
				}
			})
			if props.Plan != "" || props.RenderPlanMarkdown != nil || len(props.Steps) > 0 {
				design.ScrollContainer(p, func() {
					if props.RenderPlanMarkdown != nil && props.Plan != "" {
						props.RenderPlanMarkdown(reqID, props.Plan)
					} else if len(props.Steps) > 0 {
						myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
							for i, st := range props.Steps {
								agentFlowPlanRow(i, st, i == len(props.Steps)-1, p)
							}
						})
					} else {
						design.Text(props.Plan, design.RoleBody, p, style.LineHeight(1.5)).Selectable()
					}
				}).Label("chat-plan-body-"+reqID).Style(style.Grow(0), style.Width(style.Percent(100)), style.MaxHeight(260), style.Padding(4, 4, 4, 4))
			}
			if props.Error != "" {
				renderPromptError(p, props.Error)
			}
			if !props.Approved {
				myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
					inp := design.TextField(planSig, locales.ChatAskForRevisions(), p)
					inp.Label("chat-plan-words-" + reqID).Style(style.Grow(1))
					inp.OnSubmit(keepPlanning)
					design.ActionButton(reviseLbl, design.ButtonSecondary, p).
						Label("chat-plan-keep-" + reqID).
						OnClick(keepPlanning)
					design.ActionButtonWithIcon("play", approveLbl, design.ButtonPrimary, p).
						Label("chat-plan-approve-" + reqID).
						OnClick(func() {
							if props.OnApprove != nil {
								props.OnApprove()
							}
						})
				})
				hint := design.PickLocale(props.Zh, "Enter 批准方案 · Esc 继续修改", "Enter Approve · Esc Revise")
				design.Text(hint, design.RoleCaption, p)
			}
		})
}

// PlanCard renders an interactive plan-mode proposal card inside PromptDock by forwarding to PlanReviewCard.
func PlanCard(p design.Palette, req PermissionPrompt, props PromptDockProps) {
	var planSig *myui.Signal[string]
	if props.PromptInputSignal != nil {
		planSig = props.PromptInputSignal(PromptSignalKey{Kind: PromptSigPlan, RequestID: req.RequestID})
	}
	errText := ""
	if props.PromptError != nil {
		errText = props.PromptError(req.RequestID)
	}
	PlanReviewCard(p, PlanReviewCardProps{
		RequestID:          req.RequestID,
		Summary:            req.Summary,
		Plan:               req.Plan,
		Error:              errText,
		RevisionSig:        planSig,
		Zh:                 props.Zh,
		RenderPlanMarkdown: props.RenderPlanMarkdown,
		OnApprove: func() bool {
			if props.OnRespondPlan != nil {
				return props.OnRespondPlan(req, true, "")
			}
			return false
		},
		OnRevise: func(revision string) bool {
			if props.OnRespondPlan != nil {
				return props.OnRespondPlan(req, false, revision)
			}
			return false
		},
	})
}

// ToolApprovalCardProps configures the risk-graded ToolApprovalCard (both inside PromptDock and standalone).
type ToolApprovalCardProps struct {
	Runtime        string
	RequestID      string
	Tool           string
	Summary        string
	Input          string
	FallbackText   string
	Risk           RiskLevel
	Reason         string
	Error          string
	DetailExpanded bool
	DetailCopied   bool
	DenyReasonSig  *myui.Signal[string]
	Zh             bool
	OnToggleExpand func()
	OnCopyDetail   func(detail string)
	OnRespond      func(decision PermissionDecision, reason string) bool
}

// ToolApprovalCard renders a risk-graded tool authorization card (Low / Medium / High risk)
// with danger-tinted border on high-risk commands, monospace command/scope block, optional
// deny-reason input, and Allow Once (Y) / Always Allow (A) / Deny (N) actions.
// Preserves labels: chat-permission-*, chat-perm-*.
func ToolApprovalCard(p design.Palette, props ToolApprovalCardProps) {
	reqID := props.RequestID
	if reqID == "" {
		reqID = "standalone"
	}
	risk := props.Risk
	if risk == "" {
		switch ClassifyPermissionRisk(props.Tool, props.Summary, props.Input) {
		case "high":
			risk = RiskHigh
		case "low":
			risk = RiskLow
		default:
			risk = RiskMedium
		}
	}
	cardBg, borderCol, riskTone, riskIcon, riskLabel := p.Elevated, p.Wheat, design.TagToneWait, "lock", design.PickLocale(props.Zh, "中风险 · "+locales.ChatPermission(), "Medium risk")
	switch risk {
	case RiskLow:
		cardBg, borderCol, riskTone, riskIcon, riskLabel = p.Elevated, p.LineStrong, design.TagToneOk, "check", design.PickLocale(props.Zh, "低风险", "Low risk")
	case RiskHigh:
		cardBg, borderCol, riskTone, riskIcon, riskLabel = p.BadSoft, p.Berry, design.TagToneBad, "warn", locales.ChatHighRisk()
	}

	detail := firstNonEmpty(props.Input, props.FallbackText)
	denySig := props.DenyReasonSig
	if denySig == nil {
		denySig = myui.NewSignal("")
	}
	isLongDetail := len([]rune(detail)) > 320 || strings.Count(detail, "\n") >= 6
	shownDetail := detail
	if isLongDetail && !props.DetailExpanded {
		shownDetail = design.TruncateRunes(detail, 320)
	}
	scopeText := FormatPermissionScope(props.Tool, props.Summary, props.Input)
	denyWithReason := func() {
		reason := strings.TrimSpace(denySig.Get())
		if props.OnRespond != nil && props.OnRespond(PermissionDeny, reason) {
			denySig.Set("")
		}
	}
	allowTone := design.ButtonPrimary
	if risk == RiskHigh {
		allowTone = design.ButtonDanger
	}

	myui.Column().
		Label("chat-permission-"+reqID).
		BaseStyle(promptCardBaseStyle, style.Background(cardBg), style.BorderColor(borderCol), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float})).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
				design.TagWithIcon(riskIcon, riskLabel, riskTone, p)
				design.Text(scopeText, design.RoleCode, p, style.Grow(1), style.MinWidth(0))
				if detail != "" && props.OnCopyDetail != nil {
					copyIcon := "copy"
					if props.DetailCopied {
						copyIcon = "check"
					}
					design.CompactIconButton(copyIcon, locales.ChatCopy(), design.CompactToneDefault, p).
						Label("chat-perm-copy-" + reqID).
						OnClick(func() { props.OnCopyDetail(detail) })
				}
			})
			if props.Reason != "" {
				reasonCol := p.Muted
				if risk == RiskHigh {
					reasonCol = p.Berry
				} else if risk == RiskMedium {
					reasonCol = p.WarnInk
				}
				design.Text(props.Reason, design.RoleCaption, p, style.TextColor(reasonCol))
			}
			if detail != "" {
				renderDetail := func() {
					design.Text(shownDetail, design.RoleCode, p, style.FixedLineHeight(16.5)).Selectable()
					if isLongDetail && props.OnToggleExpand != nil {
						toggleLbl := design.PickLocale(props.Zh, "展开完整命令", "Show full command")
						if props.DetailExpanded {
							toggleLbl = design.PickLocale(props.Zh, "收起", "Collapse")
						}
						myui.ButtonBase().
							Label("chat-perm-expand-"+reqID).
							Style(style.Padding(3, 6, 2, 0), style.Cursor(style.CursorPointer), style.Align(style.Start)).
							OnClick(props.OnToggleExpand).
							Children(func() {
								design.Text(toggleLbl, design.RoleCaption, p, style.TextColor(p.Accent))
							})
					}
				}
				if props.DetailExpanded {
					design.ScrollContainer(p, renderDetail).Style(promptDetailBoxBaseStyle, style.Grow(0), style.MaxHeight(220), style.Background(p.Side), style.BorderColor(p.Line))
				} else {
					myui.Column().Style(promptDetailBoxBaseStyle, style.Background(p.Side), style.BorderColor(p.Line)).Children(renderDetail)
				}
			}
			if props.Error != "" {
				renderPromptError(p, props.Error)
			}
			runtime := strings.TrimSpace(props.Runtime)
			if runtime == "" {
				runtime = locales.ChatAgent()
			}
			hint := fmt.Sprintf(locales.ChatPermissionAgentScope(), runtime, props.Tool)
			switch strings.ToLower(runtime) {
			case "codex":
				hint = fmt.Sprintf(locales.ChatPermissionSessionScope(), props.Tool)
			case "pi":
				hint = fmt.Sprintf(locales.ChatPermissionOnceScope(), props.Tool)
			}
			design.Text(hint, design.RoleCaption, p, style.Width(style.Percent(100)), style.TextColor(p.Muted)).Label("chat-perm-scope-" + reqID)
			myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				design.ActionButton(locales.ChatAllowOnce(), allowTone, p).
					Label("chat-perm-allow-once-" + reqID).
					OnClick(func() {
						if props.OnRespond != nil {
							props.OnRespond(PermissionAllowOnce, "")
						}
					})
				renderKeycapPill(p, "Y")
				design.ActionButton(locales.ChatAllowAlways(), design.ButtonSecondary, p).
					Label("chat-perm-allow-always-" + reqID).
					OnClick(func() {
						if props.OnRespond != nil {
							props.OnRespond(PermissionAllowAlways, "")
						}
					})
				renderKeycapPill(p, "A")
				design.ActionButton(locales.ChatDeny(), design.ButtonDanger, p).
					Label("chat-perm-deny-" + reqID).
					OnClick(denyWithReason)
				renderKeycapPill(p, "N")
				denyInp := design.TextField(denySig, design.PickLocale(props.Zh, "拒绝时可附原因（可选）...", "Optional reason if denying..."), p)
				denyInp.Label("chat-perm-deny-reason-"+reqID).Style(style.Grow(1), style.MinWidth(100))
				denyInp.OnSubmit(denyWithReason)
			})
			design.Text(design.PickLocale(props.Zh, "Y 本次允许 · A 总是允许 · N/Esc 拒绝", "Y Allow once · A Allow always · N/Esc Deny"), design.RoleCaption, p)
		})
}

// PermissionCard renders an interactive tool permission approval card inside PromptDock by forwarding to ToolApprovalCard.
func PermissionCard(p design.Palette, req PermissionPrompt, props PromptDockProps) {
	var denySig *myui.Signal[string]
	if props.PromptInputSignal != nil {
		denySig = props.PromptInputSignal(PromptSignalKey{Kind: PromptSigPermDeny, RequestID: req.RequestID})
	}
	errText := ""
	if props.PromptError != nil {
		errText = props.PromptError(req.RequestID)
	}
	var onToggle func()
	if props.OnToggleDetailExpand != nil {
		onToggle = func() { props.OnToggleDetailExpand(req.RequestID) }
	}
	var onCopy func(string)
	if props.OnCopyDetail != nil {
		onCopy = func(detail string) { props.OnCopyDetail(req.RequestID, detail) }
	}
	ToolApprovalCard(p, ToolApprovalCardProps{
		Runtime:        props.Runtime,
		RequestID:      req.RequestID,
		Tool:           req.Tool,
		Summary:        req.Summary,
		Input:          req.Input,
		FallbackText:   req.FallbackText,
		Error:          errText,
		DetailExpanded: props.IsDetailExpanded != nil && props.IsDetailExpanded(req.RequestID),
		DetailCopied:   props.IsDetailCopied != nil && props.IsDetailCopied(req.RequestID),
		DenyReasonSig:  denySig,
		Zh:             props.Zh,
		OnToggleExpand: onToggle,
		OnCopyDetail:   onCopy,
		OnRespond: func(decision PermissionDecision, reason string) bool {
			if props.OnRespondPermission != nil {
				return props.OnRespondPermission(req, decision, reason)
			}
			return false
		},
	})
}

// InteractionCard renders an OAR multi-question, secret-aware UserQuestionCard inside PromptDock.
func InteractionCard(p design.Palette, req InteractionPrompt, props PromptDockProps) {
	var replySig *myui.Signal[string]
	var itemSigFn func(questionID string) *myui.Signal[string]
	if props.PromptInputSignal != nil {
		replySig = props.PromptInputSignal(PromptSignalKey{Kind: PromptSigInteraction, RequestID: req.RequestID})
		itemSigFn = func(questionID string) *myui.Signal[string] {
			return props.PromptInputSignal(PromptSignalKey{
				Kind:       PromptSigInteractionQuestion,
				RequestID:  req.RequestID,
				QuestionID: questionID,
			})
		}
	}
	var rawChoices map[string]bool
	if props.InteractionChoices != nil {
		rawChoices = props.InteractionChoices(req.RequestID)
	}
	errText := ""
	if props.PromptError != nil {
		errText = props.PromptError(req.RequestID)
	}
	var submitAnswers func(map[string]PromptItemAnswer) bool
	if props.OnSubmitQuestionAnswers != nil {
		submitAnswers = func(answers map[string]PromptItemAnswer) bool {
			return props.OnSubmitQuestionAnswers(req, answers)
		}
	}
	UserQuestionCard(p, UserQuestionCardProps{
		RequestID:       req.RequestID,
		Header:          req.Header,
		Question:        req.Question,
		MultiSelect:     req.MultiSelect,
		AllowCustom:     req.AllowCustom,
		Secret:          req.Secret,
		Options:         req.Options,
		Questions:       req.Questions,
		Picked:          rawChoices,
		CustomInputSig:  replySig,
		ItemInputSignal: itemSigFn,
		Error:           errText,
		Zh:              props.Zh,
		OnToggleOption: func(optionID string) {
			if props.OnToggleOption != nil {
				props.OnToggleOption(req, optionID)
			}
		},
		OnSubmit: func(picked map[string]bool, _ string) bool {
			if props.OnSubmitInteraction != nil {
				return props.OnSubmitInteraction(req, picked)
			}
			return false
		},
		OnSubmitAnswers: submitAnswers,
		OnDecline: func() bool {
			if props.OnCancelInteraction != nil {
				return props.OnCancelInteraction(req)
			}
			return false
		},
	})
}

func renderPromptError(p design.Palette, msg string) {
	myui.Row().
		Style(style.Width(style.Percent(100)), style.Padding(6, 8, 6, 8), style.Gap(6), style.Align(style.Center), style.Radius(6), style.Background(p.BadSoft), style.BorderWidth(1), style.BorderColor(p.Berry)).
		Children(func() {
			design.Icon("warn", 12, p.Berry)
			design.Text(design.TruncateRunes(msg, 180), design.RoleMuted, p, style.TextColor(p.Berry), style.Grow(1), style.MinWidth(0))
		})
}

func renderKeycapPill(p design.Palette, keyText string) {
	myui.Box().
		BaseStyle(promptKeycapBaseStyle, style.Background(p.Side), style.BorderColor(p.LineStrong)).
		Children(func() {
			myui.Text(keyText).Style(design.FontMono(), style.FontSize(10), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Muted), style.SingleLine(true))
		})
}

func keyDigitIndex(k myui.Key) (int, bool) {
	switch k {
	case myui.Key1:
		return 0, true
	case myui.Key2:
		return 1, true
	case myui.Key3:
		return 2, true
	case myui.Key4:
		return 3, true
	case myui.Key5:
		return 4, true
	case myui.Key6:
		return 5, true
	case myui.Key7:
		return 6, true
	case myui.Key8:
		return 7, true
	case myui.Key9:
		return 8, true
	default:
		return -1, false
	}
}
