// Package notes implements VibeValley Mobile's Collaborative Notes reader and quick-note creator.
package notes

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
	"vibevalley.dev/vibevalley/gui/components/syntax"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/device"
	"vibevalley.dev/vibevalley/gui/shell/mobile"
	"vibevalley.dev/vibevalley/internal/client/bridge"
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
	notice        *myui.Signal[string]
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
		newTitle: myui.NewSignal(""),
		creating: myui.NewSignal(false), notice: myui.NewSignal(""),
		detailOpen:    myui.NewSignal(false),
		selectedNote:  myui.NewSignal(noteDetailKey{}),
		selectedTitle: myui.NewSignal(""),
		reloadTick:    myui.NewSignal[uint64](1),
	}
}

// Render mounts the mobile Notes creator, directory list, and note reader page.
func (sc *Screen) Render(s *shell.Shell) {
	p := s.Env.Palette
	notesAsync := newMobileNotesListAsync(sc, s)
	sc.notesAsync = notesAsync
	detailAsync := newMobileNoteDetailAsync(sc, s)
	sc.detailAsync = detailAsync

	myui.Column().
		Label("mobile-notes-screen").
		Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).
		Children(func() {
			myui.Show(sc.detailOpen, func() {
				renderMobileNoteDetailView(sc, s, p, detailAsync)
			}, func() {
				renderMobileNotesCreatorBar(sc, s, p)
				shell.Notice(sc.notice, p)
				renderMobileNotesList(sc, s, p, notesAsync)
			})
		})
}

func newMobileNotesListAsync(sc *Screen, s *shell.Shell) *myui.Async[[]protocol.Note] {
	return myui.NewAsync(func() uint64 {
		return sc.reloadTick.Get()
	}, func(ctx context.Context, _ uint64) ([]protocol.Note, error) {
		if s == nil || s.Store == nil || s.Store.Bridge == nil {
			return nil, nil
		}
		list, err := bridge.CallEndpoint[[]protocol.Note](ctx, s.Store.Bridge, protocol.EndpointNoteList, protocol.NoteListRequest{})
		if err != nil {
			return nil, err
		}
		return slices.Clone(list), nil
	})
}

func newMobileNoteDetailAsync(sc *Screen, s *shell.Shell) *myui.Async[noteDetailData] {
	return myui.NewAsync(func() noteDetailKey {
		return sc.selectedNote.Get()
	}, func(ctx context.Context, key noteDetailKey) (noteDetailData, error) {
		return fetchMobileNoteDetail(ctx, s, key)
	})
}

func fetchMobileNoteDetail(ctx context.Context, s *shell.Shell, key noteDetailKey) (noteDetailData, error) {
	if key.ID == "" || s == nil || s.Store == nil || s.Store.Bridge == nil {
		return noteDetailData{}, nil
	}
	if key.NoteType == protocol.NoteTypeDoc {
		if file, err := bridge.CallEndpoint[protocol.NoteFileContent](ctx, s.Store.Bridge, protocol.EndpointNoteFileGet, protocol.NoteFileGetRequest{
			ID:   key.ID,
			Path: "structure/doc.json",
		}); err == nil {
			if blks := parseMobileDocBlocks(file.Content); len(blks) > 0 {
				return noteDetailData{ID: string(key.ID), Blocks: blks}, nil
			}
		}
	}
	content, err := bridge.CallEndpoint[protocol.NoteContent](ctx, s.Store.Bridge, protocol.EndpointNoteContentGet, protocol.NoteReadRequest{ID: key.ID})
	if err != nil {
		return noteDetailData{ID: string(key.ID)}, err
	}
	if blks := parseMobileDocBlocks(content.Content); len(blks) > 0 {
		return noteDetailData{ID: string(key.ID), Blocks: blks}, nil
	}
	return noteDetailData{ID: string(key.ID), Body: content.Content}, nil
}

func renderMobileNoteDetailView(sc *Screen, s *shell.Shell, p design.Palette, detailAsync *myui.Async[noteDetailData]) {
	shell.ActionButton(locales.MobileBack(), design.ButtonGhost, p).OnClick(func() {
		sc.notice.Set("")
		sc.detailOpen.Set(false)
		sc.selectedNote.Set(noteDetailKey{})
	})
	shell.Notice(sc.notice, p)
	shell.AsyncContent(p, detailAsync, func(detail noteDetailData) {
		design.ScrollContainer(p, func() {
			renderMobileNoteDetailBody(sc, s, p, detail)
		}).TrackScroll(s.ScrollState("mobile:notes:detail:" + detail.ID))
	})
}

func renderMobileNoteDetailBody(sc *Screen, s *shell.Shell, p design.Palette, detail noteDetailData) {
	if detail.ID != sc.selectedNote.Get().ID {
		design.Text(locales.MobileLoading(), design.RoleMuted, p)
		return
	}
	title := sc.selectedTitle.Get()
	bodyWidth := max(1, myui.Current().Size().Get().Width-32)
	issues := mobileBoardIssues(s)
	openIssue := func(number uint32) { openMobileBoardIssue(sc, s, number) }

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
				return
			}
			if strings.TrimSpace(detail.Body) != "" {
				rich.RenderMarkdown(p, rich.VvMarkdownProps{
					Source:       detail.Body,
					OnIssuePress: func(e rich.VvIssuePressEvent) { openIssue(e.Number) },
					Width:        bodyWidth,
					Cache:        s.Env.LayoutCache,
					Highlight:    syntax.ShikiHighlight,
				})
			}
		})
}

func mobileBoardIssues(s *shell.Shell) []protocol.Issue {
	if s.Store == nil || s.Store.Bridge == nil {
		return nil
	}
	if brd := s.Store.Bridge.Board(); brd != nil {
		return brd.Issues
	}
	return nil
}

func openMobileBoardIssue(sc *Screen, s *shell.Shell, number uint32) {
	if board := s.Store.Bridge.Board(); board != nil {
		for _, issue := range board.Issues {
			if issue.Number == int64(number) && issue.Id != "" {
				sc.notice.Set("")
				s.OpenIssue(issue.Id)
				return
			}
		}
	}
	sc.notice.Set(locales.MobileTargetUnavailable())
}

func renderMobileNotesCreatorBar(sc *Screen, s *shell.Shell, p design.Palette) {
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
			input := shell.TextField(sc.newTitle, locales.MobileNewNotePlaceholder(), p)
			input.
				OnSubmit(func() {
					if !input.Composing() {
						sc.createNote(s)
					}
				}).
				Key("mobile-new-note-input").
				Style(style.Grow(1))
			shell.ActionButton(locales.MobileCreateNoteAction(), design.ButtonPrimary, p).
				Key("mobile-create-note-btn").
				Disabled(func() bool { return sc.creating.Get() || strings.TrimSpace(sc.newTitle.Get()) == "" }).
				OnClick(func() { sc.createNote(s) })
			shell.IconButton("refresh", locales.CommonRefresh(), false, p).
				Key("mobile-refresh-notes-btn").
				OnClick(func() { sc.reload() })
		})
}

func renderMobileNotesList(sc *Screen, s *shell.Shell, p design.Palette, notesAsync *myui.Async[[]protocol.Note]) {
	design.ScrollContainer(p, func() {
		shell.AsyncContent(p, notesAsync, func(notes []protocol.Note) {
			if len(notes) == 0 {
				shell.EmptyState("notes", locales.MobileNotesEmpty(), p)
				return
			}
			myui.Column().Label("mobile-notes-list").Style(style.Width(style.Fill), style.Padding(12), style.Gap(10)).Children(func() {
				for _, n := range notes {
					renderMobileNoteCard(sc, s, p, n)
				}
			})
		})
	}).TrackScroll(s.ScrollState("mobile:notes:list"))
}

func renderMobileNoteCard(sc *Screen, s *shell.Shell, p design.Palette, n protocol.Note) {
	summary := noteSummary(n)
	shell.TapCard("mobile-note-"+string(n.ID), p, func() {
		design.Text(n.Title, design.RoleHeading, p)
		if summary != "" {
			design.Ellipsis(summary, design.RoleMuted, p, style.Width(style.Fill))
		}
	}).Label(n.Title).OnClick(func() { sc.openNote(s, n) })
}

func (sc *Screen) reload() {
	sc.reloadTick.Update(func(v uint64) uint64 { return v + 1 })
}

func (sc *Screen) createNote(s *shell.Shell) {
	title := strings.TrimSpace(sc.newTitle.Peek())
	if title == "" || sc.creating.Peek() {
		return
	}
	sc.notice.Set("")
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

func (sc *Screen) openNote(_ *shell.Shell, n protocol.Note) {
	sc.notice.Set("")
	sc.selectedTitle.Set(n.Title)
	sc.selectedNote.Set(noteDetailKey{ID: n.ID, NoteType: n.NoteType})
	sc.detailOpen.Set(true)
	device.HapticSelection()
}
