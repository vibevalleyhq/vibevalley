package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/agent/core"
	"vibevalley.dev/vibevalley/kit/agent/durable"
	"vibevalley.dev/vibevalley/kit/agent/harness"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

// WorkspaceFixtureKind discriminates how a benchmark trial's isolated workspace is provisioned.
type WorkspaceFixtureKind string

const (
	FixtureEmpty       WorkspaceFixtureKind = "empty"
	FixtureInlineFiles WorkspaceFixtureKind = "inlineFiles"
	FixtureCopyDir     WorkspaceFixtureKind = "copyDir"
	FixtureGitCheckout WorkspaceFixtureKind = "gitCheckout"
)

// WorkspaceFixture describes the initial filesystem state of an isolated eval trial.
type WorkspaceFixture struct {
	Kind    WorkspaceFixtureKind `json:"kind"`
	InitGit bool                 `json:"initGit,omitempty"`
	Files   map[string]string    `json:"files,omitempty"`
	Path    string               `json:"path,omitempty"`
	Repo    string               `json:"repo,omitempty"`
	Rev     string               `json:"rev,omitempty"`
}

// EvalTask defines one benchmark task prompt, workspace fixture, graders, and timeout.
type EvalTask struct {
	ID          string           `json:"id"`
	Prompt      string           `json:"prompt"`
	Workspace   WorkspaceFixture `json:"workspace"`
	Graders     []GraderSpec     `json:"graders,omitempty"`
	TimeoutSecs uint64           `json:"timeoutSecs,omitempty"`
}

// EvalSuite defines a multi-profile, multi-trial benchmark specification.
type EvalSuite struct {
	Name          string        `json:"name"`
	Trials        int           `json:"trials"`
	BalancedOrder bool          `json:"balancedOrder"`
	Profiles      []EvalProfile `json:"profiles"`
	Tasks         []EvalTask    `json:"tasks"`
}

// TrialRecord captures the complete outcome, metrics, graders, and artifact paths of one trial.
type TrialRecord struct {
	TaskID        string         `json:"taskId"`
	Profile       string         `json:"profile"`
	Trial         int            `json:"trial"`
	Passed        bool           `json:"passed"`
	Error         *string        `json:"error,omitempty"`
	FinalOutput   string         `json:"finalOutput"`
	Metrics       TraceMetrics   `json:"metrics"`
	GraderResults []GraderResult `json:"graderResults"`
	StoreDir      string         `json:"storeDir"`
	WorkspaceDir  string         `json:"workspaceDir"`
}

// EvalRunner executes an EvalSuite into isolated JSONL trial stores and emits reports.
type EvalRunner struct{}

// ClientFactory constructs a ModelClient for a specific (profile, task, trial) invocation.
type ClientFactory func(profile *EvalProfile, task *EvalTask, trial int) ai.ModelClient

// Run executes every (task, trial) across profiles in balanced rotated order, streaming each
// finished trial to <outDir>/results.jsonl and writing <outDir>/report.{json,md}.
func (EvalRunner) Run(ctx context.Context, suite *EvalSuite, outDir string, factory ClientFactory) (EvalReport, error) {
	if suite == nil {
		return EvalReport{}, durable.NewError(durable.ErrInvalid, "eval suite is nil")
	}
	if len(suite.Profiles) == 0 {
		return EvalReport{}, durable.NewError(durable.ErrInvalid, "eval suite has no profiles")
	}
	if len(suite.Tasks) == 0 {
		return EvalReport{}, durable.NewError(durable.ErrInvalid, "eval suite has no tasks")
	}
	trialsCount := suite.Trials
	if trialsCount <= 0 {
		return EvalReport{}, durable.NewError(durable.ErrInvalid, "eval suite trials must be >= 1")
	}
	seenProfiles := make(map[string]struct{}, len(suite.Profiles))
	for _, p := range suite.Profiles {
		if strings.TrimSpace(p.Name) == "" {
			return EvalReport{}, durable.NewError(durable.ErrInvalid, fmt.Sprintf("duplicate or empty profile name: %q", p.Name))
		}
		if _, dup := seenProfiles[p.Name]; dup {
			return EvalReport{}, durable.NewError(durable.ErrInvalid, fmt.Sprintf("duplicate or empty profile name: %q", p.Name))
		}
		seenProfiles[p.Name] = struct{}{}
	}
	seenTasks := make(map[string]struct{}, len(suite.Tasks))
	for _, t := range suite.Tasks {
		if strings.TrimSpace(t.ID) == "" {
			return EvalReport{}, durable.NewError(durable.ErrInvalid, fmt.Sprintf("duplicate or empty task id: %q", t.ID))
		}
		if _, dup := seenTasks[t.ID]; dup {
			return EvalReport{}, durable.NewError(durable.ErrInvalid, fmt.Sprintf("duplicate or empty task id: %q", t.ID))
		}
		seenTasks[t.ID] = struct{}{}
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return EvalReport{}, durable.WrapError(durable.ErrInvalid, "create eval output "+outDir, err)
	}
	resultsPath := filepath.Join(outDir, "results.jsonl")
	resultsFile, err := os.OpenFile(resultsPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return EvalReport{}, durable.WrapError(durable.ErrInvalid, "open "+resultsPath, err)
	}
	defer func() { _ = resultsFile.Close() }()

	nProfiles := len(suite.Profiles)
	trialsOut := make([]TrialRecord, 0, len(suite.Tasks)*trialsCount*nProfiles)

	for taskIdx := range suite.Tasks {
		task := &suite.Tasks[taskIdx]
		for trial := range trialsCount {
			order := make([]int, nProfiles)
			for i := range nProfiles {
				if suite.BalancedOrder {
					order[i] = (i + trial + taskIdx) % nProfiles
				} else {
					order[i] = i
				}
			}
			for _, pIdx := range order {
				profile := suite.Profiles[pIdx].withDefaults()
				client := factory(&profile, task, trial)
				rec, err := runSingleTrial(ctx, outDir, task, profile, trial, client)
				if err != nil {
					return EvalReport{}, err
				}
				line, err := json.Marshal(rec)
				if err != nil {
					return EvalReport{}, durable.WrapError(durable.ErrJSON, "encode trial record", err)
				}
				if _, err := resultsFile.Write(append(line, '\n')); err != nil {
					return EvalReport{}, durable.WrapError(durable.ErrInvalid, "write results.jsonl", err)
				}
				trialsOut = append(trialsOut, rec)
			}
		}
	}

	profileOrder := make([]string, len(suite.Profiles))
	for i, p := range suite.Profiles {
		profileOrder[i] = p.Name
	}
	report := ComputeReport(suite.Name, trialsCount, profileOrder, trialsOut)
	reportJSON, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return EvalReport{}, durable.WrapError(durable.ErrJSON, "encode report.json", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "report.json"), reportJSON, 0o644); err != nil {
		return EvalReport{}, durable.WrapError(durable.ErrInvalid, "write report.json", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "report.md"), []byte(report.RenderMarkdown()), 0o644); err != nil {
		return EvalReport{}, durable.WrapError(durable.ErrInvalid, "write report.md", err)
	}
	return report, nil
}

type taskOutputPayload struct {
	Output string `json:"output"`
}

func runSingleTrial(ctx context.Context, outDir string, task *EvalTask, profile EvalProfile, trial int, client ai.ModelClient) (TrialRecord, error) {
	trialDir := filepath.Join(outDir, "trials", task.ID, profile.Name, fmt.Sprintf("trial-%d", trial))
	if err := os.RemoveAll(trialDir); err != nil {
		return TrialRecord{}, durable.WrapError(durable.ErrInvalid, "clean "+trialDir, err)
	}
	workspaceDir := filepath.Join(trialDir, "workspace")
	storeDir := filepath.Join(trialDir, "store")
	if err := provisionWorkspace(ctx, task.Workspace, workspaceDir); err != nil {
		return TrialRecord{}, err
	}

	convID := fmt.Sprintf("eval:%s:%s:%d", task.ID, profile.Name, trial)
	provider := newEvalBrainProvider(profile, workspaceDir, client)
	telemetryPath := filepath.Join(storeDir, "telemetry.jsonl")
	sink, err := durable.OpenJsonlTelemetrySink(telemetryPath)
	if err != nil {
		return TrialRecord{}, err
	}
	h, err := harness.OpenJSONL(storeDir, provider)
	if err != nil {
		_ = sink.Close()
		return TrialRecord{}, err
	}
	h.WithTelemetry(sink)
	MountProfileExtensions(h, profile)
	if err := configureProfileBudget(ctx, h.Store(), convID, profile); err != nil {
		h.Close(ctx)
		_ = h.Store().Close(ctx)
		_ = sink.Close()
		return TrialRecord{}, err
	}
	if err := h.Recover(ctx); err != nil {
		h.Close(ctx)
		_ = h.Store().Close(ctx)
		_ = sink.Close()
		return TrialRecord{}, err
	}

	reqID := fmt.Sprintf("trial-%s-%s-%d", task.ID, profile.Name, trial)
	_, taskRec, _, submitErr := h.Submit(ctx, core.Request{
		Conversation: convID,
		Provider:     profile.Model,
		RequestID:    reqID,
		Prompt:       task.Prompt,
		Source:       "eval_suite",
		System:       profile.SystemPrompt,
		WhenBusy:     core.WhenBusyReject,
	})

	var runErr *string
	var finalOutput string
	if submitErr != nil {
		msg := submitErr.Error()
		runErr = &msg
	} else {
		timeoutSecs := task.TimeoutSecs
		if timeoutSecs == 0 {
			timeoutSecs = 180
		}
		timeout := time.Duration(timeoutSecs) * time.Second
		done, waitErr := h.Scheduler().Wait(ctx, taskRec.ID, timeout)
		if waitErr != nil {
			if durable.IsKind(waitErr, durable.ErrTimeout) {
				_ = h.Scheduler().Abort(ctx, taskRec.ID)
				msg := fmt.Sprintf("trial timed out after %ds", timeoutSecs)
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
	}

	h.Close(ctx)
	_ = sink.Close()

	telemetry, err := durable.ReadTelemetryJSONL(telemetryPath)
	if err != nil {
		_ = h.Store().Close(ctx)
		return TrialRecord{}, err
	}

	var hasConv bool
	_ = h.Store().Read(ctx, func(r *durable.Read) error {
		if _, err := r.Conversation(convID); err == nil {
			hasConv = true
		}
		return nil
	})
	var metrics TraceMetrics
	if hasConv {
		metrics, err = AnalyzeStore(ctx, h.Store(), convID, telemetry)
		if err != nil {
			_ = h.Store().Close(ctx)
			return TrialRecord{}, err
		}
		if htmlDoc, htmlErr := ExportHTML(ctx, h.Store(), convID, telemetry); htmlErr == nil {
			_ = os.WriteFile(filepath.Join(trialDir, "transcript.html"), []byte(htmlDoc), 0o644)
		}
	} else {
		metrics = TraceMetrics{
			ConversationID:  convID,
			ToolCallsByName: map[string]int{},
			PhaseCounts:     map[string]int{},
			PhaseDurationMS: map[string]int64{},
		}
	}
	_ = h.Store().Close(ctx)

	graderResults := EvaluateGraders(ctx, task.Graders, &GradeContext{
		Workspace:    workspaceDir,
		TaskPrompt:   task.Prompt,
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

	return TrialRecord{
		TaskID:        task.ID,
		Profile:       profile.Name,
		Trial:         trial,
		Passed:        passed,
		Error:         runErr,
		FinalOutput:   finalOutput,
		Metrics:       metrics,
		GraderResults: graderResults,
		StoreDir:      storeDir,
		WorkspaceDir:  workspaceDir,
	}, nil
}

func provisionWorkspace(ctx context.Context, fixture WorkspaceFixture, dst string) error {
	kind := fixture.Kind
	if kind == "" {
		kind = FixtureEmpty
	}
	switch kind {
	case FixtureEmpty:
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return durable.WrapError(durable.ErrInvalid, "create workspace "+dst, err)
		}
		if fixture.InitGit {
			return initGitRepo(ctx, dst)
		}
		return nil
	case FixtureInlineFiles:
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return durable.WrapError(durable.ErrInvalid, "create workspace "+dst, err)
		}
		for rel, content := range fixture.Files {
			target, err := resolveWorkspacePath(dst, rel)
			if err != nil {
				return durable.NewError(durable.ErrInvalid, err.Error())
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return durable.WrapError(durable.ErrInvalid, "create fixture parent", err)
			}
			if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
				return durable.WrapError(durable.ErrInvalid, "write fixture file "+target, err)
			}
		}
		if fixture.InitGit {
			return initGitRepo(ctx, dst)
		}
		return nil
	case FixtureCopyDir:
		if err := copyDirAll(fixture.Path, dst); err != nil {
			return err
		}
		if fixture.InitGit {
			if _, err := os.Stat(filepath.Join(dst, ".git")); err != nil {
				return initGitRepo(ctx, dst)
			}
		}
		return nil
	case FixtureGitCheckout:
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return durable.WrapError(durable.ErrInvalid, "create parent "+dst, err)
		}
		if _, err := kitcore.Command("git", "clone", fixture.Repo, dst).Env("GIT_TERMINAL_PROMPT", "0").Run(ctx); err != nil {
			return durable.WrapError(durable.ErrInvalid, "git clone "+fixture.Repo, err)
		}
		if _, err := kitcore.Command("git", "-c", "advice.detachedHead=false", "checkout", fixture.Rev).Dir(dst).Env("GIT_TERMINAL_PROMPT", "0").Run(ctx); err != nil {
			return durable.WrapError(durable.ErrInvalid, "git checkout "+fixture.Rev, err)
		}
		if err := runGit(ctx, dst, "config", "user.name", "Eval"); err != nil {
			return err
		}
		return runGit(ctx, dst, "config", "user.email", "eval@local")
	default:
		return durable.NewError(durable.ErrInvalid, fmt.Sprintf("unknown workspace fixture kind: %q", kind))
	}
}

func initGitRepo(ctx context.Context, dir string) error {
	if err := runGit(ctx, dir, "init"); err != nil {
		return err
	}
	if err := runGit(ctx, dir, "config", "user.name", "Eval"); err != nil {
		return err
	}
	if err := runGit(ctx, dir, "config", "user.email", "eval@local"); err != nil {
		return err
	}
	if err := runGit(ctx, dir, "add", "-A"); err != nil {
		return err
	}
	return runGit(ctx, dir, "-c", "user.name=Eval", "-c", "user.email=eval@local", "commit", "--allow-empty", "-m", "fixture")
}

func runGit(ctx context.Context, dir string, args ...string) error {
	if _, err := kitcore.Command("git", args...).Dir(dir).Env("GIT_TERMINAL_PROMPT", "0").Run(ctx); err != nil {
		return durable.WrapError(durable.ErrInvalid, "git "+strings.Join(args, " "), err)
	}
	return nil
}

func copyDirAll(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil || !info.IsDir() {
		return durable.NewError(durable.ErrInvalid, "source directory does not exist: "+src)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return durable.WrapError(durable.ErrInvalid, "create "+dst, err)
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return durable.WrapError(durable.ErrInvalid, "read "+src, err)
	}
	for _, entry := range entries {
		from := filepath.Join(src, entry.Name())
		to := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := copyDirAll(from, to); err != nil {
				return err
			}
		} else if entry.Type().IsRegular() {
			if err := copyRegularFile(from, to); err != nil {
				return err
			}
		}
	}
	return nil
}

func copyRegularFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return durable.WrapError(durable.ErrInvalid, "open "+from, err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.Create(to)
	if err != nil {
		return durable.WrapError(durable.ErrInvalid, "create "+to, err)
	}
	defer func() { _ = out.Close() }()
	if _, err := io.Copy(out, in); err != nil {
		return durable.WrapError(durable.ErrInvalid, "copy "+from+" -> "+to, err)
	}
	return nil
}
