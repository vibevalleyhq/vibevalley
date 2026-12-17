package notes

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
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
								st.bump(s)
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
											st.selectAndLoadNoteRPC(s, card)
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
