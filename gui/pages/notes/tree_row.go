package notes

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/locales"
)

func renderNoteTreeRow(p design.Palette, s *shell.Shell, st *Page, entry noteEntry, depth int, hasKids, expanded, active bool) {
	st.mu.Lock()
	ux := st.uxLocked()
	isRenaming, isMoving, renameDraft := ux.RenamingNoteID == entry.ID, ux.MovingNoteID == entry.ID, ux.RenameDraft
	entriesCopy := append([]noteEntry(nil), st.Entries...)
	st.mu.Unlock()

	padLeft := float32(11 + depth*12)
	if isRenaming {
		myui.Row().Label("note-tree-rename-row-"+entry.ID).Style(style.Width(style.Percent(100)), style.Height(28), style.PaddingLeft(padLeft), style.PaddingRight(6), style.Gap(4), style.Align(style.Center)).Children(func() {
			inp := design.BareInput(renameDraft, p)
			inp.Label("note-tree-rename-input-" + entry.ID)
			inp.Style(style.Grow(1), style.Height(24), style.PaddingX(6), style.Radius(design.DefaultRadii.SM), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Accent), style.FontSize(12), style.TextColor(p.Ink)).AutoFocus(myui.FocusOptions{PreventScroll: true})
			finish := func() {
				st.mu.Lock()
				active := st.uxLocked().RenamingNoteID == entry.ID
				st.mu.Unlock()
				if active {
					st.optimisticRenameNoteRPC(s, entry.ID, renameDraft.Peek())
				}
			}
			inp.OnSubmit(finish)
			inp.OnFocus(func(in bool) {
				if !in && !inp.Composing() {
					finish()
				}
			})
			inp.OnTextKey(func(k myui.TextKey) bool {
				if k.Key != myui.KeyEscape || inp.Composing() {
					return false
				}
				st.mu.Lock()
				st.uxLocked().RenamingNoteID = ""
				st.mu.Unlock()
				st.bumpChrome(s)
				return true
			})
		})
		return
	}

	bg, fg := style.Transparent, p.Muted
	if active {
		bg, fg = p.Selected, p.Ink
	}
	rowEl := myui.ButtonBase().Label("note-tree-"+entry.ID).
		Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(28), style.PaddingLeft(padLeft), style.PaddingRight(6), style.Gap(4), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(design.DefaultRadii.MD), style.Background(bg), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
		OnClick(func() { st.selectAndLoadNoteRPC(s, entry) }).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
				design.Icon(noteEntryIconName(entry), 13, fg)
				design.Ellipsis(entry.Title, design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(fg))
			})
			if active {
				myui.Row().Style(style.Gap(2), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					design.CompactIconButton("edit", "重命名", design.CompactToneDefault, p).Label("note-tree-rename-" + entry.ID).OnClick(func() { st.beginRenameNote(s, entry) })
					design.CompactIconButton("folder", "移动目录", design.CompactToneDefault, p).Label("note-tree-move-" + entry.ID).OnClick(func() {
						st.mu.Lock()
						ux := st.uxLocked()
						if ux.MovingNoteID == entry.ID {
							ux.MovingNoteID = ""
						} else {
							ux.MovingNoteID = entry.ID
						}
						st.mu.Unlock()
						st.bumpChrome(s)
					})
					design.CompactIconButton("delete", locales.CommonDelete(), design.CompactToneDanger, p).Label("note-tree-delete-" + entry.ID).OnClick(func() { st.softDeleteNoteRPC(s, entry) })
				})
			}
			if hasKids {
				chevIcon := "next"
				if expanded {
					chevIcon = "choose"
				}
				myui.ButtonBase().Label("note-tree-toggle-"+entry.ID).Style(style.Width(16), style.Height(16), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
					OnClick(func() {
						st.mu.Lock()
						st.TreeCollapsed[entry.ID] = !st.TreeCollapsed[entry.ID]
						st.mu.Unlock()
						st.bump(s)
					}).
					Children(func() { design.Icon(chevIcon, 11, p.Faint) })
			}
		})
	rowEl.ContextMenu(func(m *myui.Menu) {
		renLbl, movLbl, delLbl := "重命名", "移动到目录...", "移至回收站"
		if notesIsEn(s) {
			renLbl, movLbl, delLbl = "Rename", "Move to folder...", "Move to Trash"
		}
		m.Item(renLbl).OnClick(func() { st.beginRenameNote(s, entry) })
		m.Item(movLbl).OnClick(func() {
			st.mu.Lock()
			st.uxLocked().MovingNoteID = entry.ID
			st.mu.Unlock()
			st.bumpChrome(s)
		})
		m.Separator()
		m.Item(delLbl).OnClick(func() { st.softDeleteNoteRPC(s, entry) })
	})
	if isMoving {
		myui.Column().Label("note-tree-move-picker-"+entry.ID).Style(style.Padding(6), style.Gap(3), style.MarginLeft(padLeft), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
			rootLbl := "移至根目录"
			if notesIsEn(s) {
				rootLbl = "Move to root"
			}
			design.ActionButton(rootLbl, design.ButtonGhost, p).Label("note-tree-move-target-root").OnClick(func() { st.optimisticMoveNoteRPC(s, entry.ID, "") })
			for _, cand := range entriesCopy {
				c := cand
				if c.ID == entry.ID || c.ParentID != "" {
					continue
				}
				design.ActionButton(nfTruncateRunes(c.Title, 14), design.ButtonGhost, p).Label("note-tree-move-target-" + c.ID).OnClick(func() { st.optimisticMoveNoteRPC(s, entry.ID, c.ID) })
			}
		})
	}
}
