package store

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/db"
)

// BotRow is the persisted collaborator record stored in the SQLite `bot` table.
type BotRow struct {
	ID        string
	Name      string
	Avatar    string
	Runtime   string
	Model     string
	Effort    string
	Prompt    string
	Skills    []string
	Enabled   bool
	UpdatedAt int64
}

// BotRepo provides SQLite persistence for configured Bots (`bot`).
type BotRepo struct {
	db *Database
}

// InboxRecipientKind discriminates user vs bot recipients in `inbox`.
type InboxRecipientKind string

const (
	InboxRecipientUser InboxRecipientKind = "user"
	InboxRecipientBot  InboxRecipientKind = "bot"
)

// InboxEntryKind categorizes rows stored in the unified `inbox` table.
type InboxEntryKind string

const (
	InboxEntryMessage    InboxEntryKind = "message"
	InboxEntryMention    InboxEntryKind = "mention"
	InboxEntryHandoff    InboxEntryKind = "handoff"
	InboxEntryCron       InboxEntryKind = "cron"
	InboxEntryIssue      InboxEntryKind = "issue"
	InboxEntryApproval   InboxEntryKind = "approval"
	InboxEntryQuestion   InboxEntryKind = "question"
	InboxEntryReview     InboxEntryKind = "review"
	InboxEntrySuggestion InboxEntryKind = "suggestion"
	InboxEntryAlert      InboxEntryKind = "alert"
)

// InboxSubjectKind identifies the subject entity anchor on an `inbox` row.
type InboxSubjectKind string

const (
	InboxSubjectChannel InboxSubjectKind = "channel"
	InboxSubjectIssue   InboxSubjectKind = "issue"
	InboxSubjectSession InboxSubjectKind = "session"
	InboxSubjectNote    InboxSubjectKind = "note"
)

// InboxStatus tracks the lifecycle of an `inbox` row.
type InboxStatus string

const (
	InboxStatusPending   InboxStatus = "pending"
	InboxStatusWorking   InboxStatus = "working"
	InboxStatusDone      InboxStatus = "done"
	InboxStatusCancelled InboxStatus = "cancelled"
	InboxStatusFailed    InboxStatus = "failed"
)

// InboxRow represents a persisted row in `inbox`.
type InboxRow struct {
	ID             string
	IdempotencyKey string
	RecipientKind  InboxRecipientKind
	RecipientID    string
	Kind           InboxEntryKind
	SubjectKind    InboxSubjectKind
	SubjectID      string
	TriggerID      *string
	SenderKind     protocol.ActorKind
	SenderID       string
	SenderName     string
	Title          string
	Body           string
	PayloadJSON    string
	Status         InboxStatus
	Attempts       int64
	AvailableAt    int64
	LockedUntil    *int64
	Result         *string
	CreatedAt      int64
	SettledAt      *int64
}

// NewInboxItem is the insert payload for `InboxRepo.Enqueue`.
type NewInboxItem struct {
	ID             string
	IdempotencyKey string
	RecipientKind  InboxRecipientKind
	RecipientID    string
	Kind           InboxEntryKind
	SubjectKind    InboxSubjectKind
	SubjectID      string
	TriggerID      *string
	SenderKind     protocol.ActorKind
	SenderID       string
	SenderName     string
	Title          string
	Body           string
	PayloadJSON    string
	AvailableAt    int64
	CreatedAt      int64
}

// InboxBotLane identifies a serialized bot execution lane.
type InboxBotLane struct {
	BotID       string
	SubjectKind InboxSubjectKind
	SubjectID   string
}

// InboxRepo provides SQLite persistence for the unified Actor Inbox (`inbox`).
type InboxRepo struct {
	db *Database
}

// ChannelRepo provides SQLite persistence for channels, threads, direct messages,
// unified room participants/cursors, messages, mentions, and deliveries.
type ChannelRepo struct {
	db *Database
}

// ChannelWithReadRow includes a participant's read cursor and the latest undeleted message preview.
type ChannelWithReadRow struct {
	ChannelRow
	ReadNumber *int64
	Last       *protocol.ChannelLast
}

// DefaultConnectorOutboxLeaseMs is the default crash-recovery lease duration for claimed connector_outbox rows.
const DefaultConnectorOutboxLeaseMs = defaultOutboxLeaseMs

// ConnectorRepo provides dual-backend persistence for external chat connectors:
// accounts (`connector_account`), inbound messages (`connector_inbound`), and outgoing queue (`connector_outbox`).
type ConnectorRepo struct {
	db *Database
}

// CronRepo provides dual-backend persistence for scheduled cron rows (`cron`).
type CronRepo struct {
	db    *Database
	locks *db.KeyLock[string]
}

// Database is the single shared SQLite database handle:
//   - Physically separated writePool (MaxOpenConns=1, _txlock=immediate, WAL)
//     and readPool (query_only=ON, max=6).
//   - Mechanism table (`seq_counter`) runs on kit/db SeqAllocator.
//   - Durable execution tables (6 `durable_*` tables) are owned by pkg/agent/durable on the shared pool.
type Database struct {
	config        db.DatabaseConfig
	pool          *db.SqlPool
	seq           *db.SeqAllocator
	tasks         *core.TaskGroup
	onDomainDirty atomic.Pointer[func(protocol.SliceMask, []protocol.DomainStampKind)]
	txDirtyMu     sync.Mutex
	txDirty       map[*db.Tx]*txDirtyAcc
	closeOnce     sync.Once
}

// Tx is an opaque write-transaction handle owned by internal/store.
// Callers never depend on pkg/db or database/sql directly.
type Tx struct {
	raw *db.Tx
}

// NewIssueComment is the insert payload for a standalone `issue_comment` row.
type NewIssueComment struct {
	ID          string
	IssueID     string
	Author      protocol.ActorRef
	Body        string
	Mentions    []protocol.ActorRef
	Attachments []protocol.Attachment
	SendKey     *string
	CreatedAt   int64
}

// BoardProjectionSnapshot holds a consistent read-transaction snapshot of active sessions and board issues.
type BoardProjectionSnapshot struct {
	Sessions []protocol.Session
	Issues   []protocol.Issue
}

// IssueRepo provides SQLite persistence for board issues (`issue`, `issue_comment`, `issue_activity`).
type IssueRepo struct {
	db *Database
}

// KVRepo provides namespaced JSON key-value persistence backed by the domain_kv table.
type KVRepo struct {
	db *Database
}

// EntityLinkRepo provides unified single-direction cross-system association persistence (`entity_link`).
type EntityLinkRepo struct {
	db *Database
}

// ErrMediaCapacityExceeded indicates the active media job admission cap has been reached.
var ErrMediaCapacityExceeded = errors.New("media job capacity exceeded")

// MediaRepo provides dual-backend persistence for media library items (`media_library_item`)
// and asynchronous media generation jobs (`media_job`).
type MediaRepo struct {
	db *Database
}

// MemoryRepo provides dual-backend persistence for agent memory rows (`memory`).
type MemoryRepo struct {
	db *Database
}

const (
	// MigrationsTable records applied SQLite schema migrations (`0001_init`, `0002_...`).
	MigrationsTable = "schema_migrations"

	// InitMigrationVersion is the squashed initial schema migration version.
	InitMigrationVersion = "0001_init"

	legacySeaQLMigrationsTable = "seaql_server_migrations"
	legacySeaQLDurableTable    = "seaql_migrations"
	legacySquashAnchor         = "m20261216_000002_full_structural_upgrade"
	legacyDropBindingVersion   = "m20261217_000001_drop_channel_agent_binding"
	legacyVivianProfileVersion = "m20261219_000001_vivian_agent_profile"
	legacyProjectsTableVersion = "m20261221_000001_projects_table"
)

// NoteRepo provides dual-backend persistence for all 5 note tables
// (`note`, `note_version`, `note_change`, `note_suggestion`, `note_collab`).
type NoteRepo struct {
	db    *Database
	locks *db.KeyLock[string]
}

// NoteCommentRow is one persisted inline comment root or reply row in `note_comment`.
type NoteCommentRow struct {
	ID          string
	NoteID      string
	ParentID    *string
	BlockID     string
	Quote       string
	CursorStart *string
	CursorEnd   *string
	StartOffset uint32
	EndOffset   uint32
	AuthorID    string
	AuthorName  string
	AuthorKind  protocol.ActorRefKind
	Body        string
	Mentions    []protocol.ActorRef
	Status      protocol.NoteCommentStatus
	CreatedAt   int64
	UpdatedAt   int64
	ResolvedAt  *int64
	ResolvedBy  *string
}

// NoteRow is the persistence projection of a `note` row.
type NoteRow struct {
	ID                string
	Title             string
	NoteType          protocol.NoteType
	ParentID          *string
	SortOrder         int64
	InTree            bool
	Preview           *protocol.NotePreview
	ByID              string
	ByName            string
	Version           int64
	Seq               int64
	HumanTouchedPaths []string
	CreatedAt         int64
	UpdatedAt         int64
}

// NewNote is the insert payload for a `note` row.
type NewNote struct {
	ID        string
	Title     string
	NoteType  protocol.NoteType
	ParentID  *string
	SortOrder int64
	InTree    bool
	Preview   *protocol.NotePreview
	ByID      string
	ByName    string
	Version   int64
	CreatedAt int64
}

// VersionRow is the persistence projection of a `note_version` row.
type VersionRow struct {
	Version   int64
	StorageID string
	Size      int64
	Note      string
	ByID      string
	ByName    string
	CreatedAt int64
}

// NewVersion is the insert payload for a `note_version` row.
type NewVersion struct {
	NoteID    string
	Version   int64
	StorageID string
	Size      int64
	Note      string
	ByID      string
	ByName    string
	CreatedAt int64
}

// StoredSuggestion pairs the wire Suggestion with its optional internal origin tag.
type StoredSuggestion struct {
	Wire   protocol.Suggestion
	Origin *string
}

// FileChangeRow represents a `files` row from `note_change`.
type FileChangeRow struct {
	Seq       int64
	Frontiers *string
	Actor     string
	Paths     []string
	Deleted   []string
}

// NoteCreateCommit carries all inputs for atomically creating a note, its initial version,
// collab snapshot, file change log, and entity links.
type NoteCreateCommit struct {
	Note        NewNote
	Version     NewVersion
	DocSnapshot []byte
	IssueID     *string
	ChannelID   *string
	Actor       string
	Frontiers   *string
	Paths       []string
	ParsedLinks []protocol.NoteLinkRef
	SyncPreview *protocol.NotePreview
	At          int64
}

// NoteCommitInput carries all inputs for atomically committing a note edit.
type NoteCommitInput struct {
	NoteID             string
	NoteType           protocol.NoteType
	DocSnapshot        []byte
	NewTitle           *string
	NewSeq             int64
	Actor              string
	Frontiers          *string
	WrittenPaths       []string
	DeletedPaths       []string
	RecordHumanTouched bool
	AcceptedSuggestion *AcceptedSuggestionRef
	ParsedLinks        *[]protocol.NoteLinkRef
	Preview            *protocol.NotePreview
	Acceptance         *protocol.AcceptanceProgress
	At                 int64
}

type AcceptedSuggestionRef struct {
	SuggestionID string
	Resolver     string
}

// NoteMetaUpdate carries optional metadata updates for a note, executed under per-note lock + CAS retry.
type NoteMetaUpdate struct {
	NoteID        string
	NewTitle      *string
	InTree        *bool
	TreeOrder     *NoteTreeOrderUpdate
	ExplicitIssue **string // non-nil outer pointer means update; inner nil clears issue link
	At            int64
}

type NoteTreeOrderUpdate struct {
	ParentID  *string
	SortOrder int64
}

// OutboxItem represents a single persisted row in the unified outbox table.
type OutboxItem struct {
	ID             string
	Topic          string
	IdempotencyKey string
	PayloadJSON    string
	ExtID          *string
	Status         string
	Attempts       int64
	AvailableAt    int64
	LockedUntil    *int64
	LastError      *string
	CreatedAt      int64
	SettledAt      *int64
}

// OutboxRepo provides SQLite persistence for transactional outbox rows (`outbox`).
type OutboxRepo struct {
	db *Database
}

// ProjectRepo provides SQLite persistence for logical Projects (`project`).
type ProjectRepo struct {
	db *Database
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

// SessionExtra holds runtime session resumption pointers (`agentSession`, active `run`).
type SessionExtra struct {
	AgentSession *string `json:"agentSession,omitempty"`
	Run          *string `json:"run,omitempty"`
}

// RemoteRepo provides dual-backend persistence for paired remote device tokens (`remote_device`).
type RemoteRepo struct {
	db *Database
}

// SessionOwnerRef identifies a session's canonical (OwnerType, OwnerID) spine anchor.
type SessionOwnerRef struct {
	OwnerType string
	OwnerID   string
}

// SessionRepo provides SQLite persistence for sessions and event trajectories.
type SessionRepo struct {
	db *Database
}

// SessionEventBatch pairs a session ID with events to batch-upsert atomically.
type SessionEventBatch struct {
	SessionID string
	Events    []protocol.SessionEvent
}

// StorageRepo provides dual-backend persistence for content-addressed attachments (`attachment`),
// staged media inputs (`media_input`), and job input pins (`media_input_pin`).
type StorageRepo struct {
	db *Database
}

// Store is the single pure-persistence root bundling Database and all domain repos.
// The 6 durable_* execution tables on the shared SQLite pool are owned exclusively by pkg/agent/durable.
type Store struct {
	Database  *Database
	Bot       *BotRepo
	Inbox     *InboxRepo
	Outbox    *OutboxRepo
	Storage   *StorageRepo
	Media     *MediaRepo
	Channel   *ChannelRepo
	Connector *ConnectorRepo
	Note      *NoteRepo
	Session   *SessionRepo
	Issue     *IssueRepo
	Project   *ProjectRepo
	Link      *EntityLinkRepo
	Memory    *MemoryRepo
	Cron      *CronRepo
	Remote    *RemoteRepo
	KV        *KVRepo
	User      *UserRepo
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

type ConnectorInboundRow struct {
	ID     string
	From   string
	Text   string
	Reply  string
	Quoted string
}

type ConnectorOutgoingRow struct {
	ID      string
	Message string
	Body    string
	Meta    *string
}

type ChannelRow struct {
	ID             string
	Type           protocol.ChannelType
	IsDefault      bool
	RootID         *string
	RootNumber     *int64
	LastNumber     *int64
	ReplyCount     int64
	CreatedAt      int64
	Name           *string
	Description    *string
	Repo           *string
	ParentID       *string
	Revision       int64
	Category       *string
	Position       *int64
	ArchivedAt     *int64
	Notify         protocol.Notify
	Visibility     protocol.ChannelVisibility
	MachineID      *string
	PermissionMode *protocol.SessionPermissionMode
	IssueID        *string
}

type NewChannel struct {
	ID          string
	IsDefault   bool
	Name        string
	Description *string
	Repo        *string
	Visibility  protocol.ChannelVisibility
	At          int64
}

type NewThread struct {
	ID         string
	RootID     string
	RootNumber int64
	ParentID   string
	IssueID    *string
	At         int64
}

type ParticipantRow struct {
	ChannelID   string
	ID          string
	Kind        protocol.ActorKind
	Name        string
	BotID       *string
	ReplyPolicy protocol.ChannelReplyPolicy
	FromNumber  *int64
	ReadNumber  int64
	ReadAt      *int64
	JoinedAt    int64
	LeftAt      *int64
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

// ErrInviteInvalid is returned when a team invite code is missing, revoked, expired, or exhausted.
var ErrInviteInvalid = errors.New("invite code is invalid, expired, or exhausted")

// ErrAlreadyBootstrapped is returned when team bootstrap is attempted after an owner already exists.
var ErrAlreadyBootstrapped = errors.New("team owner already initialized")

// ErrLastOwner is returned when attempting to demote or disable the last active team owner.
var ErrLastOwner = errors.New("cannot demote or disable the last active owner")

// UserRow is the persisted app_user record (including optional password hash for auth checks).
type UserRow struct {
	ID           string
	Handle       string
	DisplayName  string
	Email        *string
	AvatarURL    *string
	PasswordHash *string
	Role         protocol.UserRole
	Status       protocol.UserStatus
	CreatedAt    int64
	UpdatedAt    int64
}

// UserTokenRow is a persisted user_token record (never exposes raw secret).
type UserTokenRow struct {
	ID          string
	UserID      string
	Kind        protocol.UserTokenKind
	Name        string
	Platform    string
	TokenHash   string
	TokenPrefix string
	Scope       string
	CreatedAt   int64
	LastUsedAt  *int64
	ExpiresAt   *int64
	RevokedAt   *int64
}

// AuthenticatedUserToken combines a verified active token with its owning active user.
type AuthenticatedUserToken struct {
	TokenID     string
	UserID      string
	Kind        protocol.UserTokenKind
	Name        string
	Platform    string
	Scope       string
	LastUsedAt  *int64
	ExpiresAt   *int64
	Handle      string
	DisplayName string
	Email       *string
	AvatarURL   *string
	Role        protocol.UserRole
	Status      protocol.UserStatus
}

// UserInviteRow is a persisted user_invite record.
type UserInviteRow struct {
	Code      string
	Role      protocol.UserRole
	CreatedBy string
	MaxUses   int64
	UsedCount int64
	ExpiresAt *int64
	RevokedAt *int64
	CreatedAt int64
}

// UserRepo provides SQLite persistence for app_user, user_identity, user_token,
// user_invite, and channel membership checks.
type UserRepo struct {
	db *Database
}

const (
	// SessionTokenPrefix prefixes team login session bearer tokens.
	SessionTokenPrefix = "vv_ses_"
	// PATTokenPrefix prefixes team personal access tokens for CLI / automation.
	PATTokenPrefix = "vv_pat_"
	// InviteCodePrefix prefixes team invitation codes.
	InviteCodePrefix = "vv_inv_"

	passwordAlgoLabel  = "pbkdf2-sha256"
	passwordIterations = 210000
	passwordSaltBytes  = 16
	passwordKeyBytes   = 32
)

// Open opens `<home>/server.db` with split SQLite read/write pools, runs all migrations,
// and verifies all 38 tables at column level.
func Open(ctx context.Context, home string) (*Database, error) {
	return openImpl(ctx, home)
}

// OpenAt opens a SQLite database at path with split read/write pools, runs migrations, and verifies schema.
func OpenAt(ctx context.Context, path string) (*Database, error) {
	return openAtImpl(ctx, path)
}

// SchemaMismatchMessage returns the formatted schema mismatch error text when err
// reports missing/incompatible tables or columns.
func SchemaMismatchMessage(err error) (string, bool) {
	return schemaMismatchMessageImpl(err)
}

// IsNotFound reports whether err represents a missing row or entity.
func IsNotFound(err error) bool {
	return isNotFoundImpl(err)
}

// OpenStore opens the default SQLite database at `<home>/server.db`, runs forward migrations,
// verifies all 38 tables/columns, and returns the ready Store.
func OpenStore(ctx context.Context, home string) (*Store, error) {
	return openStoreImpl(ctx, home)
}

// OpenStoreAt opens a SQLite database at an explicit file path.
func OpenStoreAt(ctx context.Context, path string) (*Store, error) {
	return openStoreAtImpl(ctx, path)
}

// OpenStoreURL opens a SQLite database from a URL.
func OpenStoreURL(ctx context.Context, rawURL string) (*Store, error) {
	return openStoreURLImpl(ctx, rawURL)
}

// HashPassword hashes a plaintext password with PBKDF2-HMAC-SHA256 and a random 16-byte salt.
func HashPassword(plain string) (string, error) {
	return hashPasswordImpl(plain)
}

// VerifyPassword verifies plain against an encoded PBKDF2-HMAC-SHA256 hash in constant time.
func VerifyPassword(plain, encoded string) bool {
	return verifyPasswordImpl(plain, encoded)
}

// GeneratePrefixedSecretToken mints a high-entropy random secret with prefix and returns
// (rawToken, sha256HexHash, displayPrefix, err).
func GeneratePrefixedSecretToken(prefix string, numBytes int) (rawToken, tokenHash, tokenPrefix string, err error) {
	return generatePrefixedSecretTokenImpl(prefix, numBytes)
}

// HashBearerToken computes the canonical lowercase SHA-256 hex digest of a raw bearer token.
func HashBearerToken(raw string) string {
	return hashBearerTokenImpl(raw)
}
