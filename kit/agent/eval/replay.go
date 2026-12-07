package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/agent/core"
	"vibevalley.dev/vibevalley/kit/agent/durable"
	"vibevalley.dev/vibevalley/kit/agent/harness"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

// ReplaySpec configures an L2 JSONL prefix-slice replay from a recorded SQLite or JSONL store.
type ReplaySpec struct {
	SourcePath     string       `json:"sourcePath"`
	ConversationID string       `json:"conversationId,omitempty"`
	AtSeq          int64        `json:"atSeq"`
	Prompt         string       `json:"prompt"`
	Workspace      string       `json:"workspace,omitempty"`
	Profile        EvalProfile  `json:"profile"`
	Graders        []GraderSpec `json:"graders,omitempty"`
	TimeoutSecs    uint64       `json:"timeoutSecs,omitempty"`
}

// ReplayOutcome captures the output, metrics, and grader outcomes of a prefix-slice replay.
type ReplayOutcome struct {
	ConversationID string         `json:"conversationId"`
	AtSeq          int64          `json:"atSeq"`
	OutputDir      string         `json:"outputDir"`
	FinalOutput    string         `json:"finalOutput"`
	Metrics        TraceMetrics   `json:"metrics"`
	GraderResults  []GraderResult `json:"graderResults"`
	Passed         bool           `json:"passed"`
}

// RunReplay exports [1..=spec.AtSeq] from SQLite or JSONL into <outDir>/store,
// provisions <outDir>/workspace, executes one durable generation turn, and runs graders.
func RunReplay(ctx context.Context, spec *ReplaySpec, outDir string, client ai.ModelClient) (ReplayOutcome, error) {
	if spec == nil {
		return ReplayOutcome{}, durable.NewError(durable.ErrInvalid, "replay spec is nil")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return ReplayOutcome{}, durable.WrapError(durable.ErrInvalid, "create replay dir "+outDir, err)
	}
	source, err := durable.OpenAnyReadOnlyStore(ctx, spec.SourcePath)
	if err != nil {
		return ReplayOutcome{}, err
	}
	convID, err := ResolveRootConversation(ctx, source, spec.ConversationID)
	if err != nil {
		_ = source.Close(ctx)
		return ReplayOutcome{}, err
	}

	storeDir := filepath.Join(outDir, "store")
	workspaceDir := filepath.Join(outDir, "workspace")
	if err := os.RemoveAll(storeDir); err != nil {
		_ = source.Close(ctx)
		return ReplayOutcome{}, durable.WrapError(durable.ErrInvalid, "clean replay store "+storeDir, err)
	}
	if err := os.RemoveAll(workspaceDir); err != nil {
		_ = source.Close(ctx)
		return ReplayOutcome{}, durable.WrapError(durable.ErrInvalid, "clean replay workspace "+workspaceDir, err)
	}
	if err := os.MkdirAll(workspaceDir, 0o755); err != nil {
		_ = source.Close(ctx)
		return ReplayOutcome{}, durable.WrapError(durable.ErrInvalid, "create workspace "+workspaceDir, err)
	}
	if spec.Workspace != "" {
		if err := copyDirAll(spec.Workspace, workspaceDir); err != nil {
			_ = source.Close(ctx)
			return ReplayOutcome{}, err
		}
	}

	atSeq := spec.AtSeq
	if _, err := core.ExportConversationJSONL(ctx, source, convID, storeDir, durable.ExportOptions{
		AtSeq:           &atSeq,
		IncludeChildren: false,
		Fsync:           true,
	}); err != nil {
		_ = source.Close(ctx)
		return ReplayOutcome{}, err
	}
	_ = source.Close(ctx)

	profile := spec.Profile.withDefaults()
	provider := newEvalBrainProvider(profile, workspaceDir, client)
	telemetryPath := filepath.Join(storeDir, "telemetry.jsonl")
	sink, err := durable.OpenJsonlTelemetrySink(telemetryPath)
	if err != nil {
		return ReplayOutcome{}, err
	}
	h, err := harness.OpenJSONL(storeDir, provider)
	if err != nil {
		_ = sink.Close()
		return ReplayOutcome{}, err
	}
	h.WithTelemetry(sink)
	MountProfileExtensions(h, profile)
	if err := configureProfileBudget(ctx, h.Store(), convID, profile); err != nil {
		h.Close(ctx)
		_ = h.Store().Close(ctx)
		_ = sink.Close()
		return ReplayOutcome{}, err
	}
	if err := h.Recover(ctx); err != nil {
		h.Close(ctx)
		_ = h.Store().Close(ctx)
		_ = sink.Close()
		return ReplayOutcome{}, err
	}

	reqID := "eval-replay-" + kitcore.NewID()
	_, task, _, err := h.Submit(ctx, core.Request{
		Conversation: convID,
		Provider:     profile.Model,
		RequestID:    reqID,
		Prompt:       spec.Prompt,
		Source:       "eval_replay",
		System:       profile.SystemPrompt,
		WhenBusy:     core.WhenBusyReject,
	})
	if err != nil {
		h.Close(ctx)
		_ = h.Store().Close(ctx)
		_ = sink.Close()
		return ReplayOutcome{}, err
	}

	timeoutSecs := spec.TimeoutSecs
	if timeoutSecs == 0 {
		timeoutSecs = 120
	}
	timeout := time.Duration(timeoutSecs) * time.Second
	var runErr *string
	var finalOutput string
	done, waitErr := h.Scheduler().Wait(ctx, task.ID, timeout)
	if waitErr != nil {
		if durable.IsKind(waitErr, durable.ErrTimeout) {
			_ = h.Scheduler().Abort(ctx, task.ID)
			msg := fmt.Sprintf("replay timed out after %ds", timeoutSecs)
			runErr = &msg
		} else {
			msg := waitErr.Error()
			runErr = &msg
		}
	} else {
		if done.Status == durable.TaskTerminal && done.TerminalReason != "completed" {
			msg := done.ErrorText
			if msg == "" {
				msg = fmt.Sprintf("task ended with %s", done.TerminalReason)
			}
			runErr = &msg
		}
		var out taskOutputPayload
		if err := json.Unmarshal(done.Result, &out); err == nil {
			finalOutput = out.Output
		}
	}

	h.Close(ctx)
	_ = sink.Close()

	telemetry, err := durable.ReadTelemetryJSONL(telemetryPath)
	if err != nil {
		_ = h.Store().Close(ctx)
		return ReplayOutcome{}, err
	}
	metrics, err := AnalyzeStore(ctx, h.Store(), convID, telemetry)
	if err != nil {
		_ = h.Store().Close(ctx)
		return ReplayOutcome{}, err
	}
	if htmlDoc, htmlErr := ExportHTML(ctx, h.Store(), convID, telemetry); htmlErr == nil {
		_ = os.WriteFile(filepath.Join(outDir, "transcript.html"), []byte(htmlDoc), 0o644)
	}
	_ = h.Store().Close(ctx)

	graderResults := EvaluateGraders(ctx, spec.Graders, &GradeContext{
		Workspace:    workspaceDir,
		TaskPrompt:   spec.Prompt,
		FinalOutput:  finalOutput,
		Metrics:      &metrics,
		JudgeClient:  client,
		DefaultModel: profile.Model,
	})
	passed := runErr == nil
	if passed {
		for _, g := range graderResults {
			if !g.Passed {
				passed = false
				break
			}
		}
	}
	outcome := ReplayOutcome{
		ConversationID: convID,
		AtSeq:          spec.AtSeq,
		OutputDir:      outDir,
		FinalOutput:    finalOutput,
		Metrics:        metrics,
		GraderResults:  graderResults,
		Passed:         passed,
	}
	resultJSON, err := json.MarshalIndent(outcome, "", "  ")
	if err != nil {
		return ReplayOutcome{}, durable.WrapError(durable.ErrJSON, "encode replay_result.json", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "replay_result.json"), resultJSON, 0o644); err != nil {
		return ReplayOutcome{}, durable.WrapError(durable.ErrInvalid, "write replay_result.json", err)
	}
	return outcome, nil
}
