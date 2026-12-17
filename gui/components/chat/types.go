// Package chat provides reusable, domain-agnostic ChatUI visual components,
// formatters, and view-models built on gui/design and gui/widgets.
// Macroscopic views in gui/pages and gui/mobile assemble these components and
// supply protocol/RPC callbacks.
package chat

import (
	"strings"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

// ErrorKind categorizes agent runtime failures for retry UX.
type ErrorKind string

const (
	ErrorNetwork   ErrorKind = "network"
	ErrorModel     ErrorKind = "model"
	ErrorRateLimit ErrorKind = "rate_limit"
	ErrorQuota     ErrorKind = "quota"
	ErrorBusy      ErrorKind = "busy"
	ErrorOther     ErrorKind = "other"
)

// MachineOption describes an execution host (local or registered remote machine)
// selectable in the ChatUI composer.
type MachineOption struct {
	ID       string
	Name     string
	Platform string
	Status   string
	Runtimes int
	Local    bool
	Online   bool
}

// SlashAction is a built-in client-handled `/` command in Composer.
type SlashAction string

const (
	SlashActionCompact SlashAction = "compact"
	SlashActionClear   SlashAction = "clear"
	SlashActionModel   SlashAction = "model"
	SlashActionPlan    SlashAction = "plan"
	SlashActionStop    SlashAction = "stop"
	SlashActionEffort  SlashAction = "effort"
	SlashActionReview  SlashAction = "review"
	SlashActionCrew    SlashAction = "crew"
)

// SlashCommandInput is an external session-provided slash command descriptor.
type SlashCommandInput struct {
	Name         string
	Description  string
	ArgumentHint string
}

// SlashItem describes one command row in SlashMenu.
type SlashItem struct {
	Name         string
	Description  string
	ArgumentHint string
	Action       SlashAction
}

// MentionFileBadge classifies `@` mention priority badges.
type MentionFileBadge string

const (
	MentionBadgeNone     MentionFileBadge = ""
	MentionBadgeActive   MentionFileBadge = "active"
	MentionBadgeOpen     MentionFileBadge = "open"
	MentionBadgeModified MentionFileBadge = "modified"
	MentionBadgeAgent    MentionFileBadge = "agent"
)

// MentionFileItem represents a workspace file or agent selectable via `@`.
type MentionFileItem struct {
	Path  string
	Name  string
	Badge MentionFileBadge
	Kind  string // "file" | "agent"
}

// MentionTabHint carries open workspace tab info for `@` mention prioritization.
type MentionTabHint struct {
	Title  string
	Active bool
	Kind   string
}

// GitChangeItem describes a modified/added/deleted workspace file for `@` mention ranking.
type GitChangeItem struct {
	Path    string
	Status  string
	Added   int
	Removed int
	Staged  bool
}

// HashRefItem represents an `#issue` or `[[note:...]]` reference selectable via `#`.
type HashRefItem struct {
	Key      string
	Kind     string // "issue" | "note"
	Token    string
	Title    string
	Subtitle string
}

// DraftInlinePart represents a parsed `/skill`, `@file`, `#issue`, or `[[note]]` chip.
type DraftInlinePart struct {
	Key     string
	Kind    string // "skill" | "file" | "issue" | "note"
	Token   string
	Label   string
	Path    string
	IsImage bool
	IsDir   bool
}

// PastedSnippet represents a smart-pasted code block, stack trace, or PR/Issue link chip.
type PastedSnippet struct {
	ID       string
	Kind     string // "code" | "stack" | "link"
	Title    string
	Preview  string
	Content  string
	URL      string
	Lines    int
	Expanded bool
}

// TodoItem represents one step in a checklist (`update_steps` / `TodoWrite`).
type TodoItem struct {
	Title  string `json:"title"`
	Status string `json:"status"` // "pending" | "in_progress" | "done" | "failed" | "skipped"
}

// TodoChecklist holds the latest extracted checklist from tool calls.
type TodoChecklist struct {
	Seq             int64
	Steps           []TodoItem
	DoneCount       int
	InProgressCount int
	FailedCount     int
	TotalCount      int
	ActiveStep      *TodoItem
}

// TelemetrySummary aggregates context usage, token breakdown, and cost.
type TelemetrySummary struct {
	Turns          int
	ContextUsed    int64
	ContextWindow  int64
	ContextPct     int
	CacheHitPct    int
	CachedRead     int64
	UncachedInput  int64
	Output         int64
	Reasoning      int64
	TotalCostMicro int64
	LastCostMicro  int64
}

// TurnAnchor represents one user prompt turn for the right-edge TurnNavigator.
type TurnAnchor struct {
	Index      int
	Seq        int64
	Preview    string
	Time       int64
	EntryIndex int
}

// StarterCard is one context-aware empty-conversation starter card.
type StarterCard struct {
	Icon   string
	Title  string
	Prompt string
}

// NextStepSuggestion is a lightweight follow-up intent pill shown after a settled turn.
type NextStepSuggestion struct {
	ID     string
	Icon   string
	Label  string
	Action string
	Prompt string
}

// DetectedCodeBlock represents an actionable fenced code block inside an assistant message.
type DetectedCodeBlock struct {
	Index        int
	Lang         string
	Code         string
	FilePathHint string
}

// OutputFileLocation is a clickable `file:line` reference parsed from tool output.
type OutputFileLocation struct {
	Path  string
	Line  int
	Label string
}

// BoardToken is a parsed inline token inside a SwarmPanel board message.
type BoardToken struct {
	Kind  string // "text" | "mention" | "seq" | "tag"
	Value string
}

// ToolPreviewKind classifies tool call rows and expanded previews.
type ToolPreviewKind string

const (
	ToolPreviewControl  ToolPreviewKind = "control"
	ToolPreviewBash     ToolPreviewKind = "bash"
	ToolPreviewRead     ToolPreviewKind = "read"
	ToolPreviewEdit     ToolPreviewKind = "edit"
	ToolPreviewSearch   ToolPreviewKind = "search"
	ToolPreviewWeb      ToolPreviewKind = "web"
	ToolPreviewMCP      ToolPreviewKind = "mcp"
	ToolPreviewSubagent ToolPreviewKind = "subagent"
	ToolPreviewTodo     ToolPreviewKind = "todo"
	ToolPreviewOther    ToolPreviewKind = "other"
)

// SearchMatchLine is one parsed match line inside a grouped search result.
type SearchMatchLine struct {
	Line int
	Text string
}

// SearchMatchGroup groups search matches by file path.
type SearchMatchGroup struct {
	FilePath string
	Matches  []SearchMatchLine
}

// WebSourceItem represents a parsed web source citation card.
type WebSourceItem struct {
	Title   string
	URL     string
	Domain  string
	Snippet string
}

// ToolParamKV is one structured key/value parameter extracted from JSON tool input.
type ToolParamKV struct {
	Key    string
	Value  string
	IsPath bool
	IsURL  bool
	Long   bool
}

// ToolPreviewData is the structured model for a tool call row and its expanded preview.
type ToolPreviewData struct {
	Kind             ToolPreviewKind
	ToolName         string
	Title            string
	Subtitle         string
	Description      string
	Command          string
	Cwd              string
	ExitCode         *int
	FilePath         string
	StartLine        int
	EndLine          int
	LineRange        string
	Language         string
	OldText          string
	NewText          string
	IsWrite          bool
	IsDelete         bool
	WriteContent     string
	DiffLines        []widgets.DiffLine
	Added            int
	Removed          int
	SearchDir        string
	SearchGlob       string
	SearchGroups     []SearchMatchGroup
	SearchMatchCount int
	WebURL           string
	WebDomain        string
	WebSources       []WebSourceItem
	TodoItems        []TodoItem
	TodoDone         int
	TodoTotal        int
	TodoActiveTitle  string
	SubagentRole     string
	SubagentModel    string
	SubagentPrompt   string
	Params           []ToolParamKV
	Output           string
	OutputLines      int
	StreamingBytes   int
	Failed           bool
}

// ToolStepInput carries raw tool-call attributes for BuildToolPreview without protocol coupling.
type ToolStepInput struct {
	Seq        int64
	Revision   int64
	Tool       string
	Action     string
	ActionText string
	Input      string
	Output     string
	Text       string
	ThreadID   string
	Server     string
	Ok         *bool
	Meta       *sessionmodel.ToolMeta
}

// ChildStep represents one subagent or swarm member transcript step.
type ChildStep struct {
	StepIndex    int64
	Kind         string
	Content      string
	Error        string
	HasTokens    bool
	InputTokens  int64
	OutputTokens int64
}

// AttachmentView represents an image, document, or file attachment rendered in a user bubble or composer.
type AttachmentView struct {
	ID         string
	Name       string
	Mime       string
	Size       int64
	IsDocument bool
	Image      myui.ImageSource
	RawBytes   []byte
	Copied     bool
}

// OptimisticMessage is an in-flight or failed optimistic user message bubble.
type OptimisticMessage struct {
	Unconfirmed bool
	LocalID     string
	SessionID   string
	Text        string
	Attachments []string
	Failed      bool
	ErrMsg      string
}

// PermissionDecision identifies the user's choice on a permission prompt.
type PermissionDecision string

const (
	PermissionAllowOnce   PermissionDecision = "allowOnce"
	PermissionAllowAlways PermissionDecision = "allowAlways"
	PermissionDeny        PermissionDecision = "deny"
)

// SessionPermMode identifies a selectable session permission mode in the composer menu.
type SessionPermMode string

const (
	SessionPermModeBypass      SessionPermMode = "bypass"
	SessionPermModeAcceptEdits SessionPermMode = "acceptEdits"
	SessionPermModeAsk         SessionPermMode = "ask"
	SessionPermModePlan        SessionPermMode = "plan"
)

// OptimisticPermNotice is a transient status row shown while a permission decision settles.
type OptimisticPermNotice struct {
	RequestID string
	Tool      string
	Decision  PermissionDecision
}

// PromptSignalKind discriminates pending prompt input signals without magic string concatenation.
type PromptSignalKind uint8

const (
	PromptSigPlan PromptSignalKind = iota + 1
	PromptSigPermDeny
	PromptSigInteraction
	PromptSigInteractionQuestion
)

// PromptSignalKey uniquely identifies a pending prompt input signal as a comparable value-object struct.
type PromptSignalKey struct {
	Kind       PromptSignalKind
	RequestID  string
	QuestionID string
}

// PromptOption is one selectable option inside an InteractionCard.
type PromptOption struct {
	ID          string
	Label       string
	Description string
	Warning     string
}

// PermissionPrompt describes a pending tool or plan approval card.
type PermissionPrompt struct {
	RequestID    string
	Tool         string
	Summary      string
	Input        string
	Plan         string
	FallbackText string
}

// InteractionPrompt describes a pending ask-user question card (`userQuestions: "host"`).
type InteractionPrompt struct {
	RequestID   string
	Header      string
	Question    string
	MultiSelect bool
	AllowCustom bool
	Secret      bool
	Options     []PromptOption
	Questions   []PromptQuestionItem
}

// PendingPrompt is one queued prompt in PromptDock.
type PendingPrompt struct {
	RequestID   string
	Permission  *PermissionPrompt
	Interaction *InteractionPrompt
}

// IsPlan reports whether this pending prompt is a plan-review proposal.
func (p PendingPrompt) IsPlan() bool {
	return p.Permission != nil && strings.TrimSpace(p.Permission.Plan) != ""
}

// HudSubagentItem is a compact subagent status row in FloatingTaskHud.
type HudSubagentItem struct {
	Seq            int64
	Title          string
	Agent          string
	ConversationID string
	StepCount      int
	Status         string // "running" | "done" | "failed"
	StartedAt      int64
}

// HudEditedFileItem summarizes deduplicated file edits across the session.
type HudEditedFileItem struct {
	Path    string
	Added   int
	Removed int
}

// HudIssueItem represents a bound or mentioned issue in FloatingTaskHud.
type HudIssueItem struct {
	ID            string
	Number        int64
	Title         string
	Status        string
	IsBound       bool
	OpenQuestions int
	OpenFindings  int
	HasPR         bool
}

// TaskHudSummary holds glanceable aggregate counters for FloatingTaskHud.
type TaskHudSummary struct {
	HasContent          bool
	HasActiveWork       bool
	PendingCount        int
	RunningSubagents    int
	TotalSubagents      int
	WorkingSwarmMembers int
	TotalSwarmMembers   int
	TodoDone            int
	TodoTotal           int
	TodoPct             int
	TodoActive          bool
	TodoFailed          bool
}

// SwarmMemberView represents one member in SwarmPanel or FloatingTaskHud.
type SwarmMemberView struct {
	Name           string
	ConversationID string
	Role           string // "coordinator" | "worker"
	State          string // "working" | "waiting" | "stopped" | "killed"
	Model          string
	Task           string
	HasDiff        bool
	DiffAdded      int64
	DiffRemoved    int64
}

// SwarmThreadView represents a grouped thread card in SwarmPanel Overview.
type SwarmThreadView struct {
	ID      string
	Title   string
	Goal    string
	Members []string
}

// SwarmMessageView represents one message on the SwarmPanel board.
type SwarmMessageView struct {
	Seq   int64
	Agent string
	Text  string
	Time  string
}

// SwarmView is the presentation model for SwarmPanel and Swarm composer/HUD widgets.
type SwarmView struct {
	Title         string
	WorkingCount  int64
	ActiveCount   int64
	TotalMessages int64
	GoalTitle     string
	GoalLine      string
	Threads       []SwarmThreadView
	Tasks         map[string]string
	Members       []SwarmMemberView
	Messages      []SwarmMessageView
}

// AgentOption represents one selectable runtime/agent in ModelPopover.
type AgentOption struct {
	ID      string
	Name    string
	Runtime string
}

// ModelOption represents one selectable LLM model in ModelPopover.
type ModelOption struct {
	ID           string
	Label        string
	Orchestrator bool
}
