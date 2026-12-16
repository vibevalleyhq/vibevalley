package server

import (
	"context"
	"encoding/base64"
	"os"
	"strings"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
)

type stubChannelTurnCapture struct {
	stubChannelLiveRuntime
	sendTurnFn func(ctx context.Context, req svcagent.LiveTurnRequest, sink svcagent.LiveTurnSink) error
}

func (s *stubChannelTurnCapture) SendTurn(ctx context.Context, req svcagent.LiveTurnRequest, sink svcagent.LiveTurnSink) error {
	if s.sendTurnFn != nil {
		return s.sendTurnFn(ctx, req, sink)
	}
	return nil
}

func TestChannelBotAttachmentForwarding(t *testing.T) {
	dir := t.TempDir()
	stubLive := &stubChannelTurnCapture{}

	var mu sync.Mutex
	var receivedAtts []svcagent.LiveAttachment
	var receivedPrompt string
	stubLive.sendTurnFn = func(_ context.Context, req svcagent.LiveTurnRequest, sink svcagent.LiveTurnSink) error {
		mu.Lock()
		receivedAtts = append([]svcagent.LiveAttachment(nil), req.Attachments...)
		receivedPrompt = req.Prompt
		mu.Unlock()
		if sink.OnTextDelta != nil {
			sink.OnTextDelta("已收到截图并完成分析。")
		}
		if sink.OnTurnFinished != nil {
			sink.OnTurnFinished(protocol.OutcomeCompleted, "")
		}
		return nil
	}

	cfg := ConfigForTest(dir)
	cfg.FakeMode = false
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{LiveRuntime: stubLive})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	app.router.d.orch.SetChannelDebounce(0)

	bot := callServerTyped[protocol.Agent](t, app, protocol.EndpointAgentCreate, protocol.Agent{
		Name:        "视觉排查助手",
		Code:        "visionbot",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Enabled:     true,
		Runtime:     "codex",
	})
	chID := callServerTyped[string](t, app, protocol.EndpointChannelCreate, protocol.ChannelRequest{
		Name:         "attach-room",
		Orchestrator: &bot.Id,
	})

	rawImg := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x01, 0x02}
	uploaded := callServerTyped[protocol.Attachment](t, app, protocol.EndpointAttachmentCreate, protocol.AttachmentUpload{
		Name: "crash.png",
		Type: "image/png",
		Data: base64.StdEncoding.EncodeToString(rawImg),
	})
	if uploaded.Id == "" {
		t.Fatalf("expected non-empty attachment id")
	}

	// Send an attachment-only message (empty text) and confirm it dispatches and forwards LiveAttachment.
	attIDs := []string{uploaded.Id}
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:          chID,
		Text:        "",
		Attachments: &attIDs,
	})

	msgs := waitForChannelMessages(t, app, chID, 2)
	if !strings.Contains(msgs[1].Text, "已收到截图并完成分析") {
		t.Fatalf("unexpected bot reply: %+v", msgs[1])
	}

	mu.Lock()
	defer mu.Unlock()
	if len(receivedAtts) != 1 {
		t.Fatalf("expected 1 LiveAttachment forwarded to OAR, got %d (%+v)", len(receivedAtts), receivedAtts)
	}
	if receivedAtts[0].MimeType != "image/png" {
		t.Fatalf("expected mime image/png, got %q", receivedAtts[0].MimeType)
	}
	if _, statErr := os.Stat(receivedAtts[0].Path); statErr != nil {
		t.Fatalf("expected forwarded attachment path %q to exist on disk: %v", receivedAtts[0].Path, statErr)
	}
	if !strings.Contains(receivedPrompt, "crash.png") {
		t.Fatalf("expected prompt to note attached filename crash.png, got %q", receivedPrompt)
	}
}

func TestChannelBotIndependentThreadSessions(t *testing.T) {
	dir := t.TempDir()
	stubLive := &stubChannelTurnCapture{}

	var mu sync.Mutex
	sysPromptBySess := make(map[string]string)
	stubLive.sendTurnFn = func(_ context.Context, req svcagent.LiveTurnRequest, sink svcagent.LiveTurnSink) error {
		mu.Lock()
		if req.Open.AppendSystemPrompt != nil {
			sysPromptBySess[req.Open.SessionID] = *req.Open.AppendSystemPrompt
		}
		mu.Unlock()
		if sink.OnTextDelta != nil {
			sink.OnTextDelta("收到：" + req.Prompt)
		}
		if sink.OnTurnFinished != nil {
			sink.OnTurnFinished(protocol.OutcomeCompleted, "")
		}
		return nil
	}

	cfg := ConfigForTest(dir)
	cfg.FakeMode = false
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{
		LiveRuntime: stubLive,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	app.router.d.orch.SetChannelDebounce(0)

	bot := callServerTyped[protocol.Agent](t, app, protocol.EndpointAgentCreate, protocol.Agent{
		Name:        "后端助手",
		Code:        "be",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Enabled:     true,
		Runtime:     "codex",
	})
	parentID := callServerTyped[string](t, app, protocol.EndpointChannelCreate, protocol.ChannelRequest{
		Name:         "backend-threads",
		Orchestrator: &bot.Id,
	})

	// 1. Post root message in parent channel.
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   parentID,
		Text: "主频道讨论：缓存击穿根因排查",
	})
	parentMsgs := waitForChannelMessages(t, app, parentID, 2)
	rootMsg := parentMsgs[0]

	parentRow, err := app.router.d.channel.GetChannelRow(context.Background(), parentID)
	if err != nil || parentRow == nil || parentRow.ResidentSessionID == nil || *parentRow.ResidentSessionID == "" {
		t.Fatalf("expected parent channel resident session persisted, got %+v err=%v", parentRow, err)
	}
	parentSessID := *parentRow.ResidentSessionID

	// 2. Open a thread off rootMsg and chat inside it.
	threadID := callServerTyped[string](t, app, protocol.EndpointChannelThreadCreate, protocol.ChannelThreadCreateInput{
		Id: rootMsg.Id,
	})
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   threadID,
		Text: "在话题里展开 singleflight 方案",
	})
	_ = waitForChannelMessages(t, app, threadID, 2)

	threadRow, err := app.router.d.channel.GetChannelRow(context.Background(), threadID)
	if err != nil || threadRow == nil || threadRow.ResidentSessionID == nil || *threadRow.ResidentSessionID == "" {
		t.Fatalf("expected thread to persist its own resident session, got %+v err=%v", threadRow, err)
	}
	threadSessID := *threadRow.ResidentSessionID
	if threadSessID == parentSessID {
		t.Fatalf("expected thread session (%s) to be isolated from parent session (%s)", threadSessID, parentSessID)
	}

	// Verify parent session was untouched and thread system prompt includes root message context.
	parentRowAfter, _ := app.router.d.channel.GetChannelRow(context.Background(), parentID)
	if parentRowAfter == nil || parentRowAfter.ResidentSessionID == nil || *parentRowAfter.ResidentSessionID != parentSessID {
		t.Fatalf("parent resident session mutated: %+v", parentRowAfter)
	}
	mu.Lock()
	threadSys := sysPromptBySess[threadSessID]
	mu.Unlock()
	if !strings.Contains(threadSys, "缓存击穿根因排查") {
		t.Fatalf("expected thread system context to include parent root message, got:\n%s", threadSys)
	}
}
