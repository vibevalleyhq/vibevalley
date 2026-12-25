package agents

import (
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// CapabilityTag is one localized capability badge shown on an agent card.
type CapabilityTag struct {
	Label string
	Tone  design.TagTone
}

// Page owns UI state, editors, and template adoption state for `/agents` on the main UI thread.
type Page struct {
	rev                  *myui.Signal[uint64]
	loadStatus           state.AsyncStatus
	hasProbedModels      bool
	lastSessionsSeq      int64
	agents               []protocol.Agent
	templates            []protocol.AgentTemplate
	runtimes             []protocol.RuntimeInfo
	refreshingRuntimes   map[string]bool
	roleFilter           string // "all" | "orchestrator" | "worker"
	Search               *myui.Signal[string]
	showUnavailable      bool
	templatesOpen        bool
	templateCategory     string // "all" | "engineering" | "product" | "research" | "orchestration"
	selectedAgentID      string
	editDraft            *state.Draft[agentEditDraft]
	editName             *myui.Signal[string]
	editCode             *myui.Signal[string]
	editDuty             *myui.Signal[string]
	editModel            *myui.Signal[string]
	editWorkdir          *myui.Signal[string]
	editPersona          *myui.Signal[string]
	EvalWantInput        *myui.Signal[string]
	IssueCommentInput    *myui.Signal[string]
	activeSessionByAgent map[string]string
	confirmDeleteAgentID string
	lastActionNotice     string
	lastActionIsErr      bool
	createRole           string // "" | "orchestrator" | "worker"
	createName           *myui.Signal[string]
	createDuty           *myui.Signal[string]
	createRuntime        string
	adoptedCount         int
	installingAgentIDs   map[string]bool
	installingTemplates  map[string]bool
	highlightedAgentID   string
	memory               *agentMemoryState
}

// New constructs an Agents page with initialized filter and editor signals.
func New() *Page {
	return newPage()
}

// CapabilityLabels derives localized capability badges for ag.
func CapabilityLabels(zh bool, ag protocol.Agent) []CapabilityTag {
	return capabilityLabels(zh, ag)
}
