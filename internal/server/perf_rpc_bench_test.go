package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/storesql"
)

func BenchmarkInProcRPC_SessionEventList200(b *testing.B) {
	ctx := context.Background()
	app, err := CreateAppWithOverrides(ctx, Config{Home: b.TempDir()}, TestOverrides{SkipHomeLock: true})
	if err != nil {
		b.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	cwd := b.TempDir()
	ws, apiErr := app.router.d.agent.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{
		Cwd: &cwd,
	})
	if apiErr != nil {
		b.Fatalf("SessionOpenWorkspace: %v", apiErr)
	}
	bigOut := strings.Repeat("func hotPath(x int) int { return x * 2 }\n", 20)
	toolName := "edit_file"
	events := make([]protocol.SessionEvent, 0, 200)
	for i := range 200 {
		seq := int64(i + 1)
		ts := int64(1_700_000_000_000 + i*100)
		switch i % 4 {
		case 0:
			events = append(events, protocol.NewSessionEvent(seq, 1, ts, protocol.SessionEventTypeUserMessage, fmt.Sprintf("Step %d prompt", i)))
		case 1:
			ev := protocol.NewSessionEvent(seq, 1, ts, protocol.SessionEventTypeToolCall, "")
			ev.Tool = &toolName
			events = append(events, ev)
		case 2:
			ev := protocol.NewSessionEvent(seq, 1, ts, protocol.SessionEventTypeToolResult, "")
			c := seq - 1
			ev.Call = &c
			ev.Tool = &toolName
			ev.Output = &bigOut
			events = append(events, ev)
		default:
			events = append(events, protocol.NewSessionEvent(seq, 1, ts, protocol.SessionEventTypeAssistantMessage, fmt.Sprintf("Completed step %d with clean diff.", i)))
		}
	}
	if err := app.sql.Session.UpsertEventsBatch(ctx, []storesql.SessionEventBatch{{
		SessionID: ws.Id,
		Events:    events,
	}}); err != nil {
		b.Fatalf("UpsertEventsBatch: %v", err)
	}

	limit := int64(200)
	req := protocol.SessionEventListInput{
		Id:    ws.Id,
		Limit: &limit,
	}
	inproc := app.InProc()

	b.Run("JSON_RoundTrip", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			raw, err := json.Marshal(req)
			if err != nil {
				b.Fatal(err)
			}
			env := inproc.Call(ctx, protocol.EndpointSessionEventList.Op(), raw)
			if env.BizCode != 0 {
				b.Fatalf("rpc failed: %s", env.Message)
			}
			var page protocol.SessionEventPage
			if err := json.Unmarshal(env.Data, &page); err != nil {
				b.Fatal(err)
			}
			if len(page.Events) != 200 {
				b.Fatalf("got %d events", len(page.Events))
			}
		}
	})

	b.Run("Direct_ZeroSer", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			page, apiErr := gateway.InvokeTyped[protocol.SessionEventListInput, protocol.SessionEventPage](
				ctx, inproc, protocol.EndpointSessionEventList.Op(), req,
			)
			if apiErr != nil {
				b.Fatalf("direct rpc failed: %v", apiErr)
			}
			if len(page.Events) != 200 {
				b.Fatalf("got %d events", len(page.Events))
			}
		}
	})
}
