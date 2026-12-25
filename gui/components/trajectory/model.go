// Package trajectory ports the legacy Agent trajectory UI (waterfall minimap,
// step inspector, subagent progress, work log, run dialogs) into pure
// Props+Callbacks MyGo components. Nothing here fetches data: callers hand in
// protocol projections and receive typed callbacks.
package trajectory

import (
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/core/trajectory"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// ProjectTrajectory projects raw session events into structured trajectory runs.
func ProjectTrajectory(events []protocol.SessionEvent, nowMs int64) protocol.SessionTrajectoryProjection {
	return trajectory.ProjectTrajectory(events, nowMs)
}

// StepFilter narrows the step list by semantic kind.
type StepFilter string

const (
	StepFilterAll      StepFilter = "all"
	StepFilterTools    StepFilter = "tools"
	StepFilterThoughts StepFilter = "thoughts"
	StepFilterMessages StepFilter = "messages"
	StepFilterErrors   StepFilter = "errors"
)

// StepFilters lists every filter pill in display order.
var StepFilters = []StepFilter{StepFilterAll, StepFilterTools, StepFilterThoughts, StepFilterMessages, StepFilterErrors}

// SwimlaneScale picks how the waterfall maps time to width.
type SwimlaneScale string

const (
	// ScaleDuration gives every run a width proportional to its active time.
	ScaleDuration SwimlaneScale = "duration"
	// ScaleWall lays runs out on one shared wall-clock axis.
	ScaleWall SwimlaneScale = "wall"
)

// SwimlaneScales lists the scale toggle options.
var SwimlaneScales = []SwimlaneScale{ScaleDuration, ScaleWall}

// InspectorTab selects the StepInspector body.
type InspectorTab string

const (
	InspectorSummary InspectorTab = "summary"
	InspectorPayload InspectorTab = "payload"
	InspectorResult  InspectorTab = "result"
)

// InspectorTabs lists the inspector tabs in display order.
var InspectorTabs = []InspectorTab{InspectorSummary, InspectorPayload, InspectorResult}

// StepKind is the semantic classification of one trajectory event.
type StepKind string

const (
	KindMessage StepKind = "message"
	KindThought StepKind = "thought"
	KindTool    StepKind = "tool"
	KindError   StepKind = "error"
	KindTurn    StepKind = "turn"
	KindStatus  StepKind = "status"
)

// StepTone is the semantic colour family of one step.
type StepTone string

const (
	ToneLeaf  StepTone = "leaf"
	ToneWheat StepTone = "wheat"
	ToneBerry StepTone = "berry"
	ToneWater StepTone = "water"
	ToneBad   StepTone = "bad"
	ToneMuted StepTone = "muted"
)

// IsErrorStep reports run errors, failed run ends and failed tool calls/results.
func IsErrorStep(ev protocol.SessionEvent) bool {
	switch ev.Type {
	case protocol.SessionEventTypeRunError:
		return true
	case protocol.SessionEventTypeRunEnd:
		return ev.IsFailure()
	case protocol.SessionEventTypeToolCall, protocol.SessionEventTypeToolResult:
		return ev.Ok != nil && !*ev.Ok
	}
	return false
}

// IsToolStep reports tool calls.
func IsToolStep(ev protocol.SessionEvent) bool { return ev.Type == protocol.SessionEventTypeToolCall }

// IsThoughtStep reports assistant thinking.
func IsThoughtStep(ev protocol.SessionEvent) bool {
	return ev.Type == protocol.SessionEventTypeAssistantThinking
}

// IsMessageStep reports user and assistant messages.
func IsMessageStep(ev protocol.SessionEvent) bool {
	return ev.Type == protocol.SessionEventTypeUserMessage || ev.Type == protocol.SessionEventTypeAssistantMessage
}

// MatchesStepFilter applies filter to one step.
func MatchesStepFilter(ev protocol.SessionEvent, filter StepFilter) bool {
	switch filter {
	case StepFilterTools:
		return IsToolStep(ev)
	case StepFilterThoughts:
		return IsThoughtStep(ev)
	case StepFilterMessages:
		return IsMessageStep(ev)
	case StepFilterErrors:
		return IsErrorStep(ev)
	}
	return true
}

// StepKindOf classifies one event.
func StepKindOf(ev protocol.SessionEvent) StepKind {
	if IsErrorStep(ev) && ev.Type == protocol.SessionEventTypeRunError {
		return KindError
	}
	switch ev.Type {
	case protocol.SessionEventTypeUserMessage, protocol.SessionEventTypeAssistantMessage:
		return KindMessage
	case protocol.SessionEventTypeAssistantThinking:
		return KindThought
	case protocol.SessionEventTypeToolCall, protocol.SessionEventTypeToolResult:
		return KindTool
	case protocol.SessionEventTypeRunError:
		return KindError
	case protocol.SessionEventTypeRunStart, protocol.SessionEventTypeRunEnd:
		return KindTurn
	}
	return KindStatus
}

// StepBadge is the localized label and icon of one step.
type StepBadge struct {
	Label string
	Icon  string
}

// StepIcon maps an event to its icon name.
func StepIcon(ev protocol.SessionEvent) string {
	if IsErrorStep(ev) {
		return "cross"
	}
	switch ev.Type {
	case protocol.SessionEventTypeUserMessage, protocol.SessionEventTypeAssistantMessage:
		return "chat"
	case protocol.SessionEventTypeAssistantThinking:
		return "idea"
	case protocol.SessionEventTypeToolCall, protocol.SessionEventTypeToolResult:
		if ev.Action != nil {
			switch *ev.Action {
			case protocol.ToolActionReadFile, protocol.ToolActionEditFile:
				return "file"
			case protocol.ToolActionSearch:
				return "search"
			case protocol.ToolActionWeb:
				return "web"
			case protocol.ToolActionMcp:
				return "plug"
			case protocol.ToolActionWait:
				return "wait"
			}
		}
		return "terminal"
	case protocol.SessionEventTypePermissionRequest, protocol.SessionEventTypePermissionResolved:
		return "lock"
	case protocol.SessionEventTypeInteractionRequest, protocol.SessionEventTypeInteractionResolved:
		return "reply"
	case protocol.SessionEventTypeLlmRetry:
		return "retry"
	case protocol.SessionEventTypeRunStart, protocol.SessionEventTypeRunEnd:
		return "log"
	case protocol.SessionEventTypeHookNotice:
		return "warn"
	case protocol.SessionEventTypeSubagentReport, protocol.SessionEventTypeSubagentActivity:
		return "agents"
	}
	return "bolt"
}

// StepKindBadge returns the semantic badge for one step.
func StepKindBadge(ev protocol.SessionEvent) StepBadge {
	if IsErrorStep(ev) {
		return StepBadge{Label: lblKindError(), Icon: "cross"}
	}
	switch ev.Type {
	case protocol.SessionEventTypeUserMessage:
		return StepBadge{Label: lblKindAsked(), Icon: "chat"}
	case protocol.SessionEventTypeAssistantMessage:
		return StepBadge{Label: lblKindReply(), Icon: "chat"}
	case protocol.SessionEventTypeAssistantThinking:
		return StepBadge{Label: lblKindThought(), Icon: "idea"}
	case protocol.SessionEventTypeToolCall, protocol.SessionEventTypeToolResult:
		return StepBadge{Label: lblKindTool(), Icon: StepIcon(ev)}
	case protocol.SessionEventTypeLlmRetry:
		return StepBadge{Label: lblKindStatus(), Icon: "retry"}
	case protocol.SessionEventTypeRunStart, protocol.SessionEventTypeRunEnd:
		return StepBadge{Label: lblKindTurn(), Icon: "log"}
	}
	return StepBadge{Label: lblKindStatus(), Icon: "info"}
}

// StepToneOf returns the semantic colour family of one step.
func StepToneOf(ev protocol.SessionEvent) StepTone {
	if IsErrorStep(ev) {
		return ToneBad
	}
	switch ev.Type {
	case protocol.SessionEventTypeToolCall:
		if ev.Action != nil {
			switch *ev.Action {
			case protocol.ToolActionEditFile:
				return ToneLeaf
			case protocol.ToolActionRunCommand:
				return ToneWheat
			case protocol.ToolActionWait:
				return ToneMuted
			}
		}
		return ToneWater
	case protocol.SessionEventTypeUserMessage, protocol.SessionEventTypeMemoryRecalled,
		protocol.SessionEventTypeAssistantThinking, protocol.SessionEventTypeToolResult:
		return ToneWater
	case protocol.SessionEventTypeAssistantMessage:
		return ToneLeaf
	case protocol.SessionEventTypeLlmRetry, protocol.SessionEventTypePermissionRequest,
		protocol.SessionEventTypeInteractionRequest, protocol.SessionEventTypeHookNotice,
		protocol.SessionEventTypeSubagentActivity:
		return ToneWheat
	case protocol.SessionEventTypeSubagentReport:
		return ToneWater
	case protocol.SessionEventTypeRunError:
		return ToneBerry
	}
	return ToneMuted
}

// FormatCompactTokens renders 950 / 1.2k / 3.4m.
func FormatCompactTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fm", float64(n)/1_000_000)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	}
	return fmt.Sprintf("%d", n)
}

// StepText is the primary display text of a step (usage steps show tokens).
func StepText(ev protocol.SessionEvent) string {
	if ev.Text != "" {
		return ev.Text
	}
	if ev.Type == protocol.SessionEventTypeLlmUsage && ev.Tokens != nil {
		return lblTokensInOut(FormatCompactTokens(ev.Tokens.Input+ev.Tokens.CacheRead), FormatCompactTokens(ev.Tokens.Output))
	}
	return ""
}

// CompactTokenBadge renders `in/out` when the step carries non-zero usage.
func CompactTokenBadge(ev protocol.SessionEvent) string {
	if ev.Tokens == nil {
		return ""
	}
	in := ev.Tokens.Input + ev.Tokens.CacheRead
	out := ev.Tokens.Output
	if in+out <= 0 {
		return ""
	}
	return FormatCompactTokens(in) + "/" + FormatCompactTokens(out)
}

// StepHaystack is the lower-case searchable text of a step: tag, body, tool, input and output.
func StepHaystack(ev protocol.SessionEvent, tag string) string {
	parts := []string{tag, StepText(ev)}
	if ev.Tool != nil {
		parts = append(parts, *ev.Tool)
	}
	if ev.Input != nil {
		parts = append(parts, *ev.Input)
	}
	if ev.Output != nil {
		parts = append(parts, *ev.Output)
	}
	return strings.ToLower(strings.Join(parts, "\n"))
}

// SecondsText formats a millisecond duration (`240ms`, `3.2s`, `2m05s`).
func SecondsText(ms int64) string {
	switch {
	case ms < 0:
		ms = 0
		fallthrough
	case ms < 1000:
		return fmt.Sprintf("%dms", ms)
	case ms < 60_000:
		return fmt.Sprintf("%.1fs", float64(ms)/1000)
	}
	return fmt.Sprintf("%dm%02ds", ms/60_000, (ms%60_000)/1000)
}

// TokensText formats a token count for summaries.
func TokensText(n int64) string { return FormatCompactTokens(n) }

// CacheHit returns the cache-hit ratio (0..1) of a summary and whether any input exists.
func CacheHit(s protocol.TrajectorySummary) (float64, bool) {
	total := s.Input + s.CacheRead
	if total <= 0 {
		return 0, false
	}
	return float64(s.CacheRead) / float64(total), true
}

// SummaryText renders the bottom summary line of a trajectory.
func SummaryText(s protocol.TrajectorySummary) string {
	parts := []string{
		lblRunsN(s.Runs),
		lblStepsN(s.Steps),
		lblModelTime(SecondsText(s.ModelMs)),
		lblToolTime(SecondsText(s.ToolMs)),
	}
	if hit, ok := CacheHit(s); ok {
		parts = append(parts,
			lblCacheHit(int(hit*100+0.5)),
			lblTokensInOut(TokensText(s.Input+s.CacheRead), TokensText(s.Output)),
		)
	}
	return strings.Join(parts, " · ")
}

// EmptyProjection is what a trajectory view draws before the first projection arrives.
func EmptyProjection() protocol.SessionTrajectoryProjection {
	return trajectory.ProjectTrajectory(nil, 0)
}

// ProjectEvents builds a projection from raw events (convenience for callers/tests).
func ProjectEvents(events []protocol.SessionEvent, endMs int64) protocol.SessionTrajectoryProjection {
	return trajectory.ProjectTrajectory(events, endMs)
}
