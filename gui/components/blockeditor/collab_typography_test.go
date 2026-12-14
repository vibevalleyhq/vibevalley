package blockeditor_test

import (
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestRichCodecLosslessMathImageAndEntityRoundTrip(t *testing.T) {
	src := "核心公式 $E = mc^2$ 关联 [[note:note-arch|架构总纲]] 与 #42 以及截图 ![网关拓扑](asset/topo.png)"
	tx := blockeditor.MarkdownToRichText(src, nil)
	got := blockeditor.RichTextToMarkdown(tx)
	for _, token := range []string{"$E = mc^2$", "[[note:note-arch|架构总纲]]", "#42", "![网关拓扑](asset/topo.png)"} {
		if !strings.Contains(got, token) {
			t.Fatalf("RichTextToMarkdown lost %q: got %q", token, got)
		}
	}
}

func TestDetectWikilinkTriggerAtCaretPreservesTrailingText(t *testing.T) {
	text := "前置说明 [[网关 后置段落保留"
	// Caret right after "[[网关" (rune index 9)
	q, startB, endB, ok := blockeditor.DetectWikilinkTriggerAtCaret(text, 9)
	if !ok || q != "网关" {
		t.Fatalf("expected query 网关, got ok=%v q=%q", ok, q)
	}
	replaced := text[:startB] + "[[note-gw|网关高可用]]" + text[endB:]
	if replaced != "前置说明 [[note-gw|网关高可用]] 后置段落保留" {
		t.Fatalf("unexpected mid-sentence replacement: %q", replaced)
	}
}

func TestInlineCommentHighlightsSuggestionDiffAndCommentRailFlow(t *testing.T) {
	p := design.LightPalette
	targetBlock := "b1"
	afterText := "本文汇总 core-gateway 双周高可用与容灾改造排期。"
	sugSummary := "补充容灾范围"

	comments := []protocol.NoteCommentThread{
		{
			ID:          "cmt-1",
			NoteId:      "note-arch",
			BlockId:     "b1",
			Quote:       "core-gateway",
			StartOffset: 5,
			EndOffset:   17,
			AuthorId:    "user-1",
			AuthorName:  "苏晴",
			AuthorKind:  protocol.ActorRefKindUser,
			Body:        "请确认限流阈值是否包含灰度集群",
			Status:      protocol.NoteCommentStatusOpen,
			CreatedAt:   1700000000000,
		},
	}
	sugs := []protocol.Suggestion{
		{
			ID:     "sug-inline-1",
			NoteId: "note-arch",
			Path:   "structure/doc.json",
			Author: "沈括",
			Status: protocol.SuggestionStatusOpen,
			Change: protocol.SuggestionChange{
				Target:  &targetBlock,
				Content: &afterText,
				Summary: &sugSummary,
			},
		},
	}

	peerOff := uint32(2)
	peerEnd := uint32(6)
	var selectedComment, acceptedSug, repliedBody string
	var resolvedState bool
	var submittedDraft blockeditor.PendingCommentDraft
	var submittedBody string

	draftSig := myui.NewSignal("")
	replySig := myui.NewSignal("")
	draft := &blockeditor.PendingCommentDraft{
		BlockID:     "b1",
		StartOffset: 0,
		EndOffset:   4,
		Quote:       "本文汇总",
	}

	tt := myui.NewTester(func() {
		myui.Row().Children(func() {
			ctx := &blockeditor.DocContext{
				NoteID:   "note-arch",
				DocTitle: "架构总纲",
				Blocks: []protocol.DocBlock{
					{
						ID:   "b1",
						Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "本文汇总 core-gateway 双周高可用改造排期。"}},
					},
				},
				Comments:        comments,
				ActiveCommentID: "cmt-1",
				Suggestions:     sugs,
				Presences: []blockeditor.BlockPresence{
					{BlockID: "b1", ActorID: "agent-1", Name: "沈括", IsAgent: true, Offset: &peerOff, EndOffset: &peerEnd},
				},
				OnSelectComment:    func(cid string) { selectedComment = cid },
				OnAcceptSuggestion: func(sid string) { acceptedSug = sid },
			}
			blockeditor.RenderBlockTree(p, ctx)
			blockeditor.CommentRail(p, blockeditor.CommentRailProps{
				ActiveTab:       blockeditor.CommentRailTabComments,
				ShowOutlineTab:  true,
				Peers:           ctx.Presences,
				Comments:        comments,
				ActiveCommentID: "cmt-1",
				Draft:           draft,
				DraftText:       draftSig,
				ReplyText:       replySig,
				Suggestions:     sugs,
				NowMs:           1700000060000,
				OnSubmitDraft: func(d blockeditor.PendingCommentDraft, body string) {
					submittedDraft = d
					submittedBody = body
				},
				OnSelectComment:    func(cid string) { selectedComment = cid },
				OnReplyComment:     func(_, body string) { repliedBody = body },
				OnResolveComment:   func(_ string, res bool) { resolvedState = res },
				OnAcceptSuggestion: func(sid string) { acceptedSug = sid },
			})
		})
	}, 1200, 800)
	defer tt.Close()
	tt.Frame()

	for _, want := range []string{
		"block-comment-badge-b1",
		"block-inline-diff-sug-inline-1",
		"inline-sug-accept-sug-inline-1",
		"doc-comment-rail",
		"collab-presence-strip",
		"comment-draft-card",
		"comment-thread-cmt-1",
		"comment-resolve-cmt-1",
	} {
		if _, ok := tt.Find(want); !ok {
			t.Fatalf("expected UI element %q to mount", want)
		}
	}

	// Click block comment badge -> selects first thread on block.
	if err := tt.Click("block-comment-badge-b1"); err != nil {
		t.Fatalf("click block-comment-badge-b1: %v", err)
	}
	if selectedComment != "cmt-1" {
		t.Fatalf("expected selectedComment=cmt-1, got %q", selectedComment)
	}

	// Accept inline diff directly inside block.
	if err := tt.Click("inline-sug-accept-sug-inline-1"); err != nil {
		t.Fatalf("click inline-sug-accept-sug-inline-1: %v", err)
	}
	if acceptedSug != "sug-inline-1" {
		t.Fatalf("expected acceptedSug=sug-inline-1, got %q", acceptedSug)
	}

	// Submit pending inline comment draft in right rail.
	draftSig.Set("这里需要补压测基线 @agent:codex")
	tt.Frame()
	if err := tt.Click("comment-draft-submit"); err != nil {
		t.Fatalf("click comment-draft-submit: %v", err)
	}
	if submittedDraft.Quote != "本文汇总" || submittedBody != "这里需要补压测基线 @agent:codex" {
		t.Fatalf("unexpected draft submission: %+v / %q", submittedDraft, submittedBody)
	}

	// Reply & resolve active thread in right rail.
	replySig.Set("收到，已在灰度集群验证")
	tt.Frame()
	if err := tt.Click("comment-reply-send-cmt-1"); err != nil {
		t.Fatalf("click comment-reply-send-cmt-1: %v", err)
	}
	if repliedBody != "收到，已在灰度集群验证" {
		t.Fatalf("expected reply body, got %q", repliedBody)
	}
	if err := tt.Click("comment-resolve-cmt-1"); err != nil {
		t.Fatalf("click comment-resolve-cmt-1: %v", err)
	}
	if !resolvedState {
		t.Fatalf("expected resolvedState=true")
	}

	assertCleanTester(t, tt)
}

func TestCommentRailPreservesScrollOnThreadSelect(t *testing.T) {
	p := design.LightPalette
	scroll := myui.NewScrollState()
	activeID := myui.NewSignal("cmt-0")
	comments := make([]protocol.NoteCommentThread, 20)
	for i := range comments {
		id := protocol.NoteCommentId("cmt-" + string(rune('a'+(i%26))) + string(rune('0'+(i/10))) + string(rune('0'+(i%10))))
		if i == 0 {
			id = "cmt-0"
		}
		comments[i] = protocol.NoteCommentThread{
			ID:         id,
			NoteId:     "note-1",
			BlockId:    "b1",
			AuthorId:   "user-1",
			AuthorName: "Lucas",
			AuthorKind: protocol.ActorRefKindUser,
			Body:       "这是一条用于测试长评论列表滚动位置在点击与重绘后不跳回顶部的评论正文。",
			Status:     protocol.NoteCommentStatusOpen,
		}
	}

	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			blockeditor.CommentRail(p, blockeditor.CommentRailProps{
				ActiveTab:       blockeditor.CommentRailTabComments,
				Width:           300,
				Comments:        comments,
				ActiveCommentID: activeID.Get(),
				ScrollState:     scroll,
				OnSelectComment: func(cid string) {
					activeID.Set(cid)
				},
			})
		})
	}, 340, 360)
	defer tt.Close()
	tt.Frame()

	scroll.ScrollTo(0, 320)
	tt.Frame()
	scrolledY := scroll.Y()
	if scrolledY < 200 {
		t.Fatalf("expected comment rail to scroll down before click, got Y=%v", scrolledY)
	}

	targetID := string(comments[4].ID)
	if err := tt.Click("comment-thread-" + targetID); err != nil {
		t.Fatalf("click comment-thread-%s: %v", targetID, err)
	}
	tt.Frame()

	if activeID.Peek() != targetID {
		t.Fatalf("expected active comment %q, got %q", targetID, activeID.Peek())
	}
	if afterY := scroll.Y(); afterY != scrolledY {
		t.Fatalf("expected comment rail scroll Y=%v preserved across Dynamic rebuild, got %v", scrolledY, afterY)
	}
	assertCleanTester(t, tt)
}
