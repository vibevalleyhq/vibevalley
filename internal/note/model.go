package note

import "vibevalley.dev/vibevalley/internal/protocol"

// BaseDateBounds describes parsed start/end bounds for a Base date cell value.
type BaseDateBounds struct {
	IsRange bool    `json:"isRange"`
	Start   *string `json:"start,omitempty"`
	End     *string `json:"end,omitempty"`
}

// BaseRatingRange describes min/max bounds for a Base rating column.
type BaseRatingRange struct {
	Min protocol.JsNumber `json:"min"`
	Max protocol.JsNumber `json:"max"`
}

// VerifyMethod classifies how an acceptance criterion row is verified.
type VerifyMethod string

const (
	VerifyMethodTest   VerifyMethod = "test"
	VerifyMethodVdp    VerifyMethod = "vdp"
	VerifyMethodManual VerifyMethod = "manual"
)

func ParseVerifyMethod(s string) (VerifyMethod, bool) {
	switch VerifyMethod(s) {
	case VerifyMethodTest, VerifyMethodVdp, VerifyMethodManual:
		return VerifyMethod(s), true
	default:
		return "", false
	}
}

func (m *VerifyMethod) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "VerifyMethod", ParseVerifyMethod, m)
}

// AcceptanceCheck is a worker verdict written into an acceptance table row.
type AcceptanceCheck struct {
	Row     string                    `json:"row"`
	Result  protocol.AcceptanceResult `json:"result"`
	Proof   string                    `json:"proof"`
	Compare []protocol.ComparePair    `json:"compare,omitempty"`
}
