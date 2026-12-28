package agents

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

func renderAgentCreateCard(s *state.App, p design.Palette, st *Page, role string, chosenRuntime string, runtimes []protocol.RuntimeInfo) {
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
				design.Text(title, design.RoleHeading, p)
				design.IconButton("close", locales.AgentsCancelCreate(), false, p).OnClick(func() {
					st.createRole = ""
					st.bump(s)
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
				if role == "worker" && len(runtimes) > 0 {
					opts := make([]design.SegmentedOption, 0, min(len(runtimes), 5))
					for i := range min(len(runtimes), 5) {
						rt := runtimes[i]
						opts = append(opts, design.SegmentedOption{ID: rt.Id, Label: rt.Preset.Label, TestLabel: "Create Runtime " + rt.Id})
					}
					rtSel := myui.NewSignal(max(0, slices.IndexFunc(opts, func(o design.SegmentedOption) bool { return o.ID == chosenRuntime })))
					design.Segmented(rtSel, opts, false, p).OnChange(func() {
						st.createRuntime = opts[rtSel.Peek()].ID
						st.bump(s)
					})
				} else {
					myui.Box()
				}
				design.ActionButton(locales.AgentsCreateTeammate(), design.ButtonPrimary, p).Disabled(missingName).OnClick(func() {
					name := strings.TrimSpace(st.createName.Peek())
					if name == "" {
						return
					}
					duty := strings.TrimSpace(st.createDuty.Peek())
					createNewAgent(s, st, role, name, duty, chosenRuntime)
					st.bump(s)
				})
			})
		})
}

func renderAgentCodeMono(code string, p design.Palette) {
	if code == "" {
		return
	}
	design.Text(code, design.RoleCode, p, style.TextColor(p.Muted), style.SingleLine(true))
}

func renderAgentModeLabel(s *state.App, mode protocol.AgentExecutionMode, p design.Palette) {
	label := locales.AgentsManaged()
	if mode == protocol.AgentExecutionModeExternal {
		label = locales.AgentsExternal()
	}
	design.Text(label, design.RoleCaption, p, style.SingleLine(true))
}

func agentAvatarHint(ag protocol.Agent) string {
	if ag.Avatar != "" {
		return ag.Avatar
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

var toolsetCapLabels = map[protocol.Toolset]func() string{
	protocol.ToolsetIssue:  locales.AgentsCapIssues,
	protocol.ToolsetNote:   locales.AgentsCapNotes,
	protocol.ToolsetMedia:  locales.AgentsCapMedia,
	protocol.ToolsetCron:   locales.AgentsCapCron,
	protocol.ToolsetMemory: locales.AgentsCapMemory,
}

func capabilityLabels(ag protocol.Agent) []CapabilityTag {
	var out []CapabilityTag
	add := func(text func() string, tone design.TagTone) {
		lbl := text()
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
		add(locales.AgentsCapPlansDelegates, design.TagToneWait)
	} else if readOnly {
		add(locales.AgentsCapReadOnlyReview, design.TagToneInfo)
	} else {
		add(locales.AgentsCapCanEditCode, design.TagToneOk)
	}
	if strings.Contains(hay, "web") || strings.Contains(hay, "research") || strings.Contains(hay, "scout") ||
		strings.Contains(hay, "search") || strings.Contains(hay, "调研") || strings.Contains(hay, "联网") || strings.Contains(hay, "检索") {
		add(locales.AgentsCapWebResearch, design.TagToneInfo)
	}
	for _, ts := range ag.Toolsets {
		if label, ok := toolsetCapLabels[ts]; ok {
			add(label, design.TagToneNeutral)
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

func renderAgentCapabilityPills(s *state.App, p design.Palette, ag protocol.Agent) {
	caps := CapabilityLabels(ag)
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
	return st.installingAgentIDs[agentID], st.highlightedAgentID == agentID
}

func renderAgentStatusTag(s *state.App, p design.Palette, st *Page, agentID string) {
	installing, highlighted := agentRowUXState(st, agentID)
	if installing {
		design.TagWithIcon("wait", locales.AgentsInstalling(), design.TagToneWait, p).Label("agent-installing-" + agentID)
		return
	}
	if highlighted {
		design.Tag(locales.AgentsReady(), design.TagToneOk, p).Label("agent-highlighted-" + agentID)
	}
}

func notifyAgentDeletedUndo(s *state.App, st *Page, agentName string, cachedJSON []byte) {
	payload := append([]byte(nil), cachedJSON...)
	if s == nil || len(cachedJSON) == 0 {
		return
	}
	s.NotifyUndo(
		fmt.Sprintf(locales.AgentsRemovedTeammateS(), agentName),
		locales.AgentsClickUndoWithinSTo(),
		locales.NotesUndo(), 8*time.Second,
		func() { restoreDeletedAgentFromJSON(s, st, payload) },
	)
}

func restoreDeletedAgentFromJSON(s *state.App, st *Page, cachedJSON []byte) {
	var ag protocol.Agent
	if err := json.Unmarshal(cachedJSON, &ag); err != nil || ag.Id == "" {
		return
	}
	applyRestore := func(restored protocol.Agent) {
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
		st.bump(s)
	}
	if s == nil || s.Bridge == nil {
		applyRestore(ag)
		return
	}
	s.CallOp("agents-restore-"+ag.Id, 10*time.Second, protocol.OpAgentCreate, ag, func(got protocol.Agent, err error) {
		if err == nil && got.Id != "" {
			ag = got
		}
		applyRestore(ag)
	})
}
