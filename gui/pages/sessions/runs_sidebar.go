package sessions

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	biztrajectory "vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

const maxRecentSessionsBeforeFold = 8

type projectSessionGroup struct {
	Key      string
	Name     string
	Sessions []protocol.SessionView
}

func isSessionActive(sess protocol.SessionView) bool {
	return sess.Phase.Tag == protocol.PhaseKindWorking
}

func (pg *Page) isSessionAttention(sess protocol.SessionView) bool {
	if sess.Phase.Tag == protocol.PhaseKindFailed {
		return true
	}
	if sess.LastRun != nil && sess.LastRun.NeedsReconciliation {
		return true
	}
	return len(pg.Approvals[string(sess.Id)]) > 0
}

func sessionRecentAt(sess protocol.SessionView) int64 {
	if sess.LastRun != nil && sess.LastRun.At > 0 {
		return sess.LastRun.At
	}
	return sess.HiredAt
}

func (pg *Page) sessionDurationMs(sess protocol.SessionView) int64 {
	st := pg.EventPages[string(sess.Id)]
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

func (pg *Page) renderRunsSidebar(p design.Palette, s *state.App, snapFn func() sessionsSnapshot) {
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
			design.SearchField(pg.SessionSearch, locales.SessionsFilterSessions(), p)

			myui.Dynamic(func() {
				pg.track(s)
				snap := snapFn()
				design.SegmentedControlBlock([]design.SegmentedOption{
					{ID: "all", Label: locales.CommonAll(), Count: len(snap.AllSessions)},
					{ID: "active", Label: locales.CommonActive(), Count: snap.ActiveCount},
					{ID: "resting", Label: locales.SessionsResting(), Count: snap.RestingCount},
					{ID: "attention", Label: locales.SessionsNeedsAction(), Count: snap.AttentionCount},
				}, snap.Scope, func(next string) {
					pg.SessionScope = next
					pg.bump(s)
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
								style.Radius(design.DefaultRadii.SM),
								style.Background(bg),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								pg.SessionSort = id
								pg.bump(s)
							}).
							Children(func() {
								design.Text(opt.label, design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
							})
					}
				})
			})

			sidebarSnapMemo := myui.NewMemoFunc(func() sessionsSnapshot {
				pg.track(s)
				return snapFn()
			}, nil)
			groupsMemo := myui.NewMemoFunc(func() []sidebarProjectGroupEntry {
				snap := sidebarSnapMemo.Get()
				rawGroups := groupSessionsByProject(snap.Sessions)
				out := make([]sidebarProjectGroupEntry, 0, len(rawGroups))
				for _, grp := range rawGroups {
					rows := make([]sidebarSessionRowEntry, 0, len(grp.Sessions))
					for _, sess := range grp.Sessions {
						sid := string(sess.Id)
						rows = append(rows, sidebarSessionRowEntry{
							Session:  sess,
							Selected: sid == snap.SelectedID,
							StopBusy: pg.StopBusy[sid],
						})
					}
					out = append(out, sidebarProjectGroupEntry{
						Key:       grp.Key,
						Name:      grp.Name,
						Collapsed: pg.CollapsedProjects[grp.Key],
						Sessions:  rows,
					})
				}
				return out
			}, nil)

			s.PersistentScroll(p, "sessions:sidebar", func() {
				myui.Column().Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
					myui.Show(func() bool { return len(sidebarSnapMemo.Get().Sessions) == 0 }, func() {
						myui.Dynamic(func() {
							msg := locales.SessionsNoActiveAgentSessions()
							if sidebarSnapMemo.Get().Scope == "resting" {
								msg = locales.SessionsNoResting()
							}
							design.Text(msg, design.RoleMuted, p, style.TextColor(p.Faint), style.Padding(8)).Label("sessions-empty")
						})
					})

					myui.ForStore(groupsMemo, func(g sidebarProjectGroupEntry) string { return g.Key }, func(grpStore *myui.Store[sidebarProjectGroupEntry]) {
						gKey := grpStore.Peek().Key
						notCollapsed := grpStore.Select(func(g *sidebarProjectGroupEntry) bool { return !g.Collapsed })
						sessRows := myui.NewMemoFunc(func() []sidebarSessionRowEntry { return grpStore.Get().Sessions }, nil)

						myui.Dynamic(func() {
							grp := grpStore.Get()
							myui.ButtonBase().
								Label("runs-project-header-"+gKey).
								Style(
									style.Direction(style.Horizontal),
									style.Width(style.Percent(100)),
									style.Height(24),
									style.PaddingX(6),
									style.Align(style.Center),
									style.Justify(style.SpaceBetween),
									style.Radius(design.DefaultRadii.SM),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									pg.CollapsedProjects[gKey] = !pg.CollapsedProjects[gKey]
									pg.bump(s)
								}).
								Children(func() {
									myui.Row().Style(style.Align(style.Center), style.Gap(5), style.Grow(1), style.MinWidth(0)).Children(func() {
										icon := "collapseAll"
										if grp.Collapsed {
											icon = "expand"
										}
										design.Icon(icon, 10, p.Faint)
										design.Text(grp.Name, design.RoleCaption, p, style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted), style.SingleLine(true))
									})
									design.CountPill(fmt.Sprintf("%d", len(grp.Sessions)), false, p)
								})
						})

						myui.Show(notCollapsed.Get, func() {
							myui.ForStore(sessRows, func(r sidebarSessionRowEntry) string { return string(r.Session.Id) }, func(row *myui.Store[sidebarSessionRowEntry]) {
								myui.Dynamic(func() {
									cur := row.Get()
									pg.renderSidebarSessionRow(p, s, cur.Session, cur.Selected, cur.StopBusy)
								})
							})
						})
					})

					myui.Show(func() bool { return len(sidebarSnapMemo.Get().Slice.Machines) > 0 }, func() {
						myui.Dynamic(func() {
							pg.renderSidebarMachines(p, sidebarSnapMemo.Get().Slice.Machines)
						})
					})
				})
			})
		})
}

type sidebarSessionRowEntry struct {
	Session  protocol.SessionView
	Selected bool
	StopBusy bool
}

type sidebarProjectGroupEntry struct {
	Key       string
	Name      string
	Collapsed bool
	Sessions  []sidebarSessionRowEntry
}

func (pg *Page) renderSidebarSessionRow(p design.Palette, s *state.App, sess protocol.SessionView, isSel bool, stopBusy bool) {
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

	myui.Column().
		Style(
			style.Width(style.Percent(100)),
			style.Radius(design.DefaultRadii.LG),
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
						design.AgentAvatar(name, sess.Runtime, 26, p)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(4)).Children(func() {
								design.Text(name, design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true))
								design.Tag(sessionPhaseLabel(sess.Phase.Tag), sessionPhaseTone(sess.Phase.Tag), p)
							})
							meta := fmt.Sprintf("%s · %d %s", sess.Runtime, sess.Runs, locales.SessionsRuns2())
							if costText != "" {
								meta += " · " + costText
							}
							myui.Text(meta).Style(
								design.FontMono(),
								style.FontSize(10.5),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						})
					})
					if sess.PhaseText != "" {
						design.Text(sess.PhaseText, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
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
					design.ActionButton("Stop", design.ButtonDanger, p).
						Label("runs-stop-" + sid).
						Disabled(stopBusy).
						OnClick(func() {
							pg.stopSessionRPC(s, sid)
						})
				})
			}
		})
}

func (pg *Page) selectSession(s *state.App, sess protocol.SessionView) {
	pg.setActiveSession(sess)
	s.RecordSelection(state.RouteSessions, sess.Id)
	pg.bump(s)
}

func (pg *Page) setActiveSession(sess protocol.SessionView) {
	sid := string(sess.Id)
	pg.SelectedSessionID = sid
	newCWD := ""
	if sess.Cwd != nil {
		newCWD = strings.TrimSpace(*sess.Cwd)
	}
	var old *workspace.PTYHandle
	if pg.SplitTerm != nil && (pg.SplitTermSessionID != sid || (newCWD != "" && newCWD != pg.SplitTermCWD)) {
		old = pg.SplitTerm
		pg.SplitTerm = nil
		pg.SplitTermSessionID = ""
	}
	if newCWD != "" {
		pg.SplitTermCWD = newCWD
	}
	if old != nil {
		old.Close()
	}
}

func (pg *Page) renderSidebarMachines(p design.Palette, machines []protocol.Machine) {
	myui.Box().Style(style.Height(6))
	design.Text(locales.SessionsMachines(), design.RoleCaption, p, style.PaddingX(4))
	for _, m := range machines {
		tone := design.TagToneNeutral
		statusLabel := locales.SessionsOffline()
		dotCol := p.Idle
		if m.Online {
			tone = design.TagToneOk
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
				design.StatusDot(6, dotCol)
				design.Text(m.Name, design.RoleMuted, p, style.TextColor(p.Ink))
			})
			design.Tag(statusLabel, tone, p)
		})
	}
}
