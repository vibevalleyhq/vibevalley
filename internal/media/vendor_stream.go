package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"time"
)

// sseEvent represents a decoded Server-Sent Event.
type sseEvent struct {
	event string
	data  string
	retry bool
}

// sseDecoder preserves multibyte UTF-8 across arbitrary network chunk splits.
type sseDecoder struct {
	maxLine  int
	lineBuf  []byte
	event    string
	data     []string
	hasRetry bool
}

func (d *sseDecoder) push(chunk []byte) ([]sseEvent, bool) {
	var out []sseEvent
	for _, b := range chunk {
		if b == '\n' {
			line := d.lineBuf
			if len(line) > 0 && line[len(line)-1] == '\r' {
				line = line[:len(line)-1]
			}
			d.lineBuf = d.lineBuf[:0]
			if ev, ok := d.feedLine(string(line)); ok {
				out = append(out, ev)
			}
			continue
		}
		d.lineBuf = append(d.lineBuf, b)
		if len(d.lineBuf) > d.maxLine {
			return nil, false
		}
	}
	return out, true
}

func (d *sseDecoder) feedLine(line string) (sseEvent, bool) {
	if line == "" {
		if d.event == "" && len(d.data) == 0 && !d.hasRetry {
			return sseEvent{}, false
		}
		ev := sseEvent{
			event: d.event,
			data:  strings.Join(d.data, "\n"),
			retry: d.hasRetry,
		}
		d.event = ""
		d.data = d.data[:0]
		d.hasRetry = false
		return ev, true
	}
	if strings.HasPrefix(line, ":") {
		return sseEvent{}, false
	}
	field, value, hasColon := strings.Cut(line, ":")
	if hasColon && strings.HasPrefix(value, " ") {
		value = value[1:]
	}
	switch field {
	case "event":
		d.event = value
	case "data":
		d.data = append(d.data, value)
	case "retry":
		d.hasRetry = true
	}
	return sseEvent{}, false
}

func (m intMoss) streamSSE(
	ctx context.Context,
	key, path string,
	rawBody []byte,
	timeout time.Duration,
	maxEventBytes, maxWireBytes int,
	rejectedNotFound []string,
	stop *intStop, handle func(ev sseEvent) (done bool, err *streamError),
) *streamError {
	started := time.Now()
	resp, verr := m.send(ctx, vendorCall{
		key:         key,
		method:      "POST",
		path:        path,
		contentType: "application/json",
		body:        bytes.NewReader(rawBody),
		timeout:     timeout,
		audio:       true,
		stop:        stop,
	}, "text/event-stream")
	if verr != nil {
		return &streamError{Vendor: verr}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.Status < 200 || resp.Status >= 300 {
		raw, rerr := readMax(resp.Body, 1<<20, stop)
		if rerr != nil {
			return &streamError{Vendor: rerr}
		}
		return &streamError{Vendor: classifyHTTPStatus(resp.Status, raw, rejectedNotFound, false)}
	}
	if resp.MediaType() != "text/event-stream" {
		return &streamError{Vendor: invalidResponseErr()}
	}

	dec := sseDecoder{maxLine: maxEventBytes}
	buf := make([]byte, 16384)
	total := 0
	count := 0
	done := false
	tooLarge := func() *streamError { return &streamError{Vendor: newVendorError(reasonTooLarge, outcomeUnknown)} }

	for {
		if stop != nil && stop.Aborted() {
			return &streamError{Stopped: true}
		}
		if time.Since(started) > timeout {
			return &streamError{Vendor: newVendorError(reasonTimeout, outcomeUnknown)}
		}
		n, err := resp.Body.Read(buf)
		if n > 0 {
			total += n
			if total > maxWireBytes {
				return tooLarge()
			}
			events, ok := dec.push(buf[:n])
			if !ok {
				return tooLarge()
			}
			for _, ev := range events {
				if ev.retry {
					return &streamError{Vendor: invalidResponseErr()}
				}
				if ev.data == "" && ev.event == "" {
					continue
				}
				if len(ev.data) > maxEventBytes {
					return tooLarge()
				}
				count++
				if count > 100_000 {
					return tooLarge()
				}
				isDone, serr := handle(ev)
				if serr != nil {
					return serr
				}
				if isDone {
					done = true
					break
				}
			}
		}
		if done {
			break
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return &streamError{Vendor: newVendorError(reasonNetwork, outcomeUnknown)}
		}
	}
	if !done {
		return &streamError{Vendor: invalidResponseErr()}
	}
	return nil
}

// SpeechStream streams SSE speech events from POST /audio/speech into emit.
func (m intMoss) SpeechStream(ctx context.Context, key string, body mossBody, stop *intStop, emit func(speechVendorEvent) error) *streamError {
	if !isFlashSpeechModel(body.model) || body.fmt != "pcm" {
		return &streamError{Vendor: invalidInputErr()}
	}
	var payload wireSpeechPayload
	if err := json.Unmarshal(body.raw, &payload); err != nil {
		return &streamError{Vendor: invalidInputErr()}
	}
	f := false
	payload.DeliveryMethod = ""
	payload.Stream = true
	payload.StreamFormat = "sse"
	payload.Async = &f
	raw, _ := json.Marshal(payload)

	var (
		frame int64
		audio int
		task  bool
	)
	return m.streamSSE(ctx, key, "/audio/speech", raw, 300*time.Second, 1<<20, 192<<20, []string{"voice_not_found"}, stop, func(ev sseEvent) (bool, *streamError) {
		var wire struct {
			Type       string          `json:"type"`
			TaskID     string          `json:"task_id"`
			Format     string          `json:"format"`
			SampleRate int64           `json:"sample_rate"`
			Channels   int64           `json:"channels"`
			BitDepth   int64           `json:"bit_depth"`
			Audio      string          `json:"audio"`
			Usage      *wireAudioUsage `json:"usage"`
			MetaInfo   *struct {
				Performance *struct {
					AudioDurationS *float64 `json:"audio_duration_s"`
				} `json:"performance"`
			} `json:"meta_info"`
		}
		if err := json.Unmarshal([]byte(ev.data), &wire); err != nil {
			return false, &streamError{Vendor: invalidResponseErr()}
		}
		if ev.event != "" && ev.event != "message" && ev.event != wire.Type {
			return false, &streamError{Vendor: invalidResponseErr()}
		}
		switch wire.Type {
		case "task.created":
			if task || frame != 0 || !audioIDOK(wire.TaskID) {
				return false, &streamError{Vendor: invalidResponseErr()}
			}
			task = true
			if err := emit(speechVendorEvent{Kind: "task_created", TaskID: wire.TaskID}); err != nil {
				return false, &streamError{Mine: err.Error()}
			}
			return false, nil
		case "speech.created":
			if frame != 0 || wire.Format != "pcm" ||
				wire.SampleRate < 8000 || wire.SampleRate > 192000 ||
				wire.Channels < 1 || wire.Channels > 8 ||
				(wire.BitDepth != 8 && wire.BitDepth != 16 && wire.BitDepth != 24 && wire.BitDepth != 32) {
				return false, &streamError{Vendor: invalidResponseErr()}
			}
			frame = wire.Channels * wire.BitDepth / 8
			if err := emit(speechVendorEvent{Kind: "created", SampleRate: wire.SampleRate, Channels: wire.Channels, BitDepth: wire.BitDepth}); err != nil {
				return false, &streamError{Mine: err.Error()}
			}
			return false, nil
		case "speech.audio.delta":
			cleaned := strings.NewReplacer("\n", "", "\r", "").Replace(wire.Audio)
			if frame == 0 || cleaned == "" {
				return false, &streamError{Vendor: invalidResponseErr()}
			}
			decoded, err := base64.StdEncoding.DecodeString(cleaned)
			if err != nil || len(decoded) == 0 {
				return false, &streamError{Vendor: invalidResponseErr()}
			}
			audio += len(decoded)
			if len(decoded) > 512<<10 || audio > 128<<20 {
				return false, &streamError{Vendor: newVendorError(reasonTooLarge, outcomeUnknown)}
			}
			if err := emit(speechVendorEvent{Kind: "delta", Audio: decoded}); err != nil {
				return false, &streamError{Mine: err.Error()}
			}
			return false, nil
		case "speech.audio.done":
			if frame == 0 || audio == 0 || audio%int(frame) != 0 {
				return false, &streamError{Vendor: invalidResponseErr()}
			}
			usage, _ := convertAudioUsage(wire.Usage)
			var dur *float64
			if wire.MetaInfo != nil && wire.MetaInfo.Performance != nil {
				dur = wire.MetaInfo.Performance.AudioDurationS
			}
			if err := emit(speechVendorEvent{Kind: "done", Usage: usage, Duration: dur}); err != nil {
				return false, &streamError{Mine: err.Error()}
			}
			return true, nil
		default:
			return false, &streamError{Vendor: invalidResponseErr()}
		}
	})
}

// TranscriptionStream streams SSE transcription events from POST /audio/transcriptions into emit.
func (m intMoss) TranscriptionStream(ctx context.Context, key string, body mossBody, stop *intStop, emit func(transcriptionVendorEvent) error) *streamError {
	if !streamsTranscripts(body) {
		return &streamError{Vendor: invalidInputErr()}
	}
	var payload wireTranscriptionPayload
	if err := json.Unmarshal(body.raw, &payload); err != nil {
		return &streamError{Vendor: invalidInputErr()}
	}
	payload.ResponseFormat = "verbose_json"
	payload.Stream = true
	payload.Async = false
	raw, _ := json.Marshal(payload)

	first := true
	deltas, segLen, segs := 0, 0, 0
	return m.streamSSE(ctx, key, "/audio/transcriptions", raw, 900*time.Second, 4<<20, 32<<20, nil, stop, func(ev sseEvent) (bool, *streamError) {
		isFirst := first
		first = false
		var wire struct {
			Type         string          `json:"type"`
			TaskID       string          `json:"task_id"`
			Delta        string          `json:"delta"`
			ContentIndex int64           `json:"content_index"`
			Speaker      string          `json:"speaker"`
			Text         string          `json:"text"`
			Start        float64         `json:"start"`
			End          float64         `json:"end"`
			SessionUsage *wireAudioUsage `json:"session_usage"`
			Usage        *wireAudioUsage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(ev.data), &wire); err != nil {
			return false, &streamError{Vendor: invalidResponseErr()}
		}
		if ev.event != "" && ev.event != "message" && ev.event != wire.Type {
			return false, &streamError{Vendor: invalidResponseErr()}
		}
		tooLarge := func() *streamError { return &streamError{Vendor: newVendorError(reasonTooLarge, outcomeUnknown)} }
		switch wire.Type {
		case "task.created":
			if !isFirst || !audioIDOK(wire.TaskID) {
				return false, &streamError{Vendor: invalidResponseErr()}
			}
			if err := emit(transcriptionVendorEvent{Kind: "task_created", TaskID: wire.TaskID}); err != nil {
				return false, &streamError{Mine: err.Error()}
			}
			return false, nil
		case "transcript.text.delta":
			deltas += utf16Len(wire.Delta)
			if deltas > 1<<20 {
				return false, tooLarge()
			}
			if err := emit(transcriptionVendorEvent{Kind: "delta", Delta: wire.Delta}); err != nil {
				return false, &streamError{Mine: err.Error()}
			}
			return false, nil
		case "transcript.segment.done":
			seg, ok := convertSegment(wire.Speaker, wire.Text, wire.Start, wire.End)
			if !ok {
				return false, &streamError{Vendor: invalidResponseErr()}
			}
			segLen += utf16Len(seg.Text)
			segs++
			if segs > 10000 || segLen > 1<<20 {
				return false, tooLarge()
			}
			usage, _ := convertAudioUsage(wire.SessionUsage)
			if err := emit(transcriptionVendorEvent{Kind: "segment", Index: wire.ContentIndex, Segment: &seg, Usage: usage}); err != nil {
				return false, &streamError{Mine: err.Error()}
			}
			return false, nil
		case "transcript.text.done":
			if utf16Len(wire.Text) > 1<<20 {
				return false, tooLarge()
			}
			usage, _ := convertAudioUsage(wire.Usage)
			if err := emit(transcriptionVendorEvent{Kind: "done", Text: wire.Text, Usage: usage}); err != nil {
				return false, &streamError{Mine: err.Error()}
			}
			return true, nil
		default:
			return false, &streamError{Vendor: invalidResponseErr()}
		}
	})
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}
