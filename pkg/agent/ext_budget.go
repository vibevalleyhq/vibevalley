package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

// BudgetSignal is the durable signal name delivered when a conversation's budget is updated.
const budgetSignal = "budget.updated"

// Budget aliases BudgetSnapshot for Rust-parity ergonomic imports.
type intBudget = intBudgetSnapshot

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
func treeSpend(r *durable.Read, conv string) (int64, error) {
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

		convUsage, err := readDoc(r, usageDoc, conversationScope, id)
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

			taskUsage, err := readDoc(r, usageDoc, taskScope, task.ID)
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

func budgetSnapshot(r *durable.Read, conv string, maxCostMicros int64) (intBudget, error) {
	spent, err := treeSpend(r, conv)
	if err != nil {
		return intBudget{}, err
	}
	return intBudget{
		SpentMicros:   spent,
		MaxCostMicros: maxCostMicros,
		Reached:       maxCostMicros > 0 && spent >= maxCostMicros,
	}, nil
}

func budgetStateEqual(prev, next *governanceState) bool {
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
func setBudget(ctx context.Context, store *durable.Store, _ *durable.Scheduler, conv, taskID string, maxCostMicros int64) (intBudget, error) {
	var snap intBudget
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

		gov, err := readDoc(tx.Read, governanceDoc, conversationScope, conv)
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
		gov.Budget = &budgetConfig{MaxCostMicros: maxCostMicros}
		gov.BudgetSnapshot = &snapCopy
		if snap.Reached {
			gov.Status = "budget_reached"
		} else {
			gov.Status = "active"
		}

		var rev int64
		if !budgetStateEqual(&prev, &gov) {
			doc, err := writeDoc(tx, governanceDoc, conversationScope, conv, &gov)
			if err != nil {
				return err
			}
			rev = doc.Rev
		} else {
			doc, err := tx.Document(conversationScope, conv, governanceDoc.Kind)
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
			if _, _, err := tx.SendSignal(taskID, budgetSignal, fmt.Sprintf("budget:%d", rev), rawSnap); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return intBudget{}, err
	}
	return snap, nil
}

type budgetAlertPayload struct {
	Kind           string    `json:"kind"`
	TaskID         string    `json:"taskId"`
	ConversationID string    `json:"conversationId"`
	Title          string    `json:"title"`
	Payload        intBudget `json:"payload"`
	CreatedAtMS    int64     `json:"createdAtMs"`
}

// CheckBudget evaluates conv's tree spend against its configured budget within tx,
// recording a budget_reached alert and persisting updated GovernanceDoc state when changed.
func checkBudget(tx *durable.Tx, conv, taskID string) (intBudget, error) {
	govPtr, err := readDocOpt(tx.Read, governanceDoc, conversationScope, conv)
	if err != nil {
		return intBudget{}, err
	}
	if govPtr == nil || govPtr.Budget == nil || govPtr.Budget.MaxCostMicros <= 0 {
		return intBudget{}, nil
	}
	gov := *govPtr
	maxCost := gov.Budget.MaxCostMicros

	snap, err := budgetSnapshot(tx.Read, conv, maxCost)
	if err != nil {
		return intBudget{}, err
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
			return intBudget{}, durable.WrapError(durable.ErrJSON, "marshal budget alert", err)
		}
		if _, err := tx.Alert(conv, rawAlert); err != nil {
			return intBudget{}, err
		}
	}

	if gov.Status != nextStatus || snapChanged {
		snapCopy := snap
		gov.Status = nextStatus
		gov.BudgetSnapshot = &snapCopy
		if _, err := writeDoc(tx, governanceDoc, conversationScope, conv, &gov); err != nil {
			return intBudget{}, err
		}
	}
	return snap, nil
}

// CheckBudgetIfConfigured checks budget via a read-only fast path so conversations
// without a configured budget never open an empty write transaction.
func checkBudgetIfConfigured(ctx context.Context, store *durable.Store, conv, taskID string) (intBudget, error) {
	var configured bool
	if err := store.Read(ctx, func(r *durable.Read) error {
		gov, err := readDocOpt(r, governanceDoc, conversationScope, conv)
		if err != nil {
			return err
		}
		configured = gov != nil && gov.Budget != nil && gov.Budget.MaxCostMicros > 0
		return nil
	}); err != nil {
		return intBudget{}, err
	}
	if !configured {
		return intBudget{}, nil
	}
	var snap intBudget
	err := store.Write(ctx, func(tx *durable.Tx) error {
		var err error
		snap, err = checkBudget(tx, conv, taskID)
		return err
	})
	if err != nil {
		return intBudget{}, err
	}
	return snap, nil
}

// BudgetExtension enforces per-conversation tree spend limits before each generation turn.
type budgetExtension struct {
	BaseExtension
}

// NewBudgetExtension creates a BudgetExtension.
func newBudgetExtension() *budgetExtension {
	return &budgetExtension{}
}

func (*budgetExtension) Name() string {
	return "budget"
}

func (*budgetExtension) OnBeforeTurn(ctx context.Context, hctx *DurableHookCtx) (HookOutcome, error) {
	snap, err := checkBudgetIfConfigured(ctx, hctx.Store, hctx.ConversationID, hctx.TaskID)
	if err != nil {
		return HookOutcome{}, err
	}
	if snap.Reached {
		return OutcomePark(budgetSignal, nil), nil
	}
	return OutcomeContinue(), nil
}
