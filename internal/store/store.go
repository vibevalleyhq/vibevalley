package store

import (
	"context"
	"database/sql"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
)

// Store is the single pure-persistence root bundling Database and all domain repos
// plus the 6-table DurableStore.
type Store struct {
	Database  *Database
	Outbox    *OutboxRepo
	Storage   *StorageRepo
	Media     *MediaRepo
	Channel   *ChannelRepo
	Connector *ConnectorRepo
	Note      *NoteRepo
	Session   *SessionRepo
	Issue     *IssueRepo
	Project   *ProjectRepo
	Pull      *PullRepo
	Link      *EntityLinkRepo
	Memory    *MemoryRepo
	Cron      *CronRepo
	Remote    *RemoteRepo
	KV        *KVRepo
	User      *UserRepo
	Durable   *DurableStore
}

// NewStore builds a Store over an existing Database.
func NewStore(d *Database) *Store {
	return &Store{
		Database:  d,
		Outbox:    newOutboxRepo(d),
		Storage:   newStorageRepo(d),
		Media:     newMediaRepo(d),
		Channel:   newChannelRepo(d),
		Connector: newConnectorRepo(d),
		Note:      newNoteRepo(d),
		Session:   newSessionRepo(d),
		Issue:     newIssueRepo(d),
		Project:   newProjectRepo(d),
		Pull:      newPullRepo(d),
		Link:      newEntityLinkRepo(d),
		Memory:    newMemoryRepo(d),
		Cron:      newCronRepo(d),
		Remote:    newRemoteRepo(d),
		KV:        newKVRepo(d),
		User:      newUserRepo(d),
		Durable:   d.Durable(),
	}
}

// OpenStore opens the default SQLite database at `<home>/server.db`, runs forward migrations,
// verifies all 38 tables/columns, and returns the ready Store.
func OpenStore(ctx context.Context, home string) (*Store, error) {
	d, err := Open(ctx, home)
	if err != nil {
		return nil, err
	}
	return NewStore(d), nil
}

// OpenStoreAt opens a SQLite database at an explicit file path.
func OpenStoreAt(ctx context.Context, path string) (*Store, error) {
	d, err := OpenAt(ctx, path)
	if err != nil {
		return nil, err
	}
	return NewStore(d), nil
}

// OpenStoreURL opens a SQLite database from a URL.
func OpenStoreURL(ctx context.Context, rawURL string) (*Store, error) {
	d, err := OpenURL(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	return NewStore(d), nil
}

// OpenStoreConfig opens a Store from an explicit kit/db.DatabaseConfig.
func OpenStoreConfig(ctx context.Context, cfg db.DatabaseConfig) (*Store, error) {
	d, err := OpenConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return NewStore(d), nil
}

func (s *Store) Close() error { return s.Database.Close() }
func (s *Store) SetOnDomainDirty(fn func(protocol.SliceMask, []protocol.DomainStampKind)) {
	s.Database.SetOnDomainDirty(fn)
}
func (s *Store) WriteTx(ctx context.Context, mask protocol.SliceMask, stamps []protocol.DomainStampKind, fn func(tx *db.Tx) error) error {
	return s.Database.WriteTx(ctx, mask, stamps, fn)
}
func (s *Store) WriteTxRetry(ctx context.Context, mask protocol.SliceMask, stamps []protocol.DomainStampKind, fn func(tx *db.Tx) error) error {
	return s.Database.WriteTxRetry(ctx, mask, stamps, fn)
}
func (s *Store) Pool() *db.SqlPool         { return s.Database.Pool() }
func (s *Store) Backend() db.Backend       { return s.Database.Backend() }
func (s *Store) Path() string              { return s.Database.Path() }
func (s *Store) Metrics() *db.QueryMetrics { return s.Database.Metrics() }

func (s *Store) NextSeq(ctx context.Context, name string, atLeast int64) (int64, error) {
	return s.Database.NextSeq(ctx, name, atLeast)
}

func (s *Store) BeginTx(ctx context.Context) (*db.Tx, error) {
	return s.Database.BeginTx(ctx)
}

func (s *Store) BeginReadTx(ctx context.Context) (*db.Tx, error) {
	return s.Database.BeginReadTx(ctx)
}

// --- Cross-service atomic transactions ---

func (s *Store) syncNoteLinksInTx(ctx context.Context, tx *db.Tx, noteID string, ty protocol.NoteType, links []protocol.NoteLinkRef, preview *protocol.NotePreview, acceptance *protocol.AcceptanceProgress, actor string, at int64) (bool, error) {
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
func (s *Store) CreateNoteCommit(ctx context.Context, commit NoteCreateCommit) error {
	return s.Database.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampNotes}, func(tx *db.Tx) error {
		noteID := commit.Note.ID
		ty := commit.Note.NoteType
		if err := addNoteImpl(ctx, tx, commit.Note); err != nil {
			return err
		}
		if err := addNoteVersionImpl(ctx, tx, commit.Version); err != nil {
			return err
		}
		if err := upsertCollabSnapshotImpl(ctx, tx, noteID, commit.DocSnapshot, commit.At); err != nil {
			return err
		}
		if err := setNoteSeqExec(ctx, tx, noteID, 1, commit.At); err != nil {
			return err
		}
		if commit.IssueID != nil {
			if err := setExplicitNoteOwner(ctx, tx, protocol.EntityKindIssue, commit.IssueID, noteID, commit.Actor, commit.At); err != nil {
				return err
			}
		}
		if commit.ChannelID != nil && *commit.ChannelID != "" {
			if err := setExplicitNoteOwner(ctx, tx, protocol.EntityKindChannel, commit.ChannelID, noteID, commit.Actor, commit.At); err != nil {
				return err
			}
		}
		if err := addFileChangeImpl(ctx, tx, noteID, 1, commit.Actor, commit.Frontiers, commit.Paths, nil, commit.At); err != nil {
			return err
		}
		if _, err := s.syncNoteLinksInTx(ctx, tx, noteID, ty, commit.ParsedLinks, commit.SyncPreview, nil, commit.Actor, commit.At); err != nil {
			return err
		}
		return nil
	})
}

// CommitNoteEdit atomically commits a note edit (snapshot, optional title, seq, human touched paths,
// file change log, optional accepted suggestion, parsed links, preview, and acceptance progress).
func (s *Store) CommitNoteEdit(ctx context.Context, commit NoteCommitInput) (bool, error) {
	var issueTouched bool
	err := s.Database.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampNotes}, func(tx *db.Tx) error {
		if err := upsertCollabSnapshotImpl(ctx, tx, commit.NoteID, commit.DocSnapshot, commit.At); err != nil {
			return err
		}
		if commit.NewTitle != nil {
			if err := setNoteTitleExec(ctx, tx, commit.NoteID, *commit.NewTitle, commit.At); err != nil {
				return err
			}
		}
		if err := setNoteSeqExec(ctx, tx, commit.NoteID, commit.NewSeq, commit.At); err != nil {
			return err
		}
		if commit.RecordHumanTouched {
			if err := recordHumanTouchedPathsConn(ctx, tx, commit.NoteID, commit.WrittenPaths); err != nil {
				return err
			}
		}
		if err := addFileChangeImpl(ctx, tx, commit.NoteID, commit.NewSeq, commit.Actor, commit.Frontiers, commit.WrittenPaths, commit.DeletedPaths, commit.At); err != nil {
			return err
		}
		if commit.AcceptedSuggestion != nil {
			if err := resolveSuggestionImpl(ctx, tx, commit.AcceptedSuggestion.SuggestionID, protocol.SuggestionStatusAccepted, commit.At, commit.AcceptedSuggestion.Resolver); err != nil {
				return err
			}
		}
		if commit.ParsedLinks != nil {
			touched, err := s.syncNoteLinksInTx(ctx, tx, commit.NoteID, commit.NoteType, *commit.ParsedLinks, commit.Preview, commit.Acceptance, commit.Actor, commit.At)
			if err != nil {
				return err
			}
			issueTouched = touched
			if touched {
				s.Database.markTxDirty(tx, protocol.SliceMaskBoard, protocol.StampIssues)
			}
			return nil
		}
		if commit.Preview != nil {
			if err := s.Note.SetPreviewInTx(ctx, tx, commit.NoteID, commit.Preview, commit.At); err != nil {
				return err
			}
		}
		return nil
	})
	return issueTouched, err
}

// AddNoteVersion atomically inserts a note_version row and advances note.version.
func (s *Store) AddNoteVersion(ctx context.Context, ver NewVersion) error {
	return s.Database.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampNotes}, func(tx *db.Tx) error {
		if err := addNoteVersionImpl(ctx, tx, ver); err != nil {
			return err
		}
		return setNoteVersionExec(ctx, tx, ver.NoteID, ver.Version, ver.CreatedAt)
	})
}

// UpdateNoteMeta atomically updates note metadata (title, in_tree, tree parent/order with cycle check,
// explicit issue owner) under per-note lock with CAS conflict retry.
func (s *Store) UpdateNoteMeta(ctx context.Context, update NoteMetaUpdate) error {
	unlock := s.Note.locks.Lock(update.NoteID)
	defer unlock()
	return s.Database.WriteTxRetry(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampNotes}, func(tx *db.Tx) error {
		if update.NewTitle != nil {
			if err := setNoteTitleExec(ctx, tx, update.NoteID, *update.NewTitle, update.At); err != nil {
				return err
			}
		}
		if update.InTree != nil {
			if err := setNoteInTreeExec(ctx, tx, update.NoteID, *update.InTree, update.At); err != nil {
				return err
			}
		}
		if update.TreeOrder != nil {
			if err := setNoteParentOrderConn(ctx, tx, update.NoteID, update.TreeOrder.ParentID, update.TreeOrder.SortOrder, update.At); err != nil {
				return err
			}
		}
		if update.ExplicitIssue != nil {
			if err := setExplicitNoteOwner(ctx, tx, protocol.EntityKindIssue, *update.ExplicitIssue, update.NoteID, "user:self", update.At); err != nil {
				return err
			}
		}
		return nil
	})
}

// IssueForSession resolves the Issue owned by a worker, drafting, or readonly helper session:
// 1. O(1) PK lookup on session.(owner_type, owner_id) (canonical spine)
// 2. Fallback narrow SQL prefilter for unbackfilled fixture rows.
func (s *Store) IssueForSession(ctx context.Context, sessionID string) (*protocol.Issue, error) {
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
func (s *Store) SessionsForIssues(ctx context.Context, sessionIDs, issueIDs []string) ([]protocol.Session, error) {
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
func (s *Store) SeedForTest(ctx context.Context, issues []protocol.Issue, sessions []SeedSession) error {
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
