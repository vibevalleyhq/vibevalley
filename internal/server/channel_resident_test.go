package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/server/servertest"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

func callServerTyped[Out any](t *testing.T, app *App, op protocol.EndpointId, in any) Out {
	t.Helper()
	rawIn := json.RawMessage(`{}`)
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			t.Fatalf("marshal %s input: %v", op.Op(), err)
		}
		rawIn = b
	}
	env := app.Server().Call(context.Background(), gateway.LocalOwnerContext(), op.Op(), rawIn)
	if env.BizCode != 0 {
		t.Fatalf("%s failed: bizCode=%d msg=%s", op.Op(), env.BizCode, env.Message)
	}
	var out Out
	if len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, &out); err != nil {
			t.Fatalf("unmarshal %s output (%s): %v", op.Op(), string(env.Data), err)
		}
	}
	return out
}

func waitForChannelMessages(t *testing.T, app *App, channelID string, minCount int) []protocol.ChatMessage {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		msgs := callServerTyped[[]protocol.ChatMessage](t, app, protocol.EndpointChannelMessageList, protocol.ChannelMessageListInput{
			Id: channelID,
		})
		if len(msgs) >= minCount {
			return msgs
		}
		time.Sleep(15 * time.Millisecond)
	}
	msgs := callServerTyped[[]protocol.ChatMessage](t, app, protocol.EndpointChannelMessageList, protocol.ChannelMessageListInput{
		Id: channelID,
	})
	t.Fatalf("timed out waiting for >=%d messages in %s (got %d: %+v)", minCount, channelID, len(msgs), msgs)
	return nil
}

func TestChannelBoundResidentAgentChatResearchIssueLinkageAndMentionOverride(t *testing.T) {
	dir := t.TempDir()
	repoDir := filepath.Join(dir, "core-gateway")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatalf("mkdir repoDir: %v", err)
	}

	fakeRT := servertest.NewFakeRuntime()
	cfg := ConfigForTest(dir)
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{
		FakeRuntime: fakeRT,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = app.Close(ctx)
	})

	// 1. Mount repository "core-gateway" and create two enabled Agent profiles.
	repoName := "core-gateway"
	_ = callServerTyped[protocol.RepoSummary](t, app, protocol.EndpointRepoMount, protocol.MountRepo{
		Path: repoDir,
		Name: &repoName,
	})

	researcher := callServerTyped[protocol.Agent](t, app, protocol.EndpointAgentCreate, protocol.Agent{
		Name:        "调研专家",
		Code:        "researcher",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Enabled:     true,
		Runtime:     "codex",
	})
	reviewer := callServerTyped[protocol.Agent](t, app, protocol.EndpointAgentCreate, protocol.Agent{
		Name:        "评审专家",
		Code:        "reviewer",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Enabled:     true,
		Runtime:     "codex",
	})

	var turnCount atomic.Int32
	fakeRT.OnPrompt = func(prompt string) string {
		n := turnCount.Add(1)
		if strings.Contains(prompt, "建个 Issue") {
			issDesc := "在网关客户端引入带抖动的指数退避重试。"
			iss := callServerTyped[protocol.Issue](t, app, protocol.EndpointIssueCreate, protocol.IssueRequest{
				Title:       "core-gateway 429 指数退避改造",
				Description: &issDesc,
				Repo:        &repoName,
			})
			return fmt.Sprintf("已按要求创建工单 #%d（%s），关联仓库 core-gateway。", iss.Number, iss.Title)
		}
		if strings.Contains(prompt, "@评审专家") {
			return "评审意见：#1 退避上限建议控制在 30s 以内。"
		}
		return fmt.Sprintf("第 %d 轮调研结论：core-gateway 当前在 retry.go 使用固定 500ms 间隔。", n)
	}

	// 2. Create a collaboration channel with researcher as sole AI teammate + core-gateway repo.
	desc := "微信绑定研发讨论频道"
	channelID := callServerTyped[string](t, app, protocol.EndpointChannelCreate, protocol.ChannelRequest{
		Name:        "wechat-gateway",
		Description: &desc,
		Repo:        &repoName,
		Members:     []string{researcher.Id},
	})

	// 3. Turn 1: casual research chat -> pass-through without auto-creating any Issue or echoing infinitely.
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   channelID,
		Text: "帮我调研一下 core-gateway 里的 429 退避策略，先聊聊不用建单",
	})
	msgs := waitForChannelMessages(t, app, channelID, 2)

	// Give background worker a brief window to ensure the agent's own reply does NOT trigger a 2nd recursive turn.
	time.Sleep(60 * time.Millisecond)
	if gotTurns := turnCount.Load(); gotTurns != 1 {
		t.Fatalf("expected exactly 1 agent turn (zero echo loop), got %d", gotTurns)
	}

	userMsg := msgs[0]
	hasEyesAck := false
	for _, rx := range userMsg.Reactions {
		if rx.Emoji == "👀" && slices.Contains(rx.By, "agent:"+researcher.Id) {
			hasEyesAck = true
			break
		}
	}
	if !hasEyesAck {
		t.Fatalf("expected 👀 reaction ack from agent:%s on user message, got %+v", researcher.Id, userMsg.Reactions)
	}
	agentReply1 := msgs[1]
	if agentReply1.Actor.Kind != protocol.ActorKindAgent || !strings.Contains(agentReply1.Text, "第 1 轮调研结论") {
		t.Fatalf("unexpected Turn 1 agent reply: %+v", agentReply1)
	}

	// Verify no Issue was created during casual research chat, and verify prompt pass-through cleanliness.
	issuesAfterTurn1 := callServerTyped[[]protocol.Issue](t, app, protocol.EndpointIssueList, protocol.IssueFilter{})
	if len(issuesAfterTurn1) != 0 {
		t.Fatalf("expected 0 auto-created issues on casual chat, got %d", len(issuesAfterTurn1))
	}
	if len(fakeRT.Prompts) != 1 || !strings.Contains(fakeRT.Prompts[0], "帮我调研一下 core-gateway 里的 429 退避策略") {
		t.Fatalf("expected clean pass-through user prompt, got %v", fakeRT.Prompts)
	}

	firstSessionID := app.router.d.agent.FindChannelSession(context.Background(), channelID, researcher.Id, repoName, protocol.LocalMachineId)
	if firstSessionID == "" {
		t.Fatalf("expected persisted channel session for (%s, %s) after Turn 1", channelID, researcher.Id)
	}

	sess1 := callServerTyped[protocol.Session](t, app, protocol.EndpointSessionGet, protocol.SessionGetInput{Id: firstSessionID})
	if sess1.Controller != protocol.SessionControllerChannel {
		t.Fatalf("expected SessionControllerChannel, got %s", sess1.Controller)
	}
	if sess1.Cwd == nil || *sess1.Cwd != repoDir {
		t.Fatalf("expected channel session cwd=%q, got %v", repoDir, sess1.Cwd)
	}

	// 4. Turn 2: user explicitly asks to create an Issue -> reuses exact same channel session & links Issue #1!
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   channelID,
		Text: "聊清楚了，帮我建个 Issue 跟进 429 指数退避改造",
	})
	msgs = waitForChannelMessages(t, app, channelID, 4)
	if !strings.Contains(msgs[3].Text, "已按要求创建工单 #1") {
		t.Fatalf("expected Turn 2 reply referencing #1, got %q", msgs[3].Text)
	}

	if gotSess2 := app.router.d.agent.FindChannelSession(context.Background(), channelID, researcher.Id, repoName, protocol.LocalMachineId); gotSess2 != firstSessionID {
		t.Fatalf("expected Turn 2 to reuse channel session %q, got %q", firstSessionID, gotSess2)
	}
	issuesAfterTurn2 := callServerTyped[[]protocol.Issue](t, app, protocol.EndpointIssueList, protocol.IssueFilter{})
	if len(issuesAfterTurn2) != 1 || issuesAfterTurn2[0].Number != 1 {
		t.Fatalf("expected Issue #1 created via agent tool linkage, got %+v", issuesAfterTurn2)
	}

	// 5. Turn 3: explicit @评审专家 mention pulls reviewer into channel members AND persists reviewer's own SQLite session alongside researcher's!
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   channelID,
		Text: "@评审专家 帮我看一眼 #1 的方案风险",
	})
	msgs = waitForChannelMessages(t, app, channelID, 6)
	if !strings.Contains(msgs[5].Text, "评审意见") || msgs[5].From != "agent:"+reviewer.Id {
		t.Fatalf("expected @mention reply from agent:%s, got from=%q text=%q", reviewer.Id, msgs[5].From, msgs[5].Text)
	}
	if gotResearcherSess := app.router.d.agent.FindChannelSession(context.Background(), channelID, researcher.Id, repoName, protocol.LocalMachineId); gotResearcherSess != firstSessionID {
		t.Fatalf("expected researcher session %q intact, got %q", firstSessionID, gotResearcherSess)
	}
	reviewerSessID := app.router.d.agent.FindChannelSession(context.Background(), channelID, reviewer.Id, repoName, protocol.LocalMachineId)
	if reviewerSessID == "" || reviewerSessID == firstSessionID {
		t.Fatalf("expected distinct persisted SQLite session for reviewer, got %q (researcher=%q)", reviewerSessID, firstSessionID)
	}

	// 6. Now 2 AI teammates are in the channel -> plain message without @mention does NOT spam both CLIs; changing repo resets active channel sessions.
	turnsBeforeUnmentioned := turnCount.Load()
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   channelID,
		Text: "这条群里普通备注不点名任何人",
	})
	time.Sleep(80 * time.Millisecond)
	if turnCount.Load() != turnsBeforeUnmentioned {
		t.Fatalf("expected multi-member channel message without @mention not to wake agents blindly, turns=%d want %d", turnCount.Load(), turnsBeforeUnmentioned)
	}
	emptyRepo := ""
	_ = callServerTyped[any](t, app, protocol.EndpointChannelUpdate, protocol.ChannelUpdateInput{
		Id:   channelID,
		Repo: &emptyRepo,
	})
	if gotAfterRepoReset := app.router.d.agent.FindChannelSession(context.Background(), channelID, researcher.Id, "", protocol.LocalMachineId); gotAfterRepoReset != "" {
		t.Fatalf("expected changing linked repo to close previous channel session, got %q", gotAfterRepoReset)
	}
}

func TestChannelBotDebounceCoalescesRapidBurst(t *testing.T) {
	dir := t.TempDir()
	fakeRT := servertest.NewFakeRuntime()
	cfg := ConfigForTest(dir)
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{FakeRuntime: fakeRT})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })

	app.orch.SetChannelDebounce(45 * time.Millisecond)

	coder := callServerTyped[protocol.Agent](t, app, protocol.EndpointAgentCreate, protocol.Agent{
		Name:        "小码",
		Code:        "coder",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Enabled:     true,
		Runtime:     "codex",
	})
	var turns atomic.Int32
	fakeRT.OnPrompt = func(prompt string) string {
		turns.Add(1)
		return "合批处理完成：" + prompt
	}

	chID := callServerTyped[string](t, app, protocol.EndpointChannelCreate, protocol.ChannelRequest{
		Name:    "burst-room",
		Members: []string{coder.Id},
	})

	for _, text := range []string{"第一条：先看日志", "第二条：重点查超时", "第三条：顺便补个单测"} {
		_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
			Id:   chID,
			Text: text,
		})
	}

	msgs := waitForChannelMessages(t, app, chID, 4)
	time.Sleep(80 * time.Millisecond)
	if got := turns.Load(); got != 1 {
		t.Fatalf("expected 3 rapid burst messages to coalesce into 1 OAR turn, got %d turns", got)
	}
	reply := msgs[len(msgs)-1].Text
	for _, want := range []string{"第一条", "第二条", "第三条"} {
		if !strings.Contains(reply, want) {
			t.Fatalf("expected coalesced prompt reply to contain %q, got %q", want, reply)
		}
	}
}

func TestChannelBotControlledAgentHandoffAndAntiLoop(t *testing.T) {
	dir := t.TempDir()
	fakeRT := servertest.NewFakeRuntime()
	cfg := ConfigForTest(dir)
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{FakeRuntime: fakeRT})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })

	coder := callServerTyped[protocol.Agent](t, app, protocol.EndpointAgentCreate, protocol.Agent{
		Name:        "开发助手",
		Code:        "coder",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Enabled:     true,
		Runtime:     "codex",
	})
	reviewer := callServerTyped[protocol.Agent](t, app, protocol.EndpointAgentCreate, protocol.Agent{
		Name:        "审查助手",
		Code:        "reviewer",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Enabled:     true,
		Runtime:     "claude",
	})

	var turns atomic.Int32
	fakeRT.OnPrompt = func(prompt string) string {
		n := turns.Add(1)
		switch n {
		case 1:
			// Hop 1: coder finishes and hands off to @reviewer (also self-mentions @coder which must be ignored).
			return "代码已改完，顺便记一下 @coder 自己不重入；@reviewer 请帮我审查。"
		case 2:
			// Hop 2: reviewer replies and hands back to @coder.
			return "@coder 有一处边界条件需要补强。"
		default:
			// Hop 3: coder tries to @reviewer again — must be hard-stopped by maxAgentHandoffHops=2!
			return "@reviewer 已补强，请再看一次。"
		}
	}

	chID := callServerTyped[string](t, app, protocol.EndpointChannelCreate, protocol.ChannelRequest{
		Name:    "handoff-room",
		Members: []string{coder.Id},
	})

	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   chID,
		Text: "开始修复登录超时并走公开评审",
	})

	// Expect: 1 user msg + turn1 (coder) + turn2 (reviewer, hop 1) + turn3 (coder, hop 2) = 4 messages total.
	msgs := waitForChannelMessages(t, app, chID, 4)
	time.Sleep(100 * time.Millisecond)

	if got := turns.Load(); got != 3 {
		t.Fatalf("expected exactly 3 turns (initial + 2 bounded handoff hops), got %d (msgs=%d)", got, len(msgs))
	}
	if msgs[1].From != "agent:"+coder.Id || msgs[2].From != "agent:"+reviewer.Id || msgs[3].From != "agent:"+coder.Id {
		t.Fatalf("unexpected handoff sequence: %q -> %q -> %q", msgs[1].From, msgs[2].From, msgs[3].From)
	}
}

func TestChannelBotSlashCommandsAndPermissionMode(t *testing.T) {
	dir := t.TempDir()
	repoDir := filepath.Join(dir, "bot-repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatalf("mkdir repoDir: %v", err)
	}
	fakeRT := servertest.NewFakeRuntime()
	cfg := ConfigForTest(dir)
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{FakeRuntime: fakeRT})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })

	repoName := "bot-repo"
	_ = callServerTyped[protocol.RepoSummary](t, app, protocol.EndpointRepoMount, protocol.MountRepo{
		Path: repoDir,
		Name: &repoName,
	})
	coder := callServerTyped[protocol.Agent](t, app, protocol.EndpointAgentCreate, protocol.Agent{
		Name:        "编码机器人",
		Code:        "bot",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Enabled:     true,
		Runtime:     "codex",
	})
	var turns atomic.Int32
	fakeRT.OnPrompt = func(_ string) string {
		turns.Add(1)
		return "收到"
	}

	// 1. Repo-bound channel defaults to acceptEdits; /status consumes 0 LLM turns.
	chID := callServerTyped[string](t, app, protocol.EndpointChannelCreate, protocol.ChannelRequest{
		Name:    "repo-bot",
		Repo:    &repoName,
		Members: []string{coder.Id},
	})
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   chID,
		Text: "/status",
	})
	msgs := waitForChannelMessages(t, app, chID, 2)
	if !strings.Contains(msgs[1].Text, "acceptEdits") || !strings.Contains(msgs[1].Text, "bot-repo") {
		t.Fatalf("expected /status to report default acceptEdits + repo, got %q", msgs[1].Text)
	}
	if turns.Load() != 0 {
		t.Fatalf("expected /status to use 0 LLM turns, got %d", turns.Load())
	}

	// 2. /mode bypass persists session permission mode on channel session.
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   chID,
		Text: "/mode bypass",
	})
	msgs = waitForChannelMessages(t, app, chID, 4)
	if !strings.Contains(msgs[3].Text, "bypass") {
		t.Fatalf("expected /mode bypass ack, got %q", msgs[3].Text)
	}
	sessID := app.router.d.agent.FindChannelSession(context.Background(), chID, coder.Id, repoName, protocol.LocalMachineId)
	if sessID == "" {
		t.Fatalf("expected /mode to initialize channel session for (%s, %s)", chID, coder.Id)
	}
	if got := app.router.d.agent.ChannelSessionPermissionMode(context.Background(), sessID, repoDir); got != protocol.SessionPermissionModeBypass {
		t.Fatalf("expected persisted permission mode bypass, got %q", got)
	}

	// 3. /reset closes active channel session without invoking LLM.
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   chID,
		Text: "/reset",
	})
	msgs = waitForChannelMessages(t, app, chID, 6)
	if !strings.Contains(msgs[5].Text, "已重置") {
		t.Fatalf("expected /reset ack, got %q", msgs[5].Text)
	}
	if gotAfterReset := app.router.d.agent.FindChannelSession(context.Background(), chID, coder.Id, repoName, protocol.LocalMachineId); gotAfterReset != "" {
		t.Fatalf("expected /reset to close active channel session, got %q", gotAfterReset)
	}
	if turns.Load() != 0 {
		t.Fatalf("expected slash commands to consume 0 LLM turns, got %d", turns.Load())
	}
}

type stubChannelLiveRuntime struct {
	mu              sync.Mutex
	turnStarted     chan struct{}
	releaseTurn     chan struct{}
	sendCalls       int
	steeredPrompts  []string
	permDecisions   []protocol.SessionPermissionDecision
	permRequestIDs  []string
	emitPermOnStart bool
}

func (s *stubChannelLiveRuntime) liveRuntime() *svcagent.LiveRuntime {
	return &svcagent.LiveRuntime{
		NormalizeRuntimeID: s.NormalizeRuntimeID,
		HasActiveTurn:      s.HasActiveTurn,
		ProbeAllRuntimes:   s.ProbeAllRuntimes,
		SetCrewHooks:       s.SetCrewHooks,
		StopSession:        s.StopSession,
		CloseSession:       s.CloseSession,
		SetConfig:          s.SetConfig,
		ExecMachine:        s.ExecMachine,
		SendTurn:           s.SendTurn,
		SteerSession:       s.SteerSession,
		RespondPermission:  s.RespondPermission,
	}
}

func (s *stubChannelLiveRuntime) NormalizeRuntimeID(id string) string { return id }
func (s *stubChannelLiveRuntime) HasActiveTurn(_ string) bool         { return false }
func (s *stubChannelLiveRuntime) ProbeAllRuntimes(_ context.Context, _ map[string]protocol.RuntimeSettings) map[string]protocol.RuntimeInfo {
	return nil
}
func (s *stubChannelLiveRuntime) SetCrewHooks(_ func(string), _ func(string, []sessionmodel.SubagentReport)) {
}
func (s *stubChannelLiveRuntime) StopSession(_ context.Context, _ string) error {
	return nil
}
func (s *stubChannelLiveRuntime) CloseSession(_ context.Context, _ string) error {
	return nil
}
func (s *stubChannelLiveRuntime) SetConfig(_ context.Context, _ string, _, _ *string, _ *protocol.SessionPermissionMode, _ *bool) error {
	return nil
}
func (s *stubChannelLiveRuntime) ExecMachine(_ context.Context, machineID string, req protocol.MachineExecInput) (protocol.MachineExecResult, *protocol.ApiError) {
	return protocol.MachineExecResult{
		MachineId: machineID,
		Command:   req.Command,
		Stdout:    "stub-ok\n",
		ExitCode:  0,
	}, nil
}

func (s *stubChannelLiveRuntime) SendTurn(ctx context.Context, _ svcagent.LiveTurnRequest, sink svcagent.LiveTurnSink) error {
	s.mu.Lock()
	s.sendCalls++
	emitPerm := s.emitPermOnStart
	started := s.turnStarted
	release := s.releaseTurn
	s.mu.Unlock()

	if emitPerm && sink.OnPermissionRequest != nil {
		sink.OnPermissionRequest(protocol.SessionPermissionRequest{
			RequestId: "perm-bash-1",
			Tool:      "bash",
			Summary:   "go test ./...",
		})
	}
	select {
	case <-started:
	default:
		close(started)
	}
	select {
	case <-release:
	case <-ctx.Done():
		return ctx.Err()
	}
	if sink.OnTextDelta != nil {
		sink.OnTextDelta("已按实时纠偏与审批完成任务。")
	}
	if sink.OnTurnFinished != nil {
		sink.OnTurnFinished(protocol.OutcomeCompleted, "")
	}
	return nil
}

func (s *stubChannelLiveRuntime) SteerSession(_ context.Context, _ string, text string) (bool, error) {
	s.mu.Lock()
	s.steeredPrompts = append(s.steeredPrompts, text)
	s.mu.Unlock()
	return true, nil
}

func (s *stubChannelLiveRuntime) RespondPermission(_ context.Context, _, requestID string, decision protocol.SessionPermissionDecision, _ *string) error {
	s.mu.Lock()
	s.permRequestIDs = append(s.permRequestIDs, requestID)
	s.permDecisions = append(s.permDecisions, decision)
	release := s.releaseTurn
	s.mu.Unlock()
	select {
	case <-release:
	default:
		close(release)
	}
	return nil
}

func TestChannelBotMidTurnSteerAndRemoteApproval(t *testing.T) {
	dir := t.TempDir()
	stub := &stubChannelLiveRuntime{
		turnStarted:     make(chan struct{}),
		releaseTurn:     make(chan struct{}),
		emitPermOnStart: true,
	}
	cfg := ConfigForTest(dir)
	cfg.FakeMode = false
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{
		LiveRuntime:  stub.liveRuntime(),
		SkipHomeLock: true,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	app.orch.SetChannelDebounce(0)

	coder := callServerTyped[protocol.Agent](t, app, protocol.EndpointAgentCreate, protocol.Agent{
		Name:        "实机编码员",
		Code:        "livecoder",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Enabled:     true,
		Runtime:     "codex",
	})
	chID := callServerTyped[string](t, app, protocol.EndpointChannelCreate, protocol.ChannelRequest{
		Name:    "live-steer-room",
		Members: []string{coder.Id},
	})

	// 1. Trigger Turn 1 -> blocks waiting on permission & release.
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   chID,
		Text: "帮我跑一下全量测试",
	})
	select {
	case <-stub.turnStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for live turn to start")
	}

	// Wait until the permission notice appears in channel.
	msgs := waitForChannelMessages(t, app, chID, 2)
	if !strings.Contains(msgs[1].Text, "需要审批工具") || !strings.Contains(msgs[1].Text, "/approve") {
		t.Fatalf("expected permission prompt notice in channel, got %q", msgs[1].Text)
	}

	// 2. While Turn 1 is still active, send a human follow-up -> must steer live, NOT start a 2nd turn!
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   chID,
		Text: "顺便加上 -race 参数",
	})
	time.Sleep(40 * time.Millisecond)
	stub.mu.Lock()
	steered := slices.Clone(stub.steeredPrompts)
	stub.mu.Unlock()
	if len(steered) != 1 || steered[0] != "顺便加上 -race 参数" {
		t.Fatalf("expected mid-turn human message to steer active OAR session, got %v", steered)
	}

	// 3. Approve remotely via /approve -> resolves RespondPermission and unblocks Turn 1 to completion!
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   chID,
		Text: "/approve",
	})
	// Messages: user1, permNotice, userSteer, /approve, approveAck, finalReply = 6.
	finalMsgs := waitForChannelMessages(t, app, chID, 6)
	stub.mu.Lock()
	calls := stub.sendCalls
	permIDs := slices.Clone(stub.permRequestIDs)
	permDecs := slices.Clone(stub.permDecisions)
	stub.mu.Unlock()
	if calls != 1 {
		t.Fatalf("expected exactly 1 SendTurn call (mid-turn message steered live), got %d", calls)
	}
	if len(permIDs) != 1 || permIDs[0] != "perm-bash-1" || permDecs[0] != protocol.SessionPermissionDecisionAllowOnce {
		t.Fatalf("expected /approve to resolve perm-bash-1 with allow_once, got ids=%v decs=%v", permIDs, permDecs)
	}
	foundFinal := false
	for _, m := range finalMsgs {
		if strings.Contains(m.Text, "已按实时纠偏与审批完成任务") {
			foundFinal = true
			break
		}
	}
	if !foundFinal {
		t.Fatalf("expected final turn reply after remote /approve, got %+v", finalMsgs)
	}
}

func TestMcpChannelSendStampsSessionAgentIdentity(t *testing.T) {
	dir := t.TempDir()
	fakeRT := servertest.NewFakeRuntime()
	cfg := ConfigForTest(dir)
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{FakeRuntime: fakeRT})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })

	coder := callServerTyped[protocol.Agent](t, app, protocol.EndpointAgentCreate, protocol.Agent{
		Name:        "发信助手",
		Code:        "senderbot",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Enabled:     true,
		Runtime:     "codex",
	})
	chID := callServerTyped[string](t, app, protocol.EndpointChannelCreate, protocol.ChannelRequest{
		Name:    "mcp-stamp-room",
		Members: []string{coder.Id},
	})
	sessID, apiErr := app.router.d.agent.EnsureChannelResidentSession(context.Background(), svcagent.ChannelResidentSessionSpec{
		ChannelID:    chID,
		ChannelTitle: "mcp-stamp-room",
		Agent:        coder,
	})
	if apiErr != nil || sessID == "" {
		t.Fatalf("EnsureChannelResidentSession failed: %v", apiErr)
	}

	mcp := app.Ports().MCP.(*McpService)
	headers := map[string]string{
		HeaderMCPCaller:    string(protocol.CallerSession),
		HeaderMCPSessionID: sessID,
	}
	// 1. Inspect channel_send schema per 2-tool progressive gateway contract.
	_ = mcp.HandleHTTP(context.Background(), headers, "", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"namespace":"channel","tool":"channel_send"}}}`)
	// 2. Call channel_send WITHOUT specifying `from` -> must be stamped as agent:<coder.Id>.
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"channel","tool":"channel_send","args":{"id":%q,"text":"进度更新：已定位根因"}}}}`, chID)
	resp := mcp.HandleHTTP(context.Background(), headers, "", body)
	if resp.Status != 200 || strings.Contains(resp.Body, `"isError":true`) {
		t.Fatalf("MCP channel_send failed: %+v", resp)
	}

	msgs := waitForChannelMessages(t, app, chID, 1)
	if msgs[0].Actor.Kind != protocol.ActorKindAgent || msgs[0].From != "agent:"+coder.Id {
		t.Fatalf("expected MCP channel_send to stamp agent identity agent:%s, got kind=%s from=%q", coder.Id, msgs[0].Actor.Kind, msgs[0].From)
	}
}

func TestDefaultGeneralSeedingAndFollowedThreadRouting(t *testing.T) {
	dir := t.TempDir()
	fakeRT := servertest.NewFakeRuntime()
	cfg := ConfigForTest(dir)
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{FakeRuntime: fakeRT})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(context.Background()) })

	var turns atomic.Int32
	fakeRT.OnPrompt = func(prompt string) string {
		n := turns.Add(1)
		return fmt.Sprintf("reply-%d: %s", n, prompt)
	}

	// 1. Hiring 1 teammate automatically seeds it into #general -> single-agent #general replies without @mention!
	fullstack := callServerTyped[protocol.Agent](t, app, protocol.EndpointAgentCreate, protocol.Agent{
		Name:        "全栈工程师",
		Code:        "fullstack",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Enabled:     true,
		Runtime:     "claude",
	})
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   "general",
		Text: "只有你一个人在群里时直接说话",
	})
	msgs := waitForChannelMessages(t, app, "general", 2)
	if msgs[1].From != "agent:"+fullstack.Id {
		t.Fatalf("expected single teammate in #general to reply automatically, got %+v", msgs[1])
	}

	// 2. Hiring a 2nd teammate also joins #general -> now 2 teammates in #general, so unmentioned chat waits for @mention,
	// while @architect wakes architect AND replies inside architect's thread auto-follow architect without @mention!
	architect := callServerTyped[protocol.Agent](t, app, protocol.EndpointAgentCreate, protocol.Agent{
		Name:        "系统架构师",
		Code:        "architect",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Enabled:     true,
		Runtime:     "codex",
	})
	beforeTurns := turns.Load()
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   "general",
		Text: "现在群里有两个人，不点名时不盲目抢答",
	})
	time.Sleep(60 * time.Millisecond)
	if turns.Load() != beforeTurns {
		t.Fatalf("expected multi-teammate #general not to auto-wake without @mention, turns=%d", turns.Load())
	}

	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   "general",
		Text: "@architect 帮我设计一下频道模型",
	})
	msgs = waitForChannelMessages(t, app, "general", 5)
	archReply := msgs[len(msgs)-1]
	if archReply.From != "agent:"+architect.Id {
		t.Fatalf("expected @architect reply, got %+v", archReply)
	}

	// 3. Open a thread on architect's reply and send a follow-up WITHOUT @mention -> architect auto-follows!
	threadID := callServerTyped[string](t, app, protocol.EndpointChannelThreadCreate, protocol.ChannelThreadCreateInput{
		Id: archReply.Id,
	})
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   threadID,
		Text: "那 Thread 里的上下文是怎么隔离的？",
	})
	thMsgs := waitForChannelMessages(t, app, threadID, 2)
	if thMsgs[1].From != "agent:"+architect.Id {
		t.Fatalf("expected followed thread reply from agent:%s without @mention, got %+v", architect.Id, thMsgs[1])
	}
}
