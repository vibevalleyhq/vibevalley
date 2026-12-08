package views

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	// Schedule background RPC load in live GUI mode so clicking Runtimes never blocks UI.
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func init() {
	RegisterRuntimesView(renderRuntimesView)
}

type runtimesViewState struct {
	loaded           bool
	loading          bool
	hasProbedModels  bool
	lastSessionsSeq  int64
	tasks            *kitcore.TaskGroup
	runtimes         []protocol.RuntimeInfo
	selectedID       string
	sidebarOpen      bool
	inspectorOpen    bool
	modelPickerOpen  bool
	syncedSelectedID string
	binPathInput     *myui.Signal[string]
	maxWorkingInput  *myui.Signal[string]
	envKeyInput      *myui.Signal[string]
	envValInput      *myui.Signal[string]
	mcpNameInput     *myui.Signal[string]
	mcpCmdInput      *myui.Signal[string]
	refreshCount     int
}

var (
	runtimesStateMu sync.Mutex
	runtimesStates  = map[*Workbench]*runtimesViewState{}
)

func getRuntimesState(w *Workbench) *runtimesViewState {
	runtimesStateMu.Lock()
	defer runtimesStateMu.Unlock()
	st, ok := runtimesStates[w]
	if !ok {
		st = &runtimesViewState{
			sidebarOpen:     true,
			binPathInput:    myui.NewSignal(""),
			maxWorkingInput: myui.NewSignal(""),
			envKeyInput:     myui.NewSignal(""),
			envValInput:     myui.NewSignal(""),
			mcpNameInput:    myui.NewSignal(""),
			mcpCmdInput:     myui.NewSignal(""),
		}
		runtimesStates[w] = st
	}
	return st
}

func renderRuntimesView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	st := getRuntimesState(w)

	ensureRuntimesLoaded(s, st, false)

	runtimesStateMu.Lock()
	list := slices.Clone(st.runtimes)
	selID := st.selectedID
	sidebarOpen := st.sidebarOpen
	inspectorOpen := st.inspectorOpen
	modelPickerOpen := st.modelPickerOpen
	if selID == "" && len(list) > 0 {
		selID = list[0].Id
		st.selectedID = selID
	}
	var selected *protocol.RuntimeInfo
	for i := range list {
		if list[i].Id == selID {
			cp := list[i]
			selected = &cp
			break
		}
	}
	if selected == nil && len(list) > 0 {
		cp := list[0]
		selected = &cp
		st.selectedID = cp.Id
	}
	runtimesStateMu.Unlock()

	myui.Row().
		Label("runtimes-view").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			if sidebarOpen {
				renderRuntimesSidebar(w, s, p, st, list, selID)
			}

			// Right pure-paper workspace panel.
			myui.Column().
				Label("runtimes-main").
				Style(style.Grow(1), style.MinWidth(0), style.Height(style.Percent(100)), style.Background(p.Page)).
				Children(func() {
					renderRuntimesDetailTopBar(s, p, st, selected, sidebarOpen, inspectorOpen)

					if selected == nil {
						myui.Box().Style(style.Grow(1), style.Padding(32)).Children(func() {
							components.EmptyCard(
								s.L("尚未发现可用环境", "No runtimes detected"),
								s.L("安装 Claude Code、Codex 或其他编码环境后点击刷新。", "Install Claude Code, Codex, or another runtime and refresh."),
								s.L("重新检测", "Recheck"),
								"",
								func() {
									ensureRuntimesLoaded(s, st, true)
									s.Bump()
								},
								p,
							)
						})
						return
					}

					myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
						components.ScrollContainer(p, func() {
							myui.Column().
								Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(24, 32, 40, 32)).
								Children(func() {
									myui.Column().
										Label("runtime-detail").
										Style(style.Width(style.Percent(100)), style.MaxWidth(780), style.Gap(24)).
										Children(func() {
											renderRuntimeHero(s, p, st, *selected)
											renderRuntimeAccountCard(s, p, *selected)
											renderRuntimeRunStatsCard(w, s, p, *selected)
											renderRuntimeSettingsCard(s, p, st, *selected, modelPickerOpen)
											renderRuntimeModelsCard(s, p, *selected)
										})
								})
						})
					})
				})

			if inspectorOpen && selected != nil {
				renderRuntimeInspector(s, p, st, *selected)
			}
		})
}

func renderRuntimesSidebar(w *Workbench, s *shell.Shell, p components.Palette, st *runtimesViewState, list []protocol.RuntimeInfo, selID string) {
	_ = w
	myui.Column().
		Label("runtimes-sidebar").
		Style(
			style.Width(256),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// 44px sidebar header matching runtimes-light.png.
			myui.Row().
				DragWindow().
				Style(
					style.Height(44),
					style.Width(style.Percent(100)),
					style.NoShrink(true),
					style.PaddingX(10),
					style.Gap(6),
					style.Align(style.Center),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					components.IconButton("sidebar", s.L("收起侧栏", "Toggle sidebar"), true, p).OnClick(func() {
						runtimesStateMu.Lock()
						st.sidebarOpen = false
						runtimesStateMu.Unlock()
						s.Bump()
					})
					myui.Text(s.L("环境", "Runtimes")).Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13.5),
						style.FontWeight(600),
						style.TextColor(p.Ink),
						style.NoWrap(true),
					)
					countPill(len(list), p)
					components.IconButton("refresh", s.L("刷新全部环境", "Refresh all runtimes"), false, p).OnClick(func() {
						ensureRuntimesLoaded(s, st, true)
						s.Bump()
					})
				})

			// Machine-grouped runtime rows.
			myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
				components.ScrollContainer(p, func() {
					myui.Column().Style(style.Width(style.Percent(100)), style.Padding(8, 8, 24, 8), style.Gap(2)).Children(func() {
						// Machine header ("● Local ... 本机")
						myui.Row().Style(
							style.Width(style.Percent(100)),
							style.Padding(6, 8, 6, 8),
							style.Gap(6),
							style.Align(style.Center),
						).Children(func() {
							components.StatusDot(6, p.Leaf)
							myui.Text("Local").Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(p.Faint),
								style.NoWrap(true),
							)
							myui.Box().Style(
								style.Radius(999),
								style.Background(p.Hover),
								style.PaddingX(6),
								style.PaddingY(1),
							).Children(func() {
								myui.Text(s.L("本机", "Local")).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(10.5),
									style.FontWeight(400),
									style.TextColor(p.Faint),
									style.NoWrap(true),
								)
							})
						})

						for _, rt := range list {
							cur := rt
							active := cur.Id == selID
							rowAttrs := []style.Attr{
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Height(40),
								style.PaddingX(10),
								style.Gap(10),
								style.Align(style.Center),
								style.Radius(components.DefaultRadii.MD),
								style.Cursor(style.CursorPointer),
							}
							fg := p.Muted
							if active {
								rowAttrs = append(rowAttrs, style.Background(p.Selected))
								fg = p.Ink
							} else {
								rowAttrs = append(rowAttrs, style.Hover(style.Background(p.Hover)))
							}

							ver := runtimeVersionString(cur)
							dotColor := runtimeStatusDotColor(cur, p)

							myui.ButtonBase().
								Label("Runtime " + cur.Preset.Label).
								Style(rowAttrs...).
								OnClick(func() {
									selectRuntimeItem(st, cur)
									s.Bump()
								}).
								Children(func() {
									if active {
										myui.Box().Style(
											style.Position(style.Absolute),
											style.Left(1),
											style.Top(11),
											style.Width(2),
											style.Height(16),
											style.Radius(2),
											style.Background(p.Accent),
										)
									}
									runtimeEmblem(cur.Id, 18, p)
									myui.Text(cur.Preset.Label).Style(
										style.Grow(1),
										style.MinWidth(0),
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.FontWeight(500),
										style.TextColor(fg),
										style.NoWrap(true),
									)
									if ver != "" {
										myui.Text(ver).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(11),
											style.FontWeight(400),
											style.TextColor(p.Faint),
											style.NoWrap(true),
										)
									}
									components.StatusDot(7, dotColor)

									if cur.Quota != nil && cur.Quota.Left != nil {
										pct := float32(cur.Quota.Left.Get())
										if pct < 0 {
											pct = 0
										}
										if pct > 100 {
											pct = 100
										}
										barCol := p.Leaf
										if pct < 15 {
											barCol = p.Berry
										} else if pct < 35 {
											barCol = p.Wheat
										}
										myui.Box().Style(
											style.Position(style.Absolute),
											style.Left(10),
											style.Right(10),
											style.Bottom(2),
											style.Height(2),
											style.Radius(1),
											style.Background(p.Hover),
											style.Overflow(style.Clip),
										).Children(func() {
											myui.Box().Style(
												style.Width(style.Percent(pct)),
												style.Height(style.Percent(100)),
												style.Background(barCol),
											)
										})
									}
								})
						}
					})
				})
			})
		})
}

func renderRuntimesDetailTopBar(s *shell.Shell, p components.Palette, st *runtimesViewState, selected *protocol.RuntimeInfo, sidebarOpen, inspectorOpen bool) {
	myui.Row().
		Label("runtimes-detail-header").
		DragWindow().
		Style(
			style.Height(44),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(16),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Page),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
				if !sidebarOpen {
					components.IconButton("sidebar", s.L("展开侧栏", "Show sidebar"), false, p).OnClick(func() {
						runtimesStateMu.Lock()
						st.sidebarOpen = true
						runtimesStateMu.Unlock()
						s.Bump()
					})
				}
				if selected != nil {
					runtimeEmblem(selected.Id, 18, p)
					myui.Text(selected.Preset.Label).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13.5),
						style.FontWeight(600),
						style.TextColor(p.Ink),
						style.NoWrap(true),
					)
					myui.Row().Style(
						style.Height(20),
						style.PaddingX(8),
						style.Gap(5),
						style.Align(style.Center),
						style.Radius(999),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).Children(func() {
						components.StatusDot(6, p.Leaf)
						myui.Text("Local").Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Muted),
							style.NoWrap(true),
						)
					})
				} else {
					myui.Text(s.L("环境", "Runtimes")).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13.5),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
				}
			})

			myui.Row().Style(style.NoShrink(true), style.Gap(4), style.Align(style.Center)).Children(func() {
				components.IconButton("refresh", s.L("重新检测环境", "Recheck runtime"), false, p).OnClick(func() {
					if selected != nil {
						refreshSingleRuntime(s, st, selected.Id)
					} else {
						ensureRuntimesLoaded(s, st, true)
					}
					s.Bump()
				})
				components.IconButton("sidebarRight", s.L("环境详情面板", "Toggle inspector"), inspectorOpen, p).OnClick(func() {
					runtimesStateMu.Lock()
					st.inspectorOpen = !st.inspectorOpen
					runtimesStateMu.Unlock()
					s.Bump()
				})
			})
		})
}

func renderRuntimeHero(s *shell.Shell, p components.Palette, st *runtimesViewState, rt protocol.RuntimeInfo) {
	badgeBg, badgeFg, dotCol, badgeText := runtimeHeroBadge(s, rt, p)

	myui.Row().
		Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Justify(style.SpaceBetween), style.Gap(16)).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Start), style.Gap(14)).Children(func() {
				myui.Box().Style(
					style.Width(42),
					style.Height(42),
					style.NoShrink(true),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(10),
					style.Background(p.Elevated),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).Children(func() {
					runtimeEmblem(rt.Id, 28, p)
				})
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						myui.Text(rt.Preset.Label).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(20),
							style.FontWeight(600),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
						myui.Row().Style(
							style.Height(20),
							style.PaddingX(8),
							style.Gap(5),
							style.Align(style.Center),
							style.Radius(999),
							style.Background(badgeBg),
						).Children(func() {
							components.StatusDot(6, dotCol)
							myui.Text(badgeText).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(badgeFg),
								style.NoWrap(true),
							)
						})
					})
					if rt.Preset.Blurb != "" {
						myui.Text(rt.Preset.Blurb).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(400),
							style.TextColor(p.Muted),
						)
					}
				})
			})

			myui.Row().Style(style.NoShrink(true), style.PaddingTop(4), style.Gap(8), style.Align(style.Center)).Children(func() {
				myui.Text(s.L("启用此环境", "Enable runtime")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(400),
					style.TextColor(p.Muted),
					style.NoWrap(true),
				)
				components.ToggleSwitch(rt.Settings.Enabled, "Toggle Runtime "+rt.Id, func() {
					next := rt.Settings
					next.Enabled = !next.Enabled
					saveRuntimeSettings(s, st, rt.Id, next)
					s.Bump()
				}, p)
			})
		})
}

func renderRuntimeAccountCard(s *shell.Shell, p components.Palette, rt protocol.RuntimeInfo) {
	renderRuntimeGroup(s.L("账户", "Account"), "", nil, p, func() {
		if rt.Usage == nil {
			myui.Box().Style(style.Padding(14, 16, 14, 16)).Children(func() {
				myui.Text(s.L("暂时无法读取账户额度，请稍后重试。", "Unable to read account usage right now. Please try again later.")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.TextColor(p.Muted),
				)
			})
			return
		}
		switch rt.Usage.Status {
		case protocol.AccountUsageStatusOk:
			if rt.Usage.Ok != nil && len(rt.Usage.Ok.Windows) > 0 {
				for i, win := range rt.Usage.Ok.Windows {
					if i > 0 {
						components.Divider(p)
					}
					used := win.UsedPercent.Get()
					left := math.Max(0, math.Min(100, 100-used))
					myui.Column().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(6)).Children(func() {
						myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween)).Children(func() {
							myui.Text(win.Label).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12.5),
								style.FontWeight(500),
								style.TextColor(p.Ink),
							)
							myui.Text(fmt.Sprintf(s.L("已用 %.0f%% · 剩余 %.0f%%", "%.0f%% used · %.0f%% left"), used, left)).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.TextColor(p.Muted),
							)
						})
						barCol := p.Leaf
						if left < 15 {
							barCol = p.Berry
						} else if left < 35 {
							barCol = p.Wheat
						}
						myui.Box().Style(style.Width(style.Percent(100)), style.Height(6), style.Radius(3), style.Background(p.Hover), style.Overflow(style.Clip)).Children(func() {
							myui.Box().Style(style.Width(style.Percent(float32(left))), style.Height(style.Percent(100)), style.Background(barCol))
						})
					})
				}
				return
			}
		case protocol.AccountUsageStatusBalance:
			if rt.Usage.Balance != nil {
				myui.Row().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
					myui.Text(rt.Usage.Balance.Provider).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
					balText := "—"
					if len(rt.Usage.Balance.Balances) > 0 {
						b := rt.Usage.Balance.Balances[0]
						balText = fmt.Sprintf("%s %.2f", b.Currency, b.Amount.Get())
					}
					components.PillBadge(balText, p)
				})
				return
			}
		case protocol.AccountUsageStatusLoginRequired:
			myui.Row().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("warn", 14, p.WarnInk)
				myui.Text(s.L("需要登录该环境账户后才能读取额度。", "Sign in to this runtime account to view quota.")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.TextColor(p.WarnInk),
				)
			})
			return
		}
		myui.Box().Style(style.Padding(14, 16, 14, 16)).Children(func() {
			myui.Text(s.L("暂时无法读取账户额度，请稍后重试。", "Unable to read account usage right now. Please try again later.")).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12.5),
				style.TextColor(p.Muted),
			)
		})
	})
}

func renderRuntimeRunStatsCard(w *Workbench, s *shell.Shell, p components.Palette, rt protocol.RuntimeInfo) {
	sessionsSlice := s.Bridge.Sessions()
	var matching []protocol.SessionView
	var totalRuns int64
	if sessionsSlice != nil {
		for _, sess := range sessionsSlice.Sessions {
			if sess.Runtime == rt.Id {
				matching = append(matching, sess)
				totalRuns += sess.Runs
			}
		}
	}

	headerAction := func() {
		myui.ButtonBase().
			Label("View All Runtime Runs").
			Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(3), style.Cursor(style.CursorPointer)).
			OnClick(func() {
				dst := getDashboardState(w)
				dashboardStateMu.Lock()
				dst.tab = "runs"
				dashboardStateMu.Unlock()
				s.Navigate("/dashboard")
			}).
			Children(func() {
				myui.Text(s.L("查看全部运行记录", "View all runs")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.FontWeight(400),
					style.TextColor(p.Muted),
					style.NoWrap(true),
				)
				components.Icon("next", 11, p.Faint)
			})
	}

	renderRuntimeGroup(s.L("近期运行统计", "Recent run stats"), "", headerAction, p, func() {
		if len(matching) == 0 {
			myui.Box().Style(style.Padding(14, 16, 14, 16)).Children(func() {
				myui.Text(s.L("该环境暂无近期运行记录。", "No recent runs on this runtime.")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.TextColor(p.Muted),
				)
			})
			return
		}
		myui.Row().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(24)).Children(func() {
			myui.Column().Style(style.Gap(2)).Children(func() {
				myui.Text(s.L("会话数", "Sessions")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
				myui.Text(fmt.Sprintf("%d", len(matching))).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(18), style.FontWeight(500), style.TextColor(p.Ink))
			})
			myui.Column().Style(style.Gap(2)).Children(func() {
				myui.Text(s.L("总运行次数", "Total runs")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
				myui.Text(fmt.Sprintf("%d", totalRuns)).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(18), style.FontWeight(500), style.TextColor(p.Ink))
			})
		})
	})
}

func renderRuntimeSettingsCard(s *shell.Shell, p components.Palette, st *runtimesViewState, rt protocol.RuntimeInfo, modelPickerOpen bool) {
	resolvedCmd := ""
	if rt.Installation.Status == protocol.InstallationStatusAvailable && rt.Installation.Available != nil {
		resolvedCmd = rt.Installation.Available.Command
	}
	binHint := s.L("留空则从系统 PATH 查找。", "Leave blank to resolve from system PATH.")
	if resolvedCmd != "" {
		binHint = fmt.Sprintf(s.L("当前：%s · 留空则从系统 PATH 查找。", "Detected: %s · Leave blank to resolve from PATH."), resolvedCmd)
	}

	var models []protocol.ModelEntry
	if rt.Models != nil {
		models = *rt.Models
	}
	selectedModelLabel := s.L("环境自己的默认", "Runtime default")
	var selectedModel *protocol.ModelEntry
	for i := range models {
		if rt.Settings.DefaultModel != "" && models[i].Id == rt.Settings.DefaultModel {
			selectedModel = &models[i]
			selectedModelLabel = models[i].Name
			if selectedModelLabel == "" {
				selectedModelLabel = models[i].Id
			}
			break
		}
		if rt.Settings.DefaultModel == "" && models[i].IsDefault {
			selectedModel = &models[i]
		}
	}

	renderRuntimeGroup(s.L("设置", "Settings"), "", nil, p, func() {
		// Row 1: 命令路径
		renderSettingLineRow(
			s.L("命令路径", "Command path"),
			binHint,
			false,
			p,
			func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					inp := components.TextField(st.binPathInput, s.L("自动查找", "Auto detect"), p)
					inp.Style(style.Width(216), style.Height(30), style.Font(components.DefaultTypography.Mono), style.FontSize(12))
					inp.OnSubmit(func() {
						next := rt.Settings
						next.BinPath = strings.TrimSpace(st.binPathInput.Get())
						saveRuntimeSettings(s, st, rt.Id, next)
						s.Bump()
					})
					if resolvedCmd != "" {
						components.IconButton("terminal", s.L("在终端打开目录", "Open terminal in folder"), false, p).OnClick(func() {
							if s.OnOpenTerminal != nil {
								s.OnOpenTerminal(filepath.Dir(resolvedCmd))
							}
						})
					}
				})
			},
		)

		// Row 2: 默认模型
		renderSettingLineRow(
			s.L("默认模型", "Default model"),
			s.L("agent 没指定模型时用它。", "Used when an agent does not specify a model."),
			false,
			p,
			func() {
				myui.Column().Style(style.Align(style.End), style.Gap(4)).Children(func() {
					myui.ButtonBase().
						Label("Default Model Selector").
						Style(
							style.Direction(style.Horizontal),
							style.Width(216),
							style.Height(30),
							style.PaddingX(10),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
							style.Radius(components.DefaultRadii.MD),
							style.Background(p.Elevated),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Hover(style.BorderColor(p.LineStrong)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							runtimesStateMu.Lock()
							st.modelPickerOpen = !st.modelPickerOpen
							runtimesStateMu.Unlock()
							s.Bump()
						}).
						Children(func() {
							myui.Text(selectedModelLabel).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12.5),
								style.FontWeight(400),
								style.TextColor(p.Ink),
								style.NoWrap(true),
							)
							components.Icon("choose", 12, p.Faint)
						})

					if modelPickerOpen && len(models) > 0 {
						components.PopoverSurface(216, p, func() {
							components.MenuRow("", s.L("环境自己的默认", "Runtime default"), "", false, p).OnClick(func() {
								next := rt.Settings
								next.DefaultModel = ""
								next.DefaultEffort = ""
								saveRuntimeSettings(s, st, rt.Id, next)
								runtimesStateMu.Lock()
								st.modelPickerOpen = false
								runtimesStateMu.Unlock()
								s.Bump()
							})
							limit := min(len(models), 8)
							for i := range limit {
								m := models[i]
								lbl := m.Id
								if m.Name != "" && m.Name != m.Id {
									lbl = m.Name
								}
								components.MenuRow("", lbl, "", false, p).OnClick(func() {
									next := rt.Settings
									next.DefaultModel = m.Id
									next.DefaultEffort = ""
									saveRuntimeSettings(s, st, rt.Id, next)
									runtimesStateMu.Lock()
									st.modelPickerOpen = false
									runtimesStateMu.Unlock()
									s.Bump()
								})
							}
						})
					}
				})
			},
		)

		// Row 3: 默认推理强度
		effortHint := s.L("这个模型没有推理强度可选。", "This model has no configurable reasoning effort.")
		hasEffort := selectedModel != nil && len(selectedModel.EffortLevels) > 0
		if hasEffort {
			effortHint = s.L("控制模型思考深度。", "Controls reasoning depth.")
		}
		renderSettingLineRow(
			s.L("默认推理强度", "Default reasoning effort"),
			effortHint,
			false,
			p,
			func() {
				if !hasEffort {
					myui.Text("—").Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12.5),
						style.TextColor(p.Faint),
					)
					return
				}
				opts := []labeledSegment{{ID: "", Display: s.L("默认", "Default"), TestLabel: "Effort Default"}}
				for _, lv := range selectedModel.EffortLevels {
					opts = append(opts, labeledSegment{ID: lv, Display: lv, TestLabel: "Effort " + lv})
				}
				segmentedTabs(opts, rt.Settings.DefaultEffort, false, func(nextEff string) {
					next := rt.Settings
					next.DefaultEffort = nextEff
					saveRuntimeSettings(s, st, rt.Id, next)
					s.Bump()
				}, p)
			},
		)

		// Row 4: 最多同时干活
		renderSettingLineRow(
			s.L("最多同时干活", "Max concurrent sessions"),
			s.L("用它的执行会话同时干活的上限，服务商限并发时有用。到了上限，新活派不出去，等有人干完。留空只受 VibeValley 整体的上限（同时 6 张工单）。", "Concurrency cap for active sessions on this runtime. Leave blank to use workspace default (6)."),
			false,
			p,
			func() {
				inp := components.TextField(st.maxWorkingInput, s.L("不另设", "No limit"), p)
				inp.Style(style.Width(148), style.Height(30), style.Font(components.DefaultTypography.Mono), style.FontSize(12))
				inp.OnSubmit(func() {
					next := rt.Settings
					trimmed := strings.TrimSpace(st.maxWorkingInput.Get())
					if n, err := strconv.ParseInt(trimmed, 10, 64); err == nil && n > 0 {
						next.MaxWorking = &n
					} else {
						next.MaxWorking = nil
					}
					saveRuntimeSettings(s, st, rt.Id, next)
					s.Bump()
				})
			},
		)

		// Row 5: 环境变量 (full-width stacked editor matching runtimes-light.png)
		myui.Column().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 14, 16), style.Gap(10)).Children(func() {
			myui.Column().Style(style.Gap(2)).Children(func() {
				myui.Text(s.L("环境变量", "Environment variables")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(500),
					style.TextColor(p.Ink),
				)
				myui.Text(s.L("叠加到这个环境上的每个执行会话；agent 自己的环境变量优先。", "Applied to every session using this runtime; agent-level variables take precedence.")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(400),
					style.TextColor(p.Muted),
				)
			})

			// Existing env entries
			if len(rt.Settings.Env) > 0 {
				keys := make([]string, 0, len(rt.Settings.Env))
				for k := range rt.Settings.Env {
					keys = append(keys, k)
				}
				slices.Sort(keys)
				myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
					for _, k := range keys {
						envKey := k
						envVal := rt.Settings.Env[k]
						myui.Row().Style(
							style.Height(24),
							style.PaddingX(8),
							style.Gap(6),
							style.Align(style.Center),
							style.Radius(components.DefaultRadii.SM),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).Children(func() {
							myui.Text(envKey+"="+envVal).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11.5),
								style.TextColor(p.Ink),
								style.NoWrap(true),
							)
							myui.ButtonBase().Label("Remove Env " + envKey).Style(style.Cursor(style.CursorPointer)).OnClick(func() {
								next := rt.Settings
								nextEnv := map[string]string{}
								maps.Copy(nextEnv, rt.Settings.Env)
								delete(nextEnv, envKey)
								next.Env = nextEnv
								saveRuntimeSettings(s, st, rt.Id, next)
								s.Bump()
							}).Children(func() {
								components.Icon("close", 10, p.Faint)
							})
						})
					}
				})
			}

			// Key + Value + Add button row
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
				kInp := components.TextField(st.envKeyInput, s.L("变量名", "Name"), p)
				kInp.Style(style.Width(168), style.Height(30), style.Font(components.DefaultTypography.Mono), style.FontSize(12))
				vInp := components.TextField(st.envValInput, s.L("值", "Value"), p)
				vInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30), style.Font(components.DefaultTypography.Mono), style.FontSize(12))

				myui.ButtonBase().
					Label("Add Env Var").
					Style(
						style.Height(30),
						style.PaddingX(12),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						k := strings.TrimSpace(st.envKeyInput.Get())
						if k == "" {
							return
						}
						v := strings.TrimSpace(st.envValInput.Get())
						next := rt.Settings
						nextEnv := map[string]string{}
						maps.Copy(nextEnv, rt.Settings.Env)
						nextEnv[k] = v
						next.Env = nextEnv
						saveRuntimeSettings(s, st, rt.Id, next)
						st.envKeyInput.Set("")
						st.envValInput.Set("")
						s.Bump()
					}).
					Children(func() {
						myui.Text(s.L("添加", "Add")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(400),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
					})
			})
		})
	})
}

func renderRuntimeModelsCard(s *shell.Shell, p components.Palette, rt protocol.RuntimeInfo) {
	var models []protocol.ModelEntry
	if rt.Models != nil {
		models = *rt.Models
	}
	note := ""
	if len(models) > 0 {
		note = fmt.Sprintf(s.L("%d 个", "%d models"), len(models))
	}
	hasEffort := false
	for _, m := range models {
		if len(m.EffortLevels) > 0 {
			hasEffort = true
			break
		}
	}

	renderRuntimeGroup(s.L("模型", "Models"), note, nil, p, func() {
		if len(models) == 0 {
			myui.Box().Style(style.Padding(14, 16, 14, 16)).Children(func() {
				myui.Text(s.L("该环境未报告可用模型列表。", "No models reported for this runtime.")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.TextColor(p.Muted),
				)
			})
			return
		}
		myui.Row().Style(
			style.Width(style.Percent(100)),
			style.Padding(8, 16, 8, 16),
			style.Justify(style.SpaceBetween),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).Children(func() {
			myui.Text(s.L("模型", "Model")).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(500),
				style.TextColor(p.Faint),
			)
			if hasEffort {
				myui.Text(s.L("推理强度", "Effort")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.FontWeight(500),
					style.TextColor(p.Faint),
				)
			}
		})

		for i, m := range models {
			if i > 0 {
				components.Divider(p)
			}
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.MinHeight(42),
				style.Padding(10, 16, 10, 16),
				style.Gap(12),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
			).Children(func() {
				myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(8)).Children(func() {
					myui.Text(m.Id).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(12.5),
						style.FontWeight(400),
						style.TextColor(p.Ink),
						style.NoWrap(true),
					)
					if m.IsDefault {
						myui.Box().Style(
							style.Radius(999),
							style.Background(p.OkSoft),
							style.PaddingX(7),
							style.PaddingY(1),
						).Children(func() {
							myui.Text(s.L("默认", "Default")).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(10.5),
								style.FontWeight(500),
								style.TextColor(p.OkInk),
								style.NoWrap(true),
							)
						})
					}
				})
				if hasEffort {
					effText := "—"
					if len(m.EffortLevels) > 0 {
						effText = strings.Join(m.EffortLevels, " · ")
					}
					myui.Text(effText).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11.5),
						style.TextColor(p.Muted),
						style.NoWrap(true),
					)
				}
			})
		}
	})
}

func renderRuntimeInspector(s *shell.Shell, p components.Palette, st *runtimesViewState, rt protocol.RuntimeInfo) {
	myui.Column().
		Label("runtimes-inspector").
		Style(
			style.Width(288),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(
				style.Height(44),
				style.PaddingX(14),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
			).Children(func() {
				myui.Text(s.L("环境能力与机器信息", "Runtime inspector")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(p.Ink),
				)
				components.IconButton("close", s.L("关闭详情", "Close inspector"), false, p).OnClick(func() {
					runtimesStateMu.Lock()
					st.inspectorOpen = false
					runtimesStateMu.Unlock()
					s.Bump()
				})
			})
			myui.Column().Style(style.Padding(14), style.Gap(12)).Children(func() {
				renderRuntimeGroup(s.L("执行能力", "Capabilities"), "", nil, p, func() {
					myui.Column().Style(style.Padding(12), style.Gap(8)).Children(func() {
						steerText := s.L("支持中途纠偏（Steer）", "Supports live steering")
						if !rt.Support.Steer {
							steerText = s.L("不支持中途纠偏", "No live steering")
						}
						myui.Text(steerText).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
						procText := s.L("独立子进程运行", "Runs in dedicated subprocess")
						if rt.Support.InProcess {
							procText = s.L("内置于服务进程运行", "Runs in-process inside server")
						}
						myui.Text(procText).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
						if len(rt.Support.Capabilities) > 0 {
							myui.Row().Style(style.Wrap(true), style.Gap(4)).Children(func() {
								for _, capID := range rt.Support.Capabilities {
									components.PillBadge(string(capID), p)
								}
							})
						}
					})
				})

				if host, ok := mcpHostForRuntime(rt.Id); ok {
					var servers []protocol.InventoryEntry
					if rt.McpServers != nil {
						servers = *rt.McpServers
					}
					renderRuntimeGroup("MCP", fmt.Sprintf("%d", len(servers)), nil, p, func() {
						if len(servers) == 0 {
							myui.Box().Style(style.Padding(12)).Children(func() {
								myui.Text(s.L("暂无已配置的 MCP 服务器。", "No MCP servers configured.")).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.TextColor(p.Muted),
								)
							})
						}
						for i, srv := range servers {
							curSrv := srv
							if i > 0 {
								components.Divider(p)
							}
							myui.Row().Style(style.Width(style.Percent(100)), style.Padding(10, 12, 10, 12), style.Gap(8), style.Align(style.Center)).Children(func() {
								myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
									myui.Text(curSrv.Name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink), style.NoWrap(true))
									if curSrv.Description != "" {
										myui.Text(curSrv.Description).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted), style.NoWrap(true))
									}
								})
								components.ToggleSwitch(curSrv.Enabled, "Toggle MCP "+curSrv.Name, func() {
									toggleRuntimeMcpServer(s, st, rt.Id, host, curSrv.Name, !curSrv.Enabled)
									s.Bump()
								}, p)
								components.IconButton("delete", "Remove MCP "+curSrv.Name, false, p).OnClick(func() {
									removeRuntimeMcpServer(s, st, rt.Id, host, curSrv.Name)
									s.Bump()
								})
							})
						}
						// Inline Add / Save MCP Server form wired to runtime.mcpServer.save.
						components.Divider(p)
						myui.Column().Style(style.Width(style.Percent(100)), style.Padding(10, 12, 12, 12), style.Gap(6)).Children(func() {
							nInp := components.TextField(st.mcpNameInput, s.L("MCP 名称（如 github）", "MCP server name"), p)
							nInp.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
							cInp := components.TextField(st.mcpCmdInput, s.L("命令或 URL（如 npx ...）", "Command or URL"), p)
							cInp.Style(style.Width(style.Percent(100)), style.Height(28), style.Font(components.DefaultTypography.Mono), style.FontSize(11.5))
							components.ActionButton(s.L("保存 MCP 服务器", "Save MCP Server"), components.ButtonSecondary, p).OnClick(func() {
								name := strings.TrimSpace(st.mcpNameInput.Get())
								cmdOrURL := strings.TrimSpace(st.mcpCmdInput.Get())
								if name == "" || cmdOrURL == "" {
									return
								}
								saveRuntimeMcpServer(s, st, rt.Id, host, name, cmdOrURL)
								st.mcpNameInput.Set("")
								st.mcpCmdInput.Set("")
								s.Bump()
							})
						})
					})
				}
			})
		})
}

func mcpHostForRuntime(id string) (protocol.McpHostId, bool) {
	switch id {
	case "claude":
		return protocol.McpHostIdClaude, true
	case "codex":
		return protocol.McpHostIdCodex, true
	case "antigravity":
		return protocol.McpHostIdAntigravity, true
	case "cursor":
		return protocol.McpHostIdCursor, true
	default:
		return "", false
	}
}

func saveRuntimeMcpServer(s *shell.Shell, st *runtimesViewState, runtimeID string, host protocol.McpHostId, name, cmdOrURL string) {
	req := protocol.McpServerSaveInput{
		Host:      host,
		Name:      name,
		Transport: protocol.McpServerTransportKindStdio,
		Args:      []string{},
		Env:       map[string]string{},
		Headers:   map[string]string{},
		Enabled:   true,
	}
	if strings.HasPrefix(cmdOrURL, "http://") || strings.HasPrefix(cmdOrURL, "https://") {
		req.Transport = protocol.McpServerTransportKindStreamableHttp
		req.Url = &cmdOrURL
	} else {
		fields := strings.Fields(cmdOrURL)
		if len(fields) > 0 {
			cmd := fields[0]
			req.Command = &cmd
			if len(fields) > 1 {
				req.Args = fields[1:]
			}
		}
	}
	if s.Bridge != nil {
		_, _ = s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpServerSave.Op(), req)
	}
	runtimesStateMu.Lock()
	for i := range st.runtimes {
		if st.runtimes[i].Id == runtimeID {
			var list []protocol.InventoryEntry
			if st.runtimes[i].McpServers != nil {
				list = slices.Clone(*st.runtimes[i].McpServers)
			}
			replaced := false
			for j := range list {
				if list[j].Name == name {
					list[j].Description = cmdOrURL
					list[j].Enabled = true
					replaced = true
					break
				}
			}
			if !replaced {
				list = append(list, protocol.InventoryEntry{Name: name, Description: cmdOrURL, Enabled: true})
			}
			st.runtimes[i].McpServers = &list
			break
		}
	}
	runtimesStateMu.Unlock()
}

func toggleRuntimeMcpServer(s *shell.Shell, st *runtimesViewState, runtimeID string, host protocol.McpHostId, name string, enabled bool) {
	if s.Bridge != nil {
		_, _ = s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpServerToggle.Op(), protocol.McpServerToggleInput{
			Host:    host,
			Name:    name,
			Enabled: enabled,
		})
	}
	runtimesStateMu.Lock()
	for i := range st.runtimes {
		if st.runtimes[i].Id == runtimeID && st.runtimes[i].McpServers != nil {
			list := slices.Clone(*st.runtimes[i].McpServers)
			for j := range list {
				if list[j].Name == name {
					list[j].Enabled = enabled
				}
			}
			st.runtimes[i].McpServers = &list
			break
		}
	}
	runtimesStateMu.Unlock()
}

func removeRuntimeMcpServer(s *shell.Shell, st *runtimesViewState, runtimeID string, host protocol.McpHostId, name string) {
	if s.Bridge != nil {
		_, _ = s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpServerRemove.Op(), protocol.McpServerRemoveInput{
			Host: host,
			Name: name,
		})
	}
	runtimesStateMu.Lock()
	for i := range st.runtimes {
		if st.runtimes[i].Id == runtimeID && st.runtimes[i].McpServers != nil {
			src := *st.runtimes[i].McpServers
			out := make([]protocol.InventoryEntry, 0, len(src))
			for _, item := range src {
				if item.Name != name {
					out = append(out, item)
				}
			}
			st.runtimes[i].McpServers = &out
			break
		}
	}
	runtimesStateMu.Unlock()
}

func renderRuntimeGroup(title, note string, action func(), p components.Palette, body func()) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.PaddingX(2), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(p.Muted),
			)
			if action != nil {
				action()
			} else if note != "" {
				myui.Text(note).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.FontWeight(400),
					style.TextColor(p.Muted),
				)
			}
		})
		myui.Column().Style(
			style.Width(style.Percent(100)),
			style.Radius(12),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).Children(body)
	})
}

func renderSettingLineRow(title, hint string, last bool, p components.Palette, control func()) {
	attrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.MinHeight(54),
		style.Padding(12, 16, 12, 16),
		style.Gap(16),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
	}
	if !last {
		attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
	}
	myui.Row().Style(attrs...).Children(func() {
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(500),
				style.TextColor(p.Ink),
			)
			if hint != "" {
				myui.Text(hint).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(400),
					style.TextColor(p.Muted),
				)
			}
		})
		myui.Box().Style(style.NoShrink(true)).Children(control)
	})
}

// runtimeEmblem draws crisp geometric brand marks matching apps/mac/ui/design/domain/RuntimeIcon.tsx
// and /tmp/vv-vdp-baseline/runtimes-light.png (Claude coral starburst, Codex swirl, opencode terminal box,
// Vivian olive mark, Grok slash ring, Kimi K badge, Antigravity prism).
func runtimeEmblem(runtimeID string, size float32, p components.Palette) myui.Element {
	id := strings.ToLower(strings.TrimSpace(runtimeID))
	return myui.Box().Style(
		style.Width(size),
		style.Height(size),
		style.NoShrink(true),
	).Draw(func(pt *myui.Painter, r myui.Rect) {
		cx := r.X + r.W*0.5
		cy := r.Y + r.H*0.5
		rad := min(r.W, r.H) * 0.42
		tileRad := min(r.W, r.H) * 0.22
		pt.Fill(r, p.Side, tileRad)
		pt.Border(r, p.Line, 0.9, tileRad)

		switch {
		case strings.Contains(id, "claude"):
			coral := style.RGB(0xd9, 0x77, 0x4f)
			for i := range 8 {
				ang := float64(i) * math.Pi / 4.0
				var ray myui.Path
				ray.MoveTo(cx, cy)
				ray.LineTo(cx+rad*float32(math.Cos(ang)), cy+rad*float32(math.Sin(ang)))
				pt.StrokePath(&ray, max(1.3, size*0.09), coral)
			}
		case strings.Contains(id, "codex"):
			blue := style.RGB(0x5b, 0x7c, 0xf2)
			var ring myui.Path
			ring.Circle(cx, cy, rad*0.78)
			pt.StrokePath(&ring, max(1.6, size*0.11), blue)
			var dot myui.Path
			dot.Circle(cx, cy, rad*0.30)
			pt.FillPath(&dot, blue.Alpha(0.7))
		case strings.Contains(id, "opencode"):
			u := rad * 0.68
			pt.Border(myui.Rect{X: cx - u, Y: cy - u, W: u * 2, H: u * 2}, p.Ink, max(1.5, size*0.1), 2)
			pt.Fill(myui.Rect{X: cx - u*0.45, Y: cy - u*0.45, W: u * 0.9, H: u * 0.9}, p.Muted.Alpha(0.35), 1)
		case strings.Contains(id, "vivian"):
			olive := style.RGB(0x55, 0x78, 0x34)
			var disc myui.Path
			disc.Circle(cx, cy, rad*0.82)
			pt.FillPath(&disc, olive.Alpha(0.22))
			var vPath myui.Path
			vPath.MoveTo(cx-rad*0.48, cy-rad*0.35)
			vPath.LineTo(cx, cy+rad*0.45)
			vPath.LineTo(cx+rad*0.48, cy-rad*0.35)
			pt.StrokePath(&vPath, max(1.6, size*0.11), olive)
		case strings.Contains(id, "grok"):
			var ring myui.Path
			ring.Circle(cx, cy, rad*0.72)
			pt.StrokePath(&ring, max(1.4, size*0.1), p.Ink)
			var slash myui.Path
			slash.MoveTo(cx-rad*0.65, cy+rad*0.65)
			slash.LineTo(cx+rad*0.65, cy-rad*0.65)
			pt.StrokePath(&slash, max(1.5, size*0.1), p.Ink)
		case strings.Contains(id, "kimi"):
			var kPath myui.Path
			kPath.MoveTo(cx-rad*0.4, cy-rad*0.55)
			kPath.LineTo(cx-rad*0.4, cy+rad*0.55)
			kPath.MoveTo(cx+rad*0.42, cy-rad*0.52)
			kPath.LineTo(cx-rad*0.32, cy)
			kPath.LineTo(cx+rad*0.45, cy+rad*0.52)
			pt.StrokePath(&kPath, max(1.6, size*0.11), p.Ink)
		case strings.Contains(id, "antigravity"):
			var aPath myui.Path
			aPath.MoveTo(cx-rad*0.52, cy+rad*0.52)
			aPath.LineTo(cx, cy-rad*0.58)
			aPath.LineTo(cx+rad*0.52, cy+rad*0.52)
			pt.StrokePath(&aPath, max(1.7, size*0.11), style.RGB(0x42, 0x85, 0xf4))
		default:
			components.DrawIcon(pt, "runtimes", myui.Rect{X: cx - rad, Y: cy - rad, W: rad * 2, H: rad * 2}, p.Muted)
		}
	})
}

func syncRuntimeEditorSignalsLocked(st *runtimesViewState, rt protocol.RuntimeInfo) {
	st.syncedSelectedID = rt.Id
	st.binPathInput.Set(rt.Settings.BinPath)
	if rt.Settings.MaxWorking != nil && *rt.Settings.MaxWorking > 0 {
		st.maxWorkingInput.Set(strconv.FormatInt(*rt.Settings.MaxWorking, 10))
	} else {
		st.maxWorkingInput.Set("")
	}
	st.modelPickerOpen = false
}

func selectRuntimeItem(st *runtimesViewState, rt protocol.RuntimeInfo) {
	runtimesStateMu.Lock()
	st.selectedID = rt.Id
	syncRuntimeEditorSignalsLocked(st, rt)
	runtimesStateMu.Unlock()
}

func ensureRuntimesLoaded(s *shell.Shell, st *runtimesViewState, force bool) {
	var sessSeq int64
	if s != nil && s.Bridge != nil {
		sessSeq = s.Bridge.Sessions().Seq
	}
	runtimesStateMu.Lock()
	shouldRefreshForProbe := platform.IsAppRunning() && st.loaded && !st.hasProbedModels && sessSeq != st.lastSessionsSeq
	if (st.loaded && !force && !shouldRefreshForProbe) || st.loading {
		runtimesStateMu.Unlock()
		return
	}
	st.lastSessionsSeq = sessSeq
	if !platform.IsAppRunning() {
		runtimesStateMu.Unlock()
		fetchRuntimesSync(s, st, force)
		return
	}
	if len(st.runtimes) == 0 {
		st.runtimes = defaultLocalRuntimes()
		if st.selectedID == "" && len(st.runtimes) > 0 {
			st.selectedID = st.runtimes[0].Id
		}
	}
	st.loading = true
	if st.tasks == nil {
		st.tasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := st.tasks
	runtimesStateMu.Unlock()

	tg.Go("runtimes-load", func(_ context.Context) {
		defer func() {
			runtimesStateMu.Lock()
			st.loading = false
			runtimesStateMu.Unlock()
		}()
		fetchRuntimesSync(s, st, force)
		if s != nil {
			s.WakeFromBackground()
		}
	})
}

func fetchRuntimesSync(s *shell.Shell, st *runtimesViewState, force bool) {
	var loaded []protocol.RuntimeInfo
	if s != nil && s.Bridge != nil {
		if reply, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeList.Op(), nil); err == nil && len(reply.Payload) > 0 {
			_ = json.Unmarshal(reply.Payload, &loaded)
		}
	}
	if len(loaded) == 0 {
		loaded = defaultLocalRuntimes()
	}

	runtimesStateMu.Lock()
	st.runtimes = loaded
	st.loaded = true
	st.hasProbedModels = RuntimesHaveLiveModels(loaded)
	if force {
		st.refreshCount++
	}
	var toSync *protocol.RuntimeInfo
	if len(loaded) > 0 {
		selID := st.selectedID
		if selID == "" {
			selID = loaded[0].Id
			st.selectedID = selID
		}
		for i := range loaded {
			if loaded[i].Id == selID {
				cp := loaded[i]
				toSync = &cp
				break
			}
		}
		if toSync == nil {
			cp := loaded[0]
			toSync = &cp
			st.selectedID = cp.Id
		}
	}
	runtimesStateMu.Unlock()

	if toSync != nil {
		rt := *toSync
		if platform.IsAppRunning() {
			if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
				s.Host.Update(func() {
					runtimesStateMu.Lock()
					if st.syncedSelectedID != rt.Id {
						syncRuntimeEditorSignalsLocked(st, rt)
					}
					runtimesStateMu.Unlock()
				})
			}
		} else {
			runtimesStateMu.Lock()
			if st.syncedSelectedID != rt.Id {
				syncRuntimeEditorSignalsLocked(st, rt)
			}
			runtimesStateMu.Unlock()
		}
	}
}

func refreshSingleRuntime(s *shell.Shell, st *runtimesViewState, id string) {
	if s.Bridge != nil {
		if reply, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeRefresh.Op(), protocol.RuntimeRefreshInput{Id: id}); err == nil && len(reply.Payload) > 0 {
			var updated protocol.RuntimeInfo
			if json.Unmarshal(reply.Payload, &updated) == nil && updated.Id != "" {
				runtimesStateMu.Lock()
				for i := range st.runtimes {
					if st.runtimes[i].Id == updated.Id {
						st.runtimes[i] = updated
						break
					}
				}
				st.refreshCount++
				runtimesStateMu.Unlock()
				return
			}
		}
	}
	ensureRuntimesLoaded(s, st, true)
}

func saveRuntimeSettings(s *shell.Shell, st *runtimesViewState, id string, next protocol.RuntimeSettings) {
	if next.Env == nil {
		next.Env = map[string]string{}
	}
	var updated *protocol.RuntimeInfo
	if s.Bridge != nil {
		req := protocol.RuntimeSettingUpdateInput{
			Id:            id,
			Enabled:       next.Enabled,
			BinPath:       next.BinPath,
			DefaultModel:  next.DefaultModel,
			DefaultEffort: next.DefaultEffort,
			Env:           next.Env,
			DailyBudget:   next.DailyBudget,
			MaxWorking:    next.MaxWorking,
		}
		if reply, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeSettingUpdate.Op(), req); err == nil && len(reply.Payload) > 0 {
			var got protocol.RuntimeInfo
			if json.Unmarshal(reply.Payload, &got) == nil && got.Id != "" {
				updated = &got
			}
		}
	}
	runtimesStateMu.Lock()
	for i := range st.runtimes {
		if st.runtimes[i].Id == id {
			if updated != nil {
				st.runtimes[i] = *updated
			} else {
				st.runtimes[i].Settings = next
			}
			break
		}
	}
	runtimesStateMu.Unlock()
}

func runtimeVersionString(rt protocol.RuntimeInfo) string {
	if rt.Installation.Status == protocol.InstallationStatusAvailable && rt.Installation.Available != nil && rt.Installation.Available.Version != nil {
		return strings.TrimSpace(*rt.Installation.Available.Version)
	}
	return ""
}

func runtimeStatusDotColor(rt protocol.RuntimeInfo, p components.Palette) style.Color {
	switch rt.Installation.Status {
	case protocol.InstallationStatusAvailable:
		if rt.Settings.Enabled {
			return p.Leaf
		}
		return p.Faint
	case protocol.InstallationStatusUnsupported:
		if rt.Installation.Unsupported != nil && rt.Installation.Unsupported.SignInCommand != nil {
			return p.Wheat
		}
		return p.Berry
	case protocol.InstallationStatusChecking:
		return p.Water
	default:
		return p.Berry
	}
}

func runtimeHeroBadge(s *shell.Shell, rt protocol.RuntimeInfo, p components.Palette) (bg, fg, dot style.Color, label string) {
	switch rt.Installation.Status {
	case protocol.InstallationStatusAvailable:
		if rt.Settings.Enabled {
			return p.OkSoft, p.OkInk, p.Leaf, s.L("已就绪", "Ready")
		}
		return p.Hover, p.Muted, p.Faint, s.L("已停用", "Disabled")
	case protocol.InstallationStatusUnsupported:
		return p.WarnSoft, p.WarnInk, p.Wheat, s.L("需登录", "Sign in required")
	case protocol.InstallationStatusChecking:
		return p.Hover, p.Muted, p.Water, s.L("检测中", "Checking")
	default:
		return p.BadSoft, p.Berry, p.Berry, s.L("未安装", "Not found")
	}
}

func defaultLocalRuntimes() []protocol.RuntimeInfo {
	claudeModels := []protocol.ModelEntry{
		{Id: "default", Name: "default"},
		{Id: "opus", Name: "claude-opus-4-6"},
		{Id: "sonnet", Name: "claude-sonnet-4-6"},
		{Id: "haiku", Name: "claude-haiku-4-5"},
		{Id: "claude-opus-4-6", Name: "Claude Opus 4.6"},
		{Id: "claude-sonnet-4-6", Name: "Claude Sonnet 4.6"},
		{Id: "claude-sonnet-4-5", Name: "Claude Sonnet 4.5"},
		{Id: "claude-haiku-4-5", Name: "Claude Haiku 4.5"},
		{Id: "claude-3-7-sonnet", Name: "Claude 3.7 Sonnet"},
		{Id: "claude-3-5-sonnet", Name: "Claude 3.5 Sonnet"},
		{Id: "claude-3-5-haiku", Name: "Claude 3.5 Haiku"},
		{Id: "claude-opus-4-1", Name: "Claude Opus 4.1"},
		{Id: "claude-sonnet-4-0", Name: "Claude Sonnet 4.0"},
		{Id: "claude-opus-4-0", Name: "Claude Opus 4.0"},
	}
	codexModels := []protocol.ModelEntry{
		{Id: "gpt-5.4", Name: "GPT-5.4", EffortLevels: []string{"low", "medium", "high", "xhigh"}, IsDefault: true},
		{Id: "gpt-5.3-codex", Name: "GPT-5.3 Codex", EffortLevels: []string{"low", "medium", "high"}},
	}
	openModels := []protocol.ModelEntry{{Id: "opencode/default", Name: "opencode default", IsDefault: true}}
	vivianModels := []protocol.ModelEntry{{Id: "deepseek-reasoner", Name: "DeepSeek Reasoner", IsDefault: true}}
	grokModels := []protocol.ModelEntry{{Id: "grok-3", Name: "Grok 3", IsDefault: true}}
	kimiModels := []protocol.ModelEntry{{Id: "kimi-k2", Name: "Kimi K2", IsDefault: true}}
	agyModels := []protocol.ModelEntry{{Id: "gemini-2.5-pro", Name: "Gemini 2.5 Pro", IsDefault: true}}

	codexLeft := protocol.JsNumber(92)
	return []protocol.RuntimeInfo{
		{
			Id:     "claude",
			Preset: protocol.RuntimePreset{Id: "claude", Label: "Claude Code", Blurb: "Anthropic 的命令行编码 agent。"},
			Support: protocol.RuntimeSupport{
				Steer:        true,
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels, protocol.RuntimeCapabilityAccountUsage, protocol.RuntimeCapabilitySkills, protocol.RuntimeCapabilityMcpServers},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaExecutable,
				Command: "/Users/lucasay/.bun/bin/claude",
				Version: new("2.1.322"),
			}),
			Models:   &claudeModels,
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
		{
			Id:     "codex",
			Preset: protocol.RuntimePreset{Id: "codex", Label: "Codex", Blurb: "OpenAI 的编码 agent，走 app-server。"},
			Support: protocol.RuntimeSupport{
				Steer:        true,
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels, protocol.RuntimeCapabilityAccountUsage, protocol.RuntimeCapabilityMcpServers},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaExecutable,
				Command: "/usr/local/bin/codex",
				Version: new("0.172.0"),
			}),
			Models:   &codexModels,
			Quota:    &protocol.RuntimeQuota{Left: &codexLeft, Text: "92%"},
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
		{
			Id:     "opencode",
			Preset: protocol.RuntimePreset{Id: "opencode", Label: "opencode", Blurb: "开源的终端编码 agent，走 ACP。"},
			Support: protocol.RuntimeSupport{
				Steer:        true,
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels, protocol.RuntimeCapabilityTools},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaExecutable,
				Command: "/usr/local/bin/opencode",
				Version: new("1.19.5"),
			}),
			Models:   &openModels,
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
		{
			Id:     "vivian",
			Preset: protocol.RuntimePreset{Id: "vivian", Label: "Vivian", Blurb: "Vivian 是 VibeValley 内置的自研编码队友（DeepSeek），跑在 server 进程里。"},
			Support: protocol.RuntimeSupport{
				Steer:        true,
				InProcess:    true,
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels, protocol.RuntimeCapabilitySkills, protocol.RuntimeCapabilityTools},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaBundled,
				Command: "in-process",
				Version: new("0.1.0"),
			}),
			Models:   &vivianModels,
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
		{
			Id:     "grok",
			Preset: protocol.RuntimePreset{Id: "grok", Label: "Grok", Blurb: "xAI 的 grok CLI，走 ACP。"},
			Support: protocol.RuntimeSupport{
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaExecutable,
				Command: "/usr/local/bin/grok",
				Version: new("1.0.100"),
			}),
			Models:   &grokModels,
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
		{
			Id:     "kimi",
			Preset: protocol.RuntimePreset{Id: "kimi", Label: "Kimi", Blurb: "Moonshot 的 kimi CLI，走 ACP。"},
			Support: protocol.RuntimeSupport{
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaExecutable,
				Command: "/usr/local/bin/kimi",
				Version: new("2.3.2"),
			}),
			Models:   &kimiModels,
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
		{
			Id:     "antigravity",
			Preset: protocol.RuntimePreset{Id: "antigravity", Label: "Antigravity", Blurb: "Google 的 Antigravity agent (agy)，走 ACP。"},
			Support: protocol.RuntimeSupport{
				Steer:        true,
				Capabilities: []protocol.RuntimeCapability{protocol.RuntimeCapabilityListModels, protocol.RuntimeCapabilityAccountUsage, protocol.RuntimeCapabilitySkills},
			},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaExecutable,
				Command: "agy",
				Version: new("1.5.25"),
			}),
			Models:   &agyModels,
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
	}
}
