package moss

import (
	"encoding/json"
	"fmt"
)

// LiveURL is the default MOSS Live realtime WebSocket endpoint.
const LiveURL = "wss://api.mosi.cn/v1/realtime"

// UnknownModel is returned when parsing or unmarshaling an unrecognized MOSS Live model id.
type UnknownModel struct {
	Raw string
}

func (e UnknownModel) Error() string {
	return fmt.Sprintf("`%s` is not a MOSS Live model this client knows", e.Raw)
}

// LiveModel identifies a supported MOSS Live realtime conversation / interpretation model.
type LiveModel string

const (
	LiveModelLive         LiveModel = "moss-live-1.0"
	LiveModelLive20261102 LiveModel = "moss-live-1.0-2026-11-02"
)

// AllLiveModels lists every LiveModel known to this client.
var AllLiveModels = []LiveModel{
	LiveModelLive,
	LiveModelLive20261102,
}

// ParseLiveModel validates a wire model identifier.
func ParseLiveModel(s string) (LiveModel, error) {
	for _, m := range AllLiveModels {
		if string(m) == s {
			return m, nil
		}
	}
	return "", UnknownModel{Raw: s}
}

// String returns the wire model identifier.
func (m LiveModel) String() string {
	return string(m)
}

// Valid reports whether m is one of the known MOSS Live models.
func (m LiveModel) Valid() bool {
	_, err := ParseLiveModel(string(m))
	return err == nil
}

// MarshalJSON serializes the model id as a JSON string, refusing unknown models.
func (m LiveModel) MarshalJSON() ([]byte, error) {
	if !m.Valid() {
		return nil, UnknownModel{Raw: string(m)}
	}
	return json.Marshal(string(m))
}

// UnmarshalJSON parses a JSON string into a known LiveModel.
func (m *LiveModel) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	parsed, err := ParseLiveModel(raw)
	if err != nil {
		return err
	}
	*m = parsed
	return nil
}
