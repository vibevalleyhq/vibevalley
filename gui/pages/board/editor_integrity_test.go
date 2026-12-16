package board

import (
	"encoding/json"
	"errors"
	"testing"

	"vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestChangingPriorityNeverResubmitsIssueBody(t *testing.T) {
	pg, s, tr := newTestBoardHarness(t)
	pg.SetIssuePriorityOptimistic(s, "iss-1", protocol.PriorityUrgent)
	var req protocol.IssueUpdateInput
	for _, call := range tr.log {
		if call.Op == protocol.EndpointIssueUpdate.Op() {
			if err := json.Unmarshal(call.Payload, &req); err != nil {
				t.Fatal(err)
			}
		}
	}
	if req.Priority == nil || *req.Priority != protocol.PriorityUrgent || req.Title != nil || req.Description != nil {
		t.Fatalf("priority edit submitted unrelated fields: %+v", req)
	}
}

func TestIssueBodyWriteRevisionAndRecovery(t *testing.T) {
	pg, s, tr := newTestBoardHarness(t)
	defer pg.Close()
	ex := pg.ensureExtra()
	ext := ensureBoardExtLocked(ex)
	const id = "note-1"
	ext.bodyDocHash[id] = "base"
	b := newBodyBlock(protocol.BlockKindTypeProse, 0)
	ext.bodyDocBlocks[id] = []protocol.DocBlock{b}
	attempts := 0
	tr.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		if op != protocol.EndpointNoteFileWrite.Op() {
			t.Fatalf("unexpected op %s", op)
		}
		var r protocol.NoteFileWriteRequest
		if err := json.Unmarshal(payload, &r); err != nil {
			t.Fatal(err)
		}
		if r.Origin == nil || !note.IsUserActor(*r.Origin) || len(r.Files) != 1 {
			t.Fatalf("invalid origin or file count: %+v", r)
		}
		f := r.Files[0]
		want := "base"
		if attempts >= 1 {
			want = "next"
		}
		if f.ExpectedHash == nil || *f.ExpectedHash != want {
			t.Fatal("stale hash")
		}
		attempts++
		if attempts == 2 {
			return bridge.CallReply{}, errors.New("conflict")
		}
		if attempts == 3 {
			return bridge.CallReply{Payload: json.RawMessage(`{"suggestions":[{"id":"suggestion"}]}`)}, nil
		}
		raw, _ := json.Marshal(protocol.NoteFileWriteResult{Files: []protocol.NoteFileMeta{{Path: note.DocFilePath, Hash: "next"}}})
		return bridge.CallReply{Payload: raw}, nil
	}
	pg.focusBody(ex, id, b.ID, "草稿🙂", 0)
	pg.flushBody(s, ex, false)
	pg.flushBody(s, ex, false)
	if attempts != 1 || ext.bodyDocHash[id] != "next" || b.Kind.Prose.Text != "" {
		t.Fatal("wrong revision, redundant write, or source mutated")
	}
	for i := 0; i < 2; i++ {
		if err := pg.SaveIssueBodyBlocks(s, id, bodyWithText(ext.bodyDocBlocks[id], b.ID, "keep me")); err == nil || !ext.bodyFailed[id] || ext.bodyDocBlocks[id][0].Kind.Prose.Text != "keep me" {
			t.Fatalf("failed edit #%d was not retained", i)
		}
	}
	if err := pg.SaveIssueBodyBlocks(s, id, ext.bodyDocBlocks[id]); err != nil || ext.bodyFailed[id] {
		t.Fatal("retry failed")
	}
}

func TestIssueBodyKeyboardEditingAndIsolation(t *testing.T) {
	pg, s, tr := newTestBoardHarness(t)
	defer pg.Close()
	ex := pg.ensureExtra()
	ext := ensureBoardExtLocked(ex)
	const id = "note-1"
	b := newBodyBlock(protocol.BlockKindTypeTodo, 0)
	b.Kind.Todo.Checked = true
	ext.bodyDocBlocks[id] = []protocol.DocBlock{b}
	ctx := &blockeditor.DocContext{EditDraft: ext.bodyEditDraft}
	pg.bindBodyEditor(s, ex, id, ctx)
	ctx.OnStartEdit(b.ID, "🙂go")
	ctx.OnSplitBlock(b.ID, "🙂", "go")
	blocks := ext.bodyDocBlocks[id]
	if len(blocks) != 2 || blocks[1].Kind.Todo == nil || blocks[1].Kind.Todo.Checked || blocks[1].Kind.Todo.Text != "go" || blocks[0].Kind.Todo.Text != "🙂" {
		t.Fatal("lost list structure")
	}
	ctx.OnSplitBlock(blocks[1].ID, "", "")
	if ext.bodyDocBlocks[id][1].Kind.Type != protocol.BlockKindTypeProse {
		t.Fatal("empty list item did not exit")
	}
	ctx.OnDuplicateBlock(b.ID)
	if ext.bodyDocBlocks[id][1].ID == b.ID {
		t.Fatal("duplicate identity")
	}
	n := len(tr.log)
	ctx.OnDeleteBlock(ext.bodyDocBlocks[id][1].ID)
	if len(tr.log) != n+1 {
		t.Fatal("deletion must write once")
	}
	ctx.OnStartEdit(b.ID, "kept")
	ctx.OnToggleSelectBlock(b.ID)
	pg.leaveBody(s)
	n = len(tr.log)
	ctx.OnCommitEdit(b.ID, "late blur")
	if len(tr.log) != n || ext.bodyEditBlockID != "" || len(ext.bodySelectedIDs) != 0 || ext.bodyDocBlocks[id][0].Kind.Todo.Text != "kept" {
		t.Fatal("stale blur, lost draft or leaked selection")
	}
}

func TestIssueCommentRetryIdentity(t *testing.T) {
	pg, s, tr := newTestBoardHarness(t)
	defer pg.Close()
	var keys []string
	tr.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		var r protocol.IssueCommentCreateInput
		if err := json.Unmarshal(payload, &r); err != nil || r.SendKey == nil {
			t.Fatal("missing key")
		}
		keys = append(keys, *r.SendKey)
		if len(keys) < 3 {
			return bridge.CallReply{}, errors.New("timeout")
		}
		return bridge.CallReply{}, nil
	}
	for _, text := range []string{"one", "one", "two", "two"} {
		_ = pg.CommentOnBoardIssue(s, "iss-1", text)
	}
	if keys[0] != keys[1] || keys[1] == keys[2] || keys[2] == keys[3] {
		t.Fatalf("wrong retry identity %v", keys)
	}
}
