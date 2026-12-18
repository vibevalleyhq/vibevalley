package story

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blocks"
	"vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// stories07OarComponents registers interactive Group 07 stories for the newly ported OAR
// user-question, failure-recovery, context-attribution, heterogeneous crew, lifecycle, and inventory cards.
func stories07OarComponents() []StorySpec {
	return []StorySpec{
		// 1. UserQuestionCard (OAR multi-question + secret redaction)
		{
			ID: "oar-user-question-card", Title: "OAR User Question Card", Group: GroupAgentic, Ring: 2,
			GoPath:   "gui/components/chat.UserQuestionCard",
			Status:   StatusReady,
			Summary:  "OAR `userQuestions: \"host\"` multi-step question prompt supporting 1..N stepped questions, single/multi-select 1-9 keycaps, allowOther input, and `secret: true` stream-redacted password fields.",
			Keywords: []string{"提问", "多题", "脱敏", "密钥", "oar", "user", "question", "secret", "redacted", "host"},
			Snippet:  "chat.UserQuestionCard(p, chat.UserQuestionCardProps{RequestID: \"q-1\", Questions: items, OnSubmitAnswers: answer, OnDecline: decline})",
			Knobs: func(k *Knobs) {
				k.Bool("multi_step", "Multi-Question (3 Steps)", true)
				k.Bool("zh", "Chinese UI", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				multiSig := k.Bool("multi_step", "Multi-Question (3 Steps)", true)
				zhSig := k.Bool("zh", "Chinese UI", true)
				stepSig := myui.NewSignal(0)
				revealSig := myui.NewSignal(false)
				last := myui.NewSignal("")

				type qMode struct {
					multi bool
					zh    bool
				}
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.DynamicOn(func() qMode {
						return qMode{multi: multiSig.Get(), zh: zhSig.Get()}
					}, func(m qMode) {
						questions := []chat.PromptQuestionItem{
							{
								ID:       "deploy_env",
								Header:   "Environment",
								Question: FixtureTitle(d),
								Options: []chat.PromptOption{
									{ID: "staging", Label: "Staging Cluster", Description: "Canary rollout with automatic rollback"},
									{ID: "prod", Label: "Production", Description: "Direct traffic cutover", Warning: "Requires valid API token in Step 3"},
								},
							},
						}
						if m.multi {
							questions = append(questions,
								chat.PromptQuestionItem{
									ID:          "gates",
									Header:      "Checks",
									Question:    "Which verification suites should run before promotion?",
									MultiSelect: true,
									AllowOther:  true,
									Options: []chat.PromptOption{
										{ID: "lint", Label: "make lint (mygo vet + ward all --strict)"},
										{ID: "race", Label: "go test -race ./pkg/oar/..."},
									},
								},
								chat.PromptQuestionItem{
									ID:         "deploy_token",
									Header:     "API Token",
									Question:   "Provide the ephemeral deploy token (auto-redacted as [REDACTED] in session logs):",
									AllowOther: true,
									Secret:     true,
								},
							)
						}
						chat.UserQuestionCard(p, chat.UserQuestionCardProps{
							RequestID:       "oar-q-demo",
							Questions:       questions,
							StepSig:         stepSig,
							RevealSecretSig: revealSig,
							Zh:              m.zh,
							OnSubmitAnswers: func(ans map[string]chat.PromptItemAnswer) bool {
								tokenState := ans["deploy_token"].Text
								if tokenState != "" {
									tokenState = "[REDACTED]"
								}
								last.Set(fmt.Sprintf("answered env=%v gates=%v token=%s", ans["deploy_env"].Selected, ans["gates"].Selected, tokenState))
								return true
							},
							OnDecline: func() bool {
								last.Set("declined user question")
								return true
							},
						})
					})
					lastDecision(last)
				})
			},
		},
		// 2. FailureRecoveryBanner
		{
			ID: "oar-failure-recovery-banner", Title: "OAR Failure Recovery Banner", Group: GroupAgentic, Ring: 2,
			GoPath:   "gui/components/chat.FailureRecoveryBanner",
			Status:   StatusReady,
			Summary:  "Structured OAR `FailureDetail` + `FailureAdvice` recovery banner classifying rate limits, context overflow, auth expiry, and quota exhaustion into one-click actions.",
			Keywords: []string{"故障恢复", "限流", "上下文溢出", "认证", "oar", "failure", "recovery", "advice", "rate_limit", "compact"},
			Snippet:  "chat.FailureRecoveryBanner(p, chat.FailureRecoveryBannerProps{Class: \"context_length\", Reason: errText, AdviceAction: \"compact_or_recycle\", OnPrimaryAction: recover})",
			Knobs: func(k *Knobs) {
				k.Enum("class", "Failure Class", "rate_limit", "rate_limit", "context_length", "auth", "quota", "model_unavailable", "overloaded")
				k.Bool("zh", "Chinese UI", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				clsSig := k.Enum("class", "Failure Class", "rate_limit", "rate_limit", "context_length", "auth", "quota", "model_unavailable", "overloaded")
				zhSig := k.Bool("zh", "Chinese UI", true)
				last := myui.NewSignal("")
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						cls := clsSig.Get()
						props := chat.FailureRecoveryBannerProps{
							ID:              "story",
							Class:           cls,
							Reason:          FixtureSubtitle(d),
							Zh:              zhSig.Get(),
							Retryable:       true,
							OnPrimaryAction: func(act string) { last.Set("advice action: " + act) },
							OnSecondaryRetry: func() {
								last.Set("manual retry")
							},
							OnDismiss: func() { last.Set("dismissed") },
						}
						switch cls {
						case "rate_limit":
							props.HTTPStatus = 429
							props.RateLimitType = "5h_window"
							props.RetryAfterSec = 18
							props.AdviceAction = "retry_backoff"
						case "context_length":
							props.HTTPStatus = 413
							props.AdviceAction = "compact_or_recycle"
						case "auth":
							props.HTTPStatus = 401
							props.Credential = "oauth_token"
							props.AdviceAction = "reauthenticate"
							props.Retryable = false
						case "quota":
							props.RateLimitType = "weekly_window"
							props.ResetsAt = "Resets Mon 00:00 UTC"
							props.AdviceAction = "switch_runtime"
							props.Retryable = false
						case "model_unavailable":
							props.HTTPStatus = 404
							props.AdviceAction = "switch_model"
							props.Retryable = false
						default:
							props.HTTPStatus = 529
							props.AdviceAction = "retry_backoff"
						}
						chat.FailureRecoveryBanner(p, props)
					})
					lastDecision(last)
				})
			},
		},
		// 3. ContextBreakdownCard
		{
			ID: "oar-context-breakdown-card", Title: "OAR Context & Attribution Card", Group: GroupAgentic, Ring: 2,
			GoPath:   "gui/components/chat.ContextBreakdownCard",
			Status:   StatusReady,
			Summary:  "OAR `ReadContextBreakdown` stacked bar with itemized prompt/memory/skills/MCP slices, per-agent `SessionUsage` attribution, and live `SessionResources` RSS/process tree metrics.",
			Keywords: []string{"上下文构成", "归因", "内存", "进程树", "oar", "context", "breakdown", "attribution", "rss"},
			Snippet:  "chat.ContextBreakdownCard(p, chat.ContextBreakdownCardProps{RuntimeID: \"claude\", WindowTokens: 200000, Categories: cats, AgentUsage: agents, RSSMB: 312.4, ProcessCount: 4})",
			Knobs: func(k *Knobs) {
				k.Bool("agents", "Show Per-Agent Attribution", true)
				k.Bool("zh", "Chinese UI", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				agSig := k.Bool("agents", "Show Per-Agent Attribution", true)
				zhSig := k.Bool("zh", "Chinese UI", true)
				last := myui.NewSignal("")
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						var agents []chat.AgentUsageSlice
						if agSig.Get() {
							agents = []chat.AgentUsageSlice{
								{AgentName: "coordinator", Runtime: "antigravity", InputTokens: 64_000, CachedTokens: 48_000, OutputTokens: 6_200, CostMicros: 92_000},
								{AgentName: FixtureShortName(d), Runtime: "codex", InputTokens: 52_000, CachedTokens: 31_000, OutputTokens: 8_400, CostMicros: 74_000},
								{AgentName: "visual-tuner", Runtime: "minimax-code", InputTokens: 21_000, OutputTokens: 3_100, CostMicros: 18_000},
								{Unattributed: true, InputTokens: 4_800, OutputTokens: 900},
							}
						}
						chat.ContextBreakdownCard(p, chat.ContextBreakdownCardProps{
							ID:           "story",
							RuntimeID:    "claude",
							Model:        "claude-opus-4-6",
							UsedTokens:   154_000,
							WindowTokens: 200_000,
							Categories: []chat.ContextCategoryItem{
								{ID: "sys", Label: "System prompt", Tokens: 12_400},
								{ID: "mem", Label: "Memory files", Tokens: 8_600},
								{ID: "skills", Label: "Skills", Tokens: 11_000},
								{ID: "mcp", Label: "MCP tools", Tokens: 18_000},
								{ID: "msg", Label: "Messages", Tokens: 88_000},
								{ID: "buf", Label: "Autocompact buffer", Tokens: 16_000},
							},
							AgentUsage:   agents,
							RSSMB:        318.4,
							ProcessCount: 5,
							CanCompact:   true,
							Zh:           zhSig.Get(),
							OnCompact:    func() { last.Set("triggered /compact") },
						})
					})
					lastDecision(last)
				})
			},
		},
		// 4. SubagentCrewCard
		{
			ID: "oar-subagent-crew-card", Title: "OAR Subagent Crew Card", Group: GroupAgentic, Ring: 2,
			GoPath:   "gui/components/chat.SubagentCrewCard",
			Status:   StatusReady,
			Summary:  "Heterogeneous OAR `Crew` & `SessionGraph` roster displaying multi-runtime subagents, `AttributionTier` badges (`nested` / `attributed` / `opaque`), collapsible reports, and Steer/Stop controls.",
			Keywords: []string{"异构编排", "子智能体", "编队", "归因层级", "oar", "crew", "subagent", "heterogeneous", "steer"},
			Snippet:  "chat.SubagentCrewCard(p, chat.SubagentCrewCardProps{MaxConcurrent: 4, Members: crew, OnSteer: steer, OnStop: stop})",
			Knobs: func(k *Knobs) {
				k.Bool("zh", "Chinese UI", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				zhSig := k.Bool("zh", "Chinese UI", true)
				expSig := myui.NewSignal("sub-codex")
				last := myui.NewSignal("")
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						chat.SubagentCrewCard(p, chat.SubagentCrewCardProps{
							ID:            "story",
							MaxConcurrent: 4,
							ExpandedSig:   expSig,
							Zh:            zhSig.Get(),
							Members: []chat.CrewMemberItem{
								{
									ID: "sub-agy", Name: "planner", Role: "Task Decomposition",
									Runtime: "antigravity", Model: "gemini-3.1-pro", Attribution: "attributed",
									Status: "done", Depth: 1, Tokens: 28_400, DurationMs: 9_200,
									Summary: "Produced typed OAR workflow specification and verification rubric.",
								},
								{
									ID: "sub-codex", Name: "ui-builder", Role: FixtureShortName(d),
									Runtime: "codex", Model: "gpt-5.3-codex", Attribution: "nested",
									Status: "running", Depth: 2, Tokens: 46_100, DurationMs: 14_800,
									Summary: FixtureSubtitle(d),
								},
								{
									ID: "sub-kimi", Name: "copywriter", Role: "KAP Copy Polish",
									Runtime: "kimi", Model: "kimi-k2.5", Attribution: "attributed",
									Status: "running", Depth: 1, Tokens: 19_200,
									Summary: "Refining bilingual microcopy and empty-state guidance over KAP WebSocket.",
								},
								{
									ID: "sub-mcode", Name: "qa-probe", Role: "MiniMax Contract Verifier",
									Runtime: "minimax-code", Model: "MiniMax-M2.7", Attribution: "opaque",
									Status: "queued", Depth: 1,
								},
							},
							OnInspect: func(id string) { last.Set("inspect " + id) },
							OnSteer:   func(id string) { last.Set("steer " + id) },
							OnStop:    func(id string) { last.Set("stop " + id) },
						})
					})
					lastDecision(last)
				})
			},
		},
		// 5. RuntimeLifecycleCard
		{
			ID: "oar-runtime-lifecycle-card", Title: "OAR Runtime Lifecycle Card", Group: GroupAgentic, Ring: 2,
			GoPath:   "gui/components/chat.RuntimeLifecycleCard",
			Status:   StatusReady,
			Summary:  "Official OAR `PlanRuntimeInstall` command card with `CheckSuggestedVersion` floor badge (`kimi >= 2.7.3`, `opencode >= 2.3.0`) and headless OAuth device-code / paste-code flow.",
			Keywords: []string{"安装计划", "版本基线", "无头登录", "设备码", "oar", "runtime", "lifecycle", "install", "login", "oauth"},
			Snippet:  "chat.RuntimeLifecycleCard(p, chat.RuntimeLifecycleCardProps{RuntimeID: \"kimi\", Installed: true, SuggestedVersion: \"2.7.3\", MeetsSuggestion: true, UpgradeCommand: \"kimi upgrade -y\"})",
			Knobs: func(k *Knobs) {
				k.Enum("state", "Lifecycle State", "upgrade_suggested", "missing", "upgrade_suggested", "healthy", "headless_login")
				k.Bool("zh", "Chinese UI", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				stSig := k.Enum("state", "Lifecycle State", "upgrade_suggested", "missing", "upgrade_suggested", "healthy", "headless_login")
				zhSig := k.Bool("zh", "Chinese UI", true)
				pasteSig := myui.NewSignal("")
				last := myui.NewSignal("")

				type lcMode struct {
					state string
					zh    bool
				}
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.DynamicOn(func() lcMode {
						return lcMode{state: stSig.Get(), zh: zhSig.Get()}
					}, func(m lcMode) {
						props := chat.RuntimeLifecycleCardProps{
							RuntimeID:        "kimi",
							RuntimeLabel:     "Kimi Code",
							SuggestedVersion: "2.7.3",
							VersionReason:    "KAP WebSocket multi-agent attribution, steering, and stopTask",
							InstallKind:      "plan",
							InstallCommand:   "curl -fsSL https://code.kimi.com/kimi-code/install.sh | bash",
							InstallSource:    "https://github.com/MoonshotAI/kimi-code#install",
							UpgradeCommand:   "kimi upgrade -y",
							PasteCodeSig:     pasteSig,
							Zh:               m.zh,
							OnCopyCommand:    func(cmd string) { last.Set("copied: " + cmd) },
							OnOpenSource:     func(u string) { last.Set("open docs: " + u) },
							OnOpenLoginURL:   func(u string) { last.Set("open oauth: " + u) },
							OnCopyDeviceCode: func(c string) { last.Set("copied code: " + c) },
							OnSubmitAuthCode: func(c string) { last.Set("submitted auth code: " + c) },
						}
						switch m.state {
						case "missing":
							props.Installed = false
						case "upgrade_suggested":
							props.Installed = true
							props.InstalledVersion = "2.5.0"
							props.BinaryPath = "/Users/dev/.kimi-code/bin/kimi"
							props.UpgradeSuggested = true
							props.AuthStatus = "authenticated"
						case "headless_login":
							props.RuntimeID = "codex"
							props.RuntimeLabel = "Codex"
							props.Installed = true
							props.InstalledVersion = "0.152.0"
							props.SuggestedVersion = "0.149.0"
							props.MeetsSuggestion = true
							props.UpgradeCommand = "codex update"
							props.AuthStatus = "pending_login"
							props.DeviceCode = "ABCD-8429"
							props.LoginURL = "https://auth.openai.com/codex/device"
							props.ShowPasteCode = true
						default:
							props.RuntimeID = "opencode"
							props.RuntimeLabel = "OpenCode"
							props.Installed = true
							props.InstalledVersion = "2.3.4"
							props.SuggestedVersion = "2.3.0"
							props.MeetsSuggestion = true
							props.VersionReason = FixtureSubtitle(d)
							props.UpgradeCommand = "opencode upgrade"
							props.AuthStatus = "authenticated"
						}
						chat.RuntimeLifecycleCard(p, props)
					})
					lastDecision(last)
				})
			},
		},
		// 6. RuntimeInventoryCard
		{
			ID: "oar-runtime-inventory-card", Title: "OAR Runtime Inventory Card", Group: GroupAgentic, Ring: 2,
			GoPath:   "gui/components/chat.RuntimeInventoryCard",
			Status:   StatusReady,
			Summary:  "Four-tab zero-turn native runtime inventory explorer (`Skills` · `Commands` · `MCP` · `Tools`) with `View` completeness pill (`discovered` / `full` / `mcp-only`) and project/user scope tags.",
			Keywords: []string{"资产目录", "技能", "斜杠命令", "工具发现", "oar", "inventory", "skills", "commands", "mcp", "tools"},
			Snippet:  "chat.RuntimeInventoryCard(p, chat.RuntimeInventoryCardProps{RuntimeID: \"claude\", Skills: sk, Commands: cmd, MCP: mcp, Tools: tools})",
			Knobs: func(k *Knobs) {
				k.Bool("partial", "Partial Read Warning", false)
				k.Bool("zh", "Chinese UI", true)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				partSig := k.Bool("partial", "Partial Read Warning", false)
				zhSig := k.Bool("zh", "Chinese UI", true)
				tabSig := myui.NewSignal("skills")
				last := myui.NewSignal("")
				enTrue, enFalse := true, false
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					myui.Dynamic(func() {
						partial := partSig.Get()
						chat.RuntimeInventoryCard(p, chat.RuntimeInventoryCardProps{
							RuntimeID:    "claude",
							ActiveTabSig: tabSig,
							Zh:           zhSig.Get(),
							Skills: chat.RuntimeInventoryCatalog{
								Status: "ok", View: "discovered", Partial: partial,
								Items: []chat.RuntimeInventoryItem{
									{Name: "mygo-maintenance", Scope: "project", Description: "MyGo signal, lifetime, threading, and testing rules"},
									{Name: "vv-arch", Scope: "project", Description: FixtureSubtitle(d)},
									{Name: "emil-design-eng", Scope: "user", Description: "UI polish, tactile states, and restrained transitions"},
								},
							},
							Commands: chat.RuntimeInventoryCatalog{
								Status: "ok", View: "discovered",
								Items: []chat.RuntimeInventoryItem{
									{Name: "review", Badge: "[branch]", Scope: "project", Description: "Review staged diff against AGENTS.md red lines"},
									{Name: "sharpen", Scope: "user", Description: "Deepen problem boundaries before execution"},
								},
							},
							MCP: chat.RuntimeInventoryCatalog{
								Status: "ok", View: "discovered",
								Items: []chat.RuntimeInventoryItem{
									{Name: "vibevalley-oar", Badge: "stdio", Scope: "project", Enabled: &enTrue},
									{Name: "linear-tracker", Badge: "http", Scope: "user", Enabled: &enFalse},
								},
							},
							Tools: chat.RuntimeInventoryCatalog{
								Status: "ok", View: "mcp-only", Partial: partial,
								Items: []chat.RuntimeInventoryItem{
									{Name: "oar_runtimes", Badge: "mcp:vibevalley-oar", Description: "List local coding runtimes, version floors, and capabilities", Enabled: &enTrue},
									{Name: "oar_run", Badge: "mcp:vibevalley-oar", Description: "Execute a single-turn heterogeneous subagent task", Enabled: &enTrue},
								},
							},
							OnRefresh: func() { last.Set("refresh inventory") },
							OnSelectItem: func(tab string, it chat.RuntimeInventoryItem) {
								last.Set("selected " + tab + ": " + it.Name)
							},
						})
					})
					lastDecision(last)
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
						switch rk {
						case chat.RiskHigh:
							cmd = "rm -rf ./dist && git push --force origin main"
						case chat.RiskLow:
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
			GoPath: "gui/components/blocks.ConnectionBanner",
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
