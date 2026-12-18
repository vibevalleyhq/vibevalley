package shell

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/island"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// ScrollState returns a persistent ScrollState scoped to this Shell instance and key name,
// preserving scroll position across reactive updates without leaking global references.
func (s *Shell) ScrollState(name string) *myui.ScrollState {
	if s == nil {
		return myui.NewScrollState()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scrollStates == nil {
		s.scrollStates = make(map[string]*myui.ScrollState)
	}
	if st, ok := s.scrollStates[name]; ok && st != nil {
		return st
	}
	st := myui.NewScrollState()
	s.scrollStates[name] = st
	return st
}

// PersistentScroll mounts a ScrollContainer outside myui.Dynamic backed by a Shell-scoped ScrollState.
func (s *Shell) PersistentScroll(p design.Palette, name string, body func()) myui.Element {
	return design.PersistentScroll(p, s.ScrollState(name), body)
}

// TrackRev reads Shell's Rev and ChromeRev signals so a Dynamic block subscribes to shell refreshes.
func (s *Shell) TrackRev() {
	if s == nil {
		return
	}
	if s.Rev != nil {
		_ = s.Rev.Get()
	}
	if s.ChromeRev != nil {
		_ = s.ChromeRev.Get()
	}
}

// TrackSeqSig reads a slice sequence signal when non-nil so a Dynamic block subscribes to updates.
func TrackSeqSig(sig *myui.Signal[int64]) {
	if sig != nil {
		_ = sig.Get()
	}
}

// TrackLocal reads one or more page-local revision signals so a Dynamic or Memo scope subscribes
// without relying on coarse Shell.Rev invalidations.
func TrackLocal(sigs ...*myui.Signal[uint64]) {
	for _, sig := range sigs {
		if sig != nil {
			_ = sig.Get()
		}
	}
}

// BumpLocal increments only the supplied page-scoped domain revision signals on the UI thread
// and invalidates the host frame without bumping Shell.Rev or Shell.ChromeRev.
func (s *Shell) BumpLocal(sigs ...*myui.Signal[uint64]) {
	for _, sig := range sigs {
		if sig != nil {
			sig.Set(sig.Peek() + 1)
		}
	}
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

// TrackSlices reads Rev, ChromeRev, and the slice sequence signals selected by mask so a Dynamic block subscribes to updates.
func (s *Shell) TrackSlices(mask protocol.SliceMask) {
	if s == nil {
		return
	}
	s.TrackRev()
	if mask&protocol.SliceMaskBoard != 0 {
		TrackSeqSig(s.BoardSeq)
	}
	if mask&protocol.SliceMaskSessions != 0 {
		TrackSeqSig(s.SessionsSeq)
	}
	if mask&protocol.SliceMaskCollab != 0 {
		TrackSeqSig(s.CollabSeq)
	}
	if mask&protocol.SliceMaskInbox != 0 {
		TrackSeqSig(s.InboxSeq)
	}
	if mask&protocol.SliceMaskOps != 0 {
		TrackSeqSig(s.OpsSeq)
	}
	if mask&protocol.SliceMaskFarm != 0 {
		TrackSeqSig(s.FarmSeq)
	}
}

func (s *Shell) handleEscapeKey(ev myui.KeyEvent) bool {
	if ev.Mods == 0 && ev.Key == myui.KeyEscape && (s.Env.Layers.HandleEscape() || s.closeComputerDetails()) {
		s.BumpChrome()
		return true
	}
	return false
}

// UpdateOnMain runs fn on the UI main thread when running as a native app with an active window,
// or synchronously in headless mode.
func (s *Shell) UpdateOnMain(fn func()) {
	if fn == nil {
		return
	}
	if s != nil && platform.IsAppRunning() && s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(fn)
		return
	}
	fn()
}

// RunBackground runs work synchronously in headless test mode (!platform.IsAppRunning()) and on
// Shell's background TaskGroup in native app mode, waking Shell upon completion.
func (s *Shell) RunBackground(name string, work func(context.Context)) {
	if work == nil {
		return
	}
	if s == nil || !platform.IsAppRunning() {
		work(context.Background())
		return
	}
	s.ensureTasks().Go(name, func(ctx context.Context) {
		work(ctx)
		s.WakeFromBackground()
	})
}

func (s *Shell) ensureTasks() *kitcore.TaskGroup {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tasks == nil {
		s.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return s.tasks
}

// RunServerAction executes a Bridge.Call on Shell's TaskGroup with an explicit timeout when running
// as a native app, and delivers the result back on the UI thread via s.Host.Update.
// In headless test mode (!platform.IsAppRunning()), it runs synchronously for deterministic tests.
func (s *Shell) RunServerAction(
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
	s.ensureTasks().Go("rpc-"+name, func(parentCtx context.Context) {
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

// OpenIslandTarget dispatches island events to the UI thread. A stop bypasses navigation and focus.
func (s *Shell) OpenIslandTarget(issueID string) {
	if s == nil {
		return
	}
	id := strings.TrimSpace(issueID)
	if id == "" {
		return
	}
	s.UpdateOnMain(func() {
		s.openIslandTargetOnMain(id)
	})
}

func (s *Shell) openIslandTargetOnMain(id string) {
	if id == island.ComputerStop {
		s.requestComputerAction("trip")
		return
	}
	if s.Host != nil {
		s.Host.FocusMainWindow()
	}
	target := s.resolveIslandClickTarget(id)
	if target.Kind == island.IslandTargetComputerDetails {
		s.showComputerDetails(id == island.ComputerResume)
		return
	}
	if s.OnOpenIslandTarget != nil {
		s.OnOpenIslandTarget(target)
		return
	}
	switch target.Kind {
	case island.IslandTargetInbox:
		s.Navigate(string(RouteInbox))
	case island.IslandTargetWorkspaceSession:
		s.Navigate(string(RouteProjects) + "/" + target.SessionID)
	case island.IslandTargetChannel:
		s.Navigate(string(RouteChannels) + "/" + target.ChannelID)
	case island.IslandTargetOrchestrator:
		s.Navigate(string(RouteChannels))
	case island.IslandTargetSessionRun:
		s.Navigate(string(RouteSessions) + "/" + target.SessionID)
	default:
		s.Navigate(string(RouteBoard) + "/" + target.IssueID)
	}
	s.MarkDirty()
}

func (s *Shell) resolveIslandClickTarget(id string) island.IslandClickTarget {
	switch id {
	case island.ComputerDetails, island.ComputerResume:
		return island.IslandClickTarget{Kind: island.IslandTargetComputerDetails}
	case "inbox", "voice:active":
		return island.IslandClickTarget{Kind: island.IslandTargetInbox}
	}
	if s.Island != nil {
		if cached, ok := s.Island.ResolveTarget(id); ok {
			return cached
		}
	}
	if s.Bridge != nil {
		if sessions := s.Bridge.Sessions(); sessions != nil {
			for _, sess := range sessions.Sessions {
				if string(sess.Id) == id {
					return island.ClickTargetForSession(sess)
				}
			}
		}
		if board := s.Bridge.Board(); board != nil {
			for _, iss := range board.Issues {
				if string(iss.Id) == id || strconv.FormatInt(iss.Number, 10) == id || fmt.Sprintf("i%d", iss.Number) == id {
					return island.IslandClickTarget{Kind: island.IslandTargetIssue, IssueID: string(iss.Id)}
				}
			}
		}
	}
	if strings.HasPrefix(id, "sess") || strings.Contains(id, ":") {
		return island.IslandClickTarget{Kind: island.IslandTargetSessionRun, SessionID: id}
	}
	return island.IslandClickTarget{Kind: island.IslandTargetIssue, IssueID: id}
}

// SyncIsland projects the latest StateFeed slices and Voice state into the Dynamic Island controller.
func (s *Shell) SyncIsland() island.GlancePulse {
	if s == nil || s.Island == nil || s.Bridge == nil {
		return island.GlancePulse{Kind: island.PulseNone}
	}
	s.mu.RLock()
	isEn := s.Locale == protocol.LocaleEn
	s.mu.RUnlock()
	inbox, panel, connected := s.computerSnapshot()
	glance, targets := island.BuildGlanceAndTargetsFromSlices(
		s.Bridge.Board(),
		s.Bridge.Sessions(),
		inbox,
		s.Voice != nil && s.Voice.Snapshot().Active,
		s.Island.Settings(),
		isEn, panel.presentation(inbox, connected),
	)
	s.Island.RecordTargets(targets)
	return s.Island.ApplyGlance(glance)
}

// ExtractSelectedText reads the currently highlighted text inside a Selectable container.
func ExtractSelectedText(el myui.Element) string {
	parts := el.SelectedTexts()
	if len(parts) == 0 {
		return ""
	}
	var out []string
	for _, part := range parts {
		rs := []rune(part.Text)
		start := max(0, min(part.Start, len(rs)))
		end := max(start, min(part.End, len(rs)))
		if end > start {
			out = append(out, string(rs[start:end]))
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// Text returns en when the shell locale is English, otherwise zh.
func (s *Shell) Text(zh, en string) string {
	if s != nil && s.LocaleCode() == "en" {
		return en
	}
	return zh
}

// PickFile opens the native single-file chooser dialog and returns the selected path.
func (s *Shell) PickFile(title string) (string, bool) {
	if title == "" {
		title = "Select File"
	}
	paths, err := platform.PickFiles(title, false)
	if err != nil || len(paths) == 0 || paths[0] == "" {
		return "", false
	}
	return paths[0], true
}

// OpenLocalPath opens a local file path via OnOpenFile or the system editor when running natively.
func (s *Shell) OpenLocalPath(path string) error {
	if path == "" {
		return nil
	}
	if s.OnOpenFile != nil {
		s.OnOpenFile(path, 0)
		return nil
	}
	if platform.AppRunning() {
		return platform.OpenInEditor("", path, 0)
	}
	return nil
}

// SaveExportFile opens the native save-file dialog for an exported artifact.
func (s *Shell) SaveExportFile(srcPath, defaultName string) (string, error) {
	defaultPath := srcPath
	if defaultPath == "" {
		defaultPath = defaultName
	}
	return platform.SaveFileDialog("Save File", defaultPath)
}
