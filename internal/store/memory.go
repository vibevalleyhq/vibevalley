package store

import (
	"context"
	"database/sql"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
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

func memoryRowFromSQLite(r sqlitegen.Memory) memoryRow {
	return memoryRow{
		id:         r.ID,
		agent:      r.Agent,
		kind:       r.Kind,
		scope:      r.Scope,
		title:      r.Title,
		body:       r.Body,
		repo:       r.Repo,
		session:    r.Session,
		author:     r.Author,
		importance: r.Importance,
		replacedBy: r.ReplacedBy,
		createdAt:  r.CreatedAt,
		updatedAt:  r.UpdatedAt,
		recalled:   r.Recalled,
		recalledAt: r.RecalledAt,
	}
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

func memoryRowsToProtocol(rows []memoryRow) ([]protocol.Memory, error) {
	var out []protocol.Memory
	for _, r := range rows {
		m, err := r.toProtocol()
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func sqliteMemoriesToProtocol(rows []sqlitegen.Memory) ([]protocol.Memory, error) {
	raw := make([]memoryRow, len(rows))
	for i, r := range rows {
		raw[i] = memoryRowFromSQLite(r)
	}
	return memoryRowsToProtocol(raw)
}

func memoryInsertImpl(ctx context.Context, exec db.Executor, entry NewMemory, kind protocol.MemoryKind) error {
	if isPostgres(exec) {
		return pgMemoryInsert(ctx, exec, entry, kind)
	}
	return sqliteQ(exec).MemoryInsert(ctx, sqlitegen.MemoryInsertParams{
		ID:         entry.ID,
		Agent:      entry.Agent,
		Kind:       string(kind),
		Scope:      entry.Scope,
		Title:      nullString(entry.Title),
		Body:       entry.Body,
		Repo:       nullString(entry.Repo),
		Session:    nullString(entry.Session),
		Author:     string(entry.Author),
		Importance: entry.Importance,
		CreatedAt:  entry.CreatedAt,
		UpdatedAt:  entry.CreatedAt,
	})
}

func listMemoryImpl(ctx context.Context, exec db.Executor, agent string, activeOnly bool) ([]protocol.Memory, error) {
	if isPostgres(exec) {
		return pgMemoryListByAgent(ctx, exec, agent, activeOnly)
	}
	var (
		rows []sqlitegen.Memory
		err  error
	)
	if activeOnly {
		rows, err = sqliteQ(exec).MemoryListActiveByAgent(ctx, agent)
	} else {
		rows, err = sqliteQ(exec).MemoryListAllByAgent(ctx, agent)
	}
	if err != nil {
		return nil, wrapErr("memory.list", err)
	}
	return sqliteMemoriesToProtocol(rows)
}

func listActiveScopeImpl(ctx context.Context, exec db.Executor, agent string, kind protocol.MemoryKind, scope string, repo *string) ([]protocol.Memory, error) {
	if isPostgres(exec) {
		return pgMemoryListActiveScope(ctx, exec, agent, kind, scope, repo)
	}
	var hasRepo int64
	if repo != nil {
		hasRepo = 1
	}
	rows, err := sqliteQ(exec).MemoryListActiveScope(ctx, sqlitegen.MemoryListActiveScopeParams{
		Kind:    string(kind),
		Scope:   scope,
		Agent:   agent,
		HasRepo: hasRepo,
		Repo:    nullString(repo),
	})
	if err != nil {
		return nil, wrapErr("memory.list_active_scope", err)
	}
	return sqliteMemoriesToProtocol(rows)
}

func markReplacedByImpl(ctx context.Context, exec db.Executor, ids []string, replacedBy string, at int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	if isPostgres(exec) {
		return pgMemoryMarkReplacedBy(ctx, exec, ids, replacedBy, at)
	}
	var affected int64
	chunkSize := MaxSQLBindParams - 4
	rb := sql.NullString{String: replacedBy, Valid: true}
	for start := 0; start < len(ids); start += chunkSize {
		end := min(start+chunkSize, len(ids))
		n, err := sqliteQ(exec).MemoryMarkReplacedBy(ctx, sqlitegen.MemoryMarkReplacedByParams{
			ReplacedBy: rb,
			UpdatedAt:  at,
			Ids:        ids[start:end],
		})
		if err != nil {
			return affected, wrapErr("memory.mark_replaced_by", err)
		}
		affected += n
	}
	return affected, nil
}

func (s *MemoryService) Get(ctx context.Context, id string) (*protocol.Memory, error) {
	exec := s.db.reader()
	var (
		row memoryRow
		err error
	)
	if isPostgres(exec) {
		row, err = pgMemoryGet(ctx, exec, id)
	} else {
		r, e := sqliteQ(exec).MemoryGet(ctx, id)
		err = e
		if err == nil {
			row = memoryRowFromSQLite(r)
		}
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("memory.get", err)
	}
	m, err := row.toProtocol()
	if err != nil {
		return nil, err
	}
	return &m, nil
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
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgMemoryListAllActive(ctx, exec)
	}
	rows, err := sqliteQ(exec).MemoryListAllActive(ctx)
	if err != nil {
		return nil, wrapErr("memory.list_all_active", err)
	}
	return sqliteMemoriesToProtocol(rows)
}

func (s *MemoryService) ListFarmProfiles(ctx context.Context) ([]protocol.Memory, error) {
	exec := s.db.reader()
	if isPostgres(exec) {
		return pgMemoryListFarmProfiles(ctx, exec)
	}
	rows, err := sqliteQ(exec).MemoryListFarmProfiles(ctx)
	if err != nil {
		return nil, wrapErr("memory.list_farm_profiles", err)
	}
	return sqliteMemoriesToProtocol(rows)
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
		if err := memoryInsertImpl(ctx, tx, entry, entry.Kind); err != nil {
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
		var err error
		if isPostgres(tx) {
			err = pgMemoryDeleteNonUserNotes(ctx, tx, agent)
		} else {
			err = sqliteQ(tx).MemoryDeleteNonUserNotes(ctx, agent)
		}
		if err != nil {
			return 0, wrapErr("memory.delete_agent_notes", err)
		}
		for _, e := range notes {
			if err := memoryInsertImpl(ctx, tx, e, e.Kind); err != nil {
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
	exec := s.db.writer()
	if isPostgres(exec) {
		return pgMemoryRecordRecalled(ctx, exec, ids, at)
	}
	var affected int64
	chunkSize := MaxSQLBindParams - 4
	recAt := sql.NullInt64{Int64: at, Valid: true}
	for start := 0; start < len(ids); start += chunkSize {
		end := min(start+chunkSize, len(ids))
		n, err := sqliteQ(exec).MemoryRecordRecalled(ctx, sqlitegen.MemoryRecordRecalledParams{
			RecalledAt: recAt,
			Ids:        ids[start:end],
		})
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
	lower := strings.ToLower(trimmed)
	if isPostgres(exec) {
		return pgMemorySearchLike(ctx, exec, agent, lower, limit)
	}
	if phrase, ok := fts5TrigramPhrase(trimmed); ok {
		rows, err := sqliteQ(exec).MemorySearchFTS(ctx, sqlitegen.MemorySearchFTSParams{
			Agent:     agent,
			MemoryFts: sql.NullString{String: phrase, Valid: true},
			Limit:     limit,
		})
		if err != nil {
			return nil, wrapErr("memory.search", err)
		}
		return sqliteMemoriesToProtocol(rows)
	}
	rows, err := sqliteQ(exec).MemorySearchLike(ctx, sqlitegen.MemorySearchLikeParams{
		Agent: agent,
		INSTR: lower,
		Limit: limit,
	})
	if err != nil {
		return nil, wrapErr("memory.search", err)
	}
	return sqliteMemoriesToProtocol(rows)
}

func (s *MemoryService) Delete(ctx context.Context, agent, id string) (int64, error) {
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	if isPostgres(exec) {
		n, err = pgMemoryDelete(ctx, exec, agent, id)
	} else {
		n, err = sqliteQ(exec).MemoryDelete(ctx, sqlitegen.MemoryDeleteParams{
			Agent: agent,
			ID:    id,
		})
	}
	return n, wrapErr("memory.delete", err)
}

func (s *MemoryService) DeleteManyInTx(ctx context.Context, tx *db.Tx, agent string, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	if isPostgres(tx) {
		return pgMemoryDeleteMany(ctx, tx, agent, ids)
	}
	var total int64
	for start := 0; start < len(ids); start += defaultInChunkSize {
		end := min(start+defaultInChunkSize, len(ids))
		n, err := sqliteQ(tx).MemoryDeleteMany(ctx, sqlitegen.MemoryDeleteManyParams{
			Agent: agent,
			Ids:   ids[start:end],
		})
		if err != nil {
			return total, wrapErr("delete scoped chunked memory", err)
		}
		total += n
	}
	return total, nil
}

func (s *MemoryService) UpsertIssueMemoryInTx(ctx context.Context, tx *db.Tx, entry NewMemory) error {
	var err error
	if isPostgres(tx) {
		err = pgMemoryUpsertIssue(ctx, tx, entry)
	} else {
		err = sqliteQ(tx).MemoryUpsertIssue(ctx, sqlitegen.MemoryUpsertIssueParams{
			ID:         entry.ID,
			Agent:      entry.Agent,
			Scope:      entry.Scope,
			Title:      nullString(entry.Title),
			Body:       entry.Body,
			Repo:       nullString(entry.Repo),
			Session:    nullString(entry.Session),
			Author:     string(entry.Author),
			Importance: entry.Importance,
			CreatedAt:  entry.CreatedAt,
			UpdatedAt:  entry.CreatedAt,
		})
	}
	return wrapErr("memory.upsert_issue_memory", err)
}
