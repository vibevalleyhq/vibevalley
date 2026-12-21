package desktop

import (
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/components/sharecard"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/island"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	pagesagents "vibevalley.dev/vibevalley/gui/pages/agents"
	pagesboard "vibevalley.dev/vibevalley/gui/pages/board"
	pageschannels "vibevalley.dev/vibevalley/gui/pages/channels"
	pagesdashboard "vibevalley.dev/vibevalley/gui/pages/dashboard"
	pagesdev "vibevalley.dev/vibevalley/gui/pages/dev"
	pagesfarm "vibevalley.dev/vibevalley/gui/pages/farm"
	pagesinbox "vibevalley.dev/vibevalley/gui/pages/inbox"
	pagesmedia "vibevalley.dev/vibevalley/gui/pages/media"
	pagesnotes "vibevalley.dev/vibevalley/gui/pages/notes"
	pagesprojects "vibevalley.dev/vibevalley/gui/pages/projects"
	pagesruntimes "vibevalley.dev/vibevalley/gui/pages/runtimes"
	pagessessions "vibevalley.dev/vibevalley/gui/pages/sessions"
	pagessettings "vibevalley.dev/vibevalley/gui/pages/settings"
	pagesstory "vibevalley.dev/vibevalley/gui/pages/story"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// RouteRenderer renders a full workbench route inside the Shell's main content pane.
type RouteRenderer func(w *Workbench, s *Shell)

// Type aliases preserving public symbols moved into gui/pages/*.
type DragPhase = pagesboard.DragPhase

const (
	DragIdle       = pagesboard.DragIdle
	DragDragging   = pagesboard.DragDragging
	DragDropTarget = pagesboard.DragDropTarget
)

type BoardDragState = pagesboard.BoardDragState
type LocalChatMessage = pageschannels.LocalChatMessage

// SpawnProjectTerminal spawns a real interactive OS shell PTY via workspace.SpawnTerminal.
func SpawnProjectTerminal(cwd string, pal design.TerminalPalette, onWake func()) (*workspace.PTYHandle, error) {
	return workspace.SpawnTerminal(cwd, pal, onWake)
}

// Workbench assembles standalone page instances and URL-driven cross-page navigation
// without mutating server truth.
type Workbench struct {
	mu sync.RWMutex

	// Standalone pages (zero gui/desktop imports!)
	Farm      *pagesfarm.Page
	Dev       *pagesdev.Page
	Media     *pagesmedia.Page
	Runtimes  *pagesruntimes.Page
	Agents    *pagesagents.Page
	Inbox     *pagesinbox.Page
	Dashboard *pagesdashboard.Page
	Settings  *pagessettings.Page
	Story     *pagesstory.Page
	Sessions  *pagessessions.Page
	Board     *pagesboard.Page
	Notes     *pagesnotes.Page
	Channels  *pageschannels.Page
	Projects  *pagesprojects.Page

	// Standalone modal components
	ShareStudio *sharecard.Studio
	Lightbox    *sharecard.Lightbox

	// Optional per-instance overrides for Notes & Media routes.
	NotesOverride RouteRenderer
	MediaOverride RouteRenderer

	lastAppliedLoc string
}

// NewWorkbench initializes a Workbench with defaults matching VibeValley's native desktop shell.
func NewWorkbench() *Workbench {
	w := &Workbench{
		Farm:        pagesfarm.New(),
		Dev:         pagesdev.New(),
		Media:       pagesmedia.New(),
		Runtimes:    pagesruntimes.New(),
		Agents:      pagesagents.New(),
		Inbox:       pagesinbox.New(),
		Dashboard:   pagesdashboard.New(),
		Settings:    pagessettings.New(),
		Story:       pagesstory.New(),
		Sessions:    pagessessions.New(),
		Board:       pagesboard.New(),
		Notes:       pagesnotes.New(),
		Channels:    pageschannels.New(),
		Projects:    pagesprojects.New(),
		ShareStudio: sharecard.NewStudio(sharecard.HostHooks{}),
		Lightbox:    sharecard.NewLightbox(sharecard.HostHooks{}),
	}

	w.Lightbox.OnShareImage = func(raw []byte, alt, source, model string) {
		w.ShareStudio.OpenImage(raw, alt, source, model)
	}

	openMarkdownLink := func(s *state.App, rawURL string) {
		w.handleDesktopMarkdownLink(s, rawURL)
	}
	hasProvider := func(s *state.App) bool {
		return w.Settings.HasConfiguredAIProvider(s)
	}
	renderNoProvider := func(s *state.App, p design.Palette) {
		w.Settings.RenderNoProviderOnboardingBanner(s, p)
	}

	w.Sessions.OnOpenMarkdownLink = openMarkdownLink
	w.Runtimes.HasConfiguredProvider = hasProvider

	w.Agents.OnOpenChat = w.Channels.OpenDirectChannel
	w.Agents.OnSelectIssue = func(issueID protocol.IssueId) {
		w.Board.SetSelectedIssue(issueID)
	}

	w.Dashboard.OnOpenChat = w.Channels.OpenDirectChannel
	w.Dashboard.ArchivedInbox = func() map[string]bool {
		return w.Inbox.ArchivedSnapshot()
	}

	w.Board.OnOpenMarkdownLink = openMarkdownLink
	w.Board.OnOpenProject = w.Projects.OpenLocalProject

	w.Notes.OnOpenMarkdownLink = openMarkdownLink
	w.Notes.OnOpenImageLightbox = func(_ *state.App, filePath, title string) {
		w.Lightbox.Open(filePath, title)
	}
	w.Notes.OnOpenShareCard = func(_ *state.App, title, text string) {
		w.ShareStudio.Open(sharecard.ShareCardConfig{
			Text:        text,
			SourceLabel: strings.TrimSpace(title),
			AuthorLabel: "Notes",
			Timestamp:   time.Now().Format("2006.01.02 15:04"),
		})
	}

	w.Channels.OnOpenMarkdownLink = openMarkdownLink
	w.Channels.OnContinueSession = func(s *state.App, id string) bool {
		return w.Projects.FocusWorkspaceSession(s, id, "", "", "")
	}
	w.Channels.OnOpenShareCard = func(_ *state.App, text, sourceLabel, authorLabel, timestamp string) {
		w.ShareStudio.Open(sharecard.ShareCardConfig{
			Text:        text,
			SourceLabel: sourceLabel,
			AuthorLabel: authorLabel,
			Timestamp:   timestamp,
		})
	}
	w.Channels.OnOpenImageShare = func(_ *state.App, raw []byte, alt, source, model string) {
		w.ShareStudio.OpenImage(raw, alt, source, model)
	}
	w.Channels.HasConfiguredProvider = hasProvider
	w.Channels.RenderNoProviderBanner = renderNoProvider
	w.Channels.OnUpdateConnectorOutbox = func(s *state.App, cfg protocol.ConnectorOutboxSettings) {
		_ = w.Settings.UpdateConnectorOutboxSettings(s, cfg)
	}

	w.Projects.OnSelectSession = func(sessionID string) {
		w.Sessions.SetSelectedSession(sessionID)
	}
	w.Projects.OnOpenMarkdownLink = openMarkdownLink
	w.Projects.OnOpenImageLightbox = func(_ *state.App, filePath, title string) {
		w.Lightbox.Open(filePath, title)
	}
	w.Projects.OnOpenShareCard = func(_ *state.App, req pagesprojects.ShareCardRequest) {
		cfg := sharecard.ShareCardConfig{
			Text:          req.Text,
			SourceLabel:   req.SourceLabel,
			AuthorLabel:   req.AuthorLabel,
			ModelLabel:    req.ModelLabel,
			Timestamp:     req.Timestamp,
			ImageRaw:      req.ImageRaw,
			ImageName:     req.ImageName,
			CustomCaption: req.CustomCaption,
		}
		if req.UseCameraStyle {
			cfg.Style = sharecard.ShareCardStyleCamera
		}
		w.ShareStudio.Open(sharecard.InferShareCardContext(cfg, "", "", ""))
	}
	w.Projects.HasConfiguredProvider = hasProvider
	w.Projects.RenderNoProviderBanner = renderNoProvider

	return w
}

// Bind wires this Workbench into a Shell's native ui.Router, split pane, and desktop hooks.
func (w *Workbench) Bind(s *Shell) {
	if s == nil {
		return
	}
	s.InboxUnread = func() int {
		if s.Bridge == nil || s.Bridge.Inbox() == nil {
			return 0
		}
		count := 0
		archived := w.Inbox.ArchivedSnapshot()
		for _, item := range s.Bridge.Inbox().Items {
			if !archived[item.Id] && !w.Inbox.IsItemRead(item.Id) {
				count++
			}
		}
		return count
	}
	hooks := sharecard.HostHooks{
		Layers: func() *design.LayerStack {
			if s.Env != nil {
				return s.Env.Layers
			}
			return nil
		},
		Locale: func() string {
			return string(s.Locale)
		},
		HasLiveWindow: func() bool {
			return platform.IsAppRunning() && s.Host != nil && s.Host.MainWindow() != nil
		},
		PostUI: func(fn func()) {
			if s.Host != nil {
				s.Host.Update(fn)
				return
			}
			fn()
		},
		Bump: func() {
			if platform.IsAppRunning() && s.Host != nil {
				s.WakeFromBackground()
				return
			}
			s.Bump()
		},
		WriteClipboardText: func(text string) error {
			platform.ClipboardWrite(text)
			return nil
		},
		WriteClipboardPNG: platform.ClipboardWriteImage,
		SaveFileAsync: func(title, defaultName string, onPicked func(string)) bool {
			if !platform.IsAppRunning() {
				return false
			}
			outPath, err := platform.SaveFileDialog(title, defaultName)
			if err != nil {
				s.NotifyError(title, err)
				return true
			}
			if onPicked != nil {
				onPicked(outPath)
			}
			return true
		},
		PickImageFile: func(title string) (string, error) {
			paths, err := platform.PickFiles(title, false)
			if err != nil || len(paths) == 0 {
				return "", err
			}
			return paths[0], nil
		},
		OpenPath:   platform.OpenExternalURL,
		RevealPath: platform.RevealInFileManager,
		NotifyInfo: s.NotifyInfo,
		NotifyError: func(title, body string) {
			s.NotifyError(title, errors.New(body))
		},
		NotifyUndo: s.NotifyUndo,
	}
	w.ShareStudio.SetHooks(hooks)
	w.Lightbox.SetHooks(hooks)

	w.Projects.BindShellWidths(s.SidebarWidthSig, s.RightPaneWidthSig)
	s.ReactiveMainView = true
	s.RenderRouter = func(r *myui.Route) { w.RenderRouterPage(s, r) }
	s.OnRouterLocation = func(loc string) { w.applyRouterLocation(s, loc) }
	s.RenderSplitPane = func(sh *Shell) { w.RenderSplitPane(sh) }
	s.ExtraOverlay = func(p design.Palette) {
		w.Channels.RenderQuickSwitcher(s.App, p, nil, nil)
		w.ShareStudio.RenderModal(p)
		w.Lightbox.RenderModal(p)
	}
	w.bindTargets(s)
	s.OnOpenQuickSwitcher = func() { w.Channels.OpenQuickSwitcher(s.App, true) }
	s.OnRouteFocusRestore = func(route RouteID, _ string) {
		if route == RouteProjects {
			w.Projects.FocusComposer()
		}
	}
	s.OnNewNote = func() { w.Notes.NewDocument(s.App) }
	s.OnNewChat = func() {
		w.Projects.OpenNewSession(s.App)
	}
	s.OnCreateShareCard = func() {
		text, source, model := w.Projects.ActiveShareContext(w.Sessions.SelectedSession())
		if source == "" {
			source = "VibeValley"
		}
		w.ShareStudio.Open(sharecard.ShareCardConfig{
			Text:        text,
			SourceLabel: source,
			ModelLabel:  model,
			Style:       sharecard.ShareCardStylePaper,
		})
	}
	s.OnClearOutbox = func() { w.Settings.RequestClearOutbox(s.App, "all") }
	s.OnCompactContext = func() {
		if w.Projects.CompactActiveSession(s.App) {
			return
		}
		if s.LocaleCode() == "en" {
			s.NotifyInfo("Compact Context", "Open an active session first")
		} else {
			s.NotifyInfo("压缩上下文", "请先打开一个活跃会话")
		}
	}
	s.OnOpenTerminal = func(cwd string) {
		w.Sessions.OpenTerminal(s.App, cwd)
	}
	s.OnOpenFile = func(path string, _ int) {
		openPathInSplitViewer(w, s, path)
	}
	s.OnOpenIslandTarget = func(target island.IslandClickTarget) {
		w.openIslandTarget(s, target)
	}
}

// applyRouterLocation applies URL path parameters and query parameters to target pages
// whenever navigation occurs via Navigate, NavigateFrom, Router.Push, or Back/Forward.
func (w *Workbench) applyRouterLocation(s *Shell, loc string) {
	if w == nil || s == nil || strings.TrimSpace(loc) == "" {
		return
	}
	w.mu.Lock()
	if w.lastAppliedLoc == loc {
		w.mu.Unlock()
		return
	}
	w.lastAppliedLoc = loc
	w.mu.Unlock()

	u, err := url.Parse(loc)
	if err != nil {
		return
	}
	route, sub, _ := state.ParseRoutePath(u.Path)
	q := u.Query()
	subID := strings.TrimPrefix(strings.TrimSpace(sub), "/")

	switch route {
	case RouteDashboard:
		if subID == "runs" || subID == "retro" || subID == "overview" {
			w.Dashboard.SetTab(subID)
		}
	case RouteBoard:
		if repo := strings.TrimSpace(q.Get("repo")); repo != "" {
			w.Board.SetRepoFilter(repo)
		}
		if scope := strings.TrimSpace(q.Get("scope")); scope != "" {
			w.Board.SetScope(scope)
		}
		if newStatus := strings.TrimSpace(q.Get("new")); newStatus != "" {
			w.Board.TriggerNewIssueInLane(s.App, protocol.IssueStatus(newStatus))
		}
		if subID != "" && string(w.Board.SelectedIssue()) != subID {
			_ = w.Board.LocateIssue(s.App, protocol.IssueId(subID))
		}
	case RouteChannels:
		if subID != "" && w.Channels.SelectedChannel() != subID {
			w.Channels.LocateChannel(s.App, subID)
		}
	case RouteSessions:
		if subID != "" && w.Sessions.SelectedSession() != subID {
			w.Sessions.SetSelectedSession(subID)
		}
	case RouteNotes:
		if subID != "" && w.Notes.SelectedNoteID.Peek() != subID {
			_ = w.Notes.LocateNote(s.App, subID)
		}
	case RouteProjects:
		if runtimeID := strings.TrimSpace(q.Get("runtime")); runtimeID != "" {
			w.Projects.OpenRuntimeChat(s.App, runtimeID)
			return
		}
		if sid := strings.TrimSpace(q.Get("session")); sid != "" {
			if !w.Projects.FocusExistingSession(s.App, sid) {
				s.OpenTarget(RouteSessions, sid)
			}
			return
		}
		if draft := q.Get("draft"); draft != "" {
			w.Projects.PreviewDraft(s.App, draft, strings.TrimSpace(q.Get("repo")))
			return
		}
		if repo := strings.TrimSpace(q.Get("repo")); repo != "" {
			_ = w.Projects.LocateRepo(s.App, repo)
		}
	}
}

var zeroHeightRouteOutlet = style.Of(
	style.Grow(0),
	style.Width(0),
	style.Height(0),
	style.Overflow(style.Clip),
)

// RenderRouterPage mounts the active route inside myui.Router with 10-page LRU keep-alive
// and shared nested layouts so sub-route transitions never remount outer page chrome.
func (w *Workbench) RenderRouterPage(s *Shell, r *myui.Route) {
	mountOutlet := func() {
		r.View(func(*myui.Route) {}).Style(zeroHeightRouteOutlet)
	}
	switch {
	case r.Match("/projects/{rest...}"):
		r.Title(locales.WebBasePlaceWorkspaceName)
		w.Projects.Render(s.App)
		mountOutlet()
	case r.Match("/channels/{channelId...}"):
		r.Title(locales.WebBasePlaceChatLabel)
		w.Channels.Render(s.App)
		mountOutlet()
	case r.Match("/notes/{noteId...}"):
		r.Title(locales.WebBasePlaceContentLabel)
		if w.NotesOverride != nil {
			w.NotesOverride(w, s)
		} else {
			w.Notes.Render(s.App)
		}
		mountOutlet()
	case r.Match("/board/{issueId...}"):
		r.Title(locales.WebBasePlaceIssuesLabel)
		w.Board.Render(s.App)
		mountOutlet()
	case r.Match("/dashboard/{rest...}"):
		r.Title(locales.WebBasePlaceDashboardLabel)
		w.Dashboard.Render(s.App)
		mountOutlet()
	case r.Match("/sessions/{sessionId...}"):
		r.Title(locales.WebBasePlaceRunsLabel)
		w.Sessions.Render(s.App)
		mountOutlet()
	case r.Match("/inbox/{rest...}"):
		r.Title(locales.InboxInbox)
		w.Inbox.Render(s.App)
		mountOutlet()
	case r.Match("/media/{rest...}"):
		r.Title(locales.WebBasePlaceMediaLabel)
		if w.MediaOverride != nil {
			w.MediaOverride(w, s)
		} else {
			w.Media.Render(s.App)
		}
		mountOutlet()
	case r.Match("/farm/{rest...}"):
		r.Title(locales.WebBasePlaceFarmLabel)
		w.Farm.Render(s.App)
		mountOutlet()
	case r.Match("/runtimes/{rest...}"):
		r.Title(locales.RuntimesRuntimes)
		w.Runtimes.Render(s.App)
		mountOutlet()
	case r.Match("/agents/{rest...}"):
		r.Title(locales.WebBasePlaceTeamLabel)
		w.Agents.Render(s.App)
		mountOutlet()
	case r.Match("/story/{rest...}"):
		r.Title("Story")
		w.Story.Render(s.App)
		mountOutlet()
	case r.Match("/settings/{section...}"):
		r.Title(locales.WebBasePlaceSettingsLabel)
		w.Settings.Render(s.App)
		mountOutlet()
	case r.Match("/dev/{rest...}"):
		r.Title(locales.DevtoolsDevtoolsInspector)
		w.Dev.Render(s.App)
		mountOutlet()
	default:
		r.Title(locales.WebBasePlaceIssuesLabel)
		w.Board.Render(s.App)
	}
}

func (w *Workbench) openIslandTarget(s *Shell, target island.IslandClickTarget) {
	if w == nil || s == nil {
		return
	}
	switch target.Kind {
	case island.IslandTargetInbox:
		s.Navigate(string(RouteInbox))
	case island.IslandTargetWorkspaceSession:
		if !w.Projects.FocusWorkspaceSession(s.App, target.SessionID, target.Repo, target.Cwd, target.Runtime) {
			if target.SessionID != "" {
				s.OpenTarget(RouteSessions, target.SessionID)
			} else {
				s.Navigate(string(RouteProjects))
			}
		}
	case island.IslandTargetChannel:
		if target.ChannelID != "" {
			s.OpenTarget(RouteChannels, target.ChannelID)
		} else {
			s.Navigate(string(RouteChannels))
		}
	case island.IslandTargetOrchestrator:
		agentID := strings.TrimSpace(target.AgentID)
		if agentID == "" {
			agentID = "orchestrator"
		}
		directCh := ""
		if s.Bridge != nil {
			if collab := s.Bridge.Collab(); collab != nil && collab.Chat != nil {
				for _, ch := range collab.Chat.Channels {
					peerMatch := ch.Peer != nil && (*ch.Peer == agentID || *ch.Peer == "agent:"+agentID)
					orchMatch := ch.Orchestrator != nil && *ch.Orchestrator == agentID
					idMatch := strings.HasSuffix(ch.Id, ":"+agentID) || ch.Id == "direct:"+agentID
					if ch.Type == protocol.ChannelTypeDirect && (peerMatch || orchMatch || idMatch) {
						directCh = ch.Id
						break
					}
				}
			}
		}
		if directCh != "" {
			s.OpenTarget(RouteChannels, directCh)
		} else {
			w.Channels.OpenDirectChannel(s.App, agentID)
		}
	case island.IslandTargetSessionRun:
		if !w.Projects.FocusExistingSession(s.App, target.SessionID) {
			s.OpenTarget(RouteSessions, target.SessionID)
		}
	default:
		if target.IssueID != "" {
			s.OpenTarget(RouteBoard, target.IssueID)
		} else {
			s.Navigate(string(RouteBoard))
		}
	}
	s.Bump()
}

// Close closes all live PTY sessions, releases transient pixel buffers, and cancels all
// background TaskGroups owned by the Workbench.
func (w *Workbench) Close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	sessionsPg := w.Sessions
	projectsPg := w.Projects
	notesPg := w.Notes
	boardPg := w.Board
	channelsPg := w.Channels
	settingsPg := w.Settings
	farmPg := w.Farm
	shareStudio := w.ShareStudio
	lightbox := w.Lightbox
	w.mu.Unlock()

	if shareStudio != nil {
		shareStudio.Close()
	}
	if lightbox != nil {
		lightbox.Close()
	}
	if sessionsPg != nil {
		sessionsPg.Close()
	}
	if projectsPg != nil {
		projectsPg.Close()
	}
	if notesPg != nil {
		notesPg.Close()
	}
	if boardPg != nil {
		boardPg.Close()
	}
	if channelsPg != nil {
		channelsPg.Close()
	}
	if settingsPg != nil {
		settingsPg.Close()
	}
	if farmPg != nil {
		farmPg.Close()
	}
}

// ActiveTerminalGrid returns the live PTY grid dimensions and text for the workbench's active
// `/projects` companion terminal (for VDP `shell.getTerminalGrid` inspection).
func (w *Workbench) ActiveTerminalGrid() (cols, rows int, text string, ok bool) {
	if w == nil || w.Projects == nil {
		return 0, 0, "", false
	}
	return w.Projects.ActiveTerminalGrid()
}

// SendActiveTerminalInput writes raw bytes to the workbench's active `/projects` companion PTY
// (for VDP `shell.sendTerminalInput` automation).
func (w *Workbench) SendActiveTerminalInput(data []byte) error {
	if w == nil || len(data) == 0 {
		return nil
	}
	if w.Projects == nil {
		return os.ErrNotExist
	}
	return w.Projects.SendActiveTerminalInput(data)
}

// RenderRoute dispatches the active RouteID directly (used by legacy/direct route render helpers).
func (w *Workbench) RenderRoute(s *Shell) {
	switch s.Route {
	case RouteProjects:
		w.Projects.Render(s.App)
	case RouteChannels:
		w.Channels.Render(s.App)
	case RouteNotes:
		if w.NotesOverride != nil {
			w.NotesOverride(w, s)
			return
		}
		w.Notes.Render(s.App)
	case RouteBoard:
		w.Board.Render(s.App)
	case RouteDashboard:
		w.Dashboard.Render(s.App)
	case RouteSessions:
		w.Sessions.Render(s.App)
	case RouteInbox:
		w.Inbox.Render(s.App)
	case RouteMedia:
		if w.MediaOverride != nil {
			w.MediaOverride(w, s)
			return
		}
		w.Media.Render(s.App)
	case RouteFarm:
		w.Farm.Render(s.App)
	case RouteRuntimes:
		w.Runtimes.Render(s.App)
	case RouteAgents:
		w.Agents.Render(s.App)
	case RouteStory:
		w.Story.Render(s.App)
	case RouteSettings:
		w.Settings.Render(s.App)
	case RouteDev:
		w.Dev.Render(s.App)
	default:
		w.Board.Render(s.App)
	}
}

// RenderSplitPane renders the right-hand split pane (GPU Terminal or File/Diff Viewer).
func (w *Workbench) RenderSplitPane(s *Shell) {
	w.Sessions.RenderSplitPane(s.App)
}

// OpenNotesLibrary opens the Notes library view.
func (w *Workbench) OpenNotesLibrary(s *Shell) {
	w.Notes.OpenLibrary(s.App)
}

// OpenNotesMediaRecord opens the Notes media record view.
func (w *Workbench) OpenNotesMediaRecord(s *Shell) {
	w.Notes.OpenMediaRecord(s.App)
}

// SendChannelMessage forwards a channel message send to the Channels page.
func (w *Workbench) SendChannelMessage(s *Shell, channelID, text, noteCardID string) {
	w.Channels.SendChannelMessage(s.App, channelID, text, noteCardID)
}

// OpenQuickSwitcher opens the Channels quick switcher.
func (w *Workbench) OpenQuickSwitcher(s *Shell, open bool) {
	w.Channels.OpenQuickSwitcher(s.App, open)
}

func (w *Workbench) handleDesktopMarkdownLink(s *state.App, rawURL string) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return
	}
	if parsed, ok := rich.ParseMarkdownLocalFileURL(trimmed); ok {
		if parsed.Kind == rich.FilePreviewImage {
			w.Lightbox.Open(parsed.Path, parsed.FileName())
			return
		}
		if info, err := os.Stat(parsed.Path); err == nil && info.IsDir() {
			_ = platform.RevealInFileManager(parsed.Path)
			return
		}
		switch parsed.Kind {
		case rich.FilePreviewDocument, rich.FilePreviewAudio, rich.FilePreviewVideo, rich.FilePreviewOther:
			_ = platform.RevealInFileManager(parsed.Path)
			return
		}
		line := 0
		if parsed.LineStart != nil && *parsed.LineStart > 0 {
			line = int(*parsed.LineStart)
		}
		if s != nil && s.OnOpenFile != nil {
			s.OnOpenFile(parsed.Path, line)
			return
		}
		_ = platform.RevealInFileManager(parsed.Path)
		return
	}

	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "mailto:") {
		if c := myui.Current(); c != nil {
			c.OpenURL(trimmed)
			return
		}
		_ = platform.OpenExternalURL(trimmed)
	}
}

func openPathInSplitViewer(w *Workbench, s *Shell, path string) {
	var loaded string
	var loadedOK bool
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			if len(data) > 64*1024 {
				loaded = string(data[:64*1024]) + "\n// ... truncated at 64 KiB ..."
			} else {
				loaded = string(data)
			}
			loadedOK = true
		}
	}
	w.Sessions.OpenFileInViewer(s.App, path, loaded, loadedOK)
}
