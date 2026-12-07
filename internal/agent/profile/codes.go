package profile

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
)

// WorkerRoleAvatars is the deterministic Papertrails avatar pool matching crates/agent.
var WorkerRoleAvatars = [...]string{
	"avatar-fullstack",
	"avatar-architect",
	"avatar-frontend",
	"avatar-backend",
	"avatar-reviewer",
	"avatar-tester",
	"avatar-designer",
	"avatar-product",
	"avatar-scout",
	"avatar-docs",
	"avatar-pages",
	"avatar-slides",
	"avatar-collector",
}

// IsValidRoleAvatar reports whether avatar is the orchestrator or a known worker avatar.
func IsValidRoleAvatar(avatar string) bool {
	if avatar == "avatar-orchestrator" {
		return true
	}
	for _, a := range WorkerRoleAvatars {
		if a == avatar {
			return true
		}
	}
	return false
}

// CastHash hashes each rune's leading UTF-16 code unit (matching Rust cast_hash).
func CastHash(s string) uint32 {
	var h uint32
	for _, r := range s {
		r1, _ := utf16.EncodeRune(r)
		var unit uint16
		if r >= 0x10000 {
			unit = uint16(r1)
		} else {
			unit = uint16(r)
		}
		h = h*31 + uint32(unit)
	}
	return h
}

// FNV1aHashUTF16 computes FNV-1a over each rune's leading UTF-16 unit.
func FNV1aHashUTF16(text string) uint32 {
	hash := uint32(2166136261)
	for _, r := range text {
		r1, _ := utf16.EncodeRune(r)
		var unit uint16
		if r >= 0x10000 {
			unit = uint16(r1)
		} else {
			unit = uint16(r)
		}
		hash ^= uint32(unit)
		hash *= 16777619
	}
	return hash
}

// AssignWorkerAvatar deterministically picks an unused worker avatar via FNV-1a linear probing.
func AssignWorkerAvatar(id, name string, usedAvatars []string) string {
	used := make(map[string]struct{}, len(usedAvatars))
	for _, a := range usedAvatars {
		if a != "" {
			used[a] = struct{}{}
		}
	}
	seed := strings.TrimSpace(id)
	if seed == "" {
		seed = strings.TrimSpace(name)
	}
	if seed == "" {
		seed = "worker"
	}
	poolSize := len(WorkerRoleAvatars)
	start := int(FNV1aHashUTF16(seed)) % poolSize
	for step := 0; step < poolSize; step++ {
		cand := WorkerRoleAvatars[(start+step)%poolSize]
		if _, taken := used[cand]; !taken {
			return cand
		}
	}
	return WorkerRoleAvatars[start]
}

// NormalizeCodeForRole normalizes teammate codes like "w-1" -> "W-01" or "o-2" -> "O-02".
func NormalizeCodeForRole(raw string, isOrchestrator bool) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	prefix, rest, ok := strings.Cut(trimmed, "-")
	if !ok || rest == "" {
		return "", false
	}
	expected := "W"
	if isOrchestrator {
		expected = "O"
	}
	if !strings.EqualFold(prefix, expected) {
		return "", false
	}
	for i := 0; i < len(rest); i++ {
		if rest[i] < '0' || rest[i] > '9' {
			return "", false
		}
	}
	n, err := strconv.ParseUint(rest, 10, 32)
	if err != nil || n < 1 {
		return "", false
	}
	return fmt.Sprintf("%s-%02d", expected, n), true
}

// NextFreeCode returns the lowest unused W-NN or O-NN teammate code.
func NextFreeCode(isOrchestrator bool, existingCodes []string) string {
	prefix := "W"
	if isOrchestrator {
		prefix = "O"
	}
	used := make(map[string]struct{}, len(existingCodes))
	for _, c := range existingCodes {
		used[strings.ToUpper(strings.TrimSpace(c))] = struct{}{}
	}
	for n := 1; ; n++ {
		cand := fmt.Sprintf("%s-%02d", prefix, n)
		if _, taken := used[cand]; !taken {
			return cand
		}
	}
}

// DefaultRuntimeProfileID returns the deterministic default profile id for a coding runtime.
func DefaultRuntimeProfileID(runtime string) string {
	bare := strings.TrimPrefix(runtime, "acp:")
	return "runtime-" + bare
}

// SlugASCII converts raw to lowercase ASCII hyphenated slug.
func SlugASCII(raw string) string {
	var b strings.Builder
	for _, ch := range raw {
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') {
			if ch >= 'A' && ch <= 'Z' {
				ch += 'a' - 'A'
			}
			b.WriteRune(ch)
		} else if b.Len() > 0 && b.String()[b.Len()-1] != '-' {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// DeriveExternalID derives an idempotent external agent profile ID.
func DeriveExternalID(runtime, name string) string {
	r := SlugASCII(runtime)
	n := SlugASCII(name)
	switch {
	case r == "" && n == "":
		return fmt.Sprintf("ext-%08x", FNV1aHashUTF16(strings.TrimSpace(name)))
	case n == "":
		return fmt.Sprintf("%s-%08x", r, FNV1aHashUTF16(strings.TrimSpace(name)))
	case r == "" || r == "external":
		return n
	case n == r || strings.HasPrefix(n, r+"-"):
		return n
	default:
		return r + "-" + n
	}
}

// GoodTemplateID validates a template ID: lowercase ASCII/digit start, <=32 chars, only [a-z0-9-].
func GoodTemplateID(id string) bool {
	if len(id) == 0 || len(id) > 32 {
		return false
	}
	c0 := id[0]
	if !((c0 >= 'a' && c0 <= 'z') || (c0 >= '0' && c0 <= '9')) {
		return false
	}
	for i := 1; i < len(id); i++ {
		c := id[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-') {
			return false
		}
	}
	return true
}

// ValidSkillID validates a user skill folder ID (safe single path segment).
func ValidSkillID(id string) bool {
	if id == "" || id == "." || id == ".." {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// FormatSkillMarkdown renders a skill into YAML front-matter + Markdown body.
func FormatSkillMarkdown(name, description, body string) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("name: ")
	b.WriteString(yamlScalar(name))
	b.WriteByte('\n')
	if strings.TrimSpace(description) != "" {
		b.WriteString("description: ")
		b.WriteString(yamlScalar(description))
		b.WriteByte('\n')
	}
	b.WriteString("---\n\n")
	if trimmed := strings.TrimSpace(body); trimmed != "" {
		b.WriteString(trimmed)
		b.WriteByte('\n')
	}
	return b.String()
}

func yamlScalar(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.Contains(trimmed, "\n") {
		lines := strings.Split(trimmed, "\n")
		for i, l := range lines {
			lines[i] = "  " + l
		}
		return "|\n" + strings.Join(lines, "\n")
	}
	if trimmed == "" {
		return `""`
	}
	first := trimmed[0]
	needsQuotes := strings.ContainsAny(trimmed, ":#") ||
		first == '>' || first == '|' || first == '-' || first == '[' || first == '{' ||
		first == '"' || first == '\'' || first == '*' || first == '&' || first == '!'
	if !needsQuotes {
		return trimmed
	}
	if !strings.Contains(trimmed, `"`) {
		return `"` + trimmed + `"`
	}
	if !strings.Contains(trimmed, "'") {
		return "'" + trimmed + "'"
	}
	return `"` + strings.ReplaceAll(trimmed, `"`, "") + `"`
}
