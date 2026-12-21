package agents

import (
	"context"
	"encoding/json"
	"fmt"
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
)

func renderAgentCreateCard(s *shell.Shell, p design.Palette, st *Page, chosenRuntime string, runtimes []protocol.RuntimeInfo) {
	title := locales.AgentsNewWorkerTeammate()
	myui.Column().
		Label("agent-create-card").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(16),
			style.Gap(12),
			style.Radius(12),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.Text(title, design.RoleHeading, p)
				design.IconButton("close", locales.AgentsCancelCreate(), false, p).OnClick(func() {
					st.mu.Lock()
					st.createOpen = false
					st.mu.Unlock()
					s.MarkDirty()
				})
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
				nameInp := design.TextField(st.createName, locales.AgentsTeammateName(), p)
				nameInp.Label("agent-create-name").Style(style.Width(220), style.Height(30))
				dutyInp := design.TextField(st.createDuty, locales.AgentsDutyDescription(), p)
				dutyInp.Label("agent-create-duty").Style(style.Grow(1), style.MinWidth(0), style.Height(30))
			})
			missingName := func() bool { return strings.TrimSpace(st.createName.Get()) == "" }
			myui.Show(missingName, func() {
				design.Text(locales.AgentsNameRequired(), design.RoleMuted, p, style.TextColor(p.WarnInk)).Label("agent-create-required")
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				if len(runtimes) > 0 {
					opts := make([]design.SegmentedOption, 0, min(len(runtimes), 5))
					for i := range min(len(runtimes), 5) {
						rt := runtimes[i]
						opts = append(opts, design.SegmentedOption{ID: rt.Id, Label: rt.Preset.Label, TestLabel: "Create Runtime " + rt.Id})
					}
					design.SegmentedControl(opts, chosenRuntime, func(next string) {
						st.mu.Lock()
						st.createRuntime = next
						st.mu.Unlock()
						s.MarkDirty()
					}, p)
				} else {
					myui.Box()
				}
				design.ActionButton(locales.AgentsCreateTeammate(), design.ButtonPrimary, p).Disabled(missingName).OnClick(func() {
					name := strings.TrimSpace(st.createName.Peek())
					if name == "" {
						return
					}
					duty := strings.TrimSpace(st.createDuty.Peek())
					createNewAgent(s, st, name, duty, chosenRuntime)
					s.MarkDirty()
				})
			})
		})
}

func renderTemplatesGallerySection(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	matched []protocol.AgentTemplate,
	visible []protocol.AgentTemplate,
	expanded bool,
	category string,
	runtimes []protocol.RuntimeInfo,
) {
	toggleText := locales.AgentsShowTemplates()
	toggleIcon := "chevronRight"
	if expanded {
		toggleText = locales.AgentsHideTemplates()
		toggleIcon = "chevronDown"
	}

	myui.Column().
		Label("agents-templates-gallery").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(18),
			style.Gap(14),
			style.Radius(12),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Justify(style.SpaceBetween), style.Gap(12)).Children(func() {
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						design.Text(locales.AgentsReadyToUseTemplates(), design.RoleHeading, p)
						design.CountPill(strconv.Itoa(len(matched)), false, p)
					})
					design.Text(locales.AgentsPickATemplateBy(), design.RoleMuted, p)
				})

				myui.ButtonBase().
					Label("Close Templates Gallery").
					Style(
						style.Direction(style.Horizontal),
						style.Height(26),
						style.PaddingX(8),
						style.Gap(4),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Radius(design.DefaultRadii.MD),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						st.mu.Lock()
						st.templatesOpen = !st.templatesOpen
						st.mu.Unlock()
						s.MarkDirty()
					}).
					Children(func() {
						design.Icon(toggleIcon, 11.5, p.Muted)
						design.Text(toggleText, design.RoleMuted, p, style.TextColor(p.Ink), style.SingleLine(true))
					})
			})

			if !expanded {
				return
			}

			// Category segmented bar
			counts := map[protocol.TemplateCategory]int{}
			for _, tpl := range matched {
				counts[templateCategoryOf(tpl)]++
			}
			design.SegmentedControl([]design.SegmentedOption{
				{ID: "all", Label: locales.CommonAll(), TestLabel: "Tpl All", Count: len(matched)},
				{ID: string(protocol.TemplateCategoryEngineering), Label: locales.AgentsEngineering(), TestLabel: "Tpl Engineering", Count: counts[protocol.TemplateCategoryEngineering]},
				{ID: string(protocol.TemplateCategoryProduct), Label: locales.AgentsProduct(), TestLabel: "Tpl Product", Count: counts[protocol.TemplateCategoryProduct]},
				{ID: string(protocol.TemplateCategoryResearch), Label: locales.AgentsResearch(), TestLabel: "Tpl Research", Count: counts[protocol.TemplateCategoryResearch]},
			}, category, func(next string) {
				st.mu.Lock()
				st.templateCategory = next
				st.mu.Unlock()
				s.MarkDirty()
			}, p)

			// 3-column template card rows
			for idx := 0; idx < len(visible); idx += 3 {
				myui.Row().Style(style.Width(style.Percent(100)), style.Gap(12), style.Align(style.Stretch)).Children(func() {
					for col := range 3 {
						if idx+col >= len(visible) {
							myui.Box().Style(style.Grow(1), style.MinWidth(0))
							continue
						}
						tpl := visible[idx+col]
						renderTemplateCard(s, p, st, tpl, runtimes)
					}
				})
			}
		})
}

func renderTemplateCard(s *shell.Shell, p design.Palette, st *Page, tpl protocol.AgentTemplate, runtimes []protocol.RuntimeInfo) {
	avatarHint := "avatar-" + tpl.Id
	if tpl.Look.Avatar != nil && *tpl.Look.Avatar != "" {
		avatarHint = *tpl.Look.Avatar
	}
	targetRuntime := tpl.Runtime
	if targetRuntime == "" && len(runtimes) > 0 {
		targetRuntime = runtimes[0].Id
	}

	myui.Column().
		Label("template-card-"+tpl.Id).
		Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Padding(14),
			style.Gap(10),
			style.Justify(style.SpaceBetween),
			style.Radius(12),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
					design.AgentAvatar(tpl.Name, avatarHint, 34, p)
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						design.Text(tpl.Name, design.RoleHeading, p, style.SingleLine(true))
						if tpl.Style != nil && *tpl.Style != "" {
							design.Text(*tpl.Style, design.RoleCaption, p, style.SingleLine(true))
						}
					})
				})

				design.Text(tpl.Duty, design.RoleMuted, p)

				if len(tpl.Tags) > 0 {
					myui.Row().Style(style.Wrap(true), style.Gap(4)).Children(func() {
						for i := range min(len(tpl.Tags), 3) {
							design.Tag(tpl.Tags[i], design.TagToneNeutral, p)
						}
					})
				}
			})

			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.Text(targetRuntime, design.RoleCaption, p, style.SingleLine(true))
				tplCopy := tpl
				installedID, installing := st.installedAgentForTemplate(tpl.Id)
				switch {
				case installing:
					zh := s == nil || s.Locale != protocol.LocaleEn
					design.TagWithIcon("wait", design.PickLocale(zh, "安装中…", "Installing..."), design.TagToneWait, p).
						Label("Installing Template " + tpl.Id)
				case installedID != "":
					myui.ButtonBase().
						Label("Inspect Template "+tpl.Id).
						Style(
							style.Direction(style.Horizontal),
							style.Height(26),
							style.PaddingX(10),
							style.Gap(5),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Radius(design.DefaultRadii.MD),
							style.Background(p.Selected),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							st.LocateAgent(s, installedID)
						}).
						Children(func() {
							design.Icon("check", 11, p.Leaf)
							design.Text(locales.AgentsAddedView(), design.RoleMuted, p, style.TextColor(p.Ink), style.SingleLine(true))
						})
				default:
					myui.ButtonBase().
						Label("Adopt Template "+tpl.Id).
						Style(
							style.Height(26),
							style.PaddingX(10),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Radius(design.DefaultRadii.MD),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							adoptAgentTemplate(s, st, tplCopy, targetRuntime)
							s.MarkDirty()
						}).
						Children(func() {
							design.Text(locales.AgentsCreateDirect(), design.RoleMuted, p, style.TextColor(p.Ink), style.SingleLine(true))
						})
				}
			})
		})
}

func renderAgentCodeMono(code string, p design.Palette) {
	if code == "" {
		return
	}
	design.Text(code, design.RoleCode, p, style.TextColor(p.Muted), style.SingleLine(true))
}

func agentAvatarHint(ag protocol.Agent) string {
	if ag.Look.Avatar != nil && *ag.Look.Avatar != "" {
		return *ag.Look.Avatar
	}
	switch strings.ToLower(ag.Runtime) {
	case "claude":
		return "avatar-architect"
	case "codex":
		return "avatar-reviewer"
	case "opencode":
		return "avatar-fullstack"
	case "vivian":
		return "avatar-orchestrator"
	case "grok", "dsh":
		return "avatar-backend"
	case "kimi":
		return "avatar-frontend"
	case "antigravity":
		return "avatar-scout"
	default:
		return ag.Code
	}
}

// --- #011 Natural-Language Teammate Capability Labels ---

type CapabilityTag struct {
	Label string
	Tone  design.TagTone
}

var toolsetCapLabels = map[protocol.Toolset][2]string{
	protocol.ToolsetIssue:  {"管理工单", "Manages issues"},
	protocol.ToolsetNote:   {"读写笔记", "Edits notes"},
	protocol.ToolsetMedia:  {"多媒体创作", "Media creation"},
	protocol.ToolsetCron:   {"定时巡检", "Scheduled runs"},
	protocol.ToolsetMemory: {"长期记忆", "Long-term memory"},
}

func CapabilityLabels(zh bool, ag protocol.Agent) []CapabilityTag {
	var out []CapabilityTag
	add := func(zhLbl, enLbl string, tone design.TagTone) {
		lbl := design.PickLocale(zh, zhLbl, enLbl)
		for _, existing := range out {
			if existing.Label == lbl {
				return
			}
		}
		out = append(out, CapabilityTag{Label: lbl, Tone: tone})
	}
	hay := strings.ToLower(ag.Name + " " + ag.Duty + " " + strings.Join(ag.Tags, " "))
	readOnly := strings.Contains(hay, "read-only") || strings.Contains(hay, "readonly") ||
		strings.Contains(hay, "只读") || strings.Contains(hay, "审查") || strings.Contains(hay, "review")
	for _, d := range ag.DisallowedTools {
		dl := strings.ToLower(d)
		if strings.Contains(dl, "write") || strings.Contains(dl, "edit") || strings.Contains(dl, "bash") || strings.Contains(dl, "shell") {
			readOnly = true
			break
		}
	}
	if readOnly {
		add("仅只读审查", "Read-only review", design.TagToneInfo)
	} else {
		add("可改代码", "Can edit code", design.TagToneOk)
	}
	if strings.Contains(hay, "web") || strings.Contains(hay, "research") || strings.Contains(hay, "scout") ||
		strings.Contains(hay, "search") || strings.Contains(hay, "调研") || strings.Contains(hay, "联网") || strings.Contains(hay, "检索") {
		add("可联网检索", "Web research", design.TagToneInfo)
	}
	for _, ts := range ag.Toolsets {
		if pair, ok := toolsetCapLabels[ts]; ok {
			add(pair[0], pair[1], design.TagToneNeutral)
		}
		if len(out) >= 3 {
			break
		}
	}
	if len(out) > 3 {
		return out[:3]
	}
	return out
}

func renderAgentCapabilityPills(s *shell.Shell, p design.Palette, ag protocol.Agent) {
	caps := CapabilityLabels((s == nil || s.Locale != protocol.LocaleEn), ag)
	if len(caps) == 0 {
		return
	}
	myui.Row().Label("agent-caps-"+ag.Id).Style(style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
		for _, c := range caps {
			design.Tag(c.Label, c.Tone, p)
		}
	})
}

// --- #058 Optimistic Template Adoption & #067 Delete Agent 8s Undo ---

func agentRowUXState(st *Page, agentID string) (installing, highlighted bool) {
	st.mu.Lock()
	installing, highlighted = st.installingAgentIDs[agentID], st.highlightedAgentID == agentID
	st.mu.Unlock()
	return installing, highlighted
}

func renderAgentStatusTag(s *shell.Shell, p design.Palette, st *Page, agentID string) {
	installing, highlighted := agentRowUXState(st, agentID)
	zh := (s == nil || s.Locale != protocol.LocaleEn)
	if installing {
		design.TagWithIcon("wait", design.PickLocale(zh, "安装中…", "Installing..."), design.TagToneWait, p).Label("agent-installing-" + agentID)
		return
	}
	if highlighted {
		design.Tag(design.PickLocale(zh, "刚添加", "Ready"), design.TagToneOk, p).Label("agent-highlighted-" + agentID)
	}
}

func (st *Page) installedAgentForTemplateLocked(tplID string) string {
	var fallback string
	for _, ag := range st.agents {
		if st.installingAgentIDs[ag.Id] {
			continue
		}
		if ag.Id == tplID {
			return ag.Id
		}
		if fallback == "" && ag.From != nil && ag.From.Template == tplID {
			fallback = ag.Id
		}
	}
	return fallback
}

func (st *Page) installedAgentForTemplate(tplID string) (agentID string, installing bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.installedAgentForTemplateLocked(tplID), st.installingTemplates[tplID]
}

func (st *Page) adoptTemplateOptimistic(s *shell.Shell, tpl protocol.AgentTemplate, runtimeID string) {
	st.mu.Lock()
	if st.installingTemplates[tpl.Id] {
		st.mu.Unlock()
		return
	}
	if existingID := st.installedAgentForTemplateLocked(tpl.Id); existingID != "" {
		st.mu.Unlock()
		st.LocateAgent(s, existingID)
		return
	}
	n := len(st.agents) + 1
	code := fmt.Sprintf("W-%02d", n)
	tempID := fmt.Sprintf("installing-%s-%d", tpl.Id, n)
	placeholder := protocol.Agent{
		Id: tempID, Code: code, Name: tpl.Name, Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged,
		Duty: tpl.Duty, Enabled: true, Runtime: runtimeID, Tags: slices.Clone(tpl.Tags), Look: tpl.Look,
	}
	st.agents = append(st.agents, placeholder)
	st.installingAgentIDs[tempID], st.installingTemplates[tpl.Id], st.highlightedAgentID = true, true, tempID
	st.mu.Unlock()

	req := protocol.AgentTemplateInstallInput{Id: tpl.Id}
	if runtimeID != "" {
		rtCopy := runtimeID
		req.Runtime = &rtCopy
	}
	complete := func(ctx context.Context) {
		final, err := shell.CallServer[protocol.Agent](ctx, s, protocol.EndpointAgentTemplateInstall, req)
		st.mu.Lock()
		delete(st.installingAgentIDs, tempID)
		delete(st.installingTemplates, tpl.Id)
		if err != nil || final.Id == "" {
			st.agents = slices.DeleteFunc(st.agents, func(ag protocol.Agent) bool { return ag.Id == tempID })
			if st.highlightedAgentID == tempID {
				st.highlightedAgentID = ""
			}
			st.mu.Unlock()
			s.UpdateOnMain(func() { s.NotifyError(locales.AgentsCreateFailed(), err) })
			return
		}
		replaced := false
		for i := range st.agents {
			if st.agents[i].Id == tempID {
				st.agents[i], replaced = final, true
				break
			}
		}
		if !replaced {
			st.agents = append(st.agents, final)
		}
		st.adoptedCount++
		st.highlightedAgentID = final.Id
		st.mu.Unlock()
		if s != nil && s.Store != nil && s.Store.Catalog != nil {
			s.Store.Catalog.UpsertAgent(final)
		}
	}
	if platform.IsAppRunning() && s != nil {
		s.MarkDirty()
		s.RunBackground("agent-template-adopt-"+tpl.Id, complete)
		return
	}
	complete(context.Background())
}

func notifyAgentDeletedUndo(s *shell.Shell, st *Page, agentName string, cachedJSON []byte) {
	if s == nil || len(cachedJSON) == 0 {
		return
	}
	zh, payload := (s == nil || s.Locale != protocol.LocaleEn), append([]byte(nil), cachedJSON...)
	s.NotifyUndo(
		fmt.Sprintf(design.PickLocale(zh, "已移除队友 %s", "Removed teammate %s"), agentName),
		design.PickLocale(zh, "8 秒内点击撤销可一键按原 JSON 配置重建。", "Click Undo within 8s to rebuild this teammate from cached JSON."),
		design.PickLocale(zh, "撤销", "Undo"), 8*time.Second,
		func() { restoreDeletedAgentFromJSON(s, st, payload) },
	)
}

func restoreDeletedAgentFromJSON(s *shell.Shell, st *Page, cachedJSON []byte) {
	var ag protocol.Agent
	if err := json.Unmarshal(cachedJSON, &ag); err != nil || ag.Id == "" {
		return
	}
	applyRestore := func(restored protocol.Agent) {
		st.mu.Lock()
		exists := false
		for i := range st.agents {
			if st.agents[i].Id == restored.Id {
				st.agents[i], exists = restored, true
				break
			}
		}
		if !exists {
			st.agents = append(st.agents, restored)
		}
		st.highlightedAgentID = restored.Id
		st.mu.Unlock()
		if s != nil && s.Store != nil && s.Store.Catalog != nil {
			s.Store.Catalog.UpsertAgent(restored)
		}
		if s != nil {
			s.MarkDirty()
		}
	}
	if s == nil || s.Bridge == nil {
		applyRestore(ag)
		return
	}
	shell.RequestServer(s, "agent-restore-"+ag.Id, 10*time.Second, protocol.EndpointAgentCreate, ag, func(got protocol.Agent, err error) {
		if err == nil && got.Id != "" {
			ag = got
		}
		applyRestore(ag)
	})
}
