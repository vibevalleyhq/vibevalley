package agents

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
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

func resolveRuntimeInfo(runtimes []protocol.RuntimeInfo, id string) (protocol.RuntimeInfo, bool) {
	for _, rt := range runtimes {
		if strings.EqualFold(rt.Id, id) {
			return rt, true
		}
	}
	for _, rt := range state.DefaultLocalRuntimes() {
		if strings.EqualFold(rt.Id, id) {
			return rt, true
		}
	}
	return protocol.RuntimeInfo{}, false
}

func runtimeModelCatalog(runtimes []protocol.RuntimeInfo, runtimeID string) []protocol.ModelEntry {
	rt, ok := resolveRuntimeInfo(runtimes, runtimeID)
	if !ok {
		return nil
	}
	out := make([]protocol.ModelEntry, 0, 8)
	seen := make(map[string]bool, 8)
	appendEntries := func(entries []protocol.ModelEntry) {
		for _, m := range entries {
			id := strings.TrimSpace(m.Id)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			if strings.TrimSpace(m.Name) == "" {
				m.Name = id
			}
			out = append(out, m)
		}
	}
	if rt.Models != nil && len(*rt.Models) > 0 {
		appendEntries(*rt.Models)
	}
	if strings.TrimSpace(rt.Settings.DefaultModel) != "" {
		id := strings.TrimSpace(rt.Settings.DefaultModel)
		appendEntries([]protocol.ModelEntry{{Id: id, Name: id}})
	}
	if len(out) == 0 {
		for _, fb := range state.DefaultLocalRuntimes() {
			if strings.EqualFold(fb.Id, runtimeID) && fb.Models != nil {
				appendEntries(*fb.Models)
				break
			}
		}
	}
	return out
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

func effortDisplayLabel(id string, zh bool) string {
	switch strings.ToLower(strings.TrimSpace(id)) {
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
		return id
	}
}

func modelChoiceOptions(models []protocol.ModelEntry, curModel string, zh bool) []design.SelectOption {
	opts := []design.SelectOption{{
		Value: "",
		Label: design.PickLocale(zh, "自动（跟随引擎默认）", "Auto (Runtime Default)"),
	}}
	seen := map[string]bool{"": true}
	for _, m := range models {
		id := strings.TrimSpace(m.Id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		lbl := strings.TrimSpace(m.Name)
		if lbl == "" {
			lbl = id
		}
		if lbl != id {
			lbl = lbl + " (" + id + ")"
		}
		opts = append(opts, design.SelectOption{Value: id, Label: lbl})
	}
	cur := strings.TrimSpace(curModel)
	if cur != "" && !seen[cur] {
		opts = append(opts, design.SelectOption{Value: cur, Label: cur})
	}
	return opts
}

func effortChoiceOptions(efforts []string, curEffort string, zh bool) []design.SegmentedOption {
	opts := make([]design.SegmentedOption, 0, len(efforts)+2)
	opts = append(opts, design.SegmentedOption{
		ID: "", Label: effortDisplayLabel("", zh), TestLabel: "agent-edit-effort-auto",
	})
	seen := map[string]bool{"": true}
	for _, ef := range efforts {
		id := strings.TrimSpace(ef)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		opts = append(opts, design.SegmentedOption{
			ID: id, Label: effortDisplayLabel(id, zh), TestLabel: "agent-edit-effort-" + id,
		})
	}
	if curEffort != "" && !seen[curEffort] {
		opts = append(opts, design.SegmentedOption{
			ID: curEffort, Label: effortDisplayLabel(curEffort, zh), TestLabel: "agent-edit-effort-" + curEffort,
		})
	}
	return opts
}

func workdirChoiceOptions(s *shell.Shell, curWorkdir string, zh bool) []design.SelectOption {
	opts := []design.SelectOption{{
		Value: "",
		Label: design.PickLocale(zh, "默认（跟随当前项目）", "Default (Active Workspace)"),
	}}
	seen := map[string]bool{"": true}
	if s != nil && s.Store != nil && s.Store.Catalog != nil {
		if repos, ok := s.Store.Catalog.Repos(); ok {
			for _, repo := range repos {
				rp := strings.TrimSpace(repo.Path)
				if rp == "" || seen[rp] {
					continue
				}
				seen[rp] = true
				name := strings.TrimSpace(repo.Name)
				if name == "" {
					name = filepath.Base(rp)
				}
				opts = append(opts, design.SelectOption{Value: rp, Label: name, Icon: "folder"})
			}
		}
	}
	cur := strings.TrimSpace(curWorkdir)
	if cur != "" && !seen[cur] {
		opts = append(opts, design.SelectOption{Value: cur, Label: filepath.Base(cur), Icon: "folder"})
	}
	return opts
}

// ensureEditorSynced hydrates st.edit* signals from ag only inside user event
// handlers (never inside render/effect), keeping MyGo signal hygiene spotless.
func ensureEditorSynced(st *Page, ag protocol.Agent) {
	st.mu.Lock()
	if st.editSyncedID != ag.Id {
		syncAgentEditorLocked(st, ag)
	}
	if st.selectedAgentID == "" {
		st.selectedAgentID = ag.Id
	}
	st.mu.Unlock()
}

func buildEditedAgent(st *Page, ag protocol.Agent) protocol.Agent {
	ensureEditorSynced(st, ag)
	updated := ag
	if n := strings.TrimSpace(st.editName.Peek()); n != "" {
		updated.Name = n
	}
	updated.Code = strings.TrimPrefix(strings.TrimSpace(st.editCode.Peek()), "@")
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
	nextToolsets := make([]protocol.Toolset, 0, len(protocol.AllToolsets))
	for _, ts := range protocol.AllToolsets {
		if st.editToolsets[ts] {
			nextToolsets = append(nextToolsets, ts)
		}
	}
	updated.Toolsets = nextToolsets
	st.mu.Unlock()
	return updated
}

func commitAgentConfig(s *shell.Shell, st *Page, ag protocol.Agent, auto bool) {
	zh := s != nil && s.LocaleCode() == "zh"
	updated := buildEditedAgent(st, ag)
	updateAgentProfile(s, st, updated)
	st.mu.Lock()
	if auto {
		st.lastActionNotice = design.PickLocale(zh, "已自动保存", "Saved automatically")
	} else {
		st.lastActionNotice = design.PickLocale(zh, "配置已保存", "Configuration saved")
	}
	st.lastActionIsErr = false
	st.mu.Unlock()
	if s != nil {
		s.MarkDirty()
	}
}

func renderAgentConfigForm(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	runtimes []protocol.RuntimeInfo,
) {
	zh := s != nil && s.LocaleCode() == "zh"
	st.mu.Lock()
	synced := st.editSyncedID == ag.Id
	curRuntime := ag.Runtime
	curEffort := ag.Effort
	curPersonaMode := ag.PersonaMode
	toolsetSnapshot := make(map[protocol.Toolset]bool, len(protocol.AllToolsets))
	if synced {
		if st.editRuntime != "" {
			curRuntime = st.editRuntime
		}
		curEffort = st.editEffort
		curPersonaMode = st.editPersonaMode
		maps.Copy(toolsetSnapshot, st.editToolsets)
	} else {
		list := ag.Toolsets
		if len(list) == 0 {
			list = protocol.ToolsetDefaultsFor(ag.Role)
		}
		for _, ts := range list {
			toolsetSnapshot[ts] = true
		}
	}
	st.mu.Unlock()

	if curPersonaMode == "" {
		curPersonaMode = protocol.PersonaModeAppend
	}
	if len(runtimes) == 0 {
		runtimes = state.DefaultLocalRuntimes()
	}

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(14)).Children(func() {
		renderEngineAndModelCard(s, p, st, ag, runtimes, curRuntime, curEffort, synced, zh)
		renderCapabilitiesCard(s, p, st, ag, toolsetSnapshot, zh)
		renderIdentityAndPersonaCard(s, p, st, ag, curPersonaMode, synced, zh)
	})
}

func renderConfigCardFrame(p design.Palette, header func(), body func()) {
	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.Radius(12),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Overflow(style.Clip),
	).Children(func() {
		if header != nil {
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.Padding(10, 14, 9, 14),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Gap(10),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
				style.Background(p.Side.Alpha(0.45)),
			).Children(header)
		}
		if body != nil {
			body()
		}
	})
}

func renderEngineAndModelCard(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	runtimes []protocol.RuntimeInfo,
	curRuntime, curEffort string,
	synced, zh bool,
) {
	models := runtimeModelCatalog(runtimes, curRuntime)
	curModel := strings.TrimSpace(ag.Model)
	curWorkdir := strings.TrimSpace(ag.Workdir)
	if synced {
		curModel = strings.TrimSpace(st.editModel.Peek())
		curWorkdir = strings.TrimSpace(st.editWorkdir.Peek())
	}
	efforts := resolveEffortLevels(models, curModel)
	modelOpts := modelChoiceOptions(models, curModel, zh)
	effortOpts := effortChoiceOptions(efforts, curEffort, zh)
	workdirOpts := workdirChoiceOptions(s, curWorkdir, zh)

	renderConfigCardFrame(p, func() {
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			design.Text(design.PickLocale(zh, "引擎与模型", "Engine & Model"), design.RoleHeading, p)
			design.Text(design.PickLocale(zh, "点选即生效，切换底层执行引擎、默认模型与推理深度", "Click to switch runtime engine, default model, and reasoning depth immediately"), design.RoleCaption, p, style.TextColor(p.Muted))
		})
	}, func() {
		renderRuntimeEngineGrid(s, p, st, ag, runtimes, curRuntime, zh)
		renderDefaultModelSection(s, p, st, ag, models, modelOpts, curRuntime, curModel, zh)
		renderReasoningEffortRow(s, p, st, ag, effortOpts, curEffort, zh)
		renderDefaultWorkdirRow(s, p, st, ag, workdirOpts, curWorkdir, zh)
	})
}

func renderRuntimeEngineGrid(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	runtimes []protocol.RuntimeInfo,
	curRuntime string,
	zh bool,
) {
	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.Padding(10, 14, 10, 14),
		style.Gap(6),
		style.BorderWidth(0, 0, 1, 0),
		style.BorderColor(p.Line),
	).Children(func() {
		design.Text(design.PickLocale(zh, "执行引擎", "Runtime Engine"), design.RoleMuted, p, style.FontWeight(design.FontWeightMedium))
		const cols = 3
		for i := 0; i < len(runtimes); i += cols {
			end := min(i+cols, len(runtimes))
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
				for j := i; j < end; j++ {
					renderRuntimeEngineOption(s, p, st, ag, runtimes, runtimes[j], curRuntime)
				}
				for range cols - (end - i) {
					myui.Box().Style(style.Grow(1), style.MinWidth(0))
				}
			})
		}
	})
}

func renderRuntimeEngineOption(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	runtimes []protocol.RuntimeInfo,
	rt protocol.RuntimeInfo,
	curRuntime string,
) {
	id := rt.Id
	lbl := rt.Preset.Label
	if lbl == "" {
		lbl = id
	}
	active := strings.EqualFold(curRuntime, id)
	rtReady := rt.Settings.Enabled && rt.Installation.Status == protocol.InstallationStatusAvailable

	bg, border, txtCol := p.Page, p.Line, p.Ink
	if active {
		bg, border = p.Selected, p.Accent
	} else if !rtReady {
		txtCol = p.Muted
	}

	myui.ButtonBase().
		Label("agent-edit-runtime-"+id).
		Style(
			style.Direction(style.Horizontal),
			style.Grow(1),
			style.MinWidth(0),
			style.Height(36),
			style.Padding(0, 10, 0, 10),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Radius(design.DefaultRadii.MD),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			selectAgentRuntime(s, st, ag, runtimes, id)
		}).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(7)).Children(func() {
				design.EngineLogo(id, 18, p)
				design.Text(lbl, design.RoleBody, p, style.FontSize(12.5), style.TextColor(txtCol), style.SingleLine(true))
			})
			if active {
				design.Icon("check", 13, p.Accent)
			} else {
				dotCol := p.Leaf
				if !rtReady {
					dotCol = p.Faint
				}
				design.StatusDot(5.5, dotCol)
			}
		})
}

func selectAgentRuntime(s *shell.Shell, st *Page, ag protocol.Agent, runtimes []protocol.RuntimeInfo, runtimeID string) {
	ensureEditorSynced(st, ag)
	st.mu.Lock()
	st.editRuntime = runtimeID
	st.mu.Unlock()
	if curM := strings.TrimSpace(st.editModel.Peek()); curM != "" {
		nextModels := runtimeModelCatalog(runtimes, runtimeID)
		if !runtimeCatalogContainsModel(nextModels, curM) {
			st.editModel.Set("")
		}
	}
	commitAgentConfig(s, st, ag, true)
}

func runtimeCatalogContainsModel(models []protocol.ModelEntry, modelID string) bool {
	for _, m := range models {
		if strings.EqualFold(m.Id, modelID) {
			return true
		}
	}
	return false
}

func renderDefaultModelSection(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	models []protocol.ModelEntry,
	modelOpts []design.SelectOption,
	curRuntime, curModel string,
	zh bool,
) {
	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.BorderWidth(0, 0, 1, 0),
		style.BorderColor(p.Line),
	).Children(func() {
		design.SettingRow(
			design.PickLocale(zh, "默认模型", "Default Model"),
			design.PickLocale(zh, "留空则跟随所选引擎的默认模型", "Leave empty to follow the engine default"),
			true,
			p,
			func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
					renderInstantSelectMenu(
						st.editModelOpen,
						modelOpts,
						curModel,
						design.PickLocale(zh, "自动（跟随引擎默认）", "Auto"),
						"agent-edit-model",
						design.MenuWidthWide,
						p,
						func(nextID string) {
							ensureEditorSynced(st, ag)
							st.editModel.Set(nextID)
							commitAgentConfig(s, st, ag, true)
						},
					)
					design.IconButton("refresh", "agent-edit-model-refresh", false, p).
						Tooltip(design.PickLocale(zh, "探测最新可用模型", "Probe available models")).
						OnClick(func() {
							refreshAgentRuntimeAsync(s, st, curRuntime)
						})
				})
			},
		)
		if len(models) > 0 {
			renderModelQuickPickRow(s, p, st, ag, models, curModel, zh)
		}
	})
}

func renderModelQuickPickRow(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	models []protocol.ModelEntry,
	curModel string,
	zh bool,
) {
	shown := models
	if len(shown) > 6 {
		shown = shown[:6]
	}
	myui.Row().Style(
		style.Width(style.Percent(100)),
		style.Padding(0, 16, 10, 16),
		style.Wrap(true),
		style.Gap(6),
		style.Align(style.Center),
	).Children(func() {
		design.Text(design.PickLocale(zh, "常用：", "Quick pick:"), design.RoleCaption, p, style.TextColor(p.Faint))
		for _, m := range shown {
			renderModelQuickPickChip(s, p, st, ag, m, curModel)
		}
	})
}

func renderModelQuickPickChip(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	m protocol.ModelEntry,
	curModel string,
) {
	modID := m.Id
	modLbl := m.Name
	if modLbl == "" {
		modLbl = modID
	}
	selected := strings.EqualFold(curModel, modID)
	bg, border, fg := p.Page, p.Line, p.Muted
	if selected {
		bg, border, fg = p.Selected, p.Accent, p.Ink
	}
	myui.ButtonBase().
		Label("agent-edit-model-chip-"+modID).
		Style(
			style.Direction(style.Horizontal),
			style.Height(24),
			style.Padding(0, 9, 0, 9),
			style.Gap(4),
			style.Align(style.Center),
			style.Radius(999),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			ensureEditorSynced(st, ag)
			if strings.EqualFold(st.editModel.Peek(), modID) {
				st.editModel.Set("")
			} else {
				st.editModel.Set(modID)
			}
			commitAgentConfig(s, st, ag, true)
		}).
		Children(func() {
			if selected {
				design.Icon("check", 10.5, p.Accent)
			}
			design.Text(modLbl, design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
		})
}

func renderReasoningEffortRow(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	effortOpts []design.SegmentedOption,
	curEffort string,
	zh bool,
) {
	design.SettingRow(
		design.PickLocale(zh, "推理强度", "Reasoning Effort"),
		design.PickLocale(zh, "复杂架构与排错任务建议选「高」", "Use High for complex architecture or debugging tasks"),
		false,
		p,
		func() {
			design.SegmentedControl(effortOpts, curEffort, func(next string) {
				ensureEditorSynced(st, ag)
				st.mu.Lock()
				st.editEffort = next
				st.mu.Unlock()
				commitAgentConfig(s, st, ag, true)
			}, p)
		},
	)
}

func renderDefaultWorkdirRow(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	workdirOpts []design.SelectOption,
	curWorkdir string,
	zh bool,
) {
	design.SettingRow(
		design.PickLocale(zh, "默认工作目录", "Default Working Directory"),
		design.PickLocale(zh, "队友开工时默认进入的代码仓库", "Repository path used when this teammate starts work"),
		true,
		p,
		func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
				renderInstantSelectMenu(
					st.editWorkdirOpen,
					workdirOpts,
					curWorkdir,
					design.PickLocale(zh, "默认（跟随当前项目）", "Default"),
					"agent-edit-workdir",
					design.MenuWidthWide,
					p,
					func(nextPath string) {
						ensureEditorSynced(st, ag)
						st.editWorkdir.Set(nextPath)
						commitAgentConfig(s, st, ag, true)
					},
				)
				design.IconButton("folder", "agent-edit-workdir-pick", false, p).
					Tooltip(design.PickLocale(zh, "选择本地文件夹", "Choose local folder")).
					OnClick(func() { pickAgentWorkdirAsync(s, st, ag, zh) })
			})
		},
	)
}

func pickAgentWorkdirAsync(s *shell.Shell, st *Page, ag protocol.Agent, zh bool) {
	if s == nil {
		return
	}
	s.RunBackground("agent-pick-workdir", func(_ context.Context) {
		picked, err := platform.PickFolder(design.PickLocale(zh, "选择队友默认工作目录", "Choose teammate working directory"))
		if err != nil || strings.TrimSpace(picked) == "" {
			return
		}
		s.UpdateOnMain(func() {
			ensureEditorSynced(st, ag)
			st.editWorkdir.Set(strings.TrimSpace(picked))
			commitAgentConfig(s, st, ag, true)
		})
	})
}

func renderInstantSelectMenu(
	open *myui.Signal[bool],
	options []design.SelectOption,
	current string,
	placeholder string,
	testLabel string,
	width float32,
	p design.Palette,
	onPick func(value string),
) {
	display := placeholder
	for _, opt := range options {
		if strings.EqualFold(opt.Value, current) {
			display = opt.Label
			break
		}
	}
	menu := design.Menu(open, p)
	menu.Trigger.Label(testLabel).Style(
		style.Direction(style.Horizontal),
		style.Width(width),
		style.Height(30),
		style.Padding(0, 9, 0, 10),
		style.Gap(6),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
		style.Radius(design.DefaultRadii.MD),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Hover(style.BorderColor(p.Faint)),
		style.Cursor(style.CursorPointer),
	).Children(func() {
		design.Text(display, design.RoleBody, p, style.FontSize(12.5), style.SingleLine(true), style.Grow(1))
		design.Icon("chevronDown", 11.5, p.Muted)
	})
	menu.Popup(width, func() {
		for _, opt := range options {
			curOpt := opt
			menu.OptionItem(strings.EqualFold(curOpt.Value, current), curOpt.Label, func() {
				if onPick != nil {
					onPick(curOpt.Value)
				}
			})
		}
	})
}

type toolsetCardMeta struct {
	ts    protocol.Toolset
	icon  string
	title string
	desc  string
}

type toolsetPreset struct {
	id       string
	label    string
	toolsets []protocol.Toolset
}

type personaStyleChip struct {
	id    string
	label string
	rule  string
}

func toolsetCatalog(zh bool) []toolsetCardMeta {
	return []toolsetCardMeta{
		{
			ts:    protocol.ToolsetRepo,
			icon:  "branch",
			title: design.PickLocale(zh, "代码仓库", "Code Repository"),
			desc:  design.PickLocale(zh, "读写代码、跑测试与查看 Diff", "Read/write code, run tests & inspect diffs"),
		},
		{
			ts:    protocol.ToolsetIssue,
			icon:  "issues",
			title: design.PickLocale(zh, "工单看板", "Issue Board"),
			desc:  design.PickLocale(zh, "查看、领取并推进看板工单", "View, claim & advance board issues"),
		},
		{
			ts:    protocol.ToolsetChannel,
			icon:  "chat",
			title: design.PickLocale(zh, "频道对话", "Channel Chat"),
			desc:  design.PickLocale(zh, "在频道中被 @ 提及并参与讨论", "Respond when @mentioned in channels"),
		},
		{
			ts:    protocol.ToolsetMemory,
			icon:  "memory",
			title: design.PickLocale(zh, "长期记忆", "Long-Term Memory"),
			desc:  design.PickLocale(zh, "读取与沉淀跨会话项目经验", "Recall & store cross-session knowledge"),
		},
		{
			ts:    protocol.ToolsetNote,
			icon:  "notes",
			title: design.PickLocale(zh, "笔记与知识库", "Workspace Notes"),
			desc:  design.PickLocale(zh, "查阅与编辑项目文档和笔记", "Read & edit workspace docs and notes"),
		},
		{
			ts:    protocol.ToolsetSession,
			icon:  "terminal",
			title: design.PickLocale(zh, "会话与编排", "Sessions"),
			desc:  design.PickLocale(zh, "查看与协同其他运行中的会话", "Inspect & coordinate running sessions"),
		},
		{
			ts:    protocol.ToolsetCron,
			icon:  "clock",
			title: design.PickLocale(zh, "定时任务", "Scheduled Jobs"),
			desc:  design.PickLocale(zh, "创建和管理周期性自动化任务", "Create & manage recurring tasks"),
		},
		{
			ts:    protocol.ToolsetResource,
			icon:  "folder",
			title: design.PickLocale(zh, "工作区资源", "Resources"),
			desc:  design.PickLocale(zh, "读取项目文件与工作区附件", "Access project files & attachments"),
		},
		{
			ts:    protocol.ToolsetMedia,
			icon:  "media",
			title: design.PickLocale(zh, "图像与语音", "Media Generation"),
			desc:  design.PickLocale(zh, "生成图像或合成语音素材", "Generate images & synthesize speech"),
		},
		{
			ts:    protocol.ToolsetLibrary,
			icon:  "catalog",
			title: design.PickLocale(zh, "素材库", "Media Library"),
			desc:  design.PickLocale(zh, "检索与管理已有媒体素材", "Browse & manage saved media items"),
		},
	}
}

func toolsetPresets(zh bool) []toolsetPreset {
	return []toolsetPreset{
		{
			id:    "dev",
			label: design.PickLocale(zh, "研发标配", "Dev Standard"),
			toolsets: []protocol.Toolset{
				protocol.ToolsetRepo, protocol.ToolsetIssue, protocol.ToolsetChannel,
				protocol.ToolsetMemory, protocol.ToolsetNote, protocol.ToolsetResource,
			},
		},
		{
			id:    "collab",
			label: design.PickLocale(zh, "协作顾问", "Collaborator"),
			toolsets: []protocol.Toolset{
				protocol.ToolsetChannel, protocol.ToolsetIssue, protocol.ToolsetMemory,
				protocol.ToolsetNote, protocol.ToolsetSession,
			},
		},
		{
			id:    "readonly",
			label: design.PickLocale(zh, "精简轻装", "Lightweight"),
			toolsets: []protocol.Toolset{
				protocol.ToolsetNote, protocol.ToolsetMemory, protocol.ToolsetIssue, protocol.ToolsetResource,
			},
		},
	}
}

func personaStyleChips(zh bool) []personaStyleChip {
	return []personaStyleChip{
		{
			id:    "test-first",
			label: design.PickLocale(zh, "改完必跑测试", "Verify with tests"),
			rule:  design.PickLocale(zh, "修改代码后必须运行相关测试并通过再回复。", "Always run relevant tests before replying."),
		},
		{
			id:    "concise",
			label: design.PickLocale(zh, "简洁直给", "Concise"),
			rule:  design.PickLocale(zh, "回答保持简洁直接，优先给结论和关键变更。", "Keep replies concise and direct with conclusions first."),
		},
		{
			id:    "plan-first",
			label: design.PickLocale(zh, "先给方案再动手", "Plan first"),
			rule:  design.PickLocale(zh, "遇到架构或大改动时先给出简要方案，确认后再修改。", "Present a brief plan before making broad architectural edits."),
		},
		{
			id:    "zh-reply",
			label: design.PickLocale(zh, "中文回复", "Reply in Chinese"),
			rule:  design.PickLocale(zh, "默认使用简体中文交流，代码标识符保持原文。", "Reply in Simplified Chinese while keeping code identifiers verbatim."),
		},
	}
}

func renderCapabilitiesCard(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	toolsetSnapshot map[protocol.Toolset]bool,
	zh bool,
) {
	items := toolsetCatalog(zh)
	enabledCount := 0
	for _, item := range items {
		if toolsetSnapshot[item.ts] {
			enabledCount++
		}
	}

	applyPreset := func(set []protocol.Toolset) {
		ensureEditorSynced(st, ag)
		st.mu.Lock()
		st.editToolsets = make(map[protocol.Toolset]bool, len(protocol.AllToolsets))
		for _, ts := range set {
			st.editToolsets[ts] = true
		}
		st.mu.Unlock()
		commitAgentConfig(s, st, ag, true)
	}

	renderConfigCardFrame(p, func() {
		myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
			design.Text(design.PickLocale(zh, "能力与工具权限", "Capabilities & Toolsets"), design.RoleHeading, p)
			design.CountPill(fmt.Sprintf("%d/%d", enabledCount, len(items)), enabledCount > 0, p)
		})
		myui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(5)).Children(func() {
			for _, preset := range toolsetPresets(zh) {
				curPreset := preset
				isMatch := len(curPreset.toolsets) == enabledCount
				if isMatch {
					for _, ts := range curPreset.toolsets {
						if !toolsetSnapshot[ts] {
							isMatch = false
							break
						}
					}
				}
				bg := p.Elevated
				border := p.Line
				fg := p.Muted
				if isMatch {
					bg = p.Selected
					border = p.Accent
					fg = p.Ink
				}
				myui.ButtonBase().
					Label("agent-preset-"+curPreset.id).
					Style(
						style.Height(24),
						style.Padding(0, 8, 0, 8),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(999),
						style.Background(bg),
						style.BorderWidth(1),
						style.BorderColor(border),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						applyPreset(curPreset.toolsets)
					}).
					Children(func() {
						design.Text(curPreset.label, design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
					})
			}
			myui.ButtonBase().
				Label("agent-preset-all").
				Style(
					style.Height(24),
					style.Padding(0, 8, 0, 8),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(999),
					style.Hover(style.Background(p.Hover)),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					applyPreset(protocol.AllToolsets)
				}).
				Children(func() {
					design.Text(design.PickLocale(zh, "全选", "All"), design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
				})
			myui.ButtonBase().
				Label("agent-preset-none").
				Style(
					style.Height(24),
					style.Padding(0, 8, 0, 8),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(999),
					style.Hover(style.Background(p.Hover)),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					applyPreset(nil)
				}).
				Children(func() {
					design.Text(design.PickLocale(zh, "清空", "None"), design.RoleCaption, p, style.TextColor(p.Faint), style.SingleLine(true))
				})
		})
	}, func() {
		// 2-column aligned tactile checkbox card grid.
		myui.Column().Style(style.Width(style.Percent(100)), style.Padding(10, 14, 12, 14), style.Gap(6)).Children(func() {
			for i := 0; i < len(items); i += 2 {
				myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
					for j := i; j < min(i+2, len(items)); j++ {
						item := items[j]
						checked := toolsetSnapshot[item.ts]
						bg := p.Page
						border := p.Line
						iconCol := p.Muted
						if checked {
							bg = p.Selected
							border = p.Accent.Alpha(0.45)
							iconCol = p.Accent
						}
						myui.ButtonBase().
							Label("agent-edit-toolset-"+string(item.ts)).
							Style(
								style.Direction(style.Horizontal),
								style.Grow(1),
								style.MinWidth(0),
								style.Padding(8, 10, 8, 10),
								style.Gap(9),
								style.Align(style.Start),
								style.Radius(10),
								style.Background(bg),
								style.BorderWidth(1),
								style.BorderColor(border),
								style.Hover(style.Background(p.Hover)),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								ensureEditorSynced(st, ag)
								st.mu.Lock()
								st.editToolsets[item.ts] = !st.editToolsets[item.ts]
								st.mu.Unlock()
								commitAgentConfig(s, st, ag, true)
							}).
							Children(func() {
								myui.Box().Style(style.PaddingTop(1), style.NoShrink(true)).Children(func() {
									design.TaskMark(p, checked)
								})
								myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
									myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
										design.Icon(item.icon, 13.5, iconCol)
										design.Text(item.title, design.RoleBody, p, style.FontSize(12.5), style.FontWeight(design.FontWeightMedium), style.SingleLine(true))
									})
									design.Text(item.desc, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
								})
							})
					}
					if i+1 >= len(items) {
						myui.Box().Style(style.Grow(1), style.MinWidth(0))
					}
				})
			}
		})
	})
}

func renderIdentityAndPersonaCard(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	curPersonaMode protocol.PersonaMode,
	synced, zh bool,
) {
	nameSig, codeSig, dutySig, personaSig := st.editName, st.editCode, st.editDuty, st.editPersona
	personaVal := ag.Persona
	if synced {
		personaVal = st.editPersona.Peek()
	} else {
		nameSig = myui.NewSignal(ag.Name)
		codeSig = myui.NewSignal(ag.Code)
		dutySig = myui.NewSignal(ag.Duty)
		personaSig = myui.NewSignal(ag.Persona)
	}
	isDirty := func() bool {
		if !synced {
			return false
		}
		if strings.TrimSpace(st.editName.Get()) != strings.TrimSpace(ag.Name) {
			return true
		}
		if strings.TrimPrefix(strings.TrimSpace(st.editCode.Get()), "@") != strings.TrimPrefix(strings.TrimSpace(ag.Code), "@") {
			return true
		}
		if strings.TrimSpace(st.editDuty.Get()) != strings.TrimSpace(ag.Duty) {
			return true
		}
		return strings.TrimSpace(st.editPersona.Get()) != strings.TrimSpace(ag.Persona)
	}

	renderConfigCardFrame(p, func() {
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			design.Text(design.PickLocale(zh, "身份与人设", "Identity & Persona"), design.RoleHeading, p)
			design.Text(design.PickLocale(zh, "自定义名称、@提及代号与协作工作风格", "Customize display name, @mention handle, and working style"), design.RoleCaption, p, style.TextColor(p.Muted))
		})
		myui.Dynamic(func() {
			saveTone := design.ButtonSecondary
			if isDirty() {
				saveTone = design.ButtonPrimary
			}
			design.ActionButton(locales.CommonSave(), saveTone, p).
				Label("agent-edit-save").
				OnClick(func() {
					if !synced {
						ensureEditorSynced(st, ag)
						st.editName.Set(nameSig.Peek())
						st.editCode.Set(codeSig.Peek())
						st.editDuty.Set(dutySig.Peek())
						st.editPersona.Set(personaSig.Peek())
					}
					commitAgentConfig(s, st, ag, false)
				})
		})
	}, func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.Padding(12, 14, 14, 14), style.Gap(10)).Children(func() {
			// Name + @handle row.
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
					design.Text(design.PickLocale(zh, "队友名称", "Display Name"), design.RoleCaption, p, style.TextColor(p.Muted))
					nInp := design.TextField(nameSig, locales.AgentsTeammateName(), p)
					nInp.Label("agent-edit-name").Style(style.Width(style.Percent(100)), style.Height(32))
				})
				myui.Column().Style(style.Width(190), style.NoShrink(true), style.Gap(4)).Children(func() {
					design.Text(design.PickLocale(zh, "@ 提及代号", "@Mention Handle"), design.RoleCaption, p, style.TextColor(p.Muted))
					cInp := design.TextField(codeSig, design.PickLocale(zh, "如 backend / review", "e.g. backend"), p)
					cInp.Label("agent-edit-code").Style(style.Width(style.Percent(100)), style.Height(32))
				})
			})

			// Duty row.
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
				design.Text(design.PickLocale(zh, "职责简介", "Duty Summary"), design.RoleCaption, p, style.TextColor(p.Muted))
				dInp := design.TextField(dutySig, locales.AgentsDutyDescription(), p)
				dInp.Label("agent-edit-duty").Style(style.Width(style.Percent(100)), style.Height(32))
			})

			// Persona mode row.
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.PaddingTop(2),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Gap(10),
			).Children(func() {
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					design.Text(design.PickLocale(zh, "系统提示词与风格", "Persona & Style Rules"), design.RoleBody, p, style.FontSize(12.5), style.FontWeight(design.FontWeightMedium))
					design.Text(design.PickLocale(zh, "点选快捷风格标签或补充自由指令", "Toggle quick style rules or write custom instructions"), design.RoleCaption, p, style.TextColor(p.Muted))
				})
				design.SegmentedControl([]design.SegmentedOption{
					{ID: string(protocol.PersonaModeAppend), Label: design.PickLocale(zh, "追加", "Append"), TestLabel: "agent-edit-pmode-append"},
					{ID: string(protocol.PersonaModeReplace), Label: design.PickLocale(zh, "替换", "Replace"), TestLabel: "agent-edit-pmode-replace"},
					{ID: string(protocol.PersonaModePrompt), Label: design.PickLocale(zh, "提示词", "Prompt"), TestLabel: "agent-edit-pmode-prompt"},
				}, string(curPersonaMode), func(next string) {
					ensureEditorSynced(st, ag)
					st.mu.Lock()
					st.editPersonaMode = protocol.PersonaMode(next)
					st.mu.Unlock()
					commitAgentConfig(s, st, ag, true)
				}, p)
			})

			// Quick one-click style chips.
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				for _, chip := range personaStyleChips(zh) {
					curChip := chip
					active := strings.Contains(personaVal, curChip.rule)
					bg := p.Page
					border := p.Line
					fg := p.Muted
					if active {
						bg = p.Selected
						border = p.Accent
						fg = p.Ink
					}
					myui.ButtonBase().
						Label("agent-style-chip-"+curChip.id).
						Style(
							style.Direction(style.Horizontal),
							style.Height(25),
							style.Padding(0, 9, 0, 9),
							style.Gap(5),
							style.Align(style.Center),
							style.Radius(999),
							style.Background(bg),
							style.BorderWidth(1),
							style.BorderColor(border),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							ensureEditorSynced(st, ag)
							cur := strings.TrimSpace(st.editPersona.Peek())
							if strings.Contains(cur, curChip.rule) {
								next := strings.ReplaceAll(cur, curChip.rule, "")
								lines := make([]string, 0, 4)
								for ln := range strings.SplitSeq(next, "\n") {
									if trimmed := strings.TrimSpace(ln); trimmed != "" {
										lines = append(lines, trimmed)
									}
								}
								st.editPersona.Set(strings.Join(lines, "\n"))
							} else {
								if cur == "" {
									st.editPersona.Set(curChip.rule)
								} else {
									st.editPersona.Set(cur + "\n" + curChip.rule)
								}
							}
							commitAgentConfig(s, st, ag, true)
						}).
						Children(func() {
							if active {
								design.Icon("check", 10.5, p.Accent)
							} else {
								design.Icon("add", 10.5, p.Faint)
							}
							design.Text(curChip.label, design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
						})
				}
			})

			myui.Box().Style(
				style.Width(style.Percent(100)),
				style.Padding(8, 10, 8, 10),
				style.Radius(design.DefaultRadii.MD),
				style.Background(p.Page),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
			).Children(func() {
				pIn := design.HeadlessTextArea(personaSig)
				pIn.Lines(3, 6)
				pIn.Label("agent-edit-persona")
				pIn.Placeholder(func() string {
					return design.PickLocale(zh, "输入自定义人设、代码风格规范或协作要求…", "Custom persona, coding style, or collaboration rules...")
				})
				pIn.Style(
					style.Width(style.Percent(100)),
					design.FontSans(),
					style.FontSize(12.5),
					style.TextColor(p.Ink),
				)
			})

			myui.Show(isDirty, func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					design.Text(design.PickLocale(zh, "名称、代号或提示词有未保存的文本更改", "Unsaved text edits in name, handle, or persona"), design.RoleCaption, p, style.TextColor(p.WarnInk))
					design.ActionButton(design.PickLocale(zh, "还原", "Reset"), design.ButtonGhost, p).OnClick(func() {
						st.mu.Lock()
						syncAgentEditorLocked(st, ag)
						st.mu.Unlock()
						s.MarkDirty()
					})
				})
			})
		})
	})
}
