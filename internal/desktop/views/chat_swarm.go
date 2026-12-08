package views

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// SwarmPanel renders the multi-agent swarm inspection panel inside Projects ChatPane:
// Overview (thread goals & active tasks), Roster (live member state + clickable child transcript
// backed by `session.childTranscript`), and Board (filterable message feed with `@mention`,
// `#seq`, and `[done]`/`[stall]` token pills).
func SwarmPanel(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	sessionID string,
	swarm *protocol.SessionSwarmState,
) {
	if swarm == nil {
		return
	}

	st.mu.Lock()
	activeTab := st.SwarmTab
	if activeTab == "" {
		activeTab = "overview"
	}
	selectedMember := st.SwarmSelectedMember
	agentFilter := st.SwarmAgentFilter
	if agentFilter == "" {
		agentFilter = "all"
	}
	boardReversed := st.SwarmBoardReversed
	memberMap := make(map[string]protocol.SessionSwarmMember, len(swarm.Members))
	for _, m := range swarm.Members {
		memberMap[m.Name] = m
	}
	var transcriptSteps []protocol.SessionChildStep
	if sel, ok := memberMap[selectedMember]; ok && sel.ConversationId != "" {
		transcriptSteps = append([]protocol.SessionChildStep(nil), st.SessionChildSteps[sel.ConversationId]...)
	}
	st.mu.Unlock()

	title := "Swarm"
	if swarm.Title != nil && *swarm.Title != "" {
		title = *swarm.Title
	}

	myui.Column().
		Label("chat-swarm-panel").
		Style(
			style.NoShrink(true),
			style.Height(252),
			style.Width(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
			// Header bar with tabs: Overview | Roster | Board
			myui.Row().
				Style(
					style.NoShrink(true),
					style.Height(34),
					style.PaddingX(12),
					style.Gap(8),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						components.Icon("agents", 13, p.Accent)
						myui.Text(projectsTruncateRunes(title, 28)).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
						segmentedTabs([]labeledSegment{
							{ID: "overview", Display: locales.CommonOverview(), TestLabel: "swarm-tab-overview"},
							{ID: "roster", Display: fmt.Sprintf("%s %d", locales.ChatRoster(), len(swarm.Members)), TestLabel: "swarm-tab-roster"},
							{ID: "board", Display: fmt.Sprintf("%s %d", locales.ChatBoard(), max(swarm.TotalMessages, int64(len(swarm.Messages)))), TestLabel: "swarm-tab-board"},
						}, activeTab, false, func(next string) {
							st.mu.Lock()
							st.SwarmTab = next
							st.mu.Unlock()
							st.bump(s)
						}, p)
					})

					components.CompactIconButton("close", locales.ChatCloseSwarmPanel(), components.CompactToneDefault, p).
						Label("chat-swarm-close").
						OnClick(func() {
							st.mu.Lock()
							st.SwarmOpen = false
							st.mu.Unlock()
							st.bump(s)
						})
				})

			// Active Swarm Tab Body
			switch activeTab {
			case "roster":
				renderSwarmRosterTab(p, s, st, sessionID, swarm, selectedMember, memberMap, transcriptSteps)
			case "board":
				renderSwarmBoardTab(p, s, st, swarm, agentFilter, boardReversed)
			default:
				renderSwarmOverviewTab(p, s, st, sessionID, swarm, memberMap)
			}
		})
}

func renderSwarmOverviewTab(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	sessionID string,
	swarm *protocol.SessionSwarmState,
	memberMap map[string]protocol.SessionSwarmMember,
) {
	components.ScrollContainer(p, func() {
		myui.Column().Style(style.Padding(10, 12, 10, 12), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
			if swarm.Overview != nil && (swarm.Overview.GoalTitle != nil || swarm.Overview.GoalLine != nil) {
				myui.Column().Style(style.Gap(2)).Children(func() {
					if swarm.Overview.GoalTitle != nil && *swarm.Overview.GoalTitle != "" {
						myui.Text(*swarm.Overview.GoalTitle).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(500),
							style.TextColor(p.Ink),
						)
					}
					if swarm.Overview.GoalLine != nil && *swarm.Overview.GoalLine != "" {
						myui.Text(*swarm.Overview.GoalLine).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.TextColor(p.Muted),
						)
					}
				})
			}

			if swarm.Overview != nil && len(swarm.Overview.Threads) > 0 {
				for _, th := range swarm.Overview.Threads {
					thread := th
					myui.Column().
						Label("swarm-thread-"+thread.Id).
						Style(
							style.Width(style.Percent(100)),
							style.Padding(8, 10, 8, 10),
							style.Gap(5),
							style.Radius(8),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Text(thread.Title).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.FontWeight(500),
								style.TextColor(p.Ink),
							)
							if thread.Goal != nil && *thread.Goal != "" {
								myui.Text(*thread.Goal).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11),
									style.TextColor(p.Muted),
								)
							}
							for _, memberName := range thread.Members {
								name := memberName
								m := memberMap[name]
								taskText := swarm.Overview.Tasks[name]
								if taskText == "" && m.Task != nil {
									taskText = *m.Task
								}
								myui.ButtonBase().
									Label("swarm-overview-member-"+name).
									Style(
										style.Direction(style.Horizontal),
										style.Width(style.Percent(100)),
										style.Padding(4, 6, 4, 6),
										style.Gap(6),
										style.Align(style.Center),
										style.Radius(5),
										style.Cursor(style.CursorPointer),
										style.Hover(style.Background(p.Hover)),
									).
									OnClick(func() {
										st.inspectSwarmMember(s, sessionID, m)
									}).
									Children(func() {
										components.StatusDot(6, swarmMemberDotColor(m.State, p))
										myui.Text(name).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(11),
											style.FontWeight(500),
											style.TextColor(p.Ink),
											style.SingleLine(true),
										)
										if taskText != "" {
											myui.Text(projectsTruncateRunes(taskText, 48)).Style(
												style.Grow(1),
												style.MinWidth(0),
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(11),
												style.TextColor(p.Muted),
												style.SingleLine(true),
											)
										}
										if m.DiffAdded != nil || m.DiffRemoved != nil {
											add, rem := int64(0), int64(0)
											if m.DiffAdded != nil {
												add = *m.DiffAdded
											}
											if m.DiffRemoved != nil {
												rem = *m.DiffRemoved
											}
											myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
												if add > 0 {
													myui.Textf("+%d", add).Style(
														style.Font(components.DefaultTypography.Mono),
														style.FontSize(10),
														style.TextColor(p.OkInk),
														style.SingleLine(true),
													)
												}
												if rem > 0 {
													myui.Textf("−%d", rem).Style(
														style.Font(components.DefaultTypography.Mono),
														style.FontSize(10),
														style.TextColor(p.Berry),
														style.SingleLine(true),
													)
												}
											})
										}
									})
							}
						})
				}
			} else {
				// Fallback roster summary when no explicit threads are present
				for _, member := range swarm.Members {
					m := member
					myui.ButtonBase().
						Label("swarm-overview-member-"+m.Name).
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Padding(6, 8, 6, 8),
							style.Gap(8),
							style.Align(style.Center),
							style.Radius(6),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							st.inspectSwarmMember(s, sessionID, m)
						}).
						Children(func() {
							components.StatusDot(6, swarmMemberDotColor(m.State, p))
							myui.Text(m.Name).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Ink))
							components.Tag(string(m.State), swarmMemberTone(m.State), p)
							if m.Task != nil && *m.Task != "" {
								myui.Text(projectsTruncateRunes(*m.Task, 52)).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
							}
						})
				}
			}
		})
	}).Style(style.Grow(1), style.MinHeight(0))
}

func renderSwarmRosterTab(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	sessionID string,
	swarm *protocol.SessionSwarmState,
	selectedMember string,
	memberMap map[string]protocol.SessionSwarmMember,
	transcriptSteps []protocol.SessionChildStep,
) {
	sorted := append([]protocol.SessionSwarmMember(nil), swarm.Members...)
	slices.SortStableFunc(sorted, func(a, b protocol.SessionSwarmMember) int {
		if a.Role == protocol.SessionSwarmRoleCoordinator && b.Role != protocol.SessionSwarmRoleCoordinator {
			return -1
		}
		if b.Role == protocol.SessionSwarmRoleCoordinator && a.Role != protocol.SessionSwarmRoleCoordinator {
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})

	myui.Row().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100))).Children(func() {
		// Left member roster list
		components.ScrollContainer(p, func() {
			myui.Column().Style(style.Padding(8), style.Gap(4), style.Width(style.Percent(100))).Children(func() {
				for _, member := range sorted {
					m := member
					active := m.Name == selectedMember
					bg := p.Page
					border := p.Line
					if active {
						bg = p.Selected
						border = p.Accent
					}
					myui.ButtonBase().
						Label("swarm-roster-member-"+m.Name).
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Padding(6, 8, 6, 8),
							style.Gap(6),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
							style.Radius(6),
							style.Background(bg),
							style.BorderWidth(1),
							style.BorderColor(border),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							st.inspectSwarmMember(s, sessionID, m)
						}).
						Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6), style.MinWidth(0)).Children(func() {
								components.StatusDot(6, swarmMemberDotColor(m.State, p))
								myui.Text(m.Name).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(11.5),
									style.FontWeight(500),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
							})
							components.Tag(string(m.State), swarmMemberTone(m.State), p)
						})
				}
			})
		}).Style(style.Width(210), style.NoShrink(true), style.Height(style.Percent(100)), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line))

		// Right member detail & live childTranscript viewer
		components.ScrollContainer(p, func() {
			myui.Column().Style(style.Padding(8, 12, 8, 12), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				sel, ok := memberMap[selectedMember]
				if !ok {
					myui.Text(locales.ChatSelectASwarmMember()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11.5),
						style.TextColor(p.Faint),
					)
					return
				}
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					myui.Text(sel.Name).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
					components.Tag(string(sel.State), swarmMemberTone(sel.State), p)
					if sel.Model != nil && *sel.Model != "" {
						components.PillBadge(*sel.Model, p)
					}
				})
				if len(transcriptSteps) == 0 {
					myui.Text(locales.ChatNoTranscriptStepsRecorded()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11.5),
						style.TextColor(p.Faint),
					)
					return
				}
				for _, step := range transcriptSteps {
					renderSwarmChildStepRow(p, step)
				}
			})
		}).Style(style.Grow(1), style.MinWidth(0), style.Height(style.Percent(100)))
	})
}

func renderSwarmBoardTab(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	swarm *protocol.SessionSwarmState,
	agentFilter string,
	reversed bool,
) {
	zh := s != nil && s.Locale == protocol.LocaleZh
	// Collect distinct message authors for filter chips.
	var agents []string
	seenAgents := make(map[string]bool)
	for _, msg := range swarm.Messages {
		if msg.Agent != "" && !seenAgents[msg.Agent] {
			seenAgents[msg.Agent] = true
			agents = append(agents, msg.Agent)
		}
	}

	// Keep search TextField OUTSIDE the reactive list Dynamic so typing never drops focus.
	myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100))).Children(func() {
		myui.Row().
			Style(
				style.NoShrink(true),
				style.Padding(6, 10, 6, 10),
				style.Gap(6),
				style.Align(style.Center),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
			).
			Children(func() {
				components.TextField(st.SwarmBoardQuery, locales.ChatFilterBoardMessages(), p).
					Label("swarm-board-search").
					Style(style.Grow(1), style.Height(24))
				orderLabel := locales.ChatOldest()
				if reversed {
					orderLabel = locales.ChatNewest()
				}
				components.ActionButton(orderLabel, components.ButtonGhost, p).
					Label("swarm-board-reverse").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(func() {
						st.mu.Lock()
						st.SwarmBoardReversed = !st.SwarmBoardReversed
						st.mu.Unlock()
						st.bump(s)
					})
			})

		if len(agents) > 1 {
			myui.Row().
				Style(
					style.NoShrink(true),
					style.Wrap(true),
					style.Padding(4, 10, 4, 10),
					style.Gap(4),
					style.Align(style.Center),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					allOpts := append([]string{"all"}, agents...)
					for _, ag := range allOpts {
						cur := ag
						active := agentFilter == cur
						lbl := cur
						if cur == "all" {
							lbl = "All"
							if zh {
								lbl = "全部"
							}
						}
						bg, fg := p.Side, p.Muted
						if active {
							bg, fg = p.Selected, p.Ink
						}
						myui.ButtonBase().
							Label("swarm-board-filter-"+cur).
							Style(
								style.Height(20),
								style.PaddingX(7),
								style.Align(style.Center),
								style.Radius(5),
								style.Background(bg),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								st.mu.Lock()
								st.SwarmAgentFilter = cur
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								myui.Text(lbl).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(fg), style.SingleLine(true))
							})
					}
				})
		}

		components.ScrollContainer(p, func() {
			myui.Dynamic(func() {
				query := strings.ToLower(strings.TrimSpace(st.SwarmBoardQuery.Get()))

				var filtered []protocol.SessionSwarmMessage
				for _, msg := range swarm.Messages {
					if agentFilter != "all" && msg.Agent != agentFilter {
						continue
					}
					if query != "" && !strings.Contains(strings.ToLower(msg.Text+" "+msg.Agent+fmt.Sprintf(" #%d", msg.Seq)), query) {
						continue
					}
					filtered = append(filtered, msg)
				}
				if reversed {
					slices.Reverse(filtered)
				}

				myui.Column().Style(style.Padding(8, 12, 8, 12), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
					if len(filtered) == 0 {
						emptyMsg := "No matching board messages"
						if zh {
							emptyMsg = "没有匹配的协作板消息"
						}
						myui.Text(emptyMsg).Style(
							style.Padding(12, 4, 12, 4),
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Faint),
						)
						return
					}
					for _, msg := range filtered {
						m := msg
						tokens := ParseBoardTokens(m.Text)
						myui.Column().
							Label(fmt.Sprintf("swarm-msg-%d", m.Seq)).
							Style(
								style.Width(style.Percent(100)),
								style.Padding(7, 9, 7, 9),
								style.Gap(4),
								style.Radius(7),
								style.Background(p.Page),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
							).
							Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
									myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
										myui.Textf("#%d", m.Seq).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint))
										myui.Text(m.Agent).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Ink))
									})
									myui.Text(m.Time).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
								})
								myui.Row().Style(style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
									for _, tok := range tokens {
										switch tok.Kind {
										case "mention":
											myui.Text(tok.Value).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Water))
										case "seq":
											myui.Text(tok.Value).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Ink))
										case "tag":
											tone := components.TagToneOk
											if tok.Value == "[stall]" || tok.Value == "[blocked]" || tok.Value == "[warn]" {
												tone = components.TagToneWait
											}
											components.Tag(tok.Value, tone, p)
										default:
											myui.Text(tok.Value).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Ink))
										}
									}
								})
							})
					}
				})
			})
		}).Style(style.Grow(1), style.MinHeight(0))
	})
}

func renderSwarmChildStepRow(p components.Palette, step protocol.SessionChildStep) {
	myui.Column().
		Label(fmt.Sprintf("swarm-transcript-step-%d", step.StepIndex)).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(7, 9, 7, 9),
			style.Gap(4),
			style.Radius(6),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					myui.Textf("#%d", step.StepIndex).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
					myui.Text(step.Kind).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
				})
				if step.InputTokens != nil || step.OutputTokens != nil {
					inTok, outTok := int64(0), int64(0)
					if step.InputTokens != nil {
						inTok = *step.InputTokens
					}
					if step.OutputTokens != nil {
						outTok = *step.OutputTokens
					}
					myui.Textf("%s -> %s", FormatChatTokens(inTok), FormatChatTokens(outTok)).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(10),
						style.TextColor(p.Faint),
					)
				}
			})
			if step.Content != nil && *step.Content != "" {
				myui.Text(*step.Content).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Ink))
			}
			if step.Error != nil && *step.Error != "" {
				myui.Text(*step.Error).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Berry))
			}
		})
}

func swarmMemberDotColor(state protocol.SessionSwarmMemberState, p components.Palette) style.Color {
	switch state {
	case protocol.SessionSwarmMemberStateWorking:
		return p.Leaf
	case protocol.SessionSwarmMemberStateWaiting:
		return p.Wheat
	case protocol.SessionSwarmMemberStateKilled:
		return p.Berry
	default:
		return p.Faint
	}
}

func swarmMemberTone(state protocol.SessionSwarmMemberState) components.TagTone {
	switch state {
	case protocol.SessionSwarmMemberStateWorking:
		return components.TagToneOk
	case protocol.SessionSwarmMemberStateWaiting:
		return components.TagToneWait
	case protocol.SessionSwarmMemberStateKilled:
		return components.TagToneBad
	default:
		return components.TagToneNeutral
	}
}

func (st *projectsViewState) inspectSwarmMember(s *shell.Shell, sessionID string, member protocol.SessionSwarmMember) {
	st.mu.Lock()
	st.SwarmTab = "roster"
	st.SwarmSelectedMember = member.Name
	st.mu.Unlock()
	if sessionID != "" && member.ConversationId != "" {
		st.loadChildTranscriptRPC(s, sessionID, member.ConversationId)
	}
	st.bump(s)
}

func (st *projectsViewState) toggleChatExpandedKey(s *shell.Shell, key string) {
	st.mu.Lock()
	if st.ChatExpandedKeys == nil {
		st.ChatExpandedKeys = make(map[string]bool)
	}
	st.ChatExpandedKeys[key] = !st.ChatExpandedKeys[key]
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) toggleInteractionOption(s *shell.Shell, requestID, optID string, multi, allowCustom bool) {
	st.mu.Lock()
	if st.InteractionChoices == nil {
		st.InteractionChoices = make(map[string]map[string]bool)
	}
	cur := st.InteractionChoices[requestID]
	if multi {
		if cur == nil {
			cur = make(map[string]bool)
		}
		cur[optID] = !cur[optID]
	} else {
		wasSelected := cur != nil && cur[optID]
		cur = make(map[string]bool)
		if !wasSelected || !allowCustom {
			cur[optID] = true
		}
	}
	st.InteractionChoices[requestID] = cur
	if sig, ok := st.PromptInputs["interaction:"+requestID]; ok && strings.TrimSpace(sig.Peek()) != "" {
		sig.Set("")
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) submitInteractionResponse(
	s *shell.Shell,
	sessionID string,
	req protocol.SessionInteractionRequest,
	picked map[string]bool,
) bool {
	replySig := st.promptInputSignal("interaction", req.RequestId)
	custom := strings.TrimSpace(replySig.Get())
	if custom != "" {
		return st.respondInteractionRPC(s, sessionID, req.RequestId, custom, false)
	}
	var chosenIDs []string
	for _, opt := range req.Options {
		if picked[opt.Id] {
			chosenIDs = append(chosenIDs, opt.Id)
		}
	}
	if len(chosenIDs) == 0 {
		return false
	}
	if s != nil && s.Bridge != nil && sessionID != "" && req.RequestId != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		payload := protocol.SessionRespondInteractionInput{
			Id:        sessionID,
			RequestId: req.RequestId,
			Cancelled: new(false),
		}
		if req.MultiSelect {
			payload.OptionIds = &chosenIDs
		} else {
			payload.OptionId = new(chosenIDs[0])
		}
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionRespondInteraction.Op(), payload); err != nil {
			st.mu.Lock()
			if st.PromptErrors == nil {
				st.PromptErrors = make(map[string]string)
			}
			st.PromptErrors[req.RequestId] = err.Error()
			st.mu.Unlock()
			st.bump(s)
			return false
		}
	}
	st.mu.Lock()
	st.ResolvedRequests[req.RequestId] = true
	st.clearPromptStateLocked(req.RequestId)
	st.mu.Unlock()
	st.InteractionReplyInput.Set("")
	st.loadSessionEventsRPC(s, sessionID)
	st.bump(s)
	return true
}

func (st *projectsViewState) removePendingAttachment(s *shell.Shell, idx int) {
	st.mu.Lock()
	if idx >= 0 && idx < len(st.PendingAttachments) {
		st.PendingAttachments = append(st.PendingAttachments[:idx], st.PendingAttachments[idx+1:]...)
	}
	if idx >= 0 && idx < len(st.PendingAttachNames) {
		st.PendingAttachNames = append(st.PendingAttachNames[:idx], st.PendingAttachNames[idx+1:]...)
	}
	activeKey := st.ActiveSessionUIKey
	if activeKey == "" {
		activeKey = st.activeSessionKeyLocked()
	}
	if ui := st.SessionUI[activeKey]; ui != nil {
		ui.PendingAttachments = append([]string(nil), st.PendingAttachments...)
		ui.PendingAttachNames = append([]string(nil), st.PendingAttachNames...)
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) executeSlashItem(s *shell.Shell, repo *projectRepoEntry, sessionID string, item SlashItem) {
	switch item.Action {
	case SlashActionCompact:
		st.ChatDraft.Set("")
		st.compactSessionRPC(s, sessionID)
	case SlashActionClear:
		st.ChatDraft.Set("")
		st.mu.Lock()
		st.PendingAttachments = nil
		st.PendingAttachNames = nil
		st.EditingSeq = 0
		st.EditingPreview = ""
		st.QueuedPrompts = nil
		activeKey := st.ActiveSessionUIKey
		if activeKey == "" {
			activeKey = st.activeSessionKeyLocked()
		}
		if ui := st.SessionUI[activeKey]; ui != nil {
			ui.Draft = ""
			ui.PendingAttachments = nil
			ui.PendingAttachNames = nil
			ui.EditingSeq = 0
			ui.EditingPreview = ""
			ui.QueuedPrompts = nil
		}
		st.SessionStatusNotice = locales.ChatClearedDraft()
		st.mu.Unlock()
		if repo != nil {
			st.openWorkspaceSessionRPC(s, repo, "")
		}
		st.bump(s)
	case SlashActionStop:
		st.ChatDraft.Set("")
		st.stopSessionRPC(s, sessionID)
	case SlashActionModel:
		st.ChatDraft.Set("")
		st.cycleChatModelRPC(s, sessionID)
	case SlashActionEffort:
		st.ChatDraft.Set("")
		st.cycleChatEffortRPC(s, sessionID)
	case SlashActionPlan:
		st.ChatDraft.Set("")
		st.mu.Lock()
		if st.ActivePermissionMode == protocol.SessionPermissionModePlan {
			st.ActivePermissionMode = protocol.SessionPermissionModeAsk
		} else {
			st.ActivePermissionMode = protocol.SessionPermissionModePlan
		}
		mode := st.ActivePermissionMode
		activeKey := st.ActiveSessionUIKey
		if activeKey == "" {
			activeKey = st.activeSessionKeyLocked()
		}
		if ui := st.SessionUI[activeKey]; ui != nil {
			ui.ActivePermissionMode = mode
		}
		st.mu.Unlock()
		if s != nil && s.Bridge != nil && sessionID != "" {
			ctx, cancel := rpcTimeoutCtx()
			defer cancel()
			_, _ = s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
				Id:             sessionID,
				PermissionMode: new(mode),
			})
		}
		st.bump(s)
	case SlashActionReview:
		st.ChatDraft.Set("")
		st.sendSessionPromptRPC(s, repo, "Review the current uncommitted Git diff and summarize any bugs or risks.")
	default:
		st.ChatDraft.Set("/" + item.Name + " ")
		st.bump(s)
	}
}

func (st *projectsViewState) submitChatComposer(s *shell.Shell, repo *projectRepoEntry, sessionID string) {
	draft := strings.TrimSpace(st.ChatDraft.Get())
	if sq, ok := SlashQuery(draft); ok && sq != "" {
		st.mu.Lock()
		cmds := append([]protocol.SessionSlashCommand(nil), st.SlashCommands...)
		st.mu.Unlock()
		matches := SlashItems(cmds, sq)
		if len(matches) > 0 && strings.EqualFold(matches[0].Name, sq) && matches[0].Action != "" {
			st.executeSlashItem(s, repo, sessionID, matches[0])
			return
		}
	}
	st.mu.Lock()
	st.HistoryIdx = 0
	st.HistorySavedDraft = ""
	st.HistoryRecalled = ""
	if st.DraftBySessionID != nil {
		delete(st.DraftBySessionID, sessionDraftKey(repo, sessionID))
	}
	targetKey := st.sessionKeyForRepoSessionLocked(repo, sessionID)
	activeKey := st.ActiveSessionUIKey
	if activeKey == "" {
		activeKey = st.activeSessionKeyLocked()
	}
	working := st.SessionWorking[sessionID]
	hasAttach := len(st.PendingAttachments) > 0
	if targetKey != "" && activeKey != "" && targetKey != activeKey {
		if ui := st.SessionUI[targetKey]; ui != nil {
			hasAttach = len(ui.PendingAttachments) > 0
		} else {
			hasAttach = false
		}
	}
	if working && draft != "" && !hasAttach {
		st.ensureSessionUIMapLocked()
		if targetKey == "" || targetKey == activeKey {
			st.QueuedPrompts = append(st.QueuedPrompts, draft)
		}
		if targetKey != "" {
			ui := st.SessionUI[targetKey]
			if ui == nil {
				ui = st.defaultSessionUILocked("")
				st.SessionUI[targetKey] = ui
			}
			ui.QueuedPrompts = append(ui.QueuedPrompts, draft)
		}
		st.mu.Unlock()
		st.ChatDraft.Set("")
		st.bump(s)
		return
	}
	st.mu.Unlock()
	st.jumpChatFeedToLatest()
	st.sendSessionPromptToSessionRPC(s, repo, sessionID, draft, nil, true)
}

func (st *projectsViewState) selectChatAgent(s *shell.Shell, agentID, runtimeID string) {
	st.mu.Lock()
	st.ActiveAgentID = agentID
	if runtimeID != "" {
		st.ActiveRuntime = runtimeID
		st.UserPickedRuntime = true
		for _, rt := range st.Runtimes {
			if strings.EqualFold(rt.Id, runtimeID) || (IsAntigravityRuntime(rt.Id) && IsAntigravityRuntime(runtimeID)) {
				if dm := defaultModelForRuntimeInfo(rt); dm != "" {
					st.ActiveModel = dm
				}
				break
			}
		}
		if repo := st.activeRepoLocked(); repo != nil {
			if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
				sw.Chat.Kind.Runtime = runtimeID
			}
		}
	}
	activeKey := st.ActiveSessionUIKey
	if activeKey == "" {
		activeKey = st.activeSessionKeyLocked()
	}
	if activeKey != "" {
		st.ensureSessionUIMapLocked()
		ui := st.SessionUI[activeKey]
		if ui == nil {
			ui = st.defaultSessionUILocked(runtimeID)
			st.SessionUI[activeKey] = ui
		}
		ui.ActiveAgentID = st.ActiveAgentID
		if runtimeID != "" {
			ui.ActiveRuntime = st.ActiveRuntime
			ui.UserPickedRuntime = true
			ui.ActiveModel = st.ActiveModel
		}
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) selectChatModelRPC(s *shell.Shell, sessionID, modelID string) {
	st.mu.Lock()
	prevModel := st.ActiveModel
	st.ActiveModel = modelID
	st.ModelMenuOpen = false
	targetKey := "sess:" + sessionID
	if sessionID == "" {
		targetKey = st.ActiveSessionUIKey
		if targetKey == "" {
			targetKey = st.activeSessionKeyLocked()
		}
	}
	var prevUIModel string
	var hasUI bool
	if targetKey != "" {
		st.ensureSessionUIMapLocked()
		if ui := st.SessionUI[targetKey]; ui != nil {
			prevUIModel = ui.ActiveModel
			hasUI = true
			ui.ActiveModel = modelID
		}
	}
	st.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:    sessionID,
			Model: new(modelID),
		}); err != nil {
			st.mu.Lock()
			st.ActiveModel = prevModel
			if hasUI && st.SessionUI[targetKey] != nil {
				st.SessionUI[targetKey].ActiveModel = prevUIModel
			}
			st.mu.Unlock()
			s.NotifyError(locales.CommonModel(), err)
			st.bump(s)
			return
		}
	}
	st.bump(s)
}

func (st *projectsViewState) selectChatEffortRPC(s *shell.Shell, sessionID, effort string) {
	st.mu.Lock()
	prevEffort := st.ActiveEffort
	st.ActiveEffort = effort
	st.ModelMenuOpen = false
	targetKey := "sess:" + sessionID
	if sessionID == "" {
		targetKey = st.ActiveSessionUIKey
		if targetKey == "" {
			targetKey = st.activeSessionKeyLocked()
		}
	}
	var prevUIEffort string
	var hasUI bool
	if targetKey != "" {
		st.ensureSessionUIMapLocked()
		if ui := st.SessionUI[targetKey]; ui != nil {
			prevUIEffort = ui.ActiveEffort
			hasUI = true
			ui.ActiveEffort = effort
		}
	}
	st.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:     sessionID,
			Effort: new(effort),
		}); err != nil {
			st.mu.Lock()
			st.ActiveEffort = prevEffort
			if hasUI && st.SessionUI[targetKey] != nil {
				st.SessionUI[targetKey].ActiveEffort = prevUIEffort
			}
			st.mu.Unlock()
			s.NotifyError(locales.ChatThoughtLevel(), err)
			st.bump(s)
			return
		}
	}
	st.bump(s)
}

func (st *projectsViewState) selectPermissionModeRPC(s *shell.Shell, sessionID string, mode protocol.SessionPermissionMode) {
	st.mu.Lock()
	prevMode := st.ActivePermissionMode
	st.ActivePermissionMode = mode
	st.ModeMenuOpen = false
	targetKey := "sess:" + sessionID
	if sessionID == "" {
		targetKey = st.ActiveSessionUIKey
		if targetKey == "" {
			targetKey = st.activeSessionKeyLocked()
		}
	}
	var prevUIMode protocol.SessionPermissionMode
	var hasUI bool
	if targetKey != "" {
		st.ensureSessionUIMapLocked()
		if ui := st.SessionUI[targetKey]; ui != nil {
			prevUIMode = ui.ActivePermissionMode
			hasUI = true
			ui.ActivePermissionMode = mode
		}
	}
	st.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:             sessionID,
			PermissionMode: new(mode),
		}); err != nil {
			st.mu.Lock()
			st.ActivePermissionMode = prevMode
			if hasUI && st.SessionUI[targetKey] != nil {
				st.SessionUI[targetKey].ActivePermissionMode = prevUIMode
			}
			st.mu.Unlock()
			s.NotifyError(locales.ChannelsError(), err)
			st.bump(s)
			return
		}
	}
	st.bump(s)
}

func (st *projectsViewState) forwardAssistantMessageRPC(s *shell.Shell, text string) {
	clean := strings.TrimSpace(text)
	if clean == "" || s == nil || s.Bridge == nil {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	_, err := s.Bridge.Call(ctx, protocol.EndpointChannelMessageSend.Op(), protocol.SayRequest{
		Id:   "general",
		Text: clean,
	})
	st.mu.Lock()
	if err != nil {
		st.SessionStatusNotice = err.Error()
	} else {
		st.SessionStatusNotice = locales.ChatForwardedToGeneral()
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) cycleChatModelRPC(s *shell.Shell, sessionID string) {
	st.mu.Lock()
	modelOpts, _ := runtimeModelsFor(st.Runtimes, st.ActiveRuntime)
	models := make([]string, 0, len(modelOpts))
	for _, m := range modelOpts {
		if m.ID != "" {
			models = append(models, m.ID)
		}
	}
	if len(models) == 0 {
		models = []string{"claude-sonnet-4-6", "claude-opus-4-6", "gpt-5.4", "gemini-3-pro"}
	}
	next := models[0]
	for i, m := range models {
		if m == st.ActiveModel {
			next = models[(i+1)%len(models)]
			break
		}
	}
	prevModel := st.ActiveModel
	st.ActiveModel = next
	st.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ChatSwitchedModel(), next)
	st.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:    sessionID,
			Model: new(next),
		}); err != nil {
			st.mu.Lock()
			st.ActiveModel = prevModel
			st.SessionStatusNotice = ""
			st.mu.Unlock()
			s.NotifyError(locales.CommonModel(), err)
			st.bump(s)
			return
		}
	}
	st.bump(s)
}

func (st *projectsViewState) cycleChatEffortRPC(s *shell.Shell, sessionID string) {
	st.mu.Lock()
	_, levels := runtimeModelsFor(st.Runtimes, st.ActiveRuntime)
	if len(levels) == 0 {
		levels = []string{"low", "medium", "high"}
	}
	next := levels[0]
	for i, lv := range levels {
		if lv == st.ActiveEffort {
			next = levels[(i+1)%len(levels)]
			break
		}
	}
	prevEffort := st.ActiveEffort
	st.ActiveEffort = next
	st.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ChatThoughtLevel(), next)
	st.mu.Unlock()

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSetConfig.Op(), protocol.SessionSetConfigInput{
			Id:     sessionID,
			Effort: new(next),
		}); err != nil {
			st.mu.Lock()
			st.ActiveEffort = prevEffort
			st.SessionStatusNotice = ""
			st.mu.Unlock()
			s.NotifyError(locales.ChatThoughtLevel(), err)
			st.bump(s)
			return
		}
	}
	st.bump(s)
}

func (st *projectsViewState) toggleVoiceDictate(s *shell.Shell) {
	st.mu.Lock()
	st.VoiceRecording = !st.VoiceRecording
	rec := st.VoiceRecording
	if rec {
		st.SessionStatusNotice = locales.ChatListeningForVoiceDictation()
	} else {
		st.SessionStatusNotice = locales.ChatVoiceDictationStopped()
	}
	st.mu.Unlock()
	st.bump(s)
}

// ProjectsChatSnapshot exposes read-only Agent ChatUI state for behavioral tests and telemetry.
type ProjectsChatSnapshot struct {
	ActiveSessionID string
	ActiveRuntime   string
	ActiveModel     string
	ActiveEffort    string
	PermissionMode  protocol.SessionPermissionMode
	Draft           string
	EventCount      int
	AttachCount     int
	AttachIDs       []string
	TelemetryOpen   bool
	TaskHudOpen     bool
	SwarmOpen       bool
	SwarmTab        string
	SwarmMember     string
	VoiceRecording  bool
	StatusNotice    string
	ExpandedKeys    map[string]bool
	ResolvedCount   int
}

// SnapshotProjectsChatUI returns a thread-safe snapshot of `/projects` Agent ChatUI state.
func SnapshotProjectsChatUI(w *Workbench) ProjectsChatSnapshot {
	st := projectsStateFor(w)
	st.mu.Lock()
	defer st.mu.Unlock()
	var sid string
	if repo := st.activeRepoLocked(); repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	exp := make(map[string]bool, len(st.ChatExpandedKeys))
	maps.Copy(exp, st.ChatExpandedKeys)
	return ProjectsChatSnapshot{
		ActiveSessionID: sid,
		ActiveRuntime:   st.ActiveRuntime,
		ActiveModel:     st.ActiveModel,
		ActiveEffort:    st.ActiveEffort,
		PermissionMode:  st.ActivePermissionMode,
		Draft:           st.ChatDraft.Get(),
		EventCount:      len(st.SessionEvents[sid]),
		AttachCount:     len(st.PendingAttachments),
		AttachIDs:       append([]string(nil), st.PendingAttachments...),
		TelemetryOpen:   st.TelemetryOpen,
		TaskHudOpen:     st.TaskHudOpen,
		SwarmOpen:       st.SwarmOpen,
		SwarmTab:        st.SwarmTab,
		SwarmMember:     st.SwarmSelectedMember,
		VoiceRecording:  st.VoiceRecording,
		StatusNotice:    st.SessionStatusNotice,
		ExpandedKeys:    exp,
		ResolvedCount:   len(st.ResolvedRequests),
	}
}

// InjectProjectsChatStateForTest seeds session events and swarm state into a headless test Workbench
// so interactive ChatFeed / PlanCard / PromptCards / FloatingTaskHud / TelemetryPopover / SwarmPanel
// rendering and RPC flows can be verified deterministically.
func InjectProjectsChatStateForTest(
	w *Workbench,
	s *shell.Shell,
	sessionID string,
	events []protocol.SessionEvent,
	swarm *protocol.SessionSwarmState,
	slashCmds []protocol.SessionSlashCommand,
) {
	st := projectsStateFor(w)
	st.mu.Lock()
	if repo := st.activeRepoLocked(); repo != nil {
		repo.Layout.EnsureSession(repo.Path)
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil && sessionID != "" {
			sw.Chat.Kind.SessionID = sessionID
		}
	}
	if sessionID != "" && events != nil {
		st.SessionEvents[sessionID] = append([]protocol.SessionEvent(nil), events...)
	}
	if swarm != nil {
		st.SessionSwarms[sessionID] = swarm
	}
	if slashCmds != nil {
		st.SlashCommands = append([]protocol.SessionSlashCommand(nil), slashCmds...)
	}
	st.mu.Unlock()
	st.bump(s)
}
