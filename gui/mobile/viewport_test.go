package mobile_test

import (
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/mobile"
	"vibevalley.dev/vibevalley/gui/shell/mobile"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Optional evidence uses synthetic content only, captured by MyGo's CPU renderer.
func capture(t *testing.T, tt *myui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("VV_MOBILE_CAPTURE_DIR")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestMobileCompactScreens(t *testing.T) {
	for _, width := range []float32{320, 390, 430} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			channelName := "发布协作与体验验收"
			inbox := []protocol.InboxItem{
				{Id: "review", Kind: protocol.InboxKindReview, Who: "阿禾", Words: protocol.InboxWords{Title: "验收工单详情页", Body: "工单 #42 已交付，等待确认。"}, Target: protocol.NewInboxTargetIssue("demo")},
				{Id: "mention", Kind: protocol.InboxKindMention, Who: "小溪", Words: protocol.InboxWords{Title: "图标和标签一起保留吗？", Body: "来自频道 · 发布协作与体验验收"}, Target: protocol.NewInboxTargetChat("general")},
				{Id: "fix", Kind: protocol.InboxKindFix, Who: "小叶", Words: protocol.InboxWords{Title: "预览构建失败", Body: "检查最近一次执行的输出。"}, Target: protocol.NewInboxTargetIssue("build")},
			}
			h := newHarness(t, protocol.SliceBundle{Seq: 1, Inbox: protocol.InboxSlice{Seq: 1, Items: inbox}, Collab: protocol.CollabSlice{Seq: 1, Chat: &protocol.Chat{Channels: []protocol.Channel{{Id: "general", Name: &channelName}}}}})
			h.s.Store.SetLocale(protocol.LocaleZh)
			h.s.ServerName.Set("演示工作站")
			h.Resize(width, 740)
			h.Frame()
			capture(t, h.Tester, fmt.Sprintf("inbox-%.0f", width))
			h.click(t, locales.ChannelsReply())
			r := h.next(t, protocol.EndpointChannelMessageList)
			r.reply <- outcome{value: bridge.CallReply{Payload: json.RawMessage(`[{"id":"m1","name":"阿禾","channel":"general","text":"**工单 #42** 已交付，详情页和列表都可以查看验收结果。","attachments":[{"name":"验收清单.md"}]},{"id":"m2","name":"小溪","channel":"general","text":"图标和标签一起保留吗？希望在窄屏下也能快速识别入口。"}]`)}}
			h.wait(t, "验收清单.md")
			h.click(t, locales.MobilePostTo("#"+channelName))
			h.Type("保留标签，方便阅读。")
			h.Frame()
			capture(t, h.Tester, fmt.Sprintf("chat-%.0f", width))
			h.UseScreenReader()
			for _, zoom := range []float32{1, 1.25} {
				h.SetZoom(zoom)
				h.SetInsets(32, 0, 254, 0)
				h.Frame()
				button, ok := h.Find(locales.MobileSendAction())
				if !ok || button.W < 48 || button.H < 48 || button.X < 0 || button.X+button.W > width+1 || button.Y+button.H > 740-254+1 {
					t.Fatalf("send touch target zoom %.2f %+v", zoom, button)
				}
				for _, item := range h.AccessAll() {
					if item.Focusable && strings.HasPrefix(item.Name, "mobile-") {
						t.Fatalf("non-localized control %q", item.Name)
					}
				}
			}
			h.clean(t)
		})
	}
}

func TestUnpairedFormIsTheOnlyScreen(t *testing.T) {
	app := mobile.NewApp(shell.Options{ConfigDir: t.TempDir()})
	defer app.Close()
	s := app.Shell
	s.Store.SetLocale(protocol.LocaleZh)
	s.PairDeviceName.Set("演示手机")
	s.Store.Bridge.SetStatus(bridge.ConnFailed, locales.MobilePairTitle())
	s.PairingSheetOpen.Set(true)
	tt := myui.NewTester(s.View, 320, 740)
	defer tt.Close()
	tt.Frame()
	capture(t, tt, "pairing-320")
	if s.PairServerURL.Peek() != "" || !tt.HasText(locales.MobilePairInstructions()) {
		t.Fatalf("fresh phone lacks desktop pairing guidance: %v", tt.Texts())
	}
	tt.UseScreenReader()
	s.DirectToken.Set("sample-input")
	for _, dark := range []bool{false, true} {
		s.Store.SetDark(dark)
		tt.Frame()
		if _, ok := tt.Find("mobile-bottom-tabs"); ok {
			t.Fatal("unexpected bottom tabs while pairing")
		}
		found := 0
		protected := false
		for _, info := range tt.AccessAll() {
			if info.Name == locales.MobilePairAction() && info.Role == myui.RoleButton {
				found++
			}
			if info.Name == locales.MobileDirectTokenLabel() && info.Password {
				protected = true
			}
		}
		if found != 1 || !protected {
			t.Fatalf("pair actions %d, password %v", found, protected)
		}
	}
}
