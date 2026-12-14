package farm

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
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
	var state string
	switch pv.Stage {
	case protocol.IssueStageKindAsking:
		state = locales.SharedStageAsking()
	case protocol.IssueStageKindReviewing:
		state = locales.SharedStatusInReview()
	case protocol.IssueStageKindWorking:
		state = locales.SharedStatusInProgress()
	case protocol.IssueStageKindQueued:
		state = locales.SharedStatusTodo()
	case protocol.IssueStageKindStuck:
		state = locales.BoardStuck()
	default:
		state = locales.SharedStatusBacklog()
	}
	return fmt.Sprintf("#%d %s · %s", pv.Number, state, shortLabel(pv.Title))
}

func shortLabel(text string) string {
	title := []rune(text)
	if len(title) > 24 {
		return string(title[:23]) + "…"
	}
	return text
}

func sceneReadout(s *shell.Shell, p design.Palette, frame *protocol.FarmFrame, board *protocol.BoardSlice, focus, selected string) {
	view := &frame.View
	myui.Column().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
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
		farmIssueCalloutChip(p, p.Leaf, counts, func() { s.NavigateFrom(string(shell.RouteBoard)) })
	})
}
