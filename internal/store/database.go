package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitedb "vibevalley.dev/vibevalley/internal/store/sqlite"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/db"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

const (
	readPoolMaxConnections = 6
	sqliteOptimizeInterval = 4 * time.Hour
	migrationBackupsKeep   = 5
)

// Database is the single shared SQLite database handle:
//   - Physically separated writePool (MaxOpenConns=1, _txlock=immediate, WAL)
//     and readPool (query_only=ON, max=6).
//   - Mechanism tables (`seq_counter`, `outbox_item`) run on kit/db SeqAllocator and SqlOutbox.
//   - Durable execution tables (6 `durable_*` tables) run on DurableStore.
type Database struct {
	config    db.DatabaseConfig
	pool      *db.SqlPool
	seq       *db.SeqAllocator
	outbox    *db.SqlOutbox
	durable   *DurableStore
	tasks     *core.TaskGroup
	onDirty   atomic.Pointer[func(protocol.SliceMask)]
	closeOnce sync.Once
}

func hasPreSquashServerMigrations(ctx context.Context, pool *db.SqlPool) (bool, error) {
	const existsSQL = `SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'seaql_server_migrations' LIMIT 1`
	var one int
	err := pool.Writer().QueryRowVal(ctx, existsSQL).Scan(&one)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	rows, err := pool.Writer().QueryVal(ctx, fmt.Sprintf(`SELECT version FROM "%s"`, ServerMigrationsTable))
	if err != nil {
		return false, err
	}
	defer rows.Close()

	hasAny := false
	for rows.Next() {
		hasAny = true
		var v string
		if err := rows.Scan(&v); err != nil {
			return false, err
		}
		if v == BaselineMigrationVersion {
			return false, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	return hasAny, nil
}

func sqliteHasUserTables(ctx context.Context, pool *db.SqlPool) (bool, error) {
	var cnt int64
	if err := pool.Writer().QueryRowVal(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`).Scan(&cnt); err != nil {
		return false, err
	}
	return cnt > 0, nil
}

func nextMigrationBackupPath(backupDir string, tsMs int64) string {
	first := filepath.Join(backupDir, fmt.Sprintf("%d.db", tsMs))
	if _, err := os.Stat(first); os.IsNotExist(err) {
		return first
	}
	for n := 2; n <= 999; n++ {
		cand := filepath.Join(backupDir, fmt.Sprintf("%d-%d.db", tsMs, n))
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return filepath.Join(backupDir, fmt.Sprintf("%d-%d.db", tsMs, os.Getpid()))
}

func pruneOldMigrationBackups(backupDir string, keep int) {
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".db") {
			files = append(files, e.Name())
		}
	}
	if len(files) <= keep {
		return
	}
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	for _, name := range files[keep:] {
		_ = os.Remove(filepath.Join(backupDir, name))
	}
}

func backupSQLiteBeforeMigration(ctx context.Context, pool *db.SqlPool, dbPath string, forceBackup bool) (string, error) {
	if dbPath == "" {
		return "", nil
	}
	hasTables, err := sqliteHasUserTables(ctx, pool)
	if err != nil || !hasTables {
		return "", err
	}
	if !forceBackup {
		srvPending, err := HasPendingServerMigrations(ctx, pool)
		if err != nil {
			return "", err
		}
		durPending, err := HasPendingDurableMigrations(ctx, pool)
		if err != nil {
			return "", err
		}
		if !srvPending && !durPending {
			return "", nil
		}
	}

	home := filepath.Dir(dbPath)
	if home == "" || home == "." {
		return "", nil
	}
	backupDir := filepath.Join(home, "backups", "migrations")
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return "", wrapErr("create backup dir", err)
	}

	backupPath := nextMigrationBackupPath(backupDir, time.Now().UnixMilli())
	escaped := strings.ReplaceAll(backupPath, "'", "''")
	if err := pool.ExecScript(ctx, fmt.Sprintf("VACUUM INTO '%s';", escaped)); err != nil {
		return "", wrapErr("vacuum pre-migration sqlite backup", err)
	}
	slog.Info("created pre-migration sqlite backup", slog.String("backup", backupPath))
	pruneOldMigrationBackups(backupDir, migrationBackupsKeep)
	return backupPath, nil
}

func runMigrationsAndVerify(ctx context.Context, pool *db.SqlPool, dbPath string) error {
	preSquash, err := hasPreSquashServerMigrations(ctx, pool)
	if err != nil {
		return wrapErr("check pre-squash migrations", err)
	}
	if pool.Backend() == db.BackendSQLite && dbPath != "" {
		if _, err := backupSQLiteBeforeMigration(ctx, pool, dbPath, preSquash); err != nil {
			return err
		}
	}
	if preSquash {
		slog.Info("clearing pre-squash server migration history before applying baseline",
			slog.String("backend", pool.Backend().String()),
			slog.String("baseline", BaselineMigrationVersion),
		)
		if err := pool.ExecScript(ctx, fmt.Sprintf(`DELETE FROM "%s";`, ServerMigrationsTable)); err != nil {
			return wrapErr("clear pre-squash history", err)
		}
	}

	if _, err := MigrationUp(ctx, pool); err != nil {
		return err
	}
	if err := VerifySchema(ctx, pool, dbPath); err != nil {
		if rep := SchemaMismatch(err); rep != nil {
			slog.Error("post-migration database schema verification failed",
				slog.String("backend", pool.Backend().String()),
				slog.String("detail", rep.FormatDetail()),
			)
		}
		return err
	}
	return nil
}

// Open opens `<home>/server.db` with split SQLite read/write pools, runs all migrations,
// and verifies all 38 tables at column level.
func Open(ctx context.Context, home string) (*Database, error) {
	return OpenAt(ctx, filepath.Join(home, "server.db"))
}

// OpenAt opens a SQLite database at path with split read/write pools, runs migrations, and verifies schema.
func OpenAt(ctx context.Context, path string) (*Database, error) {
	return OpenConfig(ctx, db.SQLiteDatabaseConfig(path))
}

// OpenURL opens a SQLite database from a URL (`sqlite:...`).
func OpenURL(ctx context.Context, rawURL string) (*Database, error) {
	cfg, err := db.ParseDatabaseURL(rawURL)
	if err != nil {
		return nil, wrapErr("parse database url", err)
	}
	return OpenConfig(ctx, cfg)
}

var (
	testTemplateOnce  sync.Once
	testTemplateBytes []byte
)

func isGoTestBinary() bool {
	return flag.Lookup("test.v") != nil
}

func testTemplateCachePath() string {
	h := sha256.New()
	_, _ = h.Write([]byte("vv-store-tpl-v1\n"))
	for _, m := range sqlitedb.ServerMigrations() {
		_, _ = h.Write([]byte(m.Version))
		_, _ = h.Write([]byte(m.Filename))
		_, _ = h.Write([]byte(m.SQL))
	}
	for _, m := range sqlitedb.DurableMigrations() {
		_, _ = h.Write([]byte(m.Version))
		_, _ = h.Write([]byte(m.Filename))
		_, _ = h.Write([]byte(m.SQL))
	}
	_, _ = h.Write([]byte(sqlitedb.CanonicalSchemaSQL))
	sum := h.Sum(nil)
	return filepath.Join(os.TempDir(), "vv-store-tpl-"+hex.EncodeToString(sum[:8])+".db")
}

func loadTestTemplateBytes() []byte {
	testTemplateOnce.Do(func() {
		cachePath := testTemplateCachePath()
		if raw, err := os.ReadFile(cachePath); err == nil && len(raw) > 0 {
			testTemplateBytes = raw
			return
		}
		tmpDir, err := os.MkdirTemp("", "vv-store-tpl-*")
		if err != nil {
			return
		}
		defer os.RemoveAll(tmpDir)
		tplPath := filepath.Join(tmpDir, "template.db")
		wCfg := db.WriterSQLiteConfig(tplPath).WithServerPragmas()
		rCfg := db.ReaderSQLiteConfig(tplPath, 1).WithServerPragmas()
		bg := context.Background()
		pool, err := db.OpenSQLiteSplit(bg, tplPath, wCfg, rCfg)
		if err != nil {
			return
		}
		if err := runMigrationsAndVerify(bg, pool, tplPath); err != nil {
			_ = pool.Close()
			return
		}
		_ = pool.ExecScript(bg, "PRAGMA wal_checkpoint(TRUNCATE);")
		if err := pool.Close(); err != nil {
			return
		}
		raw, err := os.ReadFile(tplPath)
		if err != nil || len(raw) == 0 {
			return
		}
		testTemplateBytes = raw
		if tf, err := os.CreateTemp(os.TempDir(), "vv-store-tpl-*.tmp"); err == nil {
			tmpFile := tf.Name()
			_, wErr := tf.Write(raw)
			cErr := tf.Close()
			if wErr == nil && cErr == nil {
				if os.Rename(tmpFile, cachePath) != nil {
					_ = os.Remove(tmpFile)
				}
			} else {
				_ = os.Remove(tmpFile)
			}
		}
	})
	return testTemplateBytes
}

// OpenConfig opens a SQLite (split pools) database, runs all migrations, and verifies all 38 tables.
func OpenConfig(ctx context.Context, cfg db.DatabaseConfig) (*Database, error) {
	var pool *db.SqlPool
	var err error
	var dbPath string
	seededFromTemplate := false

	switch cfg.Backend {
	case db.BackendSQLite:
		if cfg.Path == "" {
			pool, err = db.OpenSQLiteInMemory(ctx)
			if err != nil {
				return nil, wrapErr("open in-memory sqlite", err)
			}
			if err := runMigrationsAndVerify(ctx, pool, ""); err != nil {
				_ = pool.Close()
				return nil, err
			}
		} else {
			dbPath = cfg.Path
			// Open writer first, migrate + verify + PRAGMA optimize(0x10002), then attach read pool.
			wCfg := db.WriterSQLiteConfig(dbPath).WithServerPragmas()
			rCfg := db.ReaderSQLiteConfig(dbPath, readPoolMaxConnections).WithServerPragmas()
			if isGoTestBinary() {
				if _, statErr := os.Stat(dbPath); os.IsNotExist(statErr) {
					if tpl := loadTestTemplateBytes(); len(tpl) > 0 {
						if mkErr := os.MkdirAll(filepath.Dir(dbPath), 0o755); mkErr == nil {
							if wErr := os.WriteFile(dbPath, tpl, 0o600); wErr == nil {
								seededFromTemplate = true
							}
						}
					}
				}
			}
			pool, err = db.OpenSQLiteSplit(ctx, dbPath, wCfg, rCfg)
			if err != nil {
				return nil, wrapErr("open split sqlite pools", err)
			}
			if !seededFromTemplate {
				if err := runMigrationsAndVerify(ctx, pool, dbPath); err != nil {
					_ = pool.Close()
					return nil, err
				}
			}
		}
	default:
		return nil, errCustom(fmt.Sprintf("unsupported database backend: %v", cfg.Backend))
	}

	if !seededFromTemplate {
		if repaired, err := sqliteQ(pool.Writer()).IssueRepairDriftedStatus(ctx); err != nil {
			slog.Warn("repair drifted issue statuses failed", slog.Any("error", err))
		} else if repaired > 0 {
			slog.Info("repaired drifted closed issue statuses on open", slog.Int64("rows", repaired))
		}
	}

	d := &Database{
		config:  cfg,
		pool:    pool,
		seq:     db.NewSeqAllocator(pool),
		outbox:  db.NewSqlOutbox(pool),
		durable: NewDurableStore(pool),
		tasks:   core.NewTaskGroup(context.Background()),
	}

	if cfg.Backend == db.BackendSQLite && dbPath != "" && !isGoTestBinary() {
		d.tasks.Every("sqlite-pragma-optimize", sqliteOptimizeInterval, func(tCtx context.Context) bool {
			pCtx, cancel := context.WithTimeout(tCtx, 10*time.Second)
			defer cancel()
			if err := d.pool.ExecScript(pCtx, "PRAGMA optimize;"); err != nil {
				slog.Debug("periodic sqlite PRAGMA optimize failed", slog.Any("error", err))
			}
			return true
		})
	}

	return d, nil
}

func (d *Database) Pool() *db.SqlPool         { return d.pool }
func (d *Database) Backend() db.Backend       { return d.pool.Backend() }
func (d *Database) Config() db.DatabaseConfig { return d.config }
func (d *Database) Path() string              { return d.pool.Path() }
func (d *Database) Metrics() *db.QueryMetrics { return d.pool.Metrics() }
func (d *Database) Durable() *DurableStore    { return d.durable }

func (d *Database) writer() db.Executor { return d.pool.Writer() }
func (d *Database) reader() db.Executor { return d.pool.Reader() }

// SetOnDirty registers a post-commit callback fired whenever a repository writes domain state.
func (d *Database) SetOnDirty(fn func(protocol.SliceMask)) {
	if fn == nil {
		d.onDirty.Store(nil)
		return
	}
	d.onDirty.Store(&fn)
}

func (d *Database) notifyDirty(mask protocol.SliceMask) {
	if mask == 0 {
		return
	}
	if fn := d.onDirty.Load(); fn != nil && *fn != nil {
		(*fn)(mask)
	}
}

func (d *Database) markTxDirty(tx *db.Tx, mask protocol.SliceMask) {
	if tx == nil || mask == 0 {
		return
	}
	tx.OnCommit(func() { d.notifyDirty(mask) })
}

// BeginTx starts an explicit write transaction (`BEGIN IMMEDIATE` on SQLite).
func (d *Database) BeginTx(ctx context.Context) (*db.Tx, error) {
	tx, err := d.pool.BeginWrite(ctx)
	if err != nil {
		return nil, wrapErr("begin write tx", err)
	}
	return tx, nil
}

// BeginReadTx starts a consistent read-only snapshot transaction on the read pool.
func (d *Database) BeginReadTx(ctx context.Context) (*db.Tx, error) {
	tx, err := d.pool.BeginRead(ctx)
	if err != nil {
		return nil, wrapErr("begin read tx", err)
	}
	return tx, nil
}

// NextSeq atomically allocates the next monotonic counter value strictly above atLeast.
func (d *Database) NextSeq(ctx context.Context, name string, atLeast int64) (int64, error) {
	n, err := d.seq.NextSeq(ctx, name, atLeast)
	if err != nil {
		return 0, wrapErr("next seq", err)
	}
	return n, nil
}

// NextSeqInTx atomically allocates the next monotonic counter value strictly above atLeast inside tx.
func (d *Database) NextSeqInTx(ctx context.Context, tx *db.Tx, name string, atLeast int64) (int64, error) {
	n, err := d.seq.NextSeqInTx(ctx, tx, name, atLeast)
	if err != nil {
		return 0, wrapErr("next seq in tx", err)
	}
	return n, nil
}

// RunPragmaOptimize executes PRAGMA optimize on SQLite.
func (d *Database) RunPragmaOptimize(ctx context.Context) error {
	return wrapErr("pragma optimize", d.pool.ExecScript(ctx, "PRAGMA optimize;"))
}

// Close stops background optimization and cleanly closes read and write pools.
func (d *Database) Close() error {
	var err error
	d.closeOnce.Do(func() {
		if d.tasks != nil {
			d.tasks.Shutdown(5 * time.Second)
		}
		err = d.pool.Close()
	})
	return err
}

// SchemaTable is the exhaustive catalog of every server & kit SQL table in server.db
// (excluding the 6 durable_* tables, which live in DurableTable).
type SchemaTable uint8

const (
	TableAttachment SchemaTable = iota
	TableChannel
	TableChannelMention
	TableChannelMessage
	TableChannelParticipant
	TableConnectorAccount
	TableConnectorInbound
	TableConnectorOutbox
	TableCron
	TableEntityLink
	TableIssue
	TableIssueActivity
	TableIssueComment
	TableMediaInput
	TableMediaInputPin
	TableMediaJob
	TableMediaLibraryItem
	TableMemory
	TableNote
	TableNoteChange
	TableNoteCollab
	TableNoteComment
	TableNoteSuggestion
	TableNoteVersion
	TablePull
	TableRemoteDevice
	TableSession
	TableSessionEvent
	TableSessionInbox
	TableSessionRun
	TableOutboxItem
	TableSeqCounter
)

// AllSchemaTables lists all 30 server + kit tables in server.db.
var AllSchemaTables = []SchemaTable{
	TableAttachment,
	TableChannel,
	TableChannelMention,
	TableChannelMessage,
	TableChannelParticipant,
	TableConnectorAccount,
	TableConnectorInbound,
	TableConnectorOutbox,
	TableCron,
	TableEntityLink,
	TableIssue,
	TableIssueActivity,
	TableIssueComment,
	TableMediaInput,
	TableMediaInputPin,
	TableMediaJob,
	TableMediaLibraryItem,
	TableMemory,
	TableNote,
	TableNoteChange,
	TableNoteCollab,
	TableNoteComment,
	TableNoteSuggestion,
	TableNoteVersion,
	TablePull,
	TableRemoteDevice,
	TableSession,
	TableSessionEvent,
	TableSessionInbox,
	TableSessionRun,
	TableOutboxItem,
	TableSeqCounter,
}

// TableName returns the canonical SQL table name.
func (t SchemaTable) TableName() string {
	switch t {
	case TableAttachment:
		return "attachment"
	case TableChannel:
		return "channel"
	case TableChannelMention:
		return "channel_mention"
	case TableChannelMessage:
		return "channel_message"
	case TableChannelParticipant:
		return "channel_participant"
	case TableConnectorAccount:
		return "connector_account"
	case TableConnectorInbound:
		return "connector_inbound"
	case TableConnectorOutbox:
		return "connector_outbox"
	case TableCron:
		return "cron"
	case TableEntityLink:
		return "entity_link"
	case TableIssue:
		return "issue"
	case TableIssueActivity:
		return "issue_activity"
	case TableIssueComment:
		return "issue_comment"
	case TableMediaInput:
		return "media_input"
	case TableMediaInputPin:
		return "media_input_pin"
	case TableMediaJob:
		return "media_job"
	case TableMediaLibraryItem:
		return "media_library_item"
	case TableMemory:
		return "memory"
	case TableNote:
		return "note"
	case TableNoteChange:
		return "note_change"
	case TableNoteCollab:
		return "note_collab"
	case TableNoteComment:
		return "note_comment"
	case TableNoteSuggestion:
		return "note_suggestion"
	case TableNoteVersion:
		return "note_version"
	case TablePull:
		return "pull"
	case TableRemoteDevice:
		return "remote_device"
	case TableSession:
		return "session"
	case TableSessionEvent:
		return "session_event"
	case TableSessionInbox:
		return "session_inbox"
	case TableSessionRun:
		return "session_run"
	case TableOutboxItem:
		return "outbox_item"
	case TableSeqCounter:
		return "seq_counter"
	default:
		return ""
	}
}

// DurableTable is the exhaustive catalog of all 6 durable agent execution tables.
type DurableTable uint8

const (
	DurableConversation DurableTable = iota
	DurableDocument
	DurableEntry
	DurableSignal
	DurableSubmission
	DurableTask
)

// AllDurableTables lists all 6 durable execution tables.
var AllDurableTables = []DurableTable{
	DurableConversation,
	DurableDocument,
	DurableEntry,
	DurableSignal,
	DurableSubmission,
	DurableTask,
}

// TableName returns the canonical SQL table name.
func (t DurableTable) TableName() string {
	switch t {
	case DurableConversation:
		return "durable_conversation"
	case DurableDocument:
		return "durable_document"
	case DurableEntry:
		return "durable_entry"
	case DurableSignal:
		return "durable_signal"
	case DurableSubmission:
		return "durable_submission"
	case DurableTask:
		return "durable_task"
	default:
		return ""
	}
}

// Private table definitions (exact column order & names matching crates/store-sql + v/db + v/agent).
// Kept unexported so DB table schemas never leak outside internal/store.
var (
	tblAttachment = db.ExpectedTable{
		Name:    "attachment",
		Columns: []string{"id", "name", "type", "size", "created_at"},
	}
	tblChannel = db.ExpectedTable{
		Name: "channel",
		Columns: []string{
			"id", "type", "is_default", "root_id", "root_number", "last_number",
			"reply_count", "created_at", "name", "description", "repo", "parent_id",
			"revision", "category", "position", "archived_at", "notify",
		},
	}
	tblChannelMention = db.ExpectedTable{
		Name:    "channel_mention",
		Columns: []string{"message_id", "target_id"},
	}
	tblChannelMessage = db.ExpectedTable{
		Name: "channel_message",
		Columns: []string{
			"id", "channel_id", "number", "sender_id", "sender_kind", "sender_name",
			"sender_agent", "kind", "body", "meta", "system_code", "send_key",
			"created_at", "revision", "reply_number", "edited_at", "deleted_at",
			"pinned_at", "reactions", "has_file", "has_image", "has_link",
		},
	}
	tblChannelParticipant = db.ExpectedTable{
		Name: "channel_participant",
		Columns: []string{
			"channel_id", "participant_id", "kind", "name", "agent_id", "is_home",
			"from_number", "read_number", "read_at", "joined_at", "left_at",
		},
	}
	tblConnectorAccount = db.ExpectedTable{
		Name: "connector_account",
		Columns: []string{
			"connector", "secrets", "user_id", "pair_code", "cursor", "reply_context",
			"last_inbound", "paused_until", "connected_at", "channel_id",
		},
	}
	tblConnectorInbound = db.ExpectedTable{
		Name: "connector_inbound",
		Columns: []string{
			"seq", "connector", "ext_id", "from_id", "body", "reply",
			"quoted", "message_id", "created_at", "delivered",
		},
	}
	tblConnectorOutbox = db.ExpectedTable{
		Name: "connector_outbox",
		Columns: []string{
			"seq", "connector", "message_id", "body", "meta", "state",
			"ext_id", "error", "created_at", "available_at", "sent_at", "locked_until",
		},
	}
	tblCron = db.ExpectedTable{
		Name: "cron",
		Columns: []string{
			"id", "name", "body", "channel_id", "agent", "repo", "issue_id",
			"spec", "tz", "enabled", "created_at", "last_run", "set_by", "pending", "revision",
		},
	}
	tblEntityLink = db.ExpectedTable{
		Name: "entity_link",
		Columns: []string{
			"source_kind", "source_id", "kind", "target_kind", "target_id",
			"origin", "reason", "created_by", "created_at",
		},
	}
	tblIssue = db.ExpectedTable{
		Name: "issue",
		Columns: []string{
			"id", "number", "title", "repo", "machine_id", "priority", "status",
			"rank", "deliver", "parent", "created_at", "queued_at", "closed_at",
			"reviewed_at", "canceled", "delivered", "mandate", "constraints", "conflict",
			"last_run", "answer", "delivery_evidence", "blocked_by", "findings",
			"questions", "assignments", "attachments", "tags_json", "start_at", "due_at",
			"owner", "body_note_id", "auto_review", "refining", "acceptance_note_id",
			"acceptance", "revision",
		},
	}
	tblIssueActivity = db.ExpectedTable{
		Name:    "issue_activity",
		Columns: []string{"id", "issue_id", "kind", "actor", "payload", "created_at"},
	}
	tblIssueComment = db.ExpectedTable{
		Name: "issue_comment",
		Columns: []string{
			"id", "issue_id", "author", "body", "mentions", "attachments",
			"send_key", "created_at", "updated_at",
		},
	}
	tblMediaInput = db.ExpectedTable{
		Name:    "media_input",
		Columns: []string{"id", "metadata", "size", "phase", "hash", "created_at", "expires_at"},
	}
	tblMediaInputPin = db.ExpectedTable{
		Name:    "media_input_pin",
		Columns: []string{"input_id", "holder"},
	}
	tblMediaJob = db.ExpectedTable{
		Name:    "media_job",
		Columns: []string{"id", "kind", "phase", "data", "created_at", "updated_at"},
	}
	tblMediaLibraryItem = db.ExpectedTable{
		Name:    "media_library_item",
		Columns: []string{"attachment_id", "kind", "origin", "added_at", "last_at", "source_job_id", "removed_at"},
	}
	tblMemory = db.ExpectedTable{
		Name: "memory",
		Columns: []string{
			"id", "agent", "kind", "scope", "title", "body", "repo", "session",
			"author", "importance", "replaced_by", "created_at", "updated_at",
			"recalled", "recalled_at",
		},
	}
	tblNote = db.ExpectedTable{
		Name: "note",
		Columns: []string{
			"id", "title", "note_type", "parent_id", "sort_order", "in_tree",
			"preview_json", "by_id", "by_name", "version", "seq",
			"human_touched_paths", "created_at", "updated_at",
		},
	}
	tblNoteChange = db.ExpectedTable{
		Name:    "note_change",
		Columns: []string{"note_id", "seq", "kind", "batch_id", "actor", "targets", "payload", "created_at"},
	}
	tblNoteCollab = db.ExpectedTable{
		Name:    "note_collab",
		Columns: []string{"note_id", "snapshot", "updated_at"},
	}
	tblNoteComment = db.ExpectedTable{
		Name: "note_comment",
		Columns: []string{
			"id", "note_id", "parent_id", "block_id", "quote",
			"cursor_start", "cursor_end", "start_offset", "end_offset",
			"author_id", "author_name", "author_kind", "body", "mentions_json",
			"status", "created_at", "updated_at", "resolved_at", "resolved_by",
		},
	}
	tblNoteSuggestion = db.ExpectedTable{
		Name: "note_suggestion",
		Columns: []string{
			"id", "note_id", "path", "author", "origin", "at_rev", "base_hash",
			"change", "cursor_start", "cursor_end", "start_offset", "end_offset",
			"status", "created_at", "resolved_at", "resolved_by",
		},
	}
	tblNoteVersion = db.ExpectedTable{
		Name:    "note_version",
		Columns: []string{"note_id", "version", "storage_id", "size", "note", "by_id", "by_name", "created_at"},
	}
	tblPull = db.ExpectedTable{
		Name: "pull",
		Columns: []string{
			"id", "platform", "repo", "number", "url", "branch", "base", "state",
			"issue_id", "check_fingerprint", "check_revision", "known_events",
			"created_at", "updated_at",
		},
	}
	tblRemoteDevice = db.ExpectedTable{
		Name: "remote_device",
		Columns: []string{
			"id", "name", "platform", "token_hash", "scope", "created_at",
			"last_seen_at", "expires_at", "revoked_at",
		},
	}
	tblSession = db.ExpectedTable{
		Name: "session",
		Columns: []string{
			"id", "controller", "role", "name", "profile", "runtime", "brief", "cwd",
			"policy", "bindings", "hired_at", "runs", "last_run", "spent",
			"tool_connections", "machine", "phase", "departed", "title", "model",
			"effort", "agent_session", "run", "mode",
			"owner_type", "owner_id", "user_questions", "permission_mode", "crew_state",
		},
	}
	tblSessionEvent = db.ExpectedTable{
		Name:    "session_event",
		Columns: []string{"session_id", "seq", "run_id", "event_type", "payload"},
	}
	tblSessionInbox = db.ExpectedTable{
		Name: "session_inbox",
		Columns: []string{
			"id", "recipient_kind", "recipient_id", "idempotency_key", "source",
			"channel_id", "source_message_id", "reason", "wakes", "held_by",
			"payload", "status", "result", "created_at", "updated_at", "locked_until",
		},
	}
	tblSessionRun = db.ExpectedTable{
		Name: "session_run",
		Columns: []string{
			"id", "session", "triggered_by", "heard", "started_at", "ended_at",
			"outcome", "summary", "spent", "subagent_summary",
			"needs_reconciliation", "fix", "pgid",
		},
	}

	// 2 kit/db mechanism tables.
	tblOutboxItem = db.ExpectedTable{
		Name: "outbox_item",
		Columns: []string{
			"id", "topic", "payload_json", "status", "attempts",
			"available_at", "created_at", "last_error", "locked_until",
		},
	}
	tblSeqCounter = db.ExpectedTable{
		Name:    "seq_counter",
		Columns: []string{"name", "last_number"},
	}

	// 6 durable agent tables (v/agent/src/durable/entities/).
	tblDurableConversation = db.ExpectedTable{
		Name: "durable_conversation",
		Columns: []string{
			"id", "owner_task_id", "parent_id", "fork_entry_seq", "head_seq",
			"next_seq", "provider_affinity", "metadata_json", "created_at_ms", "updated_at_ms",
		},
	}
	tblDurableDocument = db.ExpectedTable{
		Name:    "durable_document",
		Columns: []string{"scope_kind", "scope_id", "doc_kind", "rev", "state_json", "updated_at_ms"},
	}
	tblDurableEntry = db.ExpectedTable{
		Name:    "durable_entry",
		Columns: []string{"conversation_id", "seq", "kind", "payload_json", "created_at_ms"},
	}
	tblDurableSignal = db.ExpectedTable{
		Name: "durable_signal",
		Columns: []string{
			"id", "insert_seq", "task_id", "signal_name", "signal_key",
			"payload_json", "consumed", "consumed_at_ms", "created_at_ms",
		},
	}
	tblDurableSubmission = db.ExpectedTable{
		Name: "durable_submission",
		Columns: []string{
			"id", "conversation_id", "request_id", "kind", "status",
			"payload_json", "notify_task_id", "result_json", "created_at_ms", "updated_at_ms",
		},
	}
	tblDurableTask = db.ExpectedTable{
		Name: "durable_task",
		Columns: []string{
			"id", "conversation_id", "owner_task_id", "dedup_key", "kind",
			"is_model_task", "status", "terminal_reason", "restart_count", "restart_limit",
			"phase_name", "checkpoint_json", "wake_until_ms", "wait_mode",
			"wait_task_ids_json", "wait_signal_name", "memo_json", "result_json",
			"error_text", "created_at_ms", "updated_at_ms",
		},
	}
	tblDomainKV = db.ExpectedTable{
		Name:    "domain_kv",
		Columns: []string{"namespace", "key", "value_json", "updated_at"},
	}
	tblAppUser = db.ExpectedTable{
		Name:    "app_user",
		Columns: []string{"id", "handle", "display_name", "email", "avatar_url", "password_hash", "role", "status", "created_at", "updated_at"},
	}
	tblUserIdentity = db.ExpectedTable{
		Name:    "user_identity",
		Columns: []string{"provider", "subject", "user_id", "email", "profile_json", "created_at"},
	}
	tblUserToken = db.ExpectedTable{
		Name:    "user_token",
		Columns: []string{"id", "user_id", "kind", "name", "platform", "token_hash", "token_prefix", "scope", "created_at", "last_used_at", "expires_at", "revoked_at"},
	}
	tblUserInvite = db.ExpectedTable{
		Name:    "user_invite",
		Columns: []string{"code", "role", "created_by", "max_uses", "used_count", "expires_at", "revoked_at", "created_at"},
	}
	tblChannelPolicy = db.ExpectedTable{
		Name:    "channel_policy",
		Columns: []string{"channel_id", "visibility", "created_by", "created_at", "updated_at"},
	}
)

var businessTableDefs = []db.ExpectedTable{
	tblAppUser,
	tblAttachment,
	tblChannel,
	tblChannelMention,
	tblChannelMessage,
	tblChannelParticipant,
	tblChannelPolicy,
	tblConnectorAccount,
	tblConnectorInbound,
	tblConnectorOutbox,
	tblCron,
	tblDomainKV,
	tblEntityLink,
	tblIssue,
	tblIssueActivity,
	tblIssueComment,
	tblMediaInput,
	tblMediaInputPin,
	tblMediaJob,
	tblMediaLibraryItem,
	tblMemory,
	tblNote,
	tblNoteChange,
	tblNoteCollab,
	tblNoteComment,
	tblNoteSuggestion,
	tblNoteVersion,
	tblPull,
	tblRemoteDevice,
	tblSession,
	tblSessionEvent,
	tblSessionInbox,
	tblSessionRun,
	tblUserIdentity,
	tblUserInvite,
	tblUserToken,
}

var kitTableDefs = []db.ExpectedTable{
	tblOutboxItem,
	tblSeqCounter,
}

var durableTableDefs = []db.ExpectedTable{
	tblDurableConversation,
	tblDurableDocument,
	tblDurableEntry,
	tblDurableSignal,
	tblDurableSubmission,
	tblDurableTask,
}

// ExpectedFullSchema returns ExpectedTable descriptors for all 38 tables
// (30 business + 2 mechanism + 6 durable).
func ExpectedFullSchema() []db.ExpectedTable {
	out := make([]db.ExpectedTable, 0, len(businessTableDefs)+len(kitTableDefs)+len(durableTableDefs))
	for _, t := range businessTableDefs {
		out = append(out, t)
	}
	for _, t := range kitTableDefs {
		out = append(out, t)
	}
	for _, t := range durableTableDefs {
		out = append(out, t)
	}
	return out
}

const (
	ServerMigrationsTable    = "seaql_server_migrations"
	DurableMigrationsTable   = "seaql_migrations"
	BaselineMigrationVersion = "m20261203_000001_baseline"

	migSplitIssueRefining       = "m20261206_000001_split_issue_refining"
	migPlatformSpineInbox       = "m20261206_000002_platform_spine_and_session_inbox"
	migSessionSpineCleanup      = "m20261206_000003_session_spine_cleanup"
	migIssueCommentMentions     = "m20261207_000001_issue_comment_mentions"
	migSecondaryIndexesDomainKV = "m20261208_000001_secondary_indexes_and_domain_kv"
	migPerfPartialIndexes       = "m20261209_000001_perf_partial_indexes"
	migStructuredSessionUpgrade = "m20261216_000001_structured_session_upgrade"
	migFullStructuralUpgrade    = "m20261216_000002_full_structural_upgrade"
	migCreateDurableTables      = "m20261124_000001_create_durable_tables"
)

func buildSQLiteMigrations(sqliteFiles []sqlitedb.MigrationFile) []db.Migration {
	out := make([]db.Migration, len(sqliteFiles))
	for i := range sqliteFiles {
		out[i] = db.SharedMigration(sqliteFiles[i].Version, sqliteFiles[i].SQL)
	}
	return out
}

// ServerMigrations is the ordered list of forward-only server schema migrations loaded from
// internal/store/sqlite/migrations/*.up.sql.
var ServerMigrations = buildSQLiteMigrations(sqlitedb.ServerMigrations())

// DurableMigrations is the ordered list of durable execution table migrations loaded from
// internal/store/sqlite/migrations/0008_create_durable_tables.up.sql.
var DurableMigrations = buildSQLiteMigrations(sqlitedb.DurableMigrations())

func sqliteHasColumn(ctx context.Context, pool *db.SqlPool, table, column string) (bool, error) {
	rows, err := pool.Writer().QueryVal(ctx, db.SQLiteTableInfoSQL(table))
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int64
		var name, colType string
		var notNull int64
		var dflt *string
		var pk int64
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func sqliteHasTable(ctx context.Context, pool *db.SqlPool, table string) (bool, error) {
	var one int
	err := pool.Writer().QueryRowVal(ctx, `SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ? LIMIT 1`, db.TextVal(table)).Scan(&one)
	if db.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func markSQLiteMigrationApplied(ctx context.Context, pool *db.SqlPool, version string, nowSec int64) error {
	script := fmt.Sprintf(
		`CREATE TABLE IF NOT EXISTS "%s" ("version" TEXT NOT NULL PRIMARY KEY, "applied_at" BIGINT NOT NULL);`+
			`INSERT OR IGNORE INTO "%s" ("version", "applied_at") VALUES ('%s', %d);`,
		ServerMigrationsTable, ServerMigrationsTable, version, nowSec,
	)
	return pool.ExecScript(ctx, script)
}

// PendingServerMigrations returns unapplied server migration versions without mutating the database.
func PendingServerMigrations(ctx context.Context, pool *db.SqlPool) ([]string, error) {
	return db.PendingMigrations(ctx, pool, ServerMigrationsTable, ServerMigrations)
}

// HasPendingServerMigrations reports whether any server migration is pending.
func HasPendingServerMigrations(ctx context.Context, pool *db.SqlPool) (bool, error) {
	return db.HasPendingMigrations(ctx, pool, ServerMigrationsTable, ServerMigrations)
}

// HasPendingDurableMigrations reports whether any durable agent migration is pending.
func HasPendingDurableMigrations(ctx context.Context, pool *db.SqlPool) (bool, error) {
	return db.HasPendingMigrations(ctx, pool, DurableMigrationsTable, DurableMigrations)
}

// MigrationUp applies all pending server migrations (30 business + 2 kit tables + FTS5/GIN)
// and durable agent migrations (6 durable tables).
func MigrationUp(ctx context.Context, pool *db.SqlPool) ([]string, error) {
	nowSec := time.Now().Unix()

	// 1. Apply baseline first so fresh SQLite databases materialize baseline tables before
	// checking which forward migrations are already satisfied by the squashed baseline DDL.
	applied, err := db.RunMigrations(ctx, pool, ServerMigrationsTable, ServerMigrations[:1], nowSec)
	if err != nil {
		return applied, wrapErr("run baseline migration", err)
	}

	// SQLite lacks ALTER TABLE ADD COLUMN IF NOT EXISTS; mark forward migrations as already
	// applied when a fresh baseline or pre-squash history reset already has the target shape.
	if pool.Backend() == db.BackendSQLite {
		if has, err := sqliteHasColumn(ctx, pool, "issue", "refining"); err != nil {
			return applied, wrapErr("check issue.refining", err)
		} else if has {
			if err := markSQLiteMigrationApplied(ctx, pool, migSplitIssueRefining, nowSec); err != nil {
				return applied, wrapErr("mark split_issue_refining", err)
			}
		}

		hasOwner, err := sqliteHasColumn(ctx, pool, "session", "owner_type")
		if err != nil {
			return applied, wrapErr("check session.owner_type", err)
		}
		hasAvail, err := sqliteHasColumn(ctx, pool, "connector_outbox", "available_at")
		if err != nil {
			return applied, wrapErr("check connector_outbox.available_at", err)
		}
		hasInbox, err := sqliteHasTable(ctx, pool, "session_inbox")
		if err != nil {
			return applied, wrapErr("check session_inbox", err)
		}
		hasOldDeliv, err := sqliteHasTable(ctx, pool, "channel_delivery")
		if err != nil {
			return applied, wrapErr("check channel_delivery", err)
		}
		hasOldMailbox, err := sqliteHasTable(ctx, pool, "session_mailbox")
		if err != nil {
			return applied, wrapErr("check session_mailbox", err)
		}
		if hasOwner && hasAvail && hasInbox && !hasOldDeliv && !hasOldMailbox {
			if err := markSQLiteMigrationApplied(ctx, pool, migPlatformSpineInbox, nowSec); err != nil {
				return applied, wrapErr("mark platform_spine_and_session_inbox", err)
			}
		}

		hasMode, err := sqliteHasColumn(ctx, pool, "session", "mode")
		if err != nil {
			return applied, wrapErr("check session.mode", err)
		}
		hasOldHelper, err := sqliteHasColumn(ctx, pool, "session", "helper_mode")
		if err != nil {
			return applied, wrapErr("check session.helper_mode", err)
		}
		hasOldBase, err := sqliteHasColumn(ctx, pool, "session", "base")
		if err != nil {
			return applied, wrapErr("check session.base", err)
		}
		if hasMode && !hasOldHelper && !hasOldBase {
			if err := markSQLiteMigrationApplied(ctx, pool, migSessionSpineCleanup, nowSec); err != nil {
				return applied, wrapErr("mark session_spine_cleanup", err)
			}
		}

		if hasMentions, err := sqliteHasColumn(ctx, pool, "issue_comment", "mentions"); err != nil {
			return applied, wrapErr("check issue_comment.mentions", err)
		} else if hasMentions {
			if err := markSQLiteMigrationApplied(ctx, pool, migIssueCommentMentions, nowSec); err != nil {
				return applied, wrapErr("mark issue_comment_mentions", err)
			}
		}
	}

	more, err := db.RunMigrations(ctx, pool, ServerMigrationsTable, ServerMigrations[1:], nowSec)
	if err != nil {
		return applied, wrapErr("run forward server migrations", err)
	}
	applied = append(applied, more...)
	if slices.Contains(more, migStructuredSessionUpgrade) {
		if err := upgradeLegacySubagentReportEvents(ctx, pool); err != nil {
			return applied, wrapErr("upgrade legacy subagent report events", err)
		}
	}
	if slices.Contains(more, migFullStructuralUpgrade) {
		if err := upgradeMigration0014Data(ctx, pool, nowSec*1000); err != nil {
			return applied, wrapErr("upgrade migration 0014 structured data", err)
		}
	}

	// 2. Apply durable agent migrations (6 tables).
	durableApplied, err := db.RunMigrations(ctx, pool, DurableMigrationsTable, DurableMigrations, nowSec)
	if err != nil {
		return applied, wrapErr("run durable migrations", err)
	}
	applied = append(applied, durableApplied...)

	return applied, nil
}

func upgradeLegacySubagentReportEvents(ctx context.Context, pool *db.SqlPool) error {
	rows, err := pool.Writer().QueryVal(
		ctx,
		`SELECT session_id, seq, payload FROM session_event WHERE event_type = 'user/message' AND payload LIKE '%[subagent %'`,
	)
	if err != nil {
		return err
	}
	type pendingUpgrade struct {
		sessionID string
		seq       int64
		payload   string
	}
	var updates []pendingUpgrade
	for rows.Next() {
		var sid, payload string
		var seq int64
		if err := rows.Scan(&sid, &seq, &payload); err != nil {
			_ = rows.Close()
			return err
		}
		ev, err := db.DecodeJSON[protocol.SessionEvent](payload)
		if err != nil {
			continue
		}
		rep, ok := sessionmodel.ParseSubagentReportPrompt(ev.Text)
		if !ok {
			continue
		}
		ev.Type = protocol.SessionEventTypeSubagentReport
		ev.Text = rep.Body
		ev.SubagentReport = rep
		ev.Attachments = nil
		ev.SendKey = nil
		encoded, err := encodeJSONString(ev)
		if err != nil {
			_ = rows.Close()
			return err
		}
		updates = append(updates, pendingUpgrade{sessionID: sid, seq: seq, payload: encoded})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()
	if len(updates) == 0 {
		return nil
	}
	_, _, err = db.RunTx(ctx, pool, func(tx *db.Tx) (struct{}, error) {
		for _, u := range updates {
			if _, err := tx.ExecVal(
				ctx,
				`UPDATE session_event SET event_type = 'subagent/report', payload = ?1 WHERE session_id = ?2 AND seq = ?3`,
				db.TextVal(u.payload), db.TextVal(u.sessionID), db.IntVal(u.seq),
			); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	return err
}

func parseLegacySubagentHookNotice(text string) (*sessionmodel.SubagentActivity, bool) {
	head, detail, _ := strings.Cut(strings.TrimSpace(text), " — ")
	agentOrThread, rawPhase, ok := strings.Cut(head, ": ")
	if !ok {
		return nil, false
	}
	agentOrThread = strings.TrimSpace(agentOrThread)
	rawPhase = strings.TrimSpace(rawPhase)
	if agentOrThread == "" {
		return nil, false
	}
	var phase sessionmodel.SubagentActivityPhase
	switch strings.ToLower(rawPhase) {
	case "spawned", "pending_init", "pendinginit":
		phase = sessionmodel.SubagentPhaseSpawned
	case "running":
		phase = sessionmodel.SubagentPhaseRunning
	case "waiting":
		phase = sessionmodel.SubagentPhaseWaiting
	case "resumed":
		phase = sessionmodel.SubagentPhaseResumed
	case "completed":
		phase = sessionmodel.SubagentPhaseCompleted
	case "failed", "errored":
		phase = sessionmodel.SubagentPhaseFailed
	case "interrupted":
		phase = sessionmodel.SubagentPhaseInterrupted
	case "shutdown":
		phase = sessionmodel.SubagentPhaseShutdown
	default:
		return nil, false
	}
	return &sessionmodel.SubagentActivity{
		ThreadID:  agentOrThread,
		AgentName: agentOrThread,
		Phase:     phase,
		Detail:    strings.TrimSpace(detail),
	}, true
}

func upgradeMigration0014Data(ctx context.Context, pool *db.SqlPool, nowMs int64) error {
	// 1. Materialize any pending legacy note_change markdown seeds into note_collab CRDT snapshots, then delete the retired seed rows.
	seedRows, err := pool.Writer().QueryVal(
		ctx,
		`SELECT nc.note_id, nc.payload, COALESCE(n.note_type, 'doc'), COALESCE(n.title, '')
		 FROM note_change nc
		 LEFT JOIN note n ON n.id = nc.note_id
		 WHERE nc.seq = 0 AND nc.kind = 'files' AND nc.actor = 'migration'`,
	)
	if err != nil {
		return err
	}
	type seedSnap struct {
		noteID string
		snap   []byte
	}
	var snaps []seedSnap
	for seedRows.Next() {
		var noteID, payload, noteTypeRaw, title string
		if err := seedRows.Scan(&noteID, &payload, &noteTypeRaw, &title); err != nil {
			_ = seedRows.Close()
			return err
		}
		nt, ok := protocol.ParseNoteType(noteTypeRaw)
		if !ok {
			nt = protocol.NoteTypeDoc
		}
		snap, err := note.SnapshotFromMarkdownSeed(nt, title, payload, nowMs)
		if err != nil {
			continue
		}
		snaps = append(snaps, seedSnap{noteID: noteID, snap: snap})
	}
	if err := seedRows.Err(); err != nil {
		_ = seedRows.Close()
		return err
	}
	_ = seedRows.Close()

	// 2. Backfill ToolMeta on historical tool/call events and upgrade legacy subagent hook/notice events.
	evRows, err := pool.Writer().QueryVal(
		ctx,
		`SELECT session_id, seq, event_type, payload FROM session_event WHERE event_type IN ('tool/call', 'hook/notice')`,
	)
	if err != nil {
		return err
	}
	type evUpgrade struct {
		sessionID string
		seq       int64
		eventType string
		payload   string
	}
	var evUpdates []evUpgrade
	for evRows.Next() {
		var sid, evType, payload string
		var seq int64
		if err := evRows.Scan(&sid, &seq, &evType, &payload); err != nil {
			_ = evRows.Close()
			return err
		}
		ev, err := db.DecodeJSON[protocol.SessionEvent](payload)
		if err != nil {
			continue
		}
		switch ev.Type {
		case protocol.SessionEventTypeToolCall:
			if ev.ToolMeta != nil {
				continue
			}
			toolName, act, actText, inStr, outStr := "", "", "", "", ""
			if ev.Tool != nil {
				toolName = *ev.Tool
			}
			if ev.Action != nil {
				act = string(*ev.Action)
			}
			if ev.ActionText != nil {
				actText = *ev.ActionText
			}
			if ev.Input != nil {
				inStr = *ev.Input
			}
			if ev.Output != nil {
				outStr = *ev.Output
			}
			ev.ToolMeta = sessionmodel.ExtractToolMeta(toolName, act, actText, inStr, outStr, ev.Ok)
			encoded, err := encodeJSONString(ev)
			if err != nil {
				_ = evRows.Close()
				return err
			}
			evUpdates = append(evUpdates, evUpgrade{sessionID: sid, seq: seq, eventType: string(ev.Type), payload: encoded})
		case protocol.SessionEventTypeHookNotice:
			if ev.Tool != nil {
				continue
			}
			act, ok := parseLegacySubagentHookNotice(ev.Text)
			if !ok {
				continue
			}
			ev.Type = protocol.SessionEventTypeSubagentActivity
			ev.Text = act.Summary()
			ev.SubagentActivity = act
			tid := act.ThreadID
			ev.ThreadId = &tid
			encoded, err := encodeJSONString(ev)
			if err != nil {
				_ = evRows.Close()
				return err
			}
			evUpdates = append(evUpdates, evUpgrade{sessionID: sid, seq: seq, eventType: string(ev.Type), payload: encoded})
		}
	}
	if err := evRows.Err(); err != nil {
		_ = evRows.Close()
		return err
	}
	_ = evRows.Close()

	_, _, err = db.RunTx(ctx, pool, func(tx *db.Tx) (struct{}, error) {
		for _, s := range snaps {
			if _, err := tx.ExecVal(
				ctx,
				`INSERT OR IGNORE INTO note_collab (note_id, snapshot, updated_at) VALUES (?1, ?2, ?3)`,
				db.TextVal(s.noteID), db.BytesVal(s.snap), db.IntVal(nowMs),
			); err != nil {
				return struct{}{}, err
			}
		}
		if _, err := tx.ExecVal(
			ctx,
			`DELETE FROM note_change WHERE seq = 0 AND kind = 'files' AND actor = 'migration'`,
		); err != nil {
			return struct{}{}, err
		}
		for _, u := range evUpdates {
			if _, err := tx.ExecVal(
				ctx,
				`UPDATE session_event SET event_type = ?1, payload = ?2 WHERE session_id = ?3 AND seq = ?4`,
				db.TextVal(u.eventType), db.TextVal(u.payload), db.TextVal(u.sessionID), db.IntVal(u.seq),
			); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	return err
}
