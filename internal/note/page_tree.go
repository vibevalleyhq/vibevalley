package note

import (
	"fmt"
	"sort"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// PageTreeNode is the minimal tree-topology projection for a note in the PageTree.
type PageTreeNode struct {
	ID        protocol.NoteId
	ParentID  *protocol.NoteId
	SortOrder int64
	InTree    *bool
}

// PageTreeDeletePlan describes child promotions required when deleting a parent note.
type PageTreeDeletePlan struct {
	DeletedNoteID   protocol.NoteId
	NewChildParent  *protocol.NoteId
	PromotedChildID []protocol.NoteId
}

// ValidatePageTreeMove verifies that moving noteID under newParentID will not create a
// self-parenting or ancestor cycle and that newParentID exists (if non-nil).
func ValidatePageTreeMove(
	nodes map[protocol.NoteId]PageTreeNode,
	noteID protocol.NoteId,
	newParentID *protocol.NoteId,
) error {
	if _, ok := nodes[noteID]; !ok {
		return noteNotFoundErr(fmt.Sprintf("note %q not found", noteID))
	}
	if newParentID == nil || *newParentID == "" {
		return nil
	}
	target := *newParentID
	if target == noteID {
		return noteRefusedErr("note cannot be its own parent")
	}
	if _, ok := nodes[target]; !ok {
		return noteNotFoundErr(fmt.Sprintf("parent note %q not found", target))
	}

	// Walk ancestors from target up to root; if we hit noteID (or any loop), refuse.
	visited := make(map[protocol.NoteId]struct{}, 8)
	cur := target
	for {
		if cur == noteID {
			return noteRefusedErr(fmt.Sprintf("moving note %q under %q would create a cycle", noteID, target))
		}
		if _, seen := visited[cur]; seen {
			return noteRefusedErr("existing cycle detected in page tree")
		}
		visited[cur] = struct{}{}
		node, ok := nodes[cur]
		if !ok || node.ParentID == nil || *node.ParentID == "" {
			return nil
		}
		cur = *node.ParentID
	}
}

// PlanPageTreeDelete computes child promotion updates so deleting noteID never orphans its
// direct children: children are promoted to noteID's parent (or root if noteID is top-level).
func PlanPageTreeDelete(
	nodes map[protocol.NoteId]PageTreeNode,
	noteID protocol.NoteId,
) (PageTreeDeletePlan, error) {
	node, ok := nodes[noteID]
	if !ok {
		return PageTreeDeletePlan{}, noteNotFoundErr(fmt.Sprintf("note %q not found", noteID))
	}

	var promoted []protocol.NoteId
	for id, candidate := range nodes {
		if id == noteID {
			continue
		}
		if candidate.ParentID != nil && *candidate.ParentID == noteID {
			promoted = append(promoted, id)
		}
	}
	sort.Slice(promoted, func(i, j int) bool {
		a, b := nodes[promoted[i]], nodes[promoted[j]]
		if a.SortOrder != b.SortOrder {
			return a.SortOrder < b.SortOrder
		}
		return a.ID < b.ID
	})

	var newParent *protocol.NoteId
	if node.ParentID != nil && *node.ParentID != "" && *node.ParentID != noteID {
		p := *node.ParentID
		newParent = &p
	}
	return PageTreeDeletePlan{
		DeletedNoteID:   noteID,
		NewChildParent:  newParent,
		PromotedChildID: promoted,
	}, nil
}
