package agents

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type agentsViewSnapshot struct {
	allAgents              []protocol.Agent
	allRuntimes            []protocol.RuntimeInfo
	rtMap                  map[string]protocol.RuntimeInfo
	orchTotal              int
	workerTotal            int
	roleFilter             string
	showUnavailable        bool
	templatesOpen          bool
	effectiveTemplatesOpen bool
	tplCategory            string
	selectedID             string
	selectedAgent          *protocol.Agent
	createRole             string
	createRuntime          string
	orchestrators          []protocol.Agent
	readyWorkers           []protocol.Agent
	unavailableWorkers     []protocol.Agent
	matchedTemplates       []protocol.AgentTemplate
	visibleTemplates       []protocol.AgentTemplate
}

func buildAgentsSnapshot(s *shell.Shell, st *Page) agentsViewSnapshot {
	s.TrackSlices(protocol.SliceMaskSessions | protocol.SliceMaskBoard)
	syncAgentsFromCatalog(s, st)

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
	tplCategory := st.templateCategory
	if tplCategory == "" {
		tplCategory = "all"
	}
	selectedID := st.selectedAgentID
	userClosed := st.userClosedDetail
	createRole := st.createRole
	createRuntime := st.createRuntime
	st.mu.Unlock()

	allAgents = mergeSessionAgents(s, allAgents)
	rtMap := make(map[string]protocol.RuntimeInfo, len(allRuntimes))
	for _, rt := range allRuntimes {
		rtMap[rt.Id] = rt
	}

	var orchTotal, workerTotal int
	for _, ag := range allAgents {
		if ag.Role == protocol.AgentRoleOrchestrator {
			orchTotal++
		} else {
			workerTotal++
		}
	}

	needle := strings.ToLower(strings.TrimSpace(st.Search.Get()))
	filtered := filterAgentsByQuery(allAgents, rtMap, needle)

	var orchestrators, readyWorkers, unavailableWorkers []protocol.Agent
	for _, ag := range filtered {
		if ag.Role == protocol.AgentRoleOrchestrator {
			if roleFilter == "all" || roleFilter == "orchestrator" {
				orchestrators = append(orchestrators, ag)
			}
			continue
		}
		if roleFilter == "orchestrator" {
			continue
		}
		if ag.Enabled && isAgentRuntimeReady(ag, rtMap) {
			readyWorkers = append(readyWorkers, ag)
		} else {
			unavailableWorkers = append(unavailableWorkers, ag)
		}
	}

	// Default-display the first ready teammate on arrival so the right stage opens
	// immediately into a live, purposeful settings view without writing signals in render.
	if selectedID == "" && !userClosed && !templatesOpen && createRole == "" {
		if len(readyWorkers) > 0 {
			selectedID = readyWorkers[0].Id
		} else if len(orchestrators) > 0 {
			selectedID = orchestrators[0].Id
		} else if len(unavailableWorkers) > 0 {
			selectedID = unavailableWorkers[0].Id
		}
	}

	var selectedAgent *protocol.Agent
	if selectedID != "" {
		for i := range allAgents {
			if allAgents[i].Id == selectedID {
				ag := allAgents[i]
				selectedAgent = &ag
				break
			}
		}
	}

	matchedTemplates := filterTemplatesByRoleAndQuery(allTemplates, roleFilter, needle)
	visibleTemplates := matchedTemplates
	if tplCategory != "all" {
		visibleTemplates = make([]protocol.AgentTemplate, 0, len(matchedTemplates))
		for _, tpl := range matchedTemplates {
			if string(templateCategoryOf(tpl)) == tplCategory {
				visibleTemplates = append(visibleTemplates, tpl)
			}
		}
	}
	effectiveTemplatesOpen := templatesOpen || (needle != "" && len(matchedTemplates) > 0)

	return agentsViewSnapshot{
		allAgents:              allAgents,
		allRuntimes:            allRuntimes,
		rtMap:                  rtMap,
		orchTotal:              orchTotal,
		workerTotal:            workerTotal,
		roleFilter:             roleFilter,
		showUnavailable:        showUnavailable,
		templatesOpen:          templatesOpen,
		effectiveTemplatesOpen: effectiveTemplatesOpen,
		tplCategory:            tplCategory,
		selectedID:             selectedID,
		selectedAgent:          selectedAgent,
		createRole:             createRole,
		createRuntime:          createRuntime,
		orchestrators:          orchestrators,
		readyWorkers:           readyWorkers,
		unavailableWorkers:     unavailableWorkers,
		matchedTemplates:       matchedTemplates,
		visibleTemplates:       visibleTemplates,
	}
}

// Render renders the desktop Teammates (`/agents`) page as a 2-pane Master-Detail
// workspace: a calm, scannable roster rail on the left and a focused click-and-toggle
// settings stage on the right.
func (st *Page) Render(s *shell.Shell) {
	p := s.Env.Palette
	myui.Watch(func() uint64 {
		s.TrackSlices(protocol.SliceMaskSessions | protocol.SliceMaskBoard)
		return s.Rev.Get()
	}, func(_, _ uint64) {
		ensureAgentsLoaded(s, st, false)
	})

	design.TwoPane(p, design.TwoPaneProps{
		RootLabel:     "agents-view",
		SidebarWidth:  st.sidebarWidth,
		SidebarMinW:   264,
		SidebarMaxW:   388,
		SidebarResetW: 308,
		RenderSidebar: func() {
			renderAgentsSidebar(s, p, st)
		},
		RenderMain: func() {
			renderAgentsMainStage(s, p, st)
		},
	})
}

func renderAgentsSidebar(s *shell.Shell, p design.Palette, st *Page) {
	zh := s != nil && s.LocaleCode() == "zh"
	myui.Column().
		Label("agents-roster-sidebar").
		Style(
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.MinHeight(0),
			style.Background(p.Side),
			style.Overflow(style.Clip),
		).
		Children(func() {
			// Top header: title + count + primary Add menu + search + role filter.
			myui.Column().Style(
				style.Width(style.Percent(100)),
				style.Padding(14, 12, 10, 12),
				style.Gap(10),
				style.NoShrink(true),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
			).Children(func() {
				myui.Dynamic(func() {
					_ = s.Rev.Get()
					snap := buildAgentsSnapshot(s, st)
					myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							design.Text(locales.AgentsTeammates(), design.RoleHeading, p, style.SingleLine(true))
							design.CountPill(strconv.Itoa(len(snap.allAgents)), false, p)
						})
						renderSidebarAddMenu(s, p, st)
					})
				})

				design.SearchField(st.Search, locales.AgentsSearchCodeNameDuty(), p)

				myui.Dynamic(func() {
					_ = s.Rev.Get()
					snap := buildAgentsSnapshot(s, st)
					design.SegmentedControlBlock([]design.SegmentedOption{
						{ID: "all", Label: locales.CommonAll(), TestLabel: "Role All", Count: len(snap.allAgents)},
						{ID: "orchestrator", Label: locales.AgentsOrchestrators(), TestLabel: "Role Orchestrators", Count: snap.orchTotal},
						{ID: "worker", Label: locales.AgentsWorkers(), TestLabel: "Role Workers", Count: snap.workerTotal},
					}, snap.roleFilter, func(next string) {
						st.mu.Lock()
						st.roleFilter = next
						st.showUnavailable = false
						st.mu.Unlock()
						s.MarkDirty()
					}, p)
				})
			})

			// Scrollable roster list.
			myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
				s.PersistentScroll(p, "agents:roster", func() {
					snap := buildAgentsSnapshot(s, st)
					myui.Column().Style(
						style.Width(style.Percent(100)),
						style.Padding(10, 8, 16, 8),
						style.Gap(12),
					).Children(func() {
						if snap.showUnavailable {
							renderSidebarSectionHeader(locales.AgentsWorkersUnavailable(), len(snap.unavailableWorkers), p)
							if len(snap.unavailableWorkers) == 0 {
								renderSidebarEmptyHint(design.PickLocale(zh, "当前筛选下没有队友", "No teammates match this filter"), p)
							} else {
								myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
									for _, ag := range snap.unavailableWorkers {
										renderSidebarAgentRow(s, p, st, ag, snap.rtMap[ag.Runtime], false, snap.selectedID == ag.Id && !snap.templatesOpen)
									}
								})
							}
							return
						}

						if len(snap.orchestrators) > 0 {
							renderSidebarSectionHeader(locales.AgentsOrchestrators(), len(snap.orchestrators), p)
							myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
								for _, ag := range snap.orchestrators {
									renderSidebarAgentRow(s, p, st, ag, snap.rtMap[ag.Runtime], true, snap.selectedID == ag.Id && !snap.templatesOpen)
								}
							})
						}

						if len(snap.readyWorkers) > 0 {
							renderSidebarSectionHeader(locales.AgentsWorkersReady(), len(snap.readyWorkers), p)
							myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
								for _, ag := range snap.readyWorkers {
									renderSidebarAgentRow(s, p, st, ag, snap.rtMap[ag.Runtime], true, snap.selectedID == ag.Id && !snap.templatesOpen)
								}
							})
						}

						if len(snap.orchestrators) == 0 && len(snap.readyWorkers) == 0 {
							renderSidebarEmptyHint(design.PickLocale(zh, "当前筛选下没有队友", "No teammates match this filter"), p)
						}
					})
				})
			})

			// Pinned footer: Templates gallery switch + Unavailable runtimes switch.
			myui.Dynamic(func() {
				_ = s.Rev.Get()
				snap := buildAgentsSnapshot(s, st)
				myui.Row().Style(
					style.Width(style.Percent(100)),
					style.Padding(8, 10, 8, 10),
					style.Gap(6),
					style.NoShrink(true),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(1, 0, 0, 0),
					style.BorderColor(p.Line),
					style.Background(p.Side),
				).Children(func() {
					tplBg := style.Transparent
					tplFg := p.Muted
					if snap.templatesOpen {
						tplBg = p.Selected
						tplFg = p.Ink
					}
					myui.ButtonBase().
						Label("Toggle Templates Gallery").
						Style(
							style.Direction(style.Horizontal),
							style.Height(28),
							style.PaddingX(8),
							style.Gap(6),
							style.Align(style.Center),
							style.Radius(design.DefaultRadii.MD),
							style.Background(tplBg),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							st.mu.Lock()
							st.templatesOpen = !st.templatesOpen
							st.mu.Unlock()
							s.MarkDirty()
						}).
						Children(func() {
							design.Icon("catalog", 13.5, tplFg)
							design.Text(locales.AgentsTemplates(), design.RoleMuted, p, style.TextColor(tplFg), style.SingleLine(true))
							design.CountPill(strconv.Itoa(len(snap.matchedTemplates)), snap.templatesOpen, p)
						})

					if len(snap.unavailableWorkers) > 0 || snap.showUnavailable {
						lbl := "Toggle Unavailable Runtimes"
						txt := locales.AgentsWorkersUnavailable() + " " + strconv.Itoa(len(snap.unavailableWorkers))
						bg := style.Transparent
						fg := p.Muted
						if snap.showUnavailable {
							lbl = "Show Ready Runtimes"
							txt = design.PickLocale(zh, "返回已就绪", "Ready")
							bg = p.Selected
							fg = p.Ink
						}
						myui.ButtonBase().
							Label(lbl).
							Style(
								style.Direction(style.Horizontal),
								style.Height(28),
								style.PaddingX(8),
								style.Gap(5),
								style.Align(style.Center),
								style.Radius(design.DefaultRadii.MD),
								style.Background(bg),
								style.Hover(style.Background(p.Hover)),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								st.mu.Lock()
								st.showUnavailable = !st.showUnavailable
								st.mu.Unlock()
								s.MarkDirty()
							}).
							Children(func() {
								if !snap.showUnavailable {
									design.StatusDot(6, p.Faint)
								}
								design.Text(txt, design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
							})
					}
				})
			})
		})
}

func renderSidebarAddMenu(s *shell.Shell, p design.Palette, st *Page) {
	menu := design.Menu(myui.NewSignal(false), p)
	menu.Trigger.Label(locales.RosterAdd()).Style(
		style.Direction(style.Horizontal),
		style.Height(26),
		style.PaddingX(9),
		style.Gap(4),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(design.DefaultRadii.MD),
		style.Background(p.Accent),
		style.Hover(style.Background(p.AccentHover)),
		style.Cursor(style.CursorPointer),
	).Children(func() {
		design.Icon("add", 12.5, p.OnAccent)
		design.Text(locales.RosterAdd(), design.RoleCaption, p, style.TextColor(p.OnAccent), style.FontWeight(design.FontWeightMedium), style.SingleLine(true))
	})
	menu.Popup(design.MenuWidthStandard, func() {
		menu.Item("catalog", locales.AgentsTemplates(), "", false, func() {
			st.mu.Lock()
			st.templatesOpen = !st.templatesOpen
			st.mu.Unlock()
			s.MarkDirty()
		})
		create := func(role string) {
			st.mu.Lock()
			st.createRole = role
			st.mu.Unlock()
			st.createName.Set("")
			st.createDuty.Set("")
			s.MarkDirty()
		}
		menu.Item("add", locales.AgentsNewWorker(), "", false, func() { create("worker") })
		menu.Item("add", locales.AgentsNewOrchestrator(), "", false, func() { create("orchestrator") })
	})
}

func renderSidebarSectionHeader(title string, count int, p design.Palette) {
	myui.Row().Style(
		style.Width(style.Percent(100)),
		style.Padding(2, 8, 2, 8),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
	).Children(func() {
		design.Text(title, design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium), style.SingleLine(true))
		design.Text(strconv.Itoa(count), design.RoleCaption, p, style.TextColor(p.Faint), style.SingleLine(true))
	})
}

func renderSidebarEmptyHint(text string, p design.Palette) {
	myui.Box().Style(style.Width(style.Percent(100)), style.Padding(16, 10, 16, 10)).Children(func() {
		design.Text(text, design.RoleMuted, p)
	})
}

func renderSidebarAgentRow(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	rt protocol.RuntimeInfo,
	ready bool,
	selected bool,
) {
	isOrch := ag.Role == protocol.AgentRoleOrchestrator
	rtLabel := rt.Preset.Label
	if rtLabel == "" {
		rtLabel = ag.Runtime
	}
	sub := rtLabel
	if strings.TrimSpace(ag.Model) != "" {
		sub = rtLabel + " / " + ag.Model
	}
	if isOrch && strings.TrimSpace(ag.Model) == "" {
		sub = rtLabel + " / " + locales.AgentsAlwaysOn()
	}

	avatarHint := agentAvatarHint(ag)
	if isOrch {
		avatarHint = "avatar-orchestrator"
	}

	installing, highlighted := agentRowUXState(st, ag.Id)
	bg := style.Transparent
	borderCol := style.Transparent
	if selected {
		bg = p.Elevated
		borderCol = p.LineStrong
	} else if installing || highlighted {
		bg = p.Selected
		borderCol = p.Line
	}

	myui.Row().
		Label("agent-row-"+ag.Id).
		Style(
			style.Width(style.Percent(100)),
			style.MinHeight(50),
			style.Padding(7, 8, 7, 8),
			style.Gap(8),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.MD),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(borderCol),
			style.Hover(style.Background(p.Hover)),
		).
		Children(func() {
			myui.ButtonBase().
				Label("Select Agent "+ag.Id).
				Style(
					style.Direction(style.Horizontal),
					style.Grow(1),
					style.MinWidth(0),
					style.Gap(9),
					style.Align(style.Center),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					selectAgentItem(st, ag)
					s.MarkDirty()
				}).
				Children(func() {
					design.AgentAvatar(ag.Name, avatarHint, 30, p)
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(5)).Children(func() {
							nameWeight := design.FontWeightMedium
							if selected {
								nameWeight = design.FontWeightSemibold
							}
							design.Text(ag.Name, design.RoleBody, p, style.FontWeight(nameWeight), style.SingleLine(true))
							renderAgentStatusTag(s, p, st, ag.Id)
						})
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(5)).Children(func() {
							if ag.Runtime != "" {
								design.EngineLogo(ag.Runtime, 12, p)
							}
							dotCol := p.Leaf
							if !ready {
								dotCol = p.Faint
							}
							design.StatusDot(5, dotCol)
							design.Text(sub, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
						})
					})
				})

			// Right quick control: ToggleSwitch for workers, lock for orchestrator.
			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(4)).Children(func() {
				if isOrch {
					myui.Box().Style(style.Width(22), style.Height(22), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						design.Icon("lock", 12, p.Faint)
					})
				} else {
					design.ToggleSwitch(ag.Enabled, "Toggle Agent "+ag.Id, func() {
						toggleAgentEnabled(s, st, ag.Id)
						s.MarkDirty()
					}, p)
				}
			})
		})
}

func renderAgentsMainStage(s *shell.Shell, p design.Palette, st *Page) {
	zh := s != nil && s.LocaleCode() == "zh"
	myui.Box().
		Label("agents-detail-stage").
		Style(
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.MinHeight(0),
			style.Background(p.Page),
		).
		Children(func() {
			s.PersistentScroll(p, "agents:stage", func() {
				snap := buildAgentsSnapshot(s, st)
				myui.Column().
					Style(
						style.Width(style.Percent(100)),
						style.Align(style.Center),
						style.Padding(18, 28, 48, 28),
					).
					Children(func() {
						myui.Column().
							Style(
								style.Width(style.Percent(100)),
								style.MaxWidth(780),
								style.Gap(20),
							).
							Children(func() {
								if snap.createRole != "" {
									renderAgentCreateCard(s, p, st, snap.createRole, snap.createRuntime, snap.allRuntimes)
								}

								if snap.selectedAgent != nil && !snap.templatesOpen {
									renderAgentDetailStage(s, p, st, *snap.selectedAgent, snap.rtMap, snap.allRuntimes)
								}

								if snap.effectiveTemplatesOpen {
									renderTemplatesGallerySection(s, p, st, snap.matchedTemplates, snap.visibleTemplates, true, snap.tplCategory, snap.allRuntimes)
								} else if snap.selectedAgent == nil && snap.createRole == "" {
									renderAgentsStageEmptyState(s, p, st, zh, len(snap.matchedTemplates))
								}
							})
					})
			})
		})
}

func renderAgentsStageEmptyState(s *shell.Shell, p design.Palette, st *Page, zh bool, tplCount int) {
	myui.Column().
		Style(
			style.Width(style.Percent(100)),
			style.Padding(56, 24, 56, 24),
			style.Gap(12),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(14),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Box().Style(
				style.Width(44),
				style.Height(44),
				style.Radius(12),
				style.Background(p.Side),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Align(style.Center),
				style.Justify(style.Center),
			).Children(func() {
				design.Icon("agents", 20, p.Muted)
			})
			design.Text(design.PickLocale(zh, "选择一位队友开始配置", "Select a teammate to configure"), design.RoleHeading, p)
			design.Text(design.PickLocale(zh, "在左侧点选任意 AI 队友，即可直接点选切换引擎、模型与能力权限。", "Pick any teammate on the left to switch engine, model, and capabilities in one click."), design.RoleMuted, p)
			myui.Row().Style(style.Gap(8), style.PaddingTop(4)).Children(func() {
				design.ActionButtonWithIcon("catalog", design.PickLocale(zh, "浏览模板库", "Browse Templates")+" ("+strconv.Itoa(tplCount)+")", design.ButtonSecondary, p).OnClick(func() {
					st.mu.Lock()
					st.templatesOpen = true
					st.mu.Unlock()
					s.MarkDirty()
				})
				design.ActionButtonWithIcon("add", locales.AgentsNewWorker(), design.ButtonPrimary, p).OnClick(func() {
					st.mu.Lock()
					st.createRole = "worker"
					st.mu.Unlock()
					st.createName.Set("")
					st.createDuty.Set("")
					s.MarkDirty()
				})
			})
		})
}
