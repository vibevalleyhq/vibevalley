package views

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func init() {
	RegisterAgentsView(renderAgentsView)
}

type agentsViewState struct {
	loaded           bool
	loading          bool
	hasProbedModels  bool
	lastSessionsSeq  int64
	tasks            *kitcore.TaskGroup
	agents           []protocol.Agent
	templates        []protocol.AgentTemplate
	runtimes         []protocol.RuntimeInfo
	roleFilter       string // "all" | "orchestrator" | "worker"
	search           *myui.Signal[string]
	showUnavailable  bool
	templatesOpen    bool
	templateCategory string // "all" | "engineering" | "product" | "research" | "orchestration"
	selectedAgentID  string
	editSyncedID     string
	editName         *myui.Signal[string]
	editDuty         *myui.Signal[string]
	evalWantInput    *myui.Signal[string]
	issueCommentInp  *myui.Signal[string]
	activeSessionByAgent map[string]string
	confirmDeleteAgentID string
	lastActionNotice     string
	lastActionIsErr      bool
	createRole       string // "" | "orchestrator" | "worker"
	createName       *myui.Signal[string]
	createDuty       *myui.Signal[string]
	createRuntime    string
	adoptedCount     int
}

var agentsStateMu sync.Mutex

func getAgentsState(w *Workbench) *agentsViewState {
	agentsStateMu.Lock()
	defer agentsStateMu.Unlock()
	if w != nil && w.agentsState != nil {
		return w.agentsState
	}
	st := &agentsViewState{
		roleFilter:           "all",
		search:               myui.NewSignal(""),
		templateCategory:     "all",
		editName:             myui.NewSignal(""),
		editDuty:             myui.NewSignal(""),
		evalWantInput:        myui.NewSignal(""),
		issueCommentInp:      myui.NewSignal(""),
		createName:           myui.NewSignal(""),
		createDuty:           myui.NewSignal(""),
		createRuntime:        "claude",
		activeSessionByAgent: make(map[string]string),
	}
	if w != nil {
		w.agentsState = st
	}
	return st
}

func renderAgentsView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	st := getAgentsState(w)

	ensureAgentsLoaded(s, st, false)

	agentsStateMu.Lock()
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
	agentsStateMu.Unlock()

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

	needle := strings.ToLower(strings.TrimSpace(st.search.Get()))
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

	totalCount := len(orchestrators) + len(workers)

	myui.Column().
		Label("agents-view").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			renderAgentsToolbar(s, p, st, roleFilter, totalCount, len(orchestrators), len(workers))

			myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
				components.ScrollContainer(p, func() {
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
												renderAgentQuickDetailCard(w, s, p, st, ag, runtimeByID[ag.Runtime])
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
												agentsStateMu.Lock()
												st.roleFilter = "all"
												st.templateCategory = "all"
												agentsStateMu.Unlock()
												st.search.Set("")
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
													renderOrchestratorRow(w, s, p, st, ag)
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
													agentsStateMu.Lock()
													st.showUnavailable = !st.showUnavailable
													agentsStateMu.Unlock()
													s.Bump()
												}).
												Children(func() {
													components.Icon(toggleIcon, 11.5, p.Muted)
													myui.Text(toggleLabel).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(12),
														style.FontWeight(400),
														style.TextColor(p.Ink),
														style.NoWrap(true),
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
				})
			})
		})
}

func renderAgentsToolbar(s *shell.Shell, p components.Palette, st *agentsViewState, roleFilter string, total, orchCount, workerCount int) {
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
					style.NoWrap(true),
				)
				myui.Box().Style(style.Width(1), style.Height(16), style.Background(p.Line))
				segmentedTabs([]labeledSegment{
					{ID: "all", Display: locales.CommonAll(), TestLabel: "Role All", Count: total},
					{ID: "orchestrator", Display: locales.AgentsOrchestrators(), TestLabel: "Role Orchestrators", Count: orchCount},
					{ID: "worker", Display: locales.AgentsWorkers(), TestLabel: "Role Workers", Count: workerCount},
				}, roleFilter, false, func(next string) {
					agentsStateMu.Lock()
					st.roleFilter = next
					agentsStateMu.Unlock()
					s.Bump()
				}, p)
			})

			// Right: Search + 模板库 + 新建主助手 + 新建执行角色 (olive primary)
			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(8)).Children(func() {
				myui.Box().Style(style.Width(212)).Children(func() {
					components.SearchField(st.search, locales.AgentsSearchCodeNameDuty(), p)
				})

				renderToolbarGhostButton("folder", locales.AgentsTemplates(), "Open Templates", p, func() {
					agentsStateMu.Lock()
					st.templatesOpen = !st.templatesOpen
					agentsStateMu.Unlock()
					s.Bump()
				})

				renderToolbarGhostButton("add", locales.AgentsNewOrchestrator(), "New Orchestrator", p, func() {
					agentsStateMu.Lock()
					st.createRole = "orchestrator"
					agentsStateMu.Unlock()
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
						agentsStateMu.Lock()
						st.createRole = "worker"
						agentsStateMu.Unlock()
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
							style.NoWrap(true),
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
				style.NoWrap(true),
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
					countPill(count, p)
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

func renderOrchestratorRow(w *Workbench, s *shell.Shell, p components.Palette, st *agentsViewState, ag protocol.Agent) {
	isDefault := ag.Id == "orchestrator" || ag.Code == "O-01"
	duty := ag.Duty
	if duty == "" {
		duty = locales.AgentsUnderstandsGoalsPlansWork()
	}
	summary := ag.Model
	if summary == "" {
		summary = locales.AgentsAlwaysOn()
	}

	myui.Row().
		Label("agent-row-"+ag.Id).
		Style(
			style.Width(style.Percent(100)),
			style.MinHeight(56),
			style.Padding(10, 16, 10, 16),
			style.Gap(14),
			style.Align(style.Center),
			style.Hover(style.Background(p.Hover)),
		).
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
								style.NoWrap(true),
							)
							renderAgentModeLabel(s, ag.Mode, p)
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
										style.NoWrap(true),
									)
								})
							}
						})
						myui.Text(duty).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Muted),
							style.NoWrap(true),
						)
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
						style.NoWrap(true),
					)
				})
			})

			// Right actions: chat + lock + chevron
			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(6)).Children(func() {
				components.IconButton("chat", locales.AgentsChatWithOrchestrator(), false, p).OnClick(func() {
					openOrchestratorChat(w, s, ag.Id)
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

func renderWorkerRow(s *shell.Shell, p components.Palette, st *agentsViewState, ag protocol.Agent, rt protocol.RuntimeInfo, ready bool) {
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

	myui.Row().
		Label("agent-row-"+ag.Id).
		Style(
			style.Width(style.Percent(100)),
			style.MinHeight(56),
			style.Padding(10, 16, 10, 16),
			style.Gap(14),
			style.Align(style.Center),
			style.Hover(style.Background(p.Hover)),
		).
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
								style.NoWrap(true),
							)
							renderAgentModeLabel(s, ag.Mode, p)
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
										style.NoWrap(true),
									)
								})
							}
						})
						myui.Text(duty).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Muted),
							style.NoWrap(true),
						)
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
							style.NoWrap(true),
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

func renderAgentQuickDetailCard(w *Workbench, s *shell.Shell, p components.Palette, st *agentsViewState, ag protocol.Agent, rt protocol.RuntimeInfo) {
	rtName := rt.Preset.Label
	if rtName == "" {
		rtName = ag.Runtime
	}
	isDefaultOrch := ag.Id == "orchestrator" || ag.Code == "O-01"
	agentsStateMu.Lock()
	confirmDel := st.confirmDeleteAgentID == ag.Id
	agentsStateMu.Unlock()
	myui.Column().
		Label("agent-detail-card").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(16),
			style.Gap(12),
			style.Radius(12),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
					components.AgentAvatar(ag.Name, agentAvatarHint(ag), 32, p)
					myui.Column().Style(style.Gap(2)).Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							renderAgentCodeMono(ag.Code, p)
							myui.Text(ag.Name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(14), style.FontWeight(600), style.TextColor(p.Ink))
							components.PillBadge(rtName, p)
						})
						myui.Text(ag.Duty).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
					})
				})
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					components.ActionButtonWithIcon("chat", locales.AgentsChat(), components.ButtonSecondary, p).OnClick(func() {
						openAgentDirectChannel(w, s, ag.Id)
					})
					components.ActionButtonWithIcon("refresh", locales.AgentsRefreshRuntime(), components.ButtonSecondary, p).OnClick(func() {
						var callErr error
						if s.Bridge != nil && ag.Runtime != "" {
							_, callErr = s.Bridge.Call(context.Background(), protocol.EndpointRuntimeRefresh.Op(), protocol.RuntimeRefreshInput{Id: ag.Runtime})
						}
						agentsStateMu.Lock()
						if callErr != nil {
							st.lastActionNotice = locales.ChannelsError() + ": " + callErr.Error()
							st.lastActionIsErr = true
						} else {
							st.lastActionNotice = locales.AgentsRuntimeRefreshTriggered()
							st.lastActionIsErr = false
						}
						agentsStateMu.Unlock()
						s.Bump()
					})
					if !isDefaultOrch {
						if confirmDel {
							components.ActionButton(locales.CommonConfirmDelete(), components.ButtonDanger, p).Label("agent-delete-confirm").OnClick(func() {
								deleteAgentByID(s, st, ag.Id)
								s.Bump()
							})
							components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).Label("agent-delete-cancel").OnClick(func() {
								agentsStateMu.Lock()
								st.confirmDeleteAgentID = ""
								agentsStateMu.Unlock()
								s.Bump()
							})
						} else {
							components.ActionButton(locales.CommonDelete(), components.ButtonDanger, p).Label("agent-delete").OnClick(func() {
								agentsStateMu.Lock()
								st.confirmDeleteAgentID = ag.Id
								agentsStateMu.Unlock()
								s.Bump()
							})
						}
					}
					components.IconButton("close", locales.AgentsCloseDetail(), false, p).OnClick(func() {
						agentsStateMu.Lock()
						st.selectedAgentID = ""
						st.confirmDeleteAgentID = ""
						agentsStateMu.Unlock()
						s.Bump()
					})
				})
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
				nInp := components.TextField(st.editName, locales.AgentsName(), p)
				nInp.Style(style.Width(200), style.Height(30))
				dInp := components.TextField(st.editDuty, locales.AgentsDuty(), p)
				dInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30))
				components.ActionButton(locales.CommonSave2(), components.ButtonPrimary, p).OnClick(func() {
					updated := ag
					if nm := strings.TrimSpace(st.editName.Get()); nm != "" {
						updated.Name = nm
					}
					updated.Duty = strings.TrimSpace(st.editDuty.Get())
					updateAgentProfile(s, st, updated)
					s.Bump()
				})
			})

			// Live workspace session, approval, eval, and assigned-issue controls.
			renderAgentSessionAndIssueOps(w, s, p, st, ag)

			if len(ag.Tags) > 0 {
				myui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
					for _, tag := range ag.Tags {
						components.PillBadge(tag, p)
					}
				})
			}
		})
}

func openAgentDirectChannel(w *Workbench, s *shell.Shell, agentID string) {
	if agentID == "" {
		agentID = "orchestrator"
	}
	if s.Bridge != nil {
		if reply, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelDirectCreate.Op(), protocol.ChannelDirectCreateInput{Agent: agentID}); err == nil && len(reply.Payload) > 0 {
			var chID string
			if json.Unmarshal(reply.Payload, &chID) == nil && strings.TrimSpace(chID) != "" {
				w.mu.Lock()
				w.SelectedChannelID = strings.TrimSpace(chID)
				w.mu.Unlock()
				s.Navigate("/channels/" + strings.TrimSpace(chID))
				return
			}
		}
	}
	s.Navigate("/channels")
}

func renderAgentSessionAndIssueOps(w *Workbench, s *shell.Shell, p components.Palette, st *agentsViewState, ag protocol.Agent) {
	agentsStateMu.Lock()
	sessID := st.activeSessionByAgent[ag.Id]
	notice := st.lastActionNotice
	noticeIsErr := st.lastActionIsErr
	agentsStateMu.Unlock()

	if sessID == "" && s.Bridge != nil && s.Bridge.Sessions() != nil {
		for _, sv := range s.Bridge.Sessions().Sessions {
			if sv.Profile != nil && *sv.Profile == ag.Id {
				sessID = sv.Id
				break
			}
		}
	}
	targetIssueID := ""
	if s.Bridge != nil && s.Bridge.Board() != nil {
		for _, iss := range s.Bridge.Board().Issues {
			if (iss.AssignedAgent != nil && *iss.AssignedAgent == ag.Id) || targetIssueID == "" {
				targetIssueID = iss.Id
				if iss.AssignedAgent != nil && *iss.AssignedAgent == ag.Id {
					break
				}
			}
		}
	}

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8), style.PaddingTop(6), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).Children(func() {
		// Workspace session lifecycle + approval buttons
		myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
			components.ActionButtonWithIcon("terminal", locales.AgentsOpenWorkspace(), components.ButtonSecondary, p).OnClick(func() {
				if s.Bridge != nil {
					prof := ag.Id
					title := ag.Name
					req := protocol.SessionOpenWorkspaceInput{
						Runtime: ag.Runtime,
						Profile: &prof,
						Title:   &title,
					}
					reply, err := s.Bridge.Call(context.Background(), protocol.EndpointSessionOpenWorkspace.Op(), req)
					if err != nil {
						agentsStateMu.Lock()
						st.lastActionNotice = locales.ChannelsError() + ": " + err.Error()
						st.lastActionIsErr = true
						agentsStateMu.Unlock()
					} else if len(reply.Payload) > 0 {
						var ws protocol.SessionWorkspace
						if json.Unmarshal(reply.Payload, &ws) == nil && ws.Id != "" {
							agentsStateMu.Lock()
							if st.activeSessionByAgent == nil {
								st.activeSessionByAgent = make(map[string]string)
							}
							st.activeSessionByAgent[ag.Id] = ws.Id
							st.lastActionNotice = locales.AgentsOpenedSession() + ws.Id
							st.lastActionIsErr = false
							agentsStateMu.Unlock()
						}
					}
				}
				s.Bump()
			})

			components.ActionButtonWithIcon("stop", locales.AgentsStopSession(), components.ButtonSecondary, p).OnClick(func() {
				if sessID == "" {
					return
				}
				var callErr error
				if s.Bridge != nil {
					_, callErr = s.Bridge.Call(context.Background(), protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: sessID})
				}
				agentsStateMu.Lock()
				if callErr != nil {
					st.lastActionNotice = locales.ChannelsError() + ": " + callErr.Error()
					st.lastActionIsErr = true
				} else {
					st.lastActionNotice = locales.AgentsStopSignalSent()
					st.lastActionIsErr = false
				}
				agentsStateMu.Unlock()
				s.Bump()
			})

			components.ActionButtonWithIcon("close", locales.AgentsCloseWorkspace(), components.ButtonGhost, p).OnClick(func() {
				if sessID == "" {
					return
				}
				var callErr error
				if s.Bridge != nil {
					_, callErr = s.Bridge.Call(context.Background(), protocol.EndpointSessionCloseWorkspace.Op(), protocol.SessionCloseWorkspaceInput{Id: sessID})
				}
				agentsStateMu.Lock()
				if callErr != nil {
					st.lastActionNotice = locales.ChannelsError() + ": " + callErr.Error()
					st.lastActionIsErr = true
				} else {
					delete(st.activeSessionByAgent, ag.Id)
					st.lastActionNotice = locales.AgentsWorkspaceClosed()
					st.lastActionIsErr = false
				}
				agentsStateMu.Unlock()
				s.Bump()
			})

			components.ActionButtonWithIcon("check", locales.AgentsApproveTool(), components.ButtonSecondary, p).OnClick(func() {
				if sessID == "" || s.Bridge == nil {
					return
				}
				listReply, listErr := s.Bridge.Call(context.Background(), protocol.EndpointSessionApprovalList.Op(), protocol.SessionApprovalListInput{Id: &sessID})
				if listErr != nil {
					agentsStateMu.Lock()
					st.lastActionNotice = locales.ChannelsError() + ": " + listErr.Error()
					st.lastActionIsErr = true
					agentsStateMu.Unlock()
					s.Bump()
					return
				}
				var approvals []protocol.SessionApproval
				if err := json.Unmarshal(listReply.Payload, &approvals); err != nil || len(approvals) == 0 || approvals[0].TaskId == "" || approvals[0].ToolCallId == "" {
					agentsStateMu.Lock()
					st.lastActionNotice = locales.ChannelsError()
					st.lastActionIsErr = true
					agentsStateMu.Unlock()
					s.Bump()
					return
				}
				ap := approvals[0]
				targetSessID := sessID
				if ap.Id != "" {
					targetSessID = ap.Id
				}
				_, resolveErr := s.Bridge.Call(context.Background(), protocol.EndpointSessionApprovalResolve.Op(), protocol.SessionApprovalResolveInput{
					Id:         targetSessID,
					TaskId:     ap.TaskId,
					ToolCallId: ap.ToolCallId,
					Approved:   true,
				})
				agentsStateMu.Lock()
				if resolveErr != nil {
					st.lastActionNotice = locales.ChannelsError() + ": " + resolveErr.Error()
					st.lastActionIsErr = true
				} else {
					st.lastActionNotice = locales.AgentsApprovalResolved()
					st.lastActionIsErr = false
				}
				agentsStateMu.Unlock()
				s.Bump()
			})
		})

		// Eval creation row
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
			eInp := components.TextField(st.evalWantInput, locales.AgentsRecordSessionEvalExpectation(), p)
			eInp.Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.FontSize(12))
			components.ActionButton(locales.AgentsCreateEval(), components.ButtonSecondary, p).OnClick(func() {
				if sessID == "" {
					return
				}
				want := strings.TrimSpace(st.evalWantInput.Get())
				if want == "" {
					want = ag.Name + " check"
				}
				var callErr error
				if s.Bridge != nil {
					_, callErr = s.Bridge.Call(context.Background(), protocol.EndpointSessionEvalCreate.Op(), protocol.SessionEvalRequest{
						Id:   &sessID,
						On:   protocol.JsNumber(1),
						Want: want,
					})
				}
				if callErr != nil {
					agentsStateMu.Lock()
					st.lastActionNotice = locales.BoardCreateFailed() + callErr.Error()
					st.lastActionIsErr = true
					agentsStateMu.Unlock()
					s.Bump()
					return
				}
				st.evalWantInput.Set("")
				agentsStateMu.Lock()
				st.lastActionNotice = locales.AgentsEvalCaseCreated()
				st.lastActionIsErr = false
				agentsStateMu.Unlock()
				s.Bump()
			})
		})

		// Quick issue comment & status transition row
		if targetIssueID != "" {
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
				cInp := components.TextField(st.issueCommentInp, locales.AgentsCommentOnAssignedIssue(), p)
				cInp.Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.FontSize(12))
				components.ActionButton(locales.AgentsComment(), components.ButtonSecondary, p).OnClick(func() {
					txt := strings.TrimSpace(st.issueCommentInp.Get())
					if txt == "" {
						return
					}
					var callErr error
					if s.Bridge != nil {
						_, callErr = s.Bridge.Call(context.Background(), protocol.EndpointIssueCommentCreate.Op(), protocol.IssueCommentCreateInput{
							Id:   targetIssueID,
							Text: txt,
						})
					}
					if callErr != nil {
						agentsStateMu.Lock()
						st.lastActionNotice = locales.BoardCommentFailed() + callErr.Error()
						st.lastActionIsErr = true
						agentsStateMu.Unlock()
						s.Bump()
						return
					}
					st.issueCommentInp.Set("")
					agentsStateMu.Lock()
					st.lastActionNotice = locales.AgentsIssueCommentPosted()
					st.lastActionIsErr = false
					agentsStateMu.Unlock()
					s.Bump()
				})
				components.ActionButton(locales.AgentsMoveToReview(), components.ButtonSecondary, p).OnClick(func() {
					var callErr error
					if s.Bridge != nil {
						agID := ag.Id
						_, callErr = s.Bridge.Call(context.Background(), protocol.EndpointIssueStatusUpdate.Op(), protocol.IssueStatusUpdateInput{
							Id:     targetIssueID,
							Status: protocol.IssueStatusInReview,
							Agent:  &agID,
						})
					}
					if callErr != nil {
						agentsStateMu.Lock()
						st.lastActionNotice = locales.BoardUpdateFailed() + callErr.Error()
						st.lastActionIsErr = true
						agentsStateMu.Unlock()
						s.Bump()
						return
					}
					w.mu.Lock()
					w.SelectedIssueID = targetIssueID
					w.mu.Unlock()
					agentsStateMu.Lock()
					st.lastActionNotice = locales.AgentsIssueStatusUpdated()
					st.lastActionIsErr = false
					agentsStateMu.Unlock()
					s.Bump()
				})
			})
		}

		if notice != "" {
			if noticeIsErr {
				myui.Row().
					Label("agents-action-error").
					Style(
						style.Width(style.Percent(100)),
						style.Padding(6, 10, 6, 10),
						style.Radius(6),
						style.Background(p.BadSoft),
						style.BorderWidth(1),
						style.BorderColor(p.Berry),
					).
					Children(func() {
						myui.Text(notice).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Berry))
					})
			} else {
				myui.Text(notice).Label("agents-action-notice").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.OkInk))
			}
		}
	})
}

func updateAgentProfile(s *shell.Shell, st *agentsViewState, updated protocol.Agent) {
	if s.Bridge != nil {
		reply, err := s.Bridge.Call(context.Background(), protocol.EndpointAgentUpdate.Op(), updated)
		if err != nil {
			agentsStateMu.Lock()
			st.lastActionNotice = locales.BoardUpdateFailed() + err.Error()
			st.lastActionIsErr = true
			agentsStateMu.Unlock()
			return
		}
		if len(reply.Payload) > 0 {
			var got protocol.Agent
			if json.Unmarshal(reply.Payload, &got) == nil && got.Id != "" {
				updated = got
			}
		}
	}
	agentsStateMu.Lock()
	for i := range st.agents {
		if st.agents[i].Id == updated.Id {
			st.agents[i] = updated
			break
		}
	}
	st.lastActionIsErr = false
	agentsStateMu.Unlock()
}

func deleteAgentByID(s *shell.Shell, st *agentsViewState, id string) {
	if s.Bridge != nil {
		if _, err := s.Bridge.Call(context.Background(), protocol.EndpointAgentDelete.Op(), protocol.AgentDeleteInput{Id: id}); err != nil {
			agentsStateMu.Lock()
			st.confirmDeleteAgentID = ""
			st.lastActionNotice = locales.BoardDeleteFailed() + err.Error()
			st.lastActionIsErr = true
			agentsStateMu.Unlock()
			return
		}
	}
	agentsStateMu.Lock()
	out := make([]protocol.Agent, 0, len(st.agents))
	for _, ag := range st.agents {
		if ag.Id != id {
			out = append(out, ag)
		}
	}
	st.agents = out
	st.confirmDeleteAgentID = ""
	if st.selectedAgentID == id {
		st.selectedAgentID = ""
	}
	st.lastActionIsErr = false
	agentsStateMu.Unlock()
}

func renderAgentCreateCard(s *shell.Shell, p components.Palette, st *agentsViewState, role string, chosenRuntime string, runtimes []protocol.RuntimeInfo) {
	title := locales.AgentsNewWorkerTeammate()
	if role == "orchestrator" {
		title = locales.AgentsNewOrchestrator2()
	}
	myui.Column().
		Label("agent-create-card").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(16),
			style.Gap(12),
			style.Radius(12),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13.5), style.FontWeight(600), style.TextColor(p.Ink))
				components.IconButton("close", locales.AgentsCancelCreate(), false, p).OnClick(func() {
					agentsStateMu.Lock()
					st.createRole = ""
					agentsStateMu.Unlock()
					s.Bump()
				})
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
				nameInp := components.TextField(st.createName, locales.AgentsTeammateName(), p)
				nameInp.Style(style.Width(220), style.Height(30))
				dutyInp := components.TextField(st.createDuty, locales.AgentsDutyDescription(), p)
				dutyInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30))
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				if role == "worker" && len(runtimes) > 0 {
					opts := make([]labeledSegment, 0, min(len(runtimes), 5))
					for i := range min(len(runtimes), 5) {
						rt := runtimes[i]
						opts = append(opts, labeledSegment{ID: rt.Id, Display: rt.Preset.Label, TestLabel: "Create Runtime " + rt.Id})
					}
					segmentedTabs(opts, chosenRuntime, false, func(next string) {
						agentsStateMu.Lock()
						st.createRuntime = next
						agentsStateMu.Unlock()
						s.Bump()
					}, p)
				} else {
					myui.Box()
				}
				components.ActionButton(locales.AgentsCreateTeammate(), components.ButtonPrimary, p).OnClick(func() {
					name := strings.TrimSpace(st.createName.Get())
					if name == "" {
						return
					}
					duty := strings.TrimSpace(st.createDuty.Get())
					createNewAgent(s, st, role, name, duty, chosenRuntime)
					s.Bump()
				})
			})
		})
}

func renderTemplatesGallerySection(
	s *shell.Shell,
	p components.Palette,
	st *agentsViewState,
	matched []protocol.AgentTemplate,
	visible []protocol.AgentTemplate,
	expanded bool,
	category string,
	runtimes []protocol.RuntimeInfo,
) {
	toggleText := locales.AgentsShowTemplates()
	toggleIcon := "next"
	if expanded {
		toggleText = locales.AgentsHideTemplates()
		toggleIcon = "collapse"
	}

	myui.Column().
		Label("agents-templates-gallery").
		Style(
			style.Width(style.Percent(100)),
			style.PaddingTop(20),
			style.Gap(14),
			style.BorderWidth(1, 0, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Justify(style.SpaceBetween), style.Gap(12)).Children(func() {
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						myui.Text(locales.AgentsReadyToUseTemplates()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13.5),
							style.FontWeight(600),
							style.TextColor(p.Ink),
						)
						countPill(len(matched), p)
					})
					myui.Text(locales.AgentsPickATemplateBy()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(400),
						style.TextColor(p.Muted),
					)
				})

				myui.ButtonBase().
					Label("Toggle Templates Gallery").
					Style(
						style.Direction(style.Horizontal),
						style.Height(26),
						style.PaddingX(8),
						style.Gap(4),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Radius(components.DefaultRadii.MD),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						agentsStateMu.Lock()
						st.templatesOpen = !st.templatesOpen
						agentsStateMu.Unlock()
						s.Bump()
					}).
					Children(func() {
						components.Icon(toggleIcon, 11.5, p.Muted)
						myui.Text(toggleText).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
					})
			})

			if !expanded {
				return
			}

			// Category segmented bar
			counts := map[protocol.TemplateCategory]int{}
			for _, tpl := range matched {
				counts[templateCategoryOf(tpl)]++
			}
			segmentedTabs([]labeledSegment{
				{ID: "all", Display: locales.CommonAll(), TestLabel: "Tpl All", Count: len(matched)},
				{ID: string(protocol.TemplateCategoryEngineering), Display: locales.AgentsEngineering(), TestLabel: "Tpl Engineering", Count: counts[protocol.TemplateCategoryEngineering]},
				{ID: string(protocol.TemplateCategoryProduct), Display: locales.AgentsProduct(), TestLabel: "Tpl Product", Count: counts[protocol.TemplateCategoryProduct]},
				{ID: string(protocol.TemplateCategoryResearch), Display: locales.AgentsResearch(), TestLabel: "Tpl Research", Count: counts[protocol.TemplateCategoryResearch]},
				{ID: string(protocol.TemplateCategoryOrchestration), Display: locales.AgentsOrchestration(), TestLabel: "Tpl Orchestration", Count: counts[protocol.TemplateCategoryOrchestration]},
			}, category, false, func(next string) {
				agentsStateMu.Lock()
				st.templateCategory = next
				agentsStateMu.Unlock()
				s.Bump()
			}, p)

			// 3-column template card rows
			for idx := 0; idx < len(visible); idx += 3 {
				myui.Row().Style(style.Width(style.Percent(100)), style.Gap(12), style.Align(style.Stretch)).Children(func() {
					for col := range 3 {
						if idx+col >= len(visible) {
							myui.Box().Style(style.Grow(1), style.MinWidth(0))
							continue
						}
						tpl := visible[idx+col]
						renderTemplateCard(s, p, st, tpl, runtimes)
					}
				})
			}
		})
}

func renderTemplateCard(s *shell.Shell, p components.Palette, st *agentsViewState, tpl protocol.AgentTemplate, runtimes []protocol.RuntimeInfo) {
	roleLabel := locales.AgentsWorker()
	avatarHint := "avatar-" + tpl.Id
	if tpl.Role == protocol.AgentRoleOrchestrator {
		roleLabel = locales.AgentsOrchestrator()
		avatarHint = "avatar-orchestrator"
	} else if tpl.Look.Avatar != nil && *tpl.Look.Avatar != "" {
		avatarHint = *tpl.Look.Avatar
	}
	targetRuntime := tpl.Runtime
	if targetRuntime == "" && len(runtimes) > 0 {
		targetRuntime = runtimes[0].Id
	}

	myui.Column().
		Label("template-card-"+tpl.Id).
		Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Padding(14),
			style.Gap(10),
			style.Justify(style.SpaceBetween),
			style.Radius(12),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
					components.AgentAvatar(tpl.Name, avatarHint, 34, p)
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							myui.Text(tpl.Name).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13.5),
								style.FontWeight(600),
								style.TextColor(p.Ink),
								style.NoWrap(true),
							)
							myui.Box().Style(style.Radius(999), style.Background(p.Hover), style.PaddingX(6), style.PaddingY(1)).Children(func() {
								myui.Text(roleLabel).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Muted), style.NoWrap(true))
							})
						})
						if tpl.Style != nil && *tpl.Style != "" {
							myui.Text(*tpl.Style).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.TextColor(p.Faint),
								style.NoWrap(true),
							)
						}
					})
				})

				myui.Text(tpl.Duty).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(400),
					style.TextColor(p.Muted),
				)

				if len(tpl.Tags) > 0 {
					myui.Row().Style(style.Wrap(true), style.Gap(4)).Children(func() {
						for i := range min(len(tpl.Tags), 3) {
							components.PillBadge(tpl.Tags[i], p)
						}
					})
				}
			})

			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(targetRuntime).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Faint),
					style.NoWrap(true),
				)
				tplCopy := tpl
				myui.ButtonBase().
					Label("Adopt Template "+tpl.Id).
					Style(
						style.Height(26),
						style.PaddingX(10),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						adoptAgentTemplate(s, st, tplCopy, targetRuntime)
						s.Bump()
					}).
					Children(func() {
						myui.Text(locales.AgentsAdopt()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
					})
			})
		})
}

func renderAgentCodeMono(code string, p components.Palette) {
	if code == "" {
		return
	}
	myui.Text(code).Style(
		style.Font(components.DefaultTypography.Mono),
		style.FontSize(11.5),
		style.FontWeight(500),
		style.TextColor(p.Muted),
		style.NoWrap(true),
	)
}

func renderAgentModeLabel(s *shell.Shell, mode protocol.AgentExecutionMode, p components.Palette) {
	label := locales.AgentsManaged()
	if mode == protocol.AgentExecutionModeExternal {
		label = locales.AgentsExternal()
	}
	myui.Text(label).Style(
		style.Font(components.DefaultTypography.Sans),
		style.FontSize(11),
		style.FontWeight(400),
		style.TextColor(p.Faint),
		style.NoWrap(true),
	)
}

func agentAvatarHint(ag protocol.Agent) string {
	if ag.Look.Avatar != nil && *ag.Look.Avatar != "" {
		return *ag.Look.Avatar
	}
	if ag.Role == protocol.AgentRoleOrchestrator {
		return "avatar-orchestrator"
	}
	switch strings.ToLower(ag.Runtime) {
	case "claude":
		return "avatar-architect"
	case "codex":
		return "avatar-reviewer"
	case "opencode":
		return "avatar-fullstack"
	case "vivian":
		return "avatar-designer"
	case "grok":
		return "avatar-backend"
	case "kimi":
		return "avatar-frontend"
	case "antigravity":
		return "avatar-scout"
	default:
		return ag.Code
	}
}

func selectAgentItem(st *agentsViewState, ag protocol.Agent) {
	agentsStateMu.Lock()
	if st.selectedAgentID != ag.Id {
		st.confirmDeleteAgentID = ""
	}
	st.selectedAgentID = ag.Id
	if st.editSyncedID != ag.Id {
		st.editSyncedID = ag.Id
		st.editName.Set(ag.Name)
		st.editDuty.Set(ag.Duty)
	}
	agentsStateMu.Unlock()
}

func toggleSelectAgent(st *agentsViewState, ag protocol.Agent) {
	agentsStateMu.Lock()
	if st.selectedAgentID == ag.Id {
		st.selectedAgentID = ""
	} else {
		st.selectedAgentID = ag.Id
		if st.editSyncedID != ag.Id {
			st.editSyncedID = ag.Id
			st.editName.Set(ag.Name)
			st.editDuty.Set(ag.Duty)
		}
	}
	agentsStateMu.Unlock()
}

func ensureAgentsLoaded(s *shell.Shell, st *agentsViewState, force bool) {
	var sessSeq int64
	if s != nil && s.Bridge != nil {
		sessSeq = s.Bridge.Sessions().Seq
	}
	agentsStateMu.Lock()
	shouldRefreshForProbe := platform.IsAppRunning() && st.loaded && !st.hasProbedModels && sessSeq != st.lastSessionsSeq
	if (st.loaded && !force && !shouldRefreshForProbe) || st.loading {
		agentsStateMu.Unlock()
		return
	}
	st.lastSessionsSeq = sessSeq
	if !platform.IsAppRunning() {
		agentsStateMu.Unlock()
		fetchAgentsSync(s, st)
		return
	}
	if len(st.runtimes) == 0 {
		st.runtimes = defaultLocalRuntimes()
	}
	if len(st.agents) == 0 {
		st.agents = defaultSeededAgents()
	}
	if len(st.templates) == 0 {
		st.templates = loadEmbeddedAgentTemplates()
	}
	st.loading = true
	if st.tasks == nil {
		st.tasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := st.tasks
	agentsStateMu.Unlock()

	tg.Go("agents-load", func(_ context.Context) {
		defer func() {
			agentsStateMu.Lock()
			st.loading = false
			agentsStateMu.Unlock()
		}()
		fetchAgentsSync(s, st)
		if s != nil {
			s.WakeFromBackground()
		}
	})
}

func fetchAgentsSync(s *shell.Shell, st *agentsViewState) {
	var loadedAgents []protocol.Agent
	var loadedTemplates []protocol.AgentTemplate
	var loadedRuntimes []protocol.RuntimeInfo

	if s.Bridge != nil {
		if reply, err := s.Bridge.Call(context.Background(), "agent.list", nil); err == nil && len(reply.Payload) > 0 {
			_ = json.Unmarshal(reply.Payload, &loadedAgents)
		}
		if reply, err := s.Bridge.Call(context.Background(), "agent.template.list", nil); err == nil && len(reply.Payload) > 0 {
			_ = json.Unmarshal(reply.Payload, &loadedTemplates)
		}
		if reply, err := s.Bridge.Call(context.Background(), "runtime.list", nil); err == nil && len(reply.Payload) > 0 {
			_ = json.Unmarshal(reply.Payload, &loadedRuntimes)
		}
	}

	if len(loadedRuntimes) == 0 {
		loadedRuntimes = defaultLocalRuntimes()
	}
	if len(loadedAgents) == 0 {
		loadedAgents = defaultSeededAgents()
	}
	if len(loadedTemplates) == 0 {
		loadedTemplates = loadEmbeddedAgentTemplates()
	}

	agentsStateMu.Lock()
	st.agents = loadedAgents
	st.templates = loadedTemplates
	st.runtimes = loadedRuntimes
	st.loaded = true
	st.hasProbedModels = RuntimesHaveLiveModels(loadedRuntimes)
	agentsStateMu.Unlock()
}

func toggleAgentEnabled(s *shell.Shell, st *agentsViewState, id string) {
	agentsStateMu.Lock()
	idx := -1
	for i := range st.agents {
		if st.agents[i].Id == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		agentsStateMu.Unlock()
		return
	}
	updated := st.agents[idx]
	updated.Enabled = !updated.Enabled
	st.agents[idx] = updated
	agentsStateMu.Unlock()

	if s.Bridge != nil {
		if reply, err := s.Bridge.Call(context.Background(), "agent.update", updated); err == nil && len(reply.Payload) > 0 {
			var got protocol.Agent
			if json.Unmarshal(reply.Payload, &got) == nil && got.Id != "" {
				agentsStateMu.Lock()
				for i := range st.agents {
					if st.agents[i].Id == got.Id {
						st.agents[i] = got
						break
					}
				}
				agentsStateMu.Unlock()
			}
		}
	}
}

func createNewAgent(s *shell.Shell, st *agentsViewState, roleStr, name, duty, runtimeID string) {
	role := protocol.AgentRoleWorker
	codePrefix := "W"
	if roleStr == "orchestrator" {
		role = protocol.AgentRoleOrchestrator
		codePrefix = "O"
	}
	agentsStateMu.Lock()
	nextNum := len(st.agents) + 1
	agentsStateMu.Unlock()

	draft := protocol.Agent{
		Id:      fmt.Sprintf("%s-%02d", strings.ToLower(codePrefix), nextNum),
		Code:    fmt.Sprintf("%s-%02d", codePrefix, nextNum),
		Name:    name,
		Role:    role,
		Mode:    protocol.AgentExecutionModeManaged,
		Duty:    duty,
		Enabled: true,
		Runtime: runtimeID,
	}

	if s.Bridge != nil {
		if reply, err := s.Bridge.Call(context.Background(), "agent.create", draft); err == nil && len(reply.Payload) > 0 {
			var got protocol.Agent
			if json.Unmarshal(reply.Payload, &got) == nil && got.Id != "" {
				draft = got
			}
		}
	}

	agentsStateMu.Lock()
	st.agents = append(st.agents, draft)
	st.createRole = ""
	agentsStateMu.Unlock()
	st.createName.Set("")
	st.createDuty.Set("")
}

func adoptAgentTemplate(s *shell.Shell, st *agentsViewState, tpl protocol.AgentTemplate, runtimeID string) {
	req := protocol.AgentTemplateInstallInput{Id: tpl.Id}
	if tpl.Role != protocol.AgentRoleOrchestrator && runtimeID != "" {
		rtCopy := runtimeID
		req.Runtime = &rtCopy
	}
	var created *protocol.Agent
	if s.Bridge != nil {
		if reply, err := s.Bridge.Call(context.Background(), "agent.template.install", req); err == nil && len(reply.Payload) > 0 {
			var got protocol.Agent
			if json.Unmarshal(reply.Payload, &got) == nil && got.Id != "" {
				created = &got
			}
		}
	}

	agentsStateMu.Lock()
	if created == nil {
		n := len(st.agents) + 1
		code := fmt.Sprintf("W-%02d", n)
		if tpl.Role == protocol.AgentRoleOrchestrator {
			code = fmt.Sprintf("O-%02d", n)
		}
		ag := protocol.Agent{
			Id:      fmt.Sprintf("%s-%d", tpl.Id, n),
			Code:    code,
			Name:    tpl.Name,
			Role:    tpl.Role,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    tpl.Duty,
			Enabled: true,
			Runtime: runtimeID,
			Tags:    slices.Clone(tpl.Tags),
			Look:    tpl.Look,
		}
		created = &ag
	}
	st.agents = append(st.agents, *created)
	st.adoptedCount++
	agentsStateMu.Unlock()
}

func mergeSessionAgents(s *shell.Shell, existing []protocol.Agent) []protocol.Agent {
	if s == nil || s.Bridge == nil {
		return existing
	}
	sessionsSlice := s.Bridge.Sessions()
	if sessionsSlice == nil || len(sessionsSlice.Sessions) == 0 {
		return existing
	}
	seenID := make(map[string]bool, len(existing))
	seenName := make(map[string]bool, len(existing))
	for _, ag := range existing {
		seenID[ag.Id] = true
		seenName[strings.ToLower(ag.Name)] = true
	}
	out := existing
	for _, sess := range sessionsSlice.Sessions {
		if sess.FreeUser || strings.TrimSpace(sess.Name) == "" {
			continue
		}
		id := sess.Id
		if sess.Profile != nil && *sess.Profile != "" {
			id = *sess.Profile
		}
		if seenID[id] || seenName[strings.ToLower(sess.Name)] {
			continue
		}
		seenID[id] = true
		seenName[strings.ToLower(sess.Name)] = true
		role := protocol.AgentRoleWorker
		code := fmt.Sprintf("W-%02d", len(out)+1)
		if sess.Orchestrator {
			role = protocol.AgentRoleOrchestrator
			code = fmt.Sprintf("O-%02d", len(out)+1)
		}
		out = append(out, protocol.Agent{
			Id:      id,
			Code:    code,
			Name:    sess.Name,
			Role:    role,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    sess.Brief,
			Enabled: true,
			Runtime: sess.Runtime,
		})
	}
	return out
}

func filterAgentsByQuery(list []protocol.Agent, runtimes map[string]protocol.RuntimeInfo, needle string) []protocol.Agent {
	if needle == "" {
		return list
	}
	out := make([]protocol.Agent, 0, len(list))
	for _, ag := range list {
		rtLabel := runtimes[ag.Runtime].Preset.Label
		hay := strings.ToLower(strings.Join([]string{
			ag.Code, ag.Name, ag.Duty, ag.Runtime, rtLabel, ag.Model, strings.Join(ag.Tags, " "),
		}, " "))
		if strings.Contains(hay, needle) {
			out = append(out, ag)
		}
	}
	return out
}

func filterTemplatesByRoleAndQuery(list []protocol.AgentTemplate, roleFilter, needle string) []protocol.AgentTemplate {
	out := make([]protocol.AgentTemplate, 0, len(list))
	for _, tpl := range list {
		if roleFilter == "orchestrator" && tpl.Role != protocol.AgentRoleOrchestrator {
			continue
		}
		if roleFilter == "worker" && tpl.Role == protocol.AgentRoleOrchestrator {
			continue
		}
		if needle != "" {
			styleTxt := ""
			if tpl.Style != nil {
				styleTxt = *tpl.Style
			}
			hay := strings.ToLower(strings.Join([]string{
				tpl.Id, tpl.Name, tpl.Duty, styleTxt, tpl.Runtime, strings.Join(tpl.Tags, " "),
			}, " "))
			if !strings.Contains(hay, needle) {
				continue
			}
		}
		out = append(out, tpl)
	}
	return out
}

func templateCategoryOf(tpl protocol.AgentTemplate) protocol.TemplateCategory {
	if tpl.Category != nil && *tpl.Category != "" {
		return *tpl.Category
	}
	if tpl.Role == protocol.AgentRoleOrchestrator {
		return protocol.TemplateCategoryOrchestration
	}
	return protocol.TemplateCategoryEngineering
}

func isAgentRuntimeReady(ag protocol.Agent, runtimes map[string]protocol.RuntimeInfo) bool {
	if ag.Mode == protocol.AgentExecutionModeExternal {
		return true
	}
	rt, ok := runtimes[ag.Runtime]
	if !ok {
		return false
	}
	return rt.Installation.Status == protocol.InstallationStatusAvailable
}

func loadEmbeddedAgentTemplates() []protocol.AgentTemplate {
	ids, err := assets.ReadServerJSON[[]string]("agent/templates/index.json")
	if err != nil || len(ids) == 0 {
		return nil
	}
	out := make([]protocol.AgentTemplate, 0, len(ids))
	for _, id := range ids {
		tpl, err := assets.ReadServerJSON[protocol.AgentTemplate]("agent/templates/" + id + "/agent.json")
		if err != nil {
			continue
		}
		if tpl.Id == "" {
			tpl.Id = id
		}
		tpl.Source = protocol.AgentTemplateSourceBuiltIn
		out = append(out, tpl)
	}
	return out
}

func defaultSeededAgents() []protocol.Agent {
	return []protocol.Agent{
		{
			Id:      "orchestrator",
			Code:    "O-01",
			Name:    "全能主助手",
			Role:    protocol.AgentRoleOrchestrator,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    locales.AgentsUnderstandsGoalsPlansWork(),
			Enabled: true,
			Runtime: "claude",
			Look:    protocol.Look{Avatar: new("avatar-orchestrator")},
		},
		{
			Id:      "worker-claude",
			Code:    "W-01",
			Name:    "Claude Code",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "Anthropic 的命令行编码 agent。",
			Enabled: true,
			Runtime: "claude",
			Look:    protocol.Look{Avatar: new("avatar-architect")},
		},
		{
			Id:      "worker-codex",
			Code:    "W-02",
			Name:    "Codex",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "OpenAI 的编码 agent，走 app-server。",
			Enabled: true,
			Runtime: "codex",
			Look:    protocol.Look{Avatar: new("avatar-reviewer")},
		},
		{
			Id:      "worker-opencode",
			Code:    "W-03",
			Name:    "opencode",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "开源的终端编码 agent，走 ACP。",
			Enabled: true,
			Runtime: "opencode",
			Look:    protocol.Look{Avatar: new("avatar-fullstack")},
		},
		{
			Id:      "worker-vivian",
			Code:    "W-07",
			Name:    "Vivian",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "Vivian 是 VibeValley 内置的自研编码队友（DeepSeek），跑在 server 进程里。",
			Enabled: true,
			Runtime: "vivian",
			Look:    protocol.Look{Avatar: new("avatar-designer")},
		},
		{
			Id:      "worker-grok",
			Code:    "W-10",
			Name:    "Grok",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "xAI 的 grok CLI，走 ACP。",
			Enabled: true,
			Runtime: "grok",
			Look:    protocol.Look{Avatar: new("avatar-backend")},
		},
		{
			Id:      "worker-kimi",
			Code:    "W-11",
			Name:    "Kimi",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "Moonshot 的 kimi CLI，走 ACP。",
			Enabled: true,
			Runtime: "kimi",
			Look:    protocol.Look{Avatar: new("avatar-frontend")},
		},
		{
			Id:      "worker-antigravity",
			Code:    "W-12",
			Name:    "Antigravity",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "Google 的 Antigravity agent，走 ACP。",
			Enabled: true,
			Runtime: "antigravity",
			Look:    protocol.Look{Avatar: new("avatar-scout")},
		},
		// Unavailable runtime workers (collapsed under 未就绪环境 5 matching agents-light.png)
		{
			Id:      "worker-pi",
			Code:    "W-04",
			Name:    "Pi",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "跑在 server 进程里的编码 agent SDK。",
			Enabled: false,
			Runtime: "pi",
			Look:    protocol.Look{Avatar: new("avatar-tester")},
		},
		{
			Id:      "worker-cursor",
			Code:    "W-05",
			Name:    "Cursor",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "Cursor 的 agent SDK，跑在 server 进程里。",
			Enabled: false,
			Runtime: "cursor",
			Look:    protocol.Look{Avatar: new("avatar-docs")},
		},
		{
			Id:      "worker-aider",
			Code:    "W-06",
			Name:    "Aider",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "终端 Git 结对编程 agent。",
			Enabled: false,
			Runtime: "aider",
			Look:    protocol.Look{Avatar: new("avatar-product")},
		},
		{
			Id:      "worker-gemini",
			Code:    "W-08",
			Name:    "Gemini CLI",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "Google Gemini CLI 编码助手。",
			Enabled: false,
			Runtime: "gemini-cli",
			Look:    protocol.Look{Avatar: new("avatar-collector")},
		},
		{
			Id:      "worker-qwen",
			Code:    "W-09",
			Name:    "Qwen Code",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "通义千问命令行编码助手。",
			Enabled: false,
			Runtime: "qwen-code",
			Look:    protocol.Look{Avatar: new("avatar-pages")},
		},
	}
}
