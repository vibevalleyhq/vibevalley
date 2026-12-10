// Package notes implements VibeValley Mobile's Collaborative Notes reader and quick-note creator.
package notes

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/device"
	"vibevalley.dev/vibevalley/gui/shell/mobile"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type noteDetailKey struct {
	ID       protocol.NoteId
	NoteType protocol.NoteType
}

type noteDetailData struct {
	ID     string
	Body   string
	Blocks []protocol.DocBlock
}

// Screen holds retained mobile Notes UI state.
type Screen struct {
	newTitle      *myui.Signal[string]
	creating      *myui.Signal[bool]
	detailOpen    *myui.Signal[bool]
	selectedNote  *myui.Signal[noteDetailKey]
	selectedTitle *myui.Signal[string]
	reloadTick    *myui.Signal[uint64]
	notesAsync    *myui.Async[[]protocol.Note]
	detailAsync   *myui.Async[noteDetailData]
}

// New creates a mobile Notes Screen controller.
func New() *Screen {
	return &Screen{
		newTitle:      myui.NewSignal(""),
		creating:      myui.NewSignal(false),
		detailOpen:    myui.NewSignal(false),
		selectedNote:  myui.NewSignal(noteDetailKey{}),
		selectedTitle: myui.NewSignal(""),
		reloadTick:    myui.NewSignal[uint64](1),
	}
}

// Render mounts the mobile Notes creator, directory list, and note reader sheet.
func (sc *Screen) Render(s *shell.Shell) {
	p := s.Store.Env.Palette

	notesAsync := myui.NewAsync(func() uint64 {
		return sc.reloadTick.Get()
	}, func(ctx context.Context, _ uint64) ([]protocol.Note, error) {
		if s == nil || s.Store == nil || s.Store.Bridge == nil {
			return nil, nil
		}
		rep, err := s.Store.Bridge.Call(ctx, protocol.EndpointNoteList.Op(), protocol.NoteListRequest{})
		if err != nil {
			return nil, nil
		}
		var list []protocol.Note
		if json.Unmarshal(rep.Payload, &list) != nil {
			return nil, nil
		}
		return slices.Clone(list), nil
	})
	sc.notesAsync = notesAsync

	detailAsync := myui.NewAsync(func() noteDetailKey {
		return sc.selectedNote.Get()
	}, func(ctx context.Context, key noteDetailKey) (noteDetailData, error) {
		if key.ID == "" || s == nil || s.Store == nil || s.Store.Bridge == nil {
			return noteDetailData{}, nil
		}
		if key.NoteType == protocol.NoteTypeDoc {
			rep, err := s.Store.Bridge.Call(ctx, protocol.EndpointNoteFileGet.Op(), protocol.NoteFileGetRequest{
				ID:   key.ID,
				Path: "structure/doc.json",
			})
			if err == nil {
				var file protocol.NoteFileContent
				if json.Unmarshal(rep.Payload, &file) == nil {
					if blks := parseMobileDocBlocks(file.Content); len(blks) > 0 {
						return noteDetailData{ID: string(key.ID), Blocks: blks}, nil
					}
				}
			}
		}
		rep, err := s.Store.Bridge.Call(ctx, protocol.EndpointNoteContentGet.Op(), protocol.NoteReadRequest{ID: key.ID})
		if err != nil {
			return noteDetailData{ID: string(key.ID)}, nil
		}
		var content protocol.NoteContent
		if json.Unmarshal(rep.Payload, &content) != nil {
			return noteDetailData{ID: string(key.ID)}, nil
		}
		if blks := parseMobileDocBlocks(content.Content); len(blks) > 0 {
			return noteDetailData{ID: string(key.ID), Blocks: blks}, nil
		}
		return noteDetailData{ID: string(key.ID), Body: content.Content}, nil
	})
	sc.detailAsync = detailAsync

	myui.Column().
		Label("mobile-notes-screen").
		Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).
		Children(func() {
			myui.Row().
				Label("mobile-notes-creator").
				Style(
					style.Width(style.Fill),
					style.Padding(10),
					style.Gap(8),
					style.Align(style.Center),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.NoShrink(true),
				).
				Children(func() {
					design.TextField(sc.newTitle, locales.MobileNewNotePlaceholder(), p).
						OnSubmit(func() {
							sc.createNote(s)
						}).
						Label("mobile-new-note-input").
						Style(style.Grow(1))
					design.ActionButton(locales.MobileCreateNoteAction(), design.ButtonPrimary, p).
						Label("mobile-create-note-btn").
						Disabled(sc.creating).
						OnClick(func() {
							sc.createNote(s)
						})
					design.IconButton("refresh", locales.CommonRefresh(), false, p).
						Label("mobile-refresh-notes-btn").
						OnClick(func() {
							sc.reload()
						})
				})

			notesMemo := myui.NewMemoFunc(func() []protocol.Note {
				return notesAsync.Get()
			}, func(a, b []protocol.Note) bool {
				return len(a) == len(b) && slices.EqualFunc(a, b, func(x, y protocol.Note) bool {
					return x.ID == y.ID && x.Version == y.Version && x.Title == y.Title
				})
			})
			hasNotes := myui.NewMemo(func() bool {
				return len(notesMemo.Get()) > 0
			})
			myui.Show(hasNotes, func() {
				design.ScrollContainer(p, func() {
					myui.Column().
						Label("mobile-notes-list").
						Style(style.Width(style.Fill), style.Padding(12), style.Gap(10)).
						Children(func() {
							myui.For(notesMemo, func(n protocol.Note) string {
								return string(n.ID)
							}, func(n protocol.Note) {
								shell.TapCard("mobile-note-"+string(n.ID), p, func() {
									myui.Row().
										Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween)).
										Children(func() {
											design.Text(n.Title, design.RoleHeading, p, style.SingleLine(true))
											design.Tag(string(n.NoteType), design.TagToneNeutral, p)
										})
								}).OnClick(func() {
									sc.openNote(s, n)
								})
							})
						})
				})
			}, func() {
				shell.EmptyState("notes", locales.MobileNotesEmpty(), p)
			})

			shell.BottomSheet(sc.detailOpen, locales.MobileTabNotes(), []float32{0.7, 0.94}, p, func() {
				design.ScrollContainer(p, func() {
					myui.Dynamic(func() {
						title := sc.selectedTitle.Get()
						detail := detailAsync.Get()
						var issues []protocol.Issue
						if s.Store != nil && s.Store.Bridge != nil {
							if brd := s.Store.Bridge.Board(); brd != nil {
								issues = brd.Issues
							}
						}
						myui.Column().
							Style(style.Width(style.Fill), style.Padding(16), style.Gap(12)).
							Children(func() {
								design.Text(title, design.RoleTitle, p)
								if len(detail.Blocks) > 0 {
									bizblock.RenderBlockTree(p, &bizblock.DocContext{
										NoteID:   detail.ID,
										DocTitle: title,
										Blocks:   detail.Blocks,
										Issues:   issues,
										ReadOnly: true,
										Compact:  true,
									})
								} else if strings.TrimSpace(detail.Body) != "" {
									rich.RenderMarkdown(p, rich.VvMarkdownProps{
										Source:    detail.Body,
										Width:     330,
										Cache:     s.Store.Env.LayoutCache,
										Highlight: widgets.ShikiHighlight,
									})
								}
							})
					})
				})
			})
		})
}

func (sc *Screen) reload() {
	sc.reloadTick.Update(func(v uint64) uint64 { return v + 1 })
}

func (sc *Screen) createNote(s *shell.Shell) {
	title := strings.TrimSpace(sc.newTitle.Peek())
	if title == "" || sc.creating.Peek() {
		return
	}
	sc.newTitle.Set("")
	sc.creating.Set(true)
	_ = s.Tasks.Go("mobile-note-create", func(ctx context.Context) {
		_, err := s.Store.Bridge.Call(ctx, protocol.EndpointNoteCreate.Op(), protocol.NoteRequest{
			Title:    title,
			NoteType: protocol.NoteTypeDoc,
		})
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		s.Store.DispatchUI(func() {
			sc.creating.Set(false)
			if err != nil {
				sc.newTitle.Set(title)
				return
			}
			device.HapticSuccess()
			sc.reload()
		})
	})
}

func parseMobileDocBlocks(raw string) []protocol.DocBlock {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.HasPrefix(trimmed, "{") {
		return nil
	}
	var payload struct {
		Blocks []protocol.DocBlock `json:"blocks"`
	}
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil || len(payload.Blocks) == 0 {
		return nil
	}
	return payload.Blocks
}

func (sc *Screen) openNote(_ *shell.Shell, n protocol.Note) {
	sc.selectedTitle.Set(n.Title)
	sc.selectedNote.Set(noteDetailKey{ID: n.ID, NoteType: n.NoteType})
	sc.detailOpen.Set(true)
	device.HapticSelection()
}
