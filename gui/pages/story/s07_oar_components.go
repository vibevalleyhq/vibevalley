package story

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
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
