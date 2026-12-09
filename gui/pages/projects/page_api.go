package projects

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// Close flushes persisted state, cancels background stream pollers/tasks, closes owned
// persistence stores, and terminates all live companion PTY handles.
func (pg *Page) Close() {
	if pg == nil {
		return
	}
	_ = pg.FlushPersistedState(context.Background())
	pg.mu.Lock()
	streamTG := pg.StreamTasks
	pg.StreamTasks = nil
	var ownedStore io.Closer
	if pg.persistOwned {
		if c, ok := pg.persistStore.(io.Closer); ok {
			ownedStore = c
		}
		pg.persistStore = nil
		pg.persistOwned = false
	}
	if pg.StreamCancel != nil {
		pg.StreamCancel()
		pg.StreamCancel = nil
	}
	for id, h := range pg.PTYs {
		if h != nil {
			h.Close()
		}
		delete(pg.PTYs, id)
	}
	pg.mu.Unlock()
	if streamTG != nil {
		_ = streamTG.Shutdown(time.Second)
	}
	if ownedStore != nil {
		_ = ownedStore.Close()
	}
}

// BindShellWidths shares Shell-owned sidebar and right-pane width signals with this Page.
func (pg *Page) BindShellWidths(sidebarW, rightW *myui.Signal[float32]) {
	if pg == nil {
		return
	}
	pg.mu.Lock()
	if sidebarW != nil {
		pg.SidebarWidth = sidebarW
	}
	if rightW != nil {
		pg.RightPaneWidth = rightW
	}
	pg.mu.Unlock()
}

// FocusComposer marks and signals focus on the Projects chat composer input.
func (pg *Page) FocusComposer() {
	if pg == nil {
		return
	}
	pg.mu.Lock()
	pg.ComposerFocused = true
	sig := pg.ComposerFocusedSig
	pg.mu.Unlock()
	if sig != nil {
		sig.Set(true)
	}
}

// OpenNewSession navigates to /projects and opens a fresh workspace session in the active repo.
func (pg *Page) OpenNewSession(s *shell.Shell) {
	if pg == nil {
		return
	}
	if s != nil {
		s.Navigate(string(shell.RouteProjects))
	}
	pg.mu.Lock()
	repo := pg.activeRepoLocked()
	pg.mu.Unlock()
	if repo != nil {
		pg.openWorkspaceSessionRPC(s, repo, "")
	}
}

// CompactActiveSession triggers context compaction on the active workspace session.
// Returns false if no active session is open.
func (pg *Page) CompactActiveSession(s *shell.Shell) bool {
	if pg == nil {
		return false
	}
	_, sid := pg.activeSessionTarget()
	if sid == "" {
		return false
	}
	pg.compactSessionRPC(s, sid)
	return true
}

// CompactSession triggers context compaction on sessionID (or the active session if empty).
func (pg *Page) CompactSession(s *shell.Shell, sessionID string) bool {
	if pg == nil {
		return false
	}
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		_, sid = pg.activeSessionTarget()
	}
	if sid == "" {
		return false
	}
	pg.compactSessionRPC(s, sid)
	return true
}

// ActiveShareContext returns the latest assistant text, repo source label, and active model
// for creating a Share Card from the active Projects session.
func (pg *Page) ActiveShareContext(selectedSessionID string) (text, sourceLabel, modelLabel string) {
	if pg == nil {
		return "", "", ""
	}
	pg.mu.Lock()
	defer pg.mu.Unlock()
	repo := pg.activeRepoLocked()
	if repo != nil && repo.Name != "" {
		sourceLabel = repo.Name
	}
	sid := selectedSessionID
	if sid == "" && repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	for _, ev := range slices.Backward(pg.SessionEvents[sid]) {
		if ev.Type == protocol.SessionEventTypeAssistantMessage && ev.Text != "" {
			text = ev.Text
			break
		}
	}
	modelLabel = pg.ActiveModel
	return text, sourceLabel, modelLabel
}

// StartIssueSession opens a Projects workspace session for iss, prefills prompt into the composer,
// and navigates to /projects. Returns the newly opened session ID (if any).
func (pg *Page) StartIssueSession(s *shell.Shell, iss protocol.Issue, prompt string) (sid string) {
	if pg == nil || s == nil || iss.Id == "" {
		return ""
	}
	repoName := ""
	if iss.Repo != nil {
		repoName = strings.TrimSpace(*iss.Repo)
	}

	var matchedRepo *RepoEntry
	pg.mu.Lock()
	for _, r := range pg.Repos {
		if repoName != "" && (strings.EqualFold(r.Name, repoName) || strings.HasSuffix(r.Path, "/"+repoName)) {
			matchedRepo = r
			break
		}
	}
	if matchedRepo == nil && len(pg.Repos) > 0 {
		for _, r := range pg.Repos {
			if r.ID == pg.ActiveRepoID {
				matchedRepo = r
				break
			}
		}
		if matchedRepo == nil {
			matchedRepo = pg.Repos[0]
		}
	}
	pg.mu.Unlock()

	if matchedRepo != nil {
		pg.selectRepo(s, matchedRepo)
		sid = pg.openWorkspaceSessionRPC(s, matchedRepo, "")
	} else if s.Bridge != nil {
		req := protocol.SessionOpenWorkspaceInput{
			Runtime: "claude",
			Title:   new(fmt.Sprintf("#%d %s", iss.Number, iss.Title)),
		}
		if repoName != "" {
			req.Repo = &repoName
		}
		reply, err := s.Bridge.Call(context.Background(), protocol.EndpointSessionOpenWorkspace.Op(), req)
		if err == nil && len(reply.Payload) > 0 {
			var sw protocol.SessionWorkspace
			if json.Unmarshal(reply.Payload, &sw) == nil && string(sw.Id) != "" {
				sid = string(sw.Id)
			}
		}
	}
	if sid != "" {
		pg.notifySelectSession(sid)
	}
	pg.mu.Lock()
	if pg.DraftBySessionID == nil {
		pg.DraftBySessionID = make(map[string]string)
	}
	if sid != "" {
		pg.DraftBySessionID[sid] = prompt
		if matchedRepo != nil {
			pg.DraftBySessionID[sessionDraftKey(matchedRepo, sid)] = prompt
		}
		if ui := pg.SessionUI["sess:"+sid]; ui != nil {
			ui.Draft = prompt
		}
	}
	pg.mu.Unlock()
	if pg.ChatDraft != nil {
		pg.ChatDraft.Set(prompt)
	}
	s.Navigate(string(shell.RouteProjects))
	title := fmt.Sprintf("已在 Projects 开启 #%d 开工会话", iss.Number)
	if s.LocaleCode() == "en" {
		title = fmt.Sprintf("Started #%d in Projects", iss.Number)
	}
	s.NotifyInfo(title, iss.Title)
	return sid
}

// SelectRepoByName switches the active repository by case-insensitive repo name.
func (pg *Page) SelectRepoByName(repoName string) {
	if pg == nil || repoName == "" {
		return
	}
	pg.mu.Lock()
	for _, repo := range pg.Repos {
		if repo != nil && strings.EqualFold(repo.Name, repoName) {
			pg.ActiveRepoID = repo.ID
			break
		}
	}
	pg.mu.Unlock()
}

// FocusExistingSession activates an already-mounted workspace chat session tab across open repositories
// and navigates to /projects. Returns false when sessionID is not found in any mounted repo layout.
func (pg *Page) FocusExistingSession(s *shell.Shell, sessionID string) bool {
	if pg == nil {
		return false
	}
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return false
	}
	var (
		matchedRepo *RepoEntry
		tabID       workspace.TabID
		sessCwd     string
		sessRuntime string
	)
	pg.mu.Lock()
	for _, repo := range pg.Repos {
		if repo == nil {
			continue
		}
		if found, ok := repo.Layout.FindChatBySessionID(sid); ok {
			matchedRepo = repo
			tabID = found
			pg.ExpandedRepos[repo.ID] = true
			for i := range repo.Layout.Sessions {
				sw := &repo.Layout.Sessions[i]
				if sw.Chat.ID == found {
					sessCwd = sw.CWD()
					sessRuntime = sw.Chat.Kind.Runtime
					break
				}
			}
			break
		}
	}
	pg.mu.Unlock()
	if matchedRepo == nil {
		return false
	}
	pg.activateSession(s, matchedRepo, tabID, sid, sessCwd, sessRuntime, false)
	pg.FocusComposer()
	if s != nil {
		s.Navigate(string(shell.RouteProjects))
	}
	return true
}

// FocusWorkspaceSession focuses or opens a workspace coding session tab (matching by existing tab,
// worktree/repo CWD, or repository name), switches to /projects, and focuses the chat composer.
func (pg *Page) FocusWorkspaceSession(s *shell.Shell, sessionID, repoHint, cwd, runtimeName string) bool {
	if pg == nil {
		return false
	}
	sid := strings.TrimSpace(sessionID)
	if sid != "" && pg.FocusExistingSession(s, sid) {
		return true
	}

	cleanCwd := ""
	if trimmedCwd := strings.TrimSpace(cwd); trimmedCwd != "" {
		cleanCwd = filepath.Clean(trimmedCwd)
	}
	repoHint = strings.TrimSpace(repoHint)
	rt := strings.TrimSpace(runtimeName)

	var liveSessions []protocol.SessionView
	var titlePtr *string
	if s != nil && s.Bridge != nil && s.Bridge.Sessions() != nil {
		liveSessions = s.Bridge.Sessions().Sessions
		for _, sess := range liveSessions {
			if string(sess.Id) == sid {
				if cleanCwd == "" && sess.Cwd != nil && strings.TrimSpace(*sess.Cwd) != "" {
					cleanCwd = filepath.Clean(strings.TrimSpace(*sess.Cwd))
				}
				if repoHint == "" && sess.Repo != nil {
					repoHint = strings.TrimSpace(*sess.Repo)
				}
				if rt == "" {
					rt = strings.TrimSpace(sess.Runtime)
				}
				if t := strings.TrimSpace(sessionDisplayTitle(sess)); t != "" {
					titlePtr = &t
				}
				break
			}
		}
	}
	if rt == "" {
		rt = "antigravity"
	}

	var matchedRepo *RepoEntry
	bestPrefixLen := -1
	pg.mu.Lock()
	for _, repo := range pg.Repos {
		if repo == nil {
			continue
		}
		repoRoot := filepath.Clean(repo.Path)
		repoWT := filepath.Clean(repo.ActiveWorktree)
		if cleanCwd != "" && (repoRoot == cleanCwd || (repo.ActiveWorktree != "" && repoWT == cleanCwd)) {
			matchedRepo = repo
			break
		}
		if cleanCwd != "" && repo.Path != "" && strings.HasPrefix(cleanCwd, repoRoot+string(filepath.Separator)) {
			if len(repoRoot) > bestPrefixLen {
				bestPrefixLen = len(repoRoot)
				matchedRepo = repo
			}
		}
	}
	if matchedRepo == nil && repoHint != "" {
		for _, repo := range pg.Repos {
			if repo == nil {
				continue
			}
			if strings.EqualFold(repo.Name, repoHint) || strings.HasSuffix(filepath.ToSlash(filepath.Clean(repo.Path)), "/"+repoHint) {
				matchedRepo = repo
				break
			}
		}
	}
	if matchedRepo == nil && cleanCwd != "" {
		name := repoHint
		if name == "" {
			name = filepath.Base(cleanCwd)
		}
		matchedRepo = BuildRepoEntry(name, cleanCwd, nil, liveSessions)
		if pg.ExpandedRepos == nil {
			pg.ExpandedRepos = make(map[string]bool)
		}
		pg.Repos = append(pg.Repos, matchedRepo)
	}
	if matchedRepo == nil {
		pg.mu.Unlock()
		return false
	}
	if pg.ExpandedRepos == nil {
		pg.ExpandedRepos = make(map[string]bool)
	}
	pg.ExpandedRepos[matchedRepo.ID] = true
	effectiveCwd := cleanCwd
	if effectiveCwd == "" {
		effectiveCwd = matchedRepo.ActiveWorktree
	}
	if effectiveCwd == "" {
		effectiveCwd = matchedRepo.Path
	}
	var tabID workspace.TabID
	if sid != "" {
		tabID = matchedRepo.Layout.OpenChatSession(sid, rt, effectiveCwd, titlePtr)
	} else if sw := matchedRepo.Layout.ActiveSessionPtr(); sw != nil {
		tabID = sw.Chat.ID
		sid = sw.SessionID()
	}
	pg.mu.Unlock()

	pg.scheduleBootstrap(s)
	pg.activateSession(s, matchedRepo, tabID, sid, effectiveCwd, rt, false)
	pg.FocusComposer()
	if s != nil {
		s.Navigate(string(shell.RouteProjects))
	}
	return true
}

// SetChatDraft sets the active Projects chat composer draft text.
func (pg *Page) SetChatDraft(prompt string) {
	if pg != nil && pg.ChatDraft != nil {
		pg.ChatDraft.Set(prompt)
	}
}

// ActiveTerminalGrid returns the live PTY grid dimensions and text for the active
// `/projects` companion terminal (for VDP `shell.getTerminalGrid` inspection).
func (pg *Page) ActiveTerminalGrid() (cols, rows int, text string, ok bool) {
	h := pg.activePTYHandle()
	if h == nil {
		return 0, 0, "", false
	}
	cols, rows = h.Size()
	return cols, rows, h.Text(), cols > 0 && rows > 0
}

// SendActiveTerminalInput writes raw bytes to the active `/projects` companion PTY
// (for VDP `shell.sendTerminalInput` automation).
func (pg *Page) SendActiveTerminalInput(data []byte) error {
	if pg == nil || len(data) == 0 {
		return nil
	}
	h := pg.activePTYHandle()
	if h == nil {
		return os.ErrNotExist
	}
	return h.WriteInput(data)
}

func (pg *Page) activePTYHandle() *shell.PTYHandle {
	if pg == nil {
		return nil
	}
	pg.mu.Lock()
	defer pg.mu.Unlock()
	if pg.ActiveRightTermID != "" {
		if h := pg.PTYs[pg.ActiveRightTermID]; h != nil {
			return h
		}
	}
	for _, rt := range pg.RightTerminals {
		if h := pg.PTYs[rt.TermID]; h != nil && h.IsAlive() {
			return h
		}
	}
	if repo := pg.activeRepoLocked(); repo != nil {
		if sess := repo.Layout.ActiveSessionPtr(); sess != nil {
			if tab := sess.ActiveCompanionTab(); tab != nil && tab.Kind.TerminalID != "" {
				if h := pg.PTYs[tab.Kind.TerminalID]; h != nil {
					return h
				}
			}
		}
	}
	for _, h := range pg.PTYs {
		if h != nil && h.IsAlive() {
			return h
		}
	}
	return nil
}

// OpenFileInRightPane opens absOrRelPath (with optional :line suffix) inside the active
// repository's right-hand Files source viewer. Returns false if no repository is active.
func (pg *Page) OpenFileInRightPane(s *shell.Shell, absOrRelPath string) bool {
	if pg == nil || strings.TrimSpace(absOrRelPath) == "" {
		return false
	}
	pg.mu.Lock()
	repo := pg.activeRepoLocked()
	pg.mu.Unlock()
	if repo == nil {
		return false
	}
	parsedPath, line := ParseFileLineURL(absOrRelPath)
	target := parsedPath
	if repo.Path != "" && filepath.IsAbs(target) {
		if r, err := filepath.Rel(repo.Path, target); err == nil && !strings.HasPrefix(r, "..") {
			target = r
		}
	}
	if line > 0 {
		target = fmt.Sprintf("%s:%d", target, line)
	}
	pg.openFileInPrimarySource(s, repo, target)
	return true
}

// Rev returns the overall Projects revision signal.
func (pg *Page) Rev() *myui.Signal[uint64] {
	if pg == nil {
		return nil
	}
	return pg.rev
}

// Domains returns the fine-grained domain revision and atomic layout signals.
func (pg *Page) Domains() *DomainSignals {
	if pg == nil {
		return nil
	}
	return pg.domains
}

// Bump invalidates all Projects UI domains and triggers a repaint on s.
func (pg *Page) Bump(s *shell.Shell) {
	pg.bump(s)
}

// BumpDomains invalidates only the Projects domains enabled in mask.
func (pg *Page) BumpDomains(s *shell.Shell, mask DomainMask) {
	pg.bumpDomains(s, mask)
}

// RenderChatFeed renders the standalone virtualized ChatFeed component bound to this Page.
func (pg *Page) RenderChatFeed(p components.Palette, s *shell.Shell) {
	ChatFeed(p, s, pg)
}

// RenderChatComposer renders the standalone ChatComposer component bound to this Page.
func (pg *Page) RenderChatComposer(p components.Palette, s *shell.Shell) {
	ChatComposer(p, s, pg)
}

// RenderSidebar renders the standalone workspace Sidebar component bound to this Page.
func (pg *Page) RenderSidebar(p components.Palette, s *shell.Shell, syncAndHydrate func() *RepoEntry) {
	renderProjectsSidebar(p, s, pg, syncAndHydrate)
}

// SwitchRightHubTab switches or toggles the right-hand workspace hub tab.
func (pg *Page) SwitchRightHubTab(s *shell.Shell, tab RightHubTab, toggleIfSame bool) {
	pg.switchRightHubTab(s, tab, toggleIfSame)
}

// EnsureStreamPoller ensures the background event poller is active for sessionID.
func (pg *Page) EnsureStreamPoller(s *shell.Shell, sessionID string) {
	pg.ensureStreamPoller(s, sessionID)
}

// StopStreamPoller stops any active background event poller.
func (pg *Page) StopStreamPoller() {
	pg.stopStreamPoller()
}

// SwitchActiveSessionWithDraft switches active session while preserving/restoring drafts and UI state.
func (pg *Page) SwitchActiveSessionWithDraft(s *shell.Shell, repo *RepoEntry, sid, fallbackRuntime string) {
	pg.switchActiveSessionWithDraft(s, repo, sid, fallbackRuntime)
}

// SyncActiveRepoSelection reconciles diff selection for repo without holding pg.mu during disk I/O.
func (pg *Page) SyncActiveRepoSelection(repo *RepoEntry) {
	pg.mu.Lock()
	pending := pg.syncActiveRepoSelectionLocked(repo)
	pg.mu.Unlock()
	pg.applyPendingDiffLoad(pending)
}

// InjectChatStateForTest seeds session events, swarm state, and slash commands for headless tests.
func (pg *Page) InjectChatStateForTest(
	s *shell.Shell,
	sessionID string,
	events []protocol.SessionEvent,
	swarm *protocol.SessionSwarmState,
	slashCmds []protocol.SessionSlashCommand,
) {
	if pg == nil {
		return
	}
	pg.mu.Lock()
	if repo := pg.activeRepoLocked(); repo != nil {
		repo.Layout.EnsureSession(repo.Path)
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil && sessionID != "" {
			sw.Chat.Kind.SessionID = sessionID
		}
	}
	if sessionID != "" && events != nil {
		pg.SessionEvents[sessionID] = append([]protocol.SessionEvent(nil), events...)
		pg.markSessionEventsLoadedLocked(sessionID)
	}
	if swarm != nil {
		pg.SessionSwarms[sessionID] = swarm
	}
	if slashCmds != nil {
		pg.SlashCommands = append([]protocol.SessionSlashCommand(nil), slashCmds...)
	}
	pg.mu.Unlock()
	pg.bump(s)
}

// SetChatSelectionForTest sets active text selection state for deterministic UI tests.
func (pg *Page) SetChatSelectionForTest(s *shell.Shell, sessionID, text string) {
	if pg == nil {
		return
	}
	ux := chatUXFor(pg)
	ux.mu.Lock()
	ux.selectionText = strings.TrimSpace(text)
	ux.selectionSessionID = sessionID
	ux.selectionShareReq = ShareCardRequest{Text: strings.TrimSpace(text)}
	ux.mu.Unlock()
	pg.bumpDomains(s, DomainFeed)
}

// WithLock executes fn while holding the Page state mutex.
func (pg *Page) WithLock(fn func()) {
	if pg == nil || fn == nil {
		return
	}
	pg.mu.Lock()
	defer pg.mu.Unlock()
	fn()
}
