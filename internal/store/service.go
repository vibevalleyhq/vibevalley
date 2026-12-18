package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
	"uuid"

	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// Service is the single pure-persistence root bundling Database and all 14 domain services
// plus the 6-table DurableStore.
type Service struct {
	Database  *Database
	Outbox    *OutboxService
	Storage   *StorageService
	Media     *MediaService
	Channel   *ChannelService
	Connector *ConnectorService
	Note      *NoteService
	Session   *SessionService
	Issue     *IssueService
	Pull      *PullService
	Link      *EntityLinkService
	Memory    *MemoryService
	Cron      *CronService
	Remote    *RemoteService
	KV        *KVService
	User      *UserService
	Durable   *DurableStore
}

func newServiceFromDB(d *Database) *Service {
	return &Service{
		Database:  d,
		Outbox:    newOutboxService(d),
		Storage:   newStorageService(d),
		Media:     newMediaService(d),
		Channel:   newChannelService(d),
		Connector: newConnectorService(d),
		Note:      newNoteService(d),
		Session:   newSessionService(d),
		Issue:     newIssueService(d),
		Pull:      newPullService(d),
		Link:      newEntityLinkService(d),
		Memory:    newMemoryService(d),
		Cron:      newCronService(d),
		Remote:    newRemoteService(d),
		KV:        newKVService(d),
		User:      newUserService(d),
		Durable:   d.Durable(),
	}
}

// OpenService opens the default SQLite database at `<home>/server.db`, runs forward migrations,
// verifies all 38 tables/columns, and returns the ready Service.
func OpenService(ctx context.Context, home string) (*Service, error) {
	d, err := Open(ctx, home)
	if err != nil {
		return nil, err
	}
	return newServiceFromDB(d), nil
}

// OpenServiceAt opens a SQLite database at an explicit file path.
func OpenServiceAt(ctx context.Context, path string) (*Service, error) {
	d, err := OpenAt(ctx, path)
	if err != nil {
		return nil, err
	}
	return newServiceFromDB(d), nil
}

// OpenServiceURL opens a SQLite database from a URL.
func OpenServiceURL(ctx context.Context, rawURL string) (*Service, error) {
	d, err := OpenURL(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	return newServiceFromDB(d), nil
}

// OpenServiceConfig opens a Service from an explicit kit/db.DatabaseConfig.
func OpenServiceConfig(ctx context.Context, cfg db.DatabaseConfig) (*Service, error) {
	d, err := OpenConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return newServiceFromDB(d), nil
}

func (s *Service) Close() error                           { return s.Database.Close() }
func (s *Service) SetOnDirty(fn func(protocol.SliceMask)) { s.Database.SetOnDirty(fn) }
func (s *Service) Pool() *db.SqlPool                      { return s.Database.Pool() }
func (s *Service) Backend() db.Backend                    { return s.Database.Backend() }
func (s *Service) Path() string                           { return s.Database.Path() }
func (s *Service) Metrics() *db.QueryMetrics              { return s.Database.Metrics() }

func (s *Service) NextSeq(ctx context.Context, name string, atLeast int64) (int64, error) {
	return s.Database.NextSeq(ctx, name, atLeast)
}

func (s *Service) BeginTx(ctx context.Context) (*db.Tx, error) {
	return s.Database.BeginTx(ctx)
}

func (s *Service) BeginReadTx(ctx context.Context) (*db.Tx, error) {
	return s.Database.BeginReadTx(ctx)
}

// --- Cross-service atomic transactions ---

func (s *Service) syncNoteLinksInTx(ctx context.Context, tx *db.Tx, noteID string, ty protocol.NoteType, links []protocol.NoteLinkRef, preview *protocol.NotePreview, acceptance *protocol.AcceptanceProgress, actor string, at int64) (bool, error) {
	if err := replaceParsedLinksConn(ctx, tx, protocol.EntityRef{Kind: protocol.EntityKindNote, ID: noteID}, links, actor, at); err != nil {
		return false, err
	}
	if preview != nil {
		if err := s.Note.SetPreviewInTx(ctx, tx, noteID, preview, at); err != nil {
			return false, err
		}
	}
	if acceptance != nil {
		ok, err := s.Issue.SetAcceptanceProgressInTx(ctx, tx, noteID, *acceptance)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	if ty == protocol.NoteTypeDoc {
		owningIssue, err := s.Issue.FindByBodyNoteIDInTx(ctx, tx, noteID)
		if err != nil {
			return false, err
		}
		if owningIssue != nil {
			if err := replaceParsedLinksConn(ctx, tx, protocol.EntityRef{Kind: protocol.EntityKindIssue, ID: owningIssue.Id}, links, actor, at); err != nil {
				return false, err
			}
			return true, nil
		}
	}
	return false, nil
}

// CreateNoteCommit atomically creates a note, initial version, collab snapshot, seq=1 change log,
// explicit issue/channel links, and parsed links.
func (s *Service) CreateNoteCommit(ctx context.Context, commit NoteCreateCommit) error {
	_, _, err := db.RunTx(ctx, s.Database.Pool(), func(tx *db.Tx) (struct{}, error) {
		noteID := commit.Note.ID
		ty := commit.Note.NoteType
		if err := addNoteOn(ctx, tx, commit.Note); err != nil {
			return struct{}{}, err
		}
		if err := addNoteVersionOn(ctx, tx, commit.Version); err != nil {
			return struct{}{}, err
		}
		if err := upsertCollabSnapshotOn(ctx, tx, noteID, commit.DocSnapshot, commit.At); err != nil {
			return struct{}{}, err
		}
		if err := setNoteSeqExec(ctx, tx, noteID, 1, commit.At); err != nil {
			return struct{}{}, err
		}
		if commit.IssueID != nil {
			if err := setExplicitNoteOwner(ctx, tx, protocol.EntityKindIssue, commit.IssueID, noteID, commit.Actor, commit.At); err != nil {
				return struct{}{}, err
			}
		}
		if commit.ChannelID != nil && *commit.ChannelID != "" {
			if err := setExplicitNoteOwner(ctx, tx, protocol.EntityKindChannel, commit.ChannelID, noteID, commit.Actor, commit.At); err != nil {
				return struct{}{}, err
			}
		}
		if err := addFileChangeOn(ctx, tx, noteID, 1, commit.Actor, commit.Frontiers, commit.Paths, nil, commit.At); err != nil {
			return struct{}{}, err
		}
		if _, err := s.syncNoteLinksInTx(ctx, tx, noteID, ty, commit.ParsedLinks, commit.SyncPreview, nil, commit.Actor, commit.At); err != nil {
			return struct{}{}, err
		}
		s.Database.markTxDirty(tx, protocol.SliceMaskCollab)
		return struct{}{}, nil
	})
	return err
}

// CommitNoteEdit atomically commits a note edit (snapshot, optional title, seq, human touched paths,
// file change log, optional accepted suggestion, parsed links, preview, and acceptance progress).
func (s *Service) CommitNoteEdit(ctx context.Context, commit NoteCommitInput) (bool, error) {
	res, _, err := db.RunTx(ctx, s.Database.Pool(), func(tx *db.Tx) (bool, error) {
		if err := upsertCollabSnapshotOn(ctx, tx, commit.NoteID, commit.DocSnapshot, commit.At); err != nil {
			return false, err
		}
		if commit.NewTitle != nil {
			if err := setNoteTitleExec(ctx, tx, commit.NoteID, *commit.NewTitle, commit.At); err != nil {
				return false, err
			}
		}
		if err := setNoteSeqExec(ctx, tx, commit.NoteID, commit.NewSeq, commit.At); err != nil {
			return false, err
		}
		if commit.RecordHumanTouched {
			if err := recordHumanTouchedPathsConn(ctx, tx, commit.NoteID, commit.WrittenPaths); err != nil {
				return false, err
			}
		}
		if err := addFileChangeOn(ctx, tx, commit.NoteID, commit.NewSeq, commit.Actor, commit.Frontiers, commit.WrittenPaths, commit.DeletedPaths, commit.At); err != nil {
			return false, err
		}
		if commit.AcceptedSuggestion != nil {
			if err := resolveSuggestionOn(ctx, tx, commit.AcceptedSuggestion.SuggestionID, protocol.SuggestionStatusAccepted, commit.At, commit.AcceptedSuggestion.Resolver); err != nil {
				return false, err
			}
		}
		if commit.ParsedLinks != nil {
			return s.syncNoteLinksInTx(ctx, tx, commit.NoteID, commit.NoteType, *commit.ParsedLinks, commit.Preview, commit.Acceptance, commit.Actor, commit.At)
		}
		if commit.Preview != nil {
			if err := s.Note.SetPreviewInTx(ctx, tx, commit.NoteID, commit.Preview, commit.At); err != nil {
				return false, err
			}
		}
		return false, nil
	})
	return res, err
}

// AddNoteVersion atomically inserts a note_version row and advances note.version.
func (s *Service) AddNoteVersion(ctx context.Context, ver NewVersion) error {
	_, _, err := db.RunTx(ctx, s.Database.Pool(), func(tx *db.Tx) (struct{}, error) {
		if err := addNoteVersionOn(ctx, tx, ver); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, setNoteVersionExec(ctx, tx, ver.NoteID, ver.Version, ver.CreatedAt)
	})
	return err
}

// UpdateNoteMeta atomically updates note metadata (title, in_tree, tree parent/order with cycle check,
// explicit issue owner) under per-note lock with CAS conflict retry.
func (s *Service) UpdateNoteMeta(ctx context.Context, update NoteMetaUpdate) error {
	unlock := s.Note.locks.Lock(update.NoteID)
	defer unlock()
	_, _, err := db.RunTxRetry(ctx, s.Database.Pool(), db.TxOptions{
		MaxAttempts: DefaultCASAttempts,
		IsRetryable: IsRevisionConflict,
	}, func(tx *db.Tx) (struct{}, error) {
		if update.NewTitle != nil {
			if err := setNoteTitleExec(ctx, tx, update.NoteID, *update.NewTitle, update.At); err != nil {
				return struct{}{}, err
			}
		}
		if update.InTree != nil {
			if err := setNoteInTreeExec(ctx, tx, update.NoteID, *update.InTree, update.At); err != nil {
				return struct{}{}, err
			}
		}
		if update.TreeOrder != nil {
			if err := setNoteParentOrderConn(ctx, tx, update.NoteID, update.TreeOrder.ParentID, update.TreeOrder.SortOrder, update.At); err != nil {
				return struct{}{}, err
			}
		}
		if update.ExplicitIssue != nil {
			if err := setExplicitNoteOwner(ctx, tx, protocol.EntityKindIssue, *update.ExplicitIssue, update.NoteID, "user:self", update.At); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	return err
}

// IssueForSession resolves the Issue owned by a worker, drafting, or readonly helper session:
// 1. O(1) PK lookup on session.(owner_type, owner_id) (canonical spine)
// 2. Fallback narrow SQL prefilter for unbackfilled fixture rows.
func (s *Service) IssueForSession(ctx context.Context, sessionID string) (*protocol.Issue, error) {
	owner, err := s.Session.OwnerOf(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if owner != nil && owner.OwnerType == "issue" {
		iss, err := s.Issue.Get(ctx, owner.OwnerID)
		if err != nil {
			return nil, err
		}
		if iss != nil {
			return iss, nil
		}
	}

	exec := s.Database.reader()
	var candidateIDs []string
	pattern := `"` + sessionID + `"`
	candidateIDs, err = sqliteQ(exec).ServiceFindIssueIDsBySessionPattern(ctx, pattern)
	if err != nil {
		return nil, wrapErr("service.issue_for_session", err)
	}

	for _, cid := range candidateIDs {
		cand, err := s.Issue.Get(ctx, cid)
		if err != nil {
			return nil, err
		}
		if cand == nil {
			continue
		}
		for _, a := range cand.Assignments {
			for _, e := range a.Executions {
				if e.Session == sessionID {
					return cand, nil
				}
			}
		}
		if cand.Refining != nil && cand.Refining.Session == sessionID {
			return cand, nil
		}
	}
	return nil, nil
}

// SessionsForIssues loads only the sessions needed to derive a single issue (and its descendants):
// targeted batched PK lookup for sessionIDs plus any refining or issue-owned sessions attached to issueIDs.
func (s *Service) SessionsForIssues(ctx context.Context, sessionIDs, issueIDs []string) ([]protocol.Session, error) {
	needed := make(map[string]struct{}, len(sessionIDs))
	for _, sid := range sessionIDs {
		needed[sid] = struct{}{}
	}
	if len(issueIDs) > 0 {
		exec := s.Database.reader()
		refiningSessions, err := queryChunked(issueIDs, func(chunk []string) ([]string, error) {
			var (
				raws []sql.NullString
				err  error
			)
			raws, err = sqliteQ(exec).ServiceListIssueRefiningByIDs(ctx, chunk)
			if err != nil {
				return nil, wrapErr("service.sessions_for_issues.refining", err)
			}
			var part []string
			for _, raw := range raws {
				if raw.Valid {
					ref, err := db.DecodeJSON[protocol.IssueRefining](raw.String)
					if err != nil {
						return nil, errCustom("corrupt issue.refining JSON: " + err.Error())
					}
					part = append(part, ref.Session)
				}
			}
			return part, nil
		})
		if err != nil {
			return nil, err
		}
		for _, sid := range refiningSessions {
			needed[sid] = struct{}{}
		}
		ownedIDs, err := s.Session.IDsForIssueOwners(ctx, issueIDs)
		if err != nil {
			return nil, err
		}
		for _, sid := range ownedIDs {
			needed[sid] = struct{}{}
		}
	}
	return s.Session.GetMany(ctx, mapKeys(needed))
}

// SeedSession pairs a Session with its departed flag for SeedForTest.
type SeedSession struct {
	Session  protocol.Session
	Departed bool
}

// SeedForTest seeds issue and session fixtures directly into persistence for integration tests.
func (s *Service) SeedForTest(ctx context.Context, issues []protocol.Issue, sessions []SeedSession) error {
	if len(issues) > 0 {
		if err := s.Issue.PutBatch(ctx, issues); err != nil {
			return err
		}
		_, _, err := db.RunTx(ctx, s.Database.Pool(), func(tx *db.Tx) (struct{}, error) {
			for _, iss := range issues {
				if len(iss.Relations) > 0 {
					if err := replaceIssueRelationsConn(ctx, tx, iss.Id, iss.Relations, "user:self", iss.CreatedAt); err != nil {
						return struct{}{}, err
					}
				}
				if iss.Repo != nil {
					if err := syncPrimaryProjectConn(ctx, tx, protocol.EntityRef{Kind: protocol.EntityKindIssue, ID: iss.Id}, iss.Repo, "user:self", iss.CreatedAt); err != nil {
						return struct{}{}, err
					}
				}
			}
			return struct{}{}, nil
		})
		if err != nil {
			return err
		}
	}
	for i := range sessions {
		if err := s.Session.Put(ctx, &sessions[i].Session, sessions[i].Departed); err != nil {
			return err
		}
	}
	return nil
}

func sqliteQ(exec db.Executor) *sqlitegen.Queries {
	return sqlitegen.New(exec)
}

func nullString(p *string) sql.NullString {
	if p == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *p, Valid: true}
}

func nullInt64(p *int64) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *p, Valid: true}
}

func nullBool(p *bool) sql.NullBool {
	if p == nil {
		return sql.NullBool{}
	}
	return sql.NullBool{Bool: *p, Valid: true}
}

func mustJSONStringSlice(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(items)
	return string(b)
}

var sqliteFTSPrefixes = []string{
	"channel_message_fts",
	"memory_fts",
	"attachment_fts",
}

func listAppliedMigrations(ctx context.Context, pool *db.SqlPool, existing map[string]struct{}) ([]string, error) {
	if _, ok := existing[MigrationsTable]; !ok {
		return nil, nil
	}
	rows, err := pool.Reader().QueryVal(ctx, fmt.Sprintf(`SELECT "version" FROM "%s" ORDER BY "version"`, MigrationsTable))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var versions []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		versions = append(versions, v)
	}
	return versions, rows.Err()
}

// VerifySchema performs boot-time full column-level verification across all tables
// declared in internal/store/sqlite/schema.sql, rejecting unknown ahead-of-binary
// migrations, missing tables, missing columns, or unexpected NOT NULL columns without defaults.
func VerifySchema(ctx context.Context, pool *db.SqlPool, dbPath string) error {
	existing, err := db.ListExistingTables(ctx, pool, sqliteFTSPrefixes)
	if err != nil {
		return wrapErr("list existing tables", err)
	}
	applied, err := listAppliedMigrations(ctx, pool, existing)
	if err != nil {
		return wrapErr("list applied migrations", err)
	}
	if unknown, err := db.UnknownAppliedMigrations(ctx, pool, MigrationsTable, Migrations); err != nil {
		return wrapErr("check unknown migrations", err)
	} else if len(unknown) > 0 {
		return errSchemaMismatch(&db.SchemaMismatchReport{
			Backend:           pool.Backend(),
			DBPath:            dbPath,
			MigrationsTable:   MigrationsTable,
			AppliedMigrations: applied,
			UnknownMigrations: unknown,
		})
	}
	actualCols, err := db.LoadActualColumns(ctx, pool, existing)
	if err != nil {
		return wrapErr("load actual columns", err)
	}
	drifts := db.CollectDrifts(ExpectedFullSchema(), nil, existing, actualCols)
	if len(drifts) == 0 {
		return nil
	}
	return errSchemaMismatch(&db.SchemaMismatchReport{
		Backend:           pool.Backend(),
		DBPath:            dbPath,
		MigrationsTable:   MigrationsTable,
		AppliedMigrations: applied,
		Drifts:            drifts,
	})
}

// DbErrorKind classifies opaque persistence errors exposed by internal/store.
type DbErrorKind uint8

const (
	DbErrInternal DbErrorKind = iota
	DbErrNotFound
	DbErrRevisionConflict
	DbErrSchemaMismatch
	DbErrRefused
)

// DbError is the opaque error type returned by Database and Service methods so callers
// outside internal/storesql never depend on database/sql or SQLite/PG driver internals.
type DbError struct {
	Kind           DbErrorKind
	Msg            string
	Cause          error
	SchemaReport   *db.SchemaMismatchReport
	ConflictEntity string
	ConflictID     string
	ExpectedRev    int64
	ActualRev      *int64
}

func (e *DbError) Error() string {
	if e.SchemaReport != nil {
		return e.SchemaReport.Error()
	}
	if e.Kind == DbErrRevisionConflict {
		actual := "none"
		if e.ActualRev != nil {
			actual = strconv.FormatInt(*e.ActualRev, 10)
		}
		return fmt.Sprintf("%s %s revision conflict: expected %d, actual %s", e.ConflictEntity, e.ConflictID, e.ExpectedRev, actual)
	}
	if e.Cause != nil && e.Msg != "" {
		return fmt.Sprintf("%s: %v", e.Msg, e.Cause)
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return e.Msg
}

func (e *DbError) Unwrap() error { return e.Cause }

func wrapErr(msg string, err error) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*DbError](err); ok {
		return err
	}
	if rc, ok := errors.AsType[*db.RevisionConflictError](err); ok {
		return &DbError{
			Kind:           DbErrRevisionConflict,
			ConflictEntity: rc.Table,
			ConflictID:     rc.ID,
			ExpectedRev:    rc.Expected,
			ActualRev:      rc.Actual,
			Cause:          err,
		}
	}
	if db.IsNotFound(err) {
		return &DbError{Kind: DbErrNotFound, Msg: msg, Cause: err}
	}
	return &DbError{Kind: DbErrInternal, Msg: msg, Cause: err}
}

func errCustom(msg string) *DbError {
	return &DbError{Kind: DbErrInternal, Msg: msg}
}

func errNotFound(msg string) *DbError {
	return &DbError{Kind: DbErrNotFound, Msg: msg}
}

func errRefused(msg string) *DbError {
	return &DbError{Kind: DbErrRefused, Msg: msg}
}

func errSchemaMismatch(report *db.SchemaMismatchReport) *DbError {
	return &DbError{Kind: DbErrSchemaMismatch, SchemaReport: report}
}

// SchemaMismatch extracts the SchemaMismatchReport from err if present.
func SchemaMismatch(err error) *db.SchemaMismatchReport {
	if de, ok := errors.AsType[*DbError](err); ok && de.SchemaReport != nil {
		return de.SchemaReport
	}
	if rep, ok := errors.AsType[*db.SchemaMismatchReport](err); ok {
		return rep
	}
	return nil
}

// IsSchemaMismatch reports whether err is a startup schema verification failure.
func IsSchemaMismatch(err error) bool { return SchemaMismatch(err) != nil }

// IsRevisionConflict reports whether err is an optimistic-locking CAS revision conflict.
func IsRevisionConflict(err error) bool {
	if de, ok := errors.AsType[*DbError](err); ok && de.Kind == DbErrRevisionConflict {
		return true
	}
	return db.IsRevisionConflict(err)
}

// IsNotFound reports whether err represents a missing row or entity.
func IsNotFound(err error) bool {
	if de, ok := errors.AsType[*DbError](err); ok && de.Kind == DbErrNotFound {
		return true
	}
	return db.IsNotFound(err)
}

// IsRefused reports whether err is a domain refusal (e.g. note move cycle).
func IsRefused(err error) bool {
	de, ok := errors.AsType[*DbError](err)
	return ok && de.Kind == DbErrRefused
}

// IsUniqueViolation reports whether err is a SQL unique/PK violation.
func IsUniqueViolation(err error) bool { return db.IsUniqueViolation(err) }

// IsFKViolation reports whether err is a SQL foreign key constraint violation.
func IsFKViolation(err error) bool { return db.IsForeignKeyViolation(err) }

const (
	// DefaultCASAttempts is the default retry budget for optimistic-locking CAS transactions.
	DefaultCASAttempts = 8
	// MaxSQLBindParams is the conservative SQLite SQL bind parameter ceiling.
	MaxSQLBindParams = db.MaxSQLBindParams
	// defaultInChunkSize leaves generous headroom for fixed predicates alongside IN lists.
	defaultInChunkSize = MaxSQLBindParams - 16
)

func newUUIDv7() string {
	return uuid.NewV7().String()
}

func optStringPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	v := ns.String
	return &v
}

func optInt64Ptr(ni sql.NullInt64) *int64 {
	if !ni.Valid {
		return nil
	}
	v := ni.Int64
	return &v
}

func nonemptyPtr(s string) *string {
	if s == "" {
		return nil
	}
	v := s
	return &v
}

// parseEnum fails loudly on any corrupt enum string read from SQLite.
func parseEnum[T any](kind, raw string, parse func(string) (T, bool)) (T, error) {
	v, ok := parse(raw)
	if !ok {
		var zero T
		return zero, errCustom(fmt.Sprintf("corrupt %s value %q in database", kind, raw))
	}
	return v, nil
}

// fts5TrigramPhrase converts raw search text into a SQLite FTS5 trigram exact phrase query.
// Returns ("", false) when the query has fewer than 3 Unicode code points (falling back to LIKE).
func fts5TrigramPhrase(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if utf8.RuneCountInString(trimmed) < 3 {
		return "", false
	}
	return `"` + strings.ReplaceAll(trimmed, `"`, `""`) + `"`, true
}

func queryChunked[T any](ids []string, fn func(chunk []string) ([]T, error)) ([]T, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var out []T
	for start := 0; start < len(ids); start += defaultInChunkSize {
		end := min(start+defaultInChunkSize, len(ids))
		part, err := fn(ids[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, part...)
	}
	return out, nil
}

// NewMemory is the insert payload for a persisted agent memory row.
type NewMemory struct {
	ID         string
	Agent      string
	Kind       protocol.MemoryKind
	Scope      string
	Title      *string
	Body       string
	Repo       *string
	Session    *string
	Author     protocol.ActorKind
	Importance int64
	CreatedAt  int64
}

// SessionConfig holds per-session model/title/effort/permission preferences stored on `session`.
type SessionConfig struct {
	UserQuestions  *bool                           `json:"userQuestions,omitempty"`
	Title          *string                         `json:"title,omitempty"`
	Model          *string                         `json:"model,omitempty"`
	Effort         *string                         `json:"effort,omitempty"`
	PermissionMode *protocol.SessionPermissionMode `json:"permissionMode,omitempty"`
}

// SessionRuntimeRef holds runtime session resumption pointers (`agentSession`, active `run`).
type SessionRuntimeRef struct {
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

// MailboxEntry is a session-addressed durable work item in `session_inbox`.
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

// ConnectorAccountRow is the domain persistence view of a `connector_account` row.
// String() redacts Secrets so tokens never leak into logs.
type ConnectorAccountRow struct {
	Secrets      string
	User         string
	PairCode     string
	Cursor       string
	ReplyContext string
	LastInbound  int64
	PausedUntil  int64
	ConnectedAt  int64
	Channel      *string
}

func (r ConnectorAccountRow) String() string {
	return fmt.Sprintf(
		"ConnectorAccountRow{Secrets:***, User:%q, PairCode:%q, Cursor:%q, LastInbound:%d, PausedUntil:%d, ConnectedAt:%d, Channel:%v}",
		r.User, r.PairCode, r.Cursor, r.LastInbound, r.PausedUntil, r.ConnectedAt, r.Channel,
	)
}

type ConnectorInboundRow struct {
	ID     string
	From   string
	Text   string
	Reply  string
	Quoted string
}

type ConnectorOutgoingRow struct {
	Seq     int64
	Message string
	Body    string
	Meta    *string
}

type ChannelRow struct {
	ID          string
	Type        protocol.ChannelType
	IsDefault   bool
	RootID      *string
	RootNumber  *int64
	LastNumber  *int64
	ReplyCount  int64
	CreatedAt   int64
	Name        *string
	Description *string
	Repo        *string
	ParentID    *string
	Revision    int64
	Category    *string
	Position    *int64
	ArchivedAt  *int64
	Notify      protocol.Notify
}

func EmptyChannelRow(id string, kind protocol.ChannelType, createdAt int64) ChannelRow {
	return ChannelRow{
		ID:        id,
		Type:      kind,
		CreatedAt: createdAt,
		Notify:    protocol.NotifyAll,
	}
}

type NewChannel struct {
	ID          string
	IsDefault   bool
	Name        string
	Description *string
	Repo        *string
	At          int64
}

type NewThread struct {
	ID         string
	RootID     string
	RootNumber int64
	ParentID   string
	At         int64
}

type ParticipantRow struct {
	ChannelID  string
	ID         string
	Kind       protocol.ActorKind
	Name       string
	AgentID    *string
	IsHome     bool
	FromNumber *int64
	ReadNumber int64
	ReadAt     *int64
	JoinedAt   int64
	LeftAt     *int64
}

func DirectoryParticipant(id string, kind protocol.ActorKind, name string, agentID *string, at int64) ParticipantRow {
	return ParticipantRow{
		ID:       id,
		Kind:     kind,
		Name:     name,
		AgentID:  agentID,
		JoinedAt: at,
	}
}

type MsgRow struct {
	ID          string
	ChannelID   string
	Number      int64
	SenderID    string
	Kind        protocol.MessageKind
	Body        string
	Meta        *string
	SendKey     *string
	CreatedAt   int64
	Revision    int64
	ReplyNumber *int64
	EditedAt    *int64
	DeletedAt   *int64
	PinnedAt    *int64
	Reactions   *string
	SenderName  string
	SenderKind  protocol.ActorKind
	SenderAgent *string
}

type PlacedRow struct {
	Row         MsgRow
	ChannelType protocol.ChannelType
	RootNumber  *int64
	TopID       string
	ChannelName string
}

type UnreadRow struct {
	Type             protocol.ChannelType
	RootNumber       *int64
	ChannelName      string
	Unread           int64
	MentionsYou      bool
	LatestSenderName *string
}

type SearchParams struct {
	Text     string
	Channel  string
	Sender   string
	HasFile  bool
	HasImage bool
	HasLink  bool
	After    int64
	Before   int64
	N        int64
}

type NewMessage struct {
	ID          string
	ChannelID   string
	Sender      string
	SenderKind  protocol.ActorKind
	SenderName  string
	SenderAgent *string
	Kind        protocol.MessageKind
	Body        string
	Meta        *string
	SystemCode  *string
	SendKey     *string
	At          int64
	Revision    int64
	ReplyNumber *int64
}

// MediaInputQuota aggregates total bytes and entries currently stored in `media_input`.
type MediaInputQuota struct {
	Bytes   int64
	Entries int64
}
