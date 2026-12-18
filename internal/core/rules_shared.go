package core

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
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

func spanText(ms int64) string {
	if ms < 60_000 {
		n := math.Round(float64(ms) / 1000.0)
		if n < 1.0 {
			n = 1.0
		}
		return coreMsgs().SharedSeconds(strconv.FormatInt(int64(n), 10))
	}
	return coreMsgs().SharedMinutes(strconv.FormatInt(int64(math.Round(float64(ms)/60_000.0)), 10))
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

const phaseSpanToken = "{span}"

func PhaseText(h protocol.Session, now int64, conflict *protocol.Conflict) string {
	said := phaseWords(h, conflict)
	need := needOf(h, conflict)
	if need.kind == needQuiet {
		return strings.ReplaceAll(said, phaseSpanToken, spanText(now-need.since))
	}
	return said
}

func phaseWords(h protocol.Session, conflict *protocol.Conflict) string {
	need := needOf(h, conflict)
	conflictWords := ""
	if need.kind == needConflict {
		conflictWords = coreMsgs().SharedPhaseConflict(need.conflict.Base, I18nList(need.conflict.Files))
	}
	switch h.Phase.Tag {
	case protocol.PhaseKindWorking:
		if h.Phase.Working == nil {
			return ""
		}
		p := h.Phase.Working
		action := sharedActionText(string(p.Doing.Action))
		what := ""
		if p.Doing.Label != "" {
			what = coreMsgs().SharedPhaseWorkingOn(action, p.Doing.Label)
		} else {
			what = coreMsgs().SharedPhaseWorking(action)
		}
		switch need.kind {
		case needQuiet:
			return coreMsgs().SharedPhaseQuiet(what, phaseSpanToken)
		case needRetrying:
			if need.retry.Of != nil && *need.retry.Of != 0 {
				return coreMsgs().SharedPhaseRetryingOf(what, strconv.FormatInt(int64(need.retry.Attempt), 10), strconv.FormatInt(int64(*need.retry.Of), 10))
			}
			return coreMsgs().SharedPhaseRetrying(what, strconv.FormatInt(int64(need.retry.Attempt), 10))
		default:
			return what
		}
	case protocol.PhaseKindDone:
		return coreMsgs().SharedPhaseDone(conflictWords)
	case protocol.PhaseKindFailed:
		return coreMsgs().SharedPhaseFailed()
	case protocol.PhaseKindResting:
		if h.LastRun == nil {
			return coreMsgs().SharedPhaseRested(conflictWords)
		}
		return coreMsgs().SharedPhaseResting(sharedOutcomeText(string(h.LastRun.Outcome)), conflictWords)
	default:
		return ""
	}
}

func FarmOf(h protocol.Session) string {
	if r, ok := h.RepoName(); ok {
		return r
	}
	return ""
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

func ExtractIssueNumberFromText(text string) (int64, bool) {
	for i := 0; i < len(text); i++ {
		if text[i] != '#' {
			continue
		}
		validPrev := true
		if i > 0 {
			prev, _ := utf8.DecodeLastRuneInString(text[:i])
			if (prev >= 'a' && prev <= 'z') || (prev >= 'A' && prev <= 'Z') || (prev >= '0' && prev <= '9') || prev == '_' || prev == '#' || prev == '&' {
				validPrev = false
			}
		}
		if !validPrev {
			continue
		}
		start := i + 1
		end := start
		for end < len(text) && text[end] >= '0' && text[end] <= '9' {
			end++
		}
		if end > start {
			validNext := true
			if end < len(text) {
				next, _ := utf8.DecodeRuneInString(text[end:])
				if (next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z') || (next >= '0' && next <= '9') || next == '_' {
					validNext = false
				}
			}
			if validNext {
				if num, err := strconv.ParseInt(text[start:end], 10, 64); err == nil && num > 0 {
					return num, true
				}
			}
		}
	}
	return 0, false
}

func ExtractIssueNumberFromBranch(raw string) (int64, bool) {
	if n, ok := ExtractIssueNumberFromText(raw); ok {
		return n, true
	}
	lower := strings.ToLower(raw)
	prefixes := []string{"issue-", "issue_", "issues-", "issues_", "gh-", "vv-"}
	for seg := range strings.SplitSeq(lower, "/") {
		if seg == "" {
			continue
		}
		for _, pfx := range prefixes {
			if strings.HasPrefix(seg, pfx) {
				if n, ok := leadingPositiveNumber(seg[len(pfx):]); ok {
					return n, true
				}
			}
		}
		if len(seg) > 1 && seg[0] == 'i' && seg[1] >= '0' && seg[1] <= '9' {
			if n, ok := leadingPositiveNumber(seg[1:]); ok {
				return n, true
			}
		}
		if n, ok := leadingPositiveNumber(seg); ok {
			return n, true
		}
	}
	return 0, false
}

func leadingPositiveNumber(s string) (int64, bool) {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, false
	}
	if end < len(s) {
		switch s[end] {
		case '-', '_', '.', '/':
		default:
			return 0, false
		}
	}
	n, err := strconv.ParseInt(s[:end], 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func inferredUserSessionIssue(h protocol.Session, issuesByNumber map[int64]*protocol.Issue) *protocol.Issue {
	if h.Controller != protocol.SessionControllerUser || len(issuesByNumber) == 0 {
		return nil
	}
	if n, ok := ExtractIssueNumberFromText(h.Brief); ok {
		return issuesByNumber[n]
	}
	if n, ok := ExtractIssueNumberFromText(h.Name); ok {
		return issuesByNumber[n]
	}
	if h.Cwd != nil {
		if n, ok := ExtractIssueNumberFromBranch(*h.Cwd); ok {
			return issuesByNumber[n]
		}
	}
	return nil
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

type LinkInvariantErrorKind int

const (
	LinkErrEmptyId LinkInvariantErrorKind = iota
	LinkErrSelfLink
	LinkErrInvalidDirection
	LinkErrAgentRequiresReason
	LinkErrAgentCannotBindSystemSlot
	LinkErrHardBlockerForbidden
)

type LinkInvariantError struct {
	Kind     LinkInvariantErrorKind
	Side     string
	Entity   protocol.EntityKind
	Id       string
	Source   protocol.EntityKind
	Relation protocol.RelationKind
	Target   protocol.EntityKind
	RawKind  string
}

func (e *LinkInvariantError) Error() string {
	switch e.Kind {
	case LinkErrEmptyId:
		return fmt.Sprintf("%s %s id must not be empty", e.Side, e.Entity)
	case LinkErrSelfLink:
		return fmt.Sprintf("entity cannot link to itself (%s:%s)", e.Entity, e.Id)
	case LinkErrInvalidDirection:
		return fmt.Sprintf("invalid relation direction %s --[%s]--> %s", e.Source, e.Relation, e.Target)
	case LinkErrAgentRequiresReason:
		return fmt.Sprintf("agent-discovered %s link requires a non-empty reason", e.Relation)
	case LinkErrAgentCannotBindSystemSlot:
		return fmt.Sprintf("agent discovery cannot bind internal slot relation %s", e.Relation)
	case LinkErrHardBlockerForbidden:
		return fmt.Sprintf("agent discovery cannot infer hard blocker relation `%s`", e.RawKind)
	default:
		return "link invariant error"
	}
}

type CanonicalLink struct {
	Source    protocol.EntityRef
	Kind      protocol.RelationKind
	Target    protocol.EntityRef
	Origin    protocol.LinkOrigin
	Reason    *string
	CreatedBy string
	CreatedAt int64
}

func NormalizeEntityPair(a, b protocol.EntityRef) (protocol.EntityRef, protocol.EntityRef) {
	ka, ia := string(a.Kind), a.ID
	kb, ib := string(b.Kind), b.ID
	if ka < kb || (ka == kb && ia <= ib) {
		return a, b
	}
	return b, a
}

func RejectHardBlockerRelationName(rawKind string) error {
	norm := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(rawKind)), "-", "_")
	switch norm {
	case "blocked_by", "blockedby", "blocks", "blocker", "parent", "child":
		return &LinkInvariantError{Kind: LinkErrHardBlockerForbidden, RawKind: strings.TrimSpace(rawKind)}
	}
	return nil
}

func cleanEntityRef(r protocol.EntityRef, side string) (protocol.EntityRef, error) {
	trimmed := strings.TrimSpace(r.ID)
	if trimmed == "" {
		return protocol.EntityRef{}, &LinkInvariantError{Kind: LinkErrEmptyId, Side: side, Entity: r.Kind}
	}
	return protocol.EntityRef{Kind: r.Kind, ID: trimmed}, nil
}

func validateLinkDirection(source protocol.EntityKind, kind protocol.RelationKind, target protocol.EntityKind) error {
	ok := false
	switch kind {
	case protocol.RelationKindPrimaryThread:
		ok = source == protocol.EntityKindIssue && target == protocol.EntityKindChannel
	case protocol.RelationKindDiscusses:
		ok = source == protocol.EntityKindChannel && target == protocol.EntityKindIssue
	case protocol.RelationKindMentions:
		ok = source == protocol.EntityKindMessage
	case protocol.RelationKindPrimaryProject, protocol.RelationKindInProject:
		ok = (source == protocol.EntityKindIssue || source == protocol.EntityKindChannel || source == protocol.EntityKindNote) && target == protocol.EntityKindProject
	case protocol.RelationKindDuplicate:
		ok = source == protocol.EntityKindIssue && target == protocol.EntityKindIssue
	case protocol.RelationKindRelated:
		ok = true
	case protocol.RelationKindLink, protocol.RelationKindEmbed:
		ok = source == protocol.EntityKindNote || source == protocol.EntityKindIssue || source == protocol.EntityKindChannel || source == protocol.EntityKindMessage
	}
	if !ok {
		return &LinkInvariantError{Kind: LinkErrInvalidDirection, Source: source, Relation: kind, Target: target}
	}
	return nil
}

func NewCanonicalLink(source protocol.EntityRef, kind protocol.RelationKind, target protocol.EntityRef, origin protocol.LinkOrigin, reason *string, createdBy string, createdAt int64) (CanonicalLink, error) {
	src, err := cleanEntityRef(source, "source")
	if err != nil {
		return CanonicalLink{}, err
	}
	dst, err := cleanEntityRef(target, "target")
	if err != nil {
		return CanonicalLink{}, err
	}
	if src.Kind == dst.Kind && src.ID == dst.ID {
		return CanonicalLink{}, &LinkInvariantError{Kind: LinkErrSelfLink, Entity: src.Kind, Id: src.ID}
	}
	if err := validateLinkDirection(src.Kind, kind, dst.Kind); err != nil {
		return CanonicalLink{}, err
	}
	if kind.IsSymmetric() {
		src, dst = NormalizeEntityPair(src, dst)
	}
	var cleanedReason *string
	if reason != nil {
		if t := strings.TrimSpace(*reason); t != "" {
			cleanedReason = &t
		}
	}
	if origin == protocol.LinkOriginAgent {
		if kind.IsSystemSlot() {
			return CanonicalLink{}, &LinkInvariantError{Kind: LinkErrAgentCannotBindSystemSlot, Relation: kind}
		}
		if cleanedReason == nil {
			return CanonicalLink{}, &LinkInvariantError{Kind: LinkErrAgentRequiresReason, Relation: kind}
		}
	}
	return CanonicalLink{
		Source:    src,
		Kind:      kind,
		Target:    dst,
		Origin:    origin,
		Reason:    cleanedReason,
		CreatedBy: createdBy,
		CreatedAt: createdAt,
	}, nil
}

var compareFenceOpenRe = regexp.MustCompile("^[ \t]{0,3}(`{3,}|~{3,})([^\n]*)$")

func isCompareClosingFence(line string, markerChar byte, minLen int) bool {
	i := 0
	for leading := 0; i < len(line) && leading < 3 && (line[i] == ' ' || line[i] == '\t'); leading++ {
		i++
	}
	trimmed := strings.TrimRight(line[i:], " \t")
	if len(trimmed) < minLen {
		return false
	}
	for j := 0; j < len(trimmed); j++ {
		if trimmed[j] != markerChar {
			return false
		}
	}
	return true
}

func isSpacesOrTabs(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != ' ' && s[i] != '\t' {
			return false
		}
	}
	return true
}

func stripOuterBlankLines(text string) string {
	s := text
	for {
		nl := strings.IndexByte(s, '\n')
		if nl < 0 || !isSpacesOrTabs(s[:nl]) {
			break
		}
		s = s[nl+1:]
	}
	for {
		nl := strings.LastIndexByte(s, '\n')
		if nl < 0 || !isSpacesOrTabs(s[nl+1:]) {
			break
		}
		s = s[:nl]
	}
	return s
}

func appendCompareMarkdown(out *[]CompareMarkdownSegment, text string) {
	normalized := stripOuterBlankLines(text)
	if strings.TrimSpace(normalized) == "" {
		return
	}
	if n := len(*out); n > 0 && (*out)[n-1].Kind == CompareMarkdownSegmentKindMarkdown {
		(*out)[n-1].Text += "\n" + normalized
	} else {
		*out = append(*out, CompareMarkdownSegment{
			Kind: CompareMarkdownSegmentKindMarkdown,
			Text: normalized,
		})
	}
}

// ParseCompareMarkdown splits Markdown text around valid fenced ```compare blocks.
// Unclosed blocks (e.g. while streaming) and malformed JSON blocks remain plain Markdown code fences.
func ParseCompareMarkdown(text string) []CompareMarkdownSegment {
	if text == "" {
		return []CompareMarkdownSegment{}
	}
	if !strings.Contains(text, "compare") {
		return []CompareMarkdownSegment{{
			Kind: CompareMarkdownSegmentKindMarkdown,
			Text: text,
		}}
	}

	rawLines := strings.Split(text, "\n")
	lines := make([]string, len(rawLines))
	for i, l := range rawLines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}

	var segments []CompareMarkdownSegment
	var mdLines []string

	var fenceChar byte
	fenceLen := 0
	fenceIsCompare := false
	var compareRawLines []string
	var compareBodyLines []string

	flushMarkdown := func() {
		if len(mdLines) == 0 {
			return
		}
		appendCompareMarkdown(&segments, strings.Join(mdLines, "\n"))
		mdLines = mdLines[:0]
	}

	for _, line := range lines {
		if fenceChar != 0 {
			if isCompareClosingFence(line, fenceChar, fenceLen) {
				if fenceIsCompare {
					body := strings.Join(compareBodyLines, "\n")
					if spec, ok := protocol.ParseCompareSpec(body); ok {
						flushMarkdown()
						s := spec
						segments = append(segments, CompareMarkdownSegment{
							Kind: CompareMarkdownSegmentKindCompare,
							Raw:  body,
							Spec: &s,
						})
					} else {
						mdLines = append(mdLines, compareRawLines...)
						mdLines = append(mdLines, line)
					}
					compareRawLines = compareRawLines[:0]
					compareBodyLines = compareBodyLines[:0]
				} else {
					mdLines = append(mdLines, line)
				}
				fenceChar = 0
				fenceLen = 0
				fenceIsCompare = false
				continue
			}

			if fenceIsCompare {
				compareRawLines = append(compareRawLines, line)
				compareBodyLines = append(compareBodyLines, line)
			} else {
				mdLines = append(mdLines, line)
			}
			continue
		}

		if cap := compareFenceOpenRe.FindStringSubmatch(line); cap != nil {
			marker := cap[1]
			info := strings.TrimSpace(cap[2])
			fenceChar = marker[0]
			fenceLen = len(marker)
			if info == "compare" {
				fenceIsCompare = true
				compareRawLines = append(compareRawLines[:0], line)
				compareBodyLines = compareBodyLines[:0]
				continue
			}
			fenceIsCompare = false
			mdLines = append(mdLines, line)
			continue
		}

		mdLines = append(mdLines, line)
	}

	if fenceIsCompare && len(compareRawLines) > 0 {
		mdLines = append(mdLines, compareRawLines...)
	}
	flushMarkdown()
	if segments == nil {
		return []CompareMarkdownSegment{}
	}
	return segments
}

func cleanCompareImage(image *protocol.CompareImage) *protocol.CompareImage {
	if image == nil {
		return nil
	}
	var label *string
	if image.Label != nil {
		if trimmed := strings.TrimSpace(*image.Label); trimmed != "" {
			label = &trimmed
		}
	}
	return &protocol.CompareImage{
		Attachment: image.Attachment,
		Url:        image.Url,
		Label:      label,
	}
}

type formattedCompareSpec struct {
	Title       *string                      `json:"title,omitempty"`
	Before      *protocol.CompareImage       `json:"before,omitempty"`
	After       *protocol.CompareImage       `json:"after,omitempty"`
	Image       *protocol.CompareImage       `json:"image,omitempty"`
	Annotations []protocol.CompareAnnotation `json:"annotations,omitempty"`
}

// FormatCompareBlock serializes a validated CompareSpec into a fenced ```compare Markdown block.
func FormatCompareBlock(spec protocol.CompareSpec) string {
	var title *string
	if spec.Title != nil {
		if trimmed := strings.TrimSpace(*spec.Title); trimmed != "" {
			title = &trimmed
		}
	}
	var annotations []protocol.CompareAnnotation
	if spec.Annotations != nil && len(*spec.Annotations) > 0 {
		annotations = *spec.Annotations
	}
	normalized := formattedCompareSpec{
		Title:       title,
		Before:      cleanCompareImage(spec.Before),
		After:       cleanCompareImage(spec.After),
		Image:       cleanCompareImage(spec.Image),
		Annotations: annotations,
	}
	body, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return "```compare\n{}\n```"
	}
	return "```compare\n" + string(body) + "\n```"
}

// IsDualCompare reports whether spec has both Before and After images for dual comparison.
func IsDualCompare(spec protocol.CompareSpec) bool {
	return spec.Before != nil && spec.After != nil
}

// CardPreview returns the first previewable image for a board card: prefers a valid
// ```compare block image, then the first image/* attachment.
func CardPreview(description string, attachments []protocol.Attachment) *protocol.BoardCardPreview {
	if strings.Contains(description, "compare") {
		for _, seg := range ParseCompareMarkdown(description) {
			if seg.Kind != CompareMarkdownSegmentKindCompare || seg.Spec == nil {
				continue
			}
			picked := seg.Spec.After
			if picked == nil {
				picked = seg.Spec.Before
			}
			if picked == nil {
				picked = seg.Spec.Image
			}
			if picked == nil {
				continue
			}
			if picked.Attachment != nil && *picked.Attachment != "" {
				id := *picked.Attachment
				return &protocol.BoardCardPreview{
					AttachmentId: &id,
					IsCompare:    true,
				}
			}
			if picked.Url != nil && *picked.Url != "" {
				u := *picked.Url
				return &protocol.BoardCardPreview{
					Url:       &u,
					IsCompare: true,
				}
			}
		}
	}
	for _, att := range attachments {
		if strings.HasPrefix(att.Type, "image/") {
			id := att.Id
			return &protocol.BoardCardPreview{
				AttachmentId: &id,
				IsCompare:    false,
			}
		}
	}
	return nil
}

// CardPreviewOf returns the first previewable image for issue.
func CardPreviewOf(issue protocol.Issue) *protocol.BoardCardPreview {
	return CardPreview(issue.Description, issue.Attachments)
}
