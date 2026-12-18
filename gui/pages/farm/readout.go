package farm

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	farmcomp "vibevalley.dev/vibevalley/gui/components/farm"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/game"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func farmColor(stage protocol.IssueStageKind, p design.Palette) style.Color {
	switch stage {
	case protocol.IssueStageKindAsking, protocol.IssueStageKindReviewing:
		return p.Wheat
	case protocol.IssueStageKindStuck:
		return p.Berry
	case protocol.IssueStageKindWorking:
		return p.Water
	default:
		return p.Leaf
	}
}

func farmIssueLabel(pv protocol.PlotView) string {
	state := farmcomp.FarmPlotStatus(pv.Stage)
	return fmt.Sprintf("#%d %s · %s", pv.Number, state, shortLabel(pv.Title))
}

func shortLabel(text string) string {
	title := []rune(text)
	if len(title) > 24 {
		return string(title[:23]) + "…"
	}
	return text
}

func (pg *Page) sceneReadout(s *shell.Shell, p design.Palette, frame *protocol.FarmFrame, board *protocol.BoardSlice, focus, selected string, preset engine.CameraPreset, hint *myui.Signal[string]) {
	view := &frame.View
	myui.Column().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
		myui.Dynamic(func() {
			prompt := hint.Get()
			activeTarget := prompt != ""
			if !activeTarget {
				switch preset {
				case engine.CameraTown:
					if len(view.Plots) > 0 {
						prompt = locales.FarmPlotHint()
					}
				case engine.CameraTea, engine.CameraHarbor:
					prompt = locales.FarmScenicView(cameraTitle(preset))
				}
			}
			if prompt != "" {
				attrs := []style.Attr{style.Padding(8), style.Background(p.Elevated), style.Radius(8), style.MaxWidth(330), style.BorderColor(plotOutline(p)), style.BorderWidth(1)}
				if activeTarget {
					attrs = append(attrs, style.Opacity(0), style.GroupHover(style.Opacity(1)))
				}
				design.Text(prompt, design.RoleBody, p, attrs...)
			}
		})
		if len(view.Workers) > 0 {
			w := view.Workers[0]
			for _, candidate := range view.Workers {
				if candidate.SessionId == selected {
					w = candidate
					break
				}
			}
			label := shortLabel(w.Name)
			if a := game.SharedActionText(string(w.Action)); a != "" {
				label += " · " + a
			}
			if bed, ok := view.Plots[w.IssueId]; ok {
				label += fmt.Sprintf(" · #%d", bed.Number)
			}
			farmIssueCalloutChip(p, p.Water, label, func() { s.OpenTarget(shell.RouteSessions, w.SessionId) })
		}
		if board != nil {
			count := 0
			if focus != "" {
				count++
			}
			for i := range board.Issues {
				issue := &board.Issues[i]
				if issue.Id == focus || issue.Id == "" || issue.Status.IsClosed() || (!issue.Stage.State.WantsUser() && issue.Stage.State != protocol.IssueStageKindWorking) {
					continue
				}
				label := fmt.Sprintf("#%d %s", issue.Number, shortLabel(issue.Title))
				farmIssueCalloutChip(p, farmColor(issue.Stage.State, p), label, func() { s.OpenTarget(shell.RouteBoard, issue.Id) })
				count++
				if count == 2 {
					break
				}
			}
		}
		if frame.Seq == 0 && frame.Progress == nil && len(view.Plots) == 0 && len(view.Workers) == 0 {
			design.Text(locales.MobileLoading(), design.RoleCaption, p)
			return
		}
		issues := fmt.Sprint(view.OpenIssues)
		if view.OpenIssues > len(view.Plots) {
			issues = fmt.Sprintf("%d/%d", len(view.Plots), view.OpenIssues)
		}
		counts := locales.FarmSceneCounts(issues, fmt.Sprint(len(view.Workers)))
		myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Wrap(true)).Children(func() {
			farmIssueCalloutChip(p, p.Leaf, counts, func() { s.NavigateFrom(string(shell.RouteBoard)) })
			if board == nil {
				return
			}
			var options []design.SelectOption
			for _, issue := range board.Issues {
				if _, ok := view.Plots[issue.Id]; ok && issue.Id != "" && !issue.Status.IsClosed() {
					options = append(options, design.SelectOption{Value: issue.Id, Label: fmt.Sprintf("#%d %s", issue.Number, shortLabel(issue.Title))})
				}
			}
			if len(options) == 0 {
				return
			}
			choice := myui.NewSignal("")
			design.Select(choice, nil, options, locales.FarmLocateIssue(), p).Style(style.Width(212))
			myui.Watch(func() string { return choice.Get() }, func(id, _ string) {
				if id == "" || !liveIssue(s.Bridge.Board(), id) {
					return
				}
				pg.mu.Lock()
				for i, plot := range pg.world.Plots {
					if plot.IssueID == id {
						pg.world.SelectedPlot = i
						pg.hover = ""
						pg.world.SetCameraPreset(engine.CameraTown)
						break
					}
				}
				pg.mu.Unlock()
				pg.bumpHUD(s)
			})
		})
	})
}
