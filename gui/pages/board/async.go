package board

import (
	"context"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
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

func (pg *Page) newReposAsync(s *state.App, ps *boardParityState) *myui.Async[[]protocol.RepoSummary] {
	reposStamp := boardStampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Repos })
	reloadRev := ps.reposReloadRev
	b := boardBridge(s)
	live := s != nil && s.IsAppRunning() && s.HasLiveWindow()
	return myui.NewAsync(func() boardReposAsyncKey {
		return boardReposAsyncKey{
			reposStamp: reposStamp(),
			reloadRev:  reloadRev.Get(),
		}
	}, func(parentCtx context.Context, key boardReposAsyncKey) ([]protocol.RepoSummary, error) {
		if b == nil || (!live && key.reposStamp == 0 && key.reloadRev == 0) {
			return nil, nil
		}
		ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
		defer cancel()
		repos, err := b.Call(ctx, protocol.OpRepoList, protocol.NoInput{})
		if err != nil {
			return nil, nil
		}
		return repos, nil
	})
}

func (pg *Page) newTriageAsync(s *state.App, ex *boardExtraState) *myui.Async[[]protocol.BacklogTriageSuggestion] {
	issuesStamp := boardStampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Issues })
	reloadRev := ex.triageReloadRev
	b := boardBridge(s)
	live := s != nil && s.IsAppRunning() && s.HasLiveWindow()
	return myui.NewAsync(func() boardTriageAsyncKey {
		return boardTriageAsyncKey{
			issuesStamp: issuesStamp(),
			reloadRev:   reloadRev.Get(),
		}
	}, func(parentCtx context.Context, key boardTriageAsyncKey) ([]protocol.BacklogTriageSuggestion, error) {
		if b == nil || (!live && key.issuesStamp == 0 && key.reloadRev == 0) {
			return nil, nil
		}
		ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
		defer cancel()
		items, err := b.Call(ctx, protocol.OpIssueTriageList, protocol.NoInput{})
		if err != nil {
			return nil, nil
		}
		return items, nil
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
		ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
		defer cancel()
		msgs, err := b.Call(ctx, protocol.OpChannelMessageList, protocol.ChannelMessageListInput{
			Id: key.channelID,
		})
		if err != nil {
			return boardChatAsyncResult{channelID: key.channelID}, nil
		}
		return boardChatAsyncResult{channelID: key.channelID, messages: msgs}, nil
	})
}

// mountBoardAsync mounts reactive myui.NewAsync subscriptions for repos, backlog triage,
// and the issue orchestrator chat drawer keyed on DomainStamps and page reload signals.
func (pg *Page) mountBoardAsync(s *state.App) {
	if s == nil {
		return
	}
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

	myui.Errored(func(error, func()) {}, func() {
		myui.WatchFunc(reposAsync.Get, func(repos, _ []protocol.RepoSummary) {
			if repos != nil {
				ps.repos = repos
				ex.bumpModalMeta(s)
				ex.bumpChrome(s)
			}
		}, nil)
		myui.WatchFunc(triageAsync.Get, func(items, _ []protocol.BacklogTriageSuggestion) {
			if items != nil {
				ex.triageItems = items
				ex.bumpChrome(s)
			}
		}, nil)
		myui.WatchFunc(chatAsync.Get, func(res, _ boardChatAsyncResult) {
			if strings.TrimSpace(res.channelID) != "" && res.messages != nil {
				ps.chatMessages[res.channelID] = res.messages
				ex.bumpModalMeta(s)
			}
		}, nil)
	})
}
