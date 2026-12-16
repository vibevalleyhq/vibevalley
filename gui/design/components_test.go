package design_test

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestAll114IconsCompileAndDraw(t *testing.T) {
	if got := design.IconCount(); got != 114 {
		t.Fatalf("expected 114 icons, got %d", got)
	}
	names := design.AllIconNames()
	if len(names) != 114 {
		t.Fatalf("expected 114 icon names, got %d", len(names))
	}
	for _, name := range names {
		if !design.HasIcon(name) {
			t.Fatalf("HasIcon(%q) = false", name)
		}
		compiled, err := design.CompileIcon(name)
		if err != nil {
			t.Fatalf("CompileIcon(%q) failed: %v", name, err)
		}
		if compiled == nil || len(compiled.Shapes) == 0 {
			t.Fatalf("CompileIcon(%q) returned empty shapes", name)
		}
	}

	p := design.DarkPalette
	tester := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Row().Style(style.Padding(8), style.Gap(4)).Children(func() {
			for _, name := range names[:12] {
				design.Icon(name, 16, p.Ink)
			}
		})
	}, 320, 48)
	defer tester.Close()
	tester.Frame()
	img := tester.Image()
	if img == nil || img.Bounds().Dx() != 320 {
		t.Fatalf("unexpected icon render image: %v", img)
	}
}

func TestTokensAndMotionOverride(t *testing.T) {
	light := design.PaletteForMode(false)
	dark := design.PaletteForMode(true)
	if light.Dark || !dark.Dark {
		t.Fatalf("unexpected dark flags: light=%v dark=%v", light.Dark, dark.Dark)
	}
	if _, ok := light.Tone(design.ToneAccent); !ok {
		t.Fatalf("ToneAccent missing")
	}
	if _, ok := dark.Tone(design.TonePage); !ok {
		t.Fatalf("TonePage missing")
	}
	theme := dark.ToMyGoTheme()
	for _, p := range []design.Palette{design.LightPalette, dark} {
		bar := (myui.ScrollbarStyle{}).Resolve(p.ToMyGoTheme())
		if bar.ThumbWidth != 4 || bar.Radius != 2 || bar.TrackWidth <= bar.ThumbWidth {
			t.Fatalf("unexpected scrollbar geometry: %+v", bar)
		}
	}
	if !theme.Dark || theme.Accent != dark.Accent {
		t.Fatalf("ToMyGoTheme mismatch")
	}

	design.SetMotionDisabled(true)
	defer design.ResetMotionOverride()
	if !design.MotionDisabled() {
		t.Fatalf("expected MotionDisabled=true")
	}
	if d := design.DefaultMotion.Duration(design.MotionFast); d != 0 {
		t.Fatalf("expected 0 duration when motion disabled, got %v", d)
	}
	design.SetMotionDisabled(false)
	if d := design.DefaultMotion.Duration(design.MotionNormal); d == 0 {
		t.Fatalf("expected non-zero duration when motion enabled")
	}
}

func TestLayerStackSingleDismissInvariant(t *testing.T) {
	stack := design.NewLayerStack()
	var dismissed []string

	stack.Push(design.LayerEntry{
		ID:             "modal",
		Kind:           design.LayerModal,
		CloseOnEscape:  true,
		CloseOnOutside: true,
		Bounds:         myui.Rect{X: 100, Y: 100, W: 300, H: 200},
		OnDismiss:      func() { dismissed = append(dismissed, "modal") },
	})
	stack.Push(design.LayerEntry{
		ID:             "popover",
		Kind:           design.LayerPopover,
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
	arena := design.NewFrameArena()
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

	lc := design.NewLayoutCache(64, 1024*1024)
	font := design.TextFont{Size: 14}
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

	if n := design.GraphemeCount("a你好"); n != 3 {
		t.Fatalf("expected 3 graphemes, got %d", n)
	}
	if next := design.NextGraphemeUTF16("a😀b", 1); next != 3 {
		t.Fatalf("expected UTF-16 offset 3 after surrogate pair emoji, got %d", next)
	}
	if prev := design.PrevGraphemeUTF16("a😀b", 3); prev != 1 {
		t.Fatalf("expected UTF-16 offset 1 before surrogate pair emoji, got %d", prev)
	}
}

func TestPrimitivesRenderAndInteract(t *testing.T) {
	p := design.LightPalette
	query := myui.NewSignal("")
	clicks := 0
	tester := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Column().Style(style.Padding(12), style.Gap(8), style.Width(360), style.Height(260)).Children(func() {
			design.ActionButton("Save", design.ButtonPrimary, p).OnClick(func() {
				clicks++
			})
			design.IconButton("settings", "Settings", true, p)
			design.CompactIconButton("check", "Approve", design.CompactToneAccent, p)
			design.IconToggleButton("sidebar", 14, "Toggle sidebar", true, p)
			design.TextField(query, "Enter text", p)
			design.SearchField(query, "Search...", p)
			myui.Row().Style(style.Gap(6)).Children(func() {
				design.Tag("Go", design.TagToneNeutral, p)
				design.Tag("Ready", design.TagToneOk, p)
				design.StatusDot(8, p.Leaf)
				design.AvatarChip("VV", 24, p.Accent, p.OnAccent)
			})
			design.Divider(p)
			design.FloatingPill(p, func() {
				design.Icon("wbCursor", 14, p.Ink)
				design.PillDivider(p)
				design.Icon("wbPen", 14, p.Muted)
			})
		})
	}, 360, 260)
	defer tester.Close()

	tester.Frame()
	if err := tester.Click("Save"); err != nil {
		t.Fatalf("click Save failed: %v", err)
	}
	if clicks != 1 {
		t.Fatalf("expected 1 click, got %d", clicks)
	}
}

func TestActiveIconButtonsDoNotPaintSolidAccent(t *testing.T) {
	p := design.LightPalette
	tester := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Row().Style(style.Padding(12), style.Gap(12), style.Width(160), style.Height(64), style.Background(p.Page)).Children(func() {
			design.IconButton("settings", "ActiveIconBtn", true, p)
			design.IconToggleButton("sidebar", 14, "ActiveToggleBtn", true, p)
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
	p := design.LightPalette
	if p.Dark {
		t.Fatalf("expected LightPalette.Dark=false")
	}
	query := myui.NewSignal("")
	activeTab := "kanban"
	emptyClicks := 0
	toggled := false

	tester := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Column().Style(
			style.Width(720),
			style.Height(520),
			style.Background(p.Page),
		).Children(func() {
			design.Toolbar(p, func() {
				design.SearchFieldWithHint(query, "搜索工单", "⌘J", p)
				design.ActionButtonWithIcon("filter", "筛选", design.ButtonSecondary, p)
			}, func() {
				design.SegmentedControl([]design.SegmentedOption{
					{ID: "kanban", Label: "看板"},
					{ID: "list", Label: "列表"},
					{ID: "gantt", Label: "甘特图"},
				}, activeTab, func(id string) { activeTab = id }, p)
				design.ActionButtonWithIcon("add", "新工单", design.ButtonPrimary, p)
			})

			design.NoticeStrip("warn", "回不了话：还没填 DeepSeek 的 API 密钥", "去设置", design.TagToneBad, nil, p)

			myui.Row().Style(style.Padding(12), style.Gap(12), style.Grow(1)).Children(func() {
				design.ColumnWell(p, func() {
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						design.CountPill("6", false, p)
						design.PriorityBars("urgent", p)
						design.PriorityBars("high", p)
						design.PriorityBars("medium", p)
						design.PriorityBars("low", p)
						design.ProgressRing(1, 3, p)
						design.ProgressRing(3, 3, p)
					})
					design.Card(p, func() {
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							design.TagWithIcon("clock", "执行中", design.TagToneInfo, p)
							design.Tag("Backend", design.TagToneNeutral, p)
							design.Tag("被 #5 阻塞", design.TagToneWait, p)
							design.AgentPill("W-01", "沈括", "backend", p)
						})
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							design.AgentAvatar("owner", "owner", 32, p)
							design.AgentAvatar("全能助手", "orchestrator", 32, p)
							design.ChannelTile("backend-arch", 30, p)
							design.KeyCap("C", p)
							design.ToggleSwitch(toggled, "Enable Island", func() { toggled = !toggled }, p)
						})
					})
					design.SegmentedControlBlock([]design.SegmentedOption{
						{ID: "all", Label: "全部"},
						{ID: "chan", Label: "频道"},
						{ID: "dm", Label: "私聊"},
					}, "all", nil, p)
				})

				design.ColumnWell(p, func() {
					design.EmptyCard(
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
	defer tester.Close()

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
	lc := design.NewLayoutCache(64, 1024*1024)
	stats := lc.Stats()
	if stats.Entries != 0 || stats.MaxEntries != 64 || stats.MaxBytes != 1024*1024 {
		t.Fatalf("unexpected idle LayoutCache stats: %+v", stats)
	}
	lc.Clear() // no-op on uninitialized cache

	// VV-052: Link token is neutral Ink, not blue Water.
	if design.LightPalette.Link != design.LightPalette.Ink {
		t.Fatalf("LightPalette.Link = %v, want Ink %v", design.LightPalette.Link, design.LightPalette.Ink)
	}
	if design.DarkPalette.Link != design.DarkPalette.Ink {
		t.Fatalf("DarkPalette.Link = %v, want Ink %v", design.DarkPalette.Link, design.DarkPalette.Ink)
	}

	// VV-059: DefaultMotion respects MotionDisabled().
	t.Cleanup(design.ResetMotionOverride)
	design.SetMotionDisabled(false)
	if anim := design.DefaultMotion.Animation(design.MotionFast, design.DefaultMotion.Out); anim.Duration != design.DefaultMotion.Fast {
		t.Fatalf("expected MotionFast duration %v, got %v", design.DefaultMotion.Fast, anim.Duration)
	}
	design.SetMotionDisabled(true)
	if anim := design.DefaultMotion.Animation(design.MotionFast, design.DefaultMotion.Out); anim.Duration != 0 {
		t.Fatalf("expected 0 duration when motion disabled, got %v", anim.Duration)
	}

	// VV-060: 7 standard IconSize constants.
	sizes := []design.IconSize{
		design.IconSize2XS,
		design.IconSizeXS,
		design.IconSizeSM,
		design.IconSizeMD,
		design.IconSizeLG,
		design.IconSizeXL,
		design.IconSize2XL,
	}
	want := []float32{10, 12, 14, 16, 20, 24, 48}
	for i, got := range sizes {
		if got != want[i] {
			t.Fatalf("IconSize[%d] = %v, want %v", i, got, want[i])
		}
	}
}

func TestScrollContainerBoundsAndSingleLineEllipsis(t *testing.T) {
	p := design.LightPalette
	long120 := "SuperLongIdentifierThatExceedsContainerWidthByFar_0123456789_ABCDEFGHIJKLMNOPQRSTUVWXYZ_abcdefghijklmnopqrstuvwxyz_0123456"
	if len(long120) < 120 {
		t.Fatalf("expected >=120 chars, got %d", len(long120))
	}

	var scrollEl myui.Element
	var menuEl myui.Element
	var pillEl myui.Element
	var noticeEl myui.Element

	tester := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Column().Style(style.Width(240), style.Height(200), style.MinHeight(0), style.MinWidth(0)).Children(func() {
			noticeEl = design.NoticeStrip("warn", long120, "Fix", design.TagToneWait, nil, p)
			scrollEl = design.ScrollContainer(p, func() {
				myui.Column().Style(style.Gap(6), style.MinWidth(0), style.Width(style.Percent(100))).Children(func() {
					menuEl = design.MenuRow("file", long120, "⌘K", false, p)
					pillEl = design.AgentPill("W-01", long120, "backend", p)
					for range 20 {
						myui.Box().Style(style.Height(30), style.Width(style.Percent(100)), style.NoShrink(true))
					}
				})
			})
		})
	}, 240, 200)
	defer tester.Close()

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
