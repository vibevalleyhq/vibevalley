package protocol

import (
	"encoding/json"
	"log/slog"
	"strings"
)

// Secret wraps a credential string: serializes transparently as a JSON string (matching Rust Secret),
// never exposes raw bytes in String, GoString, or slog.LogValue, and masks short secrets (<= 8 runes)
// as "[redacted]" while showing only the last 4 runes ("…xxxx") for longer tokens.
type Secret struct {
	raw string
}

func NewSecret(raw string) Secret {
	return Secret{raw: raw}
}

func (s Secret) Expose() string {
	return s.raw
}

func (s Secret) IsEmpty() bool {
	return strings.TrimSpace(s.raw) == ""
}

func (s Secret) Trimmed() (Secret, bool) {
	trimmed := strings.TrimSpace(s.raw)
	if trimmed == "" {
		return Secret{}, false
	}
	return Secret{raw: trimmed}, true
}

// Hint returns a safe redacted suffix hint: "none" when blank, "[redacted]" for <= 8 runes,
// otherwise "…<last 4 runes>".
func (s Secret) Hint() string {
	trimmed := strings.TrimSpace(s.raw)
	if trimmed == "" {
		return "none"
	}
	runes := []rune(trimmed)
	if len(runes) <= 8 {
		return "[redacted]"
	}
	return "…" + string(runes[len(runes)-4:])
}

func (s Secret) Status(source KeySource) KeyStatus {
	if s.IsEmpty() {
		return KeyStatus{}
	}
	hint := s.Hint()
	return KeyStatus{
		Source: &source,
		Hint:   &hint,
	}
}

func (s Secret) String() string {
	return s.Hint()
}

func (s Secret) GoString() string {
	if s.IsEmpty() {
		return "Secret(none)"
	}
	return "Secret(" + s.Hint() + ")"
}

func (s Secret) LogValue() slog.Value {
	return slog.StringValue(s.Hint())
}

func (s Secret) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.raw)
}

func (s *Secret) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	s.raw = raw
	return nil
}
