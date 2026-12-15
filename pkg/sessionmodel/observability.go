package sessionmodel

import (
	"encoding/json"
	"fmt"
	"strings"
)

// AttributionTier declares how sub-agent work appears in a runtime's event stream.
type AttributionTier string

const (
	AttributionNone       AttributionTier = "none"
	AttributionOpaque     AttributionTier = "opaque"
	AttributionAttributed AttributionTier = "attributed"
	AttributionNested     AttributionTier = "nested"
)

func ParseAttributionTier(s string) (AttributionTier, bool) {
	switch AttributionTier(strings.TrimSpace(s)) {
	case AttributionNone, AttributionOpaque, AttributionAttributed, AttributionNested:
		return AttributionTier(strings.TrimSpace(s)), true
	case "":
		return "", true
	default:
		return "", false
	}
}

func (t *AttributionTier) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v, ok := ParseAttributionTier(raw)
	if !ok {
		return fmt.Errorf("invalid AttributionTier %q", raw)
	}
	*t = v
	return nil
}

// CrewMemberStatus describes the canonical execution status of a Crew member.
type CrewMemberStatus string

const (
	CrewStatusQueued  CrewMemberStatus = "queued"
	CrewStatusRunning CrewMemberStatus = "running"
	CrewStatusDone    CrewMemberStatus = "done"
	CrewStatusFailed  CrewMemberStatus = "failed"
	CrewStatusStopped CrewMemberStatus = "stopped"
)

func ParseCrewMemberStatus(s string) (CrewMemberStatus, bool) {
	switch CrewMemberStatus(strings.TrimSpace(s)) {
	case CrewStatusQueued, CrewStatusRunning, CrewStatusDone, CrewStatusFailed, CrewStatusStopped:
		return CrewMemberStatus(strings.TrimSpace(s)), true
	default:
		return "", false
	}
}

func (s *CrewMemberStatus) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v, ok := ParseCrewMemberStatus(raw)
	if !ok {
		return fmt.Errorf("invalid CrewMemberStatus %q", raw)
	}
	*s = v
	return nil
}

// ContextCategoryItem represents one category slice in a context window breakdown.
type ContextCategoryItem struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Tokens int64  `json:"tokens"`
}

// AgentUsageSlice summarizes per-agent token & cost attribution in a session.
type AgentUsageSlice struct {
	AgentName    string `json:"agentName,omitempty"`
	Runtime      string `json:"runtime,omitempty"`
	InputTokens  int64  `json:"inputTokens"`
	CachedTokens int64  `json:"cachedTokens,omitempty"`
	OutputTokens int64  `json:"outputTokens"`
	CostMicros   int64  `json:"costMicros,omitempty"`
	Unattributed bool   `json:"unattributed,omitempty"`
}

// CrewMemberItem describes one subagent node in a heterogeneous Crew or SessionGraph.
type CrewMemberItem struct {
	ID          string           `json:"id"`
	SessionID   string           `json:"sessionId,omitempty"`
	Name        string           `json:"name,omitempty"`
	Role        string           `json:"role,omitempty"`
	Runtime     string           `json:"runtime,omitempty"`
	Model       string           `json:"model,omitempty"`
	Attribution AttributionTier  `json:"attribution,omitempty"`
	Status      CrewMemberStatus `json:"status"`
	Depth       int              `json:"depth,omitempty"`
	Tokens      int64            `json:"tokens,omitempty"`
	DurationMs  int64            `json:"durationMs,omitempty"`
	Summary     string           `json:"summary,omitempty"`
}
