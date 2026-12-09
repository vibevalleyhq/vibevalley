package channels

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
)

// Render mounts the 2-column Papertrails Channels layout (left 288px sidebar +
// right timeline/issues/crons pane + optional right drawer, QuickSwitcher, Promote Issue modal, and EmojiPicker).
func (pg *Page) Render(s *shell.Shell) {
	if s == nil {
		return
	}
	p := s.Env.Palette
	ex := pg.getExtra()

	// Mounted once per visit so the composer TextArea and timeline ScrollView survive s.Bump() refreshes.
	myui.Box().
		Label("channels-view").
		Style(style.Grow(1), style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Height(style.Percent(100))).
				Children(func() {
					myui.Dynamic(func() {
						s.TrackRev()
						snap := pg.snapshotChannelView(s)
						pg.renderChannelSidebar(s, p, snap.Channels, snap.Collab.ChannelSummary, snap.MentionCountByChannel, snap.ActiveID, snap.ChFilter)
					})
					pg.renderChannelTimelinePane(s, p)
				})

			pg.RenderQuickSwitcher(s, p, nil, nil)
			pg.renderChannelPromoteIssueDialog(s, p)

			myui.DynamicOn(func() bool {
				s.TrackRev()
				pg.extraMu.Lock()
				open := ex.emojiPickerOpen
				pg.extraMu.Unlock()
				return open
			}, func(open bool) {
				if !open {
					return
				}
				pg.RenderEmojiPicker(s, p)
			})
		})
}
