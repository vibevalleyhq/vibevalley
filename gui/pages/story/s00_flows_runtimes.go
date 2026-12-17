package story

import (
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
)

func flowRuntimesLifecycleStory() StorySpec {
	return StorySpec{
		ID:       "flow-runtimes-lifecycle",
		Title:    "OAR 引擎生命周期与异构协同 · 全状态流",
		Group:    GroupFlows,
		Ring:     2,
		GoPath:   "gui/components/chat.RuntimeLifecycleCard",
		Status:   StatusReady,
		Summary:  "纯 Mock 铺开 OAR 引擎从「未安装 → 需升级 → 已就绪能力清单 → 上下文与进程归因 → 多引擎异构协同 Crew」的 5 态闭环。",
		Keywords: []string{"引擎", "运行时", "oar", "runtime", "lifecycle", "install", "upgrade", "crew", "inventory", "flow"},
		Flow: []FlowState{
			{
				ID:       "not-installed",
				Title:    "未安装引擎（一键安装引导）",
				Subtitle: "展示缺失二进制诊断与一键安装命令",
				Badge:    "未就绪",
				Tone:     design.TagToneBad,
				Width:    560,
				Transitions: []FlowTransition{
					{Trigger: "点击安装命令并探测", Target: "needs-upgrade"},
				},
				Render: func(p design.Palette, _ Dataset) {
					chat.RuntimeLifecycleCard(p, chat.RuntimeLifecycleCardProps{
						RuntimeID:        "codex",
						Installed:        false,
						SuggestedVersion: "0.98.0",
						InstallCommand:   "npm install -g @openai/codex",
						Zh:               true,
					})
				},
			},
			{
				ID:       "needs-upgrade",
				Title:    "版本过旧（建议升级）",
				Subtitle: "已安装但低于建议版本，提供一键升级提示",
				Badge:    "可升级",
				Tone:     design.TagToneWait,
				Width:    560,
				Transitions: []FlowTransition{
					{Trigger: "升级完成后重新探活", Target: "ready-inventory"},
				},
				Render: func(p design.Palette, _ Dataset) {
					chat.RuntimeLifecycleCard(p, chat.RuntimeLifecycleCardProps{
						RuntimeID:        "claude",
						Installed:        true,
						InstalledVersion: "1.0.12",
						SuggestedVersion: "1.0.28",
						MeetsSuggestion:  false,
						UpgradeCommand:   "claude update",
						Zh:               true,
					})
				},
			},
			{
				ID:       "ready-inventory",
				Title:    "就绪态 · 能力清单（Skills / MCP / Tools）",
				Subtitle: "展示已发现的技能、斜杠命令、MCP 服务与工具数",
				Badge:    "已就绪",
				Tone:     design.TagToneOk,
				Width:    560,
				Transitions: []FlowTransition{
					{Trigger: "开跑后查看上下文与进程开销", Target: "context-attribution", Kind: "system"},
					{Trigger: "派发给多引擎异构团队", Target: "heterogeneous-crew"},
				},
				Render: func(p design.Palette, _ Dataset) {
					enTrue, enFalse := true, false
					chat.RuntimeInventoryCard(p, chat.RuntimeInventoryCardProps{
						RuntimeID: "claude",
						Skills: chat.RuntimeInventoryCatalog{
							Status: "ok", View: "discovered",
							Items: []chat.RuntimeInventoryItem{
								{Name: "vv-arch", Scope: "project", Description: "架构收敛与深模块审查"},
								{Name: "mygo-maintenance", Scope: "project", Description: "MyGo 信号、生命周期与线程契约"},
								{Name: "kubai-icons", Scope: "user", Description: "统一线性功能图标与微动效规范"},
							},
						},
						Commands: chat.RuntimeInventoryCatalog{
							Status: "ok", View: "discovered",
							Items: []chat.RuntimeInventoryItem{
								{Name: "plan", Scope: "project", Description: "进入计划模式并先审方案"},
								{Name: "compact", Scope: "project", Description: "压缩历史上下文释放窗口"},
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
							Status: "ok", View: "mcp-only",
							Items: []chat.RuntimeInventoryItem{
								{Name: "oar_runtimes", Badge: "mcp:vibevalley-oar", Description: "探测本机编码引擎与版本基线", Enabled: &enTrue},
								{Name: "oar_run", Badge: "mcp:vibevalley-oar", Description: "派发单轮异构子智能体任务", Enabled: &enTrue},
							},
						},
						Zh: true,
					})
				},
			},
			{
				ID:       "context-attribution",
				Title:    "上下文构成与进程资源归因",
				Subtitle: "分项展示系统提示词、记忆、MCP、对话占比及 RSS 内存",
				Badge:    "运行观测",
				Tone:     design.TagToneInfo,
				Width:    560,
				Transitions: []FlowTransition{
					{Trigger: "协同多引擎分担任务", Target: "heterogeneous-crew"},
				},
				Render: func(p design.Palette, d Dataset) {
					chat.ContextBreakdownCard(p, chat.ContextBreakdownCardProps{
						ID:           "flow-ctx-attr",
						RuntimeID:    "claude",
						Model:        "claude-opus-4-6",
						UsedTokens:   131_000,
						WindowTokens: 200_000,
						RSSMB:        312.4,
						ProcessCount: 4,
						CanCompact:   true,
						Categories: []chat.ContextCategoryItem{
							{ID: "sys", Label: "系统提示词", Tokens: 12_400},
							{ID: "mem", Label: "长期记忆", Tokens: 8_600},
							{ID: "mcp", Label: "MCP 工具", Tokens: 18_000},
							{ID: "msg", Label: "历史对话", Tokens: 92_000},
						},
						AgentUsage: []chat.AgentUsageSlice{
							{AgentName: "coordinator", Runtime: "antigravity", InputTokens: 64_000, CachedTokens: 48_000, OutputTokens: 8_400, CostMicros: 92_000},
							{AgentName: FixtureShortName(d), Runtime: "codex", InputTokens: 28_000, CachedTokens: 16_000, OutputTokens: 3_900, CostMicros: 41_000},
						},
						Zh: true,
					})
				},
			},
			{
				ID:       "heterogeneous-crew",
				Title:    "多引擎异构协同（Subagent Crew）",
				Subtitle: "Antigravity 拆任务 → Codex 调视觉 → Kimi 润文案 → MiniMax 做验收",
				Badge:    "混编协同",
				Tone:     design.TagToneOk,
				Width:    560,
				Transitions: []FlowTransition{
					{Trigger: "回到能力清单检视", Target: "ready-inventory"},
				},
				Render: func(p design.Palette, d Dataset) {
					chat.SubagentCrewCard(p, chat.SubagentCrewCardProps{
						ID:            "flow-crew",
						MaxConcurrent: 4,
						Members: []chat.CrewMemberItem{
							{ID: "c1", Name: "planner", Role: "任务拆解", Runtime: "antigravity", Model: "gemini-3.1-pro", Attribution: "attributed", Status: "done", Depth: 1, Tokens: 28_400, DurationMs: 9_200, Summary: "输出结构化 OAR 编排任务单与验收基线。"},
							{ID: "c2", Name: "ui-builder", Role: FixtureShortName(d), Runtime: "codex", Model: "gpt-5.3-codex", Attribution: "nested", Status: "running", Depth: 2, Tokens: 46_100, DurationMs: 14_800, Summary: FixtureSubtitle(d)},
							{ID: "c3", Name: "copywriter", Role: "中文文案润色", Runtime: "kimi", Model: "kimi-k2.5", Attribution: "attributed", Status: "done", Depth: 1, Tokens: 19_200, DurationMs: 6_400, Summary: "统一中英微文案与空态引导口径。"},
							{ID: "c4", Name: "qa-probe", Role: "契约验收", Runtime: "minimax-code", Model: "MiniMax-M2.7", Attribution: "opaque", Status: "queued", Depth: 1},
						},
						Zh: true,
					})
				},
			},
		},
	}
}
