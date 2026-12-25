package story

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"time"
	"vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/gui/design"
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
			Snippet:  "chat.AgentLoading(chat.AgentLoadingProps{Mode: chat.ThinkingWave, Label: \"Streaming patch...\", Stage: \"Step 2/4\", Active: true}, p)",
			Knobs: func(k *Knobs) {
				k.Enum("mode", "Mode", "wave", "wave", "spin", "stars", "infinity", "timer")
				k.Bool("active", "Active Motion", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				modeSig := k.Enum("mode", "Mode", "wave", "wave", "spin", "stars", "infinity", "timer")
				actSig := k.Bool("active", "Active Motion", true)
				myui.Dynamic(func() {
					chat.AgentLoading(chat.AgentLoadingProps{
						Mode:       chat.ThinkingMode(modeSig.Get()),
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
					chat.AgentLoading(chat.AgentLoadingProps{Mode: chat.ThinkingWave, Label: "Wave reasoning", Active: true}, p)
				}},
				{Name: "Spin", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					chat.AgentLoading(chat.AgentLoadingProps{Mode: chat.ThinkingSpin, Label: "Spin reasoning", Active: true}, p)
				}},
				{Name: "Stars", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					chat.AgentLoading(chat.AgentLoadingProps{Mode: chat.ThinkingStars, Label: "Stars synthesis", Active: true}, p)
				}},
				{Name: "Timer", Render: func(p design.Palette, _ *Knobs, _ Dataset) {
					chat.AgentLoading(chat.AgentLoadingProps{Mode: chat.ThinkingTimer, Label: "Elapsed run", ElapsedSec: 42, Active: true}, p)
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
								DiffLines: []design.DiffLine{
									{Kind: design.DiffRemoved, OldLine: 224, Text: "\tchat.EmptyState(p, chat.EmptyStateProps{"},
									{Kind: design.DiffAdded, NewLine: 224, Text: "\tchat.WelcomePrompts(p, chat.WelcomePromptsProps{"},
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
				sources := []chat.WebSearchSource{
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
						OnOpenSource: func(chat.WebSearchSource) {},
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

func stories07AgenticMore() []StorySpec {
	return []StorySpec{
		// 14. AgentTaskList
		{
			ID: "agent-task-list", Title: "Agent Task List", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.AgentTaskList",
			Status: StatusReady, Summary: "Collapsible agent task checklist with vertical spine, pulsing p.Water active node, progress meter, active subagents, and edited-file chips.",
			Keywords: []string{"任务列表", "进度", "agent", "task", "list", "todo", "hud"},
			Snippet:  "chat.AgentTaskList(p, chat.AgentTaskListProps{Open: true, Working: true, Summary: sum, Todos: todos})",
			Knobs: func(k *Knobs) {
				k.Bool("open", "Expanded Card", true)
				k.Bool("working", "Working Indicator", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				openSig := k.Bool("open", "Expanded Card", true)
				workSig := k.Bool("working", "Working Indicator", true)
				myui.Dynamic(func() {
					chat.AgentTaskList(p, chat.AgentTaskListProps{
						SessionID: "sess_demo",
						Open:      openSig.Get(),
						Working:   workSig.Get(),
						Zh:        true,
						Summary: chat.TaskHudSummary{
							HasContent:       true,
							HasActiveWork:    true,
							TodoDone:         1,
							TodoTotal:        3,
							TodoPct:          33,
							TodoActive:       true,
							RunningSubagents: 1,
							TotalSubagents:   1,
						},
						Todos: &chat.TodoChecklist{
							DoneCount:       1,
							InProgressCount: 1,
							TotalCount:      3,
							Steps: []chat.TodoItem{
								{Title: "Merge 3 disjoint stage-1 commits", Status: "done"},
								{Title: FixtureTitle(d), Status: "in_progress"},
								{Title: "Run make check & live VDP acceptance", Status: "pending"},
							},
						},
						EditedFiles: []chat.HudEditedFileItem{
							{Path: "gui/pages/projects/chat_feed.go", Added: 9, Removed: 4},
						},
						OnExpand:   func() { openSig.Set(true) },
						OnCollapse: func() { openSig.Set(false) },
					})
				})
			},
		},
		// 15. PlanReviewCard
		{
			ID: "plan-review-card", Title: "Plan Review Card", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.PlanReviewCard",
			Status: StatusReady, Summary: "Pre-execution plan review card with markdown/spine steps, inline revision input, and Approve & Execute / Revise actions.",
			Keywords: []string{"计划审批", "方案", "plan", "review", "card", "approve", "revise"},
			Snippet:  "chat.PlanReviewCard(p, chat.PlanReviewCardProps{RequestID: \"plan-1\", Title: \"Implementation Plan\", Steps: steps, OnApprove: approve, OnRevise: revise})",
			Knobs: func(k *Knobs) {
				k.Bool("approved", "Approved", false)
				k.Bool("zh", "Chinese UI", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				appSig := k.Bool("approved", "Approved", false)
				zhSig := k.Bool("zh", "Chinese UI", false)
				revSig := myui.NewSignal("")
				last := myui.NewSignal("")
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						chat.PlanReviewCard(p, chat.PlanReviewCardProps{
							RequestID:   "plan-story-1",
							Title:       "Agentic UI Integration Plan",
							Summary:     FixtureTitle(d),
							Approved:    appSig.Get(),
							RevisionSig: revSig,
							Zh:          zhSig.Get(),
							Steps: []chat.PlanStep{
								{Title: "Wire canonical components into Chat UI", Detail: "Preserve all existing test labels", State: chat.AgentStepDone, Files: []string{"gui/pages/projects/chat_feed.go"}},
								{Title: "Register 25 Group 07 stories", Detail: FixtureSubtitle(d), State: chat.AgentStepRunning, Files: []string{"gui/pages/story/s07_agentic.go"}},
								{Title: "Verify make check & VDP screenshots", State: chat.AgentStepPending},
							},
							OnApprove: func() bool { appSig.Set(true); last.Set("plan approved"); return true },
							OnRevise:  func(rev string) bool { last.Set("plan revise: " + rev); return true },
						})
					})
					lastDecision(last)
				})
			},
		},
		// 16. ToolApprovalCard
		{
			ID: "tool-approval-card", Title: "Tool Approval Card", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.ToolApprovalCard",
			Status: StatusReady, Summary: "Risk-graded tool authorization card (Low/Medium/High) with danger-tinted border on high risk, monospace command block, and Y/A/N keycaps.",
			Keywords: []string{"工具授权", "权限审批", "tool", "approval", "permission", "risk", "card"},
			Snippet:  "chat.ToolApprovalCard(p, chat.ToolApprovalCardProps{RequestID: \"perm-1\", Tool: \"Bash\", Summary: cmd, Risk: chat.RiskHigh, OnRespond: respond})",
			Knobs: func(k *Knobs) {
				k.Enum("risk", "Risk Level", "medium", "low", "medium", "high")
				k.Bool("zh", "Chinese UI", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				riskSig := k.Enum("risk", "Risk Level", "medium", "low", "medium", "high")
				zhSig := k.Bool("zh", "Chinese UI", false)
				denySig := myui.NewSignal("")
				expanded := myui.NewSignal(false)
				last := myui.NewSignal("")
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						rk := chat.RiskLevel(riskSig.Get())
						cmd := "go test ./gui/components/chat/..."
						if rk == chat.RiskHigh {
							cmd = "rm -rf ./dist && git push --force origin main"
						} else if rk == chat.RiskLow {
							cmd = "git status --short"
						}
						if d == DataWorstCase {
							cmd = cmd + " # " + FixtureSubtitle(d)
						}
						chat.ToolApprovalCard(p, chat.ToolApprovalCardProps{
							RequestID:      "perm-story-1",
							Tool:           "Bash",
							Summary:        cmd,
							Input:          `{"command":"` + cmd + `"}`,
							Risk:           rk,
							DetailExpanded: expanded.Get(),
							DenyReasonSig:  denySig,
							Zh:             zhSig.Get(),
							OnToggleExpand: func() { expanded.Set(!expanded.Peek()) },
							OnCopyDetail:   func(string) { last.Set("copied detail") },
							OnRespond: func(dec chat.PermissionDecision, reason string) bool {
								last.Set(string(dec) + " " + reason)
								return true
							},
						})
					})
					lastDecision(last)
				})
			},
		},
		// 18. AgentWorkspace
		{
			ID: "agent-workspace", Title: "Agent Workspace", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.AgentWorkspace",
			Status: StatusReady, Summary: "Companion agent workspace frame with segmented Files/Changes/Terminal/Preview tabs, active path breadcrumb, and body slot.",
			Keywords: []string{"工作区", "右侧面板", "agent", "workspace", "companion", "files", "changes", "terminal"},
			Snippet:  "chat.AgentWorkspace(p, chat.AgentWorkspaceProps{ActiveTab: tab.Get(), ChangesCount: 4, ActivePath: path, OnSelectTab: tab.Set, Body: body})",
			Knobs: func(k *Knobs) {
				k.Enum("tab", "Active Tab", "files", "files", "changes", "terminal", "preview")
				k.Bool("collapsed", "Collapsed", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				tabSig := k.Enum("tab", "Active Tab", "files", "files", "changes", "terminal", "preview")
				colSig := k.Bool("collapsed", "Collapsed", false)
				myui.Dynamic(func() {
					active := chat.WorkspaceTab(tabSig.Get())
					path := "gui/pages/projects/chat_feed.go"
					if d == DataWorstCase {
						path = "internal/server/gateway/very_long_directory_name/" + FixtureShortName(d) + ".go"
					}
					chat.AgentWorkspace(p, chat.AgentWorkspaceProps{
						ActiveTab:    active,
						ChangesCount: 7,
						ActivePath:   path,
						Collapsed:    colSig.Get(),
						OnSelectTab:  func(next chat.WorkspaceTab) { tabSig.Set(string(next)) },
						OnToggle:     func() { colSig.Set(!colSig.Peek()) },
						Body: func() {
							myui.Box().Style(style.Padding(12)).Children(func() {
								design.Text("Active workspace tab: "+string(active)+" — "+FixtureSubtitle(d), design.RoleMuted, p)
							})
						},
					})
				})
			},
		},
		// 19. CommandRunCard
		{
			ID: "command-run-card", Title: "Command Run Card", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.CommandRunCard",
			Status: StatusReady, Summary: "Unified shell command + output execution card with Shiki bash highlighting, copy actions, and file-location chips.",
			Keywords: []string{"命令执行", "终端卡片", "command", "run", "card", "bash", "shell"},
			Snippet:  "chat.CommandRunCard(chat.CommandRunCardProps{Command: \"go test ./...\", Output: out, Cwd: \"/repo\"}, p)",
			Knobs: func(k *Knobs) {
				k.Bool("failed", "Failed", false)
				k.Bool("running", "Running", false)
				k.Bool("expanded", "Output Expanded", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				failSig := k.Bool("failed", "Failed", false)
				runSig := k.Bool("running", "Running", false)
				expSig := k.Bool("expanded", "Output Expanded", false)
				myui.Dynamic(func() {
					out := "ok  \tvibevalley.dev/vibevalley/gui/components/chat\t2.14s\nok  \tvibevalley.dev/vibevalley/gui/pages/story\t3.02s"
					if failSig.Get() {
						out = "--- FAIL: TestChatUI (0.12s)\n    gui/desktop/chatui_test.go:1067: element not clickable\nFAIL"
					} else if runSig.Get() {
						out = ""
					}
					cmd := "CGO_ENABLED=0 go test ./gui/components/chat/... ./gui/pages/story/..."
					if d == DataWorstCase {
						cmd = cmd + " # " + FixtureSubtitle(d)
					}
					chat.CommandRunCard(chat.CommandRunCardProps{
						Command:        cmd,
						Cwd:            "/Users/lucasay/vibevalley",
						Output:         out,
						Failed:         failSig.Get(),
						Running:        runSig.Get(),
						HasWorkspace:   true,
						OutputExpanded: expSig.Get(),
						OnCopyCommand:  func(string) {},
						OnCopyOutput:   func(string) {},
						OnToggleOutput: func() { expSig.Set(!expSig.Peek()) },
						OnOpenFile:     func(string) {},
					}, p)
				})
			},
		},
		// 20. TestResultCard
		{
			ID: "test-result-card", Title: "Test Result Card", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.TestResultCard",
			Status: StatusReady, Summary: "Structured test runner summary card (go test / pytest / vitest) with pass/fail/skip bar, failing test rows, and clickable stack frames.",
			Keywords: []string{"测试结果", "单测", "test", "result", "card", "pytest", "vitest", "go test"},
			Snippet:  "chat.TestResultCard(chat.TestResultCardProps{Framework: \"go test\", Passed: 42, Failed: 1, Failures: fails}, p)",
			Knobs: func(k *Knobs) {
				k.Bool("failed", "Has Failures", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				failSig := k.Bool("failed", "Has Failures", true)
				myui.Dynamic(func() {
					props := chat.TestResultCardProps{
						Framework:   "go test",
						Passed:      48,
						Skipped:     2,
						Duration:    2450 * time.Millisecond,
						OnOpenTest:  func(chat.FailedTest) {},
						OnOpenFrame: func(chat.StackFrame) {},
					}
					if failSig.Get() {
						props.Failed = 2
						props.Failures = []chat.FailedTest{
							{Name: "TestContextQuoteDismiss", Message: "expected quote bar to unmount after click", File: "gui/components/chat/chat_test.go:412"},
							{Name: FixtureShortName(d), Message: FixtureSubtitle(d), File: "gui/desktop/chatui_test.go:1870"},
						}
					}
					chat.TestResultCard(props, p)
				})
			},
		},
		// 21. CheckpointBar
		{
			ID: "checkpoint-bar", Title: "Checkpoint Bar", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.CheckpointBar",
			Status: StatusReady, Summary: "Horizontal timeline checkpoint or context-compaction divider with saved-tokens pill, timestamp, and hover-revealed Restore button.",
			Keywords: []string{"检查点", "压缩", "checkpoint", "bar", "compacted", "restore"},
			Snippet:  "chat.CheckpointBar(chat.CheckpointBarProps{Kind: chat.CheckpointBarCompacted, Summary: \"Saved 42k tokens\", OnRestore: restore}, p)",
			Knobs: func(k *Knobs) {
				k.Enum("kind", "Divider Kind", "checkpoint", "checkpoint", "compacted")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				kindSig := k.Enum("kind", "Divider Kind", "checkpoint", "checkpoint", "compacted")
				last := myui.NewSignal("")
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						kd := chat.CheckpointBarKind(kindSig.Get())
						sum := "18 earlier turns · saved 42k tokens"
						if d == DataWorstCase {
							sum = FixtureSubtitle(d)
						}
						chat.CheckpointBar(chat.CheckpointBarProps{
							Kind:      kd,
							Time:      "14:28",
							Summary:   sum,
							OnRestore: func(sc chat.CheckpointScope) { last.Set("restore: " + string(sc)) },
						}, p)
					})
					lastDecision(last)
				})
			},
		},
		// 23. SubagentTraceCard
		{
			ID: "subagent-trace-card", Title: "Subagent Trace Card", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.SubagentTraceCard",
			Status: StatusReady, Summary: "Expandable subagent execution trace card with role/ID header, status pulse, aggregated token badge, and vertical step timeline.",
			Keywords: []string{"子智能体", "执行轨迹", "subagent", "trace", "card", "transcript"},
			Snippet:  "chat.SubagentTraceCard(p, chat.SubagentTraceCardProps{ConversationID: \"sub-42\", Role: \"verifier\", Status: \"running\", Steps: steps})",
			Knobs: func(k *Knobs) {
				k.Enum("status", "Status", "running", "running", "done", "failed")
				k.Bool("zh", "Chinese UI", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				stSig := k.Enum("status", "Status", "running", "running", "done", "failed")
				zhSig := k.Bool("zh", "Chinese UI", false)
				expSig := myui.NewSignal(true)
				myui.Dynamic(func() {
					steps := []chat.ChildStep{
						{StepIndex: 1, Kind: "tool", Content: "go test ./gui/components/chat/...", HasTokens: true, InputTokens: 1240, OutputTokens: 380},
						{StepIndex: 2, Kind: "assistant", Content: FixtureSubtitle(d), HasTokens: true, InputTokens: 980, OutputTokens: 210},
					}
					if stSig.Get() == "failed" {
						steps = append(steps, chat.ChildStep{StepIndex: 3, Kind: "error", Content: "ward guard check", Error: "file exceeds 800 lines"})
					}
					chat.SubagentTraceCard(p, chat.SubagentTraceCardProps{
						ConversationID: "sub-42",
						Role:           "verifier",
						Status:         stSig.Get(),
						Model:          "Claude Sonnet 4.6",
						Steps:          steps,
						Expanded:       expSig,
						Zh:             zhSig.Get(),
						OnClose:        func() { expSig.Set(false) },
					})
				})
			},
		},
		// 24. ContextUsageBar
		{
			ID: "context-usage-bar", Title: "Context Usage Bar", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.ContextUsageBar",
			Status: StatusReady, Summary: "Segmented context-window usage meter, amber >=80% warning banner with /compact trigger, and compact top-bar percentage pill.",
			Keywords: []string{"上下文", "用量", "配额", "context", "usage", "bar", "tokens", "compact"},
			Snippet:  "chat.ContextUsageBar(p, chat.ContextUsageBarProps{Mode: chat.ContextUsageFull, Telemetry: tel, CanCompact: true, OnCompact: compact})",
			Knobs: func(k *Knobs) {
				k.Enum("mode", "Display Mode", "full", "full", "banner", "pill")
				k.Float("pct", "Fill (%)", 84, 10, 98, 6)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				modeSig := k.Enum("mode", "Display Mode", "full", "full", "banner", "pill")
				pctSig := k.Float("pct", "Fill (%)", 84, 10, 98, 6)
				last := myui.NewSignal("")
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						pct := int(pctSig.Get())
						used := int64(pct) * 2000
						chat.ContextUsageBar(p, chat.ContextUsageBarProps{
							Mode: chat.ContextUsageMode(modeSig.Get()),
							Telemetry: chat.TelemetrySummary{
								ContextUsed:   used,
								ContextWindow: 200_000,
								ContextPct:    pct,
								CacheHitPct:   64,
								CachedRead:    used * 6 / 10,
								UncachedInput: used * 3 / 10,
								Output:        used / 10,
							},
							Quotas: []chat.AgentQuota{
								{Label: "5h window", Ratio: 0.42, ValueLabel: "42%", ResetLabel: "Resets in 2h"},
							},
							CanCompact: true,
							Zh:         d == DataWorstCase,
							OnCompact:  func() { last.Set("triggered /compact") },
							OnToggle:   func() { last.Set("toggled telemetry") },
						})
					})
					lastDecision(last)
				})
			},
		},
		// 25. RunStatusAlert
		{
			ID: "run-status-alert", Title: "Run Status Alert", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.RunStatusAlert",
			Status: StatusReady, Summary: "Categorized runtime alert banner (rate limit with countdown, quota, network, model error) with collapsible raw detail, Settings, and Retry.",
			Keywords: []string{"运行错误", "限流", "重试", "run", "status", "alert", "error", "429", "quota"},
			Snippet:  "chat.RunStatusAlert(p, chat.RunStatusAlertProps{Seq: 1, Kind: chat.ErrorRateLimit, Summary: msg, RetryAfterSec: 12, CanRetry: true})",
			Knobs: func(k *Knobs) {
				k.Enum("kind", "Error Kind", "rate_limit", "rate_limit", "quota", "network", "model", "unknown")
				k.Bool("zh", "Chinese UI", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				kindSig := k.Enum("kind", "Error Kind", "rate_limit", "rate_limit", "quota", "network", "model", "unknown")
				zhSig := k.Bool("zh", "Chinese UI", false)
				last := myui.NewSignal("")
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						kd := chat.ErrorKind(kindSig.Get())
						retrySec := 0
						if kd == chat.ErrorRateLimit {
							retrySec = 15
						}
						chat.RunStatusAlert(p, chat.RunStatusAlertProps{
							Seq:            1,
							Kind:           kd,
							Summary:        FixtureSubtitle(d),
							Detail:         "POST /v1/messages returned HTTP 429: requests per minute limit exceeded (org_demo).",
							RetryAfterSec:  retrySec,
							ShowSettings:   true,
							CanRetry:       true,
							Zh:             zhSig.Get(),
							OnOpenSettings: func() { last.Set("open settings") },
							OnRetry:        func() { last.Set("retry turn") },
							OnDismiss:      func() { last.Set("dismissed") },
						})
					})
					lastDecision(last)
				})
			},
		},
		// Non-chat Group 07 stories preserved below
		{
			ID: "agent-progress", Title: "Trajectory Saturation", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/trajectory.ContextSaturationMeter / CompactResultBanner",
			Status: StatusConverge, Summary: "Trajectory context fill meter and compaction result summary banner.",
			Keywords: []string{"轨迹", "饱和度", "trajectory", "saturation", "progress"},
			Snippet:  "trajectory.ContextSaturationMeter(p, trajectory.ContextSaturationMeterProps{Saturation: sat})",
			Knobs: func(k *Knobs) {
				k.Bool("compact", "Compact Mode", false)
			},
			Render: func(p design.Palette, k *Knobs, _ Dataset) {
				cmpSig := k.Bool("compact", "Compact Mode", false)
				myui.Dynamic(func() {
					cmp := cmpSig.Get()
					myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
						trajectory.ContextSaturationMeter(p, trajectory.ContextSaturationMeterProps{
							Compact: cmp,
							Saturation: trajectory.ContextSaturation{
								Used: 148000, Window: 200000, Pct: 74, HasContext: true,
							},
						})
						summaryText := "Preserved active task plan and latest diff context."
						trajectory.CompactResultBanner(p, trajectory.CompactResultBannerProps{
							Result: protocol.SessionCompactResult{Id: "sess_demo", Compacted: true, Summary: &summaryText},
						})
					})
				})
			},
		},
		{
			ID: "project-board", Title: "Acceptance Table", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/board.AcceptanceTable / AcceptanceProgressMark",
			Status: StatusReady, Summary: "Interactive issue acceptance checklist with pass/fail/NA progress bar.",
			Keywords: []string{"验收", "看板", "board", "acceptance", "checklist"},
			Snippet:  "board.AcceptanceTable(p, board.AcceptanceTableProps{Title: \"Acceptance\", Rows: rows})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				rows := []board.AcceptanceRow{
					{ID: "ac1", Title: "RouteStory mounted below Teammates", Result: protocol.AcceptanceResultPass},
					{ID: "ac2", Title: FixtureTitle(d), Result: protocol.AcceptanceResultPending},
					{ID: "ac3", Title: "Zero Untracked and StaticEffects in CI", Result: protocol.AcceptanceResultPass},
				}
				prog := board.ComputeAcceptanceProgress(rows)
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
					board.AcceptanceProgressMark(p, prog)
					board.AcceptanceTable(p, board.AcceptanceTableProps{
						Title: "Story Acceptance", Rows: rows, Progress: &prog,
					})
				})
			},
		},
		{
			ID: "connection-banner", Title: "Connection Banner", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/rich.ConnectionBanner",
			Status: StatusReady, Summary: "Server bridge reconnection and offline warning banner.",
			Keywords: []string{"断线重连", "连接状态", "connection", "reconnect", "offline"},
			Snippet:  "rich.ConnectionBanner(rich.ConnectionReconnecting, \"Retrying in 3s\", onRetry, \"Retry\", p)",
			Knobs: func(k *Knobs) {
				k.Enum("state", "Banner State", "reconnecting", "reconnecting", "failed")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				stSig := k.Enum("state", "Banner State", "reconnecting", "reconnecting", "failed")
				myui.Dynamic(func() {
					st := rich.ConnectionBannerConnecting
					if stSig.Get() == "failed" {
						st = rich.ConnectionBannerFailed
					}
					rich.ConnectionBanner(st, FixtureSubtitle(d), func() {}, "Reconnect", p)
				})
			},
		},
	}
}
