package channels

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// Render mounts the 2-column Papertrails Channels layout (sidebar +
// right timeline/issues/crons pane + optional right drawer, QuickSwitcher, Promote Issue modal, and EmojiPicker).
func (pg *Page) Render(s *state.App) {
	if s == nil {
		return
	}
	p := s.Env.Palette

	// Mounted once per visit so the composer TextArea and timeline ScrollView survive s.Bump() refreshes.
	ex := pg.getExtra()
	var collabSeqMemo *myui.Memo[int64]
	if s.Store != nil && s.Store.Collab != nil {
		collabSeqMemo = s.Store.Collab.Select(func(c *protocol.CollabSlice) int64 { return c.Seq })
	}
	type channelLoadKey struct {
		activeID  string
		collabSeq int64
	}
	myui.Watch(func() channelLoadKey {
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
		return channelLoadKey{activeID: snap.ActiveID, collabSeq: seq}
	}, func(k, _ channelLoadKey) {
		snap := pg.snapshotChannelView(s)
		pg.ensureChannelBindingMetaLoaded(s, ex)
		pg.ensureChannelMessagesLoaded(s, snap.ActiveID, snap.ActiveCh, k.collabSeq)
	})
	pg.mountStampWatchers(s, ex)
	open := pg.RightPanelOpenSig()
	window := myui.Current().Size()
	myui.Box().
		Label("channels-view").
		Style(style.Grow(1), style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Height(style.Percent(100))).
				Children(func() {
					myui.Show(func() bool {
						return !open.Get() || window.Get().Width >= 1040
					}, func() {
						pg.renderChannelSidebar(s, p)
					})
					pg.renderChannelTimelinePane(s, p)
				})

			pg.renderChannelPromoteIssueDialog(s, p)
		})
}

func (pg *Page) mountStampWatchers(s *state.App, ex *channelComposerExtra) {
	if s == nil || s.Store == nil || s.Store.Stamps == nil {
		return
	}
	channelsStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Channels })
	myui.Watch(channelsStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			snap := pg.snapshotChannelView(s)
			if snap.ActiveID != "" {
				delete(ex.channelMessagesFetched, snap.ActiveID)
				pg.ensureChannelMessagesLoaded(s, snap.ActiveID, snap.ActiveCh, snap.Collab.Seq)
			}
			bumpIntSignal(ex.timelineRev)
			pg.bump(s)
		}
	})
	agentsStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Agents })
	myui.Watch(agentsStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			getChannelUX(ex).bindingMetaLoaded = false
			pg.ensureChannelBindingMetaLoaded(s, ex)
		}
	})
	reposStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Repos })
	myui.Watch(reposStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			getChannelUX(ex).bindingMetaLoaded = false
			pg.ensureChannelBindingMetaLoaded(s, ex)
		}
	})
}
