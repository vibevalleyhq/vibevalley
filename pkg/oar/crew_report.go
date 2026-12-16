package oar

import (
	"context"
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

// ToSessionModel converts an OAR SubagentReport into the strongly-typed sessionmodel.SubagentReport struct.
func (r SubagentReport) ToSessionModel() sessionmodel.SubagentReport {
	outcome := sessionmodel.SubagentOutcomeCompleted
	switch r.Outcome.Kind {
	case OutcomeAborted:
		outcome = sessionmodel.SubagentOutcomeAborted
	case OutcomeFailed:
		outcome = sessionmodel.SubagentOutcomeFailed
	}
	var reasonPtr *string
	if s := strings.TrimSpace(r.Outcome.Reason); s != "" {
		reasonPtr = &s
	}
	var inTok, outTok *int64
	if r.Usage.InputTokens != nil {
		v := int64(*r.Usage.InputTokens)
		inTok = &v
	}
	if r.Usage.OutputTokens != nil {
		v := int64(*r.Usage.OutputTokens)
		outTok = &v
	}
	return sessionmodel.SubagentReport{
		MemberID:       r.ID,
		Name:           r.Name,
		Runtime:        r.Runtime,
		ChildSessionID: r.SessionID,
		Turn:           r.Turn,
		Outcome:        outcome,
		Reason:         reasonPtr,
		Body:           r.Text,
		InputTokens:    inTok,
		OutputTokens:   outTok,
	}
}

// FormatReport renders a SubagentReport into the canonical 1-line header + body handoff format
// suitable for delivering straight into a parent session.
func FormatReport(r SubagentReport) string {
	return r.ToSessionModel().FormatWakeupPrompt()
}

// ParseReport parses a string produced by FormatReport back into its structured components.
func ParseReport(text string) (*ParsedReport, bool) {
	rep, ok := sessionmodel.ParseSubagentReportPrompt(text)
	if !ok {
		return nil, false
	}
	outcome := TurnOutcome{Kind: TurnOutcomeKind(rep.Outcome)}
	if rep.Outcome == sessionmodel.SubagentOutcomeFailed && rep.Reason != nil && *rep.Reason != "" {
		fd := core.ParseFailure(*rep.Reason)
		outcome.Reason = *rep.Reason
		outcome.Failure = &fd
	}
	return &ParsedReport{
		ID:        rep.MemberID,
		Name:      rep.Name,
		Runtime:   rep.Runtime,
		Turn:      rep.Turn,
		Outcome:   outcome,
		SessionID: rep.ChildSessionID,
		Body:      rep.Body,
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
