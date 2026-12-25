package oar

import (
	"context"
	"strings"

	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

// ParsedReport holds the structured fields decoded by ParseReport.
type parsedReport struct {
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
func formatReport(r SubagentReport) string {
	return r.ToSessionModel().FormatWakeupPrompt()
}

// ParseReport parses a string produced by FormatReport back into its structured components.
func parseReport(text string) (*parsedReport, bool) {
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
	return &parsedReport{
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
func reportOrigin(r SubagentReport) core.InputOrigin {
	return core.InputOrigin{
		Kind:   core.OriginSubagent,
		Source: r.ID,
	}
}

// DeliverReportToParent formats r and delivers it into parent (prompting if idle, steering or queueing if busy).
func deliverReportToParent(ctx context.Context, parent core.Session, r SubagentReport) (core.DeliverResult, error) {
	origin := reportOrigin(r)
	return core.Deliver(ctx, parent, []core.ContentBlock{core.TextBlock(formatReport(r))}, core.DeliverOptions{
		Origin: &origin,
	})
}
