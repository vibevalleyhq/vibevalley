package notes

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestNotesInlineCommentsRightRailAndDeepPageTree(t *testing.T) {
	st, sh, _ := newTestNotesShell(t)
	// Add a 3rd-level child page to verify recursive PageTree rendering beyond depth 1.
	st.Entries = append(st.Entries, noteEntry{
		ID:       "note-oauth-sub",
		ParentID: "note-oauth",
		Title:    "JWT 公钥轮换应急预案",
		NoteType: protocol.NoteTypeDoc,
		Icon:     "notes",
		Default:  notesTabEditor,
	})
	st.LoadedCustomDoc = true
	st.DocBlocks = []protocol.DocBlock{
		{
			ID:   "b1",
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 1, Text: "网关高可用评审"}},
		},
		{
			ID:   "b2",
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "请重点核对限流器与熔断降级窗口的一致性。"}},
		},
	}

	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Store.Rev.Get()
			st.Render(sh)
		})
	}, 1440, 900)
	defer tt.Close()
	tt.Frame()

	// Verify 3rd-level page tree row is rendered recursively.
	if _, ok := tt.Find("note-tree-note-oauth-sub"); !ok {
		t.Fatalf("expected 3rd-level page tree row note-tree-note-oauth-sub to mount")
	}

	// Simulate user selecting "限流器与熔断降级" on block b2 and clicking Comment.
	st.beginInlineCommentDraft(sh, "note-arch", "b2", 5, 13, "限流器与熔断降级")
	tt.Frame()

	if _, ok := tt.Find("doc-comment-rail"); !ok {
		t.Fatalf("expected right collaborative rail doc-comment-rail")
	}
	if _, ok := tt.Find("comment-draft-card"); !ok {
		t.Fatalf("expected pending inline comment draft card in right rail")
	}

	// Type comment in draft signal and submit via right rail button.
	st.mu.Lock()
	st.uxLocked().CommentDraftText.Set("建议将熔断恢复窗口设为 15s")
	st.mu.Unlock()
	tt.Frame()

	if err := tt.Click("comment-draft-submit"); err != nil {
		t.Fatalf("click comment-draft-submit: %v", err)
	}
	tt.Frame()

	// Verify inline comment badge mounted on block b2 on the left AND thread card mounted in right rail.
	if _, ok := tt.Find("block-comment-badge-b2"); !ok {
		t.Fatalf("expected block-comment-badge-b2 on annotated block")
	}
	st.mu.Lock()
	threads := st.commentsForNoteLocked("note-arch")
	st.mu.Unlock()
	if len(threads) != 1 || threads[0].Quote != "限流器与熔断降级" {
		t.Fatalf("expected 1 persisted thread, got %+v", threads)
	}
	cid := string(threads[0].ID)
	if _, ok := tt.Find("comment-thread-" + cid); !ok {
		t.Fatalf("expected comment-thread-%s in right rail", cid)
	}

	// Reply to the thread and resolve it.
	st.mu.Lock()
	st.uxLocked().CommentReplyText.Set("已按 15s 更新配置")
	st.mu.Unlock()
	tt.Frame()
	if err := tt.Click("comment-reply-send-" + cid); err != nil {
		t.Fatalf("click reply send: %v", err)
	}
	tt.Frame()

	if err := tt.Click("comment-resolve-" + cid); err != nil {
		t.Fatalf("click resolve: %v", err)
	}
	tt.Frame()

	// Resolved comment highlight/badge disappears from the prose margin.
	if _, ok := tt.Find("block-comment-badge-b2"); ok {
		t.Fatalf("resolved comment badge should be hidden from open prose margin")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}
