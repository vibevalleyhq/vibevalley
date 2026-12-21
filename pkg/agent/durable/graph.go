package durable

import (
	"context"
	"sort"
)

// TaskGraphNode is a flattened execution-graph projection node for a durable task.
type TaskGraphNode struct {
	ID                 string     `json:"id"`
	ConversationID     string     `json:"conversationId"`
	OwnerTaskID        string     `json:"ownerTaskId"`
	Kind               string     `json:"kind"`
	Phase              string     `json:"phase"`
	Status             TaskStatus `json:"status"`
	TerminalReason     string     `json:"terminalReason"`
	RestartCount       uint32     `json:"restartCount"`
	Aborted            bool       `json:"aborted"`
	Background         bool       `json:"background"`
	OwnedConversations []string   `json:"ownedConversations"`
	Children           []string   `json:"children"`
	CreatedAtMS        int64      `json:"createdAtMs"`
	UpdatedAtMS        int64      `json:"updatedAtMs"`
}

// TaskGraph is a snapshot of tasks, child tasks, and owned subagent conversations.
type TaskGraph struct {
	RootConversationID *string         `json:"rootConversationId"`
	Nodes              []TaskGraphNode `json:"nodes"`
}

// TaskGraph collects the execution graph of tasks, child tasks, and owned subagent conversations.
// Passing an empty rootConversationID collects across all conversations and active tasks.
func (s *Store) TaskGraph(ctx context.Context, rootConversationID string) (TaskGraph, error) {
	var graph TaskGraph
	err := s.Read(ctx, func(r *Read) error {
		g, err := buildTaskGraph(r, rootConversationID)
		if err != nil {
			return err
		}
		graph = g
		return nil
	})
	return graph, err
}

func buildTaskGraph(r *Read, rootConversationID string) (TaskGraph, error) {
	tasksByID := make(map[string]Task)
	var queue []string
	seenConvs := make(map[string]struct{})

	if rootConversationID != "" {
		if _, err := r.Conversation(rootConversationID); err == nil {
			seenConvs[rootConversationID] = struct{}{}
		}
		rootTasks, err := r.TasksByConversation(rootConversationID)
		if err != nil {
			return TaskGraph{}, err
		}
		for _, t := range rootTasks {
			if _, exists := tasksByID[t.ID]; !exists {
				tasksByID[t.ID] = t
				queue = append(queue, t.ID)
			}
		}
		for len(queue) > 0 {
			taskID := queue[0]
			queue = queue[1:]

			children, err := r.Children(taskID)
			if err != nil {
				return TaskGraph{}, err
			}
			for _, child := range children {
				if _, exists := tasksByID[child.ID]; !exists {
					tasksByID[child.ID] = child
					queue = append(queue, child.ID)
				}
			}

			ownedConvs, err := r.ConversationsByOwnerTask(taskID)
			if err != nil {
				return TaskGraph{}, err
			}
			for _, conv := range ownedConvs {
				if _, seen := seenConvs[conv.ID]; seen {
					continue
				}
				seenConvs[conv.ID] = struct{}{}
				convTasks, err := r.TasksByConversation(conv.ID)
				if err != nil {
					return TaskGraph{}, err
				}
				for _, t := range convTasks {
					if _, exists := tasksByID[t.ID]; !exists {
						tasksByID[t.ID] = t
						queue = append(queue, t.ID)
					}
				}
			}
		}
	} else {
		convs, err := r.Conversations()
		if err != nil {
			return TaskGraph{}, err
		}
		for _, conv := range convs {
			if _, seen := seenConvs[conv.ID]; seen {
				continue
			}
			seenConvs[conv.ID] = struct{}{}
			convTasks, err := r.TasksByConversation(conv.ID)
			if err != nil {
				return TaskGraph{}, err
			}
			for _, t := range convTasks {
				tasksByID[t.ID] = t
			}
		}
		active, err := r.ActiveTasks()
		if err != nil {
			return TaskGraph{}, err
		}
		for _, t := range active {
			tasksByID[t.ID] = t
		}
	}

	nodes := make([]TaskGraphNode, 0, len(tasksByID))
	for _, task := range tasksByID {
		ownedConvs, err := r.ConversationsByOwnerTask(task.ID)
		if err != nil {
			return TaskGraph{}, err
		}
		ownedIDs := make([]string, len(ownedConvs))
		for i, c := range ownedConvs {
			ownedIDs[i] = c.ID
		}
		children, err := r.Children(task.ID)
		if err != nil {
			return TaskGraph{}, err
		}
		childIDs := make([]string, len(children))
		for i, c := range children {
			childIDs[i] = c.ID
		}
		aborted := task.TerminalReason == "aborted" || task.TerminalReason == "restart_limit"
		background := task.OwnerTaskID != ""
		nodes = append(nodes, TaskGraphNode{
			ID:                 task.ID,
			ConversationID:     task.ConversationID,
			OwnerTaskID:        task.OwnerTaskID,
			Kind:               task.Kind,
			Phase:              task.PhaseName,
			Status:             task.Status,
			TerminalReason:     task.TerminalReason,
			RestartCount:       task.RestartCount,
			Aborted:            aborted,
			Background:         background,
			OwnedConversations: ownedIDs,
			Children:           childIDs,
			CreatedAtMS:        task.CreatedAtMS,
			UpdatedAtMS:        task.UpdatedAtMS,
		})
	}

	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].CreatedAtMS != nodes[j].CreatedAtMS {
			return nodes[i].CreatedAtMS < nodes[j].CreatedAtMS
		}
		return nodes[i].ID < nodes[j].ID
	})

	var rootPtr *string
	if rootConversationID != "" {
		v := rootConversationID
		rootPtr = &v
	}
	return TaskGraph{
		RootConversationID: rootPtr,
		Nodes:              nodes,
	}, nil
}
