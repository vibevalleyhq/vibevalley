package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"strings"
	"vibevalley.dev/vibevalley/pkg/agent/tools"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

// RunCodeArgs decodes arguments for the `run_code` tool.
type runCodeArgs struct {
	Script    string  `json:"script" desc:"JavaScript body executed inside the deterministic sandbox (call(name, args) / sleep(ms))."`
	Seed      *uint64 `json:"seed,omitempty"`
	TimeoutMS *int64  `json:"timeout_ms,omitempty"`
	MaxSteps  *int64  `json:"max_steps,omitempty"`
}

type runCodeArgsWire struct {
	Script         string  `json:"script"`
	Seed           *uint64 `json:"seed,omitempty"`
	TimeoutMS      *int64  `json:"timeout_ms,omitempty"`
	TimeoutMSCamel *int64  `json:"timeoutMs,omitempty"`
	MaxSteps       *int64  `json:"max_steps,omitempty"`
	MaxStepsCamel  *int64  `json:"maxSteps,omitempty"`
}

// UnmarshalJSON accepts both snake_case (`timeout_ms`, `max_steps`) and camelCase (`timeoutMs`, `maxSteps`).
func (a *runCodeArgs) UnmarshalJSON(data []byte) error {
	var wire runCodeArgsWire
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	a.Script = wire.Script
	a.Seed = wire.Seed
	if wire.TimeoutMS != nil {
		a.TimeoutMS = wire.TimeoutMS
	} else {
		a.TimeoutMS = wire.TimeoutMSCamel
	}
	if wire.MaxSteps != nil {
		a.MaxSteps = wire.MaxSteps
	} else {
		a.MaxSteps = wire.MaxStepsCamel
	}
	return nil
}

// RunCodeDetails carries structured metadata for a completed `run_code` call.
type runCodeDetails struct {
	ChildTaskID string         `json:"childTaskId"`
	Result      codeModeResult `json:"result"`
}

// RunCode is the typed tool declaration for deterministic sandboxed JS execution.
type runCode struct{}

func (runCode) Name() string {
	return "run_code"
}

func (runCode) Description() string {
	return "Run deterministic JavaScript in an isolated sandbox that composes tool calls (`call(name, args)`) with durable replay across crashes."
}

func (runCode) Replay() tools.ReplayPolicy {
	return tools.ReplaySafe
}

func (runCode) ExecuteTyped(_ context.Context, _ runCodeArgs, _ *tools.ToolContext) (tools.TypedToolOutput[runCodeDetails], error) {
	return tools.TypedToolOutput[runCodeDetails]{}, tools.NewToolExecutionError("run_code requires the durable engine dispatcher")
}

// CodeModeExtension exposes the `run_code` tool and dispatches durable `pi.codemode` child tasks.
type codeModeExtension struct {
	BaseExtension
	includeSection bool
}

// NewCodeModeExtension creates a CodeModeExtension.
func newCodeModeExtension() *codeModeExtension {
	return &codeModeExtension{}
}

// WithSection controls whether the Code Mode prompt section is included.
func (c *codeModeExtension) WithSection(include bool) *codeModeExtension {
	c.includeSection = include
	return c
}

func (*codeModeExtension) Name() string {
	return "codemode"
}

func (*codeModeExtension) Tools() []tools.Tool {
	return []tools.Tool{tools.AdaptTypedTool(runCode{})}
}

func (c *codeModeExtension) Sections() []PromptSection {
	if !c.includeSection {
		return nil
	}
	return []PromptSection{
		NewPromptSection(
			"Code Mode",
			"Use `run_code` to run deterministic JavaScript composing `call(name, args)` across tools.",
		),
	}
}

func (c *codeModeExtension) DispatchTool(ctx context.Context, call *ai.ToolCall, tc *durable.TaskContext, engine *Engine) (bool, durable.Transition, error) {
	if call.Name != "run_code" {
		return false, durable.Transition{}, nil
	}
	tr, err := c.dispatchRunCode(ctx, call, tc, engine)
	return true, tr, err
}

func (c *codeModeExtension) dispatchRunCode(ctx context.Context, call *ai.ToolCall, tc *durable.TaskContext, engine *Engine) (durable.Transition, error) {
	if handled, tr, err := engine.CheckDispatchedMemo(tc); handled {
		return tr, err
	}

	dedup := "cm:" + tc.Task.ID
	var existingChild *durable.Task
	if err := engine.Store().Read(ctx, func(r *durable.Read) error {
		children, err := r.Children(tc.Task.ID)
		if err != nil {
			return err
		}
		for i := range children {
			if children[i].DedupKey == dedup && children[i].Kind == intKind {
				ch := children[i]
				existingChild = &ch
				break
			}
		}
		return nil
	}); err != nil {
		return durable.Transition{}, err
	}

	if existingChild != nil {
		if existingChild.Status != durable.TaskTerminal {
			return durable.WaitChildren(tc.Task.PhaseName, nil, durable.WaitModeAllSettled, []string{existingChild.ID}), nil
		}
		if existingChild.TerminalReason == "completed" {
			return engine.CompleteDispatchedTool(ctx, tc, call, string(existingChild.Result), false)
		}
		errMsg := existingChild.ErrorText
		if errMsg == "" {
			errMsg = fmt.Sprintf("codemode task failed (%s)", existingChild.TerminalReason)
		}
		return engine.CompleteDispatchedTool(ctx, tc, call, errMsg, true)
	}

	var args runCodeArgs
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return engine.CompleteDispatchedTool(ctx, tc, call, fmt.Sprintf("invalid arguments for `run_code`: %v", err), true)
	}
	if strings.TrimSpace(args.Script) == "" {
		return engine.CompleteDispatchedTool(ctx, tc, call, "script must not be empty", true)
	}

	seed := deterministicSeed(tc.Task.ID)
	if args.Seed != nil {
		seed = *args.Seed
	}
	maxSteps := int64(10_000)
	if args.MaxSteps != nil {
		maxSteps = *args.MaxSteps
	}
	timeoutMS := int64(10_000)
	if args.TimeoutMS != nil {
		timeoutMS = *args.TimeoutMS
	}

	spec := codeModeSpec{
		Script:         args.Script,
		Seed:           seed,
		StartTimeMs:    engine.Store().NowMS(),
		MaxSteps:       maxSteps,
		MaxVars:        256,
		MaxOutputBytes: 65_536,
		MaxMemoryBytes: 16 * 1024 * 1024,
		MaxStringBytes: 32_768,
		TimeoutMs:      timeoutMS,
	}
	specBytes, err := json.Marshal(spec)
	if err != nil {
		return durable.Transition{}, durable.WrapError(durable.ErrJSON, "marshal codemode spec", err)
	}

	child := durable.NewTask(intKind, intExec)
	child.DedupKey = dedup
	child.Checkpoint = specBytes
	spawned, _, err := tc.SpawnChild(ctx, child)
	if err != nil {
		return durable.Transition{}, err
	}

	return durable.WaitChildren(tc.Task.PhaseName, nil, durable.WaitModeAllSettled, []string{spawned.ID}), nil
}

func deterministicSeed(taskID string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(taskID))
	digest := h.Sum64()
	if digest == 0 {
		return 1
	}
	return digest
}
