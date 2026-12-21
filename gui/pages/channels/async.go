package channels

import (
	"context"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type channelLoadPhase uint8

const (
	channelLoadIdle channelLoadPhase = iota
	channelLoadInFlight
	channelLoadReady
)

type bindingMetaAsyncKey struct {
	agentsStamp int64
	reposStamp  int64
	reloadRev   uint64
}

type bindingMetaAsyncResult struct {
	agents []protocol.Agent
	repos  []protocol.RepoSummary
}

type channelMessagesLoadKey struct {
	activeID      string
	collabSeq     int64
	channelsStamp int64
	reloadRev     uint64
}

func channelStampGetter(s *state.App, sel func(*protocol.DomainStamps) int64) func() int64 {
	if s == nil || s.Store == nil || s.Store.Stamps == nil {
		return func() int64 { return 0 }
	}
	return s.Store.Stamps.Select(sel).Get
}

func channelBridge(s *state.App) *bridge.Bridge {
	if s == nil {
		return nil
	}
	return s.Bridge
}

func (pg *Page) newBindingMetaAsync(s *state.App, ex *channelComposerExtra) *myui.Async[bindingMetaAsyncResult] {
	agentsStamp := channelStampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Agents })
	reposStamp := channelStampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Repos })
	reloadRev := ex.bindingMetaReloadRev
	b := channelBridge(s)
	return myui.NewAsync(func() bindingMetaAsyncKey {
		return bindingMetaAsyncKey{
			agentsStamp: agentsStamp(),
			reposStamp:  reposStamp(),
			reloadRev:   reloadRev.Get(),
		}
	}, func(parentCtx context.Context, _ bindingMetaAsyncKey) (bindingMetaAsyncResult, error) {
		if b == nil {
			return bindingMetaAsyncResult{}, nil
		}
		ctx, cancel := context.WithTimeout(parentCtx, 10*time.Second)
		defer cancel()
		agents, _ := b.Call(ctx, protocol.OpAgentList, protocol.NoInput{})
		repos, _ := b.Call(ctx, protocol.OpRepoList, protocol.NoInput{})
		return bindingMetaAsyncResult{agents: agents, repos: repos}, nil
	})
}

func (pg *Page) mountChannelsAsync(s *state.App, ex *channelComposerExtra) {
	if s == nil {
		return
	}
	bindingAsync := pg.newBindingMetaAsync(s, ex)
	myui.Errored(func(error, func()) {}, func() {
		myui.WatchFunc(bindingAsync.Get, func(res, _ bindingMetaAsyncResult) {
			u := getChannelUX(ex)
			u.cachedAgents = res.agents
			u.cachedRepos = res.repos
			pg.bump(s)
		}, nil)
	})

	var collabSeqMemo *myui.Memo[int64]
	if s.Store != nil && s.Store.Collab != nil {
		collabSeqMemo = s.Store.Collab.Select(func(c *protocol.CollabSlice) int64 { return c.Seq })
	}
	channelsStamp := channelStampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Channels })
	reloadRev := ex.messagesReloadRev
	myui.Watch(func() channelMessagesLoadKey {
		pg.track(s)
		trackChannelTimeline(s, ex.timelineRev)
		seq := int64(0)
		if collabSeqMemo != nil {
			seq = collabSeqMemo.Get()
		}
		snap := pg.snapshotChannelView(s)
		if snap.Collab.Seq > seq {
			seq = snap.Collab.Seq
		}
		return channelMessagesLoadKey{
			activeID:      snap.ActiveID,
			collabSeq:     seq,
			channelsStamp: channelsStamp(),
			reloadRev:     reloadRev.Get(),
		}
	}, func(k, prev channelMessagesLoadKey) {
		snap := pg.snapshotChannelView(s)
		if k.channelsStamp > 0 && k.channelsStamp != prev.channelsStamp && snap.ActiveID != "" {
			delete(ex.channelMessagesFetched, snap.ActiveID)
			delete(ex.channelLoadState, snap.ActiveID)
		}
		pg.syncChannelMessages(s, snap.ActiveID, snap.ActiveCh, k.collabSeq, k.channelsStamp)
		if k.channelsStamp > 0 && k.channelsStamp != prev.channelsStamp {
			bumpIntSignal(ex.timelineRev)
			pg.bump(s)
		}
	})
}
