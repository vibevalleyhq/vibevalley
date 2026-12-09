package notes

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func renderNotesLibraryTopBar(p components.Palette, s *shell.Shell, st *Page) {
	st.mu.Lock()
	repoFilter := st.LibraryRepoFilter
	st.mu.Unlock()
	repoLabel := locales.NotesAllRepos()
	if repoFilter != "" {
		repoLabel = repoFilter
	}
	myui.Row().
		Label("notes-library-topbar").
		DragWindow().
		Style(
			style.Height(44),
			style.PaddingX(16),
			style.Gap(10),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Page),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				myui.Text(locales.NotesAllRecent()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
				myui.Row().Style(
					style.Height(28),
					style.PaddingX(8),
					style.Gap(8),
					style.Align(style.Center),
					style.Radius(components.DefaultRadii.MD),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).Children(func() {
					components.Icon("filter", 12, p.Muted)
					myui.ButtonBase().Label("notes-lib-repo-filter").Style(style.Cursor(style.CursorPointer)).OnClick(func() {
						st.mu.Lock()
						if st.LibraryRepoFilter == "" {
							st.LibraryRepoFilter = "core-gateway"
						} else {
							st.LibraryRepoFilter = ""
						}
						st.mu.Unlock()
						st.bump(s)
					}).Children(func() {
						renderNotesFilterDropdownLabel(p, repoLabel, p.Ink)
					})
					myui.Box().Style(style.Width(1), style.Height(12), style.Background(p.Line))
					renderNotesFilterDropdownLabel(p, locales.NotesAll(), p.Ink)
				})
			})
			renderNotesFilterDropdownLabel(p, locales.NotesRecent(), p.Muted)
		})
}

func renderNotesFilterDropdownLabel(p components.Palette, label string, textColor style.Color) {
	myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
		myui.Text(label).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(textColor), style.SingleLine(true))
		components.Icon("choose", 10, p.Muted)
	})
}

type libraryCardSpec struct {
	entryID  string
	title    string
	category string // "doc" | "base" | "canvas" | "media"
	kindText string
	icon     string
	excerpt  string
	chips    []string
	footer   string
	isCover  bool
	isBase   bool
	isCanvas bool
	isMedia  bool
	baseRows [][3]string
	baseMeta string
}

func defaultNotesLibraryCards() []libraryCardSpec {
	return []libraryCardSpec{
		{
			entryID: "note-arch", title: "Doc 原语双主题回归样板", category: "doc", kindText: "块文档", icon: "notes",
			excerpt: "用于 make vdp-ui SCENE=note 在 Light / Dark 双主题下一次性校验 VvCodeBlock 表面对比度、Markdown 表格填充率与图...",
			chips:   []string{"原语块 · 核心校验项 · 预期基线 (3×3)", "rust: pub fn verify_surface_contr..."},
			footer:  "3 个块",
		},
		{
			entryID: "note-review", title: "控制台审批台视觉标注评审", category: "doc", kindText: "块文档", icon: "notes",
			excerpt: "• 控制台审批台走查与非破坏性视觉标...\n⏱ 走查维度 · 验收标准 · 当前结论 (3×3)",
			footer:  "3 个块",
		},
		{
			entryID: "note-accept", title: "控制台审批台走查清单 Base", category: "base", kindText: "多维库", icon: "catalog",
			isBase:   true,
			baseRows: [][3]string{{"走查项", "优先级", "状态"}, {"左侧部门...", "P0 阻塞", "待处理"}, {"审批提交...", "P1 体验", "修复中"}, {"考勤汇总...", "UX 建议", "已解决"}},
			baseMeta: "控制台 UI 走查清单 · 3×6",
		},
		{
			entryID: "note-metrics", title: "2026 年度 360 绩效互评与晋升答辩指引", category: "doc", kindText: "块文档", icon: "notes",
			excerpt: "请各位研发与职能同事在 12 月 5 日前完成 3–5 位协作方互评提名；申请 P7/T4 及以上晋升的同事同步提交年度代表项目复盘...",
			chips:   []string{"12 月 5 日：开启互评提名与自评草...", "12 月 18 日：直属主管绩效一对一..."},
			footer:  "4 个块",
		},
		{
			entryID: "note-expense", title: "11 月差旅报销单抽检与云厂商对账", category: "doc", kindText: "块文档", icon: "notes",
			excerpt: "每月 25 日 18:00 为当月报销单据与异常考勤核对截止时间；跨自然月连续休假优先抵扣加班调休余额，剩余天数按年假顺序核...",
			chips:   []string{"补贴类别 · 一线城市上限 · 审批要求..."},
			footer:  "3 个块",
		},
		{
			entryID: "note-onboard", title: "12 月 6 名新人 MacBook Pro 与门禁开...", category: "doc", kindText: "块文档", icon: "notes",
			excerpt: "面向 12 月 2 日报到的 6 位研发与产品新同学：入职当日上午由行政交付办公电脑、门禁卡与工位铭牌，下午由导师引导完成仓...",
			chips:   []string{"签收 MacBook Pro 并校验 SSH Ed...", "加入 GitHub 团队仓库并跑通 core-..."},
			footer:  "3 个块",
		},
		{
			entryID: "note-oauth", title: "OAuth2 Refresh Token 防重放锁与降...", category: "doc", kindText: "块文档", icon: "notes",
			excerpt: "统一通过租户粒度 KeyLock 串行化 Refresh Token 旋转流程，并在下游 Redis 不可用时平滑切换本地令牌桶。10 并发...",
			footer:  "3 个块",
		},
		{
			entryID: "note-arch", title: "研发与人事协同总纲：网关高可用与 Q...", category: "doc", kindText: "块文档", icon: "notes",
			isCover: true,
		},
		{
			entryID: "note-weekly-rec", title: "跨部门周会实录：网关压测与入职排期", category: "media", kindText: "媒体记录", icon: "video",
			isMedia: true,
			excerpt: "后端网关压测数据复盘、控制台请假流改版与 12 月集中入职行政筹备",
			footer:  "02:22",
		},
		{
			entryID: "note-onboard-canvas", title: "2026 秋招审批与 12 月新员工入职全流...", category: "canvas", kindText: "自由画布", icon: "idea",
			isCanvas: true,
			chips:    []string{"面试评...", "MacBo...", "GitHub...", "9 份 Off...", "门禁卡...", "首日破..."},
			footer:   "16 个元素",
		},
		{
			entryID: "note-canvas", title: "网关高并发鉴权与主从容灾架构白板", category: "canvas", kindText: "自由画布", icon: "idea",
			isCanvas: true,
			chips:    []string{"OAut...", "PostgreSQL...", "Prometh...", "控制台 4...", "周五预发..."},
			footer:   "18 个元素",
		},
		{
			entryID: "note-recruit-base", title: "2026 秋招候选人面试与 Offer 审批库", category: "base", kindText: "多维库", icon: "catalog",
			isBase:   true,
			baseRows: [][3]string{{"候选人", "应聘岗位", "面试阶段"}, {"林远", "后端研发...", "已发 Offer"}, {"陈思琪", "资深前端...", "已发 Offer"}, {"赵明轩", "基础设施...", "已发 Offer"}},
			baseMeta: "2026 秋招候选人跟踪 · 8×8",
		},
		{
			entryID: "note-tracker", title: "Q4 研发交付与人事行政重点台账", category: "base", kindText: "多维库", icon: "catalog",
			isBase:   true,
			baseRows: [][3]string{{"交付事项", "阶段", "所属条线"}, {"OAuth2 R...", "评审/核验", "网关架构"}, {"2026 秋招...", "已交付", "招聘入职"}, {"控制台 429...", "进行中", "前端体验"}},
			baseMeta: "Q4 重点协同台账 · 4×5",
		},
		{
			entryID: "note-motion", title: "本周版本封板与行政采购周会纪要", category: "doc", kindText: "块文档", icon: "notes",
			excerpt: "研发交付率 91.4% · 秋招 Offer 发出 9 / 9 份 网关连接池与 WebSocket 断点恢复合入主干 四楼研发工区 12 台 4K 显示器完成...",
			footer:  "3 个块",
		},
	}
}

func renderNotesLibraryGallery(p components.Palette, s *shell.Shell, st *Page, entries []noteEntry) {
	st.mu.Lock()
	cat := st.LibraryCategory
	if cat == "" {
		cat = "all"
	}
	st.mu.Unlock()

	allCards := defaultNotesLibraryCards()
	var filtered []libraryCardSpec
	for _, card := range allCards {
		if cat == "all" || card.category == cat {
			filtered = append(filtered, card)
		}
	}

	entryByID := make(map[string]noteEntry, len(entries))
	for _, e := range entries {
		entryByID[e.ID] = e
	}

	myui.Column().
		Label("notes-library-gallery").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page), style.Overflow(style.Scroll)).
		Children(func() {
			// Category filter pill strip
			myui.Row().
				Label("notes-library-categories").
				Style(style.Padding(12, 16, 10, 16), style.Gap(8), style.Wrap(true), style.Align(style.Center), style.NoShrink(true)).
				Children(func() {
					cats := []struct {
						id   string
						icon string
						text string
					}{
						{"all", "", locales.NotesAll14()},
						{"doc", "notes", locales.NotesDocs8()},
						{"base", "catalog", locales.NotesBases3()},
						{"canvas", "idea", locales.NotesCanvas2()},
						{"media", "video", locales.NotesMedia1()},
						{"assets", "media", locales.NotesAssets()},
						{"apps", "devices", locales.NotesApps()},
					}
					for _, ct := range cats {
						cur := ct
						active := cat == cur.id
						bg := p.Page
						fg := p.Muted
						if active {
							bg = p.Selected
							fg = p.Ink
						}
						myui.ButtonBase().
							Label("notes-lib-cat-"+cur.id).
							Style(
								style.Direction(style.Horizontal),
								style.Height(28),
								style.PaddingX(10),
								style.Gap(5),
								style.Align(style.Center),
								style.Radius(components.DefaultRadii.MD),
								style.Background(bg),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								st.mu.Lock()
								st.LibraryCategory = cur.id
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								if cur.icon != "" {
									components.Icon(cur.icon, 12, fg)
								}
								myui.Text(cur.text).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.FontWeight(500),
									style.TextColor(fg),
									style.SingleLine(true),
								)
							})
					}
				})

			// 4-column rich preview card grid
			myui.Column().
				Style(style.Padding(4, 16, 24, 16), style.Gap(14), style.Width(style.Percent(100))).
				Children(func() {
					if len(filtered) == 0 {
						components.EmptyCard(locales.NotesNoItemsInThis(), "", "", "", nil, p)
						return
					}
					for rowStart := 0; rowStart < len(filtered); rowStart += 4 {
						myui.Row().Style(style.Width(style.Percent(100)), style.Gap(14), style.Align(style.Stretch)).Children(func() {
							for col := range 4 {
								idx := rowStart + col
								if idx >= len(filtered) {
									myui.Box().Style(style.Grow(1), style.MinWidth(0))
									continue
								}
								card := filtered[idx]
								myui.ButtonBase().
									Label(fmt.Sprintf("notes-lib-card-%d", idx)).
									Style(
										style.Direction(style.Vertical),
										style.Grow(1),
										style.MinWidth(0),
										style.Padding(12),
										style.Gap(9),
										style.Align(style.Stretch),
										style.Radius(components.DefaultRadii.LG),
										style.Background(p.Side),
										style.BorderWidth(1),
										style.BorderColor(p.Line),
										style.Hover(style.BorderColor(p.LineStrong)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										st.saveAndRestoreNoteScroll(st.SelectedNoteID.Peek(), card.entryID)
										st.SelectedNoteID.Set(card.entryID)
										st.mu.Lock()
										if e, ok := entryByID[card.entryID]; ok {
											st.ActiveTab = e.Default
										} else if card.isBase {
											st.ActiveTab = notesTabBase
										} else if card.isCanvas {
											st.ActiveTab = notesTabWhiteboard
										} else if card.isMedia {
											st.ActiveTab = notesTabMedia
										} else {
											st.ActiveTab = notesTabEditor
										}
										st.mu.Unlock()
										st.bump(s)
									}).
									Children(func() {
										renderNotesLibraryCardPreview(p, st, card)
										myui.Column().Style(style.Gap(3), style.Width(style.Percent(100))).Children(func() {
											myui.Text(nfTruncateRunes(card.title, 20)).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12),
												style.FontWeight(500),
												style.TextColor(p.Ink),
												style.SingleLine(true),
											)
											myui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
												components.Icon(card.icon, 11.5, p.Faint)
												myui.Text(card.kindText+" · 你 · 刚刚").Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(11),
													style.TextColor(p.Muted),
													style.SingleLine(true),
												)
											})
										})
									})
							}
						})
					}
				})
		})
}

func renderNotesLibraryCardPreview(p components.Palette, st *Page, card libraryCardSpec) {
	if card.isCover && st.CoverWorld != nil && st.CoverSurface != nil {
		myui.Box().
			Style(
				style.Width(style.Percent(100)),
				style.Height(156),
				style.Radius(components.DefaultRadii.LG),
				style.Overflow(style.Clip),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
			).
			Draw(func(painter *myui.Painter, bounds myui.Rect) {
				st.mu.Lock()
				if st.CoverSurface != nil {
					st.CoverSurface.Draw(painter, bounds, st.CoverWorld)
				}
				st.mu.Unlock()
			})
		return
	}
	myui.Column().
		Style(
			style.Width(style.Percent(100)),
			style.Height(156),
			style.Padding(10),
			style.Gap(6),
			style.Justify(style.SpaceBetween),
			style.Radius(components.DefaultRadii.LG),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line.Alpha(0.75)),
			style.Overflow(style.Clip),
		).
		Children(func() {
			switch {
			case card.isBase:
				myui.Column().Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
					for rIdx, r := range card.baseRows {
						fw := 400
						col := p.Ink
						if rIdx == 0 {
							fw = 500
							col = p.Muted
						}
						myui.Row().Style(
							style.Width(style.Percent(100)),
							style.PaddingY(3),
							style.Gap(6),
							style.BorderWidth(0, 0, 1, 0),
							style.BorderColor(p.Line.Alpha(0.6)),
						).Children(func() {
							for _, cell := range r {
								myui.Text(cell).Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(10),
									style.FontWeight(fw),
									style.TextColor(col),
									style.SingleLine(true),
								)
							}
						})
					}
				})
				myui.Text(card.baseMeta).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(10),
					style.TextColor(p.Faint),
					style.SingleLine(true),
				)
			case card.isMedia:
				myui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(6)).Children(func() {
					components.Icon("video", 18, p.Muted)
					myui.Text(card.excerpt).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(10),
						style.LineHeight(1.45),
						style.TextColor(p.Muted),
					)
				})
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text("视频").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10), style.TextColor(p.Faint))
					myui.Text(card.footer).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
				})
			case card.isCanvas:
				myui.Row().Style(style.Grow(1), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
					for _, nodeLbl := range card.chips {
						myui.Box().Style(
							style.Padding(4, 7, 4, 7),
							style.Radius(components.DefaultRadii.MD),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).Children(func() {
							myui.Text(nodeLbl).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(10),
								style.TextColor(p.Muted),
								style.SingleLine(true),
							)
						})
					}
				})
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End)).Children(func() {
					myui.Text(card.footer).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10), style.TextColor(p.Faint))
				})
			default:
				myui.Column().Style(style.Gap(5), style.Width(style.Percent(100))).Children(func() {
					myui.Text(nfTruncateRunes(card.title, 20)).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					myui.Text(card.excerpt).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(10),
						style.LineHeight(1.4),
						style.TextColor(p.Muted),
					)
					for _, ch := range card.chips {
						myui.Box().Style(
							style.Width(style.Percent(100)),
							style.Padding(3, 6, 3, 6),
							style.Radius(components.DefaultRadii.SM),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line.Alpha(0.7)),
						).Children(func() {
							myui.Text(ch).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(10),
								style.TextColor(p.Muted),
								style.SingleLine(true),
							)
						})
					}
				})
				if card.footer != "" {
					myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End)).Children(func() {
						myui.Text(card.footer).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10), style.TextColor(p.Faint))
					})
				}
			}
		})
}
