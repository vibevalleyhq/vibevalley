package workspace

import (
	"bytes"
	"encoding/json"
	"math"
)

// TabID uniquely identifies a tab within a Layout.
type TabID uint64

const (
	DefaultSplitRatio float32 = 0.52
	MinSplitRatio     float32 = 0.25
	MaxSplitRatio     float32 = 0.75
)

// DiffSpecType enumerates the serialized tag values of DiffSpec.
type DiffSpecType string

const (
	DiffUnstaged    DiffSpecType = "unstaged"
	DiffStaged      DiffSpecType = "staged"
	DiffUncommitted DiffSpecType = "uncommitted"
	DiffCommit      DiffSpecType = "commit"
	DiffRange       DiffSpecType = "range"
)

// DiffSpec specifies what Git diff a Diff companion pane displays.
type DiffSpec struct {
	Type DiffSpecType `json:"type"`
	ID   string       `json:"id,omitempty"`
	From string       `json:"from,omitempty"`
	To   string       `json:"to,omitempty"`
}

// TerminalLink binds a terminal tab to an issue/worktree origin label.
type TerminalLink struct {
	Directory string `json:"directory"`
	Title     string `json:"title"`
}

// PaneKindType is the serde `kind` discriminator for PaneKind.
type PaneKindType string

const (
	PaneTerminal   PaneKindType = "terminal"
	PaneChat       PaneKindType = "chat"
	PaneTrajectory PaneKindType = "trajectory"
	PaneFiles      PaneKindType = "files"
	PaneFile       PaneKindType = "file"
	PaneDiff       PaneKindType = "diff"
	PaneHosted     PaneKindType = "hosted"
	PaneDiorama    PaneKindType = "diorama"
)

// PaneKind describes the content of a workspace tab (tagged JSON wire parity with Rust).
type PaneKind struct {
	Kind PaneKindType `json:"kind"`

	// Terminal fields
	TerminalID string            `json:"terminal_id,omitempty"`
	Link       *TerminalLink     `json:"link,omitempty"`
	Hooks      *TabHookOverrides `json:"hooks,omitempty"`

	// Chat fields
	SessionID string  `json:"session_id,omitempty"`
	Runtime   string  `json:"runtime,omitempty"`
	CWD       string  `json:"cwd,omitempty"`
	Title     *string `json:"title,omitempty"`

	// File / Diff fields
	Path string    `json:"path,omitempty"`
	Spec *DiffSpec `json:"spec,omitempty"`
	Repo string    `json:"repo,omitempty"`

	// Hosted / Diorama fields
	Module string          `json:"module,omitempty"`
	Scene  string          `json:"scene,omitempty"`
	Props  json.RawMessage `json:"props,omitempty"`
}

// NewTerminalPane constructs a Terminal PaneKind.
func NewTerminalPane(terminalID string) PaneKind {
	return PaneKind{Kind: PaneTerminal, TerminalID: terminalID}
}

// NewChatPane constructs a Chat PaneKind.
func NewChatPane(sessionID, runtimeName, cwd string, title *string) PaneKind {
	return PaneKind{
		Kind:      PaneChat,
		SessionID: sessionID,
		Runtime:   runtimeName,
		CWD:       cwd,
		Title:     title,
	}
}

// NewFilePane constructs a File viewer PaneKind.
func NewFilePane(path string) PaneKind {
	return PaneKind{Kind: PaneFile, Path: path}
}

// NewDiffPane constructs a Diff companion PaneKind.
func NewDiffPane(spec DiffSpec, path, repo string) PaneKind {
	cp := spec
	return PaneKind{Kind: PaneDiff, Spec: &cp, Path: path, Repo: repo}
}

// Equal compares two PaneKind values structurally.
func (p PaneKind) Equal(other PaneKind) bool {
	if p.Kind != other.Kind ||
		p.TerminalID != other.TerminalID ||
		p.SessionID != other.SessionID ||
		p.Runtime != other.Runtime ||
		p.CWD != other.CWD ||
		p.Path != other.Path ||
		p.Repo != other.Repo ||
		p.Module != other.Module ||
		p.Scene != other.Scene {
		return false
	}
	if !optStrEq(p.Title, other.Title) {
		return false
	}
	if (p.Link == nil) != (other.Link == nil) || (p.Link != nil && *p.Link != *other.Link) {
		return false
	}
	if (p.Spec == nil) != (other.Spec == nil) || (p.Spec != nil && *p.Spec != *other.Spec) {
		return false
	}
	var lh, rh TabHookOverrides
	if p.Hooks != nil {
		lh = *p.Hooks
	}
	if other.Hooks != nil {
		rh = *other.Hooks
	}
	if !lh.Equal(rh) {
		return false
	}
	return bytes.Equal(p.Props, other.Props)
}

func optStrEq(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

// Tab pairs a TabID with a flattened PaneKind (matching Rust #[serde(flatten)]).
type Tab struct {
	ID   TabID
	Kind PaneKind
}

type tabWire struct {
	ID         TabID             `json:"id"`
	Kind       PaneKindType      `json:"kind"`
	TerminalID string            `json:"terminal_id,omitempty"`
	Link       *TerminalLink     `json:"link,omitempty"`
	Hooks      *TabHookOverrides `json:"hooks,omitempty"`
	SessionID  string            `json:"session_id,omitempty"`
	Runtime    string            `json:"runtime,omitempty"`
	CWD        string            `json:"cwd,omitempty"`
	Title      *string           `json:"title,omitempty"`
	Path       string            `json:"path,omitempty"`
	Spec       *DiffSpec         `json:"spec,omitempty"`
	Repo       string            `json:"repo,omitempty"`
	Module     string            `json:"module,omitempty"`
	Scene      string            `json:"scene,omitempty"`
	Props      json.RawMessage   `json:"props,omitempty"`
}

func (t Tab) MarshalJSON() ([]byte, error) {
	var hooks *TabHookOverrides
	if t.Kind.Hooks != nil && !t.Kind.Hooks.IsEmpty() {
		cp := *t.Kind.Hooks
		hooks = &cp
	}
	w := tabWire{
		ID:         t.ID,
		Kind:       t.Kind.Kind,
		TerminalID: t.Kind.TerminalID,
		Link:       t.Kind.Link,
		Hooks:      hooks,
		SessionID:  t.Kind.SessionID,
		Runtime:    t.Kind.Runtime,
		CWD:        t.Kind.CWD,
		Title:      t.Kind.Title,
		Path:       t.Kind.Path,
		Spec:       t.Kind.Spec,
		Repo:       t.Kind.Repo,
		Module:     t.Kind.Module,
		Scene:      t.Kind.Scene,
		Props:      t.Kind.Props,
	}
	return json.Marshal(w)
}

func (t *Tab) UnmarshalJSON(data []byte) error {
	var w tabWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	var hooks *TabHookOverrides
	if w.Hooks != nil && !w.Hooks.IsEmpty() {
		hooks = w.Hooks
	}
	t.ID = w.ID
	t.Kind = PaneKind{
		Kind:       w.Kind,
		TerminalID: w.TerminalID,
		Link:       w.Link,
		Hooks:      hooks,
		SessionID:  w.SessionID,
		Runtime:    w.Runtime,
		CWD:        w.CWD,
		Title:      w.Title,
		Path:       w.Path,
		Spec:       w.Spec,
		Repo:       w.Repo,
		Module:     w.Module,
		Scene:      w.Scene,
		Props:      w.Props,
	}
	return nil
}

// PaneFocus identifies which half of the active session's 2-pane layout has focus.
type PaneFocus string

const (
	FocusChat      PaneFocus = "chat"
	FocusCompanion PaneFocus = "companion"
)

// SessionWorkspace is one session's isolated 2-pane workspace: left Chat + right companion tabs.
type SessionWorkspace struct {
	Chat            Tab     `json:"chat"`
	Companions      []Tab   `json:"companions"`
	ActiveCompanion int     `json:"active_companion"`
	CompanionOpen   bool    `json:"companion_open"`
	SplitRatio      float32 `json:"split_ratio"`
}

func (s *SessionWorkspace) ActiveCompanionTab() *Tab {
	if s.ActiveCompanion < 0 || s.ActiveCompanion >= len(s.Companions) {
		return nil
	}
	return &s.Companions[s.ActiveCompanion]
}

func (s *SessionWorkspace) IsCompanionVisible() bool {
	return s.CompanionOpen && len(s.Companions) > 0
}

func (s *SessionWorkspace) SessionID() string {
	if s.Chat.Kind.Kind == PaneChat {
		return s.Chat.Kind.SessionID
	}
	return ""
}

func (s *SessionWorkspace) CWD() string {
	if s.Chat.Kind.Kind == PaneChat {
		return s.Chat.Kind.CWD
	}
	return ""
}

// TabLocation locates a Tab inside a Layout.
type TabLocation struct {
	IsCompanion    bool
	SessionIndex   int
	CompanionIndex int
}

// Layout is the serializable session-first 2-pane workspace layout for one project.
type Layout struct {
	Sessions      []SessionWorkspace `json:"sessions"`
	ActiveSession int                `json:"active_session"`
	Focus         PaneFocus          `json:"focus"`
	NextID        uint64             `json:"next_id"`
}

// NewLayout creates an empty Layout initialized with next_id=1.
func NewLayout() Layout {
	return Layout{
		Sessions:      []SessionWorkspace{},
		ActiveSession: 0,
		Focus:         FocusChat,
		NextID:        1,
	}
}

// LayoutFromJSON decodes stored JSON and repairs indices/ratios.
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

// ToJSON serializes l to compact JSON matching Rust's Layout wire format.
func (l *Layout) ToJSON() json.RawMessage {
	raw, err := json.Marshal(l)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return raw
}

func (l *Layout) freshID() TabID {
	if l.NextID == 0 {
		l.NextID = 1
	}
	id := TabID(l.NextID)
	l.NextID++
	return id
}

func (l *Layout) ActiveSessionPtr() *SessionWorkspace {
	if l.ActiveSession < 0 || l.ActiveSession >= len(l.Sessions) {
		return nil
	}
	return &l.Sessions[l.ActiveSession]
}

// Tabs returns all tabs across every session (each session's chat followed by its companions).
func (l *Layout) Tabs() []Tab {
	var out []Tab
	for _, s := range l.Sessions {
		out = append(out, s.Chat)
		out = append(out, s.Companions...)
	}
	return out
}

// VisibleTabs returns the currently visible tabs (active chat + active companion if open).
func (l *Layout) VisibleTabs() []*Tab {
	s := l.ActiveSessionPtr()
	if s == nil {
		return nil
	}
	out := []*Tab{&s.Chat}
	if s.IsCompanionVisible() {
		if comp := s.ActiveCompanionTab(); comp != nil {
			out = append(out, comp)
		}
	}
	return out
}

// ActiveTab returns the currently focused tab on screen.
func (l *Layout) ActiveTab() *Tab {
	s := l.ActiveSessionPtr()
	if s == nil {
		return nil
	}
	if l.Focus == FocusCompanion && s.IsCompanionVisible() {
		if comp := s.ActiveCompanionTab(); comp != nil {
			return comp
		}
	}
	return &s.Chat
}

// Locate finds tab inside l.
func (l *Layout) Locate(tab TabID) (TabLocation, bool) {
	for si := range l.Sessions {
		if l.Sessions[si].Chat.ID == tab {
			return TabLocation{IsCompanion: false, SessionIndex: si}, true
		}
		for ci := range l.Sessions[si].Companions {
			if l.Sessions[si].Companions[ci].ID == tab {
				return TabLocation{IsCompanion: true, SessionIndex: si, CompanionIndex: ci}, true
			}
		}
	}
	return TabLocation{}, false
}

// TabPtr returns a mutable pointer to tab if present.
func (l *Layout) TabPtr(tab TabID) *Tab {
	loc, ok := l.Locate(tab)
	if !ok {
		return nil
	}
	if !loc.IsCompanion {
		return &l.Sessions[loc.SessionIndex].Chat
	}
	return &l.Sessions[loc.SessionIndex].Companions[loc.CompanionIndex]
}

// FindChatBySessionID returns the chat TabID for targetSID if open.
func (l *Layout) FindChatBySessionID(targetSID string) (TabID, bool) {
	if targetSID == "" {
		return 0, false
	}
	for _, s := range l.Sessions {
		if s.Chat.Kind.Kind == PaneChat && s.Chat.Kind.SessionID == targetSID {
			return s.Chat.ID, true
		}
	}
	return 0, false
}

// OpenChatSession activates an existing chat session matching sessionID (when non-empty),
// or creates a new SessionWorkspace with a fresh Chat pane.
func (l *Layout) OpenChatSession(sessionID, runtimeName, cwd string, title *string) TabID {
	if existing, ok := l.FindChatBySessionID(sessionID); ok {
		l.Activate(existing)
		return existing
	}
	id := l.freshID()
	l.Sessions = append(l.Sessions, SessionWorkspace{
		Chat:            Tab{ID: id, Kind: NewChatPane(sessionID, runtimeName, cwd, title)},
		Companions:      []Tab{},
		ActiveCompanion: 0,
		CompanionOpen:   false,
		SplitRatio:      DefaultSplitRatio,
	})
	l.ActiveSession = len(l.Sessions) - 1
	l.Focus = FocusChat
	return id
}

// EnsureSession ensures at least one SessionWorkspace exists and returns its chat TabID.
func (l *Layout) EnsureSession(defaultCWD string) TabID {
	if s := l.ActiveSessionPtr(); s != nil {
		return s.Chat.ID
	}
	return l.OpenChatSession("", "antigravity", defaultCWD, nil)
}

// Activate focuses tab, switching to its owning session and opening the companion pane if needed.
func (l *Layout) Activate(tab TabID) bool {
	loc, ok := l.Locate(tab)
	if !ok {
		return false
	}
	l.ActiveSession = loc.SessionIndex
	if !loc.IsCompanion {
		l.Focus = FocusChat
		return true
	}
	s := &l.Sessions[loc.SessionIndex]
	s.ActiveCompanion = loc.CompanionIndex
	s.CompanionOpen = true
	l.Focus = FocusCompanion
	return true
}

// OpenCompanion opens kind in the active session's right-hand companion pane.
// Non-terminal kinds deduplicate; PaneTerminal always opens a new independent tab.
func (l *Layout) OpenCompanion(kind PaneKind) (TabID, bool) {
	s := l.ActiveSessionPtr()
	if s == nil {
		return 0, false
	}
	if kind.Kind != PaneTerminal {
		for idx, existing := range s.Companions {
			if existing.Kind.Equal(kind) {
				s.ActiveCompanion = idx
				s.CompanionOpen = true
				l.Focus = FocusCompanion
				return existing.ID, true
			}
		}
	}
	id := l.freshID()
	s = l.ActiveSessionPtr()
	s.Companions = append(s.Companions, Tab{ID: id, Kind: kind})
	s.ActiveCompanion = len(s.Companions) - 1
	s.CompanionOpen = true
	l.Focus = FocusCompanion
	return id, true
}

// ToggleCompanion toggles a header companion tab (Trajectory, Files, or project Diff).
// Returns (0, false) if it collapsed the pane.
func (l *Layout) ToggleCompanion(kind PaneKind) (TabID, bool) {
	s := l.ActiveSessionPtr()
	if s == nil {
		return 0, false
	}
	if s.IsCompanionVisible() {
		if active := s.ActiveCompanionTab(); active != nil && companionHeaderMatches(active.Kind, kind) {
			l.CollapseCompanion()
			return 0, false
		}
	}
	for idx, existing := range s.Companions {
		if companionHeaderMatches(existing.Kind, kind) {
			s.ActiveCompanion = idx
			s.CompanionOpen = true
			l.Focus = FocusCompanion
			return existing.ID, true
		}
	}
	return l.OpenCompanion(kind)
}

// CollapseCompanion hides the active session's right companion pane without closing tabs.
func (l *Layout) CollapseCompanion() {
	if s := l.ActiveSessionPtr(); s != nil {
		s.CompanionOpen = false
	}
	l.Focus = FocusChat
}

// SetSplitRatio sets the clamped left chat fraction of the active session.
func (l *Layout) SetSplitRatio(ratio float32) bool {
	s := l.ActiveSessionPtr()
	if s == nil || math.IsNaN(float64(ratio)) || math.IsInf(float64(ratio), 0) {
		return false
	}
	if ratio < MinSplitRatio {
		ratio = MinSplitRatio
	}
	if ratio > MaxSplitRatio {
		ratio = MaxSplitRatio
	}
	s.SplitRatio = ratio
	return true
}

// ToggleFocus switches focus between Chat and Companion when Companion is visible.
func (l *Layout) ToggleFocus() {
	if s := l.ActiveSessionPtr(); s != nil && s.IsCompanionVisible() {
		if l.Focus == FocusChat {
			l.Focus = FocusCompanion
		} else {
			l.Focus = FocusChat
		}
	} else {
		l.Focus = FocusChat
	}
}

// CompanionCycle cycles the active companion tab by step (wrapping around).
func (l *Layout) CompanionCycle(step int) {
	s := l.ActiveSessionPtr()
	if s == nil || !s.IsCompanionVisible() || len(s.Companions) == 0 {
		return
	}
	n := len(s.Companions)
	next := ((s.ActiveCompanion + step) % n + n) % n
	s.ActiveCompanion = next
	l.Focus = FocusCompanion
}

// MoveCompanionTab reorders a companion tab within its owning session.
func (l *Layout) MoveCompanionTab(tab TabID, toIndex int) bool {
	loc, ok := l.Locate(tab)
	if !ok || !loc.IsCompanion {
		return false
	}
	s := &l.Sessions[loc.SessionIndex]
	moved := s.Companions[loc.CompanionIndex]
	s.Companions = append(s.Companions[:loc.CompanionIndex], s.Companions[loc.CompanionIndex+1:]...)
	if toIndex < 0 {
		toIndex = 0
	}
	if toIndex > len(s.Companions) {
		toIndex = len(s.Companions)
	}
	s.Companions = append(s.Companions[:toIndex], append([]Tab{moved}, s.Companions[toIndex:]...)...)
	s.ActiveCompanion = toIndex
	l.ActiveSession = loc.SessionIndex
	s.CompanionOpen = true
	l.Focus = FocusCompanion
	return true
}

// CloseTab removes tab (or the entire session if tab is a Chat tab) and returns all removed tabs.
func (l *Layout) CloseTab(tab TabID) []Tab {
	loc, ok := l.Locate(tab)
	if !ok {
		return nil
	}
	if loc.IsCompanion {
		s := &l.Sessions[loc.SessionIndex]
		removed := s.Companions[loc.CompanionIndex]
		s.Companions = append(s.Companions[:loc.CompanionIndex], s.Companions[loc.CompanionIndex+1:]...)
		if s.ActiveCompanion > loc.CompanionIndex || s.ActiveCompanion >= len(s.Companions) {
			if s.ActiveCompanion > 0 {
				s.ActiveCompanion--
			}
		}
		if len(s.Companions) == 0 {
			s.CompanionOpen = false
			if l.ActiveSession == loc.SessionIndex {
				l.Focus = FocusChat
			}
		}
		return []Tab{removed}
	}

	removed := l.Sessions[loc.SessionIndex]
	l.Sessions = append(l.Sessions[:loc.SessionIndex], l.Sessions[loc.SessionIndex+1:]...)
	if l.ActiveSession > loc.SessionIndex || l.ActiveSession >= len(l.Sessions) {
		if l.ActiveSession > 0 {
			l.ActiveSession--
		}
	}
	l.Focus = FocusChat
	out := make([]Tab, 0, 1+len(removed.Companions))
	out = append(out, removed.Chat)
	out = append(out, removed.Companions...)
	return out
}

// TerminalIDs returns all terminal IDs referenced across all sessions.
func (l *Layout) TerminalIDs() []string {
	var ids []string
	for _, t := range l.Tabs() {
		if t.Kind.Kind == PaneTerminal && t.Kind.TerminalID != "" {
			ids = append(ids, t.Kind.TerminalID)
		}
	}
	return ids
}

// TerminalHookOverrides returns the hook overrides for terminalID if present.
func (l *Layout) TerminalHookOverrides(terminalID string) (TabHookOverrides, bool) {
	for _, t := range l.Tabs() {
		if t.Kind.Kind == PaneTerminal && t.Kind.TerminalID == terminalID {
			if t.Kind.Hooks == nil {
				return TabHookOverrides{}, true
			}
			return *t.Kind.Hooks, true
		}
	}
	return TabHookOverrides{}, false
}

// SetTerminalHookOverrides updates per-tab hook overrides for terminalID, returning true if changed.
func (l *Layout) SetTerminalHookOverrides(terminalID string, overrides TabHookOverrides) bool {
	for si := range l.Sessions {
		for ci := range l.Sessions[si].Companions {
			tab := &l.Sessions[si].Companions[ci]
			if tab.Kind.Kind == PaneTerminal && tab.Kind.TerminalID == terminalID {
				var cur TabHookOverrides
				if tab.Kind.Hooks != nil {
					cur = *tab.Kind.Hooks
				}
				if cur.Equal(overrides) {
					return false
				}
				if overrides.IsEmpty() {
					tab.Kind.Hooks = nil
				} else {
					cp := overrides
					tab.Kind.Hooks = &cp
				}
				return true
			}
		}
	}
	return false
}

func (l *Layout) normalize() {
	var maxID uint64
	for si := range l.Sessions {
		s := &l.Sessions[si]
		if uint64(s.Chat.ID) > maxID {
			maxID = uint64(s.Chat.ID)
		}
		if s.Companions == nil {
			s.Companions = []Tab{}
		}
		for _, t := range s.Companions {
			if uint64(t.ID) > maxID {
				maxID = uint64(t.ID)
			}
		}
		if len(s.Companions) == 0 {
			s.ActiveCompanion = 0
			s.CompanionOpen = false
		} else if s.ActiveCompanion < 0 {
			s.ActiveCompanion = 0
		} else if s.ActiveCompanion >= len(s.Companions) {
			s.ActiveCompanion = len(s.Companions) - 1
		}
		if math.IsNaN(float64(s.SplitRatio)) || math.IsInf(float64(s.SplitRatio), 0) || s.SplitRatio <= 0 {
			s.SplitRatio = DefaultSplitRatio
		} else if s.SplitRatio < MinSplitRatio {
			s.SplitRatio = MinSplitRatio
		} else if s.SplitRatio > MaxSplitRatio {
			s.SplitRatio = MaxSplitRatio
		}
	}
	if l.Focus != FocusChat && l.Focus != FocusCompanion {
		l.Focus = FocusChat
	}
	if len(l.Sessions) == 0 {
		l.ActiveSession = 0
		l.Focus = FocusChat
	} else {
		if l.ActiveSession < 0 {
			l.ActiveSession = 0
		}
		if l.ActiveSession >= len(l.Sessions) {
			l.ActiveSession = len(l.Sessions) - 1
		}
		if l.Focus == FocusCompanion && !l.Sessions[l.ActiveSession].IsCompanionVisible() {
			l.Focus = FocusChat
		}
	}
	if l.NextID < maxID+1 {
		l.NextID = maxID + 1
	}
}

func companionHeaderMatches(existing, target PaneKind) bool {
	if existing.Kind == PaneTrajectory && target.Kind == PaneTrajectory {
		return true
	}
	if existing.Kind == PaneFiles && target.Kind == PaneFiles {
		return true
	}
	if existing.Kind == PaneDiff && target.Kind == PaneDiff && existing.Path == "" && target.Path == "" {
		return true
	}
	return existing.Equal(target)
}
