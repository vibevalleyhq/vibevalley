package sessions

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	biztrajectory "vibevalley.dev/vibevalley/gui/components/biz/trajectory"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

const maxRecentSessionsBeforeFold = 8

type projectSessionGroup struct {
	Key      string
	Name     string
	Sessions []protocol.SessionView
}

func isSessionActive(sess protocol.SessionView) bool {
	return sess.Phase.Tag == protocol.PhaseKindWorking || sess.Phase.Tag == protocol.PhaseKindResting
}

func (pg *Page) isSessionAttention(sess protocol.SessionView) bool {
	if sess.Phase.Tag == protocol.PhaseKindFailed {
		return true
	}
	if sess.LastRun != nil && sess.LastRun.NeedsReconciliation {
		return true
	}
	pg.mu.RLock()
	hasApprovals := len(pg.Approvals[string(sess.Id)]) > 0
	pg.mu.RUnlock()
	return hasApprovals
}

func sessionRecentAt(sess protocol.SessionView) int64 {
	if sess.LastRun != nil && sess.LastRun.At > 0 {
		return sess.LastRun.At
	}
	return sess.HiredAt
}

func (pg *Page) sessionDurationMs(sess protocol.SessionView) int64 {
	pg.mu.RLock()
	st := pg.EventPages[string(sess.Id)]
	pg.mu.RUnlock()
	if st != nil {
		if d := st.Projection.Summary.ModelMs + st.Projection.Summary.ToolMs; d > 0 {
			return d
		}
	}
	if sess.LastRun != nil && sess.LastRun.At > sess.HiredAt {
		return sess.LastRun.At - sess.HiredAt
	}
	return 0
}

func sessionCostCny(sess protocol.SessionView) float64 {
	if sess.Spent != nil && sess.Spent.Cny != nil {
		return float64(*sess.Spent.Cny)
	}
	if sess.LastRun != nil && sess.LastRun.Spent != nil && sess.LastRun.Spent.Cny != nil {
		return float64(*sess.LastRun.Spent.Cny)
	}
	return 0
}

func sessionCostText(sess protocol.SessionView) string {
	if cny := sessionCostCny(sess); cny > 0 {
		return fmt.Sprintf("¥%.2f", cny)
	}
	if sess.Spent != nil && sess.Spent.Tokens > 0 {
		return biztrajectory.FormatCompactTokens(sess.Spent.Tokens) + " tok"
	}
	return ""
}

func sessionProjectName(sess protocol.SessionView) string {
	if sess.Repo != nil && strings.TrimSpace(*sess.Repo) != "" {
		return strings.TrimSpace(*sess.Repo)
	}
	if sess.Cwd != nil && strings.TrimSpace(*sess.Cwd) != "" {
		base := filepath.Base(strings.TrimSpace(*sess.Cwd))
		if base != "" && base != "." && base != "/" {
			return base
		}
	}
	return "Workspace"
}

func sanitizeSessionSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "workspace"
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "workspace"
	}
	return out
}

func (pg *Page) sortSessions(list []protocol.SessionView, mode string) {
	slices.SortStableFunc(list, func(a, b protocol.SessionView) int {
		switch mode {
		case "duration":
			da, db := pg.sessionDurationMs(a), pg.sessionDurationMs(b)
			if da > db {
				return -1
			}
			if da < db {
				return 1
			}
		case "cost":
			ca, cb := sessionCostCny(a), sessionCostCny(b)
			if ca > cb {
				return -1
			}
			if ca < cb {
				return 1
			}
		default:
			ra, rb := sessionRecentAt(a), sessionRecentAt(b)
			if ra > rb {
				return -1
			}
			if ra < rb {
				return 1
			}
		}
		return strings.Compare(string(a.Id), string(b.Id))
	})
}

func groupSessionsByProject(list []protocol.SessionView) []projectSessionGroup {
	byKey := map[string]int{}
	var groups []projectSessionGroup
	for _, sess := range list {
		name := sessionProjectName(sess)
		key := sanitizeSessionSlug(name)
		idx, ok := byKey[key]
		if !ok {
			idx = len(groups)
			byKey[key] = idx
			groups = append(groups, projectSessionGroup{Key: key, Name: name})
		}
		groups[idx].Sessions = append(groups[idx].Sessions, sess)
	}
	return groups
}

func (pg *Page) splitOlderSessions(list []protocol.SessionView, showOlder bool) (visible []protocol.SessionView, olderCount int) {
	if len(list) <= maxRecentSessionsBeforeFold {
		return list, 0
	}
	var recent, older []protocol.SessionView
	for i, sess := range list {
		if i < maxRecentSessionsBeforeFold || isSessionActive(sess) || pg.isSessionAttention(sess) {
			recent = append(recent, sess)
		} else {
			older = append(older, sess)
		}
	}
	if showOlder || len(older) == 0 {
		return list, len(older)
	}
	return recent, len(older)
}

func (pg *Page) renderRunsSidebar(p components.Palette, s *shell.Shell, snapFn func() sessionsSnapshot) {
	myui.Column().
		Label("sessions-sidebar").
		Style(
			style.Width(284),
			style.NoShrink(true),
			style.MinHeight(0),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
			style.Padding(10),
			style.Gap(8),
		).
		Children(func() {
			components.SearchField(pg.SessionSearch, locales.SessionsFilterSessions(), p)

			myui.Dynamic(func() {
				trackSessionsSignals(s)
				snap := snapFn()
				components.SegmentedControlBlock([]components.SegmentedOption{
					{ID: "all", Label: locales.CommonAll(), Count: len(snap.AllSessions)},
					{ID: "active", Label: locales.CommonActive(), Count: snap.ActiveCount},
					{ID: "attention", Label: "Attention", Count: snap.AttentionCount},
				}, snap.Scope, func(next string) {
					pg.mu.Lock()
					pg.SessionScope = next
					pg.mu.Unlock()
					s.Bump()
				}, p)

				myui.Row().Label("runs-sort-bar").Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(4)).Children(func() {
					for _, opt := range []struct {
						id    string
						label string
					}{
						{"recent", "Recent"},
						{"duration", "Duration"},
						{"cost", "Cost"},
					} {
						active := snap.Sort == opt.id
						bg := style.Transparent
						fg := p.Muted
						if active {
							bg = p.Selected
							fg = p.Ink
						}
						id := opt.id
						myui.ButtonBase().
							Label("runs-sort-"+id).
							Style(
								style.Grow(1),
								style.Height(24),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(components.DefaultRadii.SM),
								style.Background(bg),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								pg.mu.Lock()
								pg.SessionSort = id
								pg.mu.Unlock()
								s.Bump()
							}).
							Children(func() {
								myui.Text(opt.label).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(10.5),
									style.FontWeight(500),
									style.TextColor(fg),
									style.SingleLine(true),
								)
							})
					}
				})
			})

			s.PersistentScroll(p, "sessions:sidebar", func() {
				trackSessionsSignals(s)
				snap := snapFn()
				pg.mu.RLock()
				collapsed := make(map[string]bool, len(pg.CollapsedProjects))
				maps.Copy(collapsed, pg.CollapsedProjects)
				showOlder := pg.ShowOlder
				pg.mu.RUnlock()

				visible, olderCount := pg.splitOlderSessions(snap.Sessions, showOlder)
				groups := groupSessionsByProject(visible)

				myui.Column().Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
					if len(visible) == 0 {
						myui.Text(locales.SessionsNoActiveAgentSessions()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Faint),
							style.Padding(8),
						)
					}
					for _, grp := range groups {
						gKey := grp.Key
						isCollapsed := collapsed[gKey]
						myui.ButtonBase().
							Label("runs-project-header-"+gKey).
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Height(24),
								style.PaddingX(6),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.Radius(components.DefaultRadii.SM),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								pg.mu.Lock()
								pg.CollapsedProjects[gKey] = !pg.CollapsedProjects[gKey]
								pg.mu.Unlock()
								s.Bump()
							}).
							Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(5), style.Grow(1), style.MinWidth(0)).Children(func() {
									icon := "collapseAll"
									if isCollapsed {
										icon = "expand"
									}
									components.Icon(icon, 10, p.Faint)
									myui.Text(grp.Name).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.FontWeight(600),
										style.TextColor(p.Muted),
										style.SingleLine(true),
									)
								})
								components.CountPill(fmt.Sprintf("%d", len(grp.Sessions)), false, p)
							})

						if !isCollapsed {
							for i := range grp.Sessions {
								pg.renderSidebarSessionRow(p, s, grp.Sessions[i], string(grp.Sessions[i].Id) == snap.SelectedID)
							}
						}
					}

					if olderCount > 0 {
						toggleText := fmt.Sprintf("Show Older (%d)", olderCount)
						if showOlder {
							toggleText = fmt.Sprintf("Hide Older (%d)", olderCount)
						}
						components.ActionButton(toggleText, components.ButtonGhost, p).
							Label("runs-toggle-older").
							OnClick(func() {
								pg.mu.Lock()
								pg.ShowOlder = !pg.ShowOlder
								pg.mu.Unlock()
								s.Bump()
							})
					}

					if len(snap.Slice.Machines) > 0 {
						pg.renderSidebarMachines(p, snap.Slice.Machines)
					}
				})
			})
		})
}

func (pg *Page) renderSidebarSessionRow(p components.Palette, s *shell.Shell, sess protocol.SessionView, isSel bool) {
	bg := p.Elevated
	border := p.Line
	if isSel {
		bg = p.Selected
		border = p.Accent
	}
	sid := string(sess.Id)
	name := sess.Name
	if name == "" {
		name = sid
	}
	costText := sessionCostText(sess)
	pg.mu.RLock()
	stopBusy := pg.StopBusy[sid]
	pg.mu.RUnlock()

	myui.Column().
		Style(
			style.Width(style.Percent(100)),
			style.Radius(components.DefaultRadii.LG),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.ButtonBase().
				Label("session-"+sid).
				Style(
					style.Direction(style.Vertical),
					style.Align(style.Start),
					style.Width(style.Percent(100)),
					style.Padding(8, 10, 8, 10),
					style.Gap(5),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					pg.selectSession(s, sess)
				}).
				Children(func() {
					myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
						components.AgentAvatar(name, sess.Runtime, 26, p)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(4)).Children(func() {
								myui.Text(name).Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12.5),
									style.FontWeight(500),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
								components.Tag(sessionPhaseLabel(sess.Phase.Tag), sessionPhaseTone(sess.Phase.Tag), p)
							})
							meta := fmt.Sprintf("%s · %d %s", sess.Runtime, sess.Runs, locales.SessionsRuns2())
							if costText != "" {
								meta += " · " + costText
							}
							myui.Text(meta).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(10.5),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						})
					})
					if sess.PhaseText != "" {
						myui.Text(sess.PhaseText).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					}
					if sess.Telemetry != nil {
						sat := biztrajectory.ContextSaturationOf(*sess.Telemetry)
						if sat.HasContext {
							biztrajectory.ContextSaturationMeter(p, biztrajectory.ContextSaturationMeterProps{
								Saturation: sat,
								Compact:    true,
								TestID:     "runs-sat-" + sid,
							})
						}
					}
				})

			if sess.Phase.Tag == protocol.PhaseKindWorking {
				myui.Row().Style(
					style.Width(style.Percent(100)),
					style.Padding(0, 10, 6, 10),
					style.Justify(style.End),
				).Children(func() {
					components.ActionButton("Stop", components.ButtonDanger, p).
						Label("runs-stop-"+sid).
						Disabled(stopBusy).
						OnClick(func() {
							pg.stopSessionRPC(s, sid)
						})
				})
			}
		})
}

func (pg *Page) selectSession(s *shell.Shell, sess protocol.SessionView) {
	sid := string(sess.Id)
	pg.mu.Lock()
	pg.SelectedSessionID = sid
	newCWD := ""
	if sess.Cwd != nil {
		newCWD = strings.TrimSpace(*sess.Cwd)
	}
	var old *shell.PTYHandle
	if pg.SplitTerm != nil && (pg.SplitTermSessionID != sid || (newCWD != "" && newCWD != pg.SplitTermCWD)) {
		old = pg.SplitTerm
		pg.SplitTerm = nil
		pg.SplitTermSessionID = ""
	}
	if newCWD != "" {
		pg.SplitTermCWD = newCWD
	}
	pg.mu.Unlock()
	if old != nil {
		old.Close()
	}
	s.SubRoute = "/" + sid
	s.Bump()
}

func (pg *Page) renderSidebarMachines(p components.Palette, machines []protocol.Machine) {
	myui.Box().Style(style.Height(6))
	myui.Text(locales.SessionsMachines()).Style(
		style.Font(components.DefaultTypography.Sans),
		style.FontSize(10.5),
		style.FontWeight(500),
		style.TextColor(p.Faint),
		style.PaddingX(4),
	)
	for _, m := range machines {
		tone := components.TagToneNeutral
		statusLabel := locales.SessionsOffline()
		dotCol := p.Idle
		if m.Online {
			tone = components.TagToneOk
			statusLabel = locales.SessionsOnline()
			dotCol = p.Leaf
		}
		myui.Row().Style(
			style.Width(style.Percent(100)),
			style.Padding(6, 8, 6, 8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Radius(7),
			style.Background(p.Card),
			style.BorderWidth(1),
			style.BorderColor(p.ShellBorder),
		).Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
				components.StatusDot(6, dotCol)
				myui.Text(m.Name).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(p.Ink),
				)
			})
			components.Tag(statusLabel, tone, p)
		})
	}
}
