package genui

import (
	"encoding/json"
	"fmt"
	"strings"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/widgets"
	genuikit "vibevalley.dev/vibevalley/pkg/genui"
)

// ActionEvent is emitted when an interactive control inside GenUI mutates state.
type ActionEvent struct {
	Action    string `json:"action"`
	Payload   string `json:"payload"`
	StateJSON string `json:"stateJson"`
}

// Session holds incremental JSONL stream state, reactive GenUiRuntime, and resolved tree cache.
type Session struct {
	initialized   bool
	lastSpec      string
	lastStreaming bool
	isSingleDoc   bool
	runtime       *genuikit.GenUiRuntime
	errors        []string
	cachedDocGen  uint64
	cachedRev     uint64
	hasCache      bool
	cachedDoc     genuikit.ResolvedDoc
	rev           *myui.Signal[uint64]
}

// NewSession creates a new empty GenUI Session.
func NewSession() *Session {
	return &Session{
		runtime: genuikit.NewRuntime(),
		rev:     myui.NewSignal[uint64](0),
	}
}

func (s *Session) bumpRev() {
	if s.rev != nil {
		s.rev.Set(s.rev.Get() + 1)
	}
}

// Runtime returns the underlying pkg/genui.GenUiRuntime.
func (s *Session) Runtime() *genuikit.GenUiRuntime {
	return s.runtime
}

// Errors returns any JSONL stream or patch errors recorded during Sync.
func (s *Session) Errors() []string {
	out := make([]string, len(s.errors))
	copy(out, s.errors)
	return out
}

// StateJSON returns the serialized JSON object of the runtime state store.
func (s *Session) StateJSON() string {
	b, err := json.Marshal(s.runtime.State().Entries())
	if err != nil {
		return "{}"
	}
	return string(b)
}

// Resolve returns the resolved UI tree snapshot, reusing the cached snapshot when
// neither the document generation nor state revision changed.
func (s *Session) Resolve() genuikit.ResolvedDoc {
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

// SetState updates key in the GenUI reactive state store and returns the resulting ActionEvent.
func (s *Session) SetState(key string, val genuikit.StateValue) (ActionEvent, bool) {
	summary := formatStateSummary(val)
	if _, err := s.runtime.SetState(key, val); err != nil {
		return ActionEvent{}, false
	}
	s.hasCache = false
	s.bumpRev()
	return ActionEvent{
		Action:    "state_change",
		Payload:   fmt.Sprintf("%s=%s", key, summary),
		StateJSON: s.StateJSON(),
	}, true
}

func (s *Session) applyExternalState(ext map[string]genuikit.StateValue) bool {
	if len(ext) == 0 {
		return false
	}
	prevRev := s.runtime.StateRevision()
	for k, v := range ext {
		_, _ = s.runtime.SetState(k, v)
	}
	changed := s.runtime.StateRevision() != prevRev
	if changed {
		s.hasCache = false
	}
	return changed
}

// Sync ingests a JSONL prefix stream (or standalone GenUiSpec JSON when streaming is false),
// preserving user state edits and incremental node generations across streaming updates.
// Returns true when the resolved tree or fallback view changed.
func (s *Session) Sync(spec string, streaming bool, externalState map[string]genuikit.StateValue) bool {
	if s.initialized && spec == s.lastSpec && streaming == s.lastStreaming {
		return s.applyExternalState(externalState)
	}

	if s.initialized && !s.isSingleDoc && s.lastSpec != "" && strings.HasPrefix(spec, s.lastSpec) {
		prevDocGen := s.runtime.Doc().Generation
		prevStateRev := s.runtime.StateRevision()
		prevErrCount := len(s.errors)
		prevStreaming := s.lastStreaming

		delta := spec[len(s.lastSpec):]
		if delta != "" {
			collectErrors(s.runtime.PushChunk(delta), &s.errors)
		}
		if !streaming && s.lastStreaming {
			collectErrors(s.runtime.FinishStream(), &s.errors)
		}
		s.lastSpec = spec
		s.lastStreaming = streaming
		s.applyExternalState(externalState)

		changed := s.runtime.Doc().Generation != prevDocGen ||
			s.runtime.StateRevision() != prevStateRev ||
			len(s.errors) != prevErrCount ||
			streaming != prevStreaming
		if changed {
			s.hasCache = false
		}
		showingFallback := s.runtime.Doc().RootID == nil && !streaming
		return changed || showingFallback
	}

	s.initialized = true
	s.runtime = genuikit.NewRuntime()
	s.errors = nil
	s.isSingleDoc = false
	s.hasCache = false

	trimmed := strings.TrimSpace(spec)
	if trimmed != "" {
		collectErrors(s.runtime.PushChunk(spec), &s.errors)
		if !streaming {
			collectErrors(s.runtime.FinishStream(), &s.errors)
		}

		if !streaming && len(s.runtime.Doc().Nodes) == 0 && len(s.errors) > 0 && strings.HasPrefix(trimmed, "{") {
			var parsed genuikit.GenUiSpec
			if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
				if rt, gerr := genuikit.FromSpec(parsed); gerr == nil {
					s.runtime = rt
					s.errors = nil
					s.isSingleDoc = true
				}
			}
		}
	}

	s.applyExternalState(externalState)
	s.lastSpec = spec
	s.lastStreaming = streaming
	return true
}

func collectErrors(events []genuikit.RuntimeEvent, out *[]string) {
	for _, ev := range events {
		if ev.Kind == genuikit.RuntimeEventError && ev.Error != nil {
			*out = append(*out, fmt.Sprintf("line %d: %s", ev.Line, ev.Error.Error()))
		}
	}
}

func formatStateSummary(v genuikit.StateValue) string {
	switch v.Kind {
	case genuikit.ValueNull:
		return "null"
	case genuikit.ValueBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case genuikit.ValueNumber:
		return widgets.FormatCleanNumber(v.Number)
	case genuikit.ValueText:
		return v.Text
	case genuikit.ValueList:
		return fmt.Sprintf("[%d items]", len(v.List))
	case genuikit.ValueRecord:
		return fmt.Sprintf("{%d keys}", len(v.Record))
	default:
		return "null"
	}
}
