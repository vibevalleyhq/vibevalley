package agent

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moejs"
	"vibevalley.dev/vibevalley/pkg/js"
)

//go:embed context.js
var codemodeContextJS string

// CodeModeErrorKind classifies deterministic codemode sandbox errors.
type codeModeErrorKind uint8

const (
	errSyntax codeModeErrorKind = iota + 1
	errVariableQuota
	errQuotaExceeded
	errStepQuotaExceeded
	errPhaseYielded
	errInvalidSleepDuration
	errVirtualClockOverflow
	errUnknownOperation
	errCancelled
	errTimeout
	errJSON
	errRuntime
	errScript
)

// CodeModeError is a typed error returned by the codemode VM.
type codeModeError struct {
	Kind    codeModeErrorKind
	Message string
	Cause   error
}

func (e *codeModeError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func (e *codeModeError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// CodeModeSpec configures a deterministic JavaScript codemode execution.
type codeModeSpec struct {
	Script         string `json:"script"`
	Seed           uint64 `json:"seed"`
	StartTimeMs    int64  `json:"startTimeMs"`
	MaxSteps       int64  `json:"maxSteps"`
	MaxVars        int64  `json:"maxVars"`
	MaxOutputBytes int64  `json:"maxOutputBytes"`
	MaxMemoryBytes int64  `json:"maxMemoryBytes"`
	MaxStringBytes int64  `json:"maxStringBytes"`
	TimeoutMs      int64  `json:"timeoutMs"`
}

// CodeModeResult is the terminal output of a completed codemode execution.
type codeModeResult struct {
	Value          json.RawMessage `json:"value"`
	ExecutedSteps  uint64          `json:"executedSteps"`
	ReplayedCalls  uint64          `json:"replayedCalls"`
	ReplayedSleeps uint64          `json:"replayedSleeps"`
	VirtualNowMs   int64           `json:"virtualNowMs"`
}

type toolRecord struct {
	ToolName string          `json:"toolName"`
	Ok       bool            `json:"ok"`
	Result   json.RawMessage `json:"result,omitempty"`
	Error    *string         `json:"error,omitempty"`
}

type sleepCheckpoint struct {
	Spec     codeModeSpec `json:"spec"`
	SleepKey string       `json:"sleepKey"`
	SleepMs  int64        `json:"sleepMs"`
}

type toolCallCheckpoint struct {
	ToolName string          `json:"toolName"`
	Args     json.RawMessage `json:"args"`
}

type outcomeKind uint8

const (
	outcomeComplete outcomeKind = iota + 1
	outcomeTool
	outcomeSleep
)

type vmOutcome struct {
	kind     outcomeKind
	result   codeModeResult
	toolKey  string
	toolCall toolCallCheckpoint
	sleepKey string
	sleepMs  int64
}

type replayReply struct {
	Value json.RawMessage `json:"value,omitempty"`
	Error *string         `json:"error,omitempty"`
}

type replayState struct {
	mu             sync.Mutex
	id             string
	now            int64
	rng            *js.SplitMix64
	steps          uint64
	callSeq        uint64
	sleepSeq       uint64
	calls          uint64
	sleeps         uint64
	records        map[string]toolRecord
	finishedSleeps map[string]struct{}
	pending        *vmOutcome
	fatal          string
}

func (r *replayState) random() float64 {
	return r.rng.Float64()
}

func (r *replayState) request(op, name, rawArgs string) (string, *codeModeError) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fatal != "" {
		return "", &codeModeError{Kind: errScript, Message: r.fatal}
	}
	if r.pending != nil {
		return "", &codeModeError{Kind: errPhaseYielded, Message: "phase yielded"}
	}
	switch op {
	case "call":
		r.callSeq++
		key := fmt.Sprintf("%s:call:%d:%s", r.id, r.callSeq, name)
		if rec, ok := r.records[key]; ok {
			r.calls++
			var reply replayReply
			if rec.Ok {
				val := rec.Result
				if len(val) == 0 {
					val = json.RawMessage("null")
				}
				reply.Value = val
			} else {
				errText := "failed"
				if rec.Error != nil && *rec.Error != "" {
					errText = *rec.Error
				}
				msg := fmt.Sprintf("codemode tool %s failed: %s", name, errText)
				reply.Error = &msg
			}
			encoded, err := json.Marshal(reply)
			if err != nil {
				return "", &codeModeError{Kind: errJSON, Message: err.Error(), Cause: err}
			}
			return string(encoded), nil
		}
		var raw json.RawMessage
		if err := json.Unmarshal([]byte(rawArgs), &raw); err != nil {
			return "", &codeModeError{Kind: errJSON, Message: err.Error(), Cause: err}
		}
		r.pending = &vmOutcome{
			kind:     outcomeTool,
			toolKey:  key,
			toolCall: toolCallCheckpoint{ToolName: name, Args: raw},
		}
		return "", &codeModeError{Kind: errPhaseYielded, Message: "phase yielded"}

	case "sleep":
		var ms int64
		if err := json.Unmarshal([]byte(rawArgs), &ms); err != nil {
			return "", &codeModeError{Kind: errInvalidSleepDuration, Message: "invalid sleep duration"}
		}
		r.sleepSeq++
		key := fmt.Sprintf("__cm_sleep_%d", r.sleepSeq)
		if _, ok := r.finishedSleeps[key]; ok {
			r.sleeps++
			if ms > 0 && r.now > math.MaxInt64-ms {
				return "", &codeModeError{Kind: errVirtualClockOverflow, Message: "virtual clock overflow"}
			}
			if ms < 0 && r.now < math.MinInt64-ms {
				return "", &codeModeError{Kind: errVirtualClockOverflow, Message: "virtual clock overflow"}
			}
			r.now += ms
			return "", nil
		}
		r.pending = &vmOutcome{
			kind:     outcomeSleep,
			sleepKey: key,
			sleepMs:  ms,
		}
		return "", &codeModeError{Kind: errPhaseYielded, Message: "phase yielded"}

	default:
		return "", &codeModeError{Kind: errUnknownOperation, Message: "unknown codemode operation"}
	}
}

func boundInt(n int64, def int) int {
	if n > 0 {
		return int(n)
	}
	return def
}

type contextLimitsJSON struct {
	TickName   string `json:"tickName"`
	StringName string `json:"stringName"`
	MaxVars    int    `json:"maxVars"`
	MaxString  int    `json:"maxString"`
	MaxMemory  int    `json:"maxMemory"`
}

func executeVM(
	ctx context.Context,
	taskID string,
	createdAtMs int64,
	spec *codeModeSpec,
	records map[string]toolRecord,
	finishedSleeps map[string]struct{},
) (vmOutcome, *codeModeError) {
	maxVars := boundInt(spec.MaxVars, 256)
	maxSteps := boundInt(spec.MaxSteps, 10_000)
	maxMemory := boundInt(spec.MaxMemoryBytes, 16<<20)
	maxString := min(boundInt(spec.MaxStringBytes, 1<<20), maxMemory)
	maxOutput := boundInt(spec.MaxOutputBytes, 1<<20)
	timeout := time.Duration(boundInt(spec.TimeoutMs, 5000)) * time.Millisecond

	if len(spec.Script) > maxMemory {
		return vmOutcome{}, &codeModeError{Kind: errQuotaExceeded, Message: "script quota exceeded: source size"}
	}

	seed := spec.Seed
	if seed == 0 {
		seed = 0x9e3779b97f4a7c15
	}
	guards := js.NewGuards(spec.Script, seed)
	instrumented, err := js.Instrument(spec.Script, guards, maxVars)
	if err != nil {
		return vmOutcome{}, mapJSError(err)
	}

	nowMs := spec.StartTimeMs
	if nowMs == 0 {
		nowMs = createdAtMs
	}
	if records == nil {
		records = make(map[string]toolRecord)
	}
	if finishedSleeps == nil {
		finishedSleeps = make(map[string]struct{})
	}
	state := &replayState{
		id:             taskID,
		now:            nowMs,
		rng:            js.NewSplitMix64(seed),
		records:        records,
		finishedSleeps: finishedSleeps,
	}

	limits := js.CodeModeLimits()
	limits.Timeout = timeout
	limits.MaxSteps = maxSteps
	limits.MaxVars = maxVars
	limits.MaxMemoryBytes = maxMemory
	limits.MaxStringBytes = maxString
	limits.MaxSourceBytes = maxMemory
	limits.MaxOutputBytes = maxOutput

	sb, err := js.New(js.Options{
		Limits:                  limits,
		DisableAllocationGuards: true,
	})
	if err != nil {
		return vmOutcome{}, mapJSError(err)
	}

	val, runErr := sb.Run(ctx, func(rt *moejs.Runtime) (moejs.Value, error) {
		hostFn := rt.Function("host", 3, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			op := moejs.Arg(args, 0).String()
			name := moejs.Arg(args, 1).String()
			rawArgs := moejs.Arg(args, 2).String()
			reply, reqErr := state.request(op, name, rawArgs)
			if reqErr != nil {
				if reqErr.Kind == errPhaseYielded {
					sb.Interrupt(js.ErrCancelled, "phase yielded")
				}
				return moejs.Undefined(), reqErr
			}
			return moejs.String(reply), nil
		})
		clockFn := rt.Function("clock", 0, func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			state.mu.Lock()
			v := float64(state.now)
			state.mu.Unlock()
			return moejs.Number(v), nil
		})
		randFn := rt.Function("rand", 0, func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			return moejs.Number(state.random()), nil
		})
		countFn := rt.Function("count", 0, func(_ *moejs.Realm, _ moejs.Value, _ []moejs.Value) (moejs.Value, error) {
			state.mu.Lock()
			state.steps++
			if state.steps > uint64(maxSteps) {
				if state.fatal == "" {
					state.fatal = "step quota exceeded"
				}
			}
			fatal := state.fatal
			pending := state.pending != nil
			state.mu.Unlock()
			if fatal != "" {
				sb.Interrupt(js.ErrStepQuota, fatal)
				return moejs.Undefined(), &codeModeError{Kind: errStepQuotaExceeded, Message: fatal}
			}
			if pending {
				sb.Interrupt(js.ErrCancelled, "phase yielded")
				return moejs.Undefined(), &codeModeError{Kind: errPhaseYielded, Message: "phase yielded"}
			}
			return moejs.Undefined(), nil
		})
		failFn := rt.Function("fail", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			msg := moejs.Arg(args, 0).String()
			state.mu.Lock()
			if state.fatal == "" {
				state.fatal = msg
			}
			state.mu.Unlock()
			sb.Interrupt(js.ErrQuotaExceeded, msg)
			return moejs.Undefined(), &codeModeError{Kind: errQuotaExceeded, Message: msg}
		})
		dynamicCompileFn := rt.Function("compile", 1, func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
			body := moejs.Arg(args, 0).String()
			if len(body) > maxMemory {
				msg := "script quota exceeded: source size"
				state.mu.Lock()
				if state.fatal == "" {
					state.fatal = msg
				}
				state.mu.Unlock()
				return moejs.Undefined(), &codeModeError{Kind: errQuotaExceeded, Message: msg}
			}
			compiled, cErr := js.Instrument(body, guards, maxVars)
			if cErr != nil {
				return moejs.Undefined(), mapJSError(cErr)
			}
			return moejs.String(compiled), nil
		})

		ctxScript, err := moejs.CompileScript("context.js", codemodeContextJS)
		if err != nil {
			return moejs.Undefined(), err
		}
		initVal, err := rt.RunScript(ctxScript)
		if err != nil {
			return moejs.Undefined(), err
		}

		limitsBytes, err := json.Marshal(contextLimitsJSON{
			TickName:   guards.Tick,
			StringName: guards.String,
			MaxVars:    maxVars,
			MaxString:  maxString,
			MaxMemory:  maxMemory,
		})
		if err != nil {
			return moejs.Undefined(), err
		}
		limitsVal, err := rt.ParseJSON(limitsBytes)
		if err != nil {
			return moejs.Undefined(), err
		}

		checkGlobalsVal, err := rt.CallFunction(
			initVal,
			moejs.Undefined(),
			hostFn,
			clockFn,
			randFn,
			countFn,
			failFn,
			dynamicCompileFn,
			limitsVal,
		)
		if err != nil {
			return moejs.Undefined(), err
		}

		userScript, err := moejs.CompileScript("codemode.js", instrumented)
		if err != nil {
			return moejs.Undefined(), err
		}
		resultVal, err := rt.RunScript(userScript)
		if err != nil {
			return moejs.Undefined(), err
		}
		if _, err := rt.CallFunction(checkGlobalsVal, moejs.Undefined()); err != nil {
			return moejs.Undefined(), err
		}

		if resultVal.IsUndefined() || resultVal.IsNull() {
			return moejs.String("null"), nil
		}
		encodedBytes, err := rt.AppendJSON(nil, resultVal)
		if err != nil {
			return moejs.Undefined(), err
		}
		encoded := "null"
		if len(encodedBytes) > 0 {
			encoded = string(encodedBytes)
		}
		if len(encoded) > maxOutput {
			return moejs.Undefined(), &codeModeError{Kind: errQuotaExceeded, Message: "script quota exceeded: result size"}
		}
		return moejs.String(encoded), nil
	})

	state.mu.Lock()
	pending := state.pending
	fatal := state.fatal
	steps := state.steps
	calls := state.calls
	sleeps := state.sleeps
	finalNow := state.now
	state.mu.Unlock()

	if pending != nil {
		return *pending, nil
	}
	if fatal != "" {
		switch fatal {
		case "execution cancelled":
			return vmOutcome{}, &codeModeError{Kind: errCancelled, Message: fatal}
		case "script timeout":
			return vmOutcome{}, &codeModeError{Kind: errTimeout, Message: fatal}
		case "step quota exceeded":
			return vmOutcome{}, &codeModeError{Kind: errStepQuotaExceeded, Message: fatal}
		default:
			if strings.Contains(strings.ToLower(fatal), "quota") {
				return vmOutcome{}, &codeModeError{Kind: errQuotaExceeded, Message: fatal}
			}
			return vmOutcome{}, &codeModeError{Kind: errScript, Message: fatal}
		}
	}
	if runErr != nil {
		return vmOutcome{}, mapJSError(runErr)
	}

	encoded := "null"
	if !val.IsUndefined() && !val.IsNull() {
		encoded = val.String()
	}
	var raw json.RawMessage
	if err := json.Unmarshal([]byte(encoded), &raw); err != nil {
		return vmOutcome{}, &codeModeError{Kind: errJSON, Message: err.Error(), Cause: err}
	}
	return vmOutcome{
		kind: outcomeComplete,
		result: codeModeResult{
			Value:          raw,
			ExecutedSteps:  steps,
			ReplayedCalls:  calls,
			ReplayedSleeps: sleeps,
			VirtualNowMs:   finalNow,
		},
	}, nil
}

func mapJSError(err error) *codeModeError {
	if err == nil {
		return nil
	}
	if cmErr, ok := errors.AsType[*codeModeError](err); ok {
		return cmErr
	}
	if jsErr, ok := errors.AsType[*js.Error](err); ok {
		switch jsErr.Kind {
		case js.ErrSyntax:
			return &codeModeError{Kind: errSyntax, Message: "script syntax: " + jsErr.Message, Cause: err}
		case js.ErrVariableQuota:
			return &codeModeError{Kind: errVariableQuota, Message: jsErr.Message, Cause: err}
		case js.ErrStepQuota:
			return &codeModeError{Kind: errStepQuotaExceeded, Message: "step quota exceeded", Cause: err}
		case js.ErrTimeout:
			return &codeModeError{Kind: errTimeout, Message: "script timeout", Cause: err}
		case js.ErrCancelled:
			return &codeModeError{Kind: errCancelled, Message: "execution cancelled", Cause: err}
		case js.ErrMemoryLimit, js.ErrStackOverflow, js.ErrQuotaExceeded:
			return &codeModeError{Kind: errQuotaExceeded, Message: "script quota exceeded: " + jsErr.Message, Cause: err}
		default:
			msg := jsErr.Message
			lower := strings.ToLower(msg)
			if strings.Contains(lower, "out of memory") || strings.Contains(lower, "stack overflow") || strings.Contains(lower, "maximum call stack") || strings.Contains(lower, "quota") {
				return &codeModeError{Kind: errQuotaExceeded, Message: msg, Cause: err}
			}
			return &codeModeError{Kind: errScript, Message: msg, Cause: err}
		}
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	if strings.Contains(lower, "stack overflow") || strings.Contains(lower, "maximum call stack") || strings.Contains(lower, "out of memory") {
		return &codeModeError{Kind: errQuotaExceeded, Message: "script quota exceeded: " + msg, Cause: err}
	}
	return &codeModeError{Kind: errScript, Message: msg, Cause: err}
}
