package voice

import (
	"context"

	"vibevalley.dev/vibevalley/internal/media/moss"
)

// VoiceGrant represents a one-time voice session credential issued by the server.
type VoiceGrant struct {
	Channel   string `json:"channel"`
	UID       string `json:"uid"`
	ExpiresAt int64  `json:"expiresAt,omitempty"`
}

// VoiceCall identifies an active server-registered voice call.
type VoiceCall struct {
	AgentID string `json:"agentId"`
	Channel string `json:"channel"`
	UID     string `json:"uid"`
}

// LiveVoiceOutboundKind discriminates server-queued outbound messages onto an active MOSS Live call.
type LiveVoiceOutboundKind uint8

const (
	LiveVoiceOutboundCommentary LiveVoiceOutboundKind = iota
	LiveVoiceOutboundContextUpdate
	LiveVoiceOutboundToolAnswer
	LiveVoiceOutboundDelegation
	LiveVoiceOutboundSpeech
	LiveVoiceOutboundImageContext
	LiveVoiceOutboundImagePrompt
	LiveVoiceOutboundScenario
)

// LiveVoiceOutbound is an outbound message queued by the server onto an active MOSS Live call.
type LiveVoiceOutbound struct {
	Kind           LiveVoiceOutboundKind
	EventID        string
	ItemID         string
	Content        string
	CallID         string
	Output         string
	IsError        bool
	Interrupt      bool
	ImageDataURLs  []string
	ScenarioPreset moss.ScenarioPreset
	Delegation     *moss.OutboundFrame
}

// LiveVoiceLine is the per-call MOSS realtime line handle consumed by the voice pipeline.
type LiveVoiceLine interface {
	Setup() moss.Setup
	BearerToken() string
	TakeOutgoing() <-chan LiveVoiceOutbound
	OnReady()
	OnToolCall(call moss.ToolCall)
	OnToolCancelled(callID string)
	OnDelegationEvent(event moss.InboundEvent)
}

// LiveVoicePort is the narrow server port consumed by cross-platform voice runtimes
// (live calls and composer dictation ASR).
type LiveVoicePort interface {
	Grant() (VoiceGrant, error)
	MossLine() (LiveVoiceLine, error)
	ASRLine() (LiveVoiceLine, error)
	CanTranscribe() bool
	TranscribeWAV(ctx context.Context, wav []byte) (string, error)
	PolishTranscript(ctx context.Context, raw string) (string, error)
	Start(channel, uid string) (VoiceCall, error)
	Heard(agentID, text string, turn *string) error
	Said(agentID, text string) error
	Stop(agentID string)
}
