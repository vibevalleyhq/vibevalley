package server

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func TestVivianBot_CronSelfScheduleExecuteAndMemoryGateway(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	clk := kitcore.NewManualClock(time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC).UnixMilli())

	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{
		SkipHomeLock: true,
		Clock:        clk,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	vivianBot := callServerTyped[protocol.Agent](t, app, protocol.OpAgentCreate.ID(), protocol.Agent{
		Id:          "vivian",
		Code:        "vivian",
		Name:        "Vivian",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Enabled:     true,
		Runtime:     "vivian",
	})

	mcp := app.Ports().MCP.(*McpService)
	ctx = mcp.BindBotSessionContext(ctx, "vivian-bot-sess-1", "vivian")
	// Attach a real bot session profile so BindBotSessionContext resolves Profile=vivianBot.Id.
	if err := app.store.SQL.Session.Put(ctx, &protocol.Session{
		Id:         "vivian-bot-sess-1",
		Controller: protocol.SessionControllerChannel,
		Name:       "Vivian Chat",
		Runtime:    "vivian",
		Profile:    &vivianBot.Id,
		Policy:     protocol.ExecutionPolicy{Kind: protocol.ExecutionPolicyKindSandboxDir},
		Phase:      protocol.NewPhaseResting(),
		HiredAt:    clk.Now().UnixMilli(),
	}, false); err != nil {
		t.Fatalf("save vivian session: %v", err)
	}
	ctx = mcp.BindBotSessionContext(ctx, "vivian-bot-sess-1", "vivian")
	hdrs := map[string]string{}

	// 1. Progressive disclosure: inspect cron_create, cron_list, memory_save, memory_list.
	batchArgs := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"tools":["cron/cron_create","cron/cron_list","memory/memory_save","memory/memory_list"]}}}`
	if txt, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", batchArgs).Body); isErr {
		t.Fatalf("inspect bot tools failed: %s", txt)
	}

	// 2. Vivian saves a durable long-term memory and lists it back.
	saveMem := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"memory","tool":"memory_save","args":{"text":"User prefers concise Chinese daily digests."}}}}`
	if txt, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", saveMem).Body); isErr || !strings.Contains(txt, "concise Chinese") {
		t.Fatalf("memory_save failed: isErr=%v text=%s", isErr, txt)
	}
	listMem := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"memory","tool":"memory_list","args":{}}}}`
	if txt, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", listMem).Body); isErr || !strings.Contains(txt, "concise Chinese") {
		t.Fatalf("memory_list failed: isErr=%v text=%s", isErr, txt)
	}

	// 3. Vivian schedules a one-off cron 60 seconds in the future.
	dueAt := clk.Now().Add(time.Minute).UnixMilli()
	createCron := fmt.Sprintf(
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"cron","tool":"cron_create","args":{"name":"Morning check","text":"Summarize open tasks","channel":"general","when":{"kind":"once","at":%d}}}}}`,
		dueAt,
	)
	if txt, isErr := decodeToolCallReply(t, mcp.HandleHTTP(ctx, hdrs, "", createCron).Body); isErr || !strings.Contains(txt, "Morning check") {
		t.Fatalf("cron_create failed: isErr=%v text=%s", isErr, txt)
	}

	// Not due yet: RunDueCrons dispatches 0.
	if n := app.orch.RunDueCrons(ctx); n != 0 {
		t.Fatalf("expected 0 due crons before scheduled time, got %d", n)
	}

	// Advance clock past dueAt: RunDueCrons dispatches 1 and disables the one-off cron.
	clk.Advance(2 * time.Minute)
	if n := app.orch.RunDueCrons(ctx); n != 1 {
		t.Fatalf("expected 1 due cron dispatched, got %d", n)
	}
	// Second tick must not double-fire.
	if n := app.orch.RunDueCrons(ctx); n != 0 {
		t.Fatalf("expected 0 due crons on second tick, got %d", n)
	}
	crons := mcp.crons.List(ctx)
	if len(crons) != 1 || crons[0].Enabled || crons[0].LastRun == nil {
		t.Fatalf("expected one-off cron disabled with LastRun set, got %+v", crons)
	}

	// 4. Multi-@mention extraction preserves order, deduplicates real profiles, and ignores ghost @orchestrator.
	mentions := mcp.agents.ExtractExplicitAgentMentions(ctx, "Hey @orchestrator @vivian and @agent:vivian please check")
	if len(mentions) != 1 || mentions[0].Id != vivianBot.Id {
		t.Fatalf("expected 1 deduplicated mention of %s (ignoring ghost orchestrator), got %+v", vivianBot.Id, mentions)
	}

	// 5. Heartbeat pre-check alerts once for an issue with questions, then deduplicates.
	applied, apiErr := mcp.issues.Create(ctx, protocol.IssueRequest{Title: "Need decision"})
	if apiErr != nil {
		t.Fatalf("create issue: %v", apiErr)
	}
	issCopy := applied.Issue
	issCopy.Questions = []protocol.Question{{Question: "Ship today?"}}
	if err := app.store.SQL.Issue.Put(ctx, &issCopy); err != nil {
		t.Fatalf("put issue questions: %v", err)
	}
	alerts1 := app.orch.collectHeartbeatAlerts(ctx, clk.Now().UnixMilli())
	if len(alerts1) != 1 || !strings.Contains(alerts1[0], "Need decision") {
		t.Fatalf("expected 1 heartbeat alert, got %+v", alerts1)
	}
	alerts2 := app.orch.collectHeartbeatAlerts(ctx, clk.Now().Add(time.Minute).UnixMilli())
	if len(alerts2) != 0 {
		t.Fatalf("expected deduplicated heartbeat alerts on repeat sweep, got %+v", alerts2)
	}
}
