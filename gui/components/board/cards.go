package board

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// DropGhost renders the dashed drop-placeholder ghost inside a Kanban lane.
func DropGhost(p design.Palette, props DropGhostProps) {
	myui.Column().
		Label("drop-placeholder-"+props.StatusKey).
		Style(
			style.Width(style.Percent(100)),
			style.MinHeight(76),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Leaf.Alpha(0.08)),
			style.Padding(10, 12, 10, 12),
			style.Justify(style.SpaceBetween),
			style.Gap(6),
			style.Overflow(style.Clip),
		).
		Draw(func(pt *myui.Painter, r myui.Rect) {
			inner := myui.Rect{X: r.X + 0.75, Y: r.Y + 0.75, W: max(0, r.W-1.5), H: max(0, r.H-1.5)}
			pt.StrokeDashed(inner, p.Leaf, 5, 1.2)
		}).
		Children(func() {
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Gap(8),
				style.Opacity(0.75),
			).Children(func() {
				myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
					if props.RenderStatusMark != nil {
						props.RenderStatusMark()
					}
					if props.IssueNumber > 0 {
						myui.Textf("#%d", props.IssueNumber).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(design.FontWeightRegular),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					}
				})
				myui.Text(props.ColumnTitle).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(11),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.OkInk),
					style.SingleLine(true),
				)
			})
			myui.Text(props.IssueTitle).Style(
				style.Width(style.Percent(100)),
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(design.FontWeightRegular),
				style.LineHeight(1.46),
				style.TextColor(p.Muted),
				style.MaxLines(2),
			)
		})
}

// IssueCard renders a draggable Kanban issue card with priority bars, metadata row, tags,
// start-in-projects action, avatars, and optional media preview badge.
func IssueCard(p design.Palette, props IssueCardProps) {
	cardBg := p.Elevated
	border := p.Line
	if props.Selected {
		cardBg = p.Selected
		border = p.Accent
	} else if props.IsDragging {
		border = p.Wheat
	}

	attrs := []style.Attr{
		style.Direction(style.Vertical),
		style.Align(style.Start),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Overflow(style.Clip),
		style.Radius(design.DefaultRadii.LG),
		style.Background(cardBg),
		style.BorderWidth(1),
		style.BorderColor(border),
		style.Padding(10, 12, 10, 12),
		style.Gap(6),
		style.Cursor(style.CursorPointer),
		style.Hover(style.BorderColor(p.LineStrong), style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise})),
	}

	hasLive := props.LiveChip != nil && props.LiveChip.Label != ""
	hasMetaRow := hasLive || props.HasProgress || props.DateLabel != ""
	hasOwner := props.OwnerID != ""
	hasAgent := props.AssignedAgent != ""
	hasBottomRow := props.ParentLabel != "" || props.BlockerLabel != "" || len(props.Tags) > 0 ||
		hasAgent || hasOwner || props.ShowStartInProjects
	showPriority := props.Priority == "urgent" || props.Priority == "high"

	myui.ButtonBase().
		Label(fmt.Sprintf("#%d %s", props.Number, props.Title)).
		Style(attrs...).
		Drag(CardDrag{ID: props.ID, From: props.LaneStatus}).
		OnDragging(func(active bool) {
			if props.OnDragging != nil {
				props.OnDragging(active)
			}
		}).
		OnDragOver(func(d CardDrag, over bool) {
			if props.OnDragOver != nil {
				props.OnDragOver(d, over)
			}
		}).
		OnDrop(func(d CardDrag, _ myui.Point) {
			if props.OnDrop != nil {
				props.OnDrop(d)
			}
		}).
		OnClick(func() {
			if props.OnClick != nil {
				props.OnClick()
			}
		}).
		Children(func() {
			// Row 1: #N · repo on left | PriorityBars on right
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(4)).Children(func() {
					myui.Textf("#%d", props.Number).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(design.FontWeightRegular),
						style.TextColor(p.Faint),
						style.SingleLine(true),
					)
					if props.Repo != "" {
						myui.Text("·").Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(design.FontWeightRegular),
							style.TextColor(p.Faint),
							style.SingleLine(true),
						)
						design.EllipsisText(props.Repo,
							style.MinWidth(0),
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(design.FontWeightRegular),
							style.TextColor(p.Faint),
						)
					}
				})
				if showPriority {
					design.PriorityBars(props.Priority, p)
				}
			})

			// Row 2: Issue title
			myui.Text(props.Title).Style(
				style.Width(style.Percent(100)),
				style.MinWidth(0),
				style.MaxLines(2),
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(design.FontWeightRegular),
				style.LineHeight(1.46),
				style.TextColor(p.Ink),
			)

			// Row 3: Live status chip + ProgressRing + Calendar date
			if hasMetaRow {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
					if hasLive {
						myui.Row().Style(
							style.NoShrink(true),
							style.Align(style.Center),
							style.Radius(design.DefaultRadii.SM),
							style.Background(props.LiveChip.Bg),
							style.BorderWidth(1),
							style.BorderColor(props.LiveChip.Border),
							style.PaddingX(6),
							style.PaddingY(1),
						).Children(func() {
							myui.Text(props.LiveChip.Label).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(design.FontWeightRegular),
								style.TextColor(props.LiveChip.Fg),
								style.SingleLine(true),
							)
						})
					}
					if props.HasProgress {
						design.ProgressRing(props.ProgressDone, props.ProgressTotal, p)
					}
					if props.DateLabel != "" {
						myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(4)).Children(func() {
							design.Icon("calendar", 10, p.Muted)
							myui.Text(props.DateLabel).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(design.FontWeightRegular),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						})
					}
				})
			}

			// Row 4: Parent / Blocker / Tags on left | Start button & AgentAvatar(s) on right
			if hasBottomRow {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.End), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(4), style.Overflow(style.Clip)).Children(func() {
						if props.ParentLabel != "" {
							cardSoftChip("> "+props.ParentLabel, p.Side, p.Line, p.Muted, "", p.Muted)
						}
						if props.BlockerLabel != "" {
							cardSoftChip(props.BlockerLabel, p.WarnSoft, p.Wheat.Alpha(0.45), p.WarnInk, "lock", p.WarnInk)
						}
						maxTags := 3
						if props.ParentLabel != "" || props.BlockerLabel != "" {
							maxTags = 2
						}
						shownTags := min(len(props.Tags), maxTags)
						for i := range shownTags {
							cardSoftChip(props.Tags[i], p.Side, p.Line, p.Muted, "", p.Muted)
						}
						if len(props.Tags) > shownTags {
							cardSoftChip(fmt.Sprintf("+%d", len(props.Tags)-shownTags), p.Side, p.Line, p.Faint, "", p.Faint)
						}
					})
					if hasAgent || hasOwner || props.ShowStartInProjects {
						myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(4)).Children(func() {
							if props.ShowStartInProjects {
								myui.ButtonBase().
									Label("card-start-projects-"+props.ID).
									Tooltip(props.StartTooltip).
									Style(
										style.Direction(style.Horizontal),
										style.Height(20),
										style.PaddingX(6),
										style.Gap(3),
										style.Align(style.Center),
										style.Radius(design.DefaultRadii.SM),
										style.Background(p.Side),
										style.BorderWidth(1),
										style.BorderColor(p.Line),
										style.Hover(style.Background(p.Selected), style.BorderColor(p.Accent)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										if props.OnStartInProjects != nil {
											props.OnStartInProjects()
										}
									}).
									Children(func() {
										design.Icon("play", 9, p.Accent)
										myui.Text(props.StartLabel).Style(
											style.Font(design.DefaultTypography.Sans),
											style.FontSize(10),
											style.FontWeight(design.FontWeightRegular),
											style.TextColor(p.Ink),
											style.SingleLine(true),
										)
									})
							}
							if hasOwner {
								design.AgentAvatar(props.OwnerID, props.OwnerKind, 16, p)
							}
							if hasAgent {
								design.AgentAvatar(props.AssignedAgent, "worker", 18, p)
							}
						})
					}
				})
			}

			if props.PreviewLabel != "" {
				cardSoftChip(props.PreviewLabel, p.Side, p.Line, p.Muted, "image", p.Muted)
			}
		})
}

func cardSoftChip(text string, bg, border, fg style.Color, icon string, iconColor style.Color) {
	myui.Row().Style(
		style.NoShrink(true),
		style.Align(style.Center),
		style.Gap(4),
		style.Radius(design.DefaultRadii.SM),
		style.Background(bg),
		style.BorderWidth(1),
		style.BorderColor(border),
		style.PaddingX(6),
		style.PaddingY(1),
	).Children(func() {
		if icon != "" {
			design.Icon(icon, 10, iconColor)
		}
		myui.Text(text).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(11),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(fg),
			style.SingleLine(true),
		)
	})
}
