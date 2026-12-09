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

func TestActiveIconButtonsDoNotPaintSolidAccent(t *testing.T) {
	p := components.LightPalette
	tester := myui.NewTester(func() {
		components.ApplyTheme(p)
		myui.Row().Style(style.Padding(12), style.Gap(12), style.Width(160), style.Height(64), style.Background(p.Page)).Children(func() {
			components.IconButton("settings", "ActiveIconBtn", true, p)
			components.IconToggleButton("sidebar", 14, "ActiveToggleBtn", true, p)
		})
	}, 160, 64)
	defer tester.Close()
	tester.Frame()

	img := tester.Image()
	accentR, accentG, accentB := uint8(0x4d), uint8(0x7a), uint8(0x2a)
	for _, lbl := range []string{"ActiveIconBtn", "ActiveToggleBtn"} {
		rect, ok := tester.Find(lbl)
		if !ok {
			t.Fatalf("expected %s to render", lbl)
		}
		// Sample corner/background inside the button (away from centered icon strokes).
		px := img.RGBAAt(int(rect.X+3), int(rect.Y+3))
		if px.R == accentR && px.G == accentG && px.B == accentB {
			t.Fatalf("%s painted solid Accent (%02x%02x%02x) instead of subtle Selected surface", lbl, px.R, px.G, px.B)
		}
	}
}

func TestPapertrailsComponentsAndAvatars(t *testing.T) {
	p := components.LightPalette
	if p.Dark {
		t.Fatalf("expected LightPalette.Dark=false")
	}
	query := myui.NewSignal("")
	activeTab := "kanban"
	emptyClicks := 0
	toggled := false

	tester := myui.NewTester(func() {
		components.ApplyTheme(p)
		myui.Column().Style(
			style.Width(720),
			style.Height(520),
			style.Background(p.Page),
		).Children(func() {
			components.Toolbar(p, func() {
				components.SearchFieldWithHint(query, "搜索工单", "⌘J", p)
				components.ActionButtonWithIcon("filter", "筛选", components.ButtonSecondary, p)
			}, func() {
				components.SegmentedControl([]components.SegmentedOption{
					{ID: "kanban", Label: "看板"},
					{ID: "list", Label: "列表"},
					{ID: "gantt", Label: "甘特图"},
				}, activeTab, func(id string) { activeTab = id }, p)
				components.ActionButtonWithIcon("add", "新工单", components.ButtonPrimary, p)
			})

			components.NoticeStrip("warn", "回不了话：还没填 DeepSeek 的 API 密钥", "去设置", components.TagToneBad, nil, p)

			myui.Row().Style(style.Padding(12), style.Gap(12), style.Grow(1)).Children(func() {
				components.ColumnWell(p, func() {
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						components.CountPill("6", false, p)
						components.PriorityBars("urgent", p)
						components.PriorityBars("high", p)
						components.PriorityBars("medium", p)
						components.PriorityBars("low", p)
						components.ProgressRing(1, 3, p)
						components.ProgressRing(3, 3, p)
					})
					components.Card(p, func() {
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							components.TagWithIcon("clock", "执行中", components.TagToneInfo, p)
							components.Tag("Backend", components.TagToneNeutral, p)
							components.Tag("被 #5 阻塞", components.TagToneWait, p)
							components.AgentPill("W-01", "沈括", "backend", p)
						})
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							components.AgentAvatar("owner", "owner", 32, p)
							components.AgentAvatar("全能助手", "orchestrator", 32, p)
							components.ChannelTile("backend-arch", 30, p)
							components.KeyCap("C", p)
							components.ToggleSwitch(toggled, "Enable Island", func() { toggled = !toggled }, p)
						})
					})
					components.SegmentedControlBlock([]components.SegmentedOption{
						{ID: "all", Label: "全部"},
						{ID: "chan", Label: "频道"},
						{ID: "dm", Label: "私聊"},
					}, "all", nil, p)
				})

				components.ColumnWell(p, func() {
					components.EmptyCard(
						"待办还是空的",
						"选好仓库和角色就能派发，或由外部 Agent 认领推进。",
						"新工单",
						"C",
						func() { emptyClicks++ },
						p,
					)
				})
			})
		})
	}, 720, 520)

	tester.Frame()
	if err := tester.Click("列表"); err != nil {
		t.Fatalf("click segmented option 列表 failed: %v", err)
	}
	if activeTab != "list" {
		t.Fatalf("expected activeTab=list, got %q", activeTab)
	}
	if err := tester.Click("Enable Island"); err != nil {
		t.Fatalf("click ToggleSwitch failed: %v", err)
	}
	if !toggled {
		t.Fatalf("expected ToggleSwitch toggled=true")
	}
	if img := tester.Image(); img == nil || img.Bounds().Dx() != 720 {
		t.Fatalf("unexpected Papertrails render image: %v", img)
	}
}

func TestLazyLayoutCacheAndMotionAndIconSizes(t *testing.T) {
	// VV-018: NewLayoutCache and NewFrameArena stay zero-allocated until first use.
	lc := components.NewLayoutCache(64, 1024*1024)
	stats := lc.Stats()
	if stats.Entries != 0 || stats.MaxEntries != 64 || stats.MaxBytes != 1024*1024 {
		t.Fatalf("unexpected idle LayoutCache stats: %+v", stats)
	}
	lc.Clear() // no-op on uninitialized cache

	// VV-052: Link token is neutral Ink, not blue Water.
	if components.LightPalette.Link != components.LightPalette.Ink {
		t.Fatalf("LightPalette.Link = %v, want Ink %v", components.LightPalette.Link, components.LightPalette.Ink)
	}
	if components.DarkPalette.Link != components.DarkPalette.Ink {
		t.Fatalf("DarkPalette.Link = %v, want Ink %v", components.DarkPalette.Link, components.DarkPalette.Ink)
	}

	// VV-059: DefaultMotion respects MotionDisabled().
	t.Cleanup(components.ResetMotionOverride)
	components.SetMotionDisabled(false)
	if anim := components.DefaultMotion.Animation(components.MotionFast, components.DefaultMotion.Out); anim.Duration != components.DefaultMotion.Fast {
		t.Fatalf("expected MotionFast duration %v, got %v", components.DefaultMotion.Fast, anim.Duration)
	}
	components.SetMotionDisabled(true)
	if anim := components.DefaultMotion.Animation(components.MotionFast, components.DefaultMotion.Out); anim.Duration != 0 {
		t.Fatalf("expected 0 duration when motion disabled, got %v", anim.Duration)
	}

	// VV-060: 7 standard IconSize constants.
	sizes := []components.IconSize{
		components.IconSize2XS,
		components.IconSizeXS,
		components.IconSizeSM,
		components.IconSizeMD,
		components.IconSizeLG,
		components.IconSizeXL,
		components.IconSize2XL,
	}
	want := []float32{10, 12, 14, 16, 20, 24, 48}
	for i, got := range sizes {
		if got != want[i] {
			t.Fatalf("IconSize[%d] = %v, want %v", i, got, want[i])
		}
	}
}

func TestScrollContainerBoundsAndSingleLineEllipsis(t *testing.T) {
	p := components.LightPalette
	long120 := "SuperLongIdentifierThatExceedsContainerWidthByFar_0123456789_ABCDEFGHIJKLMNOPQRSTUVWXYZ_abcdefghijklmnopqrstuvwxyz_0123456"
	if len(long120) < 120 {
		t.Fatalf("expected >=120 chars, got %d", len(long120))
	}

	var scrollEl myui.Element
	var menuEl myui.Element
	var pillEl myui.Element
	var noticeEl myui.Element

	tester := myui.NewTester(func() {
		components.ApplyTheme(p)
		myui.Column().Style(style.Width(240), style.Height(200), style.MinHeight(0), style.MinWidth(0)).Children(func() {
			noticeEl = components.NoticeStrip("warn", long120, "Fix", components.TagToneWait, nil, p)
			scrollEl = components.ScrollContainer(p, func() {
				myui.Column().Style(style.Gap(6), style.MinWidth(0), style.Width(style.Percent(100))).Children(func() {
					menuEl = components.MenuRow("file", long120, "⌘K", false, p)
					pillEl = components.AgentPill("W-01", long120, "backend", p)
					for range 20 {
						myui.Box().Style(style.Height(30), style.Width(style.Percent(100)), style.NoShrink(true))
					}
				})
			})
		})
	}, 240, 200)

	tester.Frame()

	// ScrollContainer must stay bounded inside its 200px flex parent instead of expanding to >600px content height.
	sb := scrollEl.Bounds()
	if sb.H <= 0 || sb.H > 200 {
		t.Fatalf("ScrollContainer height = %.1f, want bounded in (0, 200]", sb.H)
	}
	// Long 120-char labels must truncate cleanly and never overflow the 240px container width.
	for name, b := range map[string]myui.Rect{
		"NoticeStrip": noticeEl.Bounds(),
		"MenuRow":     menuEl.Bounds(),
		"AgentPill":   pillEl.Bounds(),
	} {
		if b.W > 240.5 {
			t.Fatalf("%s width = %.1f, overflows 240px container", name, b.W)
		}
	}
}
