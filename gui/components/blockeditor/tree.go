package blockeditor

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

// RenderBlockTree renders the full recursive document block tree with H1 title-echo suppression,
// multi-block Cmd+A selection, drag-drop indicators, and collaborator presence overlays.
func RenderBlockTree(p design.Palette, ctx *DocContext) {
	if ctx == nil {
		return
	}
	echoID := ""
	if !ctx.KeepTitleBlock {
		echoID = TitleEchoBlockID(ctx.DocTitle, ctx.Blocks)
	}

	if ctx.ReadHitTargets == nil {
		ctx.ReadHitTargets = NewReadBlockHitRegistry()
	}
	if ctx.BlockBounds == nil {
		ctx.BlockBounds = NewBlockBoundsRegistry()
	}
	root := myui.Column().
		Label("blockeditor-tree").
		Style(
			style.Width(style.Percent(100)),
			style.Gap(2),
		)
	root = AttachSelectableTree(root, ctx.ReadHitTargets, ctx.ReadOnly)
	if !ctx.ReadOnly {
		root = root.OnKey(func(k myui.KeyEvent) bool {
			if k.Mods&(myui.Cmd|myui.Ctrl) != 0 && k.Key == myui.KeyA {
				if c := myui.Current(); c != nil && c.FocusTakesText() {
					return false
				}
				if ctx.OnSelectAll != nil {
					ctx.OnSelectAll()
					return true
				}
			}
			if k.Key == myui.KeyEscape && len(ctx.SelectedBlockIDs) > 0 && ctx.OnClearSelection != nil {
				ctx.OnClearSelection()
				return true
			}
			return false
		})
	}

	root.Children(func() {
		if len(ctx.Blocks) == 0 {
			renderEmptyDocumentHint(p, ctx)
			return
		}
		RenderBlockList(p, ctx, ctx.Blocks, 0, echoID)
	})
}

func renderEmptyDocumentHint(p design.Palette, ctx *DocContext) {
	myui.Row().
		Label("blockeditor-empty").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12),
			style.Gap(8),
			style.Align(style.Center),
			style.Radius(6),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Background(p.Side),
		).
		Children(func() {
			myui.Text(locales.NotesEmptyDocumentUseInsert()).Style(
				design.FontSans(),
				style.FontSize(13),
				style.TextColor(p.Muted),
			)
			if !ctx.ReadOnly && ctx.OnInsertBlockAfter != nil {
				design.ActionButtonWithIcon("add", locales.NotesInsertBlock(), design.ButtonSecondary, p).
					Label("blockeditor-empty-insert").
					OnClick(func() {
						ctx.OnInsertBlockAfter("", DefaultBlockForKind(protocol.BlockKindTypeProse))
					})
			}
		})
}

// RenderBlockList renders a sibling list of DocBlocks at the given recursion depth.
func RenderBlockList(p design.Palette, ctx *DocContext, blocks []protocol.DocBlock, depth int, echoID string) {
	if ctx == nil || len(blocks) == 0 {
		return
	}
	if depth > ctx.effectiveMaxDepth() {
		return
	}
	ordinals := note.BlockListOrdinals(blocks)
	widths := ListMarkerWidths(blocks, ordinals, depth)
	myui.Column().
		Style(
			style.Width(style.Percent(100)),
			style.Gap(0),
		).
		Children(func() {
			var prevBlk *protocol.DocBlock
			for i := range blocks {
				blk := blocks[i]
				if depth == 0 && echoID != "" && blk.ID == echoID {
					continue
				}
				ord := uint32(0)
				if i < len(ordinals) {
					ord = ordinals[i]
				}
				topGap := ComputeContextualBlockGap(prevBlk, blk, ctx.Compact)
				if topGap > 0 {
					myui.Box().Style(style.Width(style.Percent(100)), style.MarginTop(topGap)).Children(func() {
						renderBlockNode(p, ctx, blk, depth, ord, widths[i])
					})
				} else {
					renderBlockNode(p, ctx, blk, depth, ord, widths[i])
				}
				prevCopy := blk
				prevBlk = &prevCopy
			}
		})
}

// RenderSingleBlock renders a single top-level DocBlock node (for keyed per-block reactive mounting).
func RenderSingleBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock, ordinal uint32, markerWidth float32) {
	if ctx == nil {
		return
	}
	renderBlockNode(p, ctx, blk, 0, ordinal, markerWidth)
}

func isListBlockKind(k protocol.BlockKindType) bool {
	return k == protocol.BlockKindTypeBulleted || k == protocol.BlockKindTypeNumbered || k == protocol.BlockKindTypeTodo
}

func isHeavyContainerKind(k protocol.BlockKindType) bool {
	switch k {
	case protocol.BlockKindTypeCallout, protocol.BlockKindTypeQuote, protocol.BlockKindTypeCode,
		protocol.BlockKindTypeTable, protocol.BlockKindTypeColumns, protocol.BlockKindTypeChart,
		protocol.BlockKindTypeDiagram, protocol.BlockKindTypeMath, protocol.BlockKindTypeEmbed,
		protocol.BlockKindTypeMedia, protocol.BlockKindTypeWidget, protocol.BlockKindTypePreview,
		protocol.BlockKindTypeBaseEmbed, protocol.BlockKindTypeCompare, protocol.BlockKindTypeKpi:
		return true
	default:
		return false
	}
}

// ComputeContextualBlockGap returns the editorial vertical top gap between prev and cur blocks
// ("tight inside list clusters, generous before headings & around heavy containers, zero on first block").
func ComputeContextualBlockGap(prev *protocol.DocBlock, cur protocol.DocBlock, compact bool) float32 {
	if prev == nil {
		return 0
	}
	scale := float32(1.0)
	if compact {
		scale = 0.75
	}
	prevType := prev.Kind.Type
	curType := cur.Kind.Type

	if curType == protocol.BlockKindTypeHeading {
		if prevType == protocol.BlockKindTypeHeading {
			return 4 * scale
		}
		lvl := uint8(2)
		if cur.Kind.Heading != nil && cur.Kind.Heading.Level >= 1 && cur.Kind.Heading.Level <= 6 {
			lvl = cur.Kind.Heading.Level
		}
		switch lvl {
		case 1:
			return 16 * scale
		case 2:
			return 12 * scale
		default:
			return 8 * scale
		}
	}
	if prevType == protocol.BlockKindTypeHeading {
		return 4 * scale
	}
	if isListBlockKind(prevType) && isListBlockKind(curType) {
		return 0
	}
	if isHeavyContainerKind(curType) || isHeavyContainerKind(prevType) {
		return 8 * scale
	}
	if isListBlockKind(prevType) != isListBlockKind(curType) {
		return 4 * scale
	}
	return 2 * scale
}

func renderBlockNode(p design.Palette, ctx *DocContext, blk protocol.DocBlock, depth int, ordinal uint32, markerWidth float32) {
	// Column containers render directly inside Columns without an outer gutter frame.
	if blk.Kind.Type == protocol.BlockKindTypeColumn {
		renderColumnBlock(p, ctx, blk, depth)
		return
	}
	local := *ctx
	local.actions = nil
	local.markerWidth = markerWidth
	ctx = &local
	BlockFrame(p, ctx, blk, depth, ordinal, func() {
		RenderBlockBody(p, ctx, blk, depth, ordinal)
		if ctx.RenderAfterBlock != nil {
			ctx.RenderAfterBlock(blk.ID)
		}
		// Render recursive children for block kinds that don't manage their own children layout.
		if blk.Children != nil && len(*blk.Children) > 0 &&
			blk.Kind.Type != protocol.BlockKindTypeColumns &&
			blk.Kind.Type != protocol.BlockKindTypeColumn &&
			blk.Kind.Type != protocol.BlockKindTypeToggle {
			childAttrs := []style.Attr{
				style.Width(style.Percent(100)),
				style.PaddingLeft(24),
				style.PaddingTop(2),
			}
			if isListBlockKind(blk.Kind.Type) || depth >= 1 {
				childAttrs = append(childAttrs, style.MarginLeft(8), style.PaddingLeft(15), style.BorderWidth(0, 0, 0, 1), style.BorderColor(p.Line))
			}
			myui.Box().
				Label("block-children-" + blk.ID).
				Style(childAttrs...).
				Children(func() {
					RenderBlockList(p, ctx, *blk.Children, depth+1, "")
				})
		}
	})
}

// BlockFrame wraps a single block with quiet hover-revealed left gutter (+ / ⋮⋮),
// popover action menu, 4-edge drop indicators, multi-block selection highlight, and
// collaborator presence overlay (matching Rust `BlockItem.tsx`).
func BlockFrame(p design.Palette, ctx *DocContext, blk protocol.DocBlock, depth int, _ uint32, body func()) {
	menuOpen := myui.NewSignal(false)
	selected := ctx.isSelected(blk.ID)
	editing := ctx.isEditing(blk.ID)
	presences := ctx.presencesFor(blk.ID)
	openComments := ctx.openCommentsFor(blk.ID)
	openSuggestions := ctx.openSuggestionsFor(blk.ID)
	isDropTarget := ctx.DropTargetID != "" && ctx.DropTargetID == blk.ID
	dropEdge := ctx.DropTargetEdge
	floatingGutter := ctx.Embedded

	rowBg := style.Transparent
	if selected {
		rowBg = p.Selected
	}

	outer := myui.Column().
		Group().
		Label("block-frame-"+blk.ID).
		Style(
			style.Position(style.Relative),
			style.Width(style.Percent(100)),
			style.Radius(6),
			style.Background(rowBg),
			style.PaddingY(1),
		)
	if ctx.BlockBounds != nil {
		ctx.BlockBounds.Register(blk.ID, outer)
	}
	if ctx.BuildContextMenu != nil {
		txt, _ := blk.Kind.PrimaryText()
		ctx.BuildContextMenu(outer, blk, txt)
	}

	outer.Children(func() {
		if isDropTarget && dropEdge == DropEdgeTop {
			renderDropBarHorizontal(p, blk.ID, "top")
		}

		if floatingGutter && !ctx.ReadOnly && !ctx.Compact {
			renderBlockGutter(p, ctx, blk, menuOpen, editing, true)
		}

		if len(presences) > 0 {
			BlockDocPresenceOverlay(p, blk.ID, presences)
		}

		if len(openComments) > 0 && !ctx.Compact {
			firstCid := string(openComments[0].ID)
			activeHere := false
			for _, c := range openComments {
				if string(c.ID) == ctx.ActiveCommentID {
					activeHere = true
					firstCid = string(c.ID)
					break
				}
			}
			pillBg := p.WarnSoft
			pillBorder := p.Wheat.Alpha(0.45)
			if activeHere {
				pillBg = p.Wheat.Alpha(0.28)
				pillBorder = p.Accent
			}
			myui.ButtonBase().
				Label("block-comment-badge-"+blk.ID).
				Style(
					style.Position(style.Absolute),
					style.Right(-34),
					style.Top(gutterTopOffset(blk)),
					style.ZIndex(5),
					style.Direction(style.Horizontal),
					style.Height(20),
					style.PaddingX(5),
					style.Gap(3),
					style.Align(style.Center),
					style.Radius(design.DefaultRadii.Full),
					style.Background(pillBg),
					style.BorderWidth(1),
					style.BorderColor(pillBorder),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					if ctx.OnSelectComment != nil {
						ctx.OnSelectComment(firstCid)
					}
				}).
				Children(func() {
					design.Icon("chat", 10, p.WarnInk)
					design.Text(strconv.Itoa(len(openComments)), design.RoleCaption, p, style.TextColor(p.WarnInk), style.FontFeatures("tnum"))
				})
		}

		myui.Row().
			Style(
				style.Width(style.Percent(100)),
				style.Align(style.Start),
				style.Gap(4),
			).
			Children(func() {
				if isDropTarget && dropEdge == DropEdgeLeft {
					renderDropBarVertical(p, blk.ID, "left")
				}

				if !floatingGutter && !ctx.ReadOnly && !ctx.Compact {
					renderBlockGutter(p, ctx, blk, menuOpen, editing, false)
				}

				// Main content wrapper (kept non-clickable so parent Selectable tree
				// can drag-select seamlessly across blocks).
				contentCol := myui.Column().
					Label("block-content-"+blk.ID).
					Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Gap(2),
					)
				contentCol.Children(func() {
					if body != nil {
						body()
					}
					if len(openSuggestions) > 0 {
						curText, _ := blk.Kind.PrimaryText()
						for _, sg := range openSuggestions {
							RenderBlockSuggestionInlineDiff(p, ctx, curText, sg)
						}
					}
				})

				if isDropTarget && dropEdge == DropEdgeRight {
					renderDropBarVertical(p, blk.ID, "right")
				}
			})

		if isDropTarget && dropEdge == DropEdgeBottom {
			renderDropBarHorizontal(p, blk.ID, "bottom")
		}
	})
}

func gutterTopOffset(blk protocol.DocBlock) float32 {
	switch blk.Kind.Type {
	case protocol.BlockKindTypeHeading:
		if blk.Kind.Heading != nil && blk.Kind.Heading.Level == 1 {
			return 6
		}
		return 4
	case protocol.BlockKindTypeBulleted, protocol.BlockKindTypeNumbered, protocol.BlockKindTypeTodo:
		return 3
	default:
		return 4
	}
}

func renderBlockGutter(
	p design.Palette,
	ctx *DocContext,
	blk protocol.DocBlock,
	menuOpen *myui.Signal[bool],
	editing bool,
	floating bool,
) {
	bid := blk.ID
	_ = editing
	attrs := []style.Attr{
		style.Align(style.Center),
		style.Gap(2),
		style.Opacity(func() float32 {
			if menuOpen.Get() {
				return 1
			}
			return 0
		}),
		style.GroupHover(style.Opacity(1)),
	}
	if floating {
		// Embedded blocks keep prose flush with the document margin at every depth; handles hang in the left margin.
		attrs = append(attrs,
			style.Position(style.Absolute),
			style.Left(-42),
			style.Top(gutterTopOffset(blk)),
			style.ZIndex(5),
		)
	} else {
		attrs = append(attrs,
			style.Width(42),
			style.NoShrink(true),
			style.PaddingTop(gutterTopOffset(blk)-2),
		)
	}

	myui.Row().
		Label("block-gutter-" + bid).
		KeepFocus().
		Style(attrs...).
		Children(func() {
			myui.ButtonBase().
				Label("block-add-"+bid).
				Tooltip(locales.NotesInsertBlock()).
				Style(
					style.Width(20),
					style.Height(20), style.FocusVisible(style.Background(p.Selected)),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(4),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					if ctx.OnInsertMenu != nil {
						ctx.OnInsertMenu(bid)
					} else if ctx.OnInsertBlockAfter != nil {
						ctx.OnInsertBlockAfter(bid, DefaultBlockForKind(protocol.BlockKindTypeProse))
					}
				}).
				Children(func() {
					design.Icon("add", design.IconSizeXS, p.Faint)
				})

			handleBtn := myui.ButtonBase().
				Label("block-handle-"+bid).
				Tooltip(locales.CommonMoreActions()).
				Style(
					style.Width(20),
					style.Height(20), style.FocusVisible(style.Background(p.Selected)),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(4),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					menuOpen.Set(!menuOpen.Peek())
				}).
				Children(func() {
					design.Icon("more", 14, p.Muted)
				})

			place := myui.Placement{Side: myui.SideBottom, Align: style.Start}
			design.Popover(handleBtn, menuOpen, design.PopoverOptions{Width: 248, Placement: &place}, func() {
				renderBlockActionMenu(p, ctx, blk, menuOpen)
			}, p)
		})
}

func renderBlockActionMenu(p design.Palette, ctx *DocContext, blk protocol.DocBlock, menuOpen *myui.Signal[bool]) {
	bid := blk.ID
	closeMenu := func() { menuOpen.Set(false) }

	converting := myui.NewSignal(false)
	myui.Column().Label("block-menu-"+bid).Style(style.Width(style.Percent(100)), style.MaxHeight(412), style.Overflow(style.Scroll), style.Gap(2)).Children(func() {
		row := func(id, icon, name string, run func()) {
			design.MenuRow(icon, name, "", icon == "delete", p).Label(id).Style(style.Width(style.Percent(100)), style.Height(28), style.NoShrink(true)).OnClick(func() { closeMenu(); run() })
		}
		myui.Dynamic(func() {
			if converting.Get() {
				design.MenuRow("previous", locales.NotesSlashConvert(), "", false, p).Label("block-turn-back-" + bid).OnClick(func() { converting.Set(false) })
				design.Divider(p)
				turnTargets := []struct {
					id    string
					label string
					kind  protocol.BlockKindType
					level uint8
				}{
					{"prose", locales.NotesParagraph(), protocol.BlockKindTypeProse, 0},
					{"h1", "H1", protocol.BlockKindTypeHeading, 1}, {"h2", "H2", protocol.BlockKindTypeHeading, 2}, {"h3", "H3", protocol.BlockKindTypeHeading, 3},
					{"bulleted", locales.NotesListBlock(), protocol.BlockKindTypeBulleted, 0},
					{"todo", locales.NotesTodo(), protocol.BlockKindTypeTodo, 0},
					{"quote", locales.NotesQuote(), protocol.BlockKindTypeQuote, 0},
					{"callout", locales.NotesCallout2(), protocol.BlockKindTypeCallout, 0},
				}

				for _, t := range turnTargets {
					row("block-turn-"+bid+"-"+t.id, "", t.label, func() { ctx.OnTurnInto(bid, t.kind, t.level) })
				}
				return
			}
			if ctx.actions != nil {
				myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(4)).Children(func() { ctx.actions(closeMenu) })
				design.Divider(p)
			}
			if ctx.OnTurnInto != nil {
				design.MenuRow("edit", locales.NotesSlashConvert()+"…", "", false, p).Label("block-convert-" + bid).Style(style.Height(28)).OnClick(func() { converting.Set(true) })
			}
			if ctx.OnDuplicateBlock != nil {
				row("block-dup-"+bid, "copy", locales.NotesDuplicate(), func() { ctx.OnDuplicateBlock(bid) })
			}
			if ctx.OnCopyMarkdown != nil {
				row("block-copymd-"+bid, "notes", locales.NotesCopyMD(), func() { ctx.OnCopyMarkdown(BlocksToMarkdown([]protocol.DocBlock{blk})) })
			}
			if ctx.OnMoveBlock != nil {
				row("block-up-"+bid, "moveUp", locales.NotesMoveUp(), func() { ctx.OnMoveBlock(bid, true) })
				row("block-down-"+bid, "moveDown", locales.NotesMoveDown(), func() { ctx.OnMoveBlock(bid, false) })
			}
			if ctx.OnToggleSelectBlock != nil {
				row("block-select-"+bid, "ticked", locales.NotesPickBlock(), func() { ctx.OnToggleSelectBlock(bid) })
			}
			if ctx.OnShareBlockCard != nil || ctx.OnSendBlockToAgent != nil {
				design.Divider(p)
			}
			if ctx.OnShareBlockCard != nil {
				row("notes-block-share-card-"+bid, "open", locales.NotesShareBlock(), func() { ctx.OnShareBlockCard(bid) })
			}
			if ctx.OnSendBlockToAgent != nil {
				row("notes-block-send-agent-"+bid, "send", locales.ProjectBring(), func() { ctx.OnSendBlockToAgent(bid) })
			}
			if ctx.OnDeleteBlock != nil {
				design.Divider(p)
				row("block-del-"+bid, "delete", locales.CommonDelete(), func() { ctx.OnDeleteBlock(bid) })
			}
		})
	})
}

func renderDropBarHorizontal(p design.Palette, blockID, edge string) {
	myui.Box().
		Label("block-drop-"+blockID+"-"+edge).
		Style(
			style.Width(style.Percent(100)),
			style.Height(3),
			style.Radius(2),
			style.Background(p.Accent),
		)
}

func renderDropBarVertical(p design.Palette, blockID, edge string) {
	myui.Box().
		Label("block-drop-"+blockID+"-"+edge).
		Style(
			style.Width(3),
			style.MinHeight(24),
			style.Radius(2),
			style.Background(p.Accent),
			style.NoShrink(true),
		)
}

// BlockDocPresenceOverlay renders active human/agent collaborator presence bars and avatar badges.
func BlockDocPresenceOverlay(p design.Palette, blockID string, presences []BlockPresence) {
	if len(presences) == 0 {
		return
	}
	myui.Row().
		Label("block-presence-"+blockID).
		IgnoreInput(true).
		Style(
			style.Position(style.Absolute),
			style.Right(0),
			style.Top(-10),
			style.ZIndex(4),
			style.Gap(6),
			style.Align(style.Center),
		).
		Children(func() {
			for _, pr := range presences {
				barColor := p.Accent
				if pr.IsAgent {
					barColor = p.InfoInk
				}
				if parsed, ok := parseHexColor(pr.ColorHex); ok {
					barColor = parsed
				}
				name := strings.TrimSpace(pr.Name)
				if name == "" {
					name = pr.ActorID
				}
				myui.Row().
					Style(
						style.Align(style.Center),
						style.Gap(4),
						style.PaddingX(6),
						style.PaddingY(1),
						style.Radius(999),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(barColor),
					).
					Children(func() {
						design.StatusDot(6, barColor)
						myui.Text(name).Style(
							design.FontSans(),
							style.FontSize(10.5),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(barColor),
						)
					})
			}
		})
}

func parseHexColor(raw string) (style.Color, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if len(s) != 6 {
		return style.Color{}, false
	}
	var r, g, b uint8
	if _, err := fmt.Sscanf(s, "%02x%02x%02x", &r, &g, &b); err != nil {
		return style.Color{}, false
	}
	return style.RGB(r, g, b), true
}

// RenderBlockBody dispatches exhaustively across all 30 protocol.BlockKindType values
// with zero fallback degradation.
func RenderBlockBody(p design.Palette, ctx *DocContext, blk protocol.DocBlock, depth int, ordinal uint32) {
	switch blk.Kind.Type {
	// Basic (10)
	case protocol.BlockKindTypeProse:
		renderProseBlock(p, ctx, blk)
	case protocol.BlockKindTypeHeading:
		renderHeadingBlock(p, ctx, blk)
	case protocol.BlockKindTypeBulleted:
		renderBulletedBlock(p, ctx, blk, depth)
	case protocol.BlockKindTypeNumbered:
		renderNumberedBlock(p, ctx, blk, depth, ordinal)
	case protocol.BlockKindTypeTodo:
		renderTodoBlock(p, ctx, blk)
	case protocol.BlockKindTypeCallout:
		renderCalloutBlock(p, ctx, blk)
	case protocol.BlockKindTypeQuote:
		renderQuoteBlock(p, ctx, blk)
	case protocol.BlockKindTypeCode:
		renderCodeBlock(p, ctx, blk)
	case protocol.BlockKindTypeDivider:
		renderDividerBlock(p, blk)
	case protocol.BlockKindTypeToggle:
		renderToggleBlock(p, ctx, blk, depth)

	// Structural (6)
	case protocol.BlockKindTypeColumns:
		renderColumnsBlock(p, ctx, blk, depth)
	case protocol.BlockKindTypeColumn:
		renderColumnBlock(p, ctx, blk, depth)
	case protocol.BlockKindTypeTable:
		renderTableBlock(p, ctx, blk)
	case protocol.BlockKindTypeBookmark:
		renderBookmarkBlock(p, ctx, blk)
	case protocol.BlockKindTypeToc:
		renderTocBlock(p, ctx, blk)
	case protocol.BlockKindTypePageBreak:
		renderPageBreakBlock(p, ctx, blk)

	// Visual (7)
	case protocol.BlockKindTypeChart:
		renderChartBlock(p, ctx, blk)
	case protocol.BlockKindTypeDiagram:
		renderDiagramBlock(p, ctx, blk)
	case protocol.BlockKindTypeMath:
		renderMathBlock(p, ctx, blk)
	case protocol.BlockKindTypeKpi:
		renderKpiBlock(p, ctx, blk)
	case protocol.BlockKindTypeCompare:
		renderCompareBlock(p, ctx, blk)
	case protocol.BlockKindTypeSvgArtifact:
		renderSvgArtifactBlock(p, ctx, blk)
	case protocol.BlockKindTypeMotionScene:
		renderMotionSceneBlock(p, ctx, blk)

	// Embeds & Live Entities (7)
	case protocol.BlockKindTypeWidget:
		renderWidgetBlock(p, ctx, blk)
	case protocol.BlockKindTypePreview:
		renderPreviewBlock(p, ctx, blk)
	case protocol.BlockKindTypeEmbed:
		renderEmbedBlock(p, ctx, blk)
	case protocol.BlockKindTypeMedia:
		renderMediaBlock(p, ctx, blk)
	case protocol.BlockKindTypeBaseEmbed:
		renderBaseEmbedBlock(p, ctx, blk)
	case protocol.BlockKindTypeIssueCard:
		renderIssueCardBlock(p, ctx, blk)
	case protocol.BlockKindTypeIssueList:
		renderIssueListBlock(p, ctx, blk)
	}
}
