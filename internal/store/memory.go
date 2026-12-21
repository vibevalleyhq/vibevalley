package store

import (
	"context"
	"database/sql"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// MemoryRepo provides dual-backend persistence for agent memory rows (`memory`).
type MemoryRepo struct {
	db *Database
}

func newMemoryRepo(d *Database) *MemoryRepo {
	return &MemoryRepo{db: d}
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

func (s *MemoryRepo) Get(ctx context.Context, id string) (*protocol.Memory, error) {
	exec := s.db.reader()
	var (
		row memoryRow
		err error
	)
	r, e := sqliteQ(exec).MemoryGet(ctx, id)
	err = e
	if err == nil {
		row = memoryRowFromSQLite(r)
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

func (s *MemoryRepo) List(ctx context.Context, agent string) ([]protocol.Memory, error) {
	return listMemoryImpl(ctx, s.db.reader(), agent, true)
}

func (s *MemoryRepo) ListAll(ctx context.Context, agent string) ([]protocol.Memory, error) {
	return listMemoryImpl(ctx, s.db.reader(), agent, false)
}

func (s *MemoryRepo) ListInTx(ctx context.Context, tx *db.Tx, agent string) ([]protocol.Memory, error) {
	return listMemoryImpl(ctx, tx, agent, true)
}

func (s *MemoryRepo) ListAllActive(ctx context.Context) ([]protocol.Memory, error) {
	exec := s.db.reader()
	rows, err := sqliteQ(exec).MemoryListAllActive(ctx)
	if err != nil {
		return nil, wrapErr("memory.list_all_active", err)
	}
	return sqliteMemoriesToProtocol(rows)
}

func (s *MemoryRepo) ListFarmProfiles(ctx context.Context) ([]protocol.Memory, error) {
	exec := s.db.reader()
	rows, err := sqliteQ(exec).MemoryListFarmProfiles(ctx)
	if err != nil {
		return nil, wrapErr("memory.list_farm_profiles", err)
	}
	return sqliteMemoriesToProtocol(rows)
}

var memoryDirtyStamps = []protocol.DomainStampKind{protocol.StampMemory}

// InsertSuperseding atomically inserts entry and marks any overlapping active memory in the same scope
// with replaced_by = entry.ID inside a single write transaction.
func (s *MemoryRepo) InsertSuperseding(ctx context.Context, entry NewMemory, overlaps func(protocol.Memory) bool) ([]string, error) {
	var superseded []string
	err := s.db.WriteTx(ctx, protocol.SliceMaskOps, memoryDirtyStamps, func(tx *db.Tx) error {
		candidates, err := listActiveScopeImpl(ctx, tx, entry.Agent, entry.Kind, entry.Scope, entry.Repo)
		if err != nil {
			return err
		}
		superseded = nil
		for _, c := range candidates {
			if overlaps != nil && overlaps(c) {
				superseded = append(superseded, c.Id)
			}
		}
		if err := memoryInsertImpl(ctx, tx, entry, entry.Kind); err != nil {
			return wrapErr("memory.insert", err)
		}
		if len(superseded) > 0 {
			if _, err := markReplacedByImpl(ctx, tx, superseded, entry.ID, entry.CreatedAt); err != nil {
				return err
			}
		}
		return nil
	})
	return superseded, err
}

// RewriteAgentNotes atomically replaces all non-user notes for agent with notes.
func (s *MemoryRepo) RewriteAgentNotes(ctx context.Context, agent string, notes []NewMemory) (int, error) {
	err := s.db.WriteTx(ctx, protocol.SliceMaskOps, memoryDirtyStamps, func(tx *db.Tx) error {
		if err := sqliteQ(tx).MemoryDeleteNonUserNotes(ctx, agent); err != nil {
			return wrapErr("memory.delete_agent_notes", err)
		}
		for _, e := range notes {
			if err := memoryInsertImpl(ctx, tx, e, e.Kind); err != nil {
				return wrapErr("memory.insert_many", err)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return len(notes), nil
}

func (s *MemoryRepo) RecordRecalled(ctx context.Context, ids []string, at int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var affected int64
	chunkSize := MaxSQLBindParams - 4
	recAt := sql.NullInt64{Int64: at, Valid: true}
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		for start := 0; start < len(ids); start += chunkSize {
			end := min(start+chunkSize, len(ids))
			n, err := sqliteQ(tx).MemoryRecordRecalled(ctx, sqlitegen.MemoryRecordRecalledParams{
				RecalledAt: recAt,
				Ids:        ids[start:end],
			})
			if err != nil {
				return wrapErr("memory.record_recalled", err)
			}
			affected += n
		}
		return nil
	})
	return affected, err
}

// Search searches active memories for agent using SQLite FTS5 (`memory_fts`) or PostgreSQL
// trigram GIN (`memory_text_trgm_idx`) with exact case-insensitive substring fallback.
func (s *MemoryRepo) Search(ctx context.Context, agent, text string, limit int64) ([]protocol.Memory, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || limit <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	lower := strings.ToLower(trimmed)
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

func (s *MemoryRepo) Delete(ctx context.Context, agent, id string) (int64, error) {
	var n int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *db.Tx) error {
		deleted, err := sqliteQ(tx).MemoryDelete(ctx, sqlitegen.MemoryDeleteParams{
			Agent: agent,
			ID:    id,
		})
		if err != nil {
			return wrapErr("memory.delete", err)
		}
		n = deleted
		if deleted > 0 {
			s.db.markTxDirty(tx, protocol.SliceMaskOps, protocol.StampMemory)
		}
		return nil
	})
	return n, err
}

func (s *MemoryRepo) DeleteManyInTx(ctx context.Context, tx *db.Tx, agent string, ids []string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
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
	if total > 0 {
		s.db.markTxDirty(tx, protocol.SliceMaskOps, protocol.StampMemory)
	}
	return total, nil
}

func (s *MemoryRepo) UpsertIssueMemoryInTx(ctx context.Context, tx *db.Tx, entry NewMemory) error {
	err := sqliteQ(tx).MemoryUpsertIssue(ctx, sqlitegen.MemoryUpsertIssueParams{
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
	if err != nil {
		return wrapErr("memory.upsert_issue_memory", err)
	}
	s.db.markTxDirty(tx, protocol.SliceMaskOps, protocol.StampMemory)
	return nil
}
