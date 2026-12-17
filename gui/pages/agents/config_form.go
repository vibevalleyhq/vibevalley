package agents

import (
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

var fallbackAgentRuntimes = []string{"claude", "codex", "opencode", "antigravity", "kimi", "pi", "vivian"}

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
		if strings.TrimSpace(rt.Id) == "" || seenRT[rt.Id] {
			continue
		}
		seenRT[rt.Id] = true
		rtByID[rt.Id] = rt
		rtIDs = append(rtIDs, rt.Id)
	}
	if len(rtIDs) == 0 {
		rtIDs = append(rtIDs, fallbackAgentRuntimes...)
		for _, id := range rtIDs {
			seenRT[id] = true
		}
	}
	if curRuntime != "" && !seenRT[curRuntime] {
		rtIDs = append([]string{curRuntime}, rtIDs...)
	}

	myui.Column().
		Label("agent-config-form").
		Style(style.Width(style.Percent(100)), style.Gap(10)).
		Children(func() {
			// Row 1: Name, @handle Code, Enabled toggle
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
				design.Text(design.PickLocale(zh, "OAR 执行引擎 (Runtime)", "OAR Runtime"), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
				myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
					for _, rtID := range rtIDs {
						id := rtID
						info, hasInfo := rtByID[id]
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

			// Row 3: Model, Effort, and default Workdir
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
				mInp := design.TextField(st.editModel, design.PickLocale(zh, "默认模型 (留空跟随引擎)", "Model (blank = runtime default)"), p)
				mInp.Label("agent-edit-model").Style(style.Width(220), style.Height(28))

				design.SegmentedControl([]design.SegmentedOption{
					{ID: "", Label: design.PickLocale(zh, "默认强度", "Auto"), TestLabel: "agent-edit-effort-auto"},
					{ID: "low", Label: "low", TestLabel: "agent-edit-effort-low"},
					{ID: "medium", Label: "medium", TestLabel: "agent-edit-effort-medium"},
					{ID: "high", Label: "high", TestLabel: "agent-edit-effort-high"},
				}, curEffort, func(next string) {
					st.mu.Lock()
					st.editEffort = next
					st.mu.Unlock()
					s.Bump()
				}, p)

				wInp := design.TextField(st.editWorkdir, design.PickLocale(zh, "默认工作目录 (可选)", "Default workdir (optional)"), p)
				wInp.Label("agent-edit-workdir").Style(style.Grow(1), style.MinWidth(180), style.Height(28))
			})

			// Quick model chips from probed RuntimeInfo
			if info, ok := rtByID[curRuntime]; ok && info.Models != nil && len(*info.Models) > 0 {
				models := *info.Models
				myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(5), style.Align(style.Center)).Children(func() {
					design.Text(design.PickLocale(zh, "快速选模型：", "Models:"), design.RoleCaption, p, style.TextColor(p.Muted))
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
						myui.ButtonBase().
							Label("agent-edit-model-chip-"+modID).
							Style(
								style.Height(22),
								style.PaddingX(8),
								style.Align(style.Center),
								style.Radius(99),
								style.Background(p.Page),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Hover(style.Background(p.Hover)),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								st.editModel.Set(modID)
								s.Bump()
							}).
							Children(func() {
								design.Text(lbl, design.RoleCaption, p, style.TextColor(p.Ink), style.SingleLine(true))
							})
					}
				})
			}

			// Row 4: Persona & PersonaMode
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					design.Text(design.PickLocale(zh, "人设与系统提示词 (Persona)", "Persona / System Prompt"), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
					design.SegmentedControl([]design.SegmentedOption{
						{ID: string(protocol.PersonaModeAppend), Label: "append", TestLabel: "agent-edit-pmode-append"},
						{ID: string(protocol.PersonaModeReplace), Label: "replace", TestLabel: "agent-edit-pmode-replace"},
						{ID: string(protocol.PersonaModePrompt), Label: "prompt", TestLabel: "agent-edit-pmode-prompt"},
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
						return design.PickLocale(zh, "描述该 Bot 的角色定位、编码规范、回复风格与交接习惯…", "Describe this Bot's role, coding standards, reply style, and handoff rules...")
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
				design.Text(design.PickLocale(zh, "允许调用的 VibeValley MCP 工具集", "Enabled VibeValley MCP Toolsets"), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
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
								design.Text(string(curTS), design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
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
						st.lastActionNotice = design.PickLocale(zh, "已保存 Agent 配置", "Agent configuration saved")
						st.lastActionIsErr = false
						st.mu.Unlock()

						updateAgentProfile(s, st, updated)
						s.Bump()
					})
			})
		})
}
