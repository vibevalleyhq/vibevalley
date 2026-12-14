package story

import (
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
)

// stories07AgenticGallery showcases all standalone agentic cards and controls from
// gui/components/chat so they can be browsed, stressed, polished, and promoted into pages.
func stories07AgenticGallery() []StorySpec {
	now := time.Date(2026, 12, 15, 10, 30, 0, 0, time.UTC)
	return []StorySpec{
		{
			ID: "file-edit-card", Title: "File Edit Card", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/chat.FileEditCard",
			Status:  StatusReady,
			Summary: "Proposed diff preview card with +/- counters, line gutter, and Accept / Reject / Open actions.",
			Keywords: []string{"文件修改", "diff", "file", "edit", "patch", "review"},
			Knobs: func(k *Knobs) {
				k.Enum("status", "Review Status", "pending", "pending", "accepted", "rejected")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				stSig := k.Enum("status", "Review Status", "pending", "pending", "accepted", "rejected")
				myui.Dynamic(func() {
					chat.FileEditCard(chat.FileEditCardProps{
						Path:   "pkg/pele/diag_sankey.go",
						Added:  14,
						Removed: 6,
						Status: chat.FileEditStatus(stSig.Get()),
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
			ID: "terminal-card", Title: "Terminal Card", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/chat.TerminalCard",
			Status:  StatusReady,
			Summary: "Live command execution card with cwd, stdout/stderr highlighting, exit code, and Stop / Copy controls.",
			Keywords: []string{"终端", "命令", "terminal", "shell", "command", "stdout"},
			Knobs: func(k *Knobs) {
				k.Bool("running", "Running", false)
				k.Bool("failed", "Non-Zero Exit", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				runSig := k.Bool("running", "Running", false)
				failSig := k.Bool("failed", "Non-Zero Exit", false)
				myui.Dynamic(func() {
					code := 0
					if failSig.Get() {
						code = 1
					}
					chat.TerminalCard(chat.TerminalCardProps{
						Command:  "go test ./pkg/pele/... ./pkg/chart/...",
						Cwd:      "/Users/dev/vibevalley",
						Running:  runSig.Get(),
						ExitCode: code,
						Duration: 1240 * time.Millisecond,
						Lines: []chat.TerminalLine{
							{Text: "ok  \tvibevalley.dev/vibevalley/pkg/pele\t0.941s"},
							{Text: "ok  \tvibevalley.dev/vibevalley/pkg/chart\t0.812s"},
							{Text: FixtureTitle(d), Stderr: failSig.Get()},
						},
						OnStop: func() { runSig.Set(false) },
						OnCopy: func() {},
					}, p)
				})
			},
		},
		{
			ID: "stack-trace-card", Title: "Stack Trace Card", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/chat.StackTraceCard",
			Status:  StatusReady,
			Summary: "Structured panic/error stack trace card with clickable app frames and dimmed runtime frames.",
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
			GoPath:  "gui/components/chat.CommitCard",
			Status:  StatusReady,
			Summary: "Git commit summary card showing short SHA, subject, author metadata, and +/- diff statistics.",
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
			ID: "agent-task-stream", Title: "Agent Task Stream", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/chat.AgentTaskStream",
			Status:  StatusReady,
			Summary: "Collapsible vertical task spine displaying step lifecycle states, touched files, and per-step duration.",
			Keywords: []string{"任务流", "步骤", "task", "stream", "spine", "steps"},
			Knobs: func(k *Knobs) {
				k.Bool("collapsed", "Collapsed", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				colSig := k.Bool("collapsed", "Collapsed", false)
				myui.Dynamic(func() {
					chat.AgentTaskStream(chat.AgentTaskStreamProps{
						Title:     "Codebase Simplification",
						Collapsed: colSig.Get(),
						Steps: []chat.TaskStep{
							{Title: "Audit diagram parsers", DoneTitle: "Audited 26 diagram parsers", State: chat.AgentStepDone, Duration: 3 * time.Second},
							{Title: FixtureTitle(d), State: chat.AgentStepRunning, Files: []string{"pkg/pele/diag_sankey.go", "pkg/chart/spec.go"}},
							{Title: "Run full make check & build", State: chat.AgentStepPending},
						},
						OnToggle: func() { colSig.Set(!colSig.Get()) },
					}, p)
				})
			},
		},
		{
			ID: "questionnaire", Title: "Questionnaire Wizard", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/chat.Questionnaire",
			Status:  StatusReady,
			Summary: "Interactive single- or multi-step agent clarification card with selectable options and skip/submit actions.",
			Keywords: []string{"问卷", "提问", "questionnaire", "wizard", "options", "prompt"},
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				sel := myui.NewSignal("opt-a")
				chat.Questionnaire(chat.QuestionnaireProps{
					Title:  "Architecture Preference",
					Prompt: FixtureTitle(d),
					Options: []chat.QuestionOption{
						{ID: "opt-a", Label: "Systematize & keep in Story", Desc: "Unify card chrome and expose every component for visual review."},
						{ID: "opt-b", Label: "Minimal core only", Desc: "Keep only actively mounted views."},
					},
					Selected: sel,
					OnSubmit: func(string) {},
					OnSkip:   func() {},
				}, p)
			},
		},
		{
			ID: "web-search-trail", Title: "Web Search Trail", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/chat.WebSearchTrail",
			Status:  StatusReady,
			Summary: "Research search-query trail with live shimmering state and clickable source domain pills.",
			Keywords: []string{"搜索", "引用", "web", "search", "trail", "sources"},
			Knobs: func(k *Knobs) {
				k.Bool("searching", "Searching", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				sSig := k.Bool("searching", "Searching", false)
				myui.Dynamic(func() {
					chat.WebSearchTrail(chat.WebSearchTrailProps{
						Query:     FixtureTitle(d),
						Searching: sSig.Get(),
						Sources: []chat.WebSearchSource{
							{Title: "Go 1.26 Release Notes", Domain: "go.dev", URL: "https://go.dev/doc/go1.26"},
							{Title: "JSON Canvas Spec 1.0", Domain: "jsoncanvas.org", URL: "https://jsoncanvas.org/spec/1.0/"},
						},
						OnOpen: func(chat.WebSearchSource) {},
					}, p)
				})
			},
		},
		{
			ID: "inline-citation", Title: "Inline Citation", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/chat.InlineCitation",
			Status:  StatusReady,
			Summary: "Compact numbered citation chip with interactive hover/click source preview card.",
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
			ID: "reasoning-block", Title: "Reasoning Block", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/chat.ReasoningBlock",
			Status:  StatusReady,
			Summary: "Collapsible chain-of-thought block that shimmers open while streaming and folds to elapsed duration.",
			Keywords: []string{"思考", "推理", "reasoning", "thinking", "thought"},
			Knobs: func(k *Knobs) {
				k.Bool("streaming", "Streaming", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				stSig := k.Bool("streaming", "Streaming", false)
				exp := myui.NewSignal(true)
				myui.Dynamic(func() {
					chat.ReasoningBlock(chat.ReasoningBlockProps{
						ID:        "story-reasoning",
						Streaming: stSig.Get(),
						Duration:  6400 * time.Millisecond,
						Text:      FixtureTitle(d) + "\nChecking package boundaries and confirming zero wire changes.",
						Expanded:  exp,
					}, p)
				})
			},
		},
		{
			ID: "agent-limits-card", Title: "Agent Limits Card", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/chat.AgentLimitsCard",
			Status:  StatusReady,
			Summary: "Context-window breakdown bar and rolling quota meters (5h / weekly) for agent sessions.",
			Keywords: []string{"配额", "上下文", "limits", "quota", "context", "usage"},
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				exp := myui.NewSignal("")
				chat.AgentLimitsCard(chat.AgentLimitsProps{
					Title:        "Session Usage & Quotas",
					PlanLabel:    "Pro",
					ContextTitle: "Context Window",
					ContextLimit: 200000,
					Expanded:     exp,
					ContextSegments: []chat.AgentContextSegment{
						{ID: "sys", Label: "System", Tokens: 14000},
						{ID: "tools", Label: "Tools", Tokens: 28000},
						{ID: "hist", Label: "Messages", Tokens: 64000},
					},
					Quotas: []chat.AgentQuota{
						{Label: "5-hour window", Ratio: 0.42, ValueLabel: "42%", ResetLabel: "Resets in 2h", Tone: design.TagToneOk},
						{Label: "Weekly cap", Ratio: 0.68, ValueLabel: "68%", ResetLabel: "Resets Mon", Tone: design.TagToneWarn},
					},
				}, p)
			},
		},
		{
			ID: "plan-approval-card", Title: "Plan Approval Card", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/chat.PlanApprovalCard",
			Status:  StatusReady,
			Summary: "Compact pre-execution plan checklist card with Approve & Execute / Revise buttons.",
			Keywords: []string{"计划", "审批", "plan", "approval", "checklist"},
			Knobs: func(k *Knobs) {
				k.Bool("approved", "Approved", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				appSig := k.Bool("approved", "Approved", false)
				myui.Dynamic(func() {
					chat.PlanApprovalCard(chat.PlanApprovalCardProps{
						Title:    "Refactor Plan",
						Approved: appSig.Get(),
						Steps: []chat.PlanStep{
							{Title: "Extract shared chrome primitives", State: chat.AgentStepDone, Files: []string{"agent_suite_kit.go"}},
							{Title: FixtureTitle(d), State: chat.AgentStepPending, Files: []string{"s07_agentic_gallery.go"}},
						},
						OnApprove: func() { appSig.Set(true) },
						OnRevise:  func() {},
					}, p)
				})
			},
		},
		{
			ID: "confirmation-card", Title: "Confirmation Card", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/chat.ConfirmationCard",
			Status:  StatusReady,
			Summary: "Risk-aware tool confirmation card (Low / Medium / High) with command preview and Allow / Always / Deny actions.",
			Keywords: []string{"确认", "权限", "confirmation", "risk", "permission"},
			Knobs: func(k *Knobs) {
				k.Enum("risk", "Risk Level", "high", "low", "medium", "high")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				rSig := k.Enum("risk", "Risk Level", "high", "low", "medium", "high")
				myui.Dynamic(func() {
					chat.ConfirmationCard(chat.ConfirmationCardProps{
						Title:       "Run Workspace Command",
						Description: FixtureTitle(d),
						Command:     "git push origin refactor/simplify-wave4",
						Risk:        chat.RiskLevel(rSig.Get()),
						Reason:      "Modifies remote branch state",
						OnAllowOnce: func() {},
						OnAlways:    func() {},
						OnDeny:      func() {},
					}, p)
				})
			},
		},
		{
			ID: "checkpoint-marker", Title: "Checkpoint Marker", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/chat.CheckpointMarker",
			Status:  StatusReady,
			Summary: "Inline timeline checkpoint divider with quick restore actions for code, chat, or both.",
			Keywords: []string{"检查点", "回滚", "checkpoint", "marker", "restore"},
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				chat.CheckpointMarker(chat.CheckpointMarkerProps{
					Title:     FixtureTitle(d),
					Time:      "14:20",
					OnRestore: func(chat.CheckpointScope) {},
				}, p)
			},
		},
		{
			ID: "branch-and-feedback-bar", Title: "Branch Picker & Feedback Bar", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/chat.BranchPicker",
			Status:  StatusReady,
			Summary: "Response branch pager (1 / 3) paired with message feedback controls (thumbs up/down, copy, retry).",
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
			ID: "composer-panel", Title: "Composer Panel", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/chat.ComposerPanel",
			Status:  StatusReady,
			Summary: "Full-featured agent prompt composer panel with attachments, context pills, permission mode, model picker, and effort dots.",
			Keywords: []string{"输入框", "编辑器", "composer", "panel", "attachments", "pills"},
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				draft := myui.NewSignal(FixtureTitle(d))
				effort := myui.NewSignal(3)
				myui.Dynamic(func() {
					chat.ComposerPanel(chat.ComposerPanelProps{
						Draft:       draft,
						Placeholder: "Ask VibeValley to refactor or explain...",
						Model:       "claude-opus-4-6",
						Engine:      "Claude Code",
						Effort:      effort.Get(),
						OnEffort:    func(n int) { effort.Set(n) },
						OnSend:      func() {},
					}, p)
				})
			},
		},
		{
			ID: "voice-conversation-bar", Title: "Voice Conversation Bar", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/chat.VoiceConversationBar",
			Status:  StatusReady,
			Summary: "Live voice call strip with animated orb/waveform, streaming transcript caption, and mute/end controls.",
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
			GoPath:  "gui/design.FloatingPill",
			Status:  StatusReady,
			Summary: "Elevated floating toolbar pill container and sidebar navigation row with active highlight and count badge.",
			Keywords: []string{"浮动条", "导航行", "floating", "pill", "nav", "row"},
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				active := myui.NewSignal("inbox")
				myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					design.FloatingPill(p, func() {
						design.IconButton("search", "Search", false, p)
						design.IconButton("plus", "Add", false, p)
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
							Icon:    "board",
							Active:  cur == "board",
							OnClick: func() { active.Set("board") },
						}, p)
					})
				})
			},
		},
		{
			ID: "board-triage-and-reopen", Title: "Board Triage, Look Menu & Reopen Banner", Group: GroupAgentic, Ring: 2,
			GoPath:  "gui/components/board.ReopenBanner",
			Status:  StatusReady,
			Summary: "Board workflow controls: closed-issue ReopenBanner, backlog TodoTriageActions, and BoardLookMenu display popover.",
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
