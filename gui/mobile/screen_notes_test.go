package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type mobileNotesTestTransport struct {
	mu      sync.Mutex
	bundle  protocol.SliceBundle
	notes   []protocol.Note
	docJSON map[protocol.NoteId]string
	mdBody  map[protocol.NoteId]string
}

func (t *mobileNotesTestTransport) Call(_ context.Context, op string, body json.RawMessage) (bridge.CallReply, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	encode := func(v any) (bridge.CallReply, error) {
		raw, err := json.Marshal(v)
		return bridge.CallReply{Seq: t.bundle.Seq, Payload: raw}, err
	}
	switch op {
	case protocol.EndpointNoteList.Op():
		return encode(t.notes)
	case protocol.EndpointNoteFileGet.Op():
		var req protocol.NoteFileGetRequest
		_ = json.Unmarshal(body, &req)
		if raw, ok := t.docJSON[req.ID]; ok && req.Path == "structure/doc.json" {
			return encode(protocol.NoteFileContent{
				NoteId:   req.ID,
				Path:     req.Path,
				Encoding: protocol.NoteFileEncodingUtf8,
				Content:  raw,
			})
		}
		return bridge.CallReply{}, errors.New("file not found")
	case protocol.EndpointNoteContentGet.Op():
		var req protocol.NoteReadRequest
		_ = json.Unmarshal(body, &req)
		return encode(protocol.NoteContent{
			Version: 1,
			Content: t.mdBody[req.ID],
		})
	}
	return encode(struct{}{})
}

func (t *mobileNotesTestTransport) SnapshotBundle() protocol.SliceBundle {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.bundle
}

func (t *mobileNotesTestTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func newTestMobileAppForNotes(t *testing.T, tr *mobileNotesTestTransport) *App {
	t.Helper()
	app := NewApp(Options{
		ConfigDir: t.TempDir(),
	})
	t.Cleanup(app.Close)
	if err := app.Store.Bridge.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	return app
}

func TestMobileNotesDocJSONRenderAll30BlocksReadOnly(t *testing.T) {
	allKinds := []protocol.BlockKindType{
		protocol.BlockKindTypeProse, protocol.BlockKindTypeHeading, protocol.BlockKindTypeBulleted,
		protocol.BlockKindTypeNumbered, protocol.BlockKindTypeTodo, protocol.BlockKindTypeCallout,
		protocol.BlockKindTypeQuote, protocol.BlockKindTypeCode, protocol.BlockKindTypeDivider,
		protocol.BlockKindTypeToggle, protocol.BlockKindTypeColumns, protocol.BlockKindTypeColumn,
		protocol.BlockKindTypeTable, protocol.BlockKindTypeBookmark, protocol.BlockKindTypeToc,
		protocol.BlockKindTypePageBreak, protocol.BlockKindTypeChart, protocol.BlockKindTypeDiagram,
		protocol.BlockKindTypeMath, protocol.BlockKindTypeKpi, protocol.BlockKindTypeCompare,
		protocol.BlockKindTypeSvgArtifact, protocol.BlockKindTypeMotionScene, protocol.BlockKindTypeWidget,
		protocol.BlockKindTypePreview, protocol.BlockKindTypeEmbed, protocol.BlockKindTypeMedia,
		protocol.BlockKindTypeBaseEmbed, protocol.BlockKindTypeIssueCard, protocol.BlockKindTypeIssueList,
	}
	blocks := make([]protocol.DocBlock, 0, len(allKinds))
	for _, k := range allKinds {
		blocks = append(blocks, bizblock.DefaultBlockForKind(k))
	}
	rawDoc, err := json.Marshal(struct {
		Version int                 `json:"version"`
		Blocks  []protocol.DocBlock `json:"blocks"`
	}{Version: 1, Blocks: blocks})
	if err != nil {
		t.Fatalf("marshal doc.json: %v", err)
	}

	tr := &mobileNotesTestTransport{
		bundle: protocol.SliceBundle{Seq: 1},
		notes: []protocol.Note{
			{ID: "note-mobile-doc", Title: "Mobile 30-Block Doc", NoteType: protocol.NoteTypeDoc, Version: 1},
		},
		docJSON: map[protocol.NoteId]string{
			"note-mobile-doc": string(rawDoc),
		},
	}
	app := newTestMobileAppForNotes(t, tr)
	tt := myui.NewTester(app.View, 390, 844)
	defer tt.Close()
	tt.Frame()

	app.OpenNote(tr.notes[0])
	tt.Advance(300 * time.Millisecond)

	deadline := time.Now().Add(2 * time.Second)
	for (app.notes.detailAsync == nil || len(app.notes.detailAsync.Peek().Blocks) == 0) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	if got := len(app.notes.detailAsync.Peek().Blocks); got != 30 {
		t.Fatalf("expected 30 blocks loaded from structure/doc.json, got %d", got)
	}
	tt.Frame()

	if len(tt.Untracked()) != 0 {
		t.Fatalf("expected 0 untracked signals, got %v", tt.Untracked())
	}
	if len(tt.StaticEffects()) != 0 {
		t.Fatalf("expected 0 static effects, got %v", tt.StaticEffects())
	}
}

func TestMobileNotesMarkdownFallbackWhenDocJSONAbsent(t *testing.T) {
	tr := &mobileNotesTestTransport{
		bundle: protocol.SliceBundle{Seq: 1},
		notes: []protocol.Note{
			{ID: "note-mobile-md", Title: "Legacy Markdown Note", NoteType: protocol.NoteTypeDoc, Version: 1},
		},
		docJSON: map[protocol.NoteId]string{},
		mdBody: map[protocol.NoteId]string{
			"note-mobile-md": "# Fallback Title\n\nPlain markdown body.",
		},
	}
	app := newTestMobileAppForNotes(t, tr)
	tt := myui.NewTester(app.View, 390, 844)
	defer tt.Close()
	tt.Frame()

	app.OpenNote(tr.notes[0])
	tt.Advance(300 * time.Millisecond)

	deadline := time.Now().Add(2 * time.Second)
	for (app.notes.detailAsync == nil || app.notes.detailAsync.Peek().Body == "") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		tt.Frame()
	}
	detail := app.notes.detailAsync.Peek()
	if detail.Body == "" || len(detail.Blocks) != 0 {
		t.Fatalf("expected markdown fallback body loaded and 0 blocks, body=%q blocks=%d", detail.Body, len(detail.Blocks))
	}
	tt.Frame()

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("expected clean signals, untracked=%v static=%v", tt.Untracked(), tt.StaticEffects())
	}
}
