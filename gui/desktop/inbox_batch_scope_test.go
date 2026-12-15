package desktop

import (
	myui "github.com/egoist/mygo/ui"
	"slices"
	"testing"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestInboxBatchHonorsFilterAndReplyDestination(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	defer wb.Close()
	defer sh.Close()
	original := sh.Locale
	sh.SetLocale(protocol.LocaleZh)
	defer sh.SetLocale(original)
	items := []protocol.InboxItem{
		{Id: "m", Kind: protocol.InboxKindMention, Target: protocol.NewInboxTargetChat("dev")},
		{Id: "r", Kind: protocol.InboxKindReview, Target: protocol.NewInboxTargetIssue("iss-1")},
		{Id: "q", Kind: protocol.InboxKindAsk, Target: protocol.NewInboxTargetIssue("iss-2")},
		{Id: "x", Kind: protocol.InboxKindFix, Target: protocol.NewInboxTargetSession("check")},
		{Id: "n", Kind: protocol.InboxKindMention, Target: protocol.NewInboxTargetChat("design")},
	}
	sh.Bridge.ApplyBundle(protocol.SliceMaskInbox|protocol.SliceMaskBoard, protocol.SliceBundle{
		Seq: 11, Inbox: protocol.InboxSlice{Seq: 11, Items: items},
		Board: protocol.BoardSlice{Seq: 11, Issues: []protocol.Issue{protocol.NewIssue("iss-1", 104, "Review", 100), protocol.NewIssue("iss-2", 107, "Question", 200)}},
	})
	sh.Navigate("/inbox")
	tt := myui.NewTester(sh.View, 1440, 900)
	defer tt.Close()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	requireText := func(label string) {
		t.Helper()
		if !slices.Contains(tt.Texts(), label) {
			t.Fatalf("missing %q in %v", label, tt.Texts())
		}
	}
	click("Mentions")
	requireText("标记本页 2 条已读")
	requireText("归档本页 2 条")
	click("Mark All Read")
	if sh.InboxUnread() != 3 || wb.Inbox.IsItemRead("r") || !wb.Inbox.IsItemRead("m") || !wb.Inbox.IsItemRead("n") {
		t.Fatal("mark read affected hidden notifications")
	}
	click("撤销")
	if sh.InboxUnread() != 5 {
		t.Fatal("undo read did not restore the two mentions")
	}
	click("Archive All")
	click("All")
	if sh.InboxUnread() != 3 || len(wb.Inbox.ArchivedSnapshot()) != 2 {
		t.Fatal("archive affected hidden notifications")
	}
	for _, id := range []string{"r", "q", "x"} {
		if _, ok := tt.Find("Open Inbox " + id); !ok {
			t.Fatalf("missing hidden notification %s", id)
		}
	}
	click("撤销")
	if sh.InboxUnread() != 5 || len(wb.Inbox.ArchivedSnapshot()) != 0 {
		t.Fatal("undo archive did not restore the two mentions")
	}
	tt.Resize(540, 720)
	tt.Frame()
	click("inbox-reply-toggle-q")
	tt.Type("Reply")
	tt.Frame()
	requireText("回复至工单 #107")
	requireText("发评论")
	for _, label := range []string{"inbox-reply-target-q", "inbox-reply-send-q"} {
		r, ok := tt.Find(label)
		if !ok || r.X < 0 || r.X+r.W > 540 || r.Y < 0 || r.Y+r.H > 720 {
			t.Fatalf("reply element %s clipped %v", label, r)
		}
	}
}
