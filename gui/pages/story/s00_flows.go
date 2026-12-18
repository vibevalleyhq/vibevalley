package story

import (
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
)

// stories00Flows registers Figma-style multi-artboard State Flow Boards under Group 00.
// Every artboard is rendered purely from mock Props with zero backend/store dependencies
// so every UI state and its user/system transitions can be scanned and tuned at a glance.
func stories00Flows() []StorySpec {
	return []StorySpec{
		flowMachinePickerStory(),
		flowComposerStory(),
		flowChatFeedStory(),
		flowApprovalsStory(),
		flowRuntimesLifecycleStory(),
	}
}

func mockMachineOptions(d Dataset, multi bool) []chat.MachineOption {
	local := chat.MachineOption{
		ID:       "local",
		Name:     "本机 (MacBook Pro)",
		Platform: "darwin/arm64",
		Online:   true,
		Local:    true,
		Runtimes: 6,
	}
	if !multi {
		return []chat.MachineOption{local}
	}
	remoteName := "Mac Studio M4"
	offlineName := "GPU Box 4090"
	if d == DataWorstCase {
		remoteName = "prod-build-runner-tokyo-ultra-long-hostname-01"
		offlineName = "legacy-gpu-worker-offline-maintenance-node-99"
	}
	return []chat.MachineOption{
		local,
		{ID: "mac-studio", Name: remoteName, Platform: "darwin/arm64", Online: true, Runtimes: 4},
		{ID: "gpu-4090", Name: offlineName, Platform: "linux/amd64", Online: false, Runtimes: 2},
	}
}

func flowMachinePickerStory() StorySpec {
	return StorySpec{
		ID:       "flow-machine-picker",
		Title:    "执行机器选择 · 全状态流",
		Group:    GroupFlows,
		Ring:     2,
		GoPath:   "gui/components/chat.MachinePickerMenu",
		Status:   StatusReady,
		Summary:  "一屏检视「Select Local / Remote Machine」从默认本机、首次接入指引、多机在线/离线选择到远端断连回退的全部 5 个状态与流转。",
		Keywords: []string{"机器", "本机", "远端", "machine", "local", "remote", "picker", "select", "flow", "叙事"},
		Render: func(p design.Palette, _ *Knobs, d Dataset) {
			activeID := myui.NewSignal("local")
			copied := myui.NewSignal(false)
			machines := mockMachineOptions(d, true)
			myui.Column().Style(style.Gap(10)).Children(func() {
				myui.Dynamic(func() {
					cur := activeID.Get()
					lbl := "本机"
					for _, m := range machines {
						if m.ID == cur {
							lbl = m.Name
							break
						}
					}
					chat.MachineChip(p, chat.MachineChipProps{
						ActiveMachineID:    cur,
						ActiveMachineLabel: lbl,
						Machines:           machines,
						Open:               true,
						Zh:                 true,
					})
					chat.MachinePickerMenu(p, chat.MachinePickerMenuProps{
						ActiveMachineID: cur,
						Machines:        machines,
						CopiedHint:      copied.Get(),
						Zh:              true,
						OnSelect:        func(id string) { activeID.Set(id) },
						OnCopyCommand:   func(string) { copied.Set(true) },
					})
				})
			})
		},
		Flow: []FlowState{
			{
				ID:       "local-chip",
				Title:    "本机默认触发胶囊",
				Subtitle: "常态轻量化展示，支持宽/窄工具栏自适应",
				Badge:    "默认态",
				Tone:     design.TagToneNeutral,
				Width:    330,
				Transitions: []FlowTransition{
					{Trigger: "点击机器胶囊", Target: "single-local"},
					{Trigger: "已有多台主机时点击", Target: "multi-hosts"},
				},
				Render: func(p design.Palette, d Dataset) {
					ms := mockMachineOptions(d, false)
					myui.Column().Style(style.Gap(10)).Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
							design.Text("常规", design.RoleCaption, p, style.TextColor(p.Faint))
							chat.MachineChip(p, chat.MachineChipProps{ActiveMachineID: "local", ActiveMachineLabel: "本机", Machines: ms, Zh: true})
						})
						myui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
							design.Text("窄屏", design.RoleCaption, p, style.TextColor(p.Faint))
							chat.MachineChip(p, chat.MachineChipProps{ActiveMachineID: "local", ActiveMachineLabel: "本机", Machines: ms, Compact: true, Zh: true})
						})
					})
				},
			},
			{
				ID:       "single-local",
				Title:    "仅本机展开 + 接入指引",
				Subtitle: "无远端机时展示可一键复制的接入命令",
				Badge:    "引导态",
				Tone:     design.TagToneInfo,
				Width:    330,
				Transitions: []FlowTransition{
					{Trigger: "远端执行 machine up 上线", Target: "multi-hosts", Kind: "system"},
					{Trigger: "点击外部收起", Target: "local-chip"},
				},
				Render: func(p design.Palette, d Dataset) {
					chat.MachinePickerMenu(p, chat.MachinePickerMenuProps{
						ActiveMachineID: "local",
						Machines:        mockMachineOptions(d, false),
						Zh:              true,
						OnCopyCommand:   func(string) {},
					})
				},
			},
			{
				ID:       "multi-hosts",
				Title:    "多机在线 / 离线选择列表",
				Subtitle: "在线远端机可点选，离线主机自动置灰禁用",
				Badge:    "交互态",
				Tone:     design.TagToneInfo,
				Width:    330,
				Transitions: []FlowTransition{
					{Trigger: "点选 Mac Studio", Target: "remote-active"},
					{Trigger: "点击离线主机（禁用拦截）", Target: "multi-hosts", Kind: "error"},
				},
				Render: func(p design.Palette, d Dataset) {
					chat.MachinePickerMenu(p, chat.MachinePickerMenuProps{
						ActiveMachineID: "local",
						Machines:        mockMachineOptions(d, true),
						Zh:              true,
						OnSelect:        func(string) {},
					})
				},
			},
			{
				ID:       "remote-active",
				Title:    "远端执行机已激活",
				Subtitle: "胶囊着强调色区分本机，避免误操作本地目录",
				Badge:    "远端态",
				Tone:     design.TagToneOk,
				Width:    330,
				Transitions: []FlowTransition{
					{Trigger: "远端心跳失联", Target: "remote-offline", Kind: "error"},
					{Trigger: "切回本机", Target: "local-chip"},
				},
				Render: func(p design.Palette, d Dataset) {
					ms := mockMachineOptions(d, true)
					myui.Column().Style(style.Gap(10)).Children(func() {
						chat.MachineChip(p, chat.MachineChipProps{
							ActiveMachineID:    "mac-studio",
							ActiveMachineLabel: ms[1].Name,
							Machines:           ms,
							Zh:                 true,
						})
						chat.MachinePickerMenu(p, chat.MachinePickerMenuProps{
							ActiveMachineID: "mac-studio",
							Machines:        ms,
							Zh:              true,
							OnSelect:        func(string) {},
						})
					})
				},
			},
			{
				ID:       "remote-offline",
				Title:    "远端主机掉线告警态",
				Subtitle: "已选远端机离线时胶囊转告警红，提醒切回本机",
				Badge:    "异常态",
				Tone:     design.TagToneBad,
				Width:    330,
				Transitions: []FlowTransition{
					{Trigger: "打开菜单切回本机", Target: "multi-hosts"},
				},
				Render: func(p design.Palette, d Dataset) {
					ms := mockMachineOptions(d, true)
					chat.MachineChip(p, chat.MachineChipProps{
						ActiveMachineID:    "gpu-4090",
						ActiveMachineLabel: ms[2].Name,
						Machines:           ms,
						Zh:                 true,
					})
				},
			},
		},
	}
}

func renderMockComposerState(p design.Palette, d Dataset, draftText string, mut func(*chat.ComposerSnapshot)) {
	draft := myui.NewSignal(draftText)
	focused := myui.NewSignal(false)
	machines := mockMachineOptions(d, true)
	snap := chat.ComposerSnapshot{
		SessionID:          "story-flow",
		RuntimeDisplayName: "Claude Code",
		ModelTriggerLabel:  "Claude Sonnet 4.6",
		ActiveAgentID:      "worker-claude",
		ActiveRuntime:      "claude",
		ActiveModel:        "claude-sonnet-4-6",
		ActiveEffort:       "high",
		PermissionMode:     "bypass",
		ActiveMachineID:    "local",
		ActiveMachineLabel: "本机",
		Machines:           machines,
		EffortLevels:       []string{"low", "medium", "high"},
		Branch:             "refactor/story-flows",
		BranchAdded:        184,
		BranchRemoved:      26,
		Telemetry: chat.TelemetrySummary{
			Turns: 4, ContextUsed: 64000, ContextWindow: 200000, ContextPct: 32, CacheHitPct: 78,
		},
		Zh: true,
	}
	if mut != nil {
		mut(&snap)
	}
	chat.PromptInput(p, chat.PromptInputProps{
		DraftSig:        draft,
		FocusedSig:      focused,
		ReadSnapshot:    func() chat.ComposerSnapshot { return snap },
		PeekSnapshot:    func() chat.ComposerSnapshot { return snap },
		OnSelectMachine: func(string) {},
		OnTriggerQueued: func(int) {},
		OnEditQueued:    func(int) {},
		OnRemoveQueued:  func(int) {},
		OnSubmit:        func() {},
		OnStop:          func() {},
	})
}

func flowComposerStory() StorySpec {
	return StorySpec{
		ID:       "flow-composer",
		Title:    "Composer 输入框 · 全状态叙事流",
		Group:    GroupFlows,
		Ring:     2,
		GoPath:   "gui/components/chat.PromptInput",
		Status:   StatusReady,
		Summary:  "纯 Mock 铺开 Composer 的 5 个关键状态：默认空态、富草稿（引用+远端机+附件）、运行排队中、审批卡挂载与限流故障恢复。",
		Keywords: []string{"输入框", "composer", "prompt", "queue", "streaming", "quote", "flow", "叙事"},
		Flow: []FlowState{
			{
				ID:       "idle",
				Title:    "默认就绪空态",
				Subtitle: "等待输入，底部展示模型、推理强度、权限与机器胶囊",
				Badge:    "默认态",
				Tone:     design.TagToneNeutral,
				Width:    620,
				Transitions: []FlowTransition{
					{Trigger: "引用消息 / 切换远端机", Target: "rich-draft"},
					{Trigger: "切到 Plan 规划模式", Target: "plan-mode"},
				},
				Render: func(p design.Palette, d Dataset) {
					renderMockComposerState(p, d, "", nil)
				},
			},
			{
				ID:       "rich-draft",
				Title:    "富草稿（上下文引用 + 附件 + 远端机）",
				Subtitle: "带引用条、本地图片附件与远端执行机高亮标识",
				Badge:    "编辑态",
				Tone:     design.TagToneInfo,
				Width:    620,
				Transitions: []FlowTransition{
					{Trigger: "按下 ⌘↵ 发送任务", Target: "streaming-queue"},
				},
				Render: func(p design.Palette, d Dataset) {
					txt := "请基于这张截图把 Teammates 详情页改成两栏勾选布局"
					if d == DataWorstCase {
						txt = FixtureTitle(d) + "\n" + FixtureSubtitle(d)
					}
					renderMockComposerState(p, d, txt, func(s *chat.ComposerSnapshot) {
						s.QuoteText = "StateFeed delivers 6 immutable slices directly to desktop views."
						s.QuoteSource = "Assistant · #4"
						s.ActiveMachineID = "mac-studio"
						s.ActiveMachineLabel = "Mac Studio M4"
						s.Attachments = []chat.AttachmentView{
							{ID: "att-1", Name: "teammates-layout.png"},
							{ID: "att-2", Name: "view.go"},
						}
					})
				},
			},
			{
				ID:       "streaming-queue",
				Title:    "运行中 + 排队后续指令",
				Subtitle: "发送键切换为停止键，后续输入自动进入排队列表",
				Badge:    "运行态",
				Tone:     design.TagToneOk,
				Width:    620,
				Transitions: []FlowTransition{
					{Trigger: "工具触发权限拦截", Target: "prompt-dock", Kind: "system"},
					{Trigger: "触发上下文溢出 / 429", Target: "failure-recovery", Kind: "error"},
				},
				Render: func(p design.Palette, d Dataset) {
					renderMockComposerState(p, d, "顺便把单测也跑一遍", func(s *chat.ComposerSnapshot) {
						s.Working = true
						s.QueuedPrompts = []chat.QueuedPrompt{
							{ID: "q-1", Text: "补齐 ward all --strict 检查"},
							{ID: "q-2", Text: FixtureShortName(d), Paused: true},
						}
					})
				},
			},
			{
				ID:       "prompt-dock",
				Title:    "挂载待审批卡片",
				Subtitle: "PromptDock 吸附在输入框上方，快捷键 Y/A/N 响应",
				Badge:    "审批态",
				Tone:     design.TagToneWait,
				Width:    620,
				Transitions: []FlowTransition{
					{Trigger: "按 Y 允许继续执行", Target: "streaming-queue"},
				},
				Render: func(p design.Palette, d Dataset) {
					myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
						chat.ToolApprovalCard(p, chat.ToolApprovalCardProps{
							RequestID: "flow-perm",
							Runtime:   "claude",
							Tool:      "run_command",
							Summary:   "go test ./gui/pages/story/...",
							Input:     `{"CommandLine":"CGO_ENABLED=0 go test ./gui/pages/story/..."}`,
							Risk:      chat.RiskMedium,
							Zh:        true,
						})
						renderMockComposerState(p, d, "", func(s *chat.ComposerSnapshot) {
							s.Working = true
						})
					})
				},
			},
			{
				ID:       "failure-recovery",
				Title:    "故障恢复横幅挂载",
				Subtitle: "上下文超限或限流时，给出结构化一键恢复按钮",
				Badge:    "异常态",
				Tone:     design.TagToneBad,
				Width:    620,
				Transitions: []FlowTransition{
					{Trigger: "点击一键压缩重试", Target: "streaming-queue"},
					{Trigger: "忽略并回到空态", Target: "idle"},
				},
				Render: func(p design.Palette, d Dataset) {
					myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
						chat.FailureRecoveryBanner(p, chat.FailureRecoveryBannerProps{
							ID:           "flow-ctx",
							Class:        "context_length",
							HTTPStatus:   413,
							Reason:       FixtureSubtitle(d),
							AdviceAction: "compact_or_recycle",
							Retryable:    true,
							Zh:           true,
						})
						renderMockComposerState(p, d, "", nil)
					})
				},
			},
			{
				ID:       "plan-mode",
				Title:    "Plan 规划模式激活",
				Subtitle: "执行前先输出方案等待批准，不直接改文件",
				Badge:    "规划态",
				Tone:     design.TagToneInfo,
				Width:    620,
				Transitions: []FlowTransition{
					{Trigger: "发送后生成方案审批卡", Target: "prompt-dock"},
					{Trigger: "切换回自动执行", Target: "idle"},
				},
				Render: func(p design.Palette, d Dataset) {
					renderMockComposerState(p, d, "先梳理一下 Storyboard 的状态模型设计", func(s *chat.ComposerSnapshot) {
						s.PermissionMode = "plan"
					})
				},
			},
		},
	}
}

func flowChatFeedStory() StorySpec {
	ok := true
	failed := false
	return StorySpec{
		ID:       "flow-chat-feed",
		Title:    "Chat UI 对话与工具链 · 全状态流",
		Group:    GroupFlows,
		Ring:     2,
		GoPath:   "gui/components/chat.ToolUseBar",
		Status:   StatusReady,
		Summary:  "一眼扫完 Chat UI 全生命周期：空对话欢迎页 → 思考与计划 → 全部工具调用前置图标矩阵（Plan/Read/Image/Search/Folder/Edit/Run/Web/Subagent/MCP）→ 异常拒绝 → 最终回复与后续建议。",
		Keywords: []string{"聊天", "对话", "工具", "tool", "call", "read", "plan", "chat", "spine", "flow", "叙事"},
		Flow: []FlowState{
			{
				ID:       "welcome",
				Title:    "空对话欢迎页",
				Subtitle: "展示仓库分支、当前模型与 2 列快捷起手卡片",
				Badge:    "空态",
				Tone:     design.TagToneNeutral,
				Width:    620,
				Transitions: []FlowTransition{
					{Trigger: "点击快捷卡 / 发送首条消息", Target: "thinking-plan"},
				},
				Render: func(p design.Palette, d Dataset) {
					chat.WelcomePrompts(p, chat.WelcomePromptsProps{
						RepoName:     "vibevalley",
						Branch:       "refactor/story-flows",
						RuntimeLabel: "Claude Sonnet 4.6",
						StarterCards: []chat.StarterCard{
							{Title: "审查当前 Diff", Prompt: "Review staged diff", Icon: "diff"},
							{Title: FixtureShortName(d), Prompt: FixtureSubtitle(d), Icon: "terminal"},
						},
					})
				},
			},
			{
				ID:       "thinking-plan",
				Title:    "用户提问 + 思考 + 计划",
				Subtitle: "用户气泡下接思考折叠块与带编号清单图标的 Plan 行",
				Badge:    "规划中",
				Tone:     design.TagToneInfo,
				Width:    620,
				Transitions: []FlowTransition{
					{Trigger: "开始调用文件与终端工具", Target: "tool-matrix", Kind: "system"},
				},
				Render: func(p design.Palette, d Dataset) {
					now := time.Date(2026, 12, 17, 22, 30, 0, 0, time.UTC).UnixMilli()
					planPV := chat.BuildToolPreview(chat.ToolStepInput{
						Seq:   10,
						Tool:  "update_steps",
						Input: `{"steps":[{"title":"排查工具前置图标","status":"done"},{"title":"补齐 Story 全状态画板","status":"in_progress"}]}`,
						Ok:    &ok,
					})
					myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
						chat.MessageBubble(p, chat.MessageBubbleProps{
							Seq:    1,
							TimeMs: now,
							Text:   "帮我把 Read / Plan 工具图标和 Storyboard 一起修好。",
						})
						chat.ThinkingBlock(p, chat.ThinkingBlockProps{
							Seq:        2,
							Text:       "先检查 tool_row.go 与 kubai_line_data.go 的图标映射，再升级 /story 的 FlowBoard。",
							DurationMs: 2200,
							Spine:      chat.TreeSpineProps{Enabled: true, ConnectBelow: true},
						})
						chat.ToolUseBar(p, chat.ToolUseBarProps{
							Seq:     10,
							Preview: planPV,
							Zh:      true,
							Spine:   chat.TreeSpineProps{Enabled: true, ConnectAbove: true, ConnectBelow: false},
						})
					})
				},
			},
			{
				ID:       "tool-matrix",
				Title:    "全工具链过程线图标矩阵",
				Subtitle: "一键核对 Plan / Read / Image / Grep / Dir / Edit / Run / Web / Subagent / MCP 全部前置图标与对齐",
				Badge:    "核心检视",
				Tone:     design.TagToneOk,
				Width:    620,
				Transitions: []FlowTransition{
					{Trigger: "命令失败或权限拒绝", Target: "tool-error", Kind: "error"},
					{Trigger: "工具执行完成输出回答", Target: "reply-complete", Kind: "system"},
				},
				Render: func(p design.Palette, d Dataset) {
					steps := []struct {
						in      chat.ToolStepInput
						running bool
					}{
						{in: chat.ToolStepInput{Seq: 21, Tool: "update_steps", Input: `{"steps":[{"title":"统一图标解析","status":"done"}]}`, Ok: &ok}},
						{in: chat.ToolStepInput{Seq: 22, Tool: "read_file", Input: `{"Path":"gui/components/chat/tool_row.go"}`, Ok: &ok}},
						{in: chat.ToolStepInput{Seq: 23, Tool: "read_file", Input: `{"Path":"/tmp/shots/projects.png"}`, Ok: &ok}},
						{in: chat.ToolStepInput{Seq: 24, Tool: "grep", Input: `{"Pattern":"ToolKindIcon","SearchPath":"gui/components/chat"}`, Ok: &ok}},
						{in: chat.ToolStepInput{Seq: 25, Tool: "list_dir", Input: `{"Path":"gui/pages/story"}`, Ok: &ok}},
						{in: chat.ToolStepInput{Seq: 26, Tool: "edit_file", Input: `{"Path":"gui/design/kubai_line_data.go","Target":"\"file\": \"file\"","Replacement":"\"file\": \"file-text\""}`, Ok: &ok}},
						{in: chat.ToolStepInput{Seq: 27, Tool: "search_web", Input: `{"query":"kubai icons file-text"}`, Ok: &ok}},
						{in: chat.ToolStepInput{Seq: 28, Tool: "invoke_subagent", Input: `{"Role":"UI Reviewer","Description":"Check Storyboard layout"}`, Ok: &ok}},
						{in: chat.ToolStepInput{Seq: 29, Tool: "mcp_github_get_pr", Input: `{"pr":"512"}`, Ok: &ok}},
						{in: chat.ToolStepInput{Seq: 30, Tool: "run_command", Input: `{"CommandLine":"CGO_ENABLED=0 go test ./gui/pages/story/...","toolSummary":"Run Storyboard contract tests"}`}, running: true},
					}
					myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
						chat.ProcessStepHeader(p, chat.ProcessStepHeaderProps{
							Seq:     20,
							Icon:    "bolt",
							Heading: "正在执行工具链…",
							Working: true,
							Spine:   chat.TreeSpineProps{Enabled: true, ConnectBelow: true},
						})
						for i, st := range steps {
							pv := chat.BuildToolPreview(st.in)
							chat.ToolUseBar(p, chat.ToolUseBarProps{
								Seq:     st.in.Seq,
								Preview: pv,
								Running: st.running,
								Zh:      true,
								Spine: chat.TreeSpineProps{
									Enabled:      true,
									ConnectAbove: true,
									ConnectBelow: i < len(steps)-1,
									ActiveBranch: st.running,
								},
							})
						}
					})
				},
			},
			{
				ID:       "tool-error",
				Title:    "工具拒绝与执行报错态",
				Subtitle: "权限拒绝（琥珀锁）+ 执行报错（绯红警示）+ 状态横幅",
				Badge:    "异常态",
				Tone:     design.TagToneBad,
				Width:    620,
				Transitions: []FlowTransition{
					{Trigger: "点击重试", Target: "tool-matrix"},
				},
				Render: func(p design.Palette, d Dataset) {
					deniedPV := chat.BuildToolPreview(chat.ToolStepInput{
						Seq:   41,
						Tool:  "run_command",
						Input: `{"CommandLine":"rm -rf build/cache","toolSummary":"Clean build cache"}`,
						Ok:    &failed,
					})
					failPV := chat.BuildToolPreview(chat.ToolStepInput{
						Seq:    42,
						Tool:   "run_command",
						Input:  `{"CommandLine":"go test ./gui/pages/story/...","toolSummary":"Run story tests"}`,
						Output: "FAIL gui/pages/story (exit status 1)",
						Ok:     &failed,
					})
					myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
						chat.ToolUseBar(p, chat.ToolUseBarProps{
							Seq:     41,
							Preview: deniedPV,
							Denied:  true,
							Zh:      true,
							Spine:   chat.TreeSpineProps{Enabled: true, ConnectBelow: true},
						})
						chat.ToolUseBar(p, chat.ToolUseBarProps{
							Seq:     42,
							Preview: failPV,
							Zh:      true,
							Spine:   chat.TreeSpineProps{Enabled: true, ConnectAbove: true, ConnectBelow: false},
						})
						chat.RunStatusAlert(p, chat.RunStatusAlertProps{
							Kind:    chat.ErrorModel,
							Summary: FixtureSubtitle(d),
							Zh:      true,
						})
					})
				},
			},
			{
				ID:       "reply-complete",
				Title:    "最终回复 + 后续建议胶囊",
				Subtitle: "克制的底部操作栏 + 可一键继续推进的 Follow-up 胶囊",
				Badge:    "完成态",
				Tone:     design.TagToneOk,
				Width:    620,
				Transitions: []FlowTransition{
					{Trigger: "点击后续建议继续对话", Target: "thinking-plan"},
				},
				Render: func(p design.Palette, d Dataset) {
					now := time.Date(2026, 12, 17, 22, 34, 0, 0, time.UTC).UnixMilli()
					myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
						chat.StreamingReply(p, chat.StreamingReplyProps{
							Seq:            50,
							TimeMs:         now,
							Text:           "已完成 `Read` / `Plan` 前置图标统一，并在 `/story` 加入了 4 套纯 Mock 全状态叙事画板。",
							TurnDurationMs: 4200,
							CanRetry:       true,
							Zh:             true,
							RenderMarkdown: func(src string, _ bool) {
								design.Text(src, design.RoleBody, p)
							},
						})
						chat.FollowUpList(p, chat.FollowUpListProps{
							Items: []chat.NextStepSuggestion{
								{Label: "打包 Alpha 实机验收", Prompt: "打包 alpha", Action: "send"},
								{Label: "查看本次 Diff", Prompt: "Open diff", Action: "diff"},
							},
						})
					})
				},
			},
		},
	}
}

func flowApprovalsStory() StorySpec {
	return StorySpec{
		ID:       "flow-approvals",
		Title:    "权限审批与宿主提问 · 全状态流",
		Group:    GroupFlows,
		Ring:     2,
		GoPath:   "gui/components/chat.PromptDock",
		Status:   StatusReady,
		Summary:  "对比执行前方案审批（Plan）、中风险工具授权、高危命令拦截以及 OAR 多步宿主提问（含密钥脱敏）4 套交互卡。",
		Keywords: []string{"审批", "权限", "计划", "提问", "approval", "permission", "plan", "question", "oar", "flow"},
		Flow: []FlowState{
			{
				ID:       "plan-review",
				Title:    "执行前方案审批（Plan）",
				Subtitle: "支持步骤审阅、内联修订意见与 Enter 批准",
				Badge:    "方案态",
				Tone:     design.TagToneWait,
				Width:    620,
				Transitions: []FlowTransition{
					{Trigger: "按 Enter 批准方案执行", Target: "perm-medium"},
				},
				Render: func(p design.Palette, d Dataset) {
					chat.PlanReviewCard(p, chat.PlanReviewCardProps{
						RequestID: "flow-plan",
						Title:     "实施方案确认",
						Summary:   "涉及 3 个文件与 1 项单测补充",
						Steps: []chat.PlanStep{
							{Title: "升级 MachinePickerMenu 为纯 Props 组件", State: chat.AgentStepDone},
							{Title: FixtureTitle(d), State: chat.AgentStepRunning},
							{Title: "运行 ward all --strict 与契约测试", State: chat.AgentStepPending},
						},
						Zh: true,
					})
				},
			},
			{
				ID:       "perm-medium",
				Title:    "中风险工具授权",
				Subtitle: "带工具前置图标与 Y 本次 / A 总是 / N 拒绝快捷键",
				Badge:    "中风险",
				Tone:     design.TagToneWait,
				Width:    620,
				Transitions: []FlowTransition{
					{Trigger: "后续触发高危命令", Target: "perm-high", Kind: "error"},
				},
				Render: func(p design.Palette, _ Dataset) {
					chat.ToolApprovalCard(p, chat.ToolApprovalCardProps{
						RequestID: "flow-med",
						Runtime:   "claude",
						Tool:      "edit_file",
						Summary:   "gui/pages/story/view.go",
						Input:     `{"Path":"gui/pages/story/view.go","Replacement":"..."}`,
						Risk:      chat.RiskMedium,
						Zh:        true,
					})
				},
			},
			{
				ID:       "perm-high",
				Title:    "高危危险命令拦截",
				Subtitle: "红色警示边框 + 危险主按钮 + 可附带拒绝原因",
				Badge:    "高风险",
				Tone:     design.TagToneBad,
				Width:    620,
				Transitions: []FlowTransition{
					{Trigger: "拒绝后由模型改问配置", Target: "user-question"},
				},
				Render: func(p design.Palette, _ Dataset) {
					chat.ToolApprovalCard(p, chat.ToolApprovalCardProps{
						RequestID: "flow-high",
						Runtime:   "codex",
						Tool:      "run_command",
						Summary:   "git push --force origin main",
						Input:     `{"CommandLine":"git push --force origin main"}`,
						Reason:    "检测到强制推送主分支命令，可能覆盖远端提交历史",
						Risk:      chat.RiskHigh,
						Zh:        true,
					})
				},
			},
			{
				ID:       "user-question",
				Title:    "OAR 多步提问（含密钥脱敏）",
				Subtitle: "支持单选/多选数字快捷键与 secret 掩码输入",
				Badge:    "提问态",
				Tone:     design.TagToneInfo,
				Width:    620,
				Transitions: []FlowTransition{
					{Trigger: "提交回答继续执行", Target: "plan-review"},
				},
				Render: func(p design.Palette, d Dataset) {
					chat.UserQuestionCard(p, chat.UserQuestionCardProps{
						RequestID: "flow-q",
						Questions: []chat.PromptQuestionItem{
							{
								ID:       "target",
								Header:   "发布目标",
								Question: FixtureTitle(d),
								Options: []chat.PromptOption{
									{ID: "alpha", Label: "本地 Alpha 包", Description: "仅更新 ~/Applications/VibeValley-Alpha.app"},
									{ID: "pr", Label: "推送到 PR #512", Description: "同步更新远端分支并触发 CI"},
								},
							},
						},
						Zh: true,
					})
				},
			},
		},
	}
}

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
