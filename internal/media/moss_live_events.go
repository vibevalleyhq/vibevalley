package media

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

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
	if err := limitChars("appended content", a.Content, 1, appendChars); err != nil {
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
	return limitBytes("event_id", len(*id), eventIDBytes)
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
	Parts []messageContentPart `json:"-"`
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
		Content []messageContentPart `json:"content"`
	}{Kind: itemKindMessage, ID: m.ID, Role: m.Role, Content: m.Parts})
}

func (m messageItem) check() error {
	if m.Role != "user" && m.Role != "assistant" {
		return newLimit("item.role", m.Role, "user or assistant")
	}
	if m.Text != nil {
		return limitChars("item.content", *m.Text, 1, messageTextChars)
	}
	if len(m.Parts) == 0 {
		return newLimit("item.content", "empty", "at least one content part")
	}
	imgCount := 0
	for _, p := range m.Parts {
		switch p.Type {
		case "input_text":
			if err := limitChars("input_text", p.Text, 1, messageTextChars); err != nil {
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
		if err := limitChars("response.speech", *r.Speech, 1, speechChars); err != nil {
			return err
		}
	}
	if r.Instructions != nil {
		modes++
		if err := limitChars("response.instructions", *r.Instructions, 1, responseInstructionsChars); err != nil {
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
	videoSource    intVideoSource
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
			Action  string         `json:"action"`
			Source  intVideoSource `json:"source"`
			Enabled bool           `json:"enabled"`
		}{Action: "video.state", Source: e.videoSource, Enabled: e.videoEnabled})
	case "video.stream_focus":
		b, err = json.Marshal(struct {
			Action string         `json:"action"`
			Source intVideoSource `json:"source"`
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
		return limitChars("voice_name", e.voiceName, 1, idBytes)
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
		return limitBytes("delegation_id", len(e.delegationID), idBytes)
	}
	return nil
}

func runeCount(s string) int { return utf8.RuneCountInString(s) }
