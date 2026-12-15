package oar

import (
	"context"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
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
	env, ok := sessionmodel.ParseSubagentReportEnvelope(text)
	if !ok {
		return nil, false
	}
	outcome := TurnOutcome{Kind: TurnOutcomeKind(env.Outcome)}
	if env.Outcome == string(OutcomeFailed) && env.Reason != "" {
		fd := core.ParseFailure(env.Reason)
		outcome.Reason = env.Reason
		outcome.Failure = &fd
	}
	return &ParsedReport{
		ID:        env.ID,
		Name:      env.Name,
		Runtime:   env.Runtime,
		Turn:      env.Turn,
		Outcome:   outcome,
		SessionID: env.SessionID,
		Body:      env.Body,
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
