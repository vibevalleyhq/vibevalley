package board

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderBoardCreateBar(s *shell.Shell, p components.Palette, repoFilter string) {
	ex := pg.ensureExtra()
	targetStatus := pg.currentCreateStatus()
	submitCreate := func() {
		_ = pg.CreateBoardIssueWithContext(s, ex.createTitle.Peek(), ex.createDesc.Peek(), repoFilter, targetStatus, protocol.PriorityMedium)
	}
	myui.Row().
		Label("board-create-bar").
		Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(16),
			style.PaddingY(8),
			style.Gap(8),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			tIn := myui.TextInput(ex.createTitle)
			tIn.Placeholder(locales.BoardNewIssueTitle())
			tIn.Style(style.Width(260), style.Height(28), style.FontSize(12))
			tIn.AutoFocus(myui.FocusOptions{PreventScroll: true})
			tIn.OnSubmit(submitCreate)
			dIn := myui.TextInput(ex.createDesc)
			dIn.Placeholder(locales.BoardOptionalDescription())
			dIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
			dIn.OnSubmit(submitCreate)
			if repoFilter != "" {
				ui.SoftChip(repoFilter, p.OkSoft, p.Accent.Alpha(0.35), p.OkInk, "repos", p.OkInk)
			}
			ui.SoftChip(issueStatusLabel(s, targetStatus), p.Side, p.Line, p.Muted, "issues", p.Muted)
			components.ActionButton(locales.BoardCreate(), components.ButtonPrimary, p).Label("board-create-submit").OnClick(submitCreate)
			components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).OnClick(func() {
				pg.extraMu.Lock()
				ex.createOpen = false
				pg.extraMu.Unlock()
				ex.bumpChrome(s)
			})
		})
}

func (pg *Page) renderIssuePeekModal(s *shell.Shell, p components.Palette, iss *protocol.Issue) {
	ex := pg.ensureExtra()
	dismissPeek := func() {
		pg.extraMu.Lock()
		ex.kb.Overlay = IssueOverlayTransition(ex.kb.Overlay, IssueOverlayEvent{Kind: "dismiss"})
		pg.extraMu.Unlock()
		if s != nil && s.Env != nil && s.Env.Layers != nil {
			s.Env.Layers.Remove("board-issue-peek")
		}
		ex.bumpChrome(s)
	}
	peekZ := 500
	if s != nil && s.Env != nil && s.Env.Layers != nil {
		s.Env.Layers.Push(components.LayerEntry{
			ID:             "board-issue-peek",
			Kind:           components.LayerModal,
			CloseOnEscape:  true,
			CloseOnOutside: true,
			OnDismiss:      dismissPeek,
		})
		if z := s.Env.Layers.ZIndexFor("board-issue-peek"); z > 0 {
			peekZ = z
		}
	}
	myui.Box().
		Label("issue-peek-modal").
		Style(
			style.Position(style.Absolute),
			style.Top(72),
			style.Right(28),
			style.ZIndex(peekZ),
			style.Width(420),
			style.Padding(16),
			style.Radius(components.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: p.Float}),
		).
		Children(func() {
			myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
					myui.Textf("#%d · %s", iss.Number, issueStatusLabel(s, iss.Status)).Style(
						style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
					components.IconButton("close", locales.BoardClosePeekEsc(), false, p).Label("peek-close").OnClick(func() {
						pg.extraMu.Lock()
						ex.kb.Overlay = IssueOverlayTransition(ex.kb.Overlay, IssueOverlayEvent{Kind: "dismiss"})
						pg.extraMu.Unlock()
						s.Bump()
					})
				})
				myui.Text(iss.Title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(15), style.FontWeight(600), style.TextColor(p.Ink))
				if strings.TrimSpace(iss.Description) != "" {
					myui.Text(iss.Description).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.LineHeight(1.5),
						style.MaxLines(3),
						style.TextColor(p.Muted),
					).TooltipTruncated()
				}
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					issID := iss.Id
					components.ActionButton(locales.BoardOpenDetail(), components.ButtonPrimary, p).Label("peek-open-detail").OnClick(func() {
						pg.extraMu.Lock()
						ex.kb.Overlay = InitialIssueOverlay()
						pg.extraMu.Unlock()
						pg.SelectIssue(s, issID)
					})
					components.ActionButton(locales.BoardMoveInProgress(), components.ButtonSecondary, p).Label("peek-move-progress").OnClick(func() {
						pg.MoveIssueStatus(s, issID, protocol.IssueStatusInProgress)
					})
				})
			})
		})
}

func (pg *Page) renderBoardShortcutsModal(s *shell.Shell, p components.Palette) {
	ex := pg.ensureExtra()
	components.Dialog(ex.helpOpenSig, components.DialogOptions{
		ID:         "board-shortcuts",
		Title:      locales.BoardBoardShortcuts(),
		CloseLabel: locales.CommonClose(),
		Width:      360,
		OnClose: func() {
			pg.extraMu.Lock()
			ex.kb.HelpOpen = false
			pg.extraMu.Unlock()
		},
		Body: func() {
			myui.Column().Label("shortcuts").Style(style.Gap(8), style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
				for _, pair := range [][2]string{
					{"j / k", locales.BoardNextPreviousIssue()},
					{"h / l", uxText(s, "左右切换泳道列", "Switch Kanban column left / right")},
					{"Shift+H / L", locales.BoardMoveIssueLaneLeft()},
					{"Enter / Space", uxText(s, "打开工单详情 / 快速预览", "Open detail / Quick peek")},
					{"s + 1..6", locales.BoardOpenStatusMenu()},
					{"p + 1..4", uxText(s, "快速修改优先级", "Quick change priority")},
					{"Cmd+Z", uxText(s, "撤销上次移动或删除", "Undo last move or delete")},
					{"c / e / Esc", locales.BoardCreateEditClose()},
				} {
					myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(12), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						components.EllipsisText(pair[1],
							style.Grow(1),
							style.MinWidth(0),
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Muted),
						)
						components.KeyCap(pair[0], p)
					})
				}
			})
		},
	}, p)
}
