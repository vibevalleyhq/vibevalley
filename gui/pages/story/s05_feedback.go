package story

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blocks"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func stories05Feedback() []StorySpec {
	return []StorySpec{
		{
			ID: "chip", Title: "Tag", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.Tag",
			Status: StatusReady, Summary: "Compact semantic tag badges with optional leading icons.",
			Keywords: []string{"标签", "徽章", "chip", "tag", "badge"},
			Snippet:  "design.TagWithIcon(\"check\", \"Passed\", design.TagToneOk, p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				lbl := "Active"
				if d == DataWorstCase {
					lbl = "Extremely-Long-Tag-Label-99999🚀"
				}
				myui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
					design.Tag(lbl, design.TagToneNeutral, p)
					design.TagWithIcon("info", "Info", design.TagToneInfo, p)
					design.TagWithIcon("check", "Passed", design.TagToneOk, p)
					design.TagWithIcon("clock", "Pending", design.TagToneWarn, p)
					design.TagWithIcon("cross", "Failed", design.TagToneBad, p)
				})
			},
		},
		{
			ID: "counter", Title: "CountPill", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.CountPill",
			Status: StatusReady, Summary: "Tabular-numeral count pill badges in neutral and active states.",
			Keywords: []string{"计数", "角标", "数字", "counter", "count", "pill"},
			Snippet:  "design.CountPill(\"12\", true, p)",
			Knobs: func(k *Knobs) {
				k.Bool("active", "Active Accent", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				actSig := k.Bool("active", "Active Accent", true)
				n := FixtureCount(d)
				myui.Dynamic(func() {
					act := actSig.Get()
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						design.CountPill(fmt.Sprintf("%d", n), act, p)
						design.CountPill("3", !act, p)
						design.CountPill("0", false, p)
					})
				})
			},
		},
		{
			ID: "status-dot", Title: "Status Dot", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.StatusDot",
			Status: StatusReady, Summary: "Crisp circular presence and health indicator dots.",
			Keywords: []string{"状态点", "在线", "status", "dot", "health"},
			Snippet:  "design.StatusDot(8, p.Leaf)",
			Knobs: func(k *Knobs) {
				k.Float("size", "Dot Size (px)", 8, 4, 16, 2)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				szSig := k.Float("size", "Dot Size (px)", 8, 4, 16, 2)
				myui.Dynamic(func() {
					sz := szSig.Get()
					myui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
						design.StatusDot(sz, p.Leaf)
						design.StatusDot(sz, p.Water)
						design.StatusDot(sz, p.Wheat)
						design.StatusDot(sz, p.Berry)
						design.StatusDot(sz, p.Faint)
					})
				})
			},
		},
		{
			ID: "kbd", Title: "KeyCap", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.KeyCap",
			Status: StatusReady, Summary: "Tactile monospace keyboard shortcut keycap badges.",
			Keywords: []string{"快捷键", "键盘", "kbd", "keycap", "shortcut"},
			Snippet:  "design.KeyCap(\"⌘K\", p)",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					design.KeyCap("⌘K", p)
					design.KeyCap("⌘B", p)
					design.KeyCap("⌘⇧Z", p)
					design.KeyCap("Esc", p)
					design.KeyCap("?", p)
				})
			},
		},
		{
			ID: "progress", Title: "Progress Bar", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.Progress",
			Status: StatusReady, Summary: "Horizontal linear progress bar supporting determinate ratios and indeterminate motion.",
			Keywords: []string{"进度条", "加载条", "progress", "bar", "loading"},
			Snippet:  "design.Progress(0.68, false, p)",
			Knobs: func(k *Knobs) {
				k.Float("pct", "Progress (%)", 68, 0, 100, 4)
				k.Bool("indeterminate", "Indeterminate", false)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				pctSig := k.Float("pct", "Progress (%)", 68, 0, 100, 4)
				indSig := k.Bool("indeterminate", "Indeterminate", false)
				myui.Dynamic(func() {
					pct := pctSig.Get()
					ratio := pct / 100
					ind := indSig.Get()
					myui.Column().Style(style.Gap(8), style.Width(style.Percent(100)), style.MaxWidth(360)).Children(func() {
						design.Progress(ratio, ind, p)
						myui.Text(fmt.Sprintf("%.0f%%", pct)).Style(design.TabularTextStyle(design.DefaultTypography.SizeXS, design.FontWeightMedium, p.Muted)...)
					})
				})
			},
			Variants: []Variant{
				{Name: "Determinate", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					myui.Box().Style(style.Width(200)).Children(func() { design.Progress(0.75, false, p) })
				}},
				{Name: "Indeterminate", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					myui.Box().Style(style.Width(200)).Children(func() { design.Progress(0, true, p) })
				}},
			},
		},
		{
			ID: "meter", Title: "Meter", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.Meter",
			Status: StatusReady, Summary: "Labeled horizontal gauge bar with semantic tone fill and tabular percentage.",
			Keywords: []string{"仪表盘", "配额条", "meter", "gauge", "usage"},
			Snippet:  "design.Meter(72, 100, \"Context Budget\", design.TagToneWarn, p)",
			Knobs: func(k *Knobs) {
				k.Float("val", "Usage (%)", 72, 0, 100, 4)
				k.Enum("tone", "Tone", "ok", "ok", "wait", "bad", "info", "neutral")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				valSig := k.Float("val", "Usage (%)", 72, 0, 100, 4)
				toneSig := k.Enum("tone", "Tone", "ok", "ok", "wait", "bad", "info", "neutral")
				lbl := "Context Window"
				if d == DataWorstCase {
					lbl = FixtureTitle(d)
				}
				myui.Dynamic(func() {
					val := valSig.Get()
					tone := parseTagTone(toneSig.Get())
					myui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(360)).Children(func() {
						design.Meter(val, 100, lbl, tone, p)
					})
				})
			},
		},
		{
			ID: "announcement", Title: "Announcement", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.Announcement",
			Status: StatusReady, Summary: "Soft-tinted top-of-page announcement strip with optional CTA and dismiss button.",
			Keywords: []string{"公告", "顶部横幅", "announcement", "banner", "release"},
			Snippet:  "design.Announcement(\"v1.2 Ready\", \"Restart to apply\", \"Update\", onAction, onDismiss, p)",
			Knobs: func(k *Knobs) {
				k.Bool("visible", "Visible", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				visSig := k.Bool("visible", "Visible", true)
				myui.Dynamic(func() {
					if !visSig.Get() {
						design.Button("Restore Announcement", design.ButtonOptions{Tone: design.ButtonSecondary, Size: design.ControlSizeSM}, p).
							OnClick(func() { visSig.Set(true) })
						return
					}
					design.Announcement(FixtureTitle(d), FixtureSubtitle(d), "Inspect", func() {}, func() { visSig.Set(false) }, p)
				})
			},
		},
		{
			ID: "notification", Title: "Notification", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.Notification",
			Status: StatusReady, Summary: "Structured elevated notification card with tone icon, copy, action, and dismiss.",
			Keywords: []string{"通知卡片", "提醒", "notification", "alert", "card"},
			Snippet:  "design.Notification(design.NotificationOptions{Title: \"Build passed\", Body: \"All checks green\", Tone: design.TagToneOk}, p)",
			Knobs: func(k *Knobs) {
				k.Enum("tone", "Tone", "info", "info", "ok", "wait", "bad")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				toneSig := k.Enum("tone", "Tone", "info", "info", "ok", "wait", "bad")
				myui.Dynamic(func() {
					tone := parseTagTone(toneSig.Get())
					myui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(420)).Children(func() {
						design.Notification(design.NotificationOptions{
							Title:       FixtureTitle(d),
							Body:        FixtureSubtitle(d),
							ActionLabel: "View Details",
							Tone:        tone,
							OnAction:    func() {},
							OnDismiss:   func() {},
						}, p)
					})
				})
			},
		},
		{
			ID: "avatar", Title: "Avatar & Agent Pill", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.AgentAvatar / AvatarChip / AgentPill",
			Status: StatusReady, Summary: "Role-tinted teammate avatars, monogram chips, and compact agent pills.",
			Keywords: []string{"头像", "队友", "avatar", "agent", "pill"},
			Snippet:  "design.AgentAvatar(\"沈括\", \"backend\", 32, p)",
			Knobs: func(k *Knobs) {
				k.Float("size", "Avatar Size", 32, 18, 56, 6)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				szSig := k.Float("size", "Avatar Size", 32, 18, 56, 6)
				myui.Dynamic(func() {
					sz := szSig.Get()
					myui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
						design.AgentAvatar("owner", "owner", sz, p)
						design.AgentAvatar(FixtureName(d), "backend", sz, p)
						design.AgentAvatar(FixtureShortName(d), "frontend", sz, p)
						design.AvatarChip("VV", sz, p.Selected, p.Accent)
						design.AgentPill("BE", FixtureName(d), "backend", p)
					})
				})
			},
		},
		{
			ID: "engine-logo", Title: "Engine Logo", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.EngineLogo",
			Status: StatusReady, Summary: "VibeValley runtime engine badges (claude, codex, gemini, cursor, opencode).",
			Keywords: []string{"引擎", "运行时", "engine", "runtime", "logo"},
			Snippet:  "design.EngineLogo(\"claude\", 24, p)",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				runtimes := []string{"claude", "codex", "gemini", "cursor", "opencode"}
				myui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
					for _, rt := range runtimes {
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							design.EngineLogo(rt, 22, p)
							myui.Text(rt).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Muted))
						})
					}
				})
			},
		},
		{
			ID: "toast", Title: "Toast Stack", Group: GroupFeedback, Ring: 1,
			GoPath: "gui/widgets.ToastStack",
			Status: StatusReady, Summary: "Non-blocking transient toast queue with dismiss actions.",
			Keywords: []string{"轻提示", "通知", "toast", "snackbar"},
			Snippet:  "toasts := widgets.NewToastStack()\ntoasts.PushInfo(\"Saved\", \"Settings updated\")",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				ts := widgets.NewToastStack()
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
					myui.Row().Style(style.Gap(8)).Children(func() {
						design.ActionButton("Push Info Toast", design.ButtonSecondary, p).
							Label("story-toast-info").
							OnClick(func() { ts.Push(time.Now(), "Story Toast", FixtureSubtitle(d), design.TagToneInfo, 4*time.Second) })
						design.ActionButton("Push Error Toast", design.ButtonDanger, p).
							Label("story-toast-err").
							OnClick(func() { ts.Push(time.Now(), "Delivery Failed", FixtureTitle(d), design.TagToneBad, 4*time.Second) })
					})
					myui.Dynamic(func() {
						_ = ts.Rev().Get()
						ts.Render(p)
					})
				})
			},
		},
		{
			ID: "notice-strip", Title: "Notice Strip", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.NoticeStrip",
			Status: StatusConverge, Summary: "Inline announcement and warning banner with optional CTA button.",
			Keywords: []string{"横幅", "公告", "提示条", "notice", "banner", "announcement"},
			Snippet:  "design.NoticeStrip(\"info\", \"Update ready\", \"Restart\", design.TagToneInfo, onClick, p)",
			Knobs: func(k *Knobs) {
				k.Enum("tone", "Tone", "info", "neutral", "info", "ok", "wait", "bad")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				toneSig := k.Enum("tone", "Tone", "info", "neutral", "info", "ok", "wait", "bad")
				myui.Dynamic(func() {
					design.NoticeStrip("info", FixtureSubtitle(d), "Inspect", parseTagTone(toneSig.Get()), func() {}, p)
				})
			},
		},
		{
			ID: "spinner", Title: "Spinner & Progress Ring", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.Spinner / ProgressRing",
			Status: StatusReady, Summary: "Indeterminate spinner and determinate checklist progress ring.",
			Keywords: []string{"加载", "进度环", "spinner", "progress", "loading"},
			Snippet:  "design.ProgressRing(2, 5, p)",
			Knobs: func(k *Knobs) {
				k.Float("done", "Completed Steps", 3, 0, 5, 1)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				doneSig := k.Float("done", "Completed Steps", 3, 0, 5, 1)
				myui.Dynamic(func() {
					done := int(doneSig.Get())
					myui.Row().Style(style.Gap(16), style.Align(style.Center)).Children(func() {
						design.Spinner(18, p.Accent)
						design.ProgressRing(done, 5, p)
						myui.Text(fmt.Sprintf("%d / 5", done)).Style(design.TabularTextStyle(design.DefaultTypography.SizeXS, design.FontWeightMedium, p.Ink)...)
					})
				})
			},
		},
		{
			ID: "skeleton", Title: "Skeleton", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.Skeleton",
			Status: StatusReady, Summary: "Warm paper placeholder blocks for loading cards and lists.",
			Keywords: []string{"骨架屏", "占位", "skeleton", "placeholder"},
			Snippet:  "design.Skeleton(240, 14, 4, p)",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100)), style.MaxWidth(300)).Children(func() {
					myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
						design.Skeleton(36, 36, 18, p)
						myui.Column().Style(style.Gap(6)).Children(func() {
							design.Skeleton(140, 12, 4, p)
							design.Skeleton(96, 10, 4, p)
						})
					})
					design.Skeleton(260, 10, 4, p)
					design.Skeleton(210, 10, 4, p)
				})
			},
		},
		{
			ID: "empty-state", Title: "Empty State", Group: GroupFeedback, Ring: 0,
			GoPath: "gui/design.EmptyCard",
			Status: StatusConverge, Summary: "Structured empty view with title, guidance, primary CTA, and shortcut.",
			Keywords: []string{"空状态", "空白页", "empty", "zero"},
			Snippet:  "design.EmptyCard(\"No issues yet\", \"Create your first issue\", \"New Issue\", \"C\", onNew, p)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				design.EmptyCard(FixtureTitle(d), FixtureSubtitle(d), "New Issue", "C", func() {}, p)
			},
		},
		issueListStates(),
		{
			ID: "status-mark", Title: "Issue Status Mark", Group: GroupFeedback, Ring: 2,
			GoPath: "gui/components/blocks.IssueStatusMark",
			Status: StatusReady, Summary: "VibeValley issue lifecycle glyphs across all 6 workflow states.",
			Keywords: []string{"工单状态", "状态图标", "issue", "status", "mark"},
			Snippet:  "blocks.IssueStatusMark(protocol.IssueStatusInProgress, 16, p)",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				statuses := []protocol.IssueStatus{
					protocol.IssueStatusBacklog,
					protocol.IssueStatusTodo,
					protocol.IssueStatusInProgress,
					protocol.IssueStatusInReview,
					protocol.IssueStatusDone,
					protocol.IssueStatusCanceled,
				}
				myui.Row().Style(style.Wrap(true), style.Gap(10)).Children(func() {
					for _, st := range statuses {
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							blocks.IssueStatusMark(st, 16, p)
							myui.Text(blocks.IssueStatusLabel(st)).Style(style.FontSize(11), style.TextColor(p.Ink))
						})
					}
				})
			},
		},
	}
}

func issueListStates() StorySpec {
	state := func(k *Knobs) *myui.Signal[string] {
		return k.Enum("state", "List state", "empty", "empty", "error", "waiting", "long title")
	}
	return StorySpec{
		ID: "issue-list-states", Title: "Issue List States", Group: GroupFeedback, Ring: 0,
		GoPath: "gui/design.EmptyCard · NoticeStrip · Spinner · Ellipsis",
		Status: StatusReady, Summary: "Switch list states, retry a failed load or expand a long title at narrow widths.",
		Keywords: []string{"空状态", "错误", "重试", "等待", "极长文案", "empty", "error", "waiting", "overflow"},
		Snippet:  "design.NoticeStrip(\"warn\", \"Could not load issues.\", \"Retry\", design.TagToneBad, retry, p)",
		Knobs:    func(k *Knobs) { state(k) },
		Render: func(p design.Palette, k *Knobs, _ Dataset) {
			current := state(k)
			myui.Dynamic(func() {
				switch current.Get() {
				case "empty":
					design.EmptyCard("No issues yet", "Create an issue to track work here.", "New issue", "", func() { current.Set("long title") }, p)
				case "error":
					design.NoticeStrip("warn", "Could not load issues.", "Retry", design.TagToneBad, func() { current.Set("waiting") }, p)
				case "waiting":
					myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
						design.Spinner(16, p.Water)
						design.Text("Loading issues…", design.RoleMuted, p, style.Grow(1), style.MinWidth(0))
						design.ActionButton("Cancel", design.ButtonSecondary, p).Style(style.NoShrink(true)).OnClick(func() { current.Set("empty") })
					})
				case "long title":
					full := myui.NewSignal(false)
					title := FixtureTitle(DataWorstCase)
					myui.Dynamic(func() {
						expanded := full.Get()
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(8)).Children(func() {
							if expanded {
								design.Text(title, design.RoleHeading, p, style.Grow(1), style.MinWidth(0))
								design.ActionButton("Collapse", design.ButtonSecondary, p).Style(style.NoShrink(true)).OnClick(func() { full.Set(false) })
								return
							}
							design.Ellipsis(title, design.RoleHeading, p, style.Grow(1), style.MinWidth(0))
							design.ActionButton("Expand", design.ButtonSecondary, p).Style(style.NoShrink(true)).OnClick(func() { full.Set(true) })
						})
					})
				}
			})
		},
	}
}

func parseTagTone(name string) design.TagTone {
	switch name {
	case "info":
		return design.TagToneInfo
	case "ok":
		return design.TagToneOk
	case "wait":
		return design.TagToneWait
	case "bad":
		return design.TagToneBad
	default:
		return design.TagToneNeutral
	}
}
