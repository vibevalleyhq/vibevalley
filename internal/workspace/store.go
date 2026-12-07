package workspace

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/db"
)

const (
	// SchemaVersion is the SQLite PRAGMA user_version for state.db.
	SchemaVersion int64 = 1
	// MaxTerminalScrollbackBytes caps persisted terminal scrollback per row (512 KiB tail).
	MaxTerminalScrollbackBytes = 512 * 1024
)

// ErrNotFound is returned when a project row does not exist in state.db.
var ErrNotFound = errors.New("workspace record not found")

// ProjectID is the SQLite primary key for an open project row.
type ProjectID int64

// Project represents one row in the `projects` table of state.db.
type Project struct {
	ID           ProjectID `json:"id"`
	Path         string    `json:"path"`
	Name         string    `json:"name"`
	Position     int64     `json:"position"`
	LastOpenedMS int64     `json:"last_opened_ms"`
}

// SavedTerminal represents one row in the `terminals` table of state.db.
type SavedTerminal struct {
	ID         string    `json:"id"`
	ProjectID  ProjectID `json:"project_id"`
	CWD        string    `json:"cwd"`
	Title      *string   `json:"title,omitempty"`
	Scrollback string    `json:"scrollback"`
}

// Persistence abstracts the desktop workspace state.db store for testing without SQLite.
type Persistence interface {
	Projects(ctx context.Context) ([]Project, error)
	AddProject(ctx context.Context, path string) (Project, error)
	RemoveProject(ctx context.Context, id ProjectID) error
	RenameProject(ctx context.Context, id ProjectID, name string) error
	RelocateProject(ctx context.Context, id ProjectID, path string) error
	ReorderProjects(ctx context.Context, idsInOrder []ProjectID) error
	TouchProject(ctx context.Context, id ProjectID) error
	Layout(ctx context.Context, id ProjectID) (json.RawMessage, bool, error)
	SetLayout(ctx context.Context, id ProjectID, layout json.RawMessage) error
	Terminals(ctx context.Context, id ProjectID) ([]SavedTerminal, error)
	SetTerminals(ctx context.Context, id ProjectID, terms []SavedTerminal) error
	Setting(ctx context.Context, key string) (json.RawMessage, bool, error)
	SetSetting(ctx context.Context, key string, value json.RawMessage) error
}

const stateDBV1DDL = `
CREATE TABLE IF NOT EXISTS "projects" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    "path" TEXT NOT NULL UNIQUE,
    "name" TEXT NOT NULL,
    "position" INTEGER NOT NULL,
    "last_opened_ms" INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS "layouts" (
    "project_id" INTEGER PRIMARY KEY NOT NULL REFERENCES "projects"("id") ON DELETE CASCADE,
    "json" TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS "terminals" (
    "project_id" INTEGER NOT NULL REFERENCES "projects"("id") ON DELETE CASCADE,
    "id" TEXT NOT NULL,
    "ord" INTEGER NOT NULL,
    "cwd" TEXT NOT NULL,
    "title" TEXT,
    "scrollback" TEXT NOT NULL,
    PRIMARY KEY ("project_id", "id")
);
CREATE INDEX IF NOT EXISTS "terminals_project_ord" ON "terminals" ("project_id", "ord");
CREATE TABLE IF NOT EXISTS "settings" (
    "key" TEXT PRIMARY KEY NOT NULL,
    "value" TEXT NOT NULL
);
PRAGMA user_version = 1;
`

func boundScrollback(raw string) string {
	if len(raw) <= MaxTerminalScrollbackBytes {
		return raw
	}
	start := len(raw) - MaxTerminalScrollbackBytes
	for start < len(raw) && !utf8.RuneStart(raw[start]) {
		start++
	}
	return raw[start:]
}

func normalizeProjectPath(path string) string {
	cleaned := filepath.Clean(path)
	if cleaned == "" {
		return path
	}
	return cleaned
}

func displayProjectName(path string) string {
	base := filepath.Base(path)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return path
	}
	return base
}

// Store is the solo SQLite persistence engine for desktop `state.db` backed by kit/db.
type Store struct {
	pool  *db.SqlPool
	clock core.Clock
}

// OpenStore opens (creating and migrating as needed) a workspace state.db at path.
func OpenStore(ctx context.Context, path string) (*Store, error) {
	pool, err := db.OpenSQLiteFile(ctx, path)
	if err != nil {
		return nil, err
	}
	s := &Store{pool: pool, clock: core.DefaultClock()}
	if err := s.migrate(ctx); err != nil {
		_ = pool.Close()
		return nil, err
	}
	return s, nil
}

// OpenInMemoryStore opens an in-memory SQLite workspace store (for tests).
func OpenInMemoryStore(ctx context.Context) (*Store, error) {
	pool, err := db.OpenSQLiteInMemory(ctx)
	if err != nil {
		return nil, err
	}
	s := &Store{pool: pool, clock: core.DefaultClock()}
	if err := s.migrate(ctx); err != nil {
		_ = pool.Close()
		return nil, err
	}
	return s, nil
}

// DefaultStorePathFor returns ~/<homeDirName>/shell/state.db.
func DefaultStorePathFor(homeDirName string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	return filepath.Join(home, homeDirName, "shell", "state.db")
}

// DefaultStorePath returns ~/.vibevalley/shell/state.db.
func DefaultStorePath() string {
	return DefaultStorePathFor(".vibevalley")
}

// Close optimizes and closes the underlying SQLite pool.
func (s *Store) Close() error {
	return s.pool.Close()
}

func (s *Store) migrate(ctx context.Context) error {
	tx, err := s.pool.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var current int64
	if err := tx.QueryRowVal(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("read PRAGMA user_version: %w", err)
	}
	if current < 0 || current > SchemaVersion {
		return fmt.Errorf("unsupported workspace state.db schema version %d (supported 0..%d)", current, SchemaVersion)
	}
	if current < SchemaVersion {
		if err := tx.ExecScript(ctx, stateDBV1DDL); err != nil {
			return fmt.Errorf("apply workspace V1 DDL: %w", err)
		}
	}
	_, err = tx.Commit()
	return err
}

func (s *Store) Projects(ctx context.Context) ([]Project, error) {
	rows, err := s.pool.Reader().QueryVal(ctx, `SELECT "id", "path", "name", "position", "last_opened_ms" FROM "projects" ORDER BY "position" ASC, "id" ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Project
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Path, &p.Name, &p.Position, &p.LastOpenedMS); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) Project(ctx context.Context, id ProjectID) (Project, error) {
	var p Project
	err := s.pool.Reader().QueryRowVal(ctx,
		`SELECT "id", "path", "name", "position", "last_opened_ms" FROM "projects" WHERE "id" = ?`,
		db.IntVal(int64(id)),
	).Scan(&p.ID, &p.Path, &p.Name, &p.Position, &p.LastOpenedMS)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	return p, err
}

func (s *Store) AddProject(ctx context.Context, rawPath string) (Project, error) {
	norm := normalizeProjectPath(rawPath)
	tx, err := s.pool.BeginWrite(ctx)
	if err != nil {
		return Project{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var p Project
	err = tx.QueryRowVal(ctx,
		`SELECT "id", "path", "name", "position", "last_opened_ms" FROM "projects" WHERE "path" = ?`,
		db.TextVal(norm),
	).Scan(&p.ID, &p.Path, &p.Name, &p.Position, &p.LastOpenedMS)
	if err == nil {
		if _, err := tx.Commit(); err != nil {
			return Project{}, err
		}
		return p, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Project{}, err
	}

	var maxPos sql.NullInt64
	if err := tx.QueryRowVal(ctx, `SELECT MAX("position") FROM "projects"`).Scan(&maxPos); err != nil {
		return Project{}, err
	}
	pos := int64(0)
	if maxPos.Valid {
		pos = maxPos.Int64 + 1
	}
	name := displayProjectName(norm)
	nowMS := s.clock.NowMS()
	res, err := tx.ExecVal(ctx,
		`INSERT INTO "projects" ("path", "name", "position", "last_opened_ms") VALUES (?, ?, ?, ?)`,
		db.TextVal(norm), db.TextVal(name), db.IntVal(pos), db.IntVal(nowMS),
	)
	if err != nil {
		return Project{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return Project{}, err
	}
	if _, err := tx.Commit(); err != nil {
		return Project{}, err
	}
	return Project{
		ID:           ProjectID(id),
		Path:         norm,
		Name:         name,
		Position:     pos,
		LastOpenedMS: nowMS,
	}, nil
}

func (s *Store) RemoveProject(ctx context.Context, id ProjectID) error {
	tx, err := s.pool.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecVal(ctx, `DELETE FROM "layouts" WHERE "project_id" = ?`, db.IntVal(int64(id))); err != nil {
		return err
	}
	if _, err := tx.ExecVal(ctx, `DELETE FROM "terminals" WHERE "project_id" = ?`, db.IntVal(int64(id))); err != nil {
		return err
	}
	res, err := tx.ExecVal(ctx, `DELETE FROM "projects" WHERE "id" = ?`, db.IntVal(int64(id)))
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	_, err = tx.Commit()
	return err
}

func (s *Store) RenameProject(ctx context.Context, id ProjectID, name string) error {
	res, err := s.pool.Writer().ExecVal(ctx,
		`UPDATE "projects" SET "name" = ? WHERE "id" = ?`,
		db.TextVal(name), db.IntVal(int64(id)),
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) RelocateProject(ctx context.Context, id ProjectID, path string) error {
	norm := normalizeProjectPath(path)
	res, err := s.pool.Writer().ExecVal(ctx,
		`UPDATE "projects" SET "path" = ? WHERE "id" = ?`,
		db.TextVal(norm), db.IntVal(int64(id)),
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ReorderProjects(ctx context.Context, idsInOrder []ProjectID) error {
	tx, err := s.pool.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryVal(ctx, `SELECT "id" FROM "projects" ORDER BY "position" ASC, "id" ASC`)
	if err != nil {
		return err
	}
	var current []ProjectID
	remaining := make(map[ProjectID]struct{})
	for rows.Next() {
		var id ProjectID
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return err
		}
		current = append(current, id)
		remaining[id] = struct{}{}
	}
	_ = rows.Close()

	pos := int64(0)
	for _, list := range [][]ProjectID{idsInOrder, current} {
		for _, id := range list {
			if _, ok := remaining[id]; !ok {
				continue
			}
			delete(remaining, id)
			if _, err := tx.ExecVal(ctx, `UPDATE "projects" SET "position" = ? WHERE "id" = ?`, db.IntVal(pos), db.IntVal(int64(id))); err != nil {
				return err
			}
			pos++
		}
	}
	_, err = tx.Commit()
	return err
}

func (s *Store) TouchProject(ctx context.Context, id ProjectID) error {
	res, err := s.pool.Writer().ExecVal(ctx,
		`UPDATE "projects" SET "last_opened_ms" = ? WHERE "id" = ?`,
		db.IntVal(s.clock.NowMS()), db.IntVal(int64(id)),
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func requireProjectTx(ctx context.Context, tx *db.Tx, id ProjectID) error {
	var one int
	err := tx.QueryRowVal(ctx, `SELECT 1 FROM "projects" WHERE "id" = ?`, db.IntVal(int64(id))).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func (s *Store) Layout(ctx context.Context, id ProjectID) (json.RawMessage, bool, error) {
	var raw string
	err := s.pool.Reader().QueryRowVal(ctx, `SELECT "json" FROM "layouts" WHERE "project_id" = ?`, db.IntVal(int64(id))).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return json.RawMessage(raw), true, nil
}

func (s *Store) SetLayout(ctx context.Context, id ProjectID, layout json.RawMessage) error {
	tx, err := s.pool.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireProjectTx(ctx, tx, id); err != nil {
		return err
	}
	if _, err := tx.ExecVal(ctx,
		`INSERT INTO "layouts" ("project_id", "json") VALUES (?, ?) ON CONFLICT("project_id") DO UPDATE SET "json" = excluded."json"`,
		db.IntVal(int64(id)), db.TextVal(string(layout)),
	); err != nil {
		return err
	}
	_, err = tx.Commit()
	return err
}

func (s *Store) Terminals(ctx context.Context, projectID ProjectID) ([]SavedTerminal, error) {
	rows, err := s.pool.Reader().QueryVal(ctx,
		`SELECT "id", "project_id", "cwd", "title", "scrollback" FROM "terminals" WHERE "project_id" = ? ORDER BY "ord" ASC`,
		db.IntVal(int64(projectID)),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SavedTerminal
	for rows.Next() {
		var t SavedTerminal
		var title sql.NullString
		if err := rows.Scan(&t.ID, &t.ProjectID, &t.CWD, &title, &t.Scrollback); err != nil {
			return nil, err
		}
		if title.Valid {
			v := title.String
			t.Title = &v
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) SetTerminals(ctx context.Context, id ProjectID, terms []SavedTerminal) error {
	tx, err := s.pool.BeginWrite(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireProjectTx(ctx, tx, id); err != nil {
		return err
	}
	if _, err := tx.ExecVal(ctx, `DELETE FROM "terminals" WHERE "project_id" = ?`, db.IntVal(int64(id))); err != nil {
		return err
	}
	for ord, term := range terms {
		var titleVal db.Val
		if term.Title != nil {
			titleVal = db.TextVal(*term.Title)
		} else {
			titleVal = db.NullVal()
		}
		if _, err := tx.ExecVal(ctx,
			`INSERT INTO "terminals" ("project_id", "id", "ord", "cwd", "title", "scrollback") VALUES (?, ?, ?, ?, ?, ?)`,
			db.IntVal(int64(id)),
			db.TextVal(term.ID),
			db.IntVal(int64(ord)),
			db.TextVal(term.CWD),
			titleVal,
			db.TextVal(boundScrollback(term.Scrollback)),
		); err != nil {
			return err
		}
	}
	_, err = tx.Commit()
	return err
}

func (s *Store) Setting(ctx context.Context, key string) (json.RawMessage, bool, error) {
	var raw string
	err := s.pool.Reader().QueryRowVal(ctx, `SELECT "value" FROM "settings" WHERE "key" = ?`, db.TextVal(key)).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return json.RawMessage(raw), true, nil
}

// SetSetting upserts key -> value; setting value to JSON `null` (or empty) deletes the key.
func (s *Store) SetSetting(ctx context.Context, key string, value json.RawMessage) error {
	trimmed := bytes.TrimSpace(value)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		_, err := s.pool.Writer().ExecVal(ctx, `DELETE FROM "settings" WHERE "key" = ?`, db.TextVal(key))
		return err
	}
	_, err := s.pool.Writer().ExecVal(ctx,
		`INSERT INTO "settings" ("key", "value") VALUES (?, ?) ON CONFLICT("key") DO UPDATE SET "value" = excluded."value"`,
		db.TextVal(key), db.TextVal(string(trimmed)),
	)
	return err
}

// LoadSetting decodes a typed JSON setting, returning zero T when missing or invalid.
func LoadSetting[T any](ctx context.Context, store Persistence, key string) T {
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

// SaveSetting encodes value as JSON and writes it under key.
func SaveSetting[T any](ctx context.Context, store Persistence, key string, value T) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return store.SetSetting(ctx, key, raw)
}

// LoadTerminalHooks loads persisted terminal hook configuration (all-OFF defaults when unset).
func LoadTerminalHooks(ctx context.Context, store Persistence) TerminalHooksConfig {
	return LoadSetting[TerminalHooksConfig](ctx, store, TerminalHooksSettings)
}

// SaveTerminalHooks persists terminal hook configuration under "terminal.hooks".
func SaveTerminalHooks(ctx context.Context, store Persistence, cfg TerminalHooksConfig) error {
	return SaveSetting(ctx, store, TerminalHooksSettings, cfg)
}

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
