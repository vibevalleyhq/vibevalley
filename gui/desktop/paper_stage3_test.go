package desktop

import (
	"slices"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	pagesprojects "vibevalley.dev/vibevalley/gui/pages/projects"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestPaperStage3RuntimesModelMenu(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	seedSetupRuntimes(t, wb, stub)
	sh.Navigate(string(shell.RouteRuntimes))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	st := wb.Runtimes
	if st.ModelPickerOpen() {
		t.Fatalf("expected runtime model picker menu closed initially")
	}

	if err := tester.Click("Default Model Selector"); err != nil {
		t.Fatalf("click Default Model Selector: %v", err)
	}
	tester.Frame()
	if !st.ModelPickerOpen() {
		t.Fatalf("expected runtime model picker menu open after trigger click")
	}

	if err := tester.Click(locales.RuntimesRuntimeDefault()); err != nil {
		t.Fatalf("click runtime default menu item: %v", err)
	}
	tester.Frame()
	if st.ModelPickerOpen() {
		t.Fatalf("expected runtime model picker menu closed after selection")
	}
	if !slices.Contains(stub.CallOps(), protocol.EndpointRuntimeSettingUpdate.Op()) {
		t.Fatalf("expected %s RPC, got %v", protocol.EndpointRuntimeSettingUpdate.Op(), stub.CallOps())
	}
}

func TestPaperStage3BoardShortcutsDialog(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	sh.Navigate(string(shell.RouteBoard))
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	wb.Board.SetHelpOpen(true)
	sh.MarkDirty()
	tester.Frame()

	if !wb.Board.HelpOpenSignal().Get() {
		t.Fatalf("expected board shortcuts dialog open")
	}
	if _, ok := tester.Find("shortcuts"); !ok {
		t.Fatalf("expected board shortcuts dialog body rendered")
	}

	tester.Key(0, myui.KeyEscape)
	tester.Frame()
	tester.Advance(300 * time.Millisecond)
	tester.Frame()

	if wb.Board.HelpOpenSignal().Get() {
		t.Fatalf("expected board shortcuts dialog signal closed after Escape")
	}
	if wb.Board.HelpOpen() {
		t.Fatalf("expected board shortcuts HelpOpen synced to false after Escape")
	}
}

func TestPaperStage3ChannelsEllipsisAndQuickSwitcherDialog(t *testing.T) {
	longDesc := "Architecture design review channel covering distributed runtime scheduling, canvas rendering pipeline, and long-horizon memory compaction without pre-chopping text"
	longReply := "Confirmed 150ms backoff threshold across all gateway retries and verified telemetry spans do not drop under burst load in multi-workspace sessions"

	bundle := protocol.SliceBundle{
		Collab: protocol.CollabSlice{
			Seq: 1,
			Chat: &protocol.Chat{
				Channels: []protocol.Channel{
					{
						Id:          "general",
						Type:        protocol.ChannelTypeChannel,
						Default:     true,
						Title:       "general",
						Description: longDesc,
					},
				},
			},
		},
	}
	stub := &stubInProc{bundle: bundle}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh := shell.NewShell(b, platform.NewHost(), true)
	wb := NewWorkbench()
	wb.Bind(sh)

	sh.Navigate(string(shell.RouteChannels))
	tester := myui.NewTester(sh.View, 1280, 800)
	defer tester.Close()
	tester.Frame()

	if !tester.HasExactText(longDesc) {
		t.Fatalf("expected full channel description in EllipsisText without pre-chopping")
	}
	if rect, ok := tester.Find(longDesc); ok && rect.X+rect.W > 1280 {
		t.Fatalf("channel description overflowed viewport: rect=%+v", rect)
	}

	wb.Channels.SetChannelReplyingMessage(sh, &protocol.ChatMessage{Id: "m1", Name: "沈括", Text: longReply})
	sh.MarkDirty()
	tester.Frame()

	foundReply := false
	for _, txt := range tester.Texts() {
		if strings.Contains(txt, longReply) {
			foundReply = true
			break
		}
	}
	if !foundReply {
		t.Fatalf("expected full reply banner text in EllipsisText without pre-chopping")
	}

	wb.OpenQuickSwitcher(sh, true)
	tester.Frame()
	if _, ok := tester.Find("channel-quick-switcher"); !ok {
		t.Fatalf("expected channel-quick-switcher dialog open")
	}
	tester.Key(0, myui.KeyEscape)
	tester.Frame()
	tester.Advance(300 * time.Millisecond)
	tester.Frame()
	if wb.Channels.QuickSwitcherOpen() || wb.Channels.QuickSwitcherOpenSig().Get() {
		t.Fatalf("expected channel-quick-switcher closed after Escape")
	}
}

func TestPaperStage3ChatComposerAnchoredPopover(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	st := wb.Projects
	st.WithLock(func() {
		st.Repos = []*pagesprojects.RepoEntry{{ID: "r1", Name: "demo", Path: t.TempDir()}}
		st.ActiveRepoID = "r1"
	})
	sh.Navigate(string(shell.RouteProjects))
	st.MarkDirty(sh)

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	if err := tester.Click("chat-model-select"); err != nil {
		t.Fatalf("click chat-model-select: %v", err)
	}
	tester.Frame()

	if !st.ModelMenuSig.Get() {
		t.Fatalf("expected chat composer model popover open after trigger click")
	}
	if _, ok := tester.Find("chat-model-popover"); !ok {
		t.Fatalf("expected chat-model-popover rendered inside anchored components.Popover")
	}

	tester.Key(0, myui.KeyEscape)
	tester.Frame()
	tester.Advance(300 * time.Millisecond)
	tester.Frame()

	if st.ModelMenuSig.Get() {
		t.Fatalf("expected chat composer model popover dismissed after Escape")
	}
}
