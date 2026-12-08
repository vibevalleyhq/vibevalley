// Package extensions implements the built-in durable agent extensions:
// budget, governance, grader, memory, subagent, todo, codemode, and OAR delegation.
package extensions

import (
	"context"
	"encoding/json"
	"fmt"
	"math"

	"vibevalley.dev/vibevalley/kit/agent/core"
	"vibevalley.dev/vibevalley/kit/agent/durable"
)

// BudgetSignal is the durable signal name delivered when a conversation's budget is updated.
const BudgetSignal = "budget.updated"

// Budget aliases core.BudgetSnapshot for Rust-parity ergonomic imports.
type Budget = core.BudgetSnapshot

func satAddInt64(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	if b < 0 && a < math.MinInt64-b {
		return math.MinInt64
	}
	return a + b
}

// TreeSpend sums cost_micros across conv and its entire descendant tree of tasks,
// child tasks, and task-owned conversations (subagents, graders, OAR child tasks).
func TreeSpend(r *durable.Read, conv string) (int64, error) {
	conversations := []string{conv}
	seenConversations := make(map[string]struct{})
	seenTasks := make(map[string]struct{})
	var total int64

	for len(conversations) > 0 {
		id := conversations[len(conversations)-1]
		conversations = conversations[:len(conversations)-1]
		if _, dup := seenConversations[id]; dup {
			continue
		}
		seenConversations[id] = struct{}{}

		convUsage, err := core.ReadDoc(r, core.UsageDoc, core.ConversationScope, id)
		if err != nil {
			return 0, err
		}
		if convUsage.CostMicros != nil {
			total = satAddInt64(total, *convUsage.CostMicros)
		}

		tasks, err := r.TasksByConversation(id)
		if err != nil {
			return 0, err
		}
		for len(tasks) > 0 {
			task := tasks[len(tasks)-1]
			tasks = tasks[:len(tasks)-1]
			if _, dup := seenTasks[task.ID]; dup {
				continue
			}
			seenTasks[task.ID] = struct{}{}

			taskUsage, err := core.ReadDoc(r, core.UsageDoc, core.TaskScope, task.ID)
			if err != nil {
				return 0, err
			}
			if taskUsage.CostMicros != nil {
				total = satAddInt64(total, *taskUsage.CostMicros)
			}

			ownedConvs, err := r.ConversationsByOwnerTask(task.ID)
			if err != nil {
				return 0, err
			}
			for _, c := range ownedConvs {
				conversations = append(conversations, c.ID)
			}

			children, err := r.Children(task.ID)
			if err != nil {
				return 0, err
			}
			tasks = append(tasks, children...)
		}
	}

	return total, nil
}

func budgetSnapshot(r *durable.Read, conv string, maxCostMicros int64) (Budget, error) {
	spent, err := TreeSpend(r, conv)
	if err != nil {
		return Budget{}, err
	}
	return Budget{
		SpentMicros:   spent,
		MaxCostMicros: maxCostMicros,
		Reached:       maxCostMicros > 0 && spent >= maxCostMicros,
	}, nil
}

func budgetStateEqual(prev, next *core.GovernanceState) bool {
	if prev.Status != next.Status {
		return false
	}
	if (prev.Budget == nil) != (next.Budget == nil) {
		return false
	}
	if prev.Budget != nil && *prev.Budget != *next.Budget {
		return false
	}
	if (prev.BudgetSnapshot == nil) != (next.BudgetSnapshot == nil) {
		return false
	}
	if prev.BudgetSnapshot != nil && *prev.BudgetSnapshot != *next.BudgetSnapshot {
		return false
	}
	return true
}

// SetBudget updates the budget ceiling for conv and optionally delivers BudgetSignal to taskID.
func SetBudget(ctx context.Context, store *durable.Store, _ *durable.Scheduler, conv, taskID string, maxCostMicros int64) (Budget, error) {
	var snap Budget
	err := store.Write(ctx, func(tx *durable.Tx) error {
		if _, err := tx.Conversation(conv); err != nil {
			return err
		}
		if taskID != "" {
			task, err := tx.Task(taskID)
			if err != nil {
				return err
			}
			if task.ConversationID != conv {
				return durable.NewError(durable.ErrInvalid, "budget update belongs to another conversation")
			}
		}

		gov, err := core.ReadDoc(tx.Read, core.GovernanceDoc, core.ConversationScope, conv)
		if err != nil {
			return err
		}
		prev := gov
		if gov.Budget != nil {
			b := *gov.Budget
			prev.Budget = &b
		}
		if gov.BudgetSnapshot != nil {
			bs := *gov.BudgetSnapshot
			prev.BudgetSnapshot = &bs
		}

		snap, err = budgetSnapshot(tx.Read, conv, maxCostMicros)
		if err != nil {
			return err
		}
		snapCopy := snap
		gov.Budget = &core.BudgetConfig{MaxCostMicros: maxCostMicros}
		gov.BudgetSnapshot = &snapCopy
		if snap.Reached {
			gov.Status = "budget_reached"
		} else {
			gov.Status = "active"
		}

		var rev int64
		if !budgetStateEqual(&prev, &gov) {
			doc, err := core.WriteDoc(tx, core.GovernanceDoc, core.ConversationScope, conv, &gov)
			if err != nil {
				return err
			}
			rev = doc.Rev
		} else {
			doc, err := tx.Document(core.ConversationScope, conv, core.GovernanceDoc.Kind)
			if err != nil {
				return err
			}
			if doc != nil {
				rev = doc.Rev
			}
		}

		if taskID != "" {
			rawSnap, err := json.Marshal(snap)
			if err != nil {
				return durable.WrapError(durable.ErrJSON, "marshal budget snapshot", err)
			}
			if _, _, err := tx.SendSignal(taskID, BudgetSignal, fmt.Sprintf("budget:%d", rev), rawSnap); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Budget{}, err
	}
	return snap, nil
}

type budgetAlertPayload struct {
	Kind           string `json:"kind"`
	TaskID         string `json:"taskId"`
	ConversationID string `json:"conversationId"`
	Title          string `json:"title"`
	Payload        Budget `json:"payload"`
	CreatedAtMS    int64  `json:"createdAtMs"`
}

// CheckBudget evaluates conv's tree spend against its configured budget within tx,
// recording a budget_reached alert and persisting updated GovernanceDoc state when changed.
func CheckBudget(tx *durable.Tx, conv, taskID string) (Budget, error) {
	govPtr, err := core.ReadDocOpt(tx.Read, core.GovernanceDoc, core.ConversationScope, conv)
	if err != nil {
		return Budget{}, err
	}
	if govPtr == nil || govPtr.Budget == nil || govPtr.Budget.MaxCostMicros <= 0 {
		return Budget{}, nil
	}
	gov := *govPtr
	maxCost := gov.Budget.MaxCostMicros

	snap, err := budgetSnapshot(tx.Read, conv, maxCost)
	if err != nil {
		return Budget{}, err
	}
	nextStatus := "active"
	if snap.Reached {
		nextStatus = "budget_reached"
	}

	snapChanged := gov.BudgetSnapshot == nil || *gov.BudgetSnapshot != snap
	if snap.Reached && (gov.Status != "budget_reached" || snapChanged) {
		rawAlert, err := json.Marshal(budgetAlertPayload{
			Kind:           "budget_reached",
			TaskID:         taskID,
			ConversationID: conv,
			Title:          "Session budget reached",
			Payload:        snap,
			CreatedAtMS:    tx.NowMS,
		})
		if err != nil {
			return Budget{}, durable.WrapError(durable.ErrJSON, "marshal budget alert", err)
		}
		if _, err := tx.Alert(conv, rawAlert); err != nil {
			return Budget{}, err
		}
	}

	if gov.Status != nextStatus || snapChanged {
		snapCopy := snap
		gov.Status = nextStatus
		gov.BudgetSnapshot = &snapCopy
		if _, err := core.WriteDoc(tx, core.GovernanceDoc, core.ConversationScope, conv, &gov); err != nil {
			return Budget{}, err
		}
	}
	return snap, nil
}

// CheckBudgetIfConfigured checks budget via a read-only fast path so conversations
// without a configured budget never open an empty write transaction.
func CheckBudgetIfConfigured(ctx context.Context, store *durable.Store, conv, taskID string) (Budget, error) {
	var configured bool
	if err := store.Read(ctx, func(r *durable.Read) error {
		gov, err := core.ReadDocOpt(r, core.GovernanceDoc, core.ConversationScope, conv)
		if err != nil {
			return err
		}
		configured = gov != nil && gov.Budget != nil && gov.Budget.MaxCostMicros > 0
		return nil
	}); err != nil {
		return Budget{}, err
	}
	if !configured {
		return Budget{}, nil
	}
	var snap Budget
	err := store.Write(ctx, func(tx *durable.Tx) error {
		var err error
		snap, err = CheckBudget(tx, conv, taskID)
		return err
	})
	if err != nil {
		return Budget{}, err
	}
	return snap, nil
}

// BudgetExtension enforces per-conversation tree spend limits before each generation turn.
type BudgetExtension struct {
	core.BaseExtension
}

// NewBudgetExtension creates a BudgetExtension.
func NewBudgetExtension() *BudgetExtension {
	return &BudgetExtension{}
}

func (*BudgetExtension) Name() string {
	return "budget"
}

func (*BudgetExtension) OnBeforeTurn(ctx context.Context, hctx *core.DurableHookCtx) (core.HookOutcome, error) {
	snap, err := CheckBudgetIfConfigured(ctx, hctx.Store, hctx.ConversationID, hctx.TaskID)
	if err != nil {
		return core.HookOutcome{}, err
	}
	if snap.Reached {
		return core.OutcomePark(BudgetSignal, nil), nil
	}
	return core.OutcomeContinue(), nil
}
