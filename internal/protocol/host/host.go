package host

import (
	"bytes"
	"encoding/json"
	"fmt"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type HostPanel string

const (
	HostPanelFiles HostPanel = "files"
	HostPanelGit   HostPanel = "git"
)

var AllHostPanels = []HostPanel{HostPanelFiles, HostPanelGit}

func ParseHostPanel(s string) (HostPanel, bool) {
	switch HostPanel(s) {
	case HostPanelFiles, HostPanelGit:
		return HostPanel(s), true
	default:
		return "", false
	}
}

func (p *HostPanel) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostPanel", ParseHostPanel, p)
}

type HostRailRunningState string

const (
	HostRailRunningStateWorking HostRailRunningState = "working"
	HostRailRunningStateReady   HostRailRunningState = "ready"
	HostRailRunningStateIdle    HostRailRunningState = "idle"
)

var AllHostRailRunningStates = []HostRailRunningState{
	HostRailRunningStateWorking,
	HostRailRunningStateReady,
	HostRailRunningStateIdle,
}

func ParseHostRailRunningState(s string) (HostRailRunningState, bool) {
	switch HostRailRunningState(s) {
	case HostRailRunningStateWorking, HostRailRunningStateReady, HostRailRunningStateIdle:
		return HostRailRunningState(s), true
	default:
		return "", false
	}
}

func (s *HostRailRunningState) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostRailRunningState", ParseHostRailRunningState, s)
}

type HostRailWorktree struct {
	Path   string  `json:"path"`
	Branch *string `json:"branch,omitempty"`
	Main   bool    `json:"main"`
}

type HostRailTab struct {
	ID           uint64                `json:"id"`
	Title        string                `json:"title"`
	Active       bool                  `json:"active"`
	Kind         string                `json:"kind"`
	Running      *bool                 `json:"running,omitempty"`
	RunningState *HostRailRunningState `json:"runningState,omitempty"`
	RunningAgent *string               `json:"runningAgent,omitempty"`
	RunningLabel *string               `json:"runningLabel,omitempty"`
	Attention    *bool                 `json:"attention,omitempty"`
	SessionId    *string               `json:"sessionId,omitempty"`
}

type HostRailProject struct {
	ID        int64               `json:"id"`
	Name      string              `json:"name"`
	Path      string              `json:"path"`
	Initials  string              `json:"initials"`
	Active    bool                `json:"active"`
	Attention bool                `json:"attention"`
	Terminals uint32              `json:"terminals"`
	Shortcut  *string             `json:"shortcut,omitempty"`
	Branch    *string             `json:"branch,omitempty"`
	MainRoot  *string             `json:"mainRoot,omitempty"`
	Worktrees *[]HostRailWorktree `json:"worktrees,omitempty"`
	Tabs      *[]HostRailTab      `json:"tabs,omitempty"`
}

type HostRailFrame struct {
	Projects      []HostRailProject `json:"projects"`
	Panel         HostPanel         `json:"panel"`
	InspectorOpen *bool             `json:"inspectorOpen,omitempty"`
}

func (f HostRailFrame) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Projects      []HostRailProject `json:"projects"`
		Panel         HostPanel         `json:"panel"`
		InspectorOpen *bool             `json:"inspectorOpen,omitempty"`
	}{Projects: protocol.NonNilSlice(f.Projects), Panel: f.Panel, InspectorOpen: f.InspectorOpen})
}

type HostTreeItem struct {
	ID       string          `json:"id"`
	Label    string          `json:"label"`
	Tone     string          `json:"tone"`
	Hidden   *bool           `json:"hidden,omitempty"`
	Loading  *bool           `json:"loading,omitempty"`
	Disabled *bool           `json:"disabled,omitempty"`
	Children *[]HostTreeItem `json:"children,omitempty"`
}

type HostFileTreeFrame struct {
	Root     *string        `json:"root,omitempty"`
	Name     *string        `json:"name,omitempty"`
	Items    []HostTreeItem `json:"items"`
	Expanded *[]string      `json:"expanded,omitempty"`
	Selected *string        `json:"selected,omitempty"`
	Loading  *bool          `json:"loading,omitempty"`
}

func (f HostFileTreeFrame) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Root     *string        `json:"root,omitempty"`
		Name     *string        `json:"name,omitempty"`
		Items    []HostTreeItem `json:"items"`
		Expanded *[]string      `json:"expanded,omitempty"`
		Selected *string        `json:"selected,omitempty"`
		Loading  *bool          `json:"loading,omitempty"`
	}{
		Root:     f.Root,
		Name:     f.Name,
		Items:    protocol.NonNilSlice(f.Items),
		Expanded: f.Expanded,
		Selected: f.Selected,
		Loading:  f.Loading,
	})
}

type HostGitFileRow struct {
	Path string `json:"path"`
	Code string `json:"code"`
	Tone string `json:"tone"`
}

type HostGitBranch struct {
	Name     string  `json:"name"`
	Head     bool    `json:"head"`
	Upstream *string `json:"upstream,omitempty"`
}

type HostGitWorktree struct {
	Path           string  `json:"path"`
	Branch         *string `json:"branch,omitempty"`
	Main           bool    `json:"main"`
	Locked         bool    `json:"locked"`
	Current        bool    `json:"current"`
	Changed        uint32  `json:"changed"`
	Conflicts      uint32  `json:"conflicts"`
	Ahead          uint32  `json:"ahead"`
	Behind         uint32  `json:"behind"`
	Summary        *string `json:"summary,omitempty"`
	SessionBadge   *string `json:"sessionBadge,omitempty"`
	SessionRunning bool    `json:"sessionRunning,omitempty"`
}

type HostGitCommit struct {
	ID      string `json:"id"`
	Short   string `json:"short"`
	Summary string `json:"summary"`
	Author  string `json:"author"`
	Time    int64  `json:"time"`
}

type HostGitPanelFrame struct {
	Repo          bool               `json:"repo"`
	Branch        *string            `json:"branch,omitempty"`
	Head          *string            `json:"head,omitempty"`
	Upstream      *string            `json:"upstream,omitempty"`
	Ahead         *uint32            `json:"ahead,omitempty"`
	Behind        *uint32            `json:"behind,omitempty"`
	Staged        *[]HostGitFileRow  `json:"staged,omitempty"`
	Changes       *[]HostGitFileRow  `json:"changes,omitempty"`
	Conflicts     *[]HostGitFileRow  `json:"conflicts,omitempty"`
	Branches      *[]HostGitBranch   `json:"branches,omitempty"`
	Worktrees     *[]HostGitWorktree `json:"worktrees,omitempty"`
	Log           *[]HostGitCommit   `json:"log,omitempty"`
	Added         *uint32            `json:"added,omitempty"`
	Removed       *uint32            `json:"removed,omitempty"`
	LastFetchedAt *int64             `json:"lastFetchedAt,omitempty"`
	Error         *string            `json:"error,omitempty"`
	Busy          bool               `json:"busy"`
}

type HostCodeCommitFilesPayload struct {
	CommitId string `json:"commitId"`
}

type HostCodeSearchFilesPayload struct {
	Query string `json:"query"`
}

type HostPaletteMode string

const (
	HostPaletteModeCommands HostPaletteMode = "commands"
	HostPaletteModeFiles    HostPaletteMode = "files"
	HostPaletteModeSearch   HostPaletteMode = "search"
)

var AllHostPaletteModes = []HostPaletteMode{
	HostPaletteModeCommands,
	HostPaletteModeFiles,
	HostPaletteModeSearch,
}

func ParseHostPaletteMode(s string) (HostPaletteMode, bool) {
	switch HostPaletteMode(s) {
	case HostPaletteModeCommands, HostPaletteModeFiles, HostPaletteModeSearch:
		return HostPaletteMode(s), true
	default:
		return "", false
	}
}

func (m *HostPaletteMode) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostPaletteMode", ParseHostPaletteMode, m)
}

type HostPaletteCommand struct {
	ID       string  `json:"id"`
	Label    string  `json:"label"`
	Detail   *string `json:"detail,omitempty"`
	Group    string  `json:"group"`
	Shortcut *string `json:"shortcut,omitempty"`
}

type HostPaletteFileMatch struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Detail  string   `json:"detail"`
	Indices []uint32 `json:"indices"`
}

func (m HostPaletteFileMatch) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		ID      string   `json:"id"`
		Label   string   `json:"label"`
		Detail  string   `json:"detail"`
		Indices []uint32 `json:"indices"`
	}{ID: m.ID, Label: m.Label, Detail: m.Detail, Indices: protocol.NonNilSlice(m.Indices)})
}

type HostPaletteSearchHit struct {
	ID     string      `json:"id"`
	Label  string      `json:"label"`
	Detail string      `json:"detail"`
	Ranges [][2]uint32 `json:"ranges"`
}

func (h HostPaletteSearchHit) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		ID     string      `json:"id"`
		Label  string      `json:"label"`
		Detail string      `json:"detail"`
		Ranges [][2]uint32 `json:"ranges"`
	}{ID: h.ID, Label: h.Label, Detail: h.Detail, Ranges: protocol.NonNilSlice(h.Ranges)})
}

// HostPaletteItem is an untagged union of HostPaletteCommand | HostPaletteFileMatch | HostPaletteSearchHit.
type HostPaletteItem struct {
	Command   *HostPaletteCommand
	FileMatch *HostPaletteFileMatch
	SearchHit *HostPaletteSearchHit
}

func (item HostPaletteItem) MarshalJSON() ([]byte, error) {
	switch {
	case item.Command != nil:
		return json.Marshal(item.Command)
	case item.FileMatch != nil:
		return json.Marshal(item.FileMatch)
	case item.SearchHit != nil:
		return json.Marshal(item.SearchHit)
	default:
		return nil, fmt.Errorf("HostPaletteItem: no variant set")
	}
}

func (item *HostPaletteItem) UnmarshalJSON(data []byte) error {
	var probe struct {
		Group   *string          `json:"group"`
		Indices *json.RawMessage `json:"indices"`
		Ranges  *json.RawMessage `json:"ranges"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return err
	}
	switch {
	case probe.Group != nil:
		var v HostPaletteCommand
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*item = HostPaletteItem{Command: &v}
		return nil
	case probe.Indices != nil:
		var v HostPaletteFileMatch
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*item = HostPaletteItem{FileMatch: &v}
		return nil
	case probe.Ranges != nil:
		var v HostPaletteSearchHit
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*item = HostPaletteItem{SearchHit: &v}
		return nil
	default:
		return fmt.Errorf("HostPaletteItem: could not match Command, FileMatch, or SearchHit")
	}
}

type HostPaletteFrame struct {
	Mode    HostPaletteMode   `json:"mode"`
	Query   string            `json:"query"`
	Items   []HostPaletteItem `json:"items"`
	Loading bool              `json:"loading"`
	Note    *string           `json:"note,omitempty"`
}

func (f HostPaletteFrame) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Mode    HostPaletteMode   `json:"mode"`
		Query   string            `json:"query"`
		Items   []HostPaletteItem `json:"items"`
		Loading bool              `json:"loading"`
		Note    *string           `json:"note,omitempty"`
	}{Mode: f.Mode, Query: f.Query, Items: protocol.NonNilSlice(f.Items), Loading: f.Loading, Note: f.Note})
}

// ---------------------------------------------------------------------------
// HostAction (internally tagged by "type"; variant fields are snake_case)
// ---------------------------------------------------------------------------

type HostActionType string

const (
	HostActionTypeDismissFarmForm       HostActionType = "dismiss_farm_form"
	HostActionTypeFarmHandset           HostActionType = "farm_handset"
	HostActionTypeFarmCall              HostActionType = "farm_call"
	HostActionTypeSilenceFarmPhone      HostActionType = "silence_farm_phone"
	HostActionTypeGlobalRoute           HostActionType = "global_route"
	HostActionTypeOpenRoute             HostActionType = "open_route"
	HostActionTypeGlobalModal           HostActionType = "global_modal"
	HostActionTypeApplied               HostActionType = "applied"
	HostActionTypeReady                 HostActionType = "ready"
	HostActionTypeCall                  HostActionType = "call"
	HostActionTypeProbe                 HostActionType = "probe"
	HostActionTypeOpenFarm              HostActionType = "openFarm"
	HostActionTypeOpenRepoMap           HostActionType = "openRepoMap"
	HostActionTypeOpenTree              HostActionType = "openTree"
	HostActionTypeOpenTerminal          HostActionType = "open_terminal"
	HostActionTypeActivateProject       HostActionType = "activate_project"
	HostActionTypeActivatePath          HostActionType = "activate_path"
	HostActionTypeActivateTab           HostActionType = "activate_tab"
	HostActionTypeCloseTabAt            HostActionType = "close_tab_at"
	HostActionTypeNewTerminalAt         HostActionType = "new_terminal_at"
	HostActionTypeNewChatAt             HostActionType = "new_chat_at"
	HostActionTypeOpenFileAdjacent      HostActionType = "open_file_adjacent"
	HostActionTypeOpenDiffAdjacent      HostActionType = "open_diff_adjacent"
	HostActionTypeBindChatSession       HostActionType = "bind_chat_session"
	HostActionTypeAddProject            HostActionType = "add_project"
	HostActionTypeCloseProject          HostActionType = "close_project"
	HostActionTypeShowPanel             HostActionType = "show_panel"
	HostActionTypeExpandDir             HostActionType = "expand_dir"
	HostActionTypeCollapseDir           HostActionType = "collapse_dir"
	HostActionTypeOpenFile              HostActionType = "open_file"
	HostActionTypeRevealInTerminal      HostActionType = "reveal_in_terminal"
	HostActionTypeOpenDiff              HostActionType = "open_diff"
	HostActionTypeStage                 HostActionType = "stage"
	HostActionTypeUnstage               HostActionType = "unstage"
	HostActionTypeDiscard               HostActionType = "discard"
	HostActionTypeCommit                HostActionType = "commit"
	HostActionTypeCheckout              HostActionType = "checkout"
	HostActionTypeAddWorktree           HostActionType = "add_worktree"
	HostActionTypeRemoveWorktree        HostActionType = "remove_worktree"
	HostActionTypeOpenCommit            HostActionType = "open_commit"
	HostActionTypeRefreshGit            HostActionType = "refresh_git"
	HostActionTypeFetchGit              HostActionType = "fetch_git"
	HostActionTypePullGit               HostActionType = "pull_git"
	HostActionTypeCodeSelectPath        HostActionType = "code_select_path"
	HostActionTypePaletteQuery          HostActionType = "palette_query"
	HostActionTypePaletteSelect         HostActionType = "palette_select"
	HostActionTypePaletteClose          HostActionType = "palette_close"
	HostActionTypeSearch                HostActionType = "search"
	HostActionTypeOpenHit               HostActionType = "open_hit"
	HostActionTypeToggleDevtools        HostActionType = "toggle_devtools"
	HostActionTypeDetachDevtools        HostActionType = "detach_devtools"
	HostActionTypeCloseDevtools         HostActionType = "close_devtools"
	HostActionTypeDevtoolsInspectorMode HostActionType = "devtools_inspector_mode"
	HostActionTypeDevtoolsHighlight     HostActionType = "devtools_highlight"
	HostActionTypeDevtoolsJumpSource    HostActionType = "devtools_jump_source"
)

type HostActionFarmHandset struct {
	Unfolded   bool `json:"unfolded"`
	Large      bool `json:"large"`
	Game       bool `json:"game"`
	ActiveCall bool `json:"active_call"`
}

type HostActionFarmCall struct {
	ID       string `json:"id"`
	Answered bool   `json:"answered"`
}

type HostActionPath struct {
	Path string `json:"path"`
}

type HostActionGlobalModal struct {
	Active bool `json:"active"`
}

type HostActionApplied struct {
	Topic string `json:"topic"`
	Rev   uint64 `json:"rev"`
}

type HostActionCall struct {
	ID      string          `json:"id"`
	Op      string          `json:"op"`
	Payload json.RawMessage `json:"payload"`
}

type HostActionProbe struct {
	Results json.RawMessage `json:"results"`
}

type HostActionOpenFarm struct {
	Repo string `json:"repo,omitempty"`
}

type HostActionOpenTerminal struct {
	Cwd     string  `json:"cwd"`
	Title   *string `json:"title,omitempty"`
	Command *string `json:"command,omitempty"`
}

type HostActionProjectID struct {
	ID int64 `json:"id"`
}

type HostActionTabAt struct {
	Path  string `json:"path"`
	TabId uint64 `json:"tab_id"`
}

type HostActionNewChatAt struct {
	Path      string  `json:"path"`
	Runtime   *string `json:"runtime,omitempty"`
	SessionId *string `json:"session_id,omitempty"`
}

type HostActionOpenFileAdjacent struct {
	Path string  `json:"path"`
	Line *uint32 `json:"line,omitempty"`
}

type HostActionOpenDiffAdjacent struct {
	Path   *string `json:"path,omitempty"`
	Staged bool    `json:"staged,omitempty"`
}

type HostActionBindChatSession struct {
	TabId     uint64  `json:"tab_id"`
	SessionId string  `json:"session_id"`
	Runtime   *string `json:"runtime,omitempty"`
}

type HostActionShowPanel struct {
	Panel HostPanel `json:"panel"`
}

type HostActionOpenDiff struct {
	Path   *string `json:"path,omitempty"`
	Staged bool    `json:"staged"`
}

type HostActionPaths struct {
	Paths []string `json:"paths"`
}

type HostActionCommit struct {
	Message string `json:"message"`
}

type HostActionBranch struct {
	Branch string `json:"branch"`
}

type HostActionRemoveWorktree struct {
	Path  string `json:"path"`
	Force bool   `json:"force,omitempty"`
}

type HostActionStringID struct {
	ID string `json:"id"`
}

type HostActionQuery struct {
	Query string `json:"query"`
}

type HostActionSearch struct {
	Query         string `json:"query"`
	Regex         bool   `json:"regex,omitempty"`
	CaseSensitive bool   `json:"case_sensitive,omitempty"`
}

type HostActionOpenHit struct {
	Path string `json:"path"`
	Line uint32 `json:"line"`
}

type HostActionDevtoolsInspectorMode struct {
	Enabled bool `json:"enabled"`
}

type HostActionDevtoolsHighlight struct {
	TestId  *string  `json:"test_id,omitempty"`
	X       *float32 `json:"x,omitempty"`
	Y       *float32 `json:"y,omitempty"`
	Width   *float32 `json:"width,omitempty"`
	Height  *float32 `json:"height,omitempty"`
	Label   *string  `json:"label,omitempty"`
	Source  *string  `json:"source,omitempty"`
	Surface *string  `json:"surface,omitempty"`
}

type HostActionDevtoolsJumpSource struct {
	Path string  `json:"path"`
	Line *uint32 `json:"line,omitempty"`
}

// HostAction is an internally tagged union (discriminator "type").
type HostAction struct {
	Type                  HostActionType
	FarmHandset           *HostActionFarmHandset
	FarmCall              *HostActionFarmCall
	GlobalRoute           *HostActionPath
	OpenRoute             *HostActionPath
	GlobalModal           *HostActionGlobalModal
	Applied               *HostActionApplied
	Call                  *HostActionCall
	Probe                 *HostActionProbe
	OpenFarm              *HostActionOpenFarm
	OpenTerminal          *HostActionOpenTerminal
	ActivateProject       *HostActionProjectID
	ActivatePath          *HostActionPath
	ActivateTab           *HostActionTabAt
	CloseTabAt            *HostActionTabAt
	NewTerminalAt         *HostActionPath
	NewChatAt             *HostActionNewChatAt
	OpenFileAdjacent      *HostActionOpenFileAdjacent
	OpenDiffAdjacent      *HostActionOpenDiffAdjacent
	BindChatSession       *HostActionBindChatSession
	CloseProject          *HostActionProjectID
	ShowPanel             *HostActionShowPanel
	ExpandDir             *HostActionPath
	CollapseDir           *HostActionPath
	OpenFile              *HostActionPath
	RevealInTerminal      *HostActionPath
	OpenDiff              *HostActionOpenDiff
	Stage                 *HostActionPaths
	Unstage               *HostActionPaths
	Discard               *HostActionPaths
	Commit                *HostActionCommit
	Checkout              *HostActionBranch
	AddWorktree           *HostActionBranch
	RemoveWorktree        *HostActionRemoveWorktree
	OpenCommit            *HostActionStringID
	CodeSelectPath        *HostActionPath
	PaletteQuery          *HostActionQuery
	PaletteSelect         *HostActionStringID
	Search                *HostActionSearch
	OpenHit               *HostActionOpenHit
	DevtoolsInspectorMode *HostActionDevtoolsInspectorMode
	DevtoolsHighlight     *HostActionDevtoolsHighlight
	DevtoolsJumpSource    *HostActionDevtoolsJumpSource
}

func (a HostAction) MarshalJSON() ([]byte, error) {
	marshalUnit := func(t HostActionType) ([]byte, error) {
		return json.Marshal(struct {
			Type HostActionType `json:"type"`
		}{Type: t})
	}
	marshalPath := func(t HostActionType, p *HostActionPath) ([]byte, error) {
		if p == nil {
			return nil, fmt.Errorf("HostAction(%s): nil payload", t)
		}
		return json.Marshal(struct {
			Type HostActionType `json:"type"`
			Path string         `json:"path"`
		}{Type: t, Path: p.Path})
	}
	marshalPaths := func(t HostActionType, p *HostActionPaths) ([]byte, error) {
		if p == nil {
			return nil, fmt.Errorf("HostAction(%s): nil payload", t)
		}
		return json.Marshal(struct {
			Type  HostActionType `json:"type"`
			Paths []string       `json:"paths"`
		}{Type: t, Paths: protocol.NonNilSlice(p.Paths)})
	}
	marshalTabAt := func(t HostActionType, p *HostActionTabAt) ([]byte, error) {
		if p == nil {
			return nil, fmt.Errorf("HostAction(%s): nil payload", t)
		}
		return json.Marshal(struct {
			Type  HostActionType `json:"type"`
			Path  string         `json:"path"`
			TabId uint64         `json:"tab_id"`
		}{Type: t, Path: p.Path, TabId: p.TabId})
	}
	marshalProjID := func(t HostActionType, p *HostActionProjectID) ([]byte, error) {
		if p == nil {
			return nil, fmt.Errorf("HostAction(%s): nil payload", t)
		}
		return json.Marshal(struct {
			Type HostActionType `json:"type"`
			ID   int64          `json:"id"`
		}{Type: t, ID: p.ID})
	}
	marshalBranch := func(t HostActionType, p *HostActionBranch) ([]byte, error) {
		if p == nil {
			return nil, fmt.Errorf("HostAction(%s): nil payload", t)
		}
		return json.Marshal(struct {
			Type   HostActionType `json:"type"`
			Branch string         `json:"branch"`
		}{Type: t, Branch: p.Branch})
	}
	marshalStrID := func(t HostActionType, p *HostActionStringID) ([]byte, error) {
		if p == nil {
			return nil, fmt.Errorf("HostAction(%s): nil payload", t)
		}
		return json.Marshal(struct {
			Type HostActionType `json:"type"`
			ID   string         `json:"id"`
		}{Type: t, ID: p.ID})
	}

	switch a.Type {
	case HostActionTypeDismissFarmForm,
		HostActionTypeSilenceFarmPhone,
		HostActionTypeReady,
		HostActionTypeOpenRepoMap,
		HostActionTypeOpenTree,
		HostActionTypeAddProject,
		HostActionTypeRefreshGit,
		HostActionTypeFetchGit,
		HostActionTypePullGit,
		HostActionTypePaletteClose,
		HostActionTypeToggleDevtools,
		HostActionTypeDetachDevtools,
		HostActionTypeCloseDevtools:
		return marshalUnit(a.Type)
	case HostActionTypeFarmHandset:
		if a.FarmHandset == nil {
			return nil, fmt.Errorf("HostAction(farm_handset): nil payload")
		}
		return json.Marshal(struct {
			Type       HostActionType `json:"type"`
			Unfolded   bool           `json:"unfolded"`
			Large      bool           `json:"large"`
			Game       bool           `json:"game"`
			ActiveCall bool           `json:"active_call"`
		}{Type: a.Type, Unfolded: a.FarmHandset.Unfolded, Large: a.FarmHandset.Large, Game: a.FarmHandset.Game, ActiveCall: a.FarmHandset.ActiveCall})
	case HostActionTypeFarmCall:
		if a.FarmCall == nil {
			return nil, fmt.Errorf("HostAction(farm_call): nil payload")
		}
		return json.Marshal(struct {
			Type     HostActionType `json:"type"`
			ID       string         `json:"id"`
			Answered bool           `json:"answered"`
		}{Type: a.Type, ID: a.FarmCall.ID, Answered: a.FarmCall.Answered})
	case HostActionTypeGlobalRoute:
		return marshalPath(a.Type, a.GlobalRoute)
	case HostActionTypeOpenRoute:
		return marshalPath(a.Type, a.OpenRoute)
	case HostActionTypeGlobalModal:
		if a.GlobalModal == nil {
			return nil, fmt.Errorf("HostAction(global_modal): nil payload")
		}
		return json.Marshal(struct {
			Type   HostActionType `json:"type"`
			Active bool           `json:"active"`
		}{Type: a.Type, Active: a.GlobalModal.Active})
	case HostActionTypeApplied:
		if a.Applied == nil {
			return nil, fmt.Errorf("HostAction(applied): nil payload")
		}
		return json.Marshal(struct {
			Type  HostActionType `json:"type"`
			Topic string         `json:"topic"`
			Rev   uint64         `json:"rev"`
		}{Type: a.Type, Topic: a.Applied.Topic, Rev: a.Applied.Rev})
	case HostActionTypeCall:
		if a.Call == nil {
			return nil, fmt.Errorf("HostAction(call): nil payload")
		}
		payload := a.Call.Payload
		if len(bytes.TrimSpace(payload)) == 0 {
			payload = json.RawMessage("null")
		}
		return json.Marshal(struct {
			Type    HostActionType  `json:"type"`
			ID      string          `json:"id"`
			Op      string          `json:"op"`
			Payload json.RawMessage `json:"payload"`
		}{Type: a.Type, ID: a.Call.ID, Op: a.Call.Op, Payload: payload})
	case HostActionTypeProbe:
		if a.Probe == nil {
			return nil, fmt.Errorf("HostAction(probe): nil payload")
		}
		res := a.Probe.Results
		if len(bytes.TrimSpace(res)) == 0 {
			res = json.RawMessage("null")
		}
		return json.Marshal(struct {
			Type    HostActionType  `json:"type"`
			Results json.RawMessage `json:"results"`
		}{Type: a.Type, Results: res})
	case HostActionTypeOpenFarm:
		repo := ""
		if a.OpenFarm != nil {
			repo = a.OpenFarm.Repo
		}
		return json.Marshal(struct {
			Type HostActionType `json:"type"`
			Repo string         `json:"repo,omitempty"`
		}{Type: a.Type, Repo: repo})
	case HostActionTypeOpenTerminal:
		if a.OpenTerminal == nil {
			return nil, fmt.Errorf("HostAction(open_terminal): nil payload")
		}
		return json.Marshal(struct {
			Type    HostActionType `json:"type"`
			Cwd     string         `json:"cwd"`
			Title   *string        `json:"title,omitempty"`
			Command *string        `json:"command,omitempty"`
		}{Type: a.Type, Cwd: a.OpenTerminal.Cwd, Title: a.OpenTerminal.Title, Command: a.OpenTerminal.Command})
	case HostActionTypeActivateProject:
		return marshalProjID(a.Type, a.ActivateProject)
	case HostActionTypeActivatePath:
		return marshalPath(a.Type, a.ActivatePath)
	case HostActionTypeActivateTab:
		return marshalTabAt(a.Type, a.ActivateTab)
	case HostActionTypeCloseTabAt:
		return marshalTabAt(a.Type, a.CloseTabAt)
	case HostActionTypeNewTerminalAt:
		return marshalPath(a.Type, a.NewTerminalAt)
	case HostActionTypeNewChatAt:
		if a.NewChatAt == nil {
			return nil, fmt.Errorf("HostAction(new_chat_at): nil payload")
		}
		return json.Marshal(struct {
			Type      HostActionType `json:"type"`
			Path      string         `json:"path"`
			Runtime   *string        `json:"runtime,omitempty"`
			SessionId *string        `json:"session_id,omitempty"`
		}{Type: a.Type, Path: a.NewChatAt.Path, Runtime: a.NewChatAt.Runtime, SessionId: a.NewChatAt.SessionId})
	case HostActionTypeOpenFileAdjacent:
		if a.OpenFileAdjacent == nil {
			return nil, fmt.Errorf("HostAction(open_file_adjacent): nil payload")
		}
		return json.Marshal(struct {
			Type HostActionType `json:"type"`
			Path string         `json:"path"`
			Line *uint32        `json:"line,omitempty"`
		}{Type: a.Type, Path: a.OpenFileAdjacent.Path, Line: a.OpenFileAdjacent.Line})
	case HostActionTypeOpenDiffAdjacent:
		var path *string
		staged := false
		if a.OpenDiffAdjacent != nil {
			path = a.OpenDiffAdjacent.Path
			staged = a.OpenDiffAdjacent.Staged
		}
		return json.Marshal(struct {
			Type   HostActionType `json:"type"`
			Path   *string        `json:"path,omitempty"`
			Staged bool           `json:"staged,omitempty"`
		}{Type: a.Type, Path: path, Staged: staged})
	case HostActionTypeBindChatSession:
		if a.BindChatSession == nil {
			return nil, fmt.Errorf("HostAction(bind_chat_session): nil payload")
		}
		return json.Marshal(struct {
			Type      HostActionType `json:"type"`
			TabId     uint64         `json:"tab_id"`
			SessionId string         `json:"session_id"`
			Runtime   *string        `json:"runtime,omitempty"`
		}{Type: a.Type, TabId: a.BindChatSession.TabId, SessionId: a.BindChatSession.SessionId, Runtime: a.BindChatSession.Runtime})
	case HostActionTypeCloseProject:
		return marshalProjID(a.Type, a.CloseProject)
	case HostActionTypeShowPanel:
		if a.ShowPanel == nil {
			return nil, fmt.Errorf("HostAction(show_panel): nil payload")
		}
		return json.Marshal(struct {
			Type  HostActionType `json:"type"`
			Panel HostPanel      `json:"panel"`
		}{Type: a.Type, Panel: a.ShowPanel.Panel})
	case HostActionTypeExpandDir:
		return marshalPath(a.Type, a.ExpandDir)
	case HostActionTypeCollapseDir:
		return marshalPath(a.Type, a.CollapseDir)
	case HostActionTypeOpenFile:
		return marshalPath(a.Type, a.OpenFile)
	case HostActionTypeRevealInTerminal:
		return marshalPath(a.Type, a.RevealInTerminal)
	case HostActionTypeOpenDiff:
		if a.OpenDiff == nil {
			return nil, fmt.Errorf("HostAction(open_diff): nil payload")
		}
		return json.Marshal(struct {
			Type   HostActionType `json:"type"`
			Path   *string        `json:"path,omitempty"`
			Staged bool           `json:"staged"`
		}{Type: a.Type, Path: a.OpenDiff.Path, Staged: a.OpenDiff.Staged})
	case HostActionTypeStage:
		return marshalPaths(a.Type, a.Stage)
	case HostActionTypeUnstage:
		return marshalPaths(a.Type, a.Unstage)
	case HostActionTypeDiscard:
		return marshalPaths(a.Type, a.Discard)
	case HostActionTypeCommit:
		if a.Commit == nil {
			return nil, fmt.Errorf("HostAction(commit): nil payload")
		}
		return json.Marshal(struct {
			Type    HostActionType `json:"type"`
			Message string         `json:"message"`
		}{Type: a.Type, Message: a.Commit.Message})
	case HostActionTypeCheckout:
		return marshalBranch(a.Type, a.Checkout)
	case HostActionTypeAddWorktree:
		return marshalBranch(a.Type, a.AddWorktree)
	case HostActionTypeRemoveWorktree:
		if a.RemoveWorktree == nil {
			return nil, fmt.Errorf("HostAction(remove_worktree): nil payload")
		}
		return json.Marshal(struct {
			Type  HostActionType `json:"type"`
			Path  string         `json:"path"`
			Force bool           `json:"force,omitempty"`
		}{Type: a.Type, Path: a.RemoveWorktree.Path, Force: a.RemoveWorktree.Force})
	case HostActionTypeOpenCommit:
		return marshalStrID(a.Type, a.OpenCommit)
	case HostActionTypeCodeSelectPath:
		return marshalPath(a.Type, a.CodeSelectPath)
	case HostActionTypePaletteQuery:
		if a.PaletteQuery == nil {
			return nil, fmt.Errorf("HostAction(palette_query): nil payload")
		}
		return json.Marshal(struct {
			Type  HostActionType `json:"type"`
			Query string         `json:"query"`
		}{Type: a.Type, Query: a.PaletteQuery.Query})
	case HostActionTypePaletteSelect:
		return marshalStrID(a.Type, a.PaletteSelect)
	case HostActionTypeSearch:
		if a.Search == nil {
			return nil, fmt.Errorf("HostAction(search): nil payload")
		}
		return json.Marshal(struct {
			Type          HostActionType `json:"type"`
			Query         string         `json:"query"`
			Regex         bool           `json:"regex,omitempty"`
			CaseSensitive bool           `json:"case_sensitive,omitempty"`
		}{Type: a.Type, Query: a.Search.Query, Regex: a.Search.Regex, CaseSensitive: a.Search.CaseSensitive})
	case HostActionTypeOpenHit:
		if a.OpenHit == nil {
			return nil, fmt.Errorf("HostAction(open_hit): nil payload")
		}
		return json.Marshal(struct {
			Type HostActionType `json:"type"`
			Path string         `json:"path"`
			Line uint32         `json:"line"`
		}{Type: a.Type, Path: a.OpenHit.Path, Line: a.OpenHit.Line})
	case HostActionTypeDevtoolsInspectorMode:
		if a.DevtoolsInspectorMode == nil {
			return nil, fmt.Errorf("HostAction(devtools_inspector_mode): nil payload")
		}
		return json.Marshal(struct {
			Type    HostActionType `json:"type"`
			Enabled bool           `json:"enabled"`
		}{Type: a.Type, Enabled: a.DevtoolsInspectorMode.Enabled})
	case HostActionTypeDevtoolsHighlight:
		h := HostActionDevtoolsHighlight{}
		if a.DevtoolsHighlight != nil {
			h = *a.DevtoolsHighlight
		}
		return json.Marshal(struct {
			Type    HostActionType `json:"type"`
			TestId  *string        `json:"test_id,omitempty"`
			X       *float32       `json:"x,omitempty"`
			Y       *float32       `json:"y,omitempty"`
			Width   *float32       `json:"width,omitempty"`
			Height  *float32       `json:"height,omitempty"`
			Label   *string        `json:"label,omitempty"`
			Source  *string        `json:"source,omitempty"`
			Surface *string        `json:"surface,omitempty"`
		}{Type: a.Type, TestId: h.TestId, X: h.X, Y: h.Y, Width: h.Width, Height: h.Height, Label: h.Label, Source: h.Source, Surface: h.Surface})
	case HostActionTypeDevtoolsJumpSource:
		if a.DevtoolsJumpSource == nil {
			return nil, fmt.Errorf("HostAction(devtools_jump_source): nil payload")
		}
		return json.Marshal(struct {
			Type HostActionType `json:"type"`
			Path string         `json:"path"`
			Line *uint32        `json:"line,omitempty"`
		}{Type: a.Type, Path: a.DevtoolsJumpSource.Path, Line: a.DevtoolsJumpSource.Line})
	default:
		return nil, fmt.Errorf("HostAction: invalid type %q", a.Type)
	}
}

func (a *HostAction) UnmarshalJSON(data []byte) error {
	var tag struct {
		Type HostActionType `json:"type"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Type {
	case HostActionTypeDismissFarmForm,
		HostActionTypeSilenceFarmPhone,
		HostActionTypeReady,
		HostActionTypeOpenRepoMap,
		HostActionTypeOpenTree,
		HostActionTypeAddProject,
		HostActionTypeRefreshGit,
		HostActionTypeFetchGit,
		HostActionTypePullGit,
		HostActionTypePaletteClose,
		HostActionTypeToggleDevtools,
		HostActionTypeDetachDevtools,
		HostActionTypeCloseDevtools:
		*a = HostAction{Type: tag.Type}
		return nil
	case HostActionTypeFarmHandset:
		var v HostActionFarmHandset
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, FarmHandset: &v}
		return nil
	case HostActionTypeFarmCall:
		var v HostActionFarmCall
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, FarmCall: &v}
		return nil
	case HostActionTypeGlobalRoute:
		var v HostActionPath
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, GlobalRoute: &v}
		return nil
	case HostActionTypeOpenRoute:
		var v HostActionPath
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, OpenRoute: &v}
		return nil
	case HostActionTypeGlobalModal:
		var v HostActionGlobalModal
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, GlobalModal: &v}
		return nil
	case HostActionTypeApplied:
		var v HostActionApplied
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, Applied: &v}
		return nil
	case HostActionTypeCall:
		var v HostActionCall
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		if len(bytes.TrimSpace(v.Payload)) == 0 {
			v.Payload = json.RawMessage("null")
		}
		*a = HostAction{Type: tag.Type, Call: &v}
		return nil
	case HostActionTypeProbe:
		var v HostActionProbe
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, Probe: &v}
		return nil
	case HostActionTypeOpenFarm:
		var v HostActionOpenFarm
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, OpenFarm: &v}
		return nil
	case HostActionTypeOpenTerminal:
		var v HostActionOpenTerminal
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, OpenTerminal: &v}
		return nil
	case HostActionTypeActivateProject:
		var v HostActionProjectID
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, ActivateProject: &v}
		return nil
	case HostActionTypeActivatePath:
		var v HostActionPath
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, ActivatePath: &v}
		return nil
	case HostActionTypeActivateTab:
		var v HostActionTabAt
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, ActivateTab: &v}
		return nil
	case HostActionTypeCloseTabAt:
		var v HostActionTabAt
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, CloseTabAt: &v}
		return nil
	case HostActionTypeNewTerminalAt:
		var v HostActionPath
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, NewTerminalAt: &v}
		return nil
	case HostActionTypeNewChatAt:
		var v HostActionNewChatAt
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, NewChatAt: &v}
		return nil
	case HostActionTypeOpenFileAdjacent:
		var v HostActionOpenFileAdjacent
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, OpenFileAdjacent: &v}
		return nil
	case HostActionTypeOpenDiffAdjacent:
		var v HostActionOpenDiffAdjacent
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, OpenDiffAdjacent: &v}
		return nil
	case HostActionTypeBindChatSession:
		var v HostActionBindChatSession
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, BindChatSession: &v}
		return nil
	case HostActionTypeCloseProject:
		var v HostActionProjectID
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, CloseProject: &v}
		return nil
	case HostActionTypeShowPanel:
		var v HostActionShowPanel
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, ShowPanel: &v}
		return nil
	case HostActionTypeExpandDir:
		var v HostActionPath
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, ExpandDir: &v}
		return nil
	case HostActionTypeCollapseDir:
		var v HostActionPath
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, CollapseDir: &v}
		return nil
	case HostActionTypeOpenFile:
		var v HostActionPath
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, OpenFile: &v}
		return nil
	case HostActionTypeRevealInTerminal:
		var v HostActionPath
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, RevealInTerminal: &v}
		return nil
	case HostActionTypeOpenDiff:
		var v HostActionOpenDiff
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, OpenDiff: &v}
		return nil
	case HostActionTypeStage:
		var v HostActionPaths
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, Stage: &v}
		return nil
	case HostActionTypeUnstage:
		var v HostActionPaths
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, Unstage: &v}
		return nil
	case HostActionTypeDiscard:
		var v HostActionPaths
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, Discard: &v}
		return nil
	case HostActionTypeCommit:
		var v HostActionCommit
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, Commit: &v}
		return nil
	case HostActionTypeCheckout:
		var v HostActionBranch
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, Checkout: &v}
		return nil
	case HostActionTypeAddWorktree:
		var v HostActionBranch
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, AddWorktree: &v}
		return nil
	case HostActionTypeRemoveWorktree:
		var v HostActionRemoveWorktree
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, RemoveWorktree: &v}
		return nil
	case HostActionTypeOpenCommit:
		var v HostActionStringID
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, OpenCommit: &v}
		return nil
	case HostActionTypeCodeSelectPath:
		var v HostActionPath
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, CodeSelectPath: &v}
		return nil
	case HostActionTypePaletteQuery:
		var v HostActionQuery
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, PaletteQuery: &v}
		return nil
	case HostActionTypePaletteSelect:
		var v HostActionStringID
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, PaletteSelect: &v}
		return nil
	case HostActionTypeSearch:
		var v HostActionSearch
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, Search: &v}
		return nil
	case HostActionTypeOpenHit:
		var v HostActionOpenHit
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, OpenHit: &v}
		return nil
	case HostActionTypeDevtoolsInspectorMode:
		var v HostActionDevtoolsInspectorMode
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, DevtoolsInspectorMode: &v}
		return nil
	case HostActionTypeDevtoolsHighlight:
		var v HostActionDevtoolsHighlight
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, DevtoolsHighlight: &v}
		return nil
	case HostActionTypeDevtoolsJumpSource:
		var v HostActionDevtoolsJumpSource
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*a = HostAction{Type: tag.Type, DevtoolsJumpSource: &v}
		return nil
	default:
		return fmt.Errorf("HostAction: invalid type %q", tag.Type)
	}
}

// ---------------------------------------------------------------------------
// Host settings, connection, audio, island, applet, video, voice, update types
// ---------------------------------------------------------------------------
