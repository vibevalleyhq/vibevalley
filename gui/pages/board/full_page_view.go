package board

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) buildIssueLookup(s *state.App, currentIssID func() protocol.IssueId) issueLookupFn {
	return func() (*protocol.Issue, *protocol.BoardSlice, []protocol.Issue, int) {
		issID := currentIssID()
		board := s.Bridge.Board()
		if board == nil {
			board = &protocol.BoardSlice{}
		}
		effectiveAll := pg.effectiveBoardIssues(board)
		filtered, _ := pg.effectiveBoardSnap(s, board)
		filtered = applyDisplayFilters(filtered, pg.DisplayConfig(), pg.PulseFilter(), time.Now().UnixMilli())
		filtered = applyBoardLookFiltersAndOrder(filtered, pg.BoardLook())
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

func (pg *Page) renderFullPageIssueView(s *state.App, p design.Palette, ex *boardExtraState) {
	currentIssID := func() protocol.IssueId { return pg.FullPageIssue() }
	lookupIssue := pg.buildIssueLookup(s, currentIssID)
	backToBoard := func() {
		pg.ExitFullPageIssue(s)
		if !s.ReturnToSource() {
			s.RecordSelection(state.RouteBoard, "")
		}
	}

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
	s *state.App,
	p design.Palette,
	ex *boardExtraState,
	lookupIssue issueLookupFn,
	isFullPage bool,
	closeOrBack func(),
) {
	myui.Row().Style(style.Width(style.Percent(100)), style.Height(40), style.NoShrink(true), style.Align(style.Center)).Children(func() {
		myui.Dynamic(func() {
			state.TrackSeqSig(s.Store.BoardSeq)
			s.TrackRev()
			_ = ex.modalMetaRev.Get()
			iss, board, filtered, posIdx := lookupIssue()
			if iss == nil {
				label := s.ReturnLabel()
				if label == "" {
					label = locales.BoardCloseIssueDetail()
				}
				design.ActionButtonWithIcon("back", label, design.ButtonGhost, p).OnClick(closeOrBack)
				design.Text(uxText(s, "工单已移除或尚未同步", "Issue removed or not yet synced"), design.RoleMuted, p)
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
			posText := uxText(s, "筛选外的工单", "Outside filters")
			hasPrev, hasNext := false, false
			if posIdx >= 0 && len(filtered) > 0 {
				posText = fmt.Sprintf("%d / %d", posIdx+1, len(filtered))
				hasPrev = posIdx > 0
				hasNext = posIdx+1 < len(filtered)
				if !hasNext && pg.PulseFilter() == bizboard.PulseInReview {
					posText += " · " + locales.DashboardReviewEnd()
				}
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
					pg.openSession(s, sid)
				}
			}

			navigateSibling := func(target protocol.IssueId) {
				if isFullPage {
					pg.ExpandIssueToFullPage(s, target)
				} else {
					pg.SelectIssue(s, target)
				}
			}

			expandLabel := "issue-expand"
			posLabel := "issue-step-position"
			if !isFullPage {
				expandLabel = "issue-peek-expand"
				posLabel = "issue-modal-position"
			}
			if len(filtered) == 1 && posIdx == 0 {
				posText = ""
			}
			var back func()
			if isFullPage || s.ReturnLabel() != "" {
				back = closeOrBack
			}
			bizboard.IssueTopBar(p, bizboard.IssueTopBarProps{
				Number:              iss.Number,
				BackLabel:           s.ReturnLabel(),
				StatusKey:           string(normalizeBoardStatus(iss.Status)),
				StatusLabel:         issueStatusLabel(s, iss.Status),
				Parent:              parentCrumb,
				Position:            posText,
				PositionLabel:       posLabel,
				HasPrev:             hasPrev,
				HasNext:             hasNext,
				ExpandLabel:         expandLabel,
				ShowInspectorToggle: true,
				InspectorVisible:    inspectorVis,
				OnBack:              back,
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
				ExtraRight: func() {
					if resolveIssueDetailMode(*iss) == detailModeTodo && iss.QueuedAt != nil && *iss.QueuedAt > 0 {
						bizboard.QueuedBanner(p, bizboard.QueuedBannerProps{NeedsRepo: iss.Repo == nil || *iss.Repo == "", AgoText: bizboard.UnifiedShortMoment(*iss.QueuedAt, time.Now().UnixMilli(), nil),
							OnUnqueue: func() { pg.MoveIssueStatus(s, issCopy.Id, protocol.IssueStatusBacklog) }})
					}
					design.IconToggleButton("chat", 14, uxText(s, "与编排器对话 (⌘.)", "Chat with Orchestrator (⌘.)"), chatOpen, p).
						Label("issue-chat-drawer-toggle").
						OnClick(func() { pg.ToggleChatDrawer(s) })
					if !isFullPage && back == nil {
						design.IconButton("close", locales.BoardCloseIssueDetail(), false, p).
							OnClick(closeOrBack)
					}
				},
			})
		})
	})
}

func (pg *Page) renderIssueSheetAndDrawer(
	s *state.App,
	p design.Palette,
	ex *boardExtraState,
	currentIssID func() protocol.IssueId,
	lookupIssue issueLookupFn,
	isFullPage bool,
	closeOrBack func(),
) {
	previewMemo := myui.NewMemo(func() bool {
		state.TrackSeqSig(s.Store.BoardSeq)
		s.TrackRev()
		_ = ex.modalMetaRev.Get()
		pg.extraMu.Lock()
		v := ex.bodyPreviewMode
		pg.extraMu.Unlock()
		return v
	})
	splitMemo := myui.NewMemo(func() bool {
		return ex.splitOpenSig.Get()
	})
	inspectorLayoutMemo := myui.NewMemo(func() string {
		_ = ex.modalMetaRev.Get()
		pg.extraMu.Lock()
		ps := ensureBoardParityLocked(ex)
		key := fmt.Sprintf("%v|%v", ps.inspectorOpen, ps.inspectorDrawerOpen)
		pg.extraMu.Unlock()
		return key
	})

	saveTitle := func() {
		iss, _, _, _ := lookupIssue()
		if iss == nil || iss.Id != ex.editIssueID {
			return
		}
		title := strings.TrimSpace(ex.editTitle.Peek())
		if title == "" {
			ex.editTitle.Set(iss.Title)
			return
		}
		ex.editTitle.Set(title)
		if title != iss.Title {
			if err := pg.UpdateBoardIssue(s, protocol.IssueUpdateInput{Id: iss.Id, Title: &title}); err != nil {
				ex.editTitle.Set(iss.Title)
			}
		}
	}
	saveDescription := func() {
		iss, _, _, _ := lookupIssue()
		if iss == nil || iss.Id != ex.editIssueID || !isSyntheticBodyNoteID(iss.Id, iss.BodyNoteId) {
			return
		}
		description := ex.editDesc.Peek()
		if description != iss.Description {
			_ = pg.UpdateBoardIssue(s, protocol.IssueUpdateInput{Id: iss.Id, Description: &description})
		}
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

					issIDKey := string(currentIssID())
					bizboard.IssueSheet(p, bizboard.IssueSheetProps{
						DesktopOpen: desktopOpen,
						DrawerOpen:  drawerOpen,
						DrawerTitle: uxText(s, "属性", "Properties"),
						MainScroll:  s.ScrollState("board:issue:main:" + issIDKey),
						SideScroll:  s.ScrollState("board:issue:side:" + issIDKey),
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
							pg.renderIssueSheetHeading(s, p, ex, saveTitle)
						},
						Main: func() {
							pg.renderIssueSheetMain(s, p, ex, currentIssID, lookupIssue, previewMemo, splitMemo, saveDescription)
						},
						Side: func() {
							pg.renderIssueInspectorSide(s, p, ex, lookupIssue, closeOrBack)
						},
					})
				})
			})

			myui.Dynamic(func() {
				state.TrackSeqSig(s.Store.BoardSeq)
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
	s *state.App,
	p design.Palette,
	ex *boardExtraState,
	autoSaveIssue func(),
) {
	editing := myui.NewSignal(false)
	var beforeEdit string

	myui.Column().Label("issue-edit-form").Style(style.Gap(6), style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
		myui.Show(editing.Get, func() {
			titleIn := design.HeadlessTextArea(ex.editTitle)
			titleIn.Label("issue-edit-title")
			titleIn.Lines(1, 5)
			titleIn.Placeholder(locales.BoardIssueTitle())
			titleIn.AutoFocus().Style(
				style.Width(style.Percent(100)),
				style.Padding(4, 6),
				style.MarginLeft(-6),
				style.Radius(design.DefaultRadii.MD),
				style.Background(p.Page),
				style.BorderWidth(0),
				design.FontSans(),
				style.FontSize(24),
				style.LineHeight(1.35),
				style.FontWeight(design.FontWeightSemibold),
				style.TextColor(p.Ink),
			)
			titleIn.OnTextKey(func(ev myui.TextKey) bool {
				if titleIn.Composing() {
					return false
				}
				switch ev.Key {
				case myui.KeyEnter:
					if ev.Mods == 0 {
						editing.Set(false)
						autoSaveIssue()
						return true
					}
				case myui.KeyEscape:
					ex.editTitle.Set(beforeEdit)
					editing.Set(false)
					return true
				}
				return false
			})
			titleIn.OnFocusLeave(func() {
				if !editing.Peek() {
					return
				}
				editing.Set(false)
				autoSaveIssue()
			})
		}, func() {
			myui.ButtonBase().
				Label("issue-title-trigger").
				Style(
					style.Width(style.Percent(100)),
					style.MinWidth(0),
					style.Padding(4, 6),
					style.MarginLeft(-6),
					style.Align(style.Start),
					style.Justify(style.Start),
					style.Radius(design.DefaultRadii.MD),
					style.Background(style.Transparent),
					style.Cursor(style.CursorText),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					beforeEdit = ex.editTitle.Peek()
					editing.Set(true)
				}).
				Children(func() {
					myui.Dynamic(func() {
						t := ex.editTitle.Get()
						col := p.Ink
						if t == "" {
							t = locales.BoardIssueTitle()
							col = p.Faint
						}
						design.Text(t, design.RolePageTitle, p,
							style.Width(style.Percent(100)),
							style.FontSize(24),
							style.LineHeight(1.35),
							style.TextColor(col),
						)
					})
				})
		})
	})
}

func (pg *Page) renderIssueSheetMain(
	s *state.App,
	p design.Palette,
	ex *boardExtraState,
	currentIssID func() protocol.IssueId,
	lookupIssue issueLookupFn,
	previewMemo *myui.Memo[bool],
	splitMemo *myui.Memo[bool],
	autoSaveIssue func(),
) {
	myui.Column().Style(style.Gap(10), style.Width(style.Percent(100))).Children(func() {
		// Persistent Body Editor (focus-preserved across s.Bump()!) + Checklist + Toolbar.
		pg.renderIssueBodySection(s, p, ex, lookupIssue, previewMemo, autoSaveIssue)
		pg.renderIssueChecklistBlock(s, p, ex, lookupIssue)

		myui.Row().Style(style.Gap(4), style.Wrap(true), style.Align(style.Center)).Children(func() {
			myui.Dynamic(func() {
				iss, _, _, _ := lookupIssue()
				if iss == nil || !isSyntheticBodyNoteID(iss.Id, iss.BodyNoteId) {
					return
				}
				modeLbl := locales.BoardPreview()
				modeIcon := "show"
				if previewMemo.Get() {
					modeLbl = locales.CommonEdit()
					modeIcon = "edit"
				}
				design.ActionButtonWithIcon(modeIcon, modeLbl, design.ButtonGhost, p).Label("issue-body-mode-toggle").OnClick(func() {
					pg.extraMu.Lock()
					ex.bodyPreviewMode = !ex.bodyPreviewMode
					pg.extraMu.Unlock()
					ex.bumpModalMeta(s)
				})
			})
			design.IconButton("notes", uxText(s, "在笔记中打开正文", "Open description in Notes"), false, p).Label("issue-open-document").OnClick(func() {
				if iss, _, _, _ := lookupIssue(); iss != nil {
					pg.flushBody(s, ex, true)
					_ = pg.OpenOrCreateIssueBodyNote(s, *iss)
				}
			})
			design.IconButton("add", locales.BoardSplitSubIssues(), false, p).Label("issue-split-toggle").OnClick(func() {
				ex.splitOpenSig.Set(!ex.splitOpenSig.Peek())
			})
			myui.Dynamic(func() {
				state.TrackSeqSig(s.Store.BoardSeq)
				s.TrackRev()
				_ = ex.modalMetaRev.Get()
				if s.Voice == nil {
					return
				}
				voiceActive := s.Voice.Snapshot().Active
				design.IconButton("record", locales.BoardVoiceDictate(), voiceActive, p).Label("issue-voice-dictate").OnClick(func() {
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

		// Mode-specific stage/todo banner (Reactive).
		myui.Dynamic(func() {
			state.TrackSeqSig(s.Store.BoardSeq)
			s.TrackRev()
			_ = ex.modalMetaRev.Get()
			iss, _, _, _ := lookupIssue()
			if iss == nil {
				return
			}
			pg.renderClosedReopenBanner(s, p, *iss)
			switch resolveIssueDetailMode(*iss) {
			case detailModeTodo:
				pg.renderTodoDetailBannerAndTalk(s, p, ex, *iss)
			case detailModeActive:
				pg.renderActiveLiveAndStage(s, p, ex, *iss)
			}
		})

		// Both entry points show the same pending and server-confirmed files.
		myui.Dynamic(func() {
			state.TrackSeqSig(s.Store.BoardSeq)
			s.TrackRev()
			_ = ex.modalMetaRev.Get()
			if iss, _, _, _ := lookupIssue(); iss != nil {
				attachments := pg.issueAttachmentProps(s, ex, *iss)
				if len(attachments.Files) > 0 {
					attachments.OnAttach = nil
					attachments.OnRemove = nil
					bizboard.AttachmentStrip(p, attachments)
				}
			}
		})

		// 3. Acceptance / Findings / Evidence block.
		pg.renderIssueMetaBlock(s, p, ex, lookupIssue)

		// 4. Split Sub-Issues inline composer (toggled via issue-split-toggle).
		myui.Show(splitMemo, func() {
			pg.renderIssueSplitForm(s, p, ex, currentIssID)
		})

		// 5. Mode-specific lower sections: Orchestrator Runs OR Active Made + ActLines + UnifiedIssueActivity.
		myui.Dynamic(func() {
			state.TrackSeqSig(s.Store.BoardSeq)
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

func (pg *Page) renderIssueSplitForm(s *state.App, p design.Palette, ex *boardExtraState, currentIssID func() protocol.IssueId) {
	myui.Column().Label("issue-split-form").Style(
		style.Gap(8), style.Padding(10), style.Radius(design.DefaultRadii.LG),
		style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Width(style.Percent(100)),
	).Children(func() {
		myui.Text(locales.BoardSplitSubIssues()).Style(
			design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink))
		splitIn := design.HeadlessTextArea(ex.splitDraft)
		splitIn.Label("issue-split-input")
		splitIn.Lines(3, 8)
		splitIn.Placeholder(locales.BoardSplitTasksPlaceholder())
		splitIn.Style(
			style.Width(style.Percent(100)), style.MinHeight(64), style.Padding(8),
			style.Radius(design.DefaultRadii.MD), style.Background(p.Page),
			style.BorderWidth(1), style.BorderColor(p.Line),
			design.FontSans(), style.FontSize(12), style.TextColor(p.Ink),
		)
		myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			design.ActionButton(locales.BoardSplitSubIssues(), design.ButtonPrimary, p).Label("issue-split-submit").OnClick(func() {
				_ = pg.SplitBoardIssue(s, currentIssID(), ex.splitDraft.Peek())
			})
			design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).OnClick(func() {
				ex.splitOpenSig.Set(false)
			})
		})
	})
}

func (pg *Page) renderIssueActLinesOnly(s *state.App, p design.Palette, ex *boardExtraState, iss protocol.Issue) {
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
					pg.openSession(s, sessionID)
				},
				OnOpenChannel: func(channelID string) {
					s.OpenTarget(state.RouteChannels, channelID)
				},
			})
		})
	}
}
