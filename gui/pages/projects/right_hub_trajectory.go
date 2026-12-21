package projects

import (
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/ide"
	biztrajectory "vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	coretraj "vibevalley.dev/vibevalley/internal/core/trajectory"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func renderCompanionTrajectoryMinimap(p design.Palette, s *state.App, pg *Page, repo *RepoEntry) {
	var sid string
	if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
		sid = sw.SessionID()
	}
	events := append([]protocol.SessionEvent(nil), pg.SessionEvents[sid]...)
	working := pg.isSessionBusyLocked(sid)

	editedFiles := ExtractHudEditedFiles(events)
	nowMs := time.Now().UnixMilli()
	proj := coretraj.ProjectTrajectory(events, nowMs)

	var subagents *protocol.SessionSubagents
	if s != nil && sid != "" {
		slice := sessionsSliceOf(s)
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
					design.CompactIconButton("back", locales.CommonFiles(), design.CompactToneDefault, p).
						Label("trajectory-back-files").
						OnClick(func() {
							pg.switchRightHubTab(s, RightTabFiles, false)
						})
					design.Text(locales.ProjectsExecutionTrajectory(), design.RoleMuted, p, style.TextColor(p.Ink))
				})
				if sid != "" {
					design.IconButton("refresh", locales.ProjectsRefreshTrajectory(), false, p).OnClick(func() {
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
				design.Text(locales.ProjectsNoPersistedTrajectoryEvents(), design.RoleMuted, p, style.TextColor(p.Faint), style.Padding(6))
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
					Row:         entry.Row,
					GroupLabel:  entry.GroupLabel,
					Live:        entry.Live,
					SessionCwd:  repo.Path,
					Tab:         inspectorTab,
					ScrollState: pg.rightHubScrollState(s, "projects:traj:inspector:"+sid),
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
				Steps:       events,
				Trajectory:  &proj,
				NowMs:       nowMs,
				Working:     working,
				ScrollState: pg.rightHubScrollState(s, "projects:traj:worklog:"+sid),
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
					design.FontSans(),
					style.FontSize(10.5),
					style.TextColor(p.Faint),
					style.SingleLine(true),
				)
		})
}

func renderCompanionEditedFiles(p design.Palette, s *state.App, pg *Page, repo *RepoEntry, editedFiles []chat.HudEditedFileItem) {
	items := make([]ide.EditedFileItem, len(editedFiles))
	for i, fp := range editedFiles {
		items[i] = ide.EditedFileItem{Path: fp.Path, Added: fp.Added, Removed: fp.Removed}
	}
	ide.EditedFilesList(p, ide.EditedFilesListProps{
		Files: items,
		OnOpenFile: func(path string) {
			pg.openFileInPrimarySource(s, repo, path)
		},
	})
}
