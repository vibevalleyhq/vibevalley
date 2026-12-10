package harness_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	"vibevalley.dev/vibevalley/pkg/agent/harness"
)

type mockClient struct {
	mu      sync.Mutex
	replies []ai.Completion
	seen    []ai.ChatRequest
}

func newMockClient(replies ...ai.Completion) *mockClient {
	return &mockClient{replies: replies}
}

func (m *mockClient) Complete(_ context.Context, req *ai.ChatRequest, on func(ai.Delta)) (*ai.Completion, error) {
	m.mu.Lock()
	m.seen = append(m.seen, *req)
	if len(m.replies) == 0 {
		m.mu.Unlock()
		return nil, &ai.BrainError{Kind: ai.ErrModel, Message: "unexpected model call"}
	}
	next := m.replies[0]
	m.replies = m.replies[1:]
	m.mu.Unlock()
	if next.Message.Content != nil && on != nil {
		on(ai.TextDelta(*next.Message.Content))
	}
	return &next, nil
}

type extPingTool struct{}

func (extPingTool) Spec() ai.ToolSpec {
	return ai.ToolSpec{
		Name:        "ext_ping",
		Description: "extension ping",
		Parameters:  json.RawMessage(`{"type":"object"}`),
	}
}
func (extPingTool) IsMCP() bool      { return false }
func (extPingTool) ReplaySafe() bool { return true }
func (extPingTool) Execute(_ context.Context, _ json.RawMessage, _ *core.ToolContext) core.ToolOutput {
	return core.ToolOutputOK("pong")
}

type sampleExtension struct {
	core.BaseExtension
}

func (sampleExtension) Name() string { return "sample-ext" }
func (sampleExtension) Tools() []core.Tool {
	return []core.Tool{extPingTool{}}
}
func (sampleExtension) Sections() []core.PromptSection {
	return []core.PromptSection{core.NewPromptSection("ExtSection", "remember extension convention")}
}

type textPayload struct {
	Text string `json:"text"`
}

type outputPayload struct {
	Output string `json:"output"`
}

func TestHarnessWorkerPromptForkAndStandInRecovery(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open sqlite memory store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	h := harness.FromStore(store, harness.WorkersOnly{})
	h.RegisterExtension(sampleExtension{})
	if err := h.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}

	client := newMockClient(ai.Completion{
		Message: ai.AssistantMessage("hello worker"),
		Finish:  ai.FinishReason{Kind: ai.FinishStop},
	})
	brain := core.NewBrain(client, "deepseek-chat", "base system")
	conv := harness.WorkerConversation("s1")

	var evMu sync.Mutex
	var recorded []core.AgentEvent
	if err := h.AttachWorker(ctx, conv, brain, func(ev core.AgentEvent) {
		evMu.Lock()
		recorded = append(recorded, ev)
		evMu.Unlock()
	}); err != nil {
		t.Fatalf("attach worker: %v", err)
	}

	_, task, _, err := h.Submit(ctx, core.Request{
		Conversation: conv,
		Provider:     "mock",
		RequestID:    "req-1",
		Prompt:       "hi",
		Source:       "user",
		System:       "base system",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	done, err := h.Scheduler().Wait(ctx, task.ID, 3*time.Second)
	if err != nil {
		t.Fatalf("wait task: %v", err)
	}
	if done.TerminalReason != "completed" {
		t.Fatalf("terminal reason = %q, want completed (error=%q)", done.TerminalReason, done.ErrorText)
	}

	evMu.Lock()
	var sawStart, sawDelta, sawEnd bool
	for _, ev := range recorded {
		switch ev.Kind {
		case core.EventAgentStart:
			sawStart = true
		case core.EventTextDelta:
			if ev.Delta == "hello worker" {
				sawDelta = true
			}
		case core.EventAgentEnd:
			sawEnd = true
		}
	}
	evMu.Unlock()
	if !sawStart || !sawDelta || !sawEnd {
		t.Fatalf("missing events: start=%v delta=%v end=%v", sawStart, sawDelta, sawEnd)
	}

	entries, err := h.Entries(ctx, conv)
	if err != nil {
		t.Fatalf("entries: %v", err)
	}
	var foundExtSection bool
	for _, e := range entries {
		if e.Kind == "pi.system" {
			var tp textPayload
			if err := json.Unmarshal(e.Payload, &tp); err == nil && strings.Contains(tp.Text, "remember extension convention") {
				foundExtSection = true
			}
		}
	}
	if !foundExtSection {
		t.Fatalf("expected pi.system entry to include extension section")
	}

	forkSeq := entries[len(entries)-1].Seq
	if err := store.Write(ctx, func(tx *durable.Tx) error {
		_, err := tx.ForkConversation(conv, "worker:s1-fork", "mock", "", forkSeq)
		return err
	}); err != nil {
		t.Fatalf("fork conversation: %v", err)
	}
	forkEntries, err := h.Entries(ctx, "worker:s1-fork")
	if err != nil {
		t.Fatalf("fork entries: %v", err)
	}
	if len(forkEntries) != len(entries) {
		t.Fatalf("fork entries len = %d, want %d", len(forkEntries), len(entries))
	}
	h.Close(ctx)

	// Reopen a fresh Harness on the same store without SampleExtension registered.
	client2 := newMockClient(ai.Completion{
		Message: ai.AssistantMessage("resumed without ext"),
		Finish:  ai.FinishReason{Kind: ai.FinishStop},
	})
	h2 := harness.FromStore(store, harness.WorkersOnly{})
	defer h2.Close(ctx)
	if err := h2.Recover(ctx); err != nil {
		t.Fatalf("recover h2: %v", err)
	}
	if err := h2.AttachWorker(ctx, conv, core.NewBrain(client2, "deepseek-chat", "base system"), nil); err != nil {
		t.Fatalf("attach worker h2: %v", err)
	}
	missing, err := h2.ReconcileSections(ctx, conv)
	if err != nil {
		t.Fatalf("reconcile sections: %v", err)
	}
	if len(missing) != 1 || missing[0].Key != "ExtSection" {
		t.Fatalf("missing sections = %+v, want [ExtSection]", missing)
	}

	_, t2, _, err := h2.Submit(ctx, core.Request{
		Conversation: conv,
		Provider:     "mock",
		RequestID:    "req-2",
		Prompt:       "follow up",
		Source:       "user",
		System:       "base system",
		WhenBusy:     core.WhenBusyReject,
	})
	if err != nil {
		t.Fatalf("submit req-2: %v", err)
	}
	d2, err := h2.Scheduler().Wait(ctx, t2.ID, 3*time.Second)
	if err != nil {
		t.Fatalf("wait t2: %v", err)
	}
	var out2 outputPayload
	if err := json.Unmarshal(d2.Result, &out2); err != nil {
		t.Fatalf("unmarshal d2 result: %v", err)
	}
	if out2.Output != "resumed without ext" {
		t.Fatalf("output = %q, want %q", out2.Output, "resumed without ext")
	}

	client2.mu.Lock()
	var sawExtPing bool
	if len(client2.seen) > 0 {
		for _, spec := range client2.seen[0].Tools {
			if spec.Name == "ext_ping" {
				sawExtPing = true
			}
		}
	}
	client2.mu.Unlock()
	if !sawExtPing {
		t.Fatalf("expected ext_ping stand-in tool spec to be preserved in ChatRequest")
	}

	var stubRecovery harness.StandInRecovery
	if err := store.Read(ctx, func(r *durable.Read) error {
		var err error
		stubRecovery, err = harness.ReconcileStandIn(r, conv, nil, nil)
		return err
	}); err != nil {
		t.Fatalf("reconcile stand-in: %v", err)
	}
	if len(stubRecovery.StubTools) != 1 {
		t.Fatalf("stub tools len = %d, want 1", len(stubRecovery.StubTools))
	}
	stubOut := stubRecovery.StubTools[0].Execute(ctx, json.RawMessage(`{}`), nil)
	if !stubOut.IsError || !strings.Contains(stubOut.Text, "ext_ping") {
		t.Fatalf("unexpected stub output: %+v", stubOut)
	}
}

type slowCancelClient struct {
	started chan struct{}
	once    sync.Once
}

func (c *slowCancelClient) Complete(ctx context.Context, _ *ai.ChatRequest, _ func(ai.Delta)) (*ai.Completion, error) {
	c.once.Do(func() { close(c.started) })
	select {
	case <-ctx.Done():
		return nil, &ai.BrainError{Kind: ai.ErrCancelled, Message: "cancelled"}
	case <-time.After(5 * time.Second):
		return &ai.Completion{
			Message: ai.AssistantMessage("never"),
			Finish:  ai.FinishReason{Kind: ai.FinishStop},
		}, nil
	}
}

func TestHarnessAbortCancelsActiveGenerationAndSettlesUnanswered(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open sqlite memory store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	h := harness.WorkersOnlyHarness(store)
	defer h.Close(ctx)
	if err := h.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}

	slow := &slowCancelClient{started: make(chan struct{})}
	conv := harness.WorkerConversation("abortable")
	if err := h.AttachWorker(ctx, conv, core.NewBrain(slow, "deepseek-chat", "sys"), nil); err != nil {
		t.Fatalf("attach worker: %v", err)
	}

	sub, task, _, err := h.Submit(ctx, core.Request{
		Conversation: conv,
		Provider:     "mock",
		RequestID:    "req-abort",
		Prompt:       "hang",
		Source:       "user",
		System:       "sys",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	select {
	case <-slow.started:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for model call to start")
	}

	aborted, err := h.AbortConversation(ctx, conv)
	if err != nil {
		t.Fatalf("abort conversation: %v", err)
	}
	if len(aborted) != 1 || aborted[0] != task.ID {
		t.Fatalf("aborted = %v, want [%s]", aborted, task.ID)
	}
	terminal, err := h.Scheduler().Wait(ctx, task.ID, 2*time.Second)
	if err != nil {
		t.Fatalf("wait terminal: %v", err)
	}
	if terminal.TerminalReason != "aborted" {
		t.Fatalf("terminal reason = %q, want aborted", terminal.TerminalReason)
	}

	var status durable.SubmissionStatus
	if err := store.Read(ctx, func(r *durable.Read) error {
		s, err := r.Submission(sub.ID)
		if err != nil {
			return err
		}
		status = s.Status
		return nil
	}); err != nil {
		t.Fatalf("read submission: %v", err)
	}
	if status != durable.SubmissionUnanswered {
		t.Fatalf("submission status = %q, want unanswered", status)
	}
}
