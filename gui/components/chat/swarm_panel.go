package chat

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// AgentTeamPanelProps configures the multi-agent AgentTeamPanel (Overview | Roster | Board).
type AgentTeamPanelProps struct {
	Swarm             *SwarmView
	ActiveTab         string
	SelectedMember    string
	AgentFilter       string
	BoardReversed     bool
	BoardQuerySig     *myui.Signal[string]
	TranscriptSteps   []ChildStep
	Zh                bool
	OverviewScroll    *myui.ScrollState
	RosterListScroll  *myui.ScrollState
	RosterStepsScroll *myui.ScrollState
	BoardScroll       *myui.ScrollState
	OnSelectTab       func(tab string)
	OnClose           func()
	OnInspectMember   func(SwarmMemberView)
	OnToggleReverse   func()
	OnSelectAgentFilt func(agent string)
}

// SwarmPanelProps is a forwarding alias for AgentTeamPanelProps until callers switch directly.
type SwarmPanelProps = AgentTeamPanelProps

var (
	teamPanelRootStyle = style.Of(
		style.NoShrink(true),
		style.Height(252),
		style.Width(style.Percent(100)),
		style.BorderWidth(0, 0, 1, 0),
		style.Overflow(style.Clip),
	)
	teamPanelHeaderStyle = style.Of(
		style.Direction(style.Horizontal),
		style.NoShrink(true),
		style.Height(34),
		style.PaddingX(12),
		style.Gap(8),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
		style.BorderWidth(0, 0, 1, 0),
	)
	teamPanelGoalCardStyle = style.Of(
		style.Width(style.Percent(100)),
		style.Padding(7, 10, 7, 10),
		style.Gap(2),
		style.Radius(8),
		style.BorderWidth(1),
	)
)

func swarmDotColor(state string, p design.Palette) style.Color {
	switch state {
	case "working":
		return p.Water
	case "waiting":
		return p.Wheat
	case "killed":
		return p.Berry
	default:
		return p.Faint
	}
}

func swarmTone(state string) design.TagTone {
	switch state {
	case "working":
		return design.TagToneInfo
	case "waiting":
		return design.TagToneWait
	case "killed":
		return design.TagToneBad
	default:
		return design.TagToneNeutral
	}
}

// SwarmPanel forwards to AgentTeamPanel until callers switch directly.
func SwarmPanel(p design.Palette, props SwarmPanelProps) {
	AgentTeamPanel(p, props)
}

// AgentTeamPanel renders the multi-agent team inspection panel with shared goal header,
// outcome thread groups, per-agent +added -removed diff counters, roster transcript viewer,
// and @mention / [done] / #seq board feed.
// Preserves labels: chat-swarm-panel, chat-swarm-close, swarm-tab-*, swarm-thread-*,
// swarm-overview-member-*, swarm-roster-member-*, swarm-board-*, swarm-msg-*.
func AgentTeamPanel(p design.Palette, props AgentTeamPanelProps) {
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
		BaseStyle(teamPanelRootStyle, style.Background(p.Side), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().
				BaseStyle(teamPanelHeaderStyle, style.BorderColor(p.Line)).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Grow(1), style.MinWidth(0)).Children(func() {
						if sw.WorkingCount > 0 {
							waterPulseDot(6, true, p.Water)
						} else {
							design.Icon("agents", 13, p.Accent)
						}
						design.Text(TruncateRunes(title, 24), design.RoleMuted, p, style.TextColor(p.Ink), style.SingleLine(true), style.MinWidth(0))
						renderSwarmTabs(p, activeTab, len(sw.Members), max(sw.TotalMessages, int64(len(sw.Messages))), props.OnSelectTab)
					})
					if props.OnClose != nil {
						design.CompactIconButton("close", locales.ChatCloseSwarmPanel(), design.CompactToneDefault, p).
							Label("chat-swarm-close").
							Style(style.NoShrink(true)).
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

func renderSwarmTabs(p design.Palette, activeTab string, memberCount int, msgCount int64, onSelect func(string)) {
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
						design.Text(t.display, design.RoleCaption, p, style.TextColor(fg), style.FontWeight(weight), style.SingleLine(true))
					})
			}
		})
}

func renderSwarmOverview(p design.Palette, props SwarmPanelProps, sw *SwarmView, memberMap map[string]SwarmMemberView) {
	ovSV := design.ScrollContainer(p, func() {
		myui.Column().Style(style.Padding(10, 12, 10, 12), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
			if sw.GoalTitle != "" || sw.GoalLine != "" {
				renderSwarmGoalCard(p, sw)
			}
			if len(sw.Threads) > 0 {
				for _, thread := range sw.Threads {
					renderSwarmThreadCard(p, props, sw, thread, memberMap)
				}
				return
			}
			for _, member := range sw.Members {
				renderSwarmOverviewMemberRow(p, props, member)
			}
		})
	})
	if props.OverviewScroll != nil {
		ovSV.TrackScroll(props.OverviewScroll)
	}
	ovSV.Style(style.Grow(1), style.MinHeight(0))
}

func renderSwarmGoalCard(p design.Palette, sw *SwarmView) {
	myui.Column().BaseStyle(teamPanelGoalCardStyle, style.Background(p.Page), style.BorderColor(p.Line)).Children(func() {
		if sw.GoalTitle != "" {
			design.Text(sw.GoalTitle, design.RoleBody, p)
		}
		if sw.GoalLine != "" {
			design.Text(sw.GoalLine, design.RoleMuted, p)
		}
	})
}

func renderSwarmThreadCard(
	p design.Palette,
	props SwarmPanelProps,
	sw *SwarmView,
	thread SwarmThreadView,
	memberMap map[string]SwarmMemberView,
) {
	myui.Column().Label("swarm-thread-"+thread.ID).Style(style.Width(style.Percent(100)), style.Padding(8, 10, 8, 10), style.Gap(5), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
		design.Text(thread.Title, design.RoleMuted, p, style.TextColor(p.Ink))
		if thread.Goal != "" {
			design.Text(thread.Goal, design.RoleCaption, p, style.TextColor(p.Muted))
		}
		for _, memberName := range thread.Members {
			renderSwarmThreadMemberRow(p, props, sw, memberName, memberMap[memberName])
		}
	})
}

func renderSwarmThreadMemberRow(p design.Palette, props SwarmPanelProps, sw *SwarmView, name string, m SwarmMemberView) {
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
			renderSwarmMemberDot(p, m.State)
			design.Text(name, design.RoleCode, p, style.SingleLine(true))
			if taskText != "" {
				design.Text(TruncateRunes(taskText, 48), design.RoleCaption, p, style.TextColor(p.Muted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			}
			if m.HasDiff {
				renderSwarmMemberDiffStats(p, m, true)
			}
		})
}

func renderSwarmOverviewMemberRow(p design.Palette, props SwarmPanelProps, m SwarmMemberView) {
	myui.ButtonBase().
		Label("swarm-overview-member-"+m.Name).
		Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(6, 8, 6, 8), style.Gap(8), style.Align(style.Center), style.Radius(6), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
		OnClick(func() {
			if props.OnInspectMember != nil {
				props.OnInspectMember(m)
			}
		}).
		Children(func() {
			renderSwarmMemberDot(p, m.State)
			design.Text(m.Name, design.RoleCode, p)
			design.Tag(m.State, swarmTone(m.State), p)
			if m.Task != "" {
				design.Text(TruncateRunes(m.Task, 52), design.RoleCaption, p, style.TextColor(p.Muted), style.Grow(1), style.MinWidth(0))
			}
			if m.HasDiff {
				renderSwarmMemberDiffStats(p, m, false)
			}
		})
}

func renderSwarmMemberDot(p design.Palette, state string) {
	if state == "working" {
		waterPulseDot(6, true, p.Water)
		return
	}
	design.StatusDot(6, swarmDotColor(state, p))
}

func renderSwarmMemberDiffStats(p design.Palette, m SwarmMemberView, compact bool) {
	myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
		if m.DiffAdded > 0 {
			if compact {
				myui.Textf("+%d", m.DiffAdded).Style(design.FontMono(), style.FontSize(10), style.TextColor(p.OkInk), style.SingleLine(true))
			} else {
				myui.Textf("+%d", m.DiffAdded).Style(agentMonoAttrs, style.TextColor(p.OkInk))
			}
		}
		if m.DiffRemoved > 0 {
			if compact {
				myui.Textf("−%d", m.DiffRemoved).Style(design.FontMono(), style.FontSize(10), style.TextColor(p.Berry), style.SingleLine(true))
			} else {
				myui.Textf("−%d", m.DiffRemoved).Style(agentMonoAttrs, style.TextColor(p.Berry))
			}
		}
	})
}

func renderSwarmRoster(p design.Palette, props SwarmPanelProps, sw *SwarmView, memberMap map[string]SwarmMemberView) {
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
		rosterSV := design.ScrollContainer(p, func() {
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
								if m.State == "working" {
									waterPulseDot(6, true, p.Water)
								} else {
									design.StatusDot(6, swarmDotColor(m.State, p))
								}
								design.Text(m.Name, design.RoleCode, p, style.SingleLine(true))
							})
							design.Tag(m.State, swarmTone(m.State), p)
						})
				}
			})
		})
		if props.RosterListScroll != nil {
			rosterSV.TrackScroll(props.RosterListScroll)
		}
		rosterSV.Style(style.Width(210), style.NoShrink(true), style.Height(style.Percent(100)), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line))

		stepsSV := design.ScrollContainer(p, func() {
			myui.Column().Style(style.Padding(8, 12, 8, 12), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
				sel, ok := memberMap[props.SelectedMember]
				if !ok {
					design.Text(locales.ChatSelectASwarmMember(), design.RoleMuted, p, style.TextColor(p.Faint))
					return
				}
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					design.Text(sel.Name, design.RoleCode, p)
					design.Tag(sel.State, swarmTone(sel.State), p)
					if sel.Model != "" {
						design.Tag(sel.Model, design.TagToneNeutral, p)
					}
				})
				if len(props.TranscriptSteps) == 0 {
					design.Text(locales.ChatNoTranscriptStepsRecorded(), design.RoleMuted, p, style.TextColor(p.Faint))
					return
				}
				for _, step := range props.TranscriptSteps {
					ChildStepRow(p, step)
				}
			})
		})
		if props.RosterStepsScroll != nil {
			stepsSV.TrackScroll(props.RosterStepsScroll)
		}
		stepsSV.Style(style.Grow(1), style.MinWidth(0), style.Height(style.Percent(100)))
	})
}

func renderSwarmBoard(p design.Palette, props SwarmPanelProps, sw *SwarmView, agentFilter string) {
	querySig := props.BoardQuerySig
	if querySig == nil {
		querySig = myui.NewSignal("")
	}
	agents := collectSwarmBoardAgents(sw.Messages)

	myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100))).Children(func() {
		renderSwarmBoardControls(p, props, querySig)
		if len(agents) > 1 {
			renderSwarmBoardAgentFilters(p, props, agents, agentFilter)
		}
		boardSV := design.ScrollContainer(p, func() {
			myui.Dynamic(func() {
				query := strings.ToLower(strings.TrimSpace(querySig.Get()))
				filtered := filterSwarmBoardMessages(sw.Messages, agentFilter, query, props.BoardReversed)
				renderSwarmBoardMessages(p, props.Zh, filtered)
			})
		})
		if props.BoardScroll != nil {
			boardSV.TrackScroll(props.BoardScroll)
		}
		boardSV.Style(style.Grow(1), style.MinHeight(0))
	})
}

func collectSwarmBoardAgents(messages []SwarmMessageView) []string {
	var agents []string
	seen := make(map[string]bool)
	for _, msg := range messages {
		if msg.Agent != "" && !seen[msg.Agent] {
			seen[msg.Agent] = true
			agents = append(agents, msg.Agent)
		}
	}
	return agents
}

func renderSwarmBoardControls(p design.Palette, props SwarmPanelProps, querySig *myui.Signal[string]) {
	myui.Row().
		Style(style.NoShrink(true), style.Padding(6, 10, 6, 10), style.Gap(6), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
		Children(func() {
			design.TextField(querySig, locales.ChatFilterBoardMessages(), p).Label("swarm-board-search").Style(style.Grow(1), style.Height(24))
			orderLabel := locales.ChatOldest()
			if props.BoardReversed {
				orderLabel = locales.ChatNewest()
			}
			design.ActionButton(orderLabel, design.ButtonGhost, p).
				Label("swarm-board-reverse").
				Style(style.Height(24), style.PaddingX(8)).
				OnClick(func() {
					if props.OnToggleReverse != nil {
						props.OnToggleReverse()
					}
				})
		})
}

func renderSwarmBoardAgentFilters(p design.Palette, props SwarmPanelProps, agents []string, agentFilter string) {
	myui.Row().
		Style(style.NoShrink(true), style.Wrap(true), style.Padding(4, 10, 4, 10), style.Gap(4), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
		Children(func() {
			for _, cur := range append([]string{"all"}, agents...) {
				renderSwarmBoardAgentFilterChip(p, props, cur, agentFilter == cur)
			}
		})
}

func renderSwarmBoardAgentFilterChip(p design.Palette, props SwarmPanelProps, cur string, active bool) {
	lbl := cur
	if cur == "all" {
		lbl = design.PickLocale(props.Zh, "全部", "All")
	}
	bg, fg := p.Side, p.Muted
	if active {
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
			myui.Text(lbl).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(fg), style.SingleLine(true))
		})
}

func filterSwarmBoardMessages(messages []SwarmMessageView, agentFilter, query string, reversed bool) []SwarmMessageView {
	var filtered []SwarmMessageView
	for _, msg := range messages {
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
	return filtered
}

func renderSwarmBoardMessages(p design.Palette, zh bool, filtered []SwarmMessageView) {
	myui.Column().Style(style.Padding(8, 12, 8, 12), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
		if len(filtered) == 0 {
			design.Text(design.PickLocale(zh, "没有匹配的协作板消息", "No matching board messages"), design.RoleMuted, p, style.TextColor(p.Faint), style.Padding(12, 4, 12, 4))
			return
		}
		for _, m := range filtered {
			renderSwarmBoardMessageCard(p, m)
		}
	})
}

func renderSwarmBoardMessageCard(p design.Palette, m SwarmMessageView) {
	tokens := ParseBoardTokens(m.Text)
	myui.Column().Label(fmt.Sprintf("swarm-msg-%d", m.Seq)).Style(style.Width(style.Percent(100)), style.Padding(7, 9, 7, 9), style.Gap(4), style.Radius(7), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
		myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
				myui.Textf("#%d", m.Seq).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Faint))
				design.Text(m.Agent, design.RoleCode, p)
			})
			myui.Text(m.Time).Style(design.FontMono(), style.FontSize(10), style.TextColor(p.Faint))
		})
		myui.Row().Style(style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
			for _, tok := range tokens {
				renderSwarmBoardToken(p, tok)
			}
		})
	})
}

func renderSwarmBoardToken(p design.Palette, tok BoardToken) {
	switch tok.Kind {
	case "mention":
		design.Text(tok.Value, design.RoleCode, p, style.TextColor(p.Water))
	case "seq":
		design.Text(tok.Value, design.RoleCode, p)
	case "tag":
		tone := design.TagToneOk
		if tok.Value == "[stall]" || tok.Value == "[blocked]" || tok.Value == "[warn]" {
			tone = design.TagToneWait
		}
		design.Tag(tok.Value, tone, p)
	default:
		design.Text(tok.Value, design.RoleMuted, p, style.TextColor(p.Ink))
	}
}
