package farm

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func farmFixture(t *testing.T, call shopTransport) (*Page, *shell.Shell, *myui.Tester, func(string)) {
	t.Helper()
	b := bridge.NewBridge(nil)
	t.Cleanup(b.Close)
	if err := b.AttachEmbedded(call); err != nil {
		t.Fatal(err)
	}
	issue := protocol.NewIssue("yard", 42, "Review layout", 1700000000000)
	a, beta := "Design", "Release"
	b.ApplyBundle(protocol.SliceMaskBoard|protocol.SliceMaskFarm|protocol.SliceMaskCollab, protocol.SliceBundle{
		Board:  protocol.BoardSlice{Seq: 1, Issues: []protocol.Issue{issue}},
		Farm:   protocol.FarmFrame{Seq: 1, Progress: &protocol.Progress{Coins: 100, Counts: map[string]int64{"issues_done": 3}}, View: protocol.FarmView{OpenIssues: 1, Plots: map[string]protocol.PlotView{"yard": {Number: 42, Title: issue.Title, Crop: protocol.CropLeafy, Stage: protocol.IssueStageKindReviewing}}}},
		Collab: protocol.CollabSlice{Seq: 1, Chat: &protocol.Chat{Channels: []protocol.Channel{{Id: "first", Type: protocol.ChannelTypeChannel, Name: &a}, {Id: "second", Type: protocol.ChannelTypeChannel, Name: &beta}}}},
	})
	s := shell.NewShell(b, platform.NewHost(), false)
	t.Cleanup(s.Close)
	pg := New()
	t.Cleanup(pg.Close)
	pg.Paused = true
	pg.ShopOpen.Set(call != nil)
	tt := myui.NewTester(func() { pg.Render(s) }, 1280, 760)
	t.Cleanup(tt.Close)
	tt.Frame()
	t.Cleanup(func() {
		if u, st := tt.Untracked(), tt.StaticEffects(); len(u)+len(st) != 0 {
			t.Errorf("untracked %v static %v", u, st)
		}
	})
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %s: %v %v", label, err, tt.Texts())
		}
		tt.Advance(350 * time.Millisecond)
		tt.Frame()
	}
	return pg, s, tt, click
}

func TestFarmReportConfirmsChosenChannelOnly(t *testing.T) {
	var messages []protocol.SayRequest
	pg, s, tt, click := farmFixture(t, func(ctx context.Context, op string, b json.RawMessage) (bridge.CallReply, error) {
		var req protocol.SayRequest
		if op != protocol.EndpointChannelMessageSend.Op() || json.Unmarshal(b, &req) != nil {
			t.Fatalf("unexpected %s %s", op, b)
		}
		messages = append(messages, req)
		return bridge.CallReply{}, nil
	})
	pg.ShareUpdateToChannel(s, protocol.SayRequest{Text: "invalid", SendKey: new("invalid-channel")}, func(err error) {
		if err == nil {
			t.Fatal("missing channel accepted")
		}
	})
	click("farm-share-channel")
	text := locales.FarmShareReport("100", "3")
	if !tt.HasText(text) {
		t.Fatal(tt.Texts())
	}
	click(locales.ShareChooseChannel())
	click("#Release")
	click(locales.CommonCancel())
	if len(messages) != 0 {
		t.Fatal(messages)
	}
	click("farm-share-channel")
	click(locales.ShareChooseChannel())
	click("#Release")
	click(locales.ShareSendTo("Release"))
	if len(messages) != 1 || messages[0].Id != "second" || messages[0].Text != text || messages[0].SendKey == nil || *messages[0].SendKey == "" {
		t.Fatal(messages)
	}
}

func TestFarmMountReturnsToTemplatesForServerRepository(t *testing.T) {
	path := t.TempDir()
	var mounted, loaded bool
	pg, _, tt, click := farmFixture(t, func(ctx context.Context, op string, b json.RawMessage) (bridge.CallReply, error) {
		var payload string
		switch op {
		case protocol.EndpointRepoList.Op():
			payload = "[]"
		case protocol.EndpointRepoMount.Op():
			var req protocol.MountRepo
			if json.Unmarshal(b, &req) != nil || req.Path != path {
				t.Fatal(string(b))
			}
			mounted = true
			payload = `{"name":"mounted"}`
		case protocol.EndpointRepoTemplateList.Op():
			var req protocol.RepoTemplateListInput
			if !mounted || json.Unmarshal(b, &req) != nil || req.Id != "mounted" {
				t.Fatal(string(b))
			}
			loaded = true
			payload = `{"kinds":[{"templates":[{"title":"Checklist"}]}]}`
		default:
			t.Fatal(op)
		}
		return bridge.CallReply{Payload: json.RawMessage(payload)}, nil
	})
	click("farm-repo-templates")
	if !tt.HasText(locales.FarmAttachRepo()) {
		t.Fatal(tt.Texts())
	}
	click(locales.ProjectsAbsolutePathToRepo())
	tt.Type(path)
	tt.Frame()
	click(locales.ProjectsMountLocalRepo())
	if !loaded || !pg.ShopOpen.Peek() || !tt.HasText("Checklist") || tt.HasText("farm-template-picker-scrim") {
		t.Fatal(tt.Texts())
	}
}

func TestFarmLocatePreviewAndOpenSameIssue(t *testing.T) {
	pg, s, tt, click := farmFixture(t, nil)
	click("farm-view-tea")
	click(locales.FarmLocateIssue())
	click("#42 Review layout")
	if pg.world.CamPreset != engine.CameraTown || pg.focusIssueID != "yard" || pg.world.SelectedPlot != pg.focus.Index || pg.callout.W == 0 || !tt.HasText(locales.FarmPlotHint()) {
		t.Fatalf("wrong location %+v %v %v", pg.focus, pg.callout, tt.Texts())
	}
	if plotOutline(design.DarkPalette).A < 180 {
		t.Fatal("night outline is translucent against dark crops")
	}
	click("Night")
	var selected string
	s.OnSelectTarget = func(route shell.RouteID, id string) bool {
		if route == shell.RouteBoard {
			selected = id
		}
		return true
	}
	tt.ClickAt(pg.callout.Center())
	tt.Frame()
	if selected != "yard" {
		t.Fatalf("selected %q", selected)
	}
}

func TestFarmScenicAndBuildingHover(t *testing.T) {
	pg, _, tt, click := farmFixture(t, nil)
	view, _ := tt.Find("farm-view")
	move := func(pos math3d.Vec3) {
		x, y, _ := pg.surface.Camera.Project(pos, view.X+view.W*.5, view.Y+view.H*.52)
		tt.MoveTo(myui.Point{X: x, Y: y})
		tt.Frame()
	}
	harbor := math3d.V3(10.5, 1, -2.2)
	move(harbor)
	if tt.Cursor() != style.CursorPointer || !tt.HasText(locales.FarmSwitchView(locales.FarmHarbor())) {
		t.Fatal(tt.Texts())
	}
	click("farm-view-harbor")
	move(harbor)
	if tt.Cursor() == style.CursorPointer || !tt.HasText(locales.FarmScenicView(locales.FarmHarbor())) {
		t.Fatal(tt.Texts())
	}
	click("farm-view-full")
	b := pg.world.Buildings[0]
	move(math3d.V3(b.X, 1, b.Z))
	if tt.Cursor() != style.CursorPointer || !tt.HasText(locales.FarmFocusBuilding()) {
		t.Fatal(tt.Texts())
	}
}
