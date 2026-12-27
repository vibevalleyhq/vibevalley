package board

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type boardReposAsyncKey struct {
	reposStamp int64
	reloadRev  uint64
}

type boardTriageAsyncKey struct {
	issuesStamp int64
	reloadRev   uint64
}

type boardChatAsyncKey struct {
	open          bool
	channelID     string
	channelsStamp int64
	reloadRev     uint64
}

type boardChatAsyncResult struct {
	channelID string
	messages  []protocol.ChatMessage
}

func isBridgeUnattachedErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return msg == "bridge: embedded server not ready" || msg == "bridge: remote transport not connected"
}

func boardStampGetter(s *state.App, sel func(*protocol.DomainStamps) int64) func() int64 {
	if s == nil || s.Store == nil || s.Store.Stamps == nil {
		return func() int64 { return 0 }
	}
	return s.Store.Stamps.Select(sel).Get
}

func boardBridge(s *state.App) *bridge.Bridge {
	if s == nil {
		return nil
	}
	return s.Bridge
}

func bumpBoardSignal(sig *myui.Signal[uint64]) {
	if sig != nil {
		sig.Set(sig.Peek() + 1)
	}
}

func fetchBoardRepos(parentCtx context.Context, b *bridge.Bridge) ([]protocol.RepoSummary, error) {
	if b == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
	defer cancel()
	repos, err := b.Call(ctx, protocol.OpRepoList, protocol.NoInput{})
	if err != nil {
		if isBridgeUnattachedErr(err) {
			return nil, nil
		}
		return nil, err
	}
	return repos, nil
}

func fetchBoardTriage(parentCtx context.Context, b *bridge.Bridge) ([]protocol.BacklogTriageSuggestion, error) {
	if b == nil {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
	defer cancel()
	items, err := b.Call(ctx, protocol.OpIssueTriageList, protocol.NoInput{})
	if err != nil {
		if isBridgeUnattachedErr(err) {
			return nil, nil
		}
		return nil, err
	}
	return items, nil
}

func fetchIssueChatMessages(parentCtx context.Context, b *bridge.Bridge, channelID string) ([]protocol.ChatMessage, error) {
	if b == nil || strings.TrimSpace(channelID) == "" {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
	defer cancel()
	msgs, err := b.Call(ctx, protocol.OpChannelMessageList, protocol.ChannelMessageListInput{
		Id: channelID,
	})
	if err != nil {
		if isBridgeUnattachedErr(err) {
			return nil, nil
		}
		return nil, err
	}
	return msgs, nil
}

func (pg *Page) newReposAsync(s *state.App, ps *boardParityState) *myui.Async[[]protocol.RepoSummary] {
	reposStamp := boardStampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Repos })
	reloadRev := ps.reposReloadRev
	b := boardBridge(s)
	live := s != nil && s.IsLiveUI()
	return myui.NewAsync(func() boardReposAsyncKey {
		return boardReposAsyncKey{
			reposStamp: reposStamp(),
			reloadRev:  reloadRev.Get(),
		}
	}, func(parentCtx context.Context, key boardReposAsyncKey) ([]protocol.RepoSummary, error) {
		if b == nil || (!live && key.reposStamp == 0 && key.reloadRev == 0) {
			return nil, nil
		}
		return fetchBoardRepos(parentCtx, b)
	})
}

func (pg *Page) newTriageAsync(s *state.App, ex *boardExtraState) *myui.Async[[]protocol.BacklogTriageSuggestion] {
	issuesStamp := boardStampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Issues })
	reloadRev := ex.triageReloadRev
	b := boardBridge(s)
	live := s != nil && s.IsLiveUI()
	return myui.NewAsync(func() boardTriageAsyncKey {
		return boardTriageAsyncKey{
			issuesStamp: issuesStamp(),
			reloadRev:   reloadRev.Get(),
		}
	}, func(parentCtx context.Context, key boardTriageAsyncKey) ([]protocol.BacklogTriageSuggestion, error) {
		if b == nil || (!live && key.issuesStamp == 0 && key.reloadRev == 0) {
			return nil, nil
		}
		return fetchBoardTriage(parentCtx, b)
	})
}

func (pg *Page) newIssueChatAsync(s *state.App, ps *boardParityState) *myui.Async[boardChatAsyncResult] {
	channelsStamp := boardStampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Channels })
	openSig := ps.chatOpenSig
	chSig := ps.chatChannelSig
	reloadRev := ps.chatReloadRev
	b := boardBridge(s)
	return myui.NewAsync(func() boardChatAsyncKey {
		return boardChatAsyncKey{
			open:          openSig.Get(),
			channelID:     chSig.Get(),
			channelsStamp: channelsStamp(),
			reloadRev:     reloadRev.Get(),
		}
	}, func(parentCtx context.Context, key boardChatAsyncKey) (boardChatAsyncResult, error) {
		if b == nil || !key.open || strings.TrimSpace(key.channelID) == "" {
			return boardChatAsyncResult{channelID: key.channelID}, nil
		}
		msgs, err := fetchIssueChatMessages(parentCtx, b, key.channelID)
		if err != nil {
			return boardChatAsyncResult{channelID: key.channelID}, err
		}
		return boardChatAsyncResult{channelID: key.channelID, messages: msgs}, nil
	})
}

func renderBoardAsyncErrorBanner(s *state.App, p design.Palette, section string, err error, reset func()) {
	msg := locales.BoardFailedToSyncBoardData()
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		msg = err.Error()
	}
	myui.Row().
		Label("board-async-error-"+section).
		Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.Padding(6, 12, 6, 12),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.WarnSoft),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Berry),
		).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
				design.Icon("warn", 13, p.Berry)
				design.Text(msg, design.RoleCaption, p, style.TextColor(p.Berry), style.Grow(1), style.MinWidth(0))
			})
			design.ActionButton(locales.ChatRetry(), design.ButtonSecondary, p).
				Label("board-async-retry-" + section).
				OnClick(reset)
		})
}

// mountBoardAsync mounts reactive myui.NewAsync subscriptions for repos, backlog triage,
// and the issue orchestrator chat drawer keyed on DomainStamps and page reload signals.
func (pg *Page) mountBoardAsync(s *state.App) {
	if s == nil {
		return
	}
	p := s.Env.Palette
	ex := pg.ensureExtra()
	ps := ensureBoardParity(ex)

	reposAsync := pg.newReposAsync(s, ps)
	triageAsync := pg.newTriageAsync(s, ex)
	chatAsync := pg.newIssueChatAsync(s, ps)
	ps.chatAsync = chatAsync
	myui.OnCleanup(func() {
		if ps.chatAsync == chatAsync {
			ps.chatAsync = nil
		}
	})

	myui.Errored(func(err error, reset func()) {
		renderBoardAsyncErrorBanner(s, p, "repos", err, reset)
	}, func() {
		myui.WatchFunc(reposAsync.Get, func(repos, _ []protocol.RepoSummary) {
			if repos != nil {
				ps.repos = repos
				ex.bumpModalMeta(s)
				ex.bumpChrome(s)
			}
		}, nil)
	})
	myui.Errored(func(err error, reset func()) {
		renderBoardAsyncErrorBanner(s, p, "triage", err, reset)
	}, func() {
		myui.WatchFunc(triageAsync.Get, func(items, _ []protocol.BacklogTriageSuggestion) {
			if items != nil {
				ex.triageItems = items
				ex.bumpChrome(s)
			}
		}, nil)
	})
	myui.Errored(func(err error, reset func()) {
		renderBoardAsyncErrorBanner(s, p, "chat", err, reset)
	}, func() {
		myui.WatchFunc(chatAsync.Get, func(res, _ boardChatAsyncResult) {
			if strings.TrimSpace(res.channelID) != "" && res.messages != nil {
				ps.chatMessages[res.channelID] = res.messages
				ex.bumpModalMeta(s)
			}
		}, nil)
	})
}
