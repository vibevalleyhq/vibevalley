package harness

import (
	"context"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

// AttachedSignal is the durable signal delivered when a worker runtime attaches.
const AttachedSignal = core.AttachedSignal

// WorkerConversation builds the canonical worker conversation ID for session.
func WorkerConversation(session string) string {
	return "worker:" + session
}

// Observer receives live AgentEvents emitted for an attached worker conversation.
type Observer func(core.AgentEvent)

type attachedWorker struct {
	brain *core.Brain
	on    Observer
}

// Workers tracks active in-process worker brains and event observers keyed by conversation ID.
type Workers struct {
	mu      sync.RWMutex
	workers map[string]attachedWorker
}

// NewWorkers creates an empty Workers pool.
func NewWorkers() *Workers {
	return &Workers{
		workers: make(map[string]attachedWorker),
	}
}

// Attach registers brain and observer on for a `worker:` conversation.
func (w *Workers) Attach(conv string, brain *core.Brain, on Observer) error {
	if !strings.HasPrefix(conv, "worker:") {
		return durable.NewError(durable.ErrInvalid, "invalid worker conversation")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, exists := w.workers[conv]; exists {
		return durable.NewError(durable.ErrInvalid, "worker runtime already attached")
	}
	w.workers[conv] = attachedWorker{brain: brain, on: on}
	return nil
}

// Detach removes the attached worker for conv, if any.
func (w *Workers) Detach(conv string) {
	w.mu.Lock()
	delete(w.workers, conv)
	w.mu.Unlock()
}

// Brain returns the attached Brain for conv, or nil if detached.
func (w *Workers) Brain(conv string) *core.Brain {
	w.mu.RLock()
	wk, ok := w.workers[conv]
	w.mu.RUnlock()
	if !ok {
		return nil
	}
	return wk.brain
}

// Observe delivers event to the attached observer for conv, if present.
func (w *Workers) Observe(conv string, event core.AgentEvent) {
	w.mu.RLock()
	wk, ok := w.workers[conv]
	w.mu.RUnlock()
	if ok && wk.on != nil {
		wk.on(event)
	}
}

// WorkersOnly is a BrainProvider for standalone worker runtimes with no external orchestrator.
type WorkersOnly struct{}

func (WorkersOnly) ResolveBrain(_ context.Context, _, _ string) (*core.Brain, error) {
	return nil, durable.NewError(durable.ErrInvalid, "no orchestrator in standalone worker runtime")
}

func (WorkersOnly) Observe(_, _ string, _ core.AgentEvent) {}

type harnessBrainProvider struct {
	store    *durable.Store
	workers  *Workers
	external core.BrainProvider
}

func (p *harnessBrainProvider) ancestorWorkerConv(ctx context.Context, conv string) (string, error) {
	var found string
	err := p.store.Read(ctx, func(r *durable.Read) error {
		cur := conv
		seen := make(map[string]struct{}, 8)
		for range 8 {
			if _, dup := seen[cur]; dup {
				break
			}
			seen[cur] = struct{}{}
			rec, err := r.Conversation(cur)
			if err != nil {
				break
			}
			if rec.OwnerTaskID == "" {
				break
			}
			ownerTask, err := r.Task(rec.OwnerTaskID)
			if err != nil {
				break
			}
			if strings.HasPrefix(ownerTask.ConversationID, "worker:") {
				found = ownerTask.ConversationID
				return nil
			}
			cur = ownerTask.ConversationID
		}
		return nil
	})
	return found, err
}

func (p *harnessBrainProvider) ResolveBrain(ctx context.Context, conv, provider string) (*core.Brain, error) {
	if strings.HasPrefix(conv, "worker:") {
		return p.workers.Brain(conv), nil
	}
	if p.external != nil {
		brain, err := p.external.ResolveBrain(ctx, conv, provider)
		if err == nil {
			return brain, nil
		}
		ancestor, ancErr := p.ancestorWorkerConv(ctx, conv)
		if ancErr != nil {
			return nil, ancErr
		}
		if ancestor != "" {
			return p.workers.Brain(ancestor), nil
		}
		return nil, err
	}
	ancestor, ancErr := p.ancestorWorkerConv(ctx, conv)
	if ancErr != nil {
		return nil, ancErr
	}
	if ancestor != "" {
		return p.workers.Brain(ancestor), nil
	}
	return nil, durable.NewError(durable.ErrInvalid, "no brain provider configured")
}

func (p *harnessBrainProvider) Observe(conv, taskID string, event core.AgentEvent) {
	if strings.HasPrefix(conv, "worker:") {
		p.workers.Observe(conv, event)
		return
	}
	if p.external != nil {
		p.external.Observe(conv, taskID, event)
	}
}
