package story_test

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/pages/story"
)

func TestIssueListStatesAtNarrowWidth(t *testing.T) {
	spec, ok := story.ByID("issue-list-states")
	if !ok {
		t.Fatal("issue list states not registered")
	}
	const width = 280
	for _, p := range []design.Palette{design.LightPalette, design.DarkPalette} {
		k := story.NewKnobs(nil, nil)
		spec.Knobs(k)
		state := k.Enum("state", "List state", "empty")
		tt := myui.NewTester(func() { spec.Render(p, k, story.DataWorstCase) }, width, 400)
		t.Cleanup(tt.Close)
		tt.Frame()
		click := func(action, want string) {
			t.Helper()
			if err := tt.Click(action); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText(want) {
				t.Fatalf("expected %q after %q", want, action)
			}
		}
		state.Set("error")
		tt.Frame()
		click("Retry", "Loading issues…")
		click("Cancel", "No issues yet")
		title := story.FixtureTitle(story.DataWorstCase)
		click("New issue", title)
		line, hasLine := tt.Find(title)
		action, hasAction := tt.Find("Expand")
		if !hasLine || !hasAction || line.W < 100 || line.X+line.W > action.X || action.X+action.W > width {
			t.Fatalf("overflowing title or action: %v %v", line, action)
		}
		click("Expand", "Collapse")
		if wrapped, ok := tt.Find(title); !ok || wrapped.H <= line.H {
			t.Fatalf("title failed to wrap: %v -> %v", line, wrapped)
		}
		click("Collapse", "Expand")
		if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
			t.Fatalf("untracked %v static %v", tt.Untracked(), tt.StaticEffects())
		}
	}
}
