package notes

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func renderNotesSeededDocBody(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	activeEntry noteEntry,
	b0Text, b1Text, b2Text string,
	tasks []noteTaskItem,
	outline []noteOutlineItem,
	tocExpanded bool,
	toggleExpanded bool,
	docBlocks []protocol.DocBlock,
	editingBlockID string,
	beginEditBlock func(blockID, initialText string),
	focusOrAppendTailBlock func(),
) {
	docTitle := b0Text
	if strings.TrimSpace(docTitle) == "" {
		docTitle = activeEntry.Title
	}
	leadPara := b1Text
	if strings.TrimSpace(leadPara) == "" {
		leadPara = "本文汇总 core-gateway 双周高可用改造与 12 月首批新员工集中入职的跨团队排期。"
	}
	calloutBody := b2Text
	if strings.TrimSpace(calloutBody) == "" {
		calloutBody = "请研发同事在周四 20:00 前合并网关防重放 PR；全员 11 月差旅报销与异常考勤单据于 25 日 18:00 截单。"
	}

	// Document Title (text-3xl = 30px font-semibold leading-tight)
	if editingBlockID == "b0" {
		renderNotesInlineBlockEditor(p, s, st, activeEntry.ID, "b0", locales.NotesDocumentTitle(), false)
	} else {
		b0El := myui.Box().
			Label("notes-block-b0").
			Style(style.Width(style.Percent(100)), style.Cursor(style.CursorPointer)).
			OnClick(func() { beginEditBlock("b0", docTitle) }).
			Children(func() {
				myui.Text(docTitle).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(30),
					style.FontWeight(design.FontWeightSemibold),
					style.LineHeight(1.2),
					style.TextColor(p.Ink),
				)
			})
		attachNotesBlockContextMenu(b0El, s, st, docTitle)
	}

	// Quiet subtitle (13px regular muted)
	myui.Text("研发与人事协同总纲：网关高可用改造与 Q4 入职规范").Style(
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(13),
		style.FontWeight(design.FontWeightRegular),
		style.TextColor(p.Muted),
	)

	// Collapsible TOC
	tocAttrs := []style.Attr{
		style.Align(style.Start),
		style.PaddingY(4),
		style.Gap(4),
	}
	if tocExpanded {
		tocAttrs = append(tocAttrs, style.PaddingLeft(12), style.BorderWidth(0, 0, 0, 2), style.BorderColor(p.Line))
	}
	myui.Column().
		Label("notes-toc-card").
		Style(tocAttrs...).
		Children(func() {
			tocIcon := "next"
			if tocExpanded {
				tocIcon = "choose"
			}
			myui.ButtonBase().
				Label("notes-toc-toggle").
				Style(
					style.Direction(style.Horizontal),
					style.Align(style.Center),
					style.Justify(style.Start),
					style.Gap(5),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					st.mu.Lock()
					st.TocExpanded = !st.TocExpanded
					st.mu.Unlock()
					st.bump(s)
				}).
				Children(func() {
					design.Icon(tocIcon, 11, p.Faint)
					myui.Text(locales.NotesTableOfContents()).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(design.FontWeightRegular),
						style.TextColor(p.Faint),
					)
				})
			if tocExpanded {
				for _, item := range outline {
					cur := item
					wgt := 400
					col := p.Muted
					if cur.Level == 0 {
						wgt = 500
						col = p.Ink
					}
					myui.Box().
						Style(style.PaddingLeft(float32(cur.Level * 12))).
						Children(func() {
							myui.Text(cur.Title).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(12),
								style.FontWeight(wgt),
								style.TextColor(col),
							)
						})
				}
			}
		})

	// Rich body paragraph + inline rounded colored entity chips
	myui.Column().Style(style.Gap(8)).Children(func() {
		if editingBlockID == "b1" {
			renderNotesInlineBlockEditor(p, s, st, activeEntry.ID, "b1", locales.NotesEditParagraphOrType(), false)
		} else {
			b1El := myui.Box().
				Label("notes-block-b1").
				Style(style.Width(style.Percent(100)), style.Cursor(style.CursorPointer)).
				OnClick(func() { beginEditBlock("b1", leadPara) }).
				Children(func() {
					myui.Text(leadPara).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(design.FontWeightRegular),
						style.LineHeight(1.54),
						style.TextColor(p.Ink),
					)
				})
			attachNotesBlockContextMenu(b1El, s, st, leadPara)
		}
		myui.Row().
			Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).
			Children(func() {
				myui.Text("核心鉴权方案见").Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.Ink),
				)
				renderInlineDocChip(p, "notes", "OAuth2 令牌轮换与接口限流设计规范")
				myui.Text("，重点研发追踪见").Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.Ink),
				)
				renderInlineIssueChip(p, p.Wheat, "#5")
				myui.Text("，入职协同单见").Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.Ink),
				)
				renderInlineIssueChip(p, p.Water, "#14")
			})
	})

	// Callout
	myui.Column().
		Label("notes-callout-card").
		Style(
			style.Padding(8, 12, 8, 9),
			style.Gap(5),
			style.Radius(design.DefaultRadii.SM),
			style.Background(p.Wheat.Alpha(0.08)),
			style.BorderWidth(0, 0, 0, 3),
			style.BorderColor(p.Wheat),
		).
		Children(func() {
			myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
				design.Icon("warn", 14, p.WarnInk)
				myui.Text("本周封板与财务截单提醒").Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(p.Ink),
				)
			})
			if editingBlockID == "b2" {
				renderNotesInlineBlockEditor(p, s, st, activeEntry.ID, "b2", locales.NotesEditCallout(), false)
			} else {
				b2El := myui.Box().
					Label("notes-block-b2").
					Style(style.Width(style.Percent(100)), style.Cursor(style.CursorPointer)).
					OnClick(func() { beginEditBlock("b2", calloutBody) }).
					Children(func() {
						myui.Text(calloutBody).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(13),
							style.FontWeight(design.FontWeightRegular),
							style.LineHeight(1.54),
							style.TextColor(p.Ink),
						)
					})
				attachNotesBlockContextMenu(b2El, s, st, calloutBody)
			}
		})

	// Section H2 heading
	myui.Text("工程指标基线与人事服务 SLA").Style(
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(20),
		style.FontWeight(design.FontWeightSemibold),
		style.LineHeight(1.4),
		style.TextColor(p.Ink),
	)

	// Blockquote
	myui.Column().
		Style(
			style.PaddingLeft(12),
			style.PaddingY(4),
			style.Gap(4),
			style.BorderWidth(0, 0, 0, 2),
			style.BorderColor(p.Accent),
		).
		Children(func() {
			myui.Text("让系统可观测、让流程少卡点——研发网关稳在毫秒级，新人第一天下午就能把代码跑起来。").Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(design.FontWeightRegular),
				style.Italic(true),
				style.LineHeight(1.6),
				style.TextColor(p.Muted),
			)
			myui.Text("Q4 工程效率与 People Ops 联合复盘").Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(p.Muted),
			)
		})

	// Olive-green task checkboxes (persisted via note.doc.applyOps)
	myui.Column().Style(style.Gap(8)).Children(func() {
		for _, task := range tasks {
			cur := task
			myui.ButtonBase().
				Label("note-task-"+cur.ID).
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Gap(9),
					style.Align(style.Center),
					style.Justify(style.Start),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					nextChecked := !cur.Checked
					st.mu.Lock()
					for idx := range st.Tasks {
						if st.Tasks[idx].ID == cur.ID {
							st.Tasks[idx].Checked = nextChecked
							break
						}
					}
					st.mu.Unlock()
					_ = st.applyDocOpsRPC(s, activeEntry.ID, []protocol.DocMutationOp{{
						Op: protocol.DocMutationOpUpdateBlock,
						UpdateBlock: &protocol.DocMutationUpdateBlock{
							Block: protocol.DocBlock{
								ID:   cur.ID,
								Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: nextChecked, Text: cur.Text}},
							},
						},
					}}, "toggle todo "+cur.ID)
					st.emitPresenceRPC(s, activeEntry.ID, cur.ID, "toggled todo")
					st.bump(s)
				}).
				Children(func() {
					if cur.Checked {
						myui.Box().
							Style(
								style.Width(16),
								style.Height(16),
								style.Radius(design.DefaultRadii.SM),
								style.Background(p.Accent),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.NoShrink(true),
							).
							Children(func() {
								design.Icon("check", 11, p.OnAccent)
							})
						myui.Text(cur.Text).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(13),
							style.TextColor(p.Faint),
						)
					} else {
						myui.Box().
							Style(
								style.Width(16),
								style.Height(16),
								style.Radius(design.DefaultRadii.SM),
								style.Background(p.Page),
								style.BorderWidth(1.2),
								style.BorderColor(p.LineStrong),
								style.NoShrink(true),
							)
						myui.Text(cur.Text).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(13),
							style.TextColor(p.Ink),
						)
					}
				})
		}
	})

	// Collapsible toggle block
	myui.Column().Style(style.Gap(6)).Children(func() {
		chevIcon := "next"
		if toggleExpanded {
			chevIcon = "choose"
		}
		myui.ButtonBase().
			Label("note-toggle-block").
			Style(
				style.Direction(style.Horizontal),
				style.Width(style.Percent(100)),
				style.Gap(7),
				style.Align(style.Center),
				style.Justify(style.Start),
				style.Cursor(style.CursorPointer),
			).
			OnClick(func() {
				st.mu.Lock()
				st.ToggleExpanded = !st.ToggleExpanded
				st.mu.Unlock()
				st.bump(s)
			}).
			Children(func() {
				design.Icon(chevIcon, 11, p.Muted)
				myui.Text("为什么把研发交付台账与入职筹备放在同一套多维 Base 协同？").Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(p.Ink),
				)
			})
		if toggleExpanded {
			myui.Box().Style(style.PaddingLeft(18)).Children(func() {
				myui.Text("新员工账号开通、门禁与开发机镜像直接依赖架构组、前端组与行政 IT 并行验收；单套台账与关联工单能直观暴露跨部门阻塞点。").Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(13),
					style.TextColor(p.Muted),
				)
			})
		} else {
			myui.Box().Style(style.PaddingLeft(18)).Children(func() {
				myui.Text(locales.NotesCollapsedContent()).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.Faint),
				)
			})
		}
	})

	// User-inserted slash/embed/media blocks appear seamlessly below
	numOrd := 0
	for _, blk := range docBlocks {
		if blk.Kind.Type == protocol.BlockKindTypeNumbered {
			numOrd++
		} else {
			numOrd = 0
		}
		renderNotesExtraDocBlockWithOrd(p, s, st, activeEntry.ID, blk, editingBlockID, numOrd, beginEditBlock)
	}
	myui.Box().
		Label("notes-doc-append-tail").
		Style(
			style.Width(style.Percent(100)),
			style.MinHeight(96),
			style.Padding(6, 6),
			style.Cursor(style.CursorText),
		).
		OnClick(focusOrAppendTailBlock)
}

func renderInlineDocChip(p design.Palette, iconName, title string) {
	myui.Row().
		Style(
			style.PaddingX(7),
			style.PaddingY(2.5),
			style.Gap(5),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			design.Icon(iconName, 11.5, p.Muted)
			myui.Text(title).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
		})
}

func renderInlineIssueChip(p design.Palette, dotColor style.Color, title string) {
	myui.Row().
		Style(
			style.PaddingX(7),
			style.PaddingY(2.5),
			style.Gap(5),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			design.StatusDot(7, dotColor)
			myui.Text(title).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
		})
}
