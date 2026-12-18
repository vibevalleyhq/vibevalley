package projects

import (
	"context"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func machineOptionsForShell(s *shell.Shell, zh bool) []chat.MachineOption {
	localLabel := design.PickLocale(zh, "本机", "Local")
	out := make([]chat.MachineOption, 0, 4)
	hasLocal := false
	if s != nil && s.Bridge != nil {
		for _, m := range s.Bridge.Sessions().Machines {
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

func (pg *Page) toggleMachineMenu(s *shell.Shell) {
	opening := pg.MachineMenuSig != nil && !pg.MachineMenuSig.Peek()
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

func (pg *Page) selectChatMachine(s *shell.Shell, machineID string) {
	id := strings.TrimSpace(machineID)
	if id == "" {
		id = protocol.LocalMachineId
	}
	if pg.MachineMenuSig != nil {
		pg.MachineMenuSig.Set(false)
	}
	pg.mu.Lock()
	pg.ActiveMachineID = id
	activeKey := pg.ActiveSessionUIKey
	if activeKey.IsEmpty() {
		activeKey = pg.activeSessionKeyLocked()
	}
	if !activeKey.IsEmpty() {
		pg.ensureSessionUIMapLocked()
		ui := pg.SessionUI[activeKey]
		if ui == nil {
			ui = pg.defaultSessionUILocked(pg.ActiveRuntime)
			pg.SessionUI[activeKey] = ui
		}
		ui.ActiveMachineID = id
	}
	pg.mu.Unlock()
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

func (pg *Page) runMachineBash(s *shell.Shell, repo *RepoEntry, sessionID, command string) {
	pg.mu.Lock()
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
	pg.mu.Unlock()

	if pg.ChatDraft != nil {
		pg.ChatDraft.Set("")
	}
	pg.jumpChatFeedToLatest()
	pg.bumpDomains(s, DomainComposer|DomainFeed)

	if s == nil || s.Bridge == nil {
		return
	}
	run := func(_ context.Context) {
		sid := strings.TrimSpace(sessionID)
		if sid == "" && repo != nil {
			sid = pg.openWorkspaceSession(s, repo, expectedKey)
		}
		req := protocol.MachineExecInput{
			MachineId: machineID,
			Command:   command,
		}
		if sid != "" {
			req.SessionId = &sid
		}
		if localCwd != "" {
			req.Cwd = &localCwd
		}
		ctx, cancel := serverCallTimeout()
		defer cancel()
		wake := func() {
			if platform.IsAppRunning() && s.Host != nil && s.Host.MainWindow() != nil {
				s.Host.Update(func() { pg.bumpDomains(s, DomainFeed|DomainComposer) })
				return
			}
			pg.bumpDomains(s, DomainFeed|DomainComposer)
		}
		if _, err := shell.CallServer[protocol.MachineExecResult](ctx, s, protocol.EndpointMachineExec, req); err != nil {
			s.NotifyError("bash", err)
			wake()
			return
		}
		if sid != "" {
			pg.fetchSessionEventsAndWake(s, sid)
		}
		wake()
	}
	if platform.IsAppRunning() {
		tg.Go("machine-exec-"+machineID, run)
	} else {
		run(context.Background())
	}
}
