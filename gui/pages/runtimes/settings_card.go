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
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/oar"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

func renderRuntimeSettingsCard(s *shell.Shell, p design.Palette, st *Page, rt protocol.RuntimeInfo, modelPickerOpen bool) {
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

	isVivian := rt.Id == protocol.OrchestratorRuntime
	zh := s == nil || s.Locale != protocol.LocaleEn

	renderRuntimeGroup(locales.RuntimesSettings(), "", nil, p, func() {
		// Row 1: 命令路径 (external CLI runtimes only; Vivian runs in-process)
		if !isVivian {
			renderSettingLineRow(
				locales.RuntimesCommandPath(),
				binHint,
				false,
				p,
				func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						inp := design.TextField(st.binPathInput, locales.RuntimesAutoDetect(), p)
						inp.Style(style.Width(216), style.Height(30), design.FontMono(), style.FontSize(12))
						inp.OnSubmit(func() {
							next := rt.Settings
							next.BinPath = strings.TrimSpace(st.binPathInput.Get())
							saveRuntimeSettings(s, st, rt.Id, next)
							s.MarkDirty()
						})
						if resolvedCmd != "" {
							design.IconButton("terminal", locales.RuntimesOpenTerminalInFolder(), false, p).OnClick(func() {
								if s.OnOpenTerminal != nil {
									s.OnOpenTerminal(filepath.Dir(resolvedCmd))
								}
							})
						}
					})
				},
			)
		}

		// Row 2: 默认模型 — Vivian converges directly onto Settings → Models (Primary Chat).
		if isVivian {
			primaryLabel := design.PickLocale(zh, "未配置（请先在模型路由选择）", "Not configured")
			primaryTone := design.TagToneNeutral
			if selectedModel != nil {
				primaryLabel = selectedModel.Name
				if primaryLabel == "" {
					primaryLabel = selectedModel.Id
				}
				primaryTone = design.TagToneOk
			}
			renderSettingLineRow(
				design.PickLocale(zh, "主力对话模型（Primary Chat）", "Primary Chat Model"),
				design.PickLocale(zh, "Vivian 默认模型与「设置 → 模型路由」统一收敛管理；单次对话可在聊天框临时切换其他模型商。", "Unified with Settings → Models (Primary Chat). Per-session overrides remain available in chat."),
				false,
				p,
				func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						design.Tag(primaryLabel, primaryTone, p).Label("vivian-primary-model-tag")
						design.ActionButton(design.PickLocale(zh, "在模型路由中修改", "Configure in Models"), design.ButtonSecondary, p).
							Label("vivian-open-models-settings").
							OnClick(func() {
								if s != nil {
									s.Navigate("/settings/models")
								}
							})
					})
				},
			)
		} else {
			renderSettingLineRow(
				locales.RuntimesDefaultModel(),
				locales.RuntimesUsedWhenAnAgent(),
				false,
				p,
				func() {
					menu := design.Menu(st.modelPickerSig, p)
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
							style.Radius(design.DefaultRadii.MD),
							style.Background(p.Elevated),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Hover(style.BorderColor(p.LineStrong)),
							style.Cursor(style.CursorPointer),
						).
						Children(func() {
							design.Ellipsis(selectedModelLabel, design.RoleBody, p, style.Grow(1), style.MinWidth(0))
							design.Icon("choose", 12, p.Faint)
						})
					if len(models) > 0 {
						menu.Popup(design.MenuWidthStandard, func() {
							menu.Item("", locales.RuntimesRuntimeDefault(), "", false, func() {
								next := rt.Settings
								next.DefaultModel = ""
								next.DefaultEffort = ""
								saveRuntimeSettings(s, st, rt.Id, next)
								s.MarkDirty()
							})
							design.ScrollContainer(p, func() {
								for _, m := range models {
									lbl := m.Id
									if m.Name != "" && m.Name != m.Id {
										lbl = m.Name
									}
									menu.Item("", lbl, "", false, func() {
										next := rt.Settings
										next.DefaultModel = m.Id
										next.DefaultEffort = ""
										saveRuntimeSettings(s, st, rt.Id, next)
										s.MarkDirty()
									})
								}
							}).Label("runtime-model-list").Style(style.Width(style.Percent(100)), style.Height(min(264, len(models)*32)))
						})
					}
				},
			)
		}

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
					design.Text("—", design.RoleBody, p, style.TextColor(p.Faint))
					return
				}
				opts := []design.SegmentedOption{{ID: "", Label: locales.CommonDefault(), TestLabel: "Effort Default"}}
				for _, lv := range selectedModel.EffortLevels {
					opts = append(opts, design.SegmentedOption{ID: lv, Label: lv, TestLabel: "Effort " + lv})
				}
				design.SegmentedControl(opts, rt.Settings.DefaultEffort, func(nextEff string) {
					next := rt.Settings
					next.DefaultEffort = nextEff
					saveRuntimeSettings(s, st, rt.Id, next)
					s.MarkDirty()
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
				inp := design.TextField(st.maxWorkingInput, locales.RuntimesNoLimit(), p)
				inp.Style(style.Width(148), style.Height(30), design.FontMono(), style.FontSize(12))
				inp.OnSubmit(func() {
					next := rt.Settings
					trimmed := strings.TrimSpace(st.maxWorkingInput.Get())
					if n, err := strconv.ParseInt(trimmed, 10, 64); err == nil && n > 0 {
						next.MaxWorking = &n
					} else {
						next.MaxWorking = nil
					}
					saveRuntimeSettings(s, st, rt.Id, next)
					s.MarkDirty()
				})
			},
		)

		// Row 5: 环境变量 (default collapsed & masked with 6s undo on remove)
		renderRuntimeEnvSection(s, p, st, rt)
	})
}

func renderRuntimeModelsCard(s *shell.Shell, p design.Palette, rt protocol.RuntimeInfo) {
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
				design.Text(locales.RuntimesNoModelsReportedFor(), design.RoleBody, p, style.TextColor(p.Muted))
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
			design.Text(locales.CommonModel(), design.RoleCaption, p)
			if hasEffort {
				design.Text(locales.RuntimesEffort(), design.RoleCaption, p)
			}
		})

		for i, m := range models {
			if i > 0 {
				design.Divider(p)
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
					if m.Name != "" && m.Name != m.Id {
						design.Ellipsis(m.Name, design.RoleBody, p, style.MinWidth(0))
						design.Ellipsis(m.Id, design.RoleCode, p, style.TextColor(p.Muted), style.MinWidth(0))
					} else {
						design.Ellipsis(m.Id, design.RoleCode, p, style.MinWidth(0))
					}
					if m.IsDefault {
						myui.Box().Style(
							style.Radius(999),
							style.Background(p.OkSoft),
							style.PaddingX(7),
							style.PaddingY(1),
						).Children(func() {
							design.Text(locales.CommonDefault(), design.RoleCaption, p, style.TextColor(p.OkInk), style.SingleLine(true))
						})
					}
				})
				if hasEffort {
					effText := "—"
					if len(m.EffortLevels) > 0 {
						effText = strings.Join(m.EffortLevels, " · ")
					}
					design.Text(effText, design.RoleMuted, p, style.SingleLine(true))
				}
			})
		}
	})
}

// runtimeInstallDiagnostic resolves missing binary name, official OAR install command, and PATH summary (#008).
func runtimeInstallDiagnostic(rt protocol.RuntimeInfo) (binName, installCmd, pathSummary string) {
	if rt.Installation.Unsupported != nil && rt.Installation.Unsupported.SignInCommand != nil {
		installCmd = strings.TrimSpace(*rt.Installation.Unsupported.SignInCommand)
	}
	if spec, ok := core.LookupRuntimeSpec(rt.Id); ok && spec.Binary != "" {
		binName = spec.Binary
	}
	if installCmd == "" {
		plan := oar.PlanRuntimeInstall(rt.Id, oar.InstallOptions{})
		if len(plan.Steps) > 0 && strings.TrimSpace(plan.Steps[0].Display) != "" {
			installCmd = strings.TrimSpace(plan.Steps[0].Display)
		}
	}
	defaults := map[string][2]string{
		"gemini-cli": {"gemini", "npm install -g @google/gemini-cli"},
		"qwen-code":  {"qwen", "curl -fsSL https://qwen-code-assets.oss-cn-hangzhou.aliyuncs.com/installation/install-qwen-standalone.sh | bash -s -- --method standalone --no-modify-path"},
		"aider":      {"aider", "pip install aider-chat"},
		"cursor":     {"cursor-agent", "curl https://cursor.com/install -fsSL | bash"},
	}
	if pair, ok := defaults[rt.Id]; ok {
		if binName == "" {
			binName = pair[0]
		}
		if installCmd == "" {
			installCmd = pair[1]
		}
	}
	if binName == "" {
		binName = rt.Id
	}
	if installCmd == "" {
		installCmd = "which " + binName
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

func renderRuntimeUnavailableDiagnostic(s *shell.Shell, p design.Palette, rt protocol.RuntimeInfo) {
	if rt.Installation.Status != protocol.InstallationStatusNotFound && rt.Installation.Status != protocol.InstallationStatusUnsupported {
		return
	}
	zh := (s == nil || s.Locale != protocol.LocaleEn)
	binName, installCmd, pathSummary := runtimeInstallDiagnostic(rt)
	title := "Missing executable: " + binName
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
		title = "未在 PATH 中找到可执行文件：" + binName
		copyLbl, copiedMsg = "复制安装命令", "已复制安装命令到剪贴板"
	}
	myui.Column().
		Label("runtime-missing-diagnostic-"+rt.Id).
		Style(style.Width(style.Percent(100)), style.Padding(12, 14, 12, 14), style.Gap(8),
			style.Radius(design.DefaultRadii.LG), style.Background(p.WarnSoft),
			style.BorderWidth(1), style.BorderColor(p.Wheat)).
		Children(func() {
			myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
				design.Icon("warn", 13.5, p.WarnInk)
				design.Text(title, design.RoleHeading, p)
			})
			design.Text("PATH: "+pathSummary, design.RoleCode, p, style.TextColor(p.Muted))
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Padding(6, 10, 6, 10),
					style.Radius(design.DefaultRadii.MD), style.Background(p.Page),
					style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
					design.Ellipsis(installCmd, design.RoleCode, p, style.MinWidth(0))
				})
				cmdCopy := installCmd
				design.ActionButtonWithIcon("copy", copyLbl, design.ButtonSecondary, p).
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

func renderRuntimeEnvSection(s *shell.Shell, p design.Palette, st *Page, rt protocol.RuntimeInfo) {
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
				design.Text(locales.RuntimesEnvironmentVariables(), design.RoleBody, p)
				design.Text(locales.RuntimesAppliedToEverySession(), design.RoleMuted, p)
			})
			if hasEnv {
				myui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					if showEditor {
						revIcon, revLbl := "show", design.PickLocale(zh, "显示明文", "Reveal Values")
						if reveal {
							revIcon, revLbl = "hide", design.PickLocale(zh, "隐藏明文", "Mask Values")
						}
						design.ActionButtonWithIcon(revIcon, revLbl, design.ButtonGhost, p).Label("runtime-env-reveal-"+rt.Id).Style(style.Height(26), style.PaddingX(8)).OnClick(func() {
							st.mu.Lock()
							st.envReveal[rt.Id] = !st.envReveal[rt.Id]
							st.mu.Unlock()
							s.MarkDirty()
						})
						design.ActionButtonWithIcon("chevronUp", design.PickLocale(zh, "收起", "Collapse"), design.ButtonSecondary, p).Label("runtime-env-collapse-"+rt.Id).Style(style.Height(26), style.PaddingX(8)).OnClick(func() {
							st.mu.Lock()
							st.envExpanded[rt.Id], st.envReveal[rt.Id] = false, false
							st.mu.Unlock()
							s.MarkDirty()
						})
					} else {
						design.ActionButtonWithIcon("chevronDown", design.PickLocale(zh, "展开并管理环境变量", "Expand & Manage Env Vars"), design.ButtonSecondary, p).Label("runtime-env-expand-"+rt.Id).Style(style.Height(26), style.PaddingX(10)).OnClick(func() {
							st.mu.Lock()
							st.envExpanded[rt.Id] = true
							st.mu.Unlock()
							s.MarkDirty()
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
							style.Radius(design.DefaultRadii.SM), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
						Children(func() {
							design.Text(envKey+"="+displayVal, design.RoleCode, p, style.SingleLine(true))
							if showEditor {
								myui.ButtonBase().Label("Remove Env " + envKey).Style(style.Cursor(style.CursorPointer)).OnClick(func() {
									next := rt.Settings
									nextEnv := maps.Clone(rt.Settings.Env)
									delete(nextEnv, envKey)
									next.Env = nextEnv
									saveRuntimeSettings(s, st, rt.Id, next)
									if s != nil {
										s.NotifyUndo(
											fmt.Sprintf(design.PickLocale(zh, "已移除 %s", "Removed %s"), envKey),
											design.PickLocale(zh, "6 秒内可一键撤销放回该环境变量。", "Click Undo within 6s to put it back."),
											design.PickLocale(zh, "撤销", "Undo"), 6*time.Second,
											func() { restoreRuntimeEnvVar(s, st, rt.Id, envKey, envVal) },
										)
										s.MarkDirty()
									}
								}).Children(func() { design.Icon("close", 10, p.Faint) })
							}
						})
				}
			})
		}

		if showEditor {
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
				kInp := design.TextField(st.EnvKeyInput, locales.RuntimesName(), p)
				kInp.Style(style.Width(168), style.Height(30), design.FontMono(), style.FontSize(12))
				vInp := design.TextField(st.EnvValInput, locales.RuntimesValue(), p)
				vInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30), design.FontMono(), style.FontSize(12))
				myui.ButtonBase().Label("Add Env Var").
					Style(style.Height(30), style.PaddingX(12), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center),
						style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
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
						s.MarkDirty()
					}).Children(func() {
					design.Text(locales.RuntimesAdd(), design.RoleBody, p, style.SingleLine(true))
				})
			})
		}
	})
}
