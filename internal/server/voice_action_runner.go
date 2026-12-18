package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/media/moss"
	mediavoice "vibevalley.dev/vibevalley/internal/media/voice"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/runtimebridge"
	"vibevalley.dev/vibevalley/internal/server/servertest"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
	svcissue "vibevalley.dev/vibevalley/internal/server/svc/issue"
	svcsetting "vibevalley.dev/vibevalley/internal/server/svc/setting"
	svcvoice "vibevalley.dev/vibevalley/internal/server/svc/voice"
	agentruntime "vibevalley.dev/vibevalley/pkg/agent/runtime"
	"vibevalley.dev/vibevalley/pkg/browser"
	"vibevalley.dev/vibevalley/pkg/computer"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

type mossLiveLine struct {
	port     *mossLivePort
	setup    moss.Setup
	apiKey   string
	greeting string
	outgoing chan mediavoice.LiveVoiceOutbound

	mu          sync.Mutex
	callCancels map[string]context.CancelFunc
	delCancels  map[string]context.CancelFunc
	seenDel     map[string]struct{}
	imgSeq      atomic.Uint64
	evSeq       atomic.Uint64
}

func newMossLiveLine(port *mossLivePort, setup moss.Setup, apiKey, greeting string) *mossLiveLine {
	return &mossLiveLine{
		port:        port,
		setup:       setup,
		apiKey:      apiKey,
		greeting:    greeting,
		outgoing:    make(chan mediavoice.LiveVoiceOutbound, 64),
		callCancels: make(map[string]context.CancelFunc),
		delCancels:  make(map[string]context.CancelFunc),
		seenDel:     make(map[string]struct{}),
	}
}

func (l *mossLiveLine) Setup() moss.Setup                                 { return l.setup }
func (l *mossLiveLine) BearerToken() string                               { return l.apiKey }
func (l *mossLiveLine) TakeOutgoing() <-chan mediavoice.LiveVoiceOutbound { return l.outgoing }

func (l *mossLiveLine) enqueue(msg mediavoice.LiveVoiceOutbound) {
	select {
	case l.outgoing <- msg:
	default:
	}
}

func (l *mossLiveLine) nextEventID(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, l.evSeq.Add(1))
}

func (l *mossLiveLine) OnReady() {
	if g := strings.TrimSpace(l.greeting); g != "" {
		l.enqueue(mediavoice.LiveVoiceOutbound{
			Kind:    mediavoice.LiveVoiceOutboundSpeech,
			EventID: l.nextEventID("greeting"),
			Content: g,
		})
	}
}

func (l *mossLiveLine) OnToolCancelled(callID string) {
	l.mu.Lock()
	cancel := l.callCancels[callID]
	delete(l.callCancels, callID)
	l.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (l *mossLiveLine) cancelAllDelegations() {
	l.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(l.delCancels))
	for id, fn := range l.delCancels {
		cancels = append(cancels, fn)
		delete(l.delCancels, id)
	}
	l.mu.Unlock()
	for _, fn := range cancels {
		fn()
	}
	l.port.setActiveTask("")
}

func (l *mossLiveLine) OnToolCall(call moss.ToolCall) {
	tasks := l.port.deps.Tasks
	if tasks == nil {
		return
	}
	toolCtx, cancel := context.WithTimeout(tasks.Context(), 8*time.Second)
	l.mu.Lock()
	l.callCancels[call.CallID] = cancel
	l.mu.Unlock()

	tasks.Go("voice.fast-tool."+call.CallID, func(_ context.Context) {
		defer func() {
			cancel()
			l.mu.Lock()
			delete(l.callCancels, call.CallID)
			l.mu.Unlock()
		}()
		out, isErr := l.executeFastTool(toolCtx, call)
		if toolCtx.Err() != nil {
			return
		}
		l.enqueue(mediavoice.LiveVoiceOutbound{
			Kind:    mediavoice.LiveVoiceOutboundToolAnswer,
			CallID:  call.CallID,
			Output:  out,
			IsError: isErr,
		})
	})
}

func (l *mossLiveLine) executeFastTool(ctx context.Context, call moss.ToolCall) (string, bool) {
	switch call.Name {
	case "get_screen_context":
		return fastToolGetScreenContext(ctx, l)
	case "capture_screen_for_voice":
		return fastToolCaptureScreenForVoice(ctx, l, call)
	case "computer_emergency_stop":
		return fastToolEmergencyStop(ctx, l, call)
	case "focus_application":
		return fastToolFocusApplication(ctx, l, call)
	case "workspace_status":
		var summary string
		if l.port.deps.ExecuteFastTool != nil {
			summary, _ = l.port.deps.ExecuteFastTool(ctx, "status_summary", nil)
		}
		return fmt.Sprintf(`{"summary":%q}`, summary), false
	case "list_issues":
		return fastToolListIssues(ctx, l)
	default:
		return fastToolFallback(ctx, l, call)
	}
}

type voiceScreenWinBrief struct {
	App   string `json:"app"`
	Title string `json:"title,omitempty"`
}

type voiceBrowserTabBrief struct {
	Title  string `json:"title,omitempty"`
	URL    string `json:"url"`
	Active bool   `json:"active,omitempty"`
}

func fastToolGetScreenContext(ctx context.Context, l *mossLiveLine) (string, bool) {
	var resp struct {
		FrontmostApp     string                 `json:"frontmostApp,omitempty"`
		VisibleWindows   []voiceScreenWinBrief  `json:"visibleWindows,omitempty"`
		BrowserTabs      []voiceBrowserTabBrief `json:"browserTabs,omitempty"`
		KillSwitchActive bool                   `json:"killSwitchTripped"`
		KillSwitchReason string                 `json:"killSwitchReason,omitempty"`
		WorkbenchContext string                 `json:"workbenchContext,omitempty"`
	}
	d := l.port.deps
	if d.Computer != nil {
		perms := d.Computer.Permissions(ctx)
		resp.FrontmostApp = perms.FrontmostApp
		resp.KillSwitchActive, resp.KillSwitchReason = d.Computer.KillSwitchStatus()
		resp.VisibleWindows = collectVoiceScreenWindows(ctx, l)
	}
	if d.Browser != nil && d.Browser.IsOpen() {
		resp.BrowserTabs = collectVoiceBrowserTabs(ctx, l)
	}
	l.port.mu.Lock()
	resp.WorkbenchContext = l.port.sceneCtx
	l.port.mu.Unlock()
	b, _ := json.Marshal(resp)
	return string(b), false
}

func collectVoiceScreenWindows(ctx context.Context, l *mossLiveLine) []voiceScreenWinBrief {
	wins, err := l.port.deps.Computer.Windows(ctx)
	if err != nil {
		return nil
	}
	var out []voiceScreenWinBrief
	for _, w := range wins {
		if len(out) >= 8 {
			break
		}
		if strings.TrimSpace(w.OwnerName) == "" && strings.TrimSpace(w.Title) == "" {
			continue
		}
		out = append(out, voiceScreenWinBrief{App: w.OwnerName, Title: w.Title})
	}
	return out
}

func collectVoiceBrowserTabs(ctx context.Context, l *mossLiveLine) []voiceBrowserTabBrief {
	tabs, err := l.port.deps.Browser.Tabs(ctx)
	if err != nil {
		return nil
	}
	var out []voiceBrowserTabBrief
	for _, t := range tabs {
		if len(out) >= 6 {
			break
		}
		out = append(out, voiceBrowserTabBrief{Title: t.Title, URL: t.URL, Active: t.Attached})
	}
	return out
}

func fastToolCaptureScreenForVoice(ctx context.Context, l *mossLiveLine, call moss.ToolCall) (string, bool) {
	var in struct {
		Question  string `json:"question"`
		DisplayID uint32 `json:"display_id"`
	}
	_ = call.DecodeArguments(&in)
	dataURL, source, width, height := captureVoiceScreenImage(ctx, l, in.DisplayID)
	if dataURL == "" {
		return `{"captured":false,"error":"screen capture unavailable; check macOS Screen Recording permission"}`, true
	}
	prompt := strings.TrimSpace(in.Question)
	if prompt == "" {
		prompt = "这是用户当前屏幕的实时截图。"
	} else {
		prompt = "这是用户当前屏幕的实时截图（关注点：" + prompt + "）。"
	}
	seq := l.imgSeq.Add(1)
	// Inject input_image item immediately before ToolOutput so MOSS answers in one turn.
	l.enqueue(mediavoice.LiveVoiceOutbound{
		Kind:          mediavoice.LiveVoiceOutboundImageContext,
		ItemID:        fmt.Sprintf("vv_cap_%d", seq),
		Content:       prompt,
		ImageDataURLs: []string{dataURL},
	})
	b, _ := json.Marshal(struct {
		Captured bool   `json:"captured"`
		Source   string `json:"source"`
		Width    int    `json:"width,omitempty"`
		Height   int    `json:"height,omitempty"`
	}{Captured: true, Source: source, Width: width, Height: height})
	return string(b), false
}

func captureVoiceScreenImage(ctx context.Context, l *mossLiveLine, displayID uint32) (dataURL, source string, width, height int) {
	d := l.port.deps
	if d.Computer != nil {
		if shot, err := d.Computer.Screenshot(ctx, displayID, "jpeg", ""); err == nil && shot.Base64 != "" {
			return "data:image/jpeg;base64," + shot.Base64, "desktop", shot.Width, shot.Height
		}
	}
	if d.Browser != nil && d.Browser.IsOpen() {
		if shot, err := d.Browser.Screenshot(ctx, "jpeg", ""); err == nil && shot.Base64 != "" {
			return "data:image/jpeg;base64," + shot.Base64, "browser", 0, 0
		}
	}
	return "", "", 0, 0
}

func fastToolEmergencyStop(ctx context.Context, l *mossLiveLine, call moss.ToolCall) (string, bool) {
	var in struct {
		Reason string `json:"reason"`
	}
	_ = call.DecodeArguments(&in)
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = "voice emergency stop"
	}
	l.cancelAllDelegations()
	d := l.port.deps
	if d.ComputerTracker != nil {
		_, _ = d.ComputerTracker.KillSwitch(ctx, protocol.ComputerKillSwitchInput{Action: "trip", Reason: reason})
	} else if d.Computer != nil {
		d.Computer.TripKillSwitch(reason)
	}
	return `{"stopped":true,"killSwitchTripped":true}`, false
}

func fastToolFocusApplication(ctx context.Context, l *mossLiveLine, call moss.ToolCall) (string, bool) {
	var in struct {
		App string `json:"app"`
	}
	if err := call.DecodeArguments(&in); err != nil || strings.TrimSpace(in.App) == "" {
		return `{"error":"missing app name"}`, true
	}
	d := l.port.deps
	if d.Computer == nil {
		return `{"error":"computer engine unavailable"}`, true
	}
	focused, err := d.Computer.FocusApplication(ctx, in.App)
	if err != nil {
		b, _ := json.Marshal(struct {
			Error string `json:"error"`
		}{Error: err.Error()})
		return string(b), true
	}
	b, _ := json.Marshal(struct {
		Focused string `json:"focused"`
	}{Focused: focused})
	return string(b), false
}

func fastToolListIssues(ctx context.Context, l *mossLiveLine) (string, bool) {
	d := l.port.deps
	if d.Issue == nil {
		return `{"issues":[]}`, false
	}
	all := d.Issue.List(ctx, protocol.IssueFilter{})
	type brief struct {
		Number int64                `json:"number"`
		Title  string               `json:"title"`
		Status protocol.IssueStatus `json:"status"`
	}
	out := make([]brief, 0, min(len(all), 10))
	for _, it := range all {
		if it.Status == protocol.IssueStatusDone || it.Status == protocol.IssueStatusCanceled {
			continue
		}
		out = append(out, brief{Number: it.Number, Title: it.Title, Status: it.Status})
		if len(out) >= 10 {
			break
		}
	}
	b, _ := json.Marshal(struct {
		Issues []brief `json:"issues"`
	}{Issues: out})
	return string(b), false
}

func fastToolFallback(ctx context.Context, l *mossLiveLine, call moss.ToolCall) (string, bool) {
	d := l.port.deps
	if d.ExecuteFastTool != nil {
		res, err := d.ExecuteFastTool(ctx, call.Name, json.RawMessage(call.Arguments))
		if err != nil {
			return fmt.Sprintf(`{"error":%q}`, err.Error()), true
		}
		return res, false
	}
	return fmt.Sprintf(`{"error":"unknown fast tool %s"}`, call.Name), true
}

func (l *mossLiveLine) OnDelegationEvent(event moss.InboundEvent) {
	switch event.Kind {
	case moss.InboundDelegationCreated:
		if event.Created == nil || l.port.deps.Tasks == nil {
			return
		}
		created := *event.Created
		delID := created.DelegationID

		l.mu.Lock()
		if _, dup := l.seenDel[delID]; dup {
			l.mu.Unlock()
			return
		}
		l.seenDel[delID] = struct{}{}
		wasEmpty := len(l.delCancels) == 0
		delCtx, cancel := context.WithTimeout(l.port.deps.Tasks.Context(), 4*time.Minute)
		if created.TimeoutMs != nil && *created.TimeoutMs > 0 {
			cancel()
			delCtx, cancel = context.WithTimeout(l.port.deps.Tasks.Context(), time.Duration(*created.TimeoutMs)*time.Millisecond)
		}
		l.delCancels[delID] = cancel
		l.mu.Unlock()

		if wasEmpty {
			l.enqueue(mediavoice.LiveVoiceOutbound{
				Kind:           mediavoice.LiveVoiceOutboundScenario,
				ScenarioPreset: moss.ScenarioCautious,
				Content:        "正在执行后台浏览器与桌面操作，过滤键鼠环境音，仅响应明确人声指令。",
			})
		}

		l.port.setActiveTask(clipVoiceRunes(created.Objective, 44))
		l.port.deps.Tasks.Go("voice.delegation."+delID, func(_ context.Context) {
			defer func() {
				cancel()
				l.mu.Lock()
				delete(l.delCancels, delID)
				nowEmpty := len(l.delCancels) == 0
				l.mu.Unlock()
				if nowEmpty {
					l.port.setActiveTask("")
					l.enqueue(mediavoice.LiveVoiceOutbound{
						Kind:           mediavoice.LiveVoiceOutboundScenario,
						ScenarioPreset: moss.ScenarioNormal,
						Content:        "日常开发对话协作。",
					})
				}
			}()
			l.runDelegatedAction(delCtx, created)
		})

	case moss.InboundDelegationCancelled:
		l.mu.Lock()
		cancel := l.delCancels[event.DelegationID]
		delete(l.delCancels, event.DelegationID)
		nowEmpty := len(l.delCancels) == 0
		l.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if nowEmpty {
			l.port.setActiveTask("")
		}
	}
}

func (l *mossLiveLine) sendDelegationAppend(kind moss.OutboundFrameKind, delegationID, content string, status moss.AppendStatus) {
	clipped := strings.TrimSpace(clipVoiceRunes(content, 1900))
	if clipped == "" {
		return
	}
	var frame moss.OutboundFrame
	evID := l.nextEventID("del")
	if kind == moss.OutboundCommentaryAppend {
		frame = moss.NewCommentaryAppendFrame(evID, delegationID, clipped, status)
	} else {
		frame = moss.NewThinkingAppendFrame(evID, delegationID, clipped, status)
	}
	l.enqueue(mediavoice.LiveVoiceOutbound{
		Kind:       mediavoice.LiveVoiceOutboundDelegation,
		Delegation: &frame,
	})
}

func (l *mossLiveLine) runDelegatedAction(ctx context.Context, created moss.DelegationCreated) {
	d := l.port.deps
	delID := created.DelegationID

	// Offline FakeRuntime path for deterministic tests.
	if d.FakeRuntime != nil {
		reply := strings.TrimSpace(d.FakeRuntime.NextReplyForPrompt(created.Objective))
		if ctx.Err() != nil {
			return
		}
		l.sendDelegationAppend(moss.OutboundCommentaryAppend, delID, reply, moss.AppendStatusCompleted)
		return
	}

	if d.RuntimeBridge == nil {
		l.sendDelegationAppend(moss.OutboundCommentaryAppend, delID, "动作执行引擎未就绪，无法执行该后台任务。", moss.AppendStatusFailed)
		return
	}

	runtimeID, modelOverride := l.selectActionRuntime(ctx)
	l.port.mu.Lock()
	sessID := l.port.actionSess
	sceneCtx := l.port.sceneCtx
	l.port.mu.Unlock()
	if sessID == "" {
		sessID = kitcore.PrefixedID("voice-act")
	}

	sysPrompt := "你是 VibeValley 实时语音助手的后台动作执行器（Vivian Action Session），正在配合用户的全双工语音指令实时操纵浏览器与全桌面：\n" +
		"1. 网页与 SaaS 任务优先通过 vv_list_tools / vv_call_tool 使用 `browser` 命名空间（browser_navigate -> browser_snapshot [e1..eN] -> browser_click / browser_fill），后台免抢占用户物理鼠标。\n" +
		"2. macOS 原生应用任务优先使用 `computer` 命名空间（computer_focus_app -> computer_ax_snapshot 读取控件归一化坐标 [0..1000] -> computer_click / computer_type / computer_key）；仅在 AX 控件不足时才调 computer_screenshot。\n" +
		"3. 工作台工单、频道与白板任务可调用对应工具。\n" +
		"4. 最终回复将直接由语音模型口播给用户：请用 1 到 3 句简洁自然的纯文本总结结果，不要输出 Markdown 表格或代码块。"
	if sceneCtx != "" {
		sysPrompt += "\n当前界面上下文：" + sceneCtx
	}

	var promptBuilder strings.Builder
	if len(created.Context) > 0 {
		promptBuilder.WriteString("近期语音对话上下文：\n")
		for _, line := range created.Context {
			fmt.Fprintf(&promptBuilder, "- %s: %s\n", line.Role, line.Content)
		}
		promptBuilder.WriteByte('\n')
	}
	promptBuilder.WriteString("当前委派任务目标：")
	promptBuilder.WriteString(created.Objective)

	var (
		stepMu          sync.Mutex
		stepCount       int
		lastMilestoneAt = time.Now()
		textBuf         strings.Builder
		lastErr         string
	)

	sink := svcagent.LiveTurnSink{
		OnTextDelta: func(delta string) {
			stepMu.Lock()
			textBuf.WriteString(delta)
			stepMu.Unlock()
		},
		OnToolCallStart: func(_, name string, input json.RawMessage) {
			stepMu.Lock()
			stepCount++
			stepN := stepCount
			now := time.Now()
			shouldSpeak := now.Sub(lastMilestoneAt) >= 4500*time.Millisecond && !mediavoice.IsSpeechHoldActive()
			if shouldSpeak {
				lastMilestoneAt = now
			}
			stepMu.Unlock()

			label := humanVoiceToolLabel(name)
			l.port.setActiveTask(label)
			briefIn := clipVoiceRunes(strings.TrimSpace(string(input)), 180)
			l.sendDelegationAppend(moss.OutboundThinkingAppend, delID, fmt.Sprintf("step %d: %s %s", stepN, name, briefIn), moss.AppendStatusInProgress)
			if shouldSpeak {
				l.sendDelegationAppend(moss.OutboundCommentaryAppend, delID, "正在"+label+"，马上好。", moss.AppendStatusInProgress)
			}
		},
		OnError: func(msg string) {
			stepMu.Lock()
			lastErr = msg
			stepMu.Unlock()
		},
	}

	openReq := svcagent.LiveSessionOpen{
		SessionID:          sessID,
		RuntimeID:          runtimeID,
		Cwd:                d.WorkRoot,
		Model:              modelOverride,
		PermissionMode:     protocol.SessionPermissionModeBypass,
		AppendSystemPrompt: &sysPrompt,
	}
	err := d.RuntimeBridge.SendTurn(ctx, svcagent.LiveTurnRequest{
		Open:   openReq,
		RunID:  kitcore.PrefixedID("vrun"),
		Prompt: promptBuilder.String(),
	}, sink)

	if ctx.Err() != nil {
		return
	}

	stepMu.Lock()
	finalText := strings.TrimSpace(textBuf.String())
	errMsg := strings.TrimSpace(lastErr)
	stepMu.Unlock()

	if err != nil && finalText == "" {
		if errMsg == "" {
			errMsg = err.Error()
		}
		l.sendDelegationAppend(moss.OutboundCommentaryAppend, delID, "执行任务时遇到问题："+clipVoiceRunes(errMsg, 300), moss.AppendStatusFailed)
		return
	}
	if finalText == "" {
		if errMsg != "" {
			l.sendDelegationAppend(moss.OutboundCommentaryAppend, delID, "操作未完成："+clipVoiceRunes(errMsg, 300), moss.AppendStatusFailed)
			return
		}
		finalText = "请求的操作已完成。"
	}
	l.sendDelegationAppend(moss.OutboundCommentaryAppend, delID, finalText, moss.AppendStatusCompleted)
}

func (l *mossLiveLine) selectActionRuntime(ctx context.Context) (runtimeID string, modelOverride *string) {
	d := l.port.deps
	if d.Setting != nil {
		st := d.Setting.Get()
		if m := strings.TrimSpace(st.Voice.ActionModel); m != "" {
			modelOverride = &m
		}
		if strings.TrimSpace(d.Setting.EffectiveDeepSeekKey()) != "" {
			return agentruntime.ID, modelOverride
		}
	}
	if d.Agent != nil {
		if ag, ok := d.Agent.FirstEnabledAgent(ctx); ok && strings.TrimSpace(ag.Runtime) != "" {
			return ag.Runtime, modelOverride
		}
	}
	return agentruntime.ID, modelOverride
}

func clipVoiceRunes(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

func humanVoiceToolLabel(toolName string) string {
	switch {
	case strings.HasPrefix(toolName, "browser_navigate"):
		return "打开浏览器页面"
	case strings.HasPrefix(toolName, "browser_snapshot"):
		return "读取页面元素"
	case strings.HasPrefix(toolName, "browser_click"), strings.HasPrefix(toolName, "browser_fill"), strings.HasPrefix(toolName, "browser_type"):
		return "操作网页控件"
	case strings.HasPrefix(toolName, "computer_focus_app"):
		return "切换前台应用"
	case strings.HasPrefix(toolName, "computer_ax_snapshot"):
		return "扫描桌面控件树"
	case strings.HasPrefix(toolName, "computer_screenshot"):
		return "观察屏幕画面"
	case strings.HasPrefix(toolName, "computer_click"), strings.HasPrefix(toolName, "computer_type"), strings.HasPrefix(toolName, "computer_key"):
		return "操控桌面键鼠"
	default:
		if toolName == "" {
			return "执行后台动作"
		}
		return "调用 " + toolName
	}
}

const liveVoiceOwnerID = "server-moss-live"

type mossLivePortDeps struct {
	Tasks           *kitcore.TaskGroup
	WorkRoot        string
	Setting         *svcsetting.Service
	Provider        *svcsetting.ProviderService
	Voice           *svcvoice.Service
	Issue           *svcissue.Service
	Agent           *svcagent.Service
	RuntimeBridge   *runtimebridge.Bridge
	FakeRuntime     *servertest.FakeRuntime
	Browser         *browser.Engine
	Computer        *computer.Engine
	ComputerTracker *computerTakeoverTracker
	ExecuteFastTool func(ctx context.Context, name string, args json.RawMessage) (string, error)
}

// mossLivePort is the production L4 voice port bridging mediavoice full-duplex audio,
// MOSS-Live-1.1 fast sync reflex tools, zero-encoder screenshot inspection (`input_image`),
// and dedicated Vivian Browser/Computer Use client delegation.
type mossLivePort struct {
	deps mossLivePortDeps

	mu         sync.Mutex
	sceneCtx   string
	activeTask string
	activeLine *mossLiveLine
	actionSess string
	yieldSeq   atomic.Uint64
}

func newMossLivePort(deps mossLivePortDeps) *mossLivePort {
	p := &mossLivePort{deps: deps}
	mediavoice.SetLiveStateObserver(func(ms mediavoice.LiveVoiceState) {
		if p.deps.Voice != nil {
			p.deps.Voice.SyncFromMediaState(ms)
		}
	})
	return p
}

// OnPhysicalYield notifies the active MOSS-Live-1.1 call when the human moves the physical mouse or presses Esc.
func (p *mossLivePort) OnPhysicalYield(reason string) {
	p.mu.Lock()
	line := p.activeLine
	hasTask := p.activeTask != ""
	p.mu.Unlock()
	if line == nil || !hasTask {
		return
	}
	seq := p.yieldSeq.Add(1)
	line.enqueue(mediavoice.LiveVoiceOutbound{
		Kind:      mediavoice.LiveVoiceOutboundSpeech,
		EventID:   fmt.Sprintf("phys-yield-%d", seq),
		Content:   "检测到你手动移动了键鼠，已暂停当前点击。",
		Interrupt: true,
	})
	_ = reason
}

func (p *mossLivePort) SetCallContext(sceneCtx string) {
	p.mu.Lock()
	p.sceneCtx = strings.TrimSpace(sceneCtx)
	line := p.activeLine
	p.mu.Unlock()
	if line != nil && strings.TrimSpace(sceneCtx) != "" {
		line.enqueue(mediavoice.LiveVoiceOutbound{
			Kind:    mediavoice.LiveVoiceOutboundContextUpdate,
			EventID: fmt.Sprintf("scene-ctx-%d", time.Now().UnixMilli()),
			Content: "当前用户工作台上下文：" + strings.TrimSpace(sceneCtx),
		})
	}
}

func (p *mossLivePort) ActiveTask() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.activeTask
}

func (p *mossLivePort) setActiveTask(summary string) {
	p.mu.Lock()
	changed := p.activeTask != summary
	p.activeTask = summary
	p.mu.Unlock()
	if changed && p.deps.Voice != nil {
		p.deps.Voice.NotifyTaskUpdate(context.Background())
	}
}

func (p *mossLivePort) StartCall(_ context.Context, _ string) error {
	if p.deps.Provider == nil {
		return errors.New("provider service unavailable")
	}
	apiKey, _, _, ok := p.deps.Provider.EffectiveMossLiveAccount()
	if !ok || strings.TrimSpace(apiKey) == "" {
		return errors.New("MOSS API key not configured")
	}
	_, err := mediavoice.StartLive(p, liveVoiceOwnerID)
	return err
}

func (p *mossLivePort) StopCall(ctx context.Context, _ string) error {
	p.mu.Lock()
	line := p.activeLine
	actionSess := p.actionSess
	p.activeLine = nil
	p.actionSess = ""
	p.activeTask = ""
	p.mu.Unlock()

	if line != nil {
		line.cancelAllDelegations()
	}
	if actionSess != "" && p.deps.RuntimeBridge != nil {
		_ = p.deps.RuntimeBridge.CloseSession(ctx, actionSess)
	}
	owner := liveVoiceOwnerID
	_ = mediavoice.StopLive(&owner)
	return nil
}

func (p *mossLivePort) State() protocol.CallState {
	ms := mediavoice.LiveState("")
	switch ms.Phase {
	case mediavoice.LiveVoicePhaseConnecting, mediavoice.LiveVoicePhaseReconnecting:
		return protocol.CallStateConnecting
	case mediavoice.LiveVoicePhaseLive:
		return protocol.CallStateLive
	case mediavoice.LiveVoicePhaseStopping:
		return protocol.CallStateEnding
	default:
		if ms.Problem != nil && strings.TrimSpace(*ms.Problem) != "" {
			return protocol.CallStateError
		}
		return protocol.CallStateIdle
	}
}

func (p *mossLivePort) MuteCall(muted bool) error {
	_ = mediavoice.MuteLive(liveVoiceOwnerID, muted)
	return nil
}

func (p *mossLivePort) SayCall(text string) error {
	_, err := mediavoice.SayLive(liveVoiceOwnerID, text)
	return err
}

// --- mediavoice.LiveVoicePort implementation ---

func (p *mossLivePort) Grant() (mediavoice.VoiceGrant, error) {
	return mediavoice.VoiceGrant{
		Channel: "general",
		UID:     liveVoiceOwnerID,
	}, nil
}

func (p *mossLivePort) MossLine() (mediavoice.LiveVoiceLine, error) {
	apiKey, wsURL, modelRaw, ok := p.deps.Provider.EffectiveMossLiveAccount()
	if !ok || strings.TrimSpace(apiKey) == "" {
		return nil, errors.New("MOSS API key not configured")
	}
	model, err := moss.ParseLiveModel(modelRaw)
	if err != nil {
		model = moss.DefaultLiveModel
	}

	voiceCfg := protocol.VoiceSettings{}
	locale := protocol.LocaleZh
	if p.deps.Setting != nil {
		st := p.deps.Setting.Get()
		voiceCfg = st.Voice
		locale = st.Locale
	}
	voiceID := strings.TrimSpace(voiceCfg.VoiceId)
	if voiceID == "" || !strings.Contains(voiceID, "-") || strings.HasPrefix(voiceID, "moss-") {
		voiceID = moss.DefaultVoiceID
	}
	replyLang := "zh"
	if locale == protocol.LocaleEn {
		replyLang = "en"
	}

	p.mu.Lock()
	sceneCtx := p.sceneCtx
	p.mu.Unlock()

	personaPrompt := strings.TrimSpace(voiceCfg.Persona)
	if personaPrompt == "" {
		personaPrompt = "你是 VibeValley 原生 AI 工作台的实时语音搭档小谷。语气自然简短，像坐在用户身边的工程师。"
	}
	instructions := "你具备实时操控用户浏览器（Browser Use）和 macOS 全桌面（Computer Use）的能力：\n" +
		"1. 查询当前屏幕窗口或浏览器标签用 get_screen_context；只需看一眼当前屏幕画面用 capture_screen_for_voice。\n" +
		"2. 用户说「停」「别动」「急停」时立刻调用 computer_emergency_stop。\n" +
		"3. 切换已有应用窗口用 focus_application；查工作台状态或工单用 workspace_status / list_issues。\n" +
		"4. 任何需要打开网页、点击按钮、输入文字、搜索核对、编辑代码或操作多步桌面应用的任务，直接发起后台委派（delegation），由本地 Vivian 动作引擎异步完成。"
	if sceneCtx != "" {
		instructions += "\n当前工作台场景：" + sceneCtx
	}

	setup := moss.CallSetup(model).
		WithBaseURL(wsURL).
		WithVoice(voiceID).
		WithClientDelegation().
		WithPersona("小谷", personaPrompt).
		WithInstructions(instructions).
		WithReplyLanguage(replyLang).
		WithScenario(moss.ScenarioNormal, "桌面开发与电脑操控协作").
		WithAudioProfile(moss.AudioProfileStandard).
		WithTimeZone(time.Local.String())

	setup, err = registerFastVoiceTools(setup)
	if err != nil {
		return nil, err
	}

	line := newMossLiveLine(p, setup, apiKey, strings.TrimSpace(voiceCfg.Greeting))
	p.mu.Lock()
	if p.activeLine != nil {
		p.activeLine.cancelAllDelegations()
	}
	p.activeLine = line
	if p.actionSess == "" {
		p.actionSess = kitcore.PrefixedID("voice-act")
	}
	p.mu.Unlock()
	return line, nil
}

func (p *mossLivePort) ASRLine() (mediavoice.LiveVoiceLine, error) {
	apiKey, wsURL, modelRaw, ok := p.deps.Provider.EffectiveMossLiveAccount()
	if !ok || strings.TrimSpace(apiKey) == "" {
		return nil, errors.New("MOSS API key not configured")
	}
	model, err := moss.ParseLiveModel(modelRaw)
	if err != nil {
		model = moss.DefaultLiveModel
	}
	setup := moss.DictationSetup(model).WithBaseURL(wsURL)
	return newMossLiveLine(p, setup, apiKey, ""), nil
}

func (p *mossLivePort) CanTranscribe() bool { return false }
func (p *mossLivePort) TranscribeWAV(_ context.Context, _ []byte) (string, error) {
	return "", errors.New("offline WAV transcription uses live stream")
}
func (p *mossLivePort) PolishTranscript(_ context.Context, raw string) (string, error) {
	return raw, nil
}
func (p *mossLivePort) Start(channel, uid string) (mediavoice.VoiceCall, error) {
	return mediavoice.VoiceCall{AgentID: protocol.DefaultOrchestrator, Channel: channel, UID: uid}, nil
}
func (p *mossLivePort) Heard(_, _ string, _ *string) error { return nil }
func (p *mossLivePort) Said(_, _ string) error             { return nil }
func (p *mossLivePort) Stop(_ string) {
	p.setActiveTask("")
}

func registerFastVoiceTools(setup moss.Setup) (moss.Setup, error) {
	emptyObj := json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)
	var err error
	if setup, err = setup.WithReadOnlySyncTool(
		"get_screen_context",
		"快速获取当前前台 macOS 应用、可见窗口标题、托管浏览器标签页以及桌面急停开关状态。",
		emptyObj,
	); err != nil {
		return setup, err
	}
	if setup, err = setup.WithReadOnlySyncTool(
		"capture_screen_for_voice",
		"抓取当前桌面或浏览器实时截图供语音助手直接观察画面内容（回答屏幕报错、弹窗或视觉问题时使用）。",
		json.RawMessage(`{"type":"object","properties":{"question":{"type":"string","description":"需要观察的画面重点"},"display_id":{"type":"integer","description":"显示器编号，0 为主屏"}},"additionalProperties":false}`),
	); err != nil {
		return setup, err
	}
	if setup, err = setup.WithSyncTool(
		"computer_emergency_stop",
		"紧急停止一切正在进行的鼠标键盘自动操控与后台委派任务（当用户喊停、别点、取消操作时立刻调用）。",
		json.RawMessage(`{"type":"object","properties":{"reason":{"type":"string"}},"additionalProperties":false}`),
	); err != nil {
		return setup, err
	}
	if setup, err = setup.WithSyncTool(
		"focus_application",
		"将指定名称的已运行 macOS 应用程序切换到前台（例如 Safari、Terminal、Finder、Xcode）。",
		json.RawMessage(`{"type":"object","required":["app"],"properties":{"app":{"type":"string","description":"应用名称或 Bundle ID"}},"additionalProperties":false}`),
	); err != nil {
		return setup, err
	}
	if setup, err = setup.WithReadOnlySyncTool(
		"workspace_status",
		"快速查看 VibeValley 工作台待办工单数、未读频道数与活跃编码会话状态。",
		emptyObj,
	); err != nil {
		return setup, err
	}
	if setup, err = setup.WithReadOnlySyncTool(
		"list_issues",
		"列出工作台看板上最近的待处理工单标题与编号。",
		emptyObj,
	); err != nil {
		return setup, err
	}
	return setup, nil
}
