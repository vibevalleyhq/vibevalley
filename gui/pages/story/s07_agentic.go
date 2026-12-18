package story

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func stories07Agentic() []StorySpec {
	return []StorySpec{
		// 1. WelcomePrompts
		{
			ID: "welcome-prompts", Title: "Welcome Prompts", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.WelcomePrompts",
			Status: StatusReady, Summary: "Empty conversation landing stage with workspace/branch/model readiness chips and tactile 2-column starter prompt cards.",
			Keywords: []string{"欢迎页", "空状态", "提示词", "welcome", "prompts", "empty", "starter"},
			Snippet:  "chat.WelcomePrompts(p, chat.WelcomePromptsProps{RepoName: \"vibevalley\", Branch: \"main\", RuntimeLabel: \"Claude Opus\", StarterCards: cards, OnPickCard: pick})",
			Knobs: func(k *Knobs) {
				k.Bool("branch", "Show Branch", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				branchSig := k.Bool("branch", "Show Branch", true)
				picked := myui.NewSignal("")
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
					myui.Dynamic(func() {
						br := ""
						if branchSig.Get() {
							br = "feat/agentic-ui-suite"
							if d == DataWorstCase {
								br = "feat/extremely-long-branch-name-with-unicode-测试-123456"
							}
						}
						chat.WelcomePrompts(p, chat.WelcomePromptsProps{
							RepoName:     "vibevalley",
							Branch:       br,
							RuntimeLabel: "Claude Opus 4.6",
							StarterCards: []chat.StarterCard{
								{Title: "Review staged diff", Prompt: "Review the current uncommitted Git diff and summarize any bugs or risks.", Icon: "diff"},
								{Title: FixtureTitle(d), Prompt: FixtureSubtitle(d), Icon: "terminal"},
								{Title: "Explain architecture", Prompt: "Summarize how StateFeed feeds the 3-pane workspace.", Icon: "compass"},
								{Title: "Write unit tests", Prompt: "Add regression tests for the new context quote flow.", Icon: "check"},
							},
							OnPickCard: func(prompt string) { picked.Set(prompt) },
						})
					})
					lastDecision(picked)
				})
			},
		},
		// 2. MessageBubble
		{
			ID: "message-bubble", Title: "Message Bubble", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.MessageBubble",
			Status: StatusReady, Summary: "User prompt bubble with 1px p.Line border, inline @file/#issue chips, fold toggle for long prompts, and hover action chrome.",
			Keywords: []string{"用户消息", "气泡", "message", "bubble", "user", "prompt"},
			Snippet:  "chat.MessageBubble(p, chat.MessageBubbleProps{Seq: 1, Text: prompt, Expanded: exp.Get(), OnToggleFold: toggle, OnCopyText: copy, OnEdit: edit})",
			Knobs: func(k *Knobs) {
				k.Bool("expanded", "Expanded", false)
				k.Bool("copied", "Copied Feedback", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				expSig := k.Bool("expanded", "Expanded", false)
				copiedSig := k.Bool("copied", "Copied Feedback", false)
				text := "Please inspect @gui/components/chat/messages.go and fix #128 hover alignment."
				if d == DataWorstCase {
					text = FixtureTitle(d) + "\n" + FixtureSubtitle(d) + "\nLine 3\nLine 4\nLine 5\nLine 6\nLine 7\nLine 8\nLine 9"
				}
				myui.Dynamic(func() {
					chat.MessageBubble(p, chat.MessageBubbleProps{
						Seq:          1,
						TimeMs:       time.Date(2026, 12, 10, 14, 32, 0, 0, time.UTC).UnixMilli(),
						Text:         text,
						Attachments:  []chat.AttachmentView{{ID: "spec.md", Name: "spec.md"}},
						Expanded:     expSig.Get(),
						Copied:       copiedSig.Get(),
						OnToggleFold: func() { expSig.Set(!expSig.Peek()) },
						OnCopyText:   func() { copiedSig.Set(true) },
						OnRetry:      func() {},
						OnEdit:       func() {},
					})
				})
			},
		},
		// 3. StreamingReply
		{
			ID: "streaming-reply", Title: "Streaming Reply", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.StreamingReply",
			Status: StatusReady, Summary: "Borderless streaming assistant Markdown reply with calm hover-revealed metadata/actions and pill code-block actions.",
			Keywords: []string{"助手消息", "流式回复", "streaming", "reply", "assistant", "markdown"},
			Snippet:  "chat.StreamingReply(p, chat.StreamingReplyProps{Seq: 2, Text: md, Streaming: true, RenderMarkdown: renderMd})",
			Knobs: func(k *Knobs) {
				k.Bool("streaming", "Streaming", false)
				k.Bool("copied", "Copied", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				streamSig := k.Bool("streaming", "Streaming", false)
				copiedSig := k.Bool("copied", "Copied", false)
				myui.Dynamic(func() {
					chat.StreamingReply(p, chat.StreamingReplyProps{
						Seq:            2,
						TimeMs:         time.Date(2026, 12, 10, 14, 33, 0, 0, time.UTC).UnixMilli(),
						Text:           FixtureMarkdown(d),
						TurnDurationMs: 2400,
						Streaming:      streamSig.Get(),
						Copied:         copiedSig.Get(),
						HasWorkspace:   true,
						CanRetry:       true,
						Zh:             false,
						RenderMarkdown: func(src string, _ bool) {
							myui.Text(src).Style(style.FontSize(12), style.TextColor(p.Ink), style.Wrap(true))
						},
						OnCopy:  func() { copiedSig.Set(true) },
						OnShare: func() {},
						OnRetry: func() {},
					})
				})
			},
		},
		// 5. ContextQuote
		{
			ID: "context-quote", Title: "Context Quote", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.ContextQuote",
			Status: StatusReady, Summary: "Quoted prose, code, or file-range reference strip with p.Accent left bar, source badge, 2-line preview, and dismiss button.",
			Keywords: []string{"引用", "上下文", "context", "quote", "reference", "selection"},
			Snippet:  "chat.ContextQuote(p, chat.ContextQuoteProps{Text: sel, Source: \"Assistant · #4\", OnClear: clear})",
			Knobs: func(k *Knobs) {
				k.Bool("code", "Code Font", false)
				k.Bool("zh", "Chinese UI", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				codeSig := k.Bool("code", "Code Font", false)
				zhSig := k.Bool("zh", "Chinese UI", false)
				dismissed := myui.NewSignal("")
				txt := "StateFeed delivers 6 immutable slices directly to desktop views without duplicating business state."
				src := "Assistant · #4"
				if d == DataWorstCase {
					txt = FixtureTitle(d) + "\n" + FixtureSubtitle(d)
					src = "gui/pages/projects/very_long_module_name_context_quote.go:112-148"
				}
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						chat.ContextQuote(p, chat.ContextQuoteProps{
							Text:    txt,
							Source:  src,
							IsCode:  codeSig.Get(),
							Zh:      zhSig.Get(),
							OnClear: func() { dismissed.Set("quote cleared") },
							OnClick: func() { dismissed.Set("jump to source") },
						})
					})
					lastDecision(dismissed)
				})
			},
		},
		// 6. FollowUpList
		{
			ID: "follow-up-list", Title: "Follow-Up List", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.FollowUpList",
			Status: StatusReady, Summary: "Post-reply follow-up intent pills with hover border and instant draft/send/diff dispatch.",
			Keywords: []string{"后续建议", "快捷回复", "follow", "up", "next", "steps", "pills"},
			Snippet:  "chat.FollowUpList(p, chat.FollowUpListProps{Items: suggestions, OnSelect: onPick})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				picked := myui.NewSignal("")
				items := []chat.NextStepSuggestion{
					{Label: "Run unit tests", Prompt: "go test ./gui/components/chat/...", Action: "send"},
					{Label: "Inspect diff", Prompt: "Open Changes tab", Action: "diff"},
					{Label: FixtureShortName(d), Prompt: FixtureSubtitle(d), Action: "draft"},
				}
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					chat.FollowUpList(p, chat.FollowUpListProps{
						Items:    items,
						OnSelect: func(it chat.NextStepSuggestion) { picked.Set(it.Action + ": " + it.Label) },
					})
					lastDecision(picked)
				})
			},
		},
		// 7. SessionHistory
		{
			ID: "session-history", Title: "Session History", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.SessionHistory",
			Status: StatusReady, Summary: "Searchable session history list with Today/Earlier grouping, pulsing p.Water working dot, approval badge, and hover actions.",
			Keywords: []string{"会话历史", "对话列表", "session", "history", "sidebar", "search"},
			Snippet:  "chat.SessionHistory(p, chat.SessionHistoryProps{Items: sessions, ActiveID: active.Get(), SearchSig: q, OnSelect: active.Set})",
			Knobs: func(k *Knobs) {
				k.Bool("zh", "Chinese UI", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				zhSig := k.Bool("zh", "Chinese UI", false)
				searchSig := myui.NewSignal("")
				activeSig := myui.NewSignal("sess-1")
				last := myui.NewSignal("")
				now := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC).UnixMilli()
				items := []chat.SessionHistoryItem{
					{ID: "sess-1", Title: "Agentic UI 25-component suite", Preview: "Wiring Process Spine & /story Group 07", Branch: "feat/agentic-ui-suite", UpdatedAtMs: now - 120_000, Working: true, PendingApproval: 1},
					{ID: "sess-2", Title: FixtureTitle(d), Preview: FixtureSubtitle(d), Branch: "main", UpdatedAtMs: now - 3_600_000},
					{ID: "sess-3", Title: "Gateway rate limiter cleanup", Preview: "Removed duplicate token bucket config", Branch: "fix/limiter", UpdatedAtMs: now - 48*3_600_000},
				}
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						chat.SessionHistory(p, chat.SessionHistoryProps{
							Items:     items,
							ActiveID:  activeSig.Get(),
							SearchSig: searchSig,
							NowMs:     now,
							Zh:        zhSig.Get(),
							OnSelect:  func(id string) { activeSig.Set(id); last.Set("select " + id) },
							OnRename:  func(id string) { last.Set("rename " + id) },
							OnArchive: func(id string) { last.Set("archive " + id) },
							OnNew:     func() { last.Set("new session") },
						})
					})
					lastDecision(last)
				})
			},
		},
		// 8. AgentLoading
		{
			ID: "agent-loading", Title: "Agent Loading", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.AgentLoading",
			Status: StatusReady, Summary: "Live agent status indicator with p.Water motion glyphs (wave, spin, stars, infinity, timer), stage badge, tabular clock, and cancel action.",
			Keywords: []string{"思考中", "加载", "loading", "thinking", "wave", "spin", "stars", "timer"},
			Snippet:  "chat.AgentLoading(chat.AgentLoadingProps{Mode: chat.AgentLoadingWave, Label: \"Streaming patch...\", Stage: \"Step 2/4\", Active: true}, p)",
			Knobs: func(k *Knobs) {
				k.Enum("mode", "Mode", "wave", "wave", "spin", "stars", "infinity", "timer")
				k.Bool("active", "Active Motion", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				modeSig := k.Enum("mode", "Mode", "wave", "wave", "spin", "stars", "infinity", "timer")
				actSig := k.Bool("active", "Active Motion", true)
				myui.Dynamic(func() {
					chat.AgentLoading(chat.AgentLoadingProps{
						Mode:       chat.AgentLoadingMode(modeSig.Get()),
						Label:      "Inspecting contract invariants",
						Stage:      "Tool Call",
						Detail:     FixtureSubtitle(d),
						ElapsedSec: 14,
						Active:     actSig.Get(),
						OnCancel:   func() {},
					}, p)
				})
			},
			Variants: []Variant{
				{Name: "Wave", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					chat.AgentLoading(chat.AgentLoadingProps{Mode: chat.AgentLoadingWave, Label: "Wave reasoning", Active: true}, p)
				}},
				{Name: "Spin", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					chat.AgentLoading(chat.AgentLoadingProps{Mode: chat.AgentLoadingSpin, Label: "Spin reasoning", Active: true}, p)
				}},
				{Name: "Stars", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					chat.AgentLoading(chat.AgentLoadingProps{Mode: chat.AgentLoadingStars, Label: "Stars synthesis", Active: true}, p)
				}},
				{Name: "Timer", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					chat.AgentLoading(chat.AgentLoadingProps{Mode: chat.AgentLoadingTimer, Label: "Elapsed run", ElapsedSec: 42, Active: true}, p)
				}},
			},
		},
		// 9. ThoughtChain
		{
			ID: "thought-chain", Title: "Thought Chain", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.ThoughtChain",
			Status: StatusReady, Summary: "Declarative vertical process-tree container connecting ThinkingBlock, ToolUseBar, and FileChangeTree along the x=11px spine.",
			Keywords: []string{"思维链", "过程树", "thought", "chain", "spine", "process", "tree"},
			Snippet:  "chat.ThoughtChain(p, chat.ThoughtChainProps{Items: items})",
			Knobs: func(k *Knobs) {
				k.Bool("running", "Active Step", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				runSig := k.Bool("running", "Active Step", false)
				openThink := myui.NewSignal(false)
				openTool := myui.NewSignal(false)
				myui.Dynamic(func() {
					chat.ThoughtChain(p, chat.ThoughtChainProps{
						Items: []chat.ThoughtChainItem{
							{
								Kind: chat.ThoughtChainThinking,
								Thinking: &chat.ThinkingBlockProps{
									Seq:        10,
									Text:       "Checking how ChatFeed assigns TreeSpineProps across consecutive reasoning and tool steps.",
									DurationMs: 1800,
									Open:       openThink.Get(),
									OnToggle:   func() { openThink.Set(!openThink.Peek()) },
								},
							},
							{
								Kind: chat.ThoughtChainTool,
								Tool: &chat.ToolUseBarProps{
									Seq:          11,
									Preview:      agentToolPreview("read", d),
									DurationMs:   420,
									HasWorkspace: true,
									Open:         openTool.Get(),
									OnToggle:     func() { openTool.Set(!openTool.Peek()) },
								},
							},
							{
								Kind: chat.ThoughtChainTool,
								Tool: &chat.ToolUseBarProps{
									Seq:          12,
									Preview:      agentToolPreview("bash", d),
									DurationMs:   3100,
									Running:      runSig.Get(),
									HasWorkspace: true,
								},
							},
						},
					})
				})
			},
		},
		// 10. ThinkingBlock
		{
			ID: "thinking-block", Title: "Thinking Block", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.ThinkingBlock",
			Status: StatusReady, Summary: "Collapsible reasoning disclosure row with p.Water streaming accent, duration pill, copy button, and optional spine connector.",
			Keywords: []string{"思考块", "推理", "thinking", "block", "reasoning", "disclosure"},
			Snippet:  "chat.ThinkingBlock(p, chat.ThinkingBlockProps{Seq: 1, Text: body, DurationMs: 2400, Open: open.Get(), OnToggle: toggle})",
			Knobs: func(k *Knobs) {
				k.Bool("open", "Expanded", true)
				k.Bool("streaming", "Streaming", false)
				k.Bool("spine", "Process Spine", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				openSig := k.Bool("open", "Expanded", true)
				streamSig := k.Bool("streaming", "Streaming", false)
				spineSig := k.Bool("spine", "Process Spine", true)
				copied := myui.NewSignal(false)
				myui.Dynamic(func() {
					chat.ThinkingBlock(p, chat.ThinkingBlockProps{
						Seq:        1,
						Text:       "1. Read gui/pages/projects/chat_feed.go\n2. Verify TreeSpineProps continuity\n3. " + FixtureSubtitle(d),
						DurationMs: 3600,
						Streaming:  streamSig.Get(),
						Open:       openSig.Get(),
						Copied:     copied.Get(),
						Spine:      chat.TreeSpineProps{Enabled: spineSig.Get(), ActiveBranch: streamSig.Get()},
						OnToggle:   func() { openSig.Set(!openSig.Peek()) },
						OnCopy:     func(string) { copied.Set(true) },
					})
				})
			},
		},
		// 12. FileChangeTree
		{
			ID: "file-change-tree", Title: "File Change Tree", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.FileChangeTree",
			Status: StatusReady, Summary: "Grouped multi-file edit subtree with +added/-removed diff stats, curved Bezier spine branches, and per-file diff expansion.",
			Keywords: []string{"文件变更", "差异树", "file", "change", "tree", "edit", "diff"},
			Snippet:  "chat.FileChangeTree(p, chat.FileChangeTreeProps{FirstSeq: 20, Items: edits, Open: true})",
			Knobs: func(k *Knobs) {
				k.Bool("open", "Group Expanded", true)
				k.Bool("spine", "Process Spine", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				openSig := k.Bool("open", "Group Expanded", true)
				spineSig := k.Bool("spine", "Process Spine", true)
				openItem := myui.NewSignal(int64(20))
				myui.Dynamic(func() {
					openSeq := openItem.Get()
					items := []chat.FileChangeTreeItem{
						{Seq: 20, Preview: agentToolPreview("edit", d), DurationMs: 650, Open: openSeq == 20},
						{
							Seq: 21, DurationMs: 410, Open: openSeq == 21,
							Preview: chat.ToolPreviewData{
								Kind: chat.ToolPreviewEdit, ToolName: "Edit", Title: "Edit", FilePath: "gui/pages/projects/chat_feed.go", Added: 9, Removed: 4,
								DiffLines: []widgets.DiffLine{
									{Kind: widgets.DiffRemoved, OldLine: 224, Text: "\tchat.EmptyState(p, chat.EmptyStateProps{"},
									{Kind: widgets.DiffAdded, NewLine: 224, Text: "\tchat.WelcomePrompts(p, chat.WelcomePromptsProps{"},
								},
							},
						},
					}
					chat.FileChangeTree(p, chat.FileChangeTreeProps{
						FirstSeq:      20,
						Items:         items,
						HasWorkspace:  true,
						Spine:         chat.TreeSpineProps{Enabled: spineSig.Get()},
						Open:          openSig.Get(),
						ShowAll:       true,
						OnToggleGroup: func() { openSig.Set(!openSig.Peek()) },
						OnToggleItem: func(seq int64) {
							if openItem.Peek() == seq {
								openItem.Set(0)
							} else {
								openItem.Set(seq)
							}
						},
						OnCopyText: func(string) {},
						OnOpenFile: func(string) {},
						OnOpenDiff: func(string) {},
					})
				})
			},
		},
		// 13. SearchSourceList
		{
			ID: "search-source-list", Title: "Search Source List", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.SearchSourceList",
			Status: StatusReady, Summary: "Clickable web source cards (domain pill, title, snippet) and grouped workspace code-match cards.",
			Keywords: []string{"搜索结果", "网页来源", "代码搜索", "search", "source", "list", "grep", "web"},
			Snippet:  "chat.SearchSourceList(chat.SearchSourceListProps{Query: \"MyGo signals\", Sources: sources, CodeGroups: groups}, p)",
			Knobs: func(k *Knobs) {
				k.Enum("mode", "Source Mode", "both", "both", "web", "code")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				modeSig := k.Enum("mode", "Source Mode", "both", "both", "web", "code")
				sources := []chat.SearchSourceItem{
					{Title: "Papertrails Design Tokens", Domain: "vibevalley.dev", Snippet: FixtureSubtitle(d), URL: "https://vibevalley.dev/docs"},
					{Title: "MyGo Run-Once Reactivity", Domain: "github.com", Snippet: "Fine-grained signals with zero-rebuild layout passes.", URL: "https://github.com/egoist/mygo"},
				}
				codeGroups := []chat.SearchMatchGroup{
					{FilePath: "gui/components/chat/prompts.go", Matches: []chat.SearchMatchLine{{Line: 66, Text: "func PromptDock(p design.Palette, props PromptDockProps) {"}}},
					{FilePath: "gui/pages/story/registry.go", Matches: []chat.SearchMatchLine{{Line: 134, Text: "stories07Agentic(),"}}},
				}
				myui.Dynamic(func() {
					m := modeSig.Get()
					props := chat.SearchSourceListProps{
						Query:        "PromptDock",
						Dir:          "gui/components/chat",
						Glob:         "*.go",
						HasWorkspace: true,
						OnOpenURL:    func(string) {},
						OnOpenSource: func(chat.SearchSourceItem) {},
						OnOpenFile:   func(string) {},
					}
					if m == "both" || m == "web" {
						props.Sources = sources
					}
					if m == "both" || m == "code" {
						props.CodeGroups = codeGroups
					}
					chat.SearchSourceList(props, p)
				})
			},
		},
	}
}

// stories07AgenticExisting mounts VibeValley's heavyweight Agent surfaces (PromptInput, PromptDock,
// ToolUseBar, trajectory waterfall + step inspector, AgentTeamPanel) as live, interactive stories.
func stories07AgenticExisting() []StorySpec {
	return []StorySpec{
		agentComposerStory(),
		agentPromptDockStory(),
		agentToolCallRowStory(),
		agentTrajectoryStory(),
		agentSwarmPanelStory(),
	}
}

func lastDecision(sig *myui.Signal[string]) {
	myui.Text(func() string { return sig.Get() }).Label("story-last-decision").Style(
		design.FontMono(), style.FontSize(11), style.Wrap(true),
	)
}

// ---------- Composer ----------

func agentSwarmFixture(d Dataset) *chat.SwarmView {
	return &chat.SwarmView{
		Title: "story-purge swarm", WorkingCount: 2, ActiveCount: 3, TotalMessages: 4,
		GoalTitle: FixtureTitle(d), GoalLine: FixtureSubtitle(d),
		Threads: []chat.SwarmThreadView{{ID: "t1", Title: "Story catalog", Goal: "Mount real Agent components", Members: []string{"story-purge", "agent-suite"}}},
		Tasks:   map[string]string{"story-purge": "Mount Composer / PromptDock stories", "agent-suite": "Rename gui/design"},
		Members: []chat.SwarmMemberView{
			{Name: "coordinator", Role: "coordinator", State: "waiting", Model: "Claude Opus 4", Task: "Merge branches"},
			{Name: "story-purge", Role: "worker", State: "working", Model: "Gemini 3 Pro", Task: "Mount Agent stories", HasDiff: true, DiffAdded: 512, DiffRemoved: 34},
			{Name: "agent-suite", Role: "worker", State: "working", Model: "Gemini 3 Pro", Task: "Rename gui/design", HasDiff: true, DiffAdded: 88, DiffRemoved: 91},
			{Name: "verifier-4", Role: "worker", State: "stopped", Model: "Claude Opus 4", Task: "Verify"},
		},
		Messages: []chat.SwarmMessageView{
			{Seq: 76, Agent: "coordinator", Text: "@story-purge drop the external-link field, then mount real Agent stories", Time: "18:03"},
			{Seq: 77, Agent: "story-purge", Text: "[done] seq 76 #128 ready", Time: "18:21"},
			{Seq: 78, Agent: "agent-suite", Text: "@verifier-4 renamed design package", Time: "18:24"},
			{Seq: 79, Agent: "verifier-4", Text: FixtureSubtitle(d), Time: "18:30"},
		},
	}
}

func agentComposerStory() StorySpec {
	declare := func(k *Knobs) {
		k.Bool("working", "Agent Working", false)
		k.Bool("zh", "Chinese UI", true)
		k.Enum("mode", "Permission Mode", "bypass", "bypass", "inherit", "plan", "readOnly", "acceptEdits", "ask")
		k.Bool("user_questions", "UserQuestions (host)", true)
		k.Bool("telemetry", "Telemetry Drawer", false)
		k.Bool("queued", "Queued Prompts", false)
		k.Bool("quote", "Context Quote", true)
		k.Bool("swarm", "Swarm Chip", true)
	}
	return StorySpec{
		ID: "prompt-input", Title: "Prompt Input", Group: GroupAgentic, Ring: 2,
		GoPath: "gui/components/chat.PromptInput",
		Status: StatusReady, Summary: "Interactive multi-line prompt input: live ContextQuote bar, autocomplete (/ @ #), model and permission menus, queue, telemetry drawer, swarm chip and stop.",
		Keywords: []string{"输入框", "编辑器", "智能体", "斜杠命令", "prompt", "input", "composer", "agent", "slash", "mention", "model", "permission", "quote"},
		Snippet:  "chat.PromptInput(p, chat.PromptInputProps{DraftSig: draft, FocusedSig: focused, ReadSnapshot: snap, OnSubmit: send, OnStop: stop, OnClearQuote: clearQuote})",
		Knobs:    declare,
		Render: func(p design.Palette, k *Knobs, d Dataset) {
			declare(k)
			working, zh := k.Bool("working", "Agent Working", false), k.Bool("zh", "Chinese UI", true)
			mode := k.Enum("mode", "Permission Mode", "bypass", "bypass", "inherit", "plan", "readOnly", "acceptEdits", "ask")
			uq := k.Bool("user_questions", "UserQuestions (host)", true)
			telemetry, queued, quoteOn, swarmChip := k.Bool("telemetry", "Telemetry Drawer", false), k.Bool("queued", "Queued Prompts", false), k.Bool("quote", "Context Quote", true), k.Bool("swarm", "Swarm Chip", true)

			draftInit := "请把 #128 的限流改造拆成两步，先看 @internal/server/gateway/limiter.go 再补测试"
			if d == DataWorstCase {
				draftInit = FixtureTitle(d) + "\n" + FixtureSubtitle(d)
			}
			draft, focused := myui.NewSignal(draftInit), myui.NewSignal(false)
			modelMenu, modeMenu, machineMenu, modelSearch := myui.NewSignal(false), myui.NewSignal(false), myui.NewSignal(false), myui.NewSignal("")
			swarmOpen, shortcutHint := myui.NewSignal(false), myui.NewSignal(false)
			model, effort, agent, machine := myui.NewSignal("gemini-3-pro"), myui.NewSignal("high"), myui.NewSignal("antigravity"), myui.NewSignal("local")
			acIdx, sent := myui.NewSignal(0), myui.NewSignal(0)
			verbose := myui.NewSignal(false)
			last := myui.NewSignal("")

			models := []chat.ModelOption{
				{ID: "gemini-3-pro", Label: "Gemini 3 Pro"},
				{ID: "claude-opus-4", Label: "Claude Opus 4", Orchestrator: true},
				{ID: "gpt-5-codex", Label: FixtureShortName(d)},
			}
			modelLabel := func(id string) string {
				for _, m := range models {
					if m.ID == id {
						return m.Label
					}
				}
				return id
			}
			snapshot := func(tracked bool) chat.ComposerSnapshot {
				b := func(s *myui.Signal[bool]) bool {
					if tracked {
						return s.Get()
					}
					return s.Peek()
				}
				s := func(s *myui.Signal[string]) string {
					if tracked {
						return s.Get()
					}
					return s.Peek()
				}
				n := func(s *myui.Signal[int]) int {
					if tracked {
						return s.Get()
					}
					return s.Peek()
				}
				machines := mockMachineOptions(d, true)
				curMach := s(machine)
				machLbl := "本机"
				for _, m := range machines {
					if m.ID == curMach {
						machLbl = m.Name
						break
					}
				}
				snap := chat.ComposerSnapshot{
					SessionID: "sess_demo", RuntimeDisplayName: "Antigravity",
					ModelTriggerLabel: modelLabel(s(model)), ActiveAgentID: s(agent), ActiveRuntime: "antigravity", ActiveModel: s(model), ActiveEffort: s(effort),
					PermissionMode: s(mode), UserQuestionsOff: !b(uq), Agents: []chat.AgentOption{{ID: "antigravity", Name: "Antigravity", Runtime: "antigravity"}, {ID: "claude", Name: "Claude Code", Runtime: "claude"}},
					ActiveMachineID: curMach, ActiveMachineLabel: machLbl, Machines: machines, MachineMenuOpen: b(machineMenu),
					Models: models, EffortLevels: []string{"low", "medium", "high"},
					SlashCommands: []chat.SlashCommandInput{{Name: "compact", Description: "Compact context"}, {Name: "review", Description: "Review staged diff", ArgumentHint: "[path]"}, {Name: "plan", Description: "Propose a plan first"}},
					MentionFiles:  []chat.MentionFileItem{{Path: "internal/server/gateway/limiter.go", Name: "limiter.go", Badge: chat.MentionBadgeModified, Kind: "file"}, {Path: "gui/pages/story/registry.go", Name: "registry.go", Badge: chat.MentionBadgeOpen, Kind: "file"}},
					HashRefs:      []chat.HashRefItem{{Key: "i128", Kind: "issue", Token: "#128", Title: "Gateway token rotation", Subtitle: "open"}},
					Telemetry:     chat.TelemetrySummary{Turns: 7, ContextUsed: 148000, ContextWindow: 200000, ContextPct: 74, CacheHitPct: 62, CachedRead: 91000, UncachedInput: 57000, Output: 6400, Reasoning: 2100, TotalCostMicro: 184000, LastCostMicro: 23000},
					LastTurnMs:    18400, TelemetryOpen: b(telemetry), ModelMenuOpen: b(modelMenu), ModeMenuOpen: b(modeMenu), SwarmOpen: b(swarmOpen),
					Working: b(working), VerboseProcess: b(verbose), AutocompleteIdx: n(acIdx), Branch: "feat/story-agent", BranchAdded: 512, BranchRemoved: 34,
					SentCount: n(sent), ShortcutHintOpen: b(shortcutHint), Zh: b(zh),
				}
				if b(queued) {
					snap.QueuedPrompts = []chat.QueuedPrompt{
						{ID: "q-1", Text: "补一条 Worst-Case 契约测试"},
						{ID: "q-2", Text: FixtureSubtitle(d), Paused: true},
					}
				}
				if b(quoteOn) {
					snap.QuoteText = "StateFeed delivers 6 immutable slices directly to desktop views."
					snap.QuoteSource = "Assistant · #4"
				}
				if b(swarmChip) {
					snap.Swarm = agentSwarmFixture(d)
				}
				return snap
			}
			toggle := func(s *myui.Signal[bool]) func() { return func() { s.Set(!s.Peek()) } }
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
				myui.Dynamic(func() {
					if swarmOpen.Get() {
						chat.AgentTeamPanel(p, chat.AgentTeamPanelProps{Swarm: agentSwarmFixture(d), Zh: zh.Get(), OnClose: func() { swarmOpen.Set(false) }})
					}
				})
				chat.PromptInput(p, chat.PromptInputProps{
					DraftSig: draft, FocusedSig: focused, ModelMenuSig: modelMenu, ModeMenuSig: modeMenu, MachineMenuSig: machineMenu, ModelSearchSig: modelSearch,
					ReadSnapshot:   func() chat.ComposerSnapshot { return snapshot(true) },
					PeekSnapshot:   func() chat.ComposerSnapshot { return snapshot(false) },
					OnClearQuote:   func() { quoteOn.Set(false); last.Set("quote cleared") },
					IsInputFocused: focused.Peek,
					OnSubmit: func() {
						sent.Update(func(v int) int { return v + 1 })
						last.Set("submit: " + draft.Peek())
						draft.Set("")
					},
					OnStop:            func() { working.Set(false); last.Set("stop") },
					OnEscapeStop:      func() bool { return false },
					OnClearDraft:      func() { draft.Set("") },
					OnToggleModelMenu: toggle(modelMenu), OnToggleModeMenu: toggle(modeMenu), OnToggleMachineMenu: toggle(machineMenu), OnToggleSwarm: toggle(swarmOpen),
					OnToggleTelemetry: toggle(telemetry), OnToggleVerbose: toggle(verbose), OnToggleShortcutHint: toggle(shortcutHint),
					OnSelectModel:         func(id string) { model.Set(id); modelMenu.Set(false) },
					OnSelectMachine:       func(id string) { machine.Set(id); machineMenu.Set(false); last.Set("machine: " + id) },
					OnSelectEffort:        func(e string) { effort.Set(e) },
					OnSelectAgent:         func(id, _ string) { agent.Set(id) },
					OnSelectPermMode:      func(m chat.SessionPermMode) { mode.Set(string(m)); modeMenu.Set(false) },
					OnToggleUserQuestions: func() { uq.Set(!uq.Peek()); last.Set(fmt.Sprintf("userQuestions=%v", uq.Peek())) },
					OnCyclePermMode: func() {
						mode.Set(map[string]string{"bypass": "inherit", "inherit": "plan", "plan": "readOnly", "readOnly": "bypass"}[mode.Peek()])
					},
					OnExecuteSlash: func(it chat.SlashItem) { last.Set("slash: /" + it.Name); draft.Set("") },
					OnStepAutocomplete: func(delta, total int) {
						if total > 0 {
							acIdx.Set((acIdx.Peek() + delta + total) % total)
						}
					},
					OnResetAutocomplete: func() { acIdx.Set(0) },
					OnCompactContext:    func() { last.Set("compact context") },
					OnRemoveQueued:      func(i int) { last.Set(fmt.Sprintf("remove queued #%d", i)) },
				})
				lastDecision(last)
			})
		},
		Variants: []Variant{
			{Name: "Narrow 360", Render: func(p design.Palette, k *Knobs, d Dataset) {
				myui.Box().Style(style.Width(360)).Children(func() {
					chat.PromptInput(p, chat.PromptInputProps{
						DraftSig: myui.NewSignal(FixtureSubtitle(d)), FocusedSig: myui.NewSignal(false), ModelMenuSig: myui.NewSignal(false), ModeMenuSig: myui.NewSignal(false), ModelSearchSig: myui.NewSignal(""),
						ReadSnapshot: func() chat.ComposerSnapshot {
							return chat.ComposerSnapshot{SessionID: "sess_narrow", ModelTriggerLabel: FixtureShortName(d), PermissionMode: "plan", Branch: "main", Working: true, Zh: false}
						},
					})
				})
			}},
		},
	}
}

// ---------- PromptDock ----------

func agentPromptFixtures(kind string, d Dataset) []chat.PendingPrompt {
	perm := func(id, tool, summary, input string) chat.PendingPrompt {
		return chat.PendingPrompt{RequestID: id, Permission: &chat.PermissionPrompt{RequestID: id, Tool: tool, Summary: summary, Input: input}}
	}
	plan := chat.PendingPrompt{RequestID: "plan-1", Permission: &chat.PermissionPrompt{
		RequestID: "plan-1", Tool: "ExitPlanMode", Summary: FixtureTitle(d),
		Plan: "## 计划\n1. 删除 StorySpec 上的外链字段\n2. 挂载 Composer / PromptDock 实机故事\n3. 跑 `go test ./gui/pages/story/...` 验收\n\n" + FixtureSubtitle(d),
	}}
	ask := func(id string, multi bool) chat.PendingPrompt {
		return chat.PendingPrompt{RequestID: id, Interaction: &chat.InteractionPrompt{
			RequestID: id, Header: "Storage", Question: FixtureTitle(d), MultiSelect: multi, AllowCustom: multi,
			Options: []chat.PromptOption{
				{ID: "sqlite", Label: "Embedded SQLite", Description: "Zero-CGo local persistence"},
				{ID: "postgres", Label: "PostgreSQL", Description: "Multi-writer server backend"},
				{ID: "memory", Label: "In-memory", Description: "Ephemeral fixture store", Warning: "Data is lost on exit"},
			},
		}}
	}
	bashInput := `{"command":"go test ./gui/pages/story/...","cwd":"/Users/lucasay/vibevalley"}`
	switch kind {
	case "high-risk":
		return []chat.PendingPrompt{perm("perm-risk", "Bash", "rm -rf ./build && git push --force origin main", `{"command":"rm -rf ./build && git push --force origin main"}`)}
	case "plan":
		return []chat.PendingPrompt{plan}
	case "ask":
		return []chat.PendingPrompt{ask("ask-1", false)}
	case "multi-ask":
		return []chat.PendingPrompt{ask("ask-2", true)}
	case "batch":
		return []chat.PendingPrompt{
			perm("perm-1", "Bash", "go test ./gui/pages/story/...", bashInput),
			perm("perm-2", "Edit", "gui/pages/story/registry.go", `{"filePath":"gui/pages/story/registry.go"}`),
			plan, ask("ask-3", false),
		}
	}
	summary := "go test ./gui/pages/story/..."
	if d == DataWorstCase {
		summary = FixtureSubtitle(d)
	}
	return []chat.PendingPrompt{perm("perm-1", "Bash", summary, bashInput)}
}

func agentPromptDockStory() StorySpec {
	kinds := []string{"permission", "high-risk", "plan", "ask", "multi-ask", "batch"}
	declare := func(k *Knobs) {
		k.Enum("kind", "Prompt Kind", "permission", kinds...)
		k.Bool("zh", "Chinese UI", true)
		k.Bool("optimistic", "Optimistic Notice", false)
	}
	return StorySpec{
		ID: "agent-prompt-dock", Title: "Prompt Dock", Group: GroupAgentic, Ring: 2,
		GoPath: "gui/components/chat.PromptDock",
		Status: StatusReady, Summary: "Docked permission, plan-approval and ask-user prompts with 1/N pager, risk tinting, batch allow/deny and keyboard shortcuts.",
		Keywords: []string{"权限", "审批", "计划", "提问", "批处理", "prompt", "dock", "permission", "plan", "approval", "ask", "batch"},
		Snippet:  "chat.PromptDock(p, chat.PromptDockProps{Prompts: pending, ActiveIndex: idx, OnRespondPermission: respond, OnRespondPlan: approve, OnSubmitInteraction: submit})",
		Knobs:    declare,
		Render: func(p design.Palette, k *Knobs, d Dataset) {
			declare(k)
			kind, zh, opt := k.Enum("kind", "Prompt Kind", "permission", kinds...), k.Bool("zh", "Chinese UI", true), k.Bool("optimistic", "Optimistic Notice", false)
			active, rev, last := myui.NewSignal(0), myui.NewSignal(0), myui.NewSignal("")
			inputs := map[chat.PromptSignalKey]*myui.Signal[string]{}
			picked := map[string]map[string]bool{}
			bump := func() { rev.Update(func(v int) int { return v + 1 }) }
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
				myui.Dynamic(func() {
					_ = rev.Get()
					prompts := agentPromptFixtures(kind.Get(), d)
					props := chat.PromptDockProps{
						Prompts: prompts, ActiveIndex: active.Get(), Zh: zh.Get(), RegisterPermShortcuts: false,
						NonPlanPermCount: 1, SafePermCount: 1,
						OnSetActiveIndex: func(i int) { active.Set(i) },
						OnAllowSafeBatch: func() { last.Set("allow safe batch") },
						OnDenyAllBatch:   func() { last.Set("deny all batch") },
						PromptInputSignal: func(key chat.PromptSignalKey) *myui.Signal[string] {
							if inputs[key] == nil {
								inputs[key] = myui.NewSignal("")
							}
							return inputs[key]
						},
						InteractionChoices: func(id string) map[string]bool { _ = rev.Get(); return picked[id] },
						OnToggleOption: func(req chat.InteractionPrompt, optID string) {
							if picked[req.RequestID] == nil {
								picked[req.RequestID] = map[string]bool{}
							}
							if !req.MultiSelect {
								clear(picked[req.RequestID])
							}
							picked[req.RequestID][optID] = !picked[req.RequestID][optID]
							bump()
						},
						OnRespondPermission: func(req chat.PermissionPrompt, decision chat.PermissionDecision, reason string) bool {
							last.Set(fmt.Sprintf("%s · %s %s", req.Tool, decision, reason))
							return true
						},
						OnRespondPlan: func(req chat.PermissionPrompt, approve bool, revision string) bool {
							last.Set(fmt.Sprintf("plan approve=%v revision=%q", approve, revision))
							return true
						},
						OnSubmitInteraction: func(req chat.InteractionPrompt, sel map[string]bool) bool {
							last.Set(fmt.Sprintf("answered %s: %v", req.RequestID, sel))
							return true
						},
						OnCancelInteraction: func(req chat.InteractionPrompt) bool { last.Set("skipped " + req.RequestID); return true },
					}
					if len(prompts) > 1 {
						props.NonPlanPermCount, props.SafePermCount = 2, 1
					}
					if opt.Get() {
						props.OptimisticNotices = []chat.OptimisticPermNotice{{RequestID: "perm-0", Tool: "Read", Decision: chat.PermissionAllowOnce}, {RequestID: "perm-9", Tool: "Bash", Decision: chat.PermissionDeny}}
					}
					chat.PromptDock(p, props)
				})
				lastDecision(last)
			})
		},
		Variants: []Variant{
			{Name: "Plan", Render: func(p design.Palette, _ *Knobs, d Dataset) {
				chat.PromptDock(p, chat.PromptDockProps{Prompts: agentPromptFixtures("plan", d), Zh: false})
			}},
			{Name: "High risk", Render: func(p design.Palette, _ *Knobs, d Dataset) {
				chat.PromptDock(p, chat.PromptDockProps{Prompts: agentPromptFixtures("high-risk", d), NonPlanPermCount: 1, Zh: false})
			}},
			{Name: "Batch pager", Render: func(p design.Palette, _ *Knobs, d Dataset) {
				chat.PromptDock(p, chat.PromptDockProps{Prompts: agentPromptFixtures("batch", d), ActiveIndex: 1, NonPlanPermCount: 2, SafePermCount: 1, Zh: true, OnAllowSafeBatch: func() {}, OnDenyAllBatch: func() {}})
			}},
		},
	}
}

// ---------- ToolCallRow ----------

func agentToolPreview(kind string, d Dataset) chat.ToolPreviewData {
	long := d == DataWorstCase
	path := "gui/pages/story/registry.go"
	if long {
		path = "internal/server/gateway/rate_limiter_sliding_window_v2/多租户限流/" + FixtureShortName(d) + ".go"
	}
	switch kind {
	case "read":
		return chat.ToolPreviewData{
			Kind: chat.ToolPreviewRead, ToolName: "Read", Title: "Read", FilePath: path, StartLine: 90, EndLine: 93, LineRange: "L90-93", Language: "go",
			Output: "func ByID(id string) (StorySpec, bool) {\n\tinitRegistry()\n\tspec, ok := registryByID[id]\n\treturn spec, ok\n}", OutputLines: 5,
		}
	case "edit":
		return chat.ToolPreviewData{
			Kind: chat.ToolPreviewEdit, ToolName: "Edit", Title: "Edit", FilePath: path, Added: 2, Removed: 1,
			DiffLines: []widgets.DiffLine{
				{Kind: widgets.DiffHunkHeader, Text: "@@ -105,3 +105,4 @@"},
				{Kind: widgets.DiffContext, OldLine: 105, NewLine: 105, Text: "type StorySpec struct {"},
				{Kind: widgets.DiffRemoved, OldLine: 106, Text: "\tDocsURL  string"},
				{Kind: widgets.DiffAdded, NewLine: 106, Text: "\tStatus   Status"},
				{Kind: widgets.DiffAdded, NewLine: 107, Text: "\tSummary  string"},
			},
		}
	case "search":
		return chat.ToolPreviewData{
			Kind: chat.ToolPreviewSearch, ToolName: "Grep", Title: "Grep", Command: "PromptDock", SearchDir: "gui/components/chat", SearchGlob: "*.go", SearchMatchCount: 3,
			SearchGroups: []chat.SearchMatchGroup{
				{FilePath: "gui/components/chat/prompts.go", Matches: []chat.SearchMatchLine{{Line: 66, Text: "func PromptDock(p design.Palette, props PromptDockProps) {"}}},
				{FilePath: "gui/components/chat/chat_test.go", Matches: []chat.SearchMatchLine{{Line: 173, Text: "chat.PromptDock(design.LightPalette, chat.PromptDockProps{"}, {Line: 402, Text: FixtureShortName(d)}}},
			},
		}
	case "web":
		return chat.ToolPreviewData{
			Kind: chat.ToolPreviewWeb, ToolName: "WebFetch", Title: "WebFetch", WebURL: "https://go.dev/doc/go1.26", WebDomain: "go.dev",
			WebSources: []chat.WebSourceItem{
				{Title: "Go 1.26 Release Notes", URL: "https://go.dev/doc/go1.26", Domain: "go.dev", Snippet: "new(expr) now accepts an initial value."},
				{Title: FixtureTitle(d), URL: "https://pkg.go.dev/github.com/egoist/mygo", Domain: "pkg.go.dev", Snippet: FixtureSubtitle(d)},
			},
		}
	case "mcp":
		return chat.ToolPreviewData{
			Kind: chat.ToolPreviewMCP, ToolName: "mcp__github__get_pull_request", Title: "github · get_pull_request",
			Params: []chat.ToolParamKV{{Key: "owner", Value: "vibevalley"}, {Key: "repo", Value: "vibevalley"}, {Key: "number", Value: "412"}, {Key: "note", Value: FixtureSubtitle(d), Long: true}},
			Output: "{\n  \"title\": \"feat: agent stories\",\n  \"state\": \"open\",\n  \"mergeable\": true\n}", OutputLines: 5,
		}
	}
	cmd := "go test ./gui/pages/story/..."
	if long {
		cmd = "cd /Users/administrator/workspaces/vibevalley-monorepo && " + FixtureSubtitle(d)
	}
	return chat.ToolPreviewData{
		Kind: chat.ToolPreviewBash, ToolName: "Bash", Title: "Bash", Description: "Run story contract tests", Command: cmd, Cwd: "/Users/lucasay/vibevalley",
		ExitCode: new(0), Output: "ok  \tvibevalley.dev/vibevalley/gui/pages/story\t3.214s\nok  \tvibevalley.dev/vibevalley/gui/desktop\t1.870s", OutputLines: 2,
	}
}

func agentToolRow(p design.Palette, seq int64, kind, state string, d Dataset, open, outOpen *myui.Signal[bool], zh bool) {
	pv := agentToolPreview(kind, d)
	switch state {
	case "failed":
		pv.Failed, pv.ExitCode = true, new(1)
		pv.Output, pv.OutputLines = "--- FAIL: TestAllStoriesContract (0.42s)\n    contract_test.go:80: expected 0 Untracked signal reads, got 1", 2
	case "running":
		pv.Output, pv.OutputLines, pv.ExitCode = "", 0, nil
	}
	chat.ToolUseBar(p, chat.ToolUseBarProps{
		Seq: seq, Preview: pv, DurationMs: 4200, Running: state == "running", Denied: state == "denied", HasWorkspace: true, Zh: zh,
		Open: open.Get(), OutputExpanded: outOpen.Get(),
		OnToggle:       func() { open.Set(!open.Peek()) },
		OnToggleOutput: func() { outOpen.Set(!outOpen.Peek()) },
		OnCopyText:     func(string) {}, OnCopyOutput: func(string) {}, OnOpenFile: func(string) {}, OnOpenDiff: func(string) {}, OnOpenURL: func(string) {},
	})
}

func agentToolCallRowStory() StorySpec {
	kinds := []string{"bash", "read", "edit", "search", "web", "mcp"}
	states := []string{"done", "running", "denied", "failed"}
	declare := func(k *Knobs) {
		k.Enum("kind", "Tool Kind", "bash", kinds...)
		k.Enum("state", "State", "done", states...)
		k.Bool("open", "Expanded", true)
		k.Bool("zh", "Chinese UI", false)
	}
	row := func(p design.Palette, seq int64, kind, state string, d Dataset, open bool, zh bool) {
		o, oo := myui.NewSignal(open), myui.NewSignal(false)
		myui.Dynamic(func() { agentToolRow(p, seq, kind, state, d, o, oo, zh) })
	}
	variants := make([]Variant, 0, len(kinds)+3)
	for i, kind := range kinds {
		variants = append(variants, Variant{Name: strings.ToUpper(kind[:1]) + kind[1:], Render: func(p design.Palette, _ *Knobs, d Dataset) {
			row(p, int64(100+i), kind, "done", d, false, false)
		}})
	}
	for i, st := range []string{"running", "denied", "failed"} {
		variants = append(variants, Variant{Name: "Bash " + st, Render: func(p design.Palette, _ *Knobs, d Dataset) {
			row(p, int64(200+i), "bash", st, d, false, true)
		}})
	}
	variants = append(variants, Variant{Name: "Process Tree (Edit Batch)", Render: func(p design.Palette, _ *Knobs, d Dataset) {
		thinkOpen := myui.NewSignal(false)
		groupOpen := myui.NewSignal(true)
		showAll := myui.NewSignal(false)
		openSeq := myui.NewSignal(int64(0))
		ws := "/Users/lucasay/orca/projects/vibevalley"
		editFiles := []struct {
			path string
			add  int
			del  int
		}{
			{ws + "/gui/pages/projects/view.go", 4, 6},
			{ws + "/gui/pages/projects/layout.go", 2, 0},
			{ws + "/gui/components/chat/tool_row.go", 6, 6},
			{ws + "/gui/design/tokens.go", 2, 2},
			{ws + "/gui/pages/projects/projects_right.go", 2, 1},
			{ws + "/gui/pages/projects/projects_settings.go", 2, 2},
		}
		myui.Dynamic(func() {
			isThinkOpen := thinkOpen.Get()
			isGroupOpen := groupOpen.Get()
			isShowAll := showAll.Get()
			curOpenSeq := openSeq.Get()
			items := make([]chat.FileChangeTreeItem, 0, len(editFiles))
			for idx, f := range editFiles {
				seq := int64(310 + idx)
				pv := agentToolPreview("edit", d)
				pv.FilePath, pv.Added, pv.Removed = f.path, f.add, f.del
				items = append(items, chat.FileChangeTreeItem{
					Seq: seq, Preview: pv, Open: curOpenSeq == seq,
				})
			}
			myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
				chat.ThinkingBlock(p, chat.ThinkingBlockProps{
					Seq: 301, DurationMs: 63000, Text: "Inspecting chat feed spine alignment and edit-batch collapsing.",
					Open: isThinkOpen, Spine: chat.TreeSpineProps{Enabled: true, ConnectBelow: true},
					OnToggle: func() { thinkOpen.Set(!thinkOpen.Peek()) },
				})
				chat.FileChangeTree(p, chat.FileChangeTreeProps{
					FirstSeq: 310, Items: items, WorkspaceRoot: ws, HasWorkspace: true,
					Spine:         chat.TreeSpineProps{Enabled: true, ConnectAbove: true, ConnectBelow: true},
					Open:          isGroupOpen,
					ShowAll:       isShowAll,
					OnToggleGroup: func() { groupOpen.Set(!groupOpen.Peek()) },
					OnToggleAll:   func() { showAll.Set(!showAll.Peek()) },
					OnToggleItem: func(seq int64) {
						if openSeq.Peek() == seq {
							openSeq.Set(0)
						} else {
							openSeq.Set(seq)
						}
					},
					OnOpenFile: func(string) {}, OnOpenDiff: func(string) {}, OnCopyText: func(string) {},
				})
				chat.ToolUseBar(p, chat.ToolUseBarProps{
					Seq: 320, DurationMs: 34000, Running: true, HasWorkspace: true, WorkspaceRoot: ws,
					Preview: chat.ToolPreviewData{
						Kind: chat.ToolPreviewBash, ToolName: "Bash", Title: "Bash",
						Description: "all UI tests, mygo-vet, and i18n-check", Command: "make check",
					},
					Spine: chat.TreeSpineProps{Enabled: true, ConnectAbove: true, ConnectBelow: false, ActiveBranch: true},
				})
			})
		})
	}})
	return StorySpec{
		ID: "tool-use-bar", Title: "Tool Use Bar", Group: GroupAgentic, Ring: 2,
		GoPath: "gui/components/chat.ToolUseBar",
		Status: StatusReady, Summary: "Stable single-line tool use bar for bash, read, edit, search, web and MCP with expandable preview, output copy and running, denied and failed states.",
		Keywords: []string{"工具调用", "命令", "终端", "差异", "tool", "use", "bar", "call", "bash", "read", "edit", "search", "web", "mcp", "denied", "failed"},
		Snippet:  "chat.ToolUseBar(p, chat.ToolUseBarProps{Seq: 1, Preview: chat.BuildToolPreview(step), Running: false, Open: open.Get(), OnToggle: toggle})",
		Knobs:    declare,
		Render: func(p design.Palette, k *Knobs, d Dataset) {
			declare(k)
			kind, state, openKnob, zh := k.Enum("kind", "Tool Kind", "bash", kinds...), k.Enum("state", "State", "done", states...), k.Bool("open", "Expanded", true), k.Bool("zh", "Chinese UI", false)
			outOpen := myui.NewSignal(false)
			myui.Dynamic(func() { agentToolRow(p, 1, kind.Get(), state.Get(), d, openKnob, outOpen, zh.Get()) })
		},
		Variants: variants,
	}
}

// ---------- Trajectory waterfall + step inspector ----------

func agentTrajectoryRows(d Dataset, live, failed bool) map[int64]trajectory.RowSpec {
	ev := func(seq int64, typ protocol.SessionEventType, text string) protocol.SessionEvent {
		return protocol.SessionEvent{Seq: seq, Revision: 1, Time: seq * 1000, Type: typ, Text: text}
	}
	tool := func(seq int64, name, input, output string, ok *bool) protocol.SessionEvent {
		e := ev(seq, protocol.SessionEventTypeToolCall, name)
		e.Tool, e.Input, e.Output, e.Ok = &name, &input, &output, ok
		return e
	}
	bashOK := new(true)
	if live {
		bashOK = nil
	} else if failed {
		bashOK = new(false)
	}
	steps := []protocol.SessionEvent{
		ev(1, protocol.SessionEventTypeUserMessage, FixtureTitle(d)),
		ev(2, protocol.SessionEventTypeAssistantThinking, "先读 registry.go 的 StorySpec，再决定挂载位置。"),
		tool(3, "Read", `{"filePath":"gui/pages/story/registry.go"}`, "type StorySpec struct {\n\tID string\n}", new(true)),
		tool(4, "Bash", `{"command":"go test ./gui/pages/story/..."}`, "ok  \tvibevalley.dev/vibevalley/gui/pages/story\t3.2s", bashOK),
		ev(5, protocol.SessionEventTypeAssistantMessage, FixtureSubtitle(d)),
	}
	meta := map[int64]protocol.TrajectoryStepMeta{
		3: {Seq: 3, DurationMs: 900, ToolName: new("Read"), ArgSummary: new("registry.go"), ResultSummary: new("5 lines"), Target: &protocol.ToolTarget{Path: "gui/pages/story/registry.go", Line: new(int64(105)), CanDiff: true}},
		4: {Seq: 4, DurationMs: 3200, ToolName: new("Bash"), ArgSummary: new("go test ./gui/pages/story/..."), ResultSummary: new("ok 3.2s")},
	}
	rows := make(map[int64]trajectory.RowSpec, len(steps))
	for _, s := range steps {
		r := trajectory.RowSpec{Step: s, Tag: fmt.Sprintf("#%d", s.Seq)}
		if m, ok := meta[s.Seq]; ok {
			r.Meta, r.HasMeta, r.DurationMs, r.HasTiming = m, true, m.DurationMs, true
		}
		rows[s.Seq] = r
	}
	return rows
}

func agentTrajectoryStory() StorySpec {
	declare := func(k *Knobs) {
		k.Bool("live", "Tool Still Running", false)
		k.Bool("failed", "Tool Failed", false)
	}
	return StorySpec{
		ID: "agent-trajectory", Title: "Trajectory Waterfall & Step Inspector", Group: GroupAgentic, Ring: 2,
		GoPath: "gui/components/trajectory.WaterfallView / StepInspector",
		Status: StatusReady, Summary: "Three-lane (asked, model, tool) run waterfall with Duration/Wall scale and a Summary/Payload/Result step inspector with prev/next stepping.",
		Keywords: []string{"轨迹", "瀑布图", "步骤检查器", "耗时", "trajectory", "waterfall", "inspector", "step", "swimlane", "run"},
		Snippet:  "trajectory.WaterfallView(p, trajectory.WaterfallProps{Waterfall: wf, SelectedSeq: sel.Get, OnPick: pick}); trajectory.StepInspector(p, trajectory.StepInspectorProps{Row: row, OnPrev: prev, OnNext: next})",
		Knobs:    declare,
		Render: func(p design.Palette, k *Knobs, d Dataset) {
			declare(k)
			live, failed := k.Bool("live", "Tool Still Running", false), k.Bool("failed", "Tool Failed", false)
			selected := myui.NewSignal(int64(4))
			order := []int64{1, 2, 3, 4, 5}
			lane := func(l protocol.TrajectoryWaterfallLane, s, e, seq int64) protocol.TrajectoryLaneSpan {
				return protocol.TrajectoryLaneSpan{Lane: l, Start: s, End: e, Seq: seq}
			}
			wf := protocol.TrajectoryWaterfall{
				Runs: []protocol.TrajectoryWaterfallRun{{Start: 0, End: 9000, Share: 0.7}, {Start: 12000, End: 16000, Share: 0.3}},
				Spans: []protocol.TrajectoryLaneSpan{
					lane(protocol.TrajectoryWaterfallLaneAsked, 0, 600, 1), lane(protocol.TrajectoryWaterfallLaneModel, 600, 2400, 2),
					lane(protocol.TrajectoryWaterfallLaneTool, 2400, 3300, 3), lane(protocol.TrajectoryWaterfallLaneTool, 3300, 8600, 4),
					lane(protocol.TrajectoryWaterfallLaneModel, 12000, 15600, 5),
				},
			}
			step := func(delta int) {
				i := 0
				for j, s := range order {
					if s == selected.Peek() {
						i = j
					}
				}
				selected.Set(order[max(0, min(len(order)-1, i+delta))])
			}
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
				trajectory.WaterfallView(p, trajectory.WaterfallProps{
					Waterfall: wf, SelectedSeq: selected.Get, OnPick: func(seq int64) { selected.Set(seq) },
					ToneOf: func(seq int64, l protocol.TrajectoryWaterfallLane) trajectory.StepTone {
						if seq == 4 && failed.Peek() {
							return trajectory.ToneBad
						}
						return trajectory.ToneLeaf
					},
					SummaryOf: func(seq int64) string { return fmt.Sprintf("step #%d", seq) },
				})
				myui.Dynamic(func() {
					rows := agentTrajectoryRows(d, live.Get(), failed.Get())
					sel := selected.Get()
					trajectory.StepInspector(p, trajectory.StepInspectorProps{
						Row: rows[sel], GroupLabel: "Run 1", Live: live.Get(), SessionCwd: "/Users/lucasay/vibevalley",
						HasPrev: sel > order[0], HasNext: sel < order[len(order)-1],
						OnPrev: func() { step(-1) }, OnNext: func() { step(1) }, OnClose: func() {},
						OnCopy: func(string) {}, OnOpenFile: func(string, int64) {}, OnOpenDiff: func(string) {}, OnMarkWrong: func(int64) {},
					})
				})
			})
		},
	}
}

// ---------- SwarmPanel ----------

func agentSwarmPanelStory() StorySpec {
	tabs := []string{"overview", "roster", "board"}
	declare := func(k *Knobs) {
		k.Enum("tab", "Tab", "overview", tabs...)
		k.Bool("reversed", "Newest First", false)
		k.Enum("filter", "Board Agent Filter", "all", "all", "coordinator", "story-purge", "agent-suite", "verifier-4")
		k.Bool("zh", "Chinese UI", false)
	}
	return StorySpec{
		ID: "agent-team-panel", Title: "Agent Team Panel", Group: GroupAgentic, Ring: 2,
		GoPath: "gui/components/chat.AgentTeamPanel",
		Status: StatusReady, Summary: "Multi-agent team drawer: overview threads, roster with live pulsing state and diff stats, and a filterable message board.",
		Keywords: []string{"蜂群", "多智能体", "花名册", "留言板", "agent", "team", "panel", "swarm", "roster", "board", "multi-agent", "coordinator"},
		Snippet:  "chat.AgentTeamPanel(p, chat.AgentTeamPanelProps{Swarm: view, ActiveTab: tab.Get(), OnSelectTab: tab.Set, OnInspectMember: inspect, OnClose: close})",
		Knobs:    declare,
		Render: func(p design.Palette, k *Knobs, d Dataset) {
			declare(k)
			tab, reversed, filter, zh := k.Enum("tab", "Tab", "overview", tabs...), k.Bool("reversed", "Newest First", false), k.Enum("filter", "Board Agent Filter", "all", "all", "coordinator", "story-purge", "agent-suite", "verifier-4"), k.Bool("zh", "Chinese UI", false)
			query, inspected := myui.NewSignal(""), myui.NewSignal("")
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
				myui.Dynamic(func() {
					chat.AgentTeamPanel(p, chat.AgentTeamPanelProps{
						Swarm: agentSwarmFixture(d), ActiveTab: tab.Get(), SelectedMember: inspected.Get(), AgentFilter: filter.Get(), BoardReversed: reversed.Get(), BoardQuerySig: query, Zh: zh.Get(),
						TranscriptSteps:   []chat.ChildStep{{StepIndex: 1, Kind: "assistant", Content: "Mounting Composer story", HasTokens: true, InputTokens: 1200, OutputTokens: 340}},
						OnSelectTab:       func(t string) { tab.Set(t) },
						OnClose:           func() {},
						OnInspectMember:   func(m chat.SwarmMemberView) { inspected.Set(m.Name) },
						OnToggleReverse:   func() { reversed.Set(!reversed.Peek()) },
						OnSelectAgentFilt: func(a string) { filter.Set(a) },
					})
				})
				myui.Text(func() string { return "inspected: " + inspected.Get() }).Style(design.FontMono(), style.FontSize(11))
			})
		},
	}
}

// stories07AgenticGallery showcases standalone canonical agentic cards and controls from
// gui/components/chat so they can be browsed, stressed, polished, and promoted into pages.
func stories07AgenticGallery() []StorySpec {
	now := time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC)
	return []StorySpec{
		{
			ID: "file-edit-card", Title: "File Edit Card", Group: GroupAgentic, Ring: 2,
			GoPath:   "gui/components/chat.FileEditCard",
			Status:   StatusReady,
			Summary:  "Proposed diff preview card with +/- counters, line gutter, and Accept / Reject / Open actions.",
			Keywords: []string{"文件修改", "diff", "file", "edit", "patch", "review"},
			Knobs: func(k *Knobs) {
				k.Enum("status", "Review Status", "pending", "pending", "accepted", "rejected")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				stSig := k.Enum("status", "Review Status", "pending", "pending", "accepted", "rejected")
				myui.Dynamic(func() {
					chat.FileEditCard(chat.FileEditCardProps{
						Path:    "pkg/pele/diag_sankey.go",
						Added:   14,
						Removed: 6,
						Status:  chat.FileEditStatus(stSig.Get()),
						Lines: []chat.DiffLine{
							{Kind: chat.DiffLineCtx, LineNo: 42, Text: "func (m *sankeyModel) HitGraph() ExtractedModelGraph {"},
							{Kind: chat.DiffLineDel, LineNo: 43, Text: "    return ExtractedModelGraph{}"},
							{Kind: chat.DiffLineAdd, LineNo: 43, Text: "    nodes := make(map[string]ModelNodeMeta, len(m.nodes))"},
							{Kind: chat.DiffLineAdd, LineNo: 44, Text: "    // " + FixtureTitle(d)},
						},
						OnAccept: func() { stSig.Set("accepted") },
						OnReject: func() { stSig.Set("rejected") },
						OnOpen:   func() {},
					}, p)
				})
			},
		},
		{
			ID: "stack-trace-card", Title: "Stack Trace Card", Group: GroupAgentic, Ring: 2,
			GoPath:   "gui/components/chat.StackTraceCard",
			Status:   StatusReady,
			Summary:  "Structured panic/error stack trace card with clickable app frames and dimmed runtime frames.",
			Keywords: []string{"堆栈", "报错", "stack", "trace", "panic", "error"},
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				chat.StackTraceCard(chat.StackTraceCardProps{
					Title:   "runtime error: index out of range",
					Message: FixtureTitle(d),
					Frames: []chat.StackFrame{
						{Func: "(*SessionCore).emitLocked", File: "pkg/oar/core/core.go", Line: 412, App: true},
						{Func: "(*Engine).phaseGenerate", File: "pkg/agent/core/engine_phases.go", Line: 118, App: true},
						{Func: "runtime.goexit", File: "runtime/asm_arm64.s", Line: 1222, App: false},
					},
					OnOpenFrame: func(chat.StackFrame) {},
				}, p)
			},
		},
		{
			ID: "commit-card", Title: "Commit Card", Group: GroupAgentic, Ring: 2,
			GoPath:   "gui/components/chat.CommitCard",
			Status:   StatusReady,
			Summary:  "Git commit summary card showing short SHA, subject, author metadata, and +/- diff statistics.",
			Keywords: []string{"提交", "git", "commit", "sha", "diff"},
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				chat.CommitCard(chat.CommitCardProps{
					SHA:       "57af7c69d1a2",
					Subject:   FixtureTitle(d),
					Body:      "Rewrites bloated Jison-ported diagrams onto idiomatic Go parsers with zero external regressions.",
					Author:    "Antigravity",
					Time:      now.Add(-14 * time.Minute),
					Now:       now,
					Files:     8,
					Added:     1540,
					Removed:   10155,
					OnOpen:    func() {},
					OnCopySHA: func() {},
				}, p)
			},
		},
		{
			ID: "inline-citation", Title: "Inline Citation", Group: GroupAgentic, Ring: 2,
			GoPath:   "gui/components/chat.InlineCitation",
			Status:   StatusReady,
			Summary:  "Compact numbered citation chip with interactive hover/click source preview card.",
			Keywords: []string{"引用", "脚注", "inline", "citation", "source"},
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				open := myui.NewSignal(false)
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					myui.Text("Verified against specification").Style(design.FontSans(), style.TextColor(p.Ink))
					chat.InlineCitation(chat.InlineCitationProps{
						Index: 1,
						Source: chat.WebSearchSource{
							Title:   FixtureTitle(d),
							Domain:  "go.dev",
							Snippet: "Generic slices and maps helpers eliminate boilerplate without reflection.",
							URL:     "https://go.dev",
						},
						Open:   open,
						OnOpen: func(chat.WebSearchSource) {},
					}, p)
				})
			},
		},
		{
			ID: "branch-and-feedback-bar", Title: "Branch Picker & Feedback Bar", Group: GroupAgentic, Ring: 2,
			GoPath:   "gui/components/chat.BranchPicker",
			Status:   StatusReady,
			Summary:  "Response branch pager (1 / 3) paired with message feedback controls (thumbs up/down, copy, retry).",
			Keywords: []string{"分支", "反馈", "branch", "picker", "feedback", "thumbs"},
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				idx := myui.NewSignal(2)
				sel := myui.NewSignal(chat.FeedbackNone)
				copied := myui.NewSignal(false)
				myui.Row().Style(style.Align(style.Center), style.Gap(12)).Children(func() {
					myui.Dynamic(func() {
						chat.BranchPicker(chat.BranchPickerProps{
							Index:  idx.Get(),
							Total:  3,
							OnPrev: func() { idx.Set(max(1, idx.Get()-1)) },
							OnNext: func() { idx.Set(min(3, idx.Get()+1)) },
						}, p)
					})
					chat.FeedbackBar(chat.FeedbackBarProps{
						Selected: sel,
						Copied:   copied,
						OnCopy:   func() { copied.Set(true) },
						OnRetry:  func() {},
					}, p)
				})
			},
		},
		{
			ID: "voice-conversation-bar", Title: "Voice Conversation Bar", Group: GroupAgentic, Ring: 2,
			GoPath:   "gui/components/chat.VoiceConversationBar",
			Status:   StatusReady,
			Summary:  "Live voice call strip with animated orb/waveform, streaming transcript caption, and mute/end controls.",
			Keywords: []string{"语音", "通话", "voice", "conversation", "bar", "waveform"},
			Knobs: func(k *Knobs) {
				k.Enum("state", "Voice State", "listening", "idle", "listening", "thinking", "speaking")
				k.Bool("muted", "Muted", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				stSig := k.Enum("state", "Voice State", "listening", "idle", "listening", "thinking", "speaking")
				muteSig := k.Bool("muted", "Muted", false)
				myui.Dynamic(func() {
					chat.VoiceConversationBar(chat.VoiceConversationBarProps{
						State:      chat.VoiceState(stSig.Get()),
						Muted:      muteSig.Get(),
						Transcript: FixtureTitle(d),
						OnMute:     func() { muteSig.Set(!muteSig.Get()) },
						OnEnd:      func() { stSig.Set("idle") },
					}, p)
				})
			},
		},
		{
			ID: "floating-pill-and-nav-row", Title: "Floating Pill & Nav Row", Group: GroupNavigation, Ring: 0,
			GoPath:   "gui/design.FloatingPill",
			Status:   StatusReady,
			Summary:  "Elevated floating toolbar pill container and sidebar navigation row with active highlight and count badge.",
			Keywords: []string{"浮动条", "导航行", "floating", "pill", "nav", "row"},
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				active := myui.NewSignal("inbox")
				myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					design.FloatingPill(p, func() {
						design.IconButton("search", "Search", false, p)
						design.IconButton("add", "Add", false, p)
						design.IconButton("settings", "Settings", false, p)
					})
					myui.Dynamic(func() {
						cur := active.Get()
						design.NavRow(design.NavRowProps{
							Text:     "Inbox",
							Icon:     "inbox",
							Trailing: func() { design.Tag("4", design.TagToneOk, p) },
							Active:   cur == "inbox",
							OnClick:  func() { active.Set("inbox") },
						}, p)
						design.NavRow(design.NavRowProps{
							Text:    FixtureTitle(d),
							Icon:    "issues",
							Active:  cur == "board",
							OnClick: func() { active.Set("board") },
						}, p)
					})
				})
			},
		},
		{
			ID: "board-triage-and-reopen", Title: "Board Triage, Look Menu & Reopen Banner", Group: GroupAgentic, Ring: 2,
			GoPath:   "gui/components/board.ReopenBanner",
			Status:   StatusReady,
			Summary:  "Board workflow controls: closed-issue ReopenBanner, backlog TodoTriageActions, and BoardLookMenu display popover.",
			Keywords: []string{"看板", "重开", "筛选", "board", "reopen", "triage", "look", "display"},
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				look := myui.NewSignalFunc(board.DefaultBoardLook(), func(_, _ board.BoardLook) bool { return false })
				myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					board.ReopenBanner(p, board.ReopenBannerProps{
						IssueTitle:      FixtureTitle(d),
						OnRequestReopen: func() {},
					})
					myui.Row().Style(style.Gap(10), style.Align(style.Center), style.Wrap(true)).Children(func() {
						board.TodoTriageActions(p, board.TodoTriageActionsProps{
							Backlog:     true,
							Startable:   true,
							OnMarkReady: func() {},
							OnOpenDraft: func() {},
						})
						myui.Dynamic(func() {
							board.BoardLookMenu(p, board.BoardLookMenuProps{
								Look:     look.Get(),
								OnChange: func(next board.BoardLook) { look.Set(next) },
							})
						})
					})
				})
			},
		},
	}
}
