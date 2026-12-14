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
	return ParseWireEnum(s, AllCallStates)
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

// VoiceCallStatus projects live full-duplex MOSS Live call state onto InboxSlice and voice.call.* RPCs.
type VoiceCallStatus struct {
	State            CallState `json:"state"`
	TurnPhase        string    `json:"turnPhase,omitempty"`
	SessionId        string    `json:"sessionId,omitempty"`
	AgentId          string    `json:"agentId,omitempty"`
	Muted            bool      `json:"muted"`
	MicSilentWarning bool      `json:"micSilentWarning,omitempty"`
	Heard            string    `json:"heard,omitempty"`
	Said             string    `json:"said,omitempty"`
	ActiveTask       string    `json:"activeTask,omitempty"`
	Reason           string    `json:"reason,omitempty"`
	UpdatedAt        int64     `json:"updatedAt"`
}

// VoiceCallStartInput starts a full-duplex MOSS Live voice call (`voice.call.start`).
type VoiceCallStartInput struct {
	AgentId string `json:"agentId,omitempty"`
	Context string `json:"context,omitempty"`
}

// VoiceCallStopInput ends the active MOSS Live voice call (`voice.call.stop`).
type VoiceCallStopInput struct {
	Reason string `json:"reason,omitempty"`
}

// VoiceCallMuteInput toggles microphone mute on the active MOSS Live voice call (`voice.call.mute`).
type VoiceCallMuteInput struct {
	Muted bool `json:"muted"`
}

// VoiceCallSayInput injects typed user text into the active MOSS Live voice call (`voice.call.say`).
type VoiceCallSayInput struct {
	Text string `json:"text"`
}

type VoiceSettings struct {
	Persona     string `json:"persona"`
	Greeting    string `json:"greeting"`
	VoiceId     string `json:"voiceId,omitempty"`
	ActionModel string `json:"actionModel,omitempty"`
}

// SettingsUpdateVoice is a change to the voice settings: the keys it names.
type SettingsUpdateVoice struct {
	Persona     *string `json:"persona,omitempty"`
	Greeting    *string `json:"greeting,omitempty"`
	VoiceId     *string `json:"voiceId,omitempty"`
	ActionModel *string `json:"actionModel,omitempty"`
}
