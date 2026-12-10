package board

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

// AcceptanceRow represents a single acceptance criterion row rendered inside AcceptanceTable.
type AcceptanceRow struct {
	ID       string
	Title    string
	Result   protocol.AcceptanceResult
	Proof    string
	Reviewer string
}

// AcceptanceTableProps configures the interactive AcceptanceTable component.
type AcceptanceTableProps struct {
	Title          string
	Rows           []AcceptanceRow
	Progress       *protocol.AcceptanceProgress
	Filter         string // "" | "all" | "pass" | "fail" | "na" | "pending"
	OnChangeFilter func(next string)
	OnSetResult    func(rowID string, next protocol.AcceptanceResult)
	OnStartReview  func()
}

// ComputeAcceptanceBarWidths computes pixel widths for the 3-segment acceptance bar
// (passed leaf, not-applicable faint, failed berry) given a total track width.
func ComputeAcceptanceBarWidths(progress protocol.AcceptanceProgress, trackWidth float32) (passedW, naW, failedW float32) {
	if progress.Total <= 0 || trackWidth <= 0 {
		return 0, 0, 0
	}
	total := float64(progress.Total)
	w := float64(trackWidth)
	passedW = float32(math.Round(float64(max(0, progress.Passed)) / total * w))
	naW = float32(math.Round(float64(max(0, progress.NotApplicable)) / total * w))
	failedW = float32(math.Round(float64(max(0, progress.Failed)) / total * w))
	return passedW, naW, failedW
}

// ComputeAcceptanceProgress derives an AcceptanceProgress tally from rows.
func ComputeAcceptanceProgress(rows []AcceptanceRow) protocol.AcceptanceProgress {
	var p protocol.AcceptanceProgress
	p.Total = int64(len(rows))
	for _, r := range rows {
		switch r.Result {
		case protocol.AcceptanceResultPass:
			p.Passed++
		case protocol.AcceptanceResultFail:
			p.Failed++
		case protocol.AcceptanceResultNotApplicable:
			p.NotApplicable++
		default:
			p.Pending++
		}
	}
	return p
}

// AcceptanceProgressMark renders the 3-segment acceptance progress bar
// (passed leaf, notApplicable faint, failed berry) and tabular summary text.
func AcceptanceProgressMark(p design.Palette, progress protocol.AcceptanceProgress) {
	const trackWidth float32 = 96
	passedW, naW, failedW := ComputeAcceptanceBarWidths(progress, trackWidth)

	parts := []string{fmt.Sprintf("%d/%d passed", progress.Passed, progress.Total)}
	if progress.Failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", progress.Failed))
	}
	if progress.Pending > 0 {
		parts = append(parts, fmt.Sprintf("%d pending", progress.Pending))
	}
	summaryColor := p.Muted
	if progress.Failed > 0 {
		summaryColor = p.Berry
	}

	myui.Row().
		Label("acceptance-progress").
		Style(style.Align(style.Center), style.Gap(8), style.NoShrink(true)).
		Children(func() {
			myui.Text(strings.Join(parts, " · ")).
				Label("acceptance-progress-summary").
				Style(
					style.Font(design.DefaultTypography.Mono),
					style.FontSize(11),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(summaryColor),
					style.SingleLine(true),
				)
			myui.Row().
				Label("acceptance-progress-bar").
				Style(
					style.Width(trackWidth),
					style.Height(6),
					style.Radius(3),
					style.Background(p.Line),
					style.Overflow(style.Clip),
					style.NoShrink(true),
				).
				Children(func() {
					if passedW > 0 {
						myui.Box().Label("acceptance-seg-passed").Style(
							style.Width(passedW),
							style.Height(style.Percent(100)),
							style.Background(p.Leaf),
						)
					}
					if naW > 0 {
						myui.Box().Label("acceptance-seg-na").Style(
							style.Width(naW),
							style.Height(style.Percent(100)),
							style.Background(p.Faint),
						)
					}
					if failedW > 0 {
						myui.Box().Label("acceptance-seg-failed").Style(
							style.Width(failedW),
							style.Height(style.Percent(100)),
							style.Background(p.Berry),
						)
					}
				})
		})
}

// AcceptanceTable renders the interactive acceptance criteria list with summary tally,
// result filter pills, and per-row pass/fail/na/pending toggles.
func AcceptanceTable(p design.Palette, props AcceptanceTableProps) {
	title := strings.TrimSpace(props.Title)
	if title == "" {
		title = locales.BoardAcceptance()
	}
	progress := ComputeAcceptanceProgress(props.Rows)
	if props.Progress != nil {
		progress = *props.Progress
	}
	activeFilter := strings.TrimSpace(props.Filter)
	if activeFilter == "" {
		activeFilter = "all"
	}

	myui.Column().
		Label("issue-acceptance").
		Style(
			style.Width(style.Percent(100)),
			style.MinWidth(0),
			style.Gap(8),
			style.PaddingY(4),
		).
		Children(func() {
			// Header row: title | progress mark + review button
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Gap(8),
				).
				Children(func() {
					myui.Text(title).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(p.Muted),
						style.SingleLine(true),
					)
					myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						AcceptanceProgressMark(p, progress)
						if props.OnStartReview != nil {
							design.ActionButtonWithIcon("diff", locales.BoardComparePreview(), design.ButtonGhost, p).
								Label("issue-acceptance-review").
								Disabled(progress.Total == 0).
								OnClick(func() {
									props.OnStartReview()
								})
						}
					})
				})

			// Filter row
			filterOpts := []struct {
				id    string
				label string
				count int64
			}{
				{id: "all", label: locales.CommonAll(), count: progress.Total},
				{id: string(protocol.AcceptanceResultPass), label: "Pass", count: progress.Passed},
				{id: string(protocol.AcceptanceResultFail), label: "Fail", count: progress.Failed},
				{id: string(protocol.AcceptanceResultNotApplicable), label: "N/A", count: progress.NotApplicable},
				{id: string(protocol.AcceptanceResultPending), label: "Pending", count: progress.Pending},
			}
			myui.Row().
				Label("acceptance-filter-bar").
				Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).
				Children(func() {
					for _, opt := range filterOpts {
						o := opt
						selected := activeFilter == o.id
						bg, fg, border := p.Page, p.Muted, p.Line
						if selected {
							bg, fg, border = p.Selected, p.Ink, p.Accent
						}
						myui.ButtonBase().
							Label("acceptance-filter-"+o.id).
							Style(
								style.Height(24),
								style.PaddingX(8),
								style.Gap(4),
								style.Align(style.Center),
								style.Radius(design.DefaultRadii.SM),
								style.Background(bg),
								style.BorderWidth(1),
								style.BorderColor(border),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								if props.OnChangeFilter != nil {
									props.OnChangeFilter(o.id)
								}
							}).
							Children(func() {
								myui.Textf("%s (%d)", o.label, o.count).Style(
									style.Font(design.DefaultTypography.Sans),
									style.FontSize(11),
									style.FontWeight(design.FontWeightRegular),
									style.TextColor(fg),
									style.SingleLine(true),
								)
							})
					}
				})

			// Criteria rows
			myui.Column().
				Label("issue-acceptance-table").
				Style(
					style.Width(style.Percent(100)),
					style.MinWidth(0),
					style.Radius(design.DefaultRadii.MD),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Background(p.Page),
					style.Overflow(style.Clip),
				).
				Children(func() {
					shown := 0
					for idx, row := range props.Rows {
						r := row
						res := r.Result
						if res == "" {
							res = protocol.AcceptanceResultPending
						}
						if activeFilter != "all" && string(res) != activeFilter {
							continue
						}
						borderTop := float32(0)
						if shown > 0 {
							borderTop = 1
						}
						shown++
						renderAcceptanceRow(p, r, res, idx, borderTop, props.OnSetResult)
					}
					if shown == 0 {
						myui.Row().
							Label("acceptance-empty").
							Style(style.Width(style.Percent(100)), style.Padding(12, 12, 12, 12), style.Justify(style.Center)).
							Children(func() {
								myui.Text(locales.BoardNoMatchingIssues()).Style(
									style.Font(design.DefaultTypography.Sans),
									style.FontSize(12),
									style.TextColor(p.Faint),
								)
							})
					}
				})
		})
}

func renderAcceptanceRow(
	p design.Palette,
	row AcceptanceRow,
	res protocol.AcceptanceResult,
	idx int,
	borderTop float32,
	onSetResult func(rowID string, next protocol.AcceptanceResult),
) {
	rowID := row.ID
	if rowID == "" {
		rowID = fmt.Sprintf("row-%d", idx)
	}
	myui.Column().
		Label("acceptance-row-"+rowID).
		Style(
			style.Width(style.Percent(100)),
			style.MinWidth(0),
			style.Padding(8, 10, 8, 10),
			style.Gap(6),
			style.BorderWidth(borderTop, 0, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).
				Children(func() {
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
						acceptanceResultDot(p, res)
						myui.Text(row.Title).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(design.FontWeightRegular),
							style.TextColor(p.Ink),
							style.Grow(1),
							style.MinWidth(0),
						)
						if row.Reviewer != "" {
							design.Tag(row.Reviewer, design.TagToneNeutral, p)
						}
					})
					// Result toggles
					myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(4)).Children(func() {
						choices := []struct {
							val   protocol.AcceptanceResult
							label string
							color style.Color
							soft  style.Color
						}{
							{protocol.AcceptanceResultPass, "Pass", p.Leaf, p.OkSoft},
							{protocol.AcceptanceResultFail, "Fail", p.Berry, p.BadSoft},
							{protocol.AcceptanceResultNotApplicable, "N/A", p.Faint, p.Side},
							{protocol.AcceptanceResultPending, "Pending", p.Muted, p.Side},
						}
						for _, ch := range choices {
							c := ch
							active := res == c.val
							bg, fg, border := p.Page, p.Muted, p.Line
							if active {
								bg, fg, border = c.soft, c.color, c.color
							}
							myui.ButtonBase().
								Label(fmt.Sprintf("acceptance-row-%s-%s", rowID, c.val)).
								Style(
									style.Height(22),
									style.PaddingX(6),
									style.Align(style.Center),
									style.Justify(style.Center),
									style.Radius(design.DefaultRadii.SM),
									style.Background(bg),
									style.BorderWidth(1),
									style.BorderColor(border),
									style.Cursor(style.CursorPointer),
								).
								OnClick(func() {
									if onSetResult != nil {
										onSetResult(rowID, c.val)
									}
								}).
								Children(func() {
									myui.Text(c.label).Style(
										style.Font(design.DefaultTypography.Sans),
										style.FontSize(10),
										style.FontWeight(design.FontWeightRegular),
										style.TextColor(fg),
										style.SingleLine(true),
									)
								})
						}
					})
				})
			if strings.TrimSpace(row.Proof) != "" {
				myui.Text(row.Proof).Style(
					style.Width(style.Percent(100)),
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Muted),
				)
			}
		})
}

func acceptanceResultDot(p design.Palette, res protocol.AcceptanceResult) {
	col := p.Muted
	switch res {
	case protocol.AcceptanceResultPass:
		col = p.Leaf
	case protocol.AcceptanceResultFail:
		col = p.Berry
	case protocol.AcceptanceResultNotApplicable:
		col = p.Faint
	}
	design.StatusDot(7, col)
}
