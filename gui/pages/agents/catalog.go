package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	guiui "vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func renderAgentCreateCard(s *shell.Shell, p components.Palette, st *Page, role string, chosenRuntime string, runtimes []protocol.RuntimeInfo) {
	title := locales.AgentsNewWorkerTeammate()
	if role == "orchestrator" {
		title = locales.AgentsNewOrchestrator2()
	}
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
				myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13.5), style.FontWeight(600), style.TextColor(p.Ink))
				components.IconButton("close", locales.AgentsCancelCreate(), false, p).OnClick(func() {
					st.mu.Lock()
					st.createRole = ""
					st.mu.Unlock()
					s.Bump()
				})
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
				nameInp := components.TextField(st.createName, locales.AgentsTeammateName(), p)
				nameInp.Style(style.Width(220), style.Height(30))
				dutyInp := components.TextField(st.createDuty, locales.AgentsDutyDescription(), p)
				dutyInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30))
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				if role == "worker" && len(runtimes) > 0 {
					opts := make([]guiui.LabeledSegment, 0, min(len(runtimes), 5))
					for i := range min(len(runtimes), 5) {
						rt := runtimes[i]
						opts = append(opts, guiui.LabeledSegment{ID: rt.Id, Display: rt.Preset.Label, TestLabel: "Create Runtime " + rt.Id})
					}
					guiui.SegmentedTabs(opts, chosenRuntime, false, func(next string) {
						st.mu.Lock()
						st.createRuntime = next
						st.mu.Unlock()
						s.Bump()
					}, p)
				} else {
					myui.Box()
				}
				components.ActionButton(locales.AgentsCreateTeammate(), components.ButtonPrimary, p).OnClick(func() {
					name := strings.TrimSpace(st.createName.Get())
					if name == "" {
						return
					}
					duty := strings.TrimSpace(st.createDuty.Get())
					createNewAgent(s, st, role, name, duty, chosenRuntime)
					s.Bump()
				})
			})
		})
}

func renderTemplatesGallerySection(
	s *shell.Shell,
	p components.Palette,
	st *Page,
	matched []protocol.AgentTemplate,
	visible []protocol.AgentTemplate,
	expanded bool,
	category string,
	runtimes []protocol.RuntimeInfo,
) {
	toggleText := locales.AgentsShowTemplates()
	toggleIcon := "next"
	if expanded {
		toggleText = locales.AgentsHideTemplates()
		toggleIcon = "collapse"
	}

	myui.Column().
		Label("agents-templates-gallery").
		Style(
			style.Width(style.Percent(100)),
			style.PaddingTop(20),
			style.Gap(14),
			style.BorderWidth(1, 0, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Justify(style.SpaceBetween), style.Gap(12)).Children(func() {
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						myui.Text(locales.AgentsReadyToUseTemplates()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13.5),
							style.FontWeight(600),
							style.TextColor(p.Ink),
						)
						guiui.CountPill(len(matched), p)
					})
					myui.Text(locales.AgentsPickATemplateBy()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(400),
						style.TextColor(p.Muted),
					)
				})

				myui.ButtonBase().
					Label("Toggle Templates Gallery").
					Style(
						style.Direction(style.Horizontal),
						style.Height(26),
						style.PaddingX(8),
						style.Gap(4),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Radius(components.DefaultRadii.MD),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						st.mu.Lock()
						st.templatesOpen = !st.templatesOpen
						st.mu.Unlock()
						s.Bump()
					}).
					Children(func() {
						components.Icon(toggleIcon, 11.5, p.Muted)
						myui.Text(toggleText).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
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
			guiui.SegmentedTabs([]guiui.LabeledSegment{
				{ID: "all", Display: locales.CommonAll(), TestLabel: "Tpl All", Count: len(matched)},
				{ID: string(protocol.TemplateCategoryEngineering), Display: locales.AgentsEngineering(), TestLabel: "Tpl Engineering", Count: counts[protocol.TemplateCategoryEngineering]},
				{ID: string(protocol.TemplateCategoryProduct), Display: locales.AgentsProduct(), TestLabel: "Tpl Product", Count: counts[protocol.TemplateCategoryProduct]},
				{ID: string(protocol.TemplateCategoryResearch), Display: locales.AgentsResearch(), TestLabel: "Tpl Research", Count: counts[protocol.TemplateCategoryResearch]},
				{ID: string(protocol.TemplateCategoryOrchestration), Display: locales.AgentsOrchestration(), TestLabel: "Tpl Orchestration", Count: counts[protocol.TemplateCategoryOrchestration]},
			}, category, false, func(next string) {
				st.mu.Lock()
				st.templateCategory = next
				st.mu.Unlock()
				s.Bump()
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

func renderTemplateCard(s *shell.Shell, p components.Palette, st *Page, tpl protocol.AgentTemplate, runtimes []protocol.RuntimeInfo) {
	roleLabel := locales.AgentsWorker()
	avatarHint := "avatar-" + tpl.Id
	if tpl.Role == protocol.AgentRoleOrchestrator {
		roleLabel = locales.AgentsOrchestrator()
		avatarHint = "avatar-orchestrator"
	} else if tpl.Look.Avatar != nil && *tpl.Look.Avatar != "" {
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
					components.AgentAvatar(tpl.Name, avatarHint, 34, p)
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							myui.Text(tpl.Name).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13.5),
								style.FontWeight(600),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
							myui.Box().Style(style.Radius(999), style.Background(p.Hover), style.PaddingX(6), style.PaddingY(1)).Children(func() {
								myui.Text(roleLabel).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Muted), style.SingleLine(true))
							})
						})
						if tpl.Style != nil && *tpl.Style != "" {
							myui.Text(*tpl.Style).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						}
					})
				})

				myui.Text(tpl.Duty).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(400),
					style.TextColor(p.Muted),
				)

				if len(tpl.Tags) > 0 {
					myui.Row().Style(style.Wrap(true), style.Gap(4)).Children(func() {
						for i := range min(len(tpl.Tags), 3) {
							components.PillBadge(tpl.Tags[i], p)
						}
					})
				}
			})

			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(targetRuntime).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Faint),
					style.SingleLine(true),
				)
				tplCopy := tpl
				myui.ButtonBase().
					Label("Adopt Template "+tpl.Id).
					Style(
						style.Height(26),
						style.PaddingX(10),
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
						adoptAgentTemplate(s, st, tplCopy, targetRuntime)
						s.Bump()
					}).
					Children(func() {
						myui.Text(locales.AgentsAdopt()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
					})
			})
		})
}

func renderAgentCodeMono(code string, p components.Palette) {
	if code == "" {
		return
	}
	myui.Text(code).Style(
		style.Font(components.DefaultTypography.Mono),
		style.FontSize(11.5),
		style.FontWeight(500),
		style.TextColor(p.Muted),
		style.SingleLine(true),
	)
}

func renderAgentModeLabel(s *shell.Shell, mode protocol.AgentExecutionMode, p components.Palette) {
	label := locales.AgentsManaged()
	if mode == protocol.AgentExecutionModeExternal {
		label = locales.AgentsExternal()
	}
	myui.Text(label).Style(
		style.Font(components.DefaultTypography.Sans),
		style.FontSize(11),
		style.FontWeight(400),
		style.TextColor(p.Faint),
		style.SingleLine(true),
	)
}

func agentAvatarHint(ag protocol.Agent) string {
	if ag.Look.Avatar != nil && *ag.Look.Avatar != "" {
		return *ag.Look.Avatar
	}
	if ag.Role == protocol.AgentRoleOrchestrator {
		return "avatar-orchestrator"
	}
	switch strings.ToLower(ag.Runtime) {
	case "claude":
		return "avatar-architect"
	case "codex":
		return "avatar-reviewer"
	case "opencode":
		return "avatar-fullstack"
	case "vivian":
		return "avatar-designer"
	case "grok":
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
	Tone  components.TagTone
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
	add := func(zhLbl, enLbl string, tone components.TagTone) {
		lbl := zhOr(zh, zhLbl, enLbl)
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
	if ag.Role == protocol.AgentRoleOrchestrator {
		add("任务规划与派发", "Plans & delegates", components.TagToneWait)
	} else if readOnly {
		add("仅只读审查", "Read-only review", components.TagToneInfo)
	} else {
		add("可改代码", "Can edit code", components.TagToneOk)
	}
	if strings.Contains(hay, "web") || strings.Contains(hay, "research") || strings.Contains(hay, "scout") ||
		strings.Contains(hay, "search") || strings.Contains(hay, "调研") || strings.Contains(hay, "联网") || strings.Contains(hay, "检索") {
		add("可联网检索", "Web research", components.TagToneInfo)
	}
	for _, ts := range ag.Toolsets {
		if pair, ok := toolsetCapLabels[ts]; ok {
			add(pair[0], pair[1], components.TagToneNeutral)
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

func renderAgentCapabilityPills(s *shell.Shell, p components.Palette, ag protocol.Agent) {
	caps := CapabilityLabels((s == nil || s.Locale != protocol.LocaleEn), ag)
	if len(caps) == 0 {
		return
	}
	myui.Row().Label("agent-caps-"+ag.Id).Style(style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
		for _, c := range caps {
			components.Tag(c.Label, c.Tone, p)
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

func renderAgentStatusTag(s *shell.Shell, p components.Palette, st *Page, agentID string) {
	installing, highlighted := agentRowUXState(st, agentID)
	zh := (s == nil || s.Locale != protocol.LocaleEn)
	if installing {
		components.TagWithIcon("wait", zhOr(zh, "安装中…", "Installing..."), components.TagToneWait, p).Label("agent-installing-" + agentID)
		return
	}
	if highlighted {
		components.Tag(zhOr(zh, "刚添加", "Ready"), components.TagToneOk, p).Label("agent-highlighted-" + agentID)
	}
}

func (st *Page) adoptTemplateOptimistic(s *shell.Shell, tpl protocol.AgentTemplate, runtimeID string) {
	st.mu.Lock()
	n := len(st.agents) + 1
	code := fmt.Sprintf("W-%02d", n)
	if tpl.Role == protocol.AgentRoleOrchestrator {
		code = fmt.Sprintf("O-%02d", n)
	}
	tempID := fmt.Sprintf("installing-%s-%d", tpl.Id, n)
	placeholder := protocol.Agent{
		Id: tempID, Code: code, Name: tpl.Name, Role: tpl.Role, Mode: protocol.AgentExecutionModeManaged,
		Duty: tpl.Duty, Enabled: true, Runtime: runtimeID, Tags: slices.Clone(tpl.Tags), Look: tpl.Look,
	}
	st.agents = append(st.agents, placeholder)
	if st.tasks == nil {
		st.tasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := st.tasks
	st.mu.Unlock()

	st.mu.Lock()
	st.installingAgentIDs[tempID], st.installingTemplates[tpl.Id], st.highlightedAgentID = true, true, tempID
	st.mu.Unlock()

	req := protocol.AgentTemplateInstallInput{Id: tpl.Id}
	if tpl.Role != protocol.AgentRoleOrchestrator && runtimeID != "" {
		rtCopy := runtimeID
		req.Runtime = &rtCopy
	}
	complete := func() {
		final := placeholder
		final.Id = fmt.Sprintf("%s-%d", tpl.Id, n)
		if s != nil && s.Bridge != nil {
			if reply, err := s.Bridge.Call(context.Background(), "agent.template.install", req); err == nil && len(reply.Payload) > 0 {
				var got protocol.Agent
				if json.Unmarshal(reply.Payload, &got) == nil && got.Id != "" {
					final = got
				}
			}
		}
		st.mu.Lock()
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
		st.mu.Unlock()
		st.mu.Lock()
		delete(st.installingAgentIDs, tempID)
		delete(st.installingTemplates, tpl.Id)
		st.highlightedAgentID = final.Id
		st.mu.Unlock()
	}
	if !platform.IsAppRunning() {
		complete()
		return
	}
	if s != nil {
		s.Bump()
	}
	tg.Go("agent-template-adopt-"+tpl.Id, func(_ context.Context) {
		complete()
		if s != nil {
			s.WakeFromBackground()
		}
	})
}

func notifyAgentDeletedUndo(s *shell.Shell, st *Page, agentName string, cachedJSON []byte) {
	if s == nil || len(cachedJSON) == 0 {
		return
	}
	zh, payload := (s == nil || s.Locale != protocol.LocaleEn), append([]byte(nil), cachedJSON...)
	s.NotifyUndo(
		fmt.Sprintf(zhOr(zh, "已移除队友 %s", "Removed teammate %s"), agentName),
		zhOr(zh, "8 秒内点击撤销可一键按原 JSON 配置重建。", "Click Undo within 8s to rebuild this teammate from cached JSON."),
		zhOr(zh, "撤销", "Undo"), 8*time.Second,
		func() { restoreDeletedAgentFromJSON(s, st, payload) },
	)
}

func restoreDeletedAgentFromJSON(s *shell.Shell, st *Page, cachedJSON []byte) {
	var ag protocol.Agent
	if err := json.Unmarshal(cachedJSON, &ag); err != nil || ag.Id == "" {
		return
	}
	if s != nil && s.Bridge != nil {
		if reply, err := s.Bridge.Call(context.Background(), protocol.EndpointAgentCreate.Op(), ag); err == nil && len(reply.Payload) > 0 {
			var got protocol.Agent
			if json.Unmarshal(reply.Payload, &got) == nil && got.Id != "" {
				ag = got
			}
		}
	}
	st.mu.Lock()
	exists := false
	for i := range st.agents {
		if st.agents[i].Id == ag.Id {
			st.agents[i], exists = ag, true
			break
		}
	}
	if !exists {
		st.agents = append(st.agents, ag)
	}
	st.mu.Unlock()
	st.mu.Lock()
	st.highlightedAgentID = ag.Id
	st.mu.Unlock()
	if s != nil {
		s.Bump()
	}
}
