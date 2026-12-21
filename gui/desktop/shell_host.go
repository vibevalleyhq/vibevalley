package desktop

import (
	"fmt"
	"strings"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/island"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
)

func (s *Shell) handleEscapeKey(ev myui.KeyEvent) bool {
	if ev.Mods == 0 && ev.Key == myui.KeyEscape && (s.Env.Layers.HandleEscape() || s.closeComputerDetails()) {
		s.BumpChrome()
		return true
	}
	return false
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
		s.Navigate(string(state.RouteInbox))
	case island.IslandTargetWorkspaceSession:
		s.Navigate(string(state.RouteProjects) + "/" + target.SessionID)
	case island.IslandTargetChannel:
		s.Navigate(string(state.RouteChannels) + "/" + target.ChannelID)
	case island.IslandTargetOrchestrator:
		s.Navigate(string(state.RouteChannels))
	case island.IslandTargetSessionRun:
		s.Navigate(string(state.RouteSessions) + "/" + target.SessionID)
	default:
		s.Navigate(string(state.RouteBoard) + "/" + target.IssueID)
	}
	s.Bump()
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
	if s.Store != nil {
		if s.Store.Sessions != nil {
			for _, sess := range s.Store.Sessions.Peek().Sessions {
				if string(sess.Id) == id {
					return island.ClickTargetForSession(sess)
				}
			}
		}
		if s.Store.Board != nil {
			for _, iss := range s.Store.Board.Peek().Issues {
				if string(iss.Id) == id || fmt.Sprintf("%d", iss.Number) == id || fmt.Sprintf("i%d", iss.Number) == id {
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
	if s == nil || s.Island == nil || s.Store == nil {
		return island.GlancePulse{Kind: island.PulseNone}
	}
	s.mu.RLock()
	isEn := s.Locale == protocol.LocaleEn
	s.mu.RUnlock()
	inbox, panel, connected := s.computerSnapshot()
	var board *protocol.BoardSlice
	if s.Store.Board != nil {
		v := s.Store.Board.Peek()
		board = &v
	}
	var sessions *protocol.SessionsSlice
	if s.Store.Sessions != nil {
		v := s.Store.Sessions.Peek()
		sessions = &v
	}
	glance, targets := island.BuildGlanceAndTargetsFromSlices(
		board,
		sessions,
		inbox,
		s.Voice != nil && s.Voice.Snapshot().Active,
		s.Island.Settings(),
		isEn, panel.presentation(inbox, connected),
	)
	s.Island.RecordTargets(targets)
	return s.Island.ApplyGlance(glance)
}

func (s *Shell) islandSettingsSnapshot() state.IslandSettings {
	if s == nil || s.Island == nil {
		return state.IslandSettings{}
	}
	cur := s.Island.Settings()
	out := state.IslandSettings{
		Enabled:       cur.IslandEnabled,
		TriggerMode:   string(cur.IslandTriggerMode),
		CompactStyle:  string(cur.IslandCompactStyle),
		RedactDetails: cur.IslandRedactDetails,
		AgentPolicies: make(map[string]state.IslandAgentPolicy, len(cur.IslandAgentPolicies)),
	}
	for id, pol := range cur.IslandAgentPolicies {
		p := state.IslandAgentPolicy{Visibility: "normal", RingTone: "auto", ShowRuntimeBadge: true}
		if pol.Visibility != nil {
			p.Visibility = string(*pol.Visibility)
		}
		if pol.RingTone != nil {
			p.RingTone = *pol.RingTone
		}
		if pol.ShowRuntimeBadge != nil {
			p.ShowRuntimeBadge = *pol.ShowRuntimeBadge
		}
		out.AgentPolicies[id] = p
	}
	return out
}

func (s *Shell) applyIslandSettingsPatch(patch state.IslandSettingsPatch) {
	if s == nil || s.Island == nil {
		return
	}
	hp := hostproto.HostIslandPayload{
		Enabled:       patch.Enabled,
		RedactDetails: patch.RedactDetails,
	}
	if patch.TriggerMode != nil {
		mode := hostproto.HostIslandTriggerMode(*patch.TriggerMode)
		hp.TriggerMode = &mode
	}
	if patch.CompactStyle != nil {
		st := hostproto.HostIslandCompactStyle(*patch.CompactStyle)
		hp.CompactStyle = &st
	}
	if patch.AgentPolicies != nil {
		m := make(map[string]hostproto.HostIslandAgentPolicy, len(*patch.AgentPolicies))
		for id, pol := range *patch.AgentPolicies {
			vis := hostproto.HostIslandAgentVisibility(pol.Visibility)
			if vis == "" {
				vis = hostproto.HostIslandAgentVisibilityNormal
			}
			tone := pol.RingTone
			badge := pol.ShowRuntimeBadge
			m[id] = hostproto.HostIslandAgentPolicy{
				Visibility:       &vis,
				RingTone:         &tone,
				ShowRuntimeBadge: &badge,
			}
		}
		hp.AgentPolicies = &m
	}
	s.Island.UpdateSettings(&hp)
}

func updateSnapshotToInfo(snap updater.UpdateSnapshot) state.UpdateInfo {
	return state.UpdateInfo{
		Phase:           state.UpdatePhase(snap.Phase),
		CurrentVersion:  snap.CurrentVersion,
		NextVersion:     snap.NextVersion,
		FeedURL:         snap.FeedURL,
		BundlePath:      snap.BundlePath,
		Percent:         int(snap.Percent),
		DownloadedBytes: snap.DownloadedBytes,
		TotalBytes:      snap.TotalBytes,
		Notes:           snap.Notes,
		ManualReason:    string(snap.ManualReason),
		ErrorMessage:    snap.ErrorMessage,
		CheckedAt:       snap.CheckedAt,
	}
}
