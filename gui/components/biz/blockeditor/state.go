package blockeditor

import (
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// BlockItem is a pure, UI-agnostic document block model for L1 state tests.
type BlockItem struct {
	ID        string
	Kind      protocol.BlockKindType
	Text      string
	Checked   bool
	Collapsed bool
}

// SlashCommand describes one insertable block command in the block editor slash menu.
type SlashCommand struct {
	ID    string
	Label string
	Kind  protocol.BlockKindType
}

// EditorState holds pure block-list editing state decoupled from Notes RPC and CRDT IO.
type EditorState struct {
	Blocks        []BlockItem
	ActiveBlockID string
	SlashMenuOpen bool
	SlashQuery    string
}

// InsertAfter inserts item immediately after afterID (or appends if afterID is empty/missing).
func (e *EditorState) InsertAfter(afterID string, item BlockItem) {
	if afterID != "" {
		for i := range e.Blocks {
			if e.Blocks[i].ID == afterID {
				next := make([]BlockItem, 0, len(e.Blocks)+1)
				next = append(next, e.Blocks[:i+1]...)
				next = append(next, item)
				next = append(next, e.Blocks[i+1:]...)
				e.Blocks = next
				e.ActiveBlockID = item.ID
				return
			}
		}
	}
	e.Blocks = append(e.Blocks, item)
	e.ActiveBlockID = item.ID
}

// Delete removes blockID from Blocks.
func (e *EditorState) Delete(blockID string) bool {
	for i := range e.Blocks {
		if e.Blocks[i].ID == blockID {
			e.Blocks = append(e.Blocks[:i], e.Blocks[i+1:]...)
			if e.ActiveBlockID == blockID {
				if i > 0 {
					e.ActiveBlockID = e.Blocks[i-1].ID
				} else if len(e.Blocks) > 0 {
					e.ActiveBlockID = e.Blocks[0].ID
				} else {
					e.ActiveBlockID = ""
				}
			}
			return true
		}
	}
	return false
}

// Move shifts blockID up (delta < 0) or down (delta > 0) by one position.
func (e *EditorState) Move(blockID string, delta int) bool {
	if delta == 0 {
		return false
	}
	for i := range e.Blocks {
		if e.Blocks[i].ID == blockID {
			target := i + delta
			if target < 0 || target >= len(e.Blocks) {
				return false
			}
			e.Blocks[i], e.Blocks[target] = e.Blocks[target], e.Blocks[i]
			return true
		}
	}
	return false
}

// UpdateText updates the text of blockID.
func (e *EditorState) UpdateText(blockID, text string) bool {
	for i := range e.Blocks {
		if e.Blocks[i].ID == blockID {
			e.Blocks[i].Text = text
			return true
		}
	}
	return false
}

// FilterSlashCommands filters commands case-insensitively by ID or Label.
func FilterSlashCommands(items []SlashCommand, query string) []SlashCommand {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return items
	}
	out := make([]SlashCommand, 0, len(items))
	for _, it := range items {
		if strings.Contains(strings.ToLower(it.ID), q) || strings.Contains(strings.ToLower(it.Label), q) {
			out = append(out, it)
		}
	}
	return out
}
