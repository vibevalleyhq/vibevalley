package channels

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
)

// Render mounts the 2-column Papertrails Channels layout (sidebar +
// right timeline/issues/crons pane + optional right drawer, QuickSwitcher, Promote Issue modal, and EmojiPicker).
func (pg *Page) Render(s *state.App) {
	if s == nil {
		return
	}
	p := s.Env.Palette

	// Mounted once per visit so the composer TextArea and timeline ScrollView survive reactive refreshes.
	ex := pg.getExtra()
	panelSig := ex.rightPanelSig
	window := myui.Current().Size()
	myui.Box().
		Label("channels-view").
		Style(style.Grow(1), style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Column().
				Style(style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.MinHeight(0)).
				Children(func() {
					pg.mountChannelsAsync(s, ex)
					myui.Row().
						Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).
						Children(func() {
							myui.Show(func() bool {
								return panelSig.Get() == ChannelPanelNone || window.Get().Width >= 1040
							}, func() {
								pg.renderChannelSidebar(s, p)
							})
							pg.renderChannelTimelinePane(s, p)
						})
				})

			pg.renderChannelPromoteIssueDialog(s, p)
		})
}
