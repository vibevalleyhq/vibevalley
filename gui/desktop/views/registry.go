// Package views is Layer 4 of VibeValley's native desktop client (platform <- bridge <- shell <- views).
// It assembles extracted page packages under gui/pages/* into a unified Workbench wired to shell.Shell.
package views

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"time"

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
	pagesvideo "vibevalley.dev/vibevalley/gui/pages/video"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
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
func SpawnProjectTerminal(cwd string, pal components.TerminalPalette, onWake func()) (*shell.PTYHandle, error) {
	return shell.SpawnTerminal(cwd, pal, onWake)
}

// Workbench assembles standalone page instances and cross-page callbacks without mutating server truth.
type Workbench struct {
	mu sync.RWMutex

	// Extracted standalone pages
	Farm      *pagesfarm.Page
	DevTools  *pagesdevtools.Page
	Media     *pagesmedia.Page
	Video     *pagesvideo.Page
	Runtimes  *pagesruntimes.Page
	Agents    *pagesagents.Page
	Inbox     *pagesinbox.Page
	Dashboard *pagesdashboard.Page
	Settings  *pagessettings.Page
	Sessions  *pagessessions.Page
	Board     *pagesboard.Page
	Notes     *pagesnotes.Page
	Channels  *pageschannels.Page
	Projects  *pagesprojects.Page

	// Optional per-instance overrides for Notes & Media routes.
	NotesOverride RouteRenderer
	MediaOverride RouteRenderer

	rpcTasks *kitcore.TaskGroup
}

// RunRPCAsync executes a Bridge.Call on the Workbench's TaskGroup with an explicit timeout
// when running as a native app, and delivers the result back on the UI thread via s.Host.Update.
func (w *Workbench) RunRPCAsync(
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
		Farm:      pagesfarm.New(),
		DevTools:  pagesdevtools.New(),
		Media:     pagesmedia.New(),
		Video:     pagesvideo.New(),
		Runtimes:  pagesruntimes.New(),
		Agents:    pagesagents.New(),
		Inbox:     pagesinbox.New(),
		Dashboard: pagesdashboard.New(),
		Settings:  pagessettings.New(),
		Sessions:  pagessessions.New(),
		Board:     pagesboard.New(),
		Notes:     pagesnotes.New(),
		Channels:  pageschannels.New(),
		Projects:  pagesprojects.New(),
	}

	openMarkdownLink := func(s *shell.Shell, url string) {
		handleDesktopMarkdownLink(s, url)
	}
	selectIssue := func(issueID protocol.IssueId) {
		w.Board.SetSelectedIssue(issueID)
	}
	selectChannel := func(channelID string) {
		w.Channels.SetSelectedChannel(channelID)
	}
	selectSession := func(sessionID string) {
		w.Sessions.SetSelectedSession(sessionID)
	}
	hasProvider := func(s *shell.Shell) bool {
		return w.Settings.HasConfiguredAIProvider(s)
	}
	renderNoProvider := func(s *shell.Shell, p components.Palette) {
		w.Settings.RenderNoProviderOnboardingBanner(s, p)
	}

	w.Sessions.OnOpenMarkdownLink = openMarkdownLink
	w.Farm.OnOpenIssue = selectIssue
	w.Runtimes.OnOpenDashboardTab = func(tab string) {
		w.Dashboard.SetTab(tab)
	}
	w.Agents.OnOpenChat = func(s *shell.Shell, agentID string) {
		w.Dashboard.OpenOrchestratorChat(s, agentID)
	}
	w.Agents.OnSelectChannel = selectChannel
	w.Agents.OnSelectIssue = selectIssue

	w.Inbox.OnSelectIssue = selectIssue
	w.Inbox.OnSelectChannel = selectChannel
	w.Inbox.OnSelectSession = selectSession
	w.Inbox.OnSendChannelMessage = func(s *shell.Shell, channelID, text, noteCardID string) {
		w.Channels.SendChannelMessage(s, channelID, text, noteCardID)
	}
	w.Inbox.OnCommentIssue = func(s *shell.Shell, issueID protocol.IssueId, text string) error {
		return w.Board.CommentOnBoardIssue(s, issueID, text)
	}

	w.Dashboard.OnSelectIssue = selectIssue
	w.Dashboard.OnSelectChannel = selectChannel
	w.Dashboard.OnSelectSession = selectSession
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
	w.Board.OnStartIssueInProjects = func(s *shell.Shell, iss protocol.Issue) {
		prompt := pagesboard.BuildStartInProjectsPrompt(s, iss)
		if sid := w.Projects.StartIssueSession(s, iss, prompt); sid != "" {
			w.Sessions.SetSelectedSession(sid)
		}
	}

	w.Notes.OnSelectIssue = selectIssue
	w.Notes.OnSelectSession = selectSession
	w.Notes.OnOpenMarkdownLink = openMarkdownLink
	w.Notes.OnOpenImageLightbox = func(s *shell.Shell, filePath, title string) {
		openImageLightbox(s, filePath, title)
	}
	w.Notes.OnOpenShareCard = func(s *shell.Shell, title, text string) {
		openShareCardStudio(s, ShareCardConfig{
			Text:        text,
			SourceLabel: strings.TrimSpace(title),
			AuthorLabel: "Notes",
			Timestamp:   time.Now().Format("2006.01.02 15:04"),
		})
	}
	w.Notes.OnDispatchToProjectAgent = func(s *shell.Shell, prompt string) {
		w.Projects.SetChatDraft(prompt)
	}

	w.Channels.OnSelectIssue = selectIssue
	w.Channels.OnSelectSession = selectSession
	w.Channels.OnOpenMarkdownLink = openMarkdownLink
	w.Channels.OnOpenShareCard = func(s *shell.Shell, text, sourceLabel, authorLabel, timestamp string) {
		openShareCardStudio(s, ShareCardConfig{
			Text:        text,
			SourceLabel: sourceLabel,
			AuthorLabel: authorLabel,
			Timestamp:   timestamp,
		})
	}
	w.Channels.OnOpenImageShare = func(s *shell.Shell, raw []byte, alt, source, model string) {
		openMarkdownImageShare(s, raw, alt, source, model)
	}
	w.Channels.OnSelectProjectRepo = func(repoName string) {
		w.Projects.SelectRepoByName(repoName)
	}
	w.Channels.OnOpenProjectPrompt = func(s *shell.Shell, prompt string) {
		w.Projects.SetChatDraft(prompt)
	}
	w.Channels.HasConfiguredProvider = hasProvider
	w.Channels.RenderNoProviderBanner = renderNoProvider
	w.Channels.OnClearConnectorOutbox = func(s *shell.Shell, connectorID string, keepLatest int64) {
		_, _ = w.Settings.ConnectorClearOutbox(s, connectorID, keepLatest)
	}
	w.Channels.OnUpdateConnectorOutbox = func(s *shell.Shell, cfg protocol.ConnectorOutboxSettings) {
		_ = w.Settings.UpdateConnectorOutboxSettings(s, cfg)
	}

	w.Projects.OnSelectSession = selectSession
	w.Projects.OnOpenMarkdownLink = openMarkdownLink
	w.Projects.OnOpenImageLightbox = func(s *shell.Shell, filePath, title string) {
		openImageLightbox(s, filePath, title)
	}
	w.Projects.OnOpenShareCard = func(s *shell.Shell, req pagesprojects.ShareCardRequest) {
		cfg := ShareCardConfig{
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
			cfg.Style = ShareCardStyleCamera
		}
		openShareCardStudio(s, InferShareCardContext(cfg, nil, ""))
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
	w.Projects.BindShellWidths(s.SidebarWidthSig, s.RightPaneWidthSig)
	s.ReactiveMainView = true
	s.RenderMainView = func(sh *shell.Shell) { w.RenderRoute(sh) }
	s.RenderSplitPane = func(sh *shell.Shell) { w.RenderSplitPane(sh) }
	s.ExtraOverlay = func(p components.Palette) {
		renderShareCardStudioModal(s, p)
		renderImageLightboxModal(s, p)
	}
	s.OnOpenQuickSwitcher = func() { w.Channels.OpenQuickSwitcher(s, true) }
	s.OnRouteFocusRestore = func(route shell.RouteID, _ string) {
		if route == shell.RouteProjects {
			w.Projects.FocusComposer()
		}
	}
	s.OnNewChat = func() {
		s.Navigate(string(shell.RouteProjects))
		w.Projects.OpenNewSession(s)
	}
	s.OnCreateShareCard = func() {
		text, source, model := w.Projects.ActiveShareContext(w.Sessions.SelectedSession())
		if source == "" {
			source = "VibeValley"
		}
		openShareCardStudio(s, ShareCardConfig{
			Text:        text,
			SourceLabel: source,
			ModelLabel:  model,
			Style:       ShareCardStylePaper,
		})
	}
	s.OnClearOutbox = func() { _, _ = w.Settings.ConnectorClearOutbox(s, "all", 0) }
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
				w.Sessions.SetSelectedSession(target.SessionID)
				s.Navigate(string(shell.RouteSessions) + "/" + target.SessionID)
			} else {
				s.Navigate(string(shell.RouteProjects))
			}
		}
	case island.IslandTargetChannel:
		if target.ChannelID != "" {
			w.Channels.SetSelectedChannel(target.ChannelID)
			s.Navigate(string(shell.RouteChannels) + "/" + target.ChannelID)
		} else {
			s.Navigate(string(shell.RouteChannels))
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
			w.Channels.SetSelectedChannel(directCh)
			s.Navigate(string(shell.RouteChannels) + "/" + directCh)
		} else if !platform.IsAppRunning() {
			w.Dashboard.OpenOrchestratorChat(s, agentID)
		} else {
			s.Navigate(string(shell.RouteChannels))
			w.RunRPCAsync(s, "island-open-orchestrator", 5*time.Second, "channel.direct.create", protocol.ChannelDirectCreateInput{Agent: agentID}, func(reply bridge.CallReply, err error) {
				if err != nil || len(reply.Payload) == 0 {
					return
				}
				var chID string
				if json.Unmarshal(reply.Payload, &chID) == nil && strings.TrimSpace(chID) != "" {
					w.Channels.SetSelectedChannel(strings.TrimSpace(chID))
					s.Navigate(string(shell.RouteChannels) + "/" + strings.TrimSpace(chID))
					s.Bump()
				}
			})
		}
	case island.IslandTargetSessionRun:
		if !w.Projects.FocusExistingSession(s, target.SessionID) {
			w.Sessions.SetSelectedSession(target.SessionID)
			s.Navigate(string(shell.RouteSessions) + "/" + target.SessionID)
		}
	default:
		if target.IssueID != "" {
			w.Board.SetSelectedIssue(protocol.IssueId(target.IssueID))
			s.Navigate(string(shell.RouteBoard) + "/" + target.IssueID)
		} else {
			s.Navigate(string(shell.RouteBoard))
		}
	}
	s.Bump()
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
	videoPg := w.Video
	boardPg := w.Board
	channelsPg := w.Channels
	agentsPg := w.Agents
	runtimesPg := w.Runtimes
	settingsPg := w.Settings
	farmPg := w.Farm
	dashPg := w.Dashboard
	w.mu.Unlock()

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
	if videoPg != nil {
		videoPg.Close()
	}
	if boardPg != nil {
		boardPg.Close()
	}
	if channelsPg != nil {
		channelsPg.Close()
	}
	if agentsPg != nil {
		agentsPg.Close()
	}
	if runtimesPg != nil {
		runtimesPg.Close()
	}
	if settingsPg != nil {
		settingsPg.Close()
	}
	if dashPg != nil {
		dashPg.Close()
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
	case shell.RouteVideo:
		w.Video.Render(s)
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
