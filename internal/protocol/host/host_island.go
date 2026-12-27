package host

import (
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type HostIslandTriggerMode string

const (
	HostIslandTriggerModeAlways          HostIslandTriggerMode = "always"
	HostIslandTriggerModeActiveOrWaiting HostIslandTriggerMode = "activeOrWaiting"
	HostIslandTriggerModeAlertsOnly      HostIslandTriggerMode = "alertsOnly"
)

var AllHostIslandTriggerModes = []HostIslandTriggerMode{
	HostIslandTriggerModeAlways,
	HostIslandTriggerModeActiveOrWaiting,
	HostIslandTriggerModeAlertsOnly,
}

func ParseHostIslandTriggerMode(s string) (HostIslandTriggerMode, bool) {
	return protocol.ParseWireEnum(s, AllHostIslandTriggerModes)
}

func (m *HostIslandTriggerMode) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostIslandTriggerMode", ParseHostIslandTriggerMode, m)
}

type HostIslandCompactStyle string

const (
	HostIslandCompactStyleAvatarsAndAction HostIslandCompactStyle = "avatarsAndAction"
	HostIslandCompactStyleCountDots        HostIslandCompactStyle = "countDots"
	HostIslandCompactStyleMinimalBar       HostIslandCompactStyle = "minimalBar"
)

var AllHostIslandCompactStyles = []HostIslandCompactStyle{
	HostIslandCompactStyleAvatarsAndAction,
	HostIslandCompactStyleCountDots,
	HostIslandCompactStyleMinimalBar,
}

func ParseHostIslandCompactStyle(s string) (HostIslandCompactStyle, bool) {
	return protocol.ParseWireEnum(s, AllHostIslandCompactStyles)
}

func (s *HostIslandCompactStyle) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostIslandCompactStyle", ParseHostIslandCompactStyle, s)
}

type HostIslandAgentVisibility string

const (
	HostIslandAgentVisibilityPinned     HostIslandAgentVisibility = "pinned"
	HostIslandAgentVisibilityNormal     HostIslandAgentVisibility = "normal"
	HostIslandAgentVisibilityAlertsOnly HostIslandAgentVisibility = "alertsOnly"
	HostIslandAgentVisibilityMuted      HostIslandAgentVisibility = "muted"
)

var AllHostIslandAgentVisibilities = []HostIslandAgentVisibility{
	HostIslandAgentVisibilityPinned,
	HostIslandAgentVisibilityNormal,
	HostIslandAgentVisibilityAlertsOnly,
	HostIslandAgentVisibilityMuted,
}

func ParseHostIslandAgentVisibility(s string) (HostIslandAgentVisibility, bool) {
	return protocol.ParseWireEnum(s, AllHostIslandAgentVisibilities)
}

func (v *HostIslandAgentVisibility) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostIslandAgentVisibility", ParseHostIslandAgentVisibility, v)
}

type HostIslandAgentPolicy struct {
	Visibility       *HostIslandAgentVisibility `json:"visibility,omitempty"`
	RingTone         *string                    `json:"ringTone,omitempty"`
	ShowRuntimeBadge *bool                      `json:"showRuntimeBadge,omitempty"`
}

type HostIslandPayload struct {
	Enabled       *bool                             `json:"enabled,omitempty"`
	TriggerMode   *HostIslandTriggerMode            `json:"triggerMode,omitempty"`
	CompactStyle  *HostIslandCompactStyle           `json:"compactStyle,omitempty"`
	RedactDetails *bool                             `json:"redactDetails,omitempty"`
	AgentPolicies *map[string]HostIslandAgentPolicy `json:"agentPolicies,omitempty"`
}

type HostIslandActivityKind string

const (
	HostIslandActivityKindEditing    HostIslandActivityKind = "editing"
	HostIslandActivityKindRunningCmd HostIslandActivityKind = "runningCmd"
	HostIslandActivityKindThinking   HostIslandActivityKind = "thinking"
	HostIslandActivityKindSearching  HostIslandActivityKind = "searching"
	HostIslandActivityKindAsking     HostIslandActivityKind = "asking"
	HostIslandActivityKindReviewing  HostIslandActivityKind = "reviewing"
	HostIslandActivityKindError      HostIslandActivityKind = "error"
	HostIslandActivityKindWorking    HostIslandActivityKind = "working"
)

var AllHostIslandActivityKinds = []HostIslandActivityKind{
	HostIslandActivityKindEditing,
	HostIslandActivityKindRunningCmd,
	HostIslandActivityKindThinking,
	HostIslandActivityKindSearching,
	HostIslandActivityKindAsking,
	HostIslandActivityKindReviewing,
	HostIslandActivityKindError,
	HostIslandActivityKindWorking,
}

func ParseHostIslandActivityKind(s string) (HostIslandActivityKind, bool) {
	return protocol.ParseWireEnum(s, AllHostIslandActivityKinds)
}

func (k *HostIslandActivityKind) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "HostIslandActivityKind", ParseHostIslandActivityKind, k)
}

type HostIslandGlanceRow struct {
	Issue            string                 `json:"issue"`
	Number           int64                  `json:"number"`
	Title            string                 `json:"title"`
	Doing            string                 `json:"doing"`
	Tone             string                 `json:"tone"`
	AgentId          *string                `json:"agentId"`
	AgentName        *string                `json:"agentName"`
	AgentCode        *string                `json:"agentCode"`
	AvatarPath       *string                `json:"avatarPath"`
	RuntimeIconPath  *string                `json:"runtimeIconPath"`
	ActivityKind     HostIslandActivityKind `json:"activityKind"`
	ActivityDetail   string                 `json:"activityDetail"`
	SinceMs          *int64                 `json:"sinceMs"`
	NeedsHuman       bool                   `json:"needsHuman"`
	RingTone         *string                `json:"ringTone"`
	ShowRuntimeBadge bool                   `json:"showRuntimeBadge"`
	CtaLabel         *string                `json:"ctaLabel,omitempty"`
}

type HostIslandGlanceStrip struct {
	Working string `json:"working"`
	Waiting string `json:"waiting"`
	Idle    string `json:"idle"`
}

type HostIslandGlance struct {
	Working      int                    `json:"working"`
	Waiting      int                    `json:"waiting"`
	Strip        HostIslandGlanceStrip  `json:"strip"`
	Rows         []HostIslandGlanceRow  `json:"rows"`
	CompactStyle HostIslandCompactStyle `json:"compactStyle"`
	TriggerMode  HostIslandTriggerMode  `json:"triggerMode"`
	// Locale is the BCP 47 tag the row/strip texts were said in ("zh-Hans" / "en").
	Locale string `json:"locale,omitempty"`
}

func (g HostIslandGlance) MarshalJSON() ([]byte, error) {
	type alias HostIslandGlance
	g.Rows = protocol.NonNilSlice(g.Rows)
	return json.Marshal(alias(g))
}

type HostIslandSettings struct {
	IslandEnabled       bool                             `json:"islandEnabled"`
	IslandTriggerMode   HostIslandTriggerMode            `json:"islandTriggerMode"`
	IslandCompactStyle  HostIslandCompactStyle           `json:"islandCompactStyle"`
	IslandRedactDetails bool                             `json:"islandRedactDetails"`
	IslandAgentPolicies map[string]HostIslandAgentPolicy `json:"islandAgentPolicies"`
}

func (s HostIslandSettings) MarshalJSON() ([]byte, error) {
	type alias HostIslandSettings
	s.IslandAgentPolicies = protocol.NonNilMap(s.IslandAgentPolicies)
	return json.Marshal(alias(s))
}
