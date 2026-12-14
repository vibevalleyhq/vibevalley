// Package workspace implements UI-independent workbench state:
//   - Session-centric project Layout (ordered sessions keyed by VibeValley SessionID or DraftKey)
//   - Persistent SQLite state.db Store (projects, layouts, terminals, settings) via internal/store/client
package workspace

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"

	"vibevalley.dev/vibevalley/pkg/core"
)

const (
	DefaultSplitRatio float32 = 0.52
	MinSplitRatio     float32 = 0.25
	MaxSplitRatio     float32 = 0.75
)

// SessionWorkspace represents one session's workspace entry inside a project Layout.
// Materialized sessions are identified by VibeValley's internal SessionID ("sess_...");
// optimistic unmaterialized draft slots carry an empty ID and a unique DraftKey ("draft_...")
// until session.openWorkspace binds their permanent SessionID.
type SessionWorkspace struct {
	ID         string  `json:"session_id,omitempty"`
	DraftKey   string  `json:"draft_key,omitempty"`
	Runtime    string  `json:"runtime,omitempty"`
	Dir        string  `json:"cwd,omitempty"`
	Title      *string `json:"title,omitempty"`
	SplitRatio float32 `json:"split_ratio,omitempty"`
}

// SessionID returns VibeValley's persisted session ID (or "" for an unmaterialized draft slot).
func (s *SessionWorkspace) SessionID() string {
	if s == nil {
		return ""
	}
	return s.ID
}

// CWD returns the session's working directory.
func (s *SessionWorkspace) CWD() string {
	if s == nil {
		return ""
	}
	return s.Dir
}

// Key returns the unique, collision-free identity of this session entry:
// SessionID when materialized, or DraftKey for an unmaterialized optimistic draft slot.
func (s *SessionWorkspace) Key() string {
	if s == nil {
		return ""
	}
	if s.ID != "" {
		return s.ID
	}
	return s.DraftKey
}

func cloneTitle(t *string) *string {
	if t == nil {
		return nil
	}
	cp := *t
	return &cp
}

func clampSplitRatio(r float32) float32 {
	if math.IsNaN(float64(r)) || math.IsInf(float64(r), 0) || r <= 0 {
		return DefaultSplitRatio
	}
	if r < MinSplitRatio {
		return MinSplitRatio
	}
	if r > MaxSplitRatio {
		return MaxSplitRatio
	}
	return r
}

// Layout is the serializable session-dimensioned workspace layout for one project.
type Layout struct {
	Sessions      []SessionWorkspace `json:"sessions"`
	ActiveSession int                `json:"active_session"`
}

// NewLayout creates an empty Layout.
func NewLayout() Layout {
	return Layout{
		Sessions:      []SessionWorkspace{},
		ActiveSession: 0,
	}
}

// LayoutFromJSON decodes stored JSON and repairs indices, duplicate session IDs, and ratios.
func LayoutFromJSON(raw json.RawMessage) (Layout, bool) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return Layout{}, false
	}
	var l Layout
	if err := json.Unmarshal(raw, &l); err != nil {
		return Layout{}, false
	}
	l.normalize()
	return l, true
}

// Clone returns a deep copy of l so cached saved layouts never alias live session slices.
func (l Layout) Clone() Layout {
	out := Layout{
		Sessions:      make([]SessionWorkspace, len(l.Sessions)),
		ActiveSession: l.ActiveSession,
	}
	for i, s := range l.Sessions {
		s.Title = cloneTitle(s.Title)
		out.Sessions[i] = s
	}
	out.normalize()
	return out
}

// ToJSON serializes l to compact JSON.
func (l *Layout) ToJSON() json.RawMessage {
	raw, err := json.Marshal(l)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return raw
}

// ActiveSessionPtr returns a mutable pointer to the active SessionWorkspace, or nil when empty.
func (l *Layout) ActiveSessionPtr() *SessionWorkspace {
	if l.ActiveSession < 0 || l.ActiveSession >= len(l.Sessions) {
		return nil
	}
	return &l.Sessions[l.ActiveSession]
}

// ActiveSessionKey returns the Key() of the currently active session, or "".
func (l *Layout) ActiveSessionKey() string {
	if s := l.ActiveSessionPtr(); s != nil {
		return s.Key()
	}
	return ""
}

// FindSessionIndex locates a session by materialized SessionID or draft DraftKey.
func (l *Layout) FindSessionIndex(key string) (int, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return -1, false
	}
	for i := range l.Sessions {
		if l.Sessions[i].ID == key {
			return i, true
		}
	}
	for i := range l.Sessions {
		if l.Sessions[i].ID == "" && l.Sessions[i].DraftKey == key {
			return i, true
		}
	}
	return -1, false
}

// FindChatBySessionID reports whether targetSID is present as a materialized session.
func (l *Layout) FindChatBySessionID(targetSID string) (string, bool) {
	targetSID = strings.TrimSpace(targetSID)
	if targetSID == "" {
		return "", false
	}
	for i := range l.Sessions {
		if l.Sessions[i].ID == targetSID {
			return targetSID, true
		}
	}
	return "", false
}

// SessionPtr returns a mutable pointer to the session matching key (SessionID or DraftKey).
func (l *Layout) SessionPtr(key string) *SessionWorkspace {
	if idx, ok := l.FindSessionIndex(key); ok {
		return &l.Sessions[idx]
	}
	return nil
}

// OpenChatSession activates an existing chat session matching sessionID (when non-empty),
// or appends a new SessionWorkspace and returns its Key() (sessionID or fresh draft_... key).
func (l *Layout) OpenChatSession(sessionID, runtimeName, cwd string, title *string) string {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID != "" {
		if idx, ok := l.FindSessionIndex(sessionID); ok {
			if title != nil && *title != "" {
				l.Sessions[idx].Title = cloneTitle(title)
			}
			if runtimeName != "" {
				l.Sessions[idx].Runtime = runtimeName
			}
			if cwd != "" {
				l.Sessions[idx].Dir = cwd
			}
			l.ActiveSession = idx
			return sessionID
		}
	}
	draftKey := ""
	if sessionID == "" {
		draftKey = core.PrefixedID("draft")
	}
	sw := SessionWorkspace{
		ID:         sessionID,
		DraftKey:   draftKey,
		Runtime:    runtimeName,
		Dir:        cwd,
		Title:      cloneTitle(title),
		SplitRatio: DefaultSplitRatio,
	}
	l.Sessions = append(l.Sessions, sw)
	l.ActiveSession = len(l.Sessions) - 1
	return sw.Key()
}

// BindDraftSession upgrades an unmaterialized draft slot (matching draftKey, or the active empty
// draft when draftKey is empty) in-place to its permanent server-issued sessionID.
// If sessionID already exists in l.Sessions, the redundant draft slot is dropped and the
// existing session is activated.
func (l *Layout) BindDraftSession(draftKey, sessionID, runtimeName, cwd string, title *string) string {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return ""
	}
	draftIdx := -1
	if draftKey != "" {
		for i := range l.Sessions {
			if l.Sessions[i].ID == "" && l.Sessions[i].DraftKey == draftKey {
				draftIdx = i
				break
			}
		}
	}
	if draftIdx < 0 {
		if active := l.ActiveSessionPtr(); active != nil && active.ID == "" {
			draftIdx = l.ActiveSession
		}
	}
	if existingIdx, exists := l.FindSessionIndex(sessionID); exists {
		if draftIdx >= 0 && draftIdx != existingIdx {
			l.Sessions = append(l.Sessions[:draftIdx], l.Sessions[draftIdx+1:]...)
			if existingIdx > draftIdx {
				existingIdx--
			}
		}
		if title != nil && *title != "" {
			l.Sessions[existingIdx].Title = cloneTitle(title)
		}
		if runtimeName != "" {
			l.Sessions[existingIdx].Runtime = runtimeName
		}
		if cwd != "" {
			l.Sessions[existingIdx].Dir = cwd
		}
		l.ActiveSession = existingIdx
		return sessionID
	}
	if draftIdx >= 0 {
		l.Sessions[draftIdx].ID = sessionID
		l.Sessions[draftIdx].DraftKey = ""
		if runtimeName != "" {
			l.Sessions[draftIdx].Runtime = runtimeName
		}
		if cwd != "" {
			l.Sessions[draftIdx].Dir = cwd
		}
		if title != nil && *title != "" {
			l.Sessions[draftIdx].Title = cloneTitle(title)
		}
		l.ActiveSession = draftIdx
		return sessionID
	}
	return l.OpenChatSession(sessionID, runtimeName, cwd, title)
}

// EnsureSession ensures at least one SessionWorkspace exists and returns its Key().
func (l *Layout) EnsureSession(defaultCWD string) string {
	if s := l.ActiveSessionPtr(); s != nil {
		if s.ID == "" && s.DraftKey == "" {
			s.DraftKey = core.PrefixedID("draft")
		}
		return s.Key()
	}
	return l.OpenChatSession("", "antigravity", defaultCWD, nil)
}

// Activate focuses the session matching key (SessionID or DraftKey).
func (l *Layout) Activate(key string) bool {
	idx, ok := l.FindSessionIndex(key)
	if !ok {
		return false
	}
	l.ActiveSession = idx
	return true
}

// CloseSession removes the session matching key (SessionID or DraftKey).
func (l *Layout) CloseSession(key string) (SessionWorkspace, bool) {
	idx, ok := l.FindSessionIndex(key)
	if !ok {
		return SessionWorkspace{}, false
	}
	removed := l.Sessions[idx]
	l.Sessions = append(l.Sessions[:idx], l.Sessions[idx+1:]...)
	if l.ActiveSession > idx || l.ActiveSession >= len(l.Sessions) {
		if l.ActiveSession > 0 {
			l.ActiveSession--
		}
	}
	return removed, true
}

// SetSplitRatio sets the clamped left chat fraction of the active session.
func (l *Layout) SetSplitRatio(ratio float32) bool {
	s := l.ActiveSessionPtr()
	if s == nil || math.IsNaN(float64(ratio)) || math.IsInf(float64(ratio), 0) {
		return false
	}
	s.SplitRatio = clampSplitRatio(ratio)
	return true
}

func (l *Layout) normalize() {
	seenIDs := make(map[string]bool, len(l.Sessions))
	seenDrafts := make(map[string]bool, len(l.Sessions))
	cleaned := make([]SessionWorkspace, 0, len(l.Sessions))
	activeOrig := l.ActiveSession
	mappedActive := -1

	for i := range l.Sessions {
		s := l.Sessions[i]
		s.ID = strings.TrimSpace(s.ID)
		s.DraftKey = strings.TrimSpace(s.DraftKey)
		// Drop blank legacy entries (e.g. retired nested tab-tree objects with zero session fields).
		if s.ID == "" && s.DraftKey == "" && s.Runtime == "" && s.Dir == "" && s.Title == nil {
			continue
		}
		if s.ID != "" {
			if seenIDs[s.ID] {
				continue
			}
			seenIDs[s.ID] = true
			s.DraftKey = ""
		} else {
			if s.DraftKey == "" || seenDrafts[s.DraftKey] {
				s.DraftKey = core.PrefixedID("draft")
			}
			seenDrafts[s.DraftKey] = true
		}
		s.SplitRatio = clampSplitRatio(s.SplitRatio)
		if i == activeOrig {
			mappedActive = len(cleaned)
		}
		cleaned = append(cleaned, s)
	}
	l.Sessions = cleaned
	if len(l.Sessions) == 0 {
		l.ActiveSession = 0
		return
	}
	if mappedActive >= 0 {
		l.ActiveSession = mappedActive
	} else if l.ActiveSession < 0 {
		l.ActiveSession = 0
	} else if l.ActiveSession >= len(l.Sessions) {
		l.ActiveSession = len(l.Sessions) - 1
	}
}
