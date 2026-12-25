package media

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// OnBinary processes one downlink binary audio frame paired with the preceding response.audio.context.
func (s *intSession) OnBinary(audio []byte) ([]intEffect, error) {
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
			return []intEffect{{Kind: effectPlay, Audio: cp, Length: 0}}, nil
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
		length = pcM16Duration(len(audio), rate)
	} else {
		return nil, protocolErr("compressed audio arrived without duration_ms")
	}

	s.playback.enqueue(ctx.chunk(), length)
	cp := append([]byte(nil), audio...)
	out := []intEffect{{Kind: effectPlay, Audio: cp, Length: length}}
	if length == 0 {
		for _, f := range s.receipts() {
			out = append(out, intEffect{Kind: effectSend, Frame: f})
		}
	}
	return out, nil
}

// OnPlayed advances the rendered playback position and returns any playback receipts now due.
func (s *intSession) OnPlayed(position time.Duration) []liveFrame {
	if position > s.playback.played {
		s.playback.played = position
	}
	return s.receipts()
}

func (s *intSession) uplink(audio []byte) ([]byte, bool) {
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
func (s *intSession) PushMic(pcm []byte) [][]byte {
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
func (s *intSession) SetMic(enabled bool) (liveFrame, bool) {
	if s.phase != phaseLive || s.mic == enabled {
		return liveFrame{}, false
	}
	s.mic = enabled
	return liveFrame{event: clientEvent{action: "mic_state", micEnabled: enabled}}, true
}

// CloseSession encodes a MOSS-Live-1.1 `session.close` frame to stop server billing immediately.
func (s *intSession) CloseSession() liveFrame {
	return liveFrame{event: clientEvent{action: "session.close"}}
}

// UpdateScenario patches turn-taking preset ("eager", "normal", "cautious") mid-call.
func (s *intSession) UpdateScenario(preset ScenarioPreset, description string) (liveFrame, error) {
	if s.phase != phaseLive {
		return liveFrame{}, &sessionError{Kind: sessionErrNotLive}
	}
	sp := sessionPatch{
		scenario: &scenarioConfig{
			Preset:      preset,
			Description: takeRunes(description, scenarioDescChars),
		},
	}
	ce := clientEvent{action: "session.update", session: &sp}
	if err := ce.check(); err != nil {
		return liveFrame{}, &sessionError{Kind: sessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return liveFrame{event: ce}, nil
}

// CreateUserMessage encodes a `conversation.item.create` frame for a typed user text turn.
func (s *intSession) CreateUserMessage(itemID, text string) (liveFrame, error) {
	if s.phase != phaseLive {
		return liveFrame{}, &sessionError{Kind: sessionErrNotLive}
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
		return liveFrame{}, &sessionError{Kind: sessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return liveFrame{event: ce}, nil
}

// CreateUserImageMessage encodes a `conversation.item.create` frame injecting 1..4 `input_image` data URLs
// (and optional accompanying `input_text`) into the live conversation without requiring a video stream encoder.
func (s *intSession) CreateUserImageMessage(itemID, prompt string, imageDataURLs ...string) (liveFrame, error) {
	if s.phase != phaseLive {
		return liveFrame{}, &sessionError{Kind: sessionErrNotLive}
	}
	var idPtr *string
	if id := strings.TrimSpace(itemID); id != "" {
		idPtr = &id
	}
	var parts []messageContentPart
	if trimmed := strings.TrimSpace(prompt); trimmed != "" {
		parts = append(parts, inputTextPart(trimmed))
	}
	for _, img := range imageDataURLs {
		if strings.TrimSpace(img) != "" {
			parts = append(parts, inputImagePart(strings.TrimSpace(img)))
		}
	}
	ce := clientEvent{
		action:  "conversation.item.create",
		message: &messageItem{Kind: itemKindMessage, ID: idPtr, Role: "user", Parts: parts},
	}
	if err := ce.check(); err != nil {
		return liveFrame{}, &sessionError{Kind: sessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return liveFrame{event: ce}, nil
}

// CreateSpeechResponse encodes a `response.create` frame instructing MOSS to speak exact text verbatim.
func (s *intSession) CreateSpeechResponse(eventID, speech string, interrupt bool) (liveFrame, error) {
	if s.phase != phaseLive {
		return liveFrame{}, &sessionError{Kind: sessionErrNotLive}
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
		return liveFrame{}, &sessionError{Kind: sessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return liveFrame{event: ce}, nil
}

// CreateInstructedResponse encodes a `response.create` frame prompting MOSS to answer (e.g. after CreateUserMessage/Image).
func (s *intSession) CreateInstructedResponse(eventID, instructions string, interrupt bool) (liveFrame, error) {
	if s.phase != phaseLive {
		return liveFrame{}, &sessionError{Kind: sessionErrNotLive}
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
		return liveFrame{}, &sessionError{Kind: sessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return liveFrame{event: ce}, nil
}

// AppendInstructions encodes a validated session.instructions.append frame for hot context updates.
func (s *intSession) AppendInstructions(eventID, content string) (liveFrame, error) {
	if s.phase != phaseLive {
		return liveFrame{}, &sessionError{Kind: sessionErrNotLive}
	}
	evID := eventID
	ce := clientEvent{
		action: "session.instructions.append",
		append: &appendPayload{Content: content, EventID: &evID},
	}
	if err := ce.check(); err != nil {
		return liveFrame{}, &sessionError{Kind: sessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return liveFrame{event: ce}, nil
}

// AppendCommentary encodes a validated session-level session.commentary.append frame.
func (s *intSession) AppendCommentary(eventID, content string) (liveFrame, error) {
	if s.phase != phaseLive {
		return liveFrame{}, &sessionError{Kind: sessionErrNotLive}
	}
	evID := eventID
	st := AppendStatusCompleted
	ce := clientEvent{
		action: "session.commentary.append",
		append: &appendPayload{Content: content, EventID: &evID, Status: &st},
	}
	if err := ce.check(); err != nil {
		return liveFrame{}, &sessionError{Kind: sessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return liveFrame{event: ce}, nil
}

// SendDelegationFrame validates and wraps a Delegation OutboundFrame for this live session.
func (s *intSession) SendDelegationFrame(frame OutboundFrame) (liveFrame, error) {
	if s.phase != phaseLive {
		return liveFrame{}, &sessionError{Kind: sessionErrNotLive}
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
		return liveFrame{}, protocolErr("attach_session is managed by NewSession")
	default:
		return liveFrame{}, protocolErr(fmt.Sprintf("unsupported delegation outbound frame %q", frame.Kind))
	}
	if err := ce.check(); err != nil {
		return liveFrame{}, &sessionError{Kind: sessionErrLimit, Detail: err.Error(), Cause: err}
	}
	return liveFrame{event: ce}, nil
}

// SetVideoState toggles camera or screen-share uplink; refuses enabling unless video.stream was negotiated.
func (s *intSession) SetVideoState(source intVideoSource, enabled bool) (liveFrame, error) {
	if s.phase != phaseLive {
		return liveFrame{}, &sessionError{Kind: sessionErrNotLive}
	}
	if enabled && !s.media.hasNegotiatedVideoStream() {
		return liveFrame{}, &sessionError{
			Kind:   sessionErrRefused,
			Detail: "video.stream was not negotiated in media.configured",
		}
	}
	return liveFrame{event: clientEvent{action: "video.state", videoSource: source, videoEnabled: enabled}}, nil
}

// SetVideoStreamFocus selects the active video stream focus; requires a negotiated video.stream.
func (s *intSession) SetVideoStreamFocus(source intVideoSource) (liveFrame, error) {
	if s.phase != phaseLive {
		return liveFrame{}, &sessionError{Kind: sessionErrNotLive}
	}
	if !s.media.hasNegotiatedVideoStream() {
		return liveFrame{}, &sessionError{
			Kind:   sessionErrRefused,
			Detail: "video.stream was not negotiated in media.configured",
		}
	}
	return liveFrame{event: clientEvent{action: "video.stream_focus", videoSource: source}}, nil
}

// ToolOutput submits the answer for an open ToolCall; returns (zero, false, nil) if MOSS already cancelled it.
func (s *intSession) ToolOutput(callID, output string) (liveFrame, bool, error) {
	if s.phase != phaseLive {
		return liveFrame{}, false, &sessionError{Kind: sessionErrNotLive}
	}
	accepted, err := s.calls.answer(callID)
	if err != nil {
		return liveFrame{}, false, err
	}
	if !accepted {
		return liveFrame{}, false, nil
	}
	return liveFrame{event: clientEvent{
		action:     "conversation.item.create",
		toolOutput: &toolOutputItem{Kind: itemKindFunctionCallOutput, CallID: callID, Output: output},
	}}, true, nil
}

func (s *intSession) receipts() []liveFrame {
	return s.playback.drain(s.media.playbackMode() == playbackModeClient)
}

func (s *intSession) handleAttached(data attachedData, out *[]intEffect) error {
	if !mossIDOK(data.sessionID) {
		return protocolErr("session id is empty or too long")
	}
	if data.memoryScope != s.setup.attach.MemoryScope || data.delegation != s.setup.attach.Delegation {
		return &sessionError{
			Kind: sessionErrRefused,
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
		*out = append(*out, intEffect{Kind: effectDelegationEvent, DelegationEvent: &ev})
	}
	s.sessionID = data.sessionID
	if s.setup.voice != "" {
		s.phase = phaseVoicing
		*out = append(*out, intEffect{
			Kind:  effectSend,
			Frame: liveFrame{event: clientEvent{action: "change_voice", voiceName: s.setup.voice}},
		})
	} else {
		s.sendConfigure(out)
	}
	return nil
}

func (s *intSession) sendConfigure(out *[]intEffect) {
	s.phase = phaseConfiguring
	sp := s.setup.session.clone()
	*out = append(*out, intEffect{
		Kind:  effectSend,
		Frame: liveFrame{event: clientEvent{action: "session.update", session: &sp}},
	})
}

func (s *intSession) handleNegotiated(data mediaConfiguredData, out *[]intEffect) error {
	if data.errMsg != nil {
		return &sessionError{Kind: sessionErrRefused, Detail: *data.errMsg}
	}
	s.media = data
	s.phase = phaseLive
	s.mic = s.setup.mic
	*out = append(*out, intEffect{
		Kind:  effectSend,
		Frame: liveFrame{event: clientEvent{action: "media.mode", binaryProtocol: binaryProtocolTaggedV1}},
	})
	if s.setup.context != nil {
		ctxCopy := *s.setup.context
		*out = append(*out, intEffect{
			Kind:  effectSend,
			Frame: liveFrame{event: clientEvent{action: "client_context.update", context: &ctxCopy}},
		})
	}
	*out = append(*out, intEffect{
		Kind:  effectSend,
		Frame: liveFrame{event: clientEvent{action: "mic_state", micEnabled: s.mic}},
	})
	var pcmRate *uint32
	if rate, ok := data.output().pcmRate(); ok {
		r := rate
		pcmRate = &r
	}
	*out = append(*out, intEffect{Kind: effectReady, SessionID: s.sessionID, OutputPCMRate: pcmRate})
	return nil
}

func (s *intSession) handleLive(ev serverEvent, out *[]intEffect) error {
	receipts := s.media.playbackMode() == playbackModeClient
	switch ev.kind {
	case serverEventAudioContext:
		return s.playback.context(ev.audioContext)
	case serverEventAudioDone:
		if !s.playback.ended.contains(ev.audioDone.RunID) {
			s.playback.finished = append(s.playback.finished, ev.audioDone)
		}
		for _, f := range s.receipts() {
			*out = append(*out, intEffect{Kind: effectSend, Frame: f})
		}
	case serverEventAudioStop:
		*out = append(*out, s.playback.cut(ev.audioStop.runID, receipts)...)
	case serverEventInterrupted:
		*out = append(*out, s.playback.cut(ev.interrupted.runID, receipts)...)
	case serverEventResponseEnded:
		if ev.responseEnded.status == endStatusAborted || ev.responseEnded.status == endStatusFailed {
			*out = append(*out, s.playback.cut(ev.responseEnded.runID, receipts)...)
		}
		*out = append(*out, intEffect{Kind: effectResponseEnded, RunID: ev.responseEnded.runID})
	case serverEventToolCall:
		if tc, ok := s.calls.offer(ev.toolCall); ok {
			cp := tc
			*out = append(*out, intEffect{Kind: effectToolCall, ToolCall: &cp})
		}
	case serverEventResponseDone:
		for _, call := range ev.responseDone.calls {
			if tc, ok := s.calls.offer(call); ok {
				cp := tc
				*out = append(*out, intEffect{Kind: effectToolCall, ToolCall: &cp})
			}
		}
	case serverEventToolCancel:
		if s.calls.cancel(ev.toolCancel.callID) {
			*out = append(*out, intEffect{Kind: effectToolCancelled, CallID: ev.toolCancel.callID, Reason: ev.toolCancel.reason})
		}
	case serverEventItemCreated:
		if ev.itemCreated.kind == itemKindFunctionCallOutput && s.calls.acknowledged(ev.itemCreated.callID) {
			*out = append(*out, intEffect{
				Kind: effectSend,
				Frame: liveFrame{event: clientEvent{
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
		*out = append(*out, intEffect{Kind: effectInputTranscript, Text: ev.inputTranscript.text, Turn: ev.inputTranscript.turn, IsFinal: false})
	case serverEventInputTranscriptDone:
		*out = append(*out, intEffect{Kind: effectInputTranscript, Text: ev.inputTranscript.text, Turn: ev.inputTranscript.turn, IsFinal: true})
	case serverEventInputCompleted:
		*out = append(*out, intEffect{Kind: effectInputCompleted, Outcome: ev.inputCompleted.outcome, RunID: ev.inputCompleted.runID})
	case serverEventOutputTranscript:
		*out = append(*out, intEffect{Kind: effectOutputTranscript, Text: ev.outputText.text, IsFinal: false})
	case serverEventOutputTranscriptDone:
		*out = append(*out, intEffect{Kind: effectOutputTranscript, Text: ev.outputText.text, IsFinal: true})
	case serverEventPaused:
		s.paused = true
		r := ev.paused.reason
		*out = append(*out, intEffect{Kind: effectPaused, Reason: &r})
	case serverEventResumed:
		s.paused = false
		r := ev.resumed.reason
		*out = append(*out, intEffect{Kind: effectResumed, Reason: &r, PausedMs: ev.resumed.pausedMs})
	case serverEventError:
		*out = append(*out, intEffect{Kind: effectWarning, Code: string(ev.errFrame.code), Message: ev.errFrame.message})
	case serverEventAttached:
		return protocolErr("session_attached arrived twice")
	case serverEventSpeechStarted:
		s.paused = false
		*out = append(*out, intEffect{Kind: effectSpeechStarted})
	}
	return nil
}

// ProbeAPIKey performs a real MOSS-Live-1.1 handshake (`attach_session` -> `session_attached` -> `session.close` -> `session.closed`)
// without transmitting microphone audio, proving key authentication and realtime endpoint reachability.
func probeAPIKey(ctx context.Context, baseURL string, model LiveModel, apiKey string) (string, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return "", fmt.Errorf("MOSS API key not configured")
	}
	rawBase := strings.TrimSpace(baseURL)
	if rawBase == "" {
		rawBase = liveURL
	}
	if !model.Valid() {
		model = DefaultLiveModel
	}
	wsURL, err := buildConnectURL(rawBase, model.String(), "")
	if err != nil {
		return "", err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	sess, first, err := newSession(CallSetup(model))
	if err != nil {
		return "", err
	}
	writer, reader, err := connect(probeCtx, wsURL, key)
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
		case incomingText:
			if _, err := sess.OnText(inc.Text); err != nil {
				return "", err
			}
			sessionID = sess.SessionID()
		case incomingClosed:
			if msg, bad := inc.Closed.IntoError(false); bad {
				return "", fmt.Errorf("%s", msg)
			}
			return "", fmt.Errorf("MOSS closed connection before session_attached")
		}
	}

	// Stop billing immediately and drain up to 2s for session.closed receipt.
	_ = writer.Send(probeCtx, sess.CloseSession())
	drainCtx, cancelDrain := context.WithTimeout(probeCtx, 2*time.Second)
	defer cancelDrain()
	for {
		inc, rErr := reader.Recv(drainCtx)
		if rErr != nil || inc.Kind == incomingClosed {
			break
		}
		if inc.Kind == incomingText {
			effs, _ := sess.OnText(inc.Text)
			done := false
			for _, eff := range effs {
				if eff.Kind == effectClosed {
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
