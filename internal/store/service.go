package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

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
		if err := addNoteImpl(ctx, tx, commit.Note); err != nil {
			return struct{}{}, err
		}
		if err := addNoteVersionImpl(ctx, tx, commit.Version); err != nil {
			return struct{}{}, err
		}
		if err := upsertCollabSnapshotImpl(ctx, tx, noteID, commit.DocSnapshot, commit.At); err != nil {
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
		if err := addFileChangeImpl(ctx, tx, noteID, 1, commit.Actor, commit.Frontiers, commit.Paths, nil, commit.At); err != nil {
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
		if err := upsertCollabSnapshotImpl(ctx, tx, commit.NoteID, commit.DocSnapshot, commit.At); err != nil {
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
		if err := addFileChangeImpl(ctx, tx, commit.NoteID, commit.NewSeq, commit.Actor, commit.Frontiers, commit.WrittenPaths, commit.DeletedPaths, commit.At); err != nil {
			return false, err
		}
		if commit.AcceptedSuggestion != nil {
			if err := resolveSuggestionImpl(ctx, tx, commit.AcceptedSuggestion.SuggestionID, protocol.SuggestionStatusAccepted, commit.At, commit.AcceptedSuggestion.Resolver); err != nil {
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
		if err := addNoteVersionImpl(ctx, tx, ver); err != nil {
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

func listAppliedServerMigrations(ctx context.Context, pool *db.SqlPool, existing map[string]struct{}) ([]string, error) {
	if _, ok := existing[ServerMigrationsTable]; !ok {
		return nil, nil
	}
	rows, err := pool.Reader().QueryVal(ctx, fmt.Sprintf(`SELECT version FROM "%s" ORDER BY version`, ServerMigrationsTable))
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

// VerifySchema performs boot-time full column-level verification across all 38 tables
// (30 business + 2 kit mechanism + 6 durable agent tables), rejecting any missing table,
// missing column, or unexpected NOT NULL column without default.
func VerifySchema(ctx context.Context, pool *db.SqlPool, dbPath string) error {
	existing, err := db.ListExistingTables(ctx, pool, sqliteFTSPrefixes)
	if err != nil {
		return wrapErr("list existing tables", err)
	}
	applied, err := listAppliedServerMigrations(ctx, pool, existing)
	if err != nil {
		return wrapErr("list applied migrations", err)
	}
	actualCols, err := db.LoadActualColumns(ctx, pool, existing)
	if err != nil {
		return wrapErr("load actual columns", err)
	}
	expected := ExpectedFullSchema()
	drifts := db.CollectDrifts(expected, nil, existing, actualCols)
	if len(drifts) == 0 {
		return nil
	}
	report := &db.SchemaMismatchReport{
		Backend:           pool.Backend(),
		DBPath:            dbPath,
		MigrationsTable:   ServerMigrationsTable,
		LegacyUntracked:   false,
		AppliedMigrations: applied,
		Drifts:            drifts,
	}
	return errSchemaMismatch(report)
}
