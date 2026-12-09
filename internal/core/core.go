package core

import (
	"maps"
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

// BoardSliceOf builds a BoardSlice from SpaceState at seq.
func BoardSliceOf(state *protocol.SpaceState, seq int64) protocol.BoardSlice {
	var channels []protocol.Channel
	if state.Chat != nil {
		channels = state.Chat.Channels
	}
	issues := make([]protocol.Issue, len(state.Issues))
	for i := range state.Issues {
		issues[i] = cloneIssue(state.Issues[i])
	}
	var commits *protocol.CommitCount
	if state.Commits != nil {
		cp := cloneCommitCount(*state.Commits)
		commits = &cp
	}
	return protocol.BoardSlice{
		Seq:          seq,
		Issues:       issues,
		BoardSummary: BoardSummaryOf(state.Issues, state.Sessions, channels, nil),
		Commits:      commits,
		RepoHealth:   []protocol.RepoHealth{},
	}
}

// SessionsSliceOf builds a SessionsSlice from SpaceState at seq.
func SessionsSliceOf(state *protocol.SpaceState, seq int64) protocol.SessionsSlice {
	sIssues := sessionIssuesMap(state.Issues)
	views := make([]protocol.SessionView, len(state.Sessions))
	for i := range state.Sessions {
		h := state.Sessions[i]
		views[i] = SessionViewOf(h, sIssues[h.Id])
	}
	machines := make([]protocol.Machine, len(state.Machines))
	for i := range state.Machines {
		machines[i] = cloneMachine(state.Machines[i])
	}
	return protocol.SessionsSlice{
		Seq:      seq,
		Sessions: views,
		Machines: machines,
	}
}

// CollabSliceOf builds a CollabSlice from SpaceState at seq.
func CollabSliceOf(state *protocol.SpaceState, seq int64) protocol.CollabSlice {
	var chat *protocol.Chat
	if state.Chat != nil {
		cp := cloneChat(*state.Chat)
		SortChannelsForSidebar(cp.Channels)
		chat = &cp
	}
	connectors := make([]protocol.ConnectorStatus, len(state.Connectors))
	copy(connectors, state.Connectors)
	return protocol.CollabSlice{
		Seq:            seq,
		ChannelSummary: ChannelSummaryOf(chat),
		Chat:           chat,
		Connectors:     connectors,
	}
}

// InboxSliceOf builds an InboxSlice from SpaceState at seq.
func InboxSliceOf(state *protocol.SpaceState, seq int64) protocol.InboxSlice {
	return protocol.InboxSlice{
		Seq:        seq,
		Items:      inboxOfState(state),
		Call:       state.Call,
		CallReason: state.CallReason,
	}
}

// OpsSliceOf builds an OpsSlice from SpaceState at seq.
func OpsSliceOf(state *protocol.SpaceState, seq int64) protocol.OpsSlice {
	crons := make([]protocol.CronView, len(state.Crons))
	for i := range state.Crons {
		crons[i] = CronViewOf(state.Crons[i])
	}
	var media *[]protocol.MediaJob
	var mediaSlice []protocol.MediaJob
	if state.Media != nil {
		cp := make([]protocol.MediaJob, len(*state.Media))
		copy(cp, *state.Media)
		media = &cp
		mediaSlice = cp
	}
	return protocol.OpsSlice{
		Seq:          seq,
		Crons:        crons,
		Media:        media,
		MediaSummary: MediaSummaryOf(mediaSlice),
	}
}

// FarmFrameOf builds a FarmFrame from SpaceState + effects at seq.
func FarmFrameOf(state *protocol.SpaceState, effects []protocol.GameEffect, seq int64) protocol.FarmFrame {
	var progress *protocol.Progress
	if state.Progress != nil {
		cp := game.CloneProgress(*state.Progress)
		progress = &cp
	}
	eff := make([]protocol.GameEffect, len(effects))
	copy(eff, effects)
	return protocol.FarmFrame{
		Seq:      seq,
		View:     game.ViewOfState(state),
		Progress: progress,
		Effects:  eff,
	}
}

// SliceBundleOf builds all 6 slices into a single SliceBundle at seq.
func SliceBundleOf(state *protocol.SpaceState, effects []protocol.GameEffect, seq int64) protocol.SliceBundle {
	return protocol.SliceBundle{
		Seq:      seq,
		Board:    BoardSliceOf(state, seq),
		Sessions: SessionsSliceOf(state, seq),
		Collab:   CollabSliceOf(state, seq),
		Inbox:    InboxSliceOf(state, seq),
		Ops:      OpsSliceOf(state, seq),
		Farm:     FarmFrameOf(state, effects, seq),
	}
}

func doingViewOf(d protocol.Doing) protocol.DoingView {
	return protocol.DoingView{
		Action:     d.Action,
		Label:      d.Label,
		ActionText: sharedActionText(string(d.Action)),
	}
}

// SessionViewOf constructs the frame-ready SessionView for a Session and its linked Issue.
func SessionViewOf(h protocol.Session, issue *protocol.Issue) protocol.SessionView {
	var conflict *protocol.Conflict
	if issue != nil {
		conflict = issue.Conflict
	}
	var pv protocol.PhaseView
	switch h.Phase.Tag {
	case protocol.PhaseKindWorking:
		if h.Phase.Working != nil {
			var retryCp *protocol.Retry
			if h.Phase.Working.Retry != nil {
				cp := *h.Phase.Working.Retry
				retryCp = &cp
			}
			pv = protocol.PhaseView{
				Tag: protocol.PhaseKindWorking,
				Working: &protocol.PhaseWorkingView{
					Since:      h.Phase.Working.Since,
					QuietSince: cloneInt64Ptr(h.Phase.Working.QuietSince),
					Retry:      retryCp,
					Doing:      doingViewOf(h.Phase.Working.Doing),
				},
			}
		}
	case protocol.PhaseKindDone:
		pv = protocol.PhaseView{Tag: protocol.PhaseKindDone, Done: &protocol.PhaseDone{}}
	case protocol.PhaseKindFailed:
		pv = protocol.PhaseView{Tag: protocol.PhaseKindFailed, Failed: &protocol.PhaseFailed{}}
	case protocol.PhaseKindResting:
		pv = protocol.PhaseView{Tag: protocol.PhaseKindResting, Resting: &protocol.PhaseResting{}}
	case protocol.PhaseKindClosed:
		var closedCp *protocol.PhaseClosed
		if h.Phase.Closed != nil {
			cp := *h.Phase.Closed
			closedCp = &cp
		}
		pv = protocol.PhaseView{Tag: protocol.PhaseKindClosed, Closed: closedCp}
	}

	var issueId *protocol.IssueId
	if issue != nil {
		id := issue.Id
		issueId = &id
	} else if id, ok := h.IssueId(); ok {
		issueId = &id
	}
	var channelId *string
	if ch, ok := h.ChannelId(); ok {
		channelId = &ch
	}
	var repoName *string
	if r, ok := h.RepoName(); ok {
		repoName = &r
	}
	var toolConns *[]protocol.ToolConnection
	if h.ToolConnections != nil {
		cp := make([]protocol.ToolConnection, len(*h.ToolConnections))
		copy(cp, *h.ToolConnections)
		toolConns = &cp
	}
	bindings := make([]protocol.ContextRef, len(h.Bindings))
	copy(bindings, h.Bindings)

	var lastRun *protocol.LastRun
	if h.LastRun != nil {
		cp := cloneLastRun(*h.LastRun)
		lastRun = &cp
	}
	var spent *protocol.Spent
	if h.Spent != nil {
		cp := *h.Spent
		spent = &cp
	}

	return protocol.SessionView{
		Id:              h.Id,
		Controller:      h.Controller,
		Role:            cloneAgentRolePtr(h.Role),
		Subject:         cloneSessionSubject(h.Subject),
		Mode:            cloneSessionModePtr(h.Mode),
		Name:            h.Name,
		Profile:         cloneStringPtr(h.Profile),
		Runtime:         h.Runtime,
		Brief:           h.Brief,
		Cwd:             cloneStringPtr(h.Cwd),
		Policy:          cloneExecutionPolicy(h.Policy),
		Bindings:        bindings,
		HiredAt:         h.HiredAt,
		Runs:            h.Runs,
		Phase:           pv,
		LastRun:         lastRun,
		Spent:           spent,
		Subagents:       cloneSessionSubagents(h.Subagents),
		ToolConnections: toolConns,
		Telemetry:       SettledSessionTelemetry(h),
		Machine:         cloneStringPtr(h.Machine),
		PhaseText:       phaseWords(h, conflict),
		Issue:           issueId,
		Channel:         channelId,
		Repo:            repoName,
		Orchestrator:    h.IsOrchestrator(),
		FreeUser:        h.IsFreeUser(),
	}
}

// CronViewOf formats a Cron with its human-readable whenText and nextText.
func CronViewOf(c protocol.Cron) protocol.CronView {
	whenText := WhenText(c.When, c.Tz)
	nextText := NextText(c)
	return protocol.CronView{
		Id:       c.Id,
		Name:     c.Name,
		Text:     c.Text,
		Channel:  c.Channel,
		Agent:    cloneStringPtr(c.Agent),
		Repo:     cloneStringPtr(c.Repo),
		When:     cloneCronWhen(c.When),
		Tz:       c.Tz,
		Enabled:  c.Enabled,
		Created:  c.Created,
		LastRun:  cloneInt64Ptr(c.LastRun),
		By:       c.By,
		Pending:  c.Pending,
		WhenText: whenText,
		NextText: nextText,
	}
}

func isActiveMediaPhase(phase protocol.MediaPhase) bool {
	switch phase {
	case protocol.MediaPhaseQueued, protocol.MediaPhaseGenerating, protocol.MediaPhaseDownloading:
		return true
	default:
		return false
	}
}

// MediaSummaryOf counts active file-producing media jobs (excluding understanding jobs).
func MediaSummaryOf(media []protocol.MediaJob) protocol.MediaSummary {
	activeIds := []string{}
	for _, job := range media {
		switch {
		case job.Image != nil:
			if isActiveMediaPhase(job.Image.Phase) {
				activeIds = append(activeIds, job.Image.Id)
			}
		case job.Speech != nil:
			if isActiveMediaPhase(job.Speech.Phase) {
				activeIds = append(activeIds, job.Speech.Id)
			}
		case job.Audio != nil:
			if isActiveMediaPhase(job.Audio.Phase) {
				activeIds = append(activeIds, job.Audio.Id)
			}
		case job.Understanding != nil:
			// Understanding jobs produce no file; excluded.
		}
	}
	return protocol.MediaSummary{
		ActiveCount: int64(len(activeIds)),
		ActiveIds:   activeIds,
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

// Deep clone helpers so Core.Apply transitions and overlays never alias mutable slices/maps.

func cloneStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneInt64Ptr(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneAgentRolePtr(p *protocol.AgentRole) *protocol.AgentRole {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneSessionModePtr(p *protocol.SessionMode) *protocol.SessionMode {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneSessionSubject(s *protocol.SessionSubject) *protocol.SessionSubject {
	if s == nil {
		return nil
	}
	cp := *s
	return &cp
}

func cloneExecutionPolicy(p protocol.ExecutionPolicy) protocol.ExecutionPolicy {
	cp := p
	cp.Repo = cloneStringPtr(p.Repo)
	return cp
}

func clonePhase(p protocol.Phase) protocol.Phase {
	cp := protocol.Phase{Tag: p.Tag}
	if p.Working != nil {
		w := *p.Working
		w.QuietSince = cloneInt64Ptr(p.Working.QuietSince)
		if p.Working.Retry != nil {
			r := *p.Working.Retry
			w.Retry = &r
		}
		cp.Working = &w
	}
	if p.Done != nil {
		d := *p.Done
		cp.Done = &d
	}
	if p.Failed != nil {
		f := *p.Failed
		cp.Failed = &f
	}
	if p.Resting != nil {
		r := *p.Resting
		cp.Resting = &r
	}
	if p.Closed != nil {
		cl := *p.Closed
		cp.Closed = &cl
	}
	return cp
}

func cloneIssueAnswer(a protocol.IssueAnswer) protocol.IssueAnswer {
	cp := a
	if a.Evidence != nil {
		cp.Evidence = append([]string{}, a.Evidence...)
	}
	if a.Unsure != nil {
		cp.Unsure = append([]string{}, a.Unsure...)
	}
	if a.Next != nil {
		cp.Next = append([]string{}, a.Next...)
	}
	return cp
}

func cloneLastRun(lr protocol.LastRun) protocol.LastRun {
	cp := lr
	if lr.Spent != nil {
		s := *lr.Spent
		cp.Spent = &s
	}
	if lr.Answer != nil {
		a := cloneIssueAnswer(*lr.Answer)
		cp.Answer = &a
	}
	if lr.Fix != nil {
		f := *lr.Fix
		cp.Fix = &f
	}
	return cp
}

func cloneSessionSubagents(s *protocol.SessionSubagents) *protocol.SessionSubagents {
	if s == nil {
		return nil
	}
	cp := *s
	cp.DisconnectedAt = cloneInt64Ptr(s.DisconnectedAt)
	if s.Threads != nil {
		cp.Threads = make([]protocol.SubagentThread, len(s.Threads))
		for i, th := range s.Threads {
			t := th
			if th.Steps != nil {
				st := append([]protocol.SubagentStep{}, *th.Steps...)
				t.Steps = &st
			}
			cp.Threads[i] = t
		}
	}
	if s.Waits != nil {
		cp.Waits = make([]protocol.SubagentWait, len(s.Waits))
		for i, w := range s.Waits {
			wc := w
			if w.Targets != nil {
				wc.Targets = append([]string{}, w.Targets...)
			}
			cp.Waits[i] = wc
		}
	}
	return &cp
}

func cloneSession(s protocol.Session) protocol.Session {
	cp := s
	cp.Role = cloneAgentRolePtr(s.Role)
	cp.Subject = cloneSessionSubject(s.Subject)
	cp.Mode = cloneSessionModePtr(s.Mode)
	cp.Profile = cloneStringPtr(s.Profile)
	cp.Cwd = cloneStringPtr(s.Cwd)
	cp.Policy = cloneExecutionPolicy(s.Policy)
	if s.Bindings != nil {
		cp.Bindings = append([]protocol.ContextRef{}, s.Bindings...)
	}
	cp.Phase = clonePhase(s.Phase)
	if s.LastRun != nil {
		lr := cloneLastRun(*s.LastRun)
		cp.LastRun = &lr
	}
	if s.Spent != nil {
		sp := *s.Spent
		cp.Spent = &sp
	}
	cp.Subagents = cloneSessionSubagents(s.Subagents)
	if s.ToolConnections != nil {
		tc := append([]protocol.ToolConnection{}, *s.ToolConnections...)
		cp.ToolConnections = &tc
	}
	if s.Telemetry != nil {
		tel := *s.Telemetry
		cp.Telemetry = &tel
	}
	cp.Machine = cloneStringPtr(s.Machine)
	return cp
}

func cloneIssue(iss protocol.Issue) protocol.Issue {
	cp := iss
	cp.Parent = cloneStringPtr(iss.Parent)
	cp.Repo = cloneStringPtr(iss.Repo)
	cp.MachineId = cloneStringPtr(iss.MachineId)
	cp.AssignedAgent = cloneStringPtr(iss.AssignedAgent)
	cp.Rank = cloneInt64Ptr(iss.Rank)
	cp.QueuedAt = cloneInt64Ptr(iss.QueuedAt)
	cp.ClosedAt = cloneInt64Ptr(iss.ClosedAt)
	cp.Cron = cloneStringPtr(iss.Cron)
	cp.ReviewedAt = cloneInt64Ptr(iss.ReviewedAt)
	cp.AcceptanceNoteId = cloneStringPtr(iss.AcceptanceNoteId)
	if iss.Sessions != nil {
		cp.Sessions = append([]protocol.SessionId{}, iss.Sessions...)
	}
	if iss.Assignments != nil {
		cp.Assignments = make([]protocol.Assignment, len(iss.Assignments))
		for i, a := range iss.Assignments {
			ac := a
			ac.EndedAt = cloneInt64Ptr(a.EndedAt)
			if a.Executions != nil {
				ac.Executions = append([]protocol.Execution{}, a.Executions...)
			}
			cp.Assignments[i] = ac
		}
	}
	if iss.BlockedBy != nil {
		cp.BlockedBy = append([]protocol.IssueId{}, iss.BlockedBy...)
	}
	if iss.Tags != nil {
		cp.Tags = append([]string{}, iss.Tags...)
	}
	if iss.Moves != nil {
		cp.Moves = append([]protocol.IssueMoveOption{}, iss.Moves...)
	}
	if iss.Findings != nil {
		cp.Findings = append([]protocol.Finding{}, iss.Findings...)
	}
	if iss.Questions != nil {
		cp.Questions = make([]protocol.Question, len(iss.Questions))
		for i, q := range iss.Questions {
			qc := q
			if q.Options != nil {
				qc.Options = append([]string{}, q.Options...)
			}
			cp.Questions[i] = qc
		}
	}
	if iss.LastRun != nil {
		lr := *iss.LastRun
		cp.LastRun = &lr
	}
	if iss.Answer != nil {
		a := cloneIssueAnswer(*iss.Answer)
		cp.Answer = &a
	}
	if iss.Conflict != nil {
		c := *iss.Conflict
		c.Files = append([]string{}, iss.Conflict.Files...)
		cp.Conflict = &c
	}
	if iss.Stage.Acts != nil {
		cp.Stage.Acts = append([]protocol.IssueAction{}, iss.Stage.Acts...)
	}
	if iss.Attachments != nil {
		cp.Attachments = append([]protocol.Attachment{}, iss.Attachments...)
	}
	if iss.Relations != nil {
		cp.Relations = append([]protocol.IssueRelation{}, iss.Relations...)
	}
	if iss.Projects != nil {
		cp.Projects = append([]string{}, iss.Projects...)
	}
	if iss.Acceptance != nil {
		a := *iss.Acceptance
		cp.Acceptance = &a
	}
	return cp
}

func cloneCommitCount(c protocol.CommitCount) protocol.CommitCount {
	cp := c
	if c.Repos != nil {
		cp.Repos = append([]protocol.Repo{}, c.Repos...)
	}
	return cp
}

func cloneCronWhen(w protocol.CronWhen) protocol.CronWhen {
	cp := w
	if w.Weekly != nil {
		wk := *w.Weekly
		if w.Weekly.Days != nil {
			wk.Days = append([]int64{}, w.Weekly.Days...)
		}
		cp.Weekly = &wk
	}
	return cp
}

func cloneCron(c protocol.Cron) protocol.Cron {
	cp := c
	cp.Agent = cloneStringPtr(c.Agent)
	cp.Repo = cloneStringPtr(c.Repo)
	cp.LastRun = cloneInt64Ptr(c.LastRun)
	cp.When = cloneCronWhen(c.When)
	return cp
}

func cloneMachine(m protocol.Machine) protocol.Machine {
	cp := m
	if m.Runtimes != nil {
		cp.Runtimes = append([]string{}, m.Runtimes...)
	}
	return cp
}

func cloneChat(c protocol.Chat) protocol.Chat {
	cp := protocol.Chat{
		Channels:     make([]protocol.Channel, len(c.Channels)),
		UserMentions: make([]protocol.UserMention, len(c.UserMentions)),
	}
	copy(cp.Channels, c.Channels)
	copy(cp.UserMentions, c.UserMentions)
	return cp
}

func cloneSpaceState(s *protocol.SpaceState) protocol.SpaceState {
	cp := protocol.SpaceState{
		Call:       s.Call,
		CallReason: s.CallReason,
	}
	if s.Media != nil {
		m := make([]protocol.MediaJob, len(*s.Media))
		copy(m, *s.Media)
		cp.Media = &m
	}
	if s.Chat != nil {
		ch := cloneChat(*s.Chat)
		cp.Chat = &ch
	}
	if s.Commits != nil {
		cm := cloneCommitCount(*s.Commits)
		cp.Commits = &cm
	}
	if s.Progress != nil {
		pr := game.CloneProgress(*s.Progress)
		cp.Progress = &pr
	}
	cp.Issues = make([]protocol.Issue, len(s.Issues))
	for i := range s.Issues {
		cp.Issues[i] = cloneIssue(s.Issues[i])
	}
	cp.Connectors = make([]protocol.ConnectorStatus, len(s.Connectors))
	copy(cp.Connectors, s.Connectors)
	cp.Machines = make([]protocol.Machine, len(s.Machines))
	for i := range s.Machines {
		cp.Machines[i] = cloneMachine(s.Machines[i])
	}
	cp.Sessions = make([]protocol.Session, len(s.Sessions))
	for i := range s.Sessions {
		cp.Sessions[i] = cloneSession(s.Sessions[i])
	}
	cp.Crons = make([]protocol.Cron, len(s.Crons))
	for i := range s.Crons {
		cp.Crons[i] = cloneCron(s.Crons[i])
	}
	if s.Plays != nil {
		m := make(map[string]protocol.SessionPlay, len(*s.Plays))
		for k, v := range *s.Plays {
			m[k] = game.CloneSessionPlay(v)
		}
		cp.Plays = &m
	}
	cp.RuntimeInboxItems = make([]protocol.InboxItem, len(s.RuntimeInboxItems))
	copy(cp.RuntimeInboxItems, s.RuntimeInboxItems)
	return cp
}

// CopyStringMap clones a string-to-T map without aliasing.
func copyStringMap[V any](m map[string]V) map[string]V {
	if m == nil {
		return nil
	}
	out := make(map[string]V, len(m))
	maps.Copy(out, m)
	return out
}
