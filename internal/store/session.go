package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

func newSessionRepo(d *Database) *SessionRepo {
	return &SessionRepo{db: d}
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

func sessionRowToProtocol(r sqlitegen.Session) (protocol.Session, error) {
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
	var pendingAction *protocol.SessionPendingAction
	if r.PendingAction.Valid && r.PendingAction.String != "" {
		pa, err := parseEnum("session.pending_action", r.PendingAction.String, protocol.ParseSessionPendingAction)
		if err != nil {
			return protocol.Session{}, err
		}
		pendingAction = &pa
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
		Runs: r.Runs, LastRun: lastRun, Spent: spent,
		ToolConnections: toolConns, Machine: optStringPtr(r.Machine), Phase: phase,
		PendingAction: pendingAction, PendingRequestId: optStringPtr(r.PendingRequestID),
		Archived: optInt64Ptr(r.ArchivedAt),
	}, nil
}

func findSessionByDepartedImpl(ctx context.Context, exec db.Executor, id string, departed bool) (*protocol.Session, error) {
	row, err := sqliteQ(exec).SessionGetByDeparted(ctx, sqlitegen.SessionGetByDepartedParams{Departed: departed, ID: id})
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.find", err)
	}
	s, err := sessionRowToProtocol(row)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func putSessionImpl(ctx context.Context, exec db.Executor, s *protocol.Session, departed bool) error {
	ownerType, ownerID := sessionOwnerParts(s)
	var roleStr, modeStr, paStr *string
	if s.Role != nil {
		v := string(*s.Role)
		if v == string(protocol.AgentRoleOrchestrator) {
			v = string(protocol.AgentRoleWorker)
		}
		roleStr = &v
	}
	if s.Mode != nil {
		v := string(*s.Mode)
		modeStr = &v
	}
	if s.PendingAction != nil && *s.PendingAction != "" {
		v := string(*s.PendingAction)
		paStr = &v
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

	prevRow, prevErr := sqliteQ(exec).SessionGetByDeparted(ctx, sqlitegen.SessionGetByDepartedParams{Departed: false, ID: s.Id})

	p := sqlitegen.SessionUpsertParams{
		ID: s.Id, Controller: string(s.Controller), Role: nullString(roleStr),
		Name: s.Name, Profile: nullString(s.Profile), Runtime: s.Runtime,
		Brief: s.Brief, Cwd: nullString(s.Cwd), Policy: policyJSON,
		Bindings: bindingsJSON, HiredAt: s.HiredAt, Runs: s.Runs,
		LastRun: lastRunJSON, Spent: spentJSON, ToolConnections: toolConnsJSON,
		Machine: nullString(s.Machine), Phase: phaseJSON, Departed: departed,
		Mode: nullString(modeStr), OwnerType: nullString(ownerType), OwnerID: nullString(ownerID),
		ArchivedAt: nullInt64(s.Archived),
		PendingAction: nullString(paStr), PendingRequestID: nullString(s.PendingRequestId),
	}
	if s.Subject != nil {
		err = sqliteQ(exec).SessionUpsertWithOwner(ctx, sqlitegen.SessionUpsertWithOwnerParams(p))
	} else {
		err = sqliteQ(exec).SessionUpsert(ctx, p)
	}
	if err != nil {
		return wrapErr("session.put", err)
	}
	return reconcileSessionPostUpsert(ctx, exec, prevRow, prevErr, s)
}

func reconcileSessionPostUpsert(ctx context.Context, exec db.Executor, prevRow sqlitegen.Session, prevErr error, s *protocol.Session) error {
	if prevErr == nil && sessionEpochChanged(prevRow, s) {
		if err := removeExtraImpl(ctx, exec, s.Id); err != nil {
			return err
		}
	}
	if s.Policy.PermissionMode != "" && (prevErr != nil || !prevRow.PermissionMode.Valid || prevRow.PermissionMode.String != string(s.Policy.PermissionMode)) {
		cfgParams := sqlitegen.SessionPutConfigParams{
			PermissionMode: sql.NullString{String: string(s.Policy.PermissionMode), Valid: true},
			ID:             s.Id,
		}
		if prevErr == nil {
			cfgParams.Title = prevRow.Title
			cfgParams.Model = prevRow.Model
			cfgParams.Effort = prevRow.Effort
			cfgParams.UserQuestions = prevRow.UserQuestions
		}
		if err := sqliteQ(exec).SessionPutConfig(ctx, cfgParams); err != nil {
			return wrapErr("session.put_config", err)
		}
	}
	return nil
}

func sessionEpochChanged(prev sqlitegen.Session, next *protocol.Session) bool {
	if !strings.EqualFold(strings.TrimSpace(prev.Runtime), strings.TrimSpace(next.Runtime)) {
		return true
	}
	prevMachine := protocol.LocalMachineId
	if prev.Machine.Valid && strings.TrimSpace(prev.Machine.String) != "" {
		prevMachine = strings.TrimSpace(prev.Machine.String)
	}
	nextMachine := protocol.LocalMachineId
	if next.Machine != nil && strings.TrimSpace(*next.Machine) != "" {
		nextMachine = strings.TrimSpace(*next.Machine)
	}
	return prevMachine != nextMachine
}

func setSessionOwnerImpl(ctx context.Context, exec db.Executor, sessionID, ownerType, ownerID string) error {
	if ownerType == "workspace" || ownerType == "orchestrator" {
		ownerType = "project"
		ownerID = strings.TrimPrefix(ownerID, "project:")
	}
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
	return hydrateSessionRows(raw)
}

func (s *SessionRepo) All(ctx context.Context) ([]protocol.Session, error) {
	return allSessionsImpl(ctx, s.db.reader())
}

func (s *SessionRepo) AllInTx(ctx context.Context, tx *Tx) ([]protocol.Session, error) {
	return allSessionsImpl(ctx, tx.raw)
}

func (s *SessionRepo) Get(ctx context.Context, id string) (*protocol.Session, error) {
	return findSessionByDepartedImpl(ctx, s.db.reader(), id, false)
}

func (s *SessionRepo) GetInTx(ctx context.Context, tx *Tx, id string) (*protocol.Session, error) {
	return findSessionByDepartedImpl(ctx, tx.raw, id, false)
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

// SetPendingAction atomically updates durable (pending_action, pending_request_id) and dirties Sessions+Inbox slices.
func (s *SessionRepo) SetPendingAction(ctx context.Context, sessionID string, action *protocol.SessionPendingAction, requestID *string) error {
	var actionStr *string
	if action != nil && *action != "" {
		v := string(*action)
		actionStr = &v
	}
	return s.db.WriteTx(ctx, protocol.SliceMaskSessions|protocol.SliceMaskInbox, nil, func(tx *Tx) error {
		if err := sqliteQ(tx.raw).SessionSetPendingAction(ctx, sqlitegen.SessionSetPendingActionParams{
			PendingAction:    nullString(actionStr),
			PendingRequestID: nullString(requestID),
			ID:               sessionID,
		}); err != nil {
			return wrapErr("session.set_pending_action", err)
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
	return hydrateSessionRows(raw)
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
		AgentSession: nullString(extra.AgentSession), Run: sql.NullString{}, ID: sessionID,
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
	row, err := sqliteQ(exec).SessionGetExtra(ctx, sessionID)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, wrapErr("session.extra", err)
	}
	if !row.AgentSession.Valid {
		return nil, nil
	}
	return &SessionExtra{AgentSession: optStringPtr(row.AgentSession)}, nil
}

// Extra returns the persisted external runtime lease (`agent_session`) for a single session.
func (s *SessionRepo) Extra(ctx context.Context, sessionID string) (*SessionExtra, error) {
	return extraImpl(ctx, s.db.reader(), sessionID)
}
