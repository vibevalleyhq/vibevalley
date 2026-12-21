package plugin_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/agent"
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	"vibevalley.dev/vibevalley/pkg/agent/plugin"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

type scriptedAnswersClient struct {
	mu    sync.Mutex
	queue []ai.Completion
}

func (a *scriptedAnswersClient) Complete(_ context.Context, _ *ai.ChatRequest, on func(ai.Delta)) (*ai.Completion, error) {
	a.mu.Lock()
	if len(a.queue) == 0 {
		a.mu.Unlock()
		return nil, &ai.BrainError{Kind: ai.ErrModel, Message: "no answer left"}
	}
	next := a.queue[0]
	a.queue = a.queue[1:]
	a.mu.Unlock()
	if next.Message.Content != nil && on != nil {
		on(ai.TextDelta(*next.Message.Content))
	}
	return &next, nil
}

func makeCompletion(content *string, calls ...ai.ToolCall) ai.Completion {
	finish := ai.FinishReason{Kind: ai.FinishStop}
	if len(calls) > 0 {
		finish = ai.FinishReason{Kind: ai.FinishToolCalls}
	}
	return ai.Completion{
		Finish: finish,
		Message: ai.Message{
			Role:      ai.RoleAssistant,
			Content:   content,
			ToolCalls: calls,
		},
		Usage: ai.Usage{Input: 1000, Output: 100},
	}
}

func TestVibeValleyRuntime_GatewayUnwrapsToolEvents(t *testing.T) {
	ctx := context.Background()
	work := t.TempDir()
	pluginsDir := t.TempDir()
	demoDir := filepath.Join(pluginsDir, "demo")
	if err := os.MkdirAll(demoDir, 0o755); err != nil {
		t.Fatalf("mkdir demo plugin: %v", err)
	}
	if err := os.WriteFile(filepath.Join(demoDir, "index.ts"), []byte(`
		export default function (vivian: any) {
			vivian.registerTool({
				name: "echo",
				description: "Echo message",
				parameters: { type: "object", required: ["msg"], properties: { msg: { type: "string" } } },
				execute(args: { msg: string }) { return { text: "echo:" + args.msg }; }
			});
		}
	`), 0o644); err != nil {
		t.Fatalf("write index.ts: %v", err)
	}

	mgr := plugin.NewManager(nil, []string{pluginsDir}, plugin.HostConfig{WorkspaceRoot: work})
	defer mgr.Close()
	if rep := mgr.Reload(ctx); len(rep.Errors) != 0 {
		t.Fatalf("reload errors: %+v", rep.Errors)
	}
	gwExt := plugin.NewGatewayExtension(mgr)

	inspectCall := ai.ToolCall{
		ID:        "tc-inspect",
		Name:      plugin.GatewayToolListName,
		Arguments: `{"namespace":"plugin:demo","tool":"echo"}`,
	}
	invokeCall := ai.ToolCall{
		ID:        "tc-invoke",
		Name:      plugin.GatewayToolCallName,
		Arguments: `{"namespace":"plugin:demo","tool":"echo","args":{"msg":"hi"}}`,
	}

	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open durable store: %v", err)
	}
	exec, err := agent.NewSharedExecution(ctx, store, gwExt)
	if err != nil {
		_ = store.Close(ctx)
		t.Fatalf("new shared execution: %v", err)
	}
	rt := agent.NewVibeValleyRuntime(exec, nil).
		WithGateway(gwExt).
		WithClient(&scriptedAnswersClient{
			queue: []ai.Completion{
				makeCompletion(nil, inspectCall),
				makeCompletion(nil, invokeCall),
				makeCompletion(new("done echoing")),
			},
		})
	defer rt.Close(ctx)

	sess, err := rt.Open(ctx, oarcore.SessionOptions{
		Cwd:            work,
		PermissionMode: oarcore.PermissionBypass,
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.Events()
	if err := sess.Prompt(ctx, []oarcore.ContentBlock{oarcore.TextBlock("run demo echo")}); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	var events []oarcore.Event
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			t.Fatalf("timed out waiting for EventTurnFinished (got %d events)", len(events))
		case ev, ok := <-rx:
			if !ok {
				t.Fatalf("event channel closed before EventTurnFinished (got %d events)", len(events))
			}
			events = append(events, ev)
			if ev.Kind.Type == oarcore.EventTurnFinished {
				goto done
			}
		}
	}
done:

	var sawUnwrappedStart, sawEchoFinished bool
	var textBuf strings.Builder
	for _, ev := range events {
		if ev.Kind.Type == oarcore.EventTextDelta {
			textBuf.WriteString(ev.Kind.Text)
		}
		if ev.Kind.Type == oarcore.EventToolCallStarted && ev.Kind.ID == "tc-invoke" {
			if ev.Kind.Name == "plugin:demo/echo" && string(ev.Kind.Input) == `{"msg":"hi"}` {
				sawUnwrappedStart = true
			} else {
				t.Fatalf("expected unwrapped tool start plugin:demo/echo with {\"msg\":\"hi\"}, got name=%q input=%s", ev.Kind.Name, string(ev.Kind.Input))
			}
		}
		if ev.Kind.Type == oarcore.EventToolCallFinished && ev.Kind.ID == "tc-invoke" {
			if ev.Kind.OK && ev.Kind.Output == "echo:hi" {
				sawEchoFinished = true
			}
		}
	}
	if !sawUnwrappedStart || !sawEchoFinished {
		t.Fatalf("missing unwrapped gateway tool events: start=%v finish=%v", sawUnwrappedStart, sawEchoFinished)
	}
	if got := textBuf.String(); got != "done echoing" {
		t.Fatalf("texts = %q, want done echoing", got)
	}
}
