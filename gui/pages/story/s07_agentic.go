package story

import (
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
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
