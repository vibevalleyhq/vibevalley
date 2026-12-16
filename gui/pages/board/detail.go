package board

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type issueLookupFn func() (*protocol.Issue, *protocol.BoardSlice, []protocol.Issue, int)

func (pg *Page) renderIssueDetailModal(s *shell.Shell, p design.Palette) {
	ex := pg.ensureExtra()
	currentIssID := func() protocol.IssueId {
		pg.mu.RLock()
		id := pg.SelectedIssueID
		pg.mu.RUnlock()
		return id
	}
	closeModal := func() {
		pg.leaveBody(s)
		pg.mu.Lock()
		pg.SelectedIssueID = ""
		pg.mu.Unlock()
		pg.extraMu.Lock()
		ensureBoardParityLocked(ex).chatDrawerOpen = false
		pg.extraMu.Unlock()
		if s != nil && s.Env != nil && s.Env.Layers != nil {
			s.Env.Layers.Remove("board-issue-detail")
		}
		if s.Route == shell.RouteBoard && !s.ReturnToSource() {
			s.RecordSelection(shell.RouteBoard, "")
		}
		ex.bumpModal(s)
	}

	lookupIssue := pg.buildIssueLookup(s, currentIssID)

	s.Env.Layers.Push(design.LayerEntry{
		ID: "board-issue-detail", Kind: design.LayerModal,
		CloseOnEscape: true, CloseOnOutside: true, TrapFocus: true, OnDismiss: closeModal,
	})
	myui.OnCleanup(func() { s.Env.Layers.Remove("board-issue-detail") })
	open := myui.NewSignal(true)
	myui.Watch(open.Get, func(on, prev bool) {
		if prev && !on {
			closeModal()
		}
	})
	myui.DialogBase(open, func(backdrop, panel myui.Element) {
		backdrop.Label("issue-detail-modal-backdrop").Style(style.Background(p.Scrim), style.Padding(16))
		panel.Label("issue-detail-modal").Style(
			style.Width(style.Percent(92)), style.MaxWidth(1220), style.MinWidth(0),
			style.Height(style.Percent(91)), style.MaxHeight(940), style.MinHeight(0),
			style.Radius(design.DefaultRadii.XL), style.Background(p.Page),
			style.BorderWidth(1), style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 14, Blur: 36, Color: p.Float}),
			style.Overflow(style.Clip),
		)
		myui.Shortcut(myui.Cmd, myui.KeyK, s.ToggleCommandPalette)
		myui.Shortcut(myui.Cmd, myui.KeyJ, s.TriggerQuickSwitcher)
		pg.renderIssueTopBarParity(s, p, ex, lookupIssue, false, closeModal)
		pg.renderIssueSheetAndDrawer(s, p, ex, currentIssID, lookupIssue, false, closeModal)
	})
}

func (pg *Page) renderIssueMetaBlock(
	s *shell.Shell,
	p design.Palette,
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

		showEvidence := (iss.PullRequest != nil || hasDeliveryRecord(iss.DeliveryEvidence)) &&
			(iss.Stage.State != protocol.IssueStageKindReviewing || resolveIssueDetailMode(*iss) != detailModeActive)
		hasMeta := notice != "" ||
			(iss.Acceptance != nil && iss.Acceptance.Total > 0) ||
			(iss.AcceptanceNoteId != nil && *iss.AcceptanceNoteId != "") ||
			len(iss.Findings) > 0 ||
			showEvidence
		if !hasMeta {
			return
		}

		myui.Column().Style(style.Gap(12), style.Width(style.Percent(100))).Children(func() {
			if notice != "" {
				myui.Text(notice).Style(
					design.FontSans(),
					style.FontSize(11),
					style.TextColor(p.Accent),
				)
			}

			if showEvidence {
				pg.renderIssueEvidenceCollapsible(s, p, iss)
			}

			pg.renderIssueAcceptanceCard(s, p, ex, *iss, "")

			if len(iss.Findings) > 0 {
				myui.Column().Label("issue-findings").Style(style.Gap(6)).Children(func() {
					myui.Textf("%s (%d)", locales.BoardFindings(), len(iss.Findings)).Style(
						design.FontSans(),
						style.FontSize(11),
						style.FontWeight(design.FontWeightRegular),
						style.TextColor(p.Muted),
					)
					for _, f := range iss.Findings {
						if f.Resolved {
							continue
						}
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							design.Tag(locales.BoardOpen(), design.TagToneBad, p)
							myui.Text(f.Text).Style(
								design.FontSans(),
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

// LocateIssue opens an exact match without changing the board filters.
func (pg *Page) LocateIssue(s *shell.Shell, id protocol.IssueId) bool {
	b := s.Bridge.Board()
	if b == nil || FindIssueByID(pg.effectiveBoardIssues(b), id) == nil {
		if pg.SelectedIssue() == id {
			pg.ExitFullPageIssue(s)
		}
		return false
	}
	if pg.FullPageIssue() != "" {
		if pg.FullPageIssue() != id {
			pg.ExpandIssueToFullPage(s, id)
		}
	} else if pg.SelectedIssue() != id || s.Route == shell.RouteBoard {
		pg.SelectIssue(s, id)
	}
	return true
}
