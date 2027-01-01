package agents

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

func (st *Page) track(s *state.App) {
	s.TrackSlices(protocol.SliceMaskSessions | protocol.SliceMaskBoard | protocol.SliceMaskOps)
	state.TrackLocal(st.ensureRev())
}

// Render mounts the AI Teammates management route inside the desktop Shell.
func (st *Page) Render(s *state.App) {
	p := s.Env.Palette
	myui.Watch(func() int64 {
		if s == nil || s.Store == nil || s.Store.Sessions == nil {
			return 0
		}
		return s.Store.Sessions.Get().Seq
	}, func(_, _ int64) {
		ensureAgentsLoaded(s, st, false)
	})
	st.mountStampWatchers(s)
	myui.Column().
		Label("agents-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				st.track(s)
				allAgents := mergeSessionAgents(s, slices.Clone(st.agents))
				renderAgentsToolbar(s, p, st, len(allAgents))
			})
			myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
				s.PersistentScroll(p, "agents:main", func() {
					renderAgentsScrollBody(s, p, st)
				})
			})
		})
}

type agentRowEntry struct {
	agent       protocol.Agent
	runtime     protocol.RuntimeInfo
	ready       bool
	showDivider bool
	installing  bool
	highlighted bool
}

type agentsBodySnap struct {
	allAgents          []protocol.Agent
	allRuntimes        []protocol.RuntimeInfo
	runtimeByID        map[string]protocol.RuntimeInfo
	visibleWorkers     []protocol.Agent
	readyWorkers       []protocol.Agent
	unavailableWorkers []protocol.Agent
	workersReadyMode   bool
	needle             string
	selectedAgentID    string
	createRole         string
	createRuntime      string
	isEmpty            bool
}

type agentCreateCardKey struct {
	role    string
	runtime string
	rtCount int
}

func (st *Page) mountStampWatchers(s *state.App) {
	if s == nil || s.Store == nil || s.Store.Stamps == nil {
		return
	}
	agentsStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Agents })
	myui.Watch(agentsStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			ensureAgentsLoaded(s, st, true)
		}
	})
	runtimesStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Runtimes })
	myui.Watch(runtimesStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			ensureAgentsLoaded(s, st, true)
		}
	})
	memoryStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Memory })
	myui.Watch(memoryStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev && st.selectedAgentID != "" {
			ensureAgentMemoryLoaded(s, st, st.selectedAgentID, true, false)
		}
	})
	skillsStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Skills })
	myui.Watch(skillsStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			ensureAgentsLoaded(s, st, true)
		}
	})
}

func renderAgentsScrollBody(s *state.App, p design.Palette, st *Page) {
	snapMemo := myui.NewMemoFunc(func() agentsBodySnap {
		st.track(s)
		allAgents := mergeSessionAgents(s, slices.Clone(st.agents))
		allRuntimes := slices.Clone(st.runtimes)
		showUnavailable := st.showUnavailable

		runtimeByID := make(map[string]protocol.RuntimeInfo, len(allRuntimes))
		for _, rt := range allRuntimes {
			runtimeByID[rt.Id] = rt
		}

		needle := strings.ToLower(strings.TrimSpace(st.Search.Get()))
		visibleWorkers := filterAgentsByQuery(allAgents, runtimeByID, needle)

		var readyWorkers, unavailableWorkers []protocol.Agent
		for _, ag := range visibleWorkers {
			if ag.Enabled && isAgentRuntimeReady(ag, runtimeByID) {
				readyWorkers = append(readyWorkers, ag)
			} else {
				unavailableWorkers = append(unavailableWorkers, ag)
			}
		}

		workersReadyMode := len(readyWorkers) > 0 && (!showUnavailable || len(unavailableWorkers) == 0)
		isEmpty := len(readyWorkers) == 0 && len(unavailableWorkers) == 0
		return agentsBodySnap{
			allAgents:          allAgents,
			allRuntimes:        allRuntimes,
			runtimeByID:        runtimeByID,
			visibleWorkers:     visibleWorkers,
			readyWorkers:       readyWorkers,
			unavailableWorkers: unavailableWorkers,
			workersReadyMode:   workersReadyMode,
			needle:             needle,
			selectedAgentID:    st.selectedAgentID,
			createRole:         st.createRole,
			createRuntime:      st.createRuntime,
			isEmpty:            isEmpty,
		}
	}, nil)

	workerRowsMemo := myui.NewMemoFunc(func() []agentRowEntry {
		snap := snapMemo.Get()
		list := snap.readyWorkers
		if !snap.workersReadyMode {
			list = snap.unavailableWorkers
		}
		out := make([]agentRowEntry, 0, len(list))
		for i, ag := range list {
			inst, hi := agentRowUXState(st, ag.Id)
			out = append(out, agentRowEntry{
				agent:       ag,
				runtime:     snap.runtimeByID[ag.Runtime],
				ready:       snap.workersReadyMode,
				showDivider: i > 0,
				installing:  inst,
				highlighted: hi,
			})
		}
		return out
	}, nil)

	myui.Column().
		Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(24, 24, 40, 24)).
		Children(func() {
			myui.Column().
				Style(style.Width(style.Percent(100)), style.MaxWidth(920), style.Gap(24)).
				Children(func() {
					myui.DynamicOn(func() agentCreateCardKey {
						snap := snapMemo.Get()
						return agentCreateCardKey{
							role:    snap.createRole,
							runtime: snap.createRuntime,
							rtCount: len(snap.allRuntimes),
						}
					}, func(key agentCreateCardKey) {
						if key.role == "" {
							return
						}
						renderAgentCreateCard(s, p, st, key.role, key.runtime, slices.Clone(st.runtimes))
					})

					myui.Show(func() bool { return snapMemo.Get().selectedAgentID != "" }, func() {
						myui.Dynamic(func() {
							snap := snapMemo.Get()
							for _, ag := range snap.allAgents {
								if ag.Id == snap.selectedAgentID {
									renderAgentQuickDetailCard(s, p, st, ag, snap.runtimeByID[ag.Runtime], snap.allRuntimes)
									return
								}
							}
						})
					})

					myui.Show(func() bool { return snapMemo.Get().isEmpty }, func() {
						design.EmptyCard(
							locales.AgentsNoMatchingTeammatesOr(),
							locales.AgentsTryClearingYourSearch(),
							locales.AgentsClearFilters(),
							"",
							func() {
								st.roleFilter = "all"
								st.Search.Set("")
								st.bump(s)
							},
							p,
						)
					})

					// 2. Keep both counts visible above the fold, even with a long roster.
					myui.Show(func() bool {
						snap := snapMemo.Get()
						return !snap.isEmpty && len(snap.visibleWorkers) > 0
					}, func() {
						myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
							myui.Dynamic(func() {
								snap := snapMemo.Get()
								ready := snap.workersReadyMode
								myui.Row().Style(style.Width(style.Percent(100)), style.PaddingX(2), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
									myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
										design.Text(locales.AgentsWorkers(), design.RoleMuted, p)
										if len(snap.visibleWorkers) > 0 {
											design.CountPill(strconv.Itoa(len(snap.visibleWorkers)), false, p)
										}
									})
									myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
										group := func(text, label string, count int, isReady bool) {
											variant := design.ButtonSecondary
											if ready == isReady {
												variant = design.ButtonPrimary
											}
											design.ActionButton(text+" "+strconv.Itoa(count), variant, p).Label(label).Disabled(count == 0).OnClick(func() {
												st.showUnavailable = !isReady
												st.bump(s)
											})
										}
										group(locales.AgentsWorkersReady(), "Show Ready Runtimes", len(snap.readyWorkers), true)
										group(locales.AgentsWorkersUnavailable(), "Toggle Unavailable Runtimes", len(snap.unavailableWorkers), false)
									})
								})
							})
							renderAgentListCard(p, func() {
								myui.ForStore(workerRowsMemo, func(r agentRowEntry) string { return r.agent.Id }, func(row *myui.Store[agentRowEntry]) {
									showDiv := row.Select(func(r *agentRowEntry) bool { return r.showDivider })
									myui.Show(showDiv.Get, func() { design.Divider(p) })
									myui.Dynamic(func() {
										cur := row.Get()
										renderWorkerRow(s, p, st, cur.agent, cur.runtime, cur.ready)
									})
								})
							})
						})
					})

				})
		})
}

func renderAgentsToolbar(s *state.App, p design.Palette, st *Page, total int) {
	myui.Row().
		Label("agents-toolbar").
		DragWindow().
		Style(
			style.Height(44),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(16),
			style.Gap(10),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Page),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(10)).Children(func() {
				design.Text("Bots", design.RoleHeading, p, style.SingleLine(true))
				if total > 0 {
					design.CountPill(strconv.Itoa(total), false, p)
				}
			})

			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(8)).Children(func() {
				myui.Box().Style(style.Width(212)).Children(func() {
					design.SearchField(st.Search, locales.AgentsSearchCodeNameDuty(), p)
				})
				design.ActionButton(locales.RosterAdd(), design.ButtonPrimary, p).
					Label(locales.RosterAdd()).
					OnClick(func() {
						st.createRole = "worker"
						st.createName.Set("")
						st.createDuty.Set("")
						st.bump(s)
					})
			})
		})
}

func renderAgentListCard(p design.Palette, body func()) {
	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.Radius(12),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Overflow(style.Clip),
	).Children(body)
}

func renderWorkerRow(s *state.App, p design.Palette, st *Page, ag protocol.Agent, rt protocol.RuntimeInfo, ready bool) {
	rtLabel := rt.Preset.Label
	if rtLabel == "" {
		rtLabel = ag.Runtime
	}
	dotCol := p.Leaf
	if !ready {
		dotCol = p.Berry
	}
	avatarHint := agentAvatarHint(ag)
	duty := ag.Duty
	if duty == "" {
		duty = rtLabel
	}

	installing, highlighted := agentRowUXState(st, ag.Id)
	rowStyle := []style.Attr{
		style.Width(style.Percent(100)),
		style.MinHeight(56),
		style.Padding(10, 16, 10, 16),
		style.Gap(14),
		style.Align(style.Center),
		style.Hover(style.Background(p.Hover)),
	}
	if installing || highlighted {
		rowStyle = append(rowStyle, style.Background(p.Selected))
	}
	myui.Row().
		Label("agent-row-" + ag.Id).
		Style(rowStyle...).
		Children(func() {
			myui.ButtonBase().
				Label("Select Agent "+ag.Id).
				Style(
					style.Direction(style.Horizontal),
					style.Grow(1),
					style.MinWidth(0),
					style.Gap(12),
					style.Align(style.Center),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					toggleSelectAgent(st, ag)
					st.bump(s)
				}).
				Children(func() {
					design.AgentAvatar(ag.Name, avatarHint, 34, p)
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							renderAgentCodeMono(ag.Code, p)
							design.Text(ag.Name, design.RoleBody, p, style.SingleLine(true))
							renderAgentModeLabel(s, ag.Mode, p)
							renderAgentStatusTag(s, p, st, ag.Id)
							if !ag.Enabled {
								myui.Box().Style(
									style.Radius(999),
									style.Background(p.Hover),
									style.PaddingX(7),
									style.PaddingY(1),
								).Children(func() {
									design.Text(locales.CommonDisabled(), design.RoleCaption, p, style.SingleLine(true))
								})
							}
						})
						design.Text(duty, design.RoleMuted, p, style.SingleLine(true))
						renderAgentCapabilityPills(s, p, ag)
					})
				})

			// Keep short runtime labels aligned while allowing longer names to use spare row space.
			myui.Row().Style(style.MinWidth(144), style.MaxWidth(184), style.NoShrink(true), style.Align(style.Center)).Children(func() {
				if ag.Mode != protocol.AgentExecutionModeExternal {
					myui.Row().Style(
						style.Height(24),
						style.PaddingX(8),
						style.Gap(6),
						style.Align(style.Center),
						style.Radius(design.DefaultRadii.MD),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).Children(func() {
						design.StatusDot(6, dotCol)
						design.Text(rtLabel, design.RoleMuted, p, style.SingleLine(true)).Tooltip(rtLabel)
					})
				}
			})

			// Right actions: Switch + > chevron
			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(8)).Children(func() {
				agSig := myui.NewSignal(ag.Enabled)
				design.Switch(agSig, "Toggle Agent "+ag.Id, p).OnChange(func() {
					toggleAgentEnabled(s, st, ag.Id)
					st.bump(s)
				})
				design.IconButton("next", locales.AgentsInspectAgent(), false, p).OnClick(func() {
					selectAgentItem(st, ag)
					st.bump(s)
				})
			})
		})
}
