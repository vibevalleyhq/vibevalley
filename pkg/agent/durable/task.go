package durable

import "encoding/json"

// Task & signal read methods

func (r *Read) Task(id string) (Task, error) {
	t, err := r.getTaskOpt(id)
	if err != nil {
		return Task{}, err
	}
	if t == nil {
		return Task{}, NewError(ErrMissing, id)
	}
	return *t, nil
}

func (r *Read) TaskByDedup(owner, key string) (*Task, error) {
	if key == "" {
		return nil, nil
	}
	return queryOptRow(r.ctx, r.exec, sqlGetTaskByDedup, scanTask, owner, key)
}

func (r *Read) TasksByConversation(id string) ([]Task, error) {
	p, err := r.QueryTasks(specTasksByConversation(id))
	return p.Items, err
}

func (r *Read) Children(owner string) ([]Task, error) {
	p, err := r.QueryTasks(specChildren(owner))
	return p.Items, err
}

func (r *Read) TasksByStatus(status TaskStatus) ([]Task, error) {
	p, err := r.QueryTasks(specTasksByStatus(status))
	return p.Items, err
}

func (r *Read) ActiveTasks() ([]Task, error) {
	p, err := r.QueryTasks(specActiveTasks())
	return p.Items, err
}

func (r *Read) Signals(id string, includeConsumed bool) ([]Signal, error) {
	p, err := r.QuerySignals(specSignals(id, includeConsumed))
	return p.Items, err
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
	if err := tx.insertTaskSQL(t); err != nil {
		return Task{}, false, err
	}
	tx.tasksChanged = true
	return t.clone(), false, nil
}

func (tx *Tx) UpdateTask(t Task) (Task, error) {
	updated, err := tx.updateTaskSQL(t, tx.NowMS)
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
		prev, err := tx.signalByKey(taskID, name, key)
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
	inserted, err := tx.insertSignalSQL(sig)
	if err != nil {
		return Signal{}, false, err
	}
	tx.tasksChanged = true
	return inserted, false, nil
}

func (tx *Tx) ConsumeFirstSignal(taskID, name string) (*Signal, error) {
	return tx.consumeFirstSignalSQL(taskID, name, tx.NowMS)
}
