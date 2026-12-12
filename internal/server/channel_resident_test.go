package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/server/servertest"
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

	// 2. Create a collaboration channel bound to researcher + core-gateway (same model used by WeChat-bound channels).
	desc := "微信绑定研发讨论频道"
	channelID := callServerTyped[string](t, app, protocol.EndpointChannelCreate, protocol.ChannelRequest{
		Name:         "wechat-gateway",
		Description:  &desc,
		Repo:         &repoName,
		Orchestrator: &researcher.Id,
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

	chRow1, err := app.SQL().Channel.GetChannel(context.Background(), channelID)
	if err != nil || chRow1 == nil || chRow1.ResidentSessionID == nil || *chRow1.ResidentSessionID == "" {
		t.Fatalf("expected persisted resident_session_id after Turn 1, got row=%+v err=%v", chRow1, err)
	}
	firstSessionID := *chRow1.ResidentSessionID

	sess1 := callServerTyped[protocol.Session](t, app, protocol.EndpointSessionGet, protocol.SessionGetInput{Id: firstSessionID})
	if sess1.Controller != protocol.SessionControllerChannel {
		t.Fatalf("expected SessionControllerChannel, got %s", sess1.Controller)
	}
	if sess1.Cwd == nil || *sess1.Cwd != repoDir {
		t.Fatalf("expected resident session cwd=%q, got %v", repoDir, sess1.Cwd)
	}

	// 4. Turn 2: user explicitly asks to create an Issue -> reuses exact same resident session & links Issue #1!
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   channelID,
		Text: "聊清楚了，帮我建个 Issue 跟进 429 指数退避改造",
	})
	msgs = waitForChannelMessages(t, app, channelID, 4)
	if !strings.Contains(msgs[3].Text, "已按要求创建工单 #1") {
		t.Fatalf("expected Turn 2 reply referencing #1, got %q", msgs[3].Text)
	}

	chRow2, _ := app.SQL().Channel.GetChannel(context.Background(), channelID)
	if chRow2 == nil || chRow2.ResidentSessionID == nil || *chRow2.ResidentSessionID != firstSessionID {
		t.Fatalf("expected Turn 2 to reuse resident session %q, got %+v", firstSessionID, chRow2)
	}
	issuesAfterTurn2 := callServerTyped[[]protocol.Issue](t, app, protocol.EndpointIssueList, protocol.IssueFilter{})
	if len(issuesAfterTurn2) != 1 || issuesAfterTurn2[0].Number != 1 {
		t.Fatalf("expected Issue #1 created via agent tool linkage, got %+v", issuesAfterTurn2)
	}

	// 5. Turn 3: explicit @评审专家 mention temporarily routes to reviewer without overwriting default resident session.
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.EndpointChannelMessageSend, protocol.SayRequest{
		Id:   channelID,
		Text: "@评审专家 帮我看一眼 #1 的方案风险",
	})
	msgs = waitForChannelMessages(t, app, channelID, 6)
	if !strings.Contains(msgs[5].Text, "评审意见") || msgs[5].From != "agent:"+reviewer.Id {
		t.Fatalf("expected @mention reply from agent:%s, got from=%q text=%q", reviewer.Id, msgs[5].From, msgs[5].Text)
	}
	chRow3, _ := app.SQL().Channel.GetChannel(context.Background(), channelID)
	if chRow3 == nil || chRow3.ResidentSessionID == nil || *chRow3.ResidentSessionID != firstSessionID {
		t.Fatalf("expected @mention override NOT to overwrite default resident_session_id %q, got %+v", firstSessionID, chRow3)
	}

	// 6. Rebinding the channel's default resident agent resets resident_session_id cleanly.
	_ = callServerTyped[any](t, app, protocol.EndpointChannelUpdate, protocol.ChannelUpdateInput{
		Id:           channelID,
		Orchestrator: &reviewer.Id,
	})
	chRow4, _ := app.SQL().Channel.GetChannel(context.Background(), channelID)
	if chRow4 == nil || chRow4.Orchestrator == nil || *chRow4.Orchestrator != reviewer.Id || chRow4.ResidentSessionID != nil {
		t.Fatalf("expected rebinding orchestrator to %q to reset resident_session_id to nil, got %+v", reviewer.Id, chRow4)
	}
}
