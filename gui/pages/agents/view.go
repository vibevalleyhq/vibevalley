package agents

import (
	"net/url"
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
				allAgents := slices.Clone(st.agents)
				roleFilter := st.roleFilter
				if roleFilter == "" {
					roleFilter = "all"
				}
				allAgents = mergeSessionAgents(s, allAgents)
				orchCount, workerCount := 0, 0
				for _, ag := range allAgents {
					if ag.Role == protocol.AgentRoleOrchestrator {
						orchCount++
					} else {
						workerCount++
					}
				}
				renderAgentsToolbar(s, p, st, roleFilter, orchCount+workerCount, orchCount, workerCount)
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
	allTemplates       []protocol.AgentTemplate
	allRuntimes        []protocol.RuntimeInfo
	runtimeByID        map[string]protocol.RuntimeInfo
	visibleOrch        []protocol.Agent
	visibleWorkers     []protocol.Agent
	readyWorkers       []protocol.Agent
	unavailableWorkers []protocol.Agent
	workersReadyMode   bool
	matchedTemplates   []protocol.AgentTemplate
	visibleTemplates   []protocol.AgentTemplate
	needle             string
	templatesOpen      bool
	templateCategory   string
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
			st.bump(s)
		}
	})
}

func renderAgentsScrollBody(s *state.App, p design.Palette, st *Page) {
	snapMemo := myui.NewMemoFunc(func() agentsBodySnap {
		st.track(s)
		allAgents := slices.Clone(st.agents)
		allTemplates := slices.Clone(st.templates)
		allRuntimes := slices.Clone(st.runtimes)
		roleFilter := st.roleFilter
		if roleFilter == "" {
			roleFilter = "all"
		}
		showUnavailable := st.showUnavailable
		templatesOpen := st.templatesOpen
		templateCategory := st.templateCategory
		if templateCategory == "" {
			templateCategory = "all"
		}
		allAgents = mergeSessionAgents(s, allAgents)

		runtimeByID := make(map[string]protocol.RuntimeInfo, len(allRuntimes))
		for _, rt := range allRuntimes {
			runtimeByID[rt.Id] = rt
		}

		var orchestrators, workers []protocol.Agent
		for _, ag := range allAgents {
			if ag.Role == protocol.AgentRoleOrchestrator {
				orchestrators = append(orchestrators, ag)
			} else {
				workers = append(workers, ag)
			}
		}

		needle := strings.ToLower(strings.TrimSpace(st.Search.Get()))
		visibleOrch := filterAgentsByQuery(orchestrators, runtimeByID, needle)
		if roleFilter == "worker" {
			visibleOrch = nil
		}
		visibleWorkers := filterAgentsByQuery(workers, runtimeByID, needle)
		if roleFilter == "orchestrator" {
			visibleWorkers = nil
		}

		var readyWorkers, unavailableWorkers []protocol.Agent
		for _, ag := range visibleWorkers {
			if ag.Enabled && isAgentRuntimeReady(ag, runtimeByID) {
				readyWorkers = append(readyWorkers, ag)
			} else {
				unavailableWorkers = append(unavailableWorkers, ag)
			}
		}

		matchedTemplates := filterTemplatesByRoleAndQuery(allTemplates, roleFilter, needle)
		visibleTemplates := matchedTemplates
		if templateCategory != "all" {
			filtered := make([]protocol.AgentTemplate, 0, len(matchedTemplates))
			for _, tpl := range matchedTemplates {
				if string(templateCategoryOf(tpl)) == templateCategory {
					filtered = append(filtered, tpl)
				}
			}
			visibleTemplates = filtered
		}

		workersReadyMode := len(readyWorkers) > 0 && (!showUnavailable || len(unavailableWorkers) == 0)
		isEmpty := len(visibleOrch) == 0 && len(readyWorkers) == 0 && len(unavailableWorkers) == 0 && len(visibleTemplates) == 0
		return agentsBodySnap{
			allAgents:          allAgents,
			allTemplates:       allTemplates,
			allRuntimes:        allRuntimes,
			runtimeByID:        runtimeByID,
			visibleOrch:        visibleOrch,
			visibleWorkers:     visibleWorkers,
			readyWorkers:       readyWorkers,
			unavailableWorkers: unavailableWorkers,
			workersReadyMode:   workersReadyMode,
			matchedTemplates:   matchedTemplates,
			visibleTemplates:   visibleTemplates,
			needle:             needle,
			templatesOpen:      templatesOpen,
			templateCategory:   templateCategory,
			selectedAgentID:    st.selectedAgentID,
			createRole:         st.createRole,
			createRuntime:      st.createRuntime,
			isEmpty:            isEmpty,
		}
	}, nil)

	orchRowsMemo := myui.NewMemoFunc(func() []agentRowEntry {
		snap := snapMemo.Get()
		out := make([]agentRowEntry, 0, len(snap.visibleOrch))
		for i, ag := range snap.visibleOrch {
			inst, hi := agentRowUXState(st, ag.Id)
			out = append(out, agentRowEntry{
				agent:       ag,
				showDivider: i > 0,
				installing:  inst,
				highlighted: hi,
			})
		}
		return out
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
								st.templateCategory = "all"
								st.Search.Set("")
								st.bump(s)
							},
							p,
						)
					})

					// 1. 主助手 Section
					myui.Show(func() bool {
						snap := snapMemo.Get()
						return !snap.isEmpty && len(snap.visibleOrch) > 0
					}, func() {
						myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
							myui.Dynamic(func() {
								count := len(snapMemo.Get().visibleOrch)
								myui.Row().Style(style.Width(style.Percent(100)), style.PaddingX(2), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
									myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
										design.Text(locales.AgentsOrchestrators(), design.RoleMuted, p)
										if count > 0 {
											design.CountPill(strconv.Itoa(count), false, p)
										}
									})
								})
							})
							renderAgentListCard(p, func() {
								myui.ForStore(orchRowsMemo, func(r agentRowEntry) string { return r.agent.Id }, func(row *myui.Store[agentRowEntry]) {
									showDiv := row.Select(func(r *agentRowEntry) bool { return r.showDivider })
									myui.Show(showDiv.Get, func() { design.Divider(p) })
									myui.Dynamic(func() {
										cur := row.Get()
										renderOrchestratorRow(s, p, st, cur.agent)
									})
								})
							})
						})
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

					// 4. Expandable 开箱即用的模板 Gallery
					myui.Show(func() bool {
						snap := snapMemo.Get()
						return !snap.isEmpty && len(snap.allTemplates) > 0
					}, func() {
						myui.Dynamic(func() {
							snap := snapMemo.Get()
							renderTemplatesGallerySection(s, p, st, snap.matchedTemplates, snap.visibleTemplates, snap.templatesOpen || snap.needle != "", snap.templateCategory, snap.allRuntimes)
						})
					})
				})
		})
}

func renderAgentsToolbar(s *state.App, p design.Palette, st *Page, roleFilter string, total, orchCount, workerCount int) {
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
			// Left: 队友 | 全部 N / 主助手 1 / 执行角色 M
			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(10)).Children(func() {
				design.Text(locales.AgentsTeammates(), design.RoleHeading, p, style.SingleLine(true))
				myui.Box().Style(style.Width(1), style.Height(16), style.Background(p.Line))
				roleOpts := []design.SegmentedOption{
					{ID: "all", Label: locales.CommonAll(), TestLabel: "Role All", Count: total},
					{ID: "orchestrator", Label: locales.AgentsOrchestrators(), TestLabel: "Role Orchestrators", Count: orchCount},
					{ID: "worker", Label: locales.AgentsWorkers(), TestLabel: "Role Workers", Count: workerCount},
				}
				roleSel := myui.NewSignal(max(0, slices.IndexFunc(roleOpts, func(o design.SegmentedOption) bool { return o.ID == roleFilter })))
				design.Segmented(roleSel, roleOpts, false, p).OnChange(func() {
					st.roleFilter = roleOpts[roleSel.Peek()].ID
					st.showUnavailable = false
					st.bump(s)
				})
			})

			// One entry for adding a teammate from a template or a role.
			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(8)).Children(func() {
				myui.Box().Style(style.Width(212)).Children(func() {
					design.SearchField(st.Search, locales.AgentsSearchCodeNameDuty(), p)
				})

				menu := design.Menu(myui.NewSignal(false), p)
				menu.Trigger.Label(locales.RosterAdd()).Style(style.Height(28), style.PaddingX(10), style.Align(style.Center), style.Justify(style.Center), style.Radius(design.DefaultRadii.MD), style.Background(p.Accent), style.Hover(style.Background(p.AccentHover)), style.Cursor(style.CursorPointer)).Children(func() {
					design.Text(locales.RosterAdd(), design.RoleBody, p, style.TextColor(p.OnAccent))
				})
				menu.Popup(220, func() {
					menu.Item("folder", locales.AgentsTemplates(), "", false, func() {
						st.templatesOpen = !st.templatesOpen
						st.bump(s)
					})
					create := func(role string) {
						st.createRole = role
						st.createName.Set("")
						st.createDuty.Set("")
						st.bump(s)
					}
					menu.Item("add", locales.AgentsNewOrchestrator(), "", false, func() { create("orchestrator") })
					menu.Item("add", locales.AgentsNewWorker(), "", false, func() { create("worker") })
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

func renderOrchestratorRow(s *state.App, p design.Palette, st *Page, ag protocol.Agent) {
	isDefault := ag.Id == "orchestrator" || ag.Code == "O-01"
	duty := ag.Duty
	if duty == "" {
		duty = locales.AgentsUnderstandsGoalsPlansWork()
	}
	summary := ag.Model
	if summary == "" {
		summary = locales.AgentsAlwaysOn()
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
			// Clickable main identity section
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
					design.AgentAvatar(ag.Code+" "+ag.Name, "avatar-orchestrator", 34, p)
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							renderAgentCodeMono(ag.Code, p)
							design.Text(ag.Name, design.RoleBody, p, style.SingleLine(true))
							renderAgentModeLabel(s, ag.Mode, p)
							renderAgentStatusTag(s, p, st, ag.Id)
							if isDefault {
								myui.Box().Style(
									style.Radius(999),
									style.Background(p.Hover),
									style.PaddingX(7),
									style.PaddingY(1),
								).Children(func() {
									design.Text(locales.CommonDefault(), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
								})
							}
						})
						design.Text(duty, design.RoleMuted, p, style.SingleLine(true))
						renderAgentCapabilityPills(s, p, ag)
					})
				})

			// Runtime / always-on pill column (136px fixed width matching agents-light.png)
			myui.Row().Style(style.Width(136), style.NoShrink(true), style.Align(style.Center)).Children(func() {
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
					design.StatusDot(6, p.Leaf)
					design.Text(summary, design.RoleMuted, p, style.SingleLine(true))
				})
			})

			// Right actions: chat + lock + chevron
			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(6)).Children(func() {
				design.IconButton("chat", locales.AgentsChatWithOrchestrator(), false, p).OnClick(func() {
					if s != nil {
						s.Navigate("/channels?dm=" + url.QueryEscape(ag.Id))
					}
				})
				myui.Box().Style(style.Width(24), style.Height(24), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					design.Icon("lock", 13, p.Faint)
				})
				design.IconButton("next", locales.AgentsInspectOrchestrator(), false, p).OnClick(func() {
					selectAgentItem(st, ag)
					st.bump(s)
				})
			})
		})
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
