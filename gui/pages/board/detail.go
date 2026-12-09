package board

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/biz/board"
	"vibevalley.dev/vibevalley/gui/components/ui"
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
		if s != nil && s.Env != nil && s.Env.Layers != nil {
			s.Env.Layers.Remove("board-issue-detail")
		}
		ex.bumpModal(s)
	}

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

	lookupIssue := func() (*protocol.Issue, *protocol.BoardSlice, []protocol.Issue, int) {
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

			// Centered Papertrails Modal Surface (matches legacy IssuePeekModal.tsx).
			myui.Column().
				Label("issue-detail-modal").
				Style(
					style.Width(style.Percent(88)),
					style.MaxWidth(980),
					style.MinWidth(600),
					style.Height(style.Percent(88)),
					style.MaxHeight(780),
					style.MinHeight(420),
					style.Radius(components.DefaultRadii.XL),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Shadow(style.BoxShadow{X: 0, Y: 14, Blur: 36, Color: p.Float}),
					style.Overflow(style.Clip),
				).
				Children(func() {
					// 44px Modal Top Bar: #Number + Status pill on left; Prev/Next + Drag + Close on right.
					pg.renderIssueDetailTopBar(s, p, ex, lookupIssue, closeModal)

					// Two-column Papertrails Modal Body: Left main content + Right 268px properties/actions rail.
					myui.Row().
						Style(
							style.Grow(1),
							style.MinHeight(0),
							style.Width(style.Percent(100)),
						).
						Children(func() {
							pg.renderIssueDetailLeftColumn(s, p, ex, currentIssID, lookupIssue, previewMemo, splitMemo)
							pg.renderIssueDetailRightRail(s, p, ex, lookupIssue, closeModal)
						})
				})
		})
}

func (pg *Page) renderIssueDetailTopBar(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	lookupIssue issueLookupFn,
	closeModal func(),
) {
	myui.Dynamic(func() {
		shell.TrackSeqSig(s.BoardSeq)
		s.TrackRev()
		_ = ex.modalMetaRev.Get()
		iss, _, filtered, posIdx := lookupIssue()
		if iss == nil {
			return
		}
		myui.Row().
			Style(
				style.Height(44),
				style.Width(style.Percent(100)),
				style.NoShrink(true),
				style.PaddingX(16),
				style.Gap(8),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Background(p.Side),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
			).
			Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					bizboard.StatusMark(string(normalizeBoardStatus(iss.Status)), 14, p)
					myui.Textf("#%d", iss.Number).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(p.Muted),
					)
					components.Tag(issueStatusLabel(s, iss.Status), statusTone(iss.Status), p)
					if iss.Repo != nil && *iss.Repo != "" {
						ui.SoftChip(*iss.Repo, p.TagNeutralBg, p.TagNeutralBorder, p.Muted, "", p.Muted)
					}
				})

				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					if posIdx >= 0 && len(filtered) > 0 {
						prevIdx := posIdx - 1
						nextIdx := posIdx + 1
						if len(filtered) > 1 {
							components.IconButton("back", locales.BoardPreviousIssue(), false, p).
								Label("issue-modal-prev").
								OnClick(func() {
									if prevIdx >= 0 {
										pg.SelectIssue(s, filtered[prevIdx].Id)
									}
								})
						}
						myui.Textf("%d / %d", posIdx+1, len(filtered)).
							Label("issue-modal-position").
							Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11),
								style.TextColor(p.Muted),
								style.PaddingX(4),
							)
						if len(filtered) > 1 {
							components.IconButton("next", locales.BoardNextIssue(), false, p).
								Label("issue-modal-next").
								OnClick(func() {
									if nextIdx < len(filtered) {
										pg.SelectIssue(s, filtered[nextIdx].Id)
									}
								})
						}
					}
					curID := iss.Id
					curStatus := iss.Status
					components.IconButton("moveUp", "Drag "+curID, false, p).OnClick(func() {
						pg.BeginIssueDrag(s, curID, curStatus)
					})
					components.IconButton("close", locales.BoardCloseIssueDetail(), false, p).OnClick(closeModal)
				})
			})
	})
}

func (pg *Page) renderIssueDetailLeftColumn(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	currentIssID func() protocol.IssueId,
	lookupIssue issueLookupFn,
	previewMemo *myui.Memo[bool],
	splitMemo *myui.Memo[bool],
) {
	myui.Column().
		Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Height(style.Percent(100)),
			style.Padding(20, 24),
		).
		Children(func() {
			leftSV := components.ScrollContainer(p, func() {
				myui.Column().Style(style.Gap(14), style.Width(style.Percent(100))).Children(func() {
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

					// Seamless Linear/Notion-style inline Title + Description (never unmounts on s.Bump, auto-saves on blur)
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

						pg.renderIssueBodySection(s, p, ex, lookupIssue, previewMemo, autoSaveIssue)

						// Interactive markdown checklist items with instant progress bar (#053)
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
						})
					})

					// Reactive Notice / Acceptance / Findings / Questions / Evidence block
					pg.renderIssueMetaBlock(s, p, ex, lookupIssue)

					// Split Sub-Issues inline composer (toggled via issue-split-toggle)
					myui.Dynamic(func() {
						if !splitMemo.Get() {
							return
						}
						myui.Column().Label("issue-split-form").Style(
							style.Gap(8),
							style.Padding(10),
							style.Radius(components.DefaultRadii.LG),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Width(style.Percent(100)),
						).Children(func() {
							myui.Text(locales.BoardSplitSubIssues()).Style(
								style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Ink))
							splitIn := myui.TextAreaBase(ex.splitDraft)
							splitIn.Label("issue-split-input")
							splitIn.Lines(3, 8)
							splitIn.Placeholder(locales.BoardSplitTasksPlaceholder())
							splitIn.Style(
								style.Width(style.Percent(100)),
								style.MinHeight(64),
								style.Padding(8),
								style.Radius(components.DefaultRadii.MD),
								style.Background(p.Page),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Ink),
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
					})

					// Dynamic Attachments and collapsible Activity/Timeline/Diff/Comments (#016)
					myui.Dynamic(func() {
						shell.TrackSeqSig(s.BoardSeq)
						s.TrackRev()
						_ = ex.modalMetaRev.Get()
						curID := currentIssID()
						pg.extraMu.Lock()
						localAtts := append([]boardAttachmentItem(nil), ex.localAttachments[curID]...)
						localComments := append([]boardCommentItem(nil), ex.localComments[curID]...)
						tl := ex.timelineByIssue[curID]
						ch := ex.diffByIssue[curID]
						pg.extraMu.Unlock()

						pg.renderIssueLightboxOverlay(s, p, ex)
						if iss, _, _, _ := lookupIssue(); iss != nil {
							pg.renderIssueGitHubAndRunsSection(s, p, ex, *iss)
						}
						if len(localAtts) > 0 {
							myui.Row().Label("issue-attachments-strip").Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
								for _, att := range localAtts {
									ui.SoftChip(att.Name, p.Side, p.Line, p.Ink, "attach", p.Muted)
								}
							})
						}

						components.Divider(p)
						pg.renderIssueActivityCollapsible(s, p, curID, tl, ch, localComments)
					})

					// Comment composer + Voice Dictate hook -> issue.comment.create (never rebuilt on s.Bump)
					myui.Column().Label("issue-comment-form").Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
						myui.Row().Style(style.Gap(6), style.Width(style.Percent(100)), style.Align(style.Center)).Children(func() {
							cIn := myui.TextInput(ex.commentDraft)
							cIn.Placeholder(locales.BoardWriteAComment())
							cIn.Style(style.Grow(1), style.Height(30), style.FontSize(12))
							cIn.OnSubmit(func() {
								_ = pg.CommentOnBoardIssue(s, currentIssID(), ex.commentDraft.Peek())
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
							components.ActionButton(locales.BoardPost(), components.ButtonSecondary, p).Label("issue-comment-send").OnClick(func() {
								_ = pg.CommentOnBoardIssue(s, currentIssID(), ex.commentDraft.Peek())
							})
						})
					})
				})
			})
			leftSV.TrackScroll(s.ScrollState("board:modal:left"))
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
			isClosedIssueStatus(iss.Status) ||
			(iss.Acceptance != nil && iss.Acceptance.Total > 0) ||
			(iss.AcceptanceNoteId != nil && *iss.AcceptanceNoteId != "") ||
			len(iss.Findings) > 0 ||
			len(iss.Questions) > 0 ||
			iss.DeliveryEvidence != nil || iss.PullRequest != nil
		if !hasMeta {
			return
		}

		myui.Column().Style(style.Gap(12), style.Width(style.Percent(100))).Children(func() {
			if isClosedIssueStatus(iss.Status) {
				issCopy := *iss
				bizboard.ReopenBanner(p, bizboard.ReopenBannerProps{
					IssueTitle:  iss.Title,
					ClosedLabel: issueStatusLabel(s, iss.Status),
					OnRequestReopen: func() {
						pg.RequestMoveIssueStatus(s, issCopy, protocol.IssueStatusTodo)
					},
				})
			}

			if notice != "" {
				myui.Text(notice).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Accent),
				)
			}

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
						tone := components.TagToneBad
						if f.Resolved {
							tone = components.TagToneOk
						}
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							components.Tag(boolLabel(f.Resolved, locales.BoardResolved(), locales.BoardOpen()), tone, p)
							myui.Text(f.Text).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Ink),
							)
						})
					}
				})
			}

			if len(iss.Questions) > 0 {
				myui.Column().Label("issue-questions").Style(style.Gap(6)).Children(func() {
					myui.Textf("%s (%d)", locales.BoardQuestions(), len(iss.Questions)).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Muted),
					)
					for _, q := range iss.Questions {
						myui.Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
							myui.Box().Style(style.PaddingTop(3), style.NoShrink(true)).Children(func() {
								components.Icon("info", 11, p.Muted)
							})
							myui.Text(q.Question).Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Ink),
							)
						})
					}
				})
			}

			pg.renderIssueEvidenceCollapsible(s, p, iss)
		})
	})
}
