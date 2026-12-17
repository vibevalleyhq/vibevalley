package notes

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (st *Page) addMediaPinRPC(s *shell.Shell, noteID, blockID string, x, y float64, comment string) {
	st.mu.Lock()
	ux := st.uxLocked()
	if ux.MediaPinsByBlock == nil {
		ux.MediaPinsByBlock = map[string][]bizblock.MediaPin{}
	}
	existing := ux.MediaPinsByBlock[blockID]
	num := uint32(len(existing) + 1)
	pinID := fmt.Sprintf("pin_%s_%d", blockID, num)
	pin := bizblock.MediaPin{
		ID:      pinID,
		Number:  num,
		X:       x,
		Y:       y,
		Title:   fmt.Sprintf("Pin #%d", num),
		Comment: comment,
		Author:  "user",
	}
	ux.MediaPinsByBlock[blockID] = append(existing, pin)
	bodyPtr := &comment
	ann := protocol.MediaAnnotation{
		ID:     pinID,
		Number: num,
		Title:  pin.Title,
		Body:   bodyPtr,
		Status: protocol.MediaAnnotationStatusOpen,
		Rect: protocol.MediaAnnotationRect{
			X: protocol.JsNumber(x),
			Y: protocol.JsNumber(y),
			W: 0.05,
			H: 0.05,
		},
	}
	st.DocBlocks = note.ReplaceBlockByID(st.DocBlocks, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
		cp := *b
		if cp.Kind.Media != nil {
			m := *cp.Kind.Media
			var list []protocol.MediaAnnotation
			if m.Annotations != nil {
				list = append(list, *m.Annotations...)
			}
			list = append(list, ann)
			m.Annotations = &list
			cp.Kind.Media = &m
		}
		return cp
	})
	st.mu.Unlock()

	if noteID != "" && s != nil && s.Bridge != nil {
		bid := blockID
		_, _ = st.callNoteRPC(s, protocol.EndpointNoteAnnotationUpsert.Op(), protocol.NoteAnnotationUpsertRequest{
			ID:         protocol.NoteId(noteID),
			BlockId:    &bid,
			Annotation: ann,
		})
	}
	st.bumpDoc(s)
}

func (st *Page) generateAIImageRPC(s *shell.Shell, noteID, blockID, prompt string) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return
	}
	reqID := fmt.Sprintf("note-img-%s", blockID)
	applyGenerated := func(src string) {
		st.mu.Lock()
		prev := cloneDocBlocksSlice(st.DocBlocks)
		capCopy := prompt
		next := note.ReplaceBlockByID(st.DocBlocks, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
			cp := *b
			cp.Kind = protocol.BlockKind{
				Type: protocol.BlockKindTypeMedia,
				Media: &protocol.BlockMedia{
					MediaKind: protocol.MediaKindImage,
					Src:       src,
					Caption:   &capCopy,
				},
			}
			return cp
		})
		st.LastStatusMsg = "已生成图片: " + nfTruncateRunes(prompt, 24)
		st.mu.Unlock()
		st.commitDocBlocksMutationRPC(s, noteID, prev, next, "generate ai image", false)
		st.bumpDoc(s)
	}

	run := func() {
		src := fmt.Sprintf("asset/generated/%s.png", reqID)
		if s != nil && s.Bridge != nil {
			if job, err := shell.CallRPC[protocol.MediaImageJob](context.Background(), s, protocol.EndpointMediaImageCreate, protocol.MediaImageRequest{
				Id:     reqID,
				Prompt: prompt,
				Format: protocol.MediaImageFormatText,
				Width:  1024,
				Height: 1024,
			}); err == nil {
				if job.Attachment != nil && strings.TrimSpace(job.Attachment.Id) != "" {
					src = fmt.Sprintf("attachment://%s/%s", strings.TrimSpace(job.Attachment.Id), strings.TrimSpace(job.Attachment.Name))
				} else if strings.TrimSpace(job.Id) != "" {
					src = fmt.Sprintf("asset/generated/%s.png", strings.TrimSpace(job.Id))
				}
			}
		}
		if platform.IsAppRunning() && s != nil && s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() { applyGenerated(src) })
			return
		}
		applyGenerated(src)
	}

	if platform.IsAppRunning() {
		st.mu.Lock()
		tg := st.ensureTasksLocked()
		st.mu.Unlock()
		tg.Go("notes-ai-image-"+blockID, func(_ context.Context) { run() })
		return
	}
	run()
}

func (st *Page) insertWikilinkSelection(s *shell.Shell, noteID, wikilinkText string) {
	cur := st.EditDraft.Peek()
	st.mu.Lock()
	ux := st.uxLocked()
	blockID := ux.WikilinkBlockID
	if blockID == "" {
		blockID = st.EditingBlockID
	}
	caretPos := ux.CaretOffsetByBlock[blockID]
	ux.WikilinkMenuOpen = false
	ux.WikilinkQuery = ""
	st.mu.Unlock()

	totalRunes := utf8.RuneCountInString(cur)
	if caretPos <= 0 || caretPos > totalRunes {
		caretPos = totalRunes
	}
	if _, startByte, endByte, ok := bizblock.DetectWikilinkTriggerAtCaret(cur, caretPos); ok {
		suffix := cur[endByte:]
		sep := " "
		if strings.HasPrefix(suffix, " ") {
			sep = ""
		}
		cur = cur[:startByte] + wikilinkText + sep + suffix
	} else if _, idx, ok := bizblock.DetectWikilinkTrigger(cur); ok {
		cur = cur[:idx] + wikilinkText + " "
	} else {
		cur = cur + wikilinkText + " "
	}
	st.EditDraft.Set(cur)
	if blockID != "" {
		st.updateLocalBlockDraftAndScheduleSave(s, noteID, blockID, cur)
	}
	st.bumpOverlay(s)
}

func splitDocBlocksIntoSlides(blocks []protocol.DocBlock) [][]protocol.DocBlock {
	var slides [][]protocol.DocBlock
	var cur []protocol.DocBlock
	for _, blk := range blocks {
		if blk.Kind.Type == protocol.BlockKindTypePageBreak {
			slides = append(slides, cur)
			cur = nil
			continue
		}
		cur = append(cur, blk)
	}
	if len(cur) > 0 || len(slides) == 0 {
		slides = append(slides, cur)
	}
	return slides
}

func renderNotesDocOverlays(p design.Palette, s *shell.Shell, st *Page, activeEntry noteEntry, ctx *bizblock.DocContext) {
	myui.Dynamic(func() {
		if st.overlayRev != nil {
			_ = st.overlayRev.Get()
		}
		st.mu.Lock()
		ux := st.uxLocked()
		if ux.PresentMode {
			st.mu.Unlock()
			return
		}
		selCount := len(ux.SelectedBlockIDs)
		selMap := maps.Clone(ux.SelectedBlockIDs)
		wikiOpen := ux.WikilinkMenuOpen
		wikiQuery := ux.WikilinkQuery
		slashOpen := st.SlashMenuOpen
		slashBlockID := st.SlashAfterBlockID
		if slashBlockID == "" {
			slashBlockID = st.EditingBlockID
		}

		mentionOpen := st.MentionMenuOpen
		mentionIdx := st.MentionMenuIdx
		lbOpen := ux.LightboxOpen
		lbBlockID := ux.LightboxBlockID
		lbSrc := ux.LightboxSrc
		lbCaption := ux.LightboxCaption
		lbPins := append([]bizblock.MediaPin(nil), ux.MediaPinsByBlock[lbBlockID]...)
		anchorBlockID := st.EditingBlockID
		if wikiOpen && ux.WikilinkBlockID != "" {
			anchorBlockID = ux.WikilinkBlockID
		} else if slashOpen && slashBlockID != "" {
			anchorBlockID = slashBlockID
		}
		boundsReg := ux.BlockBounds
		st.mu.Unlock()

		if selCount == 0 && !slashOpen && !mentionOpen && !wikiOpen && !lbOpen {
			return
		}

		offset := style.Top(12)
		if selCount > 0 {
			offset = style.Bottom(12)
		}
		overlayTop := float32(12)
		if (slashOpen || wikiOpen || mentionOpen) && selCount == 0 && !lbOpen && boundsReg != nil && anchorBlockID != "" {
			if rect, ok := boundsReg.Bounds(anchorBlockID); ok && rect.H > 0 {
				// Anchor menu directly below the editing block within the editor pane, clamped to viewport.
				overlayTop = max(rect.Y-44+rect.H+6, 12)
				if slashOpen && overlayTop+320 > myui.Current().Size().Peek().Height-44 {
					overlayTop = max(12, rect.Y-364)
				}
			}
		}

		if selCount == 0 {
			offset = style.Top(overlayTop)
		}
		maxWidth := float32(720)
		overlayAlign := style.Center
		if slashOpen && selCount == 0 {
			maxWidth = 288
			overlayAlign = style.Start
		}
		myui.Column().
			KeepFocus().
			Style(
				style.Position(style.Absolute),
				offset,
				style.Left(44),
				style.Right(44),
				style.Align(overlayAlign),
				style.ZIndex(20),
			).
			Children(func() {
				myui.Column().
					Style(style.Width(style.Percent(100)), style.MaxWidth(maxWidth), style.Gap(6)).
					Children(func() {
						if selCount > 0 {
							bizblock.BatchBar(p, bizblock.BatchBarProps{
								SelectedCount: selCount,
								OnTurnInto: func(kind protocol.BlockKindType) {
									for id := range selMap {
										st.turnIntoDocBlockRPC(s, activeEntry.ID, id, kind, 0)
									}
								},
								OnCopyMarkdown: func() {
									st.mu.Lock()
									selected := bizblock.CollectSelectedBlocks(st.DocBlocks, selMap)
									st.mu.Unlock()
									if ctx.OnCopyMarkdown != nil {
										ctx.OnCopyMarkdown(bizblock.BlocksToMarkdown(selected))
									}
								},
								OnIndent: func() {
									for id := range selMap {
										st.indentDocBlockRPC(s, activeEntry.ID, id)
									}
								},
								OnOutdent: func() {
									for id := range selMap {
										st.outdentDocBlockRPC(s, activeEntry.ID, id)
									}
								},
								OnDelete: func() {
									ids := make([]string, 0, len(selMap))
									for id := range selMap {
										ids = append(ids, id)
									}
									st.deleteDocBlocksBatchRPC(s, activeEntry.ID, ids)
								},
								OnClear: ctx.OnClearSelection,
							})
						}

						if mentionOpen {
							myui.Row().Label("notes-mention-menu").Style(
								style.Gap(4), style.Wrap(true), style.Align(style.Center),
								style.Padding(6, 8), style.Radius(design.DefaultRadii.MD),
								style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line),
							).Children(func() {
								for i, ref := range notesMentionItems {
									cur := ref
									variant := design.ButtonSecondary
									if i == mentionIdx {
										variant = design.ButtonPrimary
									}
									design.ActionButton(cur.token, variant, p).
										Label("notes-mention-" + cur.id).
										OnClick(func() { st.insertInlineMention(s, cur.token) })
								}
							})
						}

						if slashOpen {
							renderNotesSlashMenu(p, s, st, activeEntry)
						}

						if wikiOpen {
							bizblock.WikilinkMenu(p, bizblock.WikilinkMenuProps{
								Query:  wikiQuery,
								Notes:  ctx.Notes,
								Issues: ctx.Issues,
								OnSelect: func(_ bizblock.LinkCandidate, wikilinkText string) {
									st.insertWikilinkSelection(s, activeEntry.ID, wikilinkText)
								},
								OnClose: func() {
									st.mu.Lock()
									st.uxLocked().WikilinkMenuOpen = false
									st.mu.Unlock()
									st.bumpOverlay(s)
								},
							})
						}

						if lbOpen {
							bizblock.VisualReviewLightbox(p, bizblock.LightboxProps{
								BlockID: lbBlockID,
								Src:     lbSrc,
								Caption: lbCaption,
								Pins:    lbPins,
								OnAddPin: func(x, y float64, comment string) {
									st.addMediaPinRPC(s, activeEntry.ID, lbBlockID, x, y, comment)
								},
								OnClose: func() {
									st.mu.Lock()
									st.uxLocked().LightboxOpen = false
									st.mu.Unlock()
									st.bumpDoc(s)
								},
							})
						}
					})
			})
	})
}

func renderNotesPresentView(p design.Palette, s *shell.Shell, st *Page, activeEntry noteEntry, blocks []protocol.DocBlock) bool {
	st.mu.Lock()
	ux := st.uxLocked()
	present := ux.PresentMode
	slideIdx := ux.PresentSlideIdx
	st.mu.Unlock()
	if !present {
		return false
	}

	slides := splitDocBlocksIntoSlides(blocks)
	if slideIdx < 0 {
		slideIdx = 0
	}
	if slideIdx >= len(slides) {
		slideIdx = len(slides) - 1
	}

	myui.Column().
		Label("notes-present-mode").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(16),
			style.Gap(12),
			style.Radius(design.DefaultRadii.XL),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.Tag(fmt.Sprintf("%d / %d", slideIdx+1, len(slides)), design.TagToneInfo, p)
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					design.ActionButton(locales.NotesSlidePrev(), design.ButtonSecondary, p).
						Label("notes-present-prev").
						Disabled(slideIdx <= 0).
						OnClick(func() {
							st.mu.Lock()
							if st.uxLocked().PresentSlideIdx > 0 {
								st.uxLocked().PresentSlideIdx--
							}
							st.mu.Unlock()
							st.bumpDoc(s)
						})
					design.ActionButton(locales.NotesSlideNext(), design.ButtonSecondary, p).
						Label("notes-present-next").
						Disabled(slideIdx >= len(slides)-1).
						OnClick(func() {
							st.mu.Lock()
							if st.uxLocked().PresentSlideIdx < len(slides)-1 {
								st.uxLocked().PresentSlideIdx++
							}
							st.mu.Unlock()
							st.bumpDoc(s)
						})
					design.ActionButton(locales.NotesSlideExit(), design.ButtonGhost, p).
						Label("notes-present-exit").
						OnClick(func() {
							st.mu.Lock()
							st.uxLocked().PresentMode = false
							st.mu.Unlock()
							st.bump(s)
						})
				})
			})
			slideCtx := &bizblock.DocContext{
				NoteID:   activeEntry.ID,
				DocTitle: activeEntry.Title,
				Blocks:   slides[slideIdx],
				ReadOnly: true,
			}
			bizblock.RenderBlockTree(p, slideCtx)
		})
	return true
}
