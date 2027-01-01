package agents

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// agentEditDraft holds the unified editable copy of a selected agent profile.
type agentEditDraft struct {
	AgentID     string
	Name        string
	Code        string
	Duty        string
	Model       string
	Workdir     string
	Persona     string
	Runtime     string
	Effort      string
	PersonaMode protocol.PersonaMode
	Enabled     bool
	Toolsets    []protocol.Toolset
	Skills      []string
}

func agentEditDraftEqual(a, b agentEditDraft) bool {
	return a.AgentID == b.AgentID &&
		a.Name == b.Name &&
		a.Code == b.Code &&
		a.Duty == b.Duty &&
		a.Model == b.Model &&
		a.Workdir == b.Workdir &&
		a.Persona == b.Persona &&
		a.Runtime == b.Runtime &&
		a.Effort == b.Effort &&
		a.PersonaMode == b.PersonaMode &&
		a.Enabled == b.Enabled &&
		slices.Equal(a.Toolsets, b.Toolsets) &&
		slices.Equal(a.Skills, b.Skills)
}

func agentEditDraftFrom(ag protocol.Agent) agentEditDraft {
	pm := ag.PersonaMode
	if pm == "" {
		pm = protocol.PersonaModeAppend
	}
	srcToolsets := ag.Toolsets
	if len(srcToolsets) == 0 {
		srcToolsets = protocol.ToolsetDefaultsFor(ag.Role)
	}
	toolsets := make([]protocol.Toolset, 0, len(srcToolsets))
	for _, ts := range protocol.AllToolsets {
		if slices.Contains(srcToolsets, ts) {
			toolsets = append(toolsets, ts)
		}
	}
	return agentEditDraft{
		AgentID:     ag.Id,
		Name:        ag.Name,
		Code:        ag.Code,
		Duty:        ag.Duty,
		Model:       ag.Model,
		Workdir:     ag.Workdir,
		Persona:     ag.Persona,
		Runtime:     ag.Runtime,
		Effort:      ag.Effort,
		PersonaMode: pm,
		Enabled:     ag.Enabled,
		Toolsets:    toolsets,
		Skills:      slices.Clone(ag.Skills),
	}
}

func newPage() *Page {
	editDraft := state.NewDraftFunc(nil, agentEditDraftEqual)
	return &Page{
		rev:                  myui.NewSignal(uint64(0)),
		roleFilter:           "all",
		Search:               myui.NewSignal(""),
		refreshingRuntimes:   make(map[string]bool),
		editDraft:            editDraft,
		editName:             editDraft.Field(func(d *agentEditDraft) *string { return &d.Name }),
		editCode:             editDraft.Field(func(d *agentEditDraft) *string { return &d.Code }),
		editDuty:             editDraft.Field(func(d *agentEditDraft) *string { return &d.Duty }),
		editModel:            editDraft.Field(func(d *agentEditDraft) *string { return &d.Model }),
		editWorkdir:          editDraft.Field(func(d *agentEditDraft) *string { return &d.Workdir }),
		editPersona:          editDraft.Field(func(d *agentEditDraft) *string { return &d.Persona }),
		EvalWantInput:        myui.NewSignal(""),
		IssueCommentInput:    myui.NewSignal(""),
		createName:           myui.NewSignal(""),
		createDuty:           myui.NewSignal(""),
		createRuntime:        "claude",
		activeSessionByAgent: make(map[string]string),
		installingAgentIDs:   make(map[string]bool),
		memory:               newAgentMemoryState(),
	}
}

func (st *Page) ensureRev() *myui.Signal[uint64] {
	if st.rev == nil {
		st.rev = myui.NewSignal(uint64(0))
	}
	return st.rev
}

func (st *Page) bump(s *state.App) {
	s.BumpLocal(st.ensureRev())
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

func (st *Page) RoleFilter() string {
	return st.roleFilter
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

func (st *Page) DeleteByID(s *state.App, id string) {
	deleteAgentByID(s, st, id)
}

func syncAgentEditor(st *Page, ag protocol.Agent) {
	if st.editDraft != nil {
		st.editDraft.Commit(agentEditDraftFrom(ag))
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
		if st.editDraft != nil {
			st.editDraft.Commit(agentEditDraft{})
		}
	}
	st.bump(s)
	return true
}

func selectAgentItem(st *Page, ag protocol.Agent) {
	if st.selectedAgentID != ag.Id {
		st.confirmDeleteAgentID = ""
	}
	st.selectedAgentID = ag.Id
	if st.editDraft == nil || st.editDraft.Base().AgentID != ag.Id {
		syncAgentEditor(st, ag)
	}
}

func toggleSelectAgent(st *Page, ag protocol.Agent) {
	if st.selectedAgentID == ag.Id {
		st.selectedAgentID = ""
	} else {
		st.selectedAgentID = ag.Id
		if st.editDraft == nil || st.editDraft.Base().AgentID != ag.Id {
			syncAgentEditor(st, ag)
		}
	}
}

func ensureAgentsLoaded(s *state.App, st *Page, force bool) {
	var sessSeq int64
	if s != nil && s.Store != nil && s.Store.Sessions != nil {
		sessSeq = s.Store.Sessions.Peek().Seq
	}
	shouldRefreshForProbe := s != nil && s.IsLiveUI() && st.loadStatus.Loaded && !st.hasProbedModels && sessSeq != st.lastSessionsSeq
	if (st.loadStatus.Loaded && !force && !shouldRefreshForProbe) || !st.loadStatus.BeginLoad() {
		return
	}
	st.lastSessionsSeq = sessSeq

	applyLoaded := func(loadedAgents []protocol.Agent, loadedRuntimes []protocol.RuntimeInfo, loadedSkills []protocol.Skill) {
		st.agents = loadedAgents
		st.runtimes = loadedRuntimes
		st.skills = loadedSkills
		st.loadStatus.Succeed("")
		st.hasProbedModels = state.RuntimesHaveLiveModels(loadedRuntimes)
	}

	if s == nil || s.Bridge == nil {
		applyLoaded(nil, nil, nil)
		return
	}

	loadAll := func(parentCtx context.Context) ([]protocol.Agent, []protocol.RuntimeInfo, []protocol.Skill) {
		ctx, cancel := context.WithTimeout(parentCtx, 30*time.Second)
		defer cancel()
		loadedAgents, _ := s.Bridge.Call(ctx, protocol.OpAgentList, protocol.NoInput{})     //cse:allow sync-ui-rpc executed on background TaskGroup goroutine in live mode
		loadedRuntimes, _ := s.Bridge.Call(ctx, protocol.OpRuntimeList, protocol.NoInput{}) //cse:allow sync-ui-rpc executed on background TaskGroup goroutine in live mode
		loadedSkills, _ := s.Bridge.Call(ctx, protocol.OpSkillList, protocol.NoInput{})     //cse:allow sync-ui-rpc executed on background TaskGroup goroutine in live mode
		return loadedAgents, loadedRuntimes, loadedSkills
	}

	if s.IsLiveUI() {
		s.Tasks().Go("agents-load", func(ctx context.Context) {
			ag, rt, sk := loadAll(ctx)
			s.UpdateOnMain(func() {
				applyLoaded(ag, rt, sk)
				st.bump(s)
			})
		})
		return
	}

	ag, rt, sk := loadAll(context.Background())
	applyLoaded(ag, rt, sk)
	st.bump(s)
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
	s.CallOp("agents-toggle-"+id, 10*time.Second, protocol.OpAgentUpdate, updated, func(got protocol.Agent, err error) {
		if err != nil || got.Id == "" {
			return
		}
		for i := range st.agents {
			if st.agents[i].Id == got.Id {
				st.agents[i] = got
				break
			}
		}
		st.bump(s)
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
	s.CallOp("agents-create-"+name, 10*time.Second, protocol.OpAgentCreate, draft, func(got protocol.Agent, err error) {
		if err != nil || got.Id == "" {
			s.NotifyError(locales.AgentsCreateFailed(), err)
			return
		}
		st.agents = append(st.agents, got)
		st.highlightedAgentID = got.Id
		st.createRole = ""
		st.createName.Set("")
		st.createDuty.Set("")
		st.bump(s)
	})
}

func mergeSessionAgents(s *state.App, existing []protocol.Agent) []protocol.Agent {
	if s == nil || s.Store == nil || s.Store.Sessions == nil {
		return existing
	}
	sessionsSlice := s.Store.Sessions.Get()
	if len(sessionsSlice.Sessions) == 0 {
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
