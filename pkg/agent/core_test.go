package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"vibevalley.dev/vibevalley/pkg/agent/tools"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

type scriptedReply struct {
	comp *ai.Completion
	err  error
}

type scriptedClient struct {
	mu      sync.Mutex
	replies []scriptedReply
	seen    []ai.ChatRequest
}

func (c *scriptedClient) Complete(_ context.Context, req *ai.ChatRequest, on func(ai.Delta)) (*ai.Completion, error) {
	c.mu.Lock()
	c.seen = append(c.seen, req.Clone())
	if len(c.replies) == 0 {
		c.mu.Unlock()
		return nil, ai.NewModelError("no scripted reply left")
	}
	next := c.replies[0]
	c.replies = c.replies[1:]
	c.mu.Unlock()
	if next.err != nil {
		return nil, next.err
	}
	if on != nil && next.comp != nil {
		if next.comp.Message.Reasoning != nil {
			on(ai.ReasoningDelta(*next.comp.Message.Reasoning))
		}
		if next.comp.Message.Content != nil && *next.comp.Message.Content != "" {
			on(ai.TextDelta(*next.comp.Message.Content))
		}
	}
	return next.comp, nil
}

type fixedProvider struct {
	mu     sync.Mutex
	brain  *Brain
	events []AgentEvent
}

func (p *fixedProvider) ResolveBrain(_ context.Context, _, _ string) (*Brain, error) {
	return p.brain, nil
}

func (p *fixedProvider) Observe(_, _ string, ev AgentEvent) {
	p.mu.Lock()
	p.events = append(p.events, ev)
	p.mu.Unlock()
}

type fnTool struct {
	name string
	safe bool
	fn   func(ctx context.Context, args json.RawMessage, tctx *tools.ToolContext) tools.ToolOutput
}

func (t *fnTool) Spec() ai.ToolSpec {
	return ai.ToolSpec{Name: t.name, Description: t.name, Parameters: json.RawMessage(`{"type":"object"}`)}
}
func (t *fnTool) IsMCP() bool      { return false }
func (t *fnTool) ReplaySafe() bool { return t.safe }
func (t *fnTool) Execute(ctx context.Context, args json.RawMessage, tctx *tools.ToolContext) tools.ToolOutput {
	return t.fn(ctx, args, tctx)
}

func TestConvertToLLMPairingAndChronologicalSystemDeltas(t *testing.T) {
	reasoning := "thinking..."
	msgs := []AgentMessage{
		SystemAgentMessage("base sys"),
		UserAgentMessage("hi"),
		AssistantAgentMessage(ai.Message{
			Role:      ai.RoleAssistant,
			Content:   new(""),
			Reasoning: &reasoning,
			ToolCalls: []ai.ToolCall{
				{ID: "c1", Name: "read", Arguments: `{"path":"a.go"}`},
				{ID: "c2", Name: "read", Arguments: `{"path":"b.go"}`},
			},
		}),
		SystemDeltaAgentMessage("mid delta"),
		ToolResultAgentMessage("c1", "ok1"),
		// c2 missing before next user message!
		UserAgentMessage("next"),
	}
	llm := ConvertToLLM(msgs)
	// Expected: system("base sys"), user("hi"), assistant(content=nil, reasoning="thinking..."),
	// tool(c1,"ok1"), tool(c2,"ERROR: missing tool result"), system("mid delta"), user("next")
	if len(llm) != 7 {
		t.Fatalf("len = %d, want 7: %+v", len(llm), llm)
	}
	if llm[2].Content != nil {
		t.Fatalf("assistant empty content with tool calls should be nil")
	}
	if llm[2].ReasoningText() != "thinking..." {
		t.Fatalf("reasoning lost")
	}
	if llm[4].Role != ai.RoleTool || *llm[4].ToolCallID != "c2" || !strings.Contains(llm[4].ContentText(), "missing tool result") {
		t.Fatalf("expected synthetic missing tool result at index 4, got %+v", llm[4])
	}
	if llm[5].Role != ai.RoleSystem || llm[5].ContentText() != "mid delta" {
		t.Fatalf("expected deferred system delta at index 5, got %+v", llm[5])
	}
}

func TestEngineSixPhaseSafeBatchingAndFollowUp(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	var safeCalls atomic.Int32
	client := &scriptedClient{
		replies: []scriptedReply{
			{comp: &ai.Completion{
				Message: ai.Message{
					Role: ai.RoleAssistant,
					ToolCalls: []ai.ToolCall{
						{ID: "t1", Name: "safe_echo", Arguments: `{"v":"a"}`},
						{ID: "t2", Name: "safe_echo", Arguments: `{"v":"b"}`},
					},
				},
				Finish: ai.ToolCallsReason(),
				Usage:  ai.Usage{Input: 50, Output: 20},
			}},
			{comp: &ai.Completion{
				Message: ai.AssistantMessage("all done"),
				Finish:  ai.StopReason(),
				Usage:   ai.Usage{Input: 80, Output: 10},
			}},
		},
	}

	brain := NewBrain(client, "deepseek-flash", "sys")
	brain.Tools = append(brain.Tools, &fnTool{
		name: "safe_echo",
		safe: true,
		fn: func(_ context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
			safeCalls.Add(1)
			return tools.ToolOutputOK("echo:" + string(args))
		},
	})

	prov := &fixedProvider{brain: brain}
	sched := durable.NewScheduler(store, 4)
	defer sched.Close(ctx)
	eng := NewEngine(store, prov)
	eng.Register(sched)
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}

	_, task, dedup, err := eng.Submit(ctx, Request{
		Conversation: "conv-1",
		Provider:     "deepseek-flash",
		RequestID:    "req-1",
		Prompt:       "run both",
		Source:       "user",
		System:       "sys",
	})
	if err != nil || dedup {
		t.Fatalf("submit: err=%v dedup=%v", err, dedup)
	}

	done, err := sched.Wait(ctx, task.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if done.TerminalReason != "completed" {
		t.Fatalf("terminal_reason = %q err=%q", done.TerminalReason, done.ErrorText)
	}
	if safeCalls.Load() != 2 {
		t.Fatalf("safeCalls = %d, want 2", safeCalls.Load())
	}
	var res generationResultPayload
	if err := json.Unmarshal(done.Result, &res); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
	if res.Output != "all done" || res.Usage.Input != 130 || res.Usage.Output != 30 {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestEngineContextOverflowTriggersCompactionAndRetry(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	// Seed conversation with prior entries so overflow compaction has entries to compact.
	if err := store.Write(ctx, func(tx *durable.Tx) error {
		if _, err := tx.CreateConversation("conv-ovf", "deepseek-flash"); err != nil {
			return err
		}
		if _, err := tx.AppendEntry("conv-ovf", "pi.user", json.RawMessage(`{"text":"old 1"}`)); err != nil {
			return err
		}
		if _, err := tx.AppendEntry("conv-ovf", "pi.assistant", json.RawMessage(`{"text":"old reply 1","toolCalls":[]}`)); err != nil {
			return err
		}
		_, err := tx.AppendEntry("conv-ovf", "pi.user", json.RawMessage(`{"text":"old 2"}`))
		return err
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	client := &scriptedClient{
		replies: []scriptedReply{
			{err: ai.NewContextOverflowError("too many tokens")},
			{comp: &ai.Completion{
				Message: ai.AssistantMessage("recovered after overflow"),
				Finish:  ai.StopReason(),
			}},
		},
	}

	brain := NewBrain(client, "deepseek-flash", "sys")
	prov := &fixedProvider{brain: brain}
	sched := durable.NewScheduler(store, 2)
	defer sched.Close(ctx)
	eng := NewEngine(store, prov).WithCompactor(Deterministic(store))
	eng.Register(sched)
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}

	_, task, _, err := eng.Submit(ctx, Request{
		Conversation: "conv-ovf",
		Provider:     "deepseek-flash",
		RequestID:    "req-ovf",
		Prompt:       "new prompt",
		Source:       "user",
		System:       "sys",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	done, err := sched.Wait(ctx, task.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if done.TerminalReason != "completed" {
		t.Fatalf("terminal_reason = %q err=%q", done.TerminalReason, done.ErrorText)
	}
	var res generationResultPayload
	if err := json.Unmarshal(done.Result, &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if res.Output != "recovered after overflow" {
		t.Fatalf("output = %q", res.Output)
	}
}

func TestEngineUnsafeToolCrashNonReplayWithGitStatus(t *testing.T) {
	ctx := context.Background()
	ws := t.TempDir()
	// Init a git repo with an untracked file so GitStatusSummary returns output.
	if _, err := kitcore.Command("git", "init").Dir(ws).Run(ctx); err != nil {
		t.Skipf("git unavailable: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ws, "dirty.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatalf("write dirty.txt: %v", err)
	}

	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	var execCount atomic.Int32
	brain := NewBrain(&scriptedClient{}, "deepseek-flash", "sys")
	brain.Cwd = ws
	brain.Tools = append(brain.Tools, &fnTool{
		name: "unsafe_mut",
		safe: false,
		fn: func(_ context.Context, _ json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
			execCount.Add(1)
			return tools.ToolOutputOK("should not run")
		},
	})
	prov := &fixedProvider{brain: brain}
	sched := durable.NewScheduler(store, 2)
	defer sched.Close(ctx)
	eng := NewEngine(store, prov)
	eng.Register(sched)
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}

	if err := store.Write(ctx, func(tx *durable.Tx) error {
		_, err := tx.CreateConversation("conv-crash", "deepseek-flash")
		return err
	}); err != nil {
		t.Fatalf("create conv: %v", err)
	}

	// Simulate an unsafe pi.tool task whose memo already has started=true (crashed mid-tool).
	child := durable.NewTask(ToolKind, ToolRun)
	child.ConversationID = "conv-crash"
	child.Memo = json.RawMessage(`{"started":true}`)
	childCP, _ := json.Marshal(toolTaskCheckpoint{
		ParentTaskID: "parent",
		Step:         1,
		Call:         ai.ToolCall{ID: "c1", Name: "unsafe_mut", Arguments: `{}`},
		Args:         json.RawMessage(`{}`),
	})
	child.Checkpoint = childCP

	started, _, err := sched.Start(ctx, child)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	done, err := sched.Wait(ctx, started.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if execCount.Load() != 0 {
		t.Fatalf("unsafe tool was replayed! execCount=%d", execCount.Load())
	}
	var rec toolOutputRecord
	if err := json.Unmarshal(done.Result, &rec); err != nil {
		t.Fatalf("unmarshal record: %v", err)
	}
	if !rec.IsError || !strings.Contains(rec.Text, "interrupted: tool execution started before crash") || !strings.Contains(rec.Text, "dirty.txt") {
		t.Fatalf("unexpected non-replay record: %+v", rec)
	}
}
