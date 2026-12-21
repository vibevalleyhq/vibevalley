package core

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func jsLen(s string) int {
	n := 0
	for _, r := range s {
		u := utf16.RuneLen(r)
		if u < 0 {
			u = 1
		}
		n += u
	}
	return n
}

// SliceUTF16 mimics JS String.prototype.slice(start, end) on UTF-16 code units.
func SliceUTF16(s string, start int, end *int) string {
	units := utf16.Encode([]rune(s))
	e := len(units)
	if end != nil && *end < e {
		e = *end
	}
	if e < 0 {
		e = 0
	}
	if start < 0 {
		start = 0
	}
	if start > e {
		start = e
	}
	return string(utf16.Decode(units[start:e]))
}

func Cut(s string, maxUnits int) string {
	if jsLen(s) > maxUnits {
		return SliceUTF16(s, 0, &maxUnits) + "…"
	}
	return s
}

func OneLine(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if !space {
				out.WriteByte(' ')
			}
			space = true
		} else {
			out.WriteRune(r)
			space = false
		}
	}
	return out.String()
}

func clipRules(s string, maxUnits int) string {
	flat := strings.TrimSpace(OneLine(s))
	if jsLen(flat) > maxUnits {
		m := max(maxUnits-1, 0)
		return SliceUTF16(flat, 0, &m) + "…"
	}
	return flat
}

func CompareText(a, b string) int {
	return strings.Compare(a, b)
}

var (
	ruleFenceRe = regexp.MustCompile("(?s)```.*?```")
	ruleCodeRe  = regexp.MustCompile("`([^`]*)`")
	ruleLinkRe  = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	ruleLeadRe  = regexp.MustCompile(`(?m)^\s{0,3}(#{1,6}|>|[-*+]|\d+[.)])\s+`)
	ruleSpaceRe = regexp.MustCompile(`\s+`)
)

// RulesPlainText strips Markdown into a single plain-text line (matching crates/core/src/rules/shared.rs).
func RulesPlainText(markdown string) string {
	s := ruleFenceRe.ReplaceAllString(markdown, " ")
	s = ruleCodeRe.ReplaceAllString(s, "$1")
	s = ruleLinkRe.ReplaceAllString(s, "$1")
	s = ruleLeadRe.ReplaceAllString(s, "")
	s = stripRuleEmphasis(s)
	s = strings.ReplaceAll(s, "|", " ")
	return strings.TrimSpace(ruleSpaceRe.ReplaceAllString(s, " "))
}

func stripRuleEmphasis(s string) string {
	marks := [5]string{"**", "__", "*", "_", "~~"}
	var out strings.Builder
	out.Grow(len(s))
	rest := s
outer:
	for len(rest) > 0 {
		for _, m := range marks {
			if strings.HasPrefix(rest, m) {
				after := rest[len(m):]
				lineEnd := strings.IndexByte(after, '\n')
				if lineEnd < 0 {
					lineEnd = len(after)
				}
				_, first := utf8.DecodeRuneInString(after)
				if first > 0 && first <= lineEnd {
					if closeIdx := strings.Index(after[first:lineEnd], m); closeIdx >= 0 {
						out.WriteString(after[:first+closeIdx])
						rest = after[first+closeIdx+len(m):]
						continue outer
					}
				}
			}
		}
		r, sz := utf8.DecodeRuneInString(rest)
		out.WriteRune(r)
		rest = rest[sz:]
	}
	return out.String()
}

const titleMax = 120

func ShortTitle(text string) string {
	line := ""
	for l := range strings.SplitSeq(text, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			line = t
			break
		}
	}
	chars := []rune(line)
	if len(chars) <= titleMax {
		return line
	}
	headChars := chars[:titleMax+1]
	head := string(headChars)
	for i, c := range headChars {
		if i >= 4 && strings.ContainsRune("。！？!?；;", c) {
			return strings.TrimSpace(string(headChars[:i]))
		}
	}
	pause := -1
	unit := 0
	for _, c := range head {
		if strings.ContainsRune("：:，,、", c) {
			pause = unit
		}
		u := utf16.RuneLen(c)
		if u < 0 {
			u = 1
		}
		unit += u
	}
	if pause >= 4 {
		return strings.TrimSpace(SliceUTF16(head, 0, &pause))
	}
	for i := titleMax - 1; i >= 0; i-- {
		if unicode.IsSpace(chars[i]) {
			if i >= titleMax/2 {
				return strings.TrimRightFunc(string(chars[:i]), unicode.IsSpace) + "…"
			}
			break
		}
	}
	return string(chars[:titleMax-1]) + "…"
}

func ClosedText(issue protocol.Issue) string {
	return ClosedTextParts(issue.Status, issue.Delivered, issue.Canceled)
}

func ClosedTextParts(status protocol.IssueStatus, delivered *protocol.Landing, canceled *protocol.IssueCanceled) string {
	if delivered != nil {
		return coreMsgs().SharedDoneWith(sharedDeliveredText(string(*delivered)))
	}
	if canceled != nil {
		return coreMsgs().SharedCanceledFor(sharedCanceledText(string(*canceled)))
	}
	return sharedStatusText(string(status))
}

func isBusy(s protocol.Session) bool {
	return s.Phase.IsWorking()
}

type needKind int

const (
	needNone needKind = iota
	needQuiet
	needRetrying
	needConflict
	needReview
	needFix
)

type sessionNeed struct {
	kind     needKind
	since    int64
	retry    protocol.Retry
	conflict protocol.Conflict
}

func needOf(h protocol.Session, conflict *protocol.Conflict) sessionNeed {
	switch h.Phase.Tag {
	case protocol.PhaseKindWorking:
		if h.Phase.Working != nil {
			if h.Phase.Working.QuietSince != nil {
				return sessionNeed{kind: needQuiet, since: *h.Phase.Working.QuietSince}
			}
			if h.Phase.Working.Retry != nil {
				return sessionNeed{kind: needRetrying, retry: *h.Phase.Working.Retry}
			}
		}
	case protocol.PhaseKindDone:
		if conflict != nil {
			return sessionNeed{kind: needConflict, conflict: *conflict}
		}
		return sessionNeed{kind: needReview}
	case protocol.PhaseKindFailed:
		return sessionNeed{kind: needFix}
	case protocol.PhaseKindResting:
		if conflict != nil {
			return sessionNeed{kind: needConflict, conflict: *conflict}
		}
	}
	return sessionNeed{kind: needNone}
}

func sessionIssuesMap(issues []protocol.Issue) map[string]*protocol.Issue {
	m := make(map[string]*protocol.Issue, len(issues))
	for i := range issues {
		iss := &issues[i]
		for _, a := range iss.Assignments {
			for _, exec := range a.Executions {
				if _, exists := m[exec.Session]; !exists {
					m[exec.Session] = iss
				}
			}
		}
	}
	return m
}

func ActorRoleOf(actor protocol.Actor) *protocol.AgentRole {
	if actor.Kind == protocol.ActorKindAgent && actor.Role != nil {
		r := *actor.Role
		return &r
	}
	return nil
}

const (
	keyDigits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	maxKeyLen = 256
)

func validOrderKey(k string) bool {
	if len(k) == 0 || len(k) > maxKeyLen || k[len(k)-1] == '0' {
		return false
	}
	for i := 0; i < len(k); i++ {
		if strings.IndexByte(keyDigits, k[i]) < 0 {
			return false
		}
	}
	return true
}

type OrderKeyError struct {
	Unordered bool
	A, B      string
}

func (e *OrderKeyError) Error() string {
	if e.Unordered {
		return coreMsgs().SharedOrderUnordered(e.A, e.B)
	}
	return coreMsgs().SharedOrderInvalid()
}

func KeyBetween(a, b string) (string, error) {
	if (a != "" && !validOrderKey(a)) || (b != "" && !validOrderKey(b)) {
		return "", &OrderKeyError{}
	}
	if a != "" && b != "" && a >= b {
		return "", &OrderKeyError{Unordered: true, A: a, B: b}
	}
	if b == "" {
		if a == "" {
			return "V", nil
		}
		return stepUpKey(a), nil
	}
	if a == "" {
		return beforeKey(b), nil
	}
	return midpointKey(a, b), nil
}

func keyDigitAt(i int) byte {
	if i >= 0 && i < len(keyDigits) {
		return keyDigits[i]
	}
	return '0'
}

func keyIndexOfHead(s string) int {
	if s == "" {
		return 0
	}
	idx := strings.IndexByte(keyDigits, s[0])
	if idx < 0 {
		return 0
	}
	return idx
}

func stepUpKey(a string) string {
	if a == "" {
		return "1"
	}
	i := keyIndexOfHead(a)
	if i < len(keyDigits)-1 {
		return string(keyDigitAt(i + 1))
	}
	return string(a[0]) + stepUpKey(a[1:])
}

func beforeKey(b string) string {
	i := keyIndexOfHead(b)
	if i > 1 {
		return string(keyDigitAt(i - 1))
	}
	if i == 1 {
		return "0z"
	}
	rest := ""
	if len(b) > 1 {
		rest = b[1:]
	}
	return "0" + beforeKey(rest)
}

func keyDigitOf(s string, i int) byte {
	if i < len(s) {
		return s[i]
	}
	return '0'
}

func midpointKey(a, b string) string {
	if b != "" {
		n := 0
		for n < len(b) && keyDigitOf(a, n) == b[n] {
			n++
		}
		if n > 0 {
			remA := ""
			if n < len(a) {
				remA = a[n:]
			}
			return b[:n] + midpointKey(remA, b[n:])
		}
	}
	lo := 0
	if a != "" {
		lo = keyIndexOfHead(a)
	}
	hi := len(keyDigits)
	if b != "" {
		hi = keyIndexOfHead(b)
	}
	if hi-lo > 1 {
		mid := (lo + hi + 1) / 2
		return string(keyDigitAt(mid))
	}
	if len(b) > 1 {
		return b[:1]
	}
	remA := ""
	if len(a) > 1 {
		remA = a[1:]
	}
	return string(keyDigitAt(lo)) + midpointKey(remA, "")
}
