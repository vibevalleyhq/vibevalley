package core

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
)

// Redacted is the canonical placeholder emitted for redacted credentials.
const Redacted = "[REDACTED]"

// Secret wraps a sensitive credential string so fmt, slog, and json.Marshal
// never leak plaintext unless Expose() is called explicitly.
type Secret[T ~string] struct {
	val T
}

// NewSecret wraps raw in a redacted Secret[T].
func NewSecret[T ~string](raw T) Secret[T] {
	return Secret[T]{val: raw}
}

// Expose returns the underlying raw credential value.
func (s Secret[T]) Expose() T {
	return s.val
}

// IsEmpty reports whether the secret is empty or whitespace-only.
func (s Secret[T]) IsEmpty() bool {
	return strings.TrimSpace(string(s.val)) == ""
}

// Trimmed returns a trimmed Secret[T] and true if non-empty.
func (s Secret[T]) Trimmed() (Secret[T], bool) {
	trimmed := strings.TrimSpace(string(s.val))
	if trimmed == "" {
		return Secret[T]{}, false
	}
	return Secret[T]{val: T(trimmed)}, true
}

// Hint returns a safe redacted suffix hint: "none" when blank, "[REDACTED]" for short secrets (<= 8 runes),
// otherwise "…<last 4 runes>".
func (s Secret[T]) Hint() string {
	trimmed := strings.TrimSpace(string(s.val))
	if trimmed == "" {
		return "none"
	}
	runes := []rune(trimmed)
	if len(runes) <= 8 {
		return Redacted
	}
	return "…" + string(runes[len(runes)-4:])
}

// Equal performs constant-time equality comparison against other.
func (s Secret[T]) Equal(other Secret[T]) bool {
	return ConstantTimeEqual([]byte(string(s.val)), []byte(string(other.val)))
}

// String implements fmt.Stringer, always returning "[REDACTED]".
func (s Secret[T]) String() string {
	return Redacted
}

// GoString implements fmt.GoStringer, always returning "Secret([REDACTED])".
func (s Secret[T]) GoString() string {
	return "Secret(" + Redacted + ")"
}

// LogValue implements slog.LogValuer, always returning "[REDACTED]".
func (s Secret[T]) LogValue() slog.Value {
	return slog.StringValue(Redacted)
}

// MarshalJSON implements json.Marshaler, always emitting "[REDACTED]" so accidental
// serialization of structs containing secrets never leaks credentials.
func (s Secret[T]) MarshalJSON() ([]byte, error) {
	return json.Marshal(Redacted)
}

// UnmarshalJSON decodes a JSON string into the Secret[T].
func (s *Secret[T]) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	s.val = T(raw)
	return nil
}

// SHA256Hex returns the lowercase hex SHA-256 digest of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ConstantTimeEqual compares two byte slices in constant time.
func ConstantTimeEqual(a, b []byte) bool {
	return subtle.ConstantTimeCompare(a, b) == 1
}

var (
	bearerRe     = regexp.MustCompile(`(?i)\bBearer\s+(?:\[REDACTED\]|[A-Za-z0-9\-._~+/=]{4,})`)
	prefixRe     = regexp.MustCompile(`\b(?:sk-[A-Za-z0-9_\-]{4,}|ghp_[A-Za-z0-9_\-]{4,}|gho_[A-Za-z0-9_\-]{4,}|github_pat_[A-Za-z0-9_\-]{4,}|xoxb-[A-Za-z0-9_\-]{4,}|AIza[A-Za-z0-9_\-]{4,}|vv_(?:local|dev|remote)_[A-Za-z0-9_\-]{6,})`)
	quotedKVRe   = regexp.MustCompile(`(?i)(["']?(?:apiKey|api_key|accessToken|access_token|refreshToken|refresh_token|privateKey|private_key|secret|password|authorization|cookie)["']?\s*[:=]\s*["'])([^"'\r\n]+)(["'])`)
	unquotedKVRe = regexp.MustCompile(`(?i)\b(api_?key|access_?token|refresh_?token|private_?key|secret|password|authorization|cookie)\s*=\s*([^\s,&;}\]]+)`)
)

// IsSensitiveKey reports whether a field or JSON key name denotes a credential/secret.
// Intentionally excludes LLM token-count keys ("tokens", "inputTokens", etc.).
func IsSensitiveKey(key string) bool {
	lower := strings.ToLower(key)
	var b strings.Builder
	b.Grow(len(lower))
	for i := 0; i < len(lower); i++ {
		ch := lower[i]
		if ch != '_' && ch != '-' {
			b.WriteByte(ch)
		}
	}
	compact := b.String()
	if compact == "tokens" || strings.HasSuffix(compact, "tokens") {
		return false
	}
	switch compact {
	case "apikey", "token", "secret", "password", "passwd", "authorization", "cookie",
		"setcookie", "accesstoken", "refreshtoken", "idtoken", "authtoken",
		"bearertoken", "sessiontoken", "privatekey", "secretkey", "clientsecret",
		"deepseekapikey", "githubtoken":
		return true
	}
	return strings.HasSuffix(compact, "apikey") ||
		strings.HasSuffix(compact, "secret") ||
		strings.HasSuffix(compact, "password") ||
		strings.HasSuffix(compact, "privatekey") ||
		strings.HasSuffix(compact, "accesstoken") ||
		strings.HasSuffix(compact, "refreshtoken") ||
		strings.HasSuffix(compact, "authtoken") ||
		strings.HasSuffix(compact, "bearertoken") ||
		strings.HasSuffix(compact, "cookie") ||
		strings.HasSuffix(lower, "_token") ||
		strings.HasSuffix(lower, "-token")
}

// Redactor scrubs live secrets, sensitive key-value pairs, Bearer tokens, and common API token prefixes.
type Redactor struct {
	secrets []string
}

var globalRedactor atomic.Pointer[Redactor]

func init() {
	globalRedactor.Store(&Redactor{})
}

// GlobalRedactor returns the process-wide shared Redactor.
func GlobalRedactor() *Redactor {
	if r := globalRedactor.Load(); r != nil {
		return r
	}
	return &Redactor{}
}

// SetGlobalRedactor replaces the process-wide shared Redactor.
func SetGlobalRedactor(r *Redactor) {
	if r == nil {
		r = &Redactor{}
	}
	globalRedactor.Store(r)
}

// SetGlobalSecrets updates the process-wide shared Redactor with live secret needles (>= 6 runes).
func SetGlobalSecrets(secrets []string) {
	SetGlobalRedactor(NewRedactor(secrets))
}

// NewRedactor builds a Redactor ignoring blank or short (< 6 rune) secrets so normal text is not corrupted.
func NewRedactor(raw []string) *Redactor {
	return buildRedactor(raw, 6)
}

// NewExplicitRedactor builds a Redactor keeping any non-empty trimmed secret needle (longest-first).
func NewExplicitRedactor(raw []string) *Redactor {
	return buildRedactor(raw, 1)
}

func buildRedactor(raw []string, minRunes int) *Redactor {
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if len([]rune(trimmed)) < minRunes {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	slices.SortFunc(out, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	return &Redactor{secrets: out}
}

// RedactString scrubs secrets and token patterns from input, returning the cleaned string and redaction count.
func (r *Redactor) RedactString(input string) (string, int) {
	if input == "" {
		return input, 0
	}
	text := input
	count := 0

	if r != nil {
		for _, secret := range r.secrets {
			if hits := strings.Count(text, secret); hits > 0 {
				text = strings.ReplaceAll(text, secret, Redacted)
				count += hits
			}
		}
	}

	if len(text) >= 11 && containsASCIICI(text, "bearer") {
		text = bearerRe.ReplaceAllStringFunc(text, func(m string) string {
			if strings.HasSuffix(m, Redacted) {
				return m
			}
			count++
			return Redacted
		})
	}

	if len(text) >= 7 {
		text = prefixRe.ReplaceAllStringFunc(text, func(_ string) string {
			count++
			return Redacted
		})
	}

	if len(text) >= 10 && strings.ContainsAny(text, ":=") && strings.ContainsAny(text, `"'`) {
		text = quotedKVRe.ReplaceAllStringFunc(text, func(m string) string {
			sub := quotedKVRe.FindStringSubmatch(m)
			if len(sub) != 4 || sub[2] == Redacted {
				return m
			}
			count++
			return sub[1] + Redacted + sub[3]
		})
	}

	if len(text) >= 8 && strings.ContainsRune(text, '=') {
		text = unquotedKVRe.ReplaceAllStringFunc(text, func(m string) string {
			sub := unquotedKVRe.FindStringSubmatch(m)
			if len(sub) != 3 {
				return m
			}
			val := sub[2]
			if val == Redacted || strings.HasPrefix(val, `"`) || strings.HasPrefix(val, `'`) {
				return m
			}
			count++
			return sub[1] + "=" + Redacted
		})
	}

	return text, count
}

// RedactBytes scrubs secrets from raw UTF-8 bytes.
func (r *Redactor) RedactBytes(in []byte) ([]byte, int) {
	cleaned, count := r.RedactString(string(in))
	if count == 0 {
		return in, 0
	}
	return []byte(cleaned), count
}

// RedactJSON parses raw JSON and scrubs sensitive keys and secret string values,
// falling back to plain string redaction on invalid JSON.
func (r *Redactor) RedactJSON(raw []byte) ([]byte, int) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err != nil {
		return r.RedactBytes(raw)
	}
	count := 0
	cleaned := r.redactAny(parsed, &count)
	out, err := json.Marshal(cleaned)
	if err != nil {
		return r.RedactBytes(raw)
	}
	return out, count
}

func (r *Redactor) redactSensitiveAny(v any, count *int) any {
	switch val := v.(type) {
	case nil:
		return nil
	case string:
		if val == "" || val == Redacted {
			return val
		}
		*count++
		return Redacted
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = r.redactSensitiveAny(item, count)
		}
		return out
	case map[string]any: //ward:allow map-any
		out := make(map[string]any, len(val)) //ward:allow map-any
		for k, item := range val {
			out[k] = r.redactSensitiveAny(item, count)
		}
		return out
	default:
		*count++
		return Redacted
	}
}

func (r *Redactor) redactAny(v any, count *int) any {
	switch val := v.(type) {
	case string:
		cleaned, n := r.RedactString(val)
		*count += n
		return cleaned
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = r.redactAny(item, count)
		}
		return out
	case map[string]any: //ward:allow map-any
		out := make(map[string]any, len(val)) //ward:allow map-any
		for k, item := range val {
			if IsSensitiveKey(k) {
				out[k] = r.redactSensitiveAny(item, count)
			} else {
				out[k] = r.redactAny(item, count)
			}
		}
		return out
	default:
		return v
	}
}

// ContainsLeak scans raw bytes for any unredacted live secret or credential token prefix.
// Returns a diagnostic reason and true if a leak is detected.
func (r *Redactor) ContainsLeak(data []byte) (string, bool) {
	text := string(data)
	if r != nil {
		for _, secret := range r.secrets {
			if strings.Contains(text, secret) {
				return "live secret found in bytes", true
			}
		}
	}
	for _, m := range bearerRe.FindAllString(text, -1) {
		if !strings.HasSuffix(m, Redacted) {
			return "unredacted Bearer token found in bytes", true
		}
	}
	if prefixRe.MatchString(text) {
		return "unredacted credential prefix found in bytes", true
	}
	return "", false
}

func containsASCIICI(haystack, needleLower string) bool {
	if len(needleLower) == 0 {
		return true
	}
	if len(haystack) < len(needleLower) {
		return false
	}
	for i := 0; i <= len(haystack)-len(needleLower); i++ {
		match := true
		for j := 0; j < len(needleLower); j++ {
			c := haystack[i+j]
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			if c != needleLower[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
