package board

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// GitHubCardProps configures the pure GitHubCard component for a linked PR or Issue.
type GitHubCardProps struct {
	Item      protocol.GitHubRef
	TestID    string
	OnOpenURL func(url string)
}

// GitHubStateTint resolves the semantic palette color for a GitHub PR/Issue state.
func GitHubStateTint(state *protocol.GitHubRefState, p design.Palette) style.Color {
	if state == nil {
		return p.Muted
	}
	switch *state {
	case protocol.GitHubRefStateDraft:
		return p.Faint
	case protocol.GitHubRefStateOpen:
		return p.Leaf
	case protocol.GitHubRefStateMerged, protocol.GitHubRefStateCompleted:
		return p.Accent
	case protocol.GitHubRefStateClosed:
		return p.Berry
	default:
		return p.Muted
	}
}

// GitHubCard renders a linked GitHub PR or Issue card with state-tinted icon,
// title / repo#number, head → base branch pill, +add/-del diff stats, CI checks pill,
// and click-to-open URL callback.
func GitHubCard(p design.Palette, props GitHubCardProps) {
	item := props.Item
	testID := strings.TrimSpace(props.TestID)
	if testID == "" {
		testID = "github-card"
	}

	refText := fmt.Sprintf("%s#%d", item.Repo, item.Number)
	trimmedTitle := ""
	if item.Title != nil {
		trimmedTitle = strings.TrimSpace(*item.Title)
	}
	headline := trimmedTitle
	lead := refText
	if headline == "" {
		headline = refText
		if item.Kind == protocol.GitHubRefKindPullRequest {
			lead = "Pull Request"
		} else {
			lead = "Issue"
		}
	}

	iconName := "issues"
	if item.Kind == protocol.GitHubRefKindPullRequest {
		iconName = "branch"
	}
	iconColor := GitHubStateTint(item.State, p)

	branches := ""
	if item.Head != nil && item.Base != nil {
		h := strings.TrimSpace(*item.Head)
		b := strings.TrimSpace(*item.Base)
		if h != "" && b != "" {
			branches = fmt.Sprintf("%s → %s", h, b)
		}
	}

	hasDiff := item.Additions != nil || item.Deletions != nil
	var addCount, delCount int64
	if item.Additions != nil {
		addCount = *item.Additions
	}
	if item.Deletions != nil {
		delCount = *item.Deletions
	}

	hasChecks := item.Checks != nil && (item.Checks.Passed+item.Checks.Failed+item.Checks.Pending) > 0

	myui.ButtonBase().
		Label(testID).
		Tooltip(headline).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.MinWidth(0),
			style.Align(style.Start),
			style.Gap(10),
			style.Padding(8, 12, 8, 12),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Hover(style.BorderColor(p.LineStrong), style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			if props.OnOpenURL != nil && item.Url != "" {
				props.OnOpenURL(item.Url)
			}
		}).
		Children(func() {
			// Leading state-tinted icon
			myui.Row().Style(style.Height(20), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
				design.Icon(iconName, 14, iconColor)
			})

			// Content column
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
				design.EllipsisText(headline,
					style.Width(style.Percent(100)),
					style.MinWidth(0),
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.Ink),
				).Label(testID + "-title")

				// Meta row
				myui.Row().
					Label(testID+"-meta").
					Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).
					Children(func() {
						myui.Text(lead).Style(
							style.Font(design.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)

						if item.State != nil {
							metaSep(p)
							myui.Text(string(*item.State)).
								Label(testID+"-state").
								Style(
									style.Font(design.DefaultTypography.Sans),
									style.FontSize(11),
									style.FontWeight(design.FontWeightRegular),
									style.TextColor(iconColor),
									style.SingleLine(true),
								)
						}

						if branches != "" {
							metaSep(p)
							myui.Row().
								Label(testID+"-branches").
								Style(
									style.Align(style.Center),
									style.PaddingX(6),
									style.PaddingY(1),
									style.Radius(design.DefaultRadii.SM),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
								).
								Children(func() {
									myui.Text(branches).Style(
										style.Font(design.DefaultTypography.Mono),
										style.FontSize(10),
										style.TextColor(p.Muted),
										style.SingleLine(true),
									)
								})
						}

						if hasDiff {
							metaSep(p)
							myui.Row().
								Label(testID+"-diff").
								Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).
								Children(func() {
									myui.Textf("+%d", addCount).Style(
										style.Font(design.DefaultTypography.Mono),
										style.FontSize(11),
										style.FontWeight(design.FontWeightRegular),
										style.TextColor(p.OkInk),
										style.SingleLine(true),
									)
									myui.Textf("-%d", delCount).Style(
										style.Font(design.DefaultTypography.Mono),
										style.FontSize(11),
										style.FontWeight(design.FontWeightRegular),
										style.TextColor(p.Berry),
										style.SingleLine(true),
									)
								})
						}

						if hasChecks {
							metaSep(p)
							c := item.Checks
							myui.Row().
								Label(testID+"-checks").
								Style(
									style.Align(style.Center),
									style.Gap(6),
									style.PaddingX(6),
									style.PaddingY(1),
									style.Radius(design.DefaultRadii.SM),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
									style.NoShrink(true),
								).
								Children(func() {
									if c.Passed > 0 {
										checkCountBadge("check", c.Passed, p.Leaf, p)
									}
									if c.Failed > 0 {
										checkCountBadge("cross", c.Failed, p.Berry, p)
									}
									if c.Pending > 0 {
										checkCountBadge("wait", c.Pending, p.Faint, p)
									}
								})
						}
					})
			})
		})
}

func metaSep(p design.Palette) {
	myui.Text("·").Style(
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(11),
		style.TextColor(p.Faint),
		style.SingleLine(true),
	)
}

func checkCountBadge(iconName string, count uint32, tint style.Color, p design.Palette) {
	myui.Row().Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
		design.Icon(iconName, 10, tint)
		myui.Textf("%d", count).Style(
			style.Font(design.DefaultTypography.Mono),
			style.FontSize(10),
			style.TextColor(p.Muted),
			style.SingleLine(true),
		)
	})
}
