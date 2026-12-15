package projects

import (
	"fmt"
	"math"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func renderChatContextTelemetryDock(p design.Palette, s *shell.Shell, pg *Page) {
	myui.Dynamic(func() {
		if s != nil {
			shell.TrackSeqSig(s.SessionsSeq)
		}
		if pg.domains != nil && pg.domains.FeedRev != nil {
			_ = pg.domains.FeedRev.Get()
		}
		snap := pg.snapshotSessionPane(s)
		zh := s != nil && s.Locale == protocol.LocaleZh
		sid := snap.ActiveSessionID
		chat.ContextUsageBar(p, chat.ContextUsageBarProps{
			Mode:       chat.ContextUsageBanner,
			Telemetry:  snap.ComposerOpts.Telemetry,
			CanCompact: sid != "",
			Zh:         zh,
			OnCompact: func() {
				pg.compactSessionRPC(s, sid)
			},
		})
	})
}

func (pg *Page) respondPermissionOptimistic(s *shell.Shell, sessionID string, req protocol.SessionPermissionRequest, decision protocol.SessionPermissionDecision, reason string) bool {
	recordOptimisticPermission(pg, sessionID, req, decision)
	ok := pg.respondPermissionRPC(s, sessionID, req.RequestId, decision, reason)
	if !ok {
		clearOptimisticPermission(pg, req.RequestId)
		pg.bumpDomains(s, DomainFeed)
	}
	return ok
}

func attachChatSelectionCapture(el myui.Element, s *shell.Shell, pg *Page, opts ChatFeedOptions, ev protocol.SessionEvent) {
	el.OnPointer(func(pev myui.PointerEvent) {
		if pev.Kind != myui.PointerRelease {
			return
		}
		sel := extractSelectedText(el)
		ux := chatUXFor(pg)
		ux.mu.Lock()
		changed := ux.selectionText != sel || ux.selectionSessionID != opts.SessionID
		ux.selectionText = sel
		ux.selectionSessionID = opts.SessionID
		if sel != "" {
			if ev.Type == protocol.SessionEventTypeUserMessage {
				ux.selectionSource = fmt.Sprintf("User · #%d", ev.Seq)
			} else {
				ux.selectionSource = fmt.Sprintf("Assistant · #%d", ev.Seq)
			}
			ux.selectionShareReq = buildChatMessageShareRequest(opts, ev, sel, nil, "")
		} else {
			ux.selectionSource = ""
		}
		ux.mu.Unlock()
		if changed {
			pg.bumpDomains(s, DomainFeed)
		}
	})
}

func renderChatSelectionToolbar(p design.Palette, s *shell.Shell, pg *Page) {
	ux := chatUXFor(pg)
	ux.mu.Lock()
	sel := ux.selectionText
	selSource := ux.selectionSource
	selSessionID := ux.selectionSessionID
	shareReq := ux.selectionShareReq
	ux.mu.Unlock()
	if sel == "" {
		return
	}
	zh := s != nil && s.Locale == protocol.LocaleZh
	clearSel := func() {
		ux.mu.Lock()
		ux.selectionText = ""
		ux.selectionSource = ""
		ux.mu.Unlock()
		pg.bumpDomains(s, DomainFeed)
	}
	chat.SelectionToolbar(p, sel, zh, func() {
		setComposerQuote(pg, selSessionID, sel, selSource)
		ux.mu.Lock()
		ux.selectionText = ""
		ux.selectionSource = ""
		ux.mu.Unlock()
		pg.bumpDomains(s, DomainComposer|DomainFeed)
		pg.focusComposerInput()
	}, func() {
		req := shareReq
		req.Text = sel
		clearSel()
		pg.openShareCard(s, req)
	}, func() {
		platform.ClipboardWrite(sel)
		clearSel()
	}, clearSel)
}

type retryKey struct {
	sessionID string
	seq       int64
}

// Keep the deadline across virtual list remounts. Only mounted rows need a timer.
func rateLimitCountdown(pg *Page, key retryKey, secs int) *myui.Signal[int] {
	c := myui.Current()
	ux := chatUXFor(pg)
	ux.mu.Lock()
	deadline, ok := ux.retryDeadlines[key]
	if !ok {
		deadline = c.Now().Add(time.Duration(secs) * time.Second)
		ux.retryDeadlines[key] = deadline
	}
	ux.mu.Unlock()
	remaining := func() int { return max(0, int(math.Ceil(deadline.Sub(c.Now()).Seconds()))) }
	sig := myui.NewSignal(remaining())
	var cancel func()
	var tick func()
	tick = func() {
		sig.Set(remaining())
		if sig.Peek() > 0 {
			cancel = c.After(min(time.Second, deadline.Sub(c.Now())), tick)
		}
	}
	if sig.Peek() > 0 {
		cancel = c.After(min(time.Second, deadline.Sub(c.Now())), tick)
		myui.OnCleanup(func() { cancel() })
	}
	return sig
}

func renderEnhancedChatErrorBanner(p design.Palette, s *shell.Shell, pg *Page, repo *RepoEntry, sessionID string, ev protocol.SessionEvent, lastUserEv *protocol.SessionEvent) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	kind := chat.ClassifyError(ev.Text)
	var cooldown *myui.Signal[int]
	if secs, ok := chat.ParseRetryAfterSeconds(ev.Text); ok {
		cooldown = rateLimitCountdown(pg, retryKey{sessionID, ev.Seq}, secs)
	}
	connText := ""
	if ev.Connection != nil && ev.Connection.Server != "" {
		connText = fmt.Sprintf("%s (%s)", ev.Connection.Server, string(ev.Connection.Status))
		if ev.Connection.Reason != nil && strings.TrimSpace(*ev.Connection.Reason) != "" {
			connText += " · " + strings.TrimSpace(*ev.Connection.Reason)
		}
	}
	showSettings := (ev.Fix != nil || kind == chat.ErrorQuota) && s != nil
	fixLbl := design.PickLocale(zh, "前往配置", "Settings")
	if kind == chat.ErrorQuota {
		fixLbl = design.PickLocale(zh, "供应商配置", "Providers")
	}
	var onRetry func()
	retryLbl := locales.ChatRetry()
	if lastUserEv != nil {
		retryEv := *lastUserEv
		onRetry = func() {
			var atts []string
			if retryEv.Attachments != nil {
				atts = append(atts, (*retryEv.Attachments)...)
			}
			pg.sendSessionPromptToSessionRPC(s, repo, sessionID, retryEv.Text, atts, false)
		}
	}
	summary, rawDetail := chat.HumanizeRuntimeError(kind, ev.Summary(), zh)
	detailKey := fmt.Sprintf("err-detail:%d", ev.Seq)
	pg.mu.Lock()
	detailOpen := pg.ChatExpandedKeys[detailKey]
	pg.mu.Unlock()

	chat.RunStatusAlert(p, chat.RunStatusAlertProps{
		Seq:            ev.Seq,
		Kind:           kind,
		Summary:        summary,
		Detail:         rawDetail,
		ConnectionInfo: connText,
		RetryAfterSig:  cooldown,
		DetailOpen:     detailOpen,
		OnToggleDetail: func() {
			pg.toggleChatExpandedKey(s, detailKey)
		},
		ShowSettings:  showSettings,
		SettingsLabel: fixLbl,
		CanRetry:      lastUserEv != nil,
		RetryLabel:    retryLbl,
		Zh:            zh,
		OnOpenSettings: func() {
			if s != nil {
				s.Navigate(string(shell.RouteSettings))
			}
		},
		OnRetry: onRetry,
	})
}
