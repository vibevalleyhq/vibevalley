package blockeditor

import (
	"context"
	"encoding/json"
	"maps"

	myui "github.com/egoist/mygo/ui"
)

// Session retains collaborative widget state, active tab, and fault boundary state across frames.
type Session struct {
	state       map[string]json.RawMessage
	lastSource  string
	activeFault *Fault
	activeTab   string
	inputDrafts map[string]*myui.Signal[string]
	lastOutcome *EvalOutcome
	rev         *myui.Signal[uint64]
}

// NewSession constructs a Session initialized with optional state entries.
func NewSession(initial map[string]json.RawMessage) *Session {
	st := make(map[string]json.RawMessage, len(initial))
	maps.Copy(st, initial)
	return &Session{
		state:       st,
		inputDrafts: make(map[string]*myui.Signal[string]),
		rev:         myui.NewSignal[uint64](0),
	}
}

func (s *Session) bumpRev() {
	if s.rev != nil {
		s.rev.Set(s.rev.Get() + 1)
	}
}

// StateSnapshot returns a copy of the current widget state map.
func (s *Session) StateSnapshot() map[string]json.RawMessage {
	cp := make(map[string]json.RawMessage, len(s.state))
	maps.Copy(cp, s.state)
	return cp
}

// StateJSON returns the serialized JSON object of s's current state.
func (s *Session) StateJSON() string {
	return string(marshalStateMap(s.state))
}

// ActiveFault returns the current fault boundary error, if any.
func (s *Session) ActiveFault() *Fault {
	return s.activeFault
}

// ResetState clears widget state and clears any active fault.
func (s *Session) ResetState() {
	s.state = make(map[string]json.RawMessage)
	s.activeFault = nil
	s.lastOutcome = nil
	s.bumpRev()
}

// Eval renders source against the session's current state.
func (s *Session) Eval(ctx context.Context, source string, ctxInfo ContextInfo, limits Limits) (*EvalOutcome, *Fault) {
	if source != s.lastSource {
		s.lastSource = source
		s.activeFault = nil
	}
	if s.activeFault != nil {
		return nil, s.activeFault
	}
	outcome, fault := EvalRender(ctx, source, s.state, ctxInfo, limits)
	if fault != nil {
		s.activeFault = fault
		return nil, fault
	}
	s.lastOutcome = outcome
	return outcome, nil
}

// Dispatch invokes handlerID with eventValue, mutates session state, and returns the updated outcome.
func (s *Session) Dispatch(
	ctx context.Context,
	source string,
	ctxInfo ContextInfo,
	handlerID string,
	eventValue json.RawMessage,
	limits Limits,
) (*EvalOutcome, bool, *Fault) {
	prevJSON := s.StateJSON()
	outcome, fault := EvalWithEvent(ctx, source, s.state, ctxInfo, handlerID, eventValue, limits)
	if fault != nil {
		s.activeFault = fault
		return nil, false, fault
	}
	s.activeFault = nil
	s.lastOutcome = outcome
	nextJSON := string(marshalStateMap(outcome.State))
	changed := len(outcome.StateOps) > 0 || nextJSON != prevJSON
	if changed {
		s.state = make(map[string]json.RawMessage, len(outcome.State))
		maps.Copy(s.state, outcome.State)
	}
	for _, act := range outcome.Actions {
		if act.Action == "resetState" && !changed {
			s.state = make(map[string]json.RawMessage)
		}
	}
	s.bumpRev()
	return outcome, changed, nil
}

func (s *Session) inputSignal(key, initial string) *myui.Signal[string] {
	if sig, ok := s.inputDrafts[key]; ok {
		return sig
	}
	sig := myui.NewSignal(initial)
	s.inputDrafts[key] = sig
	return sig
}
