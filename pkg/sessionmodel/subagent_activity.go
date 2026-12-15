package sessionmodel

import (
	"encoding/json"
	"fmt"
	"strings"
)

// SubagentActivityPhase enumerates the canonical lifecycle phases of an in-session subagent thread.
type SubagentActivityPhase string

const (
	SubagentPhaseSpawned     SubagentActivityPhase = "spawned"
	SubagentPhaseRunning     SubagentActivityPhase = "running"
	SubagentPhaseWaiting     SubagentActivityPhase = "waiting"
	SubagentPhaseResumed     SubagentActivityPhase = "resumed"
	SubagentPhaseCompleted   SubagentActivityPhase = "completed"
	SubagentPhaseFailed      SubagentActivityPhase = "failed"
	SubagentPhaseInterrupted SubagentActivityPhase = "interrupted"
	SubagentPhaseShutdown    SubagentActivityPhase = "shutdown"
)

func NormalizeSubagentActivityPhase(raw string) SubagentActivityPhase {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "spawned", "pending_init", "pendinginit":
		return SubagentPhaseSpawned
	case "waiting":
		return SubagentPhaseWaiting
	case "resumed":
		return SubagentPhaseResumed
	case "completed", "done":
		return SubagentPhaseCompleted
	case "failed", "errored", "error":
		return SubagentPhaseFailed
	case "interrupted", "aborted", "cancelled", "canceled":
		return SubagentPhaseInterrupted
	case "shutdown", "closed":
		return SubagentPhaseShutdown
	default:
		return SubagentPhaseRunning
	}
}

func ParseSubagentActivityPhase(raw string) (SubagentActivityPhase, bool) {
	switch SubagentActivityPhase(strings.TrimSpace(raw)) {
	case SubagentPhaseSpawned, SubagentPhaseRunning, SubagentPhaseWaiting, SubagentPhaseResumed,
		SubagentPhaseCompleted, SubagentPhaseFailed, SubagentPhaseInterrupted, SubagentPhaseShutdown:
		return SubagentActivityPhase(strings.TrimSpace(raw)), true
	default:
		return "", false
	}
}

func (p *SubagentActivityPhase) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v, ok := ParseSubagentActivityPhase(raw)
	if !ok {
		return fmt.Errorf("invalid SubagentActivityPhase %q", raw)
	}
	*p = v
	return nil
}

// SubagentActivity is the strongly-typed payload for `subagent/activity` session events.
type SubagentActivity struct {
	ThreadID  string                `json:"threadId"`
	AgentName string                `json:"agentName,omitempty"`
	Phase     SubagentActivityPhase `json:"phase"`
	Targets   []string              `json:"targets,omitempty"`
	Detail    string                `json:"detail,omitempty"`
}

// Summary formats a concise human-readable line for trajectory/log summaries.
func (a SubagentActivity) Summary() string {
	label := strings.TrimSpace(a.AgentName)
	if label == "" {
		label = strings.TrimSpace(a.ThreadID)
	}
	if label == "" {
		label = "subagent"
	}
	out := label + " · " + string(a.Phase)
	if d := strings.TrimSpace(a.Detail); d != "" {
		out += " — " + d
	} else if len(a.Targets) > 0 {
		out += " — " + strings.Join(a.Targets, ", ")
	}
	return out
}
