package engine

import (
	"context"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/media/storage"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func TestNoteServiceIsolatedDocHistoryAndExport(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	sqlSvc, err := store.OpenStore(ctx, home)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })

	clk := kitcore.NewManualClock(1_735_000_000_000)
	tasks := kitcore.NewTaskGroup(ctx)
	t.Cleanup(func() { tasks.Shutdown(time.Second) })

	var linkedIssueID, linkedNoteID, currentBodyNoteID string
	svc := Open(ctx, Deps{
		SQL:     sqlSvc,
		Storage: storage.NewMemoryBackend(clk),
		Clock:   clk,
		Home:    home,
		Tasks:   tasks,
		IssueBodyNoteID: func(_ context.Context, ref string) (string, string, bool) {
			return ref, currentBodyNoteID, true
		},
		SetIssueBodyNote: func(ctx context.Context, id, noteID string) error {
			linkedIssueID = id
			linkedNoteID = noteID
			currentBodyNoteID = noteID
			iss, err := sqlSvc.Issue.Get(ctx, id)
			if err != nil || iss == nil {
				return err
			}
			iss.BodyNoteId = noteID
			return sqlSvc.Issue.Put(ctx, iss)
		},
	})

	md := "# Design\n\nInitial paragraph.\n"
	issueID := "iss_test_1"
	stubID, stubErr := svc.CreateIssueBodyNote(ctx, "Linked Issue", "")
	if stubErr != nil || stubID == "" {
		t.Fatalf("create empty body note stub: %q err=%v", stubID, stubErr)
	}
	currentBodyNoteID = stubID
	if err := sqlSvc.Issue.Put(ctx, &protocol.Issue{
		Id:         issueID,
		Number:     1,
		Title:      "Linked Issue",
		Mandate:    protocol.IssueMandateExplicit("", false),
		Status:     protocol.IssueStatusBacklog,
		Priority:   protocol.PriorityMedium,
		Deliver:    protocol.DeliverableChange,
		CreatedAt:  clk.Now().UnixMilli(),
		BodyNoteId: stubID,
	}); err != nil {
		t.Fatalf("seed issue: %v", err)
	}
	created, apiErr := svc.Create(ctx, protocol.NoteRequest{
		Title:    "Architecture Spec",
		NoteType: protocol.NoteTypeDoc,
		Markdown: &md,
		Issue:    &issueID,
	})
	if apiErr != nil {
		t.Fatalf("note create: %v", apiErr)
	}
	if linkedIssueID != issueID || linkedNoteID != string(created.ID) {
		t.Fatalf("expected issue body note link (%s -> %s), got (%s -> %s)", issueID, created.ID, linkedIssueID, linkedNoteID)
	}
	if _, getErr := svc.Get(ctx, protocol.NoteId(stubID)); getErr == nil {
		t.Fatalf("expected replaced empty body note %q to be deleted", stubID)
	}
	if hist, apiErr := svc.HistoryList(ctx, protocol.NoteHistoryListRequest{ID: created.ID}); apiErr != nil || len(hist) == 0 {
		t.Fatalf("history list: len=%d err=%v", len(hist), apiErr)
	}
}
