package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// DefaultMailboxLeaseMs is the default crash-recovery lease duration for claimed session_inbox rows (5 minutes).
const DefaultMailboxLeaseMs = 5 * 60 * 1000

// SessionOwnerRef identifies a session's canonical (OwnerType, OwnerID) spine anchor.
type SessionOwnerRef struct {
	OwnerType string
	OwnerID   string
}

// SessionRepo provides SQLite persistence for sessions, runs, trajectories,
// and unified session_inbox mailboxes.
type SessionRepo struct {
	db            *Database
	subagentCache *subagentSummaryCache
}

func newSessionRepo(d *Database) *SessionRepo {
	return &SessionRepo{
		db:            d,
		subagentCache: newSubagentSummaryCache(),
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
		ArchivedAt: nullInt64(s.Archived),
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

func (s *SessionRepo) AllInTx(ctx context.Context, tx *Tx) ([]protocol.Session, error) {
	return allSessionsImpl(ctx, tx.raw, nil)
}

func (s *SessionRepo) Get(ctx context.Context, id string) (*protocol.Session, error) {
	return findSessionByDepartedImpl(ctx, s.db.reader(), id, false, s.subagentCache)
}

func (s *SessionRepo) GetInTx(ctx context.Context, tx *Tx, id string) (*protocol.Session, error) {
	return findSessionByDepartedImpl(ctx, tx.raw, id, false, nil)
}

func (s *SessionRepo) GetMany(ctx context.Context, ids []string) ([]protocol.Session, error) {
	return getManySessionsImpl(ctx, s.db.reader(), ids, false)
}

func (s *SessionRepo) Put(ctx context.Context, sess *protocol.Session, departed bool) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskSessions, nil, func(tx *Tx) error {
		return putSessionImpl(ctx, tx.raw, sess, departed)
	})
}

func (s *SessionRepo) PutInTx(ctx context.Context, tx *Tx, sess *protocol.Session, departed bool) error {
	if err := putSessionImpl(ctx, tx.raw, sess, departed); err != nil {
		return err
	}
	s.db.markTxDirty(tx, protocol.SliceMaskSessions)
	return nil
}

// SetArchived marks or clears the archived_at timestamp on a session and dirties SessionsSlice.
func (s *SessionRepo) SetArchived(ctx context.Context, sessionID string, archivedAt *int64) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskSessions, nil, func(tx *Tx) error {
		if err := sqliteQ(tx.raw).SessionSetArchived(ctx, sqlitegen.SessionSetArchivedParams{
			ArchivedAt: nullInt64(archivedAt),
			ID:         sessionID,
		}); err != nil {
			return wrapErr("session.set_archived", err)
		}
		return nil
	})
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
	return s.db.WriteTx(ctx, protocol.SliceMaskSessions, nil, func(tx *Tx) error {
		err := sqliteQ(tx.raw).SessionPutConfig(ctx, sqlitegen.SessionPutConfigParams{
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
	return s.db.WriteTx(ctx, protocol.SliceMaskSessions, nil, func(tx *Tx) error {
		if err := sqliteQ(tx.raw).SessionPutCrewState(ctx, sqlitegen.SessionPutCrewStateParams{
			CrewState: raw,
			ID:        id,
		}); err != nil {
			return wrapErr("session.put_crew", err)
		}
		return nil
	})
}

func putExtraImpl(ctx context.Context, exec db.Executor, sessionID string, extra SessionExtra) error {
	err := sqliteQ(exec).SessionPutExtra(ctx, sqlitegen.SessionPutExtraParams{
		AgentSession: nullString(extra.AgentSession), Run: nullString(extra.Run), ID: sessionID,
	})
	return wrapErr("session.put_extra", err)
}

func (s *SessionRepo) PutExtra(ctx context.Context, sessionID string, extra SessionExtra) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskSessions, nil, func(tx *Tx) error {
		return putExtraImpl(ctx, tx.raw, sessionID, extra)
	})
}

func removeExtraImpl(ctx context.Context, exec db.Executor, sessionID string) error {
	return wrapErr("session.remove_extra", sqliteQ(exec).SessionRemoveExtra(ctx, sessionID))
}

func (s *SessionRepo) RemoveExtra(ctx context.Context, sessionID string) error {
	return s.db.WriteTx(ctx, protocol.SliceMaskSessions, nil, func(tx *Tx) error {
		return removeExtraImpl(ctx, tx.raw, sessionID)
	})
}

func extraImpl(ctx context.Context, exec db.Executor, sessionID string) (*SessionExtra, error) {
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
		return &SessionExtra{}, nil
	}
	return &SessionExtra{AgentSession: optStringPtr(agentSess), Run: optStringPtr(run)}, nil
}

// Extra returns the persisted agent_session and run pointers for a single session.
func (s *SessionRepo) Extra(ctx context.Context, sessionID string) (*SessionExtra, error) {
	return extraImpl(ctx, s.db.reader(), sessionID)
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

func (s *SessionRepo) EnqueueMailbox(ctx context.Context, sessionID, idempotencyKey string, source MailboxSource, sourceMessageID *string, payload string, at int64) (MailboxEntry, error) {
	p := sqlitegen.SessionInsertMailboxDoNothingParams{
		RecipientID: sessionID, IdempotencyKey: idempotencyKey, Source: string(source),
		SourceMessageID: nullString(sourceMessageID), Wakes: source != MailboxSourcePassiveContext,
		Payload: payload, CreatedAt: at, UpdatedAt: at,
	}
	var entry MailboxEntry
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		q := sqliteQ(tx.raw)
		if err := q.SessionInsertMailboxDoNothing(ctx, p); err != nil {
			return wrapErr("session.enqueue_mailbox", err)
		}
		r, err := q.SessionGetMailboxByIdempotencyKey(ctx, idempotencyKey)
		if db.IsNotFound(err) {
			return errNotFound(fmt.Sprintf("inbox entry %s missing", idempotencyKey))
		}
		if err != nil {
			return wrapErr("session.enqueue_mailbox.fetch", err)
		}
		decoded, err := decodeMailboxRow(r)
		if err != nil {
			return err
		}
		entry = decoded
		return nil
	})
	return entry, err
}

func (s *SessionRepo) ClaimNextMailbox(ctx context.Context, sessionID string, at int64) (*MailboxEntry, error) {
	p := sqlitegen.SessionClaimNextMailboxParams{
		At: at, LockedUntil: sql.NullInt64{Int64: at + DefaultMailboxLeaseMs, Valid: true}, RecipientID: sessionID,
	}
	var entry *MailboxEntry
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		r, err := sqliteQ(tx.raw).SessionClaimNextMailbox(ctx, p)
		if db.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return wrapErr("session.claim_next_mailbox", err)
		}
		decoded, err := decodeMailboxRow(r)
		if err != nil {
			return err
		}
		entry = &decoded
		return nil
	})
	return entry, err
}

func (s *SessionRepo) SettleMailbox(ctx context.Context, id int64, ok bool, result *string, at int64) error {
	status := MailboxStatusFailed
	if ok {
		status = MailboxStatusDone
	}
	p := sqlitegen.SessionSettleMailboxParams{Status: string(status), Result: nullString(result), UpdatedAt: at, ID: id}
	return s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		return wrapErr("session.settle_mailbox", sqliteQ(tx.raw).SessionSettleMailbox(ctx, p))
	})
}

func (s *SessionRepo) PruneSettledInboxBatch(ctx context.Context, beforeMs, limit int64) (int64, error) {
	if limit <= 0 {
		return 0, nil
	}
	var total int64
	err := s.db.WriteTx(ctx, 0, nil, func(tx *Tx) error {
		ids, err := sqliteQ(tx.raw).SessionListPrunableSettledInboxIDs(ctx, sqlitegen.SessionListPrunableSettledInboxIDsParams{
			UpdatedAt: beforeMs, Limit: limit,
		})
		if err != nil {
			return wrapErr("session.prune_settled_inbox.select", err)
		}
		if len(ids) == 0 {
			return nil
		}
		for start := 0; start < len(ids); start += defaultInChunkSize {
			chunk := ids[start:min(start+defaultInChunkSize, len(ids))]
			n, err := sqliteQ(tx.raw).SessionDeleteInboxByIDs(ctx, chunk)
			if err != nil {
				return wrapErr("session.prune_settled_inbox.delete", err)
			}
			total += n
		}
		return nil
	})
	return total, err
}
