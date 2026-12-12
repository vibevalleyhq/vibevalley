package note

import (
	"context"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/storage"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func TestNoteInlineCommentsCRDTRangeTrackingAndMultiUserReplies(t *testing.T) {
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

	svc := Open(ctx, Deps{
		SQL:     sqlSvc,
		Storage: storage.NewMemoryBackend(clk),
		Clock:   clk,
		Home:    home,
		Tasks:   tasks,
		Feed:    stateFeed,
	})

	md := "# 协同排版规范\n\n这里讨论核心网关 SLA 指标与延迟预算。\n"
	created, apiErr := svc.Create(ctx, protocol.NoteRequest{
		Title:    "协同排版规范",
		NoteType: protocol.NoteTypeDoc,
		Markdown: &md,
	})
	if apiErr != nil {
		t.Fatalf("create note: %v", apiErr)
	}

	dv, apiErr := svc.DocView(ctx, protocol.NoteDocViewRequest{ID: created.ID})
	if apiErr != nil || len(dv.Blocks) < 2 {
		t.Fatalf("doc view: blocks=%d err=%v", len(dv.Blocks), apiErr)
	}
	proseBlk := dv.Blocks[1]

	// 1. Alice highlights "核心网关 SLA" (runes [4, 12)) and creates an inline comment.
	aliceCtx := actor.With(ctx, actor.Context{
		UserID:      "u_alice",
		Handle:      "alice",
		DisplayName: "Alice",
		Role:        protocol.UserRoleMember,
		IsTeam:      true,
	})
	th, apiErr := svc.CommentCreate(aliceCtx, protocol.NoteCommentCreateInput{
		ID:          created.ID,
		BlockId:     proseBlk.ID,
		StartOffset: 4,
		EndOffset:   12,
		Body:        "这里的 SLA 需要明确 P99 阈值 @reviewer",
	})
	if apiErr != nil {
		t.Fatalf("CommentCreate: %v", apiErr)
	}
	if th.Quote != "核心网关 SLA" {
		t.Fatalf("expected quote %q, got %q", "核心网关 SLA", th.Quote)
	}
	if th.AuthorName != "Alice" || len(th.Mentions) != 1 || th.Mentions[0].Id != "reviewer" {
		t.Fatalf("unexpected author/mentions: %+v", th)
	}

	// 2. Bob edits the paragraph BEFORE Alice's highlighted range (prepending 6 runes: "【Q4修订】").
	updatedBlk := proseBlk
	updatedBlk.Kind.Prose = &protocol.BlockText{Text: "【Q4修订】这里讨论核心网关 SLA 指标与延迟预算。"}
	if _, apiErr := svc.DocApplyOps(ctx, protocol.NoteDocApplyOpsRequest{
		ID: created.ID,
		Ops: []protocol.DocMutationOp{{
			Op:          protocol.DocMutationOpUpdateBlock,
			UpdateBlock: &protocol.DocMutationUpdateBlock{Block: updatedBlk},
		}},
	}); apiErr != nil {
		t.Fatalf("DocApplyOps: %v", apiErr)
	}

	// 3. Listing comments automatically resolves shifted CRDT offsets [10, 18)!
	list, apiErr := svc.CommentList(ctx, protocol.NoteCommentListInput{ID: created.ID})
	if apiErr != nil || len(list) != 1 {
		t.Fatalf("CommentList: len=%d err=%v", len(list), apiErr)
	}
	if list[0].StartOffset != 10 || list[0].EndOffset != 18 || list[0].Orphaned {
		t.Fatalf("expected shifted CRDT range [10, 18) non-orphaned, got [%d, %d) orphaned=%v", list[0].StartOffset, list[0].EndOffset, list[0].Orphaned)
	}

	// 4. Bob replies in the thread and resolves it.
	bobCtx := actor.With(ctx, actor.Context{
		UserID:      "u_bob",
		Handle:      "bob",
		DisplayName: "Bob",
		Role:        protocol.UserRoleAdmin,
		IsTeam:      true,
	})
	replied, apiErr := svc.CommentReply(bobCtx, protocol.NoteCommentReplyInput{
		ID:        created.ID,
		CommentId: th.ID,
		Body:      "已补充 P99 < 50ms 指标。",
	})
	if apiErr != nil || len(replied.Replies) != 1 || replied.Replies[0].AuthorName != "Bob" {
		t.Fatalf("CommentReply failed: %+v err=%v", replied, apiErr)
	}

	resolved, apiErr := svc.CommentResolve(bobCtx, protocol.NoteCommentResolveInput{
		ID:        created.ID,
		CommentId: th.ID,
		Resolved:  true,
	})
	if apiErr != nil || resolved.Status != protocol.NoteCommentStatusResolved {
		t.Fatalf("CommentResolve failed: %+v err=%v", resolved, apiErr)
	}

	// 5. Deleting the block marks the thread Orphaned=true while keeping the original Quote intact.
	if _, apiErr := svc.DocApplyOps(ctx, protocol.NoteDocApplyOpsRequest{
		ID: created.ID,
		Ops: []protocol.DocMutationOp{{
			Op:          protocol.DocMutationOpDeleteBlock,
			DeleteBlock: &protocol.DocMutationDeleteBlock{BlockId: proseBlk.ID},
		}},
	}); apiErr != nil {
		t.Fatalf("delete block: %v", apiErr)
	}
	afterDel, apiErr := svc.CommentList(ctx, protocol.NoteCommentListInput{ID: created.ID})
	if apiErr != nil || len(afterDel) != 1 || !afterDel[0].Orphaned || afterDel[0].Quote != "核心网关 SLA" {
		t.Fatalf("expected orphaned comment preserving quote, got %+v err=%v", afterDel, apiErr)
	}
}
