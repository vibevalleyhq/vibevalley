package channels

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

func isBridgeUnattachedErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return msg == "bridge: embedded server not ready" || msg == "bridge: remote transport not connected"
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
		agents, err := b.Call(ctx, protocol.OpAgentList, protocol.NoInput{})
		if err != nil {
			if isBridgeUnattachedErr(err) {
				return bindingMetaAsyncResult{}, nil
			}
			return bindingMetaAsyncResult{}, err
		}
		repos, err := b.Call(ctx, protocol.OpRepoList, protocol.NoInput{})
		if err != nil {
			if isBridgeUnattachedErr(err) {
				return bindingMetaAsyncResult{agents: agents}, nil
			}
			return bindingMetaAsyncResult{}, err
		}
		return bindingMetaAsyncResult{agents: agents, repos: repos}, nil
	})
}

func renderChannelBindingErrorBanner(s *state.App, p design.Palette, err error, reset func()) {
	zh := isChannelZh(s)
	msg := design.PickLocale(zh, "加载频道成员与仓库失败，请重试。", "Failed to load agents & repositories.")
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		msg = err.Error()
	}
	myui.Row().
		Label("channel-binding-async-error").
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
			design.ActionButton(design.PickLocale(zh, "重试", "Retry"), design.ButtonSecondary, p).
				Label("channel-binding-async-retry").
				OnClick(reset)
		})
}

func (pg *Page) mountChannelsAsync(s *state.App, ex *channelComposerExtra) {
	if s == nil {
		return
	}
	p := s.Env.Palette
	bindingAsync := pg.newBindingMetaAsync(s, ex)
	ex.bindingAsync = bindingAsync
	myui.OnCleanup(func() {
		if ex.bindingAsync == bindingAsync {
			ex.bindingAsync = nil
		}
	})
	myui.Errored(func(err error, reset func()) {
		renderChannelBindingErrorBanner(s, p, err, reset)
	}, func() {
		myui.WatchFunc(bindingAsync.Get, func(_, _ bindingMetaAsyncResult) {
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
