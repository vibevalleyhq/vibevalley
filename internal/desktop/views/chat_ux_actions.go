package views

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/gui/components/biz/chat"
	"vibevalley.dev/vibevalley/locales"
)

func renderChatContextTelemetryDock(p components.Palette, s *shell.Shell, st *projectsViewState) {
	myui.Dynamic(func() {
		if s != nil {
			trackSeqSig(s.SessionsSeq)
		}
		if st.feedRev != nil {
			_ = st.feedRev.Get()
		}
		snap := st.snapshotSessionPane(s)
		zh := s != nil && s.Locale == protocol.LocaleZh
		sid := snap.ActiveSessionID
		chat.ContextTelemetryBanner(p, snap.ComposerOpts.Telemetry, zh, sid != "", func() {
			st.compactSessionRPC(s, sid)
		})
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
	tel := st.sessionDerivedByID(sid).telemetry
	zh := s != nil && s.Locale == protocol.LocaleZh
	chat.ContextPctPill(p, tel, zh, func() {
		st.mu.Lock()
		st.TelemetryOpen = !st.TelemetryOpen
		st.mu.Unlock()
		st.bumpDomains(s, projDomainComposer)
	})
}

func (st *projectsViewState) respondPermissionOptimistic(s *shell.Shell, sessionID string, req protocol.SessionPermissionRequest, decision protocol.SessionPermissionDecision, reason string) bool {
	recordOptimisticPermission(st, sessionID, req, decision)
	ok := st.respondPermissionRPC(s, sessionID, req.RequestId, decision, reason)
	if !ok {
		clearOptimisticPermission(st, req.RequestId)
		st.bumpDomains(s, projDomainFeed)
	}
	return ok
}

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
			st.bumpDomains(s, projDomainFeed)
		}
	})
}

// SetChatSelectionForTest sets active text selection state for deterministic UI tests.
func SetChatSelectionForTest(w *Workbench, s *shell.Shell, sessionID, text string) {
	st := projectsStateFor(w)
	ux := chatUXFor(st)
	ux.mu.Lock()
	ux.selectionText = strings.TrimSpace(text)
	ux.selectionSessionID = sessionID
	ux.selectionShareCfg = ShareCardConfig{Text: strings.TrimSpace(text)}
	ux.mu.Unlock()
	st.bumpDomains(s, projDomainFeed)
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
		st.bumpDomains(s, projDomainFeed)
	}
	chat.SelectionToolbar(p, sel, zh, func() {
		quoted := "> " + strings.ReplaceAll(sel, "\n", "\n> ") + "\n\n"
		cur := st.ChatDraft.Peek()
		if strings.TrimSpace(cur) != "" {
			quoted = cur + "\n\n" + quoted
		}
		st.ChatDraft.Set(quoted)
		clearSel()
	}, func() {
		cfg := shareCfg
		cfg.Text = sel
		clearSel()
		openShareCardStudio(s, cfg)
	}, func() {
		platform.ClipboardWrite(sel)
		clearSel()
	}, clearSel)
}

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
					st.wakeDomainsFromBackground(s, projDomainFeed)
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
	connText := ""
	if ev.Connection != nil && ev.Connection.Server != "" {
		connText = fmt.Sprintf("%s (%s)", ev.Connection.Server, string(ev.Connection.Status))
		if ev.Connection.Reason != nil && strings.TrimSpace(*ev.Connection.Reason) != "" {
			connText += " · " + strings.TrimSpace(*ev.Connection.Reason)
		}
	}
	showSettings := (ev.Fix != nil || kind == ChatErrorQuota) && s != nil
	fixLbl := chatPickLoc(zh, "前往配置 Provider", "Provider Settings")
	if ev.Fix != nil && kind != ChatErrorQuota {
		fixLbl = chatPickLoc(zh, "前往设置", "Settings")
	}
	var onRetry func()
	retryLbl := locales.ChatRetry()
	if lastUserEv != nil {
		retryEv := *lastUserEv
		if kind == ChatErrorRateLimit && retryRem > 0 {
			retryLbl = fmt.Sprintf("%s (%ds)", locales.ChatRetry(), retryRem)
		}
		onRetry = func() {
			var atts []string
			if retryEv.Attachments != nil {
				atts = append(atts, (*retryEv.Attachments)...)
			}
			st.sendSessionPromptToSessionRPC(s, repo, sessionID, retryEv.Text, atts, false)
		}
	}
	chat.ErrorBanner(p, chat.ErrorBannerProps{
		Seq:            ev.Seq,
		Kind:           kind,
		Badge:          badge,
		Summary:        ev.Summary(),
		ConnectionInfo: connText,
		ShowSettings:   showSettings,
		SettingsLabel:  fixLbl,
		CanRetry:       lastUserEv != nil,
		RetryLabel:     retryLbl,
		Zh:             zh,
		OnOpenSettings: func() {
			if s != nil {
				s.Navigate(string(shell.RouteSettings))
			}
		},
		OnRetry: onRetry,
	})
}
