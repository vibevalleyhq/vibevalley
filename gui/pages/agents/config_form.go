package agents

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

var fallbackAgentRuntimes = []string{"claude", "codex", "opencode", "antigravity", "kimi", "pi", "vivian"}

func resolveRuntimeModels(curRuntime string, rtByID map[string]protocol.RuntimeInfo) []protocol.ModelEntry {
	lookup := func(list []protocol.RuntimeInfo, id string) []protocol.ModelEntry {
		for _, rt := range list {
			if strings.EqualFold(rt.Id, id) && rt.Models != nil && len(*rt.Models) > 0 {
				return *rt.Models
			}
		}
		return nil
	}
	if info, ok := rtByID[strings.ToLower(strings.TrimSpace(curRuntime))]; ok && info.Models != nil && len(*info.Models) > 0 {
		return *info.Models
	}
	return lookup(state.DefaultLocalRuntimes(), curRuntime)
}

func resolveEffortLevels(models []protocol.ModelEntry, curModel string) []string {
	for _, m := range models {
		if strings.EqualFold(strings.TrimSpace(m.Id), strings.TrimSpace(curModel)) && len(m.EffortLevels) > 0 {
			return m.EffortLevels
		}
	}
	for _, m := range models {
		if m.IsDefault && len(m.EffortLevels) > 0 {
			return m.EffortLevels
		}
	}
	return []string{"low", "medium", "high"}
}

func effortDisplayLabel(level string, zh bool) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "":
		return design.PickLocale(zh, "自动", "Auto")
	case "minimal":
		return design.PickLocale(zh, "极低", "Min")
	case "low":
		return design.PickLocale(zh, "低", "Low")
	case "medium":
		return design.PickLocale(zh, "中", "Medium")
	case "high":
		return design.PickLocale(zh, "高", "High")
	case "xhigh", "max":
		return design.PickLocale(zh, "极高", "Max")
	default:
		return level
	}
}

func toolsetDisplayLabel(ts protocol.Toolset, zh bool) string {
	switch ts {
	case protocol.ToolsetIssue:
		return design.PickLocale(zh, "工单", "Issues")
	case protocol.ToolsetSession:
		return design.PickLocale(zh, "会话", "Sessions")
	case protocol.ToolsetChannel:
		return design.PickLocale(zh, "频道", "Channels")
	case protocol.ToolsetRepo:
		return design.PickLocale(zh, "仓库", "Repos")
	case protocol.ToolsetCron:
		return design.PickLocale(zh, "定时任务", "Crons")
	case protocol.ToolsetResource:
		return design.PickLocale(zh, "资源", "Resources")
	case protocol.ToolsetMemory:
		return design.PickLocale(zh, "长期记忆", "Memory")
	case protocol.ToolsetMedia:
		return design.PickLocale(zh, "素材", "Media")
	case protocol.ToolsetLibrary:
		return design.PickLocale(zh, "媒体库", "Library")
	case protocol.ToolsetNote:
		return design.PickLocale(zh, "笔记", "Notes")
	default:
		return string(ts)
	}
}

func renderAgentConfigForm(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	allRuntimes []protocol.RuntimeInfo,
) {
	zh := s != nil && s.LocaleCode() == "zh"

	st.mu.Lock()
	if st.editSyncedID != ag.Id {
		syncAgentEditorLocked(st, ag)
	}
	curRuntime := st.editRuntime
	curEffort := st.editEffort
	curPersonaMode := st.editPersonaMode
	curEnabled := st.editEnabled
	toolsetMap := make(map[protocol.Toolset]bool, len(st.editToolsets))
	maps.Copy(toolsetMap, st.editToolsets)
	st.mu.Unlock()

	if curRuntime == "" {
		curRuntime = ag.Runtime
	}
	if curPersonaMode == "" {
		curPersonaMode = protocol.PersonaModeAppend
	}

	rtByID := make(map[string]protocol.RuntimeInfo, len(allRuntimes))
	rtIDs := make([]string, 0, len(allRuntimes)+len(fallbackAgentRuntimes))
	seenRT := make(map[string]bool)
	for _, rt := range allRuntimes {
		norm := strings.ToLower(strings.TrimSpace(rt.Id))
		if norm == "" || seenRT[norm] {
			continue
		}
		seenRT[norm] = true
		rtByID[norm] = rt
		rtIDs = append(rtIDs, rt.Id)
	}
	if len(rtIDs) == 0 {
		rtIDs = append(rtIDs, fallbackAgentRuntimes...)
		for _, id := range rtIDs {
			seenRT[strings.ToLower(id)] = true
		}
	}
	if curRuntime != "" && !seenRT[strings.ToLower(curRuntime)] {
		rtIDs = append([]string{curRuntime}, rtIDs...)
	}

	models := resolveRuntimeModels(curRuntime, rtByID)
	curModelVal := strings.TrimSpace(st.editModel.Peek())
	modelOptions := make([]design.SelectOption, 0, len(models)+2)
	modelOptions = append(modelOptions, design.SelectOption{
		Value: "",
		Label: design.PickLocale(zh, "跟随引擎默认", "Runtime default"),
	})
	seenModel := map[string]bool{"": true}
	for _, m := range models {
		id := strings.TrimSpace(m.Id)
		if id == "" || seenModel[id] {
			continue
		}
		seenModel[id] = true
		lbl := strings.TrimSpace(m.Name)
		if lbl == "" {
			lbl = id
		}
		modelOptions = append(modelOptions, design.SelectOption{Value: id, Label: lbl})
	}
	if curModelVal != "" && !seenModel[curModelVal] {
		modelOptions = append(modelOptions, design.SelectOption{Value: curModelVal, Label: curModelVal})
	}

	effortLevels := resolveEffortLevels(models, curModelVal)
	effortOptions := make([]design.SegmentedOption, 0, len(effortLevels)+1)
	effortOptions = append(effortOptions, design.SegmentedOption{
		ID: "", Label: effortDisplayLabel("", zh), TestLabel: "agent-edit-effort-auto",
	})
	seenEffort := map[string]bool{"": true}
	for _, lvl := range effortLevels {
		id := strings.TrimSpace(lvl)
		if id == "" || seenEffort[id] {
			continue
		}
		seenEffort[id] = true
		effortOptions = append(effortOptions, design.SegmentedOption{
			ID: id, Label: effortDisplayLabel(id, zh), TestLabel: "agent-edit-effort-" + id,
		})
	}
	if curEffort != "" && !seenEffort[curEffort] {
		effortOptions = append(effortOptions, design.SegmentedOption{
			ID: curEffort, Label: effortDisplayLabel(curEffort, zh), TestLabel: "agent-edit-effort-" + curEffort,
		})
	}

	// Build selectable workspace directory options from mounted repos + current custom workdir.
	workdirOptions := []design.SelectOption{{
		Value: "",
		Label: design.PickLocale(zh, "跟随当前项目（默认）", "Follow active project"),
	}}
	seenWorkdir := map[string]bool{"": true}
	if s != nil && s.Store != nil && s.Store.Catalog != nil {
		if repos, ok := s.Store.Catalog.Repos(); ok {
			for _, repo := range repos {
				rp := strings.TrimSpace(repo.Path)
				if rp == "" || seenWorkdir[rp] {
					continue
				}
				seenWorkdir[rp] = true
				lbl := strings.TrimSpace(repo.Name)
				if lbl == "" {
					lbl = filepath.Base(rp)
				}
				workdirOptions = append(workdirOptions, design.SelectOption{
					Value: rp,
					Label: lbl + " · " + rp,
					Icon:  "folder",
				})
			}
		}
	}
	curWorkdirVal := strings.TrimSpace(st.editWorkdir.Peek())
	if curWorkdirVal != "" && !seenWorkdir[curWorkdirVal] {
		workdirOptions = append(workdirOptions, design.SelectOption{
			Value: curWorkdirVal,
			Label: filepath.Base(curWorkdirVal) + " · " + curWorkdirVal,
			Icon:  "folder",
		})
	}

	myui.Column().
		Label("agent-config-form").
		Style(style.Width(style.Percent(100)), style.Gap(12)).
		Children(func() {
			// Row 1: Name, @handle Code, Duty, Enabled toggle
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
				nInp := design.TextField(st.editName, locales.AgentsName(), p)
				nInp.Label("agent-edit-name").Style(style.Width(190), style.Height(30))
				cInp := design.TextField(st.editCode, design.PickLocale(zh, "@代号 (如 backend)", "@handle (e.g. backend)"), p)
				cInp.Label("agent-edit-code").Style(style.Width(160), style.Height(30))
				dInp := design.TextField(st.editDuty, locales.AgentsDuty(), p)
				dInp.Label("agent-edit-duty").Style(style.Grow(1), style.MinWidth(0), style.Height(30))
				enLabel := design.PickLocale(zh, "已启用", "Enabled")
				enTone := design.ButtonSecondary
				if !curEnabled {
					enLabel = design.PickLocale(zh, "已停用", "Disabled")
					enTone = design.ButtonGhost
				}
				design.ActionButton(enLabel, enTone, p).
					Label("agent-edit-enabled").
					Style(style.Height(30), style.PaddingX(10)).
					OnClick(func() {
						st.mu.Lock()
						st.editEnabled = !st.editEnabled
						st.mu.Unlock()
						s.Bump()
					})
			})

			// Row 2: OAR Runtime selector
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
				design.Text(design.PickLocale(zh, "执行引擎 (Runtime)", "Runtime"), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
				myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
					for _, rtID := range rtIDs {
						id := rtID
						info, hasInfo := rtByID[strings.ToLower(id)]
						lbl := id
						if hasInfo && strings.TrimSpace(info.Preset.Label) != "" {
							lbl = info.Preset.Label
						}
						selected := strings.EqualFold(curRuntime, id)
						bg := p.Page
						fg := p.Ink
						border := p.Line
						if selected {
							bg = p.Selected
							fg = p.Accent
							border = p.Accent
						}
						ready := !hasInfo || info.Installation.Status == protocol.InstallationStatusAvailable
						myui.ButtonBase().
							Label("agent-edit-runtime-"+id).
							Style(
								style.Direction(style.Horizontal),
								style.Height(26),
								style.PaddingX(9),
								style.Gap(5),
								style.Align(style.Center),
								style.Radius(design.DefaultRadii.SM),
								style.Background(bg),
								style.BorderWidth(1),
								style.BorderColor(border),
								style.Hover(style.Background(p.Hover)),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								nextModels := resolveRuntimeModels(id, rtByID)
								curMod := strings.TrimSpace(st.editModel.Peek())
								keepMod := false
								for _, m := range nextModels {
									if strings.EqualFold(strings.TrimSpace(m.Id), curMod) {
										keepMod = true
										break
									}
								}
								if !keepMod {
									st.editModel.Set("")
								}
								st.mu.Lock()
								st.editRuntime = id
								st.mu.Unlock()
								s.Bump()
							}).
							Children(func() {
								dot := p.Leaf
								if !ready {
									dot = p.Faint
								}
								design.StatusDot(5, dot)
								design.Text(lbl, design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
							})
					}
				})
			})

			// Row 3: Model dropdown + Refresh + Reasoning Effort + Workdir dropdown & picker
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(10), style.Align(style.End), style.Wrap(true)).Children(func() {
				myui.Column().Style(style.Gap(4), style.Width(250)).Children(func() {
					design.Text(design.PickLocale(zh, "默认模型", "Model"), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
					myui.Row().Style(style.Width(style.Percent(100)), style.Gap(4), style.Align(style.Center)).Children(func() {
						design.Select(st.editModel, st.editModelOpen, modelOptions, design.PickLocale(zh, "跟随引擎默认", "Runtime default"), p).
							Label("agent-edit-model").
							Style(style.Grow(1), style.MinWidth(0), style.Height(30))
						design.IconButton("refresh", design.PickLocale(zh, "刷新引擎模型列表", "Refresh runtime models"), false, p).
							Label("agent-edit-model-refresh").
							Style(style.Width(30), style.Height(30)).
							OnClick(func() {
								refreshAgentRuntimeAsync(s, st, curRuntime)
							})
					})
				})

				myui.Column().Style(style.Gap(4)).Children(func() {
					design.Text(design.PickLocale(zh, "推理强度", "Reasoning Effort"), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
					design.SegmentedControl(effortOptions, curEffort, func(next string) {
						st.mu.Lock()
						st.editEffort = next
						st.mu.Unlock()
						s.Bump()
					}, p)
				})

				myui.Column().Style(style.Gap(4), style.Grow(1), style.MinWidth(220)).Children(func() {
					design.Text(design.PickLocale(zh, "默认工作目录", "Default Workdir"), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
					myui.Row().Style(style.Width(style.Percent(100)), style.Gap(4), style.Align(style.Center)).Children(func() {
						design.Select(st.editWorkdir, st.editWorkdirOpen, workdirOptions, design.PickLocale(zh, "跟随当前项目（默认）", "Follow active project"), p).
							Label("agent-edit-workdir").
							Style(style.Grow(1), style.MinWidth(0), style.Height(30))
						design.IconButton("folder", design.PickLocale(zh, "选择本地文件夹", "Choose local folder"), false, p).
							Label("agent-edit-workdir-pick").
							Style(style.Width(30), style.Height(30)).
							OnClick(func() {
								if s == nil {
									return
								}
								s.RunAsync("agent-pick-workdir", func(_ context.Context) {
									picked, err := platform.PickFolder(design.PickLocale(zh, "选择默认工作目录", "Choose Default Workdir"))
									if err != nil || strings.TrimSpace(picked) == "" {
										return
									}
									s.UpdateOnMain(func() {
										st.editWorkdir.Set(strings.TrimSpace(picked))
										s.Bump()
									})
								})
							})
					})
				})
			})

			// Quick model chips (highlighted active chip + one-click switch)
			if len(models) > 0 {
				myui.Dynamic(func() {
					activeMod := strings.TrimSpace(st.editModel.Get())
					myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(5), style.Align(style.Center)).Children(func() {
						design.Text(design.PickLocale(zh, "常用模型：", "Quick select:"), design.RoleCaption, p, style.TextColor(p.Faint))
						for i := range min(len(models), 6) {
							mod := models[i]
							modID := strings.TrimSpace(mod.Id)
							if modID == "" {
								continue
							}
							lbl := strings.TrimSpace(mod.Name)
							if lbl == "" {
								lbl = modID
							}
							activeChip := strings.EqualFold(activeMod, modID)
							bg, fg, bd := p.Page, p.Ink, p.Line
							if activeChip {
								bg, fg, bd = p.Selected, p.Accent, p.Accent
							}
							myui.ButtonBase().
								Label("agent-edit-model-chip-"+modID).
								Style(
									style.Height(22),
									style.PaddingX(8),
									style.Align(style.Center),
									style.Radius(99),
									style.Background(bg),
									style.BorderWidth(1),
									style.BorderColor(bd),
									style.Hover(style.Background(p.Hover)),
									style.Cursor(style.CursorPointer),
								).
								OnClick(func() {
									st.editModel.Set(modID)
									s.Bump()
								}).
								Children(func() {
									design.Text(lbl, design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
								})
						}
					})
				})
			}

			// Row 4: Persona & PersonaMode
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					design.Text(design.PickLocale(zh, "人设与系统提示词 (Persona)", "Persona / System Prompt"), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
					design.SegmentedControl([]design.SegmentedOption{
						{ID: string(protocol.PersonaModeAppend), Label: design.PickLocale(zh, "追加", "Append"), TestLabel: "agent-edit-pmode-append"},
						{ID: string(protocol.PersonaModeReplace), Label: design.PickLocale(zh, "替换", "Replace"), TestLabel: "agent-edit-pmode-replace"},
						{ID: string(protocol.PersonaModePrompt), Label: design.PickLocale(zh, "提示词", "Prompt"), TestLabel: "agent-edit-pmode-prompt"},
					}, string(curPersonaMode), func(next string) {
						if pm, ok := protocol.ParsePersonaMode(next); ok {
							st.mu.Lock()
							st.editPersonaMode = pm
							st.mu.Unlock()
							s.Bump()
						}
					}, p)
				})
				myui.Box().Style(
					style.Width(style.Percent(100)),
					style.Padding(8),
					style.Radius(design.DefaultRadii.MD),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).Children(func() {
					pIn := design.HeadlessTextArea(st.editPersona)
					pIn.Lines(3, 7)
					pIn.Label("agent-edit-persona")
					pIn.Placeholder(func() string {
						return design.PickLocale(zh, "描述该队友的角色定位、编码规范、回复风格与交接习惯…", "Describe this teammate's role, coding standards, reply style, and handoff rules...")
					})
					pIn.Style(
						style.Width(style.Percent(100)),
						style.MinHeight(64),
						style.Padding(0),
						style.Background(style.Transparent),
						style.BorderWidth(0),
						design.FontSans(),
						style.FontSize(12),
						style.LineHeight(1.45),
						style.TextColor(p.Ink),
					)
				})
			})

			// Row 5: MCP Toolsets
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
				design.Text(design.PickLocale(zh, "允许调用的 VibeValley 工具集", "Enabled VibeValley Toolsets"), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
				myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
					for _, ts := range protocol.AllToolsets {
						curTS := ts
						on := toolsetMap[curTS]
						bg := p.Page
						fg := p.Muted
						border := p.Line
						if on {
							bg = p.Selected
							fg = p.Accent
							border = p.Accent
						}
						myui.ButtonBase().
							Label("agent-edit-toolset-"+string(curTS)).
							Tooltip(string(curTS)).
							Style(
								style.Direction(style.Horizontal),
								style.Height(24),
								style.PaddingX(8),
								style.Gap(4),
								style.Align(style.Center),
								style.Radius(99),
								style.Background(bg),
								style.BorderWidth(1),
								style.BorderColor(border),
								style.Hover(style.Background(p.Hover)),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								st.mu.Lock()
								if st.editToolsets == nil {
									st.editToolsets = make(map[protocol.Toolset]bool)
								}
								st.editToolsets[curTS] = !st.editToolsets[curTS]
								st.mu.Unlock()
								s.Bump()
							}).
							Children(func() {
								if on {
									design.Icon("check", 10, p.Accent)
								}
								design.Text(toolsetDisplayLabel(curTS, zh), design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
							})
					}
				})
			})

			// Row 6: Save button
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End), style.Gap(8)).Children(func() {
				design.ActionButtonWithIcon("check", locales.CommonSave2(), design.ButtonPrimary, p).
					Label("agent-edit-save").
					OnClick(func() {
						updated := ag
						if nm := strings.TrimSpace(st.editName.Peek()); nm != "" {
							updated.Name = nm
						}
						if code := strings.TrimSpace(strings.TrimPrefix(st.editCode.Peek(), "@")); code != "" {
							updated.Code = code
						}
						updated.Duty = strings.TrimSpace(st.editDuty.Peek())
						updated.Model = strings.TrimSpace(st.editModel.Peek())
						updated.Workdir = strings.TrimSpace(st.editWorkdir.Peek())
						updated.Persona = strings.TrimSpace(st.editPersona.Peek())

						st.mu.Lock()
						if strings.TrimSpace(st.editRuntime) != "" {
							updated.Runtime = strings.TrimSpace(st.editRuntime)
						}
						updated.Effort = strings.TrimSpace(st.editEffort)
						if st.editPersonaMode != "" {
							updated.PersonaMode = st.editPersonaMode
						}
						updated.Enabled = st.editEnabled
						var nextToolsets []protocol.Toolset
						for _, ts := range protocol.AllToolsets {
							if st.editToolsets[ts] {
								nextToolsets = append(nextToolsets, ts)
							}
						}
						updated.Toolsets = slices.Clone(nextToolsets)
						st.lastActionNotice = design.PickLocale(zh, "已保存队友配置", "Teammate configuration saved")
						st.lastActionIsErr = false
						st.mu.Unlock()

						updateAgentProfile(s, st, updated)
						s.Bump()
					})
			})
		})
}
