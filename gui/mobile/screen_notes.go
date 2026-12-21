package mobile

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/device"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type noteDetailKey struct {
	ID       protocol.NoteId
	NoteType protocol.NoteType
	Reload   uint64
}

type noteDetailData struct {
	ID     string
	Body   string
	Blocks []protocol.DocBlock
}

type noteMeta struct {
	title    string
	noteType protocol.NoteType
}

type notesScreen struct {
	newTitle    *myui.Signal[string]
	creating    *myui.Signal[bool]
	notice      *myui.Signal[string]
	reloadTick  *myui.Signal[uint64]
	meta        map[protocol.NoteId]noteMeta
	notesAsync  *myui.Async[[]protocol.Note]
	detailAsync *myui.Async[noteDetailData]
}

func newNotesScreen() *notesScreen {
	return &notesScreen{
		newTitle:   myui.NewSignal(""),
		creating:   myui.NewSignal(false),
		notice:     myui.NewSignal(""),
		reloadTick: myui.NewSignal[uint64](1),
		meta:       make(map[protocol.NoteId]noteMeta),
	}
}

func (sc *notesScreen) rememberMeta(n protocol.Note) {
	if sc.meta == nil {
		sc.meta = make(map[protocol.NoteId]noteMeta)
	}
	sc.meta[n.ID] = noteMeta{title: n.Title, noteType: n.NoteType}
}

func (sc *notesScreen) titleOf(id protocol.NoteId) string {
	if m, ok := sc.meta[id]; ok {
		return m.title
	}
	return ""
}

func (sc *notesScreen) noteTypeOf(id protocol.NoteId) protocol.NoteType {
	if m, ok := sc.meta[id]; ok && m.noteType != "" {
		return m.noteType
	}
	return protocol.NoteTypeDoc
}

func (sc *notesScreen) renderList(a *App, p design.Palette) {
	notesAsync := myui.NewAsync(func() uint64 {
		return sc.reloadTick.Get()
	}, func(ctx context.Context, _ uint64) ([]protocol.Note, error) {
		if a == nil || a.Store == nil || a.Store.Bridge == nil {
			return nil, nil
		}
		list, err := a.Store.Bridge.Call(ctx, protocol.OpNoteList, protocol.NoteListRequest{})
		if err != nil {
			return nil, err
		}
		return slices.Clone(list), nil
	})
	sc.notesAsync = notesAsync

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
					input := TextField(sc.newTitle, locales.MobileNewNotePlaceholder(), p)
					input.
						OnSubmit(func() {
							if input.Composing() {
								return
							}
							sc.createNote(a)
						}).
						Key("mobile-new-note-input").
						Style(style.Grow(1))
					ActionButton(locales.MobileCreateNoteAction(), design.ButtonPrimary, p).
						Key("mobile-create-note-btn").
						Disabled(func() bool { return sc.creating.Get() || strings.TrimSpace(sc.newTitle.Get()) == "" }).
						OnClick(func() {
							sc.createNote(a)
						})
					IconButton("refresh", locales.CommonRefresh(), false, p).
						Key("mobile-refresh-notes-btn").
						OnClick(func() {
							sc.reload()
						})
				})

			Notice(sc.notice, p)
			design.ScrollContainer(p, func() {
				AsyncContent(p, notesAsync, func(notes []protocol.Note) {
					if len(notes) == 0 {
						EmptyState("notes", locales.MobileNotesEmpty(), p)
						return
					}
					myui.Column().Label("mobile-notes-list").Style(style.Width(style.Fill), style.Padding(12), style.Gap(10)).Children(func() {
						for _, n := range notes {
							sc.rememberMeta(n)
							summary := noteSummary(n)
							TapCard("mobile-note-"+string(n.ID), p, func() {
								design.Text(n.Title, design.RoleHeading, p)
								if summary != "" {
									design.Ellipsis(summary, design.RoleMuted, p, style.Width(style.Fill))
								}
							}).Label(n.Title).OnClick(func() { a.OpenNote(n) })
						}
					})
				})
			}).TrackScroll(a.ScrollState("mobile:notes:list"))
		})
}

func (sc *notesScreen) renderDetail(a *App, noteID protocol.NoteId, p design.Palette) {
	noteType := sc.noteTypeOf(noteID)
	detailAsync := myui.NewAsync(func() noteDetailKey {
		return noteDetailKey{ID: noteID, NoteType: noteType, Reload: sc.reloadTick.Get()}
	}, func(ctx context.Context, key noteDetailKey) (noteDetailData, error) {
		if key.ID == "" || a == nil || a.Store == nil || a.Store.Bridge == nil {
			return noteDetailData{}, nil
		}
		if key.NoteType == protocol.NoteTypeDoc {
			if file, err := a.Store.Bridge.Call(ctx, protocol.OpNoteFileGet, protocol.NoteFileGetRequest{
				ID:   key.ID,
				Path: "structure/doc.json",
			}); err == nil {
				if blks := parseMobileDocBlocks(file.Content); len(blks) > 0 {
					return noteDetailData{ID: string(key.ID), Blocks: blks}, nil
				}
			}
		}
		content, err := a.Store.Bridge.Call(ctx, protocol.OpNoteContentGet, protocol.NoteReadRequest{ID: key.ID})
		if err != nil {
			return noteDetailData{ID: string(key.ID)}, err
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
			if !a.Router.InSystemStack() {
				ActionButton(locales.MobileBack(), design.ButtonGhost, p).OnClick(a.CloseNote)
			}
			Notice(sc.notice, p)
			AsyncContent(p, detailAsync, func(detail noteDetailData) {
				design.ScrollContainer(p, func() {
					if detail.ID != string(noteID) {
						design.Text(locales.MobileLoading(), design.RoleMuted, p)
						return
					}
					title := sc.titleOf(noteID)
					bodyWidth := max(1, myui.Current().Size().Get().Width-32)
					var issues []protocol.Issue
					if a.Store != nil && a.Store.Bridge != nil {
						if brd := a.Store.Bridge.Board(); brd != nil {
							issues = brd.Issues
						}
					}
					openIssue := func(number uint32) {
						if board := a.Store.Bridge.Board(); board != nil {
							for _, issue := range board.Issues {
								if issue.Number == int64(number) && issue.Id != "" {
									sc.notice.Set("")
									a.OpenIssue(issue.Id)
									return
								}
							}
						}
						sc.notice.Set(locales.MobileTargetUnavailable())
					}
					myui.Column().
						Style(style.Width(style.Fill), style.Padding(16), style.Gap(12)).
						Children(func() {
							design.Text(title, design.RoleTitle, p)
							if len(detail.Blocks) > 0 {
								bizblock.RenderBlockTree(p, &bizblock.DocContext{
									NoteID:          detail.ID,
									DocTitle:        title,
									Blocks:          detail.Blocks,
									Issues:          issues,
									OnNavigateIssue: openIssue,
									ReadOnly:        true,
									Compact:         true,
								})
							} else if strings.TrimSpace(detail.Body) != "" {
								rich.RenderMarkdown(p, rich.VvMarkdownProps{
									Source:       detail.Body,
									OnIssuePress: func(e rich.VvIssuePressEvent) { openIssue(e.Number) },
									Width:        bodyWidth,
									Cache:        a.Store.Env.LayoutCache,
									Highlight:    design.ShikiHighlight,
								})
							}
						})
				}).TrackScroll(a.ScrollState("mobile:notes:detail:" + detail.ID))
			})
		})
}

func (sc *notesScreen) reload() {
	sc.reloadTick.Update(func(v uint64) uint64 { return v + 1 })
}

func (sc *notesScreen) createNote(a *App) {
	title := strings.TrimSpace(sc.newTitle.Peek())
	if title == "" || sc.creating.Peek() {
		return
	}
	sc.notice.Set("")
	sc.creating.Set(true)
	_ = a.Tasks.Go("mobile-note-create", func(ctx context.Context) {
		_, err := a.Store.Bridge.Call(ctx, protocol.OpNoteCreate, protocol.NoteRequest{
			Title:    title,
			NoteType: protocol.NoteTypeDoc,
		})
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		a.Store.DispatchUI(func() {
			sc.creating.Set(false)
			if err != nil {
				sc.notice.Set(locales.MobileActionFailed())
				return
			}
			if strings.TrimSpace(sc.newTitle.Peek()) == title {
				sc.newTitle.Set("")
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

func noteSummary(n protocol.Note) string {
	var parts []string
	if updated := max(n.Updated, n.At); updated > 0 {
		parts = append(parts, locales.MobileNoteUpdated(time.UnixMilli(updated).Local().Format("2006-01-02 15:04")))
	}
	if n.Preview != nil && n.Preview.Doc != nil {
		if text := strings.Join(strings.Fields(n.Preview.Doc.Excerpt), " "); text != "" {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, " · ")
}
