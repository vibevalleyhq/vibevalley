package rich

import (
	"context"
	"encoding/json"
	"strings"

	myui "github.com/egoist/mygo/ui"
	kit "vibevalley.dev/vibevalley/pkg/genui"
)

// Selection carries the displayed label and scalar value of a visible user-configured control
// for optional insertion into the chat composer draft.
type Selection struct {
	Label string
	Value string
}

// Session holds stateful streaming TSX reconciliation (`pkg/genui.Session`) and persistent
// per-slot MyGo signals so active slider drags and keyboard focus survive both state dispatches
// and progressive streaming token arrivals.
type Session struct {
	program       *kit.Session
	ctxInfo       kit.Context
	onStateChange func(string)
	onAction      func(kit.Action)
	lastSpec      string
	lastStreaming bool
	interrupted   bool
	rev           *myui.Signal[uint64]
	docRev        *myui.Signal[uint64]
	f32Sigs       map[string]*myui.Signal[float32]
	boolSigs      map[string]*myui.Signal[bool]
	strSigs       map[string]*myui.Signal[string]
}

// NewSession creates a new interactive TSX UI Session.
func NewSession() *Session {
	return &Session{
		program:  kit.NewSession(),
		rev:      myui.NewSignal[uint64](0),
		docRev:   myui.NewSignal[uint64](0),
		f32Sigs:  make(map[string]*myui.Signal[float32]),
		boolSigs: make(map[string]*myui.Signal[bool]),
		strSigs:  make(map[string]*myui.Signal[string]),
	}
}

func (s *Session) bumpRev() {
	if s.rev != nil {
		s.rev.Set(s.rev.Peek() + 1)
	}
}

func (s *Session) bumpDocRev() {
	if s.docRev != nil {
		s.docRev.Set(s.docRev.Peek() + 1)
	}
}

func (s *Session) resetControlSignals() {
	s.f32Sigs = make(map[string]*myui.Signal[float32])
	s.boolSigs = make(map[string]*myui.Signal[bool])
	s.strSigs = make(map[string]*myui.Signal[string])
}

func (s *Session) float32Signal(bind string, initial float32) *myui.Signal[float32] {
	if s.f32Sigs == nil {
		s.f32Sigs = make(map[string]*myui.Signal[float32])
	}
	if sig, ok := s.f32Sigs[bind]; ok && sig != nil {
		return sig
	}
	sig := myui.NewSignal(initial)
	s.f32Sigs[bind] = sig
	return sig
}

func (s *Session) boolSignal(bind string, initial bool) *myui.Signal[bool] {
	if s.boolSigs == nil {
		s.boolSigs = make(map[string]*myui.Signal[bool])
	}
	if sig, ok := s.boolSigs[bind]; ok && sig != nil {
		return sig
	}
	sig := myui.NewSignal(initial)
	s.boolSigs[bind] = sig
	return sig
}

func (s *Session) stringSignal(bind string, initial string) *myui.Signal[string] {
	if s.strSigs == nil {
		s.strSigs = make(map[string]*myui.Signal[string])
	}
	if sig, ok := s.strSigs[bind]; ok && sig != nil {
		return sig
	}
	sig := myui.NewSignal(initial)
	s.strSigs[bind] = sig
	return sig
}

// Program returns the underlying pkg/genui.Session.
func (s *Session) Program() *kit.Session {
	if s.program == nil {
		s.program = kit.NewSession()
	}
	return s.program
}

func (s *Session) configureHost(ctxInfo kit.Context, limits *kit.Limits, onStateChange func(string), onAction func(kit.Action)) {
	s.ctxInfo = ctxInfo
	s.onStateChange = onStateChange
	s.onAction = onAction
	if limits != nil {
		s.Program().SetLimits(*limits)
	}
}

// ResetState clears all hook state and faults on s and notifies reactive subscribers.
func (s *Session) ResetState() {
	s.Program().ResetState()
	s.lastSpec = ""
	s.resetControlSignals()
	if s.onStateChange != nil {
		s.onStateChange("{}")
	}
	if s.onAction != nil {
		s.onAction(kit.Action{Name: "resetState"})
	}
	s.bumpDocRev()
	s.bumpRev()
}

func (s *Session) dispatch(handlerID string, payload json.RawMessage, dark bool) {
	if handlerID == "" {
		return
	}
	prog := s.Program()
	prevRev := prog.StateRevision()
	ctxInfo := s.ctxInfo
	ctxInfo.Dark = dark
	_, _ = prog.Dispatch(context.Background(), handlerID, payload, ctxInfo)
	if prog.StateRevision() != prevRev && s.onStateChange != nil {
		s.onStateChange(prog.StateJSON())
	}
	if actions := prog.DrainActions(); len(actions) > 0 && s.onAction != nil {
		for _, act := range actions {
			s.onAction(act)
		}
	}
	s.bumpRev()
}

// HasError reports whether compiling or evaluating the current ui fence failed.
func (s *Session) HasError() bool {
	return s.program != nil && s.program.Fault() != nil
}

// Error returns the compile or runtime error message if any.
func (s *Session) Error() string {
	if s.program != nil && s.program.Fault() != nil {
		return s.program.Fault().Error()
	}
	return ""
}

// Interrupted reports whether the surrounding Markdown ui fence ended unclosed.
func (s *Session) Interrupted() bool {
	return s.interrupted
}

// Spec returns the latest raw TSX source string synced into s.
func (s *Session) Spec() string {
	return s.lastSpec
}

// Feed pushes updated TSX source into the mounted session from an Effect or event handler.
func (s *Session) Feed(spec string, streaming bool) bool {
	return s.FeedStatus(spec, streaming, false)
}

// FeedStatus updates TSX source, streaming flag, and fence-interrupted status.
func (s *Session) FeedStatus(spec string, streaming, interrupted bool) bool {
	changed := s.syncQuiet(spec, streaming, interrupted)
	if changed {
		s.bumpDocRev()
		s.bumpRev()
	}
	return changed
}

// syncQuiet applies TSX source updates without mutating reactive signals so it is safe
// to call inside tracked Render/For/Dynamic readers.
func (s *Session) syncQuiet(spec string, streaming, interrupted bool) bool {
	if s.program == nil {
		s.program = kit.NewSession()
	}
	effectiveStreaming := streaming || interrupted
	// Reset hook state only when the document diverges onto a completely different prefix
	// (e.g., an edited message or replaced block), preserving user state across forward
	// streaming chunks AND backward/forward stream progress scrubbing.
	diverged := s.lastSpec != "" &&
		!strings.HasPrefix(spec, s.lastSpec) &&
		!strings.HasPrefix(s.lastSpec, spec)
	if diverged {
		s.program = kit.NewSession()
		s.resetControlSignals()
	}
	interruptedChanged := s.interrupted != interrupted
	s.interrupted = interrupted
	changed := s.program.Sync(context.Background(), spec, effectiveStreaming, s.ctxInfo)
	s.lastSpec = spec
	s.lastStreaming = effectiveStreaming
	return diverged || interruptedChanged || changed
}
