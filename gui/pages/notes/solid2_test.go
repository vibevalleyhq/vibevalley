package notes

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type stampNotesTransport struct {
	mu      sync.Mutex
	notes   []protocol.Note
	ops     []string
	sugList []protocol.Suggestion
}

func (tr *stampNotesTransport) SnapshotBundle() protocol.SliceBundle { return protocol.SliceBundle{} }
func (tr *stampNotesTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}
func (tr *stampNotesTransport) Call(_ context.Context, op string, _ json.RawMessage) (bridge.CallReply, error) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.ops = append(tr.ops, op)
	var out any
	switch op {
	case protocol.EndpointNoteList.Op():
		out = tr.notes
	case protocol.EndpointNoteGet.Op():
		if len(tr.notes) > 0 {
			out = tr.notes[0]
		}
	case protocol.EndpointNoteContentGet.Op():
		out = protocol.NoteContent{Version: 2, Content: "# External Title\n\nBody"}
	case protocol.EndpointNoteCommentList.Op():
		out = []protocol.NoteCommentThread{}
	case protocol.EndpointNotePresenceList.Op():
		out = []protocol.NotePresence{}
	case protocol.EndpointNoteSuggestionList.Op():
		out = tr.sugList
	}
	payload, err := json.Marshal(out)
	return bridge.CallReply{Payload: payload}, err
}

func (tr *stampNotesTransport) countOp(target string) int {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	n := 0
	for _, op := range tr.ops {
		if op == target {
			n++
		}
	}
	return n
}

func TestNotesAndAgentsStampsDriveAutoRefresh(t *testing.T) {
	tr := &stampNotesTransport{
		notes: []protocol.Note{
			{ID: "note-ext-1", Title: "External Note", NoteType: protocol.NoteTypeDoc, Version: 1},
		},
	}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatal(err)
	}
	sh := state.NewApp(b, false)
	t.Cleanup(func() { sh.Close(); b.Close() })

	pg := New()
	t.Cleanup(pg.Close)
	pg.ServerSynced = true

	tt := myui.NewTester(func() { pg.Render(sh) }, 1280, 800)
	t.Cleanup(tt.Close)
	tt.Frame()

	initialLists := tr.countOp(protocol.EndpointNoteList.Op())
	var bundle protocol.SliceBundle
	bundle.Ops.Seq = 2
	bundle.Ops.Stamps = protocol.DomainStamps{Notes: 1}
	b.ApplyBundle(protocol.SliceMaskOps, bundle)
	sh.BumpSlice(protocol.SliceMaskOps)
	tt.Frame()

	if got := tr.countOp(protocol.EndpointNoteList.Op()); got != initialLists+1 {
		t.Fatalf("expected Stamps.Notes bump to refresh note.list (%d -> %d)", initialLists, got)
	}
	found := false
	for _, e := range pg.Entries {
		if e.ID == "note-ext-1" && e.Title == "External Note" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected External Note merged into Entries after Stamps.Notes bump")
	}

	// Select the synced note and verify Stamps.Agents refreshes collaboration suggestions.
	pg.SelectedNoteID.Set("note-ext-1")
	initialSugLists := tr.countOp(protocol.EndpointNoteSuggestionList.Op())
	bundle.Ops.Seq = 3
	bundle.Ops.Stamps = protocol.DomainStamps{Notes: 1, Agents: 1}
	b.ApplyBundle(protocol.SliceMaskOps, bundle)
	sh.BumpSlice(protocol.SliceMaskOps)
	tt.Frame()

	if got := tr.countOp(protocol.EndpointNoteSuggestionList.Op()); got != initialSugLists+1 {
		t.Fatalf("expected Stamps.Agents bump to refresh note.suggestion.list (%d -> %d)", initialSugLists, got)
	}
}
