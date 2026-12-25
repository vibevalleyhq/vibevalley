package projects

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestChatAnswerSelectionToComposer(t *testing.T) {
	pg, s, transport := newSeededProjectsHarness(t)
	dir := initTempGitRepoUX(t)
	repo := BuildRepoEntry("demo", dir, nil, nil)
	repo.Layout.OpenChatSession("sess", "vivian", dir, new("CI"))
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.markSessionEventsLoadedLocked("sess")
	msg := "CI\n\n```ui\n" + `import { useState, Card, Slider, Metric } from "vv:ui";

export default function CIEstimate() {
  const [n, setN] = useState(3);
  return (
    <Card>
      <Slider label="Workers" value={n} min={1} max={6} step={1} onChange={setN} />
      <Metric label="Minutes" value={String(2 + 2 * Math.ceil(12 / n))} />
    </Card>
  );
}` + "\n```"
	pg.SessionEvents["sess"] = []protocol.SessionEvent{{Seq: 1, Type: protocol.SessionEventTypeAssistantMessage, Text: msg, Time: 1730000000000}}
	const original = "保留草稿"
	pg.ChatDraft.Set(original)
	tt := myui.NewTester(func() {
		myui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ChatFeed(design.LightPalette, s, pg)
			ChatComposer(design.LightPalette, s, pg)
		})
	}, 880, 860)
	defer tt.Close()
	tt.Frame()
	sliderInfo, ok := tt.AccessByRole(myui.RoleSlider, "Workers")
	if !ok {
		t.Fatalf("missing Workers slider: %+v", tt.AccessAll())
	}
	sr := sliderInfo.Bounds
	tt.ClickAt(myui.Point{X: sr.X + sr.W*0.4, Y: sr.Y + sr.H*0.5})
	tt.Frame()
	tt.Key(0, myui.KeyRight)
	tt.Frame()
	if !tt.HasExactText("8") {
		t.Fatal(tt.Texts())
	}
	pg.ux.ComposerInputRef.SetTextSelection(2, 2)
	if err := tt.Click(locales.ChatAddSelection()); err != nil {
		t.Fatal(err, tt.Texts())
	}
	want := "保留 " + locales.ChatAnswerSelection() + " · Workers = 4 草稿"
	if draft := pg.ChatDraft.Peek(); draft != want {
		t.Fatalf("draft %q, want %q", draft, want)
	}
	tt.Key(myui.Cmd, myui.KeyZ)
	if draft := pg.ChatDraft.Peek(); draft != original {
		t.Fatalf("undo: %q", draft)
	}
	for _, draft := range []string{"!ls", "/bash pwd", "/clear"} {
		pg.ChatDraft.Set(draft)
		pg.insertAnswerSelection(s, "sess", []rich.Selection{{Label: "a", Value: "b"}})
		if pg.ChatDraft.Peek() != draft {
			t.Fatal("modified command")
		}
	}
	pg.ChatDraft.Set(original)
	pg.insertAnswerSelection(s, "other", []rich.Selection{{Label: "a", Value: "b"}})
	if pg.ChatDraft.Peek() != original {
		t.Fatal("modified other session")
	}
	transport.mu.Lock()
	defer transport.mu.Unlock()
	if slices.Contains(transport.ops, protocol.OpSessionSend.Op()) {
		t.Fatal("sent a prompt during preview")
	}
}
