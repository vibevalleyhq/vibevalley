// Package agents implements the desktop AI Teammates & Templates management page.
// All UI state lives on the MyGo main thread with zero mutexes.
package agents

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// Page owns UI state, editors, and template adoption state for `/agents` on the main UI thread.
type Page struct {
	OnOpenChat           func(s *state.App, agentID string)
	OnSelectIssue        func(issueID protocol.IssueId)
	loadStatus           state.AsyncStatus
	hasProbedModels      bool
	lastSessionsSeq      int64
	agents               []protocol.Agent
	templates            []protocol.AgentTemplate
	runtimes             []protocol.RuntimeInfo
	refreshingRuntimes   map[string]bool
	roleFilter           string // "all" | "orchestrator" | "worker"
	Search               *myui.Signal[string]
	showUnavailable      bool
	templatesOpen        bool
	templateCategory     string // "all" | "engineering" | "product" | "research" | "orchestration"
	selectedAgentID      string
	editSyncedID         string
	editName             *myui.Signal[string]
	editCode             *myui.Signal[string]
	editDuty             *myui.Signal[string]
	editModel            *myui.Signal[string]
	editWorkdir          *myui.Signal[string]
	editPersona          *myui.Signal[string]
	editRuntime          string
	editEffort           string
	editPersonaMode      protocol.PersonaMode
	editEnabled          bool
	editToolsets         map[protocol.Toolset]bool
	EvalWantInput        *myui.Signal[string]
	IssueCommentInput    *myui.Signal[string]
	activeSessionByAgent map[string]string
	confirmDeleteAgentID string
	lastActionNotice     string
	lastActionIsErr      bool
	createRole           string // "" | "orchestrator" | "worker"
	createName           *myui.Signal[string]
	createDuty           *myui.Signal[string]
	createRuntime        string
	adoptedCount         int
	installingAgentIDs   map[string]bool
	installingTemplates  map[string]bool
	highlightedAgentID   string
	memory               *agentMemoryState
	tasks                *kitcore.TaskGroup
}

// New constructs an Agents page with initialized filter and editor signals.
func New() *Page {
	return &Page{
		roleFilter:           "all",
		Search:               myui.NewSignal(""),
		templateCategory:     "all",
		refreshingRuntimes:   make(map[string]bool),
		editName:             myui.NewSignal(""),
		editCode:             myui.NewSignal(""),
		editDuty:             myui.NewSignal(""),
		editModel:            myui.NewSignal(""),
		editWorkdir:          myui.NewSignal(""),
		editPersona:          myui.NewSignal(""),
		editToolsets:         make(map[protocol.Toolset]bool),
		EvalWantInput:        myui.NewSignal(""),
		IssueCommentInput:    myui.NewSignal(""),
		createName:           myui.NewSignal(""),
		createDuty:           myui.NewSignal(""),
		createRuntime:        "claude",
		activeSessionByAgent: make(map[string]string),
		installingAgentIDs:   make(map[string]bool),
		installingTemplates:  make(map[string]bool),
		memory:               newAgentMemoryState(),
		tasks:                kitcore.NewTaskGroup(context.Background()),
	}
}

// Close shuts down background RPC tasks owned by the Agents page.
func (st *Page) Close() {
	if st == nil || st.tasks == nil {
		return
	}
	_ = st.tasks.Shutdown(time.Second)
}

func (st *Page) ensureTasks() *kitcore.TaskGroup {
	if st.tasks == nil {
		st.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return st.tasks
}

// callRPC executes a compile-time typed protocol.Descriptor[Req, Resp] over s.Bridge.
// In live desktop mode it runs off-thread on st.tasks and delivers onDone on the MyGo
// main thread via s.UpdateOnMain. In headless tests it runs synchronously.
func (st *Page) callRPC[Req, Resp any](
	s *state.App,
	name string,
	timeout time.Duration,
	op protocol.Descriptor[Req, Resp],
	req Req,
	onDone func(Resp, error),
) {
	if s == nil || s.Bridge == nil {
		return
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if !s.IsAppRunning() || !s.HasLiveWindow() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		resp, err := s.Bridge.Call(ctx, op, req) //ward:allow sync-ui-rpc headless test mode only; live app dispatches off-thread below
		cancel()
		if onDone != nil {
			onDone(resp, err)
		}
		return
	}
	st.ensureTasks().Go("agents-"+name, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, timeout)
		resp, err := s.Bridge.Call(ctx, op, req) //ward:allow sync-ui-rpc executed on background TaskGroup goroutine
		cancel()
		if onDone != nil {
			s.UpdateOnMain(func() {
				onDone(resp, err)
			})
		}
	})
}

// callRPCVoid executes a compile-time typed void protocol.Descriptor[Req, protocol.NoOutput].
func (st *Page) callRPCVoid[Req any](
	s *state.App,
	name string,
	timeout time.Duration,
	op protocol.Descriptor[Req, protocol.NoOutput],
	req Req,
	onDone func(error),
) {
	st.callRPC(s, name, timeout, op, req, func(_ protocol.NoOutput, err error) {
		if onDone != nil {
			onDone(err)
		}
	})
}

func (st *Page) isRuntimeRefreshing(id string) bool {
	key := strings.ToLower(strings.TrimSpace(id))
	if key == "" {
		return false
	}
	return st.refreshingRuntimes[key]
}

func (st *Page) Agents() []protocol.Agent {
	return slices.Clone(st.agents)
}

func (st *Page) Templates() []protocol.AgentTemplate {
	return slices.Clone(st.templates)
}

func (st *Page) RoleFilter() string {
	return st.roleFilter
}

func (st *Page) TemplatesOpen() bool {
	return st.templatesOpen
}

func (st *Page) ShowUnavailable() bool {
	return st.showUnavailable
}

func (st *Page) SelectedAgentID() string {
	return st.selectedAgentID
}

func (st *Page) LastActionIsErr() bool {
	return st.lastActionIsErr
}

func (st *Page) ActiveSessionFor(agentID string) string {
	return st.activeSessionByAgent[agentID]
}

func (st *Page) HighlightedAgentID() string {
	return st.highlightedAgentID
}

func (st *Page) AdoptTemplate(s *state.App, tpl protocol.AgentTemplate, runtimeID string) {
	adoptAgentTemplate(s, st, tpl, runtimeID)
}

func (st *Page) DeleteByID(s *state.App, id string) {
	deleteAgentByID(s, st, id)
}

func syncAgentEditor(st *Page, ag protocol.Agent) {
	st.editSyncedID = ag.Id
	st.editName.Set(ag.Name)
	st.editCode.Set(ag.Code)
	st.editDuty.Set(ag.Duty)
	st.editModel.Set(ag.Model)
	st.editWorkdir.Set(ag.Workdir)
	st.editPersona.Set(ag.Persona)
	st.editRuntime = ag.Runtime
	st.editEffort = ag.Effort
	if ag.PersonaMode != "" {
		st.editPersonaMode = ag.PersonaMode
	} else {
		st.editPersonaMode = protocol.PersonaModeAppend
	}
	st.editEnabled = ag.Enabled
	st.editToolsets = make(map[protocol.Toolset]bool, len(protocol.AllToolsets))
	toolsets := ag.Toolsets
	if len(toolsets) == 0 {
		toolsets = protocol.ToolsetDefaultsFor(ag.Role)
	}
	for _, ts := range toolsets {
		st.editToolsets[ts] = true
	}
}

// LocateAgent selects agentID in the Agents page so deep-links from Channels open its config card directly.
func (st *Page) LocateAgent(s *state.App, agentID string) bool {
	target := strings.TrimSpace(strings.TrimPrefix(agentID, "agent:"))
	if target == "" {
		return false
	}
	found := false
	for _, ag := range st.agents {
		if strings.EqualFold(ag.Id, target) || (ag.Code != "" && strings.EqualFold(ag.Code, target)) {
			st.selectedAgentID = ag.Id
			st.confirmDeleteAgentID = ""
			syncAgentEditor(st, ag)
			found = true
			break
		}
	}
	if !found {
		st.selectedAgentID = target
		st.editSyncedID = ""
	}
	if s != nil {
		s.Bump()
	}
	return true
}

func selectAgentItem(st *Page, ag protocol.Agent) {
	if st.selectedAgentID != ag.Id {
		st.confirmDeleteAgentID = ""
	}
	st.selectedAgentID = ag.Id
	if st.editSyncedID != ag.Id {
		syncAgentEditor(st, ag)
	}
}

func toggleSelectAgent(st *Page, ag protocol.Agent) {
	if st.selectedAgentID == ag.Id {
		st.selectedAgentID = ""
	} else {
		st.selectedAgentID = ag.Id
		if st.editSyncedID != ag.Id {
			syncAgentEditor(st, ag)
		}
	}
}

func ensureAgentsLoaded(s *state.App, st *Page, force bool) {
	var sessSeq int64
	if s != nil && s.Bridge != nil {
		sessSeq = s.Bridge.Sessions().Seq
	}
	shouldRefreshForProbe := platform.IsAppRunning() && st.loadStatus.Loaded && !st.hasProbedModels && sessSeq != st.lastSessionsSeq
	if (st.loadStatus.Loaded && !force && !shouldRefreshForProbe) || !st.loadStatus.BeginLoad() {
		return
	}
	st.lastSessionsSeq = sessSeq
	if platform.IsAppRunning() {
		if len(st.agents) == 0 {
			st.agents = defaultSeededAgents()
		}
		if len(st.templates) == 0 {
			st.templates = loadEmbeddedAgentTemplates()
		}
	}

	applyLoaded := func(loadedAgents []protocol.Agent, loadedRuntimes []protocol.RuntimeInfo, loadedTemplates []protocol.AgentTemplate) {
		if len(loadedAgents) == 0 {
			loadedAgents = defaultSeededAgents()
		}
		if len(loadedTemplates) == 0 {
			loadedTemplates = loadEmbeddedAgentTemplates()
		}
		st.agents = loadedAgents
		st.templates = loadedTemplates
		st.runtimes = loadedRuntimes
		st.loadStatus.Succeed("")
		st.hasProbedModels = state.RuntimesHaveLiveModels(loadedRuntimes)
	}

	if s == nil || s.Bridge == nil {
		applyLoaded(nil, nil, nil)
		return
	}

	loadAll := func(parentCtx context.Context) ([]protocol.Agent, []protocol.RuntimeInfo, []protocol.AgentTemplate) {
		ctx, cancel := context.WithTimeout(parentCtx, 30*time.Second)
		defer cancel()
		loadedAgents, _ := s.Bridge.Call(ctx, protocol.OpAgentList, protocol.NoInput{})            //ward:allow sync-ui-rpc executed on background TaskGroup goroutine in live mode
		loadedRuntimes, _ := s.Bridge.Call(ctx, protocol.OpRuntimeList, protocol.NoInput{})        //ward:allow sync-ui-rpc executed on background TaskGroup goroutine in live mode
		loadedTemplates, _ := s.Bridge.Call(ctx, protocol.OpAgentTemplateList, protocol.NoInput{}) //ward:allow sync-ui-rpc executed on background TaskGroup goroutine in live mode
		return loadedAgents, loadedRuntimes, loadedTemplates
	}

	if s.IsAppRunning() && s.HasLiveWindow() {
		st.ensureTasks().Go("agents-load", func(ctx context.Context) {
			ag, rt, tpl := loadAll(ctx)
			s.UpdateOnMain(func() {
				applyLoaded(ag, rt, tpl)
				s.Bump()
			})
		})
		return
	}

	ag, rt, tpl := loadAll(context.Background())
	applyLoaded(ag, rt, tpl)
}

func toggleAgentEnabled(s *state.App, st *Page, id string) {
	idx := -1
	for i := range st.agents {
		if st.agents[i].Id == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	updated := st.agents[idx]
	updated.Enabled = !updated.Enabled
	st.agents[idx] = updated

	if s == nil || s.Bridge == nil {
		return
	}
	st.callRPC(s, "agent-toggle-"+id, 10*time.Second, protocol.OpAgentUpdate, updated, func(got protocol.Agent, err error) {
		if err != nil || got.Id == "" {
			return
		}
		for i := range st.agents {
			if st.agents[i].Id == got.Id {
				st.agents[i] = got
				break
			}
		}
		s.Bump()
	})
}

func createNewAgent(s *state.App, st *Page, roleStr, name, duty, runtimeID string) {
	role := protocol.AgentRoleWorker
	codePrefix := "W"
	if roleStr == "orchestrator" {
		role = protocol.AgentRoleOrchestrator
		codePrefix = "O"
	}
	nextNum := len(st.agents) + 1

	draft := protocol.Agent{
		Code:        fmt.Sprintf("%s-%02d", codePrefix, nextNum),
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Name:        name,
		Role:        role,
		Mode:        protocol.AgentExecutionModeManaged,
		Duty:        duty,
		Enabled:     true,
		Runtime:     runtimeID,
	}

	if s == nil || s.Bridge == nil {
		return
	}
	st.callRPC(s, "agent-create-"+name, 10*time.Second, protocol.OpAgentCreate, draft, func(got protocol.Agent, err error) {
		if err != nil || got.Id == "" {
			s.NotifyError(locales.AgentsCreateFailed(), err)
			return
		}
		st.agents = append(st.agents, got)
		st.highlightedAgentID = got.Id
		st.createRole = ""
		st.createName.Set("")
		st.createDuty.Set("")
		s.Bump()
	})
}

func adoptAgentTemplate(s *state.App, st *Page, tpl protocol.AgentTemplate, runtimeID string) {
	st.adoptTemplateOptimistic(s, tpl, runtimeID)
}

func mergeSessionAgents(s *state.App, existing []protocol.Agent) []protocol.Agent {
	if s == nil || s.Bridge == nil {
		return existing
	}
	sessionsSlice := s.Bridge.Sessions()
	if sessionsSlice == nil || len(sessionsSlice.Sessions) == 0 {
		return existing
	}
	seenID := make(map[string]bool, len(existing))
	seenName := make(map[string]bool, len(existing))
	for _, ag := range existing {
		seenID[ag.Id] = true
		seenName[strings.ToLower(ag.Name)] = true
	}
	out := existing
	for _, sess := range sessionsSlice.Sessions {
		if sess.FreeUser || strings.TrimSpace(sess.Name) == "" {
			continue
		}
		id := sess.Id
		if sess.Profile != nil && *sess.Profile != "" {
			id = *sess.Profile
		}
		if seenID[id] || seenName[strings.ToLower(sess.Name)] {
			continue
		}
		seenID[id] = true
		seenName[strings.ToLower(sess.Name)] = true
		role := protocol.AgentRoleWorker
		code := fmt.Sprintf("W-%02d", len(out)+1)
		if sess.Orchestrator {
			role = protocol.AgentRoleOrchestrator
			code = fmt.Sprintf("O-%02d", len(out)+1)
		}
		out = append(out, protocol.Agent{
			Id:      id,
			Code:    code,
			Name:    sess.Name,
			Role:    role,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    sess.Brief,
			Enabled: true,
			Runtime: sess.Runtime,
		})
	}
	return out
}

func filterAgentsByQuery(list []protocol.Agent, runtimes map[string]protocol.RuntimeInfo, needle string) []protocol.Agent {
	if needle == "" {
		return list
	}
	out := make([]protocol.Agent, 0, len(list))
	for _, ag := range list {
		rtLabel := runtimes[ag.Runtime].Preset.Label
		hay := strings.ToLower(strings.Join([]string{
			ag.Code, ag.Name, ag.Duty, ag.Runtime, rtLabel, ag.Model, strings.Join(ag.Tags, " "),
		}, " "))
		if strings.Contains(hay, needle) {
			out = append(out, ag)
		}
	}
	return out
}

func filterTemplatesByRoleAndQuery(list []protocol.AgentTemplate, roleFilter, needle string) []protocol.AgentTemplate {
	out := make([]protocol.AgentTemplate, 0, len(list))
	for _, tpl := range list {
		if roleFilter == "orchestrator" && tpl.Role != protocol.AgentRoleOrchestrator {
			continue
		}
		if roleFilter == "worker" && tpl.Role == protocol.AgentRoleOrchestrator {
			continue
		}
		if needle != "" {
			styleTxt := ""
			if tpl.Style != nil {
				styleTxt = *tpl.Style
			}
			hay := strings.ToLower(strings.Join([]string{
				tpl.Id, tpl.Name, tpl.Duty, styleTxt, tpl.Runtime, strings.Join(tpl.Tags, " "),
			}, " "))
			if !strings.Contains(hay, needle) {
				continue
			}
		}
		out = append(out, tpl)
	}
	return out
}

func templateCategoryOf(tpl protocol.AgentTemplate) protocol.TemplateCategory {
	if tpl.Category != nil && *tpl.Category != "" {
		return *tpl.Category
	}
	if tpl.Role == protocol.AgentRoleOrchestrator {
		return protocol.TemplateCategoryOrchestration
	}
	return protocol.TemplateCategoryEngineering
}

func isAgentRuntimeReady(ag protocol.Agent, runtimes map[string]protocol.RuntimeInfo) bool {
	if ag.Mode == protocol.AgentExecutionModeExternal {
		return true
	}
	rt, ok := runtimes[ag.Runtime]
	if !ok {
		return false
	}
	return rt.Settings.Enabled && rt.Installation.Status == protocol.InstallationStatusAvailable
}

func loadEmbeddedAgentTemplates() []protocol.AgentTemplate {
	ids, err := assets.ReadServerJSON[[]string]("agent/templates/index.json")
	if err != nil || len(ids) == 0 {
		return nil
	}
	out := make([]protocol.AgentTemplate, 0, len(ids))
	for _, id := range ids {
		tpl, err := assets.ReadServerJSON[protocol.AgentTemplate]("agent/templates/" + id + "/agent.json")
		if err != nil {
			continue
		}
		if tpl.Id == "" {
			tpl.Id = id
		}
		tpl.Source = protocol.AgentTemplateSourceBuiltIn
		out = append(out, tpl)
	}
	return out
}

func defaultSeededAgents() []protocol.Agent {
	return []protocol.Agent{
		{
			Id:      "orchestrator",
			Code:    "O-01",
			Name:    "全能主助手",
			Role:    protocol.AgentRoleOrchestrator,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    locales.AgentsUnderstandsGoalsPlansWork(),
			Enabled: true,
			Runtime: "claude",
			Look:    protocol.Look{Avatar: new("avatar-orchestrator")},
		},
		{
			Id:      "worker-claude",
			Code:    "W-01",
			Name:    "Claude Code",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "Anthropic 的命令行编码 agent。",
			Enabled: true,
			Runtime: "claude",
			Look:    protocol.Look{Avatar: new("avatar-architect")},
		},
		{
			Id:      "worker-codex",
			Code:    "W-02",
			Name:    "Codex",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "OpenAI 的编码 agent，走 app-server。",
			Enabled: true,
			Runtime: "codex",
			Look:    protocol.Look{Avatar: new("avatar-reviewer")},
		},
		{
			Id:      "worker-opencode",
			Code:    "W-03",
			Name:    "opencode",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "开源的终端编码 agent，走 ACP。",
			Enabled: true,
			Runtime: "opencode",
			Look:    protocol.Look{Avatar: new("avatar-fullstack")},
		},
		{
			Id:      "worker-vivian",
			Code:    "W-07",
			Name:    "Vivian",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "Vivian 是 VibeValley 内置编码队友，默认使用「主力对话（Primary Chat）」配置的模型商与模型。",
			Enabled: true,
			Runtime: "vivian",
			Look:    protocol.Look{Avatar: new("avatar-designer")},
		},
		{
			Id:      "worker-grok",
			Code:    "W-10",
			Name:    "Grok",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "xAI 的 grok CLI，走 ACP。",
			Enabled: true,
			Runtime: "grok",
			Look:    protocol.Look{Avatar: new("avatar-backend")},
		},
		{
			Id:      "worker-kimi",
			Code:    "W-11",
			Name:    "Kimi",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "Moonshot 的 kimi CLI，走 ACP。",
			Enabled: true,
			Runtime: "kimi",
			Look:    protocol.Look{Avatar: new("avatar-frontend")},
		},
		{
			Id:      "worker-dsh",
			Code:    "W-13",
			Name:    "DeepSeek Harness",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "DeepSeek 的命令行编码 agent（dsh），走 ACP。",
			Enabled: true,
			Runtime: "dsh",
			Look:    protocol.Look{Avatar: new("avatar-backend")},
		},
		{
			Id:      "worker-antigravity",
			Code:    "W-12",
			Name:    "Antigravity",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "Google 的 Antigravity agent，走 ACP。",
			Enabled: true,
			Runtime: "antigravity",
			Look:    protocol.Look{Avatar: new("avatar-scout")},
		},
		// Unavailable runtime workers (collapsed under 未就绪环境 5 matching agents-light.png)
		{
			Id:      "worker-pi",
			Code:    "W-04",
			Name:    "Pi",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "跑在 server 进程里的编码 agent SDK。",
			Enabled: false,
			Runtime: "pi",
			Look:    protocol.Look{Avatar: new("avatar-tester")},
		},
		{
			Id:      "worker-cursor",
			Code:    "W-05",
			Name:    "Cursor",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "Cursor 的 agent SDK，跑在 server 进程里。",
			Enabled: false,
			Runtime: "cursor",
			Look:    protocol.Look{Avatar: new("avatar-docs")},
		},
		{
			Id:      "worker-aider",
			Code:    "W-06",
			Name:    "Aider",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "终端 Git 结对编程 agent。",
			Enabled: false,
			Runtime: "aider",
			Look:    protocol.Look{Avatar: new("avatar-product")},
		},
		{
			Id:      "worker-gemini",
			Code:    "W-08",
			Name:    "Gemini CLI",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "Google Gemini CLI 编码助手。",
			Enabled: false,
			Runtime: "gemini-cli",
			Look:    protocol.Look{Avatar: new("avatar-collector")},
		},
		{
			Id:      "worker-qwen",
			Code:    "W-09",
			Name:    "Qwen Code",
			Role:    protocol.AgentRoleWorker,
			Mode:    protocol.AgentExecutionModeManaged,
			Duty:    "通义千问命令行编码助手。",
			Enabled: false,
			Runtime: "qwen-code",
			Look:    protocol.Look{Avatar: new("avatar-pages")},
		},
	}
}
