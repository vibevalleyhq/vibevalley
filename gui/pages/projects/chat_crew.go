package projects

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

func cloneSessionCrewSnapshot(in *protocol.SessionCrewSnapshot) *protocol.SessionCrewSnapshot {
	if in == nil || len(in.Members) == 0 {
		return nil
	}
	return &protocol.SessionCrewSnapshot{
		MaxConcurrent: in.MaxConcurrent,
		Members:       append([]sessionmodel.CrewMemberItem(nil), in.Members...),
	}
}

func sameSessionCrewSnapshot(a, b *protocol.SessionCrewSnapshot) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.MaxConcurrent == b.MaxConcurrent && reflect.DeepEqual(a.Members, b.Members)
}

func crewHasRunningMembers(crew *protocol.SessionCrewSnapshot) bool {
	if crew == nil {
		return false
	}
	for _, m := range crew.Members {
		st := strings.ToLower(strings.TrimSpace(m.Status))
		if st == "running" || st == "working" || st == "queued" || st == "pending" {
			return true
		}
	}
	return false
}

func mergeCrewIntoHudSubagents(base []HudSubagentItem, crew *protocol.SessionCrewSnapshot) []HudSubagentItem {
	if crew == nil || len(crew.Members) == 0 {
		return base
	}
	seen := make(map[string]bool, len(base))
	out := append([]HudSubagentItem(nil), base...)
	for _, b := range base {
		if b.ConversationID != "" {
			seen[b.ConversationID] = true
		}
	}
	for _, m := range crew.Members {
		if seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		status := "done"
		switch strings.ToLower(strings.TrimSpace(m.Status)) {
		case "running", "working", "queued", "pending":
			status = "running"
		case "failed", "error":
			status = "failed"
		}
		title := strings.TrimSpace(m.Name)
		if title == "" {
			title = m.ID
		}
		if role := strings.TrimSpace(m.Role); role != "" && role != title {
			title += " · " + design.TruncateRunes(role, 36)
		}
		out = append(out, HudSubagentItem{
			Title:          title,
			Agent:          m.Runtime,
			ConversationID: m.ID,
			Status:         status,
		})
	}
	return out
}

func (pg *Page) updateSessionCrewLocked(sessionID string, next *protocol.SessionCrewSnapshot) bool {
	if sessionID == "" {
		return false
	}
	if pg.SessionCrews == nil {
		pg.SessionCrews = make(map[string]*protocol.SessionCrewSnapshot)
	}
	clean := cloneSessionCrewSnapshot(next)
	prev := pg.SessionCrews[sessionID]
	if sameSessionCrewSnapshot(prev, clean) {
		return false
	}
	prevCount := 0
	if prev != nil {
		prevCount = len(prev.Members)
	}
	if clean == nil {
		delete(pg.SessionCrews, sessionID)
	} else {
		pg.SessionCrews[sessionID] = clean
		if len(clean.Members) > prevCount && pg.CrewCollapsed != nil {
			delete(pg.CrewCollapsed, sessionID)
		}
	}
	return true
}

func (pg *Page) crewSteerSnapshotLocked(sessionID string) (memberID, label, runtimeID string, running bool) {
	if pg == nil || sessionID == "" || pg.CrewSteerMember == nil {
		return "", "", "", false
	}
	memberID = strings.TrimSpace(pg.CrewSteerMember[sessionID])
	if memberID == "" {
		return "", "", "", false
	}
	crew := pg.SessionCrews[sessionID]
	if crew == nil {
		return "", "", "", false
	}
	for _, m := range crew.Members {
		if m.ID == memberID {
			name := strings.TrimSpace(m.Name)
			if name == "" {
				name = m.ID
			}
			label = name
			if m.Runtime != "" {
				label = fmt.Sprintf("%s (%s)", name, m.Runtime)
			}
			st := strings.ToLower(strings.TrimSpace(m.Status))
			running = st == "running" || st == "working"
			return memberID, label, m.Runtime, running
		}
	}
	return "", "", "", false
}

func (pg *Page) clearCrewSteerTarget(s *shell.Shell, sessionID string) {
	pg.mu.Lock()
	if pg.CrewSteerMember != nil && sessionID != "" {
		delete(pg.CrewSteerMember, sessionID)
	}
	pg.mu.Unlock()
	pg.bumpDomains(s, DomainComposer)
}

func (pg *Page) beginCrewSteerTarget(s *shell.Shell, sessionID, memberID string) {
	if pg == nil || sessionID == "" || strings.TrimSpace(memberID) == "" {
		return
	}
	pg.mu.Lock()
	if pg.CrewSteerMember == nil {
		pg.CrewSteerMember = make(map[string]string)
	}
	pg.CrewSteerMember[sessionID] = strings.TrimSpace(memberID)
	pg.mu.Unlock()
	pg.focusComposerInput()
	pg.bumpDomains(s, DomainComposer)
}

func (pg *Page) trySubmitCrewSteer(s *shell.Shell, sessionID, draft string) bool {
	text := strings.TrimSpace(draft)
	if pg == nil || sessionID == "" || text == "" {
		return false
	}
	pg.mu.Lock()
	memberID, label, _, running := pg.crewSteerSnapshotLocked(sessionID)
	if memberID == "" {
		pg.mu.Unlock()
		return false
	}
	delete(pg.CrewSteerMember, sessionID)
	inputEl := pg.ux.ComposerInputRef
	pg.mu.Unlock()

	if inputEl != nil && inputEl.Valid() {
		chat.SetComposerText(inputEl, "")
	} else {
		pg.ChatDraft.Set("")
	}
	pg.recordActiveDraftChanged(s, "")

	mode := "followup"
	if running {
		mode = "steer"
	}
	zh := s != nil && s.Locale == protocol.LocaleZh
	if s == nil || s.Bridge == nil {
		return true
	}
	s.RunAsync("session-crew-send", func(ctx context.Context) {
		rpcCtx, cancel := rpcTimeoutCtx()
		defer cancel()
		res, err := shell.CallRPC[protocol.SessionCrewSendResult](rpcCtx, s, protocol.EndpointSessionCrewSend, protocol.SessionCrewSendInput{
			Id:       sessionID,
			MemberId: memberID,
			Message:  text,
			Mode:     &mode,
		})
		s.UpdateOnMain(func() {
			pg.mu.Lock()
			switch {
			case err != nil:
				pg.SessionStatusNotice = err.Error()
			case !res.Accepted && res.Reason != nil && *res.Reason != "":
				pg.SessionStatusNotice = *res.Reason
			case zh:
				pg.SessionStatusNotice = "已向异构队友发送指令: " + label
			default:
				pg.SessionStatusNotice = "Sent message to crew member: " + label
			}
			pg.mu.Unlock()
			pg.refreshCrewSnapshotRPC(s, sessionID)
			pg.bumpDomains(s, DomainFeed|DomainComposer)
		})
	})
	return true
}

func (pg *Page) stopCrewMemberRPC(s *shell.Shell, sessionID, memberID string) {
	if pg == nil || s == nil || s.Bridge == nil || sessionID == "" || strings.TrimSpace(memberID) == "" {
		return
	}
	zh := s.Locale == protocol.LocaleZh
	s.RunAsync("session-crew-stop", func(_ context.Context) {
		rpcCtx, cancel := rpcTimeoutCtx()
		defer cancel()
		_, err := shell.CallRPC[protocol.SessionCrewStopResult](rpcCtx, s, protocol.EndpointSessionCrewStop, protocol.SessionCrewStopInput{
			Id:       sessionID,
			MemberId: memberID,
		})
		s.UpdateOnMain(func() {
			pg.mu.Lock()
			if err != nil {
				pg.SessionStatusNotice = err.Error()
			} else if zh {
				pg.SessionStatusNotice = "已终止异构队友当前轮次: " + memberID
			} else {
				pg.SessionStatusNotice = "Interrupted crew member: " + memberID
			}
			pg.mu.Unlock()
			pg.refreshCrewSnapshotRPC(s, sessionID)
			pg.bumpDomains(s, DomainFeed|DomainComposer)
		})
	})
}

func (pg *Page) refreshCrewSnapshotRPC(s *shell.Shell, sessionID string) {
	if pg == nil || s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	s.RunAsync("session-crew-refresh", func(_ context.Context) {
		rpcCtx, cancel := rpcTimeoutCtx()
		defer cancel()
		snap, err := shell.CallRPC[protocol.SessionCrewSnapshot](rpcCtx, s, protocol.EndpointSessionCrew, protocol.SessionCrewInput{
			Id: sessionID,
		})
		if err != nil {
			return
		}
		s.UpdateOnMain(func() {
			pg.mu.Lock()
			var ptr *protocol.SessionCrewSnapshot
			if len(snap.Members) > 0 {
				cp := snap
				ptr = &cp
			}
			changed := pg.updateSessionCrewLocked(sessionID, ptr)
			pg.mu.Unlock()
			if changed {
				pg.bumpDomains(s, DomainFeed|DomainComposer)
			}
		})
	})
}

func (pg *Page) inspectCrewMemberRPC(s *shell.Shell, sessionID, memberID string) {
	if pg == nil || sessionID == "" || strings.TrimSpace(memberID) == "" {
		return
	}
	pg.mu.Lock()
	if pg.CrewInspectMember == nil {
		pg.CrewInspectMember = make(map[string]string)
	}
	if pg.CrewInspectMember[sessionID] == memberID {
		delete(pg.CrewInspectMember, sessionID)
		pg.mu.Unlock()
		pg.bumpDomains(s, DomainFeed)
		return
	}
	pg.CrewInspectMember[sessionID] = memberID
	pg.mu.Unlock()
	pg.bumpDomains(s, DomainFeed)

	if s == nil || s.Bridge == nil {
		return
	}
	s.RunAsync("session-crew-transcript", func(_ context.Context) {
		rpcCtx, cancel := rpcTimeoutCtx()
		defer cancel()
		limit := int64(80)
		tr, err := shell.CallRPC[protocol.SessionChildTranscript](rpcCtx, s, protocol.EndpointSessionChildTranscript, protocol.SessionChildTranscriptInput{
			Id:             sessionID,
			ConversationId: memberID,
			Limit:          &limit,
		})
		if err != nil {
			return
		}
		s.UpdateOnMain(func() {
			pg.mu.Lock()
			pg.SessionChildSteps[memberID] = tr.Steps
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainFeed)
		})
	})
}

func (pg *Page) executeSlashCrew(s *shell.Shell, sessionID string) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	pg.mu.Lock()
	hasCrew := sessionID != "" && pg.SessionCrews[sessionID] != nil && len(pg.SessionCrews[sessionID].Members) > 0
	if hasCrew {
		if pg.CrewCollapsed == nil {
			pg.CrewCollapsed = make(map[string]bool)
		}
		pg.CrewCollapsed[sessionID] = !pg.CrewCollapsed[sessionID]
	}
	inputEl := pg.ux.ComposerInputRef
	pg.mu.Unlock()

	if hasCrew {
		if inputEl != nil && inputEl.Valid() {
			chat.SetComposerText(inputEl, "")
		} else {
			pg.ChatDraft.Set("")
		}
		pg.recordActiveDraftChanged(s, "")
		pg.bumpDomains(s, DomainFeed|DomainComposer)
		return
	}
	starter := "Use the `crew` MCP tools (`runtimes`, `spawn`, `run`, `wait`) to coordinate local coding agents for: "
	if zh {
		starter = "请调用 `crew` 异构混编工具（`runtimes` / `spawn` / `run` / `wait`）协同本机多个引擎完成以下任务："
	}
	if inputEl != nil && inputEl.Valid() {
		chat.SetComposerText(inputEl, starter)
	} else {
		pg.ChatDraft.Set(starter)
	}
	pg.recordActiveDraftChanged(s, starter)
	pg.bumpDomains(s, DomainComposer)
}

func (pg *Page) crewExpandedSig(sessionID string, members []sessionmodel.CrewMemberItem) *myui.Signal[string] {
	pg.mu.Lock()
	defer pg.mu.Unlock()
	if pg.CrewExpandedSigs == nil {
		pg.CrewExpandedSigs = make(map[string]*myui.Signal[string])
	}
	if sig, ok := pg.CrewExpandedSigs[sessionID]; ok && sig != nil {
		return sig
	}
	initID := ""
	for _, m := range members {
		if strings.TrimSpace(m.Summary) != "" {
			initID = m.ID
			break
		}
	}
	sig := myui.NewSignal(initID)
	pg.CrewExpandedSigs[sessionID] = sig
	return sig
}

func renderSessionCrewDock(p design.Palette, s *shell.Shell, pg *Page) {
	myui.Dynamic(func() {
		if s != nil && s.Rev != nil {
			_ = s.Rev.Get()
		}
		if pg.domains != nil && pg.domains.FeedRev != nil {
			_ = pg.domains.FeedRev.Get()
		}
		snap := pg.snapshotSessionPane(s)
		sid := snap.ActiveSessionID
		crew := snap.Crew
		if sid == "" || crew == nil || len(crew.Members) == 0 {
			return
		}
		zh := s != nil && s.Locale == protocol.LocaleZh
		pg.mu.Lock()
		collapsed := pg.CrewCollapsed[sid]
		inspectID := pg.CrewInspectMember[sid]
		var inspectSteps []protocol.SessionChildStep
		if inspectID != "" {
			inspectSteps = append([]protocol.SessionChildStep(nil), pg.SessionChildSteps[inspectID]...)
		}
		pg.mu.Unlock()

		expSig := pg.crewExpandedSig(sid, crew.Members)

		myui.Column().
			Label("projects-crew-dock").
			Style(style.NoShrink(true), style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(6, 12, 2, 12), style.Background(p.Page)).
			Children(func() {
				myui.Column().
					Style(style.Width(style.Percent(100)), style.MaxWidth(800), style.Gap(6)).
					Children(func() {
						if collapsed {
							runningCount, doneCount := 0, 0
							for _, m := range crew.Members {
								switch strings.ToLower(m.Status) {
								case "running", "working":
									runningCount++
								case "done", "completed":
									doneCount++
								}
							}
							myui.ButtonBase().
								Label("oar-crew-expand-" + sid).
								Style(
									style.Direction(style.Horizontal),
									style.Width(style.Percent(100)),
									style.Padding(7, 12, 7, 12),
									style.Gap(8),
									style.Align(style.Center),
									style.Radius(design.DefaultRadii.LG),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									pg.mu.Lock()
									delete(pg.CrewCollapsed, sid)
									pg.mu.Unlock()
									pg.bumpDomains(s, DomainFeed)
								}).
								Children(func() {
									design.Icon("agents", 13.5, p.Accent)
									lbl := design.PickLocale(zh, "异构子智能体编队 (OAR Crew)", "Heterogeneous Subagent Crew")
									design.Text(lbl, design.RoleBody, p, style.FontWeight(design.FontWeightMedium), style.SingleLine(true))
									for i, m := range crew.Members {
										if i >= 5 {
											break
										}
										design.EngineLogo(m.Runtime, 14, p)
									}
									myui.Box().Style(style.Grow(1))
									if runningCount > 0 {
										design.Tag(fmt.Sprintf(design.PickLocale(zh, "%d 运行中", "%d running"), runningCount), design.TagToneInfo, p)
									}
									design.CountPill(fmt.Sprintf("%d/%d", doneCount, len(crew.Members)), runningCount > 0, p)
									design.Icon("expand", 10, p.Muted)
								})
							return
						}

						chat.SubagentCrewCard(p, chat.SubagentCrewCardProps{
							ID:            sid,
							MaxConcurrent: crew.MaxConcurrent,
							Members:       crew.Members,
							ExpandedSig:   expSig,
							Zh:            zh,
							OnInspect: func(memberID string) {
								pg.inspectCrewMemberRPC(s, sid, memberID)
							},
							OnSteer: func(memberID string) {
								pg.beginCrewSteerTarget(s, sid, memberID)
							},
							OnStop: func(memberID string) {
								pg.stopCrewMemberRPC(s, sid, memberID)
							},
							OnCollapse: func() {
								pg.mu.Lock()
								if pg.CrewCollapsed == nil {
									pg.CrewCollapsed = make(map[string]bool)
								}
								pg.CrewCollapsed[sid] = true
								pg.mu.Unlock()
								pg.bumpDomains(s, DomainFeed)
							},
						})

						if inspectID != "" {
							chat.SubagentTraceCard(p, chat.SubagentTraceCardProps{
								ConversationID: inspectID,
								Steps:          toChatChildSteps(inspectSteps),
								Zh:             zh,
								OnClose: func() {
									pg.mu.Lock()
									delete(pg.CrewInspectMember, sid)
									pg.mu.Unlock()
									pg.bumpDomains(s, DomainFeed)
								},
							})
						}
					})
			})
	})
}
