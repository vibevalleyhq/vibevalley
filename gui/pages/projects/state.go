package projects

import (
	"context"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func (f RightOpenFile) ImageKey() ImageSourceKey {
	if f.AttachmentID != "" {
		return attachmentImageKey(f.AttachmentID)
	}
	return fileImageKey(f.Path)
}

// DiskReady reports whether the repository's disk tree and Git snapshot have hydrated
// (or are N/A for a pure logical project).
func (r *RepoEntry) DiskReady() bool {
	return r != nil && r.DiskStatus.Phase == state.AsyncReady
}

type polledSessionPhase struct {
	sessionID string
	seq       int64
	found     bool
	working   bool
}

type cachedAttachmentImage struct {
	Name   string
	Mime   string
	Size   int64
	IsDoc  bool
	Raw    []byte
	Source myui.ImageSource
}

type projectsAsyncBridge struct {
	streamEnded         *atomic.Bool
	repoSvcShellAtom    atomic.Pointer[state.App]
	expandedDirsByDir   sync.Map
	pendingPolledEvents sync.Map
	pollerSessionState  atomic.Pointer[polledSessionPhase]
}

func (pg *Page) asyncBridge() *projectsAsyncBridge {
	if pg.async == nil {
		pg.async = &projectsAsyncBridge{}
	}
	return pg.async
}

// rightHubNeedsDiskLocked reports whether the right-hand workspace hub is currently
// displaying a disk or Git tab that requires local filesystem / git inspection.
func (pg *Page) rightHubNeedsDiskLocked() bool {
	if !pg.rightPaneOpen() {
		return false
	}
	switch pg.activeRightTab() {
	case RightTabFiles, RightTabChanges, RightTabBranches, RightTabCommits:
		return true
	default:
		return false
	}
}

// New initializes a standalone Projects + Chat workspace Page with Papertrails defaults.
func newImpl() *Page {
	pg := &Page{
		answers:               rich.NewStreamDocEngineCache(256),
		rev:                   myui.NewSignal(uint64(0)),
		MountPathInput:        myui.NewSignal(""),
		NewProjectNameInput:   myui.NewSignal(""),
		CommitMsg:             myui.NewSignal(""),
		NewBranchInput:        myui.NewSignal(""),
		ChatDraft:             myui.NewSignal(""),
		transfer:              myui.NewSignal(draftTransfer{}),
		InteractionReplyInput: myui.NewSignal(""),
		PlanRevisionInput:     myui.NewSignal(""),
		SwarmBoardQuery:       myui.NewSignal(""),
		ModelSearch:           myui.NewSignal(""),
		FileFilter:            myui.NewSignal(""),
		SelectedFileID:        myui.NewSignal(""),
		SidebarWidth:          myui.NewSignal[float32](256),
		RightPaneWidth:        myui.NewSignal[float32](376),
		ChangesListWidth:      myui.NewSignal[float32](240),
		FilesTreeWidth:        myui.NewSignal[float32](220),
		FilesTreeVisible:      myui.NewSignal(true),
		ModelMenuSig:          myui.NewSignal(false),
		MachineMenuSig:        myui.NewSignal(false),
		ModeMenuSig:           myui.NewSignal(false),
		TelemetryOpenSig:      myui.NewSignal(false),
		QuotaOpenSig:          myui.NewSignal(false),
		ExpandedRepos:         make(map[string]bool),
		NextTabSeq:            1,
		PTYs:                  make(map[string]*workspace.PTYHandle),
		PTYSpawning:           make(map[string]bool),
		SessionUI:             make(map[SessionUIKey]*SessionUIState),
		knownBridgeSessions:   make(map[string]bool),
		optimisticArchived:    make(map[string]bool),
		StreamPollInterval:    200 * time.Millisecond,
		TurnFacts:             make(map[SessionUIKey]SessionTurnFacts),
		SessionEvents:         make(map[string][]protocol.SessionEvent),
		SessionDerived:        make(map[string]*sessionDerivedSnapshot),
		SessionEventsStatus:   make(map[string]state.AsyncStatus),
		SessionHasMore:        make(map[string]bool),
		SessionLoadingEarlier: make(map[string]bool),
		SessionOldestSeq:      make(map[string]int64),
		SessionChildSteps:     make(map[string][]protocol.SessionChildStep),
		SessionSwarms:         make(map[string]*SessionSwarmState),
		SessionCrews:          make(map[string]*protocol.SessionCrewSnapshot),
		CrewCollapsed:         make(map[string]bool),
		CrewExpandedSigs:      make(map[string]*myui.Signal[string]),
		CrewInspectMember:     make(map[string]string),
		CrewSteerMember:       make(map[string]string),
		AttachmentCache:       make(map[string]*cachedAttachmentImage),
		ResolvedRequests:      make(map[string]bool),
		PromptInputs:          make(map[chat.PromptSignalKey]*myui.Signal[string]),
		PromptErrors:          make(map[string]string),
		InteractionChoices:    make(map[string]map[string]bool),
		ChatFollowTail:        true,
		ChatScroll:            myui.NewScrollState(),
		ComposerFocusedSig:    myui.NewSignal(false),
		chatUX:                newChatUXState(),
	}
	pg.initDomainSignals()
	return pg
}

// ── Internal Core Helpers ────────────────────────────────────────────────────

func (pg *Page) bump(s *state.App) {
	pg.bumpDomains(s, DomainAll)
}

func (pg *Page) activeSessionTarget() (*RepoEntry, string) {
	repo := pg.activeRepoLocked()
	var sid string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	return repo, sid
}

func (pg *Page) onMain(s *state.App, fn func()) {
	if fn == nil {
		return
	}
	if s != nil {
		s.UpdateOnMain(fn)
		return
	}
	fn()
}

func sessionsSliceOf(s *state.App) protocol.SessionsSlice {
	if s == nil || s.Store == nil || s.Store.Sessions == nil {
		return protocol.SessionsSlice{}
	}
	return s.Store.Sessions.Peek()
}

func boardSliceOf(s *state.App) protocol.BoardSlice {
	if s == nil || s.Store == nil || s.Store.Board == nil {
		return protocol.BoardSlice{}
	}
	return s.Store.Board.Peek()
}

func (pg *Page) isRuntimeRefreshing(rtID string) bool {
	if pg == nil || rtID == "" || pg.refreshingRuntimes == nil {
		return false
	}
	for id, busy := range pg.refreshingRuntimes {
		if busy && sameRuntimeID(id, rtID) {
			return true
		}
	}
	return false
}

func (pg *Page) syncExpandedDirsCacheForRepo(repo *RepoEntry) {
	if pg == nil || repo == nil {
		return
	}
	dir := workspace.CanonicalRepoDir(repoTargetDirLocked(repo))
	if dir == "" {
		return
	}
	expandedDirs := pg.activeUI().ExpandedTreeDirs
	if len(expandedDirs) == 0 {
		pg.asyncBridge().expandedDirsByDir.Delete(dir)
		return
	}
	dirs := make([]string, 0, len(expandedDirs))
	for d, on := range expandedDirs {
		if on && d != "" {
			dirs = append(dirs, d)
		}
	}
	pg.asyncBridge().expandedDirsByDir.Store(dir, dirs)
}

func (pg *Page) ensureSessionUIMapLocked() {
	if pg.SessionUI == nil {
		pg.SessionUI = make(map[SessionUIKey]*SessionUIState)
	}
}

func (pg *Page) sessionKeyForRepoSessionLocked(repo *RepoEntry, sid string) SessionUIKey {
	if sid != "" {
		return intSessionKey(sid)
	}
	if repo == nil {
		return SessionUIKey{}
	}
	if sw := repo.Layout.ActiveSessionPtr(); sw != nil && sw.Key() != "" {
		return repoDraftKey(repo.ID, sw.Key())
	}
	return repoRootKey(repo.ID)
}

func (pg *Page) activeSessionKeyLocked() SessionUIKey {
	repo := pg.activeRepoLocked()
	var sid string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	return pg.sessionKeyForRepoSessionLocked(repo, sid)
}

func (pg *Page) repoForSessionLocked(sessionID string) *RepoEntry {
	if sessionID != "" {
		for _, r := range pg.Repos {
			if _, ok := r.Layout.FindChatBySessionID(sessionID); ok {
				return r
			}
		}
	}
	return pg.activeRepoLocked()
}

func (pg *Page) activeRepoLocked() *RepoEntry {
	for _, r := range pg.Repos {
		if r.ID == pg.ActiveRepoID {
			return r
		}
	}
	if len(pg.Repos) > 0 {
		pg.ActiveRepoID = pg.Repos[0].ID
		return pg.Repos[0]
	}
	return nil
}

func (pg *Page) jumpChatFeedToLatest() {
	pg.ChatFollowTail = true
	scrollChatListToEnd(pg)
	if pg.ChatScroll != nil {
		pg.ChatScroll.ScrollTo(0, math.MaxFloat32)
	}
}

func rpcTimeoutCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 2*time.Second)
}

func (pg *Page) ensurePTYLocked(s *state.App, termID, cwd string, pal design.TerminalPalette) *workspace.PTYHandle {
	if h, ok := pg.PTYs[termID]; ok && h != nil {
		h.SetTheme(pal)
		return h
	}
	onOutput := func() {
		pg.wakeDomainsFromBackground(s, DomainRightHub)
	}
	if s == nil || !s.IsLiveUI() {
		h, _ := workspace.SpawnTerminal(cwd, pal, onOutput)
		pg.PTYs[termID] = h
		return h
	}
	if pg.PTYSpawning == nil {
		pg.PTYSpawning = make(map[string]bool)
	}
	if pg.PTYSpawning[termID] {
		return nil
	}
	pg.PTYSpawning[termID] = true
	s.Tasks().Go("projects-pty-"+termID, func(_ context.Context) {
		h, _ := workspace.SpawnTerminal(cwd, pal, onOutput)
		pg.onMain(s, func() {
			delete(pg.PTYSpawning, termID)
			pg.PTYs[termID] = h
			pg.bumpDomains(s, DomainAll)
		})
	})
	return nil
}

func (pg *Page) closePTYLocked(termID string) {
	if h, ok := pg.PTYs[termID]; ok {
		delete(pg.PTYs, termID)
		if h != nil {
			h.Close()
		}
	}
}

func sanitizeProjectSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "repo"
	}
	return out
}
