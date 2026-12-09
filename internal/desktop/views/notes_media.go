package views

import (
	"fmt"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymd "github.com/egoist/mygo/ui/markdown"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/chart"
	"vibevalley.dev/vibevalley/kit/dolly"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
)

func renderNotesFilesDrawer(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry) {
	st.mu.Lock()
	files := append([]protocol.NoteFileMeta(nil), st.NoteFiles...)
	selectedPath := st.SelectedFilePath
	confirmDelPath := st.ConfirmDeleteFilePath
	fileOpErr := st.FileOpError
	st.mu.Unlock()

	myui.Column().
		Label("notes-files-drawer").
		Style(
			style.Width(320),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Padding(12),
			style.Gap(8),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				myui.Text(locales.NotesNoteFiles()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					components.ActionButton(locales.CommonRefresh(), components.ButtonGhost, p).
						Label("notes-files-refresh").
						OnClick(func() {
							st.listNoteFilesRPC(s, activeEntry.ID)
						})
					components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
						Label("notes-files-close").
						OnClick(func() {
							st.mu.Lock()
							st.FilesDrawerOpen = false
							st.ConfirmDeleteFilePath = ""
							st.FileOpError = ""
							st.mu.Unlock()
							st.bump(s)
						})
				})
			})
			if fileOpErr != "" {
				myui.Row().
					Label("notes-file-error").
					Style(
						style.Width(style.Percent(100)),
						style.Padding(6, 8, 6, 8),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.BadSoft),
						style.BorderWidth(1),
						style.BorderColor(p.Berry),
					).
					Children(func() {
						myui.Text(fileOpErr).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Berry))
					})
			}
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				inp := myui.TextInput(st.NewFilePathInput)
				inp.Placeholder("structure/notes.md")
				inp.Style(style.Grow(1), style.Height(26), style.PaddingX(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(11), style.TextColor(p.Ink))
				inp.Label("notes-file-new-path")
				components.ActionButton(locales.NotesCreate(), components.ButtonSecondary, p).
					Label("notes-file-create").
					OnClick(func() {
						path := strings.TrimSpace(st.NewFilePathInput.Get())
						if path == "" {
							path = "structure/extra.md"
						}
						st.writeNoteFileRPC(s, activeEntry.ID, path, "# "+path+"\n", "create "+path)
					})
			})
			myui.Column().Style(style.MaxHeight(180), style.Overflow(style.Scroll), style.Gap(4)).Children(func() {
				for i, f := range files {
					cur := f
					bg := p.Page
					if cur.Path == selectedPath {
						bg = p.Selected
					}
					myui.Row().Style(style.Width(style.Percent(100)), style.Padding(6), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(components.DefaultRadii.MD), style.Background(bg), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
						myui.ButtonBase().
							Label(fmt.Sprintf("notes-file-row-%d", i)).
							Style(style.Grow(1), style.Justify(style.Start), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								st.getNoteFileRPC(s, activeEntry.ID, cur.Path)
							}).
							Children(func() {
								myui.Text(cur.Path).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink))
							})
						if confirmDelPath == cur.Path {
							myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
								components.ActionButton(locales.CommonConfirmDelete(), components.ButtonDanger, p).
									Label(fmt.Sprintf("notes-file-delete-confirm-%d", i)).
									OnClick(func() {
										st.deleteNoteFileRPC(s, activeEntry.ID, cur.Path)
									})
								components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).
									Label(fmt.Sprintf("notes-file-delete-cancel-%d", i)).
									OnClick(func() {
										st.mu.Lock()
										st.ConfirmDeleteFilePath = ""
										st.mu.Unlock()
										st.bump(s)
									})
							})
						} else {
							components.ActionButton(locales.NotesDel(), components.ButtonGhost, p).
								Label(fmt.Sprintf("notes-file-delete-%d", i)).
								OnClick(func() {
									hasOpenDraft := cur.Path == selectedPath && strings.TrimSpace(st.FileEditorDraft.Peek()) != ""
									if isIrreversibleNoteFile(cur.Path) || hasOpenDraft {
										st.mu.Lock()
										st.ConfirmDeleteFilePath = cur.Path
										st.FileOpError = ""
										st.mu.Unlock()
										st.bump(s)
										return
									}
									st.softDeleteNoteFileRPC(s, activeEntry.ID, cur)
								})
						}
					})
				}
			})
			if selectedPath != "" {
				myui.Column().Style(style.Grow(1), style.Gap(6)).Children(func() {
					myui.Text(selectedPath).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Accent))
					ed := myui.TextInput(st.FileEditorDraft).Label("notes-file-editor-input")
					ed.Style(style.Grow(1), style.Height(140), style.Padding(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink))
					components.ActionButton(locales.NotesSaveFile(), components.ButtonPrimary, p).Label("notes-file-save").OnClick(func() {
						st.writeNoteFileRPC(s, activeEntry.ID, selectedPath, st.FileEditorDraft.Get(), "update "+selectedPath)
					})
				})
			}
		})
}

func renderInlineDocChip(p components.Palette, iconName, title string) {
	myui.Row().
		Style(
			style.PaddingX(7),
			style.PaddingY(2.5),
			style.Gap(5),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			components.Icon(iconName, 11.5, p.Muted)
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
		})
}

func renderInlineIssueChip(p components.Palette, dotColor style.Color, title string) {
	myui.Row().
		Style(
			style.PaddingX(7),
			style.PaddingY(2.5),
			style.Gap(5),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			components.StatusDot(7, dotColor)
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
		})
}

func renderNotesMarkdownPane(p components.Palette, s *shell.Shell, source string) {
	myui.Column().
		Label("notes-markdown-pane").
		Style(style.Grow(1), style.Align(style.Center), style.PaddingX(44), style.PaddingY(28), style.Background(p.Page)).
		Children(func() {
			myui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(760)).Children(func() {
				mymd.View(source, surfaces.PapertrailsMarkdownOptions(p)).Style(
					style.Width(style.Percent(100)),
					style.MaxWidth(720),
				)
			})
		})
}

func renderNotesChartPane(p components.Palette, s *shell.Shell, spec chart.ChartSpec) {
	specCopy := spec
	myui.Column().
		Label("notes-chart-pane").
		Style(style.Grow(1), style.Padding(20), style.Gap(12), style.Background(p.Page)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Tag("kit/chart", components.TagToneInfo, p)
				myui.Text(locales.NotesInlineGpuChartPreview()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
			})
			myui.Column().
				Style(
					style.Grow(1),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					surfaces.ChartHost(p, func(painter *myui.Painter, viewport myui.Rect, _ surfaces.CameraState) {
						_, _ = chart.PaintSpec(painter, &specCopy, &chart.PainterOptions{
							Viewport:       viewport,
							Fit:            true,
							Clip:           true,
							FillBackground: true,
						})
					}, nil)
				})
		})
}

func renderNotesDollyPane(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	spec dolly.DollySceneSpec,
	tSecs float64,
	playing bool,
) {
	specCopy := spec
	dark := p.Dark
	myui.Column().
		Label("notes-dolly-pane").
		Style(style.Grow(1), style.Padding(20), style.Gap(12), style.Background(p.Page)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Tag("kit/dolly", components.TagToneInfo, p)
					myui.Textf("%s · t=%.2fs", locales.NotesDolly2dStage(), tSecs).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
				})
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					playLabel := locales.CommonPlay()
					if playing {
						playLabel = locales.CommonPause()
					}
					components.ActionButton(playLabel, components.ButtonSecondary, p).
						Label("notes-dolly-toggle").
						OnClick(func() {
							st.mu.Lock()
							st.DollyPlaying = !st.DollyPlaying
							st.mu.Unlock()
							st.bump(s)
						})
					components.ActionButton(locales.NotesStep025s(), components.ButtonSecondary, p).
						Label("notes-dolly-step").
						OnClick(func() {
							st.mu.Lock()
							st.DollyTimeSecs += 0.25
							if st.DollyTimeSecs > 2.0 {
								st.DollyTimeSecs = 0
							}
							st.mu.Unlock()
							st.bump(s)
						})
				})
			})
			myui.Column().
				Style(
					style.Grow(1),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					surfaces.DollyHost(p, playing, func(painter *myui.Painter, viewport myui.Rect, _ surfaces.CameraState) {
						dolly.PaintFrame(painter, viewport, &specCopy, tSecs, dark)
					})
				})
		})
}

func renderNotesLibraryTopBar(p components.Palette, s *shell.Shell, st *notesViewState) {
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

func renderNotesLibraryGallery(p components.Palette, s *shell.Shell, st *notesViewState, entries []noteEntry) {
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
			// Category filter pill strip matching library-light.png 1:1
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

			// 4-column rich preview card grid matching library-light.png 1:1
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

func renderNotesLibraryCardPreview(p components.Palette, st *notesViewState, card libraryCardSpec) {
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
				st.CoverSurface.Draw(painter, bounds, st.CoverWorld)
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

func renderNotesMediaTopBar(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry, activeVersion int64) {
	myui.Row().
		Label("notes-media-topbar").
		DragWindow().
		Style(
			style.Height(44),
			style.PaddingX(16),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Page),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("video", 14, p.Muted)
				myui.Text(activeEntry.Title).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(500),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
			})
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				myui.Textf(locales.NotesVD(), activeVersion).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Faint),
					style.SingleLine(true),
				)
				components.IconButton("clock", locales.NotesHistory(), false, p).OnClick(func() {
					st.loadHistoryRPC(s, activeEntry.ID)
				})
				components.IconButton("thread", locales.NotesComments(), false, p).OnClick(func() {
					st.mu.Lock()
					st.ActiveTab = notesTabMarkdown
					st.mu.Unlock()
					st.bump(s)
				})
				components.IconButton("more", locales.NotesMore(), false, p).OnClick(func() {
					st.mu.Lock()
					st.MoreMenuOpen = !st.MoreMenuOpen
					st.mu.Unlock()
					st.bump(s)
				})
			})
		})
}

func renderNotesMediaView(p components.Palette, s *shell.Shell, st *notesViewState, _ noteEntry) {
	st.mu.Lock()
	subTab := st.MediaSubTab
	if subTab == "" {
		subTab = "records"
	}
	vidPlaying := st.MediaVideoPlaying
	audPlaying := st.MediaAudioPlaying
	hideAnn := st.MediaHideAnnotations
	unresolvedOnly := st.MediaUnresolvedOnly
	boxSelect := st.MediaBoxSelectMode
	selPin := st.MediaSelectedPin
	st.mu.Unlock()

	type transcriptLine struct {
		ts      string
		speaker string
		text    string
	}
	videoLines := []transcriptLine{
		{"00:00", "沈括 · 后端架构", "网关在 1,500 QPS 压测下 P99 稳定到 6.4ms，Refresh Token 并发防重放锁已进入评审。"},
		{"00:24", "苏晴 · 招聘与入职", "秋招 9 份正式 Offer 已全部签发，下周一报到的 6 位同学将统一安排研发 Buddy 带教。"},
		{"00:58", "顾言 · 行政与薪酬", "6 台 MacBook Pro 已贴码入库，11 月差旅报销单据请提醒部门同事在 25 日 18:00 前提交。"},
	}
	audioLines := []transcriptLine{
		{"00:00", "林徽 · 前端研发", "跨自然月请假现在按先扣调休后扣年假顺序实时计算，不会再丢失草稿。"},
		{"00:22", "周密 · 质量与发版", "周五下午预发环境会再跑一轮主从切换演练，确认只读降级横幅提示准确。"},
	}

	myui.Column().
		Label("notes-media-record-view").
		Style(
			style.Grow(1),
			style.Height(style.Percent(100)),
			style.Padding(12, 24, 24, 24),
			style.Gap(14),
			style.Background(p.Page),
			style.Overflow(style.Scroll),
		).
		Children(func() {
			// Sub-tabs row: "媒体记录 3 | 文件 0" on left, "02:22" on right
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				components.SegmentedControl([]components.SegmentedOption{
					{ID: "records", TestLabel: "media-subtab-records", Label: locales.NotesMedia3()},
					{ID: "files", TestLabel: "media-subtab-files", Label: locales.NotesFiles0()},
				}, subTab, func(id string) {
					st.mu.Lock()
					st.MediaSubTab = id
					st.mu.Unlock()
					st.bump(s)
				}, p)
				myui.Text("02:22").Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(11),
					style.TextColor(p.Muted),
				)
			})

			if subTab == "files" {
				renderNotesMediaFilesTabUX(p, s, st, st.SelectedNoteID.Peek())
				return
			}

			myui.Text("后端网关压测数据复盘、控制台请假流改版与 12 月集中入职行政筹备").Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.TextColor(p.Muted),
			)

			// Card 1: Video recording + timestamped transcript rows
			myui.Column().
				Label("media-record-video-card").
				Style(
					style.Width(style.Percent(100)),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					myui.Row().Style(
						style.Width(style.Percent(100)),
						style.Padding(12, 14, 12, 14),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).Children(func() {
						myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							myui.Box().Style(
								style.Width(28), style.Height(28), style.Radius(components.DefaultRadii.MD),
								style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
								style.Align(style.Center), style.Justify(style.Center),
							).Children(func() {
								components.Icon("video", 13.5, p.Accent)
							})
							myui.Column().Style(style.Gap(2)).Children(func() {
								myui.Text("Q4 第八周研发与人事联合例会").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
								myui.Text("视频 · weekly-sync.mp4").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
							})
						})
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							myui.Text("01:34").Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							playIcon := "play"
							playLbl := locales.NotesPreview()
							if vidPlaying {
								playIcon = "stop"
								playLbl = locales.NotesPause2()
							}
							components.ActionButtonWithIcon(playIcon, playLbl, components.ButtonSecondary, p).Label("media-video-play").OnClick(func() {
								st.mu.Lock()
								st.MediaVideoPlaying = !st.MediaVideoPlaying
								st.mu.Unlock()
								st.bump(s)
							})
						})
					})
					myui.Column().Style(style.Padding(12, 14, 12, 14), style.Gap(9), style.Background(p.Page)).Children(func() {
						for _, ln := range videoLines {
							myui.Row().Style(style.Gap(12), style.Align(style.Start)).Children(func() {
								myui.Text(ln.ts).Style(style.Width(42), style.NoShrink(true), style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
								myui.Text(ln.speaker).Style(style.NoShrink(true), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Accent))
								myui.Text(ln.text).Style(style.Grow(1), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.LineHeight(1.45), style.TextColor(p.Ink))
							})
						}
					})
				})

			// Card 2: Audio clip + timestamped transcript rows
			myui.Column().
				Label("media-record-audio-card").
				Style(
					style.Width(style.Percent(100)),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					myui.Row().Style(
						style.Width(style.Percent(100)),
						style.Padding(12, 14, 12, 14),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).Children(func() {
						myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							myui.Box().Style(
								style.Width(28), style.Height(28), style.Radius(components.DefaultRadii.MD),
								style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
								style.Align(style.Center), style.Justify(style.Center),
							).Children(func() {
								components.Icon("call", 13.5, p.Accent)
							})
							myui.Column().Style(style.Gap(2)).Children(func() {
								myui.Text("控制台审批体验走查语音片段").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
								myui.Text("音频 · console-review.m4a").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
							})
						})
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							myui.Text("00:48").Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							playIcon := "play"
							playLbl := locales.NotesPlay()
							if audPlaying {
								playIcon = "stop"
								playLbl = locales.NotesPause()
							}
							components.ActionButtonWithIcon(playIcon, playLbl, components.ButtonSecondary, p).Label("media-audio-play").OnClick(func() {
								st.mu.Lock()
								st.MediaAudioPlaying = !st.MediaAudioPlaying
								playingNow := st.MediaAudioPlaying
								st.mu.Unlock()
								if s != nil && s.Toasts != nil && playingNow {
									s.Toasts.Push(time.Now(), locales.NotesAudioPreview(), "console-review.m4a (00:48)", components.TagToneInfo, 2*time.Second)
								}
								st.bump(s)
							})
						})
					})
					myui.Column().Style(style.Padding(12, 14, 12, 14), style.Gap(9), style.Background(p.Page)).Children(func() {
						for _, ln := range audioLines {
							myui.Row().Style(style.Gap(12), style.Align(style.Start)).Children(func() {
								myui.Text(ln.ts).Style(style.Width(42), style.NoShrink(true), style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
								myui.Text(ln.speaker).Style(style.NoShrink(true), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Accent))
								myui.Text(ln.text).Style(style.Grow(1), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.LineHeight(1.45), style.TextColor(p.Ink))
							})
						}
					})
				})

			// Card 3: Annotated image card with interactive numbered pins (1, 2) & toolbar toggles
			myui.Column().
				Label("media-record-image-card").
				Style(
					style.Width(style.Percent(100)),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					myui.Column().Style(style.Padding(12, 14, 10, 14), style.Gap(8)).Children(func() {
						myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							myui.Box().Style(
								style.Width(28), style.Height(28), style.Radius(components.DefaultRadii.MD),
								style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
								style.Align(style.Center), style.Justify(style.Center),
							).Children(func() {
								components.Icon("media", 13.5, p.Accent)
							})
							myui.Column().Style(style.Gap(2)).Children(func() {
								myui.Text("控制台审批台走查采样截图").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
								myui.Text("图片").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
							})
						})
						myui.Text("归一化坐标批注层 (与控制台整改清单实时双向关联)").Style(
							style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))

						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
							myui.Text("未解决 1/2").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
							myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								hideLbl := locales.NotesHidePins()
								if hideAnn {
									hideLbl = locales.NotesShowPins()
								}
								components.ActionButton(hideLbl, components.ButtonGhost, p).Label("media-ann-hide").OnClick(func() {
									st.mu.Lock()
									st.MediaHideAnnotations = !st.MediaHideAnnotations
									st.mu.Unlock()
									st.bump(s)
								})
								components.ActionButton(locales.NotesUnresolved(), components.ButtonGhost, p).Label("media-ann-unresolved").OnClick(func() {
									st.mu.Lock()
									st.MediaUnresolvedOnly = !st.MediaUnresolvedOnly
									st.mu.Unlock()
									st.bump(s)
								})
								boxBtnKind := components.ButtonGhost
								if boxSelect {
									boxBtnKind = components.ButtonSecondary
								}
								components.ActionButton(locales.NotesBoxAnnotate(), boxBtnKind, p).Label("media-ann-box").OnClick(func() {
									st.mu.Lock()
									st.MediaBoxSelectMode = !st.MediaBoxSelectMode
									st.mu.Unlock()
									st.bump(s)
								})
							})
						})
					})

					// Annotated wireframe image canvas matching note-media-light.png 1:1
					myui.Box().
						Label("media-annotated-canvas").
						Style(
							style.Width(style.Percent(100)),
							style.Height(248),
							style.Background(p.Page),
							style.BorderWidth(1, 0, 1, 0),
							style.BorderColor(p.Line),
						).
						Draw(func(painter *myui.Painter, bounds myui.Rect) {
							frameW := min(bounds.W*0.58, 520)
							frameH := bounds.H - 2
							fx := bounds.X + (bounds.W-frameW)*0.5
							fy := bounds.Y + 1
							painter.Fill(myui.Rect{X: fx, Y: fy, W: frameW, H: frameH}, p.Page, 2)
							sbW := frameW * 0.22
							painter.Fill(myui.Rect{X: fx + 1, Y: fy + 1, W: sbW, H: frameH - 2}, p.Side, 0)
							painter.Fill(myui.Rect{X: fx + 14, Y: fy + 16, W: sbW - 28, H: 8}, p.Accent, 2)
							for i := range 3 {
								painter.Fill(myui.Rect{X: fx + 14, Y: fy + 40 + float32(i)*18, W: sbW - 34, H: 6}, p.LineStrong, 2)
							}
							mx := fx + sbW + 18
							mw := frameW - sbW - 36
							painter.Fill(myui.Rect{X: mx, Y: fy + 12, W: 70, H: 8}, p.Ink, 2)
							painter.Fill(myui.Rect{X: mx + mw - 74, Y: fy + 10, W: 74, H: 14}, p.Accent, 3)
							cardW := (mw - 16) * 0.5
							painter.Fill(myui.Rect{X: mx, Y: fy + 40, W: cardW, H: 68}, p.Elevated, 4)
							painter.Fill(myui.Rect{X: mx + 12, Y: fy + 56, W: cardW * 0.55, H: 8}, p.Faint, 2)
							painter.Fill(myui.Rect{X: mx + 12, Y: fy + 74, W: cardW * 0.72, H: 12}, p.Ink, 2)
							painter.Fill(myui.Rect{X: mx + cardW + 16, Y: fy + 40, W: cardW, H: 68}, p.Elevated, 4)
							painter.Fill(myui.Rect{X: mx + cardW + 28, Y: fy + 56, W: cardW * 0.55, H: 8}, p.Faint, 2)
							painter.Fill(myui.Rect{X: mx + cardW + 28, Y: fy + 74, W: cardW * 0.62, H: 12}, p.Water, 2)
							painter.Fill(myui.Rect{X: mx, Y: fy + 122, W: mw, H: frameH - 134}, p.Elevated, 4)
							for i := range 3 {
								ry := fy + 140 + float32(i)*28
								painter.Fill(myui.Rect{X: mx + 14, Y: ry, W: mw * 0.36, H: 8}, p.Ink, 2)
								painter.Fill(myui.Rect{X: mx + mw*0.42, Y: ry, W: 44, H: 8}, p.WarnSoft, 2)
							}
							drawOutline := func(r myui.Rect, w float32, col style.Color) {
								painter.Fill(myui.Rect{X: r.X, Y: r.Y, W: r.W, H: w}, col, 0)
								painter.Fill(myui.Rect{X: r.X, Y: r.Y + r.H - w, W: r.W, H: w}, col, 0)
								painter.Fill(myui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, col, 0)
								painter.Fill(myui.Rect{X: r.X + r.W - w, Y: r.Y, W: w, H: r.H}, col, 0)
							}
							if !hideAnn {
								p1 := myui.Rect{X: fx + 8, Y: fy + 32, W: sbW - 14, H: 82}
								painter.Fill(p1, p.Berry.Alpha(0.10), 4)
								drawOutline(p1, 1.5, p.Berry)
								if !unresolvedOnly {
									p2 := myui.Rect{X: mx + mw - 84, Y: fy + 4, W: 90, H: 26}
									painter.Fill(p2, p.Accent.Alpha(0.10), 4)
									drawOutline(p2, 1.5, p.Accent)
								}
							}
						}).
						Children(func() {
							if !hideAnn {
								myui.Row().Style(style.Padding(10, 14, 0, 14), style.Gap(8)).Children(func() {
									p1Bg := p.Berry
									if selPin == 1 {
										p1Bg = p.Berry
									}
									myui.ButtonBase().Label("media-pin-1").Style(
										style.Width(20), style.Height(20), style.Radius(components.DefaultRadii.LG),
										style.Background(p1Bg), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer),
									).OnClick(func() {
										st.mu.Lock()
										st.MediaSelectedPin = 1
										st.mu.Unlock()
										st.bump(s)
									}).Children(func() {
										myui.Text("1").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.OnAccent))
									})
									if !unresolvedOnly {
										myui.ButtonBase().Label("media-pin-2").Style(
											style.Width(20), style.Height(20), style.Radius(components.DefaultRadii.LG),
											style.Background(p.Accent), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer),
										).OnClick(func() {
											st.mu.Lock()
											st.MediaSelectedPin = 2
											st.mu.Unlock()
											st.bump(s)
										}).Children(func() {
											myui.Text("2").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.OnAccent))
										})
									}
								})
							}
						})

					// Bottom pin summary pills matching note-media-light.png
					myui.Row().Style(style.Padding(10, 14, 10, 14), style.Gap(10), style.Align(style.Center)).Children(func() {
						components.ActionButton("1 侧栏部门切换高亮偏弱", components.ButtonGhost, p).Label("media-pin-legend-1").OnClick(func() {
							st.mu.Lock()
							st.MediaSelectedPin = 1
							st.mu.Unlock()
							st.bump(s)
						})
						if !unresolvedOnly {
							components.ActionButton("2 顶部操作按钮尺寸协调", components.ButtonGhost, p).Label("media-pin-legend-2").OnClick(func() {
								st.mu.Lock()
								st.MediaSelectedPin = 2
								st.mu.Unlock()
								st.bump(s)
							})
						}
					})
				})
		})
}

func nfTruncateRunes(s string, maxRunes int) string {
	rs := []rune(s)
	if len(rs) <= maxRunes {
		return s
	}
	if maxRunes <= 1 {
		return "…"
	}
	return string(rs[:maxRunes-1]) + "…"
}
