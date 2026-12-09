package board

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/biz/board"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) buildIssueLookup(s *shell.Shell, currentIssID func() protocol.IssueId) issueLookupFn {
	return func() (*protocol.Issue, *protocol.BoardSlice, []protocol.Issue, int) {
		issID := currentIssID()
		board := s.Bridge.Board()
		if board == nil {
			board = &protocol.BoardSlice{}
		}
		effectiveAll := pg.effectiveBoardIssues(board)
		filtered, _ := pg.effectiveBoardSnap(s, board)
		iss := FindIssueByID(effectiveAll, issID)
		posIdx := -1
		for i := range filtered {
			if filtered[i].Id == issID {
				posIdx = i
				break
			}
		}
		return iss, board, filtered, posIdx
	}
}

func (pg *Page) renderFullPageIssueView(s *shell.Shell, p components.Palette, ex *boardExtraState) {
	currentIssID := func() protocol.IssueId { return pg.FullPageIssue() }
	lookupIssue := pg.buildIssueLookup(s, currentIssID)
	backToBoard := func() { pg.ExitFullPageIssue(s) }

	myui.Column().
		Label("issue-full-page-view").
		Focusable().
		Style(style.Grow(1), style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.MinHeight(0), style.Background(p.Page)).
		OnKey(func(ev myui.KeyEvent) bool {
			if ev.Key == myui.KeyPeriod && ev.Mods&(myui.Cmd|myui.Ctrl) != 0 {
				pg.ToggleChatDrawer(s)
				return true
			}
			if c := myui.Current(); c != nil && c.FocusTakesText() {
				return false
			}
			if ev.Key == myui.KeyEscape {
				backToBoard()
				return true
			}
			return false
		}).
		Children(func() {
			pg.renderIssueTopBarParity(s, p, ex, lookupIssue, true, backToBoard)
			pg.renderIssueSheetAndDrawer(s, p, ex, currentIssID, lookupIssue, true, backToBoard)
		})
}

func (pg *Page) renderIssueTopBarParity(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	lookupIssue issueLookupFn,
	isFullPage bool,
	closeOrBack func(),
) {
	myui.Row().Style(style.Width(style.Percent(100)), style.Height(40), style.NoShrink(true), style.Align(style.Center)).Children(func() {
		myui.Dynamic(func() {
			shell.TrackSeqSig(s.BoardSeq)
			s.TrackRev()
			_ = ex.modalMetaRev.Get()
			iss, board, filtered, posIdx := lookupIssue()
			if iss == nil {
				return
			}
			pg.extraMu.Lock()
			ps := ensureBoardParityLocked(ex)
			inspectorVis := ps.inspectorOpen
			if !ps.sheetWide {
				inspectorVis = ps.inspectorDrawerOpen
			}
			chatOpen := ps.chatDrawerOpen
			pg.extraMu.Unlock()

			var parentCrumb *bizboard.IssueParentCrumb
			if iss.Parent != nil && *iss.Parent != "" {
				crumb := &bizboard.IssueParentCrumb{ID: string(*iss.Parent)}
				if board != nil {
					if pIss := FindIssueByID(board.Issues, *iss.Parent); pIss != nil {
						crumb.Number = pIss.Number
						crumb.Title = pIss.Title
					}
				}
				parentCrumb = crumb
			}
			posText := ""
			hasPrev, hasNext := false, false
			if posIdx >= 0 && len(filtered) > 0 {
				posText = fmt.Sprintf("%d / %d", posIdx+1, len(filtered))
				hasPrev = posIdx > 0
				hasNext = posIdx+1 < len(filtered)
			}

			curID := iss.Id
			issCopy := *iss
			var onExpand func()
			if !isFullPage {
				onExpand = func() { pg.ExpandIssueToFullPage(s, curID) }
			}
			var onOpenTraj func()
			if sess := pg.activeSessionForIssue(s, curID); sess != nil {
				sid := string(sess.Id)
				onOpenTraj = func() {
					pg.SetSelectedIssue("")
					pg.ExitFullPageIssue(s)
					s.Navigate(string(shell.RouteProjects) + "/" + sid)
				}
			}

			navigateSibling := func(target protocol.IssueId) {
				if isFullPage {
					pg.ExpandIssueToFullPage(s, target)
				} else {
					pg.SelectIssue(s, target)
				}
			}

			topBarPos := posText
			if !isFullPage {
				topBarPos = ""
			}
			myui.Row().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Height(40), style.Overflow(style.Clip)).Children(func() {
				bizboard.IssueTopBar(p, bizboard.IssueTopBarProps{
					Number:              iss.Number,
					StatusKey:           string(normalizeBoardStatus(iss.Status)),
					StatusLabel:         issueStatusLabel(s, iss.Status),
					Parent:              parentCrumb,
					Position:            topBarPos,
					HasPrev:             hasPrev,
					HasNext:             hasNext,
					ShowInspectorToggle: true,
					InspectorVisible:    inspectorVis,
					OnBack: func() {
						if closeOrBack != nil {
							closeOrBack()
						}
					},
					OnOpenParent: func(pid string) {
						navigateSibling(protocol.IssueId(pid))
					},
					OnCopyNumber: func(ref string) {
						pg.copyBoardText(s, ref)
					},
					OnPrev: func() {
						if hasPrev {
							navigateSibling(filtered[posIdx-1].Id)
						}
					},
					OnNext: func() {
						if hasNext {
							navigateSibling(filtered[posIdx+1].Id)
						}
					},
					OnExpand: onExpand,
					OnToggleInspector: func() {
						pg.ToggleInspector(s)
					},
					Menu: bizboard.IssueMoreMenuProps{
						IssueNumber:      iss.Number,
						OnExpand:         onExpand,
						OnOpenBodyNote:   func() { _ = pg.OpenOrCreateIssueBodyNote(s, issCopy) },
						OnOpenTrajectory: onOpenTraj,
						OnCopyRef:        func(ref string) { pg.copyBoardText(s, ref) },
						Danger: &bizboard.IssueDangerAction{
							Label:        locales.BoardDeleteIssue(),
							TestID:       "delete-issue",
							Question:     uxText(s, "确定删除此工单？", "Delete this issue?"),
							Consequences: []string{fmt.Sprintf("#%d %s", iss.Number, iss.Title)},
							Run:          func() { _ = pg.PreviewDeleteIssue(s, issCopy) },
						},
					},
				})
			})
			// Direct top-bar actions: modal stepper, Expand (issue-peek-expand), Chat with Orchestrator (Cmd+.), Close.
			myui.Row().Style(
				style.Height(40), style.NoShrink(true), style.PaddingRight(10), style.Gap(4),
				style.Align(style.Center), style.Background(p.Page),
				style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line),
			).Children(func() {
				if !isFullPage && posText != "" {
					if len(filtered) > 1 {
						components.IconButton("back", locales.BoardPreviousIssue(), false, p).
							Label("issue-modal-prev").
							OnClick(func() {
								if hasPrev {
									navigateSibling(filtered[posIdx-1].Id)
								}
							})
					}
					myui.Text(posText).
						Label("issue-modal-position").
						Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted), style.PaddingX(2))
					if len(filtered) > 1 {
						components.IconButton("next", locales.BoardNextIssue(), false, p).
							Label("issue-modal-next").
							OnClick(func() {
								if hasNext {
									navigateSibling(filtered[posIdx+1].Id)
								}
							})
					}
				}
				if !isFullPage {
					components.ActionButtonWithIcon("enlarge", uxText(s, "展开", "Expand"), components.ButtonGhost, p).
						Label("issue-peek-expand").
						OnClick(func() { pg.ExpandIssueToFullPage(s, curID) })
				}
				components.IconToggleButton("chat", 14, uxText(s, "与编排器对话 (⌘.)", "Chat with Orchestrator (⌘.)"), chatOpen, p).
					Label("issue-chat-drawer-toggle").
					OnClick(func() { pg.ToggleChatDrawer(s) })
				if !isFullPage {
					components.IconButton("close", locales.BoardCloseIssueDetail(), false, p).
						OnClick(closeOrBack)
				}
			})
		})
	})
}

func (pg *Page) renderIssueSheetAndDrawer(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	currentIssID func() protocol.IssueId,
	lookupIssue issueLookupFn,
	isFullPage bool,
	closeOrBack func(),
) {
	previewMemo := myui.NewMemo(func() bool {
		shell.TrackSeqSig(s.BoardSeq)
		s.TrackRev()
		_ = ex.modalMetaRev.Get()
		pg.extraMu.Lock()
		v := ex.bodyPreviewMode
		pg.extraMu.Unlock()
		return v
	})
	splitMemo := myui.NewMemo(func() bool {
		_ = ex.modalMetaRev.Get()
		pg.extraMu.Lock()
		v := ex.splitOpen
		pg.extraMu.Unlock()
		return v
	})
	inspectorLayoutMemo := myui.NewMemo(func() string {
		_ = ex.modalMetaRev.Get()
		pg.extraMu.Lock()
		ps := ensureBoardParityLocked(ex)
		key := fmt.Sprintf("%v|%v", ps.inspectorOpen, ps.inspectorDrawerOpen)
		pg.extraMu.Unlock()
		return key
	})

	autoSaveIssue := func() {
		iss, _, _, _ := lookupIssue()
		if iss == nil {
			return
		}
		nextTitle := ex.editTitle.Peek()
		nextDesc := ex.editDesc.Peek()
		if nextTitle == iss.Title && nextDesc == iss.Description {
			return
		}
		pg.extraMu.Lock()
		prio := ex.editPriority
		pg.extraMu.Unlock()
		_ = pg.UpdateBoardIssue(s, iss.Id, nextTitle, nextDesc, prio)
	}

	myui.Row().
		Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Align(style.Stretch), style.Overflow(style.Clip)).
		Children(func() {
			myui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.MinHeight(0), style.Overflow(style.Clip)).Children(func() {
				myui.DynamicOn(func() string {
					return inspectorLayoutMemo.Get()
				}, func(_ string) {
					pg.extraMu.Lock()
					ps := ensureBoardParityLocked(ex)
					desktopOpen := ps.inspectorOpen
					drawerOpen := ps.inspectorDrawerOpen
					pg.extraMu.Unlock()

					bizboard.IssueSheet(p, bizboard.IssueSheetProps{
						DesktopOpen: desktopOpen,
						DrawerOpen:  drawerOpen,
						DrawerTitle: uxText(s, "属性", "Properties"),
						OnWideChange: func(wide bool) {
							pg.extraMu.Lock()
							ensureBoardParityLocked(ex).sheetWide = wide
							pg.extraMu.Unlock()
						},
						OnCloseDrawer: func() {
							pg.extraMu.Lock()
							ensureBoardParityLocked(ex).inspectorDrawerOpen = false
							pg.extraMu.Unlock()
							ex.bumpModalMeta(s)
						},
						Heading: func() {
							pg.renderIssueSheetHeading(s, p, ex, autoSaveIssue)
						},
						Main: func() {
							pg.renderIssueSheetMain(s, p, ex, currentIssID, lookupIssue, previewMemo, splitMemo, autoSaveIssue)
						},
						Side: func() {
							pg.renderIssueInspectorSide(s, p, ex, lookupIssue, closeOrBack)
						},
					})
				})
			})

			myui.Dynamic(func() {
				shell.TrackSeqSig(s.BoardSeq)
				s.TrackRev()
				_ = ex.modalMetaRev.Get()
				iss, _, _, _ := lookupIssue()
				if iss == nil {
					return
				}
				pg.renderIssueChatDrawer(s, p, ex, *iss)
			})
		})
	_ = isFullPage
}

func (pg *Page) renderIssueSheetHeading(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	autoSaveIssue func(),
) {
	myui.Column().Label("issue-edit-form").Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
		titleIn := myui.TextInput(ex.editTitle)
		titleIn.Label("issue-edit-title")
		titleIn.Placeholder(locales.BoardIssueTitle())
		titleIn.Style(
			style.Width(style.Percent(100)),
			style.Padding(4, 6),
			style.Radius(components.DefaultRadii.SM),
			style.Background(style.Transparent),
			style.BorderWidth(0),
			style.Hover(style.Background(p.Hover)),
			style.Focused(style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)),
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(18),
			style.FontWeight(600),
			style.TextColor(p.Ink),
		)
		titleIn.OnFocusLeave(autoSaveIssue)
	})
}

func (pg *Page) renderIssueSheetMain(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	currentIssID func() protocol.IssueId,
	lookupIssue issueLookupFn,
	previewMemo *myui.Memo[bool],
	splitMemo *myui.Memo[bool],
	autoSaveIssue func(),
) {
	myui.Column().Style(style.Gap(14), style.Width(style.Percent(100))).Children(func() {
		// 1. Mode-specific top stage/todo banner (Reactive).
		myui.Dynamic(func() {
			shell.TrackSeqSig(s.BoardSeq)
			s.TrackRev()
			_ = ex.modalMetaRev.Get()
			iss, _, _, _ := lookupIssue()
			if iss == nil {
				return
			}
			pg.renderClosedReopenBanner(s, p, *iss)
			switch resolveIssueDetailMode(*iss) {
			case detailModeTodo:
				pg.renderTodoDetailBannerAndTalk(s, p, ex, *iss, autoSaveIssue)
			case detailModeActive:
				pg.renderActiveLiveAndStage(s, p, ex, *iss)
			}
		})

		// 2. Persistent Body Editor (focus-preserved across s.Bump()!) + Checklist + Toolbar.
		pg.renderIssueBodySection(s, p, ex, lookupIssue, previewMemo, autoSaveIssue)
		pg.renderIssueChecklistBlock(s, p, ex, lookupIssue)

		myui.Row().Style(style.Gap(4), style.Wrap(true), style.Align(style.Center)).Children(func() {
			myui.Dynamic(func() {
				modeLbl := locales.BoardPreview()
				modeIcon := "show"
				if previewMemo.Get() {
					modeLbl = locales.CommonEdit()
					modeIcon = "edit"
				}
				components.ActionButtonWithIcon(modeIcon, modeLbl, components.ButtonGhost, p).Label("issue-body-mode-toggle").OnClick(func() {
					pg.extraMu.Lock()
					ex.bodyPreviewMode = !ex.bodyPreviewMode
					pg.extraMu.Unlock()
					ex.bumpModalMeta(s)
				})
			})
			components.ActionButtonWithIcon("generate", locales.BoardRefine(), components.ButtonGhost, p).Label("issue-refine").OnClick(func() {
				_ = pg.RefineBoardIssue(s, currentIssID(), ex.editDesc.Peek())
			})
			components.ActionButtonWithIcon("attach", locales.BoardAttach(), components.ButtonGhost, p).Label("issue-attach").OnClick(func() {
				curID := currentIssID()
				if s.PickFilesAsync(locales.BoardAttachFiles(), true, func(paths []string) {
					pg.attachPickedIssueFiles(s, curID, paths)
				}) {
					return
				}
				var issNum int64
				if curIss, _, _, _ := lookupIssue(); curIss != nil {
					issNum = curIss.Number
				}
				noteBody := fmt.Sprintf("# Issue #%d\n%s\n", issNum, ex.editTitle.Peek())
				_ = pg.AttachIssueFile(s, curID, fmt.Sprintf("issue-%d-note.md", issNum), "text/markdown", []byte(noteBody))
			})
			components.ActionButtonWithIcon("add", locales.BoardSplitSubIssues(), components.ButtonGhost, p).Label("issue-split-toggle").OnClick(func() {
				pg.extraMu.Lock()
				ex.splitOpen = !ex.splitOpen
				pg.extraMu.Unlock()
				ex.bumpModalMeta(s)
			})
			myui.Dynamic(func() {
				shell.TrackSeqSig(s.BoardSeq)
				s.TrackRev()
				voiceActive := s.Voice != nil && s.Voice.Snapshot().Active
				components.IconButton("record", locales.BoardVoiceDictate(), voiceActive, p).Label("issue-voice-dictate").OnClick(func() {
					if s.Voice != nil {
						if s.Voice.Snapshot().Active {
							s.Voice.StopCall()
						} else {
							s.Voice.StartCall("issue-dictate-" + string(currentIssID()))
						}
					}
					ex.bumpModalMeta(s)
				})
			})
		})

		// 3. Acceptance / Findings / Evidence block.
		pg.renderIssueMetaBlock(s, p, ex, lookupIssue)

		// 4. Split Sub-Issues inline composer (toggled via issue-split-toggle).
		myui.Dynamic(func() {
			if !splitMemo.Get() {
				return
			}
			pg.renderIssueSplitForm(s, p, ex, currentIssID)
		})

		// 5. Mode-specific lower sections: Orchestrator Runs OR Active Made + ActLines + UnifiedIssueActivity.
		myui.Dynamic(func() {
			shell.TrackSeqSig(s.BoardSeq)
			s.TrackRev()
			_ = ex.modalMetaRev.Get()
			iss, board, _, _ := lookupIssue()
			if iss == nil {
				return
			}
			pg.renderIssueLightboxOverlay(s, p, ex)
			pg.renderIssueActLinesOnly(s, p, ex, *iss)
			if resolveIssueDetailMode(*iss) == detailModeOrchestrator {
				pg.renderOrchestratorDetailMain(s, p, ex, *iss)
			}
			pg.renderActiveMadeAndActivity(s, p, ex, board, *iss)
		})
	})
}

func (pg *Page) renderIssueSplitForm(s *shell.Shell, p components.Palette, ex *boardExtraState, currentIssID func() protocol.IssueId) {
	myui.Column().Label("issue-split-form").Style(
		style.Gap(8), style.Padding(10), style.Radius(components.DefaultRadii.LG),
		style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Width(style.Percent(100)),
	).Children(func() {
		myui.Text(locales.BoardSplitSubIssues()).Style(
			style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Ink))
		splitIn := myui.TextAreaBase(ex.splitDraft)
		splitIn.Label("issue-split-input")
		splitIn.Lines(3, 8)
		splitIn.Placeholder(locales.BoardSplitTasksPlaceholder())
		splitIn.Style(
			style.Width(style.Percent(100)), style.MinHeight(64), style.Padding(8),
			style.Radius(components.DefaultRadii.MD), style.Background(p.Page),
			style.BorderWidth(1), style.BorderColor(p.Line),
			style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink),
		)
		myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			components.ActionButton(locales.BoardSplitSubIssues(), components.ButtonPrimary, p).Label("issue-split-submit").OnClick(func() {
				_ = pg.SplitBoardIssue(s, currentIssID(), ex.splitDraft.Peek())
			})
			components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).OnClick(func() {
				pg.extraMu.Lock()
				ex.splitOpen = false
				pg.extraMu.Unlock()
				ex.bumpModalMeta(s)
			})
		})
	})
}

func (pg *Page) renderIssueActLinesOnly(s *shell.Shell, p components.Palette, ex *boardExtraState, iss protocol.Issue) {
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	runs := append([]protocol.Run(nil), ext.runsByIssue[iss.Id]...)
	hist := ext.historyByIssue[iss.Id]
	convID := ext.conversationByIssue[iss.Id]
	pg.extraMu.Unlock()

	actRuns := pg.buildActRunRows(s, iss, runs, hist, convID)
	if len(actRuns) > 0 || convID != "" {
		myui.Column().Label("issue-act-lines").Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
			bizboard.ActLines(p, bizboard.ActLinesProps{
				Runs: actRuns,
				OnOpenSession: func(sessionID string) {
					pg.SetSelectedIssue("")
					pg.ExitFullPageIssue(s)
					s.Navigate(string(shell.RouteProjects) + "/" + sessionID)
				},
				OnOpenChannel: func(channelID string) {
					pg.SetSelectedIssue("")
					pg.ExitFullPageIssue(s)
					s.Navigate("/chat/" + channelID)
				},
			})
		})
	}
}
