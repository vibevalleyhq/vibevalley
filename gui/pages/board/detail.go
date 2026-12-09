package board

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

type issueLookupFn func() (*protocol.Issue, *protocol.BoardSlice, []protocol.Issue, int)

func (pg *Page) renderIssueDetailModal(s *shell.Shell, p components.Palette) {
	ex := pg.ensureExtra()
	currentIssID := func() protocol.IssueId {
		pg.mu.RLock()
		id := pg.SelectedIssueID
		pg.mu.RUnlock()
		return id
	}
	closeModal := func() {
		pg.mu.Lock()
		pg.SelectedIssueID = ""
		pg.mu.Unlock()
		pg.extraMu.Lock()
		ensureBoardParityLocked(ex).chatDrawerOpen = false
		pg.extraMu.Unlock()
		if s != nil && s.Env != nil && s.Env.Layers != nil {
			s.Env.Layers.Remove("board-issue-detail")
		}
		ex.bumpModal(s)
	}

	lookupIssue := pg.buildIssueLookup(s, currentIssID)

	modalZ := 500
	if s != nil && s.Env != nil && s.Env.Layers != nil {
		s.Env.Layers.Push(components.LayerEntry{
			ID:             "board-issue-detail",
			Kind:           components.LayerModal,
			CloseOnEscape:  true,
			CloseOnOutside: true,
			TrapFocus:      true,
			OnDismiss:      closeModal,
		})
		if z := s.Env.Layers.ZIndexFor("board-issue-detail"); z > 0 {
			modalZ = z
		}
	}

	myui.Box().
		Label("issue-detail-modal-backdrop").
		Style(
			style.Position(style.Absolute),
			style.Top(0),
			style.Left(0),
			style.Right(0),
			style.Bottom(0),
			style.ZIndex(modalZ),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Padding(28),
		).
		Children(func() {
			// Full-bleed translucent scrim: clicking outside the modal card closes it.
			myui.ButtonBase().
				Label("issue-detail-backdrop").
				Style(
					style.Position(style.Absolute),
					style.Top(0),
					style.Left(0),
					style.Right(0),
					style.Bottom(0),
					style.Background(p.Scrim),
				).
				OnClick(closeModal)

			// Centered Papertrails Quick-Peek Modal Surface sharing IssueTopBar + IssueSheet.
			myui.Column().
				Label("issue-detail-modal").
				Style(
					style.Position(style.Relative),
					style.ZIndex(1),
					style.Width(style.Percent(90)),
					style.MaxWidth(1060),
					style.MinWidth(600),
					style.Height(style.Percent(90)),
					style.MaxHeight(820),
					style.MinHeight(420),
					style.Radius(components.DefaultRadii.XL),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Shadow(style.BoxShadow{X: 0, Y: 14, Blur: 36, Color: p.Float}),
					style.Overflow(style.Clip),
				).
				Children(func() {
					pg.renderIssueTopBarParity(s, p, ex, lookupIssue, false, closeModal)
					pg.renderIssueSheetAndDrawer(s, p, ex, currentIssID, lookupIssue, false, closeModal)
				})
		})
}

func (pg *Page) renderIssueMetaBlock(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	lookupIssue issueLookupFn,
) {
	myui.Dynamic(func() {
		shell.TrackSeqSig(s.BoardSeq)
		s.TrackRev()
		_ = ex.modalMetaRev.Get()
		iss, _, _, _ := lookupIssue()
		if iss == nil {
			return
		}
		pg.extraMu.Lock()
		notice := ex.statusNotice
		pg.extraMu.Unlock()

		hasMeta := notice != "" ||
			(iss.Acceptance != nil && iss.Acceptance.Total > 0) ||
			(iss.AcceptanceNoteId != nil && *iss.AcceptanceNoteId != "") ||
			len(iss.Findings) > 0 ||
			iss.DeliveryEvidence != nil || iss.PullRequest != nil
		if !hasMeta {
			return
		}

		myui.Column().Style(style.Gap(12), style.Width(style.Percent(100))).Children(func() {
			if notice != "" {
				myui.Text(notice).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Accent),
				)
			}

			pg.renderIssueEvidenceCollapsible(s, p, iss)

			pg.renderIssueAcceptanceCard(s, p, ex, *iss, "")

			if len(iss.Findings) > 0 {
				myui.Column().Label("issue-findings").Style(style.Gap(6)).Children(func() {
					myui.Textf("%s (%d)", locales.BoardFindings(), len(iss.Findings)).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Muted),
					)
					for _, f := range iss.Findings {
						if f.Resolved {
							continue
						}
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							components.Tag(locales.BoardOpen(), components.TagToneBad, p)
							myui.Text(f.Text).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Ink),
							)
						})
					}
				})
			}
		})
	})
}
