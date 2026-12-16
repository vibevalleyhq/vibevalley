package widgets_test

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
)

func TestToastStackReactiveDismissAndAutoExpiry(t *testing.T) {
	ts := widgets.NewToastStack()
	var invalidations atomic.Int32
	ts.SetOnInvalidate(func() {
		invalidations.Add(1)
	})
	ts.SetLabels(widgets.ToastLabels{DismissLabel: "Close Toast"})

	revBefore := ts.Rev().Get()
	id1 := ts.Push(time.Now(), "Saved", "All changes synced", design.TagToneOk, 5*time.Second)
	if ts.Rev().Get() <= revBefore {
		t.Fatalf("expected ToastStack.Rev to bump on Push")
	}

	tester := myui.NewTester(func() {
		ts.Render(design.LightPalette)
	}, 640, 400)
	defer tester.Close()
	tester.Frame()

	// Dismissing via button must immediately remove the toast and bump Rev.
	revMid := ts.Rev().Get()
	if err := tester.Click("Close Toast"); err != nil {
		t.Fatalf("click dismiss button: %v", err)
	}
	tester.Frame()
	if ts.Rev().Get() <= revMid {
		t.Fatalf("expected ToastStack.Rev to bump on Dismiss")
	}
	if len(ts.Items()) != 0 {
		t.Fatalf("expected toast %s dismissed, remaining=%d", id1, len(ts.Items()))
	}

	// Short-lived toast should auto-expire via ToastViewportBase clock and invoke onInvalidate.
	tester.MoveTo(myui.Point{X: 10, Y: 10})
	invalidations.Store(0)
	ts.Push(time.Now(), "Ephemeral", "", design.TagToneInfo, 40*time.Millisecond)
	tester.Frame()
	tester.Advance(60 * time.Millisecond)
	if len(ts.Items()) != 0 {
		t.Fatalf("expected short-lived toast to auto-expire, remaining=%d", len(ts.Items()))
	}
	if invalidations.Load() < 2 {
		t.Fatalf("expected invalidation on push + expiry, got %d", invalidations.Load())
	}
}

func TestToastStackUndoActionRunsOnceAndDismisses(t *testing.T) {
	ts := widgets.NewToastStack()
	ts.SetLabels(widgets.ToastLabels{DismissLabel: "Dismiss"})

	var undoCount atomic.Int32
	id := ts.PushWithAction(time.Now(), "Deleted message", "Press Undo to restore", design.TagToneNeutral, 5*time.Second, "Undo", func() {
		undoCount.Add(1)
	})
	if id == "" || len(ts.Items()) != 1 || ts.Items()[0].ActionLabel != "Undo" {
		t.Fatalf("unexpected toast item after PushWithAction: %+v", ts.Items())
	}

	tester := myui.NewTester(func() {
		ts.Render(design.LightPalette)
	}, 640, 400)
	defer tester.Close()
	tester.Frame()

	if err := tester.Click("Undo"); err != nil {
		t.Fatalf("click Undo button: %v", err)
	}
	tester.Frame()
	if undoCount.Load() != 1 {
		t.Fatalf("expected Undo callback to run once, got %d", undoCount.Load())
	}
	if len(ts.Items()) != 0 {
		t.Fatalf("expected toast dismissed after Undo click, remaining=%d", len(ts.Items()))
	}
	// Re-triggering the same ID must be a no-op.
	if ts.TriggerAction(id) || undoCount.Load() != 1 {
		t.Fatalf("expected TriggerAction on dismissed toast to be a no-op")
	}

	// Dismissing without clicking Undo must NOT fire onAction.
	var dismissedUndo atomic.Int32
	id2 := ts.PushWithAction(time.Now(), "Archived all", "", design.TagToneNeutral, 5*time.Second, "Undo", func() {
		dismissedUndo.Add(1)
	})
	if !ts.Dismiss(id2) || dismissedUndo.Load() != 0 {
		t.Fatalf("expected Dismiss to skip onAction, got count=%d", dismissedUndo.Load())
	}
}

func TestCommandPaletteLayerStackIntegration(t *testing.T) {
	stack := design.NewLayerStack()

	// CommandPalette with 16 items must mount all 16 items inside virtualized List (Overscan(8))
	// and allow selecting the 16th item.
	cpState := widgets.NewCommandPaletteState()
	cpState.Open.Set(true)
	var triggered atomic.Int32
	items := make([]widgets.CommandItem, 16)
	for i := range items {
		idx := int32(i + 1)
		items[i] = widgets.CommandItem{
			ID:     fmt.Sprintf("cmd-%d", i),
			Title:  fmt.Sprintf("Command %d", i+1),
			Action: func() { triggered.Store(idx) },
		}
	}
	cpTester := myui.NewTester(func() {
		widgets.CommandPaletteWithLabels(design.LightPalette, stack, cpState, func() []widgets.CommandItem { return items }, widgets.CommandPaletteLabels{
			Placeholder: "搜索命令...",
			EmptyText:   "无匹配命令",
			ClearLabel:  "清空",
		})
	}, 800, 600)
	defer cpTester.Close()
	cpTester.Frame()
	if !stack.Contains("command-palette") {
		t.Fatalf("expected CommandPalette to register in LayerStack")
	}
	if _, ok := cpTester.Find("Command 16"); !ok {
		t.Fatalf("expected 16th command item to be mounted in ScrollView (no 12-item clip)")
	}
	cpState.Selected.Set(15)
	cpTester.Frame()
	cpState.Query.Set("Command 16")
	cpTester.Frame()
	if err := cpTester.Click("Command 16"); err != nil {
		t.Fatalf("click filtered Command 16: %v", err)
	}
	if cpState.Open.Get() || triggered.Load() != 16 {
		t.Fatalf("expected Command 16 triggered and closed, open=%v triggered=%d", cpState.Open.Get(), triggered.Load())
	}
}
