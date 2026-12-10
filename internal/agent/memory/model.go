package memory

import "vibevalley.dev/vibevalley/internal/protocol"

// NewMemory is the insert payload for a persisted agent memory entry.
type NewMemory struct {
	ID         string
	Agent      string
	Kind       protocol.MemoryKind
	Scope      string
	Title      *string
	Body       string
	Repo       *string
	Session    *string
	Author     protocol.ActorKind
	Importance int64
	CreatedAt  int64
}
