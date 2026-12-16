package sessionmodel

import (
	"encoding/json"
	"fmt"
	"strings"
)

// SubagentOutcome discriminates the terminal disposition of a subagent turn.
type SubagentOutcome string

const (
	SubagentOutcomeCompleted SubagentOutcome = "completed"
	SubagentOutcomeAborted   SubagentOutcome = "aborted"
	SubagentOutcomeFailed    SubagentOutcome = "failed"
)

func ParseSubagentOutcome(s string) (SubagentOutcome, bool) {
	switch SubagentOutcome(strings.TrimSpace(s)) {
	case SubagentOutcomeCompleted, SubagentOutcomeAborted, SubagentOutcomeFailed:
		return SubagentOutcome(strings.TrimSpace(s)), true
	default:
		return "", false
	}
}

func (o *SubagentOutcome) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v, ok := ParseSubagentOutcome(raw)
	if !ok {
		return fmt.Errorf("invalid SubagentOutcome %q", raw)
	}
	*o = v
	return nil
}

// CrewDeliveryMode specifies how a message is delivered to a Crew subagent.
type CrewDeliveryMode string

const (
	CrewDeliverySteer    CrewDeliveryMode = "steer"
	CrewDeliveryQueue    CrewDeliveryMode = "queue"
	CrewDeliveryFollowup CrewDeliveryMode = "followup"
)

func ParseCrewDeliveryMode(s string) (CrewDeliveryMode, bool) {
	switch CrewDeliveryMode(strings.TrimSpace(s)) {
	case CrewDeliverySteer, CrewDeliveryQueue, CrewDeliveryFollowup:
		return CrewDeliveryMode(strings.TrimSpace(s)), true
	default:
		return "", false
	}
}

func (m *CrewDeliveryMode) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v, ok := ParseCrewDeliveryMode(raw)
	if !ok {
		return fmt.Errorf("invalid CrewDeliveryMode %q", raw)
	}
	*m = v
	return nil
}

// SubagentReport is the strongly-typed session event payload for a finished OAR Crew subagent turn.
type SubagentReport struct {
	MemberID       string          `json:"memberId"`
	Name           string          `json:"name,omitempty"`
	Runtime        string          `json:"runtime"`
	ChildSessionID string          `json:"childSessionId"`
	Turn           int             `json:"turn"`
	Outcome        SubagentOutcome `json:"outcome"`
	Reason         *string         `json:"reason,omitempty"`
	Body           string          `json:"body"`
	InputTokens    *int64          `json:"inputTokens,omitempty"`
	OutputTokens   *int64          `json:"outputTokens,omitempty"`
}

// FormatWakeupPrompt renders the canonical 1-line header + body prompt delivered into the parent LLM context window.
func (r SubagentReport) FormatWakeupPrompt() string {
	ident := r.MemberID
	if r.Name != "" && r.Name != r.MemberID {
		ident = fmt.Sprintf("%s (%s)", r.MemberID, r.Name)
	}
	outcomeStr := string(r.Outcome)
	if r.Outcome == SubagentOutcomeFailed && r.Reason != nil && strings.TrimSpace(*r.Reason) != "" {
		outcomeStr = "failed: " + strings.ReplaceAll(strings.TrimSpace(*r.Reason), "\n", " ")
	}
	header := fmt.Sprintf("[subagent %s; runtime %s; turn %d; %s; session %s]",
		ident, r.Runtime, r.Turn, outcomeStr, r.ChildSessionID)
	if r.Body == "" {
		return header
	}
	return header + "\n" + r.Body
}

// ParseSubagentReportPrompt parses an OAR subagent wakeup text block (`[subagent <id>; runtime <rt>; turn <n>; <outcome>; session <sid>]\n<body>`)
// into a typed SubagentReport (used by OAR report round-trip tests and SQLite data upgrade).
func ParseSubagentReportPrompt(text string) (*SubagentReport, bool) {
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
	var outcome SubagentOutcome
	var reasonPtr *string
	switch {
	case outcomeRaw == "completed":
		outcome = SubagentOutcomeCompleted
	case outcomeRaw == "aborted":
		outcome = SubagentOutcomeAborted
	case outcomeRaw == "failed":
		outcome = SubagentOutcomeFailed
	case strings.HasPrefix(outcomeRaw, "failed: "):
		outcome = SubagentOutcomeFailed
		r := strings.TrimPrefix(outcomeRaw, "failed: ")
		reasonPtr = &r
	default:
		return nil, false
	}

	return &SubagentReport{
		MemberID:       id,
		Name:           name,
		Runtime:        strings.TrimSpace(runtimePart),
		ChildSessionID: sessionID,
		Turn:           turnNum,
		Outcome:        outcome,
		Reason:         reasonPtr,
		Body:           body,
	}, true
}
