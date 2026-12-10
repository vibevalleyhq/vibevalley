package extensions

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"strings"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/codemode"
	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

// RunCodeArgs decodes arguments for the `run_code` tool.
type RunCodeArgs struct {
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
func (a *RunCodeArgs) UnmarshalJSON(data []byte) error {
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
type RunCodeDetails struct {
	ChildTaskID string                  `json:"childTaskId"`
	Result      codemode.CodeModeResult `json:"result"`
}

// RunCode is the typed tool declaration for deterministic sandboxed JS execution.
type RunCode struct{}

func (RunCode) Name() string {
	return "run_code"
}

func (RunCode) Description() string {
	return "Run deterministic JavaScript in an isolated sandbox that composes tool calls (`call(name, args)`) with durable replay across crashes."
}

func (RunCode) Replay() core.ReplayPolicy {
	return core.ReplaySafe
}

func (RunCode) ExecuteTyped(_ context.Context, _ RunCodeArgs, _ *core.ToolContext) (core.TypedToolOutput[RunCodeDetails], error) {
	return core.TypedToolOutput[RunCodeDetails]{}, core.NewToolExecutionError("run_code requires the durable engine dispatcher")
}

// CodeModeExtension exposes the `run_code` tool and dispatches durable `pi.codemode` child tasks.
type CodeModeExtension struct {
	core.BaseExtension
	includeSection bool
}

// NewCodeModeExtension creates a CodeModeExtension.
func NewCodeModeExtension() *CodeModeExtension {
	return &CodeModeExtension{}
}

// WithSection controls whether the Code Mode prompt section is included.
func (c *CodeModeExtension) WithSection(include bool) *CodeModeExtension {
	c.includeSection = include
	return c
}

func (*CodeModeExtension) Name() string {
	return "codemode"
}

func (*CodeModeExtension) Tools() []core.Tool {
	return []core.Tool{core.AdaptTypedTool(RunCode{})}
}

func (c *CodeModeExtension) Sections() []core.PromptSection {
	if !c.includeSection {
		return nil
	}
	return []core.PromptSection{
		core.NewPromptSection(
			"Code Mode",
			"Use `run_code` to run deterministic JavaScript composing `call(name, args)` across tools.",
		),
	}
}

func (c *CodeModeExtension) DispatchTool(ctx context.Context, call *ai.ToolCall, tc *durable.TaskContext, engine *core.Engine) (bool, durable.Transition, error) {
	if call.Name != "run_code" {
		return false, durable.Transition{}, nil
	}
	tr, err := c.dispatchRunCode(ctx, call, tc, engine)
	return true, tr, err
}

func (c *CodeModeExtension) dispatchRunCode(ctx context.Context, call *ai.ToolCall, tc *durable.TaskContext, engine *core.Engine) (durable.Transition, error) {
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
			if children[i].DedupKey == dedup && children[i].Kind == codemode.Kind {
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

	var args RunCodeArgs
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

	spec := codemode.CodeModeSpec{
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

	child := durable.NewTask(codemode.Kind, codemode.Exec)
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
