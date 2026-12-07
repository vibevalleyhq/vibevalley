package moss

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"sync"
)

const (
	// MAX_PROGRESS_BYTES is the default maximum UTF-8 byte length for one public progress update.
	MAX_PROGRESS_BYTES = 600

	maxScannedLineBytes = 16 * 1024
)

// ProgressOptions controls how a progress update is surfaced to MOSS Live.
type ProgressOptions struct {
	// Spoken=false (default) emits session.thinking.append (silent context).
	// Spoken=true emits session.commentary.append (eligible for speech).
	Spoken bool
}

// SpokenProgressOptions returns ProgressOptions with Spoken=true.
func SpokenProgressOptions() ProgressOptions {
	return ProgressOptions{Spoken: true}
}

func isForbiddenProgressRune(r rune) bool {
	return (r >= 0x0000 && r <= 0x0008) ||
		r == 0x000B ||
		r == 0x000C ||
		(r >= 0x000E && r <= 0x001F) ||
		r == 0x007F ||
		(r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2066 && r <= 0x2069)
}

// NormalizeProgressText collapses whitespace and validates one public progress string
// against control/BiDi character exclusions, MAX_CONTENT_CHARS rune cap, and maxBytes UTF-8 byte cap.
//
// Returns ("", false, nil) when the text is empty, contains forbidden characters, or exceeds limits.
// Returns an error (LiveErrInvalidProgressLimit) when maxBytes <= 0.
func NormalizeProgressText(text string, maxBytes int) (string, bool, error) {
	if maxBytes <= 0 {
		return "", false, NewLiveError(LiveErrInvalidProgressLimit)
	}
	normalized := strings.Join(strings.Fields(text), " ")
	if normalized == "" || runeCount(normalized) > MAX_CONTENT_CHARS || len(normalized) > maxBytes {
		return "", false, nil
	}
	for _, r := range normalized {
		if isForbiddenProgressRune(r) {
			return "", false, nil
		}
	}
	return normalized, true, nil
}

// ProgressSink is a thread-safe, per-task progress reporter enforcing sanitization and deduplication.
type ProgressSink struct {
	report   func(text string, opts ProgressOptions) bool
	active   func() bool
	maxBytes int
	mu       sync.Mutex
	seen     map[string]struct{}
}

// NewProgressSink constructs a ProgressSink with an explicit delivery callback, active predicate, and byte cap.
func NewProgressSink(
	report func(text string, opts ProgressOptions) bool,
	active func() bool,
	maxBytes int,
) (*ProgressSink, error) {
	if maxBytes <= 0 {
		return nil, NewLiveError(LiveErrInvalidProgressLimit)
	}
	return &ProgressSink{
		report:   report,
		active:   active,
		maxBytes: maxBytes,
		seen:     make(map[string]struct{}),
	}, nil
}

// Report emits a silent progress milestone (Spoken=false, session.thinking.append).
func (s *ProgressSink) Report(text string) (bool, error) {
	return s.ReportWith(text, ProgressOptions{})
}

// ReportWith emits a progress milestone with explicit ProgressOptions.
// Returns (false, nil) when inactive, deduplicated, or rejected by backpressure.
// Returns LiveErrInvalidPublicProgress when text violates bounds.
func (s *ProgressSink) ReportWith(text string, opts ProgressOptions) (bool, error) {
	if !s.active() {
		return false, nil
	}
	value, ok, err := NormalizeProgressText(text, s.maxBytes)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, NewLiveError(LiveErrInvalidPublicProgress)
	}
	s.mu.Lock()
	_, already := s.seen[value]
	s.mu.Unlock()
	if already {
		return false, nil
	}
	accepted := s.report(value, opts)
	if accepted {
		s.mu.Lock()
		s.seen[value] = struct{}{}
		s.mu.Unlock()
	}
	return accepted, nil
}

// MarkedProgressParser incrementally parses standalone `{"moss_progress": "..."}` marker lines,
// scrubs lines containing a configured credential, emits clean progress updates, and strips
// marker lines from the final answer text.
type MarkedProgressParser struct {
	sink        *ProgressSink
	credential  string
	maxBytes    int
	pending     strings.Builder
	discardLine bool
}

// NewMarkedProgressParser constructs a MarkedProgressParser.
func NewMarkedProgressParser(sink *ProgressSink, credential string, maxBytes int) (*MarkedProgressParser, error) {
	if maxBytes <= 0 {
		return nil, NewLiveError(LiveErrInvalidProgressLimit)
	}
	return &MarkedProgressParser{
		sink:       sink,
		credential: credential,
		maxBytes:   maxBytes,
	}, nil
}

// Reset clears any buffered partial line state.
func (p *MarkedProgressParser) Reset() {
	p.pending.Reset()
	p.discardLine = false
}

func decodeMarkedProgressLine(trimmed string) (string, bool) {
	var parsed struct {
		MossProgress *string `json:"moss_progress"`
	}
	dec := json.NewDecoder(bytes.NewBufferString(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&parsed); err != nil {
		return "", false
	}
	// Reject trailing garbage after the JSON object.
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		return "", false
	}
	if parsed.MossProgress == nil {
		return "", false
	}
	return *parsed.MossProgress, true
}

func (p *MarkedProgressParser) inspectLine(line string, emit bool) bool {
	trimmed := strings.TrimSpace(line)
	afterBrace, ok := strings.CutPrefix(trimmed, "{")
	if !ok {
		return false
	}
	if !strings.HasPrefix(strings.TrimLeft(afterBrace, " \t\r\n"), `"moss_progress"`) {
		return false
	}
	progressText, valid := decodeMarkedProgressLine(trimmed)
	if !valid {
		return true
	}
	if p.credential != "" && strings.Contains(progressText, p.credential) {
		return true
	}
	if emit {
		if clean, ok, err := NormalizeProgressText(progressText, p.maxBytes); err == nil && ok {
			_, _ = p.sink.Report(clean)
		}
	}
	return true
}

// PushDelta feeds a streaming text chunk; completed lines carrying moss_progress are emitted immediately.
func (p *MarkedProgressParser) PushDelta(chunk string) {
	for _, r := range chunk {
		if r == '\n' {
			if !p.discardLine {
				p.inspectLine(p.pending.String(), true)
			}
			p.pending.Reset()
			p.discardLine = false
		} else if !p.discardLine {
			p.pending.WriteRune(r)
			if p.pending.Len() > maxScannedLineBytes {
				p.pending.Reset()
				p.discardLine = true
			}
		}
	}
}

// Finalize strips any `{"moss_progress": ...}` lines from text and returns the trimmed final answer.
func (p *MarkedProgressParser) Finalize(text string, emit bool) string {
	lines := strings.Split(text, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if !p.inspectLine(line, emit) {
			kept = append(kept, line)
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}
