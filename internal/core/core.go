package core

import (
	"reflect"

	"vibevalley.dev/vibevalley/internal/game"
	"vibevalley.dev/vibevalley/internal/protocol"
)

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
			ptrInt64Equal(before.Working.QuietSince, after.Working.QuietSince))
	}
	return true
}

func ptrInt64Equal(a, b *int64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func ptrStringEqual(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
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
	dirty, touchedBoard := foldFact(state, fact)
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

// foldFact returns (dirty slices, whether issue statuses must be recomputed).
func foldFact(state *protocol.SpaceState, fact *protocol.Fact) (protocol.SliceMask, bool) {
	switch fact.Type {
	case protocol.FactTypeMediaChanged:
		f := fact.MediaChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		if state.Media != nil && sliceDeepEqual(*state.Media, f.Jobs) {
			return protocol.SliceMaskEmpty, false
		}
		cp := make([]protocol.MediaJob, len(f.Jobs))
		copy(cp, f.Jobs)
		state.Media = &cp
		return protocol.SliceMaskOps, false

	case protocol.FactTypeCallChanged:
		f := fact.CallChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		if state.Call == f.State && state.CallReason == f.Reason {
			return protocol.SliceMaskEmpty, false
		}
		state.Call = f.State
		state.CallReason = f.Reason
		return protocol.SliceMaskInbox, false

	case protocol.FactTypeSessionToolsReset:
		f := fact.SessionToolsReset
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		changed := withSession(state, f.Id, func(h *protocol.Session) {
			empty := []protocol.ToolConnection{}
			h.ToolConnections = &empty
		})
		if changed {
			return protocol.SliceMaskSessions, false
		}
		return protocol.SliceMaskEmpty, false

	case protocol.FactTypeSessionToolChanged:
		f := fact.SessionToolChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		changed := withSession(state, f.Id, func(h *protocol.Session) {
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
		})
		if changed {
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
		changed := withSession(state, f.Id, func(h *protocol.Session) {
			h.Subagents = cloneSessionSubagents(f.Subagents)
		})
		if changed {
			return protocol.SliceMaskSessions, false
		}
		return protocol.SliceMaskEmpty, false

	case protocol.FactTypeSessionPhaseChanged:
		f := fact.SessionPhaseChanged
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
		sameChan := ptrStringEqual(sessCh, f.Channel)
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
		if trackPlay {
			if state.Plays == nil {
				m := map[string]protocol.SessionPlay{}
				state.Plays = &m
			}
			before := game.PlayOf(state.Plays, f.Id)
			var play protocol.SessionPlay
			if f.Phase.Tag == protocol.PhaseKindWorking && f.Phase.Working != nil {
				if wasWorking {
					play = game.PlayedDoing(before, f.At, f.Phase.Working.Doing.Action, f.Phase.Working.Doing.Label)
				} else {
					play = game.PlayedRun(before, f.At)
				}
			} else {
				play = before
			}
			(*state.Plays)[f.Id] = play
		}
		return protocol.SliceMaskSessions | protocol.SliceMaskInbox | protocol.SliceMaskFarm, false

	case protocol.FactTypeMessageChanged:
		f := fact.MessageChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		if WithMessage(state, f.Message, f.At) {
			return protocol.SliceMaskCollab, false
		}
		return protocol.SliceMaskEmpty, false

	case protocol.FactTypeChannelChanged:
		f := fact.ChannelChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		if !WithChannel(state, f.Channel) {
			return protocol.SliceMaskEmpty, false
		}
		return protocol.SliceMaskCollab, false

	case protocol.FactTypeChannelRemoved:
		f := fact.ChannelRemoved
		if f == nil || state.Chat == nil {
			return protocol.SliceMaskEmpty, false
		}
		before := len(state.Chat.Channels)
		kept := make([]protocol.Channel, 0, before)
		for _, c := range state.Chat.Channels {
			if c.Id == f.Id {
				continue
			}
			if c.Parent != nil && *c.Parent == f.Id {
				continue
			}
			kept = append(kept, c)
		}
		state.Chat.Channels = kept
		if len(kept) != before {
			return protocol.SliceMaskCollab, false
		}
		return protocol.SliceMaskEmpty, false

	case protocol.FactTypeUserMentionsChanged:
		f := fact.UserMentionsChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		if !WithUserMentions(state, f.Mentions) {
			return protocol.SliceMaskEmpty, false
		}
		return protocol.SliceMaskCollab | protocol.SliceMaskInbox, false

	case protocol.FactTypeSessionChanged:
		f := fact.SessionChanged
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
		if IsFarmWorker(f.Session) {
			var play protocol.SessionPlay
			if was {
				play = game.PlayOf(state.Plays, f.Session.Id)
			} else {
				others := make([]*protocol.Session, len(state.Sessions))
				for i := range state.Sessions {
					others[i] = &state.Sessions[i]
				}
				station := game.FreeStation(state.Plays, others, FarmOf(f.Session), nil)
				play = game.EmptyPlay()
				play.Station = station
			}
			if state.Plays == nil {
				m := map[string]protocol.SessionPlay{}
				state.Plays = &m
			}
			(*state.Plays)[f.Session.Id] = play
		}
		state.Sessions = append(state.Sessions, cloneSession(f.Session))
		return protocol.SliceMaskBoard | protocol.SliceMaskSessions | protocol.SliceMaskInbox | protocol.SliceMaskFarm, true

	case protocol.FactTypeSessionReported:
		f := fact.SessionReported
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
			cp := game.CloneProgress(*f.Progress)
			state.Progress = &cp
			dirty |= protocol.SliceMaskFarm
		}
		if f.Station != nil && game.Stationed(state, f.Station.Id, f.Station.Station) {
			dirty |= protocol.SliceMaskFarm
		}
		return dirty, false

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

	case protocol.FactTypeConnectorChanged:
		f := fact.ConnectorChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		found := false
		for i := range state.Connectors {
			if state.Connectors[i].Id == f.Status.Id {
				if reflect.DeepEqual(state.Connectors[i], f.Status) {
					return protocol.SliceMaskEmpty, false
				}
				state.Connectors[i] = f.Status
				found = true
				break
			}
		}
		if !found {
			state.Connectors = append(state.Connectors, f.Status)
		}
		return protocol.SliceMaskCollab, false

	case protocol.FactTypeMachineChanged:
		f := fact.MachineChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		found := false
		for i := range state.Machines {
			if state.Machines[i].Id == f.Machine.Id {
				if reflect.DeepEqual(state.Machines[i], f.Machine) {
					return protocol.SliceMaskEmpty, false
				}
				state.Machines[i] = cloneMachine(f.Machine)
				found = true
				break
			}
		}
		if !found {
			state.Machines = append(state.Machines, cloneMachine(f.Machine))
		}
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
		return protocol.SliceMaskEmpty, false

	case protocol.FactTypeRuntimeInboxChanged:
		f := fact.RuntimeInboxChanged
		if f == nil {
			return protocol.SliceMaskEmpty, false
		}
		if sliceDeepEqual(state.RuntimeInboxItems, f.Items) {
			return protocol.SliceMaskEmpty, false
		}
		cp := make([]protocol.InboxItem, len(f.Items))
		copy(cp, f.Items)
		state.RuntimeInboxItems = cp
		return protocol.SliceMaskInbox, false

	default:
		return protocol.SliceMaskEmpty, false
	}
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
}

// NewCore creates a Core initialized with state at seq 0.
func NewCore(state protocol.SpaceState) *Core {
	return &Core{state: cloneSpaceState(&state), seq: 0}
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
		dirty := Reduce(&next, &fact)
		if dirty.IsEmpty() {
			continue
		}
		out.Dirty |= dirty
		out.Effects = append(out.Effects, game.GameEffectsOf(&before, &fact)...)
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
func (c *Core) FarmFrame(effects []protocol.GameEffect) protocol.FarmFrame {
	return FarmFrameOf(&c.state, effects, c.seq)
}
func (c *Core) SliceBundle(effects []protocol.GameEffect) protocol.SliceBundle {
	return SliceBundleOf(&c.state, effects, c.seq)
}
