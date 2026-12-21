package workspace

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/pkg/core"
)

var (
	_ = fmt.Sprintf
	_ = filepath.Clean
	_ = slices.Clone[[]int]
	_ = strings.TrimSpace
	_ = time.Millisecond
)

// MemStore is an in-memory Persistence implementation for unit tests.
type MemStore struct {
	mu        sync.Mutex
	nextID    ProjectID
	projects  map[ProjectID]Project
	layouts   map[ProjectID]json.RawMessage
	terminals map[ProjectID][]SavedTerminal
	settings  map[string]json.RawMessage
}

// NewMemStore returns a fresh in-memory Persistence store.
func NewMemStore() *MemStore {
	return &MemStore{
		nextID:    1,
		projects:  make(map[ProjectID]Project),
		layouts:   make(map[ProjectID]json.RawMessage),
		terminals: make(map[ProjectID][]SavedTerminal),
		settings:  make(map[string]json.RawMessage),
	}
}

func (m *MemStore) Projects(_ context.Context) ([]Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Project, 0, len(m.projects))
	for _, p := range m.projects {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Project) int {
		if a.Position != b.Position {
			return int(a.Position - b.Position)
		}
		return int(a.ID - b.ID)
	})
	return out, nil
}

func (m *MemStore) AddProject(_ context.Context, rawPath string) (Project, error) {
	norm := normalizeProjectPath(rawPath)
	m.mu.Lock()
	defer m.mu.Unlock()
	var maxPos int64 = -1
	for _, p := range m.projects {
		if p.Path == norm {
			return p, nil
		}
		if p.Position > maxPos {
			maxPos = p.Position
		}
	}
	p := Project{
		ID:           m.nextID,
		Path:         norm,
		Name:         displayProjectName(norm),
		Position:     maxPos + 1,
		LastOpenedMS: core.DefaultClock().NowMS(),
	}
	m.nextID++
	m.projects[p.ID] = p
	return p, nil
}

func (m *MemStore) RemoveProject(_ context.Context, id ProjectID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.projects[id]; !ok {
		return ErrNotFound
	}
	delete(m.projects, id)
	delete(m.layouts, id)
	delete(m.terminals, id)
	return nil
}

func (m *MemStore) RenameProject(_ context.Context, id ProjectID, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.projects[id]
	if !ok {
		return ErrNotFound
	}
	p.Name = name
	m.projects[id] = p
	return nil
}

func (m *MemStore) RelocateProject(_ context.Context, id ProjectID, path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.projects[id]
	if !ok {
		return ErrNotFound
	}
	p.Path = normalizeProjectPath(path)
	m.projects[id] = p
	return nil
}

func (m *MemStore) ReorderProjects(_ context.Context, idsInOrder []ProjectID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	pos := int64(0)
	seen := make(map[ProjectID]bool)
	for _, id := range idsInOrder {
		if p, ok := m.projects[id]; ok && !seen[id] {
			p.Position = pos
			m.projects[id] = p
			seen[id] = true
			pos++
		}
	}
	for id, p := range m.projects {
		if !seen[id] {
			p.Position = pos
			m.projects[id] = p
			pos++
		}
	}
	return nil
}

func (m *MemStore) TouchProject(_ context.Context, id ProjectID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.projects[id]
	if !ok {
		return ErrNotFound
	}
	p.LastOpenedMS = core.DefaultClock().NowMS()
	m.projects[id] = p
	return nil
}

func (m *MemStore) Layout(_ context.Context, id ProjectID) (json.RawMessage, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, ok := m.layouts[id]
	return slices.Clone(raw), ok, nil
}

func (m *MemStore) SetLayout(_ context.Context, id ProjectID, layout json.RawMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.projects[id]; !ok {
		return ErrNotFound
	}
	m.layouts[id] = slices.Clone(layout)
	return nil
}

func (m *MemStore) Terminals(_ context.Context, id ProjectID) ([]SavedTerminal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.terminals[id]), nil
}

func (m *MemStore) SetTerminals(_ context.Context, id ProjectID, terms []SavedTerminal) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.projects[id]; !ok {
		return ErrNotFound
	}
	copied := make([]SavedTerminal, len(terms))
	for i, t := range terms {
		t.ProjectID = id
		t.Scrollback = boundScrollback(t.Scrollback)
		copied[i] = t
	}
	m.terminals[id] = copied
	return nil
}

func (m *MemStore) Setting(_ context.Context, key string) (json.RawMessage, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, ok := m.settings[key]
	return slices.Clone(raw), ok, nil
}

func (m *MemStore) SetSetting(_ context.Context, key string, value json.RawMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	trimmed := bytes.TrimSpace(value)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		delete(m.settings, key)
		return nil
	}
	m.settings[key] = slices.Clone(trimmed)
	return nil
}
