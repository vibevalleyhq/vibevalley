package net

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	DefaultMaxSSELineBytes = 8 * 1024 * 1024
	utf8BOM                = "\uFEFF"
)

// ErrSSELineTooLarge is returned when an incoming SSE line exceeds the configured byte limit.
var ErrSSELineTooLarge = errors.New("sse line exceeds maximum byte size")

// SSEEvent represents one decoded or outbound Server-Sent Event frame.
type SSEEvent struct {
	Event string
	Data  string
	ID    string
	Retry uint64 // milliseconds; 0 means unset
}

// SSEDecoder is a stateful, UTF-8 chunk-split-safe Server-Sent Events decoder.
// Incomplete lines are buffered as raw bytes until \n, \r\n, or confirmed \r arrives,
// guaranteeing multi-byte UTF-8 sequences split across TCP chunks are never corrupted.
type SSEDecoder struct {
	rawBuf       []byte
	maxLineBytes int
	firstLine    bool
	eventType    string
	hasEvent     bool
	dataLines    []string
	lastID       string
	hasID        bool
	lastSeenID   string
	retry        uint64
	hasRetry     bool
}

// NewSSEDecoder creates an SSEDecoder with the default 8 MiB line cap.
func NewSSEDecoder() *SSEDecoder {
	return NewSSEDecoderWithLimit(DefaultMaxSSELineBytes)
}

// NewSSEDecoderWithLimit creates an SSEDecoder with a custom max line length in bytes.
func NewSSEDecoderWithLimit(maxLineBytes int) *SSEDecoder {
	if maxLineBytes < 1 {
		maxLineBytes = 1
	}
	return &SSEDecoder{
		maxLineBytes: maxLineBytes,
		firstLine:    true,
	}
}

// LastEventID returns the most recent non-null event ID seen by the decoder (sticky per SSE spec).
func (d *SSEDecoder) LastEventID() string {
	return d.lastSeenID
}

func (d *SSEDecoder) decodeLineBytes(b []byte) (string, error) {
	if len(b) > d.maxLineBytes {
		return "", fmt.Errorf("%w (%d bytes)", ErrSSELineTooLarge, d.maxLineBytes)
	}
	var text string
	if utf8.Valid(b) {
		text = string(b)
	} else {
		text = strings.ToValidUTF8(string(b), "\uFFFD")
	}
	if d.firstLine {
		d.firstLine = false
		text = strings.TrimPrefix(text, utf8BOM)
	}
	return text, nil
}

// PushLinesFromChunk appends raw TCP bytes and returns all complete UTF-8 lines,
// holding back a trailing lone \r until the next byte disambiguates \r\n vs \r.
func (d *SSEDecoder) PushLinesFromChunk(chunk []byte) ([]string, error) {
	if len(chunk) == 0 {
		return nil, nil
	}
	d.rawBuf = append(d.rawBuf, chunk...)
	var lines []string
	start := 0
	n := len(d.rawBuf)
	for i := 0; i < n; {
		b := d.rawBuf[i]
		if b == '\n' {
			lineEnd := i
			if i > start && d.rawBuf[i-1] == '\r' {
				lineEnd = i - 1
			}
			line, err := d.decodeLineBytes(d.rawBuf[start:lineEnd])
			if err != nil {
				d.rawBuf = d.rawBuf[:0]
				return nil, err
			}
			lines = append(lines, line)
			start = i + 1
			i++
			continue
		}
		if b == '\r' {
			if i+1 < n {
				line, err := d.decodeLineBytes(d.rawBuf[start:i])
				if err != nil {
					d.rawBuf = d.rawBuf[:0]
					return nil, err
				}
				lines = append(lines, line)
				if d.rawBuf[i+1] == '\n' {
					start = i + 2
					i += 2
				} else {
					start = i + 1
					i++
				}
				continue
			}
			break
		}
		if i-start+1 > d.maxLineBytes {
			d.rawBuf = d.rawBuf[:0]
			return nil, fmt.Errorf("%w (%d bytes)", ErrSSELineTooLarge, d.maxLineBytes)
		}
		i++
	}
	if start > 0 {
		remaining := copy(d.rawBuf, d.rawBuf[start:])
		d.rawBuf = d.rawBuf[:remaining]
	}
	return lines, nil
}

// FinishLines flushes any trailing unterminated line at clean EOF.
func (d *SSEDecoder) FinishLines() (string, bool, error) {
	if len(d.rawBuf) == 0 {
		return "", false, nil
	}
	tail := d.rawBuf
	d.rawBuf = nil
	if len(tail) > 0 && tail[len(tail)-1] == '\r' {
		tail = tail[:len(tail)-1]
	}
	line, err := d.decodeLineBytes(tail)
	if err != nil {
		return "", false, err
	}
	return line, true, nil
}

func (d *SSEDecoder) dispatchPending() (SSEEvent, bool) {
	if len(d.dataLines) == 0 && !d.hasEvent && !d.hasID && !d.hasRetry {
		return SSEEvent{}, false
	}
	ev := SSEEvent{
		Event: d.eventType,
		Data:  strings.Join(d.dataLines, "\n"),
		ID:    d.lastID,
		Retry: d.retry,
	}
	d.eventType = ""
	d.hasEvent = false
	d.dataLines = d.dataLines[:0]
	d.lastID = ""
	d.hasID = false
	d.retry = 0
	d.hasRetry = false
	return ev, true
}

// PushLine feeds one decoded SSE line, returning (event, true) on a blank dispatch line.
func (d *SSEDecoder) PushLine(rawLine string) (SSEEvent, bool) {
	line := strings.TrimRight(rawLine, "\r\n")
	if d.firstLine {
		d.firstLine = false
		line = strings.TrimPrefix(line, utf8BOM)
	}
	if line == "" {
		return d.dispatchPending()
	}
	if strings.HasPrefix(line, ":") {
		return SSEEvent{}, false
	}
	field, val, found := strings.Cut(line, ":")
	if found {
		val = strings.TrimPrefix(val, " ")
	}
	switch field {
	case "event":
		d.eventType = val
		d.hasEvent = val != ""
	case "data":
		d.dataLines = append(d.dataLines, val)
	case "id":
		if !strings.ContainsRune(val, '\x00') {
			d.lastID = val
			d.hasID = true
			d.lastSeenID = val
		}
	case "retry":
		if val != "" {
			if ms, err := strconv.ParseUint(val, 10, 64); err == nil {
				d.retry = ms
				d.hasRetry = true
			}
		}
	}
	return SSEEvent{}, false
}

// PushChunk feeds raw bytes and returns all complete SSEEvents decoded so far.
func (d *SSEDecoder) PushChunk(chunk []byte) ([]SSEEvent, error) {
	lines, err := d.PushLinesFromChunk(chunk)
	if err != nil {
		return nil, err
	}
	var events []SSEEvent
	for _, line := range lines {
		if ev, ok := d.PushLine(line); ok {
			events = append(events, ev)
		}
	}
	return events, nil
}

// Finish flushes any trailing line and pending event fields at clean stream EOF.
func (d *SSEDecoder) Finish() ([]SSEEvent, error) {
	var events []SSEEvent
	if tail, ok, err := d.FinishLines(); err != nil {
		return nil, err
	} else if ok {
		if ev, dispatched := d.PushLine(tail); dispatched {
			events = append(events, ev)
		}
	}
	if pending, ok := d.dispatchPending(); ok {
		events = append(events, pending)
	}
	return events, nil
}

// ReadSSEStream reads chunks from r until EOF, ctx cancellation, or onEvent returning (true, nil) / error.
func ReadSSEStream(ctx context.Context, r io.Reader, onEvent func(SSEEvent) (stop bool, err error)) error {
	dec := NewSSEDecoder()
	buf := make([]byte, 4096)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := r.Read(buf)
		if n > 0 {
			events, err := dec.PushChunk(buf[:n])
			if err != nil {
				return err
			}
			for _, ev := range events {
				stop, cbErr := onEvent(ev)
				if cbErr != nil {
					return cbErr
				}
				if stop {
					return nil
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				tailEvents, err := dec.Finish()
				if err != nil {
					return err
				}
				for _, ev := range tailEvents {
					stop, cbErr := onEvent(ev)
					if cbErr != nil {
						return cbErr
					}
					if stop {
						return nil
					}
				}
				return nil
			}
			return readErr
		}
	}
}

var sseBufPool = sync.Pool{
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, 512))
	},
}

// AppendSSEEvent encodes ev into dst without intermediate allocations.
func AppendSSEEvent(dst []byte, ev SSEEvent) []byte {
	if ev.Event != "" {
		dst = append(dst, "event: "...)
		dst = append(dst, ev.Event...)
		dst = append(dst, '\n')
	}
	if ev.ID != "" {
		dst = append(dst, "id: "...)
		dst = append(dst, ev.ID...)
		dst = append(dst, '\n')
	}
	if ev.Retry > 0 {
		dst = append(dst, "retry: "...)
		dst = strconv.AppendUint(dst, ev.Retry, 10)
		dst = append(dst, '\n')
	}
	if ev.Data == "" {
		if ev.Event == "" && ev.ID == "" && ev.Retry == 0 {
			return dst
		}
		dst = append(dst, "data:\n"...)
	} else {
		rest := ev.Data
		for {
			line, after, found := strings.Cut(rest, "\n")
			line = strings.TrimSuffix(line, "\r")
			dst = append(dst, "data: "...)
			dst = append(dst, line...)
			dst = append(dst, '\n')
			if !found {
				break
			}
			rest = after
		}
	}
	dst = append(dst, '\n')
	return dst
}

// WriteSSEEvent writes a formatted SSEEvent to w using a pooled buffer (zero steady-state allocs).
func WriteSSEEvent(w io.Writer, ev SSEEvent) error {
	buf := sseBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	out := AppendSSEEvent(buf.Bytes(), ev)
	_, err := w.Write(out)
	if cap(out) <= 64*1024 {
		// Re-pool buffer when reasonably sized.
		buf.Reset()
		sseBufPool.Put(buf)
	}
	return err
}

// SSEWriter streams SSE frames to an http.ResponseWriter with immediate flushing.
type SSEWriter struct {
	w       http.ResponseWriter
	flusher http.Flusher
	scratch []byte
}

// NewSSEWriter sets standard SSE response headers and returns an SSEWriter.
func NewSSEWriter(w http.ResponseWriter) (*SSEWriter, error) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		return nil, errors.New("http.ResponseWriter does not implement http.Flusher")
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	return &SSEWriter{
		w:       w,
		flusher: flusher,
		scratch: make([]byte, 0, 512),
	}, nil
}

// Send writes ev and flushes immediately.
func (s *SSEWriter) Send(ev SSEEvent) error {
	s.scratch = AppendSSEEvent(s.scratch[:0], ev)
	if _, err := s.w.Write(s.scratch); err != nil {
		return err
	}
	s.flusher.Flush()
	return nil
}

// SendComment writes an SSE comment line (e.g. keepalive) and flushes immediately.
func (s *SSEWriter) SendComment(comment string) error {
	s.scratch = append(s.scratch[:0], ':', ' ')
	s.scratch = append(s.scratch, comment...)
	s.scratch = append(s.scratch, '\n', '\n')
	if _, err := s.w.Write(s.scratch); err != nil {
		return err
	}
	s.flusher.Flush()
	return nil
}

// LastEventID extracts the Last-Event-ID header (or fallback query param `lastEventId`) from r.
func LastEventID(r *http.Request) string {
	if r == nil {
		return ""
	}
	if id := strings.TrimSpace(r.Header.Get("Last-Event-ID")); id != "" {
		return id
	}
	return strings.TrimSpace(r.URL.Query().Get("lastEventId"))
}
