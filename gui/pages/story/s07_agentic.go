package story

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blocks"
	"vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func stories07Agentic() []StorySpec {
	return []StorySpec{
		{
			ID: "composer", Title: "Composer Chrome", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.BranchChip / AttachmentStrip", BoardUI: "https://www.boardui.com/components/composer",
			Status: StatusReady, Summary: "Agent prompt composer branch diff chip and attachment preview strip.",
			Keywords: []string{"输入框", "对话输入", "composer", "prompt", "branch"},
			Snippet:  "chat.BranchChip(p, \"feat/story\", 142, 18)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				branch := "feat/story-workbench"
				if d == DataWorstCase {
					branch = "feat/extremely-long-branch-name-with-issue-123456-and-unicode-测试"
				}
				myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					chat.BranchChip(p, branch, 142, 18)
					chat.AttachmentStrip(p, []chat.AttachmentView{
						{ID: "a1", Name: "architecture.png"},
						{ID: "a2", Name: "view.go"},
					}, "", nil, nil)
				})
			},
		},
		{
			ID: "assistant-message", Title: "Assistant Message", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.AssistantMessage", BoardUI: "https://www.boardui.com/components/multi-agent-chat",
			Status: StatusReady, Summary: "Borderless assistant Markdown turn with copy, share, and retry chrome.",
			Keywords: []string{"助手消息", "聊天", "assistant", "message", "chat"},
			Snippet:  "chat.AssistantMessage(p, chat.AssistantMessageProps{Text: md, Zh: true})",
			Knobs: func(k *Knobs) {
				k.Bool("streaming", "Streaming", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				streamSig := k.Bool("streaming", "Streaming", false)
				myui.Dynamic(func() {
					chat.AssistantMessage(p, chat.AssistantMessageProps{
						Seq:            1,
						Text:           FixtureMarkdown(d),
						TurnDurationMs: 2400,
						Streaming:      streamSig.Get(),
						CanRetry:       true,
						Zh:             true,
						RenderMarkdown: func(src string, _ bool) {
							myui.Text(src).Style(style.FontSize(12), style.TextColor(p.Ink), style.Wrap(true))
						},
					})
				})
			},
		},
		{
			ID: "task-list", Title: "Floating Task HUD", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.FloatingTaskHud", BoardUI: "https://www.boardui.com/components/task-list",
			Status: StatusReady, Summary: "Collapsible agent task radar showing todos, edited files, and telemetry.",
			Keywords: []string{"任务列表", "进度", "task", "todo", "hud"},
			Snippet:  "chat.FloatingTaskHud(p, chat.TaskHudProps{Open: true, Todos: todos})",
			Knobs: func(k *Knobs) {
				k.Bool("open", "Expanded Card", true)
				k.Bool("working", "Working Indicator", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				openSig := k.Bool("open", "Expanded Card", true)
				workSig := k.Bool("working", "Working Indicator", true)
				myui.Dynamic(func() {
					chat.FloatingTaskHud(p, chat.TaskHudProps{
						SessionID: "sess_demo",
						Open:      openSig.Get(),
						Working:   workSig.Get(),
						Zh:        true,
						Summary: chat.TaskHudSummary{
							HasContent:       true,
							HasActiveWork:    true,
							TodoDone:         2,
							TodoTotal:        3,
							TodoPct:          67,
							TodoActive:       true,
							RunningSubagents: 1,
							TotalSubagents:   1,
						},
						Todos: &chat.TodoChecklist{
							DoneCount:       1,
							InProgressCount: 1,
							TotalCount:      3,
							Steps: []chat.TodoItem{
								{Title: "Wire RouteStory in shell", Status: "done"},
								{Title: FixtureTitle(d), Status: "in_progress"},
								{Title: "Run ward guard & doctor", Status: "pending"},
							},
						},
						OnExpand:   func() { openSig.Set(true) },
						OnCollapse: func() { openSig.Set(false) },
					})
				})
			},
		},
		{
			ID: "tool-call", Title: "Tool Step & Compaction", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.ChildStepRow / CompactedMarker", BoardUI: "https://www.boardui.com/components/tool-call",
			Status: StatusReady, Summary: "Subagent tool transcript row and context compaction divider.",
			Keywords: []string{"工具调用", "步骤", "tool", "step", "compacted"},
			Snippet:  "chat.ChildStepRow(p, chat.ChildStep{StepIndex: 1, Kind: \"tool\", Content: \"go test ./...\"})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
					chat.ChildStepRow(p, chat.ChildStep{
						StepIndex:    1,
						Kind:         "tool",
						Content:      "go test -count=1 ./gui/pages/story/...",
						HasTokens:    true,
						InputTokens:  1240,
						OutputTokens: 380,
					})
					chat.ChildStepRow(p, chat.ChildStep{
						StepIndex: 2,
						Kind:      "error",
						Content:   FixtureSubtitle(d),
						Error:     "exit status 1",
					})
					chat.CompactedMarker(p, "Compacted 18 earlier turns (saved 42k tokens)")
				})
			},
		},
		{
			ID: "agent-limits-card", Title: "Context Telemetry", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.ContextTelemetryBanner / ContextPctPill", BoardUI: "https://www.boardui.com/components/agent-limits-card",
			Status: StatusConverge, Summary: "Context window saturation pill and expandable token/cost breakdown banner.",
			Keywords: []string{"上下文", "额度", "token", "telemetry", "limits"},
			Snippet:  "chat.ContextTelemetryBanner(p, tel, true, true, onCompact, onClose)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				pct := 64
				used := int64(128000)
				if d == DataWorstCase {
					pct = 98
					used = 196000
				}
				tel := chat.TelemetrySummary{
					Turns:          12,
					ContextUsed:    used,
					ContextWindow:  200000,
					ContextPct:     pct,
					CacheHitPct:    82,
					CachedRead:     94000,
					UncachedInput:  22000,
					Output:         12000,
					TotalCostMicro: 420000,
				}
				myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
					chat.ContextPctPill(p, tel, true, func() {})
					chat.ContextTelemetryBanner(p, tel, true, true, func() {})
				})
			},
		},
		{
			ID: "chat-error-banner", Title: "Chat Error & Empty State", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/chat.ErrorBanner / EmptyState", BoardUI: "https://www.boardui.com/components/notification",
			Status: StatusReady, Summary: "Rate-limit / runtime error banner with retry & settings actions.",
			Keywords: []string{"错误横幅", "重试", "error", "retry", "chat"},
			Snippet:  "chat.ErrorBanner(p, chat.ErrorBannerProps{Badge: \"429\", Summary: \"Rate limited\", CanRetry: true})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					chat.ErrorBanner(p, chat.ErrorBannerProps{
						Seq:           1,
						Badge:         "Rate Limit",
						Summary:       FixtureSubtitle(d),
						ShowSettings:  true,
						SettingsLabel: "Settings",
						CanRetry:      true,
						RetryLabel:    "Retry",
						Zh:            true,
					})
					chat.EmptyState(p, chat.EmptyStateProps{
						RepoName:     "vibevalley",
						Branch:       "main",
						RuntimeLabel: "Claude Opus",
						StarterCards: []chat.StarterCard{
							{Title: "Run checks", Prompt: "Run just check"},
							{Title: "Review diff", Prompt: "Review staged diff"},
						},
					})
				})
			},
		},
		{
			ID: "agent-progress", Title: "Trajectory Saturation", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/trajectory.ContextSaturationMeter / CompactResultBanner", BoardUI: "https://www.boardui.com/components/agent-progress",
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
								Used:       148000,
								Window:     200000,
								Pct:        74,
								HasContext: true,
							},
						})
						summaryText := "Preserved active task plan and latest diff context."
						trajectory.CompactResultBanner(p, trajectory.CompactResultBannerProps{
							Result: protocol.SessionCompactResult{
								Id:        "sess_demo",
								Compacted: true,
								Summary:   &summaryText,
							},
						})
					})
				})
			},
		},
		{
			ID: "project-board", Title: "Acceptance Table", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/board.AcceptanceTable / AcceptanceProgressMark", BoardUI: "https://www.boardui.com/components/project-board",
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
						Title:    "Story Acceptance",
						Rows:     rows,
						Progress: &prog,
					})
				})
			},
		},
		{
			ID: "connection-banner", Title: "Connection Banner", Group: GroupAgentic, Ring: 2,
			GoPath: "gui/components/blocks.ConnectionBanner", BoardUI: "https://www.boardui.com/components/announcement",
			Status: StatusReady, Summary: "Server bridge reconnection and offline warning banner.",
			Keywords: []string{"断线重连", "连接状态", "connection", "reconnect", "offline"},
			Snippet:  "blocks.ConnectionBanner(blocks.ConnectionReconnecting, \"Retrying in 3s\", onRetry, \"Retry\", p)",
			Knobs: func(k *Knobs) {
				k.Enum("state", "Banner State", "reconnecting", "reconnecting", "failed")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				stSig := k.Enum("state", "Banner State", "reconnecting", "reconnecting", "failed")
				myui.Dynamic(func() {
					st := blocks.ConnectionBannerConnecting
					if stSig.Get() == "failed" {
						st = blocks.ConnectionBannerFailed
					}
					blocks.ConnectionBanner(st, FixtureSubtitle(d), func() {}, "Reconnect", p)
				})
			},
		},
	}
}
