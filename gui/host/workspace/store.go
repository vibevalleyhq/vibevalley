package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"vibevalley.dev/vibevalley/internal/env"
	clientstore "vibevalley.dev/vibevalley/internal/store/client"
)

func boundScrollback(raw string) string {
	return clientstore.BoundScrollback(raw)
}

func normalizeProjectPath(path string) string {
	return clientstore.NormalizeProjectPath(path)
}

func displayProjectName(path string) string {
	return clientstore.DisplayProjectName(path)
}

func projectFromRow(r clientstore.ProjectRow) Project {
	return Project{
		ID:           ProjectID(r.ID),
		Path:         r.Path,
		Name:         r.Name,
		Position:     r.Position,
		LastOpenedMS: r.LastOpenedMS,
	}
}

func mapErr(err error) error {
	if errors.Is(err, clientstore.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

func openDefaultStore(ctx context.Context) (*Store, error) {
	dbPath := filepath.Join(env.Home(), "shell", "state.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}
	return openStore(ctx, dbPath)
}

func openStore(ctx context.Context, path string) (*Store, error) {
	inner, err := clientstore.OpenWorkspaceStore(ctx, path)
	if err != nil {
		return nil, err
	}
	return &Store{inner: inner}, nil
}

func openInMemoryStore(ctx context.Context) (*Store, error) {
	inner, err := clientstore.OpenInMemoryWorkspaceStore(ctx)
	if err != nil {
		return nil, err
	}
	return &Store{inner: inner}, nil
}

func defaultStorePathFor(homeDirName string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	return filepath.Join(home, homeDirName, "shell", "state.db")
}

// Close optimizes and closes the underlying SQLite pool.
func (s *Store) Close() error {
	return s.inner.Close()
}

func (s *Store) Projects(ctx context.Context) ([]Project, error) {
	rows, err := s.inner.Projects(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]Project, len(rows))
	for i, r := range rows {
		out[i] = projectFromRow(r)
	}
	return out, nil
}

func (s *Store) Project(ctx context.Context, id ProjectID) (Project, error) {
	r, err := s.inner.Project(ctx, int64(id))
	if err != nil {
		return Project{}, mapErr(err)
	}
	return projectFromRow(r), nil
}

func (s *Store) AddProject(ctx context.Context, rawPath string) (Project, error) {
	r, err := s.inner.AddProject(ctx, rawPath)
	if err != nil {
		return Project{}, mapErr(err)
	}
	return projectFromRow(r), nil
}

func (s *Store) RemoveProject(ctx context.Context, id ProjectID) error {
	return mapErr(s.inner.RemoveProject(ctx, int64(id)))
}

func (s *Store) RenameProject(ctx context.Context, id ProjectID, name string) error {
	return mapErr(s.inner.RenameProject(ctx, int64(id), name))
}

func (s *Store) RelocateProject(ctx context.Context, id ProjectID, path string) error {
	return mapErr(s.inner.RelocateProject(ctx, int64(id), path))
}

func (s *Store) ReorderProjects(ctx context.Context, idsInOrder []ProjectID) error {
	ids := make([]int64, len(idsInOrder))
	for i, id := range idsInOrder {
		ids[i] = int64(id)
	}
	return mapErr(s.inner.ReorderProjects(ctx, ids))
}

func (s *Store) TouchProject(ctx context.Context, id ProjectID) error {
	return mapErr(s.inner.TouchProject(ctx, int64(id)))
}

func (s *Store) Layout(ctx context.Context, id ProjectID) (json.RawMessage, bool, error) {
	return s.inner.Layout(ctx, int64(id))
}

func (s *Store) SetLayout(ctx context.Context, id ProjectID, layout json.RawMessage) error {
	return mapErr(s.inner.SetLayout(ctx, int64(id), layout))
}

func (s *Store) Terminals(ctx context.Context, projectID ProjectID) ([]SavedTerminal, error) {
	rows, err := s.inner.Terminals(ctx, int64(projectID))
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]SavedTerminal, len(rows))
	for i, r := range rows {
		out[i] = SavedTerminal{
			ID:         r.ID,
			ProjectID:  ProjectID(r.ProjectID),
			CWD:        r.CWD,
			Title:      r.Title,
			Scrollback: r.Scrollback,
		}
	}
	return out, nil
}

func (s *Store) SetTerminals(ctx context.Context, id ProjectID, terms []SavedTerminal) error {
	rows := make([]clientstore.SavedTerminalRow, len(terms))
	for i, term := range terms {
		rows[i] = clientstore.SavedTerminalRow{
			ID:         term.ID,
			ProjectID:  int64(term.ProjectID),
			CWD:        term.CWD,
			Title:      term.Title,
			Scrollback: term.Scrollback,
		}
	}
	return mapErr(s.inner.SetTerminals(ctx, int64(id), rows))
}

func (s *Store) Setting(ctx context.Context, key string) (json.RawMessage, bool, error) {
	return s.inner.Setting(ctx, key)
}

// SetSetting upserts key -> value; setting value to JSON `null` (or empty) deletes the key.
func (s *Store) SetSetting(ctx context.Context, key string, value json.RawMessage) error {
	return s.inner.SetSetting(ctx, key, value)
}

func loadSetting[T any](ctx context.Context, store Persistence, key string) T {
	var zero T
	raw, ok, err := store.Setting(ctx, key)
	if err != nil || !ok {
		return zero
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		return zero
	}
	return out
}

func saveSetting[T any](ctx context.Context, store Persistence, key string, value T) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return store.SetSetting(ctx, key, raw)
}
