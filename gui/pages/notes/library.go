package notes

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func renderNotesLibraryTopBar(p design.Palette, s *shell.Shell, st *Page) {
	st.mu.Lock()
	favorites := st.FavoritesOnly
	st.mu.Unlock()
	title := locales.NotesAllRecent()
	if favorites {
		title = locales.NotesStarred()
	}
	myui.Row().
		Label("notes-library-topbar").
		DragWindow().
		Style(
			style.Height(44),
			style.PaddingX(12),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Page),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			design.Text(title, design.RoleHeading, p)

		})
}

func noteCategory(entry noteEntry) string {
	switch entry.Default {
	case notesTabBase:
		return "base"
	case notesTabWhiteboard:
		return "canvas"
	case notesTabMedia:
		return "media"
	}
	if entry.NoteType == protocol.NoteTypeMedia {
		return "media"
	}
	return "doc"
}

// Use the same workspace snapshot for cards, category totals and navigation.
// Never reorder the page tree when sorting by last modification.
func recentNotes(entries []noteEntry, category string, favorites, synced bool) ([]noteEntry, map[string]int) {
	cards := make([]noteEntry, 0, len(entries))
	counts := map[string]int{}
	for _, e := range entries {
		if e.IsFolder || e.ID == "" || synced && e.Example || favorites && !e.Favorite {
			continue
		}
		kind := noteCategory(e)
		counts["all"]++
		counts[kind]++
		if category == "all" || category == kind {
			cards = append(cards, e)
		}
	}
	slices.SortStableFunc(cards, func(a, b noteEntry) int { return cmp.Compare(b.Updated, a.Updated) })
	return cards, counts
}

func renderNotesLibraryGallery(p design.Palette, s *shell.Shell, st *Page, entries []noteEntry) {
	st.mu.Lock()
	cat, favorites, synced := st.LibraryCategory, st.FavoritesOnly, st.ServerSynced
	st.mu.Unlock()
	if cat == "" {
		cat = "all"
	}
	filtered, counts := recentNotes(entries, cat, favorites, synced)
	names := map[string]string{"all": locales.NotesAll(), "doc": locales.NotesDoc(), "base": locales.NotesKindBase(), "canvas": locales.NotesCanvas(), "media": locales.NotesKindMedia()}
	gallery := myui.Column()
	size := gallery.Size()
	gallery.
		Label("notes-library-gallery").
		TrackScroll(s.ScrollState("notes:library")).
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page), style.Overflow(style.Scroll)).
		Children(func() {
			// Category filter pill strip
			myui.Row().
				Label("notes-library-categories").
				Style(style.Padding(8, 12), style.Gap(4), style.Wrap(true), style.Align(style.Center), style.NoShrink(true)).
				Children(func() {
					cats := []struct {
						id   string
						icon string
					}{
						{"all", ""}, {"doc", "notes"}, {"base", "catalog"}, {"canvas", "idea"}, {"media", "video"},
					}
					for _, ct := range cats {
						cur := ct
						active := cat == cur.id
						bg := p.Page
						fg := p.Muted
						if active {
							bg = p.Selected
							fg = p.Ink
						}
						myui.ButtonBase().
							Label("notes-lib-cat-"+cur.id).
							Style(
								style.Direction(style.Horizontal),
								style.Height(28),
								style.PaddingX(8),
								style.Gap(4),
								style.Align(style.Center),
								style.Radius(design.DefaultRadii.MD),
								style.Background(bg),
								style.Hover(style.Background(p.Hover)), style.FocusVisible(style.Background(p.Selected)),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								st.mu.Lock()
								st.LibraryCategory = cur.id
								st.mu.Unlock()
								st.markViewDirty(s)
							}).
							Children(func() {
								if cur.icon != "" {
									design.Icon(cur.icon, 14, fg)
								}
								design.Text(fmt.Sprintf("%s %d", names[cur.id], counts[cur.id]), design.RoleMuted, p, style.TextColor(fg), style.SingleLine(true))
							})
					}
				})

			// Reflow only when crossing a column breakpoint.
			myui.Column().
				Style(style.Padding(0, 12, 24, 12), style.Gap(12), style.Width(style.Percent(100))).
				Children(func() {
					if len(filtered) == 0 {
						design.EmptyCard(locales.NotesNoItemsInThis(), "", "", "", nil, p)
						return
					}
					myui.DynamicOn(func() int { return libraryColumns(size.Get().Width) }, func(cols int) {
						for rowStart := 0; rowStart < len(filtered); rowStart += cols {
							myui.Row().Style(style.Width(style.Percent(100)), style.Gap(12), style.Align(style.Stretch)).Children(func() {
								for col := range cols {
									idx := rowStart + col
									if idx >= len(filtered) {
										myui.Box().Style(style.Width(0), style.Grow(1), style.MinWidth(0))
										continue
									}
									card := filtered[idx]
									kind := names[noteCategory(card)]
									if card.Example {
										kind += " · " + locales.NotesDemo()
									} else if card.Updated > 0 {
										kind += " · " + time.UnixMilli(card.Updated).Format("2006-01-02 15:04")
									}
									myui.ButtonBase().
										Label(fmt.Sprintf("notes-lib-card-%d", idx)).
										Style(
											style.Direction(style.Vertical), style.Width(0),
											style.Grow(1),
											style.MinWidth(0),
											style.Padding(12),
											style.Gap(8),
											style.Align(style.Stretch),
											style.Radius(design.DefaultRadii.LG),
											style.Background(p.Page),
											style.BorderWidth(1),
											style.BorderColor(p.Line),
											style.Hover(style.BorderColor(p.LineStrong)), style.FocusVisible(style.BorderColor(p.Focus)),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											st.selectAndLoadNote(s, card)
										}).
										Children(func() {
											renderNotesLibraryCardPreview(p, card)
											myui.Column().Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
												design.Ellipsis(card.Title, design.RoleHeading, p, style.TextColor(p.Ink))
												myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
													design.Icon(noteEntryIconName(card), 12, p.Muted)
													design.Ellipsis(kind, design.RoleCaption, p, style.TextColor(p.Muted), style.MinWidth(0), style.Grow(1))
												})
											})
										})
								}
							})
						}
					})
				})
		})
}

func libraryColumns(w float32) int { return min(6, max(1, int((w-12)/244))) }

func renderNotesLibraryCardPreview(p design.Palette, card noteEntry) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Height(104), style.Padding(8), style.Gap(4), style.Radius(design.DefaultRadii.SM), style.Background(p.Side), style.Overflow(style.Clip)).Children(func() {
		preview := card.Preview
		if preview == nil {
			myui.Box().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() { design.Icon(noteEntryIconName(card), 28, p.Muted) })
			return
		}
		switch {
		case preview.Doc != nil:
			design.Text(preview.Doc.Excerpt, design.RoleMuted, p, style.MaxLines(4))
		case preview.Base != nil:
			for _, row := range append([][]string{preview.Base.Columns}, preview.Base.Rows[:min(len(preview.Base.Rows), 3)]...) {
				myui.Row().Style(style.Gap(4)).Children(func() {
					for _, v := range row[:min(3, len(row))] {
						design.Ellipsis(v, design.RoleCaption, p, style.Width(0), style.Grow(1), style.MinWidth(0))
					}
				})
			}
		case preview.Canvas != nil:
			for _, shape := range preview.Canvas.Shapes[:min(len(preview.Canvas.Shapes), 4)] {
				if shape.Label != nil {
					design.Ellipsis(*shape.Label, design.RoleCaption, p)
				}
			}
		case preview.Media != nil:
			design.Icon("video", 18, p.Muted)
			if preview.Media.Caption != nil {
				design.Text(*preview.Media.Caption, design.RoleCaption, p, style.MaxLines(3))
			}
		}
	})
}

func (st *Page) renderLibraryPicker(p design.Palette, s *shell.Shell, id string, cover bool) {
	open := myui.NewSignal(false)
	trigger := design.ActionButton(locales.NotesChooseAsset(), design.ButtonSecondary, p).Label("notes-library-picker").OnClick(func() { open.Set(!open.Peek()) })
	design.Popover(trigger, open, design.PopoverOptions{Width: 312}, func() {
		items := myui.NewSignal[*[]protocol.LibraryItem](nil)
		failed := myui.NewSignal(false)
		shell.RequestServer(s, "notes-library-assets", 10*time.Second, protocol.EndpointLibraryItemList, protocol.LibraryListRequest{}, func(files []protocol.LibraryItem, err error) {
			if err != nil {
				failed.Set(true)
				return
			}
			if files == nil {
				files = []protocol.LibraryItem{}
			}
			images := files[:0]
			for _, file := range files {
				if strings.HasPrefix(file.Attachment.Type, "image/") {
					images = append(images, file)
				}
			}
			items.Set(&images)
		})
		myui.Column().Style(style.MaxHeight(248), style.Overflow(style.Scroll), style.Gap(4)).Children(func() {
			myui.Dynamic(func() {
				var files []protocol.LibraryItem
				if list := items.Get(); list != nil {
					files = *list
				}
				switch {
				case failed.Get():
					design.Text(locales.NotesAssetFailed(), design.RoleMuted, p)
				case files == nil:
					design.Spinner(14, p.Muted)
				case len(files) == 0:
					design.Text(locales.NotesNoAssets(), design.RoleMuted, p)
				}
				for _, item := range files {
					a := item.Attachment
					design.ActionButton(a.Name, design.ButtonGhost, p).Label("notes-pick-asset-" + a.Id).OnClick(func() {
						open.Set(false)
						if id == st.SelectedNoteID.Peek() {
							st.importAttachment(s, id, a, cover, nil)
						}
					})
				}
			})
		})
	}, p)
}
func renderRevisionChanges(p design.Palette, current, target string) {
	if current == target {
		design.Text(locales.NotesNoDifference(), design.RoleMuted, p)
		return
	}
	design.Text(locales.NotesHistoryChange(), design.RoleCaption, p)
	for _, line := range widgets.CollapseDiffContext(widgets.ComputeLineDiff(current, target), 1) {
		color := p.Muted
		prefix := ""
		switch line.Kind {
		case widgets.DiffAdded:
			color = p.OkInk
			prefix = "+ "
		case widgets.DiffRemoved:
			color = p.Berry
			prefix = "- "
		}
		design.Text(prefix+line.Text, design.RoleBody, p, style.TextColor(color))
	}
}

// Note assets and native attachments share a SHA-256 digest. Only resolve referenced images.
func (st *Page) resolveNoteImages(s *shell.Shell, id string) {
	st.mu.Lock()
	wanted := make(map[string]bool)
	if strings.HasPrefix(st.CoverCustom, "asset/") {
		wanted[st.CoverCustom] = true
	}
	for _, b := range st.DocBlocks {
		if m := b.Kind.Media; m != nil && m.MediaKind == protocol.MediaKindImage && strings.HasPrefix(m.Src, "asset/") {
			wanted[m.Src] = true
		}
	}
	st.mu.Unlock()
	if len(wanted) == 0 {
		return
	}
	ctx := context.Background()
	list, err := shell.CallServer[protocol.NoteFileListResult](ctx, s, protocol.EndpointNoteFileList, protocol.NoteFileListRequest{ID: id, Prefix: new("asset/")})
	if err != nil {
		return
	}
	for _, f := range list.Files {
		if !wanted[f.Path] || f.Hash == "" {
			continue
		}
		af, err := shell.CallServer[protocol.AttachmentFile](ctx, s, protocol.NativeEndpointAttachmentFile, protocol.AttachmentFileInput{Id: f.Hash})
		if err != nil || af.Path == "" {
			continue
		}
		st.mu.Lock()
		if st.noteLoadID != id {
			st.mu.Unlock()
			return
		}
		st.Attachments = append(st.Attachments, noteAttachmentItem{ID: f.Hash, Name: filepath.Base(f.Path), Mime: f.Mime, Size: f.Size, LocalPath: af.Path, AssetPath: f.Path})
		st.mu.Unlock()
	}
}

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
					st.optimisticRenameNote(s, entry.ID, renameDraft.Peek())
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
		OnClick(func() { st.selectAndLoadNote(s, entry) }).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
				design.Icon(noteEntryIconName(entry), 14, fg)
				design.Ellipsis(entry.Title, design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.TextColor(fg))
			})
			if active {
				menu := design.Menu(myui.NewSignal(false), p)
				menu.Trigger.Label("note-tree-actions-"+entry.ID).Tooltip(locales.CommonMoreActions()).Style(style.Width(24), style.Height(24), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center), style.Radius(design.DefaultRadii.SM), style.Hover(style.Background(p.Line))).Children(func() { design.Icon("more", 14, p.Muted) })
				menu.Popup(design.MenuWidthStandard, func() {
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
					menu.Item("delete", locales.CommonDelete(), "", true, func() { st.softDeleteNote(s, entry) }).Label("note-tree-delete-" + entry.ID)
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
		m.Item(delLbl).OnClick(func() { st.softDeleteNote(s, entry) })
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
					design.MenuRow("moveUp", rootLbl, "", false, p).Label("note-tree-move-target-root").OnClick(func() { st.optimisticMoveNote(s, entry.ID, "") })
				}
				design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).OnClick(func() { st.mu.Lock(); st.uxLocked().MovingNoteID = ""; st.mu.Unlock(); st.bumpChrome(s) })
				for _, cand := range entriesCopy {
					c := cand
					if c.ID == entry.ID || c.ID == entry.ParentID || c.ParentID != "" {
						continue
					}
					design.MenuRow("folder", nfTruncateRunes(c.Title, 20), "", false, p).Style(style.NoShrink(true)).Tooltip(c.Title).Label("note-tree-move-target-" + c.ID).OnClick(func() { st.optimisticMoveNote(s, entry.ID, c.ID) })
				}
			})
		}, p)
	}
}
