package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"vibevalley.dev/vibevalley/internal/agent"
	"vibevalley.dev/vibevalley/internal/media"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/setting"
	"vibevalley.dev/vibevalley/pkg/browser"
	"vibevalley.dev/vibevalley/pkg/computer"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/dictation"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

const liveVoiceOwnerID = "server-moss-live"

type mossLivePortDeps struct {
	Tasks           *kitcore.TaskGroup
	WorkRoot        string
	Setting         *setting.Service
	Provider        *setting.ProviderService
	Voice           *media.VoiceService
	Issue           *issueService
	Agent           *agent.Service
	Runtime         agent.RuntimePort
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
	if rt := p.voiceRuntime(); rt != nil {
		rt.SetLiveStateObserver(func(ms media.LiveVoiceState) {
			if p.deps.Voice != nil {
				p.deps.Voice.SyncFromMediaState(ms)
			}
		})
	}
	return p
}

func (p *mossLivePort) voiceRuntime() *media.VoiceRuntime {
	if p == nil || p.deps.Voice == nil {
		return nil
	}
	return p.deps.Voice.Runtime()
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
	line.enqueue(media.LiveVoiceOutbound{
		Kind:      media.LiveVoiceOutboundSpeech,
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
		line.enqueue(media.LiveVoiceOutbound{
			Kind:    media.LiveVoiceOutboundContextUpdate,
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
		return fmt.Errorf("provider service unavailable")
	}
	apiKey, _, _, ok := p.deps.Provider.EffectiveMossLiveAccount()
	if !ok || strings.TrimSpace(apiKey) == "" {
		return fmt.Errorf("MOSS API key not configured")
	}
	rt := p.voiceRuntime()
	if rt == nil {
		return fmt.Errorf("voice runtime unavailable")
	}
	_, err := rt.StartLive(p, liveVoiceOwnerID)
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
	if actionSess != "" && p.deps.Runtime != nil {
		_ = p.deps.Runtime.CloseSession(ctx, actionSess)
	}
	if rt := p.voiceRuntime(); rt != nil {
		owner := liveVoiceOwnerID
		_ = rt.StopLive(&owner)
	}
	return nil
}

func (p *mossLivePort) State() protocol.CallState {
	rt := p.voiceRuntime()
	if rt == nil {
		return protocol.CallStateIdle
	}
	ms := rt.LiveState("")
	switch ms.Phase {
	case media.LiveVoicePhaseConnecting, media.LiveVoicePhaseReconnecting:
		return protocol.CallStateConnecting
	case media.LiveVoicePhaseLive:
		return protocol.CallStateLive
	case media.LiveVoicePhaseStopping:
		return protocol.CallStateEnding
	default:
		if ms.Problem != nil && strings.TrimSpace(*ms.Problem) != "" {
			return protocol.CallStateError
		}
		return protocol.CallStateIdle
	}
}

func (p *mossLivePort) MuteCall(muted bool) error {
	if rt := p.voiceRuntime(); rt != nil {
		_ = rt.MuteLive(liveVoiceOwnerID, muted)
	}
	return nil
}

func (p *mossLivePort) SayCall(text string) error {
	rt := p.voiceRuntime()
	if rt == nil {
		return fmt.Errorf("voice runtime unavailable")
	}
	_, err := rt.SayLive(liveVoiceOwnerID, text)
	return err
}

// --- media.LiveVoicePort implementation ---

func (p *mossLivePort) Grant() (media.VoiceGrant, error) {
	return media.VoiceGrant{
		Channel: "general",
		UID:     liveVoiceOwnerID,
	}, nil
}

func (p *mossLivePort) MossLine() (media.LiveVoiceLine, error) {
	apiKey, wsURL, modelRaw, ok := p.deps.Provider.EffectiveMossLiveAccount()
	if !ok || strings.TrimSpace(apiKey) == "" {
		return nil, fmt.Errorf("MOSS API key not configured")
	}
	model, err := media.ParseLiveModel(modelRaw)
	if err != nil {
		model = media.DefaultLiveModel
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
		voiceID = media.DefaultVoiceID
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

	setup := media.CallSetup(model).
		WithBaseURL(wsURL).
		WithVoice(voiceID).
		WithClientDelegation().
		WithPersona("小谷", personaPrompt).
		WithInstructions(instructions).
		WithReplyLanguage(replyLang).
		WithScenario(media.ScenarioNormal, "桌面开发与电脑操控协作").
		WithAudioProfile(media.AudioProfileStandard).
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
		p.actionSess = xid.Prefixed("voice-act")
	}
	p.mu.Unlock()
	return line, nil
}

func (p *mossLivePort) Start(channel, uid string) (media.VoiceCall, error) {
	return media.VoiceCall{AgentID: protocol.DefaultOrchestrator, Channel: channel, UID: uid}, nil
}
func (p *mossLivePort) Heard(_, _ string, _ *string) error { return nil }
func (p *mossLivePort) Said(_, _ string) error             { return nil }
func (p *mossLivePort) Stop(_ string) {
	p.setActiveTask("")
}

func registerFastVoiceTools(setup media.Setup) (media.Setup, error) {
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

const maxTranscribeAudioBytes = 4 << 20

type voiceDictationProxy struct {
	provider *setting.ProviderService
	fetcher  media.Fetcher
}

func newVoiceDictationProxy(provider *setting.ProviderService, fetcher media.Fetcher) *voiceDictationProxy {
	return &voiceDictationProxy{provider: provider, fetcher: fetcher}
}

// HTTPHandler serves both stateless raw-WAV transcription (POST /api/v1/voice/transcribe)
// and streaming WebSocket dictation (GET /api/v1/voice/dictate/stream).
func (p *voiceDictationProxy) HTTPHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			p.handleTranscribeHTTP(w, r)
			return
		}
		p.handleStreamWS(w, r)
	})
}

func (p *voiceDictationProxy) handleTranscribeHTTP(w http.ResponseWriter, r *http.Request) {
	audioBytes, err := io.ReadAll(io.LimitReader(r.Body, maxTranscribeAudioBytes+1))
	if err != nil || len(audioBytes) == 0 {
		writeDictationJSONError(w, http.StatusBadRequest, "audio payload is required")
		return
	}
	if len(audioBytes) > maxTranscribeAudioBytes {
		writeDictationJSONError(w, http.StatusRequestEntityTooLarge, "audio chunk exceeds 4 MiB limit")
		return
	}
	if p == nil || p.provider == nil {
		writeDictationJSONError(w, http.StatusServiceUnavailable, "transcription provider service unavailable")
		return
	}
	acct, ok := p.provider.SceneAccount(protocol.ProviderSceneTranscription)
	if !ok || acct == nil || strings.TrimSpace(acct.Key.Expose()) == "" {
		writeDictationJSONError(w, http.StatusServiceUnavailable, "未配置语音转写模型或密钥，请先在设置中配置语音转写")
		return
	}
	apiKey := strings.TrimSpace(acct.Key.Expose())
	model := strings.TrimSpace(acct.Model)
	if model == "" {
		model = protocol.TranscriptionModels[0]
	}
	lang := strings.TrimSpace(r.URL.Query().Get("lang"))

	var text string
	if strings.EqualFold(acct.Provider, "moss") || strings.HasPrefix(model, "moss-transcribe") {
		text, err = media.TranscribeMossWAV(r.Context(), p.fetcher, acct.BaseURL, apiKey, model, audioBytes)
	} else {
		text, err = p.transcribeOpenAICompat(r.Context(), acct.BaseURL, apiKey, model, lang, audioBytes)
	}
	if err != nil {
		writeDictationJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Text     string `json:"text"`
		Provider string `json:"provider,omitempty"`
		Model    string `json:"model,omitempty"`
	}{
		Text:     strings.TrimSpace(text),
		Provider: acct.Provider,
		Model:    model,
	})
}

func writeDictationJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Error string `json:"error"`
	}{Error: msg})
}

func (p *voiceDictationProxy) transcribeOpenAICompat(ctx context.Context, baseURL, apiKey, model, lang string, wav []byte) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	target := base + "/audio/transcriptions"

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "dictation.wav")
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(wav); err != nil {
		return "", err
	}
	_ = mw.WriteField("model", model)
	_ = mw.WriteField("response_format", "json")
	if lang != "" {
		_ = mw.WriteField("language", lang)
	}
	if err := mw.Close(); err != nil {
		return "", err
	}

	headers := [][2]string{
		{"Authorization", "Bearer " + apiKey},
		{"Content-Type", mw.FormDataContentType()},
		{"Accept", "application/json"},
	}

	var status int
	var respBytes []byte
	if p.fetcher != nil {
		resp, err := p.fetcher.Fetch(ctx, media.HTTPRequest{
			Method:  http.MethodPost,
			URL:     target,
			Headers: headers,
			Body:    bytes.NewReader(body.Bytes()),
			Timeout: 30 * time.Second,
		})
		if err != nil {
			return "", err
		}
		defer func() { _ = resp.Body.Close() }()
		status = resp.Status
		respBytes, err = io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if err != nil {
			return "", err
		}
	} else {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body.Bytes()))
		if err != nil {
			return "", err
		}
		for _, h := range headers {
			httpReq.Header.Set(h[0], h[1])
		}
		httpClient := &http.Client{Timeout: 30 * time.Second}
		resp, err := httpClient.Do(httpReq)
		if err != nil {
			return "", err
		}
		defer func() { _ = resp.Body.Close() }()
		status = resp.StatusCode
		respBytes, err = io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		if err != nil {
			return "", err
		}
	}

	if status < 200 || status >= 300 {
		msg := strings.TrimSpace(string(respBytes))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return "", fmt.Errorf("transcription provider returned HTTP %d: %s", status, msg)
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", fmt.Errorf("decode transcription response: %w", err)
	}
	return strings.TrimSpace(parsed.Text), nil
}

func (p *voiceDictationProxy) handleStreamWS(w http.ResponseWriter, r *http.Request) {
	if p == nil || p.provider == nil {
		http.Error(w, "streaming dictation unavailable", http.StatusServiceUnavailable)
		return
	}
	apiKey, wsURL, modelRaw, ok := p.provider.EffectiveMossLiveAccount()
	if !ok || strings.TrimSpace(apiKey) == "" {
		http.Error(w, "MOSS Live key not configured", http.StatusServiceUnavailable)
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()
	conn.SetReadLimit(1 << 20)

	var writeMu sync.Mutex
	sendEvent := func(kind, text string) {
		raw, mErr := json.Marshal(dictation.WSServerEvent{Kind: kind, Text: text})
		if mErr != nil {
			return
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		wctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		_ = conn.Write(wctx, websocket.MessageText, raw)
	}

	pcmCh := make(chan []byte, 64)
	var closePCMOnce sync.Once
	closePCM := func() { closePCMOnce.Do(func() { close(pcmCh) }) }

	proxyCtx, proxyCancel := context.WithCancel(r.Context())
	defer proxyCancel()
	tg := kitcore.NewTaskGroup(proxyCtx)
	defer tg.Shutdown(500 * time.Millisecond)

	upstreamErr := make(chan error, 1)
	tg.Go("voice.dictate.upstream", func(uctx context.Context) {
		upstreamErr <- media.ProxyDictationStream(uctx, wsURL, modelRaw, apiKey, pcmCh, sendEvent)
	})
	tg.Go("voice.dictate.read", func(rctx context.Context) {
		defer closePCM()
		for {
			typ, payload, rerr := conn.Read(rctx)
			if rerr != nil {
				if !errors.Is(rerr, io.EOF) {
					proxyCancel()
				}
				return
			}
			switch typ {
			case websocket.MessageBinary:
				if len(payload) == 0 {
					continue
				}
				cp := append([]byte(nil), payload...)
				select {
				case pcmCh <- cp:
				case <-rctx.Done():
					return
				}
			case websocket.MessageText:
				var ctrl dictation.WSClientControl
				if json.Unmarshal(payload, &ctrl) == nil && ctrl.Type == "stop" {
					return
				}
			}
		}
	})

	if err := <-upstreamErr; err != nil && !errors.Is(err, context.Canceled) {
		sendEvent("error", err.Error())
	}
}
