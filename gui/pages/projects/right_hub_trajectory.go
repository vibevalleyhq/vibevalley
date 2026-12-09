package projects

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	biztrajectory "vibevalley.dev/vibevalley/gui/components/biz/trajectory"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	coretraj "vibevalley.dev/vibevalley/internal/core/trajectory"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func renderCompanionTrajectoryMinimap(p components.Palette, s *shell.Shell, pg *Page, repo *RepoEntry) {
	pg.mu.Lock()
	var sid string
	if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
		sid = sw.SessionID()
	}
	events := append([]protocol.SessionEvent(nil), pg.SessionEvents[sid]...)
	working := pg.SessionWorking[sid]
	pg.mu.Unlock()

	editedFiles := ExtractHudEditedFiles(events)
	nowMs := time.Now().UnixMilli()
	proj := coretraj.ProjectTrajectory(events, nowMs)

	var subagents *protocol.SessionSubagents
	if s != nil && s.Bridge != nil && sid != "" {
		if slice := s.Bridge.Sessions(); slice != nil {
			for i := range slice.Sessions {
				if string(slice.Sessions[i].Id) == sid {
					subagents = slice.Sessions[i].Subagents
					if slice.Sessions[i].Phase.Tag == protocol.PhaseKindWorking {
						working = true
					}
					break
				}
			}
		}
	}

	selectedSeq := myui.NewSignal(int64(-1))
	inspectorTab := myui.NewSignal(biztrajectory.InspectorSummary)
	groups := biztrajectory.BuildRunGroups(proj, biztrajectory.GroupOptions{
		Filter:  biztrajectory.StepFilterAll,
		Working: working,
		NowMs:   nowMs,
	})
	bySeq := make(map[int64]protocol.SessionEvent, len(proj.Shown))
	for _, ev := range proj.Shown {
		bySeq[ev.Seq] = ev
	}
	metaBySeq := make(map[int64]protocol.TrajectoryStepMeta, len(proj.StepMeta))
	for _, m := range proj.StepMeta {
		metaBySeq[m.Seq] = m
	}

	myui.Column().
		Label("projects-companion-history").
		Style(style.Padding(12), style.Gap(10), style.Width(style.Percent(100))).
		Children(func() {
			if len(editedFiles) > 0 {
				renderCompanionEditedFiles(p, s, pg, repo, editedFiles)
			}

			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					components.CompactIconButton("back", locales.CommonFiles(), components.CompactToneDefault, p).
						Label("trajectory-back-files").
						OnClick(func() {
							pg.switchRightHubTab(s, RightTabFiles, false)
						})
					myui.Text(locales.ProjectsExecutionTrajectory()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
				})
				if sid != "" {
					components.IconButton("refresh", locales.ProjectsRefreshTrajectory(), false, p).OnClick(func() {
						pg.loadSessionEventsRPC(s, sid)
						pg.bumpDomains(s, DomainRightHub|DomainFeed)
					})
				}
			})

			if subagents != nil && len(subagents.Threads) > 0 {
				biztrajectory.SubagentProgress(p, biztrajectory.SubagentProgressProps{
					Session:  sid,
					Progress: *subagents,
					NowMs:    nowMs,
				})
			}

			if len(events) == 0 {
				myui.Text(locales.ProjectsNoPersistedTrajectoryEvents()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Faint),
					style.Padding(6),
				)
				return
			}

			if len(proj.Waterfall.Spans) > 0 {
				biztrajectory.WaterfallView(p, biztrajectory.WaterfallProps{
					Waterfall:   proj.Waterfall,
					SelectedSeq: selectedSeq.Get,
					ToneOf: func(seq int64, lane protocol.TrajectoryWaterfallLane) biztrajectory.StepTone {
						if ev, ok := bySeq[seq]; ok && lane == protocol.TrajectoryWaterfallLaneTool {
							return biztrajectory.StepToneOf(ev)
						}
						switch lane {
						case protocol.TrajectoryWaterfallLaneAsked:
							return biztrajectory.ToneWheat
						case protocol.TrajectoryWaterfallLaneModel:
							return biztrajectory.ToneWater
						default:
							return biztrajectory.ToneLeaf
						}
					},
					SummaryOf: func(seq int64) string {
						if m, ok := metaBySeq[seq]; ok && m.CollapsedSummary != nil {
							return strings.TrimSpace(*m.CollapsedSummary)
						}
						if ev, ok := bySeq[seq]; ok {
							return strings.TrimSpace(biztrajectory.StepText(ev))
						}
						return ""
					},
					OnPick: func(seq int64) {
						selectedSeq.Set(seq)
					},
				})
			}

			myui.Dynamic(func() {
				seq := selectedSeq.Get()
				if seq < 0 {
					return
				}
				entry, ok := biztrajectory.FindEntry(groups, seq)
				if !ok {
					return
				}
				biztrajectory.StepInspector(p, biztrajectory.StepInspectorProps{
					Row:        entry.Row,
					GroupLabel: entry.GroupLabel,
					Live:       entry.Live,
					SessionCwd: repo.Path,
					Tab:        inspectorTab,
					OnClose: func() {
						selectedSeq.Set(-1)
					},
					OnOpenFile: func(path string, _ int64) {
						pg.openFileInPrimarySource(s, repo, path)
					},
					OnOpenDiff: func(path string) {
						pg.openFileInPrimarySource(s, repo, path)
						pg.switchRightHubTab(s, RightTabChanges, false)
					},
				})
			})

			biztrajectory.WorkLog(p, biztrajectory.WorkLogProps{
				Steps:      events,
				Trajectory: &proj,
				NowMs:      nowMs,
				Working:    working,
				OnSelectStep: func(seq int64) {
					if selectedSeq.Peek() == seq {
						selectedSeq.Set(-1)
					} else {
						selectedSeq.Set(seq)
					}
				},
			})

			myui.Text(biztrajectory.SummaryText(proj.Summary)).
				Label("projects-trajectory-summary").
				Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(10.5),
					style.TextColor(p.Faint),
					style.SingleLine(true),
				)
		})
}

func renderCompanionEditedFiles(p components.Palette, s *shell.Shell, pg *Page, repo *RepoEntry, editedFiles []HudEditedFileItem) {
	myui.Column().Style(style.Gap(4)).Children(func() {
		myui.Textf("%s (%d)", locales.ProjectsEditedFiles(), len(editedFiles)).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(11),
			style.FontWeight(500),
			style.TextColor(p.Faint),
		)
		for _, fp := range editedFiles {
			item := fp
			myui.ButtonBase().
				Label("traj-file-"+sanitizeProjectSlug(filepath.Base(item.Path))).
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Height(26),
					style.PaddingX(8),
					style.Gap(6),
					style.Align(style.Center),
					style.Radius(6),
					style.Background(p.Elevated),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					pg.openFileInPrimarySource(s, repo, item.Path)
				}).
				Children(func() {
					components.Icon("file", 12, p.Accent)
					myui.Text(item.Path).Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11.5),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					if item.Added > 0 || item.Removed > 0 {
						myui.Textf("+%d -%d", item.Added, item.Removed).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(10.5),
							style.TextColor(p.Faint),
							style.SingleLine(true),
						)
					}
				})
		}
	})
}
