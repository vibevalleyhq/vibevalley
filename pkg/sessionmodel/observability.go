package sessionmodel

// AttributionTier declares how sub-agent work appears in a runtime's event stream.
type AttributionTier string

const (
	AttributionNone       AttributionTier = "none"
	AttributionOpaque     AttributionTier = "opaque"
	AttributionAttributed AttributionTier = "attributed"
	AttributionNested     AttributionTier = "nested"
)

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
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	Role        string `json:"role,omitempty"`
	Runtime     string `json:"runtime,omitempty"`
	Model       string `json:"model,omitempty"`
	Attribution string `json:"attribution,omitempty"`
	Status      string `json:"status"`
	Depth       int    `json:"depth,omitempty"`
	Tokens      int64  `json:"tokens,omitempty"`
	DurationMs  int64  `json:"durationMs,omitempty"`
	Summary     string `json:"summary,omitempty"`
}
