// Package agents implements the desktop AI Teammates & Templates management page.
package agents

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/pinyin"
)

// Page owns UI state, editors, and template adoption state for `/agents`.
type Page struct {
	mu                   sync.Mutex
	OnOpenChat           func(s *shell.Shell, agentID string)
	OnSelectIssue        func(issueID protocol.IssueId)
	loadStatus           state.AsyncStatus
	hasProbedModels      bool
	lastSessionsSeq      int64
	lastCatalogAgentsRev uint64
	lastCatalogRtRev     uint64
	agents               []protocol.Agent
	templates            []protocol.AgentTemplate
	runtimes             []protocol.RuntimeInfo
	roleFilter           string // "all" | "orchestrator" | "worker"
	Search               *myui.Signal[string]
	sidebarWidth         *myui.Signal[float32]
	showUnavailable      bool
	templatesOpen        bool
	templateCategory     string // "all" | "engineering" | "product" | "research" | "orchestration"
	selectedAgentID      string
	userClosedDetail     bool
	detailTab            string // "config" | "memory" | "ops"
	editSyncedID         string
	editName             *myui.Signal[string]
	editCode             *myui.Signal[string]
	editDuty             *myui.Signal[string]
	editModel            *myui.Signal[string]
	editModelOpen        *myui.Signal[bool]
	editWorkdir          *myui.Signal[string]
	editWorkdirOpen      *myui.Signal[bool]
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
}

// New constructs an Agents page with initialized filter and editor signals.
func New() *Page {
	return &Page{
		roleFilter:           "all",
		Search:               myui.NewSignal(""),
		sidebarWidth:         myui.NewSignal[float32](308),
		detailTab:            "config",
		templateCategory:     "all",
		editName:             myui.NewSignal(""),
		editCode:             myui.NewSignal(""),
		editDuty:             myui.NewSignal(""),
		editModel:            myui.NewSignal(""),
		editModelOpen:        myui.NewSignal(false),
		editWorkdir:          myui.NewSignal(""),
		editWorkdirOpen:      myui.NewSignal(false),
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
	}
}

func (st *Page) Agents() []protocol.Agent {
	st.mu.Lock()
	defer st.mu.Unlock()
	return slices.Clone(st.agents)
}

func (st *Page) Templates() []protocol.AgentTemplate {
	st.mu.Lock()
	defer st.mu.Unlock()
	return slices.Clone(st.templates)
}

func (st *Page) RoleFilter() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.roleFilter
}

func (st *Page) TemplatesOpen() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.templatesOpen
}

func (st *Page) ShowUnavailable() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.showUnavailable
}

func (st *Page) SelectedAgentID() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.selectedAgentID
}

func (st *Page) LastActionIsErr() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.lastActionIsErr
}

func (st *Page) ActiveSessionFor(agentID string) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.activeSessionByAgent[agentID]
}

func (st *Page) HighlightedAgentID() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.highlightedAgentID
}

func (st *Page) AdoptTemplate(s *shell.Shell, tpl protocol.AgentTemplate, runtimeID string) {
	adoptAgentTemplate(s, st, tpl, runtimeID)
}

func (st *Page) DeleteByID(s *shell.Shell, id string) {
	deleteAgentByID(s, st, id)
}

func syncAgentEditorLocked(st *Page, ag protocol.Agent) {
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
func (st *Page) LocateAgent(s *shell.Shell, agentID string) bool {
	target := strings.TrimSpace(strings.TrimPrefix(agentID, "agent:"))
	if target == "" {
		return false
	}
	syncAgentsFromCatalog(s, st)
	st.mu.Lock()
	found := false
	for _, ag := range st.agents {
		if strings.EqualFold(ag.Id, target) || (ag.Code != "" && strings.EqualFold(ag.Code, target)) {
			st.selectedAgentID = ag.Id
			st.userClosedDetail = false
			st.templatesOpen = false
			st.confirmDeleteAgentID = ""
			syncAgentEditorLocked(st, ag)
			found = true
			break
		}
	}
	if !found {
		st.selectedAgentID = target
		st.userClosedDetail = false
		st.templatesOpen = false
		st.editSyncedID = ""
	}
	st.mu.Unlock()
	if s != nil {
		s.MarkDirty()
	}
	return true
}

func selectAgentItem(st *Page, ag protocol.Agent) {
	st.mu.Lock()
	if st.selectedAgentID != ag.Id {
		st.confirmDeleteAgentID = ""
		st.lastActionNotice = ""
		st.lastActionIsErr = false
	}
	st.selectedAgentID = ag.Id
	st.userClosedDetail = false
	st.templatesOpen = false
	if st.editSyncedID != ag.Id {
		syncAgentEditorLocked(st, ag)
	}
	st.mu.Unlock()
}

func toggleSelectAgent(st *Page, ag protocol.Agent) {
	selectAgentItem(st, ag)
}

func ensureAgentsLoaded(s *shell.Shell, st *Page, force bool) {
	var sessSeq int64
	if s != nil && s.Bridge != nil {
		sessSeq = s.Bridge.Sessions().Seq
	}
	st.mu.Lock()
	shouldRefreshForProbe := platform.IsAppRunning() && st.loadStatus.Loaded && !st.hasProbedModels && sessSeq != st.lastSessionsSeq
	if (st.loadStatus.Loaded && !force && !shouldRefreshForProbe) || !st.loadStatus.BeginLoad() {
		st.mu.Unlock()
		return
	}
	st.lastSessionsSeq = sessSeq
	if platform.IsAppRunning() {
		if len(st.runtimes) == 0 {
			st.runtimes = state.DefaultLocalRuntimes()
		}
		if len(st.agents) == 0 {
			st.agents = defaultSeededAgents()
		}
		if len(st.templates) == 0 {
			st.templates = loadEmbeddedAgentTemplates()
		}
	}
	st.mu.Unlock()

	work := func(ctx context.Context) {
		fetchAgentsSync(ctx, s, st, force)
	}
	if s != nil {
		s.RunBackground("agents-load", work)
	} else {
		work(context.Background())
	}
}

func syncAgentsFromCatalog(s *shell.Shell, st *Page) {
	if s == nil || s.Store == nil || s.Store.Catalog == nil {
		return
	}
	var agRev, rtRev uint64
	if r := s.Store.Catalog.AgentsRev(); r != nil {
		agRev = r.Get()
	}
	if r := s.Store.Catalog.RuntimesRev(); r != nil {
		rtRev = r.Get()
	}

	st.mu.Lock()
	syncAg := agRev > 0 && st.lastCatalogAgentsRev != agRev
	syncRt := rtRev > 0 && st.lastCatalogRtRev != rtRev
	if syncAg {
		st.lastCatalogAgentsRev = agRev
	}
	if syncRt {
		st.lastCatalogRtRev = rtRev
	}
	st.mu.Unlock()

	if syncAg {
		if cachedAgents, hasAgents := s.Store.Catalog.Agents(); hasAgents && len(cachedAgents) > 0 {
			st.mu.Lock()
			if len(st.installingAgentIDs) == 0 {
				if len(st.agents) == 0 || len(cachedAgents) >= len(st.agents) {
					st.agents = cachedAgents
				} else {
					for _, ag := range cachedAgents {
						replaced := false
						for i := range st.agents {
							if st.agents[i].Id == ag.Id {
								st.agents[i] = ag
								replaced = true
								break
							}
						}
						if !replaced {
							st.agents = append(st.agents, ag)
						}
					}
				}
			}
			st.mu.Unlock()
		}
	}
	if syncRt {
		if cachedRuntimes, hasRuntimes := s.Store.Catalog.Runtimes(); hasRuntimes && len(cachedRuntimes) > 0 {
			st.mu.Lock()
			if len(st.runtimes) == 0 || len(cachedRuntimes) >= len(st.runtimes) {
				st.runtimes = cachedRuntimes
			} else {
				for _, rt := range cachedRuntimes {
					replaced := false
					for i := range st.runtimes {
						if strings.EqualFold(st.runtimes[i].Id, rt.Id) {
							st.runtimes[i] = rt
							replaced = true
							break
						}
					}
					if !replaced {
						st.runtimes = append(st.runtimes, rt)
					}
				}
			}
			st.hasProbedModels = state.RuntimesHaveLiveModels(st.runtimes)
			st.mu.Unlock()
		}
	}
}

func fetchAgentsSync(parentCtx context.Context, s *shell.Shell, st *Page, force bool) {
	ctx, cancel := context.WithTimeout(parentCtx, 30*time.Second)
	defer cancel()

	var loadedAgents []protocol.Agent
	var loadedRuntimes []protocol.RuntimeInfo
	if s != nil && s.Store != nil && s.Store.Catalog != nil {
		if force {
			loadedAgents, _ = s.Store.Catalog.RefreshAgents(ctx)
			loadedRuntimes, _ = s.Store.Catalog.RefreshRuntimes(ctx)
		} else {
			loadedAgents, _ = s.Store.Catalog.LoadAgents(ctx)
			loadedRuntimes, _ = s.Store.Catalog.LoadRuntimes(ctx)
		}
	} else {
		loadedAgents, _ = shell.CallServer[[]protocol.Agent](ctx, s, protocol.EndpointAgentList, nil)
		loadedRuntimes, _ = shell.CallServer[[]protocol.RuntimeInfo](ctx, s, protocol.EndpointRuntimeList, nil)
	}
	loadedTemplates, _ := shell.CallServer[[]protocol.AgentTemplate](ctx, s, protocol.EndpointAgentTemplateList, nil)

	if len(loadedRuntimes) == 0 {
		loadedRuntimes = state.DefaultLocalRuntimes()
	}
	if len(loadedAgents) == 0 {
		loadedAgents = defaultSeededAgents()
	}
	if len(loadedTemplates) == 0 {
		loadedTemplates = loadEmbeddedAgentTemplates()
	}

	st.mu.Lock()
	st.agents = loadedAgents
	st.templates = loadedTemplates
	st.runtimes = loadedRuntimes
	st.loadStatus.Succeed("")
	st.hasProbedModels = state.RuntimesHaveLiveModels(loadedRuntimes)
	st.mu.Unlock()
}

func toggleAgentEnabled(s *shell.Shell, st *Page, id string) {
	st.mu.Lock()
	idx := -1
	for i := range st.agents {
		if st.agents[i].Id == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		st.mu.Unlock()
		return
	}
	updated := st.agents[idx]
	updated.Enabled = !updated.Enabled
	st.agents[idx] = updated
	if st.editSyncedID == id {
		st.editEnabled = updated.Enabled
	}
	st.mu.Unlock()

	if s == nil || s.Bridge == nil {
		return
	}
	shell.RequestServer(s, "agent-toggle-"+id, 10*time.Second, protocol.EndpointAgentUpdate, updated, func(got protocol.Agent, err error) {
		if err != nil || got.Id == "" {
			return
		}
		st.mu.Lock()
		for i := range st.agents {
			if st.agents[i].Id == got.Id {
				st.agents[i] = got
				break
			}
		}
		st.mu.Unlock()
		if s.Store != nil && s.Store.Catalog != nil {
			s.Store.Catalog.UpsertAgent(got)
		}
		s.MarkDirty()
	})
}

func createNewAgent(s *shell.Shell, st *Page, roleStr, name, duty, runtimeID string) {
	role := protocol.AgentRoleWorker
	codePrefix := "W"
	if roleStr == "orchestrator" {
		role = protocol.AgentRoleOrchestrator
		codePrefix = "O"
	}
	st.mu.Lock()
	nextNum := len(st.agents) + 1
	st.mu.Unlock()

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
	shell.RequestServer(s, "agent-create-"+name, 10*time.Second, protocol.EndpointAgentCreate, draft, func(got protocol.Agent, err error) {
		if err != nil || got.Id == "" {
			s.NotifyError(locales.AgentsCreateFailed(), err)
			return
		}
		st.mu.Lock()
		st.agents = append(st.agents, got)
		st.highlightedAgentID = got.Id
		st.createRole = ""
		st.mu.Unlock()
		if s.Store != nil && s.Store.Catalog != nil {
			s.Store.Catalog.UpsertAgent(got)
		}
		st.createName.Set("")
		st.createDuty.Set("")
		s.MarkDirty()
	})
}

func adoptAgentTemplate(s *shell.Shell, st *Page, tpl protocol.AgentTemplate, runtimeID string) {
	st.adoptTemplateOptimistic(s, tpl, runtimeID)
}

func mergeSessionAgents(s *shell.Shell, existing []protocol.Agent) []protocol.Agent {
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
		hay := strings.Join([]string{
			ag.Code, ag.Name, ag.Duty, ag.Runtime, rtLabel, ag.Model, strings.Join(ag.Tags, " "),
		}, " ")
		if strings.Contains(strings.ToLower(hay), needle) || pinyin.Match(hay, needle) {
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
			hay := strings.Join([]string{
				tpl.Id, tpl.Name, tpl.Duty, styleTxt, tpl.Runtime, strings.Join(tpl.Tags, " "),
			}, " ")
			if !strings.Contains(strings.ToLower(hay), needle) && !pinyin.Match(hay, needle) {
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
			Duty:    "Vivian 是 VibeValley 内置的自研编码队友（DeepSeek），跑在 server 进程里。",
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
