package featureflags

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// Store persists evaluated and manually overridden feature flag values keyed by (name, scope).
type Store interface {
	Get(ctx context.Context, name, scope string) (raw json.RawMessage, ok bool, err error)
	// SetIfAbsent atomically stores raw only when (name, scope) has no value yet,
	// returning the winning stored value so concurrent first checks agree.
	SetIfAbsent(ctx context.Context, name, scope string, raw json.RawMessage) (stored json.RawMessage, err error)
	Set(ctx context.Context, name, scope string, raw json.RawMessage) error
	Delete(ctx context.Context, name, scope string) error
	Purge(ctx context.Context, names []string) error
	PurgeExcept(ctx context.Context, keepNames []string) error
}

// MemoryStore is a concurrency-safe in-memory Store ideal for tests and ephemeral runs.
type MemoryStore struct {
	mu   sync.RWMutex
	data map[string]map[string]json.RawMessage
}

// NewMemoryStore creates an empty in-memory Store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		data: make(map[string]map[string]json.RawMessage),
	}
}

func cloneRaw(b json.RawMessage) json.RawMessage {
	if b == nil {
		return nil
	}
	return bytes.Clone(b)
}

// Get retrieves the stored JSON value for (name, scope).
func (m *MemoryStore) Get(_ context.Context, name, scope string) (json.RawMessage, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	scopes := m.data[name]
	if scopes == nil {
		return nil, false, nil
	}
	raw, ok := scopes[scope]
	if !ok {
		return nil, false, nil
	}
	return cloneRaw(raw), true, nil
}

// SetIfAbsent stores raw only if (name, scope) is unset and returns the stored value.
func (m *MemoryStore) SetIfAbsent(_ context.Context, name, scope string, raw json.RawMessage) (json.RawMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if scopes := m.data[name]; scopes != nil {
		if existing, ok := scopes[scope]; ok {
			return cloneRaw(existing), nil
		}
	} else {
		m.data[name] = make(map[string]json.RawMessage)
	}
	cp := cloneRaw(raw)
	m.data[name][scope] = cp
	return cloneRaw(cp), nil
}

// Set overwrites the stored JSON value for (name, scope).
func (m *MemoryStore) Set(_ context.Context, name, scope string, raw json.RawMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data[name] == nil {
		m.data[name] = make(map[string]json.RawMessage)
	}
	m.data[name][scope] = cloneRaw(raw)
	return nil
}

// Delete removes the stored value for (name, scope).
func (m *MemoryStore) Delete(_ context.Context, name, scope string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	scopes := m.data[name]
	if scopes == nil {
		return nil
	}
	delete(scopes, scope)
	if len(scopes) == 0 {
		delete(m.data, name)
	}
	return nil
}

// Purge deletes all stored scopes for the listed flag names (or all flags when names is empty).
func (m *MemoryStore) Purge(_ context.Context, names []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(names) == 0 {
		clear(m.data)
		return nil
	}
	for _, n := range names {
		delete(m.data, n)
	}
	return nil
}

// PurgeExcept deletes all stored flags whose names are not in keepNames.
func (m *MemoryStore) PurgeExcept(_ context.Context, keepNames []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for name := range m.data {
		if !slices.Contains(keepNames, name) {
			delete(m.data, name)
		}
	}
	return nil
}

// JSONFileStore persists flags in a single human-readable, atomically written JSON file:
//
//	{
//	  "new_editor": { "__global__": true },
//	  "button_color": { "user:self": "seafoam-green" }
//	}
type JSONFileStore struct {
	mu   sync.RWMutex
	path string
	data map[string]map[string]json.RawMessage
}

// OpenJSONFileStore loads an existing JSON flag file (or starts empty if missing).
func OpenJSONFileStore(path string) (*JSONFileStore, error) {
	if path == "" {
		return nil, errors.New("featureflags: json file path is required")
	}
	s := &JSONFileStore{
		path: path,
		data: make(map[string]map[string]json.RawMessage),
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, fmt.Errorf("featureflags: read %s: %w", path, err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return s, nil
	}
	var loaded map[string]map[string]json.RawMessage
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return nil, fmt.Errorf("featureflags: parse %s: %w", path, err)
	}
	if loaded != nil {
		s.data = loaded
	}
	return s, nil
}

// Path returns the backing JSON file path.
func (s *JSONFileStore) Path() string { return s.path }

func (s *JSONFileStore) saveLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("featureflags: mkdir %s: %w", dir, err)
	}
	encoded, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return fmt.Errorf("featureflags: marshal %s: %w", s.path, err)
	}
	encoded = append(encoded, '\n')

	tmp, err := os.CreateTemp(dir, ".feature-flags-*.tmp")
	if err != nil {
		return fmt.Errorf("featureflags: create temp in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("featureflags: rename %s: %w", s.path, err)
	}
	cleanup = false
	return nil
}

// Get retrieves the stored JSON value for (name, scope).
func (s *JSONFileStore) Get(_ context.Context, name, scope string) (json.RawMessage, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	scopes := s.data[name]
	if scopes == nil {
		return nil, false, nil
	}
	raw, ok := scopes[scope]
	if !ok {
		return nil, false, nil
	}
	return cloneRaw(raw), true, nil
}

// SetIfAbsent atomically persists raw only when (name, scope) has no stored value yet.
func (s *JSONFileStore) SetIfAbsent(_ context.Context, name, scope string, raw json.RawMessage) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if scopes := s.data[name]; scopes != nil {
		if existing, ok := scopes[scope]; ok {
			return cloneRaw(existing), nil
		}
	} else {
		s.data[name] = make(map[string]json.RawMessage)
	}
	cp := cloneRaw(raw)
	s.data[name][scope] = cp
	if err := s.saveLocked(); err != nil {
		delete(s.data[name], scope)
		if len(s.data[name]) == 0 {
			delete(s.data, name)
		}
		return nil, err
	}
	return cloneRaw(cp), nil
}

// Set persists raw for (name, scope) and flushes atomically to disk.
func (s *JSONFileStore) Set(_ context.Context, name, scope string, raw json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data[name] == nil {
		s.data[name] = make(map[string]json.RawMessage)
	}
	prev, hadPrev := s.data[name][scope]
	s.data[name][scope] = cloneRaw(raw)
	if err := s.saveLocked(); err != nil {
		if hadPrev {
			s.data[name][scope] = prev
		} else {
			delete(s.data[name], scope)
			if len(s.data[name]) == 0 {
				delete(s.data, name)
			}
		}
		return err
	}
	return nil
}

// Delete removes (name, scope) and flushes atomically to disk.
func (s *JSONFileStore) Delete(_ context.Context, name, scope string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	scopes := s.data[name]
	if scopes == nil {
		return nil
	}
	prev, ok := scopes[scope]
	if !ok {
		return nil
	}
	delete(scopes, scope)
	if len(scopes) == 0 {
		delete(s.data, name)
	}
	if err := s.saveLocked(); err != nil {
		if s.data[name] == nil {
			s.data[name] = make(map[string]json.RawMessage)
		}
		s.data[name][scope] = prev
		return err
	}
	return nil
}

// Purge deletes all stored scopes for names (or all flags when names is empty).
func (s *JSONFileStore) Purge(_ context.Context, names []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	if len(names) == 0 {
		if len(s.data) > 0 {
			clear(s.data)
			changed = true
		}
	} else {
		for _, n := range names {
			if _, ok := s.data[n]; ok {
				delete(s.data, n)
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	return s.saveLocked()
}

// PurgeExcept removes stored flags that are not listed in keepNames.
func (s *JSONFileStore) PurgeExcept(_ context.Context, keepNames []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for name := range s.data {
		if !slices.Contains(keepNames, name) {
			delete(s.data, name)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return s.saveLocked()
}
