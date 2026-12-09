package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"sort"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/cache"
	"vibevalley.dev/vibevalley/kit/db"
	sqlitegen "vibevalley.dev/vibevalley/pkg/db/sqlite/generated"
)

// DefaultMailboxLeaseMs is the default crash-recovery lease duration for claimed session_inbox rows (5 minutes).
const DefaultMailboxLeaseMs = 5 * 60 * 1000

const telemetryCacheCap = 512

type SessionConfig = protocol.SessionConfig
type SessionExtra = protocol.SessionExtra
type MailboxSource = protocol.MailboxSource

const (
	MailboxSourceChannel             = protocol.MailboxSourceChannel
	MailboxSourceWorkspaceUser       = protocol.MailboxSourceWorkspaceUser
	MailboxSourceChannelDirect       = protocol.MailboxSourceChannelDirect
	MailboxSourceChannelOrchestrator = protocol.MailboxSourceChannelOrchestrator
	MailboxSourceIssueComment        = protocol.MailboxSourceIssueComment
	MailboxSourcePassiveContext      = protocol.MailboxSourcePassiveContext
)

func ParseMailboxSource(s string) (MailboxSource, bool) { return protocol.ParseMailboxSource(s) }

type MailboxStatus = protocol.MailboxStatus

const (
	MailboxStatusPending   = protocol.MailboxStatusPending
	MailboxStatusClaimed   = protocol.MailboxStatusClaimed
	MailboxStatusDone      = protocol.MailboxStatusDone
	MailboxStatusWithdrawn = protocol.MailboxStatusWithdrawn
	MailboxStatusFailed    = protocol.MailboxStatusFailed
)

func ParseMailboxStatus(s string) (MailboxStatus, bool) { return protocol.ParseMailboxStatus(s) }

type MailboxEntry = protocol.MailboxEntry

// SessionEventBatch pairs a session ID with events to batch-upsert atomically.
type SessionEventBatch struct {
	SessionID string
	Events    []protocol.SessionEvent
}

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

// RunPgid pairs a session_run ID with its OS process group ID.
type RunPgid struct {
	RunID string
	Pgid  uint32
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

// SessionService provides dual-backend persistence for sessions, runs, trajectories, telemetry,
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

func clampInt64ToInt32(n int64) int32 {
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	if n < math.MinInt32 {
		return math.MinInt32
	}
	return int32(n)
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
		s := protocol.SessionSubjectWorkspace(ownerID.String)
		return &s
	case "orchestrator":
		s := protocol.SessionSubjectOrchestrator(ownerID.String)
		return &s
	default:
		return nil
	}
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
	if len(ids) == 1 {
		var (
			raw sql.NullString
			err error
		)
		if isPostgres(exec) {
			raw, err = pgSessionLatestSubagentsOne(ctx, exec, ids[0])
		} else {
			raw, err = sqliteQ(exec).SessionLatestSubagentsOne(ctx, ids[0])
		}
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
		var (
			rows []sqlitegen.SessionLatestSubagentsBatchRow
			err  error
		)
		if isPostgres(exec) {
			rows, err = pgSessionLatestSubagentsBatch(ctx, exec, chunk)
		} else {
			rows, err = sqliteQ(exec).SessionLatestSubagentsBatch(ctx, chunk)
		}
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
	p := sqlitegen.SessionGetByDepartedParams{Departed: departed, ID: id}
	var (
		row sqlitegen.Session
		err error
	)
	if isPostgres(exec) {
		row, err = pgSessionGetByDeparted(ctx, exec, p)
	} else {
		row, err = sqliteQ(exec).SessionGetByDeparted(ctx, p)
	}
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

func sessionOwnerParts(s *protocol.Session) (*string, *string) {
	if s.Subject != nil {
		switch s.Subject.Kind {
		case protocol.SessionSubjectKindIssue:
			return strPtr("issue"), strPtr(s.Subject.Id)
		case protocol.SessionSubjectKindChannel:
			return strPtr("channel"), strPtr(s.Subject.Id)
		case protocol.SessionSubjectKindWorkspace:
			return strPtr("workspace"), strPtr(s.Subject.Repo)
		case protocol.SessionSubjectKindOrchestrator:
			return strPtr("orchestrator"), strPtr(s.Subject.AgentId)
		}
	}
	if s.Role != nil && *s.Role == protocol.AgentRoleOrchestrator {
		if s.Profile != nil {
			return strPtr("orchestrator"), strPtr(*s.Profile)
		}
		return strPtr("orchestrator"), strPtr(s.Id)
	}
	if len(s.Bindings) > 0 && s.Bindings[0].Kind == protocol.ContextRefKindChannel {
		return strPtr("channel"), strPtr(s.Bindings[0].Id)
	}
	if s.Controller == protocol.SessionControllerUser {
		if s.Cwd != nil {
			return strPtr("workspace"), strPtr(*s.Cwd)
		}
		return strPtr("workspace"), strPtr(s.Id)
	}
	return nil, nil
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
	if isPostgres(exec) {
		err = pgSessionUpsert(ctx, exec, p, s.Subject != nil)
	} else if s.Subject != nil {
		err = sqliteQ(exec).SessionUpsertWithOwner(ctx, sqlitegen.SessionUpsertWithOwnerParams(p))
	} else {
		err = sqliteQ(exec).SessionUpsert(ctx, p)
	}
	return wrapErr("session.put", err)
}

func setSessionOwnerImpl(ctx context.Context, exec db.Executor, sessionID, ownerType, ownerID string) error {
	p := sqlitegen.SessionSetOwnerParams{
		OwnerType: sql.NullString{String: ownerType, Valid: true},
		OwnerID:   sql.NullString{String: ownerID, Valid: true},
		ID:        sessionID,
	}
	var err error
	if isPostgres(exec) {
		err = pgSessionSetOwner(ctx, exec, p)
	} else {
		err = sqliteQ(exec).SessionSetOwner(ctx, p)
	}
	return wrapErr("session.set_owner", err)
}

func getManySessionsImpl(ctx context.Context, exec db.Executor, ids []string, departed bool) ([]protocol.Session, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	raw, err := queryChunked(ids, func(chunk []string) ([]sqlitegen.Session, error) {
		var (
			rows []sqlitegen.Session
			err  error
		)
		if isPostgres(exec) {
			rows, err = pgSessionGetManyByDeparted(ctx, exec, departed, chunk)
		} else {
			rows, err = sqliteQ(exec).SessionGetManyByDeparted(ctx, sqlitegen.SessionGetManyByDepartedParams{
				Departed: departed, Ids: chunk,
			})
		}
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

func (s *SessionService) All(ctx context.Context) ([]protocol.Session, error) {
	return allSessionsImpl(ctx, s.db.reader(), s.subagentCache)
}
func (s *SessionService) AllInTx(ctx context.Context, tx *db.Tx) ([]protocol.Session, error) {
	return allSessionsImpl(ctx, tx, nil)
}
func (s *SessionService) Get(ctx context.Context, id string) (*protocol.Session, error) {
	return findSessionByDepartedImpl(ctx, s.db.reader(), id, false, s.subagentCache)
}
func (s *SessionService) GetInTx(ctx context.Context, tx *db.Tx, id string) (*protocol.Session, error) {
	return findSessionByDepartedImpl(ctx, tx, id, false, nil)
}
func (s *SessionService) Past(ctx context.Context, id string) (*protocol.Session, error) {
	return findSessionByDepartedImpl(ctx, s.db.reader(), id, true, s.subagentCache)
}
func (s *SessionService) GetMany(ctx context.Context, ids []string) ([]protocol.Session, error) {
	return getManySessionsImpl(ctx, s.db.reader(), ids, false)
}
func (s *SessionService) PastMany(ctx context.Context, ids []string) ([]protocol.Session, error) {
	return getManySessionsImpl(ctx, s.db.reader(), ids, true)
}
func (s *SessionService) Put(ctx context.Context, sess *protocol.Session, departed bool) error {
	return putSessionImpl(ctx, s.db.writer(), sess, departed)
}
func (s *SessionService) PutInTx(ctx context.Context, tx *db.Tx, sess *protocol.Session, departed bool) error {
	return putSessionImpl(ctx, tx, sess, departed)
}
func (s *SessionService) SetOwner(ctx context.Context, sessionID, ownerType, ownerID string) error {
	return setSessionOwnerImpl(ctx, s.db.writer(), sessionID, ownerType, ownerID)
}
func (s *SessionService) SetOwnerInTx(ctx context.Context, tx *db.Tx, sessionID, ownerType, ownerID string) error {
	return setSessionOwnerImpl(ctx, tx, sessionID, ownerType, ownerID)
}

func (s *SessionService) OwnerOf(ctx context.Context, sessionID string) (*SessionOwnerRef, error) {
	exec := s.db.reader()
	var (
		r   sqlitegen.SessionGetOwnerRow
		err error
	)
	if isPostgres(exec) {
		r, err = pgSessionGetOwner(ctx, exec, sessionID)
	} else {
		r, err = sqliteQ(exec).SessionGetOwner(ctx, sessionID)
	}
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
	exec := s.db.reader()
	var (
		rows []sqlitegen.SessionListIssueOwnedIDsRow
		err  error
	)
	if isPostgres(exec) {
		rows, err = pgSessionListIssueOwnedIDs(ctx, exec)
	} else {
		rows, err = sqliteQ(exec).SessionListIssueOwnedIDs(ctx)
	}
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
	exec := s.db.reader()
	return queryChunked(issueIDs, func(chunk []string) ([]string, error) {
		if isPostgres(exec) {
			part, err := pgSessionIDsForIssueOwners(ctx, exec, chunk)
			return part, wrapErr("session.ids_for_issue_owners", err)
		}
		nullIDs := make([]sql.NullString, len(chunk))
		for i, id := range chunk {
			nullIDs[i] = sql.NullString{String: id, Valid: true}
		}
		part, err := sqliteQ(exec).SessionIDsForIssueOwners(ctx, nullIDs)
		return part, wrapErr("session.ids_for_issue_owners", err)
	})
}

func (s *SessionService) ListByOwner(ctx context.Context, ownerType, ownerID string) ([]protocol.Session, error) {
	p := sqlitegen.SessionListByOwnerParams{
		OwnerType: sql.NullString{String: ownerType, Valid: true},
		OwnerID:   sql.NullString{String: ownerID, Valid: true},
	}
	exec := s.db.reader()
	var (
		raw []sqlitegen.Session
		err error
	)
	if isPostgres(exec) {
		raw, err = pgSessionListByOwner(ctx, exec, p)
	} else {
		raw, err = sqliteQ(exec).SessionListByOwner(ctx, p)
	}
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
	p := sqlitegen.SessionPutSubagentsParams{SubagentSummary: sql.NullString{String: encoded, Valid: true}, ID: summary.Run}
	if isPostgres(tx) {
		err = pgSessionPutSubagents(ctx, tx, p)
	} else {
		err = sqliteQ(tx).SessionPutSubagents(ctx, p)
	}
	if err == nil {
		s.subagentCache.clearAll()
		tx.OnCommit(func() { s.subagentCache.clearAll() })
	}
	return wrapErr("session.put_subagents", err)
}

func decodeSessionConfig(title, model, effort, permStr sql.NullString) (SessionConfig, error) {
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
		Effort: optStringPtr(effort), PermissionMode: pm,
	}, nil
}

func (s *SessionService) Config(ctx context.Context, id string) (*SessionConfig, error) {
	exec := s.db.reader()
	var (
		r   sqlitegen.SessionGetConfigRow
		err error
	)
	if isPostgres(exec) {
		r, err = pgSessionGetConfig(ctx, exec, id)
	} else {
		r, err = sqliteQ(exec).SessionGetConfig(ctx, id)
	}
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.config", err)
	}
	cfg, err := decodeSessionConfig(r.Title, r.Model, r.Effort, r.PermissionMode)
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (s *SessionService) Configs(ctx context.Context) (map[string]SessionConfig, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.SessionListConfigsRow
		err  error
	)
	if isPostgres(exec) {
		rows, err = pgSessionListConfigs(ctx, exec)
	} else {
		rows, err = sqliteQ(exec).SessionListConfigs(ctx)
	}
	if err != nil {
		return nil, wrapErr("session.configs", err)
	}
	out := make(map[string]SessionConfig)
	for _, r := range rows {
		if r.Title.Valid || r.Model.Valid || r.Effort.Valid || r.PermissionMode.Valid {
			cfg, err := decodeSessionConfig(r.Title, r.Model, r.Effort, r.PermissionMode)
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
	p := sqlitegen.SessionPutConfigParams{
		Title: nullString(cfg.Title), Model: nullString(cfg.Model),
		Effort: nullString(cfg.Effort), PermissionMode: nullString(pmStr), ID: id,
	}
	exec := s.db.writer()
	var err error
	if isPostgres(exec) {
		err = pgSessionPutConfig(ctx, exec, p)
	} else {
		err = sqliteQ(exec).SessionPutConfig(ctx, p)
	}
	return wrapErr("session.put_config", err)
}

func extrasImpl(ctx context.Context, exec db.Executor) (map[string]SessionExtra, error) {
	var (
		rows []sqlitegen.SessionListExtrasRow
		err  error
	)
	if isPostgres(exec) {
		rows, err = pgSessionListExtras(ctx, exec)
	} else {
		rows, err = sqliteQ(exec).SessionListExtras(ctx)
	}
	if err != nil {
		return nil, wrapErr("session.extras", err)
	}
	out := make(map[string]SessionExtra, len(rows))
	for _, r := range rows {
		out[r.ID] = SessionExtra{AgentSession: optStringPtr(r.AgentSession), Run: optStringPtr(r.Run)}
	}
	return out, nil
}

func (s *SessionService) Extras(ctx context.Context) (map[string]SessionExtra, error) {
	return extrasImpl(ctx, s.db.reader())
}
func (s *SessionService) ExtrasInTx(ctx context.Context, tx *db.Tx) (map[string]SessionExtra, error) {
	return extrasImpl(ctx, tx)
}

func putExtraImpl(ctx context.Context, exec db.Executor, sessionID string, extra SessionExtra) error {
	p := sqlitegen.SessionPutExtraParams{AgentSession: nullString(extra.AgentSession), Run: nullString(extra.Run), ID: sessionID}
	var err error
	if isPostgres(exec) {
		err = pgSessionPutExtra(ctx, exec, p)
	} else {
		err = sqliteQ(exec).SessionPutExtra(ctx, p)
	}
	return wrapErr("session.put_extra", err)
}

func (s *SessionService) PutExtra(ctx context.Context, sessionID string, extra SessionExtra) error {
	return putExtraImpl(ctx, s.db.writer(), sessionID, extra)
}
func (s *SessionService) PutExtraInTx(ctx context.Context, tx *db.Tx, sessionID string, extra SessionExtra) error {
	return putExtraImpl(ctx, tx, sessionID, extra)
}

func removeExtraImpl(ctx context.Context, exec db.Executor, sessionID string) error {
	var err error
	if isPostgres(exec) {
		err = pgSessionRemoveExtra(ctx, exec, sessionID)
	} else {
		err = sqliteQ(exec).SessionRemoveExtra(ctx, sessionID)
	}
	return wrapErr("session.remove_extra", err)
}

func (s *SessionService) RemoveExtra(ctx context.Context, sessionID string) error {
	return removeExtraImpl(ctx, s.db.writer(), sessionID)
}
func (s *SessionService) RemoveExtraInTx(ctx context.Context, tx *db.Tx, sessionID string) error {
	return removeExtraImpl(ctx, tx, sessionID)
}

func (s *SessionService) ClearRunInTx(ctx context.Context, tx *db.Tx, sessionID, runID string) error {
	p := sqlitegen.SessionClearRunParams{ID: sessionID, Run: sql.NullString{String: runID, Valid: true}}
	var err error
	if isPostgres(tx) {
		err = pgSessionClearRun(ctx, tx, p)
	} else {
		err = sqliteQ(tx).SessionClearRun(ctx, p)
	}
	return wrapErr("session.clear_run", err)
}

func (s *SessionService) ActiveRunInTx(ctx context.Context, tx *db.Tx, sessionID, runID, root string) (bool, error) {
	p := sqlitegen.SessionHasActiveRunParams{
		ID: sessionID, Run: sql.NullString{String: runID, Valid: true},
		AgentSession: sql.NullString{String: root, Valid: true},
	}
	var err error
	if isPostgres(tx) {
		err = pgSessionHasActiveRun(ctx, tx, p)
	} else {
		_, err = sqliteQ(tx).SessionHasActiveRun(ctx, p)
	}
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, wrapErr("session.active_run", err)
	}
	return true, nil
}

func findRunImpl(ctx context.Context, exec db.Executor, id string) (*protocol.Run, error) {
	var (
		r   sqlitegen.SessionRun
		err error
	)
	if isPostgres(exec) {
		r, err = pgSessionGetRun(ctx, exec, id)
	} else {
		r, err = sqliteQ(exec).SessionGetRun(ctx, id)
	}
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
	return findRunImpl(ctx, s.db.reader(), id)
}
func (s *SessionService) RunInTx(ctx context.Context, tx *db.Tx, id string) (*protocol.Run, error) {
	return findRunImpl(ctx, tx, id)
}

func (s *SessionService) RunsForSessions(ctx context.Context, sessionIDs []string) ([]protocol.Run, error) {
	if len(sessionIDs) == 0 {
		return nil, nil
	}
	exec := s.db.reader()
	all, err := queryChunked(sessionIDs, func(chunk []string) ([]protocol.Run, error) {
		var (
			rows []sqlitegen.SessionRun
			err  error
		)
		if isPostgres(exec) {
			rows, err = pgSessionListRunsForSessions(ctx, exec, chunk)
		} else {
			rows, err = sqliteQ(exec).SessionListRunsForSessions(ctx, chunk)
		}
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
	sort.Slice(all, func(i, j int) bool {
		if all[i].StartedAt != all[j].StartedAt {
			return all[i].StartedAt < all[j].StartedAt
		}
		if len(all[i].Id) != len(all[j].Id) {
			return len(all[i].Id) < len(all[j].Id)
		}
		return all[i].Id < all[j].Id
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
	p := sqlitegen.SessionUpsertRunParams{
		ID: r.Id, Session: r.Session, TriggeredBy: trigJSON, Heard: heardJSON,
		StartedAt: r.StartedAt, EndedAt: nullInt64(r.EndedAt), Outcome: nullString(outcomeStr),
		Summary: r.Summary, Spent: spentJSON, NeedsReconciliation: r.NeedsReconciliation,
		Fix: nullString(fixStr),
	}
	if isPostgres(tx) {
		err = pgSessionUpsertRun(ctx, tx, p)
	} else {
		err = sqliteQ(tx).SessionUpsertRun(ctx, p)
	}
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
	p := sqlitegen.SessionSetRunPgidParams{Pgid: val, ID: runID}
	exec := s.db.writer()
	var err error
	if isPostgres(exec) {
		err = pgSessionSetRunPgid(ctx, exec, p)
	} else {
		err = sqliteQ(exec).SessionSetRunPgid(ctx, p)
	}
	return wrapErr("update session_run.pgid", err)
}

func (s *SessionService) ActiveRunPgids(ctx context.Context) ([]RunPgid, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.SessionListActiveRunPgidsRow
		err  error
	)
	if isPostgres(exec) {
		rows, err = pgSessionListActiveRunPgids(ctx, exec)
	} else {
		rows, err = sqliteQ(exec).SessionListActiveRunPgids(ctx)
	}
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

// --- Trajectory events, telemetry folding & caching, and retention pruning ---

func applySessionTelemetry(dst *protocol.SessionTelemetry, event *protocol.SessionEvent) bool {
	touched := false
	switch event.Type {
	case protocol.SessionEventTypeLlmRetry:
		dst.LlmRetries++
		touched = true
	case protocol.SessionEventTypeRunError:
		dst.RunErrors++
		touched = true
	}
	if tok := event.Tokens; tok != nil {
		in := max(tok.Input, 0)
		cr := max(tok.CacheRead, 0)
		out := max(tok.Output, 0)
		dst.InputTokens += in
		dst.CacheReadTokens += cr
		dst.OutputTokens += out
		if tok.CacheWrite != nil && *tok.CacheWrite > 0 {
			prev := int64(0)
			if dst.CacheWriteTokens != nil {
				prev = *dst.CacheWriteTokens
			}
			v := prev + *tok.CacheWrite
			dst.CacheWriteTokens = &v
		}
		if tok.Reasoning != nil && *tok.Reasoning > 0 {
			prev := int64(0)
			if dst.ReasoningTokens != nil {
				prev = *dst.ReasoningTokens
			}
			v := prev + *tok.Reasoning
			dst.ReasoningTokens = &v
		}
		if tok.ContextUsed != nil && *tok.ContextUsed > 0 {
			v := *tok.ContextUsed
			dst.ContextUsed = &v
		} else if fb := max(in, cr); fb > 0 {
			v := fb
			dst.ContextUsed = &v
		}
		if tok.ContextWindow != nil && *tok.ContextWindow > 0 {
			v := *tok.ContextWindow
			dst.ContextWindow = &v
		}
		touched = true
	}
	return touched
}

func foldSessionTelemetry(events []protocol.SessionEvent) *protocol.SessionTelemetry {
	var dst protocol.SessionTelemetry
	any := false
	for i := range events {
		if applySessionTelemetry(&dst, &events[i]) {
			any = true
		}
	}
	if !any {
		return nil
	}
	return &dst
}

func (s *SessionService) UpsertEventsBatch(ctx context.Context, writes []SessionEventBatch) error {
	total := 0
	for _, w := range writes {
		total += len(w.Events)
	}
	if total == 0 {
		return nil
	}

	type eventKey struct {
		sessionID string
		seq       int64
	}
	indexByKey := make(map[eventKey]int, total)
	rows := make([]sqlitegen.SessionUpsertEventParams, 0, total)
	for _, w := range writes {
		for _, ev := range w.Events {
			pStr, err := encodeJSONString(ev)
			if err != nil {
				return wrapErr("session.upsert_events.encode", err)
			}
			key := eventKey{sessionID: w.SessionID, seq: ev.Seq}
			if idx, ok := indexByKey[key]; ok {
				if ev.Run != nil {
					rows[idx].RunID = nullString(ev.Run)
				}
				rows[idx].EventType = sql.NullString{String: string(ev.Type), Valid: true}
				rows[idx].Payload = pStr
			} else {
				indexByKey[key] = len(rows)
				rows = append(rows, sqlitegen.SessionUpsertEventParams{
					SessionID: w.SessionID,
					Seq:       ev.Seq,
					RunID:     nullString(ev.Run),
					EventType: sql.NullString{String: string(ev.Type), Valid: true},
					Payload:   pStr,
				})
			}
		}
	}

	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		if isPostgres(tx) {
			if err := pgSessionUpsertEvents(ctx, tx, rows); err != nil {
				return struct{}{}, wrapErr("session.upsert_events", err)
			}
			return struct{}{}, nil
		}
		q := sqliteQ(tx)
		for _, r := range rows {
			if err := q.SessionUpsertEvent(ctx, r); err != nil {
				return struct{}{}, wrapErr("session.upsert_events", err)
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		return err
	}
	if telDirty := telemetryDirtySessionIDs(writes); len(telDirty) > 0 {
		s.telemetryCache.invalidateMany(telDirty)
	}
	return nil
}

func (s *SessionService) DeleteEvents(ctx context.Context, sessionID string) error {
	exec := s.db.writer()
	var err error
	if isPostgres(exec) {
		err = pgSessionDeleteEvents(ctx, exec, sessionID)
	} else {
		err = sqliteQ(exec).SessionDeleteEvents(ctx, sessionID)
	}
	if err != nil {
		return wrapErr("session.delete_events", err)
	}
	s.telemetryCache.invalidate(sessionID)
	return nil
}

func (s *SessionService) MaxEventSeq(ctx context.Context, sessionID string) (int64, error) {
	exec := s.db.reader()
	var (
		maxSeq int64
		err    error
	)
	if isPostgres(exec) {
		maxSeq, err = pgSessionMaxEventSeq(ctx, exec, sessionID)
	} else {
		maxSeq, err = sqliteQ(exec).SessionMaxEventSeq(ctx, sessionID)
	}
	if err != nil {
		return 0, wrapErr("session.max_event_seq", err)
	}
	return maxSeq, nil
}

func decodeSessionEventPayloads(payloads []string) ([]protocol.SessionEvent, error) {
	if len(payloads) == 0 {
		return nil, nil
	}
	out := make([]protocol.SessionEvent, 0, len(payloads))
	for _, raw := range payloads {
		ev, err := db.DecodeJSON[protocol.SessionEvent](raw)
		if err != nil {
			return nil, errCustom("corrupt session_event.payload JSON: " + err.Error())
		}
		out = append(out, ev)
	}
	return out, nil
}

func (s *SessionService) listEventsDesc(ctx context.Context, sessionID, runID string, beforeSeq *int64, limit int) ([]protocol.SessionEvent, error) {
	if limit <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	var (
		payloads []string
		err      error
	)
	if isPostgres(exec) {
		payloads, err = pgSessionListEventsDesc(ctx, exec, sessionID, runID, beforeSeq, limit)
	} else {
		q := sqliteQ(exec)
		lim := int64(limit)
		switch {
		case runID != "" && beforeSeq != nil:
			payloads, err = q.SessionListEventsBeforeByRun(ctx, sqlitegen.SessionListEventsBeforeByRunParams{
				SessionID: sessionID, RunID: sql.NullString{String: runID, Valid: true}, Seq: *beforeSeq, Limit: lim,
			})
		case runID != "":
			payloads, err = q.SessionListEventsTailByRun(ctx, sqlitegen.SessionListEventsTailByRunParams{
				SessionID: sessionID, RunID: sql.NullString{String: runID, Valid: true}, Limit: lim,
			})
		case beforeSeq != nil:
			payloads, err = q.SessionListEventsBefore(ctx, sqlitegen.SessionListEventsBeforeParams{
				SessionID: sessionID, Seq: *beforeSeq, Limit: lim,
			})
		default:
			payloads, err = q.SessionListEventsTail(ctx, sqlitegen.SessionListEventsTailParams{SessionID: sessionID, Limit: lim})
		}
	}
	if err != nil {
		return nil, wrapErr("session.list_events_desc", err)
	}
	events, err := decodeSessionEventPayloads(payloads)
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(events)-1; i < j; i, j = i+1, j-1 {
		events[i], events[j] = events[j], events[i]
	}
	return events, nil
}

func (s *SessionService) ListEventsTail(ctx context.Context, sessionID, runID string, limit int) ([]protocol.SessionEvent, error) {
	return s.listEventsDesc(ctx, sessionID, runID, nil, limit)
}
func (s *SessionService) ListEventsBefore(ctx context.Context, sessionID, runID string, beforeSeq int64, limit int) ([]protocol.SessionEvent, error) {
	return s.listEventsDesc(ctx, sessionID, runID, &beforeSeq, limit)
}

func (s *SessionService) ListEventsAfter(ctx context.Context, sessionID, runID string, afterSeq int64, limit int) ([]protocol.SessionEvent, error) {
	if limit <= 0 {
		return nil, nil
	}
	exec := s.db.reader()
	var (
		payloads []string
		err      error
	)
	if isPostgres(exec) {
		payloads, err = pgSessionListEventsAfter(ctx, exec, sessionID, runID, afterSeq, limit)
	} else {
		q := sqliteQ(exec)
		lim := int64(limit)
		if runID != "" {
			payloads, err = q.SessionListEventsAfterByRun(ctx, sqlitegen.SessionListEventsAfterByRunParams{
				SessionID: sessionID, RunID: sql.NullString{String: runID, Valid: true}, Seq: afterSeq, Limit: lim,
			})
		} else {
			payloads, err = q.SessionListEventsAfter(ctx, sqlitegen.SessionListEventsAfterParams{
				SessionID: sessionID, Seq: afterSeq, Limit: lim,
			})
		}
	}
	if err != nil {
		return nil, wrapErr("session.list_events_after", err)
	}
	return decodeSessionEventPayloads(payloads)
}

// ListEventsRecentRuns returns all events covering the most recent recentRuns distinct non-empty turns
// (optionally strictly before beforeSeq), bounded by maxEvents, together with whether earlier events exist.
func (s *SessionService) ListEventsRecentRuns(ctx context.Context, sessionID string, beforeSeq *int64, recentRuns, maxEvents int) ([]protocol.SessionEvent, bool, error) {
	exec := s.db.reader()
	pg := isPostgres(exec)
	runCap := min(max(recentRuns, 1), 50)
	eventCap := min(max(maxEvents, 1), 2000)

	var spanMins []int64
	if pg {
		var err error
		spanMins, err = pgSessionListRecentRunSpanMins(ctx, exec, sessionID, beforeSeq, int32(runCap+1))
		if err != nil {
			return nil, false, wrapErr("session.list_events_recent_runs.runs", err)
		}
	} else {
		q := sqliteQ(exec)
		if beforeSeq != nil {
			rows, err := q.SessionListRecentRunSpansBefore(ctx, sqlitegen.SessionListRecentRunSpansBeforeParams{
				SessionID: sessionID, Seq: *beforeSeq, Limit: int64(runCap + 1),
			})
			if err != nil {
				return nil, false, wrapErr("session.list_events_recent_runs.runs", err)
			}
			for _, r := range rows {
				spanMins = append(spanMins, r.MinSeq)
			}
		} else {
			rows, err := q.SessionListRecentRunSpans(ctx, sqlitegen.SessionListRecentRunSpansParams{
				SessionID: sessionID, Limit: int64(runCap + 1),
			})
			if err != nil {
				return nil, false, wrapErr("session.list_events_recent_runs.runs", err)
			}
			for _, r := range rows {
				spanMins = append(spanMins, r.MinSeq)
			}
		}
	}

	if len(spanMins) == 0 {
		fallback, err := s.listEventsDesc(ctx, sessionID, "", beforeSeq, eventCap+1)
		if err != nil {
			return nil, false, err
		}
		hasMore := len(fallback) > eventCap
		if hasMore {
			fallback = fallback[len(fallback)-eventCap:]
		}
		return fallback, hasMore, nil
	}

	hasOlderRuns := len(spanMins) > runCap
	selected := min(len(spanMins), runCap)
	minSeq := int64(math.MaxInt64)
	for i := range selected {
		if spanMins[i] < minSeq {
			minSeq = spanMins[i]
		}
	}

	var (
		payloads []string
		err      error
	)
	if pg {
		payloads, err = pgSessionListEventsRangeOrFromDesc(ctx, exec, sessionID, minSeq, beforeSeq, int32(eventCap+1))
	} else {
		q := sqliteQ(exec)
		if beforeSeq != nil {
			payloads, err = q.SessionListEventsRangeDesc(ctx, sqlitegen.SessionListEventsRangeDescParams{
				SessionID: sessionID, Seq: minSeq, Seq_2: *beforeSeq, Limit: int64(eventCap + 1),
			})
		} else {
			payloads, err = q.SessionListEventsFromSeqDesc(ctx, sqlitegen.SessionListEventsFromSeqDescParams{
				SessionID: sessionID, Seq: minSeq, Limit: int64(eventCap + 1),
			})
		}
	}
	if err != nil {
		return nil, false, wrapErr("session.list_events_recent_runs.events", err)
	}
	events, err := decodeSessionEventPayloads(payloads)
	if err != nil {
		return nil, false, err
	}
	hitCap := len(events) > eventCap
	if hitCap {
		events = events[:eventCap]
	}
	for i, j := 0, len(events)-1; i < j; i, j = i+1, j-1 {
		events[i], events[j] = events[j], events[i]
	}

	hasMore := hasOlderRuns || hitCap
	if !hasMore && len(events) > 0 {
		op := sqlitegen.SessionHasOlderEventParams{SessionID: sessionID, Seq: events[0].Seq}
		var olderErr error
		if pg {
			olderErr = pgSessionHasOlderEvent(ctx, exec, op)
		} else {
			_, olderErr = sqliteQ(exec).SessionHasOlderEvent(ctx, op)
		}
		if olderErr == nil {
			hasMore = true
		} else if !db.IsNotFound(olderErr) {
			return nil, false, wrapErr("session.list_events_recent_runs.older", olderErr)
		}
	}
	return events, hasMore, nil
}

func (s *SessionService) TelemetryForSession(ctx context.Context, sessionID string) (*protocol.SessionTelemetry, error) {
	s.telemetryCache.mu.Lock()
	if hit, ok := s.telemetryCache.entries.Get(sessionID); ok {
		s.telemetryCache.mu.Unlock()
		if hit == nil {
			return nil, nil
		}
		cp := *hit
		return &cp, nil
	}
	readGen := s.telemetryCache.generation
	s.telemetryCache.mu.Unlock()

	exec := s.db.reader()
	var (
		payloads []string
		err      error
	)
	if isPostgres(exec) {
		payloads, err = pgSessionListTelemetryEvents(ctx, exec, sessionID)
	} else {
		payloads, err = sqliteQ(exec).SessionListTelemetryEvents(ctx, sessionID)
	}
	if err != nil {
		return nil, wrapErr("session.telemetry_for_session", err)
	}
	events, err := decodeSessionEventPayloads(payloads)
	if err != nil {
		return nil, err
	}
	folded := foldSessionTelemetry(events)

	s.telemetryCache.mu.Lock()
	if s.telemetryCache.generation == readGen {
		var stored *protocol.SessionTelemetry
		if folded != nil {
			cp := *folded
			stored = &cp
		}
		s.telemetryCache.entries.Insert(sessionID, stored)
	}
	s.telemetryCache.mu.Unlock()
	return folded, nil
}

func (s *SessionService) TelemetryBySessionFor(ctx context.Context, sessionIDs []string) (map[string]protocol.SessionTelemetry, error) {
	out := make(map[string]protocol.SessionTelemetry)
	if len(sessionIDs) == 0 {
		return out, nil
	}
	var missing []string
	s.telemetryCache.mu.Lock()
	for _, id := range sessionIDs {
		if hit, ok := s.telemetryCache.entries.Get(id); ok {
			if hit != nil {
				out[id] = *hit
			}
		} else {
			missing = append(missing, id)
		}
	}
	readGen := s.telemetryCache.generation
	s.telemetryCache.mu.Unlock()

	if len(missing) == 0 {
		return out, nil
	}

	exec := s.db.reader()
	fetched := make(map[string]*protocol.SessionTelemetry)
	for start := 0; start < len(missing); start += MaxSQLBindParams {
		chunk := missing[start:min(start+MaxSQLBindParams, len(missing))]
		var (
			rows []sqlitegen.SessionListTelemetryEventsForSessionsRow
			err  error
		)
		if isPostgres(exec) {
			rows, err = pgSessionListTelemetryEventsForSessions(ctx, exec, chunk)
		} else {
			rows, err = sqliteQ(exec).SessionListTelemetryEventsForSessions(ctx, chunk)
		}
		if err != nil {
			return nil, wrapErr("session.telemetry_by_session", err)
		}
		for _, r := range rows {
			ev, err := db.DecodeJSON[protocol.SessionEvent](r.Payload)
			if err != nil {
				return nil, errCustom("corrupt session_event.payload JSON: " + err.Error())
			}
			if acc, ok := fetched[r.SessionID]; ok {
				applySessionTelemetry(acc, &ev)
			} else {
				var cand protocol.SessionTelemetry
				if applySessionTelemetry(&cand, &ev) {
					fetched[r.SessionID] = &cand
				}
			}
		}
	}

	s.telemetryCache.mu.Lock()
	if s.telemetryCache.generation == readGen {
		for _, id := range missing {
			if tel, ok := fetched[id]; ok {
				cp := *tel
				s.telemetryCache.entries.Insert(id, &cp)
			} else {
				s.telemetryCache.entries.Insert(id, nil)
			}
		}
	}
	s.telemetryCache.mu.Unlock()

	for sid, tel := range fetched {
		out[sid] = *tel
	}
	return out, nil
}

func (s *SessionService) TelemetryBySession(ctx context.Context) (map[string]protocol.SessionTelemetry, error) {
	exec := s.db.reader()
	var (
		activeIDs []string
		err       error
	)
	if isPostgres(exec) {
		activeIDs, err = pgSessionListActiveIDs(ctx, exec)
	} else {
		activeIDs, err = sqliteQ(exec).SessionListActiveIDs(ctx)
	}
	if err != nil {
		return nil, wrapErr("session.telemetry_by_session.ids", err)
	}
	return s.TelemetryBySessionFor(ctx, activeIDs)
}

func latestRunEndedBySession(ctx context.Context, exec db.Executor, sessionIDs []string) (map[string]int64, error) {
	out := make(map[string]int64)
	if len(sessionIDs) == 0 {
		return out, nil
	}
	for start := 0; start < len(sessionIDs); start += MaxSQLBindParams {
		chunk := sessionIDs[start:min(start+MaxSQLBindParams, len(sessionIDs))]
		var (
			rows []sqlitegen.SessionListRunTimestampsForSessionsRow
			err  error
		)
		if isPostgres(exec) {
			rows, err = pgSessionListRunTimestampsForSessions(ctx, exec, chunk)
		} else {
			rows, err = sqliteQ(exec).SessionListRunTimestampsForSessions(ctx, chunk)
		}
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

func deleteEventsBySeqsChunked(ctx context.Context, tx *db.Tx, sid string, seqs []int64, errOp string) (int64, error) {
	var total int64
	pg := isPostgres(tx)
	for start := 0; start < len(seqs); start += defaultInChunkSize {
		chunk := seqs[start:min(start+defaultInChunkSize, len(seqs))]
		var (
			n   int64
			err error
		)
		if pg {
			n, err = pgSessionDeleteEventsBySeqs(ctx, tx, sid, chunk)
		} else {
			n, err = sqliteQ(tx).SessionDeleteEventsBySeqs(ctx, sqlitegen.SessionDeleteEventsBySeqsParams{
				SessionID: sid, Seqs: chunk,
			})
		}
		if err != nil {
			return total, wrapErr(errOp, err)
		}
		total += n
	}
	return total, nil
}

func (s *SessionService) PruneDepartedEventsBatch(ctx context.Context, beforeMs, limit int64) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	type pruneRes struct {
		deleted  int64
		sessions []string
	}
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (pruneRes, error) {
		pg := isPostgres(tx)
		var (
			departed []sqlitegen.SessionListDepartedHiredAtRow
			err      error
		)
		if pg {
			departed, err = pgSessionListDepartedHiredAt(ctx, tx)
		} else {
			departed, err = sqliteQ(tx).SessionListDepartedHiredAt(ctx)
		}
		if err != nil {
			return pruneRes{}, wrapErr("session.prune_departed.select", err)
		}
		if len(departed) == 0 {
			return pruneRes{}, nil
		}
		depIDs := make([]string, len(departed))
		for i, d := range departed {
			depIDs[i] = d.ID
		}
		latestEnded, err := latestRunEndedBySession(ctx, tx, depIDs)
		if err != nil {
			return pruneRes{}, err
		}
		var expiredIDs []string
		for _, d := range departed {
			ts := d.HiredAt
			if end, ok := latestEnded[d.ID]; ok {
				ts = end
			}
			if ts < beforeMs {
				expiredIDs = append(expiredIDs, d.ID)
			}
		}
		if len(expiredIDs) == 0 {
			return pruneRes{}, nil
		}

		remaining := limit
		bySession := make(map[string][]int64)
		chunkSize := MaxSQLBindParams - 1
		for start := 0; start < len(expiredIDs) && remaining > 0; start += chunkSize {
			chunk := expiredIDs[start:min(start+chunkSize, len(expiredIDs))]
			var (
				rows []sqlitegen.SessionListEventKeysForSessionsRow
				err  error
			)
			if pg {
				rows, err = pgSessionListEventKeysForSessions(ctx, tx, chunk, remaining)
			} else {
				rows, err = sqliteQ(tx).SessionListEventKeysForSessions(ctx, sqlitegen.SessionListEventKeysForSessionsParams{
					SessionIds: chunk, Limit: remaining,
				})
			}
			if err != nil {
				return pruneRes{}, wrapErr("session.prune_departed.events", err)
			}
			for _, r := range rows {
				bySession[r.SessionID] = append(bySession[r.SessionID], r.Seq)
				remaining--
			}
		}
		if len(bySession) == 0 {
			return pruneRes{}, nil
		}
		var total int64
		var prunedSessions []string
		for sid, seqs := range bySession {
			sidDel, err := deleteEventsBySeqsChunked(ctx, tx, sid, seqs, "session.prune_departed.delete")
			if err != nil {
				return pruneRes{}, err
			}
			if sidDel > 0 {
				total += sidDel
				prunedSessions = append(prunedSessions, sid)
			}
		}
		return pruneRes{deleted: total, sessions: prunedSessions}, nil
	})
	if err != nil {
		return 0, err
	}
	s.telemetryCache.invalidateMany(res.sessions)
	return res.deleted, nil
}

func (s *SessionService) PruneExcessActiveEventsBatch(ctx context.Context, keepPerSession, limit int64) (int64, error) {
	if keepPerSession < 0 || limit <= 0 {
		return 0, nil
	}
	type pruneRes struct {
		deleted  int64
		sessions []string
	}
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (pruneRes, error) {
		bySession := make(map[string][]int64)
		var (
			rows []sqlitegen.SessionListExcessEventKeysRow
			err  error
		)
		if isPostgres(tx) {
			rows, err = pgSessionListExcessEventKeys(ctx, tx, keepPerSession, limit)
		} else {
			rows, err = sqliteQ(tx).SessionListExcessEventKeys(ctx, sqlitegen.SessionListExcessEventKeysParams{
				KeepPerSession: keepPerSession, BatchLimit: limit,
			})
		}
		if err != nil {
			return pruneRes{}, wrapErr("session.prune_excess.select", err)
		}
		for _, r := range rows {
			bySession[r.SessionID] = append(bySession[r.SessionID], r.Seq)
		}
		var total int64
		var prunedSessions []string
		for sid, seqs := range bySession {
			n, err := deleteEventsBySeqsChunked(ctx, tx, sid, seqs, "session.prune_excess.delete")
			if err != nil {
				return pruneRes{}, err
			}
			total += n
			prunedSessions = append(prunedSessions, sid)
		}
		return pruneRes{deleted: total, sessions: prunedSessions}, nil
	})
	if err != nil {
		return 0, err
	}
	s.telemetryCache.invalidateMany(res.sessions)
	return res.deleted, nil
}

func (s *SessionService) ListLiveOrRecentSessionIDs(ctx context.Context, cutoffMs int64) (map[string]struct{}, error) {
	exec := s.db.reader()
	var (
		rows []sqlitegen.SessionListAllDepartedHiredAtRow
		err  error
	)
	if isPostgres(exec) {
		rows, err = pgSessionListAllDepartedHiredAt(ctx, exec)
	} else {
		rows, err = sqliteQ(exec).SessionListAllDepartedHiredAt(ctx)
	}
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
