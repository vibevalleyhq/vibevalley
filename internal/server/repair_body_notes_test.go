package server

import (
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
)

func TestRepairSyntheticBodyNotesUpgradesBrokenAndPrunesOrphans(t *testing.T) {
	t.Parallel()
	env := newTestEnv(t)

	// Create one healthy issue whose real note_* must remain untouched.
	healthy, apiErr := env.issue.Create(env.ctx, protocol.IssueRequest{Title: "Healthy issue"})
	if apiErr != nil {
		t.Fatalf("create healthy issue: %v", apiErr)
	}

	pool, err := db.OpenSQLiteFile(env.ctx, env.store.SQL.Path())
	if err != nil {
		t.Fatalf("OpenSQLiteFile: %v", err)
	}
	defer func() { _ = pool.Close() }()
	writer := pool.Writer()
	// Inject 1 broken synthetic body note still referenced by an issue.
	brokenNoteID := "issue-iss_broken_451"
	brokenIssueID := "iss_broken_451"
	previewJSON := `{"_tag":"doc","heading":"Legacy Heading","excerpt":"Surviving 140-char excerpt text.","blockCount":10,"slideCount":0,"outline":[]}`
	if _, err := writer.ExecContext(env.ctx, `
		INSERT INTO note (
			id, title, note_type, parent_id, sort_order, in_tree, preview_json,
			by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
		) VALUES (?, 'Broken issue', 'doc', NULL, 0, FALSE, ?, 'user:self', 'User', 0, 0, '[]', 1000, 1000)
	`, brokenNoteID, previewJSON); err != nil {
		t.Fatalf("insert broken note: %v", err)
	}
	if _, err := writer.ExecContext(env.ctx, `
		INSERT INTO issue (
			id, number, title, priority, status, deliver, created_at,
			mandate, blocked_by, findings, questions, assignments, attachments, tags_json, body_note_id, revision
		) VALUES (?, 451, 'Broken issue', 'high', 'backlog', 'change', 1000, '{"strength":"explicit","maxBotReviewRounds":2,"autoSubmitPr":false}', '[]', '[]', '[]', '[]', '[]', '[]', ?, 1)
	`, brokenIssueID, brokenNoteID); err != nil {
		t.Fatalf("insert broken issue: %v", err)
	}
	// Inject 1 orphan synthetic zombie note with no issue reference.
	orphanNoteID := "issue-iss_orphan_999"
	if _, err := writer.ExecContext(env.ctx, `
		INSERT INTO note (
			id, title, note_type, parent_id, sort_order, in_tree, preview_json,
			by_id, by_name, version, seq, human_touched_paths, created_at, updated_at
		) VALUES (?, 'Orphan stub', 'doc', NULL, 0, FALSE, NULL, 'user:self', 'User', 0, 0, '[]', 1000, 1000)
	`, orphanNoteID); err != nil {
		t.Fatalf("insert orphan note: %v", err)
	}

	rep, err := repairSyntheticBodyNotes(env.ctx, env.store.SQL, env.note, env.issue)
	if err != nil {
		t.Fatalf("repairSyntheticBodyNotes: %v", err)
	}
	if rep.UpgradedIssues != 1 || rep.DeletedOrphans != 1 {
		t.Fatalf("unexpected repair report: %+v", rep)
	}

	// Healthy issue note untouched.
	afterHealthy, apiErr := env.issue.Get(env.ctx, healthy.Issue.Id)
	if apiErr != nil || afterHealthy.BodyNoteId != healthy.Issue.BodyNoteId {
		t.Fatalf("healthy issue mutated: before=%q after=%q err=%v", healthy.Issue.BodyNoteId, afterHealthy.BodyNoteId, apiErr)
	}

	// Broken issue now points to a real readable note_* containing surviving heading + excerpt.
	afterBroken, apiErr := env.issue.Get(env.ctx, brokenIssueID)
	if apiErr != nil {
		t.Fatalf("get repaired issue: %v", apiErr)
	}
	if afterBroken.BodyNoteId == brokenNoteID || !strings.HasPrefix(afterBroken.BodyNoteId, "note_") {
		t.Fatalf("expected repaired BodyNoteId to be real note_*, got %q", afterBroken.BodyNoteId)
	}
	content, nErr := env.note.ContentGet(env.ctx, protocol.NoteReadRequest{ID: afterBroken.BodyNoteId})
	if nErr != nil || !strings.Contains(content.Content, "Legacy Heading") || !strings.Contains(content.Content, "Surviving 140-char excerpt text.") {
		t.Fatalf("repaired ContentGet missing preview text: content=%q err=%v", content.Content, nErr)
	}
	dv, dErr := env.note.DocView(env.ctx, protocol.NoteDocViewRequest{ID: afterBroken.BodyNoteId})
	if dErr != nil || len(dv.Blocks) == 0 {
		t.Fatalf("repaired DocView empty/failed: blocks=%d err=%v", len(dv.Blocks), dErr)
	}
	fl, fErr := env.note.FileList(env.ctx, protocol.NoteFileListRequest{ID: afterBroken.BodyNoteId})
	if fErr != nil || len(fl.Files) == 0 {
		t.Fatalf("repaired FileList empty/failed: files=%d err=%v", len(fl.Files), fErr)
	}

	// Both zombie rows removed from note table (including hidden in_tree=FALSE rows).
	remainingStubs, err := env.store.SQL.Note.ListSyntheticStubs(env.ctx)
	if err != nil {
		t.Fatalf("Note.ListSyntheticStubs: %v", err)
	}
	if len(remainingStubs) != 0 {
		t.Fatalf("synthetic zombie rows survived repair: %+v", remainingStubs)
	}

	// Second run is a clean idempotent no-op.
	rep2, err := repairSyntheticBodyNotes(env.ctx, env.store.SQL, env.note, env.issue)
	if err != nil {
		t.Fatalf("second repairSyntheticBodyNotes: %v", err)
	}
	if rep2.UpgradedIssues != 0 || rep2.DeletedOrphans != 0 {
		t.Fatalf("expected idempotent 0-op second run, got %+v", rep2)
	}
}
