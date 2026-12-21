package genui

import (
	"strings"

	myui "github.com/egoist/mygo/ui"
	kit "vibevalley.dev/vibevalley/pkg/genui"
)

// Session holds incremental ui-component stream state, reactive GenUiRuntime,
// resolved snapshot cache, and persistent per-binding UI signals so live dragging
// and keyboard focus survive both state edits and streaming chunk arrivals.
type Session struct {
	components    *kit.ComponentStream
	lastSpec      string
	lastStreaming bool
	interrupted   bool
	runtime       *kit.GenUiRuntime
	errMsg        string
	cachedDocGen  uint64
	cachedRev     uint64
	hasCache      bool
	cachedDoc     kit.ResolvedDoc
	rev           *myui.Signal[uint64]
	docRev        *myui.Signal[uint64]
	numSigs       map[string]*myui.Signal[float64]
	boolSigs      map[string]*myui.Signal[bool]
}

// NewSession creates a new empty interactive UI Session.
func NewSession() *Session {
	return &Session{
		runtime:  kit.NewRuntime(),
		rev:      myui.NewSignal[uint64](0),
		docRev:   myui.NewSignal[uint64](0),
		numSigs:  make(map[string]*myui.Signal[float64]),
		boolSigs: make(map[string]*myui.Signal[bool]),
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
	s.numSigs = make(map[string]*myui.Signal[float64])
	s.boolSigs = make(map[string]*myui.Signal[bool])
}

func (s *Session) numberSignal(bind string, initial float64) *myui.Signal[float64] {
	if s.numSigs == nil {
		s.numSigs = make(map[string]*myui.Signal[float64])
	}
	if sig, ok := s.numSigs[bind]; ok && sig != nil {
		return sig
	}
	sig := myui.NewSignal(initial)
	s.numSigs[bind] = sig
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

func (s *Session) syncControlSignal(key string, val kit.StateValue) {
	switch val.Kind {
	case kit.ValueNumber:
		if sig, ok := s.numSigs[key]; ok && sig != nil && sig.Peek() != val.Number {
			sig.Set(val.Number)
		}
	case kit.ValueBool:
		if sig, ok := s.boolSigs[key]; ok && sig != nil && sig.Peek() != val.Bool {
			sig.Set(val.Bool)
		}
	}
}

// Runtime returns the underlying pkg/genui.GenUiRuntime.
func (s *Session) Runtime() *kit.GenUiRuntime {
	return s.runtime
}

// HasError reports whether parsing the current ui fence failed.
func (s *Session) HasError() bool {
	return s.errMsg != ""
}

// Error returns the parse error message if any.
func (s *Session) Error() string {
	return s.errMsg
}

// Interrupted reports whether the surrounding Markdown ui fence ended unclosed.
func (s *Session) Interrupted() bool {
	return s.interrupted
}

// Resolve returns the evaluated UI tree snapshot, reusing the cached snapshot when
// neither the document generation nor state revision changed.
func (s *Session) Resolve() kit.ResolvedDoc {
	docGen := s.runtime.Doc().Generation
	stateRev := s.runtime.StateRevision()
	if s.hasCache && s.cachedDocGen == docGen && s.cachedRev == stateRev {
		return s.cachedDoc
	}
	doc := s.runtime.ResolveTree()
	s.cachedDocGen = docGen
	s.cachedRev = stateRev
	s.cachedDoc = doc
	s.hasCache = true
	return doc
}

func (s *Session) resolveNodeByID(id string) (kit.ResolvedNode, bool) {
	doc := s.Resolve()
	if doc.Root == nil {
		return kit.ResolvedNode{}, false
	}
	found := doc.FindNode(id)
	if found == nil {
		return kit.ResolvedNode{}, false
	}
	return *found, true
}

func (s *Session) updateState(key string, val kit.StateValue) bool {
	if _, err := s.runtime.SetState(key, val); err != nil {
		return false
	}
	s.hasCache = false
	s.syncControlSignal(key, val)
	s.bumpRev()
	return true
}

// Feed incrementally pushes updated ui fence text into the mounted session and notifies
// reactive subscribers (keyed myui.For rows + status footer) without remounting controls.
// Call Feed from an Effect or event handler, never from inside a Render/Memo body.
func (s *Session) Feed(spec string, streaming bool) bool {
	return s.FeedStatus(spec, streaming, false)
}

// FeedStatus is like Feed and also updates whether the surrounding Markdown fence ended unclosed.
func (s *Session) FeedStatus(spec string, streaming, interrupted bool) bool {
	changed := s.syncQuiet(spec, streaming, interrupted)
	if changed {
		s.bumpDocRev()
		s.bumpRev()
	}
	return changed
}

// syncQuiet applies incremental ui fence text to the runtime without writing reactive signals.
// Safe to call synchronously during initial Render before reactive regions subscribe.
func (s *Session) syncQuiet(spec string, streaming, interrupted bool) bool {
	effectiveStreaming := streaming || interrupted
	reset := s.components == nil ||
		!strings.HasPrefix(spec, s.lastSpec) ||
		(!s.lastStreaming && (spec != s.lastSpec || effectiveStreaming))
	if reset {
		s.components = &kit.ComponentStream{}
		s.runtime = kit.NewRuntime()
		s.lastSpec = ""
		s.lastStreaming = true
		s.interrupted = false
		s.hasCache = false
		s.errMsg = ""
		s.resetControlSignals()
	}
	interruptedChanged := s.interrupted != interrupted
	s.interrupted = interrupted
	if s.errMsg != "" || (spec == s.lastSpec && effectiveStreaming == s.lastStreaming) {
		return reset || interruptedChanged
	}
	prevGen := s.runtime.Doc().Generation
	prevErr := s.errMsg
	if err := s.components.Push(s.runtime, spec[len(s.lastSpec):], !effectiveStreaming); err != nil {
		s.errMsg = err.Error()
	}
	s.hasCache = false
	s.lastSpec, s.lastStreaming = spec, effectiveStreaming
	return reset || interruptedChanged || s.runtime.Doc().Generation != prevGen || s.errMsg != prevErr
}
