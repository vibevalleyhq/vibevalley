package channels

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
)

// Render mounts the 2-column Papertrails Channels layout (sidebar +
// right timeline/issues/crons pane + optional right drawer, QuickSwitcher, Promote Issue modal, and EmojiPicker).
func (pg *Page) Render(s *shell.Shell) {
	if s == nil {
		return
	}
	p := s.Env.Palette

	// Mounted once per visit so the composer TextArea and timeline ScrollView survive s.Bump() refreshes.
	ex := pg.getExtra()
	type channelLoadKey struct {
		activeID  string
		collabSeq int64
	}
	myui.Watch(func() channelLoadKey {
		pg.track(s)
		trackChannelTimeline(s, ex.timelineRev)
		snap := pg.snapshotChannelView(s)
		return channelLoadKey{activeID: snap.ActiveID, collabSeq: snap.Collab.Seq}
	}, func(k, _ channelLoadKey) {
		snap := pg.snapshotChannelView(s)
		pg.ensureChannelMemberProfilesFresh(s, ex, snap.ActiveCh)
		pg.ensureChannelMessagesLoaded(s, snap.ActiveID, snap.ActiveCh, k.collabSeq)
	})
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
