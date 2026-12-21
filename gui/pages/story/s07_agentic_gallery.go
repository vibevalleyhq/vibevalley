package story

import (
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
)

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
						{Func: "(*Engine).phaseGenerate", File: "pkg/agent/engine_phases.go", Line: 118, App: true},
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
