package notes

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/locales"
)

type noteNotice struct {
	noteID, message string
	retry           func()
}

func (st *Page) showNotice(s *shell.Shell, noteID, message string, retry func()) {
	st.mu.Lock()
	st.notice = noteNotice{noteID, message, retry}
	st.LastStatusMsg = message
	st.mu.Unlock()
	st.bumpChrome(s)
}

func (st *Page) renderNotice(p design.Palette, s *shell.Shell, noteID string) {
	st.mu.Lock()
	n := st.notice
	st.mu.Unlock()
	if n.noteID != noteID || n.message == "" {
		return
	}
	myui.Row().Label("notes-notice").Style(style.Position(style.Absolute), style.Bottom(12), style.Left(16), style.Right(16), style.ZIndex(28), style.Radius(design.DefaultRadii.MD), style.BorderWidth(1), style.BorderColor(p.Line), style.Background(p.Elevated), style.Padding(6, 12), style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		design.Text(n.message, design.RoleBody, p, style.Grow(1), style.MinWidth(0))
		if n.retry != nil {
			design.ActionButton(locales.ChatRetry(), design.ButtonSecondary, p).Label("notes-notice-retry").OnClick(n.retry)
		}
		design.IconButton("close", locales.CommonClose(), false, p).Label("notes-notice-close").OnClick(func() { st.showNotice(s, noteID, "", nil) })
	})
}
