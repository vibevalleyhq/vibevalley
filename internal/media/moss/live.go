package moss

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	// TextFrameMax is the cap on one inbound text frame (256 KiB).
	TextFrameMax = 256 * 1024
	// PersonaPromptChars is the maximum persona prompt rune length.
	PersonaPromptChars = 8000
	// InstructionsChars is the maximum cumulative instructions rune length.
	InstructionsChars = 16_000
	// ScenarioDescChars is the maximum scenario description rune length.
	ScenarioDescChars = 4000
	// SpeechChars is the maximum response.create speech rune length.
	SpeechChars = 2000
	// ResponseInstructionsChars is the maximum response.create instructions rune length.
	ResponseInstructionsChars = 4000
	// MessageTextChars is the maximum conversation.item.create text rune length.
	MessageTextChars = 8000
	// ToolsMax is the maximum number of tools registered on a session.
	ToolsMax = 128
	// ToolNameChars is the maximum tool name rune length.
	ToolNameChars = 64
	// AppendChars is the maximum rune length of a single append frame.
	AppendChars = 2000
	// EventIDBytes is the maximum UTF-8 byte length of an event_id.
	EventIDBytes = 256
	// IDBytes is the maximum UTF-8 byte length of MOSS identifiers (session, run, turn, chunk, call).
	IDBytes = 256
)

// SplitInstructionChunks splits text into MOSS-bounded commentary/instruction chunks
// (at most AppendChars Unicode runes each, after trimming surrounding whitespace).
func SplitInstructionChunks(text string) []string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) == 0 {
		return nil
	}
	out := make([]string, 0, (len(runes)+AppendChars-1)/AppendChars)
	for i := 0; i < len(runes); i += AppendChars {
		end := min(i+AppendChars, len(runes))
		out = append(out, string(runes[i:end]))
	}
	return out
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

// NewToolCall constructs a ToolCall.
func NewToolCall(callID, name, arguments string) ToolCall {
	return ToolCall{CallID: callID, Name: name, Arguments: arguments}
}

// DecodeArguments unmarshals the JSON arguments text into dst.
func (tc ToolCall) DecodeArguments(dst any) error {
	return json.Unmarshal([]byte(tc.Arguments), dst)
}

// LiveFrame is an encoded-on-demand outbound MOSS Live control frame produced by Session.
type LiveFrame struct {
	event clientEvent
}

// ToJSON serializes this LiveFrame to its wire JSON representation.
func (f LiveFrame) ToJSON() string { return f.event.encode() }

// Action returns the wire action name of this LiveFrame.
func (f LiveFrame) Action() string { return f.event.action }

type endpoint struct {
	baseURL string
	model   LiveModel
	user    string
}

func newEndpoint(model LiveModel) endpoint { return endpoint{baseURL: LiveURL, model: model} }

func (e endpoint) url() string {
	base := strings.TrimSpace(e.baseURL)
	if base == "" {
		base = LiveURL
	}
	pairs := []string{"model=" + url.QueryEscape(e.model.String())}
	if e.user != "" {
		pairs = append(pairs, "user="+url.QueryEscape(e.user))
	}
	return base + "?" + strings.Join(pairs, "&")
}

type delegationMode string

const (
	delegationNone   delegationMode = "none"
	delegationServer delegationMode = "server"
	delegationClient delegationMode = "client"
)

type delegationWire struct {
	Type delegationMode `json:"type"`
}

type attachPayload struct {
	SessionID   string
	MemoryScope MemoryScope
	Delegation  delegationMode
}

func defaultAttachPayload() attachPayload {
	return attachPayload{MemoryScope: MemoryScopeSession, Delegation: delegationNone}
}

type patchState uint8

const (
	patchKeep patchState = iota
	patchReset
	patchSet
)

type personaPatch struct {
	state patchState
	value persona
}

type persona struct {
	Name    string   `json:"name"`
	Aliases []string `json:"aliases,omitempty"`
	Prompt  string   `json:"prompt"`
}

type executionMode string

const (
	executionModeSync        executionMode = "sync"
	executionModeAsyncQuery  executionMode = "async_query"
	executionModeAsyncEffect executionMode = "async_effect"
)

type toolSpec struct {
	Kind          string          `json:"type"`
	Name          string          `json:"name"`
	Description   string          `json:"description"`
	Parameters    json.RawMessage `json:"parameters"`
	ExecutionMode executionMode   `json:"execution_mode"`
	ReadOnly      bool            `json:"read_only,omitempty"`
}

func newFunctionTool(name, description string, parameters any, mode executionMode) (toolSpec, error) {
	raw, err := json.Marshal(parameters)
	if err != nil {
		return toolSpec{}, err
	}
	return toolSpec{
		Kind:          "function",
		Name:          name,
		Description:   description,
		Parameters:    json.RawMessage(raw),
		ExecutionMode: mode,
	}, nil
}

func (t toolSpec) withReadOnly() toolSpec {
	t.ReadOnly = true
	return t
}

func (t toolSpec) check() error {
	if err := limitChars("tool name", t.Name, 1, ToolNameChars); err != nil {
		return err
	}
	for i := 0; i < len(t.Name); i++ {
		c := t.Name[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
		if !isAlphaNum {
			return newLimit("tool name", t.Name, "letters, digits and underscores")
		}
	}
	return nil
}

var allowedReplyLanguages = map[string]bool{
	"": true, "auto": true,
	"zh": true, "en": true, "ja": true, "ko": true, "de": true, "fr": true,
	"es": true, "ru": true, "it": true, "pt": true, "tr": true, "el": true,
	"id": true, "ms": true,
}

type sessionPatch struct {
	persona       personaPatch
	instructions  *string
	tools         *[]toolSpec
	replyLanguage *string
	scenario      *ScenarioConfig
	idleTimeoutS  *uint32
	wakePolicy    *WakePolicy
}

func (p sessionPatch) clone() sessionPatch {
	cp := sessionPatch{persona: p.persona}
	if len(p.persona.value.Aliases) > 0 {
		cp.persona.value.Aliases = append([]string(nil), p.persona.value.Aliases...)
	}
	if p.instructions != nil {
		v := *p.instructions
		cp.instructions = &v
	}
	if p.tools != nil {
		list := make([]toolSpec, len(*p.tools))
		copy(list, *p.tools)
		cp.tools = &list
	}
	if p.replyLanguage != nil {
		v := *p.replyLanguage
		cp.replyLanguage = &v
	}
	if p.scenario != nil {
		v := *p.scenario
		cp.scenario = &v
	}
	if p.idleTimeoutS != nil {
		v := *p.idleTimeoutS
		cp.idleTimeoutS = &v
	}
	if p.wakePolicy != nil {
		v := *p.wakePolicy
		if v.VADThreshold != nil {
			th := *v.VADThreshold
			v.VADThreshold = &th
		}
		cp.wakePolicy = &v
	}
	return cp
}

func (p sessionPatch) check() error {
	if p.persona.state == patchSet {
		if err := limitChars("persona prompt", p.persona.value.Prompt, 0, PersonaPromptChars); err != nil {
			return err
		}
	}
	if p.instructions != nil {
		if err := limitChars("session instructions", *p.instructions, 0, InstructionsChars); err != nil {
			return err
		}
	}
	if p.replyLanguage != nil && !allowedReplyLanguages[*p.replyLanguage] {
		return newLimit("reply_language", *p.replyLanguage, "supported short language code such as zh or en")
	}
	if p.scenario != nil {
		if p.scenario.Preset != "" && p.scenario.Preset != ScenarioEager && p.scenario.Preset != ScenarioNormal && p.scenario.Preset != ScenarioCautious {
			return newLimit("scenario.preset", string(p.scenario.Preset), "eager, normal, or cautious")
		}
		if err := limitChars("scenario.description", p.scenario.Description, 0, ScenarioDescChars); err != nil {
			return err
		}
	}
	if p.idleTimeoutS != nil && *p.idleTimeoutS != 0 {
		if err := limitRangeUint32("idle_timeout_s", *p.idleTimeoutS, 5, 60); err != nil {
			return err
		}
	}
	if p.tools != nil {
		if err := limitCount("tools", len(*p.tools), 0, ToolsMax); err != nil {
			return err
		}
		seen := make(map[string]struct{}, len(*p.tools))
		for _, t := range *p.tools {
			if err := t.check(); err != nil {
				return err
			}
			if _, dup := seen[t.Name]; dup {
				return newLimit("tool name", t.Name, "unique names")
			}
			seen[t.Name] = struct{}{}
		}
	}
	return nil
}

func (p sessionPatch) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	first := true
	writeField := func(name string, val []byte) {
		if !first {
			buf.WriteByte(',')
		}
		first = false
		buf.WriteString(strconv.Quote(name))
		buf.WriteByte(':')
		buf.Write(val)
	}
	switch p.persona.state {
	case patchReset:
		writeField("persona", []byte("null"))
	case patchSet:
		b, err := json.Marshal(p.persona.value)
		if err != nil {
			return nil, err
		}
		writeField("persona", b)
	}
	if p.instructions != nil {
		b, err := json.Marshal(*p.instructions)
		if err != nil {
			return nil, err
		}
		writeField("instructions", b)
	}
	if p.tools != nil {
		list := *p.tools
		if list == nil {
			list = []toolSpec{}
		}
		b, err := json.Marshal(list)
		if err != nil {
			return nil, err
		}
		writeField("tools", b)
	}
	if p.replyLanguage != nil {
		b, err := json.Marshal(*p.replyLanguage)
		if err != nil {
			return nil, err
		}
		writeField("reply_language", b)
	}
	if p.scenario != nil {
		b, err := json.Marshal(*p.scenario)
		if err != nil {
			return nil, err
		}
		writeField("scenario", b)
	}
	if p.idleTimeoutS != nil {
		if *p.idleTimeoutS == 0 {
			writeField("idle_timeout_s", []byte("null"))
		} else {
			writeField("idle_timeout_s", []byte(strconv.FormatUint(uint64(*p.idleTimeoutS), 10)))
		}
	}
	if p.wakePolicy != nil {
		b, err := json.Marshal(*p.wakePolicy)
		if err != nil {
			return nil, err
		}
		writeField("wake_policy", b)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

type outputFormat string

const (
	outputFormatPCM16 outputFormat = "pcm16"
	outputFormatOpus  outputFormat = "opus"
	outputFormatMP3   outputFormat = "mp3"
)

type inputFormat string

const (
	inputFormatPCM16 inputFormat = "pcm16"
	inputFormatOpus  inputFormat = "opus"
)

type outputAudio struct {
	Format     outputFormat `json:"format"`
	SampleRate *uint32      `json:"sample_rate,omitempty"`
	Bitrate    *uint32      `json:"bitrate,omitempty"`
}

func defaultOutputAudio() outputAudio {
	rate := uint32(48_000)
	return outputAudio{Format: outputFormatPCM16, SampleRate: &rate}
}

func (o outputAudio) check() error {
	switch o.Format {
	case outputFormatPCM16:
		if o.SampleRate != nil {
			if err := limitOneOfUint32("pcm16 output sample rate", *o.SampleRate, []uint32{48_000, 24_000, 16_000}); err != nil {
				return err
			}
		}
	case outputFormatOpus:
		if o.SampleRate != nil {
			if err := limitOneOfUint32("opus output sample rate", *o.SampleRate, []uint32{48_000}); err != nil {
				return err
			}
		}
		if o.Bitrate != nil {
			if err := limitRangeUint32("opus output bitrate", *o.Bitrate, 6_000, 128_000); err != nil {
				return err
			}
		}
	case outputFormatMP3:
		rate := uint32(16_000)
		if o.SampleRate != nil {
			rate = *o.SampleRate
		}
		if err := limitOneOfUint32("mp3 output sample rate", rate, []uint32{16_000, 22_050, 24_000, 32_000, 44_100, 48_000}); err != nil {
			return err
		}
		if o.Bitrate != nil {
			if rate <= 24_000 {
				if err := limitRangeUint32("mp3 output bitrate", *o.Bitrate, 8_000, 160_000); err != nil {
					return err
				}
			} else if err := limitRangeUint32("mp3 output bitrate", *o.Bitrate, 32_000, 320_000); err != nil {
				return err
			}
		}
	}
	return nil
}

func (o outputAudio) pcmRate() (uint32, bool) {
	if o.Format != outputFormatPCM16 {
		return 0, false
	}
	if o.SampleRate != nil {
		return *o.SampleRate, true
	}
	return 48_000, true
}

type inputAudio struct {
	Format     inputFormat `json:"format"`
	SampleRate *uint32     `json:"sample_rate,omitempty"`
	Bitrate    *uint32     `json:"bitrate,omitempty"`
}

func (i inputAudio) check() error {
	switch i.Format {
	case inputFormatPCM16:
		if i.SampleRate != nil {
			if err := limitOneOfUint32("pcm16 input sample rate", *i.SampleRate, []uint32{16_000}); err != nil {
				return err
			}
		}
	case inputFormatOpus:
		if i.SampleRate != nil {
			if err := limitOneOfUint32("opus input sample rate", *i.SampleRate, []uint32{8_000, 12_000, 16_000, 24_000, 48_000}); err != nil {
				return err
			}
		}
		if i.Bitrate != nil {
			if err := limitRangeUint32("opus input bitrate", *i.Bitrate, 6_000, 128_000); err != nil {
				return err
			}
		}
	}
	return nil
}

type playbackMode string

const (
	playbackModeClient playbackMode = "client"
	playbackModeServer playbackMode = "server"
)

type mediaConfig struct {
	OutputAudio *outputAudio  `json:"output_audio,omitempty"`
	InputAudio  *inputAudio   `json:"input_audio,omitempty"`
	Playback    *playbackMode `json:"playback,omitempty"`
	Profile     *AudioProfile `json:"profile,omitempty"`
	Video       *VideoConfig  `json:"video,omitempty"`
}

func (m mediaConfig) clone() mediaConfig {
	cp := mediaConfig{}
	if m.OutputAudio != nil {
		v := *m.OutputAudio
		if v.SampleRate != nil {
			r := *v.SampleRate
			v.SampleRate = &r
		}
		if v.Bitrate != nil {
			b := *v.Bitrate
			v.Bitrate = &b
		}
		cp.OutputAudio = &v
	}
	if m.InputAudio != nil {
		v := *m.InputAudio
		if v.SampleRate != nil {
			r := *v.SampleRate
			v.SampleRate = &r
		}
		if v.Bitrate != nil {
			b := *v.Bitrate
			v.Bitrate = &b
		}
		cp.InputAudio = &v
	}
	if m.Playback != nil {
		v := *m.Playback
		cp.Playback = &v
	}
	if m.Profile != nil {
		v := *m.Profile
		cp.Profile = &v
	}
	if m.Video != nil {
		v := m.Video.Clone()
		cp.Video = &v
	}
	return cp
}

func (m mediaConfig) check() error {
	if m.OutputAudio != nil {
		if err := m.OutputAudio.check(); err != nil {
			return err
		}
	}
	if m.InputAudio != nil {
		if err := m.InputAudio.check(); err != nil {
			return err
		}
	}
	if m.Video != nil {
		if err := m.Video.Check(); err != nil {
			return err
		}
	}
	return nil
}

type binaryProtocol string

const binaryProtocolTaggedV1 binaryProtocol = "tagged-v1"

type clientContext struct {
	TimeZone string `json:"time_zone"`
}

type turnRef struct {
	RunID  string `json:"run_id"`
	TurnID string `json:"turn_id"`
}

type chunkRef struct {
	RunID   string `json:"run_id"`
	TurnID  string `json:"turn_id"`
	ChunkID string `json:"chunk_id"`
}

type appendPayload struct {
	Content      string        `json:"content"`
	DelegationID *string       `json:"delegation_id"`
	EventID      *string       `json:"event_id,omitempty"`
	Status       *AppendStatus `json:"status,omitempty"`
}

func (a appendPayload) check() error {
	if err := limitChars("appended content", a.Content, 1, AppendChars); err != nil {
		return err
	}
	return checkEventID(a.EventID)
}

func checkEventID(id *string) error {
	if id == nil {
		return nil
	}
	if *id == "" {
		return newLimit("event_id", "empty", "1 byte or more")
	}
	return limitBytes("event_id", len(*id), EventIDBytes)
}

type itemKind string

const (
	itemKindFunctionCallOutput itemKind = "function_call_output"
	itemKindMessage            itemKind = "message"
	itemKindOther              itemKind = "other"
)

func parseItemKind(raw string) itemKind {
	switch raw {
	case "function_call_output":
		return itemKindFunctionCallOutput
	case "message":
		return itemKindMessage
	default:
		return itemKindOther
	}
}

type toolOutputItem struct {
	Kind   itemKind `json:"type"`
	CallID string   `json:"call_id"`
	Output string   `json:"output"`
}

type messageItem struct {
	Kind  itemKind             `json:"type"`
	ID    *string              `json:"id,omitempty"`
	Role  string               `json:"role"`
	Text  *string              `json:"-"`
	Parts []MessageContentPart `json:"-"`
}

func (m messageItem) MarshalJSON() ([]byte, error) {
	if m.Text != nil {
		return json.Marshal(struct {
			Kind    itemKind `json:"type"`
			ID      *string  `json:"id,omitempty"`
			Role    string   `json:"role"`
			Content string   `json:"content"`
		}{Kind: itemKindMessage, ID: m.ID, Role: m.Role, Content: *m.Text})
	}
	return json.Marshal(struct {
		Kind    itemKind             `json:"type"`
		ID      *string              `json:"id,omitempty"`
		Role    string               `json:"role"`
		Content []MessageContentPart `json:"content"`
	}{Kind: itemKindMessage, ID: m.ID, Role: m.Role, Content: m.Parts})
}

func (m messageItem) check() error {
	if m.Role != "user" && m.Role != "assistant" {
		return newLimit("item.role", m.Role, "user or assistant")
	}
	if m.Text != nil {
		return limitChars("item.content", *m.Text, 1, MessageTextChars)
	}
	if len(m.Parts) == 0 {
		return newLimit("item.content", "empty", "at least one content part")
	}
	imgCount := 0
	for _, p := range m.Parts {
		switch p.Type {
		case "input_text":
			if err := limitChars("input_text", p.Text, 1, MessageTextChars); err != nil {
				return err
			}
		case "input_image":
			if m.Role != "user" {
				return newLimit("input_image", m.Role, "user role")
			}
			imgCount++
			if imgCount > 4 {
				return newLimit("input_image count", imgCount, "at most 4 images")
			}
			if !strings.HasPrefix(p.ImageURL, "data:image/") {
				return newLimit("image_url", "prefix", "data:image/<fmt>;base64,...")
			}
		default:
			return newLimit("content.type", p.Type, "input_text or input_image")
		}
	}
	return nil
}

type responseCreate struct {
	CallIDs      []string `json:"call_ids,omitempty"`
	Speech       *string  `json:"speech,omitempty"`
	Instructions *string  `json:"instructions,omitempty"`
	Interrupt    *bool    `json:"interrupt,omitempty"`
}

func (r responseCreate) check() error {
	modes := 0
	if len(r.CallIDs) > 0 {
		modes++
	}
	if r.Speech != nil {
		modes++
		if err := limitChars("response.speech", *r.Speech, 1, SpeechChars); err != nil {
			return err
		}
	}
	if r.Instructions != nil {
		modes++
		if err := limitChars("response.instructions", *r.Instructions, 1, ResponseInstructionsChars); err != nil {
			return err
		}
	}
	if modes != 1 {
		return newLimit("response.create", modes, "exactly one of call_ids, speech, or instructions")
	}
	if len(r.CallIDs) > 0 && r.Interrupt != nil {
		return newLimit("response.interrupt", "with call_ids", "speech or instructions only")
	}
	return nil
}

type responseCancel struct {
	RunID   *string `json:"run_id,omitempty"`
	EventID *string `json:"event_id,omitempty"`
}

type clientEvent struct {
	action          string
	eventID         *string
	attach          *attachPayload
	voiceName       string
	session         *sessionPatch
	media           *mediaConfig
	binaryProtocol  binaryProtocol
	context         *clientContext
	micEnabled      bool
	chunkPlayed     *chunkRef
	playbackDone    *turnRef
	playbackStopped *struct {
		runID         string
		turnID        string
		playedAudioMs uint64
	}
	toolOutput     *toolOutputItem
	message        *messageItem
	responseCreate *responseCreate
	responseCancel *responseCancel
	append         *appendPayload
	delegationID   string
	videoSource    VideoSource
	videoEnabled   bool
}

func (e clientEvent) encode() string {
	var b []byte
	var err error
	switch e.action {
	case "attach_session":
		a := e.attach
		if a == nil {
			d := defaultAttachPayload()
			a = &d
		}
		var sid *string
		if a.SessionID != "" {
			s := a.SessionID
			sid = &s
		}
		b, err = json.Marshal(struct {
			Action      string         `json:"action"`
			SessionID   *string        `json:"session_id,omitempty"`
			MemoryScope MemoryScope    `json:"memory_scope"`
			Delegation  delegationWire `json:"delegation"`
		}{Action: "attach_session", SessionID: sid, MemoryScope: a.MemoryScope, Delegation: delegationWire{Type: a.Delegation}})
	case "session.close":
		b, err = json.Marshal(struct {
			Action string `json:"action"`
		}{Action: "session.close"})
	case "change_voice":
		b, err = json.Marshal(struct {
			Action    string `json:"action"`
			VoiceName string `json:"voice_name"`
		}{Action: "change_voice", VoiceName: e.voiceName})
	case "session.update":
		sp := sessionPatch{}
		if e.session != nil {
			sp = *e.session
		}
		b, err = json.Marshal(struct {
			Action  string       `json:"action"`
			Session sessionPatch `json:"session"`
		}{Action: "session.update", Session: sp})
	case "media.configure":
		mc := mediaConfig{}
		if e.media != nil {
			mc = *e.media
		}
		b, err = json.Marshal(struct {
			Action      string        `json:"action"`
			OutputAudio *outputAudio  `json:"output_audio,omitempty"`
			InputAudio  *inputAudio   `json:"input_audio,omitempty"`
			Playback    *playbackMode `json:"playback,omitempty"`
			Profile     *AudioProfile `json:"profile,omitempty"`
			Video       *VideoConfig  `json:"video,omitempty"`
		}{
			Action:      "media.configure",
			OutputAudio: mc.OutputAudio,
			InputAudio:  mc.InputAudio,
			Playback:    mc.Playback,
			Profile:     mc.Profile,
			Video:       mc.Video,
		})
	case "media.mode":
		b, err = json.Marshal(struct {
			Action         string         `json:"action"`
			BinaryProtocol binaryProtocol `json:"binary_protocol"`
		}{Action: "media.mode", BinaryProtocol: e.binaryProtocol})
	case "client_context.update":
		b, err = json.Marshal(struct {
			Action  string        `json:"action"`
			Context clientContext `json:"context"`
		}{Action: "client_context.update", Context: *e.context})
	case "mic_state":
		b, err = json.Marshal(struct {
			Action  string `json:"action"`
			Enabled bool   `json:"enabled"`
		}{Action: "mic_state", Enabled: e.micEnabled})
	case "playback.chunk.completed":
		b, err = json.Marshal(struct {
			Action  string `json:"action"`
			RunID   string `json:"run_id"`
			TurnID  string `json:"turn_id"`
			ChunkID string `json:"chunk_id"`
		}{Action: "playback.chunk.completed", RunID: e.chunkPlayed.RunID, TurnID: e.chunkPlayed.TurnID, ChunkID: e.chunkPlayed.ChunkID})
	case "playback.completed":
		b, err = json.Marshal(struct {
			Action string `json:"action"`
			RunID  string `json:"run_id"`
			TurnID string `json:"turn_id"`
		}{Action: "playback.completed", RunID: e.playbackDone.RunID, TurnID: e.playbackDone.TurnID})
	case "playback.stopped":
		b, err = json.Marshal(struct {
			Action        string `json:"action"`
			RunID         string `json:"run_id"`
			TurnID        string `json:"turn_id"`
			PlayedAudioMs uint64 `json:"played_audio_ms"`
		}{Action: "playback.stopped", RunID: e.playbackStopped.runID, TurnID: e.playbackStopped.turnID, PlayedAudioMs: e.playbackStopped.playedAudioMs})
	case "conversation.item.create":
		if e.message != nil {
			b, err = json.Marshal(struct {
				Action string      `json:"action"`
				Item   messageItem `json:"item"`
			}{Action: "conversation.item.create", Item: *e.message})
		} else {
			b, err = json.Marshal(struct {
				Action string         `json:"action"`
				Item   toolOutputItem `json:"item"`
			}{Action: "conversation.item.create", Item: *e.toolOutput})
		}
	case "response.create":
		b, err = json.Marshal(struct {
			Action   string         `json:"action"`
			EventID  *string        `json:"event_id,omitempty"`
			Response responseCreate `json:"response"`
		}{Action: "response.create", EventID: e.eventID, Response: *e.responseCreate})
	case "response.cancel":
		rc := responseCancel{}
		if e.responseCancel != nil {
			rc = *e.responseCancel
		}
		b, err = json.Marshal(struct {
			Action  string  `json:"action"`
			RunID   *string `json:"run_id,omitempty"`
			EventID *string `json:"event_id,omitempty"`
		}{Action: "response.cancel", RunID: rc.RunID, EventID: rc.EventID})
	case "session.thinking.append", "session.commentary.append", "session.instructions.append":
		b, err = json.Marshal(struct {
			Action       string        `json:"action"`
			Content      string        `json:"content"`
			DelegationID *string       `json:"delegation_id"`
			EventID      *string       `json:"event_id,omitempty"`
			Status       *AppendStatus `json:"status,omitempty"`
		}{
			Action:       e.action,
			Content:      e.append.Content,
			DelegationID: e.append.DelegationID,
			EventID:      e.append.EventID,
			Status:       e.append.Status,
		})
	case "session.delegation.cancel":
		b, err = json.Marshal(struct {
			Action       string `json:"action"`
			DelegationID string `json:"delegation_id"`
		}{Action: "session.delegation.cancel", DelegationID: e.delegationID})
	case "video.state":
		b, err = json.Marshal(struct {
			Action  string      `json:"action"`
			Source  VideoSource `json:"source"`
			Enabled bool        `json:"enabled"`
		}{Action: "video.state", Source: e.videoSource, Enabled: e.videoEnabled})
	case "video.stream_focus":
		b, err = json.Marshal(struct {
			Action string      `json:"action"`
			Source VideoSource `json:"source"`
		}{Action: "video.stream_focus", Source: e.videoSource})
	default:
		panic(fmt.Sprintf("unknown MOSS client event action %q", e.action))
	}
	if err != nil {
		panic(fmt.Sprintf("MOSS client events have string keys and finite shapes: %v", err))
	}
	return string(b)
}

func (e clientEvent) check() error {
	if err := checkEventID(e.eventID); err != nil {
		return err
	}
	switch e.action {
	case "change_voice":
		return limitChars("voice_name", e.voiceName, 1, IDBytes)
	case "session.update":
		if e.session != nil {
			return e.session.check()
		}
	case "media.configure":
		if e.media != nil {
			return e.media.check()
		}
	case "client_context.update":
		if e.context != nil {
			return limitChars("time_zone", e.context.TimeZone, 1, 64)
		}
	case "conversation.item.create":
		if e.message != nil {
			return e.message.check()
		}
	case "response.create":
		if e.responseCreate != nil {
			return e.responseCreate.check()
		}
	case "response.cancel":
		if e.responseCancel != nil && e.responseCancel.RunID != nil && e.responseCancel.EventID != nil {
			return newLimit("response.cancel", "both run_id and event_id", "at most one selector")
		}
	case "session.thinking.append", "session.commentary.append", "session.instructions.append":
		if e.append != nil {
			return e.append.check()
		}
	case "session.delegation.cancel":
		return limitBytes("delegation_id", len(e.delegationID), IDBytes)
	}
	return nil
}

func runeCount(s string) int { return utf8.RuneCountInString(s) }
