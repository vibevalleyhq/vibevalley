package note

import "vibevalley.dev/vibevalley/internal/protocol"

// BaseDateBounds describes parsed start/end bounds for a Base date cell value.
type baseDateBounds struct {
	IsRange bool    `json:"isRange"`
	Start   *string `json:"start,omitempty"`
	End     *string `json:"end,omitempty"`
}

// BaseRatingRange describes min/max bounds for a Base rating column.
type baseRatingRange struct {
	Min protocol.JsNumber `json:"min"`
	Max protocol.JsNumber `json:"max"`
}

// VerifyMethod classifies how an acceptance criterion row is verified.
type verifyMethod string

const (
	verifyMethodTest   verifyMethod = "test"
	verifyMethodVdp    verifyMethod = "vdp"
	verifyMethodManual verifyMethod = "manual"
)

func parseVerifyMethod(s string) (verifyMethod, bool) {
	switch verifyMethod(s) {
	case verifyMethodTest, verifyMethodVdp, verifyMethodManual:
		return verifyMethod(s), true
	default:
		return "", false
	}
}

func (m *verifyMethod) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "VerifyMethod", parseVerifyMethod, m)
}

// AcceptanceCheck is a worker verdict written into an acceptance table row.
type acceptanceCheck struct {
	Row     string                    `json:"row"`
	Result  protocol.AcceptanceResult `json:"result"`
	Proof   string                    `json:"proof"`
	Compare []protocol.ComparePair    `json:"compare,omitempty"`
}
