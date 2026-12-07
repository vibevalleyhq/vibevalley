package storesql

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/cache"
	"vibevalley.dev/vibevalley/kit/db"
)

// DefaultMailboxLeaseMs is the default crash-recovery lease duration for claimed session_inbox rows (5 minutes).
const DefaultMailboxLeaseMs = 5 * 60 * 1000

const telemetryCacheCap = 512

// SessionConfig holds per-session model/title/effort/permission preferences stored on `session`.
type SessionConfig struct {
	Title          *string                         `json:"title,omitempty"`
	Model          *string                         `json:"model,omitempty"`
	Effort         *string                         `json:"effort,omitempty"`
	PermissionMode *protocol.SessionPermissionMode `json:"permissionMode,omitempty"`
}

// SessionExtra holds runtime session resumption pointers (`agent_session`, active `run`).
type SessionExtra struct {
	AgentSession *string `json:"agentSession,omitempty"`
	Run          *string `json:"run,omitempty"`
}

// MailboxSource categorizes session mailbox entries stored in `session_inbox`.
type MailboxSource string

const (
	MailboxSourceChannel             MailboxSource = "channel"
	MailboxSourceWorkspaceUser       MailboxSource = "workspace_user"
	MailboxSourceChannelDirect       MailboxSource = "channel_direct"
	MailboxSourceChannelOrchestrator MailboxSource = "channel_orchestrator"
	MailboxSourceIssueComment        MailboxSource = "issue_comment"
	MailboxSourcePassiveContext      MailboxSource = "passive_context"
)

func ParseMailboxSource(s string) (MailboxSource, bool) {
	switch MailboxSource(s) {
	case MailboxSourceChannel, MailboxSourceWorkspaceUser, MailboxSourceChannelDirect,
		MailboxSourceChannelOrchestrator, MailboxSourceIssueComment, MailboxSourcePassiveContext:
		return MailboxSource(s), true
	default:
		return "", false
	}
}

// MailboxStatus tracks lifecycle state for a session mailbox row in `session_inbox`.
type MailboxStatus string

const (
	MailboxStatusPending   MailboxStatus = "pending"
	MailboxStatusClaimed   MailboxStatus = "claimed"
	MailboxStatusDone      MailboxStatus = "done"
	MailboxStatusWithdrawn MailboxStatus = "withdrawn"
	MailboxStatusFailed    MailboxStatus = "failed"
)

func ParseMailboxStatus(s string) (MailboxStatus, bool) {
	switch MailboxStatus(s) {
	case MailboxStatusPending, MailboxStatusClaimed, MailboxStatusDone,
		MailboxStatusWithdrawn, MailboxStatusFailed:
		return MailboxStatus(s), true
	default:
		return "", false
	}
}

// MailboxEntry is a session-addressed work item in `session_inbox`.
type MailboxEntry struct {
	ID              int64
	SessionID       string
	IdempotencyKey  string
	Source          MailboxSource
	SourceMessageID *string
	Payload         string
	Status          MailboxStatus
	CreatedAt       int64
	UpdatedAt       int64
	Result          *string
}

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
	return &telemetryCache{
		entries: cache.NewLRU[string, *protocol.SessionTelemetry](telemetryCacheCap),
	}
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
}

func newSessionService(d *Database) *SessionService {
	return &SessionService{
		db:             d,
		telemetryCache: newTelemetryCache(),
	}
}

// --- Session queries ---

type sessionRow struct {
	id              string
	controller      string
	role            sql.NullString
	name            string
	profile         sql.NullString
	runtime         string
	brief           string
	cwd             sql.NullString
	policy          string
	bindings        string
	hiredAt         int64
	runs            int64
	lastRun         sql.NullString
	spent           sql.NullString
	toolConnections sql.NullString
	machine         sql.NullString
	phase           string
	departed        sqlBool
	title           sql.NullString
	model           sql.NullString
	effort          sql.NullString
	permissionMode  sql.NullString
	agentSession    sql.NullString
	run             sql.NullString
	mode            sql.NullString
	ownerType       sql.NullString
	ownerID         sql.NullString
}

func scanSessionRows(rows *sql.Rows) ([]sessionRow, error) {
	defer rows.Close()
	var out []sessionRow
	for rows.Next() {
		var r sessionRow
		if err := rows.Scan(
			&r.id, &r.controller, &r.role, &r.name, &r.profile, &r.runtime, &r.brief, &r.cwd,
			&r.policy, &r.bindings, &r.hiredAt, &r.runs, &r.lastRun, &r.spent,
			&r.toolConnections, &r.machine, &r.phase, &r.departed,
			&r.title, &r.model, &r.effort, &r.permissionMode, &r.agentSession, &r.run,
			&r.mode, &r.ownerType, &r.ownerID,
		); err != nil {
			return nil, wrapErr("session.scan", err)
		}
		out = append(out, r)
	}
	return out, wrapErr("session.rows", rows.Err())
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

func (r sessionRow) toProtocol(subagents *protocol.SessionSubagents) (protocol.Session, error) {
	controller, err := parseEnum("session.controller", r.controller, protocol.ParseSessionController)
	if err != nil {
		return protocol.Session{}, err
	}
	var role *protocol.AgentRole
	if r.role.Valid {
		rv, err := parseEnum("session.role", r.role.String, protocol.ParseAgentRole)
		if err != nil {
			return protocol.Session{}, err
		}
		role = &rv
	}
	var mode *protocol.SessionMode
	if r.mode.Valid {
		mv, err := parseEnum("session.mode", r.mode.String, protocol.ParseSessionMode)
		if err != nil {
			return protocol.Session{}, err
		}
		mode = &mv
	}
	policy, err := db.DecodeJSON[protocol.ExecutionPolicy](r.policy)
	if err != nil {
		return protocol.Session{}, errCustom("corrupt session.policy JSON: " + err.Error())
	}
	bindings, err := db.DecodeJSON[[]protocol.ContextRef](r.bindings)
	if err != nil {
		return protocol.Session{}, errCustom("corrupt session.bindings JSON: " + err.Error())
	}
	var lastRun *protocol.LastRun
	if r.lastRun.Valid {
		lr, err := db.DecodeJSON[protocol.LastRun](r.lastRun.String)
		if err != nil {
			return protocol.Session{}, errCustom("corrupt session.last_run JSON: " + err.Error())
		}
		lastRun = &lr
	}
	var spent *protocol.Spent
	if r.spent.Valid {
		sp, err := db.DecodeJSON[protocol.Spent](r.spent.String)
		if err != nil {
			return protocol.Session{}, errCustom("corrupt session.spent JSON: " + err.Error())
		}
		spent = &sp
	}
	var toolConns *[]protocol.ToolConnection
	if r.toolConnections.Valid {
		tc, err := db.DecodeJSON[[]protocol.ToolConnection](r.toolConnections.String)
		if err != nil {
			return protocol.Session{}, errCustom("corrupt session.tool_connections JSON: " + err.Error())
		}
		toolConns = &tc
	}
	phase, err := db.DecodeJSON[protocol.Phase](r.phase)
	if err != nil {
		return protocol.Session{}, errCustom("corrupt session.phase JSON: " + err.Error())
	}
	return protocol.Session{
		Id:              r.id,
		Controller:      controller,
		Role:            role,
		Subject:         readSessionSubject(r.ownerType, r.ownerID),
		Mode:            mode,
		Name:            r.name,
		Profile:         optStringPtr(r.profile),
		Runtime:         r.runtime,
		Brief:           r.brief,
		Cwd:             optStringPtr(r.cwd),
		Policy:          policy,
		Bindings:        bindings,
		HiredAt:         r.hiredAt,
		Runs:            r.runs,
		LastRun:         lastRun,
		Spent:           spent,
		Subagents:       subagents,
		ToolConnections: toolConns,
		Telemetry:       nil,
		Machine:         optStringPtr(r.machine),
		Phase:           phase,
	}, nil
}

func latestSubagentsForSessionsImpl(ctx context.Context, exec db.Executor, ids []string) (map[string]protocol.SessionSubagents, error) {
	out := make(map[string]protocol.SessionSubagents)
	if len(ids) == 0 {
		return out, nil
	}
	if len(ids) == 1 {
		rq := db.NewRawQuery(exec.Backend())
		rq.SQL(`SELECT "subagent_summary" FROM "session_run" WHERE "session" = `).
			Bind(db.TextVal(ids[0])).
			SQL(` ORDER BY "started_at" DESC, LENGTH("id") DESC, "id" DESC LIMIT 1`)
		var raw sql.NullString
		err := rq.QueryRow(ctx, exec).Scan(&raw)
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
		end := start + MaxSQLBindParams
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]
		vals := make([]db.Val, len(chunk))
		for i, id := range chunk {
			vals[i] = db.TextVal(id)
		}
		rq := db.NewRawQuery(exec.Backend())
		rq.SQL(`SELECT ranked."session", ranked."subagent_summary" FROM (SELECT "session", "subagent_summary", ROW_NUMBER() OVER (PARTITION BY "session" ORDER BY "started_at" DESC, LENGTH("id") DESC, "id" DESC) AS rn FROM "session_run" WHERE "session" IN (`).
			BindList(vals).
			SQL(`)) AS ranked WHERE ranked.rn = 1 AND ranked."subagent_summary" IS NOT NULL`)
		rows, err := rq.QueryRows(ctx, exec)
		if err != nil {
			return nil, wrapErr("session.latest_subagents.batch", err)
		}
		for rows.Next() {
			var sid, raw string
			if err := rows.Scan(&sid, &raw); err != nil {
				rows.Close()
				return nil, wrapErr("session.latest_subagents.scan", err)
			}
			sub, err := db.DecodeJSON[protocol.SessionSubagents](raw)
			if err != nil {
				rows.Close()
				return nil, errCustom("corrupt session_run.subagent_summary JSON: " + err.Error())
			}
			out[sid] = sub
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, wrapErr("session.latest_subagents.rows", err)
		}
	}
	return out, nil
}

func hydrateSessionRows(ctx context.Context, exec db.Executor, raw []sessionRow) ([]protocol.Session, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	ids := make([]string, len(raw))
	for i, r := range raw {
		ids[i] = r.id
	}
	subs, err := latestSubagentsForSessionsImpl(ctx, exec, ids)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.Session, 0, len(raw))
	for _, r := range raw {
		var subPtr *protocol.SessionSubagents
		if sub, ok := subs[r.id]; ok {
			v := sub
			subPtr = &v
		}
		s, err := r.toProtocol(subPtr)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func allSessionsImpl(ctx context.Context, exec db.Executor) ([]protocol.Session, error) {
	rows, err := db.From(tblSession).
		WhereEq("departed", db.BoolVal(false)).
		OrderAsc("hired_at").
		OrderAsc("id").
		QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("session.all", err)
	}
	raw, err := scanSessionRows(rows)
	if err != nil {
		return nil, err
	}
	return hydrateSessionRows(ctx, exec, raw)
}

func findSessionByDepartedImpl(ctx context.Context, exec db.Executor, id string, departed bool) (*protocol.Session, error) {
	rows, err := db.From(tblSession).
		WhereEq("departed", db.BoolVal(departed)).
		WhereEq("id", db.TextVal(id)).
		Limit(1).
		QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("session.find", err)
	}
	raw, err := scanSessionRows(rows)
	if err != nil || len(raw) == 0 {
		return nil, err
	}
	items, err := hydrateSessionRows(ctx, exec, raw)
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
	var roleStr *string
	if s.Role != nil {
		v := string(*s.Role)
		roleStr = &v
	}
	var modeStr *string
	if s.Mode != nil {
		v := string(*s.Mode)
		modeStr = &v
	}
	bindings := s.Bindings
	if bindings == nil {
		bindings = []protocol.ContextRef{}
	}
	policyVal, pErr := db.JSONVal(s.Policy)
	bindingsVal, bErr := db.JSONVal(bindings)
	lastRunVal, lrErr := db.OptJSONVal(s.LastRun)
	spentVal, spErr := db.OptJSONVal(s.Spent)
	toolConnsVal, tcErr := db.OptJSONVal(s.ToolConnections)
	phaseVal, phErr := db.JSONVal(s.Phase)

	setter := db.NewSetter().
		Set("id", db.TextVal(s.Id)).
		Set("controller", db.TextVal(string(s.Controller))).
		Set("role", db.OptTextVal(roleStr)).
		Set("name", db.TextVal(s.Name)).
		Set("profile", db.OptTextVal(s.Profile)).
		Set("runtime", db.TextVal(s.Runtime)).
		Set("brief", db.TextVal(s.Brief)).
		Set("cwd", db.OptTextVal(s.Cwd)).
		SetErr("policy", policyVal, pErr).
		SetErr("bindings", bindingsVal, bErr).
		Set("hired_at", db.IntVal(s.HiredAt)).
		Set("runs", db.IntVal(s.Runs)).
		SetErr("last_run", lastRunVal, lrErr).
		SetErr("spent", spentVal, spErr).
		SetErr("tool_connections", toolConnsVal, tcErr).
		Set("machine", db.OptTextVal(s.Machine)).
		SetErr("phase", phaseVal, phErr).
		Set("departed", db.BoolVal(departed)).
		Set("mode", db.OptTextVal(modeStr)).
		Set("owner_type", db.OptTextVal(ownerType)).
		Set("owner_id", db.OptTextVal(ownerID))

	updateCols := []string{
		"controller", "role", "name", "profile", "runtime", "brief", "cwd",
		"policy", "bindings", "hired_at", "runs", "last_run", "spent",
		"tool_connections", "machine", "phase", "departed",
	}
	if s.Mode != nil {
		updateCols = append(updateCols, "mode")
	}
	if s.Subject != nil {
		updateCols = append(updateCols, "owner_type", "owner_id")
	}
	spec := db.NewUpsertSpec().UpdateCols(updateCols...)
	_, err := db.ExecUpsert(ctx, exec, tblSession, []string{"id"}, setter, spec)
	return wrapErr("session.put", err)
}

func setSessionOwnerImpl(ctx context.Context, exec db.Executor, sessionID, ownerType, ownerID string) error {
	setter := db.NewSetter().
		Set("owner_type", db.TextVal(ownerType)).
		Set("owner_id", db.TextVal(ownerID))
	_, err := db.ExecUpdate(ctx, exec, db.From(tblSession).WhereEq("id", db.TextVal(sessionID)), setter)
	return wrapErr("session.set_owner", err)
}

func getManySessionsImpl(ctx context.Context, exec db.Executor, ids []string, departed bool) ([]protocol.Session, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	raw, err := queryChunked(ids, func(chunk []string) ([]sessionRow, error) {
		rows, err := db.From(tblSession).
			WhereEq("departed", db.BoolVal(departed)).
			WhereInStrings("id", chunk).
			QueryRows(ctx, exec)
		if err != nil {
			return nil, wrapErr("session.get_many", err)
		}
		return scanSessionRows(rows)
	})
	if err != nil {
		return nil, err
	}
	return hydrateSessionRows(ctx, exec, raw)
}

func scanRunRows(rows *sql.Rows) ([]protocol.Run, error) {
	defer rows.Close()
	var out []protocol.Run
	for rows.Next() {
		var (
			id, sessID, trigJSON, heardJSON string
			startedAt                       int64
			endedAt                         sql.NullInt64
			outcomeStr                      sql.NullString
			summary                         string
			spentJSON, subJSON              sql.NullString
			needsRec                        sqlBool
			fixStr                          sql.NullString
			pgid                            sql.NullInt64
		)
		if err := rows.Scan(
			&id, &sessID, &trigJSON, &heardJSON, &startedAt, &endedAt,
			&outcomeStr, &summary, &spentJSON, &subJSON, &needsRec, &fixStr, &pgid,
		); err != nil {
			return nil, wrapErr("session.run.scan", err)
		}
		trig, err := db.DecodeJSON[protocol.RunTrigger](trigJSON)
		if err != nil {
			return nil, errCustom("corrupt session_run.triggered_by JSON: " + err.Error())
		}
		heard, err := db.DecodeJSON[[]string](heardJSON)
		if err != nil {
			return nil, errCustom("corrupt session_run.heard JSON: " + err.Error())
		}
		var outcome *protocol.Outcome
		if outcomeStr.Valid {
			ov, err := parseEnum("session_run.outcome", outcomeStr.String, protocol.ParseOutcome)
			if err != nil {
				return nil, err
			}
			outcome = &ov
		}
		var spent *protocol.Spent
		if spentJSON.Valid {
			sp, err := db.DecodeJSON[protocol.Spent](spentJSON.String)
			if err != nil {
				return nil, errCustom("corrupt session_run.spent JSON: " + err.Error())
			}
			spent = &sp
		}
		var sub *protocol.SessionSubagents
		if subJSON.Valid {
			sb, err := db.DecodeJSON[protocol.SessionSubagents](subJSON.String)
			if err != nil {
				return nil, errCustom("corrupt session_run.subagent_summary JSON: " + err.Error())
			}
			sub = &sb
		}
		var fix *protocol.Missing
		if fixStr.Valid {
			fv, err := parseEnum("session_run.fix", fixStr.String, protocol.ParseMissing)
			if err != nil {
				return nil, err
			}
			fix = &fv
		}
		out = append(out, protocol.Run{
			NeedsReconciliation: bool(needsRec),
			Id:                  id,
			Session:             sessID,
			Subagents:           sub,
			TriggeredBy:         trig,
			Heard:               heard,
			StartedAt:           startedAt,
			EndedAt:             optInt64Ptr(endedAt),
			Outcome:             outcome,
			Summary:             summary,
			Spent:               spent,
			Fix:                 fix,
		})
	}
	return out, wrapErr("session.run.rows", rows.Err())
}

func (s *SessionService) All(ctx context.Context) ([]protocol.Session, error) {
	return allSessionsImpl(ctx, s.db.reader())
}

func (s *SessionService) AllInTx(ctx context.Context, tx *db.Tx) ([]protocol.Session, error) {
	return allSessionsImpl(ctx, tx)
}

func (s *SessionService) Get(ctx context.Context, id string) (*protocol.Session, error) {
	return findSessionByDepartedImpl(ctx, s.db.reader(), id, false)
}

func (s *SessionService) GetInTx(ctx context.Context, tx *db.Tx, id string) (*protocol.Session, error) {
	return findSessionByDepartedImpl(ctx, tx, id, false)
}

func (s *SessionService) Past(ctx context.Context, id string) (*protocol.Session, error) {
	return findSessionByDepartedImpl(ctx, s.db.reader(), id, true)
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
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`SELECT "owner_type", "owner_id" FROM "session" WHERE "id" = `).Bind(db.TextVal(sessionID)).SQL(` LIMIT 1`)
	var ot, oi sql.NullString
	err := rq.QueryRow(ctx, exec).Scan(&ot, &oi)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.owner_of", err)
	}
	if !ot.Valid || !oi.Valid {
		return nil, nil
	}
	return &SessionOwnerRef{OwnerType: ot.String, OwnerID: oi.String}, nil
}

func (s *SessionService) ListIssueOwnedSessionIDs(ctx context.Context) ([]SessionIssueOwner, error) {
	rows, err := s.db.reader().QueryVal(ctx, `SELECT "id", "owner_id" FROM "session" WHERE "owner_type" = 'issue' AND "owner_id" IS NOT NULL`)
	if err != nil {
		return nil, wrapErr("session.list_issue_owned_session_ids", err)
	}
	defer rows.Close()
	var out []SessionIssueOwner
	for rows.Next() {
		var r SessionIssueOwner
		if err := rows.Scan(&r.SessionID, &r.IssueID); err != nil {
			return nil, wrapErr("session.list_issue_owned_session_ids.scan", err)
		}
		out = append(out, r)
	}
	return out, wrapErr("session.list_issue_owned_session_ids.rows", rows.Err())
}

func (s *SessionService) IDsForIssueOwners(ctx context.Context, issueIDs []string) ([]string, error) {
	if len(issueIDs) == 0 {
		return nil, nil
	}
	exec := s.db.reader()
	return queryChunked(issueIDs, func(chunk []string) ([]string, error) {
		vals := make([]db.Val, len(chunk))
		for i, id := range chunk {
			vals[i] = db.TextVal(id)
		}
		rq := db.NewRawQuery(exec.Backend())
		rq.SQL(`SELECT "id" FROM "session" WHERE "owner_type" = 'issue' AND "owner_id" IN (`).BindList(vals).SQL(`)`)
		rows, err := rq.QueryRows(ctx, exec)
		if err != nil {
			return nil, wrapErr("session.ids_for_issue_owners", err)
		}
		defer rows.Close()
		var part []string
		for rows.Next() {
			var sid string
			if err := rows.Scan(&sid); err != nil {
				return nil, wrapErr("session.ids_for_issue_owners.scan", err)
			}
			part = append(part, sid)
		}
		return part, wrapErr("session.ids_for_issue_owners.rows", rows.Err())
	})
}

func (s *SessionService) ListByOwner(ctx context.Context, ownerType, ownerID string) ([]protocol.Session, error) {
	rows, err := db.From(tblSession).
		WhereEq("owner_type", db.TextVal(ownerType)).
		WhereEq("owner_id", db.TextVal(ownerID)).
		WhereEq("departed", db.BoolVal(false)).
		OrderDesc("hired_at").
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("session.list_by_owner", err)
	}
	raw, err := scanSessionRows(rows)
	if err != nil {
		return nil, err
	}
	return hydrateSessionRows(ctx, s.db.reader(), raw)
}

func (s *SessionService) PutSubagentsInTx(ctx context.Context, tx *db.Tx, summary protocol.SessionSubagents) error {
	val, err := db.JSONVal(summary)
	if err != nil {
		return wrapErr("session.put_subagents.encode", err)
	}
	_, err = db.ExecUpdate(ctx, tx, db.From(tblSessionRun).WhereEq("id", db.TextVal(summary.Run)), db.NewSetter().Set("subagent_summary", val))
	return wrapErr("session.put_subagents", err)
}

func (s *SessionService) Config(ctx context.Context, id string) (*SessionConfig, error) {
	exec := s.db.reader()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`SELECT "title", "model", "effort", "permission_mode" FROM "session" WHERE "id" = `).Bind(db.TextVal(id)).SQL(` LIMIT 1`)
	var title, model, effort, permStr sql.NullString
	err := rq.QueryRow(ctx, exec).Scan(&title, &model, &effort, &permStr)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.config", err)
	}
	var pm *protocol.SessionPermissionMode
	if permStr.Valid {
		v, err := parseEnum("session.permission_mode", permStr.String, protocol.ParseSessionPermissionMode)
		if err != nil {
			return nil, err
		}
		pm = &v
	}
	return &SessionConfig{
		Title:          optStringPtr(title),
		Model:          optStringPtr(model),
		Effort:         optStringPtr(effort),
		PermissionMode: pm,
	}, nil
}

func (s *SessionService) Configs(ctx context.Context) (map[string]SessionConfig, error) {
	rows, err := s.db.reader().QueryVal(ctx, `SELECT "id", "title", "model", "effort", "permission_mode" FROM "session"`)
	if err != nil {
		return nil, wrapErr("session.configs", err)
	}
	defer rows.Close()
	out := make(map[string]SessionConfig)
	for rows.Next() {
		var id string
		var title, model, effort, permStr sql.NullString
		if err := rows.Scan(&id, &title, &model, &effort, &permStr); err != nil {
			return nil, wrapErr("session.configs.scan", err)
		}
		if title.Valid || model.Valid || effort.Valid || permStr.Valid {
			var pm *protocol.SessionPermissionMode
			if permStr.Valid {
				v, err := parseEnum("session.permission_mode", permStr.String, protocol.ParseSessionPermissionMode)
				if err != nil {
					return nil, err
				}
				pm = &v
			}
			out[id] = SessionConfig{
				Title:          optStringPtr(title),
				Model:          optStringPtr(model),
				Effort:         optStringPtr(effort),
				PermissionMode: pm,
			}
		}
	}
	return out, wrapErr("session.configs.rows", rows.Err())
}

func (s *SessionService) PutConfig(ctx context.Context, id string, cfg SessionConfig) error {
	var pmStr *string
	if cfg.PermissionMode != nil {
		v := string(*cfg.PermissionMode)
		pmStr = &v
	}
	setter := db.NewSetter().
		Set("title", db.OptTextVal(cfg.Title)).
		Set("model", db.OptTextVal(cfg.Model)).
		Set("effort", db.OptTextVal(cfg.Effort)).
		Set("permission_mode", db.OptTextVal(pmStr))
	_, err := db.ExecUpdate(ctx, s.db.writer(), db.From(tblSession).WhereEq("id", db.TextVal(id)), setter)
	return wrapErr("session.put_config", err)
}

func extrasImpl(ctx context.Context, exec db.Executor) (map[string]SessionExtra, error) {
	rows, err := exec.QueryVal(ctx, `SELECT "id", "agent_session", "run" FROM "session" WHERE "agent_session" IS NOT NULL OR "run" IS NOT NULL`)
	if err != nil {
		return nil, wrapErr("session.extras", err)
	}
	defer rows.Close()
	out := make(map[string]SessionExtra)
	for rows.Next() {
		var id string
		var agentSess, run sql.NullString
		if err := rows.Scan(&id, &agentSess, &run); err != nil {
			return nil, wrapErr("session.extras.scan", err)
		}
		out[id] = SessionExtra{AgentSession: optStringPtr(agentSess), Run: optStringPtr(run)}
	}
	return out, wrapErr("session.extras.rows", rows.Err())
}

func (s *SessionService) Extras(ctx context.Context) (map[string]SessionExtra, error) {
	return extrasImpl(ctx, s.db.reader())
}

func (s *SessionService) ExtrasInTx(ctx context.Context, tx *db.Tx) (map[string]SessionExtra, error) {
	return extrasImpl(ctx, tx)
}

func putExtraImpl(ctx context.Context, exec db.Executor, sessionID string, extra SessionExtra) error {
	setter := db.NewSetter().Set("agent_session", db.OptTextVal(extra.AgentSession)).Set("run", db.OptTextVal(extra.Run))
	_, err := db.ExecUpdate(ctx, exec, db.From(tblSession).WhereEq("id", db.TextVal(sessionID)), setter)
	return wrapErr("session.put_extra", err)
}

func (s *SessionService) PutExtra(ctx context.Context, sessionID string, extra SessionExtra) error {
	return putExtraImpl(ctx, s.db.writer(), sessionID, extra)
}

func (s *SessionService) PutExtraInTx(ctx context.Context, tx *db.Tx, sessionID string, extra SessionExtra) error {
	return putExtraImpl(ctx, tx, sessionID, extra)
}

func removeExtraImpl(ctx context.Context, exec db.Executor, sessionID string) error {
	setter := db.NewSetter().Set("agent_session", db.NullVal()).Set("run", db.NullVal())
	_, err := db.ExecUpdate(ctx, exec, db.From(tblSession).WhereEq("id", db.TextVal(sessionID)), setter)
	return wrapErr("session.remove_extra", err)
}

func (s *SessionService) RemoveExtra(ctx context.Context, sessionID string) error {
	return removeExtraImpl(ctx, s.db.writer(), sessionID)
}

func (s *SessionService) RemoveExtraInTx(ctx context.Context, tx *db.Tx, sessionID string) error {
	return removeExtraImpl(ctx, tx, sessionID)
}

func (s *SessionService) ClearRunInTx(ctx context.Context, tx *db.Tx, sessionID, runID string) error {
	_, err := db.ExecUpdate(
		ctx, tx,
		db.From(tblSession).WhereEq("id", db.TextVal(sessionID)).WhereEq("run", db.TextVal(runID)),
		db.NewSetter().Set("run", db.NullVal()),
	)
	return wrapErr("session.clear_run", err)
}

func (s *SessionService) ActiveRunInTx(ctx context.Context, tx *db.Tx, sessionID, runID, root string) (bool, error) {
	ok, err := db.From(tblSession).
		WhereEq("id", db.TextVal(sessionID)).
		WhereEq("run", db.TextVal(runID)).
		WhereEq("agent_session", db.TextVal(root)).
		Exists(ctx, tx)
	return ok, wrapErr("session.active_run", err)
}

func findRunImpl(ctx context.Context, exec db.Executor, id string) (*protocol.Run, error) {
	rows, err := db.From(tblSessionRun).WhereEq("id", db.TextVal(id)).Limit(1).QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("session.run", err)
	}
	items, err := scanRunRows(rows)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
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
	all, err := queryChunked(sessionIDs, func(chunk []string) ([]protocol.Run, error) {
		rows, err := db.From(tblSessionRun).WhereInStrings("session", chunk).QueryRows(ctx, s.db.reader())
		if err != nil {
			return nil, wrapErr("session.runs_for_sessions", err)
		}
		return scanRunRows(rows)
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
	trigVal, tErr := db.JSONVal(r.TriggeredBy)
	heardVal, hErr := db.JSONVal(heard)
	spentVal, spErr := db.OptJSONVal(r.Spent)
	var outcomeStr, fixStr *string
	if r.Outcome != nil {
		v := string(*r.Outcome)
		outcomeStr = &v
	}
	if r.Fix != nil {
		v := string(*r.Fix)
		fixStr = &v
	}
	setter := db.NewSetter().
		Set("id", db.TextVal(r.Id)).
		Set("session", db.TextVal(r.Session)).
		SetErr("triggered_by", trigVal, tErr).
		SetErr("heard", heardVal, hErr).
		Set("started_at", db.IntVal(r.StartedAt)).
		Set("ended_at", db.OptIntVal(r.EndedAt)).
		Set("outcome", db.OptTextVal(outcomeStr)).
		Set("summary", db.TextVal(r.Summary)).
		SetErr("spent", spentVal, spErr).
		Set("needs_reconciliation", db.BoolVal(r.NeedsReconciliation)).
		Set("fix", db.OptTextVal(fixStr))

	spec := db.NewUpsertSpec().UpdateCols(
		"session", "triggered_by", "heard", "started_at", "ended_at",
		"outcome", "summary", "spent", "needs_reconciliation", "fix",
	)
	if r.EndedAt != nil {
		spec.SetVal("pgid", db.NullVal())
	}
	_, err := db.ExecUpsert(ctx, tx, tblSessionRun, []string{"id"}, setter, spec)
	return wrapErr("session.put_run", err)
}

func (s *SessionService) SetRunPgid(ctx context.Context, runID string, pgid *uint32) error {
	var val db.Val
	if pgid == nil {
		val = db.NullVal()
	} else {
		val = db.IntVal(int64(*pgid))
	}
	return updateColByID(ctx, s.db.writer(), tblSessionRun, "id", runID, "pgid", val)
}

func (s *SessionService) ActiveRunPgids(ctx context.Context) ([]RunPgid, error) {
	rows, err := s.db.reader().QueryVal(ctx, `SELECT "id", "pgid" FROM "session_run" WHERE "pgid" IS NOT NULL`)
	if err != nil {
		return nil, wrapErr("session.active_run_pgids", err)
	}
	defer rows.Close()
	var out []RunPgid
	for rows.Next() {
		var id string
		var pgid sql.NullInt64
		if err := rows.Scan(&id, &pgid); err != nil {
			return nil, wrapErr("session.active_run_pgids.scan", err)
		}
		if pgid.Valid && pgid.Int64 >= 0 && pgid.Int64 <= math.MaxUint32 {
			out = append(out, RunPgid{RunID: id, Pgid: uint32(pgid.Int64)})
		}
	}
	return out, wrapErr("session.active_run_pgids.rows", rows.Err())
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
	var dirtySessions []string
	for _, w := range writes {
		if len(w.Events) > 0 {
			total += len(w.Events)
			dirtySessions = append(dirtySessions, w.SessionID)
		}
	}
	if total == 0 {
		return nil
	}

	type eventWriteRow struct {
		sessionID string
		seq       int64
		runID     *string
		eventType string
		payload   db.Val
	}
	type eventKey struct {
		sessionID string
		seq       int64
	}
	indexByKey := make(map[eventKey]int, total)
	rows := make([]eventWriteRow, 0, total)
	for _, w := range writes {
		for _, ev := range w.Events {
			pVal, err := db.JSONVal(ev)
			if err != nil {
				return wrapErr("session.upsert_events.encode", err)
			}
			key := eventKey{sessionID: w.SessionID, seq: ev.Seq}
			if idx, ok := indexByKey[key]; ok {
				if ev.Run != nil {
					rows[idx].runID = ev.Run
				}
				rows[idx].eventType = string(ev.Type)
				rows[idx].payload = pVal
			} else {
				indexByKey[key] = len(rows)
				rows = append(rows, eventWriteRow{
					sessionID: w.SessionID,
					seq:       ev.Seq,
					runID:     ev.Run,
					eventType: string(ev.Type),
					payload:   pVal,
				})
			}
		}
	}

	_, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (struct{}, error) {
		spec := db.NewUpsertSpec().
			SetRaw("run_id", `COALESCE(EXCLUDED."run_id", "session_event"."run_id")`).
			UpdateCols("event_type", "payload")
		_, err := db.ExecInsertAllOnConflict(
			ctx, tx, tblSessionEvent,
			[]string{"session_id", "seq"},
			rows,
			func(s *db.RowSetter, r eventWriteRow) {
				s.Set("session_id", db.TextVal(r.sessionID)).
					Set("seq", db.IntVal(r.seq)).
					Set("run_id", db.OptTextVal(r.runID)).
					Set("event_type", db.TextVal(r.eventType)).
					Set("payload", r.payload)
			},
			spec,
			true,
		)
		return struct{}{}, wrapErr("session.upsert_events", err)
	})
	if err != nil {
		return err
	}
	s.telemetryCache.invalidateMany(dirtySessions)
	return nil
}

func (s *SessionService) DeleteEvents(ctx context.Context, sessionID string) error {
	if _, err := db.From(tblSessionEvent).WhereEq("session_id", db.TextVal(sessionID)).Delete(ctx, s.db.writer()); err != nil {
		return wrapErr("session.delete_events", err)
	}
	s.telemetryCache.invalidate(sessionID)
	return nil
}

func (s *SessionService) MaxEventSeq(ctx context.Context, sessionID string) (int64, error) {
	maxSeq, err := db.From(tblSessionEvent).WhereEq("session_id", db.TextVal(sessionID)).MaxInt64(ctx, s.db.reader(), "seq")
	if err != nil {
		return 0, wrapErr("session.max_event_seq", err)
	}
	if maxSeq == nil {
		return -1, nil
	}
	return *maxSeq, nil
}

func scanSessionEventPayloads(rows *sql.Rows) ([]protocol.SessionEvent, error) {
	defer rows.Close()
	var out []protocol.SessionEvent
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, wrapErr("session.event.scan", err)
		}
		ev, err := db.DecodeJSON[protocol.SessionEvent](raw)
		if err != nil {
			return nil, errCustom("corrupt session_event.payload JSON: " + err.Error())
		}
		out = append(out, ev)
	}
	return out, wrapErr("session.event.rows", rows.Err())
}

func (s *SessionService) listEventsDesc(ctx context.Context, sessionID, runID string, beforeSeq *int64, limit int) ([]protocol.SessionEvent, error) {
	if limit <= 0 {
		return nil, nil
	}
	q := db.From(tblSessionEvent).WhereEq("session_id", db.TextVal(sessionID))
	if runID != "" {
		q.WhereEq("run_id", db.TextVal(runID))
	}
	if beforeSeq != nil {
		q.WhereLt("seq", db.IntVal(*beforeSeq))
	}
	rows, err := q.OrderDesc("seq").Limit(limit).QueryRows(ctx, s.db.reader(), "payload")
	if err != nil {
		return nil, wrapErr("session.list_events_desc", err)
	}
	events, err := scanSessionEventPayloads(rows)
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
	q := db.From(tblSessionEvent).
		WhereEq("session_id", db.TextVal(sessionID)).
		WhereGt("seq", db.IntVal(afterSeq))
	if runID != "" {
		q.WhereEq("run_id", db.TextVal(runID))
	}
	rows, err := q.OrderAsc("seq").Limit(limit).QueryRows(ctx, s.db.reader(), "payload")
	if err != nil {
		return nil, wrapErr("session.list_events_after", err)
	}
	return scanSessionEventPayloads(rows)
}

// ListEventsRecentRuns returns all events covering the most recent recentRuns distinct non-empty turns
// (optionally strictly before beforeSeq), bounded by maxEvents, together with whether earlier events exist.
func (s *SessionService) ListEventsRecentRuns(ctx context.Context, sessionID string, beforeSeq *int64, recentRuns, maxEvents int) ([]protocol.SessionEvent, bool, error) {
	exec := s.db.reader()
	backend := exec.Backend()
	runCap := min(max(recentRuns, 1), 50)
	eventCap := min(max(maxEvents, 1), 2000)

	runsQ := db.NewRawQuery(backend)
	runsQ.SQL(`SELECT "run_id", MIN("seq"), MAX("seq") FROM "session_event" WHERE "session_id" = `).Bind(db.TextVal(sessionID))
	if beforeSeq != nil {
		runsQ.SQL(` AND "seq" < `).Bind(db.IntVal(*beforeSeq))
	}
	runsQ.SQL(` AND "run_id" IS NOT NULL AND "run_id" != '' GROUP BY "run_id" ORDER BY MAX("seq") DESC LIMIT `).Bind(db.IntVal(int64(runCap + 1)))

	rRows, err := runsQ.QueryRows(ctx, exec)
	if err != nil {
		return nil, false, wrapErr("session.list_events_recent_runs.runs", err)
	}
	type runSpan struct {
		minSeq int64
	}
	var spans []runSpan
	for rRows.Next() {
		var rid string
		var minS, maxS int64
		if err := rRows.Scan(&rid, &minS, &maxS); err != nil {
			rRows.Close()
			return nil, false, wrapErr("session.list_events_recent_runs.scan", err)
		}
		spans = append(spans, runSpan{minSeq: minS})
	}
	rRows.Close()

	if len(spans) == 0 {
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

	hasOlderRuns := len(spans) > runCap
	selected := min(len(spans), runCap)
	minSeq := int64(math.MaxInt64)
	for i := 0; i < selected; i++ {
		if spans[i].minSeq < minSeq {
			minSeq = spans[i].minSeq
		}
	}

	evQ := db.NewRawQuery(backend)
	evQ.SQL(`SELECT "payload" FROM "session_event" WHERE "session_id" = `).Bind(db.TextVal(sessionID)).
		SQL(` AND "seq" >= `).Bind(db.IntVal(minSeq))
	if beforeSeq != nil {
		evQ.SQL(` AND "seq" < `).Bind(db.IntVal(*beforeSeq))
	}
	evQ.SQL(` ORDER BY "seq" DESC LIMIT `).Bind(db.IntVal(int64(eventCap + 1)))
	eRows, err := evQ.QueryRows(ctx, exec)
	if err != nil {
		return nil, false, wrapErr("session.list_events_recent_runs.events", err)
	}
	events, err := scanSessionEventPayloads(eRows)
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
		olderQ := db.NewRawQuery(backend)
		olderQ.SQL(`SELECT 1 FROM "session_event" WHERE "session_id" = `).Bind(db.TextVal(sessionID)).
			SQL(` AND "seq" < `).Bind(db.IntVal(events[0].Seq)).SQL(` LIMIT 1`)
		var one int
		if err := olderQ.QueryRow(ctx, exec).Scan(&one); err == nil {
			hasMore = true
		} else if !db.IsNotFound(err) {
			return nil, false, wrapErr("session.list_events_recent_runs.older", err)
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
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`SELECT "payload" FROM "session_event" WHERE "session_id" = `).
		Bind(db.TextVal(sessionID)).
		SQL(` AND "event_type" IN ('llm/usage', 'llm/retry', 'run/error') ORDER BY "seq" ASC`)
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("session.telemetry_for_session", err)
	}
	events, err := scanSessionEventPayloads(rows)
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
		end := start + MaxSQLBindParams
		if end > len(missing) {
			end = len(missing)
		}
		chunk := missing[start:end]
		vals := make([]db.Val, len(chunk))
		for i, id := range chunk {
			vals[i] = db.TextVal(id)
		}
		rq := db.NewRawQuery(exec.Backend())
		rq.SQL(`SELECT "session_id", "payload" FROM "session_event" WHERE "session_id" IN (`).
			BindList(vals).
			SQL(`) AND "event_type" IN ('llm/usage', 'llm/retry', 'run/error') ORDER BY "session_id" ASC, "seq" ASC`)
		rows, err := rq.QueryRows(ctx, exec)
		if err != nil {
			return nil, wrapErr("session.telemetry_by_session", err)
		}
		for rows.Next() {
			var sid, raw string
			if err := rows.Scan(&sid, &raw); err != nil {
				rows.Close()
				return nil, wrapErr("session.telemetry_by_session.scan", err)
			}
			ev, err := db.DecodeJSON[protocol.SessionEvent](raw)
			if err != nil {
				rows.Close()
				return nil, errCustom("corrupt session_event.payload JSON: " + err.Error())
			}
			if acc, ok := fetched[sid]; ok {
				applySessionTelemetry(acc, &ev)
			} else {
				var cand protocol.SessionTelemetry
				if applySessionTelemetry(&cand, &ev) {
					fetched[sid] = &cand
				}
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, wrapErr("session.telemetry_by_session.rows", err)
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
	rows, err := db.From(tblSession).WhereEq("departed", db.BoolVal(false)).QueryRows(ctx, s.db.reader(), "id")
	if err != nil {
		return nil, wrapErr("session.telemetry_by_session.ids", err)
	}
	defer rows.Close()
	var activeIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, wrapErr("session.telemetry_by_session.ids.scan", err)
		}
		activeIDs = append(activeIDs, id)
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr("session.telemetry_by_session.ids.rows", err)
	}
	return s.TelemetryBySessionFor(ctx, activeIDs)
}

func latestRunEndedBySession(ctx context.Context, exec db.Executor, sessionIDs []string) (map[string]int64, error) {
	out := make(map[string]int64)
	if len(sessionIDs) == 0 {
		return out, nil
	}
	for start := 0; start < len(sessionIDs); start += MaxSQLBindParams {
		end := start + MaxSQLBindParams
		if end > len(sessionIDs) {
			end = len(sessionIDs)
		}
		chunk := sessionIDs[start:end]
		vals := make([]db.Val, len(chunk))
		for i, id := range chunk {
			vals[i] = db.TextVal(id)
		}
		rq := db.NewRawQuery(exec.Backend())
		rq.SQL(`SELECT "session", "ended_at", "started_at" FROM "session_run" WHERE "session" IN (`).BindList(vals).SQL(`)`)
		rows, err := rq.QueryRows(ctx, exec)
		if err != nil {
			return nil, wrapErr("session.latest_run_ended", err)
		}
		for rows.Next() {
			var sid string
			var endedAt sql.NullInt64
			var startedAt int64
			if err := rows.Scan(&sid, &endedAt, &startedAt); err != nil {
				rows.Close()
				return nil, wrapErr("session.latest_run_ended.scan", err)
			}
			ts := startedAt
			if endedAt.Valid {
				ts = endedAt.Int64
			}
			if prev, ok := out[sid]; !ok || ts > prev {
				out[sid] = ts
			}
		}
		rows.Close()
	}
	return out, nil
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
		rq := db.NewRawQuery(tx.Backend())
		rq.SQL(`SELECT "id", "hired_at" FROM "session" WHERE "departed" = `).Bind(db.BoolVal(true))
		dRows, err := rq.QueryRows(ctx, tx)
		if err != nil {
			return pruneRes{}, wrapErr("session.prune_departed.select", err)
		}
		type dep struct {
			id      string
			hiredAt int64
		}
		var departed []dep
		var depIDs []string
		for dRows.Next() {
			var d dep
			if err := dRows.Scan(&d.id, &d.hiredAt); err != nil {
				dRows.Close()
				return pruneRes{}, wrapErr("session.prune_departed.scan", err)
			}
			departed = append(departed, d)
			depIDs = append(depIDs, d.id)
		}
		dRows.Close()
		if len(departed) == 0 {
			return pruneRes{}, nil
		}
		latestEnded, err := latestRunEndedBySession(ctx, tx, depIDs)
		if err != nil {
			return pruneRes{}, err
		}
		var expiredIDs []string
		for _, d := range departed {
			ts := d.hiredAt
			if end, ok := latestEnded[d.id]; ok {
				ts = end
			}
			if ts < beforeMs {
				expiredIDs = append(expiredIDs, d.id)
			}
		}
		if len(expiredIDs) == 0 {
			return pruneRes{}, nil
		}

		remaining := limit
		bySession := make(map[string][]int64)
		chunkSize := MaxSQLBindParams - 1
		for start := 0; start < len(expiredIDs) && remaining > 0; start += chunkSize {
			end := start + chunkSize
			if end > len(expiredIDs) {
				end = len(expiredIDs)
			}
			chunk := expiredIDs[start:end]
			vals := make([]db.Val, len(chunk))
			for i, id := range chunk {
				vals[i] = db.TextVal(id)
			}
			eq := db.NewRawQuery(tx.Backend())
			eq.SQL(`SELECT "session_id", "seq" FROM "session_event" WHERE "session_id" IN (`).
				BindList(vals).
				SQL(`) ORDER BY "session_id" ASC, "seq" ASC LIMIT `).
				Bind(db.IntVal(remaining))
			eRows, err := eq.QueryRows(ctx, tx)
			if err != nil {
				return pruneRes{}, wrapErr("session.prune_departed.events", err)
			}
			for eRows.Next() {
				var sid string
				var seq int64
				if err := eRows.Scan(&sid, &seq); err != nil {
					eRows.Close()
					return pruneRes{}, wrapErr("session.prune_departed.events.scan", err)
				}
				bySession[sid] = append(bySession[sid], seq)
				remaining--
			}
			eRows.Close()
		}
		if len(bySession) == 0 {
			return pruneRes{}, nil
		}
		var total int64
		var prunedSessions []string
		for sid, seqs := range bySession {
			var sidDel int64
			for start := 0; start < len(seqs); start += defaultInChunkSize {
				end := start + defaultInChunkSize
				if end > len(seqs) {
					end = len(seqs)
				}
				n, err := db.From(tblSessionEvent).
					WhereEq("session_id", db.TextVal(sid)).
					WhereInInts("seq", seqs[start:end]).
					Delete(ctx, tx)
				if err != nil {
					return pruneRes{}, wrapErr("session.prune_departed.delete", err)
				}
				sidDel += n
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
		rq := db.NewRawQuery(tx.Backend())
		rq.SQL(`SELECT "session_id", "seq" FROM (SELECT "session_id", "seq", ROW_NUMBER() OVER (PARTITION BY "session_id" ORDER BY "seq" DESC) AS rn FROM "session_event") AS ranked WHERE rn > `).
			Bind(db.IntVal(keepPerSession)).SQL(` LIMIT `).Bind(db.IntVal(limit))
		rows, err := rq.QueryRows(ctx, tx)
		if err != nil {
			return pruneRes{}, wrapErr("session.prune_excess.select", err)
		}
		bySession := make(map[string][]int64)
		for rows.Next() {
			var sid string
			var seq int64
			if err := rows.Scan(&sid, &seq); err != nil {
				rows.Close()
				return pruneRes{}, wrapErr("session.prune_excess.scan", err)
			}
			bySession[sid] = append(bySession[sid], seq)
		}
		rows.Close()
		var total int64
		var prunedSessions []string
		for sid, seqs := range bySession {
			for start := 0; start < len(seqs); start += defaultInChunkSize {
				end := start + defaultInChunkSize
				if end > len(seqs) {
					end = len(seqs)
				}
				n, err := db.From(tblSessionEvent).
					WhereEq("session_id", db.TextVal(sid)).
					WhereInInts("seq", seqs[start:end]).
					Delete(ctx, tx)
				if err != nil {
					return pruneRes{}, wrapErr("session.prune_excess.delete", err)
				}
				total += n
			}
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
	rows, err := s.db.reader().QueryVal(ctx, `SELECT "id", "departed", "hired_at" FROM "session"`)
	if err != nil {
		return nil, wrapErr("session.list_live_or_recent", err)
	}
	defer rows.Close()
	protected := make(map[string]struct{})
	type dep struct {
		id      string
		hiredAt int64
	}
	var departed []dep
	var depIDs []string
	for rows.Next() {
		var id string
		var isDep sqlBool
		var hiredAt int64
		if err := rows.Scan(&id, &isDep, &hiredAt); err != nil {
			return nil, wrapErr("session.list_live_or_recent.scan", err)
		}
		if !bool(isDep) {
			protected[id] = struct{}{}
		} else {
			departed = append(departed, dep{id: id, hiredAt: hiredAt})
			depIDs = append(depIDs, id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, wrapErr("session.list_live_or_recent.rows", err)
	}
	if len(departed) == 0 {
		return protected, nil
	}
	latestEnded, err := latestRunEndedBySession(ctx, s.db.reader(), depIDs)
	if err != nil {
		return nil, err
	}
	for _, d := range departed {
		ts := d.hiredAt
		if end, ok := latestEnded[d.id]; ok {
			ts = end
		}
		if ts >= cutoffMs {
			protected[d.id] = struct{}{}
		}
	}
	return protected, nil
}

// --- Unified session_inbox mailbox operations ---

func scanMailboxRows(rows *sql.Rows) ([]MailboxEntry, error) {
	defer rows.Close()
	var out []MailboxEntry
	for rows.Next() {
		var (
			id             int64
			recKind, recID string
			idemKey        string
			sourceStr      string
			chID, srcMsgID sql.NullString
			reason         sql.NullString
			wakes          sqlBool
			heldBy         sql.NullString
			payload        string
			statusStr      string
			result         sql.NullString
			createdAt      int64
			updatedAt      int64
			lockedUntil    sql.NullInt64
		)
		if err := rows.Scan(
			&id, &recKind, &recID, &idemKey, &sourceStr, &chID, &srcMsgID,
			&reason, &wakes, &heldBy, &payload, &statusStr, &result,
			&createdAt, &updatedAt, &lockedUntil,
		); err != nil {
			return nil, wrapErr("session.mailbox.scan", err)
		}
		source, err := parseEnum("session_inbox.source", sourceStr, ParseMailboxSource)
		if err != nil {
			return nil, err
		}
		status, err := parseEnum("session_inbox.status", statusStr, ParseMailboxStatus)
		if err != nil {
			return nil, err
		}
		out = append(out, MailboxEntry{
			ID:              id,
			SessionID:       recID,
			IdempotencyKey:  idemKey,
			Source:          source,
			SourceMessageID: optStringPtr(srcMsgID),
			Payload:         payload,
			Status:          status,
			CreatedAt:       createdAt,
			UpdatedAt:       updatedAt,
			Result:          optStringPtr(result),
		})
	}
	return out, wrapErr("session.mailbox.rows", rows.Err())
}

func applyMailboxClaimableFilter(q *db.Query, at int64) *db.Query {
	return q.WhereAny(func(sub *db.Query) {
		sub.WhereEq("status", db.TextVal(string(MailboxStatusPending))).
			WhereAll(func(inner *db.Query) {
				inner.WhereEq("status", db.TextVal(string(MailboxStatusClaimed))).
					WhereAny(func(lease *db.Query) {
						lease.WhereNull("locked_until").WhereLte("locked_until", db.IntVal(at))
					})
			})
	})
}

func (s *SessionService) EnqueueMailbox(ctx context.Context, sessionID, idempotencyKey string, source MailboxSource, sourceMessageID *string, payload string, at int64) (MailboxEntry, error) {
	wakes := source != MailboxSourcePassiveContext
	setter := db.NewSetter().
		Set("recipient_kind", db.TextVal("session")).
		Set("recipient_id", db.TextVal(sessionID)).
		Set("idempotency_key", db.TextVal(idempotencyKey)).
		Set("source", db.TextVal(string(source))).
		Set("channel_id", db.NullVal()).
		Set("source_message_id", db.OptTextVal(sourceMessageID)).
		Set("reason", db.NullVal()).
		Set("wakes", db.BoolVal(wakes)).
		Set("held_by", db.NullVal()).
		Set("payload", db.TextVal(payload)).
		Set("status", db.TextVal(string(MailboxStatusPending))).
		Set("result", db.NullVal()).
		Set("created_at", db.IntVal(at)).
		Set("updated_at", db.IntVal(at)).
		Set("locked_until", db.NullVal())
	if _, err := db.ExecUpsert(ctx, s.db.writer(), tblSessionInbox, []string{"idempotency_key"}, setter, db.NewUpsertSpec()); err != nil {
		return MailboxEntry{}, wrapErr("session.enqueue_mailbox", err)
	}
	rows, err := db.From(tblSessionInbox).WhereEq("idempotency_key", db.TextVal(idempotencyKey)).Limit(1).QueryRows(ctx, s.db.writer())
	if err != nil {
		return MailboxEntry{}, wrapErr("session.enqueue_mailbox.fetch", err)
	}
	items, err := scanMailboxRows(rows)
	if err != nil {
		return MailboxEntry{}, err
	}
	if len(items) == 0 {
		return MailboxEntry{}, errNotFound(fmt.Sprintf("inbox entry %s missing", idempotencyKey))
	}
	return items[0], nil
}

func (s *SessionService) WithdrawMailbox(ctx context.Context, idempotencyKey string, at int64) (bool, error) {
	setter := db.NewSetter().
		Set("status", db.TextVal(string(MailboxStatusWithdrawn))).
		Set("updated_at", db.IntVal(at)).
		Set("locked_until", db.NullVal())
	n, err := db.ExecUpdate(
		ctx, s.db.writer(),
		db.From(tblSessionInbox).WhereEq("idempotency_key", db.TextVal(idempotencyKey)).WhereEq("status", db.TextVal(string(MailboxStatusPending))),
		setter,
	)
	return n > 0, wrapErr("session.withdraw_mailbox", err)
}

func (s *SessionService) WithdrawMailboxByMessage(ctx context.Context, messageID string, at int64) (int64, error) {
	setter := db.NewSetter().
		Set("status", db.TextVal(string(MailboxStatusWithdrawn))).
		Set("updated_at", db.IntVal(at)).
		Set("locked_until", db.NullVal())
	n, err := db.ExecUpdate(
		ctx, s.db.writer(),
		db.From(tblSessionInbox).
			WhereEq("source_message_id", db.TextVal(messageID)).
			WhereNe("source", db.TextVal(string(MailboxSourceChannel))).
			WhereEq("status", db.TextVal(string(MailboxStatusPending))),
		setter,
	)
	return n, wrapErr("session.withdraw_mailbox_by_message", err)
}

func (s *SessionService) ClaimMailboxByKey(ctx context.Context, idempotencyKey string, at int64) (bool, error) {
	lockedUntil := at + DefaultMailboxLeaseMs
	q := applyMailboxClaimableFilter(db.From(tblSessionInbox).WhereEq("idempotency_key", db.TextVal(idempotencyKey)), at)
	setter := db.NewSetter().
		Set("status", db.TextVal(string(MailboxStatusClaimed))).
		Set("updated_at", db.IntVal(at)).
		Set("locked_until", db.IntVal(lockedUntil))
	n, err := db.ExecUpdate(ctx, s.db.writer(), q, setter)
	return n > 0, wrapErr("session.claim_mailbox_by_key", err)
}

func (s *SessionService) ClaimNextMailbox(ctx context.Context, sessionID string, at int64) (*MailboxEntry, error) {
	lockedUntil := at + DefaultMailboxLeaseMs
	exec := s.db.writer()
	rq := db.NewRawQuery(exec.Backend())
	rq.SQL(`UPDATE "session_inbox" SET "status" = 'claimed', "updated_at" = `).Bind(db.IntVal(at)).
		SQL(`, "locked_until" = `).Bind(db.IntVal(lockedUntil)).
		SQL(` WHERE "id" IN (SELECT "id" FROM "session_inbox" WHERE "recipient_kind" = 'session' AND "recipient_id" = `).Bind(db.TextVal(sessionID)).
		SQL(` AND "source" <> 'channel' AND ("status" = 'pending' OR ("status" = 'claimed' AND ("locked_until" IS NULL OR "locked_until" <= `).Bind(db.IntVal(at)).
		SQL(`))) ORDER BY "id" ASC LIMIT 1) AND ("status" = 'pending' OR ("status" = 'claimed' AND ("locked_until" IS NULL OR "locked_until" <= `).Bind(db.IntVal(at)).
		SQL(`))) RETURNING "id", "recipient_kind", "recipient_id", "idempotency_key", "source", "channel_id", "source_message_id", "reason", "wakes", "held_by", "payload", "status", "result", "created_at", "updated_at", "locked_until"`)
	rows, err := rq.QueryRows(ctx, exec)
	if err != nil {
		return nil, wrapErr("session.claim_next_mailbox", err)
	}
	items, err := scanMailboxRows(rows)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	return &items[0], nil
}

func (s *SessionService) SettleMailbox(ctx context.Context, id int64, ok bool, result *string, at int64) error {
	status := MailboxStatusFailed
	if ok {
		status = MailboxStatusDone
	}
	setter := db.NewSetter().
		Set("status", db.TextVal(string(status))).
		Set("result", db.OptTextVal(result)).
		Set("updated_at", db.IntVal(at)).
		Set("locked_until", db.NullVal())
	_, err := db.ExecUpdate(ctx, s.db.writer(), db.From(tblSessionInbox).WhereEq("id", db.IntVal(id)), setter)
	return wrapErr("session.settle_mailbox", err)
}

func (s *SessionService) ListMailbox(ctx context.Context, sessionID string) ([]MailboxEntry, error) {
	rows, err := db.From(tblSessionInbox).
		WhereEq("recipient_kind", db.TextVal("session")).
		WhereEq("recipient_id", db.TextVal(sessionID)).
		WhereNe("source", db.TextVal(string(MailboxSourceChannel))).
		OrderAsc("id").
		QueryRows(ctx, s.db.reader())
	if err != nil {
		return nil, wrapErr("session.list_mailbox", err)
	}
	return scanMailboxRows(rows)
}

func (s *SessionService) DrainPassiveContext(ctx context.Context, sessionID string, at int64) ([]MailboxEntry, error) {
	q := db.From(tblSessionInbox).
		WhereEq("recipient_kind", db.TextVal("session")).
		WhereEq("recipient_id", db.TextVal(sessionID)).
		WhereEq("source", db.TextVal(string(MailboxSourcePassiveContext))).
		WhereEq("status", db.TextVal(string(MailboxStatusPending)))
	setter := db.NewSetter().Set("status", db.TextVal(string(MailboxStatusDone))).Set("updated_at", db.IntVal(at))
	sqlStr, args, err := db.BuildUpdate(s.db.Backend(), q, setter, true)
	if err != nil {
		return nil, wrapErr("session.drain_passive_context.build", err)
	}
	rows, err := s.db.writer().QueryVal(ctx, sqlStr, args...)
	if err != nil {
		return nil, wrapErr("session.drain_passive_context", err)
	}
	items, err := scanMailboxRows(rows)
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items, nil
}

func (s *SessionService) HasPendingIssueComments(ctx context.Context, sessionID string) (bool, error) {
	ok, err := db.From(tblSessionInbox).
		WhereEq("recipient_kind", db.TextVal("session")).
		WhereEq("recipient_id", db.TextVal(sessionID)).
		WhereEq("source", db.TextVal(string(MailboxSourceIssueComment))).
		WhereEq("status", db.TextVal(string(MailboxStatusPending))).
		Exists(ctx, s.db.reader())
	return ok, wrapErr("session.has_pending_issue_comments", err)
}

func (s *SessionService) ClaimPendingIssueComments(ctx context.Context, sessionID string, at int64) ([]MailboxEntry, error) {
	lockedUntil := at + DefaultMailboxLeaseMs
	q := applyMailboxClaimableFilter(
		db.From(tblSessionInbox).
			WhereEq("recipient_kind", db.TextVal("session")).
			WhereEq("recipient_id", db.TextVal(sessionID)).
			WhereEq("source", db.TextVal(string(MailboxSourceIssueComment))),
		at,
	)
	setter := db.NewSetter().
		Set("status", db.TextVal(string(MailboxStatusClaimed))).
		Set("updated_at", db.IntVal(at)).
		Set("locked_until", db.IntVal(lockedUntil))
	sqlStr, args, err := db.BuildUpdate(s.db.Backend(), q, setter, true)
	if err != nil {
		return nil, wrapErr("session.claim_pending_issue_comments.build", err)
	}
	rows, err := s.db.writer().QueryVal(ctx, sqlStr, args...)
	if err != nil {
		return nil, wrapErr("session.claim_pending_issue_comments", err)
	}
	items, err := scanMailboxRows(rows)
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items, nil
}

func (s *SessionService) RequeueClaimedMailboxes(ctx context.Context, ids []int64, at int64) error {
	if len(ids) == 0 {
		return nil
	}
	chunkSize := MaxSQLBindParams - 4
	for start := 0; start < len(ids); start += chunkSize {
		end := start + chunkSize
		if end > len(ids) {
			end = len(ids)
		}
		setter := db.NewSetter().
			Set("status", db.TextVal(string(MailboxStatusPending))).
			Set("updated_at", db.IntVal(at)).
			Set("locked_until", db.NullVal())
		if _, err := db.ExecUpdate(
			ctx, s.db.writer(),
			db.From(tblSessionInbox).WhereInInts("id", ids[start:end]).WhereEq("status", db.TextVal(string(MailboxStatusClaimed))),
			setter,
		); err != nil {
			return wrapErr("session.requeue_claimed_mailboxes", err)
		}
	}
	return nil
}

func (s *SessionService) RecoverClaimedMailboxes(ctx context.Context, at int64) (int64, error) {
	setter := db.NewSetter().
		Set("status", db.TextVal(string(MailboxStatusPending))).
		Set("updated_at", db.IntVal(at)).
		Set("locked_until", db.NullVal())
	n, err := db.ExecUpdate(ctx, s.db.writer(), db.From(tblSessionInbox).WhereEq("status", db.TextVal(string(MailboxStatusClaimed))), setter)
	return n, wrapErr("session.recover_claimed_mailboxes", err)
}

func (s *SessionService) PruneSettledInboxBatch(ctx context.Context, beforeMs, limit int64) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	res, _, err := db.RunTx(ctx, s.db.Pool(), func(tx *db.Tx) (int64, error) {
		rq := db.NewRawQuery(tx.Backend())
		rq.SQL(`SELECT "id" FROM "session_inbox" WHERE "status" NOT IN ('pending', 'claimed') AND "updated_at" < `).
			Bind(db.IntVal(beforeMs)).
			SQL(` ORDER BY "updated_at" ASC, "id" ASC LIMIT `).
			Bind(db.IntVal(limit))
		rows, err := rq.QueryRows(ctx, tx)
		if err != nil {
			return 0, wrapErr("session.prune_settled_inbox.select", err)
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return 0, wrapErr("session.prune_settled_inbox.scan", err)
			}
			ids = append(ids, id)
		}
		rows.Close()
		if len(ids) == 0 {
			return 0, nil
		}
		var total int64
		for start := 0; start < len(ids); start += defaultInChunkSize {
			end := start + defaultInChunkSize
			if end > len(ids) {
				end = len(ids)
			}
			n, err := db.From(tblSessionInbox).WhereInInts("id", ids[start:end]).Delete(ctx, tx)
			if err != nil {
				return total, wrapErr("session.prune_settled_inbox.delete", err)
			}
			total += n
		}
		return total, nil
	})
	return res, err
}
