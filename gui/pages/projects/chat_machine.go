package projects

import (
	"context"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func machineOptionsForShell(s *state.App, zh bool) []chat.MachineOption {
	localLabel := design.PickLocale(zh, "本机", "Local")
	out := make([]chat.MachineOption, 0, 4)
	hasLocal := false
	if s != nil {
		for _, m := range sessionsSliceOf(s).Machines {
			id := strings.TrimSpace(m.Id)
			if id == "" {
				continue
			}
			isLocal := id == protocol.LocalMachineId
			name := strings.TrimSpace(m.Name)
			if name == "" {
				if isLocal {
					name = localLabel
				} else {
					name = id
				}
			}
			platform := ""
			if m.Platform != nil {
				platform = strings.TrimSpace(string(*m.Platform))
			}
			status := ""
			if m.Status != nil {
				status = strings.TrimSpace(string(*m.Status))
			}
			opt := chat.MachineOption{
				ID:       id,
				Name:     name,
				Platform: platform,
				Status:   status,
				Runtimes: len(m.Runtimes),
				Local:    isLocal,
				Online:   m.Online || isLocal,
			}
			if isLocal {
				hasLocal = true
				out = append([]chat.MachineOption{opt}, out...)
			} else {
				out = append(out, opt)
			}
		}
	}
	if !hasLocal {
		out = append([]chat.MachineOption{{
			ID:     protocol.LocalMachineId,
			Name:   localLabel,
			Local:  true,
			Online: true,
		}}, out...)
	}
	return out
}

func activeMachineLabel(machines []chat.MachineOption, activeID string, zh bool) string {
	id := strings.TrimSpace(activeID)
	if id == "" {
		id = protocol.LocalMachineId
	}
	for _, m := range machines {
		if m.ID == id {
			if m.Local {
				return design.PickLocale(zh, "本机", "Local")
			}
			return m.Name
		}
	}
	if id == protocol.LocalMachineId {
		return design.PickLocale(zh, "本机", "Local")
	}
	return id
}

func (pg *Page) activeMachineIDLocked() string {
	key := pg.ActiveSessionUIKey
	if key.IsEmpty() {
		key = pg.activeSessionKeyLocked()
	}
	if !key.IsEmpty() && pg.SessionUI != nil {
		if ui := pg.SessionUI[key]; ui != nil && strings.TrimSpace(ui.ActiveMachineID) != "" {
			return strings.TrimSpace(ui.ActiveMachineID)
		}
	}
	if strings.TrimSpace(pg.ActiveMachineID) != "" {
		return strings.TrimSpace(pg.ActiveMachineID)
	}
	return protocol.LocalMachineId
}

func (pg *Page) toggleMachineMenu(s *state.App) {
	opening := pg.MachineMenuSig != nil && !pg.MachineMenuSig.Peek()
	if opening && s != nil && s.Store != nil {
		s.Store.SyncSignalsFromBridge(protocol.SliceMaskSessions)
	}
	if pg.MachineMenuSig != nil {
		pg.MachineMenuSig.Set(opening)
	}
	if pg.ModelMenuSig != nil {
		pg.ModelMenuSig.Set(false)
	}
	if pg.ModeMenuSig != nil {
		pg.ModeMenuSig.Set(false)
	}
	if pg.TelemetryOpenSig != nil {
		pg.TelemetryOpenSig.Set(false)
	}
	if pg.QuotaOpenSig != nil {
		pg.QuotaOpenSig.Set(false)
	}
	pg.bumpDomains(s, DomainComposer)
}

func (pg *Page) selectChatMachine(s *state.App, machineID string) {
	id := strings.TrimSpace(machineID)
	if id == "" {
		id = protocol.LocalMachineId
	}
	if pg.MachineMenuSig != nil {
		pg.MachineMenuSig.Set(false)
	}
	var activeSID string
	if repo := pg.activeRepoLocked(); repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			activeSID = sw.SessionID()
		}
	}
	prevMachine := pg.activeMachineIDLocked()
	if prevMachine != id && activeSID != "" && pg.isSessionBusyLocked(activeSID) {
		return
	}
	pg.ActiveMachineID = id
	activeKey := pg.ActiveSessionUIKey
	if activeKey.IsEmpty() {
		activeKey = pg.activeSessionKeyLocked()
	}
	var prevUIMachine string
	var hasUI bool
	if !activeKey.IsEmpty() {
		pg.ensureSessionUIMapLocked()
		ui := pg.SessionUI[activeKey]
		if ui == nil {
			ui = pg.defaultSessionUILocked(pg.ActiveRuntime)
			pg.SessionUI[activeKey] = ui
		} else {
			prevUIMachine = ui.ActiveMachineID
			hasUI = true
		}
		ui.ActiveMachineID = id
	}
	var lastSeq int64
	if activeSID != "" && len(pg.SessionEvents[activeSID]) > 0 {
		lastSeq = pg.SessionEvents[activeSID][len(pg.SessionEvents[activeSID])-1].Seq
	}

	if prevMachine != id && activeSID != "" && s != nil && s.Bridge != nil {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.OpSessionSetConfig, protocol.SessionSetConfigInput{
			Id:        activeSID,
			MachineId: &id,
		}); err != nil {
			pg.ActiveMachineID = prevMachine
			if !activeKey.IsEmpty() && pg.SessionUI[activeKey] != nil {
				if hasUI {
					pg.SessionUI[activeKey].ActiveMachineID = prevUIMachine
				} else {
					delete(pg.SessionUI, activeKey)
				}
			}
			s.NotifyError("machine", err)
			pg.bumpDomains(s, DomainComposer)
			return
		}
		if lastSeq > 0 {
			pg.fetchSessionEventsDeltaAndWake(s, activeSID, lastSeq)
		}
	}
	pg.bumpDomains(s, DomainComposer)
}

func extractDirectBashCommand(draft string) (string, bool) {
	trimmed := strings.TrimSpace(draft)
	if trimmed == "" {
		return "", false
	}
	if rest, ok := strings.CutPrefix(trimmed, "!"); ok {
		cmd := strings.TrimSpace(rest)
		return cmd, cmd != ""
	}
	if strings.HasPrefix(trimmed, "/bash ") || strings.HasPrefix(trimmed, "/bash\t") {
		cmd := strings.TrimSpace(trimmed[len("/bash"):])
		return cmd, cmd != ""
	}
	return "", false
}

func (pg *Page) runMachineBashRPC(s *state.App, repo *RepoEntry, sessionID, command string) {
	machineID := pg.activeMachineIDLocked()
	expectedKey := pg.activeSessionKeyLocked()
	if pg.DraftBySessionID != nil {
		delete(pg.DraftBySessionID, sessionDraftKey(repo, sessionID))
	}
	var localCwd string
	if machineID == "" || machineID == protocol.LocalMachineId {
		if repo != nil {
			localCwd = repo.ActiveWorktree
			if localCwd == "" {
				localCwd = repo.Path
			}
		}
	}
	tg := pg.ensureTasksLocked()

	if pg.ChatDraft != nil {
		pg.ChatDraft.Set("")
	}
	pg.jumpChatFeedToLatest()
	pg.bumpDomains(s, DomainComposer|DomainFeed)

	if s == nil || s.Bridge == nil {
		return
	}
	sid := strings.TrimSpace(sessionID)
	var openPlan openWorkspacePlan
	var needOpen bool
	if sid == "" && repo != nil {
		openPlan, needOpen = pg.prepareOpenWorkspacePlan(repo, expectedKey)
	}
	anchorSeq := pg.anchorSeqForSession(sid)

	run := func(_ context.Context) {
		curSID := sid
		if needOpen {
			openedSW := callOpenWorkspaceRPC(s, openPlan.req)
			openedCh := make(chan string, 1)
			pg.onMain(s, func() {
				openedCh <- pg.commitOpenedWorkspace(s, repo, expectedKey, openPlan, openedSW)
			})
			curSID = <-openedCh
		}
		req := protocol.MachineExecInput{
			MachineId: machineID,
			Command:   command,
		}
		if curSID != "" {
			req.SessionId = &curSID
		}
		if localCwd != "" {
			req.Cwd = &localCwd
		}
		ctx, cancel := rpcTimeoutCtx()
		_, err := s.Bridge.Call(ctx, protocol.OpMachineExec, req)
		cancel()
		if err != nil {
			pg.onMain(s, func() {
				s.NotifyError("bash", err)
				pg.bumpDomains(s, DomainFeed|DomainComposer)
			})
			return
		}
		if curSID != "" {
			_, _, _ = pg.fetchSessionEventsAndWake(s, curSID, anchorSeq, platform.IsAppRunning() && s.HasLiveWindow())
		}
		pg.onMain(s, func() {
			pg.bumpDomains(s, DomainFeed|DomainComposer)
		})
	}
	if platform.IsAppRunning() && s.HasLiveWindow() {
		tg.Go("machine-exec-"+machineID, run)
	} else {
		run(context.Background())
	}
}
