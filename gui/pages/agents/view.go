package agents

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	guiui "vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// Render mounts the AI Teammates management route inside the desktop Shell.
func (st *Page) Render(s *shell.Shell) {
	p := s.Env.Palette
	myui.Column().
		Label("agents-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				trackSignals(s)
				ensureAgentsLoaded(s, st, false)
				st.mu.Lock()
				allAgents := slices.Clone(st.agents)
				roleFilter := st.roleFilter
				if roleFilter == "" {
					roleFilter = "all"
				}
				st.mu.Unlock()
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
					trackSignals(s)
					renderAgentsScrollBody(s, p, st)
				})
			})
		})
}

func renderAgentsScrollBody(s *shell.Shell, p components.Palette, st *Page) {
	ensureAgentsLoaded(s, st, false)

	st.mu.Lock()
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
	st.mu.Unlock()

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
		if isAgentRuntimeReady(ag, runtimeByID) {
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
								renderAgentQuickDetailCard(s, p, st, ag, runtimeByID[ag.Runtime])
								break
							}
						}
					}

					if len(visibleOrch) == 0 && len(readyWorkers) == 0 && len(unavailableWorkers) == 0 && len(visibleTemplates) == 0 {
						components.EmptyCard(
							locales.AgentsNoMatchingTeammatesOr(),
							locales.AgentsTryClearingYourSearch(),
							locales.AgentsClearFilters(),
							"",
							func() {
								st.mu.Lock()
								st.roleFilter = "all"
								st.templateCategory = "all"
								st.mu.Unlock()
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
										components.Divider(p)
									}
									renderOrchestratorRow(s, p, st, ag)
								}
							})
						})
					}

					// 2. 执行角色 Section (Ready Workers)
					if len(readyWorkers) > 0 {
						renderAgentsGroupSection(locales.AgentsWorkers(), len(readyWorkers), nil, p, func() {
							renderAgentListCard(p, func() {
								for i, ag := range readyWorkers {
									if i > 0 {
										components.Divider(p)
									}
									renderWorkerRow(s, p, st, ag, runtimeByID[ag.Runtime], true)
								}
							})
						})
					}

					// 3. Collapsible 未就绪环境 Section
					if len(unavailableWorkers) > 0 {
						expanded := showUnavailable || len(readyWorkers) == 0 || needle != ""
						toggleLabel := locales.AgentsShow()
						toggleIcon := "next"
						if expanded {
							toggleLabel = locales.AgentsHide()
							toggleIcon = "collapse"
						}
						toggleBtn := func() {
							myui.ButtonBase().
								Label("Toggle Unavailable Runtimes").
								Style(
									style.Direction(style.Horizontal),
									style.Height(24),
									style.PaddingX(8),
									style.Gap(4),
									style.Align(style.Center),
									style.Radius(components.DefaultRadii.MD),
									style.Hover(style.Background(p.Hover)),
									style.Cursor(style.CursorPointer),
								).
								OnClick(func() {
									st.mu.Lock()
									st.showUnavailable = !st.showUnavailable
									st.mu.Unlock()
									s.Bump()
								}).
								Children(func() {
									components.Icon(toggleIcon, 11.5, p.Muted)
									myui.Text(toggleLabel).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.FontWeight(400),
										style.TextColor(p.Ink),
										style.SingleLine(true),
									)
								})
						}

						renderAgentsGroupSection(locales.AgentsUnavailableRuntimes(), len(unavailableWorkers), toggleBtn, p, func() {
							if expanded {
								renderAgentListCard(p, func() {
									for i, ag := range unavailableWorkers {
										if i > 0 {
											components.Divider(p)
										}
										renderWorkerRow(s, p, st, ag, runtimeByID[ag.Runtime], false)
									}
								})
							}
						})
					}

					// 4. Expandable 开箱即用的模板 14 Gallery
					if len(allTemplates) > 0 {
						renderTemplatesGallerySection(s, p, st, matchedTemplates, visibleTemplates, templatesOpen || needle != "", templateCategory, allRuntimes)
					}
				})
		})
}

func renderAgentsToolbar(s *shell.Shell, p components.Palette, st *Page, roleFilter string, total, orchCount, workerCount int) {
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
				myui.Text(locales.AgentsTeammates()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(14),
					style.FontWeight(600),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
				myui.Box().Style(style.Width(1), style.Height(16), style.Background(p.Line))
				guiui.SegmentedTabs([]guiui.LabeledSegment{
					{ID: "all", Display: locales.CommonAll(), TestLabel: "Role All", Count: total},
					{ID: "orchestrator", Display: locales.AgentsOrchestrators(), TestLabel: "Role Orchestrators", Count: orchCount},
					{ID: "worker", Display: locales.AgentsWorkers(), TestLabel: "Role Workers", Count: workerCount},
				}, roleFilter, false, func(next string) {
					st.mu.Lock()
					st.roleFilter = next
					st.mu.Unlock()
					s.Bump()
				}, p)
			})

			// Right: Search + 模板库 + 新建主助手 + 新建执行角色 (olive primary)
			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(8)).Children(func() {
				myui.Box().Style(style.Width(212)).Children(func() {
					components.SearchField(st.Search, locales.AgentsSearchCodeNameDuty(), p)
				})

				renderToolbarGhostButton("folder", locales.AgentsTemplates(), "Open Templates", p, func() {
					st.mu.Lock()
					st.templatesOpen = !st.templatesOpen
					st.mu.Unlock()
					s.Bump()
				})

				renderToolbarGhostButton("add", locales.AgentsNewOrchestrator(), "New Orchestrator", p, func() {
					st.mu.Lock()
					st.createRole = "orchestrator"
					st.mu.Unlock()
					st.createName.Set("")
					st.createDuty.Set("")
					s.Bump()
				})

				myui.ButtonBase().
					Label("New Worker").
					Style(
						style.Direction(style.Horizontal),
						style.Height(28),
						style.PaddingX(10),
						style.Gap(5),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Accent),
						style.Hover(style.Background(p.AccentHover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						st.mu.Lock()
						st.createRole = "worker"
						st.mu.Unlock()
						st.createName.Set("")
						st.createDuty.Set("")
						s.Bump()
					}).
					Children(func() {
						components.Icon("add", 13, p.OnAccent)
						myui.Text(locales.AgentsNewWorker()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(500),
							style.TextColor(p.OnAccent),
							style.SingleLine(true),
						)
					})
			})
		})
}

func renderToolbarGhostButton(iconName, display, a11yLabel string, p components.Palette, onClick func()) {
	myui.ButtonBase().
		Label(a11yLabel).
		Style(
			style.Direction(style.Horizontal),
			style.Height(28),
			style.PaddingX(9),
			style.Gap(5),
			style.NoShrink(true),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Background(style.Transparent),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(onClick).
		Children(func() {
			if iconName != "" {
				components.Icon(iconName, 13, p.Muted)
			}
			myui.Text(display).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12.5),
				style.FontWeight(400),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
		})
}

func renderAgentsGroupSection(title string, count int, action func(), p components.Palette, body func()) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.PaddingX(2), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				myui.Text(title).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(p.Muted),
				)
				if count > 0 {
					guiui.CountPill(count, p)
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

func renderAgentListCard(p components.Palette, body func()) {
	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.Radius(12),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Overflow(style.Clip),
	).Children(body)
}

func renderOrchestratorRow(s *shell.Shell, p components.Palette, st *Page, ag protocol.Agent) {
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
					components.AgentAvatar(ag.Code+" "+ag.Name, "avatar-orchestrator", 34, p)
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							renderAgentCodeMono(ag.Code, p)
							myui.Text(ag.Name).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13.5),
								style.FontWeight(500),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
							renderAgentModeLabel(s, ag.Mode, p)
							renderAgentStatusTag(s, p, st, ag.Id)
							if isDefault {
								myui.Box().Style(
									style.Radius(999),
									style.Background(p.Hover),
									style.PaddingX(7),
									style.PaddingY(1),
								).Children(func() {
									myui.Text(locales.CommonDefault()).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(10.5),
										style.FontWeight(400),
										style.TextColor(p.Muted),
										style.SingleLine(true),
									)
								})
							}
						})
						myui.Text(duty).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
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
					style.Radius(components.DefaultRadii.MD),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).Children(func() {
					components.StatusDot(6, p.Leaf)
					myui.Text(summary).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11.5),
						style.FontWeight(500),
						style.TextColor(p.Muted),
						style.SingleLine(true),
					)
				})
			})

			// Right actions: chat + lock + chevron
			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(6)).Children(func() {
				components.IconButton("chat", locales.AgentsChatWithOrchestrator(), false, p).OnClick(func() {
					if st.OnOpenChat != nil {
						st.OnOpenChat(s, ag.Id)
					}
				})
				myui.Box().Style(style.Width(24), style.Height(24), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					components.Icon("lock", 13, p.Faint)
				})
				components.IconButton("next", locales.AgentsInspectOrchestrator(), false, p).OnClick(func() {
					selectAgentItem(st, ag)
					s.Bump()
				})
			})
		})
}

func renderWorkerRow(s *shell.Shell, p components.Palette, st *Page, ag protocol.Agent, rt protocol.RuntimeInfo, ready bool) {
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
					components.AgentAvatar(ag.Name, avatarHint, 34, p)
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							renderAgentCodeMono(ag.Code, p)
							myui.Text(ag.Name).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13.5),
								style.FontWeight(500),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
							renderAgentModeLabel(s, ag.Mode, p)
							renderAgentStatusTag(s, p, st, ag.Id)
							if !ag.Enabled {
								myui.Box().Style(
									style.Radius(999),
									style.Background(p.Hover),
									style.PaddingX(7),
									style.PaddingY(1),
								).Children(func() {
									myui.Text(locales.CommonDisabled()).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(10.5),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								})
							}
						})
						myui.Text(duty).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
						renderAgentCapabilityPills(s, p, ag)
					})
				})

			// Runtime pill column (136px width matching agents-light.png)
			myui.Row().Style(style.Width(136), style.NoShrink(true), style.Align(style.Center)).Children(func() {
				if ag.Mode != protocol.AgentExecutionModeExternal {
					myui.Row().Style(
						style.Height(24),
						style.PaddingX(8),
						style.Gap(6),
						style.Align(style.Center),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).Children(func() {
						components.StatusDot(6, dotCol)
						myui.Text(rtLabel).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.FontWeight(500),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					})
				}
			})

			// Right actions: ToggleSwitch + > chevron
			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(8)).Children(func() {
				components.ToggleSwitch(ag.Enabled, "Toggle Agent "+ag.Id, func() {
					toggleAgentEnabled(s, st, ag.Id)
					s.Bump()
				}, p)
				components.IconButton("next", locales.AgentsInspectAgent(), false, p).OnClick(func() {
					selectAgentItem(st, ag)
					s.Bump()
				})
			})
		})
}
