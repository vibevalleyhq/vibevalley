package agent_test

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/kit/agent"
	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/agent/core"
	"vibevalley.dev/vibevalley/kit/agent/durable"
	"vibevalley.dev/vibevalley/kit/agent/extensions"
	"vibevalley.dev/vibevalley/kit/agent/harness"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

type scriptedClient struct {
	mu      sync.Mutex
	answers []ai.Completion
	seen    []ai.ChatRequest
}

func newScripted(answers ...ai.Completion) *scriptedClient {
	return &scriptedClient{answers: answers}
}

func (s *scriptedClient) Complete(_ context.Context, req *ai.ChatRequest, on func(ai.Delta)) (*ai.Completion, error) {
	s.mu.Lock()
	s.seen = append(s.seen, *req)
	if len(s.answers) == 0 {
		s.mu.Unlock()
		return nil, &ai.BrainError{Kind: ai.ErrModel, Message: "no answer left"}
	}
	ans := s.answers[0]
	s.answers = s.answers[1:]
	s.mu.Unlock()
	if ans.Message.Content != nil && on != nil {
		on(ai.TextDelta(*ans.Message.Content))
	}
	return &ans, nil
}

func say(text string) ai.Completion {
	t := text
	return ai.Completion{
		Message: ai.Message{
			Role:    ai.RoleAssistant,
			Content: &t,
		},
		Finish: ai.FinishReason{Kind: ai.FinishStop},
		Usage:  ai.Usage{Input: 100, Output: 10},
	}
}

func callTool(id, name, rawArgs string) ai.Completion {
	reasoning := "I should use a tool"
	return ai.Completion{
		Message: ai.Message{
			Role:      ai.RoleAssistant,
			Content:   nil,
			Reasoning: &reasoning,
			ToolCalls: []ai.ToolCall{{
				ID:        id,
				Name:      name,
				Arguments: rawArgs,
			}},
		},
		Finish: ai.FinishReason{Kind: ai.FinishToolCalls},
		Usage:  ai.Usage{Input: 100, Output: 5, CacheRead: 50},
	}
}

type counterTool struct {
	mu   sync.Mutex
	runs int
	safe bool
}

func (c *counterTool) Spec() ai.ToolSpec {
	return ai.ToolSpec{
		Name:        "count",
		Description: "counts",
		Parameters:  json.RawMessage(`{"type":"object"}`),
	}
}
func (c *counterTool) IsMCP() bool      { return false }
func (c *counterTool) ReplaySafe() bool { return c.safe }
func (c *counterTool) Execute(_ context.Context, _ json.RawMessage, _ *core.ToolContext) core.ToolOutput {
	c.mu.Lock()
	c.runs++
	c.mu.Unlock()
	return core.ToolOutputOK("counted")
}
func (c *counterTool) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.runs
}

func newTestBrain(client ai.ModelClient, tools ...core.Tool) *core.Brain {
	b := agent.NewBrain(client, "deepseek-flash", "You are a test.")
	b.Tools = tools
	return b
}

func openWorkerHarness(t *testing.T, ctx context.Context, store *durable.Store) *harness.Harness {
	t.Helper()
	h := harness.WorkersOnlyHarness(store)
	h.RegisterExtension(extensions.DefaultGovernanceExtension())
	h.RegisterExtension(extensions.DefaultTodoExtension().WithoutGlobalTools())
	h.RegisterExtension(extensions.NewSubagentExtension("VibeValley").WithoutGlobalTools())
	if err := h.Recover(ctx); err != nil {
		t.Fatalf("recover harness: %v", err)
	}
	return h
}

func TestTurnWithToolCallRunsToolAndAnswers(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	h := openWorkerHarness(t, ctx, store)
	defer h.Close(ctx)

	counter := &counterTool{safe: false}
	client := newScripted(callTool("c1", "count", `{}`), say("done"))
	conv := harness.WorkerConversation("t1")

	var evMu sync.Mutex
	var events []core.AgentEvent
	if err := h.AttachWorker(ctx, conv, newTestBrain(client, counter), func(ev core.AgentEvent) {
		evMu.Lock()
		events = append(events, ev)
		evMu.Unlock()
	}); err != nil {
		t.Fatalf("attach worker: %v", err)
	}

	_, task, _, err := h.Submit(ctx, core.Request{
		Conversation: conv,
		Provider:     "deepseek-flash",
		RequestID:    "req-1",
		Prompt:       "please count",
		Source:       "user",
		System:       "You are a test.",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	done, err := h.Scheduler().Wait(ctx, task.ID, 10*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if done.TerminalReason != "completed" {
		t.Fatalf("terminal reason = %q, want completed", done.TerminalReason)
	}
	if counter.count() != 1 {
		t.Fatalf("counter runs = %d, want 1", counter.count())
	}

	client.mu.Lock()
	if len(client.seen) != 2 {
		client.mu.Unlock()
		t.Fatalf("seen len = %d, want 2", len(client.seen))
	}
	secondMsgs := client.seen[1].Messages
	client.mu.Unlock()

	if len(secondMsgs) < 4 {
		t.Fatalf("secondMsgs len = %d, want >= 4", len(secondMsgs))
	}
	wire2 := secondMsgs[2].ToWire()
	var assistantWire struct {
		Role             string          `json:"role"`
		Content          json.RawMessage `json:"content"`
		ReasoningContent string          `json:"reasoning_content"`
		ToolCalls        []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tool_calls"`
	}
	if err := json.Unmarshal(wire2, &assistantWire); err != nil {
		t.Fatalf("unmarshal wire2: %v", err)
	}
	if string(assistantWire.Content) != "null" || assistantWire.ReasoningContent != "I should use a tool" ||
		len(assistantWire.ToolCalls) != 1 || assistantWire.ToolCalls[0].Function.Name != "count" {
		t.Fatalf("unexpected wire2: %s", string(wire2))
	}
	if secondMsgs[3].Role != ai.RoleTool || secondMsgs[3].ToolCallID == nil || *secondMsgs[3].ToolCallID != "c1" {
		t.Fatalf("unexpected tool result message: %+v", secondMsgs[3])
	}

	evMu.Lock()
	last := events[len(events)-1]
	var sawToolStart bool
	for _, ev := range events {
		if ev.Kind == core.EventToolStart && ev.Name == "count" {
			sawToolStart = true
		}
	}
	evMu.Unlock()
	if last.Kind != core.EventAgentEnd || last.Outcome != core.TurnCompleted || last.Text != "done" ||
		last.Usage.Input != 200 || last.Usage.CacheRead != 50 || !sawToolStart {
		t.Fatalf("unexpected AgentEnd / tool events: last=%+v sawToolStart=%v", last, sawToolStart)
	}
}

func TestTranscriptSurvivesReopenAndFeedsNextTurn(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "execution.db")
	conv := harness.WorkerConversation("reopen")
	client := newScripted(say("first answer"), say("second answer"))

	s1, err := durable.OpenSQLiteFileStore(ctx, dbPath)
	if err != nil {
		t.Fatalf("open s1: %v", err)
	}
	h1 := openWorkerHarness(t, ctx, s1)
	if err := h1.AttachWorker(ctx, conv, newTestBrain(client), nil); err != nil {
		t.Fatalf("attach 1: %v", err)
	}
	_, t1, _, err := h1.Submit(ctx, core.Request{
		Conversation: conv,
		Provider:     "deepseek-flash",
		RequestID:    "r1",
		Prompt:       "one",
		Source:       "user",
		System:       "You are a test.",
	})
	if err != nil {
		t.Fatalf("submit 1: %v", err)
	}
	if _, err := h1.Scheduler().Wait(ctx, t1.ID, 10*time.Second); err != nil {
		t.Fatalf("wait 1: %v", err)
	}
	h1.Close(ctx)
	_ = s1.Close(ctx)

	s2, err := durable.OpenSQLiteFileStore(ctx, dbPath)
	if err != nil {
		t.Fatalf("open s2: %v", err)
	}
	h2 := openWorkerHarness(t, ctx, s2)
	if err := h2.AttachWorker(ctx, conv, newTestBrain(client), nil); err != nil {
		t.Fatalf("attach 2: %v", err)
	}
	_, t2, _, err := h2.Submit(ctx, core.Request{
		Conversation: conv,
		Provider:     "deepseek-flash",
		RequestID:    "r2",
		Prompt:       "two",
		Source:       "user",
		System:       "You are a test.",
	})
	if err != nil {
		t.Fatalf("submit 2: %v", err)
	}
	if _, err := h2.Scheduler().Wait(ctx, t2.ID, 10*time.Second); err != nil {
		t.Fatalf("wait 2: %v", err)
	}
	h2.Close(ctx)
	_ = s2.Close(ctx)

	client.mu.Lock()
	msgs := client.seen[1].Messages
	client.mu.Unlock()
	want := []string{"You are a test.", "one", "first answer", "two"}
	if len(msgs) != len(want) {
		t.Fatalf("msgs len = %d, want %d", len(msgs), len(want))
	}
	for i, w := range want {
		if msgs[i].Content == nil || *msgs[i].Content != w {
			t.Fatalf("msg[%d] = %v, want %q", i, msgs[i].Content, w)
		}
	}
}

func seedCrashedMidTool(t *testing.T, ctx context.Context, dbPath, conv string) string {
	t.Helper()
	store, err := durable.OpenSQLiteFileStore(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	var genID string
	if err := store.Write(ctx, func(tx *durable.Tx) error {
		if _, err := tx.CreateConversation(conv, "deepseek-flash"); err != nil {
			return err
		}
		if _, err := tx.AppendEntry(conv, "pi.system", json.RawMessage(`{"text":"You are a test.","delta":false}`)); err != nil {
			return err
		}
		if _, err := tx.AppendEntry(conv, "pi.user", json.RawMessage(`{"text":"count it","source":"user"}`)); err != nil {
			return err
		}
		sub, _, err := tx.Submit(conv, "r1", "prompt", json.RawMessage(`{"text":"count it"}`), "")
		if err != nil {
			return err
		}
		sub, err = tx.SetSubmissionStatus(sub.ID, durable.SubmissionPlaced)
		if err != nil {
			return err
		}
		genID = "gen-" + sub.ID

		childCP, _ := json.Marshal(struct {
			ParentTaskID string          `json:"parentTaskId"`
			Step         int             `json:"step"`
			Call         ai.ToolCall     `json:"call"`
			Args         json.RawMessage `json:"args"`
			Prompt       string          `json:"prompt"`
			SubmissionID string          `json:"submissionId"`
			RequestID    string          `json:"requestId"`
			Iteration    uint32          `json:"iteration"`
		}{
			ParentTaskID: genID,
			Step:         1,
			Call:         ai.ToolCall{ID: "c1", Name: "count", Arguments: "{}"},
			Args:         json.RawMessage(`{}`),
			Prompt:       "count it",
			SubmissionID: sub.ID,
			RequestID:    "r1",
		})
		child := durable.NewTask(core.ToolKind, core.ToolRun)
		child.OwnerTaskID = genID
		child.ConversationID = conv
		child.DedupKey = genID + ":s1:cc1"
		child.Memo = json.RawMessage(`{"started":true}`)
		child.Checkpoint = childCP
		createdChild, _, err := tx.CreateTask(child)
		if err != nil {
			return err
		}

		genCP, _ := json.Marshal(struct {
			Prompt     string        `json:"prompt"`
			Submission string        `json:"submission"`
			RequestID  string        `json:"requestId"`
			Step       int           `json:"step"`
			Calls      []ai.ToolCall `json:"calls"`
			Index      int           `json:"index"`
			BatchCalls []string      `json:"batchCalls"`
		}{
			Prompt:     "count it",
			Submission: sub.ID,
			RequestID:  "r1",
			Step:       1,
			Calls:      []ai.ToolCall{{ID: "c1", Name: "count", Arguments: "{}"}},
			Index:      0,
			BatchCalls: []string{createdChild.ID},
		})
		genTask := durable.NewTask(core.GenerationKind, core.PhaseToolJoin)
		genTask.ID = genID
		genTask.ConversationID = conv
		genTask.Status = durable.TaskWaiting
		mode := durable.WaitModeAllSettled
		genTask.WaitMode = &mode
		genTask.WaitTaskIDs = []string{createdChild.ID}
		genTask.Checkpoint = genCP
		if _, _, err := tx.CreateTask(genTask); err != nil {
			return err
		}
		assistantPayload, _ := json.Marshal(struct {
			Text           *string `json:"text"`
			Reasoning      string  `json:"reasoning"`
			ToolCalls      []any   `json:"toolCalls"`
			GenerationTask string  `json:"generationTask"`
		}{
			Text:      nil,
			Reasoning: "I should use a tool",
			ToolCalls: []any{struct {
				ID           string          `json:"id"`
				ToolName     string          `json:"toolName"`
				ArgsJSON     json.RawMessage `json:"argsJson"`
				RawArguments string          `json:"rawArguments"`
			}{
				ID:           "c1",
				ToolName:     "count",
				ArgsJSON:     json.RawMessage(`{}`),
				RawArguments: "{}",
			}},
			GenerationTask: genID,
		})
		_, err = tx.AppendEntry(conv, "pi.assistant", assistantPayload)
		return err
	}); err != nil {
		t.Fatalf("seed crashed mid-tool: %v", err)
	}
	_ = store.Close(ctx)
	return genID
}

func TestCrashRecoveryDoesNotRerunUnsafeTool(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "execution.db")
	conv := harness.WorkerConversation("crash-unsafe")
	genID := seedCrashedMidTool(t, ctx, dbPath, conv)

	counter := &counterTool{safe: false}
	client := newScripted(say("I checked; carrying on"))
	store, err := durable.OpenSQLiteFileStore(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()
	h := openWorkerHarness(t, ctx, store)
	defer h.Close(ctx)

	if err := h.AttachWorker(ctx, conv, newTestBrain(client, counter), nil); err != nil {
		t.Fatalf("attach: %v", err)
	}
	done, err := h.Scheduler().Wait(ctx, genID, 10*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if done.TerminalReason != "completed" {
		t.Fatalf("terminal reason = %q, want completed", done.TerminalReason)
	}
	if counter.count() != 0 {
		t.Fatalf("unsafe tool was replayed %d times, want 0", counter.count())
	}
	client.mu.Lock()
	last := client.seen[0].Messages[len(client.seen[0].Messages)-1]
	client.mu.Unlock()
	if last.Role != ai.RoleTool || last.Content == nil || !strings.Contains(*last.Content, "interrupted") {
		t.Fatalf("unexpected recovery tool result: %+v", last)
	}
}

func TestCrashRecoveryRerunsReadOnlyTool(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "execution.db")
	conv := harness.WorkerConversation("crash-safe")
	genID := seedCrashedMidTool(t, ctx, dbPath, conv)

	counter := &counterTool{safe: true}
	client := newScripted(say("ok"))
	store, err := durable.OpenSQLiteFileStore(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()
	h := openWorkerHarness(t, ctx, store)
	defer h.Close(ctx)

	if err := h.AttachWorker(ctx, conv, newTestBrain(client, counter), nil); err != nil {
		t.Fatalf("attach: %v", err)
	}
	done, err := h.Scheduler().Wait(ctx, genID, 10*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if done.TerminalReason != "completed" || counter.count() != 1 {
		t.Fatalf("terminal=%q runs=%d, want completed & 1", done.TerminalReason, counter.count())
	}
}

func TestAbortStopsBeforeNextStep(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	h := openWorkerHarness(t, ctx, store)
	defer h.Close(ctx)

	tg := kitcore.NewTaskGroup(ctx)
	defer tg.Shutdown(time.Second)

	counter := &counterTool{safe: false}
	client := newScripted(callTool("c1", "count", `{}`), say("never"))
	conv := harness.WorkerConversation("abort")
	if err := h.AttachWorker(ctx, conv, newTestBrain(client, counter), func(ev core.AgentEvent) {
		if ev.Kind == core.EventToolEnd {
			tg.Go("test.abort", func(runCtx context.Context) {
				_, _ = h.AbortConversation(runCtx, conv)
			})
		}
	}); err != nil {
		t.Fatalf("attach: %v", err)
	}

	_, task, _, err := h.Submit(ctx, core.Request{
		Conversation: conv,
		Provider:     "deepseek-flash",
		RequestID:    "r1",
		Prompt:       "go",
		Source:       "user",
		System:       "You are a test.",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	done, err := h.Scheduler().Wait(ctx, task.ID, 10*time.Second)
	if err != nil {
		t.Fatalf("wait: %v", err)
	}
	if done.TerminalReason != "aborted" {
		t.Fatalf("terminal reason = %q, want aborted", done.TerminalReason)
	}
	client.mu.Lock()
	seenLen := len(client.seen)
	client.mu.Unlock()
	if seenLen != 1 {
		t.Fatalf("seen len = %d, want 1", seenLen)
	}
}

func TestDeepSeekStreamFoldRequestBodyAndPricing(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"Let me "}}]}`,
		`data: {"choices":[{"index":0,"delta":{"reasoning_content":"look."}}]}`,
		`data: {"choices":[{"index":0,"delta":{"content":"Checking "}}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"name":"read","arguments":"{\"pa"}}]}}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_late","function":{"arguments":"th\":\"a.txt\"}"}}]}}]}`,
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls","usage":{"prompt_tokens":1200,"completion_tokens":40,"prompt_cache_hit_tokens":1000}}]}`,
		"data: [DONE]",
	}, "\n\n")

	var deltas []ai.Delta
	comp, err := ai.FoldStream(context.Background(), strings.NewReader(stream), func(d ai.Delta) {
		deltas = append(deltas, d)
	})
	if err != nil {
		t.Fatalf("fold stream: %v", err)
	}
	if comp.Finish.Kind != ai.FinishToolCalls || comp.Message.Reasoning == nil || *comp.Message.Reasoning != "Let me look." ||
		comp.Message.Content == nil || *comp.Message.Content != "Checking " || len(comp.Message.ToolCalls) != 1 ||
		comp.Message.ToolCalls[0].ID != "call_late" || comp.Usage.CacheRead != 1000 || len(deltas) != 3 {
		t.Fatalf("unexpected folded completion: %+v deltas=%d", comp, len(deltas))
	}

	req := &ai.ChatRequest{
		Model:    "deepseek-flash",
		Messages: []ai.Message{ai.UserMessage("hi")},
	}
	var body struct {
		Thinking struct {
			Type string `json:"type"`
		} `json:"thinking"`
		ReasoningEffort string `json:"reasoning_effort"`
		Stream          bool   `json:"stream"`
	}
	if err := json.Unmarshal(ai.RequestBody(req), &body); err != nil {
		t.Fatalf("unmarshal body 1: %v", err)
	}
	if body.Thinking.Type != "disabled" || !body.Stream {
		t.Fatalf("unexpected body 1: %+v", body)
	}
	effort := "high"
	req.Effort = &effort
	if err := json.Unmarshal(ai.RequestBody(req), &body); err != nil {
		t.Fatalf("unmarshal body 2: %v", err)
	}
	if body.Thinking.Type != "enabled" || body.ReasoningEffort != "high" {
		t.Fatalf("unexpected body 2: %+v", body)
	}

	price, ok := agent.DeepSeekPrice("deepseek-flash")
	if !ok {
		t.Fatalf("missing deepseek-flash price")
	}
	usd := agent.ChargeUSD(price, ai.Usage{Input: 1_000_000, Output: 1_000_000, CacheRead: 500_000})
	if math.Abs(usd-(price.Input*0.5+price.CacheRead*0.5+price.Output)) > 1e-9 {
		t.Fatalf("unexpected charge usd: %v", usd)
	}
}
