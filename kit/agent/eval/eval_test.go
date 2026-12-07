package eval_test

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/agent/durable"
	"vibevalley.dev/vibevalley/kit/agent/eval"
)

type scriptedClient struct {
	mu      sync.Mutex
	replies []ai.Completion
}

func newScriptedClient(replies ...ai.Completion) *scriptedClient {
	return &scriptedClient{replies: replies}
}

func (c *scriptedClient) Complete(_ context.Context, _ *ai.ChatRequest, on func(ai.Delta)) (*ai.Completion, error) {
	c.mu.Lock()
	if len(c.replies) == 0 {
		c.mu.Unlock()
		return nil, &ai.BrainError{Kind: ai.ErrModel, Message: "no scripted reply left"}
	}
	next := c.replies[0]
	c.replies = c.replies[1:]
	c.mu.Unlock()
	if next.Message.Content != nil && on != nil {
		on(ai.TextDelta(*next.Message.Content))
	}
	return &next, nil
}

func TestPassAtKAndPassPowK(t *testing.T) {
	if got := eval.PassAtK(5, 0, 1); got != 0 {
		t.Fatalf("PassAtK(5,0,1) = %v, want 0", got)
	}
	if got := eval.PassAtK(5, 5, 1); got != 1 {
		t.Fatalf("PassAtK(5,5,1) = %v, want 1", got)
	}
	if got := eval.PassAtK(4, 2, 2); math.Abs(got-(1.0-1.0/6.0)) > 1e-9 {
		t.Fatalf("PassAtK(4,2,2) = %v, want %v", got, 5.0/6.0)
	}
	if got := eval.PassPowK(4, 2, 2); math.Abs(got-0.25) > 1e-9 {
		t.Fatalf("PassPowK(4,2,2) = %v, want 0.25", got)
	}
}

func TestEvalRunnerAndReplayAndHTML(t *testing.T) {
	ctx := context.Background()
	outDir := t.TempDir()

	suite := &eval.EvalSuite{
		Name:          "smoke-suite",
		Trials:        1,
		BalancedOrder: true,
		Profiles: []eval.EvalProfile{
			eval.VanillaProfile(),
			eval.CodeModeProfile(),
		},
		Tasks: []eval.EvalTask{
			{
				ID:     "create-hello",
				Prompt: "Write hello.txt with content hi",
				Workspace: eval.WorkspaceFixture{
					Kind: eval.FixtureInlineFiles,
					Files: map[string]string{
						"README.md": "# demo\n",
					},
					InitGit: false,
				},
				Graders: []eval.GraderSpec{
					{Kind: eval.GraderFileExists, Path: "hello.txt"},
					{Kind: eval.GraderFileContains, Path: "hello.txt", Needle: "hi"},
					{Kind: eval.GraderFileNotContains, Path: "hello.txt", Needle: "bye"},
					{Kind: eval.GraderOutputContains, Needle: "done"},
					{Kind: eval.GraderExpectedTool, Name: "write", MinCalls: 1},
					{Kind: eval.GraderForbiddenTool, Name: "bash"},
				},
				TimeoutSecs: 30,
			},
		},
	}

	writeCall := ai.ToolCall{
		ID:        "c1",
		Name:      "write",
		Arguments: `{"path":"hello.txt","content":"hi"}`,
	}
	report, err := (eval.EvalRunner{}).Run(ctx, suite, outDir, func(_ *eval.EvalProfile, _ *eval.EvalTask, _ int) ai.ModelClient {
		return newScriptedClient(
			ai.Completion{
				Message: ai.Message{
					Role:      ai.RoleAssistant,
					ToolCalls: []ai.ToolCall{writeCall},
				},
				Finish: ai.FinishReason{Kind: ai.FinishToolCalls},
				Usage:  ai.Usage{Input: 100, Output: 20},
			},
			ai.Completion{
				Message: ai.AssistantMessage("all done"),
				Finish:  ai.FinishReason{Kind: ai.FinishStop},
				Usage:   ai.Usage{Input: 120, Output: 10},
			},
		)
	})
	if err != nil {
		t.Fatalf("eval runner: %v", err)
	}
	if len(report.Trials) != 2 {
		t.Fatalf("trials len = %d, want 2", len(report.Trials))
	}
	for _, tr := range report.Trials {
		if !tr.Passed {
			t.Fatalf("trial %s/%s failed: err=%v graders=%+v", tr.TaskID, tr.Profile, tr.Error, tr.GraderResults)
		}
		if tr.Metrics.ToolCallsByName["write"] != 1 {
			t.Fatalf("expected 1 write call in metrics, got %+v", tr.Metrics.ToolCallsByName)
		}
	}
	if len(report.Pairwise) != 1 || report.Pairwise[0].Ties != 1 {
		t.Fatalf("unexpected pairwise: %+v", report.Pairwise)
	}
	md := report.RenderMarkdown()
	if !strings.Contains(md, "smoke-suite") || !strings.Contains(md, "Pairwise Comparison") {
		t.Fatalf("unexpected markdown:\n%s", md)
	}

	// Verify AnalyzePath + RenderTimeline + RunReplay on the recorded JSONL store.
	firstStore := report.Trials[0].StoreDir
	metrics, err := eval.AnalyzePath(ctx, firstStore, "")
	if err != nil {
		t.Fatalf("analyze path: %v", err)
	}
	if metrics.Turns != 2 || metrics.ToolCallsTotal != 1 {
		t.Fatalf("unexpected analyzed metrics: %+v", metrics)
	}

	roStore, err := durable.OpenAnyReadOnlyStore(ctx, firstStore)
	if err != nil {
		t.Fatalf("open read-only: %v", err)
	}
	timeline, err := eval.RenderTimeline(ctx, roStore, metrics.ConversationID)
	if err != nil {
		t.Fatalf("render timeline: %v", err)
	}
	if !strings.Contains(timeline, "write(") {
		t.Fatalf("expected timeline to mention write call:\n%s", timeline)
	}
	htmlDoc, err := eval.ExportHTML(ctx, roStore, metrics.ConversationID, nil)
	if err != nil {
		t.Fatalf("export html: %v", err)
	}
	if !strings.Contains(htmlDoc, "<!DOCTYPE html>") || !strings.Contains(htmlDoc, "Conversation Trace") {
		t.Fatalf("unexpected html output")
	}
	_ = roStore.Close(ctx)

	replayDir := filepath.Join(outDir, "replay-out")
	outcome, err := eval.RunReplay(ctx, &eval.ReplaySpec{
		SourcePath: firstStore,
		AtSeq:      2,
		Prompt:     "confirm replay",
		Workspace:  report.Trials[0].WorkspaceDir,
		Profile:    eval.VanillaProfile(),
		Graders: []eval.GraderSpec{
			{Kind: eval.GraderOutputContains, Needle: "replayed ok"},
			{Kind: eval.GraderFileExists, Path: "hello.txt"},
		},
		TimeoutSecs: 30,
	}, replayDir, newScriptedClient(ai.Completion{
		Message: ai.AssistantMessage("replayed ok"),
		Finish:  ai.FinishReason{Kind: ai.FinishStop},
	}))
	if err != nil {
		t.Fatalf("run replay: %v", err)
	}
	if !outcome.Passed || outcome.FinalOutput != "replayed ok" {
		t.Fatalf("unexpected replay outcome: %+v", outcome)
	}
	if _, err := os.Stat(filepath.Join(replayDir, "replay_result.json")); err != nil {
		t.Fatalf("missing replay_result.json: %v", err)
	}
	rawResult, err := os.ReadFile(filepath.Join(replayDir, "replay_result.json"))
	if err != nil || !json.Valid(rawResult) {
		t.Fatalf("invalid replay_result.json: err=%v", err)
	}
}
