package oar

import (
	"context"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

// SubagentState describes the live execution state of a ManagedSubagent.
type SubagentState string

const (
	SubagentStateRunning SubagentState = "running"
	SubagentStateIdle    SubagentState = "idle"
	SubagentStateClosed  SubagentState = "closed"
)

// TurnOutcomeKind discriminates how a subagent turn ended.
type TurnOutcomeKind string

const (
	OutcomeCompleted TurnOutcomeKind = "completed"
	OutcomeAborted   TurnOutcomeKind = "aborted"
	OutcomeFailed    TurnOutcomeKind = "failed"
)

// TurnOutcome summarizes the terminal disposition of one subagent turn.
type TurnOutcome struct {
	Kind    TurnOutcomeKind     `json:"kind"`
	Reason  string              `json:"reason,omitempty"`
	Failure *core.FailureDetail `json:"failure,omitempty"`
}

// SubagentReport captures one finished root turn of a child runtime session.
type SubagentReport struct {
	ID        string      `json:"id"`
	Name      string      `json:"name,omitempty"`
	Runtime   string      `json:"runtime"`
	SessionID string      `json:"sessionId"`
	Turn      int         `json:"turn"`
	Outcome   TurnOutcome `json:"outcome"`
	Text      string      `json:"text"`
	Usage     core.Usage  `json:"usage"`
	Log       string      `json:"log,omitempty"`
	EndedAt   uint64      `json:"endedAt"`
}

// SubagentInfo summarizes the current state of a spawned subagent.
type SubagentInfo struct {
	ID        string        `json:"id"`
	Name      string        `json:"name,omitempty"`
	Runtime   string        `json:"runtime"`
	SessionID string        `json:"sessionId"`
	State     SubagentState `json:"state"`
	Turns     int           `json:"turns"`
	Log       string        `json:"log,omitempty"`
}

// UnreadReportRef identifies an unconsumed SubagentReport waiting in a Crew mailbox.
type UnreadReportRef struct {
	ID   string `json:"id"`
	Turn int    `json:"turn"`
}

// ParsedReport holds the structured fields decoded by ParseReport.
type ParsedReport struct {
	ID        string
	Name      string
	Runtime   string
	Turn      int
	Outcome   TurnOutcome
	SessionID string
	Body      string
}

// FormatReport renders a SubagentReport into the canonical 1-line header + body handoff format
// suitable for delivering straight into a parent session.
func FormatReport(r SubagentReport) string {
	ident := r.ID
	if r.Name != "" && r.Name != r.ID {
		ident = fmt.Sprintf("%s (%s)", r.ID, r.Name)
	}
	outcomeStr := string(r.Outcome.Kind)
	if r.Outcome.Kind == OutcomeFailed && strings.TrimSpace(r.Outcome.Reason) != "" {
		outcomeStr = "failed: " + strings.ReplaceAll(strings.TrimSpace(r.Outcome.Reason), "\n", " ")
	}
	header := fmt.Sprintf("[subagent %s; runtime %s; turn %d; %s; session %s]",
		ident, r.Runtime, r.Turn, outcomeStr, r.SessionID)
	if r.Text == "" {
		return header
	}
	return header + "\n" + r.Text
}

// ParseReport parses a string produced by FormatReport back into its structured components.
func ParseReport(text string) (*ParsedReport, bool) {
	if !strings.HasPrefix(text, "[subagent ") {
		return nil, false
	}
	headerLine, body, _ := strings.Cut(text, "\n")
	if !strings.HasSuffix(headerLine, "]") {
		return nil, false
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(headerLine, "[subagent "), "]")

	const sessMarker = "; session "
	rest, rawSessID, okSess := strings.CutLast(inner, sessMarker)
	if !okSess {
		return nil, false
	}
	sessionID := strings.TrimSpace(rawSessID)
	if sessionID == "" || strings.ContainsAny(sessionID, " \t]") {
		return nil, false
	}

	parts := strings.SplitN(rest, "; ", 4)
	if len(parts) != 4 {
		return nil, false
	}
	identPart := strings.TrimSpace(parts[0])
	runtimePart, okRT := strings.CutPrefix(strings.TrimSpace(parts[1]), "runtime ")
	turnPart, okTurn := strings.CutPrefix(strings.TrimSpace(parts[2]), "turn ")
	if !okRT || !okTurn || strings.TrimSpace(runtimePart) == "" {
		return nil, false
	}
	var turnNum int
	if _, err := fmt.Sscanf(strings.TrimSpace(turnPart), "%d", &turnNum); err != nil || turnNum <= 0 {
		return nil, false
	}

	id := identPart
	name := ""
	if openIdx := strings.Index(identPart, " ("); openIdx > 0 && strings.HasSuffix(identPart, ")") {
		id = identPart[:openIdx]
		name = identPart[openIdx+2 : len(identPart)-1]
	}

	outcomeRaw := strings.TrimSpace(parts[3])
	var outcome TurnOutcome
	switch {
	case outcomeRaw == "completed":
		outcome = TurnOutcome{Kind: OutcomeCompleted}
	case outcomeRaw == "aborted":
		outcome = TurnOutcome{Kind: OutcomeAborted}
	case outcomeRaw == "failed":
		outcome = TurnOutcome{Kind: OutcomeFailed}
	case strings.HasPrefix(outcomeRaw, "failed: "):
		reason := strings.TrimPrefix(outcomeRaw, "failed: ")
		fd := core.ParseFailure(reason)
		outcome = TurnOutcome{Kind: OutcomeFailed, Reason: reason, Failure: &fd}
	default:
		return nil, false
	}

	return &ParsedReport{
		ID:        id,
		Name:      name,
		Runtime:   strings.TrimSpace(runtimePart),
		Turn:      turnNum,
		Outcome:   outcome,
		SessionID: sessionID,
		Body:      body,
	}, true
}

// ReportOrigin builds the InputOrigin tagging a parent wakeup from report r.
func ReportOrigin(r SubagentReport) core.InputOrigin {
	return core.InputOrigin{
		Kind:   core.OriginSubagent,
		Source: r.ID,
	}
}

// DeliverReportToParent formats r and delivers it into parent (prompting if idle, steering or queueing if busy).
func DeliverReportToParent(ctx context.Context, parent core.Session, r SubagentReport) (core.DeliverResult, error) {
	origin := ReportOrigin(r)
	return core.Deliver(ctx, parent, []core.ContentBlock{core.TextBlock(FormatReport(r))}, core.DeliverOptions{
		Origin: &origin,
	})
}
