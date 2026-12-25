package media

import (
	"context"
	"io"
	"sync"
	"sync/atomic"
	"time"
	"vibevalley.dev/vibevalley/internal/media/storage"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/voiceio"
)

// Media is the 11-state media job engine managing image, speech, multi-speaker,
// voice design, voice clone, transcription, and multimodal understanding jobs.
type Media struct {
	host          mediaHost
	moss          intMoss
	download      Fetcher
	held          *heldStore
	runsMu        sync.Mutex
	runs          map[string]*runningJob
	semaphores    kindSemaphores
	scheduleMu    sync.Mutex
	cleaningMu    sync.Mutex
	announcements *broadcaster[Announcement]
	streamsMu     sync.Mutex
	streams       map[string]*speechStreamSlot
	closed        atomic.Bool
	tasks         *kitcore.TaskGroup
}

// TaskPurpose indicates why MOSS delegated work to the client runner.
type TaskPurpose string

const (
	// TaskPurposeTask is a background long-running task; conversation continues concurrently.
	TaskPurposeTask TaskPurpose = "task"
	// TaskPurposeReasoning means the current turn waits briefly (timeout_ms) for the result.
	TaskPurposeReasoning TaskPurpose = "reasoning"
)

// ContextLine is one recent dialogue excerpt attached to a delegated Task.
type ContextLine struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// OutboundFrameKind identifies the variant of an OutboundFrame.
type OutboundFrameKind string

const (
	OutboundAttachSession      OutboundFrameKind = "attach_session"
	OutboundThinkingAppend     OutboundFrameKind = "session.thinking.append"
	OutboundCommentaryAppend   OutboundFrameKind = "session.commentary.append"
	OutboundInstructionsAppend OutboundFrameKind = "session.instructions.append"
	OutboundDelegationCancel   OutboundFrameKind = "session.delegation.cancel"
)

// OutboundFrame is a typed outbound frame emitted by DelegationBridge and ConnectLive.
type OutboundFrame struct {
	Kind         OutboundFrameKind
	SessionID    *string
	MemoryScope  *MemoryScope
	EventID      string
	DelegationID *string
	Content      string
	Status       *AppendStatus
}

// DelegationCreated is a validated session.delegation.created payload before binding to session_id.
type DelegationCreated struct {
	DelegationID string
	Objective    string
	Purpose      TaskPurpose
	Context      []ContextLine
	EventID      *string
	OwnerTurnID  *string
	OffsetMs     *uint64
	TimeoutMs    *uint64
}

// InboundEventKind identifies the variant of a decoded InboundEvent.
type InboundEventKind int

const (
	InboundOther InboundEventKind = iota
	InboundSessionAttached
	InboundDelegationCreated
	InboundDelegationCancelled
	InboundThinkingAppended
	InboundCommentaryAppended
	InboundInstructionsAppended
	InboundError
)

// InboundEvent is a typed inbound WebSocket event decoded once at the boundary for DelegationBridge.
type InboundEvent struct {
	Kind InboundEventKind

	// SessionAttached fields
	SessionID   string
	Delegation  string
	MemoryScope *string

	// DelegationCreated payload
	Created *DelegationCreated

	// DelegationCancelled / *Appended fields
	DelegationID  string
	Reason        *string
	EventID       *string
	ClientEventID *string

	// Error fields
	Code    *string
	Message *string
}

// MemoryScope selects session-scoped vs user-scoped memory on attach_session.
type MemoryScope string

const (
	MemoryScopeSession MemoryScope = "session"
	MemoryScopeUser    MemoryScope = "user"
)

// AppendStatus indicates progress/terminal state on append frames.
type AppendStatus string

const (
	AppendStatusCompleted  AppendStatus = "completed"
	AppendStatusInProgress AppendStatus = "in_progress"
	AppendStatusFailed     AppendStatus = "failed"
)

// ToolCall describes one function call requested by the voice model.
type ToolCall struct {
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// AudioProfile is the negotiated audio/video bitrate preset on media.configure / media.configured.
type AudioProfile string

const (
	AudioProfileStandard AudioProfile = "standard"
	AudioProfileLow      AudioProfile = "low"
	AudioProfileCustom   AudioProfile = "custom"
)

// ScenarioPreset controls turn-taking sensitivity in MOSS-Live-1.1 session.scenario.
type ScenarioPreset string

const (
	ScenarioEager    ScenarioPreset = "eager"
	ScenarioNormal   ScenarioPreset = "normal"
	ScenarioCautious ScenarioPreset = "cautious"
)

// WakePolicyType selects how a paused MOSS-Live-1.1 session wakes from standby.
type WakePolicyType string

const (
	WakePolicySpeech          WakePolicyType = "speech"
	WakePolicySpeechAndVision WakePolicyType = "speech_and_vision"
	WakePolicyNone            WakePolicyType = "none"
)

// WakePolicy configures server-side standby wake behavior when idle_timeout_s is enabled.
type WakePolicy struct {
	Type         WakePolicyType `json:"type"`
	VADThreshold *float64       `json:"vad_threshold,omitempty"`
}

// VideoCodec is a supported realtime video codec negotiated via media.configure / media.configured.
type VideoCodec string

const (
	VideoCodecVP8  VideoCodec = "vp8"
	VideoCodecVP9  VideoCodec = "vp9"
	VideoCodecH264 VideoCodec = "h264"
)

// VideoStreamSpec specifies MOSS-Live-1.1 video.stream parameters requested in media.configure
// (`codecs`) and echoed in media.configured (`codec`).
type VideoStreamSpec struct {
	Codecs             []VideoCodec `json:"codecs,omitempty"`
	Codec              VideoCodec   `json:"codec,omitempty"`
	FPS                *uint32      `json:"fps,omitempty"`
	BitrateKbps        *uint32      `json:"bitrate_kbps,omitempty"`
	KeyframeIntervalMs *uint32      `json:"keyframe_interval_ms,omitempty"`
	MaxLongSide        *uint32      `json:"max_long_side,omitempty"`
}

// VideoConfig specifies MOSS-Live-1.1 `video` negotiation and server frame-sampling options.
type VideoConfig struct {
	Stream      *VideoStreamSpec `json:"stream,omitempty"`
	MaxLongSide *uint32          `json:"max_long_side,omitempty"`
	JPEGQuality *float64         `json:"jpeg_quality,omitempty"`
	IntervalMs  *uint32          `json:"interval_ms,omitempty"`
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

// Setup configures everything a MOSS Live Session asks for.
// Session.Resume returns a cloned Setup with attach.SessionID filled in.
type Setup struct {
	endpoint endpoint
	attach   attachPayload
	voice    string
	session  sessionPatch
	media    mediaConfig
	context  *clientContext
	mic      bool
}

// Deps declares the explicit, immutable dependencies of the Media service.
type Deps struct {
	MediaRepo           *store.MediaRepo
	StorageRepo         *store.StorageRepo
	Storage             storage.Backend
	Clock               kitcore.Clock
	Home                string
	MarkDirty           func(protocol.SliceMask)
	BumpDomain          func(...protocol.DomainStampKind)
	SceneAccount        func(protocol.ProviderScene) (*protocol.SceneAccount, bool)
	ProviderAccount     func(providerID, model string) (*protocol.SceneAccount, bool)
	ResolveChannelAgent func(ctx context.Context, channelID string) string
	HTTPFetcher         Fetcher
	DownloadFetcher     Fetcher
}

// Service owns CAS attachments, media inputs, SQL-backed async media jobs, and media library items.
type Service struct {
	mediaRepo           *store.MediaRepo
	storageRepo         *store.StorageRepo
	storage             storage.Backend
	clock               kitcore.Clock
	home                string
	markDirty           func(protocol.SliceMask)
	bumpDomain          func(...protocol.DomainStampKind)
	sceneAccount        func(protocol.ProviderScene) (*protocol.SceneAccount, bool)
	providerAccount     func(providerID, model string) (*protocol.SceneAccount, bool)
	resolveChannelAgent func(ctx context.Context, channelID string) string
	httpFetcher         Fetcher
	downloadFetcher     Fetcher
	engine              *Media
}

// Phase is the 11-state internal media job phase machine.
type Phase string

const (
	PhaseAuthorized     Phase = "authorized"
	PhaseQueued         Phase = "queued"
	PhaseUploading      Phase = "uploading"
	PhaseGenerating     Phase = "generating"
	PhaseDownloading    Phase = "downloading"
	PhaseReady          Phase = "ready"
	PhaseIncomplete     Phase = "incomplete"
	PhaseFailed         Phase = "failed"
	PhaseUnknown        Phase = "unknown"
	PhaseCanceled       Phase = "canceled"
	PhaseDownloadFailed Phase = "download_failed"
)

var (
	// AllPhases lists all 11 states in the media job state machine.
	allPhases = []Phase{
		PhaseAuthorized,
		PhaseQueued,
		PhaseUploading,
		PhaseGenerating,
		PhaseDownloading,
		PhaseReady,
		PhaseIncomplete,
		PhaseFailed,
		PhaseUnknown,
		PhaseCanceled,
		PhaseDownloadFailed,
	}
	// EndedPhases lists the 6 terminal/settled states.
	endedPhases = []Phase{
		PhaseReady,
		PhaseIncomplete,
		PhaseFailed,
		PhaseUnknown,
		PhaseCanceled,
		PhaseDownloadFailed,
	}
	// ActivePhases lists the 5 active phases in the media job state machine.
	intActivePhases = []Phase{
		PhaseAuthorized,
		PhaseQueued,
		PhaseUploading,
		PhaseGenerating,
		PhaseDownloading,
	}
	// ActivePhaseStrings lists the 5 active phases counted toward the 8-job admission cap.
	ActivePhaseStrings = []string{"queued", "generating", "downloading", "authorized", "uploading"}
	// WaitingPhaseStrings lists the phases picked up by the scheduler.
	waitingPhaseStrings = []string{"queued", "generating", "downloading"}
)

// RemoteState tracks the lifecycle of a file uploaded to the vendor.
type RemoteState string

const (
	RemoteStateUploading RemoteState = "uploading"
	RemoteStateReady     RemoteState = "ready"
	RemoteStateRejected  RemoteState = "rejected"
	RemoteStateUnknown   RemoteState = "unknown"
	RemoteStateDeleted   RemoteState = "deleted"
)

// RemoteFile tracks a vendor-uploaded input file so cleanup can delete it reliably.
type RemoteFile struct {
	Input    string      `json:"input"`
	Filename string      `json:"filename"`
	State    RemoteState `json:"state"`
	RemoteID *string     `json:"remoteId,omitempty"`
}

// Ask is the tagged union of all 7 media request kinds persisted inside Record.
type Ask struct {
	Kind          string                              `json:"kind"`
	Image         *protocol.MediaImageRequest         `json:"-"`
	Speech        *protocol.MediaSpeechRequest        `json:"-"`
	Speakers      *protocol.MediaSpeakersRequest      `json:"-"`
	VoiceDesign   *protocol.MediaVoiceDesignRequest   `json:"-"`
	Clone         *protocol.MediaCloneRequest         `json:"-"`
	Transcription *protocol.MediaTranscriptionRequest `json:"-"`
	Understanding *protocol.MediaUnderstandingRequest `json:"-"`
}

// RecordUsage holds either image or audio usage inside a persisted Record.
type RecordUsage struct {
	Image *protocol.MediaImageUsage `json:"image,omitempty"`
	Audio *protocol.MediaAudioUsage `json:"audio,omitempty"`
}

// Record is the persisted internal state of any media job.
type Record struct {
	Ask           Ask                                       `json:"ask"`
	Source        protocol.MediaSource                      `json:"source"`
	Model         string                                    `json:"model"`
	Connection    string                                    `json:"connection"`
	Revision      int64                                     `json:"revision"`
	Fingerprint   string                                    `json:"fingerprint"`
	Phase         Phase                                     `json:"phase"`
	Problem       string                                    `json:"problem"`
	RemoteTask    *string                                   `json:"remoteTask,omitempty"`
	URL           *string                                   `json:"url,omitempty"`
	Usage         *RecordUsage                              `json:"usage,omitempty"`
	Metadata      *protocol.MediaAudioMetadata              `json:"metadata,omitempty"`
	ResultFormat  *protocol.MediaAudioFormat                `json:"resultFormat,omitempty"`
	ContentType   *string                                   `json:"contentType,omitempty"`
	Attachment    *protocol.Attachment                      `json:"attachment,omitempty"`
	ResultInput   *protocol.MediaInputReference             `json:"resultInput,omitempty"`
	Released      bool                                      `json:"released"`
	Input         *protocol.MediaInputReference             `json:"input,omitempty"`
	Inputs        []protocol.MediaInputReference            `json:"inputs,omitempty"`
	PreviewInput  *string                                   `json:"previewInput,omitempty"`
	Made          *protocol.MediaAudioResult                `json:"made,omitempty"`
	Understood    *protocol.MediaUnderstandingResult        `json:"understood,omitempty"`
	Authorization *protocol.MediaUnderstandingAuthorization `json:"authorization,omitempty"`
	Remote        []RemoteFile                              `json:"remote,omitempty"`
	Cleanup       *protocol.MediaCleanup                    `json:"cleanup,omitempty"`
	CreatedAt     int64                                     `json:"createdAt"`
	UpdatedAt     int64                                     `json:"updatedAt"`
}

// Announcement is emitted (and persisted to transactional outbox) when an
// orchestrator-originated image job becomes ready.
type Announcement struct {
	From        string   `json:"from"`
	Channel     string   `json:"channel"`
	Text        string   `json:"text"`
	Attachments []string `json:"attachments"`
	SendKey     string   `json:"sendKey"`
}

// SpeechStreamEventPayload aliases protocol.MediaSpeechEvent for streamed speech SSE delivery.
type SpeechStreamEventPayload = protocol.MediaSpeechEvent

// SpeechClaim is returned when a caller claims a streamed speech job's SSE feed.
type SpeechClaim struct {
	Events <-chan SpeechStreamEventPayload
	// Gone must be called once when the reader disconnects; cancels asynchronously.
	Gone func()
}

// HTTPRequest is the narrow outbound HTTP request passed to Fetcher.
type HTTPRequest struct {
	Method  string
	URL     string
	Headers [][2]string
	Body    io.Reader
	Timeout time.Duration
}

// HTTPResponse is the narrow outbound HTTP response returned by Fetcher.
type HTTPResponse struct {
	Status  int
	Headers [][2]string
	Body    io.ReadCloser
}

// Fetcher abstracts outbound HTTP requests so unit tests run 100% offline.
type Fetcher interface {
	Fetch(ctx context.Context, req HTTPRequest) (*HTTPResponse, error)
}

// FetchFunc adapts a plain function to Fetcher.
type FetchFunc func(ctx context.Context, req HTTPRequest) (*HTTPResponse, error)

// ASRPhase represents the dictation runtime phase.
type ASRPhase string

const (
	ASRPhaseIdle       ASRPhase = "idle"
	ASRPhaseConnecting ASRPhase = "connecting"
	ASRPhaseListening  ASRPhase = "listening"
	ASRPhaseFinishing  ASRPhase = "finishing"
	ASRPhasePolishing  ASRPhase = "polishing"
)

// ASRState is the observable dictation state.
type ASRState struct {
	Phase    ASRPhase `json:"phase"`
	Text     string   `json:"text"`
	Partial  string   `json:"partial"`
	RawText  *string  `json:"rawText,omitempty"`
	MicLevel float64  `json:"micLevel"`
	Problem  *string  `json:"problem,omitempty"`
}

// AudioLease is a releasable audio device reservation (output, capture, or full-duplex call).
type AudioLease = voiceio.Lease

// PcmFormat describes signed 16-bit little-endian PCM parameters.
type PcmFormat = voiceio.PcmFormat

// VoiceAudioHost is the platform audio I/O backend implemented by desktop/mobile hosts
// (via kit/voiceio) or fake test backends.
type VoiceAudioHost interface {
	ReserveOutput() (AudioLease, error)
	ReserveCapture() (AudioLease, error)
	ReserveForCall() (AudioLease, error)
	OutputReserved() bool
	CaptureReserved() bool
	StartPCM(format PcmFormat) error
	StartCallDuplex(format PcmFormat) error
	AppendBytes(pcm []byte) error
	QueuedSeconds() float64
	CompletedFrames() uint64
	StopOutput()
	CaptureStart() error
	CaptureRead() ([]byte, error)
	CaptureStop()
}

// EngineAudioHost adapts a kit/voiceio.Engine to VoiceAudioHost.
type EngineAudioHost struct {
	engine *voiceio.Engine
}

// LiveVoicePhase represents the connection lifecycle of a MOSS Live call.
type LiveVoicePhase string

const (
	LiveVoicePhaseIdle         LiveVoicePhase = "idle"
	LiveVoicePhaseConnecting   LiveVoicePhase = "connecting"
	LiveVoicePhaseLive         LiveVoicePhase = "live"
	LiveVoicePhaseReconnecting LiveVoicePhase = "reconnecting"
	LiveVoicePhaseStopping     LiveVoicePhase = "stopping"
)

// LiveVoiceTurnPhase represents the conversational turn phase during a live call.
type LiveVoiceTurnPhase string

const (
	LiveVoiceTurnIdle         LiveVoiceTurnPhase = "idle"
	LiveVoiceTurnListening    LiveVoiceTurnPhase = "listening"
	LiveVoiceTurnPaused       LiveVoiceTurnPhase = "paused"
	LiveVoiceTurnUserSpeaking LiveVoiceTurnPhase = "user_speaking"
	LiveVoiceTurnThinking     LiveVoiceTurnPhase = "thinking"
	LiveVoiceTurnSpeaking     LiveVoiceTurnPhase = "speaking"
	LiveVoiceTurnDelegating   LiveVoiceTurnPhase = "delegating"
)

// VoiceTrajectoryEvent is one typed entry in the live call conversation trajectory.
type VoiceTrajectoryEvent struct {
	Seq      int64  `json:"seq"`
	Revision int64  `json:"revision"`
	Time     int64  `json:"time"`
	Run      string `json:"run"`
	Kind     string `json:"kind"` // "user_message" | "assistant_message" | "tool_call" | "tool_result"
	Text     string `json:"text"`
	Tool     string `json:"tool,omitempty"`
	Input    string `json:"input,omitempty"`
	Output   string `json:"output,omitempty"`
	CallSeq  *int64 `json:"call,omitempty"`
	OK       *bool  `json:"ok,omitempty"`
}

// LiveVoiceState is the observable state of a MOSS Live voice call runtime.
type LiveVoiceState struct {
	Phase            LiveVoicePhase         `json:"phase"`
	TurnPhase        LiveVoiceTurnPhase     `json:"turnPhase"`
	SessionID        string                 `json:"sessionId,omitempty"`
	Muted            bool                   `json:"muted"`
	MicLevel         float64                `json:"micLevel"`
	MicSilentWarning bool                   `json:"micSilentWarning"`
	ReconnectAttempt uint32                 `json:"reconnectAttempt"`
	Heard            string                 `json:"heard"`
	Said             string                 `json:"said"`
	Problem          *string                `json:"problem,omitempty"`
	Trajectory       []VoiceTrajectoryEvent `json:"trajectory,omitempty"`
}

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
	ScenarioPreset ScenarioPreset
	Delegation     *OutboundFrame
}

// LiveVoiceLine is the per-call MOSS realtime line handle consumed by the voice pipeline.
type LiveVoiceLine interface {
	Setup() Setup
	BearerToken() string
	TakeOutgoing() <-chan LiveVoiceOutbound
	OnReady()
	OnToolCall(call ToolCall)
	OnToolCancelled(callID string)
	OnDelegationEvent(event InboundEvent)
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

// VoiceRuntime owns isolated single-owner slots for full-duplex MOSS Live calls,
// ASR dictation, and streamed TTS playback, along with per-instance barge-in
// speech-hold and semantic state observer hooks.
type VoiceRuntime struct {
	live   *ownerSlot[LiveVoiceState]
	asr    *ownerSlot[ASRState]
	speech *ownerSlot[SpeechAudioState]

	userSayMu sync.Mutex
	userSayTx chan string

	stateObsMu sync.RWMutex
	stateObsFn func(LiveVoiceState)

	speechHoldUntilNs atomic.Int64
}

// VoiceDeps declares the explicit, immutable dependencies of the Voice workflow service.
type VoiceDeps struct {
	Readiness   func() map[protocol.Feature]protocol.Readiness
	MossAccount func() (apiKey, wsURL, model string, ok bool)
	Clock       kitcore.Clock
	Runtime     *VoiceRuntime
	Port        VoiceCallPort
	NextSeq     func(ctx context.Context) int64
	MarkDirty   func(protocol.SliceMask)
}

// VoiceCallPort abstracts the active live voice transport (MOSS Live or fake test port).
type VoiceCallPort interface {
	StartCall(ctx context.Context, agentID string) error
	StopCall(ctx context.Context, reason string) error
	State() protocol.CallState
}

// VoiceService coordinates live voice call state transitions directly over its owned VoiceRuntime
// without maintaining a shadow LiveVoiceState mirror.
type VoiceService struct {
	mu          sync.Mutex
	readiness   func() map[protocol.Feature]protocol.Readiness
	mossAccount func() (apiKey, wsURL, model string, ok bool)
	clock       kitcore.Clock
	rt          *VoiceRuntime
	port        VoiceCallPort
	nextSeq     func(ctx context.Context) int64
	markDirty   func(protocol.SliceMask)

	agentID    string
	stopReason string
	updatedAt  int64
}

// SpeechAudioPhase represents the playback phase of streamed TTS audio.
type SpeechAudioPhase string

const (
	SpeechAudioPhaseIdle     SpeechAudioPhase = "idle"
	SpeechAudioPhasePlaying  SpeechAudioPhase = "playing"
	SpeechAudioPhaseDraining SpeechAudioPhase = "draining"
	SpeechAudioPhaseStopping SpeechAudioPhase = "stopping"
)

// SpeechAudioState is the observable state of a streamed speech playback session.
type SpeechAudioState struct {
	Phase   SpeechAudioPhase `json:"phase"`
	Problem *string          `json:"problem,omitempty"`
}

// NewThinkingAppendFrame builds a session.thinking.append frame.
func NewThinkingAppendFrame(eventID, delegationID, content string, status AppendStatus) OutboundFrame {
	return newThinkingAppendFrameImpl(eventID, delegationID, content, status)
}

// NewCommentaryAppendFrame builds a session.commentary.append frame.
func NewCommentaryAppendFrame(eventID, delegationID, content string, status AppendStatus) OutboundFrame {
	return newCommentaryAppendFrameImpl(eventID, delegationID, content, status)
}

// ParseLiveModel validates a wire model identifier.
func ParseLiveModel(s string) (LiveModel, error) {
	return parseLiveModelImpl(s)
}

// CallSetup configures a two-way MOSS Live voice call
// (16 kHz PCM16 uplink, 48 kHz PCM16 downlink, client playback receipts).
func CallSetup(model LiveModel) Setup {
	return callSetupImpl(model)
}

// DictationSetup configures a dictation-only MOSS Live ASR session
// (16 kHz PCM16 uplink, server playback, empty tool list).
func DictationSetup(model LiveModel) Setup {
	return dictationSetupImpl(model)
}

// Open boots the Media Service, marks interrupted uploading media inputs failed,
// and opens the underlying Media job engine with restart recovery.
func Open(ctx context.Context, deps Deps) (*Service, error) {
	return openImpl(ctx, deps)
}

// Fingerprint computes the lowercase hex SHA-256 of an API key.
func Fingerprint(key string) string {
	return fingerprintImpl(key)
}

// WAVHeaderPCM16 builds a 44-byte RIFF/WAVE header for PCM16 audio data of dataBytes length.
func WAVHeaderPCM16(sampleRate uint32, channels uint16, dataBytes uint32) []byte {
	return wAVHeaderPCM16Impl(sampleRate, channels, dataBytes)
}

// NewEngineAudioHost wraps engine as a VoiceAudioHost.
func NewEngineAudioHost(engine *voiceio.Engine) *EngineAudioHost {
	return newEngineAudioHostImpl(engine)
}

// InstallAudioHost installs the process-wide platform audio backend at startup.
func InstallAudioHost(host VoiceAudioHost) {
	installAudioHostImpl(host)
}

// InstalledAudioHost returns the installed VoiceAudioHost or HostNotInstalled error.
func InstalledAudioHost() (VoiceAudioHost, error) {
	return installedAudioHostImpl()
}

// NewVoiceService creates a VoiceService in Idle state owning an isolated VoiceRuntime.
func NewVoiceService(deps VoiceDeps) *VoiceService {
	return newVoiceServiceImpl(deps)
}
