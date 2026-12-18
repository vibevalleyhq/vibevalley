package core

import (
	"reflect"
	"slices"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// FarmHooks optionally attaches farm-skin state transitions and effect computation
// (implemented by internal/game) without coupling internal/core to game metaphors.
type FarmHooks struct {
	OnSessionPhase  func(state *protocol.SpaceState, f *protocol.FactSessionPhaseChanged, wasWorking bool)
	OnSessionUpsert func(state *protocol.SpaceState, f *protocol.FactSessionChanged, existed bool)
	OnStation       func(state *protocol.SpaceState, id string, station int64) bool
	EffectsOf       func(before *protocol.SpaceState, fact *protocol.Fact) []protocol.GameEffect
}

// SliceMask is an alias for protocol.SliceMask for convenience in domain callers.
type SliceMask = protocol.SliceMask

// SliceMaskKinds returns all SliceKind values set in mask in canonical order.
func SliceMaskKinds(m protocol.SliceMask) []protocol.SliceKind {
	var out []protocol.SliceKind
	for _, k := range protocol.AllSliceKinds {
		if m.Contains(k) {
			out = append(out, k)
		}
	}
	return out
}

// SliceMaskContainsMask reports whether every bit in other is set in m.
func SliceMaskContainsMask(m, other protocol.SliceMask) bool {
	return (m & other) == other
}

// EmptySpaceState returns an initialized empty SpaceState matching Rust empty_space_state().
func EmptySpaceState() protocol.SpaceState {
	plays := map[string]protocol.SessionPlay{}
	return protocol.SpaceState{
		Call:              protocol.CallStateIdle,
		CallReason:        "",
		Media:             nil,
		Chat:              nil,
		Commits:           nil,
		Progress:          nil,
		Issues:            []protocol.Issue{},
		Connectors:        []protocol.ConnectorStatus{},
		Machines:          []protocol.Machine{},
		Sessions:          []protocol.Session{},
		Crons:             []protocol.Cron{},
		Plays:             &plays,
		RuntimeInboxItems: []protocol.InboxItem{},
	}
}

func endedPhase(outcome protocol.Outcome) protocol.Phase {
	switch outcome {
	case protocol.OutcomeCompleted:
		return protocol.NewPhaseDone()
	case protocol.OutcomeFailed:
		return protocol.NewPhaseFailed()
	case protocol.OutcomeInterrupted:
		return protocol.NewPhaseResting()
	default:
		return protocol.NewPhaseResting()
	}
}

// Pure doing or spent updates during a run never change an issue.
func phaseAffectsIssue(before, after protocol.Phase) bool {
	if before.Tag == protocol.PhaseKindWorking && after.Tag == protocol.PhaseKindWorking &&
		before.Working != nil && after.Working != nil {
		return !(before.Working.Since == after.Working.Since &&
			ptrEqual(before.Working.QuietSince, after.Working.QuietSince))
	}
	return true
}

func sliceDeepEqual[T any](a, b []T) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	if len(a) != len(b) {
		return false
	}
	return reflect.DeepEqual(a, b)
}

func withSession(state *protocol.SpaceState, id string, change func(*protocol.Session)) bool {
	for i := range state.Sessions {
		if state.Sessions[i].Id == id {
			change(&state.Sessions[i])
			return true
		}
	}
	return false
}

// Reduce folds one fact into state. Returns protocol.SliceMaskEmpty when it changes nothing.
func Reduce(state *protocol.SpaceState, fact *protocol.Fact) protocol.SliceMask {
	return ReduceWith(state, fact, nil)
}

// ReduceWith folds one fact into state, invoking optional farm-skin hooks when provided.
func ReduceWith(state *protocol.SpaceState, fact *protocol.Fact, hooks *FarmHooks) protocol.SliceMask {
	if state == nil || fact == nil {
		return protocol.SliceMaskEmpty
	}
	var beforePhase *protocol.Phase
	if fact.Type == protocol.FactTypeSessionPhaseChanged && fact.SessionPhaseChanged != nil {
		if s := sessionOf(state, fact.SessionPhaseChanged.Id); s != nil {
			p := clonePhase(s.Phase)
			beforePhase = &p
		}
	}
	dirty, touchedBoard := foldFact(state, fact, hooks)
	if dirty.IsEmpty() {
		return protocol.SliceMaskEmpty
	}
	if fact.Type == protocol.FactTypeSessionPhaseChanged && fact.SessionPhaseChanged != nil && beforePhase != nil {
		if phaseAffectsIssue(*beforePhase, fact.SessionPhaseChanged.Phase) {
			dirty |= protocol.SliceMaskBoard
			withIssueStatuses(state)
		}
		return dirty
	}
	if touchedBoard {
		withIssueStatuses(state)
	}
	return dirty
}

// foldFact dispatches a single domain fact onto SpaceState and returns
// (dirty slices, whether issue statuses must be recomputed).
func foldFact(state *protocol.SpaceState, fact *protocol.Fact, hooks *FarmHooks) (protocol.SliceMask, bool) {
	switch fact.Type {
	case protocol.FactTypeSessionToolsReset,
		protocol.FactTypeSessionToolChanged,
		protocol.FactTypeSessionSubagentsChanged,
		protocol.FactTypeSessionPhaseChanged,
		protocol.FactTypeSessionChanged,
		protocol.FactTypeSessionReported,
		protocol.FactTypeSessionLeft:
		return foldSessionFact(state, fact, hooks)
	case protocol.FactTypeMessageChanged,
		protocol.FactTypeChannelChanged,
		protocol.FactTypeChannelRemoved,
		protocol.FactTypeUserMentionsChanged,
		protocol.FactTypeConnectorChanged:
		return foldCollabFact(state, fact)
	case protocol.FactTypeIssueChanged, protocol.FactTypeIssueRemoved:
		return foldIssueFact(state, fact)
	case protocol.FactTypeMediaChanged,
		protocol.FactTypeCallChanged,
		protocol.FactTypeCronChanged,
		protocol.FactTypeCronRemoved,
		protocol.FactTypeRuntimeInboxChanged:
		return foldOpsFact(state, fact)
	case protocol.FactTypeProgressChanged,
		protocol.FactTypeMachineChanged,
		protocol.FactTypeMachineRemoved:
		return foldFarmAndMachineFact(state, fact, hooks)
	default:
		return protocol.SliceMaskEmpty, false
	}
}

func foldSessionFact(state *protocol.SpaceState, fact *protocol.Fact, hooks *FarmHooks) (protocol.SliceMask, bool) {
	switch fact.Type {
	case protocol.FactTypeSessionToolsReset:
		f := fact.SessionToolsReset
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		if withSession(state, f.Id, func(h *protocol.Session) {
			empty := []protocol.ToolConnection{}
			h.ToolConnections = &empty
		}) {
			return protocol.SliceMaskSessions, false
		}
		return protocol.SliceMaskEmpty, false

	case protocol.FactTypeSessionToolChanged:
		f := fact.SessionToolChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		if withSession(state, f.Id, func(h *protocol.Session) {
			var all []protocol.ToolConnection
			if h.ToolConnections != nil {
				for _, c := range *h.ToolConnections {
					if c.Server != f.Connection.Server {
						all = append(all, c)
					}
				}
			}
			all = append(all, f.Connection)
			h.ToolConnections = &all
		}) {
			return protocol.SliceMaskSessions, false
		}
		return protocol.SliceMaskEmpty, false

	case protocol.FactTypeSessionSubagentsChanged:
		f := fact.SessionSubagentsChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		s := sessionOf(state, f.Id)
		if s == nil || reflect.DeepEqual(s.Subagents, f.Subagents) {
			return protocol.SliceMaskEmpty, false
		}
		if withSession(state, f.Id, func(h *protocol.Session) {
			h.Subagents = cloneSessionSubagents(f.Subagents)
		}) {
			return protocol.SliceMaskSessions, false
		}
		return protocol.SliceMaskEmpty, false

	case protocol.FactTypeSessionPhaseChanged:
		return foldSessionPhaseChanged(state, fact.SessionPhaseChanged, hooks)

	case protocol.FactTypeSessionChanged:
		return foldSessionUpsert(state, fact.SessionChanged, hooks)

	case protocol.FactTypeSessionReported:
		return foldSessionReported(state, fact.SessionReported)

	case protocol.FactTypeSessionLeft:
		f := fact.SessionLeft
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		if state.Plays != nil {
			delete(*state.Plays, f.Id)
		}
		kept := make([]protocol.Session, 0, len(state.Sessions))
		for _, h := range state.Sessions {
			if h.Id != f.Id {
				kept = append(kept, h)
			}
		}
		state.Sessions = kept
		return protocol.SliceMaskBoard | protocol.SliceMaskSessions | protocol.SliceMaskInbox | protocol.SliceMaskFarm, true
	}
	return protocol.SliceMaskEmpty, false
}

func foldSessionPhaseChanged(state *protocol.SpaceState, f *protocol.FactSessionPhaseChanged, hooks *FarmHooks) (protocol.SliceMask, bool) {
	if f == nil {
		return protocol.SliceMaskEmpty, false
	}
	session := sessionOf(state, f.Id)
	if session == nil {
		return protocol.SliceMaskEmpty, false
	}
	var sessCh *string
	if ch, ok := session.ChannelId(); ok {
		sessCh = &ch
	}
	samePhase := reflect.DeepEqual(session.Phase, f.Phase)
	sameChan := ptrEqual(sessCh, f.Channel)
	sameSpent := f.Spent == nil || (session.Spent != nil && reflect.DeepEqual(*session.Spent, *f.Spent))
	sameBrief := f.Brief == nil || *f.Brief == session.Brief
	if samePhase && sameChan && sameSpent && sameBrief {
		return protocol.SliceMaskEmpty, false
	}
	wasWorking := session.Phase.IsWorking()
	trackPlay := IsFarmWorker(*session)
	withSession(state, f.Id, func(h *protocol.Session) {
		h.Phase = clonePhase(f.Phase)
		if f.Channel != nil {
			h.AttachBinding(protocol.ContextRefChannel(*f.Channel))
		} else {
			filtered := make([]protocol.ContextRef, 0, len(h.Bindings))
			for _, b := range h.Bindings {
				if b.Kind != protocol.ContextRefKindChannel {
					filtered = append(filtered, b)
				}
			}
			h.Bindings = filtered
		}
		if f.Brief != nil {
			h.Brief = *f.Brief
		}
		if f.Spent != nil {
			cp := *f.Spent
			h.Spent = &cp
		}
	})
	if trackPlay && hooks != nil && hooks.OnSessionPhase != nil {
		hooks.OnSessionPhase(state, f, wasWorking)
	}
	return protocol.SliceMaskSessions | protocol.SliceMaskInbox | protocol.SliceMaskFarm, false
}

func foldSessionUpsert(state *protocol.SpaceState, f *protocol.FactSessionChanged, hooks *FarmHooks) (protocol.SliceMask, bool) {
	if f == nil {
		return protocol.SliceMaskEmpty, false
	}
	was := sessionOf(state, f.Session.Id) != nil
	kept := make([]protocol.Session, 0, len(state.Sessions)+1)
	for _, h := range state.Sessions {
		if h.Id != f.Session.Id {
			kept = append(kept, h)
		}
	}
	state.Sessions = kept
	if IsFarmWorker(f.Session) && hooks != nil && hooks.OnSessionUpsert != nil {
		hooks.OnSessionUpsert(state, f, was)
	}
	state.Sessions = append(state.Sessions, cloneSession(f.Session))
	return protocol.SliceMaskBoard | protocol.SliceMaskSessions | protocol.SliceMaskInbox | protocol.SliceMaskFarm, true
}

func foldSessionReported(state *protocol.SpaceState, f *protocol.FactSessionReported) (protocol.SliceMask, bool) {
	if f == nil || sessionOf(state, f.Id) == nil {
		return protocol.SliceMaskEmpty, false
	}
	iss := protocol.SessionIssue(state.Issues, f.Id)
	hasOpenPR := iss != nil && iss.PullRequest != nil && iss.PullRequest.State == protocol.PullRequestStateOpen
	withSession(state, f.Id, func(x *protocol.Session) {
		x.Runs = f.Runs
		if f.Outcome == protocol.OutcomeCompleted && f.Phase != nil && hasOpenPR {
			x.Phase = protocol.NewPhaseResting()
		} else {
			x.Phase = endedPhase(f.Outcome)
		}
		var spentCp *protocol.Spent
		if f.Spent != nil {
			cp := *f.Spent
			spentCp = &cp
		}
		var ansCp *protocol.IssueAnswer
		if f.Answer != nil {
			cp := cloneIssueAnswer(*f.Answer)
			ansCp = &cp
		}
		x.LastRun = &protocol.LastRun{
			NeedsReconciliation: false,
			Outcome:             f.Outcome,
			Summary:             f.Summary,
			At:                  f.At,
			Spent:               spentCp,
			Answer:              ansCp,
			Fix:                 nil,
		}
	})
	return protocol.SliceMaskBoard | protocol.SliceMaskSessions | protocol.SliceMaskInbox | protocol.SliceMaskFarm, true
}

func foldCollabFact(state *protocol.SpaceState, fact *protocol.Fact) (protocol.SliceMask, bool) {
	switch fact.Type {
	case protocol.FactTypeMessageChanged:
		f := fact.MessageChanged
		if f != nil && WithMessage(state, f.Message, f.At) {
			return protocol.SliceMaskCollab, false
		}
	case protocol.FactTypeChannelChanged:
		f := fact.ChannelChanged
		if f != nil && WithChannel(state, f.Channel) {
			return protocol.SliceMaskCollab, false
		}
	case protocol.FactTypeChannelRemoved:
		f := fact.ChannelRemoved
		if f == nil || state.Chat == nil {
			return protocol.SliceMaskEmpty, false
		}
		before := len(state.Chat.Channels)
		kept := make([]protocol.Channel, 0, before)
		for _, c := range state.Chat.Channels {
			if c.Id == f.Id || (c.Parent != nil && *c.Parent == f.Id) {
				continue
			}
			kept = append(kept, c)
		}
		state.Chat.Channels = kept
		if len(kept) != before {
			return protocol.SliceMaskCollab, false
		}
	case protocol.FactTypeUserMentionsChanged:
		f := fact.UserMentionsChanged
		if f != nil && WithUserMentions(state, f.Mentions) {
			return protocol.SliceMaskCollab | protocol.SliceMaskInbox, false
		}
	case protocol.FactTypeConnectorChanged:
		f := fact.ConnectorChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		for i := range state.Connectors {
			if state.Connectors[i].Id == f.Status.Id {
				if reflect.DeepEqual(state.Connectors[i], f.Status) {
					return protocol.SliceMaskEmpty, false
				}
				state.Connectors[i] = f.Status
				return protocol.SliceMaskCollab, false
			}
		}
		state.Connectors = append(state.Connectors, f.Status)
		return protocol.SliceMaskCollab, false
	}
	return protocol.SliceMaskEmpty, false
}

func foldIssueFact(state *protocol.SpaceState, fact *protocol.Fact) (protocol.SliceMask, bool) {
	switch fact.Type {
	case protocol.FactTypeIssueChanged:
		f := fact.IssueChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		var oldConflict *protocol.Conflict
		for i := range state.Issues {
			if state.Issues[i].Id == f.Issue.Id {
				if reflect.DeepEqual(state.Issues[i], f.Issue) {
					return protocol.SliceMaskEmpty, false
				}
				oldConflict = state.Issues[i].Conflict
				break
			}
		}
		conflictChanged := !reflect.DeepEqual(oldConflict, f.Issue.Conflict)
		withIssue(&state.Issues, cloneIssue(f.Issue))
		dirty := protocol.SliceMaskBoard | protocol.SliceMaskInbox | protocol.SliceMaskFarm
		if conflictChanged {
			dirty |= protocol.SliceMaskSessions
		}
		return dirty, true

	case protocol.FactTypeIssueRemoved:
		f := fact.IssueRemoved
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		hadConflict := false
		before := len(state.Issues)
		kept := make([]protocol.Issue, 0, before)
		for _, iss := range state.Issues {
			if iss.Id == f.Id {
				if iss.Conflict != nil {
					hadConflict = true
				}
				continue
			}
			kept = append(kept, iss)
		}
		state.Issues = kept
		if len(kept) == before {
			return protocol.SliceMaskEmpty, false
		}
		dirty := protocol.SliceMaskBoard | protocol.SliceMaskInbox | protocol.SliceMaskFarm
		if hadConflict {
			dirty |= protocol.SliceMaskSessions
		}
		return dirty, true
	}
	return protocol.SliceMaskEmpty, false
}

func foldOpsFact(state *protocol.SpaceState, fact *protocol.Fact) (protocol.SliceMask, bool) {
	switch fact.Type {
	case protocol.FactTypeMediaChanged:
		f := fact.MediaChanged
		if f == nil || (state.Media != nil && sliceDeepEqual(*state.Media, f.Jobs)) {
			return protocol.SliceMaskEmpty, false
		}
		cp := make([]protocol.MediaJob, len(f.Jobs))
		copy(cp, f.Jobs)
		state.Media = &cp
		return protocol.SliceMaskOps, false

	case protocol.FactTypeCallChanged:
		f := fact.CallChanged
		if f == nil || (state.Call == f.State && state.CallReason == f.Reason) {
			return protocol.SliceMaskEmpty, false
		}
		state.Call = f.State
		state.CallReason = f.Reason
		return protocol.SliceMaskInbox, false

	case protocol.FactTypeCronChanged:
		f := fact.CronChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		wasPending := false
		found := false
		for i := range state.Crons {
			if state.Crons[i].Id == f.Cron.Id {
				if reflect.DeepEqual(state.Crons[i], f.Cron) {
					return protocol.SliceMaskEmpty, false
				}
				wasPending = state.Crons[i].Pending
				state.Crons[i] = cloneCron(f.Cron)
				found = true
				break
			}
		}
		if !found {
			state.Crons = append(state.Crons, cloneCron(f.Cron))
		}
		dirty := protocol.SliceMaskOps
		if wasPending || f.Cron.Pending {
			dirty |= protocol.SliceMaskInbox
		}
		return dirty, false

	case protocol.FactTypeCronRemoved:
		f := fact.CronRemoved
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		hadPending := false
		before := len(state.Crons)
		kept := make([]protocol.Cron, 0, before)
		for _, c := range state.Crons {
			if c.Id == f.Id {
				if c.Pending {
					hadPending = true
				}
				continue
			}
			kept = append(kept, c)
		}
		state.Crons = kept
		if len(kept) == before {
			return protocol.SliceMaskEmpty, false
		}
		dirty := protocol.SliceMaskOps
		if hadPending {
			dirty |= protocol.SliceMaskInbox
		}
		return dirty, false

	case protocol.FactTypeRuntimeInboxChanged:
		f := fact.RuntimeInboxChanged
		if f == nil || sliceDeepEqual(state.RuntimeInboxItems, f.Items) {
			return protocol.SliceMaskEmpty, false
		}
		cp := make([]protocol.InboxItem, len(f.Items))
		copy(cp, f.Items)
		state.RuntimeInboxItems = cp
		return protocol.SliceMaskInbox, false
	}
	return protocol.SliceMaskEmpty, false
}

func foldFarmAndMachineFact(state *protocol.SpaceState, fact *protocol.Fact, hooks *FarmHooks) (protocol.SliceMask, bool) {
	switch fact.Type {
	case protocol.FactTypeProgressChanged:
		f := fact.ProgressChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		dirty := protocol.SliceMaskEmpty
		if f.Commits != nil && (state.Commits == nil || !reflect.DeepEqual(*state.Commits, *f.Commits)) {
			cp := cloneCommitCount(*f.Commits)
			state.Commits = &cp
			dirty |= protocol.SliceMaskFarm | protocol.SliceMaskBoard
		}
		if f.Progress != nil && (state.Progress == nil || !reflect.DeepEqual(*state.Progress, *f.Progress)) {
			cp := CloneProgress(*f.Progress)
			state.Progress = &cp
			dirty |= protocol.SliceMaskFarm
		}
		if f.Station != nil && hooks != nil && hooks.OnStation != nil && hooks.OnStation(state, f.Station.Id, f.Station.Station) {
			dirty |= protocol.SliceMaskFarm
		}
		return dirty, false

	case protocol.FactTypeMachineChanged:
		f := fact.MachineChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		for i := range state.Machines {
			if state.Machines[i].Id == f.Machine.Id {
				if reflect.DeepEqual(state.Machines[i], f.Machine) {
					return protocol.SliceMaskEmpty, false
				}
				state.Machines[i] = cloneMachine(f.Machine)
				return protocol.SliceMaskSessions, false
			}
		}
		state.Machines = append(state.Machines, cloneMachine(f.Machine))
		return protocol.SliceMaskSessions, false

	case protocol.FactTypeMachineRemoved:
		f := fact.MachineRemoved
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		before := len(state.Machines)
		kept := make([]protocol.Machine, 0, before)
		for _, m := range state.Machines {
			if m.Id != f.Id {
				kept = append(kept, m)
			}
		}
		state.Machines = kept
		if len(kept) != before {
			return protocol.SliceMaskSessions, false
		}
	}
	return protocol.SliceMaskEmpty, false
}

// Transition holds a fact with the state just before and just after it.
type Transition struct {
	Before protocol.SpaceState
	Fact   protocol.Fact
	After  protocol.SpaceState
}

// Applied reports what one Core.Apply commit produced.
type Applied struct {
	Transitions []Transition
	Effects     []protocol.GameEffect
	Dirty       protocol.SliceMask
}

// Core is the pure deterministic state machine holding one SpaceState and its commit seq.
type Core struct {
	state protocol.SpaceState
	seq   int64
	hooks *FarmHooks
}

// NewCore creates a Core initialized with state at seq 0.
func NewCore(state protocol.SpaceState) *Core {
	return NewCoreWithFarm(state, nil)
}

// NewCoreWithFarm creates a Core initialized with state and optional farm-skin hooks.
func NewCoreWithFarm(state protocol.SpaceState, hooks *FarmHooks) *Core {
	return &Core{state: cloneSpaceState(&state), seq: 0, hooks: hooks}
}

// DefaultCore creates a Core initialized with EmptySpaceState() at seq 0.
func DefaultCore() *Core {
	return &Core{state: EmptySpaceState(), seq: 0}
}

// State returns a pointer to the current SpaceState (treat as read-only).
func (c *Core) State() *protocol.SpaceState {
	return &c.state
}

// Seq returns the number of commits that changed state.
func (c *Core) Seq() int64 {
	return c.seq
}

// Apply folds a batch of facts as one commit.
func (c *Core) Apply(facts []protocol.Fact) Applied {
	next := cloneSpaceState(&c.state)
	var out Applied
	for _, fact := range facts {
		before := cloneSpaceState(&next)
		dirty := ReduceWith(&next, &fact, c.hooks)
		if dirty.IsEmpty() {
			continue
		}
		out.Dirty |= dirty
		if c.hooks != nil && c.hooks.EffectsOf != nil {
			out.Effects = append(out.Effects, c.hooks.EffectsOf(&before, &fact)...)
		}
		out.Transitions = append(out.Transitions, Transition{
			Before: before,
			Fact:   fact,
			After:  cloneSpaceState(&next),
		})
	}
	if len(out.Transitions) > 0 {
		c.state = next
		c.seq++
	}
	return out
}

func (c *Core) BoardSlice() protocol.BoardSlice       { return BoardSliceOf(&c.state, c.seq) }
func (c *Core) SessionsSlice() protocol.SessionsSlice { return SessionsSliceOf(&c.state, c.seq) }
func (c *Core) CollabSlice() protocol.CollabSlice     { return CollabSliceOf(&c.state, c.seq) }
func (c *Core) InboxSlice() protocol.InboxSlice       { return InboxSliceOf(&c.state, c.seq) }
func (c *Core) OpsSlice() protocol.OpsSlice           { return OpsSliceOf(&c.state, c.seq) }

// NormalizeLocaleTag canonicalizes "zh"/"zh-CN"/"zh-Hans" -> "zh-Hans" and "en*" -> "en".
func NormalizeLocaleTag(loc string) string {
	low := strings.ToLower(strings.TrimSpace(loc))
	if strings.HasPrefix(low, "en") {
		return "en"
	}
	return "zh-Hans"
}

var (
	localeMu  sync.RWMutex
	curLocale = "zh-Hans"
)

// SetLocale sets the process-wide default locale ("zh"/"zh-Hans" or "en") used by core projections.
func SetLocale(locale string) {
	tag := NormalizeLocaleTag(locale)
	localeMu.Lock()
	curLocale = tag
	localeMu.Unlock()
}

// Locale returns the current default locale tag ("zh-Hans" or "en").
func Locale() string {
	localeMu.RLock()
	l := curLocale
	localeMu.RUnlock()
	return l
}

func coreMsgs() locales.Messages {
	return locales.In(Locale())
}

func i18nBool(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// I18nList joins items using the active locale's list separator.
func I18nList(items []string) string {
	return strings.Join(items, coreMsgs().SharedJoinSeparator())
}

func cronExprFieldText(fieldKey string) string {
	m := coreMsgs()
	switch fieldKey {
	case "0":
		return m.ServerCronExprFields0()
	case "1":
		return m.ServerCronExprFields1()
	case "2":
		return m.ServerCronExprFields2()
	case "3":
		return m.ServerCronExprFields3()
	case "4":
		return m.ServerCronExprFields4()
	default:
		return fieldKey
	}
}

func cronWeekdayText(day int) string {
	m := coreMsgs()
	switch day {
	case 0:
		return m.ServerCronWeekdays0()
	case 1:
		return m.ServerCronWeekdays1()
	case 2:
		return m.ServerCronWeekdays2()
	case 3:
		return m.ServerCronWeekdays3()
	case 4:
		return m.ServerCronWeekdays4()
	case 5:
		return m.ServerCronWeekdays5()
	case 6:
		return m.ServerCronWeekdays6()
	default:
		return ""
	}
}

func sharedStatusText(status string) string {
	m := coreMsgs()
	switch status {
	case "backlog":
		return m.SharedStatusBacklog()
	case "todo":
		return m.SharedStatusTodo()
	case "in_progress":
		return m.SharedStatusInProgress()
	case "in_review":
		return m.SharedStatusInReview()
	case "done":
		return m.SharedStatusDone()
	case "canceled":
		return m.SharedStatusCanceled()
	default:
		return status
	}
}

func sharedPriorityText(priority string) string {
	m := coreMsgs()
	switch priority {
	case "urgent":
		return m.SharedPriorityUrgent()
	case "high":
		return m.SharedPriorityHigh()
	case "medium":
		return m.SharedPriorityMedium()
	case "low":
		return m.SharedPriorityLow()
	default:
		return priority
	}
}

func sharedActionText(action string) string {
	m := coreMsgs()
	switch action {
	case "edit_file":
		return m.SharedActionEditFile()
	case "mcp":
		return m.SharedActionMcp()
	case "none":
		return m.SharedActionNone()
	case "other":
		return m.SharedActionOther()
	case "read_file":
		return m.SharedActionReadFile()
	case "run_command":
		return m.SharedActionRunCommand()
	case "search":
		return m.SharedActionSearch()
	case "speaking_text":
		return m.SharedActionSpeakingText()
	case "thinking":
		return m.SharedActionThinking()
	case "wait":
		return m.SharedActionWait()
	case "web":
		return m.SharedActionWeb()
	default:
		return action
	}
}

func sharedOutcomeText(outcome string) string {
	m := coreMsgs()
	switch outcome {
	case "completed":
		return m.SharedOutcomeCompleted()
	case "failed":
		return m.SharedOutcomeFailed()
	case "interrupted":
		return m.SharedOutcomeInterrupted()
	default:
		return outcome
	}
}

func sharedDeliveredText(delivered string) string {
	m := coreMsgs()
	switch delivered {
	case "kept":
		return m.SharedDeliveredKept()
	case "merged":
		return m.SharedDeliveredMerged()
	case "none":
		return m.SharedDeliveredNone()
	case "pull_request":
		return m.SharedDeliveredPullRequest()
	case "submitted":
		return m.SharedDeliveredSubmitted()
	default:
		return delivered
	}
}

func sharedCanceledText(canceled string) string {
	m := coreMsgs()
	switch canceled {
	case "dismissed":
		return m.SharedCanceledDismissed()
	case "lost":
		return m.SharedCanceledLost()
	default:
		return canceled
	}
}

// MergeSessionTelemetryUsage folds token usage and context window metrics from a single EventTokens record.
func MergeSessionTelemetryUsage(dst *protocol.SessionTelemetry, tok protocol.EventTokens) {
	input := max(tok.Input, 0)
	cacheRead := max(tok.CacheRead, 0)
	output := max(tok.Output, 0)
	dst.InputTokens += input
	dst.CacheReadTokens += cacheRead
	dst.OutputTokens += output
	if tok.CacheWrite != nil && *tok.CacheWrite > 0 {
		var cur int64
		if dst.CacheWriteTokens != nil {
			cur = *dst.CacheWriteTokens
		}
		v := cur + *tok.CacheWrite
		dst.CacheWriteTokens = &v
	}
	if tok.Reasoning != nil && *tok.Reasoning > 0 {
		var cur int64
		if dst.ReasoningTokens != nil {
			cur = *dst.ReasoningTokens
		}
		v := cur + *tok.Reasoning
		dst.ReasoningTokens = &v
	}
	if tok.ContextUsed != nil && *tok.ContextUsed > 0 {
		v := *tok.ContextUsed
		dst.ContextUsed = &v
	} else {
		fallback := max(input, cacheRead)
		if fallback > 0 {
			dst.ContextUsed = &fallback
		}
	}
	if tok.ContextWindow != nil && *tok.ContextWindow > 0 {
		v := *tok.ContextWindow
		dst.ContextWindow = &v
	}
}

// ApplySessionTelemetry applies one trajectory SessionEvent onto a SessionTelemetry accumulator.
func ApplySessionTelemetry(dst *protocol.SessionTelemetry, event protocol.SessionEvent) bool {
	touched := false
	switch event.Type {
	case protocol.SessionEventTypeLlmRetry:
		dst.LlmRetries++
		touched = true
	case protocol.SessionEventTypeRunError:
		dst.RunErrors++
		touched = true
	}
	if event.Tokens != nil {
		MergeSessionTelemetryUsage(dst, *event.Tokens)
		touched = true
	}
	return touched
}

// FoldSessionTelemetry aggregates token usage, context saturation, retries, and errors across ordered events.
func FoldSessionTelemetry(events []protocol.SessionEvent) *protocol.SessionTelemetry {
	var dst protocol.SessionTelemetry
	anyTouched := false
	for _, ev := range events {
		if ApplySessionTelemetry(&dst, ev) {
			anyTouched = true
		}
	}
	if !anyTouched {
		return nil
	}
	return &dst
}

// SettledSessionTelemetry returns a session's folded telemetry raised to what its phase already indicates.
func SettledSessionTelemetry(session protocol.Session) *protocol.SessionTelemetry {
	var retryFloor int64
	if session.Phase.Tag == protocol.PhaseKindWorking && session.Phase.Working != nil && session.Phase.Working.Retry != nil {
		retryFloor = max(session.Phase.Working.Retry.Attempt, 1)
	}
	failed := session.Phase.Tag == protocol.PhaseKindFailed ||
		(session.LastRun != nil && session.LastRun.Outcome == protocol.OutcomeFailed)
	var errorFloor int64
	if failed {
		errorFloor = 1
	}
	if retryFloor == 0 && errorFloor == 0 {
		if session.Telemetry == nil {
			return nil
		}
		cp := *session.Telemetry
		return &cp
	}
	var tel protocol.SessionTelemetry
	if session.Telemetry != nil {
		tel = *session.Telemetry
	}
	if retryFloor > tel.LlmRetries {
		tel.LlmRetries = retryFloor
	}
	if errorFloor > tel.RunErrors {
		tel.RunErrors = errorFloor
	}
	return &tel
}

// splitBrief extracts the first non-blank line as title and the rest as description;
// a first line too long for a title is cut and kept whole in the description.
func splitBrief(brief string) (string, string) {
	text := strings.ReplaceAll(brief, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	i := -1
	for idx, l := range lines {
		if strings.TrimSpace(l) != "" {
			i = idx
			break
		}
	}
	if i < 0 {
		return "", ""
	}
	first := strings.TrimSpace(lines[i])
	title := ShortTitle(first)
	if title != first {
		return title, strings.TrimSpace(strings.Join(lines[i:], "\n"))
	}
	return first, strings.TrimSpace(strings.Join(lines[i+1:], "\n"))
}

// IssueWords splits title and description as stored; returns ok=false when there is no title.
func IssueWords(title, description string) (string, string, bool) {
	t, rest := splitBrief(title)
	if t == "" {
		return "", "", false
	}
	desc := strings.TrimSpace(description)
	if rest != "" {
		desc = strings.TrimSpace(rest + "\n\n" + desc)
	}
	return t, desc, true
}

// FindingsOf splits text into one finding per non-blank line.
func FindingsOf(text string) []string {
	raw := strings.Split(text, "\n")
	out := make([]string, 0, len(raw))
	for _, l := range raw {
		if s := strings.TrimSpace(l); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func optJsNumToInt64Ptr(n *protocol.JsNumber) *int64 {
	if n == nil {
		return nil
	}
	v := int64(n.Get())
	return &v
}

func diffSlice[T comparable](was, now []T) (added, removed []T) {
	added = make([]T, 0)
	for _, v := range now {
		if !slices.Contains(was, v) {
			added = append(added, v)
		}
	}
	removed = make([]T, 0)
	for _, v := range was {
		if !slices.Contains(now, v) {
			removed = append(removed, v)
		}
	}
	return added, removed
}

// DiffIssueActivities computes structured property/status change records between two snapshots of the same issue.
func DiffIssueActivities(
	was protocol.Issue,
	now protocol.Issue,
	actor protocol.ActorRef,
	at int64,
	nextID func() string,
) []protocol.IssueActivityRecord {
	var payloads []protocol.IssueActivityPayload

	if was.Status != now.Status {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:          protocol.IssueActivityPayloadKindStatusChanged,
			StatusChanged: &protocol.IssueActivityStatusChanged{From: was.Status, To: now.Status},
		})
	}
	if !ptrEqual(was.StartAt, now.StartAt) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindStartAtChanged,
			StartAtChanged: &protocol.IssueActivityTimestampChanged{
				From: optJsNumToInt64Ptr(was.StartAt),
				To:   optJsNumToInt64Ptr(now.StartAt),
			},
		})
	}
	if !ptrEqual(was.DueAt, now.DueAt) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind: protocol.IssueActivityPayloadKindDueAtChanged,
			DueAtChanged: &protocol.IssueActivityTimestampChanged{
				From: optJsNumToInt64Ptr(was.DueAt),
				To:   optJsNumToInt64Ptr(now.DueAt),
			},
		})
	}

	var wasAssignee, nowAssignee *string
	if ag, ok := was.OpenAssignedAgent(); ok {
		wasAssignee = &ag
	}
	if ag, ok := now.OpenAssignedAgent(); ok {
		nowAssignee = &ag
	}
	if !ptrEqual(wasAssignee, nowAssignee) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:            protocol.IssueActivityPayloadKindAssigneeChanged,
			AssigneeChanged: &protocol.IssueActivityOptStringChanged{From: wasAssignee, To: nowAssignee},
		})
	}
	if !ptrEqual(was.Owner, now.Owner) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:         protocol.IssueActivityPayloadKindOwnerChanged,
			OwnerChanged: &protocol.IssueActivityOwnerChanged{From: clonePtr(was.Owner), To: clonePtr(now.Owner)},
		})
	}
	if was.Priority != now.Priority {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:            protocol.IssueActivityPayloadKindPriorityChanged,
			PriorityChanged: &protocol.IssueActivityPriorityChanged{From: was.Priority, To: now.Priority},
		})
	}
	if added, removed := diffSlice(was.Tags, now.Tags); len(added) > 0 || len(removed) > 0 {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:        protocol.IssueActivityPayloadKindTagsChanged,
			TagsChanged: &protocol.IssueActivityStringListChanged{Added: added, Removed: removed},
		})
	}
	if !ptrEqual(was.Parent, now.Parent) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:          protocol.IssueActivityPayloadKindParentChanged,
			ParentChanged: &protocol.IssueActivityOptStringChanged{From: clonePtr(was.Parent), To: clonePtr(now.Parent)},
		})
	}
	if added, removed := diffSlice(was.BlockedBy, now.BlockedBy); len(added) > 0 || len(removed) > 0 {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:                protocol.IssueActivityPayloadKindDependenciesChanged,
			DependenciesChanged: &protocol.IssueActivityStringListChanged{Added: added, Removed: removed},
		})
	}
	if added, removed := diffSlice(was.Relations, now.Relations); len(added) > 0 || len(removed) > 0 {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:             protocol.IssueActivityPayloadKindRelationsChanged,
			RelationsChanged: &protocol.IssueActivityRelationsChanged{Added: added, Removed: removed},
		})
	}
	if was.Title != now.Title {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:         protocol.IssueActivityPayloadKindTitleChanged,
			TitleChanged: &protocol.IssueActivityTitleChanged{From: was.Title, To: now.Title},
		})
	}
	if !ptrEqual(was.Repo, now.Repo) {
		payloads = append(payloads, protocol.IssueActivityPayload{
			Kind:        protocol.IssueActivityPayloadKindRepoChanged,
			RepoChanged: &protocol.IssueActivityOptStringChanged{From: clonePtr(was.Repo), To: clonePtr(now.Repo)},
		})
	}

	records := make([]protocol.IssueActivityRecord, len(payloads))
	for i, payload := range payloads {
		records[i] = protocol.IssueActivityRecord{
			Id:        nextID(),
			IssueId:   now.Id,
			Actor:     actor,
			Payload:   payload,
			CreatedAt: at,
		}
	}
	return records
}
