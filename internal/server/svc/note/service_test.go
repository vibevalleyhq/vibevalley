package note

import (
	"context"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/storage"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func TestNoteServiceIsolatedDocHistoryAndExport(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	sqlSvc, err := store.OpenService(ctx, home)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })

	clk := kitcore.NewManualClock(1_735_000_000_000)
	tasks := kitcore.NewTaskGroup(ctx)
	t.Cleanup(func() { tasks.Shutdown(time.Second) })
	stateFeed := feed.NewStateFeed()
	t.Cleanup(stateFeed.Close)

	var linkedIssueID, linkedNoteID string
	svc := Open(ctx, Deps{
		SQL:     sqlSvc,
		Storage: storage.NewMemoryBackend(clk),
		Clock:   clk,
		Home:    home,
		Tasks:   tasks,
		Feed:    stateFeed,
		GetIssue: func(_ context.Context, id string) (protocol.Issue, *protocol.ApiError) {
			return protocol.Issue{Id: id}, nil
		},
		SetIssueBodyNote: func(_ context.Context, id, noteID string) (protocol.Issue, *protocol.ApiError) {
			linkedIssueID = id
			linkedNoteID = noteID
			return protocol.Issue{Id: id, BodyNoteId: noteID}, nil
		},
	})

	md := "# Design\n\nInitial paragraph.\n"
	issueID := "iss_test_1"
	if err := sqlSvc.Issue.Put(ctx, &protocol.Issue{
		Id:        issueID,
		Number:    1,
		Title:     "Linked Issue",
		Status:    protocol.IssueStatusBacklog,
		Priority:  protocol.PriorityMedium,
		Deliver:   protocol.DeliverableChange,
		CreatedAt: clk.Now().UnixMilli(),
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
	if _, apiErr := svc.CollabExport(ctx, protocol.NoteCollabExportRequest{ID: created.ID}); apiErr != nil {
		t.Fatalf("collab export: %v", apiErr)
	}
	if hist, apiErr := svc.HistoryList(ctx, protocol.NoteHistoryListRequest{ID: created.ID}); apiErr != nil || len(hist) == 0 {
		t.Fatalf("history list: len=%d err=%v", len(hist), apiErr)
	}
}
