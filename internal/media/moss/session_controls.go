package moss

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// OnBinary processes one downlink binary audio frame paired with the preceding response.audio.context.
func (s *Session) OnBinary(audio []byte) ([]Effect, error) {
	if s.phase != phaseLive {
		return nil, protocolErr("audio arrived before setup finished")
	}
	if s.playback.discardNext {
		s.playback.discardNext = false
		return nil, nil
	}
	output := s.media.output()
	if s.playback.pending == nil {
		if output.Format == outputFormatMP3 && s.playback.last != nil {
			cp := append([]byte(nil), audio...)
			return []Effect{{Kind: EffectPlay, Audio: cp, Length: 0}}, nil
		}
		return nil, protocolErr("audio arrived without response.audio.context")
	}
	ctx := *s.playback.pending
	s.playback.pending = nil

	var length time.Duration
	if ctx.durationMs != nil {
		length = time.Duration(*ctx.durationMs) * time.Millisecond
	} else if rate, isPCM := output.pcmRate(); isPCM {
		if len(audio) == 0 || len(audio)%2 != 0 {
			return nil, protocolErr("PCM audio is empty or splits a sample")
		}
		length = PCM16Duration(len(audio), rate)
	} else {
		return nil, protocolErr("compressed audio arrived without duration_ms")
	}

	s.playback.enqueue(ctx.chunk(), length)
	cp := append([]byte(nil), audio...)
	out := []Effect{{Kind: EffectPlay, Audio: cp, Length: length}}
	if length == 0 {
		for _, f := range s.receipts() {
			out = append(out, Effect{Kind: EffectSend, Frame: f})
		}
	}
	return out, nil
}

// OnPlayed advances the rendered playback position and returns any playback receipts now due.
func (s *Session) OnPlayed(position time.Duration) []LiveFrame {
	if position > s.playback.played {
		s.playback.played = position
	}
	return s.receipts()
}

func (s *Session) uplink(audio []byte) ([]byte, bool) {
	if s.phase != phaseLive {
		return nil, false
	}
	if s.mic {
		return encodeAudioFrame(audio), true
	}
	isOpus := s.media.inputAudio != nil && s.media.inputAudio.Format == inputFormatOpus
	if isOpus {
		return nil, false
	}
	return encodeSilentAudioFrame(len(audio)), true
}

// PushMic buffers captured 16 kHz mono PCM16 bytes and yields tagged 20 ms (640-byte payload) uplink frames.
func (s *Session) PushMic(pcm []byte) [][]byte {
	if s.phase != phaseLive {
		return nil
	}
	if len(pcm) > 0 {
		s.micBuf = append(s.micBuf, pcm...)
	}
	var frames [][]byte
	for len(s.micBuf) >= uplinkFrameBytes {
		chunk := s.micBuf[:uplinkFrameBytes]
		if tagged, ok := s.uplink(chunk); ok {
			frames = append(frames, tagged)
		}
		remaining := len(s.micBuf) - uplinkFrameBytes
		copy(s.micBuf, s.micBuf[uplinkFrameBytes:])
		s.micBuf = s.micBuf[:remaining]
	}
	return frames
}

// SetMic updates the microphone state and returns a mic_state frame when live and changed.
func (s *Session) SetMic(enabled bool) (LiveFrame, bool) {
	if s.phase != phaseLive || s.mic == enabled {
		return LiveFrame{}, false
	}
	s.mic = enabled
	return LiveFrame{event: clientEvent{action: "mic_state", micEnabled: enabled}}, true
}

// CloseSession encodes a MOSS-Live-1.1 `session.close` frame to stop server billing immediately.
func (s *Session) CloseSession() LiveFrame {
	return LiveFrame{event: clientEvent{action: "session.close"}}
}

// UpdateScenario patches turn-taking preset ("eager", "normal", "cautious") mid-call.
func (s *Session) UpdateScenario(preset ScenarioPreset, description string) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	sp := sessionPatch{
		scenario: &ScenarioConfig{
			Preset:      preset,
			Description: takeRunes(description, ScenarioDescChars),
		},
	}
	ce := clientEvent{action: "session.update", session: &sp}
	if err := ce.check(); err != nil {
		return LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return LiveFrame{event: ce}, nil
}

// CreateUserMessage encodes a `conversation.item.create` frame for a typed user text turn.
func (s *Session) CreateUserMessage(itemID, text string) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	t := strings.TrimSpace(text)
	var idPtr *string
	if id := strings.TrimSpace(itemID); id != "" {
		idPtr = &id
	}
	ce := clientEvent{
		action:  "conversation.item.create",
		message: &messageItem{Kind: itemKindMessage, ID: idPtr, Role: "user", Text: &t},
	}
	if err := ce.check(); err != nil {
		return LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return LiveFrame{event: ce}, nil
}

// CreateUserImageMessage encodes a `conversation.item.create` frame injecting 1..4 `input_image` data URLs
// (and optional accompanying `input_text`) into the live conversation without requiring a video stream encoder.
func (s *Session) CreateUserImageMessage(itemID, prompt string, imageDataURLs ...string) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	var idPtr *string
	if id := strings.TrimSpace(itemID); id != "" {
		idPtr = &id
	}
	var parts []MessageContentPart
	if trimmed := strings.TrimSpace(prompt); trimmed != "" {
		parts = append(parts, InputTextPart(trimmed))
	}
	for _, img := range imageDataURLs {
		if strings.TrimSpace(img) != "" {
			parts = append(parts, InputImagePart(strings.TrimSpace(img)))
		}
	}
	ce := clientEvent{
		action:  "conversation.item.create",
		message: &messageItem{Kind: itemKindMessage, ID: idPtr, Role: "user", Parts: parts},
	}
	if err := ce.check(); err != nil {
		return LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return LiveFrame{event: ce}, nil
}

// CreateSpeechResponse encodes a `response.create` frame instructing MOSS to speak exact text verbatim.
func (s *Session) CreateSpeechResponse(eventID, speech string, interrupt bool) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	sp := strings.TrimSpace(speech)
	intr := interrupt
	var evPtr *string
	if strings.TrimSpace(eventID) != "" {
		ev := strings.TrimSpace(eventID)
		evPtr = &ev
	}
	ce := clientEvent{
		action:         "response.create",
		eventID:        evPtr,
		responseCreate: &responseCreate{Speech: &sp, Interrupt: &intr},
	}
	if err := ce.check(); err != nil {
		return LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return LiveFrame{event: ce}, nil
}

// CreateInstructedResponse encodes a `response.create` frame prompting MOSS to answer (e.g. after CreateUserMessage/Image).
func (s *Session) CreateInstructedResponse(eventID, instructions string, interrupt bool) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	ins := strings.TrimSpace(instructions)
	intr := interrupt
	var evPtr *string
	if strings.TrimSpace(eventID) != "" {
		ev := strings.TrimSpace(eventID)
		evPtr = &ev
	}
	ce := clientEvent{
		action:         "response.create",
		eventID:        evPtr,
		responseCreate: &responseCreate{Instructions: &ins, Interrupt: &intr},
	}
	if err := ce.check(); err != nil {
		return LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return LiveFrame{event: ce}, nil
}

// CancelResponse encodes a `response.cancel` frame to abort the active or queued reply.
func (s *Session) CancelResponse(runID, eventID string) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	var rc responseCancel
	if r := strings.TrimSpace(runID); r != "" {
		rc.RunID = &r
	}
	if e := strings.TrimSpace(eventID); e != "" {
		rc.EventID = &e
	}
	ce := clientEvent{action: "response.cancel", responseCancel: &rc}
	if err := ce.check(); err != nil {
		return LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return LiveFrame{event: ce}, nil
}

// AppendInstructions encodes a validated session.instructions.append frame for hot context updates.
func (s *Session) AppendInstructions(eventID, content string) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	evID := eventID
	ce := clientEvent{
		action: "session.instructions.append",
		append: &appendPayload{Content: content, EventID: &evID},
	}
	if err := ce.check(); err != nil {
		return LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return LiveFrame{event: ce}, nil
}

// AppendCommentary encodes a validated session-level session.commentary.append frame.
func (s *Session) AppendCommentary(eventID, content string) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	evID := eventID
	st := AppendStatusCompleted
	ce := clientEvent{
		action: "session.commentary.append",
		append: &appendPayload{Content: content, EventID: &evID, Status: &st},
	}
	if err := ce.check(); err != nil {
		return LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return LiveFrame{event: ce}, nil
}

// SendDelegationFrame validates and wraps a Delegation OutboundFrame for this live session.
func (s *Session) SendDelegationFrame(frame OutboundFrame) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	var ce clientEvent
	switch frame.Kind {
	case OutboundThinkingAppend, OutboundCommentaryAppend, OutboundInstructionsAppend:
		evID := frame.EventID
		ce = clientEvent{
			action: string(frame.Kind),
			append: &appendPayload{
				Content:      frame.Content,
				DelegationID: frame.DelegationID,
				EventID:      &evID,
				Status:       frame.Status,
			},
		}
	case OutboundDelegationCancel:
		did := ""
		if frame.DelegationID != nil {
			did = *frame.DelegationID
		}
		ce = clientEvent{action: "session.delegation.cancel", delegationID: did}
	case OutboundAttachSession:
		return LiveFrame{}, protocolErr("attach_session is managed by NewSession")
	default:
		return LiveFrame{}, protocolErr(fmt.Sprintf("unsupported delegation outbound frame %q", frame.Kind))
	}
	if err := ce.check(); err != nil {
		return LiveFrame{}, &SessionError{Kind: SessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return LiveFrame{event: ce}, nil
}

// SetVideoState toggles camera or screen-share uplink; refuses enabling unless video.stream was negotiated.
func (s *Session) SetVideoState(source VideoSource, enabled bool) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	if enabled && !s.media.hasNegotiatedVideoStream() {
		return LiveFrame{}, &SessionError{
			Kind:   SessionErrRefused,
			Detail: "video.stream was not negotiated in media.configured",
		}
	}
	return LiveFrame{event: clientEvent{action: "video.state", videoSource: source, videoEnabled: enabled}}, nil
}

// SetVideoStreamFocus selects the active video stream focus; requires a negotiated video.stream.
func (s *Session) SetVideoStreamFocus(source VideoSource) (LiveFrame, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, &SessionError{Kind: SessionErrNotLive}
	}
	if !s.media.hasNegotiatedVideoStream() {
		return LiveFrame{}, &SessionError{
			Kind:   SessionErrRefused,
			Detail: "video.stream was not negotiated in media.configured",
		}
	}
	return LiveFrame{event: clientEvent{action: "video.stream_focus", videoSource: source}}, nil
}

// ToolOutput submits the answer for an open ToolCall; returns (zero, false, nil) if MOSS already cancelled it.
func (s *Session) ToolOutput(callID, output string) (LiveFrame, bool, error) {
	if s.phase != phaseLive {
		return LiveFrame{}, false, &SessionError{Kind: SessionErrNotLive}
	}
	accepted, err := s.calls.answer(callID)
	if err != nil {
		return LiveFrame{}, false, err
	}
	if !accepted {
		return LiveFrame{}, false, nil
	}
	return LiveFrame{event: clientEvent{
		action:     "conversation.item.create",
		toolOutput: &toolOutputItem{Kind: itemKindFunctionCallOutput, CallID: callID, Output: output},
	}}, true, nil
}

func (s *Session) receipts() []LiveFrame {
	return s.playback.drain(s.media.playbackMode() == playbackModeClient)
}

func (s *Session) handleAttached(data attachedData, out *[]Effect) error {
	if !idOK(data.sessionID) {
		return protocolErr("session id is empty or too long")
	}
	if data.memoryScope != s.setup.attach.MemoryScope || data.delegation != s.setup.attach.Delegation {
		return &SessionError{
			Kind: SessionErrRefused,
			Detail: fmt.Sprintf(
				"asked for %s memory and %s delegation, got %s and %s",
				s.setup.attach.MemoryScope, s.setup.attach.Delegation, data.memoryScope, data.delegation,
			),
		}
	}
	s.resumed = s.setup.attach.SessionID != "" && s.setup.attach.SessionID == data.sessionID
	if s.setup.attach.Delegation == delegationClient {
		scopeStr := string(data.memoryScope)
		ev := InboundEvent{
			Kind:        InboundSessionAttached,
			SessionID:   data.sessionID,
			Delegation:  "client",
			MemoryScope: &scopeStr,
		}
		*out = append(*out, Effect{Kind: EffectDelegationEvent, DelegationEvent: &ev})
	}
	s.sessionID = data.sessionID
	if s.setup.voice != "" {
		s.phase = phaseVoicing
		*out = append(*out, Effect{
			Kind:  EffectSend,
			Frame: LiveFrame{event: clientEvent{action: "change_voice", voiceName: s.setup.voice}},
		})
	} else {
		s.sendConfigure(out)
	}
	return nil
}

func (s *Session) sendConfigure(out *[]Effect) {
	s.phase = phaseConfiguring
	sp := s.setup.session.clone()
	*out = append(*out, Effect{
		Kind:  EffectSend,
		Frame: LiveFrame{event: clientEvent{action: "session.update", session: &sp}},
	})
}

func (s *Session) handleNegotiated(data mediaConfiguredData, out *[]Effect) error {
	if data.errMsg != nil {
		return &SessionError{Kind: SessionErrRefused, Detail: *data.errMsg}
	}
	s.media = data
	s.phase = phaseLive
	s.mic = s.setup.mic
	*out = append(*out, Effect{
		Kind:  EffectSend,
		Frame: LiveFrame{event: clientEvent{action: "media.mode", binaryProtocol: binaryProtocolTaggedV1}},
	})
	if s.setup.context != nil {
		ctxCopy := *s.setup.context
		*out = append(*out, Effect{
			Kind:  EffectSend,
			Frame: LiveFrame{event: clientEvent{action: "client_context.update", context: &ctxCopy}},
		})
	}
	*out = append(*out, Effect{
		Kind:  EffectSend,
		Frame: LiveFrame{event: clientEvent{action: "mic_state", micEnabled: s.mic}},
	})
	var pcmRate *uint32
	if rate, ok := data.output().pcmRate(); ok {
		r := rate
		pcmRate = &r
	}
	*out = append(*out, Effect{Kind: EffectReady, SessionID: s.sessionID, OutputPCMRate: pcmRate})
	return nil
}

func (s *Session) handleLive(ev serverEvent, out *[]Effect) error {
	receipts := s.media.playbackMode() == playbackModeClient
	switch ev.kind {
	case serverEventAudioContext:
		return s.playback.context(ev.audioContext)
	case serverEventAudioDone:
		if !s.playback.ended.contains(ev.audioDone.RunID) {
			s.playback.finished = append(s.playback.finished, ev.audioDone)
		}
		for _, f := range s.receipts() {
			*out = append(*out, Effect{Kind: EffectSend, Frame: f})
		}
	case serverEventAudioStop:
		*out = append(*out, s.playback.cut(ev.audioStop.runID, receipts)...)
	case serverEventInterrupted:
		*out = append(*out, s.playback.cut(ev.interrupted.runID, receipts)...)
	case serverEventResponseEnded:
		if ev.responseEnded.status == endStatusAborted || ev.responseEnded.status == endStatusFailed {
			*out = append(*out, s.playback.cut(ev.responseEnded.runID, receipts)...)
		}
		*out = append(*out, Effect{Kind: EffectResponseEnded, RunID: ev.responseEnded.runID})
	case serverEventToolCall:
		if tc, ok := s.calls.offer(ev.toolCall); ok {
			cp := tc
			*out = append(*out, Effect{Kind: EffectToolCall, ToolCall: &cp})
		}
	case serverEventResponseDone:
		for _, call := range ev.responseDone.calls {
			if tc, ok := s.calls.offer(call); ok {
				cp := tc
				*out = append(*out, Effect{Kind: EffectToolCall, ToolCall: &cp})
			}
		}
	case serverEventToolCancel:
		if s.calls.cancel(ev.toolCancel.callID) {
			*out = append(*out, Effect{Kind: EffectToolCancelled, CallID: ev.toolCancel.callID, Reason: ev.toolCancel.reason})
		}
	case serverEventItemCreated:
		if ev.itemCreated.kind == itemKindFunctionCallOutput && s.calls.acknowledged(ev.itemCreated.callID) {
			*out = append(*out, Effect{
				Kind: EffectSend,
				Frame: LiveFrame{event: clientEvent{
					action:         "response.create",
					responseCreate: &responseCreate{CallIDs: []string{ev.itemCreated.callID}},
				}},
			})
		}
	case serverEventMediaConfigured:
		if ev.mediaConfigured.errMsg == nil {
			s.media = ev.mediaConfigured
		}
	case serverEventInputTranscript:
		*out = append(*out, Effect{Kind: EffectInputTranscript, Text: ev.inputTranscript.text, Turn: ev.inputTranscript.turn, IsFinal: false})
	case serverEventInputTranscriptDone:
		*out = append(*out, Effect{Kind: EffectInputTranscript, Text: ev.inputTranscript.text, Turn: ev.inputTranscript.turn, IsFinal: true})
	case serverEventInputCompleted:
		*out = append(*out, Effect{Kind: EffectInputCompleted, Outcome: ev.inputCompleted.outcome, RunID: ev.inputCompleted.runID})
	case serverEventOutputTranscript:
		*out = append(*out, Effect{Kind: EffectOutputTranscript, Text: ev.outputText.text, IsFinal: false})
	case serverEventOutputTranscriptDone:
		*out = append(*out, Effect{Kind: EffectOutputTranscript, Text: ev.outputText.text, IsFinal: true})
	case serverEventPaused:
		s.paused = true
		r := ev.paused.reason
		*out = append(*out, Effect{Kind: EffectPaused, Reason: &r})
	case serverEventResumed:
		s.paused = false
		r := ev.resumed.reason
		*out = append(*out, Effect{Kind: EffectResumed, Reason: &r, PausedMs: ev.resumed.pausedMs})
	case serverEventError:
		*out = append(*out, Effect{Kind: EffectWarning, Code: string(ev.errFrame.code), Message: ev.errFrame.message})
	case serverEventAttached:
		return protocolErr("session_attached arrived twice")
	case serverEventSpeechStarted:
		s.paused = false
		*out = append(*out, Effect{Kind: EffectSpeechStarted})
	}
	return nil
}

// ProbeAPIKey performs a real MOSS-Live-1.1 handshake (`attach_session` -> `session_attached` -> `session.close` -> `session.closed`)
// without transmitting microphone audio, proving key authentication and realtime endpoint reachability.
func ProbeAPIKey(ctx context.Context, baseURL string, model LiveModel, apiKey string) (string, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return "", errors.New("MOSS API key not configured")
	}
	rawBase := strings.TrimSpace(baseURL)
	if rawBase == "" {
		rawBase = LiveURL
	}
	if !model.Valid() {
		model = DefaultLiveModel
	}
	wsURL, err := BuildConnectURL(rawBase, model.String(), "")
	if err != nil {
		return "", err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	sess, first, err := NewSession(CallSetup(model))
	if err != nil {
		return "", err
	}
	writer, reader, err := Connect(probeCtx, wsURL, key)
	if err != nil {
		return "", err
	}
	defer writer.Close()

	if err := writer.Send(probeCtx, first); err != nil {
		return "", err
	}

	var sessionID string
	for sessionID == "" {
		inc, rErr := reader.Recv(probeCtx)
		if rErr != nil {
			return "", rErr
		}
		switch inc.Kind {
		case IncomingText:
			if _, err := sess.OnText(inc.Text); err != nil {
				return "", err
			}
			sessionID = sess.SessionID()
		case IncomingClosed:
			if msg, bad := inc.Closed.IntoError(false); bad {
				return "", fmt.Errorf("%s", msg)
			}
			return "", errors.New("MOSS closed connection before session_attached")
		}
	}

	// Stop billing immediately and drain up to 2s for session.closed receipt.
	_ = writer.Send(probeCtx, sess.CloseSession())
	drainCtx, cancelDrain := context.WithTimeout(probeCtx, 2*time.Second)
	defer cancelDrain()
	for {
		inc, rErr := reader.Recv(drainCtx)
		if rErr != nil || inc.Kind == IncomingClosed {
			break
		}
		if inc.Kind == IncomingText {
			effs, _ := sess.OnText(inc.Text)
			done := false
			for _, eff := range effs {
				if eff.Kind == EffectClosed {
					done = true
				}
			}
			if done {
				break
			}
		}
	}
	return sessionID, nil
}
