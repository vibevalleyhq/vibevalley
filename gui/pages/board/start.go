package board

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// An empty page of results, a pending deletion and a new workspace are distinct.
func (pg *Page) showBoardStart(s *state.App, ex *boardExtraState) bool {
	b := boardSliceGet(s)
	if b == nil || b.Seq == 0 || len(b.Issues) != 0 || b.TotalIssues != 0 || b.BoardSummary.LaneCounts != (protocol.BoardLaneCounts{}) {
		return false
	}
	for _, count := range b.TotalByStatus {
		if count > 0 {
			return false
		}
	}
	if s.Store.ConnStatus.Get() != bridge.ConnReady || ex.createOpenSig.Get() {
		return false
	}
	_ = pg.Filter.Get()
	return pg.isBoardUnfiltered(pg.DisplayConfig(), pg.PulseFilter(), pg.BoardLook())
}

func (pg *Page) renderBoardStart(s *state.App, p design.Palette) {
	win := myui.Current().Size()
	myui.Column().Label("board-start").Style(
		style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Align(style.Center),
		style.Justify(style.Center), style.Padding(16),
	).Children(func() {
		myui.Column().Label("board-start-content").Style(
			style.Width(style.Fill), style.MaxWidth(480), style.Align(style.Center), style.Gap(8),
		).Children(func() {
			myui.Show(func() bool { return win.Get().Height >= 380 }, func() { boardStartIllustration(p) })
			design.Text(locales.BoardStartTitle(), design.RolePageTitle, p, style.TextAlign(style.Center))
			design.Text(locales.BoardStartHint(), design.RoleBody, p, style.TextColor(p.Muted), style.TextAlign(style.Center), style.MaxWidth(style.Fill))
			myui.Row().Style(style.MaxWidth(style.Fill), style.PaddingTop(10), style.Gap(10), style.Wrap(true), style.Justify(style.Center)).Children(func() {
				design.Button(locales.BoardOpenProject(), design.ButtonOptions{LeadingIcon: "folder", Tone: design.ButtonPrimary, Size: design.ControlSizeLG}, p).
					Key("board-open-project").OnClick(func() {
					if s != nil {
						if s.Port.OpenLocalProject != nil {
							s.OpenLocalProject()
							return
						}
						s.NavigateFrom(string(state.RouteProjects))
					}
				})
				design.Button(locales.BoardWriteFirstIssue(), design.ButtonOptions{LeadingIcon: "add", Tone: design.ButtonSecondary, Size: design.ControlSizeLG}, p).
					Key("board-first-issue").OnClick(func() { pg.triggerNewIssue(s) })
			})
		})
	})
}

// A miniature board uses the same palette as the full lanes.
func boardStartIllustration(p design.Palette) {
	myui.Box().Style(style.Width(132), style.Height(84), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		paper := myui.Rect{X: r.X + 3, Y: r.Y + 3, W: 120, H: 69}
		pt.Fill(myui.Rect{X: paper.X, Y: paper.Y + 3, W: paper.W, H: paper.H}, p.Line.Alpha(0.55), 10)
		pt.Fill(paper, p.Card, 10)
		pt.Border(paper, p.LineStrong, 1, 10)
		for col, tone := range []style.Color{p.Accent, p.Wheat, p.Muted} {
			x, y := paper.X+8+float32(col)*36, paper.Y+10
			pt.Fill(myui.Rect{X: x, Y: y, W: 6, H: 6}, tone, 3)
			pt.Fill(myui.Rect{X: x + 9, Y: y + 1.5, W: 17, H: 3}, p.LineStrong, 1.5)
			pt.Fill(myui.Rect{X: x, Y: y + 12, W: 32, H: 38}, p.Side, 4)
			for i := 0; i < 2-col; i++ {
				card := myui.Rect{X: x + 2, Y: y + 14 + float32(i)*18, W: 28, H: 16}
				pt.Fill(card, p.Page, 3)
				pt.Border(card, p.Line, 1, 3)
				pt.Fill(myui.Rect{X: card.X + 4, Y: card.Y + 4, W: 18, H: 2}, tone.Alpha(0.8), 1)
				pt.Fill(myui.Rect{X: card.X + 4, Y: card.Y + 9, W: 11, H: 2}, p.LineStrong, 1)
			}
		}
		x, y := r.X+115, r.Y+64
		pt.Fill(myui.Rect{X: x - 16, Y: y - 16, W: 32, H: 32}, p.Page, 16)
		pt.Fill(myui.Rect{X: x - 13, Y: y - 13, W: 26, H: 26}, p.Accent, 13)
		pt.Fill(myui.Rect{X: x - 6, Y: y - 1, W: 12, H: 2}, p.OnAccent, 1)
		pt.Fill(myui.Rect{X: x - 1, Y: y - 6, W: 2, H: 12}, p.OnAccent, 1)
	})
}
