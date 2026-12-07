// Package cli implements the pure-Go VibeValley CLI using github.com/alecthomas/kong:
// target/auth resolution (server.json & 0600 auth.json), pooled HTTP /api/v1 + SSE client,
// structured JSON/human output formatting, and all 21 domain command groups.
package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Process exit codes scripts can branch on (matching crates/cli::exit).
const (
	ExitOK          = 0
	ExitOther       = 1
	ExitUsage       = 2
	ExitRefused     = 3
	ExitMissing     = 4
	ExitUnreachable = 5
)

// NextHint suggests a follow-up action in structured CLI error envelopes.
type NextHint struct {
	Say string   `json:"say"`
	Run []string `json:"run,omitempty"`
}

// Failure is a structured command error rendered as one JSON line on stderr.
type Failure struct {
	Code    int        `json:"-"`
	Tag     string     `json:"tag"`
	Message string     `json:"message"`
	BizCode *uint32    `json:"bizCode,omitempty"`
	Status  *int       `json:"status,omitempty"`
	Next    []NextHint `json:"next,omitempty"`
}

func (f *Failure) Error() string {
	if f == nil {
		return ""
	}
	return fmt.Sprintf("%s: %s", f.Tag, f.Message)
}

// NewFailure creates a Failure with exit code, tag, and message.
func NewFailure(code int, tag, msg string) *Failure {
	return &Failure{Code: code, Tag: tag, Message: msg}
}

// UsageFailure creates a Failure with ExitUsage (2).
func UsageFailure(tag, msg string) *Failure {
	return NewFailure(ExitUsage, tag, msg)
}

// NoDryRun returns a standard usage Failure when a command does not support --dry-run.
func NoDryRun(command string) *Failure {
	return UsageFailure("NoDryRun", fmt.Sprintf("%s does not support --dry-run", command))
}

type failureEnvelope struct {
	Error *Failure `json:"error"`
}

// PrintTo writes the failure as one JSON line to w.
func (f *Failure) PrintTo(w io.Writer) {
	if f == nil || w == nil {
		return
	}
	raw, err := json.Marshal(failureEnvelope{Error: f})
	if err != nil {
		_, _ = fmt.Fprintf(w, "{\"error\":{\"tag\":%q,\"message\":%q}}\n", f.Tag, f.Message)
		return
	}
	_, _ = w.Write(append(raw, '\n'))
}

// Output controls whether stdout prints raw protocol JSON or compact human lines.
type Output struct {
	JSON bool
	Out  io.Writer
	Err  io.Writer
}

// NewOutput constructs an Output writing to out/err (defaulting to os.Stdout/os.Stderr).
func NewOutput(asJSON bool, out, errW io.Writer) Output {
	if out == nil {
		out = os.Stdout
	}
	if errW == nil {
		errW = os.Stderr
	}
	return Output{JSON: asJSON, Out: out, Err: errW}
}

// PrintLine writes a single line to Output.Out.
func (o Output) PrintLine(text string) {
	w := o.Out
	if w == nil {
		w = os.Stdout
	}
	_, _ = io.WriteString(w, text+"\n")
}

// Show prints value as compact JSON when o.JSON is true, or formats it via humanFn otherwise.
func (o Output) Show(value any, humanFn func() string) {
	if o.JSON {
		if raw, ok := value.(json.RawMessage); ok && len(raw) > 0 {
			o.PrintLine(strings.TrimSpace(string(raw)))
			return
		}
		raw, err := json.Marshal(value)
		if err != nil {
			o.PrintLine("null")
			return
		}
		o.PrintLine(string(raw))
		return
	}
	if humanFn != nil {
		if text := humanFn(); text != "" {
			o.PrintLine(text)
		}
		return
	}
	if raw, err := json.MarshalIndent(value, "", "  "); err == nil {
		o.PrintLine(string(raw))
	}
}

// OneLine collapses internal whitespace to single spaces.
func OneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// Line joins non-empty column parts with two spaces.
func Line(parts ...string) string {
	filtered := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			filtered = append(filtered, p)
		}
	}
	return strings.Join(filtered, "  ")
}

// KVRow is a key/value pair for KVLines formatting.
type KVRow struct {
	Key string
	Val string
}

// KVLines formats non-empty key/value rows one per line.
func KVLines(rows ...KVRow) string {
	var lines []string
	for _, r := range rows {
		if r.Val != "" {
			lines = append(lines, Line(r.Key, r.Val))
		}
	}
	return strings.Join(lines, "\n")
}

// FormatList formats a slice of items or returns emptyText if empty.
func FormatList[T any](items []T, emptyText string, rowFn func(T) string) string {
	if len(items) == 0 {
		return emptyText
	}
	lines := make([]string, len(items))
	for i, item := range items {
		lines[i] = rowFn(item)
	}
	return strings.Join(lines, "\n")
}

// NonEmptyOpt trims raw and rejects whitespace-only values when non-empty pointer is supplied.
func NonEmptyOpt(raw *string, flagName string) (string, bool, *Failure) {
	if raw == nil {
		return "", false, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return "", false, UsageFailure("InvalidValue", fmt.Sprintf("%s must not be empty", flagName))
	}
	return trimmed, true, nil
}

// IssueRef strips an optional leading '#' from an issue reference.
func IssueRef(raw string) string {
	return strings.TrimPrefix(strings.TrimSpace(raw), "#")
}

// MinuteOf formats a Unix millisecond timestamp as "YYYY-MM-DD HH:MM" UTC.
func MinuteOf(atMS int64) string {
	if atMS <= 0 {
		return ""
	}
	return time.UnixMilli(atMS).UTC().Format("2006-01-02 15:04")
}

// ReadTextInput reads literal text, stdin when raw=="-", or a file when prefixed with '@'.
func ReadTextInput(raw string, stdin io.Reader) (string, *Failure) {
	if raw == "-" {
		if stdin == nil {
			stdin = os.Stdin
		}
		data, err := io.ReadAll(stdin)
		if err != nil {
			return "", NewFailure(ExitOther, "File", fmt.Sprintf("failed to read stdin: %v", err))
		}
		return string(data), nil
	}
	if path, ok := strings.CutPrefix(raw, "@"); ok {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", NewFailure(ExitOther, "File", fmt.Sprintf("failed to read %s: %v", path, err))
		}
		return string(data), nil
	}
	return raw, nil
}

// WriteFileBytes writes bytes to path creating parent directories if needed.
func WriteFileBytes(path string, data []byte) *Failure {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return NewFailure(ExitOther, "File", fmt.Sprintf("failed to create directory %s: %v", dir, err))
		}
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return NewFailure(ExitOther, "File", fmt.Sprintf("failed to write %s: %v", path, err))
	}
	return nil
}

// URLSegment percent-encodes a single URL path segment (RFC 3986 unreserved characters preserved).
func URLSegment(raw string) string {
	const hexUpper = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexUpper[c>>4])
			b.WriteByte(hexUpper[c&0x0f])
		}
	}
	return b.String()
}
