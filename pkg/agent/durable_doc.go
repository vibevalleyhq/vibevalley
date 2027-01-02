package agent

import (
	"encoding/json"
	"math"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

const (
	conversationScope = durable.ConversationScope
	taskScope         = durable.TaskScope
)

// DocSpec identifies a typed durable document kind and version.
type docSpec[S any] struct {
	Kind    string
	Version uint32
}

// ReadDocOpt reads a typed durable document if present.
func readDocOpt[S any](r *durable.Read, spec docSpec[S], scope, scopeID string) (*S, error) {
	doc, err := r.Document(scope, scopeID, spec.Kind)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, nil
	}
	var state S
	if err := json.Unmarshal(doc.State, &state); err != nil {
		return nil, durable.WrapError(durable.ErrJSON, "decode durable document "+spec.Kind, err)
	}
	return &state, nil
}

// ReadDoc reads a typed durable document, returning the zero value when absent.
func readDoc[S any](r *durable.Read, spec docSpec[S], scope, scopeID string) (S, error) {
	opt, err := readDocOpt(r, spec, scope, scopeID)
	if err != nil {
		var zero S
		return zero, err
	}
	if opt == nil {
		var zero S
		return zero, nil
	}
	return *opt, nil
}

// WriteDoc persists a typed durable document.
func writeDoc[S any](tx *durable.Tx, spec docSpec[S], scope, scopeID string, state *S) (durable.Document, error) {
	raw, err := json.Marshal(state)
	if err != nil {
		return durable.Document{}, durable.WrapError(durable.ErrJSON, "encode durable document "+spec.Kind, err)
	}
	return tx.PutDocument(scope, scopeID, spec.Kind, raw)
}

// UpdateDoc performs a read-modify-write update on a typed durable document.
func updateDoc[S any](tx *durable.Tx, spec docSpec[S], scope, scopeID string, fn func(*S) error) (S, error) {
	state, err := readDoc(tx.Read, spec, scope, scopeID)
	if err != nil {
		return state, err
	}
	if err := fn(&state); err != nil {
		return state, err
	}
	if _, err := writeDoc(tx, spec, scope, scopeID, &state); err != nil {
		return state, err
	}
	return state, nil
}

// AgentState describes role/model metadata for a durable conversation.
type agentState struct {
	Role          string   `json:"role"`
	Model         string   `json:"model"`
	ReadOnly      bool     `json:"readOnly"`
	Tools         []string `json:"tools"`
	MaxIterations *uint32  `json:"maxIterations,omitempty"`
}

var agentDoc = docSpec[agentState]{Kind: "pi.agent", Version: 1}

var fileOpsDoc = docSpec[intFileOps]{Kind: "pi.file_ops", Version: 1}

// UsageTotals accumulates token usage and micro-dollar costs.
type intUsageTotals struct {
	InputTokens      int64  `json:"inputTokens"`
	OutputTokens     int64  `json:"outputTokens"`
	CacheReadTokens  int64  `json:"cacheReadTokens"`
	CacheWriteTokens int64  `json:"cacheWriteTokens"`
	ReasoningTokens  int64  `json:"reasoningTokens"`
	CostMicros       *int64 `json:"costMicros,omitempty"`
}

// UsageTotalsFromUsage converts ai.Usage into UsageTotals with model cost pricing.
func usageTotalsFromUsage(model string, usage ai.Usage) intUsageTotals {
	var cost *int64
	if price, ok := ai.ModelPrice(model); ok {
		micros := int64(math.Round(ai.ChargeUSD(price, usage) * 1_000_000.0))
		cost = &micros
	}
	return intUsageTotals{
		InputTokens:     int64(usage.Input),
		OutputTokens:    int64(usage.Output),
		CacheReadTokens: int64(usage.CacheRead),
		CostMicros:      cost,
	}
}

// Add saturatingly accumulates other into u.
func (u *intUsageTotals) Add(other intUsageTotals) {
	u.InputTokens = satAdd(u.InputTokens, other.InputTokens)
	u.OutputTokens = satAdd(u.OutputTokens, other.OutputTokens)
	u.CacheReadTokens = satAdd(u.CacheReadTokens, other.CacheReadTokens)
	u.CacheWriteTokens = satAdd(u.CacheWriteTokens, other.CacheWriteTokens)
	u.ReasoningTokens = satAdd(u.ReasoningTokens, other.ReasoningTokens)
	if other.CostMicros != nil {
		var cur int64
		if u.CostMicros != nil {
			cur = *u.CostMicros
		}
		sum := satAdd(cur, *other.CostMicros)
		u.CostMicros = &sum
	}
}

func satAdd(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	if b < 0 && a < math.MinInt64-b {
		return math.MinInt64
	}
	return a + b
}

// Record accumulates u into the conversation's pi.usage document.
func (u intUsageTotals) Record(tx *durable.Tx, conv string) error {
	_, err := updateDoc(tx, usageDoc, conversationScope, conv, func(cur *intUsageTotals) error {
		cur.Add(u)
		return nil
	})
	return err
}

// RecordTask accumulates u into the task's pi.usage document.
func (u intUsageTotals) RecordTask(tx *durable.Tx, taskID string) error {
	_, err := updateDoc(tx, usageDoc, taskScope, taskID, func(cur *intUsageTotals) error {
		cur.Add(u)
		return nil
	})
	return err
}

var usageDoc = docSpec[intUsageTotals]{Kind: "pi.usage", Version: 1}

// BudgetConfig configures the maximum micro-dollar spend for a conversation tree.
type budgetConfig struct {
	MaxCostMicros int64 `json:"maxCostMicros"`
}

// BudgetSnapshot records the last evaluated budget state.
type intBudgetSnapshot struct {
	SpentMicros   int64 `json:"spentMicros"`
	MaxCostMicros int64 `json:"maxCostMicros"`
	Reached       bool  `json:"reached"`
}

// PermissionEvaluation records the governance decision for a tool call.
type permissionEvaluation struct {
	ToolName          string `json:"toolName"`
	Policy            string `json:"policy"`
	Verdict           string `json:"verdict"`
	Reason            string `json:"reason"`
	ClientOverridable bool   `json:"clientOverridable"`
}

// PendingApproval records a parked tool call awaiting human permission resolution.
type pendingApproval struct {
	TaskID        string               `json:"taskId"`
	ToolCallID    string               `json:"toolCallId"`
	ToolName      string               `json:"toolName"`
	ArgsJSON      json.RawMessage      `json:"argsJson"`
	Evaluation    permissionEvaluation `json:"evaluation"`
	RequestedAtMS int64                `json:"requestedAtMs"`
}

// GovernanceState stores per-conversation budget, approvals, denials, and rubric verdicts.
type governanceState struct {
	Status             string                     `json:"status,omitempty"`
	Budget             *budgetConfig              `json:"budget,omitempty"`
	BudgetSnapshot     *intBudgetSnapshot         `json:"budgetSnapshot,omitempty"`
	HardDeniedCalls    map[string]bool            `json:"hardDeniedCalls"`
	PendingPermissions map[string]pendingApproval `json:"pendingPermissions"`
	AlwaysAllowedTools map[string]bool            `json:"alwaysAllowedTools,omitempty"`
	LastRubricVerdict  *RubricVerdict             `json:"lastRubricVerdict,omitempty"`
	RubricHistory      []RubricVerdict            `json:"rubricHistory"`
}

var governanceDoc = docSpec[governanceState]{Kind: "pi.governance", Version: 1}

// TodoState represents the lifecycle state of a todo item.
type todoState string

const (
	todoWaiting todoState = "waiting"
	todoWorking todoState = "working"
	todoDone    todoState = "done"
	todoFailed  todoState = "failed"
	todoSkipped todoState = "skipped"
)

// Word returns the localized display label for s.
func (s todoState) Word() string {
	p := prompts().TodoState
	switch s {
	case todoWaiting:
		return p.Waiting
	case todoWorking:
		return p.Working
	case todoDone:
		return p.Done
	case todoFailed:
		return p.Failed
	case todoSkipped:
		return p.Skipped
	default:
		return p.Waiting
	}
}

// Settled reports whether the todo item is terminally done or skipped.
func (s todoState) Settled() bool {
	return s == todoDone || s == todoSkipped
}

// TodoItem is one node in an agent's task DAG.
type todoItem struct {
	ID     string    `json:"id"`
	Title  string    `json:"title"`
	Brief  string    `json:"brief"`
	After  []string  `json:"after"`
	State  todoState `json:"state"`
	Result *string   `json:"result,omitempty"`
	Tries  uint32    `json:"tries"`
}

// TodoDocState is the durable payload of vibevalley.todo.
type todoDocState struct {
	Items []todoItem `json:"items"`
}

var todoDoc = docSpec[todoDocState]{Kind: "vibevalley.todo", Version: 1}

// OarSessionState persists metadata for a delegated or worker OAR session.
type oarSessionState struct {
	RuntimeID       string `json:"runtimeId"`
	VendorSessionID string `json:"vendorSessionId"`
	Cwd             string `json:"cwd"`
	PermissionMode  string `json:"permissionMode"`
	Status          string `json:"status"`
}

var oarSessionDoc = docSpec[oarSessionState]{Kind: "vibevalley.oar", Version: 1}

// StandInState stores persisted extension prompt sections and tool specs across restarts.
type standInState struct {
	Sections  []PromptSection `json:"sections"`
	ToolSpecs []ai.ToolSpec   `json:"toolSpecs"`
}

var standInDoc = docSpec[standInState]{Kind: "pi.standin", Version: 1}
