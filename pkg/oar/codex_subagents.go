package oar

import (
	"encoding/json"
	"slices"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

type codexSubagentCall struct {
	ID                string                     `json:"id"`
	Tool              string                     `json:"tool"`
	Status            string                     `json:"status"`
	SenderThreadID    string                     `json:"senderThreadId"`
	ReceiverThreadIDs []string                   `json:"receiverThreadIds"`
	Prompt            *string                    `json:"prompt"`
	AgentsStates      map[string]json.RawMessage `json:"agentsStates"`
}

type codexSubagentSnapshotWire struct {
	Status  core.SubagentStatus `json:"status"`
	Message *string             `json:"message"`
}

type codexSubagentThread struct {
	parent       string
	hasParent    bool
	task         *string
	agentName    *string
	turn         string
	hasTurn      bool
	retired      map[string]struct{}
	ended        bool
	lastDirect   uint64
	lastSnapshot uint64
	hasState     bool
	stateStatus  core.SubagentStatus
	stateMessage *string
}

type codexSeenCall struct {
	prompt     *string
	startedSeq uint64
	hasStarted bool
	ended      bool
}

type codexCallKey struct {
	sender string
	id     string
}

type codexSubagents struct {
	threads  map[string]*codexSubagentThread
	calls    map[codexCallKey]*codexSeenCall
	sequence uint64
}

func newCodexSubagents() *codexSubagents {
	return &codexSubagents{
		threads: make(map[string]*codexSubagentThread),
		calls:   make(map[codexCallKey]*codexSeenCall),
	}
}

func codexTurnStatus(status string) (core.SubagentStatus, bool) {
	switch status {
	case "inProgress":
		return core.SubagentRunning, true
	case "completed":
		return core.SubagentCompleted, true
	case "failed":
		return core.SubagentErrored, true
	case "interrupted":
		return core.SubagentInterrupted, true
	default:
		return "", false
	}
}

// CodexReadSubagentSnapshot parses a Codex `thread/read` RPC response into SubagentSnapshot.
func CodexReadSubagentSnapshot(reply json.RawMessage, id string, turnID *string) (core.SubagentSnapshot, error) {
	var parsed struct {
		Thread struct {
			ID             string  `json:"id"`
			ParentThreadID *string `json:"parentThreadId"`
			AgentNickname  *string `json:"agentNickname"`
			Source         *struct {
				SubAgent *struct {
					ThreadSpawn *struct {
						ParentThreadID *string `json:"parent_thread_id"`
						AgentPath      *string `json:"agent_path"`
					} `json:"thread_spawn"`
				} `json:"subAgent"`
			} `json:"source"`
			Turns []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
				Items []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"items"`
			} `json:"turns"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(reply, &parsed); err != nil || parsed.Thread.ID != id {
		return core.SubagentSnapshot{}, core.ProtocolError("thread/read did not return the requested thread")
	}
	t := &parsed.Thread
	parentID := t.ParentThreadID
	var agentName *string
	if t.Source != nil && t.Source.SubAgent != nil && t.Source.SubAgent.ThreadSpawn != nil {
		sp := t.Source.SubAgent.ThreadSpawn
		if parentID == nil {
			parentID = sp.ParentThreadID
		}
		agentName = sp.AgentPath
	}
	if agentName == nil {
		agentName = t.AgentNickname
	}
	var status *core.SubagentStatus
	var message *string
	if turnID != nil {
		for i := range t.Turns {
			turn := &t.Turns[i]
			if turn.ID != *turnID {
				continue
			}
			if st, ok := codexTurnStatus(turn.Status); ok {
				status = &st
			}
			if turn.Error != nil && turn.Error.Message != "" {
				m := turn.Error.Message
				message = &m
			} else {
				for _, v := range slices.Backward(turn.Items) {
					if v.Type == "agentMessage" && v.Text != "" {
						m := v.Text
						message = &m
						break
					}
				}
			}
			break
		}
	}
	return core.SubagentSnapshot{
		ParentThreadID: parentID,
		AgentName:      agentName,
		Status:         status,
		Message:        message,
	}, nil
}

type codexProjectedEvent struct {
	Path []string
	Kind core.EventKind
}

func (s *codexSubagents) threadEntry(id string) *codexSubagentThread {
	t, ok := s.threads[id]
	if !ok {
		t = &codexSubagentThread{retired: make(map[string]struct{})}
		s.threads[id] = t
	}
	return t
}

func (s *codexSubagents) path(root, thread string) []string {
	var path []string
	child := thread
	for child != root && child != "" {
		path = append(path, child)
		t, ok := s.threads[child]
		if !ok || !t.hasParent {
			break
		}
		child = t.parent
	}
	slices.Reverse(path)
	return path
}

func (s *codexSubagents) spawn(root, parent, id string, task, agentName *string, out *[]codexProjectedEvent) {
	if id == "" || parent == "" || id == root {
		return
	}
	if slices.Contains(s.path(root, parent), id) {
		return
	}
	t := s.threadEntry(id)
	if t.hasParent && t.parent != parent {
		return
	}
	if t.hasParent && (t.task != nil || task == nil) && (t.agentName != nil || agentName == nil) {
		return
	}
	t.parent = parent
	t.hasParent = true
	if t.task == nil && task != nil {
		v := *task
		t.task = &v
	}
	if t.agentName == nil && agentName != nil {
		v := *agentName
		t.agentName = &v
	}
	*out = append(*out, codexProjectedEvent{
		Path: s.path(root, id),
		Kind: core.EventKind{
			Type:           core.EventSubagentSpawned,
			ParentThreadID: parent,
			ThreadID:       id,
			Task:           copyStringPtr(t.task),
			AgentName:      copyStringPtr(t.agentName),
		},
	})
}

// observe returns (events, keep). When keep is false, the notification belongs to a stale/retired turn and must be dropped.
func (s *codexSubagents) observe(root, thread, method string, params json.RawMessage) ([]codexProjectedEvent, bool) {
	s.sequence++
	var out []codexProjectedEvent

	var envelope struct {
		TurnID         string `json:"turnId"`
		ParentThreadID string `json:"parentThreadId"`
		Turn           *struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"turn"`
		Plan   json.RawMessage `json:"plan"`
		Thread *struct {
			ParentThreadID string `json:"parentThreadId"`
			Source         *struct {
				SubAgent *struct {
					ThreadSpawn *struct {
						ParentThreadID string `json:"parent_thread_id"`
					} `json:"thread_spawn"`
				} `json:"subAgent"`
				SubagentLower *struct {
					ParentThreadID string `json:"parentThreadId"`
				} `json:"subagent"`
			} `json:"source"`
		} `json:"thread"`
		Item json.RawMessage `json:"item"`
	}
	_ = json.Unmarshal(params, &envelope)

	turnID := envelope.TurnID
	if envelope.Turn != nil && envelope.Turn.ID != "" {
		turnID = envelope.Turn.ID
	}
	if turnID != "" {
		t := s.threadEntry(thread)
		if _, retired := t.retired[turnID]; retired {
			return nil, false
		}
		switch {
		case t.hasTurn && method == "turn/started" && t.turn != turnID:
			t.retired[t.turn] = struct{}{}
			t.turn = turnID
			t.ended = false
		case t.hasTurn && method == "turn/started":
			return nil, false
		case t.hasTurn && t.turn != turnID:
			return nil, false
		case t.hasTurn && method == "turn/completed" && t.ended:
			return nil, false
		case !t.hasTurn && (method == "turn/started" || method == "turn/completed"):
			t.turn = turnID
			t.hasTurn = true
		}
		if method == "turn/completed" {
			t.ended = true
		}
		if thread != root {
			var status core.SubagentStatus
			var hasStatus bool
			switch method {
			case "turn/started":
				status, hasStatus = core.SubagentRunning, true
			case "turn/completed":
				if envelope.Turn != nil {
					status, hasStatus = codexTurnStatus(envelope.Turn.Status)
				}
			}
			if method == "turn/plan/updated" && !t.ended && len(envelope.Plan) > 0 {
				var steps []core.SubagentPlanStep
				if json.Unmarshal(envelope.Plan, &steps) == nil {
					out = append(out, codexProjectedEvent{
						Path: s.path(root, thread),
						Kind: core.EventKind{
							Type:     core.EventSubagentPlanUpdated,
							ThreadID: thread,
							TurnID:   turnID,
							Steps:    steps,
						},
					})
				}
			} else if hasStatus {
				var msg *string
				if envelope.Turn != nil && envelope.Turn.Error != nil && envelope.Turn.Error.Message != "" {
					m := envelope.Turn.Error.Message
					msg = &m
				}
				t.lastDirect = s.sequence
				t.hasState = true
				t.stateStatus = status
				t.stateMessage = copyStringPtr(msg)
				tid := turnID
				out = append(out, codexProjectedEvent{
					Path: s.path(root, thread),
					Kind: core.EventKind{
						Type:       core.EventSubagentStatusChanged,
						ThreadID:   thread,
						TurnIDOpt:  &tid,
						Status:     status,
						MessageOpt: msg,
					},
				})
			}
		}
	}

	if method == "thread/started" {
		parent := envelope.ParentThreadID
		if parent == "" && envelope.Thread != nil {
			parent = envelope.Thread.ParentThreadID
			if parent == "" && envelope.Thread.Source != nil {
				if envelope.Thread.Source.SubAgent != nil && envelope.Thread.Source.SubAgent.ThreadSpawn != nil {
					parent = envelope.Thread.Source.SubAgent.ThreadSpawn.ParentThreadID
				}
				if parent == "" && envelope.Thread.Source.SubagentLower != nil {
					parent = envelope.Thread.Source.SubagentLower.ParentThreadID
				}
			}
		}
		if parent != "" {
			s.spawn(root, parent, thread, nil, nil, &out)
		}
	}

	if (method == "item/started" || method == "item/completed") && len(envelope.Item) > 0 {
		itemType, _ := core.StrOf(envelope.Item, "type")
		if itemType == "subAgentActivity" {
			kindStr, _ := core.StrOf(envelope.Item, "kind")
			childID, _ := core.StrOf(envelope.Item, "agentThreadId")
			if kindStr == "started" && childID != "" {
				var agentPath *string
				if ap, ok := core.StrOf(envelope.Item, "agentPath"); ok && ap != "" {
					agentPath = &ap
				}
				s.spawn(root, thread, childID, nil, agentPath, &out)
			}
		}
		if itemType == "collabAgentToolCall" {
			var call codexSubagentCall
			if json.Unmarshal(envelope.Item, &call) == nil && call.ID != "" && call.Tool != "" {
				s.collaboration(root, thread, &call, method == "item/completed", &out)
			}
		}
	}
	return out, true
}

func isValidSubagentStatus(st core.SubagentStatus) bool {
	switch st {
	case core.SubagentPendingInit, core.SubagentRunning, core.SubagentInterrupted, core.SubagentCompleted, core.SubagentErrored, core.SubagentShutdown, core.SubagentNotFound:
		return true
	default:
		return false
	}
}

func (s *codexSubagents) collaboration(root, thread string, call *codexSubagentCall, completed bool, out *[]codexProjectedEvent) {
	sender := call.SenderThreadID
	if sender == "" {
		sender = thread
	}
	ck := codexCallKey{sender: sender, id: call.ID}
	seen, ok := s.calls[ck]
	if !ok {
		seen = &codexSeenCall{}
		s.calls[ck] = seen
	}
	if seen.ended || (!completed && seen.hasStarted) {
		return
	}
	if completed {
		seen.ended = true
	} else {
		seen.startedSeq = s.sequence
		seen.hasStarted = true
	}
	bound := seen.startedSeq
	var prompt *string
	if completed {
		if call.Prompt != nil {
			prompt = copyStringPtr(call.Prompt)
		} else {
			prompt = seen.prompt
			seen.prompt = nil
		}
	} else {
		seen.prompt = copyStringPtr(call.Prompt)
		prompt = copyStringPtr(call.Prompt)
	}

	if call.Tool == "spawnAgent" && call.Status != "failed" && call.Status != "interrupted" {
		for _, child := range call.ReceiverThreadIDs {
			s.spawn(root, sender, child, prompt, nil, out)
		}
	}
	if call.Tool == "wait" {
		targets := append([]string{}, call.ReceiverThreadIDs...)
		*out = append(*out, codexProjectedEvent{
			Path: s.path(root, sender),
			Kind: core.EventKind{
				Type:     core.EventSubagentWait,
				ThreadID: sender,
				CallID:   call.ID,
				Targets:  targets,
				Waiting:  !completed,
			},
		})
	}
	ids := make([]string, 0, len(call.AgentsStates))
	for id := range call.AgentsStates {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if id == root || id == "" {
			continue
		}
		var snap codexSubagentSnapshotWire
		if json.Unmarshal(call.AgentsStates[id], &snap) != nil || !isValidSubagentStatus(snap.Status) {
			continue
		}
		t := s.threadEntry(id)
		if t.lastDirect > bound || t.lastSnapshot > bound {
			continue
		}
		wasTerminal := t.hasState && t.stateStatus != core.SubagentRunning && t.stateStatus != core.SubagentPendingInit
		restarting := call.Tool == "resumeAgent" || call.Tool == "followupTask" || call.Tool == "sendInput"
		if t.ended && !restarting &&
			(snap.Status == core.SubagentErrored || snap.Status == core.SubagentCompleted || snap.Status == core.SubagentInterrupted) &&
			t.hasState && t.stateStatus != snap.Status {
			continue
		}
		if wasTerminal && (snap.Status == core.SubagentRunning || snap.Status == core.SubagentPendingInit) && !restarting {
			continue
		}
		t.lastSnapshot = bound
		if t.hasState && t.stateStatus == snap.Status && (snap.Message == nil || equalStrPtr(t.stateMessage, snap.Message)) {
			continue
		}
		t.hasState = true
		t.stateStatus = snap.Status
		t.stateMessage = copyStringPtr(snap.Message)
		*out = append(*out, codexProjectedEvent{
			Path: s.path(root, id),
			Kind: core.EventKind{
				Type:       core.EventSubagentStatusChanged,
				ThreadID:   id,
				TurnIDOpt:  nil,
				Status:     snap.Status,
				MessageOpt: copyStringPtr(snap.Message),
			},
		})
	}
}

func copyStringPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := *s
	return &v
}

func equalStrPtr(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
