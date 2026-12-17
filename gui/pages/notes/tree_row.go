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
	var entriesCopy []noteEntry
	if isMoving {
		entriesCopy = append(entriesCopy, st.Entries...)
	}
	st.mu.Unlock()

	padLeft := float32(8 + min(depth, 7)*10)
	if isRenaming {
		myui.Row().Label("note-tree-rename-row-"+entry.ID).Style(style.Width(style.Percent(100)), style.Height(28), style.PaddingLeft(padLeft), style.PaddingRight(4), style.Gap(4), style.Align(style.Center)).Children(func() {
			inp := design.BareInput(renameDraft, p)
			inp.Label("note-tree-rename-input-" + entry.ID)
			inp.Style(style.Grow(1), style.Height(24), style.PaddingX(6), style.Radius(design.DefaultRadii.SM), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Accent), style.FontSize(13), style.TextColor(p.Ink)).AutoFocus(myui.FocusOptions{PreventScroll: true})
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

	bg, fg, hover := style.Transparent, p.Muted, p.Hover
	if active {
		bg, fg, hover = p.Selected, p.Ink, p.Selected
	}
	rowEl := myui.ButtonBase().Label("note-tree-"+entry.ID).Tooltip(entry.Title).
		Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(28), style.PaddingLeft(padLeft), style.PaddingRight(4), style.Gap(4), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(design.DefaultRadii.MD), style.Background(bg), style.Hover(style.Background(hover)), style.FocusVisible(style.Background(p.Selected)), style.Cursor(style.CursorPointer)).
		OnClick(func() { st.selectAndLoadNoteRPC(s, entry) }).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
				design.Icon(noteEntryIconName(entry), 14, fg)
				design.Ellipsis(entry.Title, design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.TextColor(fg))
			})
			if active {
				menu := design.Menu(myui.NewSignal(false), p)
				menu.Trigger.Label("note-tree-actions-"+entry.ID).Tooltip(locales.CommonMoreActions()).Style(style.Width(24), style.Height(24), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Line))).Children(func() { design.Icon("more", 14, p.Muted) })
				menu.Popup(192, func() {
					rename, move := "重命名", "移动到…"
					if notesIsEn(s) {
						rename, move = "Rename", "Move to…"
					}
					menu.Item("edit", rename, "", false, func() { st.beginRenameNote(s, entry) }).Label("note-tree-rename-" + entry.ID)
					menu.Item("folder", move, "", false, func() {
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
					menu.Separator()
					menu.Item("delete", locales.CommonDelete(), "", true, func() { st.softDeleteNoteRPC(s, entry) }).Label("note-tree-delete-" + entry.ID)
				})
			}
			if hasKids {
				chevIcon := "next"
				if expanded {
					chevIcon = "choose"
				}
				myui.ButtonBase().Label("note-tree-toggle-"+entry.ID).Style(style.Width(20), style.Height(24), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Line)), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
					OnClick(func() {
						st.mu.Lock()
						st.TreeCollapsed[entry.ID] = !st.TreeCollapsed[entry.ID]
						st.mu.Unlock()
						st.bumpChrome(s)
					}).
					Children(func() { design.Icon(chevIcon, 12, p.Muted) })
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
		open := myui.NewSignal(true)
		myui.Watch(open.Get, func(show, _ bool) {
			if !show {
				st.mu.Lock()
				if st.uxLocked().MovingNoteID == entry.ID {
					st.uxLocked().MovingNoteID = ""
				}
				st.mu.Unlock()
				st.bumpChrome(s)
			}
		})
		design.Popover(rowEl, open, design.PopoverOptions{Width: 236, Placement: &myui.Placement{Side: myui.SideRight}}, func() {
			myui.Column().Label("note-tree-move-picker-"+entry.ID).Style(style.Width(style.Percent(100)), style.Gap(2), style.MaxHeight(260), style.Overflow(style.Scroll)).Children(func() {
				rootLbl := "移至根目录"
				if notesIsEn(s) {
					rootLbl = "Move to root"
				}
				if entry.ParentID != "" {
					design.MenuRow("moveUp", rootLbl, "", false, p).Label("note-tree-move-target-root").OnClick(func() { st.optimisticMoveNoteRPC(s, entry.ID, "") })
				}
				design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).OnClick(func() { st.mu.Lock(); st.uxLocked().MovingNoteID = ""; st.mu.Unlock(); st.bumpChrome(s) })
				for _, cand := range entriesCopy {
					c := cand
					if c.ID == entry.ID || c.ID == entry.ParentID || c.ParentID != "" {
						continue
					}
					design.MenuRow("folder", nfTruncateRunes(c.Title, 20), "", false, p).Style(style.NoShrink(true)).Tooltip(c.Title).Label("note-tree-move-target-" + c.ID).OnClick(func() { st.optimisticMoveNoteRPC(s, entry.ID, c.ID) })
				}
			})
		}, p)
	}
}
