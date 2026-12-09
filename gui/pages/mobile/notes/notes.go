// Package notes implements VibeValley Mobile's Collaborative Notes reader and quick-note creator.
package notes

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/biz/blockeditor"
	"vibevalley.dev/vibevalley/gui/components/biz/rich"
	"vibevalley.dev/vibevalley/gui/host/device"
	"vibevalley.dev/vibevalley/gui/shell/mobile"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	uimobile "vibevalley.dev/vibevalley/kit/ui/mobile"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

// Screen holds retained mobile Notes UI state.
type Screen struct {
	items         *myui.Signal[[]protocol.Note]
	loaded        bool
	newTitle      *myui.Signal[string]
	creating      *myui.Signal[bool]
	detailOpen     *myui.Signal[bool]
	selectedNoteID *myui.Signal[string]
	selectedTitle  *myui.Signal[string]
	selectedBody   *myui.Signal[string]
	selectedBlocks *myui.Signal[[]protocol.DocBlock]
}

// New creates a mobile Notes Screen controller.
func New() *Screen {
	return &Screen{
		items: myui.NewSignalFunc([]protocol.Note{}, func(a, b []protocol.Note) bool {
			return len(a) == len(b) && slices.EqualFunc(a, b, func(x, y protocol.Note) bool {
				return x.ID == y.ID && x.Version == y.Version && x.Title == y.Title
			})
		}),
		newTitle:      myui.NewSignal(""),
		creating:      myui.NewSignal(false),
		detailOpen:     myui.NewSignal(false),
		selectedNoteID: myui.NewSignal(""),
		selectedTitle:  myui.NewSignal(""),
		selectedBody:   myui.NewSignal(""),
		selectedBlocks: myui.NewSignalFunc([]protocol.DocBlock(nil), func(a, b []protocol.DocBlock) bool {
			return len(a) == 0 && len(b) == 0
		}),
	}
}

// Render mounts the mobile Notes creator, directory list, and note reader sheet.
func (sc *Screen) Render(s *shell.Shell) {
	p := s.Store.Env.Palette
	if !sc.loaded {
		sc.loaded = true
		sc.reload(s)
	}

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
					components.TextField(sc.newTitle, locales.MobileNewNotePlaceholder(), p).
						OnSubmit(func() {
							sc.createNote(s)
						}).
						Label("mobile-new-note-input").
						Style(style.Grow(1))
					myui.Dynamic(func() {
						busy := sc.creating.Get()
						components.ActionButton(locales.MobileCreateNoteAction(), components.ButtonPrimary, p).
							Label("mobile-create-note-btn").
							Disabled(busy).
							OnClick(func() {
								sc.createNote(s)
							})
					})
					components.IconButton("refresh", locales.CommonRefresh(), false, p).
						Label("mobile-refresh-notes-btn").
						OnClick(func() {
							sc.reload(s)
						})
				})

			myui.Dynamic(func() {
				notesList := sc.items.Get()
				if len(notesList) == 0 {
					uimobile.EmptyState("notes", locales.MobileNotesEmpty(), p)
					return
				}
				components.ScrollContainer(p, func() {
					myui.Column().
						Label("mobile-notes-list").
						Style(style.Width(style.Fill), style.Padding(12), style.Gap(10)).
						Children(func() {
							for i := range notesList {
								n := notesList[i]
								uimobile.TapCard("mobile-note-"+string(n.ID), p, func() {
									myui.Row().
										Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween)).
										Children(func() {
											myui.Text(n.Title).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(14),
												style.FontWeight(600),
												style.TextColor(p.Ink),
												style.SingleLine(true),
											)
											components.PillBadge(string(n.NoteType), p)
										})
								}).OnClick(func() {
									sc.openNote(s, n)
								})
							}
						})
				})
			})

			uimobile.BottomSheet(sc.detailOpen, locales.MobileTabNotes(), []float32{0.7, 0.94}, p, func() {
				myui.Dynamic(func() {
					noteID := sc.selectedNoteID.Get()
					title := sc.selectedTitle.Get()
					body := sc.selectedBody.Get()
					blocks := sc.selectedBlocks.Get()
					var issues []protocol.Issue
					if s.Store != nil && s.Store.Bridge != nil {
						if brd := s.Store.Bridge.Board(); brd != nil {
							issues = brd.Issues
						}
					}
					components.ScrollContainer(p, func() {
						myui.Column().
							Style(style.Width(style.Fill), style.Padding(16), style.Gap(12)).
							Children(func() {
								myui.Text(title).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(17),
									style.FontWeight(600),
									style.TextColor(p.Ink),
								)
								if len(blocks) > 0 {
									bizblock.RenderBlockTree(p, &bizblock.DocContext{
										NoteID:   noteID,
										DocTitle: title,
										Blocks:   blocks,
										Issues:   issues,
										ReadOnly: true,
										Compact:  true,
									})
								} else if strings.TrimSpace(body) != "" {
									rich.RenderMarkdown(p, rich.VvMarkdownProps{
										Source:    body,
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

func (sc *Screen) reload(s *shell.Shell) {
	_ = s.Tasks.Go("mobile-notes-list", func(ctx context.Context) {
		rep, err := s.Store.Bridge.Call(ctx, protocol.EndpointNoteList.Op(), protocol.NoteListRequest{})
		if err != nil {
			return
		}
		var list []protocol.Note
		if json.Unmarshal(rep.Payload, &list) != nil {
			return
		}
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		s.Store.DispatchUI(func() {
			sc.items.Set(slices.Clone(list))
		})
	})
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
			sc.reload(s)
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

func (sc *Screen) openNote(s *shell.Shell, n protocol.Note) {
	sc.selectedNoteID.Set(string(n.ID))
	sc.selectedTitle.Set(n.Title)
	sc.selectedBody.Set("")
	sc.selectedBlocks.Set(nil)
	sc.detailOpen.Set(true)
	device.HapticSelection()
	_ = s.Tasks.Go("mobile-note-read", func(ctx context.Context) {
		if n.NoteType == protocol.NoteTypeDoc {
			rep, err := s.Store.Bridge.Call(ctx, protocol.EndpointNoteFileGet.Op(), protocol.NoteFileGetRequest{
				ID:   n.ID,
				Path: "structure/doc.json",
			})
			if err == nil {
				var file protocol.NoteFileContent
				if json.Unmarshal(rep.Payload, &file) == nil {
					if blks := parseMobileDocBlocks(file.Content); len(blks) > 0 {
						//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
						s.Store.DispatchUI(func() {
							sc.selectedBlocks.Set(blks)
						})
						return
					}
				}
			}
		}
		rep, err := s.Store.Bridge.Call(ctx, protocol.EndpointNoteContentGet.Op(), protocol.NoteReadRequest{ID: n.ID})
		if err != nil {
			return
		}
		var content protocol.NoteContent
		if json.Unmarshal(rep.Payload, &content) != nil {
			return
		}
		blks := parseMobileDocBlocks(content.Content)
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		s.Store.DispatchUI(func() {
			if len(blks) > 0 {
				sc.selectedBlocks.Set(blks)
				return
			}
			sc.selectedBody.Set(content.Content)
		})
	})
}
