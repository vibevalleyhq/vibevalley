// Package notes implements VibeValley Mobile's Collaborative Notes reader and quick-note creator.
package notes

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/rich"
	"vibevalley.dev/vibevalley/internal/mobile/device"
	"vibevalley.dev/vibevalley/internal/mobile/shell"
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
	detailOpen    *myui.Signal[bool]
	selectedTitle *myui.Signal[string]
	selectedBody  *myui.Signal[string]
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
		detailOpen:    myui.NewSignal(false),
		selectedTitle: myui.NewSignal(""),
		selectedBody:  myui.NewSignal(""),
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
					title := sc.selectedTitle.Get()
					body := sc.selectedBody.Get()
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
								if strings.TrimSpace(body) != "" {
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

func (sc *Screen) openNote(s *shell.Shell, n protocol.Note) {
	sc.selectedTitle.Set(n.Title)
	sc.selectedBody.Set("")
	sc.detailOpen.Set(true)
	device.HapticSelection()
	_ = s.Tasks.Go("mobile-note-read", func(ctx context.Context) {
		rep, err := s.Store.Bridge.Call(ctx, protocol.EndpointNoteContentGet.Op(), protocol.NoteReadRequest{ID: n.ID})
		if err != nil {
			return
		}
		var content protocol.NoteContent
		if json.Unmarshal(rep.Payload, &content) != nil {
			return
		}
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		s.Store.DispatchUI(func() {
			sc.selectedBody.Set(content.Content)
		})
	})
}
