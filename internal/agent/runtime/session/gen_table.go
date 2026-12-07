package session

import "sync"

type genEntry[V any] struct {
	generation uint64
	value      V
}

// GenerationTable is a generation-stamped live session handle table.
// It allocates strictly monotonic generation numbers and mutates entries under
// the same mutex so concurrent go_live calls never let an older generation
// overwrite a newer one, and exiting pumps never evict a newer generation.
type GenerationTable[V any] struct {
	mu      sync.Mutex
	nextGen uint64
	entries map[string]genEntry[V]
}

// NewGenerationTable creates an empty GenerationTable.
func NewGenerationTable[V any]() *GenerationTable[V] {
	return &GenerationTable[V]{
		entries: make(map[string]genEntry[V]),
	}
}

// Install atomically allocates the next strictly monotonic generation and
// installs value for id, returning (generation, previousValue, hadPrevious).
func (t *GenerationTable[V]) Install(id string, value V) (uint64, V, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.nextGen++
	gen := t.nextGen
	prev, ok := t.entries[id]
	t.entries[id] = genEntry[V]{generation: gen, value: value}
	if ok {
		return gen, prev.value, true
	}
	var zero V
	return gen, zero, false
}

// Contains reports whether id currently has any live entry.
func (t *GenerationTable[V]) Contains(id string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	_, ok := t.entries[id]
	return ok
}

// IsCurrent reports whether id is currently installed at generation.
func (t *GenerationTable[V]) IsCurrent(id string, generation uint64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.entries[id]
	return ok && e.generation == generation
}

// Get returns the current handle for id regardless of generation.
func (t *GenerationTable[V]) Get(id string) (V, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.entries[id]
	if !ok {
		var zero V
		return zero, false
	}
	return e.value, true
}

// GetIfCurrent returns the handle for id only if generation is still current.
func (t *GenerationTable[V]) GetIfCurrent(id string, generation uint64) (V, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.entries[id]
	if !ok || e.generation != generation {
		var zero V
		return zero, false
	}
	return e.value, true
}

// RemoveIfCurrent removes and returns the handle for id only if generation is still current.
func (t *GenerationTable[V]) RemoveIfCurrent(id string, generation uint64) (V, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.entries[id]
	if !ok || e.generation != generation {
		var zero V
		return zero, false
	}
	delete(t.entries, id)
	return e.value, true
}

// RemoveAny unconditionally removes and returns the current handle for id.
func (t *GenerationTable[V]) RemoveAny(id string) (V, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.entries[id]
	if !ok {
		var zero V
		return zero, false
	}
	delete(t.entries, id)
	return e.value, true
}

// DrainAll removes and returns every live handle in the table.
func (t *GenerationTable[V]) DrainAll() []V {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]V, 0, len(t.entries))
	for id, e := range t.entries {
		out = append(out, e.value)
		delete(t.entries, id)
	}
	return out
}
