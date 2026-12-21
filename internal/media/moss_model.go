package media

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
	LiveModelLive11       LiveModel = "moss-live-1.1"
	LiveModelLive20261203 LiveModel = "moss-live-1.1-2026-12-03"
	LiveModelLive         LiveModel = "moss-live-1.0"
	LiveModelLive20261102 LiveModel = "moss-live-1.0-2026-11-02"

	// DefaultLiveModel is the production MOSS Live 1.1 model alias on platform.moss.cn.
	DefaultLiveModel = LiveModelLive11
	// DefaultVoiceID is MOSS-Live-1.1's built-in "暖暖" voice UUID; sending explicit change_voice
	// during setup guarantees the server's TTS voice worker is bound before the first turn.
	DefaultVoiceID = "6c3152b1-1d4f-4e49-ade3-09f447712fec"
)

// AllLiveModels lists every LiveModel known to this client.
var AllLiveModels = []LiveModel{
	LiveModelLive11,
	LiveModelLive20261203,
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
