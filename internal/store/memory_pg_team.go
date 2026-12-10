//go:build team

package store

import (
	"context"
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
	postgresgen "vibevalley.dev/vibevalley/internal/store/postgres/generated"
)

func memoryRowFromPostgres(r postgresgen.Memory) memoryRow {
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

func postgresMemoriesToProtocol(rows []postgresgen.Memory) ([]protocol.Memory, error) {
	raw := make([]memoryRow, len(rows))
	for i, r := range rows {
		raw[i] = memoryRowFromPostgres(r)
	}
	return memoryRowsToProtocol(raw)
}

func pgMemoryInsert(ctx context.Context, exec db.Executor, entry NewMemory, kind protocol.MemoryKind) error {
	return postgresQ(exec).MemoryInsert(ctx, postgresgen.MemoryInsertParams{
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

func pgMemoryListByAgent(ctx context.Context, exec db.Executor, agent string, activeOnly bool) ([]protocol.Memory, error) {
	var (
		rows []postgresgen.Memory
		err  error
	)
	if activeOnly {
		rows, err = postgresQ(exec).MemoryListActiveByAgent(ctx, agent)
	} else {
		rows, err = postgresQ(exec).MemoryListAllByAgent(ctx, agent)
	}
	if err != nil {
		return nil, wrapErr("memory.list", err)
	}
	return postgresMemoriesToProtocol(rows)
}

func pgMemoryListActiveScope(ctx context.Context, exec db.Executor, agent string, kind protocol.MemoryKind, scope string, repo *string) ([]protocol.Memory, error) {
	repoStr := ""
	if repo != nil {
		repoStr = *repo
	}
	rows, err := postgresQ(exec).MemoryListActiveScope(ctx, postgresgen.MemoryListActiveScopeParams{
		Kind:    string(kind),
		Scope:   scope,
		Agent:   agent,
		HasRepo: repo != nil,
		Repo:    repoStr,
	})
	if err != nil {
		return nil, wrapErr("memory.list_active_scope", err)
	}
	return postgresMemoriesToProtocol(rows)
}

func pgMemoryMarkReplacedBy(ctx context.Context, exec db.Executor, ids []string, replacedBy string, at int64) (int64, error) {
	n, err := postgresQ(exec).MemoryMarkReplacedBy(ctx, postgresgen.MemoryMarkReplacedByParams{
		ReplacedBy: replacedBy,
		UpdatedAt:  at,
		IdsJson:    json.RawMessage(mustJSONStringSlice(ids)),
	})
	return n, wrapErr("memory.mark_replaced_by", err)
}

func pgMemoryGet(ctx context.Context, exec db.Executor, id string) (memoryRow, error) {
	r, err := postgresQ(exec).MemoryGet(ctx, id)
	if err != nil {
		return memoryRow{}, err
	}
	return memoryRowFromPostgres(r), nil
}

func pgMemoryListAllActive(ctx context.Context, exec db.Executor) ([]protocol.Memory, error) {
	rows, err := postgresQ(exec).MemoryListAllActive(ctx)
	if err != nil {
		return nil, wrapErr("memory.list_all_active", err)
	}
	return postgresMemoriesToProtocol(rows)
}

func pgMemoryListFarmProfiles(ctx context.Context, exec db.Executor) ([]protocol.Memory, error) {
	rows, err := postgresQ(exec).MemoryListFarmProfiles(ctx)
	if err != nil {
		return nil, wrapErr("memory.list_farm_profiles", err)
	}
	return postgresMemoriesToProtocol(rows)
}

func pgMemoryDeleteNonUserNotes(ctx context.Context, exec db.Executor, agent string) error {
	return postgresQ(exec).MemoryDeleteNonUserNotes(ctx, agent)
}

func pgMemoryRecordRecalled(ctx context.Context, exec db.Executor, ids []string, at int64) (int64, error) {
	n, err := postgresQ(exec).MemoryRecordRecalled(ctx, postgresgen.MemoryRecordRecalledParams{
		RecalledAt: at,
		IdsJson:    json.RawMessage(mustJSONStringSlice(ids)),
	})
	return n, wrapErr("memory.record_recalled", err)
}

func pgMemorySearchLike(ctx context.Context, exec db.Executor, agent, lower string, limit int64) ([]protocol.Memory, error) {
	pattern := "%" + db.EscapeLike(lower) + "%"
	rows, err := postgresQ(exec).MemorySearchLike(ctx, postgresgen.MemorySearchLikeParams{
		Agent:      agent,
		LikeEscape: []byte(pattern),
		Limit:      int32(limit),
	})
	if err != nil {
		return nil, wrapErr("memory.search", err)
	}
	return postgresMemoriesToProtocol(rows)
}

func pgMemoryDelete(ctx context.Context, exec db.Executor, agent, id string) (int64, error) {
	return postgresQ(exec).MemoryDelete(ctx, postgresgen.MemoryDeleteParams{
		Agent: agent,
		ID:    id,
	})
}

func pgMemoryDeleteMany(ctx context.Context, exec db.Executor, agent string, ids []string) (int64, error) {
	n, err := postgresQ(exec).MemoryDeleteMany(ctx, postgresgen.MemoryDeleteManyParams{
		Agent:   agent,
		IdsJson: json.RawMessage(mustJSONStringSlice(ids)),
	})
	return n, wrapErr("delete scoped chunked memory", err)
}

func pgMemoryUpsertIssue(ctx context.Context, exec db.Executor, entry NewMemory) error {
	return postgresQ(exec).MemoryUpsertIssue(ctx, postgresgen.MemoryUpsertIssueParams{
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
