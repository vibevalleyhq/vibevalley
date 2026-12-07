package components_test

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func TestAll114IconsCompileAndDraw(t *testing.T) {
	if got := components.IconCount(); got != 114 {
		t.Fatalf("expected 114 icons, got %d", got)
	}
	names := components.AllIconNames()
	if len(names) != 114 {
		t.Fatalf("expected 114 icon names, got %d", len(names))
	}
	for _, name := range names {
		if !components.HasIcon(name) {
			t.Fatalf("HasIcon(%q) = false", name)
		}
		compiled, err := components.CompileIcon(name)
		if err != nil {
			t.Fatalf("CompileIcon(%q) failed: %v", name, err)
		}
		if compiled == nil || len(compiled.Shapes) == 0 {
			t.Fatalf("CompileIcon(%q) returned empty shapes", name)
		}
	}

	p := components.DarkPalette
	tester := myui.NewTester(func() {
		components.ApplyTheme(p)
		myui.Row().Style(style.Padding(8), style.Gap(4)).Children(func() {
			for _, name := range names[:12] {
				components.Icon(name, 16, p.Ink)
			}
		})
	}, 320, 48)
	tester.Frame()
	img := tester.Image()
	if img == nil || img.Bounds().Dx() != 320 {
		t.Fatalf("unexpected icon render image: %v", img)
	}
}

func TestTokensAndMotionOverride(t *testing.T) {
	light := components.PaletteForMode(false)
	dark := components.PaletteForMode(true)
	if light.Dark || !dark.Dark {
		t.Fatalf("unexpected dark flags: light=%v dark=%v", light.Dark, dark.Dark)
	}
	if _, ok := light.Tone(components.ToneAccent); !ok {
		t.Fatalf("ToneAccent missing")
	}
	if _, ok := dark.Tone(components.TonePage); !ok {
		t.Fatalf("TonePage missing")
	}
	theme := dark.ToMyGoTheme()
	if !theme.Dark || theme.Accent != dark.Accent {
		t.Fatalf("ToMyGoTheme mismatch")
	}

	components.SetMotionDisabled(true)
	defer components.ResetMotionOverride()
	if !components.MotionDisabled() {
		t.Fatalf("expected MotionDisabled=true")
	}
	if d := components.DefaultMotion.Duration(components.MotionFast); d != 0 {
		t.Fatalf("expected 0 duration when motion disabled, got %v", d)
	}
	components.SetMotionDisabled(false)
	if d := components.DefaultMotion.Duration(components.MotionNormal); d == 0 {
		t.Fatalf("expected non-zero duration when motion enabled")
	}
}

func TestLayerStackSingleDismissInvariant(t *testing.T) {
	stack := components.NewLayerStack()
	var dismissed []string

	stack.Push(components.LayerEntry{
		ID:             "modal",
		Kind:           components.LayerModal,
		CloseOnEscape:  true,
		CloseOnOutside: true,
		Bounds:         myui.Rect{X: 100, Y: 100, W: 300, H: 200},
		OnDismiss:      func() { dismissed = append(dismissed, "modal") },
	})
	stack.Push(components.LayerEntry{
		ID:             "popover",
		Kind:           components.LayerPopover,
		CloseOnEscape:  true,
		CloseOnOutside: true,
		Bounds:         myui.Rect{X: 120, Y: 120, W: 100, H: 80},
		OnDismiss:      func() { dismissed = append(dismissed, "popover") },
	})

	if stack.Len() != 2 || !stack.IsTop("popover") {
		t.Fatalf("unexpected stack state: len=%d top=%v", stack.Len(), stack.IsTop("popover"))
	}
	if stack.ZIndexFor("popover") <= stack.ZIndexFor("modal") {
		t.Fatalf("expected popover z-index > modal z-index")
	}
	if stack.HandleOutsideClick(150, 150) {
		t.Fatalf("click inside popover should not be consumed as outside click")
	}
	if !stack.HandleOutsideClick(10, 10) {
		t.Fatalf("expected outside click to dismiss top popover")
	}
	if stack.Len() != 1 || !stack.IsTop("modal") {
		t.Fatalf("expected only modal remaining, len=%d", stack.Len())
	}
	if !stack.HandleEscape() {
		t.Fatalf("expected Escape to dismiss modal")
	}
	if stack.Len() != 0 {
		t.Fatalf("expected empty stack, got %d", stack.Len())
	}
	if len(dismissed) != 2 || dismissed[0] != "popover" || dismissed[1] != "modal" {
		t.Fatalf("unexpected dismissal order: %v", dismissed)
	}
}

func TestFrameArenaAndLayoutCache(t *testing.T) {
	arena := components.NewFrameArena()
	r1 := arena.AllocRects(10)
	if len(r1) != 10 {
		t.Fatalf("expected 10 rects, got %d", len(r1))
	}
	s1 := arena.AllocSpans(4)
	if len(s1) != 4 {
		t.Fatalf("expected 4 spans, got %d", len(s1))
	}
	arena.Reset()
	r2 := arena.AllocRects(5)
	if len(r2) != 5 {
		t.Fatalf("expected 5 rects after reset, got %d", len(r2))
	}

	lc := components.NewLayoutCache(64, 1024*1024)
	font := components.TextFont{Size: 14}
	e1 := lc.ShapeText("block-1", 1, "Hello VibeValley 你好世界", font, 240, 1)
	if e1.Draw == nil || e1.Width <= 0 || e1.Height <= 0 {
		t.Fatalf("invalid shaped entry: %+v", e1)
	}
	e2 := lc.ShapeText("block-1", 1, "Hello VibeValley 你好世界", font, 241, 1)
	if e2.ID != e1.ID {
		t.Fatalf("expected retained layout cache hit (id %d != %d)", e2.ID, e1.ID)
	}
	stats := lc.Stats()
	if stats.Hits < 1 || stats.Misses != 1 {
		t.Fatalf("unexpected cache stats: %+v", stats)
	}

	if n := components.GraphemeCount("a你好"); n != 3 {
		t.Fatalf("expected 3 graphemes, got %d", n)
	}
	if next := components.NextGraphemeUTF16("a😀b", 1); next != 3 {
		t.Fatalf("expected UTF-16 offset 3 after surrogate pair emoji, got %d", next)
	}
	if prev := components.PrevGraphemeUTF16("a😀b", 3); prev != 1 {
		t.Fatalf("expected UTF-16 offset 1 before surrogate pair emoji, got %d", prev)
	}
}

func TestPrimitivesRenderAndInteract(t *testing.T) {
	p := components.LightPalette
	query := myui.NewSignal("")
	clicks := 0
	tester := myui.NewTester(func() {
		components.ApplyTheme(p)
		myui.Column().Style(style.Padding(12), style.Gap(8), style.Width(360), style.Height(260)).Children(func() {
			components.ActionButton("Save", components.ButtonPrimary, p).OnClick(func() {
				clicks++
			})
			components.IconButton("settings", "Settings", true, p)
			components.IconButtonDanger("delete", "Delete", p)
			components.CompactIconButton("check", "Approve", components.CompactToneAccent, p)
			components.IconCaretButton("open", "Open in editor", false, p)
			components.IconToggleButton("sidebar", 14, "Toggle sidebar", true, p)
			components.TextField(query, "Enter text", p)
			components.SearchField(query, "Search...", p)
			myui.Row().Style(style.Gap(6)).Children(func() {
				components.PillBadge("Go", p)
				components.Tag("Ready", components.TagToneOk, p)
				components.StatusDot(8, p.Leaf)
				components.AvatarChip("VV", 24, p.Accent, p.OnAccent)
			})
			components.Divider(p)
			components.FloatingPill(p, func() {
				components.Icon("wbCursor", 14, p.Ink)
				components.PillDivider(p)
				components.Icon("wbPen", 14, p.Muted)
			})
		})
	}, 360, 260)

	tester.Frame()
	if err := tester.Click("Save"); err != nil {
		t.Fatalf("click Save failed: %v", err)
	}
	if clicks != 1 {
		t.Fatalf("expected 1 click, got %d", clicks)
	}
}
