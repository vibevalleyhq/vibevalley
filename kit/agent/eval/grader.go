package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/agent/core"
	"vibevalley.dev/vibevalley/kit/agent/prompts"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/oar"
)

// GraderKind discriminates the type of evaluation grader.
type GraderKind string

const (
	GraderShell            GraderKind = "shell"
	GraderFileExists       GraderKind = "fileExists"
	GraderFileContains     GraderKind = "fileContains"
	GraderFileNotContains  GraderKind = "fileNotContains"
	GraderOutputContains   GraderKind = "outputContains"
	GraderExpectedTool     GraderKind = "expectedTool"
	GraderForbiddenTool    GraderKind = "forbiddenTool"
	GraderTrajectoryBounds GraderKind = "trajectoryBounds"
	GraderRubric           GraderKind = "rubric"
)

// GraderSpec declaratively specifies one evaluation check (code, trajectory, or rubric-based).
type GraderSpec struct {
	Kind             GraderKind `json:"kind"`
	Command          string     `json:"command,omitempty"`
	TimeoutSecs      uint64     `json:"timeoutSecs,omitempty"`
	Path             string     `json:"path,omitempty"`
	Needle           string     `json:"needle,omitempty"`
	Name             string     `json:"name,omitempty"`
	MinCalls         int        `json:"minCalls,omitempty"`
	MaxTurns         *int       `json:"maxTurns,omitempty"`
	MaxToolErrors    *int       `json:"maxToolErrors,omitempty"`
	MaxRepeatedLoops *int       `json:"maxRepeatedLoops,omitempty"`
	MaxCostUSD       *float64   `json:"maxCostUsd,omitempty"`
	MaxDurationMS    *int64     `json:"maxDurationMs,omitempty"`
	Markdown         string     `json:"markdown,omitempty"`
	Model            string     `json:"model,omitempty"`
}

// GraderResult records the pass/fail outcome and structured details of one grader check.
type GraderResult struct {
	Kind    string          `json:"kind"`
	Passed  bool            `json:"passed"`
	Summary string          `json:"summary"`
	Details json.RawMessage `json:"details"`
}

// GradeContext provides the workspace, output, metrics, and optional judge client for grading.
type GradeContext struct {
	Workspace    string
	TaskPrompt   string
	FinalOutput  string
	Metrics      *TraceMetrics
	JudgeClient  ai.ModelClient
	DefaultModel string
}

// EvaluateGraders executes every GraderSpec sequentially and returns their results.
func EvaluateGraders(ctx context.Context, specs []GraderSpec, gctx *GradeContext) []GraderResult {
	out := make([]GraderResult, 0, len(specs))
	for _, spec := range specs {
		out = append(out, evaluateOne(ctx, spec, gctx))
	}
	return out
}

func mustRawJSON(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return raw
}

type fileExistsDetails struct {
	Path   string `json:"path"`
	Exists *bool  `json:"exists,omitempty"`
}

type fileNeedleDetails struct {
	Path     string `json:"path"`
	Needle   string `json:"needle,omitempty"`
	Contains *bool  `json:"contains,omitempty"`
}

type outputNeedleDetails struct {
	Needle string `json:"needle"`
}

type expectedToolDetails struct {
	Tool     string `json:"tool"`
	Actual   int    `json:"actual"`
	MinCalls int    `json:"minCalls"`
}

type forbiddenToolDetails struct {
	Tool   string `json:"tool"`
	Actual int    `json:"actual"`
}

type trajectoryFailuresDetails struct {
	Failures []string `json:"failures"`
}

type shellDetails struct {
	Command  string `json:"command"`
	TimedOut bool   `json:"timedOut,omitempty"`
	ExitCode *int   `json:"exitCode,omitempty"`
	Stdout   string `json:"stdout,omitempty"`
	Stderr   string `json:"stderr,omitempty"`
}

type rubricRawDetails struct {
	Raw string `json:"raw,omitempty"`
}

func evaluateOne(ctx context.Context, spec GraderSpec, gctx *GradeContext) GraderResult {
	switch spec.Kind {
	case GraderShell:
		timeout := spec.TimeoutSecs
		if timeout == 0 {
			timeout = 60
		}
		return runShellGrader(ctx, gctx.Workspace, spec.Command, timeout)
	case GraderFileExists:
		target, err := resolveWorkspacePath(gctx.Workspace, spec.Path)
		if err != nil {
			return GraderResult{
				Kind:    string(GraderFileExists),
				Passed:  false,
				Summary: err.Error(),
				Details: mustRawJSON(fileExistsDetails{Path: spec.Path}),
			}
		}
		_, statErr := os.Stat(target)
		exists := statErr == nil
		summary := fmt.Sprintf("missing file: %s", spec.Path)
		if exists {
			summary = fmt.Sprintf("file exists: %s", spec.Path)
		}
		return GraderResult{
			Kind:    string(GraderFileExists),
			Passed:  exists,
			Summary: summary,
			Details: mustRawJSON(fileExistsDetails{Path: spec.Path, Exists: &exists}),
		}
	case GraderFileContains:
		return checkFileNeedle(gctx.Workspace, spec.Path, spec.Needle, true)
	case GraderFileNotContains:
		return checkFileNeedle(gctx.Workspace, spec.Path, spec.Needle, false)
	case GraderOutputContains:
		passed := strings.Contains(gctx.FinalOutput, spec.Needle)
		summary := fmt.Sprintf("output missing %q", spec.Needle)
		if passed {
			summary = fmt.Sprintf("output contains %q", spec.Needle)
		}
		return GraderResult{
			Kind:    string(GraderOutputContains),
			Passed:  passed,
			Summary: summary,
			Details: mustRawJSON(outputNeedleDetails{Needle: spec.Needle}),
		}
	case GraderExpectedTool:
		minCalls := spec.MinCalls
		if minCalls <= 0 {
			minCalls = 1
		}
		var actual int
		if gctx.Metrics != nil {
			actual = gctx.Metrics.ToolCallsByName[spec.Name]
		}
		passed := actual >= minCalls
		return GraderResult{
			Kind:    string(GraderExpectedTool),
			Passed:  passed,
			Summary: fmt.Sprintf("tool `%s` called %d time(s) (required >= %d)", spec.Name, actual, minCalls),
			Details: mustRawJSON(expectedToolDetails{Tool: spec.Name, Actual: actual, MinCalls: minCalls}),
		}
	case GraderForbiddenTool:
		var actual int
		if gctx.Metrics != nil {
			actual = gctx.Metrics.ToolCallsByName[spec.Name]
		}
		passed := actual == 0
		summary := fmt.Sprintf("forbidden tool `%s` was called %d time(s)", spec.Name, actual)
		if passed {
			summary = fmt.Sprintf("forbidden tool `%s` was not called", spec.Name)
		}
		return GraderResult{
			Kind:    string(GraderForbiddenTool),
			Passed:  passed,
			Summary: summary,
			Details: mustRawJSON(forbiddenToolDetails{Tool: spec.Name, Actual: actual}),
		}
	case GraderTrajectoryBounds:
		var failures []string
		m := gctx.Metrics
		if m == nil {
			m = &TraceMetrics{}
		}
		if spec.MaxTurns != nil && m.Turns > *spec.MaxTurns {
			failures = append(failures, fmt.Sprintf("turns %d > max %d", m.Turns, *spec.MaxTurns))
		}
		if spec.MaxToolErrors != nil && m.ToolErrorsTotal > *spec.MaxToolErrors {
			failures = append(failures, fmt.Sprintf("tool_errors %d > max %d", m.ToolErrorsTotal, *spec.MaxToolErrors))
		}
		if spec.MaxRepeatedLoops != nil && m.RepeatedToolLoops > *spec.MaxRepeatedLoops {
			failures = append(failures, fmt.Sprintf("repeated_loops %d > max %d", m.RepeatedToolLoops, *spec.MaxRepeatedLoops))
		}
		if spec.MaxCostUSD != nil && m.CostUSD > *spec.MaxCostUSD {
			failures = append(failures, fmt.Sprintf("cost_usd %.6f > max %.6f", m.CostUSD, *spec.MaxCostUSD))
		}
		if spec.MaxDurationMS != nil && m.DurationMS > *spec.MaxDurationMS {
			failures = append(failures, fmt.Sprintf("duration_ms %d > max %d", m.DurationMS, *spec.MaxDurationMS))
		}
		passed := len(failures) == 0
		summary := "all trajectory bounds satisfied"
		if !passed {
			summary = strings.Join(failures, "; ")
		}
		if failures == nil {
			failures = []string{}
		}
		return GraderResult{
			Kind:    string(GraderTrajectoryBounds),
			Passed:  passed,
			Summary: summary,
			Details: mustRawJSON(trajectoryFailuresDetails{Failures: failures}),
		}
	case GraderRubric:
		return runRubricGrader(ctx, gctx, spec.Markdown, spec.Model)
	default:
		return GraderResult{
			Kind:    string(spec.Kind),
			Passed:  false,
			Summary: fmt.Sprintf("unknown grader kind: %q", spec.Kind),
			Details: json.RawMessage(`{}`),
		}
	}
}

func checkFileNeedle(workspace, rel, needle string, expectPresent bool) GraderResult {
	kind := string(GraderFileNotContains)
	if expectPresent {
		kind = string(GraderFileContains)
	}
	target, err := resolveWorkspacePath(workspace, rel)
	if err != nil {
		return GraderResult{
			Kind:    kind,
			Passed:  false,
			Summary: err.Error(),
			Details: mustRawJSON(fileNeedleDetails{Path: rel}),
		}
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		return GraderResult{
			Kind:    kind,
			Passed:  !expectPresent && errors.Is(err, os.ErrNotExist),
			Summary: fmt.Sprintf("read %s: %v", rel, err),
			Details: mustRawJSON(fileNeedleDetails{Path: rel}),
		}
	}
	contains := strings.Contains(string(raw), needle)
	passed := contains == expectPresent
	summary := fmt.Sprintf("%s check failed for %s", kind, rel)
	if passed {
		summary = fmt.Sprintf("%s check passed for %s", kind, rel)
	}
	return GraderResult{
		Kind:    kind,
		Passed:  passed,
		Summary: summary,
		Details: mustRawJSON(fileNeedleDetails{Path: rel, Needle: needle, Contains: &contains}),
	}
}

func resolveWorkspacePath(workspace, rel string) (string, error) {
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("absolute path is not allowed in workspace check: %s", rel)
	}
	cleaned := filepath.Clean(rel)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `\`) {
		return "", fmt.Errorf("path escapes workspace: %s", rel)
	}
	for _, part := range strings.FieldsFunc(rel, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." {
			return "", fmt.Errorf("path escapes workspace: %s", rel)
		}
	}
	return filepath.Join(workspace, cleaned), nil
}

func runShellGrader(ctx context.Context, workspace, command string, timeoutSecs uint64) GraderResult {
	cmd := exec.Command("sh", "-c", command)
	cmd.Dir = workspace
	out, err := oar.RunOutputWithTimeout(ctx, cmd, time.Duration(timeoutSecs)*time.Second, 8192)
	if err != nil {
		return GraderResult{
			Kind:    string(GraderShell),
			Passed:  false,
			Summary: fmt.Sprintf("spawn failed: %v", err),
			Details: mustRawJSON(shellDetails{Command: command}),
		}
	}
	stdout := out.StdoutLossy()
	stderr := out.StderrLossy()
	if out.TimedOut {
		return GraderResult{
			Kind:    string(GraderShell),
			Passed:  false,
			Summary: fmt.Sprintf("command timed out after %ds", timeoutSecs),
			Details: mustRawJSON(shellDetails{Command: command, TimedOut: true, Stdout: stdout, Stderr: stderr}),
		}
	}
	code := -1
	if c, ok := out.Code(); ok {
		code = c
	}
	passed := out.Success()
	summary := fmt.Sprintf("shell check exited %d: %s", code, command)
	if passed {
		summary = fmt.Sprintf("shell check exited 0: %s", command)
	}
	return GraderResult{
		Kind:    string(GraderShell),
		Passed:  passed,
		Summary: summary,
		Details: mustRawJSON(shellDetails{Command: command, ExitCode: &code, Stdout: stdout, Stderr: stderr}),
	}
}

type rubricJudgeInput struct {
	TaskPrompt        string `json:"taskPrompt"`
	RubricMarkdown    string `json:"rubricMarkdown"`
	Deliverables      string `json:"deliverables"`
	EvidenceTruncated bool   `json:"evidenceTruncated"`
	CandidateOutput   string `json:"candidateOutput"`
}

func runRubricGrader(ctx context.Context, gctx *GradeContext, markdown, modelOverride string) GraderResult {
	if gctx.JudgeClient == nil {
		return GraderResult{
			Kind:    string(GraderRubric),
			Passed:  false,
			Summary: "no judge ModelClient available for rubric grader",
			Details: json.RawMessage(`{}`),
		}
	}
	deliverables, truncated := collectWorkspaceDeliverables(ctx, gctx.Workspace)
	inputBytes, _ := json.Marshal(rubricJudgeInput{
		TaskPrompt:        gctx.TaskPrompt,
		RubricMarkdown:    markdown,
		Deliverables:      deliverables,
		EvidenceTruncated: truncated,
		CandidateOutput:   gctx.FinalOutput,
	})
	model := gctx.DefaultModel
	if modelOverride != "" {
		model = modelOverride
	}
	respFormat := ai.ResponseFormatJsonObject
	req := &ai.ChatRequest{
		Model: model,
		Messages: []ai.Message{
			ai.SystemMessage(prompts.Get().Grader.EvalSystem),
			ai.UserMessage(string(inputBytes)),
		},
		ResponseFormat: &respFormat,
	}
	resp, err := gctx.JudgeClient.Complete(ctx, req, nil)
	if err != nil {
		return GraderResult{
			Kind:    string(GraderRubric),
			Passed:  false,
			Summary: fmt.Sprintf("judge request failed: %v", err),
			Details: json.RawMessage(`{}`),
		}
	}
	var raw string
	if resp != nil && resp.Message.Content != nil {
		raw = *resp.Message.Content
	}
	clean := stripJSONFences(raw)
	var verdict core.RubricVerdict
	if err := json.Unmarshal([]byte(clean), &verdict); err != nil {
		return GraderResult{
			Kind:    string(GraderRubric),
			Passed:  false,
			Summary: fmt.Sprintf("invalid rubric JSON verdict: %v", err),
			Details: mustRawJSON(rubricRawDetails{Raw: raw}),
		}
	}
	return GraderResult{
		Kind:    string(GraderRubric),
		Passed:  verdict.Satisfied,
		Summary: verdict.Summary,
		Details: mustRawJSON(verdict),
	}
}

func stripJSONFences(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "```") {
		if idx := strings.IndexByte(trimmed, '\n'); idx >= 0 {
			rest := trimmed[idx+1:]
			if end := strings.LastIndex(rest, "```"); end >= 0 {
				return strings.TrimSpace(rest[:end])
			}
		}
	}
	return trimmed
}

func collectWorkspaceDeliverables(ctx context.Context, workspace string) (string, bool) {
	var parts []string
	if _, err := os.Stat(filepath.Join(workspace, ".git")); err == nil {
		repo := kitcore.NewGitRepo(workspace)
		if status, err := repo.StatusShort(ctx); err == nil {
			parts = append(parts, "git status:\n"+status)
			if diff, err := repo.Diff(ctx, false); err == nil && diff != "" {
				parts = append(parts, "git diff:\n"+diff)
			}
		}
	}
	if len(parts) == 0 {
		var listing []string
		if entries, err := os.ReadDir(workspace); err == nil {
			for _, ent := range entries {
				listing = append(listing, ent.Name())
			}
		}
		sort.Strings(listing)
		parts = append(parts, "files: "+strings.Join(listing, ", "))
	}
	joined := strings.Join(parts, "\n")
	const capRunes = 16_000
	runes := []rune(joined)
	if len(runes) <= capRunes {
		return joined, false
	}
	return string(runes[:capRunes]) + "\n[truncated]", true
}
