package chat_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

func TestAssistantMessageRendersFullContentWithoutShowAll(t *testing.T) {
	var body strings.Builder
	for i := 1; i <= 65; i++ {
		fmt.Fprintf(&body, "Full assistant paragraph line %02d\n", i)
	}
	tester := myui.NewTester(func() {
		chat.StreamingReply(design.LightPalette, chat.StreamingReplyProps{
			Seq:            42,
			TimeMs:         1_700_000_000_000,
			Text:           body.String(),
			TurnDurationMs: 4200,
			Zh:             true,
			OnCopy:         func() {},
		})
	}, 840, 900)
	defer tester.Close()
	tester.Frame()

	if !tester.HasText("Full assistant paragraph line 01") || !tester.HasText("Full assistant paragraph line 65") {
		t.Fatalf("expected all 65 lines of AssistantMessage rendered in full")
	}
	for _, txt := range tester.Texts() {
		if strings.Contains(txt, "Show all") || strings.Contains(txt, "展开全文") {
			t.Fatalf("AssistantMessage must not render Show all / 展开全文 truncation button, found %q", txt)
		}
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestThinkingBlockAndToolCallRowStayCalmCollapsedUntilClicked(t *testing.T) {
	thinkOpen := myui.NewSignal(false)
	streaming := myui.NewSignal(true)
	toolOpen := myui.NewSignal(false)

	pv := chat.BuildToolPreview(chat.ToolStepInput{
		Seq:   3,
		Tool:  "File internal/desktop/views/chat_feed.go",
		Input: `{"filePath":"internal/desktop/views/chat_feed.go","kind":"edit","oldText":"oldLine","newText":"newLine"}`,
		Ok:    new(true),
	})
	verb, headline := chat.FormatToolNaturalSummary("", pv, true)
	if verb != "改" || headline != "internal/desktop/views/chat_feed.go" {
		t.Fatalf("expected 改 + clean path, got verb=%q headline=%q", verb, headline)
	}

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			chat.ThinkingBlock(design.LightPalette, chat.ThinkingBlockProps{
				Seq:        2,
				Text:       "Internal reasoning line A\nInternal reasoning line B",
				DurationMs: 3200,
				Streaming:  streaming.Get(),
				Open:       thinkOpen.Get(),
				Zh:         true,
				OnToggle:   func() { thinkOpen.Set(!thinkOpen.Peek()) },
			})
			chat.ToolUseBar(design.LightPalette, chat.ToolUseBarProps{
				Seq:      3,
				Preview:  pv,
				Open:     toolOpen.Get(),
				Zh:       true,
				OnToggle: func() { toolOpen.Set(!toolOpen.Peek()) },
			})
		})
	}, 840, 600)
	defer tester.Close()
	tester.Frame()

	// While streaming=true, ThinkingBlock stays collapsed single-line (no auto-expand).
	if tester.HasText("Internal reasoning line A") {
		t.Fatalf("ThinkingBlock must not auto-expand while streaming")
	}
	if !tester.HasText("正在深度思考...") {
		t.Fatalf("expected streaming heading '正在深度思考...'")
	}
	hasDiffLine := func(needle string) bool {
		if tester.HasText(needle) {
			return true
		}
		for _, n := range tester.AccessAll() {
			if strings.Contains(n.Value, needle) || strings.Contains(n.Name, needle) {
				return true
			}
		}
		return false
	}
	if hasDiffLine("newLine") {
		t.Fatalf("ToolCallRow diff preview must stay collapsed until clicked")
	}

	// Transition streaming -> settled: still calm single-line, zero layout oscillation.
	streaming.Set(false)
	tester.Frame()
	if !tester.HasText("已深度思考（3s）") {
		t.Fatalf("expected settled heading '已深度思考（3s）', got %v", tester.Texts())
	}

	// Explicit user clicks expand ThinkingBlock and ToolCallRow.
	if err := tester.Click("chat-thinking-toggle-2"); err != nil {
		t.Fatalf("click chat-thinking-toggle-2: %v", err)
	}
	if err := tester.Click("chat-tool-toggle-3"); err != nil {
		t.Fatalf("click chat-tool-toggle-3: %v", err)
	}
	tester.Frame()
	if !tester.HasText("Internal reasoning line A") {
		t.Fatalf("expected ThinkingBlock body visible after click")
	}
	if !hasDiffLine("newLine") {
		t.Fatalf("expected ToolCallRow diff preview visible after click")
	}
}

func TestComposerFocusSurvivalHudPromptDockAndSwarmPanel(t *testing.T) {
	draft := myui.NewSignal("")
	focused := myui.NewSignal(false)
	modelOpen := myui.NewSignal(false)
	modeOpen := myui.NewSignal(false)
	modelSearch := myui.NewSignal("")
	boardQuery := myui.NewSignal("")
	rev := myui.NewSignal(0)
	hudOpen := false

	var inputEl myui.Element
	tester := myui.NewTester(func() {
		myui.Column().Children(func() {
			myui.Dynamic(func() {
				_ = rev.Get()
				chat.AgentTeamPanel(design.LightPalette, chat.AgentTeamPanelProps{
					Swarm: &chat.SwarmView{
						Title:         "Chat Refactor Swarm",
						WorkingCount:  1,
						ActiveCount:   2,
						TotalMessages: 1,
						Members: []chat.SwarmMemberView{
							{Name: "ui-worker", Role: "worker", State: "working"},
						},
						Messages: []chat.SwarmMessageView{
							{Seq: 1, Agent: "coordinator", Text: "@ui-worker [done] extracted kit/ui/components/chat", Time: "12:00"},
						},
					},
					ActiveTab:     "board",
					BoardQuerySig: boardQuery,
					Zh:            true,
				})
				chat.AgentTaskList(design.LightPalette, chat.AgentTaskListProps{
					SessionID: "sess-1",
					Summary: chat.TaskHudSummary{
						HasContent:    true,
						HasActiveWork: true,
						TodoDone:      1,
						TodoTotal:     2,
						TodoPct:       50,
						TodoActive:    true,
					},
					Todos: &chat.TodoChecklist{
						Steps: []chat.TodoItem{
							{Title: "Extract kit chat components", Status: "done"},
							{Title: "Verify tests", Status: "in_progress"},
						},
					},
					Open:     hudOpen,
					Zh:       true,
					OnExpand: func() { hudOpen = true; rev.Update(func(v int) int { return v + 1 }) },
				})
				chat.PromptDock(design.LightPalette, chat.PromptDockProps{
					Prompts: []chat.PendingPrompt{
						{
							RequestID: "perm-1",
							Permission: &chat.PermissionPrompt{
								RequestID: "perm-1",
								Tool:      "Bash",
								Summary:   "go test ./...",
							},
						},
					},
					NonPlanPermCount:  1,
					SafePermCount:     1,
					Zh:                true,
					PromptInputSignal: func(_ chat.PromptSignalKey) *myui.Signal[string] { return myui.NewSignal("") },
				})
			})
			chat.PromptInput(design.LightPalette, chat.PromptInputProps{
				DraftSig:       draft,
				FocusedSig:     focused,
				ModelMenuSig:   modelOpen,
				ModeMenuSig:    modeOpen,
				ModelSearchSig: modelSearch,
				ReadSnapshot: func() chat.ComposerSnapshot {
					_ = rev.Get()
					return chat.ComposerSnapshot{
						SessionID:          "sess-1",
						RuntimeDisplayName: "Antigravity",
						ModelTriggerLabel:  "Gemini 3 Pro",
						PermissionMode:     "ask",
						Branch:             "main",
						BranchAdded:        12,
						Zh:                 true,
					}
				},
				OnBindInput: func(el *myui.TextAreaElement) { inputEl = el.Element },
			})
		})
	}, 1024, 800)
	defer tester.Close()
	tester.Frame()

	if !tester.HasText("[done]") || !tester.HasText("Bash (go test ./...)") {
		t.Fatalf("expected SwarmPanel board token and PromptDock permission card rendered")
	}
	if err := tester.Click("chat-task-hud-pill"); err != nil {
		t.Fatalf("expand FloatingTaskHud pill: %v", err)
	}
	tester.Frame()
	if !tester.HasText("Extract kit chat components") {
		t.Fatalf("expected expanded FloatingTaskHud steps visible")
	}

	// Focus Composer input, type across external rev bumps, and verify element identity & focus survive.
	if err := tester.Click("chat-composer-input"); err != nil {
		t.Fatalf("focus chat-composer-input: %v", err)
	}
	beforeEl := inputEl
	tester.Type("hello kit chat")
	rev.Update(func(v int) int { return v + 1 })
	tester.Frame()
	tester.Type("!")
	tester.Frame()

	if draft.Get() != "hello kit chat!" {
		t.Fatalf("expected draft 'hello kit chat!', got %q", draft.Get())
	}
	if inputEl != beforeEl {
		t.Fatalf("expected Composer TextAreaBase element to stay mounted across snapshot updates")
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestComposerDoesNotSwallowSlashWhileFocused(t *testing.T) {
	draft := myui.NewSignal("")
	focused := myui.NewSignal(false)
	modelOpen := myui.NewSignal(false)
	modeOpen := myui.NewSignal(false)
	modelSearch := myui.NewSignal("")
	slashBubbled := false
	focusCalls := 0

	tester := myui.NewTester(func() {
		myui.Box().
			OnKey(func(k myui.KeyEvent) bool {
				if k.Mods == 0 && k.Key == myui.KeySlash {
					slashBubbled = true
				}
				return false
			}).
			Children(func() {
				chat.PromptInput(design.LightPalette, chat.PromptInputProps{
					DraftSig:       draft,
					FocusedSig:     focused,
					ModelMenuSig:   modelOpen,
					ModeMenuSig:    modeOpen,
					ModelSearchSig: modelSearch,
					ReadSnapshot: func() chat.ComposerSnapshot {
						return chat.ComposerSnapshot{
							SessionID:          "sess-1",
							RuntimeDisplayName: "Antigravity",
							ModelTriggerLabel:  "Gemini 3 Pro",
							PermissionMode:     "ask",
							Zh:                 true,
						}
					},
					IsInputFocused: func() bool { return focused.Peek() },
					OnFocusInput:   func() { focusCalls++ },
				})
			})
	}, 900, 600)
	defer tester.Close()
	tester.Frame()

	// 1. When TextAreaBase has focus, pressing '/' must NOT be consumed by Composer
	// (otherwise macOS Cocoa skips interpretKeyEvents and drops '/').
	if err := tester.Click("chat-composer-input"); err != nil {
		t.Fatalf("focus chat-composer-input: %v", err)
	}
	tester.Key(0, myui.KeySlash)
	if !slashBubbled {
		t.Fatalf("expected KeySlash to bubble unhandled while chat-composer-input is focused")
	}
	if focusCalls != 0 {
		t.Fatalf("expected OnFocusInput not called while input is already focused, got %d", focusCalls)
	}
	tester.Type("/compact")
	if draft.Get() != "/compact" {
		t.Fatalf("expected draft '/compact', got %q", draft.Get())
	}

	// 2. When focus is on a non-text button inside Composer, '/' still focuses the input and consumes the key.
	slashBubbled = false
	if err := tester.Focus("chat-attach-file"); err != nil {
		t.Fatalf("focus chat-attach-file: %v", err)
	}
	tester.Key(0, myui.KeySlash)
	if focusCalls != 1 {
		t.Fatalf("expected OnFocusInput called once from non-text focus, got %d", focusCalls)
	}
	if slashBubbled {
		t.Fatalf("expected KeySlash consumed when focusing input from non-text element")
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestPrepareSafeDisplayTextAndAssistantMessagePreserveChineseAndFileLinks(t *testing.T) {
	src := "- 正好有个缺口：目前小摊里定义的多种庭院装饰（`p_flower_bush`、`p_bamboo`、`p_willow`、`p_boat`、`p_terrace_hill` 等，见 [game_shop.go](file:///Users/lucasay/orca/projects/vibevalley/internal/game/game_shop.go#L25-L31)），在渲染层[scene.go](file:///Users/lucasay/orca/projects/vibevalley/kit/pixel/scene.go#L167-L169)里还只是统一用石灯笼 `PaintIsoLantern` 占位，且服务端[game.go](/Users/lucasay/orca/projects/vibevalley/internal/server/domains/game.go#L68-L101)也还挂着精简版默认商品表。\n\n```go\nconst veryLongLine = \"" + strings.Repeat("a", 100) + "\"\n```"

	safe, _, folded := chat.PrepareSafeDisplayText(src, 0, true)
	if folded || safe != src {
		t.Fatalf("PrepareSafeDisplayText must preserve Chinese prose, file links, and fenced code untouched:\ngot:  %q\nwant: %q", safe, src)
	}

	// Unbroken plain ASCII runs >72 chars still wrap cleanly.
	wrapped, total, _ := chat.PrepareSafeDisplayText(strings.Repeat("X", 160), 0, true)
	if total != 3 || !strings.Contains(wrapped, "\n") {
		t.Fatalf("expected 160-char ASCII run wrapped into 3 lines, got total=%d wrapped=%q", total, wrapped)
	}

	// AssistantMessage passes raw Markdown verbatim to RenderMarkdown without mutating it.
	var renderedSource string
	tester := myui.NewTester(func() {
		chat.StreamingReply(design.LightPalette, chat.StreamingReplyProps{
			Seq:  11,
			Text: src,
			RenderMarkdown: func(source string, _ bool) {
				renderedSource = source
				myui.Text("ok")
			},
		})
	}, 720, 240)
	defer tester.Close()
	tester.Frame()

	if renderedSource != src {
		t.Fatalf("AssistantMessage mutated Markdown before RenderMarkdown:\ngot:  %q\nwant: %q", renderedSource, src)
	}
}

func TestBashToolCallRowExpandsIntoSingleCardWithoutExitZeroOrLangHeader(t *testing.T) {
	open := myui.NewSignal(false)
	copiedCmd := ""
	copiedOut := ""

	pv := chat.BuildToolPreview(chat.ToolStepInput{
		Seq:    9,
		Tool:   "run_command",
		Input:  `{"CommandLine":"rg -n \"func ClassifyError\" gui/components/biz/chat/","toolSummary":"Find chat.ClassifyError"}`,
		Output: "Command exited with code 0.\n\nCommand output:\ngui/components/biz/chat/format.go\n53:func ClassifyError(text string) ErrorKind {",
		Ok:     new(true),
	})

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			chat.ToolUseBar(design.LightPalette, chat.ToolUseBarProps{
				Seq:          9,
				Preview:      pv,
				Open:         open.Get(),
				OnToggle:     func() { open.Set(!open.Peek()) },
				OnCopyText:   func(s string) { copiedCmd = s },
				OnCopyOutput: func(s string) { copiedOut = s },
			})
		})
	}, 840, 480)
	defer tester.Close()
	tester.Frame()

	// Collapsible toggle still keeps preview hidden initially.
	if _, found := tester.Find("chat-tool-bash-9"); found {
		t.Fatalf("expected bash card collapsed until clicked")
	}

	// Clicking toggle expands into a single unified bash card.
	if err := tester.Click("chat-tool-toggle-9"); err != nil {
		t.Fatalf("click chat-tool-toggle-9: %v", err)
	}
	tester.Frame()

	cardRect, found := tester.Find("chat-tool-bash-9")
	if !found {
		t.Fatalf("expected unified single bash card chat-tool-bash-9 after expand")
	}
	for _, txt := range tester.Texts() {
		if txt == "exit 0" || strings.Contains(txt, "bash ·") || txt == "Wrap" {
			t.Fatalf("expanded bash card must not render exit 0 chip or bash lang header, found %q", txt)
		}
	}
	if !tester.HasText("ClassifyError") || !tester.HasText("gui/components/biz/chat/format.go") {
		t.Fatalf("expected both command and output visible inside single bash card, got %v", tester.Texts())
	}

	cmdCopyRect, ok := tester.Find("chat-tool-cmd-copy-9")
	if !ok {
		t.Fatalf("expected chat-tool-cmd-copy-9")
	}
	if cmdCopyRect.X < cardRect.X+cardRect.W*0.5 || cmdCopyRect.Y > cardRect.Y+20 {
		t.Fatalf("expected command copy button floating at top-right of card %+v, got %+v", cardRect, cmdCopyRect)
	}
	outCopyRect, ok := tester.Find("chat-tool-out-copy-9")
	if !ok {
		t.Fatalf("expected chat-tool-out-copy-9")
	}
	if outCopyRect.X < cardRect.X+cardRect.W*0.5 {
		t.Fatalf("expected output copy button floating at top-right of card %+v, got %+v", cardRect, outCopyRect)
	}

	if err := tester.Click("chat-tool-cmd-copy-9"); err != nil {
		t.Fatalf("click chat-tool-cmd-copy-9: %v", err)
	}
	if err := tester.Click("chat-tool-out-copy-9"); err != nil {
		t.Fatalf("click chat-tool-out-copy-9: %v", err)
	}
	if !strings.Contains(copiedCmd, `rg -n "func ClassifyError"`) {
		t.Fatalf("unexpected copied command: %q", copiedCmd)
	}
	if !strings.Contains(copiedOut, "53:func ClassifyError") {
		t.Fatalf("unexpected copied output: %q", copiedOut)
	}
}

func TestNarrowComposerToolbarAndFooterNoOverlap(t *testing.T) {
	draft := myui.NewSignal("")
	focused := myui.NewSignal(false)
	modelOpen := myui.NewSignal(false)
	modeOpen := myui.NewSignal(false)
	modelSearch := myui.NewSignal("")

	tester := myui.NewTester(func() {
		myui.Column().
			Style(style.Width(style.Percent(100)), style.Height(style.Percent(100))).
			Children(func() {
				chat.PromptInput(design.LightPalette, chat.PromptInputProps{
					DraftSig:       draft,
					FocusedSig:     focused,
					ModelMenuSig:   modelOpen,
					ModeMenuSig:    modeOpen,
					ModelSearchSig: modelSearch,
					ReadSnapshot: func() chat.ComposerSnapshot {
						return chat.ComposerSnapshot{
							SessionID:          "sess-narrow",
							RuntimeDisplayName: "Antigravity",
							ModelTriggerLabel:  "Gemini 4 Neon",
							ActiveModel:        "gemini-4-neon",
							ActiveEffort:       "medium",
							PermissionMode:     "ask",
							Branch:             "feat/arch-reorg-and-mobile",
							BranchAdded:        7229,
							BranchRemoved:      1781,
							SentCount:          1,
							Telemetry:          chat.TelemetrySummary{ContextPct: 42, ContextUsed: 42000, ContextWindow: 100000, CacheHitPct: 68, Turns: 2},
						}
					},
				})
			})
	}, 340, 240)
	defer tester.Close()

	for frameIdx := range 2 {
		tester.Frame()

		cardRect, ok := tester.Find("chat-composer-card")
		if !ok {
			t.Fatalf("frame %d: expected chat-composer-card", frameIdx)
		}
		modelRect, ok := tester.Find("chat-model-select")
		if !ok {
			t.Fatalf("frame %d: expected chat-model-select", frameIdx)
		}
		modeRect, ok := tester.Find("chat-permission-mode")
		if !ok {
			t.Fatalf("frame %d: expected chat-permission-mode", frameIdx)
		}
		voiceRect, ok := tester.Find("chat-voice-dictate")
		if !ok {
			t.Fatalf("frame %d: expected chat-voice-dictate", frameIdx)
		}
		sendRect, ok := tester.Find("chat-send")
		if !ok {
			t.Fatalf("frame %d: expected chat-send", frameIdx)
		}

		if modeRect.W < 26 {
			t.Fatalf("frame %d: expected chat-permission-mode width >= 26 (not half-clipped), got %.1f", frameIdx, modeRect.W)
		}
		if modelRect.X+modelRect.W > modeRect.X+0.5 {
			t.Fatalf("frame %d: model button (%.1f..%.1f) overlaps mode button (%.1f..%.1f)",
				frameIdx, modelRect.X, modelRect.X+modelRect.W, modeRect.X, modeRect.X+modeRect.W)
		}
		if modeRect.X+modeRect.W > voiceRect.X+0.5 {
			t.Fatalf("frame %d: mode button (%.1f..%.1f) overlaps voice button (%.1f..%.1f)",
				frameIdx, modeRect.X, modeRect.X+modeRect.W, voiceRect.X, voiceRect.X+voiceRect.W)
		}
		if sendRect.X+sendRect.W > cardRect.X+cardRect.W+0.5 {
			t.Fatalf("frame %d: send button (%.1f..%.1f) overflows composer card right edge (%.1f)",
				frameIdx, sendRect.X, sendRect.X+sendRect.W, cardRect.X+cardRect.W)
		}

		footerRect, ok := tester.Find("chat-composer-footer")
		if !ok {
			t.Fatalf("frame %d: expected chat-composer-footer", frameIdx)
		}
		branchRect, ok := tester.Find("chat-branch-chip")
		if !ok {
			t.Fatalf("frame %d: expected chat-branch-chip", frameIdx)
		}
		verboseRect, ok := tester.Find("chat-verbose-toggle")
		if !ok {
			t.Fatalf("frame %d: expected chat-verbose-toggle", frameIdx)
		}
		telRect, ok := tester.Find("chat-telemetry-toggle")
		if !ok {
			t.Fatalf("frame %d: expected chat-telemetry-toggle", frameIdx)
		}

		if branchRect.X < footerRect.X-0.5 {
			t.Fatalf("frame %d: branch chip X=%.1f overflows footer left edge %.1f", frameIdx, branchRect.X, footerRect.X)
		}
		if telRect.X+telRect.W > footerRect.X+footerRect.W+0.5 {
			t.Fatalf("frame %d: telemetry toggle (%.1f..%.1f) overflows footer right edge %.1f",
				frameIdx, telRect.X, telRect.X+telRect.W, footerRect.X+footerRect.W)
		}
		if branchRect.X+branchRect.W > verboseRect.X+0.5 {
			t.Fatalf("frame %d: branch chip (%.1f..%.1f) overlaps verbose toggle (%.1f..%.1f)",
				frameIdx, branchRect.X, branchRect.X+branchRect.W, verboseRect.X, verboseRect.X+verboseRect.W)
		}
		if hintRect, hasHint := tester.Find("chat-composer-shortcut-hint"); hasHint {
			if branchRect.X+branchRect.W > hintRect.X+0.5 {
				t.Fatalf("frame %d: branch chip (%.1f..%.1f) overlaps shortcut hint (%.1f..%.1f)",
					frameIdx, branchRect.X, branchRect.X+branchRect.W, hintRect.X, hintRect.X+hintRect.W)
			}
		}
		if frameIdx == 0 {
			if err := tester.Click("chat-model-select"); err != nil {
				t.Fatalf("frame 0: chat-model-select must remain clickable immediately after first frame: %v", err)
			}
		}
	}
}

func TestRelativizeWorkspacePath(t *testing.T) {
	ws := "/Users/lucasay/orca/projects/vibevalley"
	cases := []struct {
		in   string
		root string
		want string
	}{
		{ws + "/gui/components/chat/tool_row.go", ws, "gui/components/chat/tool_row.go"},
		{"file://" + ws + "/gui/design/tokens.go", ws + "/", "gui/design/tokens.go"},
		{"/tmp/other/file.go", ws, "/tmp/other/file.go"},
		{"gui/pages/projects/view.go", ws, "gui/pages/projects/view.go"},
		{ws, ws, "vibevalley"},
	}
	for _, tc := range cases {
		if got := chat.RelativizeWorkspacePath(tc.in, tc.root); got != tc.want {
			t.Fatalf("RelativizeWorkspacePath(%q, %q) = %q, want %q", tc.in, tc.root, got, tc.want)
		}
	}
}

func TestProcessSpineAndToolEditGroupTree(t *testing.T) {
	ws := "/Users/lucasay/orca/projects/vibevalley"
	groupOpen := myui.NewSignal(true)
	showAll := myui.NewSignal(false)
	openItemSeq := myui.NewSignal(int64(0))

	files := []struct {
		rel string
		old string
		nw  string
	}{
		{"gui/pages/projects/view.go", "a\nb\nc\nd\ne\nf", "1\n2\n3\n4"},
		{"gui/pages/projects/layout.go", "", "l1\nl2"},
		{"gui/components/chat/tool_row.go", "o1\no2\no3\no4\no5\no6", "n1\nn2\nn3\nn4\nn5\nn6"},
		{"gui/design/tokens.go", "x1\nx2", "y1\ny2"},
		{"gui/pages/projects/projects_right.go", "r1", "r2"},
		{"gui/pages/projects/projects_settings.go", "s1", "s2"},
		{"gui/pages/projects/chat_feed.go", "c1", "c2"},
		{"gui/components/chat/messages.go", "m1", "m2"},
	}
	previews := make([]chat.ToolPreviewData, len(files))
	for i, f := range files {
		inJSON := fmt.Sprintf(`{"file_path":%q,"old_string":%q,"new_string":%q}`, ws+"/"+f.rel, f.old, f.nw)
		previews[i] = chat.BuildToolPreview(chat.ToolStepInput{
			Seq:   int64(10 + i),
			Tool:  "Edit",
			Input: inJSON,
			Ok:    new(true),
		})
	}

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			curOpen := openItemSeq.Get()
			items := make([]chat.FileChangeTreeItem, len(previews))
			for i, pv := range previews {
				seq := int64(10 + i)
				items[i] = chat.FileChangeTreeItem{
					Seq:     seq,
					Preview: pv,
					Open:    curOpen == seq,
				}
			}
			myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
				chat.ThinkingBlock(design.LightPalette, chat.ThinkingBlockProps{
					Seq:        1,
					Text:       "Planning tree branch layout.",
					DurationMs: 63000,
					Spine:      chat.TreeSpineProps{Enabled: true, ConnectBelow: true},
				})
				chat.FileChangeTree(design.LightPalette, chat.FileChangeTreeProps{
					FirstSeq:      10,
					Items:         items,
					WorkspaceRoot: ws,
					HasWorkspace:  true,
					Spine:         chat.TreeSpineProps{Enabled: true, ConnectAbove: true, ConnectBelow: true},
					Open:          groupOpen.Get(),
					ShowAll:       showAll.Get(),
					OnToggleGroup: func() { groupOpen.Set(!groupOpen.Peek()) },
					OnToggleAll:   func() { showAll.Set(!showAll.Peek()) },
					OnToggleItem: func(seq int64) {
						if openItemSeq.Peek() == seq {
							openItemSeq.Set(0)
						} else {
							openItemSeq.Set(seq)
						}
					},
					OnOpenFile: func(string) {},
					OnOpenDiff: func(string) {},
				})
				chat.ToolUseBar(design.LightPalette, chat.ToolUseBarProps{
					Seq:           30,
					WorkspaceRoot: ws,
					HasWorkspace:  true,
					Running:       true,
					Preview: chat.ToolPreviewData{
						Kind:        chat.ToolPreviewBash,
						ToolName:    "Bash",
						Description: "all UI tests, mygo-vet, and i18n-check",
						Command:     "make check",
					},
					Spine: chat.TreeSpineProps{Enabled: true, ConnectAbove: true, ConnectBelow: false, ActiveBranch: true},
				})
			})
		})
	}, 840, 640)
	defer tester.Close()
	tester.Frame()

	if !tester.HasText("Edited 8 files") {
		t.Fatalf("expected grouped header 'Edited 8 files', got %v", tester.Texts())
	}
	if !tester.HasText("gui/pages/projects/view.go") {
		t.Fatalf("expected workspace-relative file path without /Users prefix, got %v", tester.Texts())
	}
	for _, txt := range tester.Texts() {
		if strings.Contains(txt, "/Users/lucasay/") {
			t.Fatalf("expected absolute workspace prefix stripped from displayed path, found %q", txt)
		}
	}
	if _, ok := tester.Find("chat-edit-group-more-10"); !ok {
		t.Fatalf("expected '... 4 more files' disclosure button chat-edit-group-more-10")
	}

	// Expand all 8 files.
	if err := tester.Click("chat-edit-group-more-10"); err != nil {
		t.Fatalf("click chat-edit-group-more-10: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("chat-tool-17"); !ok {
		t.Fatalf("expected 8th edit row chat-tool-17 mounted after expanding more files")
	}

	// Toggle first file diff preview.
	if err := tester.Click("chat-tool-toggle-10"); err != nil {
		t.Fatalf("click chat-tool-toggle-10: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("chat-tool-preview-10"); !ok {
		t.Fatalf("expected diff preview chat-tool-preview-10 after clicking file sub-branch")
	}

	// Collapse entire edit group.
	if err := tester.Click("chat-edit-group-toggle-10"); err != nil {
		t.Fatalf("click chat-edit-group-toggle-10: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("chat-tool-10"); ok {
		t.Fatalf("expected sub-branch rows hidden when edit group collapsed")
	}
	if untracked := tester.Untracked(); len(untracked) > 0 {
		t.Fatalf("expected 0 untracked reads, got %+v", untracked)
	}
	if staticFx := tester.StaticEffects(); len(staticFx) > 0 {
		t.Fatalf("expected 0 static effects, got %+v", staticFx)
	}
}

func TestAgenticUISuiteContextQuoteSessionHistoryTestParserAndFileTree(t *testing.T) {
	// 1. ParseTestRunOutput covers go test, pytest, and vitest outputs.
	goParsed, ok := chat.ParseTestRunOutput("go test ./...", "--- PASS: TestAlpha (0.01s)\n--- FAIL: TestBeta (0.02s)\n    chat_test.go:42: boom\nFAIL")
	if !ok || goParsed.Framework != "go test" || goParsed.Passed != 1 || goParsed.Failed != 1 {
		t.Fatalf("unexpected go test parse: ok=%v parsed=%+v", ok, goParsed)
	}
	pyParsed, ok := chat.ParseTestRunOutput("pytest -q", "FAILED tests/test_api.py::test_auth - AssertionError\n=== 2 passed, 1 failed, 1 skipped in 0.84s ===")
	if !ok || pyParsed.Framework != "pytest" || pyParsed.Passed != 2 || pyParsed.Failed != 1 || pyParsed.Skipped != 1 {
		t.Fatalf("unexpected pytest parse: ok=%v parsed=%+v", ok, pyParsed)
	}
	vtParsed, ok := chat.ParseTestRunOutput("pnpm vitest run", "Tests  1 failed | 4 passed (5)\nFAIL  src/app.test.ts > renders hero")
	if !ok || vtParsed.Framework != "vitest" || vtParsed.Passed != 4 || vtParsed.Failed != 1 {
		t.Fatalf("unexpected vitest parse: ok=%v parsed=%+v", ok, vtParsed)
	}

	// 2. Render ContextQuote, SessionHistory, TestResultCard, and FileChangeTree with zero untracked reads.
	quoteText := myui.NewSignal("StateFeed delivers 6 immutable slices.")
	searchSig := myui.NewSignal("")
	selectedSess := myui.NewSignal("s1")
	nowMs := int64(1796914800000)

	tester := myui.NewTester(func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
			myui.Dynamic(func() {
				chat.ContextQuote(design.LightPalette, chat.ContextQuoteProps{
					Text:    quoteText.Get(),
					Source:  "Assistant · #4",
					OnClear: func() { quoteText.Set("") },
				})
				chat.SessionHistory(design.LightPalette, chat.SessionHistoryProps{
					Items: []chat.SessionHistoryItem{
						{ID: "s1", Title: "Agentic UI Suite", Preview: "Wiring Group 07", UpdatedAtMs: nowMs - 60_000, Working: true},
						{ID: "s2", Title: "Older Session", Preview: "Archived work", UpdatedAtMs: nowMs - 72*3_600_000},
					},
					ActiveID:  selectedSess.Get(),
					SearchSig: searchSig,
					NowMs:     nowMs,
					OnSelect:  func(id string) { selectedSess.Set(id) },
				})
			})
			chat.TestResultCard(goParsed, design.LightPalette)
			chat.FileChangeTree(design.LightPalette, chat.FileChangeTreeProps{
				FirstSeq: 100,
				Open:     true,
				Items: []chat.FileChangeTreeItem{
					{Seq: 100, Preview: chat.ToolPreviewData{Kind: chat.ToolPreviewEdit, FilePath: "a.go", Added: 2, Removed: 1}},
					{Seq: 101, Preview: chat.ToolPreviewData{Kind: chat.ToolPreviewEdit, FilePath: "b.go", Added: 4, Removed: 0}},
				},
			})
		})
	}, 760, 820)
	defer tester.Close()
	tester.Frame()

	if _, ok := tester.Find("chat-quote-text"); !ok {
		t.Fatalf("expected chat-quote-text mounted")
	}
	if err := tester.Click("chat-quote-clear"); err != nil {
		t.Fatalf("click chat-quote-clear: %v", err)
	}
	tester.Frame()
	if quoteText.Get() != "" {
		t.Fatalf("expected ContextQuote cleared, got %q", quoteText.Get())
	}
	if _, ok := tester.Find("test-results-card"); !ok {
		t.Fatalf("expected test-results-card mounted")
	}
	if !tester.HasText("Edited 2 files") {
		t.Fatalf("expected FileChangeTree header 'Edited 2 files', got %v", tester.Texts())
	}
	if untracked := tester.Untracked(); len(untracked) > 0 {
		t.Fatalf("expected 0 untracked reads, got %+v", untracked)
	}
	if staticFx := tester.StaticEffects(); len(staticFx) > 0 {
		t.Fatalf("expected 0 static effects, got %+v", staticFx)
	}
}

func TestRemoveFileMentionKeepsChinesePunctuation(t *testing.T) {
	for _, s := range []string{"），指出潜在风险并运行相关测试。", "，保留我的说明", "。", "；补充说明"} {
		draft := "请审查（重点看 @internal/api/http.go" + s + "\n  缩进不动"
		parts := chat.ExtractDraftParts(draft)
		if len(parts) != 1 || parts[0].Path != "internal/api/http.go" {
			t.Fatalf("parts=%+v", parts)
		}
		if got := chat.RemoveDraftPart(draft, parts[0].Token); got != "请审查（重点看 "+s+"\n  缩进不动" {
			t.Fatalf("lost suffix: %q", got)
		}
	}
}

func TestToolApprovalShowsRuntimeScope(t *testing.T) {
	for _, tc := range []struct{ runtime, expected string }{
		{"codex", fmt.Sprintf(locales.ChatPermissionSessionScope(), "Bash")},
		{"pi", fmt.Sprintf(locales.ChatPermissionOnceScope(), "Bash")},
		{"antigravity", fmt.Sprintf(locales.ChatPermissionAgentScope(), "antigravity", "Bash")},
	} {
		t.Run(tc.runtime, func(t *testing.T) {
			tt := myui.NewTester(func() {
				chat.ToolApprovalCard(design.LightPalette, chat.ToolApprovalCardProps{Runtime: tc.runtime, Tool: "Bash", Summary: "go test ./..."})
			}, 578, 380)
			defer tt.Close()
			tt.Frame()
			hint, visible := tt.Find("chat-perm-scope-standalone")
			action, actionVisible := tt.Find("chat-perm-allow-always-standalone")
			if !visible || !actionVisible || hint.Y+hint.H > action.Y || action.Y+action.H > 380 || !tt.HasText(tc.expected) {
				t.Fatalf("incorrect permission scope for %s: %v", tc.runtime, tt.Texts())
			}
		})
	}
}
