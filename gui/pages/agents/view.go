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

func trackAgents(s *state.App) {
	s.TrackSlices(protocol.SliceMaskSessions | protocol.SliceMaskBoard | protocol.SliceMaskOps)
	if s != nil && s.Store != nil && s.Store.Rev != nil {
		_ = s.Store.Rev.Get()
	}
}

// Render mounts the AI Teammates management route inside the desktop Shell.
func (st *Page) Render(s *state.App) {
	p := s.Env.Palette
	myui.Watch(func() uint64 {
		s.TrackSlices(protocol.SliceMaskSessions | protocol.SliceMaskBoard | protocol.SliceMaskOps)
		return s.Store.Rev.Get()
	}, func(_, _ uint64) {
		ensureAgentsLoaded(s, st, false)
	})
	st.mountStampWatchers(s)
	myui.Column().
		Label("agents-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				trackAgents(s)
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
					trackAgents(s)
					renderAgentsScrollBody(s, p, st)
				})
			})
		})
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
			s.Bump()
		}
	})
}

func renderAgentsScrollBody(s *state.App, p design.Palette, st *Page) {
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
	selectedAgentID := st.selectedAgentID
	createRole := st.createRole
	createRuntime := st.createRuntime

	// Merge any live session profiles not already present in the roster.
	allAgents = mergeSessionAgents(s, allAgents)

	runtimeByID := make(map[string]protocol.RuntimeInfo, len(allRuntimes))
	for _, rt := range allRuntimes {
		runtimeByID[rt.Id] = rt
	}

	var orchestrators []protocol.Agent
	var workers []protocol.Agent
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

	var readyWorkers []protocol.Agent
	var unavailableWorkers []protocol.Agent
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

	myui.Column().
		Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(24, 24, 40, 24)).
		Children(func() {
			myui.Column().
				Style(style.Width(style.Percent(100)), style.MaxWidth(920), style.Gap(24)).
				Children(func() {
					if createRole != "" {
						renderAgentCreateCard(s, p, st, createRole, createRuntime, allRuntimes)
					}

					if selectedAgentID != "" {
						for _, ag := range allAgents {
							if ag.Id == selectedAgentID {
								renderAgentQuickDetailCard(s, p, st, ag, runtimeByID[ag.Runtime], allRuntimes)
								break
							}
						}
					}

					if len(visibleOrch) == 0 && len(readyWorkers) == 0 && len(unavailableWorkers) == 0 && len(visibleTemplates) == 0 {
						design.EmptyCard(
							locales.AgentsNoMatchingTeammatesOr(),
							locales.AgentsTryClearingYourSearch(),
							locales.AgentsClearFilters(),
							"",
							func() {
								st.roleFilter = "all"
								st.templateCategory = "all"
								st.Search.Set("")
								s.Bump()
							},
							p,
						)
						return
					}

					// 1. 主助手 Section
					if len(visibleOrch) > 0 {
						renderAgentsGroupSection(locales.AgentsOrchestrators(), len(visibleOrch), nil, p, func() {
							renderAgentListCard(p, func() {
								for i, ag := range visibleOrch {
									if i > 0 {
										design.Divider(p)
									}
									renderOrchestratorRow(s, p, st, ag)
								}
							})
						})
					}

					// Keep both counts visible above the fold, even with a long roster.
					if len(visibleWorkers) > 0 {
						ready := len(readyWorkers) > 0 && (!showUnavailable || len(unavailableWorkers) == 0)
						list := readyWorkers
						if !ready {
							list = unavailableWorkers
						}
						switchGroup := func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
								group := func(text, label string, count int, isReady bool) {
									variant := design.ButtonSecondary
									if ready == isReady {
										variant = design.ButtonPrimary
									}
									design.ActionButton(text+" "+strconv.Itoa(count), variant, p).Label(label).Disabled(count == 0).OnClick(func() {
										st.showUnavailable = !isReady
										s.Bump()
									})
								}
								group(locales.AgentsWorkersReady(), "Show Ready Runtimes", len(readyWorkers), true)
								group(locales.AgentsWorkersUnavailable(), "Toggle Unavailable Runtimes", len(unavailableWorkers), false)
							})
						}
						renderAgentsGroupSection(locales.AgentsWorkers(), len(visibleWorkers), switchGroup, p, func() {
							renderAgentListCard(p, func() {
								for i, ag := range list {
									if i > 0 {
										design.Divider(p)
									}
									renderWorkerRow(s, p, st, ag, runtimeByID[ag.Runtime], ready)
								}
							})
						})
					}

					// 4. Expandable 开箱即用的模板 14 Gallery
					if len(allTemplates) > 0 {
						renderTemplatesGallerySection(s, p, st, matchedTemplates, visibleTemplates, templatesOpen || needle != "", templateCategory, allRuntimes)
					}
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
				design.SegmentedControl([]design.SegmentedOption{
					{ID: "all", Label: locales.CommonAll(), TestLabel: "Role All", Count: total},
					{ID: "orchestrator", Label: locales.AgentsOrchestrators(), TestLabel: "Role Orchestrators", Count: orchCount},
					{ID: "worker", Label: locales.AgentsWorkers(), TestLabel: "Role Workers", Count: workerCount},
				}, roleFilter, func(next string) {
					st.roleFilter = next
					st.showUnavailable = false
					s.Bump()
				}, p)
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
						s.Bump()
					})
					create := func(role string) {
						st.createRole = role
						st.createName.Set("")
						st.createDuty.Set("")
						s.Bump()
					}
					menu.Item("add", locales.AgentsNewOrchestrator(), "", false, func() { create("orchestrator") })
					menu.Item("add", locales.AgentsNewWorker(), "", false, func() { create("worker") })
				})
			})
		})
}

func renderAgentsGroupSection(title string, count int, action func(), p design.Palette, body func()) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.PaddingX(2), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				design.Text(title, design.RoleMuted, p)
				if count > 0 {
					design.CountPill(strconv.Itoa(count), false, p)
				}
			})
			if action != nil {
				action()
			}
		})
		if body != nil {
			body()
		}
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
					s.Bump()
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
					s.Bump()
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
					s.Bump()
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

			// Right actions: ToggleSwitch + > chevron
			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(8)).Children(func() {
				design.ToggleSwitch(ag.Enabled, "Toggle Agent "+ag.Id, func() {
					toggleAgentEnabled(s, st, ag.Id)
					s.Bump()
				}, p)
				design.IconButton("next", locales.AgentsInspectAgent(), false, p).OnClick(func() {
					selectAgentItem(st, ag)
					s.Bump()
				})
			})
		})
}
