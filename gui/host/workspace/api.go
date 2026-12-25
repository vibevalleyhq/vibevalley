package workspace

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	myterm "github.com/egoist/mygo/plugins/terminal"
	myui "github.com/egoist/mygo/ui"
	"github.com/fsnotify/fsnotify"

	"vibevalley.dev/vibevalley/gui/design"
	clientstore "vibevalley.dev/vibevalley/internal/store/client"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

const (
	// DefaultSplitRatio is the initial pane ratio between workspace chat and right hub.
	DefaultSplitRatio float32 = 0.52
	// MinSplitRatio is the lower clamp for workspace split ratio.
	MinSplitRatio float32 = 0.25
	// MaxSplitRatio is the upper clamp for workspace split ratio.
	MaxSplitRatio float32 = 0.75

	// SchemaVersion is the SQLite PRAGMA user_version for desktop state.db.
	SchemaVersion int64 = clientstore.SchemaVersion
	// MaxTerminalScrollbackBytes caps persisted terminal scrollback per row (512 KiB tail).
	MaxTerminalScrollbackBytes = clientstore.MaxTerminalScrollbackBytes
)

// ErrNotFound is returned when a project row does not exist in state.db.
var ErrNotFound = clientstore.ErrNotFound

// ProjectID is the SQLite primary key for an open project row.
type ProjectID int64

// Project represents one row in the `projects` table of state.db.
type Project struct {
	ID           ProjectID `json:"id"`
	Path         string    `json:"path"`
	Name         string    `json:"name"`
	Position     int64     `json:"position"`
	LastOpenedMS int64     `json:"last_opened_ms"`
}

// SavedTerminal represents one row in the `terminals` table of state.db.
type SavedTerminal struct {
	ID         string    `json:"id"`
	ProjectID  ProjectID `json:"project_id"`
	CWD        string    `json:"cwd"`
	Title      *string   `json:"title,omitempty"`
	Scrollback string    `json:"scrollback"`
}

// Persistence abstracts the desktop workspace state.db store for testing without SQLite.
type Persistence interface {
	Projects(ctx context.Context) ([]Project, error)
	AddProject(ctx context.Context, path string) (Project, error)
	RemoveProject(ctx context.Context, id ProjectID) error
	RenameProject(ctx context.Context, id ProjectID, name string) error
	RelocateProject(ctx context.Context, id ProjectID, path string) error
	ReorderProjects(ctx context.Context, idsInOrder []ProjectID) error
	TouchProject(ctx context.Context, id ProjectID) error
	Layout(ctx context.Context, id ProjectID) (json.RawMessage, bool, error)
	SetLayout(ctx context.Context, id ProjectID, layout json.RawMessage) error
	Terminals(ctx context.Context, id ProjectID) ([]SavedTerminal, error)
	SetTerminals(ctx context.Context, id ProjectID, terms []SavedTerminal) error
	Setting(ctx context.Context, key string) (json.RawMessage, bool, error)
	SetSetting(ctx context.Context, key string, value json.RawMessage) error
}

// Store is the opaque SQLite persistence handle for desktop state.db.
type Store struct {
	inner *clientstore.WorkspaceStore
}

// SessionWorkspace represents one session's workspace entry inside a project Layout.
type SessionWorkspace struct {
	ID         string  `json:"session_id,omitempty"`
	DraftKey   string  `json:"draft_key,omitempty"`
	Runtime    string  `json:"runtime,omitempty"`
	Dir        string  `json:"cwd,omitempty"`
	Title      *string `json:"title,omitempty"`
	SplitRatio float32 `json:"split_ratio,omitempty"`
}

// Layout is the serializable session-dimensioned workspace layout for one project.
type Layout struct {
	Sessions      []SessionWorkspace `json:"sessions"`
	ActiveSession int                `json:"active_session"`
}

// RepoWatchOptions configures a directory-scoped RepoWatchService.
type RepoWatchOptions[T any] struct {
	Inspect      func(ctx context.Context, canonicalDir string) T
	OnUpdate     func(canonicalDir string, snap T)
	Debounce     time.Duration
	SyncMode     bool
	DisableWatch bool
}

// RepoWatchService owns workspace-scoped repository snapshots keyed by canonical directory.
type RepoWatchService[T any] struct {
	inspect      func(ctx context.Context, canonicalDir string) T
	onUpdate     func(canonicalDir string, snap T)
	debounce     time.Duration
	syncMode     bool
	disableWatch bool

	tasks *kitcore.TaskGroup

	mu          sync.Mutex
	closed      bool
	focusedDir  string
	entries     map[string]*repoWatchEntry[T]
	watcher     *fsnotify.Watcher
	watchedDirs []string
}

// PTYHandle owns a real OS PTY terminal session backed by MyGo's Ghostty terminal plugin.
type PTYHandle struct {
	mu           sync.Mutex
	term         *myterm.Terminal
	cwd          string
	title        string
	errMsg       string
	exited       bool
	closed       bool
	lastPalette  design.TerminalPalette
	hasPalette   bool
	focused      bool
	searchOpen   bool
	searchQuery  *myui.Signal[string]
	searchStatus myterm.SearchStatus
	hoveredLink  *myui.Signal[TerminalHoverLink]
	onOpenLink   func(string) bool
	onWake       func()
}

// TerminalHoverLink carries the link currently Cmd/Ctrl-hovered inside a terminal view.
type TerminalHoverLink struct {
	Link string
	Path bool
}

// ResolvedTerminalFile is an existing local file or directory resolved from a terminal link.
type ResolvedTerminalFile struct {
	AbsPath string
	RelPath string
	Line    int
	Col     int
	IsDir   bool
}

// ReadRepoFile reads a file from repoRoot (or an absolute path), capped at 64 KiB.
func ReadRepoFile(repoRoot, relPath string) (string, error) {
	return readRepoFile(repoRoot, relPath)
}

// RepoDirEntry describes one direct gitignore-filtered entry inside a repository directory.
type RepoDirEntry struct {
	Name      string
	Path      string
	IsDir     bool
	IsSymlink bool
}

// ListRepoDir lists direct gitignore-filtered children of relDir inside repoRoot.
func ListRepoDir(repoRoot, relDir string) ([]RepoDirEntry, error) {
	return listRepoDir(repoRoot, relDir)
}

// OpenDefaultStore opens ~/.vibevalley/shell/state.db (respecting env.Home()).
func OpenDefaultStore(ctx context.Context) (*Store, error) {
	return openDefaultStore(ctx)
}

// OpenStore opens or creates the workspace state.db at path.
func OpenStore(ctx context.Context, path string) (*Store, error) {
	return openStore(ctx, path)
}

// OpenInMemoryStore opens an in-memory SQLite workspace store (for tests).
func OpenInMemoryStore(ctx context.Context) (*Store, error) {
	return openInMemoryStore(ctx)
}

// DefaultStorePathFor returns ~/<homeDirName>/shell/state.db.
func DefaultStorePathFor(homeDirName string) string {
	return defaultStorePathFor(homeDirName)
}

// DefaultStorePath returns ~/.vibevalley/shell/state.db.
func DefaultStorePath() string {
	return defaultStorePathFor(".vibevalley")
}

// LoadSetting decodes a typed JSON setting, returning zero T when missing or invalid.
func LoadSetting[T any](ctx context.Context, store Persistence, key string) T {
	return loadSetting[T](ctx, store, key)
}

// SaveSetting encodes value as JSON and writes it under key.
func SaveSetting[T any](ctx context.Context, store Persistence, key string, value T) error {
	return saveSetting(ctx, store, key, value)
}

// NewLayout creates an empty Layout.
func NewLayout() Layout {
	return newLayout()
}

// LayoutFromJSON decodes stored JSON and repairs indices, duplicate session IDs, and ratios.
func LayoutFromJSON(raw json.RawMessage) (Layout, bool) {
	return layoutFromJSON(raw)
}

// NewRepoWatchService constructs a new workspace-scoped RepoWatchService.
func NewRepoWatchService[T any](opts RepoWatchOptions[T]) *RepoWatchService[T] {
	return newRepoWatchService(opts)
}

// CanonicalRepoDir normalizes a workspace directory path for service keying.
func CanonicalRepoDir(dir string) string {
	return canonicalRepoDir(dir)
}

// SpawnTerminal spawns a real interactive OS shell PTY in cwd.
func SpawnTerminal(cwd string, pal design.TerminalPalette, onWake func()) (*PTYHandle, error) {
	return spawnTerminal(cwd, pal, onWake)
}

// ResolveTerminalCWD resolves a valid working directory for a newly spawned PTY.
func ResolveTerminalCWD(cwd string) string {
	return resolveTerminalCWD(cwd)
}

// ResolveLoginShell locates the user's configured login shell binary.
func ResolveLoginShell() string {
	return resolveLoginShell()
}

// ShellDisplayTitle returns the short display name of a shell binary path.
func ShellDisplayTitle(shellBin string) string {
	return shellDisplayTitle(shellBin)
}

// ResolveTerminalFileLink resolves a terminal link against searchDirs in order.
func ResolveTerminalFileLink(raw string, searchDirs ...string) (ResolvedTerminalFile, bool) {
	return resolveTerminalFileLink(raw, searchDirs...)
}

// RenderTerminalHoverPill renders a floating bottom-left link preview badge inside a terminal container.
func RenderTerminalHoverPill(p design.Palette, h *PTYHandle) {
	renderTerminalHoverPill(p, h)
}

// ExtractTerminalImageLinks scans trailing terminal lines for existing local image paths.
func ExtractTerminalImageLinks(termText string, limit int, searchDirs ...string) []ResolvedTerminalFile {
	return extractTerminalImageLinks(termText, limit, searchDirs...)
}
