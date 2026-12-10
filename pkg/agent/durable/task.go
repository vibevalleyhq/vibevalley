package durable

import "encoding/json"

// Task & signal read methods

func (r *Read) Task(id string) (Task, error) {
	t, err := r.ops.Task(r.ctx, id)
	if err != nil {
		return Task{}, err
	}
	if t == nil {
		return Task{}, NewError(ErrMissing, id)
	}
	return *t, nil
}

func (r *Read) TaskByDedup(owner, key string) (*Task, error) {
	return r.ops.TaskByDedup(r.ctx, owner, key)
}

func (r *Read) TasksByConversation(id string) ([]Task, error) {
	return r.ops.TasksByConversation(r.ctx, id)
}

func (r *Read) Children(owner string) ([]Task, error) {
	return r.ops.Children(r.ctx, owner)
}

func (r *Read) TasksByStatus(status TaskStatus) ([]Task, error) {
	return r.ops.TasksByStatus(r.ctx, status)
}

func (r *Read) ActiveTasks() ([]Task, error) {
	return r.ops.ActiveTasks(r.ctx)
}

func (r *Read) Signals(id string, includeConsumed bool) ([]Signal, error) {
	return r.ops.Signals(r.ctx, id, includeConsumed)
}

// Task & signal write methods

func (tx *Tx) CreateTask(t Task) (Task, bool, error) {
	if t.Kind == "" {
		return Task{}, false, NewError(ErrInvalid, "task kind is empty")
	}
	if t.DedupKey != "" {
		prev, err := tx.TaskByDedup(t.OwnerTaskID, t.DedupKey)
		if err != nil {
			return Task{}, false, err
		}
		if prev != nil {
			return *prev, true, nil
		}
	}
	if t.ID == "" {
		t.ID = NewID()
	}
	if t.Status == "" {
		t.Status = TaskPending
	}
	if t.CreatedAtMS == 0 {
		t.CreatedAtMS = tx.NowMS
	}
	t.UpdatedAtMS = tx.NowMS
	if t.RestartLimit == 0 {
		t.RestartLimit = 5
	}
	var err error
	if t.Checkpoint, err = normalizeJSON(t.Checkpoint, "{}"); err != nil {
		return Task{}, false, err
	}
	if t.Memo, err = normalizeJSON(t.Memo, "{}"); err != nil {
		return Task{}, false, err
	}
	if t.Result, err = normalizeJSON(t.Result, "{}"); err != nil {
		return Task{}, false, err
	}
	if t.WaitTaskIDs == nil {
		t.WaitTaskIDs = []string{}
	}
	if err := tx.write.InsertTask(tx.ctx, t); err != nil {
		return Task{}, false, err
	}
	tx.tasksChanged = true
	return t.clone(), false, nil
}

func (tx *Tx) UpdateTask(t Task) (Task, error) {
	updated, err := tx.write.UpdateTask(tx.ctx, t, tx.NowMS)
	if err != nil {
		return Task{}, err
	}
	if !updated {
		return Task{}, NewError(ErrMissing, t.ID)
	}
	tx.tasksChanged = true
	return tx.Task(t.ID)
}

func (tx *Tx) SendSignal(taskID, name, key string, payload json.RawMessage) (Signal, bool, error) {
	if taskID == "" || name == "" {
		return Signal{}, false, NewError(ErrInvalid, "signal task and name required")
	}
	if key != "" {
		prev, err := tx.ops.SignalByKey(tx.ctx, taskID, name, key)
		if err != nil {
			return Signal{}, false, err
		}
		if prev != nil {
			return *prev, true, nil
		}
	}
	norm, err := normalizeJSON(payload, "{}")
	if err != nil {
		return Signal{}, false, err
	}
	sig := Signal{
		ID:           NewID(),
		TaskID:       taskID,
		SignalName:   name,
		SignalKey:    key,
		Payload:      norm,
		Consumed:     false,
		ConsumedAtMS: 0,
		CreatedAtMS:  tx.NowMS,
	}
	inserted, err := tx.write.InsertSignal(tx.ctx, sig)
	if err != nil {
		return Signal{}, false, err
	}
	tx.tasksChanged = true
	return inserted, false, nil
}

func (tx *Tx) ConsumeFirstSignal(taskID, name string) (*Signal, error) {
	return tx.write.ConsumeFirstSignal(tx.ctx, taskID, name, tx.NowMS)
}
