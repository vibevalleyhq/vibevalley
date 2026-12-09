package blockeditor

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// RenderBlockTree renders the full recursive document block tree with H1 title-echo suppression,
// multi-block Cmd+A selection, drag-drop indicators, and collaborator presence overlays.
func RenderBlockTree(p design.Palette, ctx *DocContext) {
	if ctx == nil {
		return
	}
	echoID := TitleEchoBlockID(ctx.DocTitle, ctx.Blocks)

	root := myui.Column().
		Label("blockeditor-tree").
		Style(
			style.Width(style.Percent(100)),
			style.Gap(4),
		)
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
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(13),
				style.TextColor(p.Muted),
			)
			if !ctx.ReadOnly && ctx.OnInsertBlockAfter != nil {
				components.ActionButton("+ "+locales.NotesInsertBlock(), components.ButtonSecondary, p).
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
	myui.Column().
		Style(
			style.Width(style.Percent(100)),
			style.Gap(2),
		).
		Children(func() {
			for i := range blocks {
				blk := blocks[i]
				if depth == 0 && echoID != "" && blk.ID == echoID {
					continue
				}
				ord := uint32(0)
				if i < len(ordinals) {
					ord = ordinals[i]
				}
				renderBlockNode(p, ctx, blk, depth, ord)
			}
		})
}

func renderBlockNode(p design.Palette, ctx *DocContext, blk protocol.DocBlock, depth int, ordinal uint32) {
	// Column containers render directly inside Columns without an outer gutter frame.
	if blk.Kind.Type == protocol.BlockKindTypeColumn {
		renderColumnBlock(p, ctx, blk, depth)
		return
	}
	BlockFrame(p, ctx, blk, depth, ordinal, func() {
		RenderBlockBody(p, ctx, blk, depth, ordinal)
		// Render recursive children for block kinds that don't manage their own children layout.
		if blk.Children != nil && len(*blk.Children) > 0 &&
			blk.Kind.Type != protocol.BlockKindTypeColumns &&
			blk.Kind.Type != protocol.BlockKindTypeColumn &&
			blk.Kind.Type != protocol.BlockKindTypeToggle {
			myui.Box().
				Label("block-children-" + blk.ID).
				Style(
					style.Width(style.Percent(100)),
					style.PaddingLeft(20),
					style.PaddingTop(2),
				).
				Children(func() {
					RenderBlockList(p, ctx, *blk.Children, depth+1, "")
				})
		}
	})
}

// BlockFrame wraps a single block with left hover gutter (+ / ⋮⋮), action popover,
// 4-edge drop indicators, multi-block selection highlight, and collaborator presence overlay.
func BlockFrame(p design.Palette, ctx *DocContext, blk protocol.DocBlock, depth int, _ uint32, body func()) {
	menuOpen := myui.NewSignal(false)
	selected := ctx.isSelected(blk.ID)
	presences := ctx.presencesFor(blk.ID)
	isDropTarget := ctx.DropTargetID != "" && ctx.DropTargetID == blk.ID
	dropEdge := ctx.DropTargetEdge

	rowBg := style.Transparent
	if selected {
		rowBg = p.Selected
	}

	outer := myui.Column().
		Label("block-frame-" + blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Radius(6),
			style.Background(rowBg),
			style.PaddingY(2),
		)

	outer.Children(func() {
		if isDropTarget && dropEdge == DropEdgeTop {
			renderDropBarHorizontal(p, blk.ID, "top")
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

				if !ctx.ReadOnly && !ctx.Compact {
					renderBlockGutter(p, ctx, blk, menuOpen)
				}

				// Main content + presence overlay wrapper.
				contentCol := myui.Column().
					Label("block-content-" + blk.ID).
					Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Gap(2),
					)
				if !ctx.ReadOnly && ctx.OnSelectBlock != nil {
					bid := blk.ID
					contentCol = contentCol.OnPointer(func(ev myui.PointerEvent) {
						if ev.Kind == myui.PointerPress && ev.Mods&myui.Shift != 0 {
							ctx.OnSelectBlock(bid, true)
						}
					})
				}
				contentCol.Children(func() {
					if len(presences) > 0 {
						BlockDocPresenceOverlay(p, blk.ID, presences)
					}
					if body != nil {
						body()
					}
					myui.Show(menuOpen.Get, func() {
						renderBlockActionMenu(p, ctx, blk, menuOpen)
					})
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

func renderBlockGutter(p design.Palette, ctx *DocContext, blk protocol.DocBlock, menuOpen *myui.Signal[bool]) {
	bid := blk.ID
	myui.Row().
		Label("block-gutter-" + bid).
		Style(
			style.Width(44),
			style.NoShrink(true),
			style.Align(style.Center),
			style.Gap(2),
			style.PaddingTop(2),
		).
		Children(func() {
			myui.ButtonBase().
				Label("block-add-" + bid).
				Tooltip(locales.NotesInsertBlock()).
				Style(
					style.Width(18),
					style.Height(20),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(4),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					if ctx.OnInsertBlockAfter != nil {
						ctx.OnInsertBlockAfter(bid, DefaultBlockForKind(protocol.BlockKindTypeProse))
					}
					if ctx.OnOpenSlashMenu != nil {
						ctx.OnOpenSlashMenu(bid, "")
					}
				}).
				Children(func() {
					components.Icon("add", components.IconSizeXS, p.Faint)
				})

			myui.ButtonBase().
				Label("block-handle-" + bid).
				Tooltip(locales.CommonMoreActions()).
				Style(
					style.Width(20),
					style.Height(20),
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
					myui.Text("⋮⋮").Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Faint),
					)
				})
		})
}

func renderBlockActionMenu(p design.Palette, ctx *DocContext, blk protocol.DocBlock, menuOpen *myui.Signal[bool]) {
	bid := blk.ID
	closeMenu := func() { menuOpen.Set(false) }

	myui.Row().
		Label("block-menu-" + bid).
		Style(
			style.PaddingX(8),
			style.PaddingY(4),
			style.Gap(4),
			style.Wrap(true),
			style.Align(style.Center),
			style.Radius(6),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			turnTargets := []struct {
				id    string
				label string
				kind  protocol.BlockKindType
				level uint8
			}{
				{"prose", locales.NotesParagraph(), protocol.BlockKindTypeProse, 0},
				{"h2", "H2", protocol.BlockKindTypeHeading, 2},
				{"bulleted", "• List", protocol.BlockKindTypeBulleted, 0},
				{"todo", locales.NotesTodo(), protocol.BlockKindTypeTodo, 0},
				{"quote", locales.NotesQuote(), protocol.BlockKindTypeQuote, 0},
				{"callout", locales.NotesCallout2(), protocol.BlockKindTypeCallout, 0},
			}
			for _, t := range turnTargets {
				cur := t
				components.ActionButton(cur.label, components.ButtonGhost, p).
					Label("block-turn-" + bid + "-" + cur.id).
					Style(style.Height(22), style.PaddingX(6)).
					OnClick(func() {
						closeMenu()
						if ctx.OnTurnInto != nil {
							ctx.OnTurnInto(bid, cur.kind, cur.level)
						}
					})
			}

			components.ActionButton(locales.NotesDuplicate(), components.ButtonSecondary, p).
				Label("block-dup-" + bid).
				Style(style.Height(22), style.PaddingX(6)).
				OnClick(func() {
					closeMenu()
					if ctx.OnDuplicateBlock != nil {
						ctx.OnDuplicateBlock(bid)
					}
				})

			components.ActionButton("Copy MD", components.ButtonSecondary, p).
				Label("block-copymd-" + bid).
				Style(style.Height(22), style.PaddingX(6)).
				OnClick(func() {
					closeMenu()
					if ctx.OnCopyMarkdown != nil {
						ctx.OnCopyMarkdown(BlocksToMarkdown([]protocol.DocBlock{blk}))
					}
				})

			components.ActionButton("Up", components.ButtonGhost, p).
				Label("block-up-" + bid).
				Style(style.Height(22), style.PaddingX(6)).
				OnClick(func() {
					closeMenu()
					if ctx.OnMoveBlock != nil {
						ctx.OnMoveBlock(bid, true)
					}
				})

			components.ActionButton("Down", components.ButtonGhost, p).
				Label("block-down-" + bid).
				Style(style.Height(22), style.PaddingX(6)).
				OnClick(func() {
					closeMenu()
					if ctx.OnMoveBlock != nil {
						ctx.OnMoveBlock(bid, false)
					}
				})

			if ctx.OnToggleSelectBlock != nil {
				components.ActionButton("Select", components.ButtonGhost, p).
					Label("block-select-" + bid).
					Style(style.Height(22), style.PaddingX(6)).
					OnClick(func() {
						closeMenu()
						ctx.OnToggleSelectBlock(bid)
					})
			}

			components.ActionButton(locales.CommonDelete(), components.ButtonDanger, p).
				Label("block-del-" + bid).
				Style(style.Height(22), style.PaddingX(6)).
				OnClick(func() {
					closeMenu()
					if ctx.OnDeleteBlock != nil {
						ctx.OnDeleteBlock(bid)
					}
				})
		})
}

func renderDropBarHorizontal(p design.Palette, blockID, edge string) {
	myui.Box().
		Label("block-drop-" + blockID + "-" + edge).
		Style(
			style.Width(style.Percent(100)),
			style.Height(3),
			style.Radius(2),
			style.Background(p.Accent),
		)
}

func renderDropBarVertical(p design.Palette, blockID, edge string) {
	myui.Box().
		Label("block-drop-" + blockID + "-" + edge).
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
		Label("block-presence-" + blockID).
		Style(
			style.Gap(6),
			style.Align(style.Center),
			style.PaddingBottom(2),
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
						components.StatusDot(6, barColor)
						myui.Text(name).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(10.5),
							style.FontWeight(600),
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
