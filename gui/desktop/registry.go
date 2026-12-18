// Package views is Layer 4 of VibeValley's native desktop client (platform <- bridge <- shell <- views).
// It assembles extracted page packages under gui/pages/* into a unified Workbench wired to shell.Shell.
package desktop

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/components/sharecard"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/island"
	"vibevalley.dev/vibevalley/gui/host/platform"
	pagesagents "vibevalley.dev/vibevalley/gui/pages/agents"
	pagesboard "vibevalley.dev/vibevalley/gui/pages/board"
	pageschannels "vibevalley.dev/vibevalley/gui/pages/channels"
	pagesdashboard "vibevalley.dev/vibevalley/gui/pages/dashboard"
	pagesdevtools "vibevalley.dev/vibevalley/gui/pages/devtools"
	pagesfarm "vibevalley.dev/vibevalley/gui/pages/farm"
	pagesinbox "vibevalley.dev/vibevalley/gui/pages/inbox"
	pagesmedia "vibevalley.dev/vibevalley/gui/pages/media"
	pagesnotes "vibevalley.dev/vibevalley/gui/pages/notes"
	pagesprojects "vibevalley.dev/vibevalley/gui/pages/projects"
	pagesruntimes "vibevalley.dev/vibevalley/gui/pages/runtimes"
	pagessessions "vibevalley.dev/vibevalley/gui/pages/sessions"
	pagessettings "vibevalley.dev/vibevalley/gui/pages/settings"
	pagesstory "vibevalley.dev/vibevalley/gui/pages/story"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// RouteRenderer renders a full workbench route inside the Shell's main content pane.
type RouteRenderer func(w *Workbench, s *shell.Shell)

// Type aliases preserving public symbols moved into gui/pages/*.
type DragPhase = pagesboard.DragPhase

const (
	DragIdle       = pagesboard.DragIdle
	DragDragging   = pagesboard.DragDragging
	DragDropTarget = pagesboard.DragDropTarget
)

type BoardDragState = pagesboard.BoardDragState
type LocalChatMessage = pageschannels.LocalChatMessage

// SpawnProjectTerminal spawns a real interactive OS shell PTY via shell.SpawnTerminal.
func SpawnProjectTerminal(cwd string, pal design.TerminalPalette, onWake func()) (*shell.PTYHandle, error) {
	return shell.SpawnTerminal(cwd, pal, onWake)
}

// Workbench assembles standalone page instances and cross-page callbacks without mutating server truth.
type Workbench struct {
	mu sync.RWMutex

	// Extracted standalone pages
	Farm      *pagesfarm.Page
	DevTools  *pagesdevtools.Page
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

	rpcTasks *kitcore.TaskGroup
}

// RunServerAction executes a Bridge.Call on the Workbench's TaskGroup with an explicit timeout
// when running as a native app, and delivers the result back on the UI thread via s.Host.Update.
func (w *Workbench) RunServerAction(
	s *shell.Shell,
	name string,
	timeout time.Duration,
	op string,
	req any,
	onDone func(bridge.CallReply, error),
) {
	if s == nil || s.Bridge == nil {
		return
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if !platform.IsAppRunning() || s.Host == nil || s.Host.MainWindow() == nil {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		reply, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			onDone(reply, err)
		}
		return
	}
	w.mu.Lock()
	if w.rpcTasks == nil {
		w.rpcTasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := w.rpcTasks
	w.mu.Unlock()

	tg.Go("rpc-"+name, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, timeout)
		reply, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			s.Host.Update(func() {
				onDone(reply, err)
			})
		}
	})
}

// NewWorkbench initializes a Workbench with defaults matching VibeValley's native desktop shell.
func NewWorkbench() *Workbench {
	w := &Workbench{
		Farm:        pagesfarm.New(),
		DevTools:    pagesdevtools.New(),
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

	openMarkdownLink := func(s *shell.Shell, url string) {
		w.handleDesktopMarkdownLink(s, url)
	}
	selectIssue := func(issueID protocol.IssueId) {
		w.Board.SetSelectedIssue(issueID)
	}
	selectSession := func(sessionID string) {
		w.Sessions.SetSelectedSession(sessionID)
	}
	hasProvider := func(s *shell.Shell) bool {
		return w.Settings.HasConfiguredAIProvider(s)
	}
	renderNoProvider := func(s *shell.Shell, p design.Palette) {
		w.Settings.RenderNoProviderOnboardingBanner(s, p)
	}

	w.Sessions.OnOpenMarkdownLink = openMarkdownLink
	w.Runtimes.OnStartChat = w.Projects.OpenRuntimeChat
	w.Runtimes.HasConfiguredProvider = hasProvider
	w.Runtimes.OnOpenDashboardTab = func(tab string) {
		w.Dashboard.SetTab(tab)
	}
	w.Agents.OnOpenChat = w.Channels.OpenDirectChannel
	w.Agents.OnSelectIssue = selectIssue

	w.Dashboard.OnOpenChat = w.Channels.OpenDirectChannel
	w.Dashboard.OnFilterBoardRepo = func(repo string) {
		w.Board.SetRepoFilter(repo)
	}
	w.Dashboard.OnSetBoardScope = func(scope string) {
		w.Board.SetScope(scope)
	}
	w.Dashboard.OnNewIssue = func(s *shell.Shell, status protocol.IssueStatus) {
		w.Board.TriggerNewIssueInLane(s, status)
	}
	w.Dashboard.ArchivedInbox = func() map[string]bool {
		return w.Inbox.ArchivedSnapshot()
	}

	w.Board.OnOpenMarkdownLink = openMarkdownLink
	w.Board.OnOpenProject = w.Projects.OpenLocalProject
	w.Board.OnOpenSession = func(s *shell.Shell, sessionID string) {
		sid := strings.TrimSpace(sessionID)
		if sid == "" {
			return
		}
		if w.Projects.FocusExistingSession(s, sid) {
			return
		}
		s.OpenTarget(shell.RouteSessions, sid)
	}
	w.Board.OnStartIssueInProjects = func(s *shell.Shell, iss protocol.Issue) {
		if sid := w.Board.ActiveSessionIDForIssue(s, iss.Id); sid != "" {
			if w.Projects.FocusExistingSession(s, sid) {
				return
			}
		}
		var repo string
		if iss.Repo != nil {
			repo = *iss.Repo
		}
		w.Projects.PreviewDraft(s, pagesboard.BuildStartInProjectsPrompt(s, iss), repo)
	}

	w.Notes.OnOpenMarkdownLink = openMarkdownLink
	w.Notes.OnOpenImageLightbox = func(_ *shell.Shell, filePath, title string) {
		w.Lightbox.Open(filePath, title)
	}
	w.Media.OnOpenImageLightbox = func(_ *shell.Shell, filePath, title string) {
		w.Lightbox.Open(filePath, title)
	}
	w.Notes.OnOpenShareCard = func(_ *shell.Shell, title, text string) {
		w.ShareStudio.Open(sharecard.ShareCardConfig{
			Text:        text,
			SourceLabel: strings.TrimSpace(title),
			AuthorLabel: "Notes",
			Timestamp:   time.Now().Format("2006.01.02 15:04"),
		})
	}
	w.Notes.OnDispatchToProjectAgent = func(s *shell.Shell, prompt string) {
		w.Projects.PreviewDraft(s, prompt, "")
	}

	w.Channels.OnOpenMarkdownLink = openMarkdownLink
	w.Channels.OnContinueSession = func(s *shell.Shell, id string) bool {
		return w.Projects.FocusWorkspaceSession(s, id, "", "", "")
	}
	w.Channels.OnOpenShareCard = func(_ *shell.Shell, text, sourceLabel, authorLabel, timestamp string) {
		w.ShareStudio.Open(sharecard.ShareCardConfig{
			Text:        text,
			SourceLabel: sourceLabel,
			AuthorLabel: authorLabel,
			Timestamp:   timestamp,
		})
	}
	w.Channels.OnOpenImageShare = func(_ *shell.Shell, raw []byte, alt, source, model string) {
		w.ShareStudio.OpenImage(raw, alt, source, model)
	}
	w.Channels.OnOpenProjectPrompt = w.Projects.PreviewDraft
	w.Channels.HasConfiguredProvider = hasProvider
	w.Channels.RenderNoProviderBanner = renderNoProvider
	w.Channels.OnUpdateConnectorOutbox = func(s *shell.Shell, cfg protocol.ConnectorOutboxSettings) {
		_ = w.Settings.UpdateConnectorOutboxSettings(s, cfg)
	}

	w.Projects.OnSelectSession = selectSession
	w.Projects.OnOpenMarkdownLink = openMarkdownLink
	w.Projects.OnOpenImageLightbox = func(_ *shell.Shell, filePath, title string) {
		w.Lightbox.Open(filePath, title)
	}
	w.Projects.OnOpenShareCard = func(_ *shell.Shell, req pagesprojects.ShareCardRequest) {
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

// Bind wires this Workbench into a Shell's main view and split-pane hooks.
func (w *Workbench) Bind(s *shell.Shell) {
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
		MarkDirty: func() {
			if platform.IsAppRunning() && s.Host != nil {
				s.WakeFromBackground()
				return
			}
			s.MarkDirty()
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
	s.RenderMainView = func(sh *shell.Shell) { w.RenderRoute(sh) }
	s.RenderSplitPane = func(sh *shell.Shell) { w.RenderSplitPane(sh) }
	s.ExtraOverlay = func(p design.Palette) {
		w.Channels.RenderQuickSwitcher(s, p, nil, nil)
		w.ShareStudio.RenderModal(p)
		w.Lightbox.RenderModal(p)
	}
	w.bindTargets(s)
	s.OnOpenQuickSwitcher = func() { w.Channels.OpenQuickSwitcher(s, true) }
	s.OnRouteFocusRestore = func(route shell.RouteID, _ string) {
		if route == shell.RouteProjects {
			w.Projects.FocusComposer()
		}
	}
	s.OnNewNote = func() { w.Notes.NewDocument(s) }
	s.OnNewChat = func() {
		w.Projects.OpenNewSession(s)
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
	s.OnClearOutbox = func() { w.Settings.RequestClearOutbox(s, "all") }
	s.OnCompactContext = func() {
		if w.Projects.CompactActiveSession(s) {
			return
		}
		if s.LocaleCode() == "en" {
			s.NotifyInfo("Compact Context", "Open an active session first")
		} else {
			s.NotifyInfo("压缩上下文", "请先打开一个活跃会话")
		}
	}
	s.OnOpenTerminal = func(cwd string) {
		w.Sessions.OpenTerminal(s, cwd)
	}
	s.OnOpenFile = func(path string, _ int) {
		openPathInSplitViewer(w, s, path)
	}
	s.OnOpenIslandTarget = func(target island.IslandClickTarget) {
		w.openIslandTarget(s, target)
	}
}

func (w *Workbench) openIslandTarget(s *shell.Shell, target island.IslandClickTarget) {
	if w == nil || s == nil {
		return
	}
	switch target.Kind {
	case island.IslandTargetInbox:
		s.Navigate(string(shell.RouteInbox))
	case island.IslandTargetWorkspaceSession:
		if !w.Projects.FocusWorkspaceSession(s, target.SessionID, target.Repo, target.Cwd, target.Runtime) {
			if target.SessionID != "" {
				s.OpenTarget(shell.RouteSessions, target.SessionID)
			} else {
				s.Navigate(string(shell.RouteProjects))
			}
		}
	case island.IslandTargetChannel:
		if target.ChannelID != "" {
			s.OpenTarget(shell.RouteChannels, target.ChannelID)
		} else {
			s.Navigate(string(shell.RouteChannels))
		}
	case island.IslandTargetOrchestrator:
		agentID := strings.TrimSpace(target.AgentID)
		directCh := ""
		if s.Bridge != nil {
			if collab := s.Bridge.Collab(); collab != nil && collab.Chat != nil {
				for _, ch := range collab.Chat.Channels {
					if agentID == "" {
						if ch.Default {
							directCh = ch.Id
							break
						}
						continue
					}
					peerMatch := ch.Peer != nil && (*ch.Peer == agentID || *ch.Peer == "agent:"+agentID)
					idMatch := strings.HasSuffix(ch.Id, ":"+agentID) || strings.HasSuffix(ch.Id, "__a_"+agentID) || ch.Id == "dm_"+agentID || ch.Id == "direct:"+agentID
					if ch.Type == protocol.ChannelTypeDirect && (peerMatch || idMatch) {
						directCh = ch.Id
						break
					}
				}
			}
		}
		if directCh != "" {
			s.OpenTarget(shell.RouteChannels, directCh)
		} else if agentID != "" && !strings.EqualFold(agentID, "orchestrator") {
			w.Channels.OpenDirectChannel(s, agentID)
		} else {
			s.Navigate(string(shell.RouteChannels))
		}
	case island.IslandTargetSessionRun:
		if !w.Projects.FocusExistingSession(s, target.SessionID) {
			s.OpenTarget(shell.RouteSessions, target.SessionID)
		}
	default:
		if target.IssueID != "" {
			s.OpenTarget(shell.RouteBoard, target.IssueID)
		} else {
			s.Navigate(string(shell.RouteBoard))
		}
	}
	s.MarkDirty()
}

// Close closes all live PTY sessions, releases transient pixel buffers, and cancels all
// background TaskGroups owned by the Workbench (VV-029).
func (w *Workbench) Close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	rpcTG := w.rpcTasks
	w.rpcTasks = nil
	sessionsPg := w.Sessions
	projectsPg := w.Projects
	notesPg := w.Notes
	boardPg := w.Board
	channelsPg := w.Channels
	settingsPg := w.Settings
	farmPg := w.Farm
	mediaPg := w.Media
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
	if rpcTG != nil {
		_ = rpcTG.Shutdown(time.Second)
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
	if mediaPg != nil {
		mediaPg.Close()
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

// RenderRoute dispatches the active shell.RouteID to its pure-Go mygo/ui view.
func (w *Workbench) RenderRoute(s *shell.Shell) {
	switch s.Route {
	case shell.RouteProjects:
		w.Projects.Render(s)
	case shell.RouteChannels:
		w.Channels.Render(s)
	case shell.RouteNotes:
		if w.NotesOverride != nil {
			w.NotesOverride(w, s)
			return
		}
		w.Notes.Render(s)
	case shell.RouteBoard:
		w.Board.Render(s)
	case shell.RouteDashboard:
		w.Dashboard.Render(s)
	case shell.RouteSessions:
		w.Sessions.Render(s)
	case shell.RouteInbox:
		w.Inbox.Render(s)
	case shell.RouteMedia:
		if w.MediaOverride != nil {
			w.MediaOverride(w, s)
			return
		}
		w.Media.Render(s)
	case shell.RouteFarm:
		w.Farm.Render(s)
	case shell.RouteRuntimes:
		w.Runtimes.Render(s)
	case shell.RouteAgents:
		w.Agents.Render(s)
	case shell.RouteStory:
		w.Story.Render(s)
	case shell.RouteSettings:
		w.Settings.Render(s)
	case shell.RouteDevTools:
		w.DevTools.Render(s)
	default:
		w.Board.Render(s)
	}
}

// RenderSplitPane renders the right-hand split pane (GPU Terminal or File/Diff Viewer).
func (w *Workbench) RenderSplitPane(s *shell.Shell) {
	w.Sessions.RenderSplitPane(s)
}

// OpenNotesLibrary opens the Notes library view.
func (w *Workbench) OpenNotesLibrary(s *shell.Shell) {
	w.Notes.OpenLibrary(s)
}

// OpenNotesMediaRecord opens the Notes media record view.
func (w *Workbench) OpenNotesMediaRecord(s *shell.Shell) {
	w.Notes.OpenMediaRecord(s)
}

// SendChannelMessage forwards a channel message send to the Channels page.
func (w *Workbench) SendChannelMessage(s *shell.Shell, channelID, text, noteCardID string) {
	w.Channels.SendChannelMessage(s, channelID, text, noteCardID)
}

// OpenQuickSwitcher opens the Channels quick switcher.
func (w *Workbench) OpenQuickSwitcher(s *shell.Shell, open bool) {
	w.Channels.OpenQuickSwitcher(s, open)
}

// handleDesktopMarkdownLink routes Markdown link clicks consistently across Chat, Channels,
// Plan Cards, and Sessions: image file links open in the in-app Paper Image Lightbox; code/text
// file links open in the project/split source viewer; directories & binary files reveal in Finder;
// and external http(s)/mailto links open in the system browser.
func (w *Workbench) handleDesktopMarkdownLink(s *shell.Shell, rawURL string) {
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

func openPathInSplitViewer(w *Workbench, s *shell.Shell, path string) {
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
	w.Sessions.OpenFileInViewer(s, path, loaded, loadedOK)
}
