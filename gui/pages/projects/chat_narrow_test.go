package projects

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestNarrowChatFeedNoMessageOverlapAndNoDraftBadges(t *testing.T) {
	s, pg := newUXTestShellAndPage(t)
	dir := initTempGitRepoUX(t)
	repo := BuildRepoEntry("demo", dir, nil, nil)
	repo.Branch = "feat/arch-reorg-and-mobile"
	repo.Layout.OpenChatSession("sess-a", "antigravity", dir, new("Alpha"))
	repo.Layout.OpenChatSession("sess-b", "antigravity", dir, new("Beta"))
	if tabA, ok := repo.Layout.FindChatBySessionID("sess-a"); ok {
		repo.Layout.Activate(tabA)
	}

	asstMarkdown := "### 验证与实机验收证据\n\n" +
		"- **全路径跳转单测 + 竞态检测**：\n" +
		"  - 覆盖 [wave2_ux_test.go](file:///tmp/wave2_ux_test.go) 与 [chat_feed.go](file:///tmp/chat_feed.go) 的全路径跳转和状态同步\n" +
		"  - `CGO_ENABLED=1 go test -race ./gui/host/`\n" +
		"- **窄屏布局回归**：当右侧文件树打开时，左侧对话区宽度会收缩到 340px 左右，所有 Markdown 列表和行内代码必须正确换行且高度测量一致。"

	userPrompt := "右边点开文件树，会出现一种情况，先是点开打开文本，然后跳转成高亮的组件。我的理解，咱们其实完全可以直接按照打开文本并且高亮来。只要大小合适并且后缀适配就完全可以。Chat 弹这边好像每次 hover 出来的卡片上面还是会有元素超出。\n\n另外这个元素超出好像有好多地方（就是这种卡片式的）都有这种情况，我觉得大可不必，检查一下统一处理掉吧"

	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.SessionEventsLoaded["sess-a"] = true
	pg.SessionEvents["sess-a"] = []protocol.SessionEvent{
		{
			Seq:  1,
			Type: protocol.SessionEventTypeAssistantMessage,
			Text: asstMarkdown,
			Time: 1730000000000,
		},
		{
			Seq:  2,
			Type: protocol.SessionEventTypeUserMessage,
			Text: userPrompt,
			Time: 1730000060000,
		},
	}
	pg.DraftBySessionID[sessionDraftKey(repo, "sess-b")] = "saved background draft"
	pg.mu.Unlock()

	tester := myui.NewTester(func() {
		myui.Column().
			Style(style.Width(style.Percent(100)), style.Height(style.Percent(100))).
			Children(func() {
				ChatFeed(design.LightPalette, s, pg)
				ChatComposer(design.LightPalette, s, pg)
			})
	}, 860, 680)
	defer tester.Close()

	tester.Frame()
	tester.Resize(340, 680)
	tester.Frame()
	tester.Frame()

	asstRect, ok := tester.Find("chat-assistant-msg-1")
	if !ok {
		t.Fatalf("expected chat-assistant-msg-1 rendered at narrow width")
	}
	userRect, ok := tester.Find("chat-user-msg-2")
	if !ok {
		t.Fatalf("expected chat-user-msg-2 rendered at narrow width")
	}
	if userRect.Y < asstRect.Y+asstRect.H-0.5 {
		t.Fatalf("expected user bubble below assistant message without vertical overlap: assistant=%.1f..%.1f user=%.1f..%.1f",
			asstRect.Y, asstRect.Y+asstRect.H, userRect.Y, userRect.Y+userRect.H)
	}
	if userRect.X < -0.5 || userRect.X+userRect.W > 340.5 {
		t.Fatalf("expected user bubble within 340px viewport, got X=%.1f W=%.1f", userRect.X, userRect.W)
	}
	if _, hasOtherDrafts := tester.Find("chat-other-drafts-badge"); hasOtherDrafts {
		t.Fatalf("expected chat-other-drafts-badge not to be rendered")
	}
}
