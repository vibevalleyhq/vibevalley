package dashboard

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type digestAsyncKey struct {
	boardSeq    int64
	issuesStamp int64
	reloadRev   uint64
}

type retroAsyncKey struct {
	boardSeq    int64
	issuesStamp int64
	window      protocol.RetroWindow
	reloadRev   uint64
}

func isBridgeUnattachedErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return msg == "bridge: embedded server not ready" || msg == "bridge: remote transport not connected"
}

func boardSeqGetter(s *state.App) func() int64 {
	if s == nil || s.Store == nil || s.Store.Board == nil {
		return func() int64 { return 0 }
	}
	return s.Store.Board.Select(func(b *protocol.BoardSlice) int64 { return b.Seq }).Get
}

func issuesStampGetter(s *state.App) func() int64 {
	if s == nil || s.Store == nil || s.Store.Stamps == nil {
		return func() int64 { return 0 }
	}
	return s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Issues }).Get
}

func appBridge(s *state.App) *bridge.Bridge {
	if s == nil {
		return nil
	}
	return s.Bridge
}

func boardSlicePeek(s *state.App) *protocol.BoardSlice {
	if s != nil && s.Store != nil && s.Store.Board != nil {
		snap := s.Store.Board.Peek()
		return &snap
	}
	return &protocol.BoardSlice{}
}

func sessionsSlicePeek(s *state.App) *protocol.SessionsSlice {
	if s != nil && s.Store != nil && s.Store.Sessions != nil {
		snap := s.Store.Sessions.Peek()
		return &snap
	}
	return &protocol.SessionsSlice{}
}

type digestAsyncInput struct {
	key      digestAsyncKey
	board    *protocol.BoardSlice
	sessions *protocol.SessionsSlice
}

type retroAsyncInput struct {
	key   retroAsyncKey
	board *protocol.BoardSlice
}

func fetchMorningDigest(parentCtx context.Context, b *bridge.Bridge, board *protocol.BoardSlice, sessions *protocol.SessionsSlice) (protocol.MorningDigest, error) {
	if b == nil {
		return deriveMorningDigestFromSlices(board, sessions), nil
	}
	ctx, cancel := context.WithTimeout(parentCtx, 3*time.Second)
	defer cancel()
	got, err := b.Call(ctx, protocol.OpIssueDigestGet, protocol.IssueDigestGetInput{})
	if err != nil {
		if isBridgeUnattachedErr(err) {
			return deriveMorningDigestFromSlices(board, sessions), nil
		}
		return protocol.MorningDigest{}, err
	}
	if got.GeneratedAt == 0 && len(got.RepoHealth) == 0 && len(got.Triage) == 0 &&
		len(got.Progress.CompletedRecent) == 0 && got.Progress.RunsTotal == 0 {
		return deriveMorningDigestFromSlices(board, sessions), nil
	}
	return got, nil
}

func fetchRetroReport(parentCtx context.Context, b *bridge.Bridge, board *protocol.BoardSlice, win protocol.RetroWindow) (protocol.IssueRetroReport, error) {
	var issues []protocol.Issue
	if board != nil {
		issues = board.Issues
	}
	if b == nil {
		return core.IssueRetro(issues, win, time.Now().UnixMilli()), nil
	}
	wCopy := win
	ctx, cancel := context.WithTimeout(parentCtx, 3*time.Second)
	defer cancel()
	got, err := b.Call(ctx, protocol.OpIssueRetroGet, protocol.IssueRetroGetInput{Window: &wCopy})
	if err != nil {
		if isBridgeUnattachedErr(err) {
			return core.IssueRetro(issues, win, time.Now().UnixMilli()), nil
		}
		return protocol.IssueRetroReport{}, err
	}
	if got.Window == "" && got.CompletedCount == 0 && len(got.ByRepo) == 0 && len(got.ByAgent) == 0 &&
		got.CompletionRatePct == nil && got.CycleTime.MedianMs == nil && got.ReworkRatePct == nil {
		return core.IssueRetro(issues, win, time.Now().UnixMilli()), nil
	}
	return got, nil
}

func (st *Page) newDigestAsync(s *state.App) *myui.Async[protocol.MorningDigest] {
	boardSeq := boardSeqGetter(s)
	issuesStamp := issuesStampGetter(s)
	reloadRev := st.ensureDigestReloadRev()
	b := appBridge(s)
	return myui.NewAsyncFunc(func() digestAsyncInput {
		return digestAsyncInput{
			key: digestAsyncKey{
				boardSeq:    boardSeq(),
				issuesStamp: issuesStamp(),
				reloadRev:   reloadRev.Get(),
			},
			board:    boardSlicePeek(s),
			sessions: sessionsSlicePeek(s),
		}
	}, func(parentCtx context.Context, in digestAsyncInput) (protocol.MorningDigest, error) {
		return fetchMorningDigest(parentCtx, b, in.board, in.sessions)
	}, func(a, b digestAsyncInput) bool { return a.key == b.key })
}

func (st *Page) newRetroAsync(s *state.App) *myui.Async[protocol.IssueRetroReport] {
	boardSeq := boardSeqGetter(s)
	issuesStamp := issuesStampGetter(s)
	winSig := st.ensureRetroWindowSig()
	reloadRev := st.ensureRetroReloadRev()
	b := appBridge(s)
	return myui.NewAsyncFunc(func() retroAsyncInput {
		win := winSig.Get()
		if win == "" {
			win = protocol.RetroWindowDays7
		}
		return retroAsyncInput{
			key: retroAsyncKey{
				boardSeq:    boardSeq(),
				issuesStamp: issuesStamp(),
				window:      win,
				reloadRev:   reloadRev.Get(),
			},
			board: boardSlicePeek(s),
		}
	}, func(parentCtx context.Context, in retroAsyncInput) (protocol.IssueRetroReport, error) {
		return fetchRetroReport(parentCtx, b, in.board, in.key.window)
	}, func(a, b retroAsyncInput) bool { return a.key == b.key })
}

func renderDashboardAsyncLoadingCard(s *state.App, p design.Palette, section string) {
	myui.Row().
		Label("dashboard-async-loading-"+section).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(14, 16, 14, 16),
			style.Gap(10),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.Spinner(14, p.Muted)
			design.Text(locales.DashboardLoadingDashboardData(), design.RoleMuted, p)
		})
}

func renderDashboardAsyncErrorCard(s *state.App, p design.Palette, section string, err error, reset func()) {
	msg := locales.SettingsFailedToLoadData()
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		msg = err.Error()
	}
	myui.Row().
		Label("dashboard-async-error-"+section).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12, 16, 12, 16),
			style.Gap(12),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.WarnSoft),
			style.BorderWidth(1),
			style.BorderColor(p.Berry),
		).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
				design.Icon("warn", 14, p.Berry)
				design.Text(msg, design.RoleMuted, p, style.TextColor(p.Berry), style.Grow(1), style.MinWidth(0))
			})
			design.ActionButton(locales.ChatRetry(), design.ButtonSecondary, p).
				Label("dashboard-async-retry-" + section).
				OnClick(reset)
		})
}

func renderDashboardAsyncPendingPill(s *state.App, p design.Palette, section string) {
	myui.Row().
		Label("dashboard-async-pending-"+section).
		Style(style.Gap(6), style.Align(style.Center)).
		Children(func() {
			design.Spinner(12, p.Muted)
			design.Text(locales.SettingsUpdating(), design.RoleCaption, p, style.TextColor(p.Muted))
		})
}

func renderDashboardAsyncSection[T any](
	s *state.App,
	p design.Palette,
	section string,
	data *myui.Async[T],
	render func(T),
) {
	if data == nil {
		return
	}
	myui.Errored(func(err error, reset func()) {
		renderDashboardAsyncErrorCard(s, p, section, err, reset)
	}, func() {
		myui.Loading(func() {
			renderDashboardAsyncLoadingCard(s, p, section)
		}, func() {
			myui.Show(func() bool {
				return myui.IsPending(func() { _ = data.Get() })
			}, func() {
				renderDashboardAsyncPendingPill(s, p, section)
			})
			myui.Dynamic(func() {
				v := data.Get()
				render(v)
			})
		})
	})
}
