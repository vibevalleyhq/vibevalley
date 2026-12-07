package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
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
	return unmarshalWireEnum(data, "HostPanel", ParseHostPanel, p)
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
	return unmarshalWireEnum(data, "HostRailRunningState", ParseHostRailRunningState, s)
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
	}{Projects: NonNilSlice(f.Projects), Panel: f.Panel, InspectorOpen: f.InspectorOpen})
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
		Items:    NonNilSlice(f.Items),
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
	return unmarshalWireEnum(data, "HostPaletteMode", ParseHostPaletteMode, m)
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
	}{ID: m.ID, Label: m.Label, Detail: m.Detail, Indices: NonNilSlice(m.Indices)})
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
	}{ID: h.ID, Label: h.Label, Detail: h.Detail, Ranges: NonNilSlice(h.Ranges)})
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
	}{Mode: f.Mode, Query: f.Query, Items: NonNilSlice(f.Items), Loading: f.Loading, Note: f.Note})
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
		}{Type: t, Paths: NonNilSlice(p.Paths)})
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

type HostThemeChoice string

const (
	HostThemeChoiceLight  HostThemeChoice = "light"
	HostThemeChoiceDark   HostThemeChoice = "dark"
	HostThemeChoiceSystem HostThemeChoice = "system"
)

var AllHostThemeChoices = []HostThemeChoice{
	HostThemeChoiceLight,
	HostThemeChoiceDark,
	HostThemeChoiceSystem,
}

func ParseHostThemeChoice(s string) (HostThemeChoice, bool) {
	switch HostThemeChoice(s) {
	case HostThemeChoiceLight, HostThemeChoiceDark, HostThemeChoiceSystem:
		return HostThemeChoice(s), true
	default:
		return "", false
	}
}

func (c *HostThemeChoice) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HostThemeChoice", ParseHostThemeChoice, c)
}

type HostMotionChoice string

const (
	HostMotionChoiceOff    HostMotionChoice = "off"
	HostMotionChoiceOn     HostMotionChoice = "on"
	HostMotionChoiceSystem HostMotionChoice = "system"
)

var AllHostMotionChoices = []HostMotionChoice{
	HostMotionChoiceOff,
	HostMotionChoiceOn,
	HostMotionChoiceSystem,
}

func ParseHostMotionChoice(s string) (HostMotionChoice, bool) {
	switch HostMotionChoice(s) {
	case HostMotionChoiceOff, HostMotionChoiceOn, HostMotionChoiceSystem:
		return HostMotionChoice(s), true
	default:
		return "", false
	}
}

func (c *HostMotionChoice) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HostMotionChoice", ParseHostMotionChoice, c)
}

type DesktopConnectionMode string

const (
	DesktopConnectionModeEmbedded DesktopConnectionMode = "embedded"
	DesktopConnectionModeRemote   DesktopConnectionMode = "remote"
)

var AllDesktopConnectionModes = []DesktopConnectionMode{
	DesktopConnectionModeEmbedded,
	DesktopConnectionModeRemote,
}

func ParseDesktopConnectionMode(s string) (DesktopConnectionMode, bool) {
	switch DesktopConnectionMode(s) {
	case DesktopConnectionModeEmbedded, DesktopConnectionModeRemote:
		return DesktopConnectionMode(s), true
	default:
		return "", false
	}
}

func (m *DesktopConnectionMode) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "DesktopConnectionMode", ParseDesktopConnectionMode, m)
}

type DesktopConnectionSource string

const (
	DesktopConnectionSourceEnv     DesktopConnectionSource = "env"
	DesktopConnectionSourceFile    DesktopConnectionSource = "file"
	DesktopConnectionSourceDefault DesktopConnectionSource = "default"
)

var AllDesktopConnectionSources = []DesktopConnectionSource{
	DesktopConnectionSourceEnv,
	DesktopConnectionSourceFile,
	DesktopConnectionSourceDefault,
}

func ParseDesktopConnectionSource(s string) (DesktopConnectionSource, bool) {
	switch DesktopConnectionSource(s) {
	case DesktopConnectionSourceEnv, DesktopConnectionSourceFile, DesktopConnectionSourceDefault:
		return DesktopConnectionSource(s), true
	default:
		return "", false
	}
}

func (s *DesktopConnectionSource) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "DesktopConnectionSource", ParseDesktopConnectionSource, s)
}

type DesktopConnectionSnapshot struct {
	ActiveMode      DesktopConnectionMode   `json:"activeMode"`
	ActiveUrl       *string                 `json:"activeUrl,omitempty"`
	ActiveLabel     *string                 `json:"activeLabel,omitempty"`
	ConfiguredMode  DesktopConnectionMode   `json:"configuredMode"`
	ConfiguredUrl   *string                 `json:"configuredUrl,omitempty"`
	ConfiguredLabel *string                 `json:"configuredLabel,omitempty"`
	TokenHint       *string                 `json:"tokenHint,omitempty"`
	Source          DesktopConnectionSource `json:"source"`
	RestartRequired bool                    `json:"restartRequired"`
}

type ConnectionSaveRequest struct {
	Url        string  `json:"url"`
	Token      *string `json:"token,omitempty"`
	PairCode   *string `json:"pairCode,omitempty"`
	DeviceName *string `json:"deviceName,omitempty"`
	Label      *string `json:"label,omitempty"`
}

type HostSoundName string

const (
	HostSoundNameTap         HostSoundName = "tap"
	HostSoundNameNope        HostSoundName = "nope"
	HostSoundNamePick        HostSoundName = "pick"
	HostSoundNameOpen        HostSoundName = "open"
	HostSoundNameClose       HostSoundName = "close"
	HostSoundNameWater       HostSoundName = "water"
	HostSoundNameSpray       HostSoundName = "spray"
	HostSoundNameWeed        HostSoundName = "weed"
	HostSoundNameHarvest     HostSoundName = "harvest"
	HostSoundNameShovel      HostSoundName = "shovel"
	HostSoundNamePlant       HostSoundName = "plant"
	HostSoundNameRipe        HostSoundName = "ripe"
	HostSoundNameBug         HostSoundName = "bug"
	HostSoundNameCoin        HostSoundName = "coin"
	HostSoundNameLevelUp     HostSoundName = "levelUp"
	HostSoundNameAchievement HostSoundName = "achievement"
	HostSoundNameArrive      HostSoundName = "arrive"
	HostSoundNameRustle      HostSoundName = "rustle"
	HostSoundNameSplash      HostSoundName = "splash"
	HostSoundNameThud        HostSoundName = "thud"
	HostSoundNameWoof        HostSoundName = "woof"
	HostSoundNameYip         HostSoundName = "yip"
	HostSoundNamePant        HostSoundName = "pant"
	HostSoundNameMeow        HostSoundName = "meow"
	HostSoundNameMew         HostSoundName = "mew"
	HostSoundNamePurr        HostSoundName = "purr"
	HostSoundNameVoiceOn     HostSoundName = "voiceOn"
	HostSoundNameRing        HostSoundName = "ring"
	HostSoundNameVoiceOff    HostSoundName = "voiceOff"
)

var AllHostSoundNames = []HostSoundName{
	HostSoundNameTap, HostSoundNameNope, HostSoundNamePick, HostSoundNameOpen, HostSoundNameClose,
	HostSoundNameWater, HostSoundNameSpray, HostSoundNameWeed, HostSoundNameHarvest, HostSoundNameShovel,
	HostSoundNamePlant, HostSoundNameRipe, HostSoundNameBug, HostSoundNameCoin, HostSoundNameLevelUp,
	HostSoundNameAchievement, HostSoundNameArrive, HostSoundNameRustle, HostSoundNameSplash, HostSoundNameThud,
	HostSoundNameWoof, HostSoundNameYip, HostSoundNamePant, HostSoundNameMeow, HostSoundNameMew,
	HostSoundNamePurr, HostSoundNameVoiceOn, HostSoundNameRing, HostSoundNameVoiceOff,
}

func ParseHostSoundName(s string) (HostSoundName, bool) {
	switch HostSoundName(s) {
	case HostSoundNameTap, HostSoundNameNope, HostSoundNamePick, HostSoundNameOpen, HostSoundNameClose,
		HostSoundNameWater, HostSoundNameSpray, HostSoundNameWeed, HostSoundNameHarvest, HostSoundNameShovel,
		HostSoundNamePlant, HostSoundNameRipe, HostSoundNameBug, HostSoundNameCoin, HostSoundNameLevelUp,
		HostSoundNameAchievement, HostSoundNameArrive, HostSoundNameRustle, HostSoundNameSplash, HostSoundNameThud,
		HostSoundNameWoof, HostSoundNameYip, HostSoundNamePant, HostSoundNameMeow, HostSoundNameMew,
		HostSoundNamePurr, HostSoundNameVoiceOn, HostSoundNameRing, HostSoundNameVoiceOff:
		return HostSoundName(s), true
	default:
		return "", false
	}
}

func (n *HostSoundName) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HostSoundName", ParseHostSoundName, n)
}

type HostFontPayload struct {
	MonoFont         *string  `json:"monoFont,omitempty"`
	TerminalFontSize *float64 `json:"terminalFontSize,omitempty"`
	UiFontSize       *float64 `json:"uiFontSize,omitempty"`
}

type HostNotifyPayload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type HostTrayPayload struct {
	Title string   `json:"title"`
	Lines []string `json:"lines"`
}

func (p HostTrayPayload) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Title string   `json:"title"`
		Lines []string `json:"lines"`
	}{Title: p.Title, Lines: NonNilSlice(p.Lines)})
}

type HostIslandTriggerMode string

const (
	HostIslandTriggerModeAlways          HostIslandTriggerMode = "always"
	HostIslandTriggerModeActiveOrWaiting HostIslandTriggerMode = "activeOrWaiting"
	HostIslandTriggerModeAlertsOnly      HostIslandTriggerMode = "alertsOnly"
)

var AllHostIslandTriggerModes = []HostIslandTriggerMode{
	HostIslandTriggerModeAlways,
	HostIslandTriggerModeActiveOrWaiting,
	HostIslandTriggerModeAlertsOnly,
}

func ParseHostIslandTriggerMode(s string) (HostIslandTriggerMode, bool) {
	switch HostIslandTriggerMode(s) {
	case HostIslandTriggerModeAlways, HostIslandTriggerModeActiveOrWaiting, HostIslandTriggerModeAlertsOnly:
		return HostIslandTriggerMode(s), true
	default:
		return "", false
	}
}

func (m *HostIslandTriggerMode) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HostIslandTriggerMode", ParseHostIslandTriggerMode, m)
}

type HostIslandCompactStyle string

const (
	HostIslandCompactStyleAvatarsAndAction HostIslandCompactStyle = "avatarsAndAction"
	HostIslandCompactStyleCountDots        HostIslandCompactStyle = "countDots"
	HostIslandCompactStyleMinimalBar       HostIslandCompactStyle = "minimalBar"
)

var AllHostIslandCompactStyles = []HostIslandCompactStyle{
	HostIslandCompactStyleAvatarsAndAction,
	HostIslandCompactStyleCountDots,
	HostIslandCompactStyleMinimalBar,
}

func ParseHostIslandCompactStyle(s string) (HostIslandCompactStyle, bool) {
	switch HostIslandCompactStyle(s) {
	case HostIslandCompactStyleAvatarsAndAction, HostIslandCompactStyleCountDots, HostIslandCompactStyleMinimalBar:
		return HostIslandCompactStyle(s), true
	default:
		return "", false
	}
}

func (s *HostIslandCompactStyle) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HostIslandCompactStyle", ParseHostIslandCompactStyle, s)
}

type HostIslandAgentVisibility string

const (
	HostIslandAgentVisibilityPinned     HostIslandAgentVisibility = "pinned"
	HostIslandAgentVisibilityNormal     HostIslandAgentVisibility = "normal"
	HostIslandAgentVisibilityAlertsOnly HostIslandAgentVisibility = "alertsOnly"
	HostIslandAgentVisibilityMuted      HostIslandAgentVisibility = "muted"
)

var AllHostIslandAgentVisibilities = []HostIslandAgentVisibility{
	HostIslandAgentVisibilityPinned,
	HostIslandAgentVisibilityNormal,
	HostIslandAgentVisibilityAlertsOnly,
	HostIslandAgentVisibilityMuted,
}

func ParseHostIslandAgentVisibility(s string) (HostIslandAgentVisibility, bool) {
	switch HostIslandAgentVisibility(s) {
	case HostIslandAgentVisibilityPinned, HostIslandAgentVisibilityNormal, HostIslandAgentVisibilityAlertsOnly, HostIslandAgentVisibilityMuted:
		return HostIslandAgentVisibility(s), true
	default:
		return "", false
	}
}

func (v *HostIslandAgentVisibility) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HostIslandAgentVisibility", ParseHostIslandAgentVisibility, v)
}

type HostIslandAgentPolicy struct {
	Visibility       *HostIslandAgentVisibility `json:"visibility,omitempty"`
	RingTone         *string                    `json:"ringTone,omitempty"`
	ShowRuntimeBadge *bool                      `json:"showRuntimeBadge,omitempty"`
}

type HostIslandPayload struct {
	Enabled       *bool                             `json:"enabled,omitempty"`
	TriggerMode   *HostIslandTriggerMode            `json:"triggerMode,omitempty"`
	CompactStyle  *HostIslandCompactStyle           `json:"compactStyle,omitempty"`
	RedactDetails *bool                             `json:"redactDetails,omitempty"`
	AgentPolicies *map[string]HostIslandAgentPolicy `json:"agentPolicies,omitempty"`
}

type HostIslandActivityKind string

const (
	HostIslandActivityKindEditing    HostIslandActivityKind = "editing"
	HostIslandActivityKindRunningCmd HostIslandActivityKind = "runningCmd"
	HostIslandActivityKindThinking   HostIslandActivityKind = "thinking"
	HostIslandActivityKindSearching  HostIslandActivityKind = "searching"
	HostIslandActivityKindAsking     HostIslandActivityKind = "asking"
	HostIslandActivityKindReviewing  HostIslandActivityKind = "reviewing"
	HostIslandActivityKindError      HostIslandActivityKind = "error"
	HostIslandActivityKindWorking    HostIslandActivityKind = "working"
)

var AllHostIslandActivityKinds = []HostIslandActivityKind{
	HostIslandActivityKindEditing,
	HostIslandActivityKindRunningCmd,
	HostIslandActivityKindThinking,
	HostIslandActivityKindSearching,
	HostIslandActivityKindAsking,
	HostIslandActivityKindReviewing,
	HostIslandActivityKindError,
	HostIslandActivityKindWorking,
}

func ParseHostIslandActivityKind(s string) (HostIslandActivityKind, bool) {
	switch HostIslandActivityKind(s) {
	case HostIslandActivityKindEditing,
		HostIslandActivityKindRunningCmd,
		HostIslandActivityKindThinking,
		HostIslandActivityKindSearching,
		HostIslandActivityKindAsking,
		HostIslandActivityKindReviewing,
		HostIslandActivityKindError,
		HostIslandActivityKindWorking:
		return HostIslandActivityKind(s), true
	default:
		return "", false
	}
}

func (k *HostIslandActivityKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HostIslandActivityKind", ParseHostIslandActivityKind, k)
}

type HostIslandGlanceRow struct {
	Issue            string                 `json:"issue"`
	Number           int64                  `json:"number"`
	Title            string                 `json:"title"`
	Doing            string                 `json:"doing"`
	Tone             string                 `json:"tone"`
	AgentId          *string                `json:"agentId"`
	AgentName        *string                `json:"agentName"`
	AgentCode        *string                `json:"agentCode"`
	AvatarPath       *string                `json:"avatarPath"`
	RuntimeIconPath  *string                `json:"runtimeIconPath"`
	ActivityKind     HostIslandActivityKind `json:"activityKind"`
	ActivityDetail   string                 `json:"activityDetail"`
	SinceMs          *int64                 `json:"sinceMs"`
	NeedsHuman       bool                   `json:"needsHuman"`
	RingTone         *string                `json:"ringTone"`
	ShowRuntimeBadge bool                   `json:"showRuntimeBadge"`
}

type HostIslandGlanceStrip struct {
	Working string `json:"working"`
	Waiting string `json:"waiting"`
	Idle    string `json:"idle"`
}

type HostIslandGlance struct {
	Working      int                    `json:"working"`
	Waiting      int                    `json:"waiting"`
	Strip        HostIslandGlanceStrip  `json:"strip"`
	Rows         []HostIslandGlanceRow  `json:"rows"`
	CompactStyle HostIslandCompactStyle `json:"compactStyle"`
	TriggerMode  HostIslandTriggerMode  `json:"triggerMode"`
}

func (g HostIslandGlance) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Working      int                    `json:"working"`
		Waiting      int                    `json:"waiting"`
		Strip        HostIslandGlanceStrip  `json:"strip"`
		Rows         []HostIslandGlanceRow  `json:"rows"`
		CompactStyle HostIslandCompactStyle `json:"compactStyle"`
		TriggerMode  HostIslandTriggerMode  `json:"triggerMode"`
	}{
		Working:      g.Working,
		Waiting:      g.Waiting,
		Strip:        g.Strip,
		Rows:         NonNilSlice(g.Rows),
		CompactStyle: g.CompactStyle,
		TriggerMode:  g.TriggerMode,
	})
}

type HostOpenTerminalPayload struct {
	Cwd     string  `json:"cwd"`
	Title   *string `json:"title,omitempty"`
	Command *string `json:"command,omitempty"`
}

type HostOpenUrlPayload struct {
	Url string `json:"url"`
}

type HostOpenFilePayload struct {
	Path     string  `json:"path"`
	Worktree *string `json:"worktree,omitempty"`
}

type HostSaveFilePayload struct {
	Path string  `json:"path"`
	Name *string `json:"name,omitempty"`
}

type HostIdPayload struct {
	ID *string `json:"id,omitempty"`
}

type HostVoiceMutePayload struct {
	ID    *string `json:"id,omitempty"`
	Muted bool    `json:"muted"`
}

type HostVoiceSayPayload struct {
	ID   *string `json:"id,omitempty"`
	Text string  `json:"text"`
}

type HostPlayAudioPayload struct {
	Path     string   `json:"path"`
	Position *float64 `json:"position,omitempty"`
}

type HostPlaySoundPayload struct {
	Name HostSoundName `json:"name"`
}

func (p *HostPlaySoundPayload) UnmarshalJSON(data []byte) error {
	var raw struct {
		Name *HostSoundName `json:"name"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Name == nil {
		return fmt.Errorf("HostPlaySoundPayload: missing required field name")
	}
	p.Name = *raw.Name
	return nil
}

type HostReadFilePayload struct {
	Path string `json:"path"`
}

type HostSha256Payload struct {
	Text string `json:"text"`
}

func (p *HostSha256Payload) UnmarshalJSON(data []byte) error {
	var raw struct {
		Text *string `json:"text"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Text == nil {
		return fmt.Errorf("HostSha256Payload: missing required field text")
	}
	p.Text = *raw.Text
	return nil
}

type HostRandomBytesPayload struct {
	Length uint32 `json:"length"`
}

func (p *HostRandomBytesPayload) UnmarshalJSON(data []byte) error {
	var raw struct {
		Length *uint32 `json:"length"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Length == nil {
		return fmt.Errorf("HostRandomBytesPayload: missing required field length")
	}
	p.Length = *raw.Length
	return nil
}

type HostQrPayload struct {
	Text   string  `json:"text"`
	Border *uint32 `json:"border,omitempty"`
}

func (p *HostQrPayload) UnmarshalJSON(data []byte) error {
	var raw struct {
		Text   *string `json:"text"`
		Border *uint32 `json:"border"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Text == nil {
		return fmt.Errorf("HostQrPayload: missing required field text")
	}
	p.Text = *raw.Text
	p.Border = raw.Border
	return nil
}

type NoteAppletInfo struct {
	NoteId      string `json:"noteId"`
	NoteType    string `json:"noteType"`
	AppName     string `json:"appName"`
	BundleId    string `json:"bundleId"`
	BundlePath  string `json:"bundlePath"`
	AlwaysOnTop bool   `json:"alwaysOnTop"`
	Installed   bool   `json:"installed"`
}

type HostAppletInstallPayload struct {
	NoteId      string `json:"noteId"`
	NoteType    string `json:"noteType"`
	AppName     string `json:"appName"`
	AlwaysOnTop bool   `json:"alwaysOnTop"`
}

func (p *HostAppletInstallPayload) UnmarshalJSON(data []byte) error {
	var raw struct {
		NoteId      *string `json:"noteId"`
		NoteType    *string `json:"noteType"`
		AppName     *string `json:"appName"`
		AlwaysOnTop bool    `json:"alwaysOnTop"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.NoteId == nil || raw.NoteType == nil || raw.AppName == nil {
		return fmt.Errorf("HostAppletInstallPayload: missing required noteId, noteType, or appName")
	}
	p.NoteId = *raw.NoteId
	p.NoteType = *raw.NoteType
	p.AppName = *raw.AppName
	p.AlwaysOnTop = raw.AlwaysOnTop
	return nil
}

type HostAppletIdPayload struct {
	NoteId string `json:"noteId"`
}

func (p *HostAppletIdPayload) UnmarshalJSON(data []byte) error {
	var raw struct {
		NoteId *string `json:"noteId"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.NoteId == nil {
		return fmt.Errorf("HostAppletIdPayload: missing required field noteId")
	}
	p.NoteId = *raw.NoteId
	return nil
}

type AppletRemoveResult struct {
	Removed    bool    `json:"removed"`
	BundlePath *string `json:"bundlePath,omitempty"`
}

type AppletOpenResult struct {
	Opened     bool   `json:"opened"`
	BundlePath string `json:"bundlePath"`
}

type HostCaptureWebViewPayload struct {
	Width  *uint32 `json:"width,omitempty"`
	Height *uint32 `json:"height,omitempty"`
}

func (p *HostCaptureWebViewPayload) UnmarshalJSON(data []byte) error {
	type alias HostCaptureWebViewPayload
	var a alias
	if err := unmarshalStrictObject(data, &a); err != nil {
		return err
	}
	*p = HostCaptureWebViewPayload(a)
	return nil
}

type HostVdpDiscoverPayload struct {
	ExtraHomes *[]string `json:"extraHomes,omitempty"`
}

func (p *HostVdpDiscoverPayload) UnmarshalJSON(data []byte) error {
	type alias HostVdpDiscoverPayload
	var a alias
	if err := unmarshalStrictObject(data, &a); err != nil {
		return err
	}
	*p = HostVdpDiscoverPayload(a)
	return nil
}

type HostVdpCallPayload struct {
	WsUrl     *string          `json:"wsUrl,omitempty"`
	Port      *uint16          `json:"port,omitempty"`
	Token     *string          `json:"token,omitempty"`
	Method    string           `json:"method"`
	Params    *json.RawMessage `json:"params,omitempty"`
	SessionId *string          `json:"sessionId,omitempty"`
	TimeoutMs *uint64          `json:"timeoutMs,omitempty"`
}

func (p *HostVdpCallPayload) UnmarshalJSON(data []byte) error {
	var raw struct {
		WsUrl     *string          `json:"wsUrl"`
		Port      *uint16          `json:"port"`
		Token     *string          `json:"token"`
		Method    *string          `json:"method"`
		Params    *json.RawMessage `json:"params"`
		SessionId *string          `json:"sessionId"`
		TimeoutMs *uint64          `json:"timeoutMs"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Method == nil {
		return fmt.Errorf("HostVdpCallPayload: missing required field method")
	}
	*p = HostVdpCallPayload{
		WsUrl:     raw.WsUrl,
		Port:      raw.Port,
		Token:     raw.Token,
		Method:    *raw.Method,
		Params:    raw.Params,
		SessionId: raw.SessionId,
		TimeoutMs: raw.TimeoutMs,
	}
	return nil
}

type HostCapturedImage struct {
	Mime   string `json:"mime"`
	Data   string `json:"data"`
	Width  uint32 `json:"width"`
	Height uint32 `json:"height"`
}

type HostCommandLineState struct {
	Command   string `json:"command"`
	Link      string `json:"link"`
	Installed bool   `json:"installed"`
	OnPath    bool   `json:"onPath"`
	Taken     bool   `json:"taken"`
}

type QrMatrix struct {
	Size int      `json:"size"`
	Rows []string `json:"rows"`
}

func (q QrMatrix) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Size int      `json:"size"`
		Rows []string `json:"rows"`
	}{Size: q.Size, Rows: NonNilSlice(q.Rows)})
}

type HostLocalFile struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Kind string `json:"type"`
	Size uint64 `json:"size"`
}

type HostLocalFolder struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Git  bool   `json:"git"`
}

type HostVideoEngineKind string

const (
	HostVideoEngineKindStandalone HostVideoEngineKind = "standalone"
	HostVideoEngineKindDollyTsx   HostVideoEngineKind = "dollyTsx"
)

var AllHostVideoEngineKinds = []HostVideoEngineKind{
	HostVideoEngineKindStandalone,
	HostVideoEngineKindDollyTsx,
}

func ParseHostVideoEngineKind(s string) (HostVideoEngineKind, bool) {
	switch HostVideoEngineKind(s) {
	case HostVideoEngineKindStandalone, HostVideoEngineKindDollyTsx:
		return HostVideoEngineKind(s), true
	default:
		return "", false
	}
}

func (k *HostVideoEngineKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HostVideoEngineKind", ParseHostVideoEngineKind, k)
}

// HostVideoFileKind intentionally uses PascalCase wire values matching Rust wire_types! without rename_all.
type HostVideoFileKind string

const (
	HostVideoFileKindManifest HostVideoFileKind = "Manifest"
	HostVideoFileKindScript   HostVideoFileKind = "Script"
	HostVideoFileKindSpec     HostVideoFileKind = "Spec"
	HostVideoFileKindAudio    HostVideoFileKind = "Audio"
	HostVideoFileKindAsset    HostVideoFileKind = "Asset"
	HostVideoFileKindOther    HostVideoFileKind = "Other"
)

var AllHostVideoFileKinds = []HostVideoFileKind{
	HostVideoFileKindManifest,
	HostVideoFileKindScript,
	HostVideoFileKindSpec,
	HostVideoFileKindAudio,
	HostVideoFileKindAsset,
	HostVideoFileKindOther,
}

func ParseHostVideoFileKind(s string) (HostVideoFileKind, bool) {
	switch HostVideoFileKind(s) {
	case HostVideoFileKindManifest,
		HostVideoFileKindScript,
		HostVideoFileKindSpec,
		HostVideoFileKindAudio,
		HostVideoFileKindAsset,
		HostVideoFileKindOther:
		return HostVideoFileKind(s), true
	default:
		return "", false
	}
}

func (k *HostVideoFileKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HostVideoFileKind", ParseHostVideoFileKind, k)
}

type HostVideoSceneEntry struct {
	ID           string  `json:"id"`
	Label        string  `json:"label"`
	File         string  `json:"file"`
	StartSecs    float64 `json:"startSecs"`
	DurationSecs float64 `json:"durationSecs"`
}

type HostVideoAudioTrack struct {
	ID        string  `json:"id"`
	Label     string  `json:"label"`
	File      string  `json:"file"`
	StartSecs float64 `json:"startSecs"`
	Gain      float64 `json:"gain"`
}

type HostVideoProjectFile struct {
	Path       string            `json:"path"`
	Name       string            `json:"name"`
	Kind       HostVideoFileKind `json:"kind"`
	Bytes      uint64            `json:"bytes"`
	ModifiedMs uint64            `json:"modifiedMs"`
}

type HostVideoProject struct {
	Root         string                 `json:"root"`
	Name         string                 `json:"name"`
	HasManifest  bool                   `json:"hasManifest"`
	EngineKind   HostVideoEngineKind    `json:"engineKind"`
	Width        uint32                 `json:"width"`
	Height       uint32                 `json:"height"`
	Fps          float64                `json:"fps"`
	DurationSecs float64                `json:"durationSecs"`
	Entry        string                 `json:"entry"`
	ActiveEntry  *string                `json:"activeEntry,omitempty"`
	AudioWav     *string                `json:"audioWav,omitempty"`
	Scenes       []HostVideoSceneEntry  `json:"scenes"`
	AudioTracks  []HostVideoAudioTrack  `json:"audioTracks"`
	Files        []HostVideoProjectFile `json:"files"`
}

func (p HostVideoProject) MarshalJSON() ([]byte, error) {
	engine := p.EngineKind
	if engine == "" {
		engine = HostVideoEngineKindStandalone
	}
	return json.Marshal(struct {
		Root         string                 `json:"root"`
		Name         string                 `json:"name"`
		HasManifest  bool                   `json:"hasManifest"`
		EngineKind   HostVideoEngineKind    `json:"engineKind"`
		Width        uint32                 `json:"width"`
		Height       uint32                 `json:"height"`
		Fps          float64                `json:"fps"`
		DurationSecs float64                `json:"durationSecs"`
		Entry        string                 `json:"entry"`
		ActiveEntry  *string                `json:"activeEntry,omitempty"`
		AudioWav     *string                `json:"audioWav,omitempty"`
		Scenes       []HostVideoSceneEntry  `json:"scenes"`
		AudioTracks  []HostVideoAudioTrack  `json:"audioTracks"`
		Files        []HostVideoProjectFile `json:"files"`
	}{
		Root:         p.Root,
		Name:         p.Name,
		HasManifest:  p.HasManifest,
		EngineKind:   engine,
		Width:        p.Width,
		Height:       p.Height,
		Fps:          p.Fps,
		DurationSecs: p.DurationSecs,
		Entry:        p.Entry,
		ActiveEntry:  p.ActiveEntry,
		AudioWav:     p.AudioWav,
		Scenes:       NonNilSlice(p.Scenes),
		AudioTracks:  NonNilSlice(p.AudioTracks),
		Files:        NonNilSlice(p.Files),
	})
}

type HostVideoProjectSummary struct {
	Root        string `json:"root"`
	Name        string `json:"name"`
	HasManifest bool   `json:"hasManifest"`
	ModifiedMs  uint64 `json:"modifiedMs"`
}

type HostVideoDefaultRoot struct {
	Root     string                    `json:"root"`
	Projects []HostVideoProjectSummary `json:"projects"`
}

func (r HostVideoDefaultRoot) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Root     string                    `json:"root"`
		Projects []HostVideoProjectSummary `json:"projects"`
	}{Root: r.Root, Projects: NonNilSlice(r.Projects)})
}

type HostVideoScanPayload struct {
	Root string `json:"root"`
}

type HostVideoInitPayload struct {
	Root *string `json:"root,omitempty"`
	Name *string `json:"name,omitempty"`
}

type HostVideoReadFilePayload struct {
	Root string `json:"root"`
	Path string `json:"path"`
}

type HostVideoFileContent struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Bytes   int    `json:"bytes"`
}

type HostVideoWriteFilePayload struct {
	Root    string `json:"root"`
	Path    string `json:"path"`
	Content string `json:"content"`
}

type HostVideoWriteResult struct {
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
	Sha256 string `json:"sha256"`
}

type HostVideoExportFramePayload struct {
	Root     string  `json:"root"`
	Entry    string  `json:"entry"`
	TimeSecs float64 `json:"timeSecs"`
	Dark     bool    `json:"dark"`
	OutPath  *string `json:"outPath,omitempty"`
}

type HostVideoExportMp4Payload struct {
	Root    string   `json:"root"`
	Entry   *string  `json:"entry,omitempty"`
	Fps     *float64 `json:"fps,omitempty"`
	Width   *uint32  `json:"width,omitempty"`
	Height  *uint32  `json:"height,omitempty"`
	Dark    bool     `json:"dark"`
	OutPath *string  `json:"outPath,omitempty"`
}

type HostVideoExportResult struct {
	Saved        bool     `json:"saved"`
	OutPath      *string  `json:"outPath,omitempty"`
	Bytes        int      `json:"bytes"`
	Sha256       *string  `json:"sha256,omitempty"`
	Frames       *uint32  `json:"frames,omitempty"`
	DurationSecs *float64 `json:"durationSecs,omitempty"`
}

type HostLiveVoicePhase string

const (
	HostLiveVoicePhaseIdle         HostLiveVoicePhase = "idle"
	HostLiveVoicePhaseConnecting   HostLiveVoicePhase = "connecting"
	HostLiveVoicePhaseLive         HostLiveVoicePhase = "live"
	HostLiveVoicePhaseReconnecting HostLiveVoicePhase = "reconnecting"
	HostLiveVoicePhaseStopping     HostLiveVoicePhase = "stopping"
)

var AllHostLiveVoicePhases = []HostLiveVoicePhase{
	HostLiveVoicePhaseIdle,
	HostLiveVoicePhaseConnecting,
	HostLiveVoicePhaseLive,
	HostLiveVoicePhaseReconnecting,
	HostLiveVoicePhaseStopping,
}

func ParseHostLiveVoicePhase(s string) (HostLiveVoicePhase, bool) {
	switch HostLiveVoicePhase(s) {
	case HostLiveVoicePhaseIdle, HostLiveVoicePhaseConnecting, HostLiveVoicePhaseLive, HostLiveVoicePhaseReconnecting, HostLiveVoicePhaseStopping:
		return HostLiveVoicePhase(s), true
	default:
		return "", false
	}
}

func (p *HostLiveVoicePhase) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HostLiveVoicePhase", ParseHostLiveVoicePhase, p)
}

type HostLiveVoiceTurnPhase string

const (
	HostLiveVoiceTurnPhaseIdle         HostLiveVoiceTurnPhase = "idle"
	HostLiveVoiceTurnPhaseListening    HostLiveVoiceTurnPhase = "listening"
	HostLiveVoiceTurnPhaseUserSpeaking HostLiveVoiceTurnPhase = "userSpeaking"
	HostLiveVoiceTurnPhaseThinking     HostLiveVoiceTurnPhase = "thinking"
	HostLiveVoiceTurnPhaseSpeaking     HostLiveVoiceTurnPhase = "speaking"
	HostLiveVoiceTurnPhaseDelegating   HostLiveVoiceTurnPhase = "delegating"
)

var AllHostLiveVoiceTurnPhases = []HostLiveVoiceTurnPhase{
	HostLiveVoiceTurnPhaseIdle,
	HostLiveVoiceTurnPhaseListening,
	HostLiveVoiceTurnPhaseUserSpeaking,
	HostLiveVoiceTurnPhaseThinking,
	HostLiveVoiceTurnPhaseSpeaking,
	HostLiveVoiceTurnPhaseDelegating,
}

func ParseHostLiveVoiceTurnPhase(s string) (HostLiveVoiceTurnPhase, bool) {
	switch HostLiveVoiceTurnPhase(s) {
	case HostLiveVoiceTurnPhaseIdle,
		HostLiveVoiceTurnPhaseListening,
		HostLiveVoiceTurnPhaseUserSpeaking,
		HostLiveVoiceTurnPhaseThinking,
		HostLiveVoiceTurnPhaseSpeaking,
		HostLiveVoiceTurnPhaseDelegating:
		return HostLiveVoiceTurnPhase(s), true
	default:
		return "", false
	}
}

func (p *HostLiveVoiceTurnPhase) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HostLiveVoiceTurnPhase", ParseHostLiveVoiceTurnPhase, p)
}

type HostLiveVoiceState struct {
	Phase            HostLiveVoicePhase           `json:"phase"`
	Muted            bool                         `json:"muted"`
	MicLevel         float64                      `json:"micLevel"`
	Problem          *string                      `json:"problem"`
	Heard            string                       `json:"heard"`
	Said             string                       `json:"said"`
	TurnPhase        HostLiveVoiceTurnPhase       `json:"turnPhase"`
	ReconnectAttempt uint32                       `json:"reconnectAttempt"`
	MicSilentWarning bool                         `json:"micSilentWarning"`
	Trajectory       *SessionTrajectoryProjection `json:"trajectory,omitempty"`
}

type HostAsrPhase string

const (
	HostAsrPhaseIdle       HostAsrPhase = "idle"
	HostAsrPhaseConnecting HostAsrPhase = "connecting"
	HostAsrPhaseListening  HostAsrPhase = "listening"
	HostAsrPhaseFinishing  HostAsrPhase = "finishing"
	HostAsrPhasePolishing  HostAsrPhase = "polishing"
)

var AllHostAsrPhases = []HostAsrPhase{
	HostAsrPhaseIdle,
	HostAsrPhaseConnecting,
	HostAsrPhaseListening,
	HostAsrPhaseFinishing,
	HostAsrPhasePolishing,
}

func ParseHostAsrPhase(s string) (HostAsrPhase, bool) {
	switch HostAsrPhase(s) {
	case HostAsrPhaseIdle, HostAsrPhaseConnecting, HostAsrPhaseListening, HostAsrPhaseFinishing, HostAsrPhasePolishing:
		return HostAsrPhase(s), true
	default:
		return "", false
	}
}

func (p *HostAsrPhase) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HostAsrPhase", ParseHostAsrPhase, p)
}

type HostAsrState struct {
	Phase    HostAsrPhase `json:"phase"`
	MicLevel float64      `json:"micLevel"`
	Text     string       `json:"text"`
	Partial  string       `json:"partial"`
	RawText  *string      `json:"rawText,omitempty"`
	Problem  *string      `json:"problem"`
}

type HostSpeechAudioPhase string

const (
	HostSpeechAudioPhaseIdle     HostSpeechAudioPhase = "idle"
	HostSpeechAudioPhasePlaying  HostSpeechAudioPhase = "playing"
	HostSpeechAudioPhaseDraining HostSpeechAudioPhase = "draining"
	HostSpeechAudioPhaseStopping HostSpeechAudioPhase = "stopping"
)

var AllHostSpeechAudioPhases = []HostSpeechAudioPhase{
	HostSpeechAudioPhaseIdle,
	HostSpeechAudioPhasePlaying,
	HostSpeechAudioPhaseDraining,
	HostSpeechAudioPhaseStopping,
}

func ParseHostSpeechAudioPhase(s string) (HostSpeechAudioPhase, bool) {
	switch HostSpeechAudioPhase(s) {
	case HostSpeechAudioPhaseIdle, HostSpeechAudioPhasePlaying, HostSpeechAudioPhaseDraining, HostSpeechAudioPhaseStopping:
		return HostSpeechAudioPhase(s), true
	default:
		return "", false
	}
}

func (p *HostSpeechAudioPhase) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HostSpeechAudioPhase", ParseHostSpeechAudioPhase, p)
}

type HostSpeechAudioState struct {
	Phase   HostSpeechAudioPhase `json:"phase"`
	Problem *string              `json:"problem"`
}

type HostPhoneCallLog struct {
	Call     InboxItem `json:"call"`
	Answered bool      `json:"answered"`
}

type HostViewParams struct {
	View           *string                `json:"view,omitempty"`
	Locale         *Locale                `json:"locale,omitempty"`
	Motion         *HostMotionChoice      `json:"motion,omitempty"`
	Route          *string                `json:"route,omitempty"`
	Role           *string                `json:"role,omitempty"`
	AssetsDir      *string                `json:"assetsDir,omitempty"`
	GlobalShell    *bool                  `json:"globalShell,omitempty"`
	ConnectionMode *DesktopConnectionMode `json:"connectionMode,omitempty"`
}

type HostChatPaneParams struct {
	TabId     uint64  `json:"tabId"`
	Cwd       string  `json:"cwd"`
	Repo      *string `json:"repo,omitempty"`
	SessionId string  `json:"sessionId"`
	Runtime   string  `json:"runtime"`
	Title     *string `json:"title,omitempty"`
}

type HostFarmFormParams struct {
	Repo       string  `json:"repo"`
	Station    *uint32 `json:"station,omitempty"`
	Session    *string `json:"session,omitempty"`
	Issue      *string `json:"issue,omitempty"`
	Kind       string  `json:"kind"`
	HelperId   *string `json:"helperId,omitempty"`
	HelperName *string `json:"helperName,omitempty"`
	HelperRole *string `json:"helperRole,omitempty"`
	AgentId    *string `json:"agentId,omitempty"`
}

type HostFarmCalls struct {
	Open    bool               `json:"open"`
	Narrow  bool               `json:"narrow"`
	Ringing *InboxItem         `json:"ringing"`
	Missed  []InboxItem        `json:"missed"`
	Log     []HostPhoneCallLog `json:"log"`
}

func (c HostFarmCalls) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Open    bool               `json:"open"`
		Narrow  bool               `json:"narrow"`
		Ringing *InboxItem         `json:"ringing"`
		Missed  []InboxItem        `json:"missed"`
		Log     []HostPhoneCallLog `json:"log"`
	}{
		Open:    c.Open,
		Narrow:  c.Narrow,
		Ringing: c.Ringing,
		Missed:  NonNilSlice(c.Missed),
		Log:     NonNilSlice(c.Log),
	})
}

type HostFarmPhoneParams struct {
	Unfolded bool          `json:"unfolded"`
	Calls    HostFarmCalls `json:"calls"`
}

type HostDevToolsParams struct {
	Detached bool `json:"detached"`
}

type HostTitleBar struct {
	Top  uint32 `json:"top"`
	Left uint32 `json:"left"`
}

type HostCapability string

const (
	HostCapabilityNotify         HostCapability = "notify"
	HostCapabilityTray           HostCapability = "tray"
	HostCapabilityLocale         HostCapability = "locale"
	HostCapabilityReveal         HostCapability = "reveal"
	HostCapabilityTheme          HostCapability = "theme"
	HostCapabilityMotion         HostCapability = "motion"
	HostCapabilityIsland         HostCapability = "island"
	HostCapabilityFont           HostCapability = "font"
	HostCapabilityOpenTerminal   HostCapability = "openTerminal"
	HostCapabilityOpenUrl        HostCapability = "openUrl"
	HostCapabilityOpenFile       HostCapability = "openFile"
	HostCapabilityAssetsDir      HostCapability = "assetsDir"
	HostCapabilityPlayAudio      HostCapability = "playAudio"
	HostCapabilityReadFile       HostCapability = "readFile"
	HostCapabilityCommandLine    HostCapability = "commandLine"
	HostCapabilityPickFile       HostCapability = "pickFile"
	HostCapabilityPickFolder     HostCapability = "pickFolder"
	HostCapabilitySaveFile       HostCapability = "saveFile"
	HostCapabilityUpdate         HostCapability = "update"
	HostCapabilityMossVoice      HostCapability = "mossVoice"
	HostCapabilityApplet         HostCapability = "applet"
	HostCapabilityCaptureWebView HostCapability = "captureWebView"
	HostCapabilityVdp            HostCapability = "vdp"
)

var AllHostCapabilities = []HostCapability{
	HostCapabilityNotify, HostCapabilityTray, HostCapabilityLocale, HostCapabilityReveal, HostCapabilityTheme,
	HostCapabilityMotion, HostCapabilityIsland, HostCapabilityFont, HostCapabilityOpenTerminal, HostCapabilityOpenUrl,
	HostCapabilityOpenFile, HostCapabilityAssetsDir, HostCapabilityPlayAudio, HostCapabilityReadFile, HostCapabilityCommandLine,
	HostCapabilityPickFile, HostCapabilityPickFolder, HostCapabilitySaveFile, HostCapabilityUpdate, HostCapabilityMossVoice,
	HostCapabilityApplet, HostCapabilityCaptureWebView, HostCapabilityVdp,
}

func ParseHostCapability(s string) (HostCapability, bool) {
	switch HostCapability(s) {
	case HostCapabilityNotify, HostCapabilityTray, HostCapabilityLocale, HostCapabilityReveal, HostCapabilityTheme,
		HostCapabilityMotion, HostCapabilityIsland, HostCapabilityFont, HostCapabilityOpenTerminal, HostCapabilityOpenUrl,
		HostCapabilityOpenFile, HostCapabilityAssetsDir, HostCapabilityPlayAudio, HostCapabilityReadFile, HostCapabilityCommandLine,
		HostCapabilityPickFile, HostCapabilityPickFolder, HostCapabilitySaveFile, HostCapabilityUpdate, HostCapabilityMossVoice,
		HostCapabilityApplet, HostCapabilityCaptureWebView, HostCapabilityVdp:
		return HostCapability(s), true
	default:
		return "", false
	}
}

func (c *HostCapability) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HostCapability", ParseHostCapability, c)
}

type HostIslandSettings struct {
	IslandEnabled       bool                             `json:"islandEnabled"`
	IslandTriggerMode   HostIslandTriggerMode            `json:"islandTriggerMode"`
	IslandCompactStyle  HostIslandCompactStyle           `json:"islandCompactStyle"`
	IslandRedactDetails bool                             `json:"islandRedactDetails"`
	IslandAgentPolicies map[string]HostIslandAgentPolicy `json:"islandAgentPolicies"`
}

func (s HostIslandSettings) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		IslandEnabled       bool                             `json:"islandEnabled"`
		IslandTriggerMode   HostIslandTriggerMode            `json:"islandTriggerMode"`
		IslandCompactStyle  HostIslandCompactStyle           `json:"islandCompactStyle"`
		IslandRedactDetails bool                             `json:"islandRedactDetails"`
		IslandAgentPolicies map[string]HostIslandAgentPolicy `json:"islandAgentPolicies"`
	}{
		IslandEnabled:       s.IslandEnabled,
		IslandTriggerMode:   s.IslandTriggerMode,
		IslandCompactStyle:  s.IslandCompactStyle,
		IslandRedactDetails: s.IslandRedactDetails,
		IslandAgentPolicies: NonNilMap(s.IslandAgentPolicies),
	})
}

// HostInfo is what the native host is and the settings it keeps (host.info), flattening HostIslandSettings.
type HostInfo struct {
	Version          string             `json:"version"`
	TitleBar         HostTitleBar       `json:"titleBar"`
	MonoFont         string             `json:"monoFont"`
	MonoFonts        []string           `json:"monoFonts"`
	TerminalFontSize float32            `json:"terminalFontSize"`
	UiFontSize       float32            `json:"uiFontSize"`
	Theme            HostThemeChoice    `json:"theme"`
	Motion           HostMotionChoice   `json:"motion"`
	Island           HostIslandSettings `json:"-"`
	Capabilities     []HostCapability   `json:"capabilities"`
}

func (h HostInfo) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Version             string                           `json:"version"`
		TitleBar            HostTitleBar                     `json:"titleBar"`
		MonoFont            string                           `json:"monoFont"`
		MonoFonts           []string                         `json:"monoFonts"`
		TerminalFontSize    float32                          `json:"terminalFontSize"`
		UiFontSize          float32                          `json:"uiFontSize"`
		Theme               HostThemeChoice                  `json:"theme"`
		Motion              HostMotionChoice                 `json:"motion"`
		IslandEnabled       bool                             `json:"islandEnabled"`
		IslandTriggerMode   HostIslandTriggerMode            `json:"islandTriggerMode"`
		IslandCompactStyle  HostIslandCompactStyle           `json:"islandCompactStyle"`
		IslandRedactDetails bool                             `json:"islandRedactDetails"`
		IslandAgentPolicies map[string]HostIslandAgentPolicy `json:"islandAgentPolicies"`
		Capabilities        []HostCapability                 `json:"capabilities"`
	}{
		Version:             h.Version,
		TitleBar:            h.TitleBar,
		MonoFont:            h.MonoFont,
		MonoFonts:           NonNilSlice(h.MonoFonts),
		TerminalFontSize:    h.TerminalFontSize,
		UiFontSize:          h.UiFontSize,
		Theme:               h.Theme,
		Motion:              h.Motion,
		IslandEnabled:       h.Island.IslandEnabled,
		IslandTriggerMode:   h.Island.IslandTriggerMode,
		IslandCompactStyle:  h.Island.IslandCompactStyle,
		IslandRedactDetails: h.Island.IslandRedactDetails,
		IslandAgentPolicies: NonNilMap(h.Island.IslandAgentPolicies),
		Capabilities:        NonNilSlice(h.Capabilities),
	})
}

func (h *HostInfo) UnmarshalJSON(data []byte) error {
	var raw struct {
		Version             string                           `json:"version"`
		TitleBar            HostTitleBar                     `json:"titleBar"`
		MonoFont            string                           `json:"monoFont"`
		MonoFonts           []string                         `json:"monoFonts"`
		TerminalFontSize    float32                          `json:"terminalFontSize"`
		UiFontSize          float32                          `json:"uiFontSize"`
		Theme               HostThemeChoice                  `json:"theme"`
		Motion              HostMotionChoice                 `json:"motion"`
		IslandEnabled       bool                             `json:"islandEnabled"`
		IslandTriggerMode   HostIslandTriggerMode            `json:"islandTriggerMode"`
		IslandCompactStyle  HostIslandCompactStyle           `json:"islandCompactStyle"`
		IslandRedactDetails bool                             `json:"islandRedactDetails"`
		IslandAgentPolicies map[string]HostIslandAgentPolicy `json:"islandAgentPolicies"`
		Capabilities        []HostCapability                 `json:"capabilities"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*h = HostInfo{
		Version:          raw.Version,
		TitleBar:         raw.TitleBar,
		MonoFont:         raw.MonoFont,
		MonoFonts:        raw.MonoFonts,
		TerminalFontSize: raw.TerminalFontSize,
		UiFontSize:       raw.UiFontSize,
		Theme:            raw.Theme,
		Motion:           raw.Motion,
		Island: HostIslandSettings{
			IslandEnabled:       raw.IslandEnabled,
			IslandTriggerMode:   raw.IslandTriggerMode,
			IslandCompactStyle:  raw.IslandCompactStyle,
			IslandRedactDetails: raw.IslandRedactDetails,
			IslandAgentPolicies: raw.IslandAgentPolicies,
		},
		Capabilities: raw.Capabilities,
	}
	return nil
}

type HostFontSettings struct {
	MonoFont         string  `json:"monoFont"`
	TerminalFontSize float32 `json:"terminalFontSize"`
	UiFontSize       float32 `json:"uiFontSize"`
}

type HostOpenedTerminal struct {
	TerminalId string `json:"terminalId"`
}

type HostSavedFile struct {
	Saved bool `json:"saved"`
}

type HostFileBytes struct {
	Data string `json:"data"`
	Kind string `json:"type"`
	Name string `json:"name"`
}

type HostAssetsDir struct {
	Path string `json:"path"`
}

type HostHex struct {
	Hex string `json:"hex"`
}

type UpdateManual string

const (
	UpdateManualDiskImage    UpdateManual = "diskImage"
	UpdateManualTranslocated UpdateManual = "translocated"
	UpdateManualReadOnly     UpdateManual = "readOnly"
	UpdateManualNoBuild      UpdateManual = "noBuild"
)

var AllUpdateManuals = []UpdateManual{
	UpdateManualDiskImage,
	UpdateManualTranslocated,
	UpdateManualReadOnly,
	UpdateManualNoBuild,
}

func ParseUpdateManual(s string) (UpdateManual, bool) {
	switch UpdateManual(s) {
	case UpdateManualDiskImage, UpdateManualTranslocated, UpdateManualReadOnly, UpdateManualNoBuild:
		return UpdateManual(s), true
	default:
		return "", false
	}
}

func (m *UpdateManual) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "UpdateManual", ParseUpdateManual, m)
}

type UpdateFailureKind string

const (
	UpdateFailureKindNetwork    UpdateFailureKind = "network"
	UpdateFailureKindRateLimit  UpdateFailureKind = "rateLimit"
	UpdateFailureKindIntegrity  UpdateFailureKind = "integrity"
	UpdateFailureKindSignature  UpdateFailureKind = "signature"
	UpdateFailureKindPermission UpdateFailureKind = "permission"
	UpdateFailureKindInstall    UpdateFailureKind = "install"
	UpdateFailureKindUnknown    UpdateFailureKind = "unknown"
)

var AllUpdateFailureKinds = []UpdateFailureKind{
	UpdateFailureKindNetwork,
	UpdateFailureKindRateLimit,
	UpdateFailureKindIntegrity,
	UpdateFailureKindSignature,
	UpdateFailureKindPermission,
	UpdateFailureKindInstall,
	UpdateFailureKindUnknown,
}

func ParseUpdateFailureKind(s string) (UpdateFailureKind, bool) {
	switch UpdateFailureKind(s) {
	case UpdateFailureKindNetwork,
		UpdateFailureKindRateLimit,
		UpdateFailureKindIntegrity,
		UpdateFailureKindSignature,
		UpdateFailureKindPermission,
		UpdateFailureKindInstall,
		UpdateFailureKindUnknown:
		return UpdateFailureKind(s), true
	default:
		return "", false
	}
}

func (k *UpdateFailureKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "UpdateFailureKind", ParseUpdateFailureKind, k)
}

type UpdateStateTag string

const (
	UpdateStateTagDisabled    UpdateStateTag = "disabled"
	UpdateStateTagIdle        UpdateStateTag = "idle"
	UpdateStateTagChecking    UpdateStateTag = "checking"
	UpdateStateTagDownloading UpdateStateTag = "downloading"
	UpdateStateTagVerifying   UpdateStateTag = "verifying"
	UpdateStateTagReady       UpdateStateTag = "ready"
	UpdateStateTagInstalling  UpdateStateTag = "installing"
	UpdateStateTagManual      UpdateStateTag = "manual"
	UpdateStateTagFailed      UpdateStateTag = "failed"
)

type UpdateStateDisabled struct {
	Version string `json:"version"`
}

type UpdateStateIdle struct {
	Version   string `json:"version"`
	CheckedAt *int64 `json:"checkedAt,omitempty"`
}

type UpdateStateChecking struct {
	Version string `json:"version"`
}

type UpdateStateDownloading struct {
	Version         string  `json:"version"`
	Next            string  `json:"next"`
	Percent         uint8   `json:"percent"`
	DownloadedBytes uint64  `json:"downloadedBytes"`
	TotalBytes      uint64  `json:"totalBytes"`
	SpeedBps        *uint64 `json:"speedBps,omitempty"`
}

type UpdateStateVerifying struct {
	Version string `json:"version"`
	Next    string `json:"next"`
}

type UpdateStateReady struct {
	Version string   `json:"version"`
	Next    string   `json:"next"`
	Notes   []string `json:"notes"`
	NewFarm bool     `json:"newFarm"`
	Page    string   `json:"page"`
}

type UpdateStateInstalling struct {
	Version string `json:"version"`
	Next    string `json:"next"`
}

type UpdateStateManual struct {
	Version string       `json:"version"`
	Next    string       `json:"next"`
	Why     UpdateManual `json:"why"`
	Page    string       `json:"page"`
}

type UpdateStateFailed struct {
	Version string             `json:"version"`
	Why     string             `json:"why"`
	Kind    *UpdateFailureKind `json:"kind,omitempty"`
	Page    *string            `json:"page,omitempty"`
}

// UpdateState is internally tagged by "_tag" (camelCase).
type UpdateState struct {
	Tag         UpdateStateTag
	Disabled    *UpdateStateDisabled
	Idle        *UpdateStateIdle
	Checking    *UpdateStateChecking
	Downloading *UpdateStateDownloading
	Verifying   *UpdateStateVerifying
	Ready       *UpdateStateReady
	Installing  *UpdateStateInstalling
	Manual      *UpdateStateManual
	Failed      *UpdateStateFailed
}

func (u UpdateState) MarshalJSON() ([]byte, error) {
	switch u.Tag {
	case UpdateStateTagDisabled:
		if u.Disabled == nil {
			return nil, fmt.Errorf("UpdateState(disabled): nil payload")
		}
		return json.Marshal(struct {
			Tag     UpdateStateTag `json:"_tag"`
			Version string         `json:"version"`
		}{Tag: u.Tag, Version: u.Disabled.Version})
	case UpdateStateTagIdle:
		if u.Idle == nil {
			return nil, fmt.Errorf("UpdateState(idle): nil payload")
		}
		return json.Marshal(struct {
			Tag       UpdateStateTag `json:"_tag"`
			Version   string         `json:"version"`
			CheckedAt *int64         `json:"checkedAt,omitempty"`
		}{Tag: u.Tag, Version: u.Idle.Version, CheckedAt: u.Idle.CheckedAt})
	case UpdateStateTagChecking:
		if u.Checking == nil {
			return nil, fmt.Errorf("UpdateState(checking): nil payload")
		}
		return json.Marshal(struct {
			Tag     UpdateStateTag `json:"_tag"`
			Version string         `json:"version"`
		}{Tag: u.Tag, Version: u.Checking.Version})
	case UpdateStateTagDownloading:
		if u.Downloading == nil {
			return nil, fmt.Errorf("UpdateState(downloading): nil payload")
		}
		return json.Marshal(struct {
			Tag             UpdateStateTag `json:"_tag"`
			Version         string         `json:"version"`
			Next            string         `json:"next"`
			Percent         uint8          `json:"percent"`
			DownloadedBytes uint64         `json:"downloadedBytes"`
			TotalBytes      uint64         `json:"totalBytes"`
			SpeedBps        *uint64        `json:"speedBps,omitempty"`
		}{
			Tag:             u.Tag,
			Version:         u.Downloading.Version,
			Next:            u.Downloading.Next,
			Percent:         u.Downloading.Percent,
			DownloadedBytes: u.Downloading.DownloadedBytes,
			TotalBytes:      u.Downloading.TotalBytes,
			SpeedBps:        u.Downloading.SpeedBps,
		})
	case UpdateStateTagVerifying:
		if u.Verifying == nil {
			return nil, fmt.Errorf("UpdateState(verifying): nil payload")
		}
		return json.Marshal(struct {
			Tag     UpdateStateTag `json:"_tag"`
			Version string         `json:"version"`
			Next    string         `json:"next"`
		}{Tag: u.Tag, Version: u.Verifying.Version, Next: u.Verifying.Next})
	case UpdateStateTagReady:
		if u.Ready == nil {
			return nil, fmt.Errorf("UpdateState(ready): nil payload")
		}
		return json.Marshal(struct {
			Tag     UpdateStateTag `json:"_tag"`
			Version string         `json:"version"`
			Next    string         `json:"next"`
			Notes   []string       `json:"notes"`
			NewFarm bool           `json:"newFarm"`
			Page    string         `json:"page"`
		}{
			Tag:     u.Tag,
			Version: u.Ready.Version,
			Next:    u.Ready.Next,
			Notes:   NonNilSlice(u.Ready.Notes),
			NewFarm: u.Ready.NewFarm,
			Page:    u.Ready.Page,
		})
	case UpdateStateTagInstalling:
		if u.Installing == nil {
			return nil, fmt.Errorf("UpdateState(installing): nil payload")
		}
		return json.Marshal(struct {
			Tag     UpdateStateTag `json:"_tag"`
			Version string         `json:"version"`
			Next    string         `json:"next"`
		}{Tag: u.Tag, Version: u.Installing.Version, Next: u.Installing.Next})
	case UpdateStateTagManual:
		if u.Manual == nil {
			return nil, fmt.Errorf("UpdateState(manual): nil payload")
		}
		return json.Marshal(struct {
			Tag     UpdateStateTag `json:"_tag"`
			Version string         `json:"version"`
			Next    string         `json:"next"`
			Why     UpdateManual   `json:"why"`
			Page    string         `json:"page"`
		}{Tag: u.Tag, Version: u.Manual.Version, Next: u.Manual.Next, Why: u.Manual.Why, Page: u.Manual.Page})
	case UpdateStateTagFailed:
		if u.Failed == nil {
			return nil, fmt.Errorf("UpdateState(failed): nil payload")
		}
		return json.Marshal(struct {
			Tag     UpdateStateTag     `json:"_tag"`
			Version string             `json:"version"`
			Why     string             `json:"why"`
			Kind    *UpdateFailureKind `json:"kind,omitempty"`
			Page    *string            `json:"page,omitempty"`
		}{Tag: u.Tag, Version: u.Failed.Version, Why: u.Failed.Why, Kind: u.Failed.Kind, Page: u.Failed.Page})
	default:
		return nil, fmt.Errorf("UpdateState: invalid _tag %q", u.Tag)
	}
}

func (u *UpdateState) UnmarshalJSON(data []byte) error {
	var tag struct {
		Tag UpdateStateTag `json:"_tag"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Tag {
	case UpdateStateTagDisabled:
		var v UpdateStateDisabled
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Disabled: &v}
		return nil
	case UpdateStateTagIdle:
		var v UpdateStateIdle
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Idle: &v}
		return nil
	case UpdateStateTagChecking:
		var v UpdateStateChecking
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Checking: &v}
		return nil
	case UpdateStateTagDownloading:
		var v UpdateStateDownloading
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Downloading: &v}
		return nil
	case UpdateStateTagVerifying:
		var v UpdateStateVerifying
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Verifying: &v}
		return nil
	case UpdateStateTagReady:
		var v UpdateStateReady
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Ready: &v}
		return nil
	case UpdateStateTagInstalling:
		var v UpdateStateInstalling
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Installing: &v}
		return nil
	case UpdateStateTagManual:
		var v UpdateStateManual
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Manual: &v}
		return nil
	case UpdateStateTagFailed:
		var v UpdateStateFailed
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*u = UpdateState{Tag: tag.Tag, Failed: &v}
		return nil
	default:
		return fmt.Errorf("UpdateState: invalid _tag %q", tag.Tag)
	}
}

type HostDevToolsVisibility struct {
	Visible bool `json:"visible"`
}

type HostInspectorFrame struct {
	Inspecting bool                  `json:"inspecting"`
	Selection  *VdpUiInspectAtResult `json:"selection"`
}

type HostFarmKey string

const (
	HostFarmKeyDown HostFarmKey = "down"
	HostFarmKeyX    HostFarmKey = "x"
)

var AllHostFarmKeys = []HostFarmKey{HostFarmKeyDown, HostFarmKeyX}

func ParseHostFarmKey(s string) (HostFarmKey, bool) {
	switch HostFarmKey(s) {
	case HostFarmKeyDown, HostFarmKeyX:
		return HostFarmKey(s), true
	default:
		return "", false
	}
}

func (k *HostFarmKey) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "HostFarmKey", ParseHostFarmKey, k)
}

// ---------------------------------------------------------------------------
// HostOp (adjacently tagged: { "op": "host.*", "payload"?: ... })
// ---------------------------------------------------------------------------

type HostOpName string

const (
	HostOpInfo             HostOpName = "host.info"
	HostOpUpdateState      HostOpName = "host.updateState"
	HostOpUpdateCheck      HostOpName = "host.updateCheck"
	HostOpUpdateInstall    HostOpName = "host.updateInstall"
	HostOpCliState         HostOpName = "host.cliState"
	HostOpCliInstall       HostOpName = "host.cliInstall"
	HostOpCliRemove        HostOpName = "host.cliRemove"
	HostOpCliReplace       HostOpName = "host.cliReplace"
	HostOpFont             HostOpName = "host.font"
	HostOpNotify           HostOpName = "host.notify"
	HostOpTray             HostOpName = "host.tray"
	HostOpLocale           HostOpName = "host.locale"
	HostOpReveal           HostOpName = "host.reveal"
	HostOpTheme            HostOpName = "host.theme"
	HostOpMotion           HostOpName = "host.motion"
	HostOpIsland           HostOpName = "host.island"
	HostOpOpenTerminal     HostOpName = "host.openTerminal"
	HostOpOpenUrl          HostOpName = "host.openUrl"
	HostOpOpenFile         HostOpName = "host.openFile"
	HostOpPickFile         HostOpName = "host.pickFile"
	HostOpPickFolder       HostOpName = "host.pickFolder"
	HostOpSaveFile         HostOpName = "host.saveFile"
	HostOpSpeechState      HostOpName = "host.speechState"
	HostOpSpeechStart      HostOpName = "host.speechStart"
	HostOpSpeechStop       HostOpName = "host.speechStop"
	HostOpAsrState         HostOpName = "host.asrState"
	HostOpAsrStart         HostOpName = "host.asrStart"
	HostOpAsrStop          HostOpName = "host.asrStop"
	HostOpVoiceState       HostOpName = "host.voiceState"
	HostOpVoiceStart       HostOpName = "host.voiceStart"
	HostOpVoiceStop        HostOpName = "host.voiceStop"
	HostOpVoiceMute        HostOpName = "host.voiceMute"
	HostOpVoiceSay         HostOpName = "host.voiceSay"
	HostOpPlayAudio        HostOpName = "host.playAudio"
	HostOpPlaySound        HostOpName = "host.playSound"
	HostOpStopAudio        HostOpName = "host.stopAudio"
	HostOpReadFile         HostOpName = "host.readFile"
	HostOpAssetsDir        HostOpName = "host.assetsDir"
	HostOpSha256           HostOpName = "host.sha256"
	HostOpRandomBytes      HostOpName = "host.randomBytes"
	HostOpQr               HostOpName = "host.qr"
	HostOpAppletList       HostOpName = "host.appletList"
	HostOpAppletInstall    HostOpName = "host.appletInstall"
	HostOpAppletUninstall  HostOpName = "host.appletUninstall"
	HostOpAppletOpen       HostOpName = "host.appletOpen"
	HostOpCaptureWebView   HostOpName = "host.captureWebView"
	HostOpVdpDiscover      HostOpName = "host.vdpDiscover"
	HostOpVdpCall          HostOpName = "host.vdpCall"
	HostOpCodeCommitFiles  HostOpName = "host.codeCommitFiles"
	HostOpCodeSearchFiles  HostOpName = "host.codeSearchFiles"
	HostOpVideoDefaultRoot HostOpName = "host.videoDefaultRoot"
	HostOpVideoScan        HostOpName = "host.videoScan"
	HostOpVideoInit        HostOpName = "host.videoInit"
	HostOpVideoReadFile    HostOpName = "host.videoReadFile"
	HostOpVideoWriteFile   HostOpName = "host.videoWriteFile"
	HostOpVideoExportFrame HostOpName = "host.videoExportFrame"
	HostOpVideoExportMp4   HostOpName = "host.videoExportMp4"
)

// HostOp represents every host.* bridge call answered by the native shell, decoded once at the boundary.
type HostOp struct {
	Op               HostOpName
	Font             *HostFontPayload
	Notify           *HostNotifyPayload
	Tray             *HostTrayPayload
	Locale           *Locale
	Reveal           *string
	Theme            *HostThemeChoice
	Motion           *HostMotionChoice
	Island           *HostIslandPayload
	OpenTerminal     *HostOpenTerminalPayload
	OpenUrl          *HostOpenUrlPayload
	OpenFile         *HostOpenFilePayload
	SaveFile         *HostSaveFilePayload
	IdPayload        *HostIdPayload // SpeechState/Start/Stop, AsrState/Start/Stop, VoiceState/Start/Stop
	VoiceMute        *HostVoiceMutePayload
	VoiceSay         *HostVoiceSayPayload
	PlayAudio        *HostPlayAudioPayload
	PlaySound        *HostPlaySoundPayload
	ReadFile         *HostReadFilePayload
	Sha256           *HostSha256Payload
	RandomBytes      *HostRandomBytesPayload
	Qr               *HostQrPayload
	AppletInstall    *HostAppletInstallPayload
	AppletId         *HostAppletIdPayload // AppletUninstall, AppletOpen
	CaptureWebView   *HostCaptureWebViewPayload
	VdpDiscover      *HostVdpDiscoverPayload
	VdpCall          *HostVdpCallPayload
	CodeCommitFiles  *HostCodeCommitFilesPayload
	CodeSearchFiles  *HostCodeSearchFilesPayload
	VideoScan        *HostVideoScanPayload
	VideoInit        *HostVideoInitPayload
	VideoReadFile    *HostVideoReadFilePayload
	VideoWriteFile   *HostVideoWriteFilePayload
	VideoExportFrame *HostVideoExportFramePayload
	VideoExportMp4   *HostVideoExportMp4Payload
}

// IsKnownHostOp reports whether op is a registered host.* endpoint in HostEndpoints.
func IsKnownHostOp(op string) bool {
	_, ok := HostEndpoint(op)
	return ok
}

func (o HostOp) OpName() string { return string(o.Op) }

func (o HostOp) MarshalJSON() ([]byte, error) {
	marshalUnit := func() ([]byte, error) {
		return json.Marshal(struct {
			Op HostOpName `json:"op"`
		}{Op: o.Op})
	}
	marshalWith := func(payload any) ([]byte, error) {
		return json.Marshal(struct {
			Op      HostOpName `json:"op"`
			Payload any        `json:"payload"`
		}{Op: o.Op, Payload: payload})
	}
	switch o.Op {
	case HostOpInfo, HostOpUpdateState, HostOpUpdateCheck, HostOpUpdateInstall,
		HostOpCliState, HostOpCliInstall, HostOpCliRemove, HostOpCliReplace,
		HostOpPickFile, HostOpPickFolder, HostOpStopAudio, HostOpAssetsDir,
		HostOpAppletList, HostOpVideoDefaultRoot:
		return marshalUnit()
	case HostOpFont:
		if o.Font == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.Font)
	case HostOpNotify:
		if o.Notify == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.Notify)
	case HostOpTray:
		if o.Tray == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.Tray)
	case HostOpLocale:
		if o.Locale == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(*o.Locale)
	case HostOpReveal:
		if o.Reveal == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(*o.Reveal)
	case HostOpTheme:
		if o.Theme == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(*o.Theme)
	case HostOpMotion:
		if o.Motion == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(*o.Motion)
	case HostOpIsland:
		if o.Island == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.Island)
	case HostOpOpenTerminal:
		if o.OpenTerminal == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.OpenTerminal)
	case HostOpOpenUrl:
		if o.OpenUrl == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.OpenUrl)
	case HostOpOpenFile:
		if o.OpenFile == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.OpenFile)
	case HostOpSaveFile:
		if o.SaveFile == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.SaveFile)
	case HostOpSpeechState, HostOpSpeechStart, HostOpSpeechStop,
		HostOpAsrState, HostOpAsrStart, HostOpAsrStop,
		HostOpVoiceState, HostOpVoiceStart, HostOpVoiceStop:
		if o.IdPayload == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.IdPayload)
	case HostOpVoiceMute:
		if o.VoiceMute == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VoiceMute)
	case HostOpVoiceSay:
		if o.VoiceSay == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VoiceSay)
	case HostOpPlayAudio:
		if o.PlayAudio == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.PlayAudio)
	case HostOpPlaySound:
		if o.PlaySound == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.PlaySound)
	case HostOpReadFile:
		if o.ReadFile == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.ReadFile)
	case HostOpSha256:
		if o.Sha256 == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.Sha256)
	case HostOpRandomBytes:
		if o.RandomBytes == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.RandomBytes)
	case HostOpQr:
		if o.Qr == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.Qr)
	case HostOpAppletInstall:
		if o.AppletInstall == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.AppletInstall)
	case HostOpAppletUninstall, HostOpAppletOpen:
		if o.AppletId == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.AppletId)
	case HostOpCaptureWebView:
		if o.CaptureWebView == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.CaptureWebView)
	case HostOpVdpDiscover:
		if o.VdpDiscover == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VdpDiscover)
	case HostOpVdpCall:
		if o.VdpCall == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VdpCall)
	case HostOpCodeCommitFiles:
		if o.CodeCommitFiles == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.CodeCommitFiles)
	case HostOpCodeSearchFiles:
		if o.CodeSearchFiles == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.CodeSearchFiles)
	case HostOpVideoScan:
		if o.VideoScan == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VideoScan)
	case HostOpVideoInit:
		if o.VideoInit == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VideoInit)
	case HostOpVideoReadFile:
		if o.VideoReadFile == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VideoReadFile)
	case HostOpVideoWriteFile:
		if o.VideoWriteFile == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VideoWriteFile)
	case HostOpVideoExportFrame:
		if o.VideoExportFrame == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VideoExportFrame)
	case HostOpVideoExportMp4:
		if o.VideoExportMp4 == nil {
			return nil, fmt.Errorf("HostOp(%s): nil payload", o.Op)
		}
		return marshalWith(o.VideoExportMp4)
	default:
		return nil, fmt.Errorf("HostOp: invalid op %q", o.Op)
	}
}

func (o *HostOp) UnmarshalJSON(data []byte) error {
	var env struct {
		Op      string          `json:"op"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return err
	}
	decoded, err := HostOpFromWire(env.Op, env.Payload)
	if err != nil {
		return err
	}
	*o = decoded
	return nil
}

type HostOpDecodeErrorKind string

const (
	HostOpDecodeErrorUnknownOp         HostOpDecodeErrorKind = "unknownOp"
	HostOpDecodeErrorUnexpectedPayload HostOpDecodeErrorKind = "unexpectedPayload"
	HostOpDecodeErrorInvalidPayload    HostOpDecodeErrorKind = "invalidPayload"
)

// HostOpDecodeError is the typed decode error returned by HostOpFromWire.
type HostOpDecodeError struct {
	Kind    HostOpDecodeErrorKind
	Op      string
	Message string
}

func (e *HostOpDecodeError) Error() string {
	switch e.Kind {
	case HostOpDecodeErrorUnknownOp:
		return fmt.Sprintf("the host has no op %s", e.Op)
	case HostOpDecodeErrorUnexpectedPayload:
		return fmt.Sprintf("%s takes no payload", e.Op)
	default:
		return e.Message
	}
}

// HostOpFromWire decodes a host.* op name and raw JSON payload into a typed HostOp.
func HostOpFromWire(op string, payload json.RawMessage) (HostOp, error) {
	expectEmpty := func() error {
		if isEmptyOrNullJSONObject(payload) {
			return nil
		}
		return &HostOpDecodeError{Kind: HostOpDecodeErrorUnexpectedPayload, Op: op}
	}
	optObj := func() []byte {
		if isNullJSON(payload) {
			return []byte("{}")
		}
		return payload
	}
	decodeWith := func(label string, raw []byte, dst any) error {
		if len(bytes.TrimSpace(raw)) == 0 {
			raw = []byte("null")
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			msg := err.Error()
			if label != "" {
				msg = fmt.Sprintf("%s: %s", label, msg)
			}
			return &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: msg}
		}
		return nil
	}
	decodeMsg := func(msg string, raw []byte, dst any) error {
		if len(bytes.TrimSpace(raw)) == 0 {
			raw = []byte("null")
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			return &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: msg}
		}
		return nil
	}

	switch HostOpName(op) {
	case HostOpInfo, HostOpUpdateState, HostOpUpdateCheck, HostOpUpdateInstall,
		HostOpCliState, HostOpCliInstall, HostOpCliRemove, HostOpCliReplace,
		HostOpPickFile, HostOpPickFolder, HostOpStopAudio, HostOpAssetsDir,
		HostOpAppletList, HostOpVideoDefaultRoot:
		if err := expectEmpty(); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpName(op)}, nil
	case HostOpFont:
		var v HostFontPayload
		if err := decodeWith("font", optObj(), &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpFont, Font: &v}, nil
	case HostOpNotify:
		var v HostNotifyPayload
		if err := decodeWith("notify", optObj(), &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpNotify, Notify: &v}, nil
	case HostOpTray:
		var raw struct {
			Title *string   `json:"title"`
			Lines *[]string `json:"lines"`
		}
		if err := decodeWith("", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Title == nil || raw.Lines == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "missing title or lines"}
		}
		return HostOp{Op: HostOpTray, Tray: &HostTrayPayload{Title: *raw.Title, Lines: *raw.Lines}}, nil
	case HostOpLocale:
		var v Locale
		if err := decodeMsg("locale is zh or en", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpLocale, Locale: &v}, nil
	case HostOpReveal:
		var v string
		if err := decodeMsg("reveal takes an absolute path", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpReveal, Reveal: &v}, nil
	case HostOpTheme:
		var v HostThemeChoice
		if err := decodeMsg("theme is light, dark or system", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpTheme, Theme: &v}, nil
	case HostOpMotion:
		var v HostMotionChoice
		if err := decodeMsg("motion is off, on or system", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpMotion, Motion: &v}, nil
	case HostOpIsland:
		if isNullJSON(payload) {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "island: expected object"}
		}
		var v HostIslandPayload
		if err := decodeWith("island", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpIsland, Island: &v}, nil
	case HostOpOpenTerminal:
		var raw struct {
			Cwd     *string `json:"cwd"`
			Title   *string `json:"title"`
			Command *string `json:"command"`
		}
		if err := decodeWith("openTerminal", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Cwd == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "openTerminal: missing field cwd"}
		}
		return HostOp{Op: HostOpOpenTerminal, OpenTerminal: &HostOpenTerminalPayload{Cwd: *raw.Cwd, Title: raw.Title, Command: raw.Command}}, nil
	case HostOpOpenUrl:
		var raw struct {
			Url *string `json:"url"`
		}
		if err := decodeWith("openUrl", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Url == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "openUrl: missing field url"}
		}
		return HostOp{Op: HostOpOpenUrl, OpenUrl: &HostOpenUrlPayload{Url: *raw.Url}}, nil
	case HostOpOpenFile:
		var raw struct {
			Path     *string `json:"path"`
			Worktree *string `json:"worktree"`
		}
		if err := decodeWith("openFile", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Path == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "openFile: missing field path"}
		}
		return HostOp{Op: HostOpOpenFile, OpenFile: &HostOpenFilePayload{Path: *raw.Path, Worktree: raw.Worktree}}, nil
	case HostOpSaveFile:
		var raw struct {
			Path *string `json:"path"`
			Name *string `json:"name"`
		}
		if err := decodeWith("saveFile", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Path == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "saveFile: missing field path"}
		}
		return HostOp{Op: HostOpSaveFile, SaveFile: &HostSaveFilePayload{Path: *raw.Path, Name: raw.Name}}, nil
	case HostOpSpeechState, HostOpSpeechStart, HostOpSpeechStop,
		HostOpAsrState, HostOpAsrStart, HostOpAsrStop,
		HostOpVoiceState, HostOpVoiceStart, HostOpVoiceStop:
		label := op[len("host."):]
		var v HostIdPayload
		if err := decodeWith(label, optObj(), &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpName(op), IdPayload: &v}, nil
	case HostOpVoiceMute:
		var raw struct {
			ID    *string `json:"id"`
			Muted *bool   `json:"muted"`
		}
		if err := decodeMsg("voiceMute requires a boolean muted value", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Muted == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "voiceMute requires a boolean muted value"}
		}
		return HostOp{Op: HostOpVoiceMute, VoiceMute: &HostVoiceMutePayload{ID: raw.ID, Muted: *raw.Muted}}, nil
	case HostOpVoiceSay:
		var raw struct {
			ID   *string `json:"id"`
			Text *string `json:"text"`
		}
		if err := decodeMsg("voiceSay requires a text value", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Text == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "voiceSay requires a text value"}
		}
		return HostOp{Op: HostOpVoiceSay, VoiceSay: &HostVoiceSayPayload{ID: raw.ID, Text: *raw.Text}}, nil
	case HostOpPlayAudio:
		var raw struct {
			Path     *string  `json:"path"`
			Position *float64 `json:"position"`
		}
		if err := decodeMsg("playAudio requires a file path", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Path == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "playAudio requires a file path"}
		}
		return HostOp{Op: HostOpPlayAudio, PlayAudio: &HostPlayAudioPayload{Path: *raw.Path, Position: raw.Position}}, nil
	case HostOpPlaySound:
		var v HostPlaySoundPayload
		if err := decodeWith("playSound", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpPlaySound, PlaySound: &v}, nil
	case HostOpReadFile:
		var raw struct {
			Path *string `json:"path"`
		}
		if err := decodeWith("readFile", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Path == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "readFile: missing field path"}
		}
		return HostOp{Op: HostOpReadFile, ReadFile: &HostReadFilePayload{Path: *raw.Path}}, nil
	case HostOpSha256:
		var v HostSha256Payload
		if err := decodeWith("sha256", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpSha256, Sha256: &v}, nil
	case HostOpRandomBytes:
		var v HostRandomBytesPayload
		if err := decodeWith("randomBytes", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpRandomBytes, RandomBytes: &v}, nil
	case HostOpQr:
		var v HostQrPayload
		if err := decodeWith("qr", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpQr, Qr: &v}, nil
	case HostOpAppletInstall:
		var v HostAppletInstallPayload
		if err := decodeWith("appletInstall", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpAppletInstall, AppletInstall: &v}, nil
	case HostOpAppletUninstall:
		var v HostAppletIdPayload
		if err := decodeWith("appletUninstall", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpAppletUninstall, AppletId: &v}, nil
	case HostOpAppletOpen:
		var v HostAppletIdPayload
		if err := decodeWith("appletOpen", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpAppletOpen, AppletId: &v}, nil
	case HostOpCaptureWebView:
		var v HostCaptureWebViewPayload
		if err := decodeWith("captureWebView", optObj(), &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpCaptureWebView, CaptureWebView: &v}, nil
	case HostOpVdpDiscover:
		var v HostVdpDiscoverPayload
		if err := decodeWith("vdpDiscover", optObj(), &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpVdpDiscover, VdpDiscover: &v}, nil
	case HostOpVdpCall:
		var v HostVdpCallPayload
		if err := decodeWith("vdpCall", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpVdpCall, VdpCall: &v}, nil
	case HostOpCodeCommitFiles:
		var raw struct {
			CommitId *string `json:"commitId"`
		}
		if err := decodeWith("codeCommitFiles", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.CommitId == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "codeCommitFiles: missing field commitId"}
		}
		return HostOp{Op: HostOpCodeCommitFiles, CodeCommitFiles: &HostCodeCommitFilesPayload{CommitId: *raw.CommitId}}, nil
	case HostOpCodeSearchFiles:
		var raw struct {
			Query *string `json:"query"`
		}
		if err := decodeWith("codeSearchFiles", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Query == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "codeSearchFiles: missing field query"}
		}
		return HostOp{Op: HostOpCodeSearchFiles, CodeSearchFiles: &HostCodeSearchFilesPayload{Query: *raw.Query}}, nil
	case HostOpVideoScan:
		var raw struct {
			Root *string `json:"root"`
		}
		if err := decodeWith("videoScan", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Root == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "videoScan: missing field root"}
		}
		return HostOp{Op: HostOpVideoScan, VideoScan: &HostVideoScanPayload{Root: *raw.Root}}, nil
	case HostOpVideoInit:
		var v HostVideoInitPayload
		if err := decodeWith("videoInit", payload, &v); err != nil {
			return HostOp{}, err
		}
		return HostOp{Op: HostOpVideoInit, VideoInit: &v}, nil
	case HostOpVideoReadFile:
		var raw struct {
			Root *string `json:"root"`
			Path *string `json:"path"`
		}
		if err := decodeWith("videoReadFile", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Root == nil || raw.Path == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "videoReadFile: missing root or path"}
		}
		return HostOp{Op: HostOpVideoReadFile, VideoReadFile: &HostVideoReadFilePayload{Root: *raw.Root, Path: *raw.Path}}, nil
	case HostOpVideoWriteFile:
		var raw struct {
			Root    *string `json:"root"`
			Path    *string `json:"path"`
			Content *string `json:"content"`
		}
		if err := decodeWith("videoWriteFile", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Root == nil || raw.Path == nil || raw.Content == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "videoWriteFile: missing root, path, or content"}
		}
		return HostOp{Op: HostOpVideoWriteFile, VideoWriteFile: &HostVideoWriteFilePayload{Root: *raw.Root, Path: *raw.Path, Content: *raw.Content}}, nil
	case HostOpVideoExportFrame:
		var raw struct {
			Root     *string  `json:"root"`
			Entry    *string  `json:"entry"`
			TimeSecs *float64 `json:"timeSecs"`
			Dark     bool     `json:"dark"`
			OutPath  *string  `json:"outPath"`
		}
		if err := decodeWith("videoExportFrame", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Root == nil || raw.Entry == nil || raw.TimeSecs == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "videoExportFrame: missing root, entry, or timeSecs"}
		}
		return HostOp{Op: HostOpVideoExportFrame, VideoExportFrame: &HostVideoExportFramePayload{
			Root: *raw.Root, Entry: *raw.Entry, TimeSecs: *raw.TimeSecs, Dark: raw.Dark, OutPath: raw.OutPath,
		}}, nil
	case HostOpVideoExportMp4:
		var raw struct {
			Root    *string  `json:"root"`
			Entry   *string  `json:"entry"`
			Fps     *float64 `json:"fps"`
			Width   *uint32  `json:"width"`
			Height  *uint32  `json:"height"`
			Dark    bool     `json:"dark"`
			OutPath *string  `json:"outPath"`
		}
		if err := decodeWith("videoExportMp4", payload, &raw); err != nil {
			return HostOp{}, err
		}
		if raw.Root == nil {
			return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorInvalidPayload, Message: "videoExportMp4: missing field root"}
		}
		return HostOp{Op: HostOpVideoExportMp4, VideoExportMp4: &HostVideoExportMp4Payload{
			Root: *raw.Root, Entry: raw.Entry, Fps: raw.Fps, Width: raw.Width, Height: raw.Height, Dark: raw.Dark, OutPath: raw.OutPath,
		}}, nil
	default:
		return HostOp{}, &HostOpDecodeError{Kind: HostOpDecodeErrorUnknownOp, Op: op}
	}
}
