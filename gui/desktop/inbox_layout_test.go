package desktop

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestInboxLayout(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	sh.SetTheme("light")
	start := time.Date(2026, 12, 13, 15, 30, 0, 0, time.Local)
	now := start.UnixMilli()
	items := []protocol.InboxItem{
		{
			Id: "mention", Kind: protocol.InboxKindMention, Who: "runner", At: now - 90000,
			Target: protocol.NewInboxTargetChat("motion-studio"),
			Words:  protocol.InboxWords{Title: "小满提到了你", Body: "@你 第一版已经导出了，开头三秒试了两种节奏，你更喜欢哪一个？"},
		},
		{
			Id: "review", Kind: protocol.InboxKindReview, Who: "Claude Code", At: now - 800000,
			Target: protocol.NewInboxTargetIssue("iss-1"),
			Words:  protocol.InboxWords{Title: "视频工作台 · 新增时间线吸附", Body: "预览、撤销与回退测试已通过，等你确认交互。"},
		},
		{
			Id: "mention-2", Kind: protocol.InboxKindMention, Who: "阿岚", At: now - 2200000,
			Target: protocol.NewInboxTargetChat("design"),
			Words:  protocol.InboxWords{Title: "阿岚提到了你", Body: "@你 更新了两版设计稿。主题切换后，状态和焦点保持不变。"},
		},
		{
			Id: "fix", Kind: protocol.InboxKindFix, Who: "Codex", At: now - 7400000,
			Target: protocol.NewInboxTargetSession("check"),
			Words:  protocol.InboxWords{Title: "Codex 遇到了问题", Body: "导出任务因源文件缺失中断，请检查授权和素材路径。"},
		},
		{
			Id: "ask", Kind: protocol.InboxKindAsk, Who: "阿禾", At: now - 18000000,
			Target: protocol.NewInboxTargetIssue("iss-2"),
			Words:  protocol.InboxWords{Title: "阿禾想确认一件事", Body: "正式版封面使用哪组配色？"},
		},
		{
			Id: "long", Kind: protocol.InboxKindMention, Who: strings.Repeat("LongName", 12), At: now - 90000000,
			Target: protocol.NewInboxTargetChat(strings.Repeat("very-long-channel-name", 10)),
			Words:  protocol.InboxWords{Title: strings.Repeat("Long title ", 25), Body: strings.Repeat("Very long notification body. ", 30)},
		},
	}
	chat := &protocol.Chat{
		Channels:     []protocol.Channel{{Id: "motion-studio", Title: "视频工作室"}},
		UserMentions: []protocol.UserMention{{Message: protocol.ChatMessage{Id: "mention", Channel: "motion-studio", Name: "小满", From: "user:man"}}},
	}
	sh.Bridge.ApplyBundle(protocol.SliceMaskInbox|protocol.SliceMaskCollab, protocol.SliceBundle{
		Seq: 2, Inbox: protocol.InboxSlice{Seq: 2, Items: items}, Collab: protocol.CollabSlice{Seq: 2, Chat: chat},
	})
	sh.Navigate(string(shell.RouteInbox))
	wb.Inbox.ToggleItemUnread(sh, "mention-2")
	wb.Inbox.ToggleItemUnread(sh, "long")
	tt := myui.NewTesterWith(sh.View, 1280, 800, myui.TesterOptions{Now: start})
	defer tt.Close()
	shot := func(name string) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		dir := os.Getenv("VV_ACCEPT_SHOTS_DIR")
		if dir == "" {
			return
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, "inbox-"+name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	assertVisible := func(label string) myui.Rect {
		t.Helper()
		r, ok := tt.Find(label)
		if !ok || r.W <= 0 || r.H <= 0 {
			t.Fatalf("missing %q at %+v", label, r)
		}
		return r
	}
	if call := assertVisible("Start Call"); call.Y+call.H > 56 {
		t.Fatalf("start call below toolbar: %v", call)
	}
	shot("light")
	for _, label := range []string{"小满", "#视频工作室", "inbox-item-long", "inbox-shortcut-hints"} {
		assertVisible(label)
	}
	if _, ok := tt.Find("小满提到了你"); ok {
		t.Fatal("duplicate mention title")
	}

	assertVisible(locales.DashboardDmAgo(1))
	tt.Advance(time.Minute)
	assertVisible(locales.DashboardDmAgo(2))

	if err := tt.Click("inbox-reply-toggle-mention"); err != nil {
		t.Fatal(err)
	}
	shot("reply")
	sh.SetTheme("dark")
	sh.MarkDirty()
	tt.Resize(580, 660)
	shot("compact")
	if _, ok := tt.Find("inbox-shortcut-hints"); ok {
		t.Fatal("keyboard guide did not collapse")
	}
	if r := assertVisible("inbox-reply-input-mention"); r.W < 130 {
		t.Fatalf("reply too narrow: %v", r)
	}
	if err := tt.Click("inbox-reply-cancel-mention"); err != nil {
		t.Fatal(err)
	}
	defer sh.SetLocale(sh.Locale)
	sh.SetLocale(protocol.LocaleEn)
	tt.Resize(490, 680)
	shot("narrow-en")
	if r := assertVisible("Mentions"); r.Y < 56 {
		t.Fatalf("filters overlap toolbar: %v", r)
	}
	if r := assertVisible("Archive long"); r.X+r.W > 490 {
		t.Fatalf("long item pushes actions off screen: %v", r)
	}

	wb.Inbox.ArchiveAll(sh)
	shot("empty")
	if _, ok := tt.Find("Archive All"); ok {
		t.Fatal("empty queue has batch actions")
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatalf("untracked reads: %v, static effects: %v", tt.Untracked(), tt.StaticEffects())
	}
}
