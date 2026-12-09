package chat

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// PromptDockProps configures the docked Plan, Permission, and Ask-User Interaction area above Composer.
type PromptDockProps struct {
	Prompts               []PendingPrompt
	NonPlanPermCount      int
	SafePermCount         int
	ActiveIndex           int
	OptimisticNotices     []OptimisticPermNotice
	Zh                    bool
	OnSetActiveIndex      func(int)
	OnAllowSafeBatch      func()
	OnDenyAllBatch        func()
	PromptInputSignal     func(kind, requestID string) *myui.Signal[string]
	PromptError           func(requestID string) string
	IsDetailExpanded      func(requestID string) bool
	IsDetailCopied        func(requestID string) bool
	OnToggleDetailExpand  func(requestID string)
	OnCopyDetail          func(requestID, detail string)
	OnRespondPermission   func(req PermissionPrompt, decision string, reason string) bool
	OnRespondPlan         func(req PermissionPrompt, approve bool, revision string) bool
	InteractionChoices    func(requestID string) map[string]bool
	OnToggleOption        func(req InteractionPrompt, optionID string)
	OnSubmitInteraction   func(req InteractionPrompt, picked map[string]bool) bool
	OnCancelInteraction   func(req InteractionPrompt) bool
	RenderPlanMarkdown    func(requestID, markdown string)
	RegisterPermShortcuts bool
}

// OptimisticPermStrip renders transient permission-resolution rows while the server settles.
func OptimisticPermStrip(p components.Palette, items []OptimisticPermNotice, zh bool) {
	for _, it := range items {
		icon, col := "ticked", p.OkInk
		lbl := pickLoc(zh, "已允许 · 等待执行", "Allowed · waiting to execute")
		switch it.Decision {
		case "allow_always":
			lbl = pickLoc(zh, "已总是允许 · 等待执行", "Always allowed · waiting to execute")
		case "deny":
			icon, col = "cross", p.WarnInk
			lbl = pickLoc(zh, "已拒绝 · 等待继续", "Denied · waiting to continue")
		}
		if it.Tool != "" {
			lbl += " · " + it.Tool
		}
		myui.Row().
			Label("chat-perm-optimistic-"+it.RequestID).
			Style(style.Width(style.Percent(100)), style.Padding(5, 10, 5, 10), style.Gap(6), style.Align(style.Center), style.Radius(7), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
			Children(func() {
				components.Icon(icon, 12, col)
				myui.Text(lbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Muted), style.SingleLine(true))
			})
	}
}

// PromptDock renders pending Plan, Permission, and Ask-User cards with a 1/N pager and keyboard shortcuts.
func PromptDock(p components.Palette, props PromptDockProps) {
	if len(props.Prompts) == 0 {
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
		Style(style.NoShrink(true), style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(6, 12, 2, 12), style.Background(p.Page)).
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
									components.Icon("lock", 12, p.WarnInk)
									if len(props.Prompts) > 1 {
										pagerLabel := pickLoc(props.Zh, fmt.Sprintf("待处理 %d / %d", idx+1, len(props.Prompts)), fmt.Sprintf("Pending %d / %d", idx+1, len(props.Prompts)))
										myui.Text(pagerLabel).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
										components.CompactIconButton("previous", "Previous", components.CompactToneDefault, p).
											Label("chat-prompt-prev").
											OnClick(func() {
												if props.OnSetActiveIndex != nil {
													props.OnSetActiveIndex((idx - 1 + len(props.Prompts)) % len(props.Prompts))
												}
											})
										components.CompactIconButton("next", "Next", components.CompactToneDefault, p).
											Label("chat-prompt-next").
											OnClick(func() {
												if props.OnSetActiveIndex != nil {
													props.OnSetActiveIndex((idx + 1) % len(props.Prompts))
												}
											})
									} else {
										myui.Textf("%s (%d)", locales.ChatPendingPermissions(), props.NonPlanPermCount).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
									}
								})
								if props.NonPlanPermCount > 1 {
									myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
										if props.SafePermCount > 0 && props.OnAllowSafeBatch != nil {
											components.ActionButton(fmt.Sprintf("%s (%d)", locales.ChatAllowSafe(), props.SafePermCount), components.ButtonPrimary, p).
												Label("chat-permission-allow-safe").
												Style(style.Height(24), style.PaddingX(8)).
												OnClick(props.OnAllowSafeBatch)
										}
										if props.OnDenyAllBatch != nil {
											components.ActionButton(locales.ChatDenyAll(), components.ButtonGhost, p).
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
									myui.Shortcut(0, myui.KeyY, func() { props.OnRespondPermission(req, "allow_once", "") })
									myui.Shortcut(0, myui.KeyA, func() { props.OnRespondPermission(req, "allow_always", "") })
									myui.Shortcut(0, myui.KeyN, func() {
										reason := ""
										if props.PromptInputSignal != nil {
											reason = strings.TrimSpace(props.PromptInputSignal("perm_deny", req.RequestID).Peek())
										}
										props.OnRespondPermission(req, "deny", reason)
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
			return props.OnRespondPermission(req, "allow_once", "")
		}
		if !active.IsPlan() && ev.Key == myui.KeyA {
			return props.OnRespondPermission(req, "allow_always", "")
		}
		if ev.Key == myui.KeyEscape || (!active.IsPlan() && ev.Key == myui.KeyN) {
			reason := ""
			if props.PromptInputSignal != nil {
				kind := "perm_deny"
				if active.IsPlan() {
					kind = "plan"
				}
				reason = strings.TrimSpace(props.PromptInputSignal(kind, req.RequestID).Peek())
			}
			if active.IsPlan() && props.OnRespondPlan != nil {
				return props.OnRespondPlan(req, false, reason)
			}
			return props.OnRespondPermission(req, "deny", reason)
		}
	}
	return false
}

// PlanCard renders an interactive plan-mode proposal card inside PromptDock.
func PlanCard(p components.Palette, req PermissionPrompt, props PromptDockProps) {
	var planSig *myui.Signal[string]
	if props.PromptInputSignal != nil {
		planSig = props.PromptInputSignal("plan", req.RequestID)
	} else {
		planSig = myui.NewSignal("")
	}
	errText := ""
	if props.PromptError != nil {
		errText = props.PromptError(req.RequestID)
	}
	keepPlanning := func() {
		words := strings.TrimSpace(planSig.Get())
		if props.OnRespondPlan != nil && props.OnRespondPlan(req, false, words) {
			planSig.Set("")
		}
	}

	myui.Column().
		Label("chat-plan-"+req.RequestID).
		Style(style.Width(style.Percent(100)), style.Padding(12), style.Gap(10), style.Radius(10), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Wheat), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float})).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				components.TagWithIcon("log", locales.ChatProposedPlan(), components.TagToneWait, p)
				myui.Text(req.Summary).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
			})
			myui.Box().
				Label("chat-plan-body-"+req.RequestID).
				Style(style.Width(style.Percent(100)), style.MaxHeight(260), style.Overflow(style.Scroll), style.Padding(4, 4, 4, 4)).
				Children(func() {
					if props.RenderPlanMarkdown != nil {
						props.RenderPlanMarkdown(req.RequestID, req.Plan)
					} else {
						myui.Text(req.Plan).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.LineHeight(1.5), style.TextColor(p.Ink)).Selectable()
					}
				})
			if errText != "" {
				renderPromptError(p, errText)
			}
			myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
				inp := components.TextField(planSig, locales.ChatAskForRevisions(), p)
				inp.Label("chat-plan-words-" + req.RequestID).Style(style.Grow(1))
				inp.OnSubmit(keepPlanning)
				components.ActionButton(locales.ChatKeepPlanning(), components.ButtonSecondary, p).
					Label("chat-plan-keep-" + req.RequestID).
					OnClick(keepPlanning)
				components.ActionButton(locales.ChatApprovePlan(), components.ButtonPrimary, p).
					Label("chat-plan-approve-" + req.RequestID).
					OnClick(func() {
						if props.OnRespondPlan != nil {
							props.OnRespondPlan(req, true, "")
						}
					})
			})
			hint := pickLoc(props.Zh, "Enter 批准方案 · Esc 继续修改", "Enter Approve · Esc Keep planning")
			myui.Text(hint).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint))
		})
}

// PermissionCard renders an interactive tool permission approval card inside PromptDock.
func PermissionCard(p components.Palette, req PermissionPrompt, props PromptDockProps) {
	risk := ClassifyPermissionRisk(req.Tool, req.Summary, req.Input)
	borderCol, riskTone, riskLabel := p.Wheat, components.TagToneWait, locales.ChatPermission()
	if risk == "high" {
		borderCol, riskTone, riskLabel = p.Berry, components.TagToneBad, locales.ChatHighRisk()
	}
	detail := firstNonEmpty(req.Input, req.FallbackText)
	var denySig *myui.Signal[string]
	if props.PromptInputSignal != nil {
		denySig = props.PromptInputSignal("perm_deny", req.RequestID)
	} else {
		denySig = myui.NewSignal("")
	}
	detailExpanded := props.IsDetailExpanded != nil && props.IsDetailExpanded(req.RequestID)
	copied := props.IsDetailCopied != nil && props.IsDetailCopied(req.RequestID)
	errText := ""
	if props.PromptError != nil {
		errText = props.PromptError(req.RequestID)
	}
	isLongDetail := len([]rune(detail)) > 320 || strings.Count(detail, "\n") >= 6
	shownDetail := detail
	if isLongDetail && !detailExpanded {
		shownDetail = TruncateRunes(detail, 320)
	}

	myui.Column().
		Label("chat-permission-"+req.RequestID).
		Style(style.Width(style.Percent(100)), style.Padding(12), style.Gap(8), style.Radius(10), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(borderCol), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float})).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
				components.TagWithIcon("lock", riskLabel, riskTone, p)
				myui.Text(FormatPermissionScope(req.Tool, req.Summary, req.Input)).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
				if detail != "" && props.OnCopyDetail != nil {
					copyIcon := "copy"
					if copied {
						copyIcon = "check"
					}
					components.CompactIconButton(copyIcon, locales.ChatCopy(), components.CompactToneDefault, p).
						Label("chat-perm-copy-" + req.RequestID).
						OnClick(func() { props.OnCopyDetail(req.RequestID, detail) })
				}
			})
			if detail != "" {
				boxStyle := []style.Attr{style.Width(style.Percent(100)), style.Padding(8), style.Radius(6), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)}
				if detailExpanded {
					boxStyle = append(boxStyle, style.MaxHeight(220), style.Overflow(style.Scroll))
				}
				myui.Column().Style(boxStyle...).Children(func() {
					myui.Text(shownDetail).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.FixedLineHeight(16.5), style.TextColor(p.Ink)).Selectable()
					if isLongDetail && props.OnToggleDetailExpand != nil {
						toggleLbl := pickLoc(props.Zh, "展开完整命令", "Show full command")
						if detailExpanded {
							toggleLbl = pickLoc(props.Zh, "收起", "Collapse")
						}
						myui.ButtonBase().
							Label("chat-perm-expand-"+req.RequestID).
							Style(style.Padding(3, 6, 2, 0), style.Cursor(style.CursorPointer), style.Align(style.Start)).
							OnClick(func() { props.OnToggleDetailExpand(req.RequestID) }).
							Children(func() {
								myui.Text(toggleLbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Accent))
							})
					}
				})
			}
			if errText != "" {
				renderPromptError(p, errText)
			}
			denyWithReason := func() {
				reason := strings.TrimSpace(denySig.Get())
				if props.OnRespondPermission != nil && props.OnRespondPermission(req, "deny", reason) {
					denySig.Set("")
				}
			}
			myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				components.ActionButton(locales.ChatAllowOnce(), components.ButtonPrimary, p).
					Label("chat-perm-allow-once-" + req.RequestID).
					OnClick(func() {
						if props.OnRespondPermission != nil {
							props.OnRespondPermission(req, "allow_once", "")
						}
					})
				renderKeycapPill(p, "Y")
				components.ActionButton(locales.ChatAllowAlways(), components.ButtonSecondary, p).
					Label("chat-perm-allow-always-" + req.RequestID).
					OnClick(func() {
						if props.OnRespondPermission != nil {
							props.OnRespondPermission(req, "allow_always", "")
						}
					})
				renderKeycapPill(p, "A")
				components.ActionButton(locales.ChatDeny(), components.ButtonDanger, p).
					Label("chat-perm-deny-" + req.RequestID).
					OnClick(denyWithReason)
				renderKeycapPill(p, "N")
				denyInp := components.TextField(denySig, pickLoc(props.Zh, "拒绝时可附原因（可选）...", "Optional reason if denying..."), p)
				denyInp.Label("chat-perm-deny-reason-"+req.RequestID).Style(style.Grow(1), style.MinWidth(100))
				denyInp.OnSubmit(denyWithReason)
			})
			myui.Text(pickLoc(props.Zh, "Y 本次允许 · A 总是允许 · N/Esc 拒绝", "Y Allow once · A Allow always · N/Esc Deny")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint))
		})
}

// InteractionCard renders an interactive single/multi-select question card inside PromptDock.
func InteractionCard(p components.Palette, req InteractionPrompt, props PromptDockProps) {
	var replySig *myui.Signal[string]
	if props.PromptInputSignal != nil {
		replySig = props.PromptInputSignal("interaction", req.RequestID)
	} else {
		replySig = myui.NewSignal("")
	}
	picked := map[string]bool{}
	var rawChoices map[string]bool
	if props.InteractionChoices != nil {
		rawChoices = props.InteractionChoices(req.RequestID)
		for k, v := range rawChoices {
			if v {
				picked[k] = true
			}
		}
	}
	if len(picked) == 0 && !req.MultiSelect && len(req.Options) > 0 && rawChoices == nil {
		picked[req.Options[0].ID] = true
	}
	errText := ""
	if props.PromptError != nil {
		errText = props.PromptError(req.RequestID)
	}
	header := req.Header
	if header == "" {
		header = locales.ChatQuestion()
	}
	submitCurrent := func() {
		if props.OnSubmitInteraction != nil {
			props.OnSubmitInteraction(req, picked)
		}
	}

	myui.Column().
		Label("chat-interaction-"+req.RequestID).
		Style(style.Width(style.Percent(100)), style.Padding(12), style.Gap(8), style.Radius(10), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Water), style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float})).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				components.TagWithIcon("chat", header, components.TagToneInfo, p)
				if req.MultiSelect {
					myui.Text(locales.ChatMultiSelect()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Faint))
				}
			})
			myui.Text(req.Question).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13.5), style.FontWeight(600), style.TextColor(p.Ink))
			if len(req.Options) > 0 {
				myui.Column().Style(style.Gap(5), style.Width(style.Percent(100))).Children(func() {
					for idx, opt := range req.Options {
						o := opt
						bg, border, icon, iconCol := p.Page, p.Line, "choose", p.Muted
						if picked[o.ID] {
							bg, border, icon, iconCol = p.OkSoft, p.Accent, "ticked", p.Accent
						}
						myui.ButtonBase().
							Label("chat-interaction-option-"+o.ID).
							Style(style.Direction(style.Vertical), style.Width(style.Percent(100)), style.Padding(7, 10, 7, 10), style.Gap(3), style.Radius(7), style.Background(bg), style.BorderWidth(1), style.BorderColor(border), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
							OnClick(func() {
								if props.OnToggleOption != nil {
									props.OnToggleOption(req, o.ID)
								}
							}).
							Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
									components.Icon(icon, 12, iconCol)
									myui.Text(o.Label).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.FontWeight(500), style.TextColor(p.Ink))
									if idx < 9 {
										myui.Textf("%d", idx+1).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
									}
								})
								if o.Description != "" {
									myui.Text(o.Description).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
								}
								if strings.TrimSpace(o.Warning) != "" {
									myui.Row().Style(style.Align(style.Center), style.Gap(5), style.Padding(3, 6, 3, 6), style.Radius(5), style.Background(p.WarnSoft)).Children(func() {
										components.Icon("warn", 11, p.WarnInk)
										myui.Text(strings.TrimSpace(o.Warning)).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.WarnInk))
									})
								}
							})
					}
				})
			}
			if errText != "" {
				renderPromptError(p, errText)
			}
			myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				if req.AllowCustom || len(req.Options) == 0 {
					inp := components.TextField(replySig, locales.ChatCustomAnswer(), p)
					inp.Label("chat-interaction-input-" + req.RequestID).Style(style.Grow(1))
					inp.OnSubmit(submitCurrent)
				} else {
					myui.Box().Style(style.Grow(1))
				}
				components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).
					Label("chat-interaction-cancel-" + req.RequestID).
					OnClick(func() {
						if props.OnCancelInteraction != nil {
							props.OnCancelInteraction(req)
						}
					})
				myui.Dynamic(func() {
					customText := strings.TrimSpace(replySig.Get())
					canSubmit := len(picked) > 0 || customText != ""
					btn := components.ActionButton(locales.ChatSubmit(), components.ButtonPrimary, p).
						Label("chat-interaction-submit-" + req.RequestID)
					if !canSubmit {
						btn.AccessDisabled(true).Style(style.Background(p.Hover), style.BorderColor(p.Line), style.TextColor(p.Faint), style.Cursor(style.CursorDefault))
					} else {
						btn.OnClick(submitCurrent)
					}
				})
			})
			myui.Dynamic(func() {
				customText := strings.TrimSpace(replySig.Get())
				var caption string
				switch {
				case customText != "" && len(picked) > 0:
					caption = pickLoc(props.Zh, "将提交自定义回答（点击选项可切回选项）", "Will submit custom answer (click an option to switch back)")
				case len(req.Options) > 0:
					caption = pickLoc(props.Zh, "1-9 快速选择 · Enter 提交 · Esc 取消", "1-9 Select · Enter Submit · Esc Cancel")
				default:
					caption = pickLoc(props.Zh, "Enter 提交 · Esc 取消", "Enter Submit · Esc Cancel")
				}
				myui.Text(caption).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint))
			})
		})
}

func renderPromptError(p components.Palette, msg string) {
	myui.Row().
		Style(style.Width(style.Percent(100)), style.Padding(6, 8, 6, 8), style.Gap(6), style.Align(style.Center), style.Radius(6), style.Background(p.BadSoft), style.BorderWidth(1), style.BorderColor(p.Berry)).
		Children(func() {
			components.Icon("warn", 12, p.Berry)
			myui.Text(TruncateRunes(msg, 180)).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Berry))
		})
}

func renderKeycapPill(p components.Palette, keyText string) {
	myui.Box().
		Style(style.Padding(1, 5, 1, 5), style.Radius(4), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.LineStrong), style.NoShrink(true)).
		Children(func() {
			myui.Text(keyText).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.FontWeight(500), style.TextColor(p.Muted), style.SingleLine(true))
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
