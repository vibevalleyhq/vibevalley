package core

import (
	"encoding/json"
	"math"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/agent/compaction"
	"vibevalley.dev/vibevalley/kit/agent/durable"
	"vibevalley.dev/vibevalley/kit/agent/prompts"
)

const (
	ConversationScope = durable.ConversationScope
	TaskScope         = durable.TaskScope
)

// DocSpec identifies a typed durable document kind and version.
type DocSpec[S any] struct {
	Kind    string
	Version uint32
}

// ReadDocOpt reads a typed durable document if present.
func ReadDocOpt[S any](r *durable.Read, spec DocSpec[S], scope, scopeID string) (*S, error) {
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
func ReadDoc[S any](r *durable.Read, spec DocSpec[S], scope, scopeID string) (S, error) {
	opt, err := ReadDocOpt(r, spec, scope, scopeID)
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
func WriteDoc[S any](tx *durable.Tx, spec DocSpec[S], scope, scopeID string, state *S) (durable.Document, error) {
	raw, err := json.Marshal(state)
	if err != nil {
		return durable.Document{}, durable.WrapError(durable.ErrJSON, "encode durable document "+spec.Kind, err)
	}
	return tx.PutDocument(scope, scopeID, spec.Kind, raw)
}

// UpdateDoc performs a read-modify-write update on a typed durable document.
func UpdateDoc[S any](tx *durable.Tx, spec DocSpec[S], scope, scopeID string, fn func(*S) error) (S, error) {
	state, err := ReadDoc(tx.Read, spec, scope, scopeID)
	if err != nil {
		return state, err
	}
	if err := fn(&state); err != nil {
		return state, err
	}
	if _, err := WriteDoc(tx, spec, scope, scopeID, &state); err != nil {
		return state, err
	}
	return state, nil
}

// AgentState describes role/model metadata for a durable conversation.
type AgentState struct {
	Role          string   `json:"role"`
	Model         string   `json:"model"`
	ReadOnly      bool     `json:"readOnly"`
	Tools         []string `json:"tools"`
	MaxIterations *uint32  `json:"maxIterations,omitempty"`
}

var AgentDoc = DocSpec[AgentState]{Kind: "pi.agent", Version: 1}

// InboxState stores live runtime inbox alert items.
type InboxState struct {
	Items []json.RawMessage `json:"items"`
}

var InboxDoc = DocSpec[InboxState]{Kind: "pi.inbox", Version: 1}

var FileOpsDoc = DocSpec[compaction.FileOps]{Kind: "pi.file_ops", Version: 1}

// UsageTotals accumulates token usage and micro-dollar costs.
type UsageTotals struct {
	InputTokens      int64  `json:"inputTokens"`
	OutputTokens     int64  `json:"outputTokens"`
	CacheReadTokens  int64  `json:"cacheReadTokens"`
	CacheWriteTokens int64  `json:"cacheWriteTokens"`
	ReasoningTokens  int64  `json:"reasoningTokens"`
	CostMicros       *int64 `json:"costMicros,omitempty"`
}

// UsageTotalsFromUsage converts ai.Usage into UsageTotals with model cost pricing.
func UsageTotalsFromUsage(model string, usage ai.Usage) UsageTotals {
	var cost *int64
	if price, ok := ai.ModelPrice(model); ok {
		micros := int64(math.Round(ai.ChargeUSD(price, usage) * 1_000_000.0))
		cost = &micros
	}
	return UsageTotals{
		InputTokens:     int64(usage.Input),
		OutputTokens:    int64(usage.Output),
		CacheReadTokens: int64(usage.CacheRead),
		CostMicros:      cost,
	}
}

// Add saturatingly accumulates other into u.
func (u *UsageTotals) Add(other UsageTotals) {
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
func (u UsageTotals) Record(tx *durable.Tx, conv string) error {
	_, err := UpdateDoc(tx, UsageDoc, ConversationScope, conv, func(cur *UsageTotals) error {
		cur.Add(u)
		return nil
	})
	return err
}

// RecordTask accumulates u into the task's pi.usage document.
func (u UsageTotals) RecordTask(tx *durable.Tx, taskID string) error {
	_, err := UpdateDoc(tx, UsageDoc, TaskScope, taskID, func(cur *UsageTotals) error {
		cur.Add(u)
		return nil
	})
	return err
}

var UsageDoc = DocSpec[UsageTotals]{Kind: "pi.usage", Version: 1}

// BudgetConfig configures the maximum micro-dollar spend for a conversation tree.
type BudgetConfig struct {
	MaxCostMicros int64 `json:"maxCostMicros"`
}

// BudgetSnapshot records the last evaluated budget state.
type BudgetSnapshot struct {
	SpentMicros   int64 `json:"spentMicros"`
	MaxCostMicros int64 `json:"maxCostMicros"`
	Reached       bool  `json:"reached"`
}

// PermissionEvaluation records the governance decision for a tool call.
type PermissionEvaluation struct {
	ToolName          string `json:"toolName"`
	Policy            string `json:"policy"`
	Verdict           string `json:"verdict"`
	Reason            string `json:"reason"`
	ClientOverridable bool   `json:"clientOverridable"`
}

// PendingApproval records a parked tool call awaiting human permission resolution.
type PendingApproval struct {
	TaskID        string               `json:"taskId"`
	ToolCallID    string               `json:"toolCallId"`
	ToolName      string               `json:"toolName"`
	ArgsJSON      json.RawMessage      `json:"argsJson"`
	Evaluation    PermissionEvaluation `json:"evaluation"`
	RequestedAtMS int64                `json:"requestedAtMs"`
}

// GovernanceState stores per-conversation budget, approvals, denials, and rubric verdicts.
type GovernanceState struct {
	Status             string                     `json:"status,omitempty"`
	Budget             *BudgetConfig              `json:"budget,omitempty"`
	BudgetSnapshot     *BudgetSnapshot            `json:"budgetSnapshot,omitempty"`
	HardDeniedCalls    map[string]bool            `json:"hardDeniedCalls"`
	PendingPermissions map[string]PendingApproval `json:"pendingPermissions"`
	LastRubricVerdict  *RubricVerdict             `json:"lastRubricVerdict,omitempty"`
	RubricHistory      []RubricVerdict            `json:"rubricHistory"`
}

var GovernanceDoc = DocSpec[GovernanceState]{Kind: "pi.governance", Version: 1}

// TodoState represents the lifecycle state of a todo item.
type TodoState string

const (
	TodoWaiting TodoState = "waiting"
	TodoWorking TodoState = "working"
	TodoDone    TodoState = "done"
	TodoFailed  TodoState = "failed"
	TodoSkipped TodoState = "skipped"
)

// Word returns the localized display label for s.
func (s TodoState) Word() string {
	p := prompts.Get().TodoState
	switch s {
	case TodoWaiting:
		return p.Waiting
	case TodoWorking:
		return p.Working
	case TodoDone:
		return p.Done
	case TodoFailed:
		return p.Failed
	case TodoSkipped:
		return p.Skipped
	default:
		return p.Waiting
	}
}

// Settled reports whether the todo item is terminally done or skipped.
func (s TodoState) Settled() bool {
	return s == TodoDone || s == TodoSkipped
}

// TodoItem is one node in an agent's task DAG.
type TodoItem struct {
	ID     string    `json:"id"`
	Title  string    `json:"title"`
	Brief  string    `json:"brief"`
	After  []string  `json:"after"`
	State  TodoState `json:"state"`
	Result *string   `json:"result,omitempty"`
	Tries  uint32    `json:"tries"`
}

// TodoDocState is the durable payload of vibevalley.todo.
type TodoDocState struct {
	Items []TodoItem `json:"items"`
}

var TodoDoc = DocSpec[TodoDocState]{Kind: "vibevalley.todo", Version: 1}

// OarSessionState persists metadata for a delegated or worker OAR session.
type OarSessionState struct {
	RuntimeID       string `json:"runtimeId"`
	VendorSessionID string `json:"vendorSessionId"`
	Cwd             string `json:"cwd"`
	PermissionMode  string `json:"permissionMode"`
	Status          string `json:"status"`
}

var OarSessionDoc = DocSpec[OarSessionState]{Kind: "vibevalley.oar", Version: 1}

// StandInState stores persisted extension prompt sections and tool specs across restarts.
type StandInState struct {
	Sections  []PromptSection `json:"sections"`
	ToolSpecs []ai.ToolSpec   `json:"toolSpecs"`
}

var StandInDoc = DocSpec[StandInState]{Kind: "pi.standin", Version: 1}
