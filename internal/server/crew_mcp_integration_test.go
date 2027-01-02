package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/pkg/db"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

func TestMcpCrewHeterogeneousOrchestrationAndV1CrewEndpoints(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()

	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{
		SkipHomeLock: true,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()
	app.mcpEP.Store(&mcpEndpoint{url: "http://127.0.0.1:18787/mcp", token: "test", port: 18787})

	// Register two deterministic heterogeneous OAR runtimes ("minimax-code" + "codex") into the live bridge.
	inTok, outTok := uint64(420), uint64(180)
	mcodeScript := oar.NewScript().
		Turn([]oar.Step{
			oar.StepThinking("Drafting Go component structure..."),
			oar.StepEmitEvent(oarcore.EventKind{
				Type:  oarcore.EventToolCallStarted,
				ID:    "tc-1",
				Name:  "write_file",
				Input: json.RawMessage(`{"path":"card.go"}`),
			}),
			oar.StepEmitEvent(oarcore.EventKind{
				Type:   oarcore.EventToolCallFinished,
				ID:     "tc-1",
				OK:     true,
				Output: "created card.go",
			}),
			oar.StepText("Initial component structure written in card.go."),
			oar.StepEmitEvent(oarcore.EventKind{
				Type:   oarcore.EventTurnFinished,
				Reason: oarcore.StopCompleted,
				Usage:  oarcore.Usage{InputTokens: &inTok, OutputTokens: &outTok},
			}),
		})
	codexScript := oar.NewScript().
		Turn([]oar.Step{
			oar.StepText("Palette contrast tuned to WCAG AAA."),
			oar.StepEmitEvent(oarcore.EventKind{
				Type:   oarcore.EventTurnFinished,
				Reason: oarcore.StopCompleted,
				Usage:  oarcore.Usage{InputTokens: &inTok, OutputTokens: &outTok},
			}),
		}).
		Turn([]oar.Step{
			oar.StepText("Follow-up applied: dark surface border softened."),
			oar.StepEmitEvent(oarcore.EventKind{
				Type:   oarcore.EventTurnFinished,
				Reason: oarcore.StopCompleted,
				Usage:  oarcore.Usage{InputTokens: &inTok, OutputTokens: &outTok},
			}),
		})

	app.runtimeBridge.RegisterRuntime(oar.NewScriptedRuntime("minimax-code", mcodeScript).WithCapabilities(oarcore.Capabilities{
		Steer:       true,
		Queue:       true,
		Subagents:   true,
		Attribution: oarcore.AttributionOpaque,
		Usage:       true,
	}))
	app.runtimeBridge.RegisterRuntime(oar.NewScriptedRuntime("codex", codexScript).WithCapabilities(oarcore.Capabilities{
		Steer:       true,
		Queue:       true,
		Subagents:   true,
		Attribution: oarcore.AttributionNested,
		Usage:       true,
	}))

	// Open a parent workspace session (e.g. Coordinator running on Antigravity).
	ws, apiErr := app.router.d.agent.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{
		Runtime: "antigravity",
		Cwd:     &home,
	})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace: %v", apiErr)
	}
	parentSID := string(ws.Id)

	mcp := app.Ports().MCP.(*McpService)
	botCtx := mcp.BindBotSessionContext(ctx, parentSID, "antigravity")
	remoteCtx := gateway.WithCallerContext(ctx, gateway.RemoteDeviceContext("dev-1", protocol.ScopeRemoteClient))
	hdrs := map[string]string{}
	remoteHdrs := map[string]string{}

	// 1. initialize advertises `crew` namespace to local session callers, and blocks remote callers.
	initRep := mcp.HandleHTTP(botCtx, hdrs, "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	if !strings.Contains(initRep.Body, "`crew`: bots, runtimes, run, spawn, send, wait, list, interrupt, close") {
		t.Fatalf("expected crew namespace in initialize instructions, got: %s", initRep.Body)
	}
	remoteDeny, isErr := decodeToolCallReply(t, mcp.HandleHTTP(remoteCtx, remoteHdrs, "", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"crew","tool":"runtimes","args":{}}}}`).Body)
	if !isErr || !strings.Contains(remoteDeny, "forbidden") {
		t.Fatalf("expected remote caller denied crew namespace, got isErr=%v text=%s", isErr, remoteDeny)
	}

	// 2. Disclose schemas for official 8-tool OAR Crew namespace.
	listText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(botCtx, hdrs, "", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"tools":["crew/runtimes","crew/run","crew/spawn","crew/send","crew/wait","crew/list","crew/interrupt","crew/close"]}}}`).Body)
	if isErr || !strings.Contains(listText, `"spawn"`) || !strings.Contains(listText, `"wait"`) {
		t.Fatalf("vv_list_tools for crew failed: isErr=%v text=%s", isErr, listText)
	}

	// 3. Coordinator executes synchronous `crew/run` on `minimax-code`.
	runText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(botCtx, hdrs, "", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"crew","tool":"run","args":{"runtime":"minimax-code","name":"Builder","task":"Build card.go skeleton"}}}}`).Body)
	if isErr || !strings.Contains(runText, "Initial component structure written in card.go.") {
		t.Fatalf("crew/run minimax-code failed: isErr=%v text=%s", isErr, runText)
	}

	// 4. Coordinator executes asynchronous `crew/spawn` on `codex`, then `crew/wait` (or observes idle report wakeup).
	// Hold an active turn or immediately wait with timeoutMs.
	spawnText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(botCtx, hdrs, "", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"crew","tool":"run","args":{"runtime":"codex","name":"VisualPolisher","task":"Tune palette contrast"}}}}`).Body)
	if isErr || !strings.Contains(spawnText, "Palette contrast tuned to WCAG AAA.") {
		t.Fatalf("crew/run codex failed: isErr=%v text=%s", isErr, spawnText)
	}

	// 5. Verify `/api/v1` SessionEventList & SessionCrew project both heterogeneous Crew members!
	evPage, apiErr := app.router.d.agent.SessionEventList(ctx, protocol.SessionEventListInput{Id: parentSID})
	if apiErr != nil {
		t.Fatalf("SessionEventList: %v", apiErr)
	}
	if evPage.Crew == nil || len(evPage.Crew.Members) != 2 {
		t.Fatalf("expected 2 heterogeneous Crew members on SessionEventPage, got %+v", evPage.Crew)
	}
	if evPage.Crew.Members[0].Runtime != "minimax-code" || evPage.Crew.Members[1].Runtime != "codex" {
		t.Fatalf("unexpected Crew member runtimes: %+v", evPage.Crew.Members)
	}
	if evPage.Crew.Members[0].Tokens != 600 || evPage.Crew.Members[1].Attribution != "nested" {
		t.Fatalf("expected 600 tokens & nested attribution, got %+v", evPage.Crew.Members)
	}

	// 6. Verify `session.childTranscript` returns recorded steps (user task + write_file tool + assistant output) for Builder!
	builderID := evPage.Crew.Members[0].ID
	polisherID := evPage.Crew.Members[1].ID
	tr, apiErr := app.router.d.agent.SessionChildTranscript(ctx, protocol.SessionChildTranscriptInput{
		Id:             parentSID,
		ConversationId: builderID,
	})
	if apiErr != nil {
		t.Fatalf("SessionChildTranscript: %v", apiErr)
	}
	if len(tr.Steps) < 3 {
		t.Fatalf("expected >= 3 recorded steps (user, tool, assistant) for Builder, got %d: %+v", len(tr.Steps), tr.Steps)
	}

	// 7. Human sends follow-up via `/api/v1` `session.crew.send` to `VisualPolisher` (codex), triggering Turn 2 + automatic typed subagent/report wakeup!
	followupMode := sessionmodel.CrewDeliveryFollowup
	sendRes, apiErr := app.router.d.agent.SessionCrewSend(ctx, protocol.SessionCrewSendInput{
		Id:       parentSID,
		MemberId: polisherID,
		Message:  "Soften dark surface border",
		Mode:     &followupMode,
	})
	if apiErr != nil || !sendRes.Accepted {
		t.Fatalf("SessionCrewSend failed: err=%v res=%+v", apiErr, sendRes)
	}

	// Wait briefly for Turn 2 + 60ms idle report drain to deliver strongly-typed `subagent/report` event to idle parent session.
	deadline := time.Now().Add(2 * time.Second)
	foundReport := false
	for time.Now().Before(deadline) {
		p, err := app.router.d.agent.SessionEventList(ctx, protocol.SessionEventListInput{Id: parentSID})
		if err == nil {
			for _, ev := range p.Events {
				if ev.Type == protocol.SessionEventTypeSubagentReport &&
					ev.SubagentReport != nil &&
					ev.SubagentReport.MemberID == polisherID &&
					ev.SubagentReport.Runtime == "codex" &&
					ev.SubagentReport.Outcome == sessionmodel.SubagentOutcomeCompleted &&
					strings.Contains(ev.SubagentReport.Body, "Follow-up applied: dark surface border softened.") {
					foundReport = true
					break
				}
			}
		}
		if foundReport {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !foundReport {
		p, _ := app.router.d.agent.SessionEventList(ctx, protocol.SessionEventListInput{Id: parentSID})
		t.Fatalf("expected idle parent session to receive typed `subagent/report` event, events=%+v", p.Events)
	}

	// 8. Close member via `session.crew.stop` (`Close: true`), then close parent live session and verify Crew roster survives via SQLite `session.crew_state`!
	closeFlag := true
	stopRes, apiErr := app.router.d.agent.SessionCrewStop(ctx, protocol.SessionCrewStopInput{
		Id:       parentSID,
		MemberId: polisherID,
		Close:    &closeFlag,
	})
	if apiErr != nil || !stopRes.Stopped {
		t.Fatalf("SessionCrewStop failed: err=%v res=%+v", apiErr, stopRes)
	}
	if err := app.runtimeBridge.CloseSession(ctx, parentSID); err != nil {
		t.Fatalf("runtimeBridge.CloseSession: %v", err)
	}
	persistedCrew, apiErr := app.router.d.agent.SessionCrew(ctx, protocol.SessionCrewInput{Id: parentSID})
	if apiErr != nil || len(persistedCrew.Members) != 2 {
		t.Fatalf("expected persisted Crew roster (2 members) after closing live session, got err=%v crew=%+v", apiErr, persistedCrew)
	}
}

type serverCrewCaptureRuntime struct {
	*oar.ScriptedRuntime
	lastPerm oarcore.PermissionMode
	lastSys  string
	lastMcp  []oarcore.McpServer
	mu       chan struct{}
}

func newServerCrewCaptureRuntime(id string, onTurn func(ask *oar.TurnAsk) ([]oar.Step, error)) *serverCrewCaptureRuntime {
	r := &serverCrewCaptureRuntime{mu: make(chan struct{}, 1)}
	r.mu <- struct{}{}
	r.ScriptedRuntime = oar.NewScriptedRuntime(id, oar.ComputedScript(func(ask *oar.TurnAsk) ([]oar.Step, error) {
		if ask.AppendSystemPrompt != nil {
			<-r.mu
			r.lastSys = *ask.AppendSystemPrompt
			r.mu <- struct{}{}
		}
		<-r.mu
		r.lastMcp = append([]oarcore.McpServer(nil), ask.McpServers...)
		r.mu <- struct{}{}
		return onTurn(ask)
	})).WithCapabilities(oarcore.Capabilities{
		Steer:       true,
		Queue:       true,
		Subagents:   true,
		Attribution: oarcore.AttributionNested,
		Usage:       true,
	})
	return r
}

func (r *serverCrewCaptureRuntime) Open(ctx context.Context, opts oarcore.SessionOptions) (oarcore.Session, error) {
	<-r.mu
	r.lastPerm = opts.PermissionMode
	r.mu <- struct{}{}
	return r.ScriptedRuntime.Open(ctx, opts)
}

func extractBearerFromMcpServers(srvs []oarcore.McpServer) string {
	for _, s := range srvs {
		raw, err := json.Marshal(s)
		if err != nil {
			continue
		}
		var obj map[string]any
		if json.Unmarshal(raw, &obj) != nil {
			continue
		}
		// Walk nested objects looking for "Authorization": "Bearer vv_mcp_..."
		var walk func(any) string
		walk = func(v any) string {
			switch x := v.(type) {
			case string:
				if strings.HasPrefix(x, "Bearer "+gateway.MCPTokenPrefix) {
					return strings.TrimPrefix(x, "Bearer ")
				}
			case map[string]any:
				for _, val := range x {
					if tok := walk(val); tok != "" {
						return tok
					}
				}
			case []any:
				for _, val := range x {
					if tok := walk(val); tok != "" {
						return tok
					}
				}
			}
			return ""
		}
		if tok := walk(obj); tok != "" {
			return tok
		}
	}
	return ""
}

func TestMcpCrewBotSpecialistCollaboration(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()

	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{
		SkipHomeLock: true,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()
	app.mcpEP.Store(&mcpEndpoint{url: "http://127.0.0.1:18787/mcp", token: "test", port: 18787})

	codexRT := newServerCrewCaptureRuntime("codex", func(ask *oar.TurnAsk) ([]oar.Step, error) {
		return []oar.Step{
			oar.StepText("review-pass: " + ask.Prompt),
			oar.StepEmitEvent(oarcore.EventKind{Type: oarcore.EventTurnFinished, Reason: oarcore.StopCompleted}),
		}, nil
	})
	e2eRT := newServerCrewCaptureRuntime("minimax-code", func(ask *oar.TurnAsk) ([]oar.Step, error) {
		return []oar.Step{
			oar.StepText("e2e-pass: " + ask.Prompt),
			oar.StepEmitEvent(oarcore.EventKind{Type: oarcore.EventTurnFinished, Reason: oarcore.StopCompleted}),
		}, nil
	})
	app.runtimeBridge.RegisterRuntime(codexRT)
	app.runtimeBridge.RegisterRuntime(e2eRT)

	if _, apiErr := app.router.d.agent.Create(ctx, protocol.Agent{
		Id:      "code-reviewer",
		Name:    "Code Reviewer",
		Runtime: "codex",
		Persona: "Inspect diffs strictly for correctness and security.",
		Skills:  []string{"reviewer"},
		Enabled: true,
	}); apiErr != nil {
		t.Fatalf("create code-reviewer bot: %v", apiErr)
	}
	if _, apiErr := app.router.d.agent.Create(ctx, protocol.Agent{
		Id:      "e2e-verifier",
		Name:    "E2E Verifier",
		Runtime: "minimax-code",
		Persona: "Run real end-to-end flows and gather concrete evidence.",
		Skills:  []string{"e2e-verifier"},
		Enabled: true,
	}); apiErr != nil {
		t.Fatalf("create e2e-verifier bot: %v", apiErr)
	}
	if _, apiErr := app.router.d.agent.Create(ctx, protocol.Agent{
		Id:      "disabled-bot",
		Name:    "Disabled",
		Runtime: "codex",
		Enabled: false,
	}); apiErr != nil {
		t.Fatalf("create disabled-bot: %v", apiErr)
	}

	profKind := protocol.MemoryKindProfile
	if _, apiErr := app.router.d.agent.MemoryCreate(ctx, protocol.MemoryCreateInput{
		Agent: "code-reviewer",
		Kind:  &profKind,
		Text:  "Always flag missing mutex or context cancellation checks.",
	}); apiErr != nil {
		t.Fatalf("MemoryCreate code-reviewer: %v", apiErr)
	}
	if _, apiErr := app.router.d.agent.MemoryCreate(ctx, protocol.MemoryCreateInput{
		Agent: "e2e-verifier",
		Kind:  &profKind,
		Text:  "Verify HTTP status codes and persisted SQLite state.",
	}); apiErr != nil {
		t.Fatalf("MemoryCreate e2e-verifier: %v", apiErr)
	}

	ws, apiErr := app.router.d.agent.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{
		Runtime: "antigravity",
		Cwd:     &home,
	})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace: %v", apiErr)
	}
	parentSID := string(ws.Id)
	mcp := app.Ports().MCP.(*McpService)
	botCtx := mcp.BindBotSessionContext(ctx, parentSID, "antigravity")
	hdrs := map[string]string{}

	// 1. Disclose crew tools including `bots`.
	discText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(botCtx, hdrs, "", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"tools":["crew/bots","crew/spawn","crew/wait","crew/send"]}}}`).Body)
	if isErr || !strings.Contains(discText, `"bot"`) || !strings.Contains(discText, `"permissionMode"`) {
		t.Fatalf("vv_list_tools crew/bots+spawn failed: isErr=%v text=%s", isErr, discText)
	}

	// 2. crew/bots returns enabled specialists with skills and hides disabled bots.
	botsText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(botCtx, hdrs, "", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"crew","tool":"bots","args":{}}}}`).Body)
	if isErr || !strings.Contains(botsText, `"code-reviewer"`) || !strings.Contains(botsText, `"e2e-verifier"`) || strings.Contains(botsText, `"disabled-bot"`) {
		t.Fatalf("unexpected crew/bots response: isErr=%v text=%s", isErr, botsText)
	}

	// 3. Invalid inputs: unknown bot & missing bot+runtime.
	badBot, isErr := decodeToolCallReply(t, mcp.HandleHTTP(botCtx, hdrs, "", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"crew","tool":"spawn","args":{"bot":"disabled-bot","task":"review"}}}}`).Body)
	if !isErr || !strings.Contains(badBot, "code-reviewer") || !strings.Contains(badBot, "e2e-verifier") {
		t.Fatalf("expected disabled bot error listing available bots, got isErr=%v text=%s", isErr, badBot)
	}
	missingTarget, isErr := decodeToolCallReply(t, mcp.HandleHTTP(botCtx, hdrs, "", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"crew","tool":"spawn","args":{"task":"review"}}}}`).Body)
	if !isErr || !strings.Contains(missingTarget, "either bot or runtime is required") {
		t.Fatalf("expected missing bot/runtime error, got isErr=%v text=%s", isErr, missingTarget)
	}

	// 4. Parallel specialist spawn by `bot` (omitting `runtime`).
	sp1, isErr := decodeToolCallReply(t, mcp.HandleHTTP(botCtx, hdrs, "", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"crew","tool":"spawn","args":{"bot":"code-reviewer","task":"Check PR diff","permissionMode":"plan"}}}}`).Body)
	if isErr || !strings.Contains(sp1, `"Code Reviewer"`) {
		t.Fatalf("crew/spawn code-reviewer failed: isErr=%v text=%s", isErr, sp1)
	}
	sp2, isErr := decodeToolCallReply(t, mcp.HandleHTTP(botCtx, hdrs, "", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"crew","tool":"spawn","args":{"bot":"e2e-verifier","task":"Verify live flow","permissionMode":"bypass"}}}}`).Body)
	if isErr || !strings.Contains(sp2, `"E2E Verifier"`) {
		t.Fatalf("crew/spawn e2e-verifier failed: isErr=%v text=%s", isErr, sp2)
	}

	// 5. Wait for both reports separately (crew/wait returns as soon as any matching report is ready).
	waitRev, isErr := decodeToolCallReply(t, mcp.HandleHTTP(botCtx, hdrs, "", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"crew","tool":"wait","args":{"ids":["Code Reviewer"],"timeoutMs":3000}}}}`).Body)
	if isErr || !strings.Contains(waitRev, "review-pass: Check PR diff") {
		t.Fatalf("crew/wait missing Code Reviewer report: isErr=%v text=%s", isErr, waitRev)
	}
	waitE2E, isErr := decodeToolCallReply(t, mcp.HandleHTTP(botCtx, hdrs, "", `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"crew","tool":"wait","args":{"ids":["E2E Verifier"],"timeoutMs":3000}}}}`).Body)
	if isErr || !strings.Contains(waitE2E, "e2e-pass: Verify live flow") {
		t.Fatalf("crew/wait missing E2E Verifier report: isErr=%v text=%s", isErr, waitE2E)
	}

	// Wait a moment if needed and inspect captured options: persona, skill body, memory, permissionMode, child token.
	<-codexRT.mu
	codexPerm, codexSys, codexMcp := codexRT.lastPerm, codexRT.lastSys, codexRT.lastMcp
	codexRT.mu <- struct{}{}
	<-e2eRT.mu
	e2ePerm, e2eSys, e2eMcp := e2eRT.lastPerm, e2eRT.lastSys, e2eRT.lastMcp
	e2eRT.mu <- struct{}{}

	if codexPerm != oarcore.PermissionPlan || e2ePerm != oarcore.PermissionBypass {
		t.Fatalf("unexpected permissions: codex=%q e2e=%q", codexPerm, e2ePerm)
	}
	if !strings.Contains(codexSys, "Inspect diffs strictly") ||
		!strings.Contains(codexSys, "## Skill: 代码审查 (reviewer)") ||
		!strings.Contains(codexSys, "missing mutex or context cancellation") {
		t.Fatalf("code-reviewer prompt missing persona/skill/memory: %q", codexSys)
	}
	if !strings.Contains(e2eSys, "Run real end-to-end flows") ||
		!strings.Contains(e2eSys, "## Skill: 端到端验收 (e2e-verifier)") ||
		!strings.Contains(e2eSys, "HTTP status codes and persisted SQLite state") {
		t.Fatalf("e2e-verifier prompt missing persona/skill/memory: %q", e2eSys)
	}

	// 6. Verify child MCP tokens authenticate under authentic BotIDs.
	revTok := extractBearerFromMcpServers(codexMcp)
	e2eTok := extractBearerFromMcpServers(e2eMcp)
	if revTok == "" || e2eTok == "" {
		t.Fatalf("expected minted child MCP tokens (got rev=%q e2e=%q)", revTok, e2eTok)
	}
	if ident, ok := mcp.AuthenticateMCPToken(revTok); !ok || ident.BotID != "code-reviewer" {
		t.Fatalf("expected code-reviewer child token identity, got ok=%v ident=%+v", ok, ident)
	}
	if ident, ok := mcp.AuthenticateMCPToken(e2eTok); !ok || ident.BotID != "e2e-verifier" {
		t.Fatalf("expected e2e-verifier child token identity, got ok=%v ident=%+v", ok, ident)
	}

	// 7. Follow-up re-verification via crew/send.
	sendText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(botCtx, hdrs, "", `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"crew","tool":"send","args":{"id":"Code Reviewer","message":"Re-check after fix","mode":"followup"}}}}`).Body)
	if isErr || !strings.Contains(sendText, `"accepted":true`) {
		t.Fatalf("crew/send follow-up failed: isErr=%v text=%s", isErr, sendText)
	}

	// 8. Closing parent session revokes child MCP tokens.
	if err := app.runtimeBridge.CloseSession(ctx, parentSID); err != nil {
		t.Fatalf("runtimeBridge.CloseSession: %v", err)
	}
	if _, ok := mcp.AuthenticateMCPToken(revTok); ok {
		t.Fatalf("expected code-reviewer child token revoked after parent close")
	}
	if _, ok := mcp.AuthenticateMCPToken(e2eTok); ok {
		t.Fatalf("expected e2e-verifier child token revoked after parent close")
	}
}

func TestIssueMultiBotCollaborationWithAcceptanceBase(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()

	app, err := CreateAppWithOverrides(ctx, Config{
		Home:      home,
		WorkRoot:  home,
		Version:   "0.1.0-test",
		FakeMode:  true,
		TickCrons: false,
	}, TestOverrides{
		SkipHomeLock: true,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()
	app.mcpEP.Store(&mcpEndpoint{url: "http://127.0.0.1:18788/mcp", token: "test", port: 18788})

	codexRT := newServerCrewCaptureRuntime("codex", func(ask *oar.TurnAsk) ([]oar.Step, error) {
		return []oar.Step{
			oar.StepText("ux-qa checked"),
			oar.StepEmitEvent(oarcore.EventKind{Type: oarcore.EventTurnFinished, Reason: oarcore.StopCompleted}),
		}, nil
	})
	app.runtimeBridge.RegisterRuntime(codexRT)

	for _, b := range []protocol.Agent{
		{Id: "agy-fixer", Name: "AGY Fixer", Runtime: "antigravity", Enabled: true},
		{Id: "codex-ux-qa", Name: "Codex UX QA", Runtime: "codex", Skills: []string{"e2e-verifier"}, Enabled: true},
	} {
		if _, apiErr := app.router.d.agent.Create(ctx, b); apiErr != nil {
			t.Fatalf("create bot %s: %v", b.Id, apiErr)
		}
	}

	botOwner := protocol.ActorRef{Kind: protocol.ActorRefKindBot, Id: "agy-fixer"}
	applied, apiErr := app.router.d.issue.Create(ctx, protocol.IssueRequest{
		Title: "Fix sidebar menu UX",
		Owner: &botOwner,
	})
	if apiErr != nil {
		t.Fatalf("issue.Create: %v", apiErr)
	}
	issID := applied.Issue.Id

	// Seed the AGY owner session on this issue.
	agyRole := protocol.AgentRoleWorker
	agyMode := protocol.SessionModeExecute
	agySubj := protocol.SessionSubjectIssue(issID)
	agyBotID := "agy-fixer"
	agySID := "sess_iss_" + issID + "_agy-fixer"
	if err := app.store.SQL.Session.Put(ctx, &protocol.Session{
		Id:         agySID,
		Controller: protocol.SessionControllerIssueBoard,
		Role:       &agyRole,
		Subject:    &agySubj,
		Mode:       &agyMode,
		Name:       "AGY Fixer",
		Profile:    &agyBotID,
		Runtime:    "antigravity",
		Cwd:        &home,
		Policy:     protocol.ExecutionPolicyDirectCwd(nil, protocol.SessionPermissionModeBypass),
		Bindings:   []protocol.ContextRef{},
		HiredAt:    app.store.NowMS(),
		Phase:      protocol.NewPhaseResting(),
	}, false); err != nil {
		t.Fatalf("seed agy issue session: %v", err)
	}

	mcp := app.Ports().MCP.(*McpService)
	agyCtx := mcp.BindBotSessionContext(ctx, agySID, "antigravity")
	hdrs := map[string]string{}

	// 0. Disclose crew/spawn and crew/run schemas for AGY.
	_, isErr := decodeToolCallReply(t, mcp.HandleHTTP(agyCtx, hdrs, "", `{"jsonrpc":"2.0","id":0,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"tools":["crew/spawn","crew/run"]}}}`).Body)
	if isErr {
		t.Fatal("vv_list_tools crew/spawn+run failed")
	}

	// 1. Crew safety rail: reject ask / acceptEdits on unattended Crew subagent.
	badPerm, isErr := decodeToolCallReply(t, mcp.HandleHTTP(agyCtx, hdrs, "", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"crew","tool":"spawn","args":{"bot":"codex-ux-qa","permissionMode":"acceptEdits","task":"check"}}}}`).Body)
	if !isErr || !strings.Contains(badPerm, "bypass or plan") {
		t.Fatalf("expected acceptEdits rejected on Crew spawn, got isErr=%v text=%s", isErr, badPerm)
	}

	// 2. AGY runs codex-ux-qa with bypass for native Codex computer_use.
	runText, isErr := decodeToolCallReply(t, mcp.HandleHTTP(agyCtx, hdrs, "", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"crew","tool":"run","args":{"bot":"codex-ux-qa","permissionMode":"bypass","task":"Audit modal UX"}}}}`).Body)
	if isErr || !strings.Contains(runText, "ux-qa checked") {
		t.Fatalf("crew/run codex-ux-qa failed: isErr=%v text=%s", isErr, runText)
	}

	<-codexRT.mu
	codexSys, codexMcp := codexRT.lastSys, codexRT.lastMcp
	codexRT.mu <- struct{}{}
	if !strings.Contains(codexSys, issID) || !strings.Contains(codexSys, "computer_use") || !strings.Contains(codexSys, "issue_acceptance_record") {
		t.Fatalf("expected issueId + Codex computer_use + acceptance tool instructions in prompt, got: %q", codexSys)
	}

	// 3. Verify Codex landed as a first-class SQLite issue session with persisted native threadId.
	collabID := "sess_iss_" + issID + "_codex-ux-qa"
	collabSess, err := app.store.SQL.Session.Get(ctx, collabID)
	if err != nil || collabSess == nil || collabSess.Subject == nil || collabSess.Subject.Kind != protocol.SessionSubjectKindIssue || collabSess.Subject.Id != issID {
		t.Fatalf("expected first-class collaborator session %s on issue %s, got %+v err=%v", collabID, issID, collabSess, err)
	}
	extra, err := app.store.SQL.Session.Extra(ctx, collabID)
	if err != nil || extra == nil || extra.AgentSession == nil || *extra.AgentSession == "" {
		t.Fatalf("expected persisted native sessionId on collaborator session, got %+v err=%v", extra, err)
	}

	// 4. Child `crew:` token cannot see or call nested `crew/*`.
	codexTok := extractBearerFromMcpServers(codexMcp)
	if codexTok == "" {
		t.Fatal("expected minted child MCP token for codex-ux-qa")
	}
	codexIdent, ok := mcp.AuthenticateMCPToken(codexTok)
	if !ok || codexIdent.BotID != "codex-ux-qa" {
		t.Fatalf("unexpected codex child token identity: ok=%v ident=%+v", ok, codexIdent)
	}
	codexHTTPCtx := gateway.WithCallerContext(ctx, gateway.BotSessionContextWithBot(codexIdent.SessionID, codexIdent.Runtime, codexIdent.BotID))
	childInit := mcp.HandleHTTP(codexHTTPCtx, hdrs, "", `{"jsonrpc":"2.0","id":3,"method":"initialize","params":{}}`)
	if strings.Contains(childInit.Body, "- `crew`:") {
		t.Fatalf("expected crew namespace hidden from child crew: session, got: %s", childInit.Body)
	}
	nestedDeny, isErr := decodeToolCallReply(t, mcp.HandleHTTP(codexHTTPCtx, hdrs, "", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"crew","tool":"bots","args":{}}}}`).Body)
	if !isErr || !strings.Contains(nestedDeny, "nested crew") {
		t.Fatalf("expected nested crew call rejected, got isErr=%v text=%s", isErr, nestedDeny)
	}

	// 5. Codex discloses issue_acceptance_record, records finding + Before screenshot, then marks pass + After screenshot.
	_, isErr = decodeToolCallReply(t, mcp.HandleHTTP(codexHTTPCtx, hdrs, "", `{"jsonrpc":"2.0","id":40,"method":"tools/call","params":{"name":"vv_list_tools","arguments":{"tools":["issue/issue_acceptance_record"]}}}`).Body)
	if isErr {
		t.Fatal("vv_list_tools issue/issue_acceptance_record failed")
	}
	addRes, isErr := decodeToolCallReply(t, mcp.HandleHTTP(codexHTTPCtx, hdrs, "", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"issue","tool":"issue_acceptance_record","args":{"id":"`+issID+`","action":"add_finding","standard":"UX-01: Menu closes immediately on revisit","proof":"Reproduced on /projects","side":"before","asset":"before-menu.png"}}}}`).Body)
	if isErr {
		t.Fatalf("issue_acceptance_record add_finding failed: %s", addRes)
	}
	var added protocol.IssueAcceptanceRecordResult
	if err := json.Unmarshal([]byte(addRes), &added); err != nil || added.AcceptanceNoteId == "" || added.RowId == "" {
		t.Fatalf("bad add_finding result: %q err=%v", addRes, err)
	}
	chkRes, isErr := decodeToolCallReply(t, mcp.HandleHTTP(codexHTTPCtx, hdrs, "", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"vv_call_tool","arguments":{"namespace":"issue","tool":"issue_acceptance_record","args":{"id":"`+issID+`","action":"check_row","rowId":"`+added.RowId+`","result":"pass","proof":"Verified after rebuild","side":"after","asset":"after-menu.png"}}}}`).Body)
	if isErr {
		t.Fatalf("issue_acceptance_record check_row failed: %s", chkRes)
	}
	updatedIss, apiErr := app.router.d.issue.Get(ctx, issID)
	if apiErr != nil || updatedIss.AcceptanceNoteId == nil || *updatedIss.AcceptanceNoteId != added.AcceptanceNoteId {
		t.Fatalf("expected issue.AcceptanceNoteId linked, got %+v err=%v", updatedIss.AcceptanceNoteId, apiErr)
	}
	if updatedIss.Acceptance == nil || updatedIss.Acceptance.Passed != 1 || updatedIss.Acceptance.Total != 1 {
		t.Fatalf("expected acceptance progress 1/1 passed, got %+v", updatedIss.Acceptance)
	}

	// 6. Human @codex-ux-qa comment wakes codex via inbox; bot @agy-fixer comment does NOT wake agy.
	if _, apiErr := app.router.d.issue.CommentCreate(WithActor(ctx, SoloOwnerActor()), protocol.IssueCommentCreateInput{
		Id:   issID,
		Text: "Please re-check @codex-ux-qa",
	}); apiErr != nil {
		t.Fatalf("human CommentCreate: %v", apiErr)
	}
	if _, apiErr := app.router.d.issue.CommentCreate(WithActor(ctx, ActorContext{UserID: "self", AgentID: "codex-ux-qa"}), protocol.IssueCommentCreateInput{
		Id:   issID,
		Text: "Bot mention @agy-fixer must not wake",
	}); apiErr != nil {
		t.Fatalf("bot actor CommentCreate: %v", apiErr)
	}
	time.Sleep(100 * time.Millisecond)
	pool, err := db.OpenSQLiteFile(ctx, app.store.SQL.Path())
	if err != nil {
		t.Fatalf("OpenSQLiteFile: %v", err)
	}
	defer func() { _ = pool.Close() }()
	r := pool.Reader()
	var codexCount, agyCount int64
	_ = r.QueryRowVal(ctx, `SELECT COUNT(*) FROM inbox WHERE recipient_kind='bot' AND recipient_id='codex-ux-qa' AND kind='mention' AND subject_kind='issue' AND subject_id=?`, db.TextVal(issID)).Scan(&codexCount)
	_ = r.QueryRowVal(ctx, `SELECT COUNT(*) FROM inbox WHERE recipient_kind='bot' AND recipient_id='agy-fixer' AND kind='mention' AND subject_kind='issue' AND subject_id=?`, db.TextVal(issID)).Scan(&agyCount)
	if codexCount != 1 || agyCount != 0 {
		t.Fatalf("expected human @codex-ux-qa=1 and bot @agy-fixer=0, got codex=%d agy=%d", codexCount, agyCount)
	}
}
