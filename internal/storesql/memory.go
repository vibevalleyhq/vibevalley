package storesql

import (
	"context"
	"database/sql"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
)

// MemoryService provides dual-backend persistence for agent memory rows (`memory`).
type MemoryService struct {
	db *Database
}

func newMemoryService(d *Database) *MemoryService {
	return &MemoryService{db: d}
}

type memoryRow struct {
	id         string
	agent      string
	kind       string
	scope      string
	title      sql.NullString
	body       string
	repo       sql.NullString
	session    sql.NullString
	author     string
	importance int64
	replacedBy sql.NullString
	createdAt  int64
	updatedAt  int64
	recalled   int64
	recalledAt sql.NullInt64
}

func (r memoryRow) toProtocol() (protocol.Memory, error) {
	kind, err := parseEnum("memory.kind", r.kind, protocol.ParseMemoryKind)
	if err != nil {
		return protocol.Memory{}, err
	}
	author, err := parseEnum("memory.author", r.author, protocol.ParseActorKind)
	if err != nil {
		return protocol.Memory{}, err
	}
	imp := r.importance
	return protocol.Memory{
		Id:         r.id,
		Agent:      r.agent,
		Kind:       kind,
		Text:       r.body,
		Author:     author,
		Repo:       optStringPtr(r.repo),
		Session:    optStringPtr(r.session),
		At:         r.createdAt,
		Recalled:   r.recalled,
		RecalledAt: optInt64Ptr(r.recalledAt),
		Fading:     false,
		Source:     nil,
		Scope:      nonemptyPtr(r.scope),
		Title:      optStringPtr(r.title),
		Importance: &imp,
		ReplacedBy: optStringPtr(r.replacedBy),
	}, nil
}

func scanMemoryRows(rows *sql.Rows) ([]protocol.Memory, error) {
	defer rows.Close()
	var out []protocol.Memory
	for rows.Next() {
		var r memoryRow
		if err := rows.Scan(
			&r.id, &r.agent, &r.kind, &r.scope, &r.title, &r.body, &r.repo, &r.session,
			&r.author, &r.importance, &r.replacedBy, &r.createdAt, &r.updatedAt, &r.recalled, &r.recalledAt,
		); err != nil {
			return nil, wrapErr("memory.scan", err)
		}
		m, err := r.toProtocol()
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr("memory.rows", err)
	}
	return out, nil
}

func setMemoryRow(s *db.RowSetter, entry NewMemory, kind protocol.MemoryKind) {
	s.Set("id", db.TextVal(entry.ID)).
		Set("agent", db.TextVal(entry.Agent)).
		Set("kind", db.TextVal(string(kind))).
		Set("scope", db.TextVal(entry.Scope)).
		Set("title", db.OptTextVal(entry.Title)).
		Set("body", db.TextVal(entry.Body)).
		Set("repo", db.OptTextVal(entry.Repo)).
		Set("session", db.OptTextVal(entry.Session)).
		Set("author", db.TextVal(string(entry.Author))).
		Set("importance", db.IntVal(entry.Importance)).
		Set("replaced_by", db.NullVal()).
		Set("created_at", db.IntVal(entry.CreatedAt)).
		Set("updated_at", db.IntVal(entry.CreatedAt)).
		Set("recalled", db.IntVal(0)).
		Set("recalled_at", db.NullVal())
}

func memoryRowSetter(entry NewMemory, kind protocol.MemoryKind) *db.RowSetter {
	s := db.NewSetter()
	setMemoryRow(s, entry, kind)
	return s
}

func listMemoryImpl(ctx context.Context, exec db.Executor, agent string, activeOnly bool) ([]protocol.Memory, error) {
	q := db.From(tblMemory).
		WhereEq("agent", db.TextVal(agent)).
		When(activeOnly, func(q *db.Query) { q.WhereNull("replaced_by") }).
		OrderDesc("created_at").
		OrderDesc("id")
	rows, err := q.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("memory.list", err)
	}
	return scanMemoryRows(rows)
}

func listActiveScopeImpl(ctx context.Context, exec db.Executor, agent string, kind protocol.MemoryKind, scope string, repo *string) ([]protocol.Memory, error) {
	q := db.From(tblMemory).
		WhereEq("kind", db.TextVal(string(kind))).
		WhereEq("scope", db.TextVal(scope)).
		WhereNull("replaced_by").
		When(scope != "farm", func(q *db.Query) { q.WhereEq("agent", db.TextVal(agent)) })
	if repo != nil {
		q.WhereEq("repo", db.TextVal(*repo))
	} else {
		q.WhereNull("repo")
	}
	rows, err := q.OrderDesc("created_at").OrderDesc("id").QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("memory.list_active_scope", err)
	}
	return scanMemoryRows(rows)
}

func markReplacedByImpl(ctx context.Context, exec db.Executor, ids []string, replacedBy string, at int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var affected int64
	chunkSize := MaxSQLBindParams - 4
	for start := 0; start < len(ids); start += chunkSize {
		end := start + chunkSize
		if end > len(ids) {
			end = len(ids)
		}
		setter := db.NewSetter().
			Set("replaced_by", db.TextVal(replacedBy)).
			Set("updated_at", db.IntVal(at))
		n, err := db.ExecUpdate(ctx, exec, db.From(tblMemory).WhereInStrings("id", ids[start:end]), setter)
		if err != nil {
			return affected, wrapErr("memory.mark_replaced_by", err)
		}
		affected += n
	}
	return affected, nil
}

func (s *MemoryService) Get(ctx context.Context, id string) (*protocol.Memory, error) {
	rows, err := db.From(tblMemory).WhereEq("id", db.TextVal(id)).Limit(1).QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("memory.get", err)
	}
	items, err := scanMemoryRows(rows)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

func (s *MemoryService) List(ctx context.Context, agent string) ([]protocol.Memory, error) {
	return listMemoryImpl(ctx, s.db.reader(), agent, true)
}

func (s *MemoryService) ListAll(ctx context.Context, agent string) ([]protocol.Memory, error) {
	return listMemoryImpl(ctx, s.db.reader(), agent, false)
}

func (s *MemoryService) ListInTx(ctx context.Context, tx *db.Tx, agent string) ([]protocol.Memory, error) {
	return listMemoryImpl(ctx, tx, agent, true)
}

func (s *MemoryService) ListAllActive(ctx context.Context) ([]protocol.Memory, error) {
	rows, err := db.From(tblMemory).
		WhereNull("replaced_by").
		OrderDesc("created_at").
		OrderDesc("id").
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("memory.list_all_active", err)
	}
	return scanMemoryRows(rows)
}

func (s *MemoryService) ListFarmProfiles(ctx context.Context) ([]protocol.Memory, error) {
	rows, err := db.From(tblMemory).
		WhereEq("kind", db.TextVal(string(protocol.MemoryKindProfile))).
		WhereEq("scope", db.TextVal("farm")).
		WhereNull("replaced_by").
		OrderDesc("importance").
		OrderDesc("updated_at").
		OrderDesc("id").
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("memory.list_farm_profiles", err)
	}
	return scanMemoryRows(rows)
}

// InsertSuperseding atomically inserts entry and marks any overlapping active memory in the same scope
// with replaced_by = entry.ID inside a single write transaction.
func (s *MemoryService) InsertSuperseding(ctx context.Context, entry NewMemory, overlaps func(protocol.Memory) bool) ([]string, error) {
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) ([]string, error) {
		candidates, err := listActiveScopeImpl(ctx, tx, entry.Agent, entry.Kind, entry.Scope, entry.Repo)
		if err != nil {
			return nil, err
		}
		var superseded []string
		for _, c := range candidates {
			if overlaps != nil && overlaps(c) {
				superseded = append(superseded, c.Id)
			}
		}
		if _, err := db.ExecInsert(ctx, tx, tblMemory, memoryRowSetter(entry, entry.Kind)); err != nil {
			return nil, wrapErr("memory.insert", err)
		}
		if len(superseded) > 0 {
			if _, err := markReplacedByImpl(ctx, tx, superseded, entry.ID, entry.CreatedAt); err != nil {
				return nil, err
			}
		}
		return superseded, nil
	})
	return res, err
}

// RewriteAgentNotes atomically replaces all non-user notes for agent with notes.
func (s *MemoryService) RewriteAgentNotes(ctx context.Context, agent string, notes []NewMemory) (int, error) {
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (int, error) {
		_, err := db.From(tblMemory).
			WhereEq("agent", db.TextVal(agent)).
			WhereEq("kind", db.TextVal(string(protocol.MemoryKindNote))).
			WhereNe("author", db.TextVal(string(protocol.ActorKindUser))).
			Delete(ctx, tx)
		if err != nil {
			return 0, wrapErr("memory.delete_agent_notes", err)
		}
		if len(notes) > 0 {
			_, err := db.ExecInsertAll(ctx, tx, tblMemory, notes, func(s *db.RowSetter, e NewMemory) {
				setMemoryRow(s, e, e.Kind)
			})
			if err != nil {
				return 0, wrapErr("memory.insert_many", err)
			}
		}
		return len(notes), nil
	})
	return res, err
}

func (s *MemoryService) RecordRecalled(ctx context.Context, ids []string, at int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var affected int64
	chunkSize := MaxSQLBindParams - 4
	for start := 0; start < len(ids); start += chunkSize {
		end := start + chunkSize
		if end > len(ids) {
			end = len(ids)
		}
		setter := db.NewSetter().Increment("recalled", 1).Set("recalled_at", db.IntVal(at))
		n, err := db.ExecUpdate(ctx, s.db.writer(), db.From(tblMemory).WhereInStrings("id", ids[start:end]), setter)
		if err != nil {
			return affected, wrapErr("memory.record_recalled", err)
		}
		affected += n
	}
	return affected, nil
}

// Search searches active memories for agent using SQLite FTS5 (`memory_fts`) or PostgreSQL
// trigram GIN (`memory_text_trgm_idx`) with exact case-insensitive substring fallback.
func (s *MemoryService) Search(ctx context.Context, agent, text string, limit int64) ([]protocol.Memory, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || limit <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	backend := exec.Backend()
	rq := db.NewRawQuery(backend)
	rq.SQL(`SELECT memory.id, memory.agent, memory.kind, memory.scope, memory.title, memory.body, memory.repo, memory.session, memory.author, memory.importance, memory.replaced_by, memory.created_at, memory.updated_at, memory.recalled, memory.recalled_at FROM memory`)
	if phrase, ok := fts5TrigramPhrase(trimmed); backend == db.BackendSQLite && ok {
		rq.SQL(` INNER JOIN memory_fts ON memory_fts.rowid = memory.rowid WHERE memory.agent = `).
			Bind(db.TextVal(agent)).
			SQL(` AND memory.replaced_by IS NULL AND memory_fts MATCH `).
			Bind(db.TextVal(phrase))
	} else {
		pattern := "%" + db.EscapeLike(strings.ToLower(trimmed)) + "%"
		rq.SQL(` WHERE memory.agent = `).
			Bind(db.TextVal(agent)).
			SQL(` AND memory.replaced_by IS NULL AND LOWER(COALESCE(memory.title, '') || ' ' || memory.body) LIKE `).
			Bind(db.TextVal(pattern)).
			SQL(` ESCAPE '\'`)
	}
	rq.SQL(` ORDER BY memory.created_at DESC, memory.id DESC LIMIT `).Bind(db.IntVal(limit))

	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("memory.search", err)
	}
	return scanMemoryRows(rows)
}

func (s *MemoryService) Delete(ctx context.Context, agent, id string) (int64, error) {
	n, err := db.From(tblMemory).
		WhereEq("agent", db.TextVal(agent)).
		WhereEq("id", db.TextVal(id)).
		Delete(ctx, s.db.writer())
	return n, wrapErr("memory.delete", err)
}

func (s *MemoryService) DeleteManyInTx(ctx context.Context, tx *db.Tx, agent string, ids []string) (int64, error) {
	return deleteByParentAndIDsChunked(ctx, tx, tblMemory, "agent", agent, "id", ids)
}

func (s *MemoryService) UpsertIssueMemoryInTx(ctx context.Context, tx *db.Tx, entry NewMemory) error {
	setter := memoryRowSetter(entry, protocol.MemoryKindIssue)
	spec := db.NewUpsertSpec().
		TargetWhere("kind = 'issue'").
		UpdateCols("scope", "title", "body", "repo", "importance", "replaced_by", "created_at", "updated_at")
	_, err := db.ExecUpsert(ctx, tx, tblMemory, []string{"agent", "session"}, setter, spec)
	return wrapErr("memory.upsert_issue_memory", err)
}
