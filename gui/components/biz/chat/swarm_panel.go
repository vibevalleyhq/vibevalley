package chat

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// SwarmPanelProps configures the multi-agent SwarmPanel (Overview | Roster | Board).
type SwarmPanelProps struct {
	Swarm             *SwarmView
	ActiveTab         string
	SelectedMember    string
	AgentFilter       string
	BoardReversed     bool
	BoardQuerySig     *myui.Signal[string]
	TranscriptSteps   []ChildStep
	Zh                bool
	OnSelectTab       func(tab string)
	OnClose           func()
	OnInspectMember   func(SwarmMemberView)
	OnToggleReverse   func()
	OnSelectAgentFilt func(agent string)
}

func swarmDotColor(state string, p components.Palette) style.Color {
	switch state {
	case "working":
		return p.Leaf
	case "waiting":
		return p.Wheat
	case "killed":
		return p.Berry
	default:
		return p.Faint
	}
}

func swarmTone(state string) components.TagTone {
	switch state {
	case "working":
		return components.TagToneOk
	case "waiting":
		return components.TagToneWait
	case "killed":
		return components.TagToneBad
	default:
		return components.TagToneNeutral
	}
}

// SwarmPanel renders the multi-agent swarm inspection drawer above ChatFeed.
func SwarmPanel(p components.Palette, props SwarmPanelProps) {
	if props.Swarm == nil {
		return
	}
	sw := props.Swarm
	activeTab := props.ActiveTab
	if activeTab == "" {
		activeTab = "overview"
	}
	agentFilter := props.AgentFilter
	if agentFilter == "" {
		agentFilter = "all"
	}
	title := sw.Title
	if title == "" {
		title = "Swarm"
	}
	memberMap := make(map[string]SwarmMemberView, len(sw.Members))
	for _, m := range sw.Members {
		memberMap[m.Name] = m
	}

	myui.Column().
		Label("chat-swarm-panel").
		Style(style.NoShrink(true), style.Height(252), style.Width(style.Percent(100)), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line), style.Overflow(style.Clip)).
		Children(func() {
			myui.Row().
				Style(style.NoShrink(true), style.Height(34), style.PaddingX(12), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						components.Icon("agents", 13, p.Accent)
						myui.Text(TruncateRunes(title, 28)).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
						renderSwarmTabs(p, activeTab, len(sw.Members), max(sw.TotalMessages, int64(len(sw.Messages))), props.OnSelectTab)
					})
					if props.OnClose != nil {
						components.CompactIconButton("close", locales.ChatCloseSwarmPanel(), components.CompactToneDefault, p).
							Label("chat-swarm-close").
							OnClick(props.OnClose)
					}
				})

			switch activeTab {
			case "roster":
				renderSwarmRoster(p, props, sw, memberMap)
			case "board":
				renderSwarmBoard(p, props, sw, agentFilter)
			default:
				renderSwarmOverview(p, props, sw, memberMap)
			}
		})
}

func renderSwarmTabs(p components.Palette, activeTab string, memberCount int, msgCount int64, onSelect func(string)) {
	tabs := []struct {
		id, display, label string
	}{
		{"overview", locales.CommonOverview(), "swarm-tab-overview"},
		{"roster", fmt.Sprintf("%s %d", locales.ChatRoster(), memberCount), "swarm-tab-roster"},
		{"board", fmt.Sprintf("%s %d", locales.ChatBoard(), msgCount), "swarm-tab-board"},
	}
	myui.Row().
		Style(style.Padding(2), style.Gap(2), style.Radius(7), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
		Children(func() {
			for _, tab := range tabs {
				t := tab
				active := activeTab == t.id
				bg, fg, weight := style.Transparent, p.Muted, 400
				if active {
					bg, fg, weight = p.Selected, p.Ink, 500
				}
				myui.ButtonBase().
					Label(t.label).
					Style(style.Height(22), style.PaddingX(8), style.Align(style.Center), style.Justify(style.Center), style.Radius(5), style.Background(bg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
					OnClick(func() {
						if onSelect != nil {
							onSelect(t.id)
						}
					}).
					Children(func() {
						myui.Text(t.display).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(weight), style.TextColor(fg), style.SingleLine(true))
					})
			}
		})
}

func renderSwarmOverview(p components.Palette, props SwarmPanelProps, sw *SwarmView, memberMap map[string]SwarmMemberView) {
	components.ScrollContainer(p, func() {
		myui.Column().Style(style.Padding(10, 12, 10, 12), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
			if sw.GoalTitle != "" || sw.GoalLine != "" {
				myui.Column().Style(style.Gap(2)).Children(func() {
					if sw.GoalTitle != "" {
						myui.Text(sw.GoalTitle).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.FontWeight(500), style.TextColor(p.Ink))
					}
					if sw.GoalLine != "" {
						myui.Text(sw.GoalLine).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
					}
				})
			}
			if len(sw.Threads) > 0 {
				for _, th := range sw.Threads {
					thread := th
					myui.Column().Label("swarm-thread-"+thread.ID).Style(style.Width(style.Percent(100)), style.Padding(8, 10, 8, 10), style.Gap(5), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
						myui.Text(thread.Title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
						if thread.Goal != "" {
							myui.Text(thread.Goal).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
						}
						for _, memberName := range thread.Members {
							name := memberName
							m := memberMap[name]
							taskText := sw.Tasks[name]
							if taskText == "" {
								taskText = m.Task
							}
							myui.ButtonBase().
								Label("swarm-overview-member-"+name).
								Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(4, 6, 4, 6), style.Gap(6), style.Align(style.Center), style.Radius(5), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
								OnClick(func() {
									if props.OnInspectMember != nil {
										props.OnInspectMember(m)
									}
								}).
								Children(func() {
									components.StatusDot(6, swarmDotColor(m.State, p))
									myui.Text(name).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
									if taskText != "" {
										myui.Text(TruncateRunes(taskText, 48)).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
									}
									if m.HasDiff {
										myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
											if m.DiffAdded > 0 {
												myui.Textf("+%d", m.DiffAdded).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.OkInk), style.SingleLine(true))
											}
											if m.DiffRemoved > 0 {
												myui.Textf("−%d", m.DiffRemoved).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Berry), style.SingleLine(true))
											}
										})
									}
								})
						}
					})
				}
			} else {
				for _, member := range sw.Members {
					m := member
					myui.ButtonBase().
						Label("swarm-overview-member-"+m.Name).
						Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(6, 8, 6, 8), style.Gap(8), style.Align(style.Center), style.Radius(6), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
						OnClick(func() {
							if props.OnInspectMember != nil {
								props.OnInspectMember(m)
							}
						}).
						Children(func() {
							components.StatusDot(6, swarmDotColor(m.State, p))
							myui.Text(m.Name).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Ink))
							components.Tag(m.State, swarmTone(m.State), p)
							if m.Task != "" {
								myui.Text(TruncateRunes(m.Task, 52)).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
							}
						})
				}
			}
		})
	}).Style(style.Grow(1), style.MinHeight(0))
}

func renderSwarmRoster(p components.Palette, props SwarmPanelProps, sw *SwarmView, memberMap map[string]SwarmMemberView) {
	sorted := append([]SwarmMemberView(nil), sw.Members...)
	slices.SortStableFunc(sorted, func(a, b SwarmMemberView) int {
		if a.Role == "coordinator" && b.Role != "coordinator" {
			return -1
		}
		if b.Role == "coordinator" && a.Role != "coordinator" {
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})

	myui.Row().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100))).Children(func() {
		components.ScrollContainer(p, func() {
			myui.Column().Style(style.Padding(8), style.Gap(4), style.Width(style.Percent(100))).Children(func() {
				for _, member := range sorted {
					m := member
					bg, border := p.Page, p.Line
					if m.Name == props.SelectedMember {
						bg, border = p.Selected, p.Accent
					}
					myui.ButtonBase().
						Label("swarm-roster-member-"+m.Name).
						Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(6, 8, 6, 8), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(6), style.Background(bg), style.BorderWidth(1), style.BorderColor(border), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
						OnClick(func() {
							if props.OnInspectMember != nil {
								props.OnInspectMember(m)
							}
						}).
						Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6), style.MinWidth(0)).Children(func() {
								components.StatusDot(6, swarmDotColor(m.State, p))
								myui.Text(m.Name).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
							})
							components.Tag(m.State, swarmTone(m.State), p)
						})
				}
			})
		}).Style(style.Width(210), style.NoShrink(true), style.Height(style.Percent(100)), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line))

		components.ScrollContainer(p, func() {
			myui.Column().Style(style.Padding(8, 12, 8, 12), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				sel, ok := memberMap[props.SelectedMember]
				if !ok {
					myui.Text(locales.ChatSelectASwarmMember()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Faint))
					return
				}
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					myui.Text(sel.Name).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
					components.Tag(sel.State, swarmTone(sel.State), p)
					if sel.Model != "" {
						components.PillBadge(sel.Model, p)
					}
				})
				if len(props.TranscriptSteps) == 0 {
					myui.Text(locales.ChatNoTranscriptStepsRecorded()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Faint))
					return
				}
				for _, step := range props.TranscriptSteps {
					ChildStepRow(p, step)
				}
			})
		}).Style(style.Grow(1), style.MinWidth(0), style.Height(style.Percent(100)))
	})
}

func renderSwarmBoard(p components.Palette, props SwarmPanelProps, sw *SwarmView, agentFilter string) {
	querySig := props.BoardQuerySig
	if querySig == nil {
		querySig = myui.NewSignal("")
	}
	var agents []string
	seenAgents := make(map[string]bool)
	for _, msg := range sw.Messages {
		if msg.Agent != "" && !seenAgents[msg.Agent] {
			seenAgents[msg.Agent] = true
			agents = append(agents, msg.Agent)
		}
	}

	myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100))).Children(func() {
		myui.Row().
			Style(style.NoShrink(true), style.Padding(6, 10, 6, 10), style.Gap(6), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
			Children(func() {
				components.TextField(querySig, locales.ChatFilterBoardMessages(), p).Label("swarm-board-search").Style(style.Grow(1), style.Height(24))
				orderLabel := locales.ChatOldest()
				if props.BoardReversed {
					orderLabel = locales.ChatNewest()
				}
				components.ActionButton(orderLabel, components.ButtonGhost, p).
					Label("swarm-board-reverse").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(func() {
						if props.OnToggleReverse != nil {
							props.OnToggleReverse()
						}
					})
			})

		if len(agents) > 1 {
			myui.Row().
				Style(style.NoShrink(true), style.Wrap(true), style.Padding(4, 10, 4, 10), style.Gap(4), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
				Children(func() {
					for _, ag := range append([]string{"all"}, agents...) {
						cur := ag
						lbl := cur
						if cur == "all" {
							lbl = pickLoc(props.Zh, "全部", "All")
						}
						bg, fg := p.Side, p.Muted
						if agentFilter == cur {
							bg, fg = p.Selected, p.Ink
						}
						myui.ButtonBase().
							Label("swarm-board-filter-"+cur).
							Style(style.Height(20), style.PaddingX(7), style.Align(style.Center), style.Radius(5), style.Background(bg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
							OnClick(func() {
								if props.OnSelectAgentFilt != nil {
									props.OnSelectAgentFilt(cur)
								}
							}).
							Children(func() {
								myui.Text(lbl).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(fg), style.SingleLine(true))
							})
					}
				})
		}

		components.ScrollContainer(p, func() {
			myui.Dynamic(func() {
				query := strings.ToLower(strings.TrimSpace(querySig.Get()))
				var filtered []SwarmMessageView
				for _, msg := range sw.Messages {
					if agentFilter != "all" && msg.Agent != agentFilter {
						continue
					}
					if query != "" && !strings.Contains(strings.ToLower(msg.Text+" "+msg.Agent+fmt.Sprintf(" #%d", msg.Seq)), query) {
						continue
					}
					filtered = append(filtered, msg)
				}
				if props.BoardReversed {
					slices.Reverse(filtered)
				}
				myui.Column().Style(style.Padding(8, 12, 8, 12), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
					if len(filtered) == 0 {
						myui.Text(pickLoc(props.Zh, "没有匹配的协作板消息", "No matching board messages")).Style(style.Padding(12, 4, 12, 4), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Faint))
						return
					}
					for _, msg := range filtered {
						m := msg
						tokens := ParseBoardTokens(m.Text)
						myui.Column().Label(fmt.Sprintf("swarm-msg-%d", m.Seq)).Style(style.Width(style.Percent(100)), style.Padding(7, 9, 7, 9), style.Gap(4), style.Radius(7), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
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
