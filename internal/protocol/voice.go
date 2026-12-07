package protocol

type CallState string

const (
	CallStateIdle       CallState = "idle"
	CallStateConnecting CallState = "connecting"
	CallStateLive       CallState = "live"
	CallStateEnding     CallState = "ending"
	CallStateError      CallState = "error"
)

var AllCallStates = []CallState{
	CallStateIdle,
	CallStateConnecting,
	CallStateLive,
	CallStateEnding,
	CallStateError,
}

func ParseCallState(s string) (CallState, bool) {
	switch CallState(s) {
	case CallStateIdle, CallStateConnecting, CallStateLive, CallStateEnding, CallStateError:
		return CallState(s), true
	default:
		return "", false
	}
}

func (c *CallState) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "CallState", ParseCallState, c)
}

type FactCallChanged struct {
	At     int64     `json:"at"`
	State  CallState `json:"state"`
	Reason string    `json:"reason"`
}

type VoiceCall struct {
	AgentId string `json:"agentId"`
}

type VoiceGrant struct {
	Channel string `json:"channel"`
	Uid     string `json:"uid"`
}

type VoiceSettings struct {
	Persona  string `json:"persona"`
	Greeting string `json:"greeting"`
}

// SettingsUpdateVoice is a change to the voice settings: the keys it names.
type SettingsUpdateVoice struct {
	Persona  *string `json:"persona,omitempty"`
	Greeting *string `json:"greeting,omitempty"`
}
