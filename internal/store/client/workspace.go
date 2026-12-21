package clientstore

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"unicode/utf8"

	sqliteclientdb "vibevalley.dev/vibevalley/internal/store/sqlite/client"
	sqliteclientgen "vibevalley.dev/vibevalley/internal/store/sqlite/client/generated"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/db"
)

const (
	// SchemaVersion is the SQLite PRAGMA user_version for client state.db.
	SchemaVersion int64 = sqliteclientdb.SchemaVersion
	// MaxTerminalScrollbackBytes caps persisted terminal scrollback per row (512 KiB tail).
	MaxTerminalScrollbackBytes = 512 * 1024
)

// ErrNotFound is returned when a workspace record does not exist in state.db.
var ErrNotFound = errors.New("workspace record not found")

// ProjectRow represents one row in the `projects` table of state.db.
type ProjectRow struct {
	ID           int64
	Path         string
	Name         string
	Position     int64
	LastOpenedMS int64
}

// SavedTerminalRow represents one row in the `terminals` table of state.db.
type SavedTerminalRow struct {
	ID         string
	ProjectID  int64
	CWD        string
	Title      *string
	Scrollback string
}

// BoundScrollback truncates terminal scrollback to at most MaxTerminalScrollbackBytes on a UTF-8 rune boundary.
func BoundScrollback(raw string) string {
	if len(raw) <= MaxTerminalScrollbackBytes {
		return raw
	}
	start := len(raw) - MaxTerminalScrollbackBytes
	for start < len(raw) && !utf8.RuneStart(raw[start]) {
		start++
	}
	return raw[start:]
}

// NormalizeProjectPath returns a cleaned workspace path.
func NormalizeProjectPath(path string) string {
	cleaned := filepath.Clean(path)
	if cleaned == "" {
		return path
	}
	return cleaned
}

// DisplayProjectName returns the display basename for a normalized project path.
func DisplayProjectName(path string) string {
	base := filepath.Base(path)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return path
	}
	return base
}

// WorkspaceStore is the SQLite client persistence store for desktop `state.db`.
type WorkspaceStore struct {
	pool  *db.SqlPool
	clock core.Clock
}

// OpenWorkspaceStore opens (creating and migrating as needed) a client state.db at path.
func OpenWorkspaceStore(ctx context.Context, path string) (*WorkspaceStore, error) {
	pool, err := db.OpenSQLiteFile(ctx, path)
	if err != nil {
		return nil, err
	}
	s := &WorkspaceStore{pool: pool, clock: core.DefaultClock()}
	if err := s.migrate(ctx); err != nil {
		_ = pool.Close()
		return nil, err
	}
	return s, nil
}

// OpenInMemoryWorkspaceStore opens an in-memory SQLite client state.db (for tests).
func OpenInMemoryWorkspaceStore(ctx context.Context) (*WorkspaceStore, error) {
	pool, err := db.OpenSQLiteInMemory(ctx)
	if err != nil {
		return nil, err
	}
	s := &WorkspaceStore{pool: pool, clock: core.DefaultClock()}
	if err := s.migrate(ctx); err != nil {
		_ = pool.Close()
		return nil, err
	}
	return s, nil
}

// Close optimizes and closes the underlying SQLite pool.
func (s *WorkspaceStore) Close() error {
	return s.pool.Close()
}

func (s *WorkspaceStore) migrate(ctx context.Context) error {
	tx, err := s.pool.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var current int64
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("read PRAGMA user_version: %w", err)
	}
	if current < 0 || current > SchemaVersion {
		return fmt.Errorf("unsupported workspace state.db schema version %d (supported 0..%d)", current, SchemaVersion)
	}
	if current < SchemaVersion {
		if err := tx.ExecScript(ctx, sqliteclientdb.WorkspaceV1DDL); err != nil {
			return fmt.Errorf("apply workspace V1 DDL: %w", err)
		}
	}
	_, err = tx.Commit()
	return err
}

func projectFromSQLite(r sqliteclientgen.Project) ProjectRow {
	return ProjectRow{
		ID:           r.ID,
		Path:         r.Path,
		Name:         r.Name,
		Position:     r.Position,
		LastOpenedMS: r.LastOpenedMs,
	}
}

func (s *WorkspaceStore) Projects(ctx context.Context) ([]ProjectRow, error) {
	rows, err := sqliteclientgen.New(s.pool.Reader()).ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]ProjectRow, len(rows))
	for i, r := range rows {
		out[i] = projectFromSQLite(r)
	}
	return out, nil
}

func (s *WorkspaceStore) Project(ctx context.Context, id int64) (ProjectRow, error) {
	r, err := sqliteclientgen.New(s.pool.Reader()).GetProject(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ProjectRow{}, ErrNotFound
	}
	if err != nil {
		return ProjectRow{}, err
	}
	return projectFromSQLite(r), nil
}

func (s *WorkspaceStore) AddProject(ctx context.Context, rawPath string) (ProjectRow, error) {
	norm := NormalizeProjectPath(rawPath)
	tx, err := s.pool.BeginWrite(ctx)
	if err != nil {
		return ProjectRow{}, err
	}
	defer func() { _ = tx.Rollback() }()

	q := sqliteclientgen.New(tx)
	existing, err := q.GetProjectByPath(ctx, norm)
	if err == nil {
		if _, err := tx.Commit(); err != nil {
			return ProjectRow{}, err
		}
		return projectFromSQLite(existing), nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return ProjectRow{}, err
	}

	maxPos, err := q.MaxProjectPosition(ctx)
	if err != nil {
		return ProjectRow{}, err
	}
	pos := maxPos + 1
	name := DisplayProjectName(norm)
	nowMS := s.clock.NowMS()
	res, err := q.InsertProject(ctx, sqliteclientgen.InsertProjectParams{
		Path:         norm,
		Name:         name,
		Position:     pos,
		LastOpenedMs: nowMS,
	})
	if err != nil {
		return ProjectRow{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return ProjectRow{}, err
	}
	if _, err := tx.Commit(); err != nil {
		return ProjectRow{}, err
	}
	return ProjectRow{
		ID:           id,
		Path:         norm,
		Name:         name,
		Position:     pos,
		LastOpenedMS: nowMS,
	}, nil
}

func (s *WorkspaceStore) RemoveProject(ctx context.Context, id int64) error {
	tx, err := s.pool.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	q := sqliteclientgen.New(tx)
	if err := q.DeleteLayoutsByProject(ctx, id); err != nil {
		return err
	}
	if err := q.DeleteTerminalsByProject(ctx, id); err != nil {
		return err
	}
	n, err := q.DeleteProject(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	_, err = tx.Commit()
	return err
}

func (s *WorkspaceStore) writeTx(ctx context.Context, fn func(q *sqliteclientgen.Queries) error) error {
	tx, err := s.pool.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(sqliteclientgen.New(tx)); err != nil {
		return err
	}
	_, err = tx.Commit()
	return err
}

func (s *WorkspaceStore) RenameProject(ctx context.Context, id int64, name string) error {
	return s.writeTx(ctx, func(q *sqliteclientgen.Queries) error {
		n, err := q.RenameProject(ctx, sqliteclientgen.RenameProjectParams{
			Name: name,
			ID:   id,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func (s *WorkspaceStore) RelocateProject(ctx context.Context, id int64, path string) error {
	norm := NormalizeProjectPath(path)
	return s.writeTx(ctx, func(q *sqliteclientgen.Queries) error {
		n, err := q.RelocateProject(ctx, sqliteclientgen.RelocateProjectParams{
			Path: norm,
			ID:   id,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func (s *WorkspaceStore) ReorderProjects(ctx context.Context, idsInOrder []int64) error {
	tx, err := s.pool.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	q := sqliteclientgen.New(tx)
	current, err := q.ListProjectIDsOrdered(ctx)
	if err != nil {
		return err
	}
	remaining := make(map[int64]struct{}, len(current))
	for _, id := range current {
		remaining[id] = struct{}{}
	}

	pos := int64(0)
	for _, list := range [][]int64{idsInOrder, current} {
		for _, id := range list {
			if _, ok := remaining[id]; !ok {
				continue
			}
			delete(remaining, id)
			if err := q.UpdateProjectPosition(ctx, sqliteclientgen.UpdateProjectPositionParams{
				Position: pos,
				ID:       id,
			}); err != nil {
				return err
			}
			pos++
		}
	}
	_, err = tx.Commit()
	return err
}

func (s *WorkspaceStore) TouchProject(ctx context.Context, id int64) error {
	return s.writeTx(ctx, func(q *sqliteclientgen.Queries) error {
		n, err := q.TouchProject(ctx, sqliteclientgen.TouchProjectParams{
			LastOpenedMs: s.clock.NowMS(),
			ID:           id,
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func requireProjectTx(ctx context.Context, q *sqliteclientgen.Queries, id int64) error {
	_, err := q.ProjectExists(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func (s *WorkspaceStore) Layout(ctx context.Context, id int64) (json.RawMessage, bool, error) {
	raw, err := sqliteclientgen.New(s.pool.Reader()).GetLayout(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return json.RawMessage(raw), true, nil
}

func (s *WorkspaceStore) SetLayout(ctx context.Context, id int64, layout json.RawMessage) error {
	tx, err := s.pool.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqliteclientgen.New(tx)
	if err := requireProjectTx(ctx, q, id); err != nil {
		return err
	}
	if err := q.UpsertLayout(ctx, sqliteclientgen.UpsertLayoutParams{
		ProjectID: id,
		Json:      string(layout),
	}); err != nil {
		return err
	}
	_, err = tx.Commit()
	return err
}

func (s *WorkspaceStore) Terminals(ctx context.Context, projectID int64) ([]SavedTerminalRow, error) {
	rows, err := sqliteclientgen.New(s.pool.Reader()).ListTerminals(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]SavedTerminalRow, len(rows))
	for i, r := range rows {
		var title *string
		if r.Title.Valid {
			v := r.Title.String
			title = &v
		}
		out[i] = SavedTerminalRow{
			ID:         r.ID,
			ProjectID:  r.ProjectID,
			CWD:        r.Cwd,
			Title:      title,
			Scrollback: r.Scrollback,
		}
	}
	return out, nil
}

func (s *WorkspaceStore) SetTerminals(ctx context.Context, id int64, terms []SavedTerminalRow) error {
	tx, err := s.pool.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqliteclientgen.New(tx)
	if err := requireProjectTx(ctx, q, id); err != nil {
		return err
	}
	if err := q.DeleteTerminalsByProject(ctx, id); err != nil {
		return err
	}
	for ord, term := range terms {
		var title sql.NullString
		if term.Title != nil {
			title = sql.NullString{String: *term.Title, Valid: true}
		}
		if err := q.InsertTerminal(ctx, sqliteclientgen.InsertTerminalParams{
			ProjectID:  id,
			ID:         term.ID,
			Ord:        int64(ord),
			Cwd:        term.CWD,
			Title:      title,
			Scrollback: BoundScrollback(term.Scrollback),
		}); err != nil {
			return err
		}
	}
	_, err = tx.Commit()
	return err
}

func (s *WorkspaceStore) Setting(ctx context.Context, key string) (json.RawMessage, bool, error) {
	raw, err := sqliteclientgen.New(s.pool.Reader()).GetSetting(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return json.RawMessage(raw), true, nil
}

// SetSetting upserts key -> value; setting value to JSON `null` (or empty) deletes the key.
func (s *WorkspaceStore) SetSetting(ctx context.Context, key string, value json.RawMessage) error {
	trimmed := bytes.TrimSpace(value)
	return s.writeTx(ctx, func(q *sqliteclientgen.Queries) error {
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			return q.DeleteSetting(ctx, key)
		}
		return q.UpsertSetting(ctx, sqliteclientgen.UpsertSettingParams{
			Key:   key,
			Value: string(trimmed),
		})
	})
}
