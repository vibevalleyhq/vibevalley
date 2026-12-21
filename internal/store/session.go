package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"slices"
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

// SessionService provides SQLite persistence for sessions, runs, trajectories, telemetry,
// and unified session_inbox mailboxes.
type SessionService struct {
	db             *Database
	telemetryCache *telemetryCache
	subagentCache  *subagentSummaryCache
}

func newSessionService(d *Database) *SessionService {
	return &SessionService{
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
		Archived: optInt64Ptr(r.ArchivedAt),
	}, nil
}

func latestSubagentsForSessionsOn(ctx context.Context, exec db.Executor, ids []string) (map[string]protocol.SessionSubagents, error) {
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

func findSessionByDepartedOn(ctx context.Context, exec db.Executor, id string, departed bool, cache *subagentSummaryCache) (*protocol.Session, error) {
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

func putSessionOn(ctx context.Context, exec db.Executor, s *protocol.Session, departed bool) error {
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
		ArchivedAt: nullInt64(s.Archived),
	}
	if s.Subject != nil {
		err = sqliteQ(exec).SessionUpsertWithOwner(ctx, sqlitegen.SessionUpsertWithOwnerParams(p))
	} else {
		err = sqliteQ(exec).SessionUpsert(ctx, p)
	}
	return wrapErr("session.put", err)
}

func setSessionOwnerOn(ctx context.Context, exec db.Executor, sessionID, ownerType, ownerID string) error {
	err := sqliteQ(exec).SessionSetOwner(ctx, sqlitegen.SessionSetOwnerParams{
		OwnerType: sql.NullString{String: ownerType, Valid: true},
		OwnerID:   sql.NullString{String: ownerID, Valid: true},
		ID:        sessionID,
	})
	return wrapErr("session.set_owner", err)
}

func getManySessionsOn(ctx context.Context, exec db.Executor, ids []string, departed bool) ([]protocol.Session, error) {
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

func (s *SessionService) All(ctx context.Context) ([]protocol.Session, error) {
	return allSessionsOn(ctx, s.db.reader(), s.subagentCache)
}

func (s *SessionService) AllInTx(ctx context.Context, tx *db.Tx) ([]protocol.Session, error) {
	return allSessionsOn(ctx, tx, nil)
}

func (s *SessionService) Get(ctx context.Context, id string) (*protocol.Session, error) {
	return findSessionByDepartedOn(ctx, s.db.reader(), id, false, s.subagentCache)
}

func (s *SessionService) GetInTx(ctx context.Context, tx *db.Tx, id string) (*protocol.Session, error) {
	return findSessionByDepartedOn(ctx, tx, id, false, nil)
}

func (s *SessionService) Past(ctx context.Context, id string) (*protocol.Session, error) {
	return findSessionByDepartedOn(ctx, s.db.reader(), id, true, s.subagentCache)
}

func (s *SessionService) GetMany(ctx context.Context, ids []string) ([]protocol.Session, error) {
	return getManySessionsOn(ctx, s.db.reader(), ids, false)
}

func (s *SessionService) PastMany(ctx context.Context, ids []string) ([]protocol.Session, error) {
	return getManySessionsOn(ctx, s.db.reader(), ids, true)
}

func (s *SessionService) Put(ctx context.Context, sess *protocol.Session, departed bool) error {
	if err := putSessionOn(ctx, s.db.writer(), sess, departed); err != nil {
		return err
	}
	s.db.notifyDirty(protocol.SliceMaskSessions)
	return nil
}

func (s *SessionService) PutInTx(ctx context.Context, tx *db.Tx, sess *protocol.Session, departed bool) error {
	if err := putSessionOn(ctx, tx, sess, departed); err != nil {
		return err
	}
	s.db.markTxDirty(tx, protocol.SliceMaskSessions)
	return nil
}

func (s *SessionService) SetOwner(ctx context.Context, sessionID, ownerType, ownerID string) error {
	return setSessionOwnerOn(ctx, s.db.writer(), sessionID, ownerType, ownerID)
}

// SetArchived marks or clears the archived_at timestamp on a session and dirties SessionsSlice.
func (s *SessionService) SetArchived(ctx context.Context, sessionID string, archivedAt *int64) error {
	if err := sqliteQ(s.db.writer()).SessionSetArchived(ctx, sqlitegen.SessionSetArchivedParams{
		ArchivedAt: nullInt64(archivedAt),
		ID:         sessionID,
	}); err != nil {
		return wrapErr("session.set_archived", err)
	}
	s.db.notifyDirty(protocol.SliceMaskSessions)
	return nil
}

func (s *SessionService) SetOwnerInTx(ctx context.Context, tx *db.Tx, sessionID, ownerType, ownerID string) error {
	return setSessionOwnerOn(ctx, tx, sessionID, ownerType, ownerID)
}

func (s *SessionService) OwnerOf(ctx context.Context, sessionID string) (*SessionOwnerRef, error) {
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

func (s *SessionService) ListIssueOwnedSessionIDs(ctx context.Context) ([]SessionIssueOwner, error) {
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

func (s *SessionService) IDsForIssueOwners(ctx context.Context, issueIDs []string) ([]string, error) {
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

func (s *SessionService) ListByOwner(ctx context.Context, ownerType, ownerID string) ([]protocol.Session, error) {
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

func (s *SessionService) PutSubagentsInTx(ctx context.Context, tx *db.Tx, summary protocol.SessionSubagents) error {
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

func (s *SessionService) Config(ctx context.Context, id string) (*SessionConfig, error) {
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

func (s *SessionService) Configs(ctx context.Context) (map[string]SessionConfig, error) {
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

func (s *SessionService) PutConfig(ctx context.Context, id string, cfg SessionConfig) error {
	var pmStr *string
	if cfg.PermissionMode != nil {
		v := string(*cfg.PermissionMode)
		pmStr = &v
	}
	err := sqliteQ(s.db.writer()).SessionPutConfig(ctx, sqlitegen.SessionPutConfigParams{
		Title: nullString(cfg.Title), Model: nullString(cfg.Model),
		Effort: nullString(cfg.Effort), PermissionMode: nullString(pmStr), UserQuestions: nullBool(cfg.UserQuestions), ID: id,
	})
	if err != nil {
		return wrapErr("session.put_config", err)
	}
	s.db.notifyDirty(protocol.SliceMaskSessions)
	return nil
}

// GetCrew returns the persisted OAR Crew snapshot for session id, or nil when none is stored.
func (s *SessionService) GetCrew(ctx context.Context, id string) (*protocol.SessionCrewSnapshot, error) {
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
func (s *SessionService) PutCrew(ctx context.Context, id string, snap *protocol.SessionCrewSnapshot) error {
	var raw sql.NullString
	if snap != nil && len(snap.Members) > 0 {
		encoded, err := encodeJSONString(*snap)
		if err != nil {
			return wrapErr("session.put_crew.encode", err)
		}
		raw = sql.NullString{String: encoded, Valid: true}
	}
	if err := sqliteQ(s.db.writer()).SessionPutCrewState(ctx, sqlitegen.SessionPutCrewStateParams{
		CrewState: raw,
		ID:        id,
	}); err != nil {
		return wrapErr("session.put_crew", err)
	}
	return nil
}

func listRuntimeRefsOn(ctx context.Context, exec db.Executor) (map[string]SessionRuntimeRef, error) {
	rows, err := sqliteQ(exec).SessionListExtras(ctx)
	if err != nil {
		return nil, wrapErr("session.extras", err)
	}
	out := make(map[string]SessionRuntimeRef, len(rows))
	for _, r := range rows {
		out[r.ID] = SessionRuntimeRef{AgentSession: optStringPtr(r.AgentSession), Run: optStringPtr(r.Run)}
	}
	return out, nil
}

func (s *SessionService) ListRuntimeRefs(ctx context.Context) (map[string]SessionRuntimeRef, error) {
	return listRuntimeRefsOn(ctx, s.db.reader())
}

func (s *SessionService) ListRuntimeRefsInTx(ctx context.Context, tx *db.Tx) (map[string]SessionRuntimeRef, error) {
	return listRuntimeRefsOn(ctx, tx)
}

func saveRuntimeRefOn(ctx context.Context, exec db.Executor, sessionID string, extra SessionRuntimeRef) error {
	err := sqliteQ(exec).SessionPutExtra(ctx, sqlitegen.SessionPutExtraParams{
		AgentSession: nullString(extra.AgentSession), Run: nullString(extra.Run), ID: sessionID,
	})
	return wrapErr("session.put_extra", err)
}

func (s *SessionService) SaveRuntimeRef(ctx context.Context, sessionID string, extra SessionRuntimeRef) error {
	return saveRuntimeRefOn(ctx, s.db.writer(), sessionID, extra)
}

func (s *SessionService) SaveRuntimeRefInTx(ctx context.Context, tx *db.Tx, sessionID string, extra SessionRuntimeRef) error {
	return saveRuntimeRefOn(ctx, tx, sessionID, extra)
}

func clearRuntimeRefOn(ctx context.Context, exec db.Executor, sessionID string) error {
	return wrapErr("session.remove_extra", sqliteQ(exec).SessionRemoveExtra(ctx, sessionID))
}

func (s *SessionService) ClearRuntimeRef(ctx context.Context, sessionID string) error {
	return clearRuntimeRefOn(ctx, s.db.writer(), sessionID)
}

func (s *SessionService) ClearRuntimeRefInTx(ctx context.Context, tx *db.Tx, sessionID string) error {
	return clearRuntimeRefOn(ctx, tx, sessionID)
}

func (s *SessionService) ListLiveOrRecentSessionIDs(ctx context.Context, cutoffMs int64) (map[string]struct{}, error) {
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

func loadRuntimeRefOn(ctx context.Context, exec db.Executor, sessionID string) (*SessionRuntimeRef, error) {
	var (
		agentSess, run sql.NullString
		err            error
	)
	row, e := sqliteQ(exec).SessionGetExtra(ctx, sessionID)
	agentSess, run, err = row.AgentSession, row.Run, e
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.extra", err)
	}
	if !agentSess.Valid && !run.Valid {
		return &SessionRuntimeRef{}, nil
	}
	return &SessionRuntimeRef{AgentSession: optStringPtr(agentSess), Run: optStringPtr(run)}, nil
}

// Extra returns the persisted agent_session and run pointers for a single session.
func (s *SessionService) RuntimeRef(ctx context.Context, sessionID string) (*SessionRuntimeRef, error) {
	return loadRuntimeRefOn(ctx, s.db.reader(), sessionID)
}

// --- Unified session_inbox mailbox operations ---

func decodeMailboxRow(r sqlitegen.SessionInbox) (MailboxEntry, error) {
	source, err := parseEnum("session_inbox.source", r.Source, ParseMailboxSource)
	if err != nil {
		return MailboxEntry{}, err
	}
	status, err := parseEnum("session_inbox.status", r.Status, ParseMailboxStatus)
	if err != nil {
		return MailboxEntry{}, err
	}
	return MailboxEntry{
		ID: r.ID, SessionID: r.RecipientID, IdempotencyKey: r.IdempotencyKey,
		Source: source, SourceMessageID: optStringPtr(r.SourceMessageID),
		Payload: r.Payload, Status: status, CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt, Result: optStringPtr(r.Result),
	}, nil
}

func decodeMailboxRows(rows []sqlitegen.SessionInbox) ([]MailboxEntry, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]MailboxEntry, 0, len(rows))
	for _, r := range rows {
		m, err := decodeMailboxRow(r)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (s *SessionService) EnqueueMailbox(ctx context.Context, sessionID, idempotencyKey string, source MailboxSource, sourceMessageID *string, payload string, at int64) (MailboxEntry, error) {
	p := sqlitegen.SessionInsertMailboxDoNothingParams{
		RecipientID: sessionID, IdempotencyKey: idempotencyKey, Source: string(source),
		SourceMessageID: nullString(sourceMessageID), Wakes: source != MailboxSourcePassiveContext,
		Payload: payload, CreatedAt: at, UpdatedAt: at,
	}
	exec := s.db.writer()
	var (
		r   sqlitegen.SessionInbox
		err error
	)
	q := sqliteQ(exec)
	if err := q.SessionInsertMailboxDoNothing(ctx, p); err != nil {
		return MailboxEntry{}, wrapErr("session.enqueue_mailbox", err)
	}
	r, err = q.SessionGetMailboxByIdempotencyKey(ctx, idempotencyKey)
	if db.IsNotFound(err) {
		return MailboxEntry{}, errNotFound(fmt.Sprintf("inbox entry %s missing", idempotencyKey))
	}
	if err != nil {
		return MailboxEntry{}, wrapErr("session.enqueue_mailbox.fetch", err)
	}
	return decodeMailboxRow(r)
}

func (s *SessionService) WithdrawMailbox(ctx context.Context, idempotencyKey string, at int64) (bool, error) {
	p := sqlitegen.SessionWithdrawMailboxParams{UpdatedAt: at, IdempotencyKey: idempotencyKey}
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).SessionWithdrawMailbox(ctx, p)
	return n > 0, wrapErr("session.withdraw_mailbox", err)
}

func (s *SessionService) WithdrawMailboxByMessage(ctx context.Context, messageID string, at int64) (int64, error) {
	p := sqlitegen.SessionWithdrawMailboxByMessageParams{UpdatedAt: at, SourceMessageID: sql.NullString{String: messageID, Valid: true}}
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).SessionWithdrawMailboxByMessage(ctx, p)
	return n, wrapErr("session.withdraw_mailbox_by_message", err)
}

func (s *SessionService) ClaimMailboxByKey(ctx context.Context, idempotencyKey string, at int64) (bool, error) {
	p := sqlitegen.SessionClaimMailboxByKeyParams{
		At: at, LockedUntil: sql.NullInt64{Int64: at + DefaultMailboxLeaseMs, Valid: true}, IdempotencyKey: idempotencyKey,
	}
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).SessionClaimMailboxByKey(ctx, p)
	return n > 0, wrapErr("session.claim_mailbox_by_key", err)
}

func (s *SessionService) ClaimNextMailbox(ctx context.Context, sessionID string, at int64) (*MailboxEntry, error) {
	p := sqlitegen.SessionClaimNextMailboxParams{
		At: at, LockedUntil: sql.NullInt64{Int64: at + DefaultMailboxLeaseMs, Valid: true}, RecipientID: sessionID,
	}
	exec := s.db.writer()
	var (
		r   sqlitegen.SessionInbox
		err error
	)
	r, err = sqliteQ(exec).SessionClaimNextMailbox(ctx, p)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.claim_next_mailbox", err)
	}
	entry, err := decodeMailboxRow(r)
	if err != nil {
		return nil, err
	}
	return &entry, nil
}

func (s *SessionService) SettleMailbox(ctx context.Context, id int64, ok bool, result *string, at int64) error {
	status := MailboxStatusFailed
	if ok {
		status = MailboxStatusDone
	}
	p := sqlitegen.SessionSettleMailboxParams{Status: string(status), Result: nullString(result), UpdatedAt: at, ID: id}
	exec := s.db.writer()
	var err error = sqliteQ(exec).SessionSettleMailbox(ctx, p)
	return wrapErr("session.settle_mailbox", err)
}

func (s *SessionService) ListMailbox(ctx context.Context, sessionID string) ([]MailboxEntry, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.SessionInbox
		err  error
	)
	rows, err = sqliteQ(exec).SessionListMailbox(ctx, sessionID)
	if err != nil {
		return nil, wrapErr("session.list_mailbox", err)
	}
	return decodeMailboxRows(rows)
}

func (s *SessionService) DrainPassiveContext(ctx context.Context, sessionID string, at int64) ([]MailboxEntry, error) {
	p := sqlitegen.SessionDrainPassiveContextParams{UpdatedAt: at, RecipientID: sessionID}
	exec := s.db.writer()
	var (
		rows []sqlitegen.SessionInbox
		err  error
	)
	rows, err = sqliteQ(exec).SessionDrainPassiveContext(ctx, p)
	if err != nil {
		return nil, wrapErr("session.drain_passive_context", err)
	}
	items, err := decodeMailboxRows(rows)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(items, func(a, b MailboxEntry) int { return cmp.Compare(a.ID, b.ID) })
	return items, nil
}

func (s *SessionService) HasPendingIssueComments(ctx context.Context, sessionID string) (bool, error) {
	exec := s.db.reader()
	var err error
	_, err = sqliteQ(exec).SessionHasPendingIssueComments(ctx, sessionID)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, wrapErr("session.has_pending_issue_comments", err)
	}
	return true, nil
}

func (s *SessionService) ClaimPendingIssueComments(ctx context.Context, sessionID string, at int64) ([]MailboxEntry, error) {
	p := sqlitegen.SessionClaimPendingIssueCommentsParams{
		At: at, LockedUntil: sql.NullInt64{Int64: at + DefaultMailboxLeaseMs, Valid: true}, RecipientID: sessionID,
	}
	exec := s.db.writer()
	var (
		rows []sqlitegen.SessionInbox
		err  error
	)
	rows, err = sqliteQ(exec).SessionClaimPendingIssueComments(ctx, p)
	if err != nil {
		return nil, wrapErr("session.claim_pending_issue_comments", err)
	}
	items, err := decodeMailboxRows(rows)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(items, func(a, b MailboxEntry) int { return cmp.Compare(a.ID, b.ID) })
	return items, nil
}

func (s *SessionService) RequeueClaimedMailboxes(ctx context.Context, ids []int64, at int64) error {
	if len(ids) == 0 {
		return nil
	}
	exec := s.db.writer()
	chunkSize := MaxSQLBindParams - 4
	for start := 0; start < len(ids); start += chunkSize {
		chunk := ids[start:min(start+chunkSize, len(ids))]
		var err error = sqliteQ(exec).SessionRequeueClaimedMailboxes(ctx, sqlitegen.SessionRequeueClaimedMailboxesParams{
			At: at, Ids: chunk,
		})
		if err != nil {
			return wrapErr("session.requeue_claimed_mailboxes", err)
		}
	}
	return nil
}

func (s *SessionService) RecoverClaimedMailboxes(ctx context.Context, at int64) (int64, error) {
	exec := s.db.writer()
	var (
		n   int64
		err error
	)
	n, err = sqliteQ(exec).SessionRecoverClaimedMailboxes(ctx, at)
	return n, wrapErr("session.recover_claimed_mailboxes", err)
}

func (s *SessionService) PruneSettledInboxBatch(ctx context.Context, beforeMs, limit int64) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (int64, error) {
		var (
			ids []int64
			err error
		)
		ids, err = sqliteQ(tx).SessionListPrunableSettledInboxIDs(ctx, sqlitegen.SessionListPrunableSettledInboxIDsParams{
			UpdatedAt: beforeMs, Limit: limit,
		})
		if err != nil {
			return 0, wrapErr("session.prune_settled_inbox.select", err)
		}
		if len(ids) == 0 {
			return 0, nil
		}
		var total int64
		for start := 0; start < len(ids); start += defaultInChunkSize {
			chunk := ids[start:min(start+defaultInChunkSize, len(ids))]
			var n int64
			n, err = sqliteQ(tx).SessionDeleteInboxByIDs(ctx, chunk)
			if err != nil {
				return total, wrapErr("session.prune_settled_inbox.delete", err)
			}
			total += n
		}
		return total, nil
	})
	return res, err
}

// Exists checks whether a session row exists via a lightweight 1-column PK lookup
// without decoding JSON blobs or running the session_run subagent window scan.
func (s *SessionService) Exists(ctx context.Context, id string) (bool, error) {
	exec := s.db.reader()
	var err error
	_, err = sqliteQ(exec).SessionExists(ctx, id)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, wrapErr("session.exists", err)
	}
	return true, nil
}

// telemetryDirtySessionIDs filters batches to only those session IDs whose events
// affect session telemetry (llm/usage, llm/retry, run/error).
func telemetryDirtySessionIDs(batches []SessionEventBatch) []string {
	var dirty []string
	var seen map[string]struct{}
	for _, b := range batches {
		affects := false
		for i := range b.Events {
			switch b.Events[i].Type {
			case protocol.SessionEventTypeLlmUsage,
				protocol.SessionEventTypeLlmRetry,
				protocol.SessionEventTypeRunError:
				affects = true
			}
			if affects {
				break
			}
		}
		if !affects {
			continue
		}
		if len(dirty) == 0 {
			dirty = append(dirty, b.SessionID)
			continue
		}
		if seen == nil {
			seen = map[string]struct{}{dirty[0]: {}}
		}
		if _, ok := seen[b.SessionID]; !ok {
			seen[b.SessionID] = struct{}{}
			dirty = append(dirty, b.SessionID)
		}
	}
	return dirty
}

const subagentCacheCap = 1024

// subagentSummaryCache caches the latest SessionSubagents summary per session ID
// (including verified negative entries where a session has no subagent runs) so
// high-frequency Session.All / Session.Get reads skip the un-indexable
// ROW_NUMBER() OVER (PARTITION BY session ...) window sort on session_run.
type subagentSummaryCache struct {
	mu    sync.RWMutex
	known map[string]*protocol.SessionSubagents
}

func newSubagentSummaryCache() *subagentSummaryCache {
	return &subagentSummaryCache{
		known: make(map[string]*protocol.SessionSubagents, 64),
	}
}

func (c *subagentSummaryCache) invalidate(sessionID string) {
	if c == nil || sessionID == "" {
		return
	}
	c.mu.Lock()
	delete(c.known, sessionID)
	c.mu.Unlock()
}

func (c *subagentSummaryCache) clearAll() {
	if c == nil {
		return
	}
	c.mu.Lock()
	clear(c.known)
	c.mu.Unlock()
}

func (c *subagentSummaryCache) lookup(ids []string) (hits map[string]*protocol.SessionSubagents, missing []string) {
	if c == nil || len(ids) == 0 {
		return nil, ids
	}
	c.mu.RLock()
	for _, id := range ids {
		if val, ok := c.known[id]; ok {
			if val != nil {
				if hits == nil {
					hits = make(map[string]*protocol.SessionSubagents, len(ids))
				}
				cp := *val
				hits[id] = &cp
			}
		} else {
			missing = append(missing, id)
		}
	}
	c.mu.RUnlock()
	return hits, missing
}

func (c *subagentSummaryCache) fill(queried []string, found map[string]protocol.SessionSubagents) {
	if c == nil || len(queried) == 0 {
		return
	}
	c.mu.Lock()
	if len(c.known)+len(queried) > subagentCacheCap {
		clear(c.known)
	}
	for _, id := range queried {
		if sub, ok := found[id]; ok {
			cp := sub
			c.known[id] = &cp
		} else {
			c.known[id] = nil
		}
	}
	c.mu.Unlock()
}

func hydrateSessionRows(ctx context.Context, exec db.Executor, raw []sqlitegen.Session) ([]protocol.Session, error) {
	return hydrateSessionRowsCached(ctx, exec, raw, nil)
}

func hydrateSessionRowsCached(ctx context.Context, exec db.Executor, raw []sqlitegen.Session, cache *subagentSummaryCache) ([]protocol.Session, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	ids := make([]string, len(raw))
	for i, r := range raw {
		ids[i] = r.ID
	}

	var hits map[string]*protocol.SessionSubagents
	var missing []string
	if cache != nil {
		hits, missing = cache.lookup(ids)
	} else {
		missing = ids
	}

	var fetched map[string]protocol.SessionSubagents
	if len(missing) > 0 {
		var err error
		fetched, err = latestSubagentsForSessionsOn(ctx, exec, missing)
		if err != nil {
			return nil, err
		}
		if cache != nil {
			cache.fill(missing, fetched)
		}
	}

	out := make([]protocol.Session, 0, len(raw))
	for _, r := range raw {
		var subPtr *protocol.SessionSubagents
		if hits != nil {
			if sub, ok := hits[r.ID]; ok && sub != nil {
				v := *sub
				subPtr = &v
			}
		}
		if subPtr == nil && fetched != nil {
			if sub, ok := fetched[r.ID]; ok {
				v := sub
				subPtr = &v
			}
		}
		s, err := sessionRowToProtocol(r, subPtr)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func allSessionsOn(ctx context.Context, exec db.Executor, cache *subagentSummaryCache) ([]protocol.Session, error) {
	var raw []sqlitegen.Session
	var err error
	raw, err = sqliteQ(exec).SessionListActive(ctx)
	if err != nil {
		return nil, wrapErr("session.all", err)
	}
	return hydrateSessionRowsCached(ctx, exec, raw, cache)
}

// RunPgid pairs a session_run ID with its OS process group ID.
type RunPgid struct {
	RunID string
	Pgid  uint32
}

func decodeSessionRunRow(r sqlitegen.SessionRun) (protocol.Run, error) {
	trig, err := db.DecodeJSON[protocol.RunTrigger](r.TriggeredBy)
	if err != nil {
		return protocol.Run{}, errCustom("corrupt session_run.triggered_by JSON: " + err.Error())
	}
	heard, err := db.DecodeJSON[[]string](r.Heard)
	if err != nil {
		return protocol.Run{}, errCustom("corrupt session_run.heard JSON: " + err.Error())
	}
	var outcome *protocol.Outcome
	if r.Outcome.Valid {
		ov, err := parseEnum("session_run.outcome", r.Outcome.String, protocol.ParseOutcome)
		if err != nil {
			return protocol.Run{}, err
		}
		outcome = &ov
	}
	var spent *protocol.Spent
	if r.Spent.Valid {
		sp, err := db.DecodeJSON[protocol.Spent](r.Spent.String)
		if err != nil {
			return protocol.Run{}, errCustom("corrupt session_run.spent JSON: " + err.Error())
		}
		spent = &sp
	}
	var sub *protocol.SessionSubagents
	if r.SubagentSummary.Valid {
		sb, err := db.DecodeJSON[protocol.SessionSubagents](r.SubagentSummary.String)
		if err != nil {
			return protocol.Run{}, errCustom("corrupt session_run.subagent_summary JSON: " + err.Error())
		}
		sub = &sb
	}
	var fix *protocol.Missing
	if r.Fix.Valid {
		fv, err := parseEnum("session_run.fix", r.Fix.String, protocol.ParseMissing)
		if err != nil {
			return protocol.Run{}, err
		}
		fix = &fv
	}
	return protocol.Run{
		NeedsReconciliation: r.NeedsReconciliation, Id: r.ID, Session: r.Session,
		Subagents: sub, TriggeredBy: trig, Heard: heard, StartedAt: r.StartedAt,
		EndedAt: optInt64Ptr(r.EndedAt), Outcome: outcome, Summary: r.Summary,
		Spent: spent, Fix: fix,
	}, nil
}

func (s *SessionService) ClearRunInTx(ctx context.Context, tx *db.Tx, sessionID, runID string) error {
	err := sqliteQ(tx).SessionClearRun(ctx, sqlitegen.SessionClearRunParams{
		ID: sessionID, Run: sql.NullString{String: runID, Valid: true},
	})
	return wrapErr("session.clear_run", err)
}

func (s *SessionService) ActiveRunInTx(ctx context.Context, tx *db.Tx, sessionID, runID, root string) (bool, error) {
	_, err := sqliteQ(tx).SessionHasActiveRun(ctx, sqlitegen.SessionHasActiveRunParams{
		ID: sessionID, Run: sql.NullString{String: runID, Valid: true},
		AgentSession: sql.NullString{String: root, Valid: true},
	})
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, wrapErr("session.active_run", err)
	}
	return true, nil
}

func findRunOn(ctx context.Context, exec db.Executor, id string) (*protocol.Run, error) {
	r, err := sqliteQ(exec).SessionGetRun(ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.run", err)
	}
	run, err := decodeSessionRunRow(r)
	if err != nil {
		return nil, err
	}
	return &run, nil
}

func (s *SessionService) Run(ctx context.Context, id string) (*protocol.Run, error) {
	return findRunOn(ctx, s.db.reader(), id)
}

func (s *SessionService) RunInTx(ctx context.Context, tx *db.Tx, id string) (*protocol.Run, error) {
	return findRunOn(ctx, tx, id)
}

func (s *SessionService) RunsForSessions(ctx context.Context, sessionIDs []string) ([]protocol.Run, error) {
	if len(sessionIDs) == 0 {
		return nil, nil
	}
	q := sqliteQ(s.db.reader())
	all, err := queryChunked(sessionIDs, func(chunk []string) ([]protocol.Run, error) {
		rows, err := q.SessionListRunsForSessions(ctx, chunk)
		if err != nil {
			return nil, wrapErr("session.runs_for_sessions", err)
		}
		out := make([]protocol.Run, 0, len(rows))
		for _, r := range rows {
			run, err := decodeSessionRunRow(r)
			if err != nil {
				return nil, err
			}
			out = append(out, run)
		}
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(all, func(a, b protocol.Run) int {
		return cmp.Or(
			cmp.Compare(a.StartedAt, b.StartedAt),
			cmp.Compare(len(a.Id), len(b.Id)),
			cmp.Compare(a.Id, b.Id),
		)
	})
	return all, nil
}

func (s *SessionService) PutRunInTx(ctx context.Context, tx *db.Tx, r protocol.Run) error {
	heard := r.Heard
	if heard == nil {
		heard = []string{}
	}
	trigJSON, err := encodeJSONString(r.TriggeredBy)
	if err != nil {
		return wrapErr("session.put_run", err)
	}
	heardJSON, err := encodeJSONString(heard)
	if err != nil {
		return wrapErr("session.put_run", err)
	}
	spentJSON, err := encodeOptJSONNullString(r.Spent)
	if err != nil {
		return wrapErr("session.put_run", err)
	}
	var outcomeStr, fixStr *string
	if r.Outcome != nil {
		v := string(*r.Outcome)
		outcomeStr = &v
	}
	if r.Fix != nil {
		v := string(*r.Fix)
		fixStr = &v
	}
	err = sqliteQ(tx).SessionUpsertRun(ctx, sqlitegen.SessionUpsertRunParams{
		ID: r.Id, Session: r.Session, TriggeredBy: trigJSON, Heard: heardJSON,
		StartedAt: r.StartedAt, EndedAt: nullInt64(r.EndedAt), Outcome: nullString(outcomeStr),
		Summary: r.Summary, Spent: spentJSON, NeedsReconciliation: r.NeedsReconciliation,
		Fix: nullString(fixStr),
	})
	if err == nil {
		s.subagentCache.invalidate(r.Session)
		sid := r.Session
		tx.OnCommit(func() { s.subagentCache.invalidate(sid) })
	}
	return wrapErr("session.put_run", err)
}

func (s *SessionService) SetRunPgid(ctx context.Context, runID string, pgid *uint32) error {
	var val sql.NullInt64
	if pgid != nil {
		val = sql.NullInt64{Int64: int64(*pgid), Valid: true}
	}
	err := sqliteQ(s.db.writer()).SessionSetRunPgid(ctx, sqlitegen.SessionSetRunPgidParams{Pgid: val, ID: runID})
	return wrapErr("update session_run.pgid", err)
}

func (s *SessionService) ActiveRunPgids(ctx context.Context) ([]RunPgid, error) {
	rows, err := sqliteQ(s.db.reader()).SessionListActiveRunPgids(ctx)
	if err != nil {
		return nil, wrapErr("session.active_run_pgids", err)
	}
	var out []RunPgid
	for _, r := range rows {
		if r.Pgid.Valid && r.Pgid.Int64 >= 0 && r.Pgid.Int64 <= math.MaxUint32 {
			out = append(out, RunPgid{RunID: r.ID, Pgid: uint32(r.Pgid.Int64)})
		}
	}
	return out, nil
}

func latestRunEndedBySession(ctx context.Context, exec db.Executor, sessionIDs []string) (map[string]int64, error) {
	out := make(map[string]int64)
	if len(sessionIDs) == 0 {
		return out, nil
	}
	q := sqliteQ(exec)
	for start := 0; start < len(sessionIDs); start += MaxSQLBindParams {
		chunk := sessionIDs[start:min(start+MaxSQLBindParams, len(sessionIDs))]
		rows, err := q.SessionListRunTimestampsForSessions(ctx, chunk)
		if err != nil {
			return nil, wrapErr("session.latest_run_ended", err)
		}
		for _, r := range rows {
			ts := r.StartedAt
			if r.EndedAt.Valid {
				ts = r.EndedAt.Int64
			}
			if prev, ok := out[r.Session]; !ok || ts > prev {
				out[r.Session] = ts
			}
		}
	}
	return out, nil
}

func readSessionSubject(ownerType, ownerID sql.NullString) *protocol.SessionSubject {
	if !ownerType.Valid || !ownerID.Valid {
		return nil
	}
	switch ownerType.String {
	case "issue":
		s := protocol.SessionSubjectIssue(ownerID.String)
		return &s
	case "channel":
		s := protocol.SessionSubjectChannel(ownerID.String)
		return &s
	case "workspace":
		if pid, ok := strings.CutPrefix(ownerID.String, "project:"); ok && pid != "" {
			s := protocol.SessionSubjectProject(pid)
			return &s
		}
		s := protocol.SessionSubjectWorkspace(ownerID.String)
		return &s
	case "project":
		s := protocol.SessionSubjectProject(ownerID.String)
		return &s
	case "orchestrator":
		s := protocol.SessionSubjectOrchestrator(ownerID.String)
		return &s
	default:
		return nil
	}
}

func sessionOwnerParts(s *protocol.Session) (*string, *string) {
	if s.Subject != nil {
		switch s.Subject.Kind {
		case protocol.SessionSubjectKindIssue:
			return new("issue"), new(s.Subject.Id)
		case protocol.SessionSubjectKindChannel:
			return new("channel"), new(s.Subject.Id)
		case protocol.SessionSubjectKindWorkspace:
			return new("workspace"), new(s.Subject.Repo)
		case protocol.SessionSubjectKindProject:
			return new("workspace"), new("project:" + s.Subject.Id)
		case protocol.SessionSubjectKindOrchestrator:
			return new("orchestrator"), new(s.Subject.AgentId)
		}
	}
	if s.Role != nil && *s.Role == protocol.AgentRoleOrchestrator {
		if s.Profile != nil {
			return new("orchestrator"), new(*s.Profile)
		}
		return new("orchestrator"), new(s.Id)
	}
	if len(s.Bindings) > 0 && s.Bindings[0].Kind == protocol.ContextRefKindChannel {
		return new("channel"), new(s.Bindings[0].Id)
	}
	if s.Controller == protocol.SessionControllerUser {
		if s.Cwd != nil {
			return new("workspace"), new(*s.Cwd)
		}
		return new("workspace"), new(s.Id)
	}
	return nil, nil
}
