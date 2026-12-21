package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/cache"
	"vibevalley.dev/vibevalley/pkg/db"
)

// DefaultMailboxLeaseMs is the default crash-recovery lease duration for claimed session_inbox rows (5 minutes).
const DefaultMailboxLeaseMs = 5 * 60 * 1000

const telemetryCacheCap = 512

// SessionOwnerRef identifies a session's canonical (OwnerType, OwnerID) spine anchor.
type SessionOwnerRef struct {
	OwnerType string
	OwnerID   string
}

// SessionIssueOwner pairs (SessionID, IssueID) for issue-owned sessions.
type SessionIssueOwner struct {
	SessionID string
	IssueID   string
}

type telemetryCache struct {
	mu         sync.Mutex
	generation uint64
	entries    *cache.LRU[string, *protocol.SessionTelemetry]
}

func newTelemetryCache() *telemetryCache {
	return &telemetryCache{entries: cache.NewLRU[string, *protocol.SessionTelemetry](telemetryCacheCap)}
}

func (c *telemetryCache) invalidate(sessionID string) {
	c.mu.Lock()
	c.generation++
	c.entries.Remove(sessionID)
	c.mu.Unlock()
}

func (c *telemetryCache) invalidateMany(ids []string) {
	if len(ids) == 0 {
		return
	}
	c.mu.Lock()
	for _, id := range ids {
		c.entries.Remove(id)
	}
	c.generation++
	c.mu.Unlock()
}

// SessionRepo provides SQLite persistence for sessions, runs, trajectories, telemetry,
// and unified session_inbox mailboxes.
type SessionRepo struct {
	db             *Database
	telemetryCache *telemetryCache
	subagentCache  *subagentSummaryCache
}

func newSessionRepo(d *Database) *SessionRepo {
	return &SessionRepo{
		db:             d,
		telemetryCache: newTelemetryCache(),
		subagentCache:  newSubagentSummaryCache(),
	}
}

func encodeJSONString(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func encodeOptJSONNullString[T any](p *T) (sql.NullString, error) {
	if p == nil {
		return sql.NullString{}, nil
	}
	s, err := encodeJSONString(*p)
	if err != nil {
		return sql.NullString{}, err
	}
	return sql.NullString{String: s, Valid: true}, nil
}

func clampInt64ToInt32(n int64) int32 {
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	if n < math.MinInt32 {
		return math.MinInt32
	}
	return int32(n)
}

func sessionRowToProtocol(r sqlitegen.Session, subagents *protocol.SessionSubagents) (protocol.Session, error) {
	controller, err := parseEnum("session.controller", r.Controller, protocol.ParseSessionController)
	if err != nil {
		return protocol.Session{}, err
	}
	var role *protocol.AgentRole
	if r.Role.Valid {
		rv, err := parseEnum("session.role", r.Role.String, protocol.ParseAgentRole)
		if err != nil {
			return protocol.Session{}, err
		}
		role = &rv
	}
	var mode *protocol.SessionMode
	if r.Mode.Valid {
		mv, err := parseEnum("session.mode", r.Mode.String, protocol.ParseSessionMode)
		if err != nil {
			return protocol.Session{}, err
		}
		mode = &mv
	}
	policy, err := db.DecodeJSON[protocol.ExecutionPolicy](r.Policy)
	if err != nil {
		return protocol.Session{}, errCustom("corrupt session.policy JSON: " + err.Error())
	}
	if r.PermissionMode.Valid && strings.TrimSpace(r.PermissionMode.String) != "" {
		if pm, ok := protocol.ParseSessionPermissionMode(r.PermissionMode.String); ok {
			policy.PermissionMode = pm
		}
	}
	bindings, err := db.DecodeJSON[[]protocol.ContextRef](r.Bindings)
	if err != nil {
		return protocol.Session{}, errCustom("corrupt session.bindings JSON: " + err.Error())
	}
	var lastRun *protocol.LastRun
	if r.LastRun.Valid {
		lr, err := db.DecodeJSON[protocol.LastRun](r.LastRun.String)
		if err != nil {
			return protocol.Session{}, errCustom("corrupt session.last_run JSON: " + err.Error())
		}
		lastRun = &lr
	}
	var spent *protocol.Spent
	if r.Spent.Valid {
		sp, err := db.DecodeJSON[protocol.Spent](r.Spent.String)
		if err != nil {
			return protocol.Session{}, errCustom("corrupt session.spent JSON: " + err.Error())
		}
		spent = &sp
	}
	var toolConns *[]protocol.ToolConnection
	if r.ToolConnections.Valid {
		tc, err := db.DecodeJSON[[]protocol.ToolConnection](r.ToolConnections.String)
		if err != nil {
			return protocol.Session{}, errCustom("corrupt session.tool_connections JSON: " + err.Error())
		}
		toolConns = &tc
	}
	phase, err := db.DecodeJSON[protocol.Phase](r.Phase)
	if err != nil {
		return protocol.Session{}, errCustom("corrupt session.phase JSON: " + err.Error())
	}
	return protocol.Session{
		Id: r.ID, Controller: controller, Role: role,
		Subject: readSessionSubject(r.OwnerType, r.OwnerID), Mode: mode,
		Name: r.Name, Profile: optStringPtr(r.Profile), Runtime: r.Runtime, Brief: r.Brief,
		Cwd: optStringPtr(r.Cwd), Policy: policy, Bindings: bindings, HiredAt: r.HiredAt,
		Runs: r.Runs, LastRun: lastRun, Spent: spent, Subagents: subagents,
		ToolConnections: toolConns, Machine: optStringPtr(r.Machine), Phase: phase,
	}, nil
}

func latestSubagentsForSessionsImpl(ctx context.Context, exec db.Executor, ids []string) (map[string]protocol.SessionSubagents, error) {
	out := make(map[string]protocol.SessionSubagents)
	if len(ids) == 0 {
		return out, nil
	}
	q := sqliteQ(exec)
	if len(ids) == 1 {
		raw, err := q.SessionLatestSubagentsOne(ctx, ids[0])
		if db.IsNotFound(err) {
			return out, nil
		}
		if err != nil {
			return nil, wrapErr("session.latest_subagents.one", err)
		}
		if raw.Valid {
			sub, err := db.DecodeJSON[protocol.SessionSubagents](raw.String)
			if err != nil {
				return nil, errCustom("corrupt session_run.subagent_summary JSON: " + err.Error())
			}
			out[ids[0]] = sub
		}
		return out, nil
	}

	for start := 0; start < len(ids); start += MaxSQLBindParams {
		chunk := ids[start:min(start+MaxSQLBindParams, len(ids))]
		rows, err := q.SessionLatestSubagentsBatch(ctx, chunk)
		if err != nil {
			return nil, wrapErr("session.latest_subagents.batch", err)
		}
		for _, r := range rows {
			if !r.SubagentSummary.Valid {
				continue
			}
			sub, err := db.DecodeJSON[protocol.SessionSubagents](r.SubagentSummary.String)
			if err != nil {
				return nil, errCustom("corrupt session_run.subagent_summary JSON: " + err.Error())
			}
			out[r.Session] = sub
		}
	}
	return out, nil
}

func findSessionByDepartedImpl(ctx context.Context, exec db.Executor, id string, departed bool, cache *subagentSummaryCache) (*protocol.Session, error) {
	row, err := sqliteQ(exec).SessionGetByDeparted(ctx, sqlitegen.SessionGetByDepartedParams{Departed: departed, ID: id})
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.find", err)
	}
	items, err := hydrateSessionRowsCached(ctx, exec, []sqlitegen.Session{row}, cache)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

func putSessionImpl(ctx context.Context, exec db.Executor, s *protocol.Session, departed bool) error {
	ownerType, ownerID := sessionOwnerParts(s)
	var roleStr, modeStr *string
	if s.Role != nil {
		v := string(*s.Role)
		roleStr = &v
	}
	if s.Mode != nil {
		v := string(*s.Mode)
		modeStr = &v
	}
	bindings := s.Bindings
	if bindings == nil {
		bindings = []protocol.ContextRef{}
	}
	policyJSON, err := encodeJSONString(s.Policy)
	if err != nil {
		return wrapErr("session.put", err)
	}
	bindingsJSON, err := encodeJSONString(bindings)
	if err != nil {
		return wrapErr("session.put", err)
	}
	lastRunJSON, err := encodeOptJSONNullString(s.LastRun)
	if err != nil {
		return wrapErr("session.put", err)
	}
	spentJSON, err := encodeOptJSONNullString(s.Spent)
	if err != nil {
		return wrapErr("session.put", err)
	}
	toolConnsJSON, err := encodeOptJSONNullString(s.ToolConnections)
	if err != nil {
		return wrapErr("session.put", err)
	}
	phaseJSON, err := encodeJSONString(s.Phase)
	if err != nil {
		return wrapErr("session.put", err)
	}

	p := sqlitegen.SessionUpsertParams{
		ID: s.Id, Controller: string(s.Controller), Role: nullString(roleStr),
		Name: s.Name, Profile: nullString(s.Profile), Runtime: s.Runtime,
		Brief: s.Brief, Cwd: nullString(s.Cwd), Policy: policyJSON,
		Bindings: bindingsJSON, HiredAt: s.HiredAt, Runs: s.Runs,
		LastRun: lastRunJSON, Spent: spentJSON, ToolConnections: toolConnsJSON,
		Machine: nullString(s.Machine), Phase: phaseJSON, Departed: departed,
		Mode: nullString(modeStr), OwnerType: nullString(ownerType), OwnerID: nullString(ownerID),
	}
	if s.Subject != nil {
		err = sqliteQ(exec).SessionUpsertWithOwner(ctx, sqlitegen.SessionUpsertWithOwnerParams(p))
	} else {
		err = sqliteQ(exec).SessionUpsert(ctx, p)
	}
	return wrapErr("session.put", err)
}

func setSessionOwnerImpl(ctx context.Context, exec db.Executor, sessionID, ownerType, ownerID string) error {
	err := sqliteQ(exec).SessionSetOwner(ctx, sqlitegen.SessionSetOwnerParams{
		OwnerType: sql.NullString{String: ownerType, Valid: true},
		OwnerID:   sql.NullString{String: ownerID, Valid: true},
		ID:        sessionID,
	})
	return wrapErr("session.set_owner", err)
}

func getManySessionsImpl(ctx context.Context, exec db.Executor, ids []string, departed bool) ([]protocol.Session, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	q := sqliteQ(exec)
	raw, err := queryChunked(ids, func(chunk []string) ([]sqlitegen.Session, error) {
		rows, err := q.SessionGetManyByDeparted(ctx, sqlitegen.SessionGetManyByDepartedParams{
			Departed: departed, Ids: chunk,
		})
		if err != nil {
			return nil, wrapErr("session.get_many", err)
		}
		return rows, nil
	})
	if err != nil {
		return nil, err
	}
	return hydrateSessionRows(ctx, exec, raw)
}

func (s *SessionRepo) All(ctx context.Context) ([]protocol.Session, error) {
	return allSessionsImpl(ctx, s.db.reader(), s.subagentCache)
}

func (s *SessionRepo) AllInTx(ctx context.Context, tx *db.Tx) ([]protocol.Session, error) {
	return allSessionsImpl(ctx, tx, nil)
}

func (s *SessionRepo) Get(ctx context.Context, id string) (*protocol.Session, error) {
	return findSessionByDepartedImpl(ctx, s.db.reader(), id, false, s.subagentCache)
}

func (s *SessionRepo) GetInTx(ctx context.Context, tx *db.Tx, id string) (*protocol.Session, error) {
	return findSessionByDepartedImpl(ctx, tx, id, false, nil)
}

func (s *SessionRepo) Past(ctx context.Context, id string) (*protocol.Session, error) {
	return findSessionByDepartedImpl(ctx, s.db.reader(), id, true, s.subagentCache)
}

func (s *SessionRepo) GetMany(ctx context.Context, ids []string) ([]protocol.Session, error) {
	return getManySessionsImpl(ctx, s.db.reader(), ids, false)
}

func (s *SessionRepo) PastMany(ctx context.Context, ids []string) ([]protocol.Session, error) {
	return getManySessionsImpl(ctx, s.db.reader(), ids, true)
}

func (s *SessionRepo) Put(ctx context.Context, sess *protocol.Session, departed bool) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskSessions, nil, func(tx *db.Tx) error {
		return putSessionImpl(ctx, tx, sess, departed)
	})
}

func (s *SessionRepo) PutInTx(ctx context.Context, tx *db.Tx, sess *protocol.Session, departed bool) error {
	if err := putSessionImpl(ctx, tx, sess, departed); err != nil {
		return err
	}
	s.db.markTxDirty(tx, protocol.SliceMaskSessions)
	return nil
}

func (s *SessionRepo) SetOwner(ctx context.Context, sessionID, ownerType, ownerID string) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskSessions, nil, func(tx *db.Tx) error {
		return setSessionOwnerImpl(ctx, tx, sessionID, ownerType, ownerID)
	})
}

func (s *SessionRepo) SetOwnerInTx(ctx context.Context, tx *db.Tx, sessionID, ownerType, ownerID string) error {
	return setSessionOwnerImpl(ctx, tx, sessionID, ownerType, ownerID)
}

func (s *SessionRepo) OwnerOf(ctx context.Context, sessionID string) (*SessionOwnerRef, error) {
	r, err := sqliteQ(s.db.reader()).SessionGetOwner(ctx, sessionID)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.owner_of", err)
	}
	if !r.OwnerType.Valid || !r.OwnerID.Valid {
		return nil, nil
	}
	return &SessionOwnerRef{OwnerType: r.OwnerType.String, OwnerID: r.OwnerID.String}, nil
}

func (s *SessionRepo) ListIssueOwnedSessionIDs(ctx context.Context) ([]SessionIssueOwner, error) {
	rows, err := sqliteQ(s.db.reader()).SessionListIssueOwnedIDs(ctx)
	if err != nil {
		return nil, wrapErr("session.list_issue_owned_session_ids", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]SessionIssueOwner, len(rows))
	for i, r := range rows {
		out[i] = SessionIssueOwner{SessionID: r.ID, IssueID: r.OwnerID.String}
	}
	return out, nil
}

func (s *SessionRepo) IDsForIssueOwners(ctx context.Context, issueIDs []string) ([]string, error) {
	if len(issueIDs) == 0 {
		return nil, nil
	}
	q := sqliteQ(s.db.reader())
	return queryChunked(issueIDs, func(chunk []string) ([]string, error) {
		nullIDs := make([]sql.NullString, len(chunk))
		for i, id := range chunk {
			nullIDs[i] = sql.NullString{String: id, Valid: true}
		}
		part, err := q.SessionIDsForIssueOwners(ctx, nullIDs)
		return part, wrapErr("session.ids_for_issue_owners", err)
	})
}

func (s *SessionRepo) ListByOwner(ctx context.Context, ownerType, ownerID string) ([]protocol.Session, error) {
	exec := s.db.reader()
	raw, err := sqliteQ(exec).SessionListByOwner(ctx, sqlitegen.SessionListByOwnerParams{
		OwnerType: sql.NullString{String: ownerType, Valid: true},
		OwnerID:   sql.NullString{String: ownerID, Valid: true},
	})
	if err != nil {
		return nil, wrapErr("session.list_by_owner", err)
	}
	return hydrateSessionRowsCached(ctx, exec, raw, s.subagentCache)
}

func (s *SessionRepo) PutSubagentsInTx(ctx context.Context, tx *db.Tx, summary protocol.SessionSubagents) error {
	encoded, err := encodeJSONString(summary)
	if err != nil {
		return wrapErr("session.put_subagents.encode", err)
	}
	err = sqliteQ(tx).SessionPutSubagents(ctx, sqlitegen.SessionPutSubagentsParams{
		SubagentSummary: sql.NullString{String: encoded, Valid: true},
		ID:              summary.Run,
	})
	if err == nil {
		s.subagentCache.clearAll()
		tx.OnCommit(func() { s.subagentCache.clearAll() })
	}
	return wrapErr("session.put_subagents", err)
}

func decodeSessionConfig(title, model, effort, permStr sql.NullString, questions sql.NullBool) (SessionConfig, error) {
	var enabled *bool
	if questions.Valid {
		enabled = &questions.Bool
	}
	var pm *protocol.SessionPermissionMode
	if permStr.Valid {
		v, err := parseEnum("session.permission_mode", permStr.String, protocol.ParseSessionPermissionMode)
		if err != nil {
			return SessionConfig{}, err
		}
		pm = &v
	}
	return SessionConfig{
		Title: optStringPtr(title), Model: optStringPtr(model),
		Effort: optStringPtr(effort), PermissionMode: pm, UserQuestions: enabled,
	}, nil
}

func (s *SessionRepo) Config(ctx context.Context, id string) (*SessionConfig, error) {
	r, err := sqliteQ(s.db.reader()).SessionGetConfig(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.config", err)
	}
	cfg, err := decodeSessionConfig(r.Title, r.Model, r.Effort, r.PermissionMode, r.UserQuestions)
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (s *SessionRepo) Configs(ctx context.Context) (map[string]SessionConfig, error) {
	rows, err := sqliteQ(s.db.reader()).SessionListConfigs(ctx)
	if err != nil {
		return nil, wrapErr("session.configs", err)
	}
	out := make(map[string]SessionConfig)
	for _, r := range rows {
		if r.Title.Valid || r.Model.Valid || r.Effort.Valid || r.PermissionMode.Valid || r.UserQuestions.Valid {
			cfg, err := decodeSessionConfig(r.Title, r.Model, r.Effort, r.PermissionMode, r.UserQuestions)
			if err != nil {
				return nil, err
			}
			out[r.ID] = cfg
		}
	}
	return out, nil
}

func (s *SessionRepo) PutConfig(ctx context.Context, id string, cfg SessionConfig) error {
	var pmStr *string
	if cfg.PermissionMode != nil {
		v := string(*cfg.PermissionMode)
		pmStr = &v
	}
	return s.db.WriteTx(ctx, protocol.SliceMaskSessions, nil, func(tx *db.Tx) error {
		err := sqliteQ(tx).SessionPutConfig(ctx, sqlitegen.SessionPutConfigParams{
			Title: nullString(cfg.Title), Model: nullString(cfg.Model),
			Effort: nullString(cfg.Effort), PermissionMode: nullString(pmStr), UserQuestions: nullBool(cfg.UserQuestions), ID: id,
		})
		return wrapErr("session.put_config", err)
	})
}

// GetCrew returns the persisted OAR Crew snapshot for session id, or nil when none is stored.
func (s *SessionRepo) GetCrew(ctx context.Context, id string) (*protocol.SessionCrewSnapshot, error) {
	raw, err := sqliteQ(s.db.reader()).SessionGetCrewState(ctx, id)
	if db.IsNotFound(err) || !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.get_crew", err)
	}
	snap, err := db.DecodeJSON[protocol.SessionCrewSnapshot](raw.String)
	if err != nil {
		return nil, errCustom("corrupt session.crew_state JSON: " + err.Error())
	}
	return &snap, nil
}

// PutCrew persists the heterogeneous OAR Crew snapshot onto session.crew_state.
func (s *SessionRepo) PutCrew(ctx context.Context, id string, snap *protocol.SessionCrewSnapshot) error {
	var raw sql.NullString
	if snap != nil && len(snap.Members) > 0 {
		encoded, err := encodeJSONString(*snap)
		if err != nil {
			return wrapErr("session.put_crew.encode", err)
		}
		raw = sql.NullString{String: encoded, Valid: true}
	}
	return s.db.WriteTx(ctx, protocol.SliceMaskSessions, nil, func(tx *db.Tx) error {
		if err := sqliteQ(tx).SessionPutCrewState(ctx, sqlitegen.SessionPutCrewStateParams{
			CrewState: raw,
			ID:        id,
		}); err != nil {
			return wrapErr("session.put_crew", err)
		}
		return nil
	})
}

func extrasImpl(ctx context.Context, exec db.Executor) (map[string]SessionExtra, error) {
	rows, err := sqliteQ(exec).SessionListExtras(ctx)
	if err != nil {
		return nil, wrapErr("session.extras", err)
	}
	out := make(map[string]SessionExtra, len(rows))
	for _, r := range rows {
		out[r.ID] = SessionExtra{AgentSession: optStringPtr(r.AgentSession), Run: optStringPtr(r.Run)}
	}
	return out, nil
}

func (s *SessionRepo) Extras(ctx context.Context) (map[string]SessionExtra, error) {
	return extrasImpl(ctx, s.db.reader())
}

func (s *SessionRepo) ExtrasInTx(ctx context.Context, tx *db.Tx) (map[string]SessionExtra, error) {
	return extrasImpl(ctx, tx)
}

func putExtraImpl(ctx context.Context, exec db.Executor, sessionID string, extra SessionExtra) error {
	err := sqliteQ(exec).SessionPutExtra(ctx, sqlitegen.SessionPutExtraParams{
		AgentSession: nullString(extra.AgentSession), Run: nullString(extra.Run), ID: sessionID,
	})
	return wrapErr("session.put_extra", err)
}

func (s *SessionRepo) PutExtra(ctx context.Context, sessionID string, extra SessionExtra) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskSessions, nil, func(tx *db.Tx) error {
		return putExtraImpl(ctx, tx, sessionID, extra)
	})
}

func (s *SessionRepo) PutExtraInTx(ctx context.Context, tx *db.Tx, sessionID string, extra SessionExtra) error {
	return putExtraImpl(ctx, tx, sessionID, extra)
}

func removeExtraImpl(ctx context.Context, exec db.Executor, sessionID string) error {
	return wrapErr("session.remove_extra", sqliteQ(exec).SessionRemoveExtra(ctx, sessionID))
}

func (s *SessionRepo) RemoveExtra(ctx context.Context, sessionID string) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskSessions, nil, func(tx *db.Tx) error {
		return removeExtraImpl(ctx, tx, sessionID)
	})
}

func (s *SessionRepo) RemoveExtraInTx(ctx context.Context, tx *db.Tx, sessionID string) error {
	return removeExtraImpl(ctx, tx, sessionID)
}

func (s *SessionRepo) ListLiveOrRecentSessionIDs(ctx context.Context, cutoffMs int64) (map[string]struct{}, error) {
	exec := s.db.reader()
	rows, err := sqliteQ(exec).SessionListAllDepartedHiredAt(ctx)
	if err != nil {
		return nil, wrapErr("session.list_live_or_recent", err)
	}
	protected := make(map[string]struct{})
	var departed []sqlitegen.SessionListAllDepartedHiredAtRow
	var depIDs []string
	for _, r := range rows {
		if !r.Departed {
			protected[r.ID] = struct{}{}
		} else {
			departed = append(departed, r)
			depIDs = append(depIDs, r.ID)
		}
	}
	if len(departed) == 0 {
		return protected, nil
	}
	latestEnded, err := latestRunEndedBySession(ctx, exec, depIDs)
	if err != nil {
		return nil, err
	}
	for _, d := range departed {
		ts := d.HiredAt
		if end, ok := latestEnded[d.ID]; ok {
			ts = end
		}
		if ts >= cutoffMs {
			protected[d.ID] = struct{}{}
		}
	}
	return protected, nil
}
