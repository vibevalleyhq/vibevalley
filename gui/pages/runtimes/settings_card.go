package runtimes

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	guiui "vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func renderRuntimeSettingsCard(s *shell.Shell, p components.Palette, st *Page, rt protocol.RuntimeInfo, modelPickerOpen bool) {
	resolvedCmd := ""
	if rt.Installation.Status == protocol.InstallationStatusAvailable && rt.Installation.Available != nil {
		resolvedCmd = rt.Installation.Available.Command
	}
	binHint := locales.RuntimesLeaveBlankToResolve()
	if resolvedCmd != "" {
		binHint = fmt.Sprintf(locales.RuntimesDetectedSLeaveBlank(), resolvedCmd)
	}

	var models []protocol.ModelEntry
	if rt.Models != nil {
		models = *rt.Models
	}
	selectedModelLabel := locales.RuntimesRuntimeDefault()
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

	renderRuntimeGroup(locales.RuntimesSettings(), "", nil, p, func() {
		// Row 1: 命令路径
		renderSettingLineRow(
			locales.RuntimesCommandPath(),
			binHint,
			false,
			p,
			func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					inp := components.TextField(st.binPathInput, locales.RuntimesAutoDetect(), p)
					inp.Style(style.Width(216), style.Height(30), style.Font(components.DefaultTypography.Mono), style.FontSize(12))
					inp.OnSubmit(func() {
						next := rt.Settings
						next.BinPath = strings.TrimSpace(st.binPathInput.Get())
						saveRuntimeSettings(s, st, rt.Id, next)
						s.Bump()
					})
					if resolvedCmd != "" {
						components.IconButton("terminal", locales.RuntimesOpenTerminalInFolder(), false, p).OnClick(func() {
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
			locales.RuntimesDefaultModel(),
			locales.RuntimesUsedWhenAnAgent(),
			false,
			p,
			func() {
				menu := components.Menu(st.modelPickerSig, p)
				menu.Trigger.
					Label("Default Model Selector").
					Style(
						style.Direction(style.Horizontal),
						style.Width(216),
						style.Height(30),
						style.PaddingX(10),
						style.Gap(6),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Hover(style.BorderColor(p.LineStrong)),
						style.Cursor(style.CursorPointer),
					).
					Children(func() {
						components.EllipsisText(selectedModelLabel,
							style.Grow(1),
							style.MinWidth(0),
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(400),
							style.TextColor(p.Ink),
						)
						components.Icon("choose", 12, p.Faint)
					})
				if len(models) > 0 {
					menu.Popup(216, func() {
						menu.Item("", locales.RuntimesRuntimeDefault(), "", false, func() {
							next := rt.Settings
							next.DefaultModel = ""
							next.DefaultEffort = ""
							saveRuntimeSettings(s, st, rt.Id, next)
							s.Bump()
						})
						limit := min(len(models), 8)
						for i := range limit {
							m := models[i]
							lbl := m.Id
							if m.Name != "" && m.Name != m.Id {
								lbl = m.Name
							}
							menu.Item("", lbl, "", false, func() {
								next := rt.Settings
								next.DefaultModel = m.Id
								next.DefaultEffort = ""
								saveRuntimeSettings(s, st, rt.Id, next)
								s.Bump()
							})
						}
					})
				}
			},
		)

		// Row 3: 默认推理强度
		effortHint := locales.RuntimesThisModelHasNo()
		hasEffort := selectedModel != nil && len(selectedModel.EffortLevels) > 0
		if hasEffort {
			effortHint = locales.RuntimesControlsReasoningDepth()
		}
		renderSettingLineRow(
			locales.RuntimesDefaultReasoningEffort(),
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
				opts := []guiui.LabeledSegment{{ID: "", Display: locales.CommonDefault(), TestLabel: "Effort Default"}}
				for _, lv := range selectedModel.EffortLevels {
					opts = append(opts, guiui.LabeledSegment{ID: lv, Display: lv, TestLabel: "Effort " + lv})
				}
				guiui.SegmentedTabs(opts, rt.Settings.DefaultEffort, false, func(nextEff string) {
					next := rt.Settings
					next.DefaultEffort = nextEff
					saveRuntimeSettings(s, st, rt.Id, next)
					s.Bump()
				}, p)
			},
		)

		// Row 4: 最大并发会话数
		renderSettingLineRow(
			locales.RuntimesMaxConcurrentSessions(),
			locales.RuntimesConcurrencyCapForActive(),
			false,
			p,
			func() {
				inp := components.TextField(st.maxWorkingInput, locales.RuntimesNoLimit(), p)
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

		// Row 5: 环境变量 (default collapsed & masked with 6s undo on remove)
		renderRuntimeEnvSection(s, p, st, rt)
	})
}

func renderRuntimeModelsCard(s *shell.Shell, p components.Palette, rt protocol.RuntimeInfo) {
	var models []protocol.ModelEntry
	if rt.Models != nil {
		models = *rt.Models
	}
	note := ""
	if len(models) > 0 {
		note = fmt.Sprintf(locales.RuntimesDModels(), len(models))
	}
	hasEffort := false
	for _, m := range models {
		if len(m.EffortLevels) > 0 {
			hasEffort = true
			break
		}
	}

	renderRuntimeGroup(locales.CommonModels(), note, nil, p, func() {
		if len(models) == 0 {
			myui.Box().Style(style.Padding(14, 16, 14, 16)).Children(func() {
				myui.Text(locales.RuntimesNoModelsReportedFor()).Style(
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
			myui.Text(locales.CommonModel()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(500),
				style.TextColor(p.Faint),
			)
			if hasEffort {
				myui.Text(locales.RuntimesEffort()).Style(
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
					components.EllipsisText(m.Id,
						style.MinWidth(0),
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(12.5),
						style.FontWeight(400),
						style.TextColor(p.Ink),
					)
					if m.IsDefault {
						myui.Box().Style(
							style.Radius(999),
							style.Background(p.OkSoft),
							style.PaddingX(7),
							style.PaddingY(1),
						).Children(func() {
							myui.Text(locales.CommonDefault()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(10.5),
								style.FontWeight(500),
								style.TextColor(p.OkInk),
								style.SingleLine(true),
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
						style.SingleLine(true),
					)
				}
			})
		}
	})
}

// runtimeInstallDiagnostic resolves missing binary name, install command, and PATH summary (#008).
func runtimeInstallDiagnostic(rt protocol.RuntimeInfo) (binName, installCmd, pathSummary string) {
	if rt.Installation.Unsupported != nil && rt.Installation.Unsupported.SignInCommand != nil {
		installCmd = strings.TrimSpace(*rt.Installation.Unsupported.SignInCommand)
	}
	defaults := map[string][2]string{
		"claude":      {"claude", "npm install -g @anthropic-ai/claude-code"},
		"codex":       {"codex", "npm install -g @openai/codex"},
		"opencode":    {"opencode", "brew install anomalyco/tap/opencode"},
		"gemini-cli":  {"gemini", "npm install -g @google/gemini-cli"},
		"qwen-code":   {"qwen", "npm install -g @qwen-code/qwen-code"},
		"aider":       {"aider", "pip install aider-chat"},
		"grok":        {"grok", "npm install -g @xai/grok-cli"},
		"kimi":        {"kimi", "pip install kimi-cli"},
		"cursor":      {"cursor-agent", "curl https://cursor.com/install -fsSL | bash"},
		"antigravity": {"agy", "brew install antigravity"},
	}
	if pair, ok := defaults[rt.Id]; ok {
		binName = pair[0]
		if installCmd == "" {
			installCmd = pair[1]
		}
	} else {
		binName = rt.Id
		if installCmd == "" {
			installCmd = "which " + rt.Id
		}
	}
	rawPath := os.Getenv("PATH")
	parts := strings.Split(rawPath, string(os.PathListSeparator))
	if len(parts) > 3 {
		pathSummary = strings.Join(parts[:3], ":") + fmt.Sprintf(" (+%d)", len(parts)-3)
	} else if rawPath != "" {
		pathSummary = rawPath
	} else {
		pathSummary = "(empty PATH)"
	}
	return binName, installCmd, pathSummary
}

func renderRuntimeUnavailableDiagnostic(s *shell.Shell, p components.Palette, rt protocol.RuntimeInfo) {
	if rt.Installation.Status != protocol.InstallationStatusNotFound && rt.Installation.Status != protocol.InstallationStatusUnsupported {
		return
	}
	zh := (s == nil || s.Locale != protocol.LocaleEn)
	binName, installCmd, pathSummary := runtimeInstallDiagnostic(rt)
	title := fmt.Sprintf("Missing executable: %s", binName)
	copyLbl, copiedMsg := "Copy Install Command", "Copied install command"
	if rt.Installation.Status == protocol.InstallationStatusUnsupported && rt.Installation.Unsupported != nil {
		if title = rt.Installation.Unsupported.Reason; title == "" {
			title = fmt.Sprintf("Runtime %s requires sign-in or setup", binName)
		}
		if zh {
			copyLbl, copiedMsg = "复制修复命令", "已复制修复命令"
		} else {
			copyLbl = "Copy Fix Command"
		}
	} else if zh {
		title = fmt.Sprintf("未在 PATH 中找到可执行文件：%s", binName)
		copyLbl, copiedMsg = "复制安装命令", "已复制安装命令到剪贴板"
	}
	myui.Column().
		Label("runtime-missing-diagnostic-"+rt.Id).
		Style(style.Width(style.Percent(100)), style.Padding(12, 14, 12, 14), style.Gap(8),
			style.Radius(components.DefaultRadii.LG), style.Background(p.WarnSoft),
			style.BorderWidth(1), style.BorderColor(p.Wheat)).
		Children(func() {
			myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
				components.Icon("warn", 13.5, p.WarnInk)
				myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.FontWeight(600), style.TextColor(p.Ink))
			})
			myui.Text("PATH: "+pathSummary).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Padding(6, 10, 6, 10),
					style.Radius(components.DefaultRadii.MD), style.Background(p.Page),
					style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
					components.EllipsisText(installCmd, style.MinWidth(0), style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(p.Ink))
				})
				cmdCopy := installCmd
				components.ActionButtonWithIcon("copy", copyLbl, components.ButtonSecondary, p).
					Label("runtime-copy-install-"+rt.Id).Style(style.Height(28), style.NoShrink(true)).
					OnClick(func() {
						platform.ClipboardWrite(cmdCopy)
						if s != nil {
							s.NotifyInfo(copiedMsg, cmdCopy)
						}
					})
			})
		})
}

// --- #021 Runtime Env Var Masking / Collapsible Editor & #068 Undo Toast ---

func renderRuntimeEnvSection(s *shell.Shell, p components.Palette, st *Page, rt protocol.RuntimeInfo) {
	st.mu.Lock()
	expanded, reveal := st.envExpanded[rt.Id], st.envReveal[rt.Id]
	st.mu.Unlock()
	zh, hasEnv := (s == nil || s.Locale != protocol.LocaleEn), len(rt.Settings.Env) > 0
	showEditor := expanded || !hasEnv

	keys := make([]string, 0, len(rt.Settings.Env))
	for k := range rt.Settings.Env {
		keys = append(keys, k)
	}
	slices.Sort(keys)

	myui.Column().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 14, 16), style.Gap(10)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(10)).Children(func() {
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				myui.Text(locales.RuntimesEnvironmentVariables()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink))
				myui.Text(locales.RuntimesAppliedToEverySession()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
			})
			if hasEnv {
				myui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					if showEditor {
						revIcon, revLbl := "show", zhOr(zh, "显示明文", "Reveal Values")
						if reveal {
							revIcon, revLbl = "hide", zhOr(zh, "隐藏明文", "Mask Values")
						}
						components.ActionButtonWithIcon(revIcon, revLbl, components.ButtonGhost, p).Label("runtime-env-reveal-"+rt.Id).Style(style.Height(26), style.PaddingX(8)).OnClick(func() {
							st.mu.Lock()
							st.envReveal[rt.Id] = !st.envReveal[rt.Id]
							st.mu.Unlock()
							s.Bump()
						})
						components.ActionButtonWithIcon("collapse", zhOr(zh, "收起", "Collapse"), components.ButtonSecondary, p).Label("runtime-env-collapse-"+rt.Id).Style(style.Height(26), style.PaddingX(8)).OnClick(func() {
							st.mu.Lock()
							st.envExpanded[rt.Id], st.envReveal[rt.Id] = false, false
							st.mu.Unlock()
							s.Bump()
						})
					} else {
						components.ActionButtonWithIcon("expand", zhOr(zh, "展开并管理环境变量", "Expand & Manage Env Vars"), components.ButtonSecondary, p).Label("runtime-env-expand-"+rt.Id).Style(style.Height(26), style.PaddingX(10)).OnClick(func() {
							st.mu.Lock()
							st.envExpanded[rt.Id] = true
							st.mu.Unlock()
							s.Bump()
						})
					}
				})
			}
		})

		if hasEnv {
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				for _, k := range keys {
					envKey, envVal := k, rt.Settings.Env[k]
					displayVal := MaskEnvValue(envVal)
					if showEditor && reveal {
						displayVal = envVal
					}
					myui.Row().Label("runtime-env-chip-"+envKey).
						Style(style.Height(24), style.PaddingX(8), style.Gap(6), style.Align(style.Center),
							style.Radius(components.DefaultRadii.SM), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
						Children(func() {
							myui.Text(envKey+"="+displayVal).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(p.Ink), style.SingleLine(true))
							if showEditor {
								myui.ButtonBase().Label("Remove Env " + envKey).Style(style.Cursor(style.CursorPointer)).OnClick(func() {
									next := rt.Settings
									nextEnv := maps.Clone(rt.Settings.Env)
									delete(nextEnv, envKey)
									next.Env = nextEnv
									saveRuntimeSettings(s, st, rt.Id, next)
									if s != nil {
										s.NotifyUndo(
											fmt.Sprintf(zhOr(zh, "已移除 %s", "Removed %s"), envKey),
											zhOr(zh, "6 秒内可一键撤销放回该环境变量。", "Click Undo within 6s to put it back."),
											zhOr(zh, "撤销", "Undo"), 6*time.Second,
											func() { restoreRuntimeEnvVar(s, st, rt.Id, envKey, envVal) },
										)
										s.Bump()
									}
								}).Children(func() { components.Icon("close", 10, p.Faint) })
							}
						})
				}
			})
		}

		if showEditor {
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
				kInp := components.TextField(st.EnvKeyInput, locales.RuntimesName(), p)
				kInp.Style(style.Width(168), style.Height(30), style.Font(components.DefaultTypography.Mono), style.FontSize(12))
				vInp := components.TextField(st.EnvValInput, locales.RuntimesValue(), p)
				vInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30), style.Font(components.DefaultTypography.Mono), style.FontSize(12))
				myui.ButtonBase().Label("Add Env Var").
					Style(style.Height(30), style.PaddingX(12), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center),
						style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
						style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer)).
					OnClick(func() {
						k := strings.TrimSpace(st.EnvKeyInput.Get())
						if k == "" {
							return
						}
						next := rt.Settings
						nextEnv := map[string]string{}
						maps.Copy(nextEnv, rt.Settings.Env)
						nextEnv[k] = strings.TrimSpace(st.EnvValInput.Get())
						next.Env = nextEnv
						saveRuntimeSettings(s, st, rt.Id, next)
						st.mu.Lock()
						st.envExpanded[rt.Id] = true
						st.mu.Unlock()
						st.EnvKeyInput.Set("")
						st.EnvValInput.Set("")
						s.Bump()
					}).Children(func() {
					myui.Text(locales.RuntimesAdd()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.TextColor(p.Ink), style.SingleLine(true))
				})
			})
		}
	})
}
