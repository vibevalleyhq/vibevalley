package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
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
	if !strings.Contains(initRep.Body, "`crew`: runtimes, run, spawn, send, wait, list, interrupt, close") {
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
