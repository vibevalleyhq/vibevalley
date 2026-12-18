package chat

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

func composerTierFn(readTier func() uint8) func() uint8 {
	return func() uint8 {
		if readTier == nil {
			return 0
		}
		return readTier()
	}
}

func renderComposerToolbar(p design.Palette, props ComposerProps, readSnap func() ComposerSnapshot, readTier func() uint8) {
	var initialPermission string
	tier := composerTierFn(readTier)
	myui.Row().
		Style(style.Height(36), style.Width(style.Percent(100)), style.Padding(0, 8, 6, 8), style.Gap(4), style.Align(style.Center), style.Justify(style.SpaceBetween)).
		Children(func() {
			myui.Dynamic(func() {
				snap := readSnap()
				renderComposerToolbarLeft(p, props, readSnap, snap, tier, &initialPermission)
			})
			myui.Dynamic(func() {
				snap := readSnap()
				draft := props.DraftSig.Get()
				renderComposerToolbarRight(p, props, snap, draft)
			})
		})
}

func renderComposerToolbarLeft(
	p design.Palette,
	props ComposerProps,
	readSnap func() ComposerSnapshot,
	snap ComposerSnapshot,
	tier func() uint8,
	initialPermission *string,
) {
	myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(4), style.Overflow(style.Clip)).Children(func() {
		renderComposerAttachButton(p, props, snap.Zh)
		renderComposerModelPicker(p, props, readSnap, snap, tier, initialPermission)
		renderComposerMachineChip(p, props, readSnap, snap, tier)
		renderComposerPermModePicker(p, props, readSnap, snap, tier)
	})
}

func renderComposerAttachButton(p design.Palette, props ComposerProps, zh bool) {
	myui.ButtonBase().
		Label("chat-attach-file").
		Tooltip(design.PickLocale(zh, "附加当前文件", "Attach active file")).
		Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)), style.NoShrink(true)).
		OnClick(func() {
			if props.OnAttachFile != nil {
				props.OnAttachFile()
			}
		}).
		Children(func() { design.Icon("attach", 15, p.Muted) })
}

func renderComposerModelPicker(
	p design.Palette,
	props ComposerProps,
	readSnap func() ComposerSnapshot,
	snap ComposerSnapshot,
	tier func() uint8,
	initialPermission *string,
) {
	thoughtLabel := ThoughtDisplayLabel(snap.ActiveEffort, snap.Zh)
	modelBg := style.Transparent
	if snap.ModelMenuOpen {
		modelBg = p.Selected
	}
	modelChev := "chevronDown"
	if snap.ModelMenuOpen {
		modelChev = "chevronUp"
	}
	modelBtn := myui.ButtonBase().
		Label("chat-model-select").
		Tooltip(ModelTriggerTooltip(snap.ModelTriggerLabel, snap.ActiveEffort, snap.Zh)).
		Style(style.Direction(style.Horizontal), style.Height(28), style.PaddingX(8), style.Gap(6), style.Align(style.Center), style.Radius(6), style.Background(modelBg), style.Cursor(style.CursorPointer), style.Shrink(1), style.MinWidth(0), style.Overflow(style.Clip), style.Hover(style.Background(p.Hover))).
		OnClick(func() {
			if props.OnToggleModelMenu != nil {
				if !snap.ModelMenuOpen {
					*initialPermission = snap.PermissionMode
				}
				props.OnToggleModelMenu()
			}
		}).
		Children(func() {
			design.Ellipsis(snap.ModelTriggerLabel, design.RoleMuted, p, style.Shrink(1), style.MinWidth(0), style.MaxWidth(160))
			myui.Show(func() bool { return tier() < 2 && snap.ActiveEffort != "" }, func() {
				myui.Row().Label("chat-thought-level").Style(style.Align(style.Center), style.Gap(2), style.Padding(2, 4, 2, 4), style.Radius(4), style.Background(p.Hover), style.NoShrink(true)).Children(func() {
					design.Icon("idea", 10, p.Faint)
					design.Text(thoughtLabel, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
				})
			})
			design.Icon(modelChev, 10, p.Faint)
		})
	if props.ModelMenuSig == nil {
		return
	}
	modelListScroll := myui.NewScrollState()
	design.Popover(modelBtn, props.ModelMenuSig, design.PopoverOptions{
		Placement: &myui.Placement{Side: myui.SideTop, Offset: 6},
		Flush:     true,
	}, func() {
		myui.Dynamic(func() {
			cur := readSnap()
			ModelPopover(p, ModelPopoverProps{
				PermissionMode:    cur.PermissionMode,
				PermissionChanged: *initialPermission != "" && cur.PermissionMode != *initialPermission,
				Agents:            cur.Agents,
				Models:            cur.Models, ModelsLoading: cur.ModelsLoading, ModelsFailed: cur.ModelsFailed,
				EffortLevels:    cur.EffortLevels,
				ActiveAgentID:   cur.ActiveAgentID,
				ActiveRuntime:   cur.ActiveRuntime,
				ActiveModel:     cur.ActiveModel,
				ActiveEffort:    cur.ActiveEffort,
				SearchSig:       props.ModelSearchSig,
				ListScroll:      modelListScroll,
				Zh:              cur.Zh,
				OnRefreshAgents: props.OnRefreshAgents,
				OnSelectAgent:   props.OnSelectAgent,
				OnSelectModel:   props.OnSelectModel,
				OnSelectEffort:  props.OnSelectEffort,
			})
		})
	}, p)
}

func renderComposerPermModePicker(
	p design.Palette,
	props ComposerProps,
	readSnap func() ComposerSnapshot,
	snap ComposerSnapshot,
	tier func() uint8,
) {
	modeIcon, modeLabel, _ := PermissionModeDisplay(snap.PermissionMode, snap.Zh)
	modeBg, modeInk := style.Transparent, p.Faint
	if snap.PermissionMode == "" || snap.PermissionMode == "bypass" {
		modeLabel = design.PickLocale(snap.Zh, "全放行", "Auto-approve")
		modeInk = p.WarnInk
	}
	if snap.ModeMenuOpen {
		modeBg = p.Selected
	}
	modeChev := "chevronDown"
	if snap.ModeMenuOpen {
		modeChev = "chevronUp"
	}
	modeBtn := myui.ButtonBase().
		Label("chat-permission-mode").
		Tooltip(PermissionTriggerTooltip(snap.PermissionMode, snap.Zh)).
		Style(
			style.Direction(style.Horizontal),
			style.Height(28),
			style.PaddingX(func() float32 {
				if tier() >= 3 {
					return 6
				}
				return 8
			}),
			style.Gap(4),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(6),
			style.Background(modeBg),
			style.Cursor(style.CursorPointer),
			style.Shrink(1),
			style.MinWidth(28),
			style.Overflow(style.Clip),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() {
			if props.OnToggleModeMenu != nil {
				props.OnToggleModeMenu()
			}
		}).
		Children(func() {
			design.Icon(modeIcon, 12.5, modeInk)
			myui.Show(func() bool { return tier() < 3 }, func() {
				design.Ellipsis(modeLabel, design.RoleMuted, p, style.Shrink(1), style.MinWidth(0), style.TextColor(modeInk))
				design.Icon(modeChev, 10, p.Faint)
			})
		})
	if props.ModeMenuSig == nil {
		return
	}
	design.Popover(modeBtn, props.ModeMenuSig, design.PopoverOptions{
		Placement: &myui.Placement{Side: myui.SideTop, Offset: 6},
	}, func() {
		myui.Dynamic(func() {
			cur := readSnap()
			PermissionPolicyMenu(p, cur.PermissionMode, !cur.UserQuestionsOff, cur.Zh, props.OnSelectPermMode, props.OnToggleUserQuestions)
		})
	}, p)
}

func renderComposerToolbarRight(p design.Palette, props ComposerProps, snap ComposerSnapshot, draft string) {
	canSend := strings.TrimSpace(draft) != "" || len(snap.Attachments) > 0 || len(snap.PastedSnippets) > 0
	showStop := snap.Working && snap.SessionID != ""
	myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
		if (len([]rune(strings.TrimSpace(draft))) >= 20 || len(snap.PastedSnippets) > 0) && props.OnClearDraft != nil {
			design.CompactIconButton("delete", design.PickLocale(snap.Zh, "清空草稿（可撤销）", "Clear draft (undoable)"), design.CompactToneDefault, p).
				Label("chat-clear-draft").
				OnClick(props.OnClearDraft)
		}
		if snap.Swarm != nil && props.OnToggleSwarm != nil {
			renderComposerSwarmPill(p, snap, props.OnToggleSwarm)
		}
		renderComposerVoiceButton(p, props, snap)
		if showStop {
			renderComposerStopButton(p, props, snap.Zh)
		}
		if !showStop || canSend {
			renderComposerSendButton(p, props, snap.Zh, canSend, showStop)
		}
	})
}

func renderComposerSwarmPill(p design.Palette, snap ComposerSnapshot, onToggle func()) {
	swBg, dotCol := p.Side, p.Faint
	if snap.SwarmOpen {
		swBg = p.Selected
	}
	if snap.Swarm.WorkingCount > 0 {
		dotCol = p.Leaf
	}
	myui.ButtonBase().
		Label("chat-swarm-pill").
		Tooltip("Swarm").
		Style(style.Direction(style.Horizontal), style.Height(24), style.PaddingX(6), style.Gap(4), style.Align(style.Center), style.Radius(6), style.Background(swBg), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
		OnClick(onToggle).
		Children(func() {
			design.StatusDot(6, dotCol)
			myui.Textf("%d/%d", snap.Swarm.WorkingCount, max(snap.Swarm.ActiveCount, int64(len(snap.Swarm.Members)))).Style(design.FontMono(), style.FontSize(10.5), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink), style.SingleLine(true))
		})
}

func renderComposerVoiceButton(p design.Palette, props ComposerProps, snap ComposerSnapshot) {
	micBg, micCol := style.Transparent, p.Muted
	if snap.VoiceRecording {
		micBg, micCol = p.BadSoft, p.Berry
	}
	myui.ButtonBase().
		Label("chat-voice-dictate").
		Tooltip(design.PickLocale(snap.Zh, "语音输入", "Voice dictate")).
		Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Background(micBg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
		OnClick(func() {
			if props.OnToggleVoice != nil {
				props.OnToggleVoice()
			}
		}).
		Children(func() { design.Icon("mic", 14.5, micCol) })
}

func renderComposerStopButton(p design.Palette, props ComposerProps, zh bool) {
	myui.ButtonBase().
		Label("chat-stop").
		Tooltip(design.PickLocale(zh, "停止当前轮次", "Stop current turn")).
		Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Background(p.Berry), style.BorderWidth(1), style.BorderColor(p.Berry), style.Cursor(style.CursorPointer)).
		OnClick(func() {
			if props.OnStop != nil {
				props.OnStop()
			}
		}).
		Children(func() { design.Icon("stop", 12, p.Page) })
}

func renderComposerSendButton(p design.Palette, props ComposerProps, zh, canSend, showStop bool) {
	sendBg, sendBorder, sendIconCol, cursor := p.Hover, style.Transparent, p.Faint, style.CursorDefault
	if canSend {
		sendBg, sendBorder, sendIconCol, cursor = p.Accent, p.Accent, p.Page, style.CursorPointer
	}
	sendTip := design.PickLocale(zh, "发送 (Enter)", "Send (Enter)")
	if showStop && canSend {
		sendTip = design.PickLocale(zh, "加入待发队列 (Enter)", "Queue follow-up (Enter)")
	}
	sendBtn := myui.ButtonBase().
		Label("chat-send").
		Tooltip(sendTip).
		Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Background(sendBg), style.BorderWidth(1), style.BorderColor(sendBorder), style.Cursor(cursor))
	if !canSend {
		sendBtn.AccessDisabled(true)
	} else if props.OnSubmit != nil {
		sendBtn.OnClick(props.OnSubmit)
	}
	sendBtn.Children(func() { design.Icon("send", 14, sendIconCol) })
}

func renderComposerFooter(
	p design.Palette,
	props ComposerProps,
	readSnap func() ComposerSnapshot,
	readTier func() uint8,
) {
	tier := composerTierFn(readTier)
	myui.Dynamic(func() {
		snap := readSnap()
		myui.Row().
			Label("chat-composer-footer").
			Style(
				style.Width(style.Percent(100)),
				style.MinWidth(0),
				style.PaddingX(4),
				style.Gap(8),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Overflow(style.Clip),
			).
			Children(func() {
				myui.Row().
					Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip), style.Align(style.Center), style.Gap(6)).
					Children(func() {
						BranchChip(p, snap.Branch, snap.BranchAdded, snap.BranchRemoved)
					})
				myui.Row().
					Style(style.Shrink(1), style.MinWidth(0), style.Overflow(style.Clip), style.Align(style.Center), style.Gap(6)).
					Children(func() {
						ShortcutHint(p, snap.Working, snap.SentCount, snap.ShortcutHintOpen, readTier, snap.Zh, props.OnToggleShortcutHint)
						renderComposerVerboseToggle(p, props, snap, tier)
						renderComposerQuotaControl(p, props, readSnap, snap, tier)
						renderComposerTelemetryControl(p, props, readSnap, snap, tier)
					})
			})
	})
}

func renderComposerVerboseToggle(p design.Palette, props ComposerProps, snap ComposerSnapshot, tier func() uint8) {
	verboseIcon := "collapseAll"
	verboseLbl := design.PickLocale(snap.Zh, "简洁", "Concise")
	verboseTip := design.PickLocale(snap.Zh, "切换过程详细度（简洁折叠 / 详细展开）", "Toggle detailed process view")
	verboseBg, verboseFg := style.Transparent, p.Faint
	if snap.VerboseProcess {
		verboseIcon = "expandAll"
		verboseLbl = design.PickLocale(snap.Zh, "详细", "Verbose")
		verboseBg, verboseFg = p.Selected, p.Ink
	}
	myui.ButtonBase().
		Label("chat-verbose-toggle").
		Tooltip(verboseTip).
		Style(
			style.Direction(style.Horizontal),
			style.Height(22),
			style.PaddingX(func() float32 {
				if tier() >= 3 {
					return 5
				}
				return 6
			}),
			style.Gap(4),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(5),
			style.Background(verboseBg),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() {
			if props.OnToggleVerbose != nil {
				props.OnToggleVerbose()
			}
		}).
		Children(func() {
			design.Icon(verboseIcon, 11, verboseFg)
			myui.Show(func() bool { return tier() < 3 }, func() {
				design.Text(verboseLbl, design.RoleCaption, p, style.TextColor(verboseFg), style.SingleLine(true))
			})
		})
}

func renderComposerQuotaControl(
	p design.Palette,
	props ComposerProps,
	readSnap func() ComposerSnapshot,
	snap ComposerSnapshot,
	tier func() uint8,
) {
	quotaBg := style.Transparent
	if snap.QuotaOpen {
		quotaBg = p.Selected
	}
	quotaCol := QuotaToneColor(snap.Quota, p)
	quotaText := QuotaTriggerText(snap.Quota, snap.Zh, tier() >= 3)
	quotaBtn := myui.ButtonBase().
		Label("chat-quota-toggle").
		Tooltip(design.PickLocale(snap.Zh, "最低剩余额度 ", "Lowest remaining quota ")+snap.Quota.PrimaryWindow+" "+quotaText).
		Style(
			style.Direction(style.Horizontal),
			style.Height(24),
			style.PaddingX(6),
			style.Gap(4),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(12),
			style.Background(quotaBg),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() {
			if props.OnToggleQuota != nil {
				props.OnToggleQuota()
			}
		}).
		Children(func() {
			design.Icon("bolt", 11.5, quotaCol)
			if quotaText != "" {
				myui.Text(quotaText).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(quotaCol), style.SingleLine(true))
			}
		})
	if props.QuotaOpenSig == nil {
		return
	}
	design.Popover(quotaBtn, props.QuotaOpenSig, design.PopoverOptions{
		Placement: &myui.Placement{Side: myui.SideTop, Align: style.End, Offset: 8},
	}, func() {
		myui.Dynamic(func() {
			cur := readSnap()
			QuotaPopover(p, cur.Quota, cur.Zh, props.OnRefreshQuota)
		})
	}, p)
}

func renderComposerTelemetryControl(
	p design.Palette,
	props ComposerProps,
	readSnap func() ComposerSnapshot,
	snap ComposerSnapshot,
	tier func() uint8,
) {
	pct := snap.Telemetry.ContextPct
	ringBg, ringCol := style.Transparent, p.Muted
	if snap.TelemetryOpen {
		ringBg = p.Selected
	}
	if pct >= 90 {
		ringCol = p.Berry
	} else if pct >= 75 {
		ringCol = p.Wheat
	}
	hasUsage := snap.Telemetry.Turns > 0 || snap.Telemetry.ContextUsed > 0
	cacheHitPct := snap.Telemetry.CacheHitPct
	zh := snap.Zh

	telBtn := myui.ButtonBase().
		Label("chat-telemetry-toggle").
		Tooltip(locales.ChatContextWindow()).
		Style(
			style.Direction(style.Horizontal),
			style.Height(24),
			style.PaddingX(6),
			style.Gap(5),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(12),
			style.Background(ringBg),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() {
			if props.OnToggleTelemetry != nil {
				props.OnToggleTelemetry()
			}
		}).
		Children(func() {
			myui.Box().Style(style.Width(14), style.Height(14)).Draw(func(painter *myui.Painter, r myui.Rect) {
				drawComposerTelemetryRing(painter, r, p, pct, ringCol)
			})
			if hasUsage {
				myui.Text(func() string {
					if cacheHitPct > 0 && tier() < 3 {
						return design.PickLocale(zh, fmt.Sprintf("%d%% · 缓存 %d%%", pct, cacheHitPct), fmt.Sprintf("%d%% · %d%% hit", pct, cacheHitPct))
					}
					return fmt.Sprintf("%d%%", pct)
				}).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(ringCol), style.SingleLine(true))
			}
		})
	if props.TelemetryOpenSig == nil {
		return
	}
	design.Popover(telBtn, props.TelemetryOpenSig, design.PopoverOptions{
		Placement: &myui.Placement{Side: myui.SideTop, Align: style.End, Offset: 8},
	}, func() {
		myui.Dynamic(func() {
			cur := readSnap()
			TelemetryPopoverContent(p, cur.Telemetry, cur.LastTurnMs, cur.Zh, cur.SessionID != "", props.OnCompactContext)
		})
	}, p)
}

func drawComposerTelemetryRing(painter *myui.Painter, r myui.Rect, p design.Palette, pct int, ringCol style.Color) {
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	var bgRing myui.Path
	bgRing.Circle(cx, cy, 5)
	painter.StrokePath(&bgRing, 1.75, p.LineStrong)
	if pct <= 0 {
		return
	}
	steps := max(1, int(math.Round(float64(pct)/100.0*14.0)))
	var arc myui.Path
	for i := range steps + 1 {
		ang := -math.Pi/2 + (2*math.Pi*float64(i))/14.0
		x := cx + float32(5*math.Cos(ang))
		y := cy + float32(5*math.Sin(ang))
		if i == 0 {
			arc.MoveTo(x, y)
		} else {
			arc.LineTo(x, y)
		}
	}
	painter.StrokePath(&arc, 1.75, ringCol)
}
