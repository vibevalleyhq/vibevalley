package agents

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

var fallbackAgentRuntimes = []string{"claude", "codex", "opencode", "antigravity", "kimi", "pi", "vivian"}

func renderAgentConfigForm(
	s *state.App,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	allRuntimes []protocol.RuntimeInfo,
) {

	if st.editDraft.Base().AgentID != ag.Id {
		syncAgentEditor(st, ag)
	}
	cur := st.editDraft.Value()
	curRuntime := cur.Runtime
	curEffort := cur.Effort
	curPersonaMode := cur.PersonaMode
	curEnabled := cur.Enabled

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
				cInp := design.TextField(st.editCode, locales.AgentsHandleEGBackend(), p)
				cInp.Label("agent-edit-code").Style(style.Width(160), style.Height(30))
				dInp := design.TextField(st.editDuty, locales.AgentsDuty(), p)
				dInp.Label("agent-edit-duty").Style(style.Grow(1), style.MinWidth(0), style.Height(30))
				enLabel := locales.SettingsMcpEnabled()
				enTone := design.ButtonSecondary
				if !curEnabled {
					enLabel = locales.CommonDisabled()
					enTone = design.ButtonGhost
				}
				design.ActionButton(enLabel, enTone, p).
					Label("agent-edit-enabled").
					Style(style.Height(30), style.PaddingX(10)).
					OnClick(func() {
						st.editDraft.Update(func(d *agentEditDraft) { d.Enabled = !d.Enabled })
						st.bump(s)
					})
			})

			// Row 2: OAR Runtime selector
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
				design.Text(locales.AgentsOarRuntime(), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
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
								st.editDraft.Update(func(d *agentEditDraft) { d.Runtime = id })
								st.bump(s)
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
				mInp := design.TextField(st.editModel, locales.AgentsModelBlankRuntimeDefault(), p)
				mInp.Label("agent-edit-model").Style(style.Width(220), style.Height(28))

				effortOpts := []design.SegmentedOption{
					{ID: "", Label: locales.AgentsAuto(), TestLabel: "agent-edit-effort-auto"},
					{ID: "low", Label: "low", TestLabel: "agent-edit-effort-low"},
					{ID: "medium", Label: "medium", TestLabel: "agent-edit-effort-medium"},
					{ID: "high", Label: "high", TestLabel: "agent-edit-effort-high"},
				}
				effortSel := myui.NewSignal(max(0, slices.IndexFunc(effortOpts, func(o design.SegmentedOption) bool { return o.ID == curEffort })))
				design.Segmented(effortSel, effortOpts, false, p).OnChange(func() {
					st.editDraft.Update(func(d *agentEditDraft) { d.Effort = effortOpts[effortSel.Peek()].ID })
					st.bump(s)
				})

				wInp := design.TextField(st.editWorkdir, locales.AgentsDefaultWorkdirOptional(), p)
				wInp.Label("agent-edit-workdir").Style(style.Grow(1), style.MinWidth(180), style.Height(28))
			})

			// Quick model chips from probed RuntimeInfo
			if info, ok := rtByID[curRuntime]; ok && info.Models != nil && len(*info.Models) > 0 {
				models := *info.Models
				myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(5), style.Align(style.Center)).Children(func() {
					design.Text(locales.AgentsModels(), design.RoleCaption, p, style.TextColor(p.Muted))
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
								st.bump(s)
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
					design.Text(locales.AgentsPersonaSystemPrompt(), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
					pmodeOpts := []design.SegmentedOption{
						{ID: string(protocol.PersonaModeAppend), Label: "append", TestLabel: "agent-edit-pmode-append"},
						{ID: string(protocol.PersonaModeReplace), Label: "replace", TestLabel: "agent-edit-pmode-replace"},
						{ID: string(protocol.PersonaModePrompt), Label: "prompt", TestLabel: "agent-edit-pmode-prompt"},
					}
					pmodeSel := myui.NewSignal(max(0, slices.IndexFunc(pmodeOpts, func(o design.SegmentedOption) bool { return o.ID == string(curPersonaMode) })))
					design.Segmented(pmodeSel, pmodeOpts, false, p).OnChange(func() {
						if pm, ok := protocol.ParsePersonaMode(pmodeOpts[pmodeSel.Peek()].ID); ok {
							st.editDraft.Update(func(d *agentEditDraft) { d.PersonaMode = pm })
							st.bump(s)
						}
					})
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
						return locales.AgentsDescribeThisBotSRole()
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
				design.Text(locales.AgentsEnabledVibeValleyMCPToolsets(), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
				myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
					for _, ts := range protocol.AllToolsets {
						curTS := ts
						on := slices.Contains(cur.Toolsets, curTS)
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
								st.editDraft.Update(func(d *agentEditDraft) {
									if slices.Contains(d.Toolsets, curTS) {
										d.Toolsets = slices.DeleteFunc(slices.Clone(d.Toolsets), func(t protocol.Toolset) bool { return t == curTS })
									} else {
										next := make([]protocol.Toolset, 0, len(d.Toolsets)+1)
										for _, cand := range protocol.AllToolsets {
											if cand == curTS || slices.Contains(d.Toolsets, cand) {
												next = append(next, cand)
											}
										}
										d.Toolsets = next
									}
								})
								st.bump(s)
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

			// Row 5b: Attached Skills (injected into specialist Crew runs)
			renderAgentSkillsRow(s, p, st, cur.Skills)

			// Row 6: Save button
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End), style.Gap(8)).Children(func() {
				design.ActionButtonWithIcon("check", locales.CommonSave2(), design.ButtonPrimary, p).
					Label("agent-edit-save").
					OnClick(func() {
						draft := st.editDraft.Value()
						updated := ag
						if nm := strings.TrimSpace(draft.Name); nm != "" {
							updated.Name = nm
						}
						if code := strings.TrimSpace(strings.TrimPrefix(draft.Code, "@")); code != "" {
							updated.Code = code
						}
						updated.Duty = strings.TrimSpace(draft.Duty)
						updated.Model = strings.TrimSpace(draft.Model)
						updated.Workdir = strings.TrimSpace(draft.Workdir)
						updated.Persona = strings.TrimSpace(draft.Persona)

						if strings.TrimSpace(draft.Runtime) != "" {
							updated.Runtime = strings.TrimSpace(draft.Runtime)
						}
						updated.Effort = strings.TrimSpace(draft.Effort)
						if draft.PersonaMode != "" {
							updated.PersonaMode = draft.PersonaMode
						}
						updated.Enabled = draft.Enabled
						updated.Toolsets = slices.Clone(draft.Toolsets)
						updated.Skills = slices.Clone(draft.Skills)
						st.lastActionNotice = locales.AgentsAgentConfigurationSaved()
						st.lastActionIsErr = false

						updateAgentProfile(s, st, updated)
						st.bump(s)
					})
			})
		})
}

func renderAgentSkillsRow(s *state.App, p design.Palette, st *Page, selected []string) {
	if len(st.skills) == 0 {
		return
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
		design.Text(locales.ChatSkills(), design.RoleCaption, p, style.TextColor(p.Muted), style.FontWeight(design.FontWeightMedium))
		myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
			for _, sk := range st.skills {
				curID := sk.Id
				label := strings.TrimSpace(sk.Name)
				if label == "" {
					label = curID
				}
				on := slices.ContainsFunc(selected, func(sID string) bool {
					return strings.EqualFold(strings.TrimSpace(sID), curID)
				})
				bg, fg, border := p.Page, p.Muted, p.Line
				if on {
					bg, fg, border = p.Selected, p.Accent, p.Accent
				}
				myui.ButtonBase().
					Label("agent-edit-skill-"+curID).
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
						st.editDraft.Update(func(d *agentEditDraft) {
							if slices.ContainsFunc(d.Skills, func(sID string) bool { return strings.EqualFold(strings.TrimSpace(sID), curID) }) {
								d.Skills = slices.DeleteFunc(slices.Clone(d.Skills), func(sID string) bool { return strings.EqualFold(strings.TrimSpace(sID), curID) })
							} else {
								d.Skills = append(slices.Clone(d.Skills), curID)
							}
						})
						st.bump(s)
					}).
					Children(func() {
						if on {
							design.Icon("check", 10, p.Accent)
						}
						design.Text(label, design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
					})
			}
		})
	})
}
