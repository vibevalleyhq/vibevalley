package views

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// --- #010 Always-visible Context Telemetry % Strip + >80% Amber /compact Prompt ---

func renderChatContextTelemetryDock(p components.Palette, s *shell.Shell, st *projectsViewState) {
	myui.Dynamic(func() {
		if s != nil {
			trackSeqSig(s.SessionsSeq)
		}
		if st.rev != nil {
			_ = st.rev.Get()
		}
		renderChatContextTelemetryStrip(p, s, st, st.snapshotSessionPane(s))
	})
}

func renderTopBarContextPctPill(p components.Palette, s *shell.Shell, st *projectsViewState, activeRepo *projectRepoEntry) {
	if activeRepo == nil {
		return
	}
	sid := ""
	if sw := activeRepo.Layout.ActiveSessionPtr(); sw != nil {
		sid = sw.SessionID()
	}
	if sid == "" {
		return
	}
	st.mu.Lock()
	evs := append([]protocol.SessionEvent(nil), st.SessionEvents[sid]...)
	st.mu.Unlock()
	tel := ComputeChatTelemetry(evs, 200_000)
	if tel.ContextUsed <= 0 && tel.Turns <= 0 {
		return
	}
	pct := min(100, max(0, tel.ContextPct))
	high := pct >= 80
	bg, border, fg := p.Page, p.Line, p.Muted
	if high {
		bg, border, fg = p.WarnSoft, p.Wheat, p.WarnInk
	}
	zh := s != nil && s.Locale == protocol.LocaleZh
	tip := fmt.Sprintf("%s / %s", FormatChatTokens(tel.ContextUsed), FormatChatTokens(tel.ContextWindow))
	if high {
		tip = chatPickLoc(zh, fmt.Sprintf("上下文 %d%%（%s），建议 /compact 压缩", pct, tip), fmt.Sprintf("Context %d%% (%s) — /compact recommended", pct, tip))
	}
	myui.ButtonBase().
		Label("chat-context-pct-pill").
		Tooltip(tip).
		Style(
			style.Direction(style.Horizontal),
			style.Height(22),
			style.PaddingX(7),
			style.Gap(4),
			style.Align(style.Center),
			style.Radius(6),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() {
			st.mu.Lock()
			st.TelemetryOpen = !st.TelemetryOpen
			st.mu.Unlock()
			st.bump(s)
		}).
		Children(func() {
			if high {
				components.Icon("warn", 11, fg)
			}
			myui.Textf("%d%%", pct).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(10.5),
				style.FontWeight(500),
				style.TextColor(fg),
				style.SingleLine(true),
			)
		})
}

func renderChatContextTelemetryStrip(p components.Palette, s *shell.Shell, st *projectsViewState, snap projectSessionPaneSnapshot) {
	tel := snap.ComposerOpts.Telemetry
	if tel.ContextUsed <= 0 && tel.Turns <= 0 {
		return
	}
	pct := min(100, max(0, tel.ContextPct))
	if pct < 80 {
		return
	}
	zh := s != nil && s.Locale == protocol.LocaleZh
	bg, border, fg := p.WarnSoft, p.Wheat, p.WarnInk
	myui.Row().
		Label("chat-context-telemetry-strip").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(3, 14, 3, 14),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.MaxWidth(800),
					style.Padding(4, 10, 4, 10),
					style.Gap(8),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Radius(8),
					style.Background(bg),
					style.BorderWidth(1),
					style.BorderColor(border),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						components.Icon("warn", 11.5, fg)
						summary := chatPickLoc(zh,
							fmt.Sprintf("上下文已达 %d%%，建议 /compact 压缩", pct),
							fmt.Sprintf("Context %d%% — /compact recommended", pct),
						)
						myui.Text(summary).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(fg),
							style.SingleLine(true),
						)
					})
					if snap.ActiveSessionID != "" {
						components.ActionButtonWithIcon("collapse", chatPickLoc(zh, "压缩上下文", "Compact now"), components.ButtonSecondary, p).
							Label("chat-context-compact-now").
							Style(style.Height(22), style.PaddingX(8)).
							OnClick(func() {
								st.compactSessionRPC(s, snap.ActiveSessionID)
							})
					}
				})
		})
}

// --- #073 3-Bubble Skeleton Loading Screen ---

func renderChatLoadingSkeleton(p components.Palette, s *shell.Shell) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	loadingLabel := chatPickLoc(zh, "正在加载对话记录…", "Loading conversation…")
	bar := func(wPct float32, h float32, col style.Color) {
		myui.Box().Style(style.Width(style.Percent(wPct)), style.Height(h), style.Radius(4), style.Background(col))
	}
	myui.Column().
		Label("chat-loading").
		Style(style.Width(style.Percent(100)), style.Padding(20, 4, 24, 4), style.Gap(16)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End)).Children(func() {
				myui.Column().
					Label("chat-skeleton-bubble-1").
					Style(style.Width(style.Percent(44)), style.Padding(12), style.Gap(7), style.Radius(12), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
					Children(func() {
						bar(88, 10, p.Hover)
						bar(62, 10, p.Hover)
					})
			})
			myui.Column().
				Label("chat-skeleton-bubble-2").
				Style(style.Width(style.Percent(78)), style.Padding(12), style.Gap(8), style.Radius(12), style.Background(p.Side.Alpha(0.55)), style.BorderWidth(1), style.BorderColor(p.Line)).
				Children(func() {
					bar(32, 10, p.Hover)
					bar(96, 10, p.Hover)
					bar(84, 10, p.Hover)
					bar(52, 10, p.Hover)
				})
			myui.Column().
				Label("chat-skeleton-bubble-3").
				Style(style.Width(style.Percent(58)), style.Padding(12), style.Gap(8), style.Radius(12), style.Background(p.Side.Alpha(0.45)), style.BorderWidth(1), style.BorderColor(p.Line)).
				Children(func() {
					bar(90, 10, p.Hover)
					bar(68, 10, p.Hover)
				})
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.Center)).Children(func() {
				myui.Text(loadingLabel).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Faint))
			})
		})
}

// --- #040 Permission Card Keycaps + Window Shortcuts (Y/A/N/Esc) ---

func renderKeycapPill(p components.Palette, keyText string) {
	myui.Box().
		Style(
			style.Padding(1, 5, 1, 5),
			style.Radius(4),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Text(keyText).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(10),
				style.FontWeight(500),
				style.TextColor(p.Muted),
				style.SingleLine(true),
			)
		})
}

func registerPermissionShortcuts(s *shell.Shell, st *projectsViewState, sessionID string, req protocol.SessionPermissionRequest) {
	myui.Shortcut(0, myui.KeyY, func() {
		st.respondPermissionOptimistic(s, sessionID, req, protocol.SessionPermissionDecisionAllowOnce, "")
	})
	myui.Shortcut(0, myui.KeyA, func() {
		st.respondPermissionOptimistic(s, sessionID, req, protocol.SessionPermissionDecisionAllowAlways, "")
	})
	myui.Shortcut(0, myui.KeyN, func() {
		reason := strings.TrimSpace(st.promptInputSignal("perm_deny", req.RequestId).Peek())
		st.respondPermissionOptimistic(s, sessionID, req, protocol.SessionPermissionDecisionDeny, reason)
	})
}

func (st *projectsViewState) respondPermissionOptimistic(s *shell.Shell, sessionID string, req protocol.SessionPermissionRequest, decision protocol.SessionPermissionDecision, reason string) bool {
	recordOptimisticPermission(st, sessionID, req, decision)
	ok := st.respondPermissionRPC(s, sessionID, req.RequestId, decision, reason)
	if !ok {
		clearOptimisticPermission(st, req.RequestId)
		st.bump(s)
	}
	return ok
}

// --- #088 Language-Aware Code Block Actions ---

func renderAssistantCodeBlockActions(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatFeedOptions, ev protocol.SessionEvent) {
	blocks := ExtractAssistantCodeBlocks(ev.Text)
	if len(blocks) == 0 {
		return
	}
	zh := s != nil && s.Locale == protocol.LocaleZh
	myui.Row().
		Label(fmt.Sprintf("chat-code-actions-%d", ev.Seq)).
		Style(style.Wrap(true), style.Align(style.Center), style.Gap(6), style.Padding(2, 0, 2, 0)).
		Children(func() {
			for _, blk := range blocks {
				b := blk
				isShell := b.Lang == "bash" || b.Lang == "sh" || b.Lang == "zsh" || b.Lang == "shell"
				isDiff := b.Lang == "diff" || b.Lang == "patch"
				if isShell && opts.Repo != nil {
					components.ActionButtonWithIcon("terminal", chatPickLoc(zh, "在终端运行", "Run in Terminal"), components.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-code-run-%d-%d", ev.Seq, b.Index)).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() {
							st.openOrFocusRightTerminal(p, s, opts.Repo)
							st.mu.Lock()
							pty := st.PTYs[st.ActiveRightTermID]
							st.mu.Unlock()
							if pty != nil {
								_ = pty.WriteInput([]byte(strings.TrimSpace(b.Code) + "\r"))
							}
						})
				}
				if isDiff && opts.Repo != nil {
					components.ActionButtonWithIcon("diff", chatPickLoc(zh, "应用 / 对比变更", "Compare / Diff"), components.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-code-diff-%d-%d", ev.Seq, b.Index)).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() {
							st.refreshRepoDiskState(opts.Repo)
							st.switchRightHubTab(s, rightTabChanges, false)
						})
				}
				if b.FilePathHint != "" && opts.Repo != nil {
					fp := b.FilePathHint
					components.ActionButtonWithIcon("file", chatPickLoc(zh, "打开 ", "Open ")+filepath.Base(fp), components.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-code-open-%d-%d", ev.Seq, b.Index)).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() {
							st.openFileInPrimarySource(s, opts.Repo, fp)
						})
				}
			}
		})
}

// --- #097 Next-Step Intent Suggestions ---

func renderNextStepSuggestions(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatFeedOptions, entries []ChatFeedEntry, ev protocol.SessionEvent) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	chips := SuggestNextStepActions(entries, ev, opts.Repo, zh)
	if len(chips) == 0 {
		return
	}
	myui.Row().
		Label("chat-next-steps").
		Style(style.Wrap(true), style.Align(style.Center), style.Gap(6), style.Padding(4, 0, 2, 0)).
		Children(func() {
			for idx, chip := range chips {
				c := chip
				components.ActionButtonWithIcon(c.Icon, c.Label, components.ButtonSecondary, p).
					Label(fmt.Sprintf("chat-next-step-%d", idx)).
					Style(style.Height(26), style.PaddingX(10)).
					OnClick(func() {
						switch c.Action {
						case "diff":
							if opts.Repo != nil {
								st.refreshRepoDiskState(opts.Repo)
								st.switchRightHubTab(s, rightTabChanges, false)
							}
						case "draft":
							st.ChatDraft.Set(c.Prompt)
							st.bump(s)
						default:
							st.sendSessionPromptToSessionRPC(s, opts.Repo, opts.SessionID, c.Prompt, nil, false)
						}
					})
			}
		})
}

// --- #098 Text-Selection Floating Intent Bar ---

func attachChatSelectionCapture(el myui.Element, s *shell.Shell, st *projectsViewState, opts ChatFeedOptions, ev protocol.SessionEvent) {
	el.OnPointer(func(pev myui.PointerEvent) {
		if pev.Kind != myui.PointerRelease {
			return
		}
		sel := extractSelectedText(el)
		ux := chatUXFor(st)
		ux.mu.Lock()
		changed := ux.selectionText != sel || ux.selectionSessionID != opts.SessionID
		ux.selectionText = sel
		ux.selectionSessionID = opts.SessionID
		if sel != "" {
			ux.selectionShareCfg = buildChatMessageShareConfig(opts, ev, sel, nil, "")
		}
		ux.mu.Unlock()
		if changed {
			st.bump(s)
		}
	})
}

// SetChatSelectionForTest sets active text selection state for deterministic UI tests (#098).
func SetChatSelectionForTest(w *Workbench, s *shell.Shell, sessionID, text string) {
	st := projectsStateFor(w)
	ux := chatUXFor(st)
	ux.mu.Lock()
	ux.selectionText = strings.TrimSpace(text)
	ux.selectionSessionID = sessionID
	ux.selectionShareCfg = ShareCardConfig{Text: strings.TrimSpace(text)}
	ux.mu.Unlock()
	st.bump(s)
}

func renderChatSelectionToolbar(p components.Palette, s *shell.Shell, st *projectsViewState) {
	ux := chatUXFor(st)
	ux.mu.Lock()
	sel := ux.selectionText
	shareCfg := ux.selectionShareCfg
	ux.mu.Unlock()
	if sel == "" {
		return
	}
	zh := s != nil && s.Locale == protocol.LocaleZh
	clearSel := func() {
		ux.mu.Lock()
		ux.selectionText = ""
		ux.mu.Unlock()
		st.bump(s)
	}
	myui.Box().
		Style(style.Position(style.Absolute), style.Top(10), style.Left(0), style.Right(0), style.Align(style.Center), style.ZIndex(22)).
		Children(func() {
			myui.Row().
				Label("chat-selection-toolbar").
				Style(
					style.Align(style.Center),
					style.Gap(4),
					style.Padding(4, 6, 4, 6),
					style.Radius(10),
					style.Background(p.Elevated),
					style.BorderWidth(1),
					style.BorderColor(p.LineStrong),
					style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Color: p.Float}),
				).
				Children(func() {
					components.ActionButtonWithIcon("reply", chatPickLoc(zh, "引用追问", "Quote"), components.ButtonSecondary, p).
						Label("chat-selection-quote").
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() {
							quoted := "> " + strings.ReplaceAll(sel, "\n", "\n> ") + "\n\n"
							cur := st.ChatDraft.Peek()
							if strings.TrimSpace(cur) != "" {
								quoted = cur + "\n\n" + quoted
							}
							st.ChatDraft.Set(quoted)
							clearSel()
						})
					components.ActionButtonWithIcon("wbCard", chatPickLoc(zh, "生成分享卡片", "Share Card"), components.ButtonSecondary, p).
						Label("chat-selection-share").
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() {
							cfg := shareCfg
							cfg.Text = sel
							clearSel()
							openShareCardStudio(s, cfg)
						})
					components.ActionButtonWithIcon("copy", chatPickLoc(zh, "复制", "Copy"), components.ButtonGhost, p).
						Label("chat-selection-copy").
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() {
							platform.ClipboardWrite(sel)
							clearSel()
						})
					components.CompactIconButton("close", locales.CommonClose(), components.CompactToneDefault, p).
						Label("chat-selection-close").
						OnClick(clearSel)
				})
		})
}

// --- #104 Clickable file:line links inside tool outputs ---

func renderOutputFileLocationChips(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatFeedOptions, seq int64, cleaned string) {
	if opts.Repo == nil {
		return
	}
	locs := ExtractOutputFileLocations(cleaned, 6)
	if len(locs) == 0 {
		return
	}
	myui.Row().
		Label(fmt.Sprintf("chat-tool-locs-%d", seq)).
		Style(style.Wrap(true), style.Align(style.Center), style.Gap(5)).
		Children(func() {
			for idx, loc := range locs {
				l := loc
				myui.ButtonBase().
					Label(fmt.Sprintf("chat-tool-loc-%d-%d", seq, idx)).
					Tooltip(fmt.Sprintf("%s:%d", l.Path, l.Line)).
					Style(
						style.Direction(style.Horizontal),
						style.Height(22),
						style.PaddingX(7),
						style.Gap(4),
						style.Align(style.Center),
						style.Radius(5),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
					).
					OnClick(func() {
						rel := l.Path
						if opts.Repo.Path != "" && filepath.IsAbs(rel) {
							if r, err := filepath.Rel(opts.Repo.Path, rel); err == nil && !strings.HasPrefix(r, "..") {
								rel = r
							}
						}
						if l.Line > 0 {
							rel = fmt.Sprintf("%s:%d", rel, l.Line)
						}
						st.openFileInPrimarySource(s, opts.Repo, rel)
					}).
					Children(func() {
						components.Icon("file", 11, p.Accent)
						myui.Text(l.Label).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(10.5),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
					})
			}
		})
}

// --- #077 Enhanced Error Banner (429 countdown + Quota Settings direct link + Network hint) ---

func ensureRateLimitCountdown(s *shell.Shell, st *projectsViewState, seq int64, secs int) int {
	ux := chatUXFor(st)
	ux.mu.Lock()
	deadline, ok := ux.retryDeadlines[seq]
	if !ok {
		deadline = time.Now().Add(time.Duration(secs) * time.Second)
		ux.retryDeadlines[seq] = deadline
	}
	rem := max(0, int(math.Ceil(time.Until(deadline).Seconds())))
	shouldStart := rem > 0 && !ux.retryTicking[seq] && platform.IsAppRunning()
	if shouldStart {
		ux.retryTicking[seq] = true
	}
	ux.mu.Unlock()
	if shouldStart {
		st.runBackgroundTask(fmt.Sprintf("chat-429-countdown-%d", seq), func(ctx context.Context) {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			defer func() {
				ux.mu.Lock()
				delete(ux.retryTicking, seq)
				ux.mu.Unlock()
			}()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					st.wakeFromBackground(s)
					if time.Now().After(deadline) {
						return
					}
				}
			}
		})
	}
	return rem
}

func renderEnhancedChatErrorBanner(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry, sessionID string, ev protocol.SessionEvent, lastUserEv *protocol.SessionEvent) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	kind := ClassifyChatError(ev.Text)
	badge := string(kind)
	retryRem := 0
	if retrySecs, ok := ParseRetryAfterSeconds(ev.Text); ok {
		if kind == ChatErrorRateLimit {
			retryRem = ensureRateLimitCountdown(s, st, ev.Seq, retrySecs)
			badge = fmt.Sprintf("%s · %ds", badge, max(0, retryRem))
		} else {
			badge = fmt.Sprintf("%s · %ds", badge, retrySecs)
		}
	}
	myui.Column().
		Label(fmt.Sprintf("chat-error-%d", ev.Seq)).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(9, 12, 9, 12),
			style.Gap(6),
			style.Radius(8),
			style.Background(p.BadSoft),
			style.BorderWidth(1),
			style.BorderColor(p.Berry),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
				components.Tag(badge, components.TagToneBad, p)
				myui.Text(ev.Summary()).Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Berry),
				)
				if (ev.Fix != nil || kind == ChatErrorQuota) && s != nil {
					fixLbl := chatPickLoc(zh, "前往配置 Provider", "Provider Settings")
					if ev.Fix != nil && kind != ChatErrorQuota {
						fixLbl = chatPickLoc(zh, "前往设置", "Settings")
					}
					components.ActionButtonWithIcon("settings", fixLbl, components.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-error-fix-%d", ev.Seq)).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() { s.Navigate(string(shell.RouteSettings)) })
				}
				if lastUserEv != nil {
					retryEv := *lastUserEv
					retryLbl := locales.ChatRetry()
					if kind == ChatErrorRateLimit && retryRem > 0 {
						retryLbl = fmt.Sprintf("%s (%ds)", locales.ChatRetry(), retryRem)
					}
					components.ActionButtonWithIcon("retry", retryLbl, components.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-error-retry-%d", ev.Seq)).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() {
							var atts []string
							if retryEv.Attachments != nil {
								atts = append(atts, (*retryEv.Attachments)...)
							}
							st.sendSessionPromptToSessionRPC(s, repo, sessionID, retryEv.Text, atts, false)
						})
				}
			})
			var guidance string
			switch kind {
			case ChatErrorRateLimit:
				guidance = chatPickLoc(zh, "请求触发频率限制（429），等待倒计时结束或点击按钮立即重试。", "Rate limited (429). Wait for countdown or retry now.")
			case ChatErrorQuota:
				guidance = chatPickLoc(zh, "当前模型额度不足或配额已用尽，请前往 Settings 检查 Provider 账单或切换模型。", "Quota or billing limit reached. Open Provider Settings to check key or switch model.")
			case ChatErrorNetwork:
				guidance = chatPickLoc(zh, "网络连接中断或超时，请确认网络与代理正常后点击重试。", "Network connection interrupted or timed out. Check network/proxy and retry.")
			}
			if guidance != "" {
				myui.Text(guidance).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
			}
			if ev.Connection != nil && ev.Connection.Server != "" {
				connText := fmt.Sprintf("%s (%s)", ev.Connection.Server, string(ev.Connection.Status))
				if ev.Connection.Reason != nil && strings.TrimSpace(*ev.Connection.Reason) != "" {
					connText += " · " + strings.TrimSpace(*ev.Connection.Reason)
				}
				myui.Text(connText).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
			}
		})
}

// --- #108 Context-Aware Empty-Conversation Starter Cards ---

func renderContextStarterCards(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	st.mu.Lock()
	issues := append([]protocol.Issue(nil), st.RepoIssues...)
	st.mu.Unlock()
	if len(issues) == 0 && s != nil && s.Bridge != nil {
		issues = append(issues, s.Bridge.Board().Issues...)
	}
	cards := BuildContextStarterPrompts(repo, issues, zh)
	myui.Row().
		Label("chat-empty-examples").
		Style(style.Wrap(true), style.Align(style.Center), style.Justify(style.Center), style.Gap(6), style.Padding(4, 0, 0, 0)).
		Children(func() {
			for idx, card := range cards {
				c := card
				components.ActionButtonWithIcon(c.Icon, c.Title, components.ButtonSecondary, p).
					Label(fmt.Sprintf("chat-empty-example-%d", idx)).
					Style(style.Height(28), style.PaddingX(10)).
					OnClick(func() {
						st.ChatDraft.Set(c.Prompt)
						st.bump(s)
					})
			}
		})
}
