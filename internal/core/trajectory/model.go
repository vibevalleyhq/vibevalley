package trajectory

import (
	"encoding/json"
	"errors"
	"fmt"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type ActivityStep struct {
	Step       protocol.SessionEvent `json:"step"`
	DurationMs *int64                `json:"durationMs,omitempty"`
}

type ActivityEditedFile struct {
	Path    string `json:"path"`
	Line    *int64 `json:"line,omitempty"`
	CanDiff bool   `json:"canDiff"`
}

type ActivityCommandPreview struct {
	Seq     int64  `json:"seq"`
	Command string `json:"command"`
	Running bool   `json:"running"`
	Failed  bool   `json:"failed"`
}

type TodoStepStatus string

const (
	TodoStepStatusPending    TodoStepStatus = "pending"
	TodoStepStatusInProgress TodoStepStatus = "in_progress"
	TodoStepStatusDone       TodoStepStatus = "done"
	TodoStepStatusSkipped    TodoStepStatus = "skipped"
	TodoStepStatusFailed     TodoStepStatus = "failed"
)

func ParseTodoStepStatus(s string) (TodoStepStatus, bool) {
	switch TodoStepStatus(s) {
	case TodoStepStatusPending, TodoStepStatusInProgress, TodoStepStatusDone, TodoStepStatusSkipped, TodoStepStatusFailed:
		return TodoStepStatus(s), true
	default:
		return "", false
	}
}

func (s *TodoStepStatus) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "TodoStepStatus", ParseTodoStepStatus, s)
}

type TodoStep struct {
	Title  string         `json:"title"`
	Status TodoStepStatus `json:"status"`
}

type TodoChecklist struct {
	Seq             int64      `json:"seq"`
	Steps           []TodoStep `json:"steps"`
	DoneCount       int64      `json:"doneCount"`
	InProgressCount int64      `json:"inProgressCount"`
	FailedCount     int64      `json:"failedCount"`
	TotalCount      int64      `json:"totalCount"`
	ActiveStep      *TodoStep  `json:"activeStep,omitempty"`
}

func (c TodoChecklist) MarshalJSON() ([]byte, error) {
	type alias TodoChecklist
	cp := alias(c)
	cp.Steps = protocol.NonNilSlice(cp.Steps)
	return json.Marshal(cp)
}

type ActivitySummary struct {
	TotalSteps     int64                   `json:"totalSteps"`
	ThinkingCount  int64                   `json:"thinkingCount"`
	ReadCount      int64                   `json:"readCount"`
	SearchCount    int64                   `json:"searchCount"`
	EditCount      int64                   `json:"editCount"`
	CommandCount   int64                   `json:"commandCount"`
	OtherToolCount int64                   `json:"otherToolCount"`
	TotalTools     int64                   `json:"totalTools"`
	RunningCount   int64                   `json:"runningCount"`
	FailedCount    int64                   `json:"failedCount"`
	StartedAt      int64                   `json:"startedAt"`
	DurationMs     int64                   `json:"durationMs"`
	EditedFiles    []ActivityEditedFile    `json:"editedFiles"`
	LatestCommand  *ActivityCommandPreview `json:"latestCommand,omitempty"`
}

func (s ActivitySummary) MarshalJSON() ([]byte, error) {
	type alias ActivitySummary
	cp := alias(s)
	cp.EditedFiles = protocol.NonNilSlice(cp.EditedFiles)
	return json.Marshal(cp)
}

type ChatFeedItemKind string

const (
	ChatFeedItemKindStep     ChatFeedItemKind = "step"
	ChatFeedItemKindActivity ChatFeedItemKind = "activity"
	ChatFeedItemKindSubagent ChatFeedItemKind = "subagent"
)

type ChatFeedItemStep struct {
	Key        string                `json:"key"`
	Step       protocol.SessionEvent `json:"step"`
	DurationMs *int64                `json:"durationMs,omitempty"`
	Trailing   bool                  `json:"trailing"`
}
type ChatFeedItemActivity struct {
	Key      string          `json:"key"`
	Steps    []ActivityStep  `json:"steps"`
	Summary  ActivitySummary `json:"summary"`
	Trailing bool            `json:"trailing"`
}
type ChatFeedItemSubagent struct {
	Key        string                `json:"key"`
	Task       protocol.SessionEvent `json:"task"`
	DurationMs *int64                `json:"durationMs,omitempty"`
	Steps      []ActivityStep        `json:"steps"`
	Summary    ActivitySummary       `json:"summary"`
	Trailing   bool                  `json:"trailing"`
}

type ChatFeedItem struct {
	Kind     ChatFeedItemKind      `json:"kind"`
	Step     *ChatFeedItemStep     `json:"-"`
	Activity *ChatFeedItemActivity `json:"-"`
	Subagent *ChatFeedItemSubagent `json:"-"`
}

func (i ChatFeedItem) MarshalJSON() ([]byte, error) {
	switch i.Kind {
	case ChatFeedItemKindStep:
		return json.Marshal(struct {
			Kind ChatFeedItemKind `json:"kind"`
			*ChatFeedItemStep
		}{i.Kind, i.Step})
	case ChatFeedItemKindActivity:
		if i.Activity == nil {
			return nil, errors.New("ChatFeedItem(activity): nil")
		}
		return json.Marshal(struct {
			Kind     ChatFeedItemKind `json:"kind"`
			Key      string           `json:"key"`
			Steps    []ActivityStep   `json:"steps"`
			Summary  ActivitySummary  `json:"summary"`
			Trailing bool             `json:"trailing"`
		}{i.Kind, i.Activity.Key, protocol.NonNilSlice(i.Activity.Steps), i.Activity.Summary, i.Activity.Trailing})
	case ChatFeedItemKindSubagent:
		if i.Subagent == nil {
			return nil, errors.New("ChatFeedItem(subagent): nil")
		}
		return json.Marshal(struct {
			Kind       ChatFeedItemKind      `json:"kind"`
			Key        string                `json:"key"`
			Task       protocol.SessionEvent `json:"task"`
			DurationMs *int64                `json:"durationMs,omitempty"`
			Steps      []ActivityStep        `json:"steps"`
			Summary    ActivitySummary       `json:"summary"`
			Trailing   bool                  `json:"trailing"`
		}{i.Kind, i.Subagent.Key, i.Subagent.Task, i.Subagent.DurationMs, protocol.NonNilSlice(i.Subagent.Steps), i.Subagent.Summary, i.Subagent.Trailing})
	default:
		return nil, fmt.Errorf("ChatFeedItem: invalid kind %q", i.Kind)
	}
}

func (i *ChatFeedItem) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind ChatFeedItemKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*i = ChatFeedItem{Kind: tag.Kind}
	switch tag.Kind {
	case ChatFeedItemKindStep:
		var v ChatFeedItemStep
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		i.Step = &v
	case ChatFeedItemKindActivity:
		var v ChatFeedItemActivity
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		i.Activity = &v
	case ChatFeedItemKindSubagent:
		var v ChatFeedItemSubagent
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		i.Subagent = &v
	default:
		return fmt.Errorf("ChatFeedItem: invalid kind %q", tag.Kind)
	}
	return nil
}

type TerminalColor string

const (
	TerminalColorBlack         TerminalColor = "black"
	TerminalColorRed           TerminalColor = "red"
	TerminalColorGreen         TerminalColor = "green"
	TerminalColorYellow        TerminalColor = "yellow"
	TerminalColorBlue          TerminalColor = "blue"
	TerminalColorMagenta       TerminalColor = "magenta"
	TerminalColorCyan          TerminalColor = "cyan"
	TerminalColorWhite         TerminalColor = "white"
	TerminalColorBrightBlack   TerminalColor = "brightBlack"
	TerminalColorBrightRed     TerminalColor = "brightRed"
	TerminalColorBrightGreen   TerminalColor = "brightGreen"
	TerminalColorBrightYellow  TerminalColor = "brightYellow"
	TerminalColorBrightBlue    TerminalColor = "brightBlue"
	TerminalColorBrightMagenta TerminalColor = "brightMagenta"
	TerminalColorBrightCyan    TerminalColor = "brightCyan"
	TerminalColorBrightWhite   TerminalColor = "brightWhite"
)

func ParseTerminalColor(s string) (TerminalColor, bool) {
	switch TerminalColor(s) {
	case TerminalColorBlack, TerminalColorRed, TerminalColorGreen, TerminalColorYellow,
		TerminalColorBlue, TerminalColorMagenta, TerminalColorCyan, TerminalColorWhite,
		TerminalColorBrightBlack, TerminalColorBrightRed, TerminalColorBrightGreen, TerminalColorBrightYellow,
		TerminalColorBrightBlue, TerminalColorBrightMagenta, TerminalColorBrightCyan, TerminalColorBrightWhite:
		return TerminalColor(s), true
	default:
		return "", false
	}
}

func (c *TerminalColor) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "TerminalColor", ParseTerminalColor, c)
}

type TerminalSpan struct {
	Text  string         `json:"text"`
	Color *TerminalColor `json:"color,omitempty"`
	Bold  bool           `json:"bold"`
	Dim   bool           `json:"dim"`
}

type TerminalLine struct {
	Spans []TerminalSpan `json:"spans"`
}

func (l TerminalLine) MarshalJSON() ([]byte, error) {
	type alias TerminalLine
	cp := alias(l)
	cp.Spans = protocol.NonNilSlice(cp.Spans)
	return json.Marshal(cp)
}

type ToolField struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type PlanOutcome string

const (
	PlanOutcomeWaiting      PlanOutcome = "waiting"
	PlanOutcomeApproved     PlanOutcome = "approved"
	PlanOutcomeKeptPlanning PlanOutcome = "keptPlanning"
)

func ParsePlanOutcome(s string) (PlanOutcome, bool) {
	switch PlanOutcome(s) {
	case PlanOutcomeWaiting, PlanOutcomeApproved, PlanOutcomeKeptPlanning:
		return PlanOutcome(s), true
	default:
		return "", false
	}
}

func (o *PlanOutcome) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "PlanOutcome", ParsePlanOutcome, o)
}

type ToolPreviewKind string

const (
	ToolPreviewKindEdit     ToolPreviewKind = "edit"
	ToolPreviewKindCommand  ToolPreviewKind = "command"
	ToolPreviewKindSubagent ToolPreviewKind = "subagent"
	ToolPreviewKindRead     ToolPreviewKind = "read"
	ToolPreviewKindFields   ToolPreviewKind = "fields"
	ToolPreviewKindPlan     ToolPreviewKind = "plan"
	ToolPreviewKindWeb      ToolPreviewKind = "web"
	ToolPreviewKindMcp      ToolPreviewKind = "mcp"
)

type ToolPreviewEdit struct {
	Path    string `json:"path"`
	Patch   string `json:"patch"`
	Added   int64  `json:"added"`
	Removed int64  `json:"removed"`
	Rows    int64  `json:"rows"`
	Created bool   `json:"created"`
}
type ToolPreviewCommand struct {
	Command     string         `json:"command"`
	Cwd         *string        `json:"cwd,omitempty"`
	Description *string        `json:"description,omitempty"`
	Background  bool           `json:"background"`
	Shell       *string        `json:"shell,omitempty"`
	ExitCode    *int64         `json:"exitCode,omitempty"`
	Output      []TerminalLine `json:"output"`
	HiddenLines int64          `json:"hiddenLines"`
}
type ToolPreviewSubagent struct {
	Description *string `json:"description,omitempty"`
	Prompt      string  `json:"prompt"`
	Agent       *string `json:"agent,omitempty"`
}
type ToolPreviewRead struct {
	Path string `json:"path"`
	Line *int64 `json:"line,omitempty"`
}
type ToolPreviewFields struct {
	Fields []ToolField `json:"fields"`
}
type ToolPreviewPlan struct {
	Plan     string      `json:"plan"`
	Outcome  PlanOutcome `json:"outcome"`
	Feedback *string     `json:"feedback,omitempty"`
}
type ToolPreviewWeb struct {
	Url     *string `json:"url,omitempty"`
	Query   *string `json:"query,omitempty"`
	Excerpt *string `json:"excerpt,omitempty"`
}
type ToolPreviewMcp struct {
	Server string      `json:"server"`
	Tool   string      `json:"tool"`
	Fields []ToolField `json:"fields"`
}

type ToolPreview struct {
	Kind     ToolPreviewKind      `json:"kind"`
	Edit     *ToolPreviewEdit     `json:"-"`
	Command  *ToolPreviewCommand  `json:"-"`
	Subagent *ToolPreviewSubagent `json:"-"`
	Read     *ToolPreviewRead     `json:"-"`
	Fields   *ToolPreviewFields   `json:"-"`
	Plan     *ToolPreviewPlan     `json:"-"`
	Web      *ToolPreviewWeb      `json:"-"`
	Mcp      *ToolPreviewMcp      `json:"-"`
}

func (p ToolPreview) MarshalJSON() ([]byte, error) {
	switch p.Kind {
	case ToolPreviewKindEdit:
		return json.Marshal(struct {
			Kind ToolPreviewKind `json:"kind"`
			*ToolPreviewEdit
		}{p.Kind, p.Edit})
	case ToolPreviewKindCommand:
		if p.Command == nil {
			return nil, errors.New("ToolPreview(command): nil")
		}
		cp := *p.Command
		cp.Output = protocol.NonNilSlice(cp.Output)
		return json.Marshal(struct {
			Kind ToolPreviewKind `json:"kind"`
			ToolPreviewCommand
		}{p.Kind, cp})
	case ToolPreviewKindSubagent:
		return json.Marshal(struct {
			Kind ToolPreviewKind `json:"kind"`
			*ToolPreviewSubagent
		}{p.Kind, p.Subagent})
	case ToolPreviewKindRead:
		return json.Marshal(struct {
			Kind ToolPreviewKind `json:"kind"`
			*ToolPreviewRead
		}{p.Kind, p.Read})
	case ToolPreviewKindFields:
		if p.Fields == nil {
			return nil, errors.New("ToolPreview(fields): nil")
		}
		return json.Marshal(struct {
			Kind   ToolPreviewKind `json:"kind"`
			Fields []ToolField     `json:"fields"`
		}{p.Kind, protocol.NonNilSlice(p.Fields.Fields)})
	case ToolPreviewKindPlan:
		return json.Marshal(struct {
			Kind ToolPreviewKind `json:"kind"`
			*ToolPreviewPlan
		}{p.Kind, p.Plan})
	case ToolPreviewKindWeb:
		return json.Marshal(struct {
			Kind ToolPreviewKind `json:"kind"`
			*ToolPreviewWeb
		}{p.Kind, p.Web})
	case ToolPreviewKindMcp:
		if p.Mcp == nil {
			return nil, errors.New("ToolPreview(mcp): nil")
		}
		cp := *p.Mcp
		cp.Fields = protocol.NonNilSlice(cp.Fields)
		return json.Marshal(struct {
			Kind ToolPreviewKind `json:"kind"`
			ToolPreviewMcp
		}{p.Kind, cp})
	default:
		return nil, fmt.Errorf("ToolPreview: invalid kind %q", p.Kind)
	}
}

func (p *ToolPreview) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind ToolPreviewKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*p = ToolPreview{Kind: tag.Kind}
	switch tag.Kind {
	case ToolPreviewKindEdit:
		var v ToolPreviewEdit
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Edit = &v
	case ToolPreviewKindCommand:
		var v ToolPreviewCommand
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Command = &v
	case ToolPreviewKindSubagent:
		var v ToolPreviewSubagent
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Subagent = &v
	case ToolPreviewKindRead:
		var v ToolPreviewRead
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Read = &v
	case ToolPreviewKindFields:
		var v ToolPreviewFields
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Fields = &v
	case ToolPreviewKindPlan:
		var v ToolPreviewPlan
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Plan = &v
	case ToolPreviewKindWeb:
		var v ToolPreviewWeb
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Web = &v
	case ToolPreviewKindMcp:
		var v ToolPreviewMcp
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		p.Mcp = &v
	default:
		return fmt.Errorf("ToolPreview: invalid kind %q", tag.Kind)
	}
	return nil
}

type ToolDetails struct {
	Headline       string `json:"headline"`
	FormattedInput string `json:"formattedInput"`
	OutputLines    int64  `json:"outputLines"`
}

type ChatTelemetry struct {
	CachedRead         int64  `json:"cachedRead"`
	UncachedInput      int64  `json:"uncachedInput"`
	TotalInput         int64  `json:"totalInput"`
	Output             int64  `json:"output"`
	Reasoning          int64  `json:"reasoning"`
	ContextUsed        int64  `json:"contextUsed"`
	ContextWindow      int64  `json:"contextWindow"`
	ContextPct         int64  `json:"contextPct"`
	CacheHitPct        int64  `json:"cacheHitPct"`
	Turns              int64  `json:"turns"`
	ToolCount          int64  `json:"toolCount"`
	HasData            bool   `json:"hasData"`
	CostMicros         int64  `json:"costMicros"`
	LastTurnCostMicros *int64 `json:"lastTurnCostMicros,omitempty"`
}

type BoardTextTokenKind string

const (
	BoardTextTokenKindText    BoardTextTokenKind = "text"
	BoardTextTokenKindMention BoardTextTokenKind = "mention"
	BoardTextTokenKindSeq     BoardTextTokenKind = "seq"
	BoardTextTokenKindTag     BoardTextTokenKind = "tag"
)

func ParseBoardTextTokenKind(s string) (BoardTextTokenKind, bool) {
	switch BoardTextTokenKind(s) {
	case BoardTextTokenKindText, BoardTextTokenKindMention, BoardTextTokenKindSeq, BoardTextTokenKindTag:
		return BoardTextTokenKind(s), true
	default:
		return "", false
	}
}

func (k *BoardTextTokenKind) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "BoardTextTokenKind", ParseBoardTextTokenKind, k)
}

type BoardTextToken struct {
	Kind  BoardTextTokenKind `json:"kind"`
	Value string             `json:"value"`
}

type ChatToolStepProjection struct {
	Seq     int64                `json:"seq"`
	Target  *protocol.ToolTarget `json:"target,omitempty"`
	Details ToolDetails          `json:"details"`
	Todo    *TodoChecklist       `json:"todo,omitempty"`
	Preview *ToolPreview         `json:"preview,omitempty"`
}

type ChatSessionProjection struct {
	VisibleSteps []protocol.SessionEvent  `json:"visibleSteps"`
	FeedItems    []ChatFeedItem           `json:"feedItems"`
	LatestTodos  *TodoChecklist           `json:"latestTodos,omitempty"`
	Telemetry    ChatTelemetry            `json:"telemetry"`
	ToolEntries  []ChatToolStepProjection `json:"toolEntries"`
}

func (p ChatSessionProjection) MarshalJSON() ([]byte, error) {
	type alias ChatSessionProjection
	cp := alias(p)
	cp.VisibleSteps = protocol.NonNilSlice(cp.VisibleSteps)
	cp.FeedItems = protocol.NonNilSlice(cp.FeedItems)
	cp.ToolEntries = protocol.NonNilSlice(cp.ToolEntries)
	return json.Marshal(cp)
}

type ChatStepSplice struct {
	From  uint32                  `json:"from"`
	Steps []protocol.SessionEvent `json:"steps"`
}

func (s ChatStepSplice) MarshalJSON() ([]byte, error) {
	type alias ChatStepSplice
	cp := alias(s)
	cp.Steps = protocol.NonNilSlice(cp.Steps)
	return json.Marshal(cp)
}

type ChatFeedSplice struct {
	From  uint32         `json:"from"`
	Items []ChatFeedItem `json:"items"`
}

func (s ChatFeedSplice) MarshalJSON() ([]byte, error) {
	type alias ChatFeedSplice
	cp := alias(s)
	cp.Items = protocol.NonNilSlice(cp.Items)
	return json.Marshal(cp)
}

type ChatToolSplice struct {
	From    uint32                   `json:"from"`
	Entries []ChatToolStepProjection `json:"entries"`
}

func (s ChatToolSplice) MarshalJSON() ([]byte, error) {
	type alias ChatToolSplice
	cp := alias(s)
	cp.Entries = protocol.NonNilSlice(cp.Entries)
	return json.Marshal(cp)
}

type ChatProjectionDelta struct {
	Visible     ChatStepSplice `json:"visible"`
	Feed        ChatFeedSplice `json:"feed"`
	Tools       ChatToolSplice `json:"tools"`
	LatestTodos *TodoChecklist `json:"latestTodos,omitempty"`
	Telemetry   ChatTelemetry  `json:"telemetry"`
}
