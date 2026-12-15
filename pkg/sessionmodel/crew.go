package sessionmodel

import (
	"fmt"
	"strings"
)

// SubagentReportEnvelope holds the structured fields decoded from a canonical OAR `[subagent ...]` report header.
type SubagentReportEnvelope struct {
	ID        string
	Name      string
	Runtime   string
	Turn      int
	Outcome   string // "completed" | "aborted" | "failed"
	Reason    string
	SessionID string
	Body      string
}

// ParseSubagentReportEnvelope parses a canonical OAR subagent report (`[subagent <id>; runtime <rt>; turn <n>; <outcome>; session <sid>]\n<body>`).
func ParseSubagentReportEnvelope(text string) (*SubagentReportEnvelope, bool) {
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
	var outcome, reason string
	switch {
	case outcomeRaw == "completed":
		outcome = "completed"
	case outcomeRaw == "aborted":
		outcome = "aborted"
	case outcomeRaw == "failed":
		outcome = "failed"
	case strings.HasPrefix(outcomeRaw, "failed: "):
		outcome = "failed"
		reason = strings.TrimPrefix(outcomeRaw, "failed: ")
	default:
		return nil, false
	}

	return &SubagentReportEnvelope{
		ID:        id,
		Name:      name,
		Runtime:   strings.TrimSpace(runtimePart),
		Turn:      turnNum,
		Outcome:   outcome,
		Reason:    reason,
		SessionID: sessionID,
		Body:      body,
	}, true
}
