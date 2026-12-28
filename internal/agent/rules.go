package agent

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"sync"
)

//go:embed data/stopwords.json
var stopwordsJSON []byte

const (
	dayMs             = 86_400_000.0
	memoryKeep        = 100
	recallCount       = 8
	recallIssues      = 3
	recallChars       = 1600
	recallElsewhere   = 3
	recallMatchMost   = 5.0
	recallMatchWeight = 0.3
	recallSharedWt    = 0.5
	searchLimit       = 10
	fromUser          = "用户交代："
	localSource       = "local"
	redactedToken     = "[redacted]"
)

// MemoryKind classifies an agent memory row.
type memoryKind string

const (
	memoryKindNote    memoryKind = "note"
	memoryKindIssue   memoryKind = "issue"
	memoryKindProfile memoryKind = "profile"
	memoryKindEpisode memoryKind = "episode"
)

// ActorKind identifies who authored a memory row.
type actorKind string

const (
	actorKindUser actorKind = "user"
	actorKindBot  actorKind = "bot"
)

// MemoryRow matches VibeValley's wire Memory shape.
type memoryRow struct {
	ID         string     `json:"id"`
	Agent      string     `json:"agent"`
	Kind       memoryKind `json:"kind"`
	Text       string     `json:"text"`
	Author     actorKind  `json:"author"`
	Repo       *string    `json:"repo,omitempty"`
	Session    *string    `json:"session,omitempty"`
	At         int64      `json:"at"`
	Recalled   int64      `json:"recalled"`
	RecalledAt *int64     `json:"recalledAt,omitempty"`
	Fading     bool       `json:"fading"`
	Source     *string    `json:"source,omitempty"`
	Scope      *string    `json:"scope,omitempty"`
	Title      *string    `json:"title,omitempty"`
	Importance *int64     `json:"importance,omitempty"`
	ReplacedBy *string    `json:"replacedBy,omitempty"`
}

var (
	stopOnce sync.Once
	stopSet  map[string]struct{}
)

func stopwords() map[string]struct{} {
	stopOnce.Do(func() {
		var words []string
		if err := json.Unmarshal(stopwordsJSON, &words); err != nil {
			panic("memory: invalid bundled stopwords.json: " + err.Error())
		}
		stopSet = make(map[string]struct{}, len(words))
		for _, w := range words {
			stopSet[w] = struct{}{}
		}
	})
	return stopSet
}

var (
	hasHanRe    = regexp.MustCompile(`\p{Han}`)
	codeWordsRe = regexp.MustCompile(`[a-z0-9_][a-z0-9_.\-/]*[a-z0-9_]`)
)

// TermsList extracts lower-cased deduplicated terms in order of appearance:
// Chinese multi-char words (CutSearch + CutAll) followed by Latin/code tokens.
func termsList(text string) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0, 16)
	stop := stopwords()
	add := func(w string) {
		if _, ok := seen[w]; ok {
			return
		}
		if _, isStop := stop[w]; isStop {
			return
		}
		seen[w] = struct{}{}
		out = append(out, w)
	}
	for _, cut := range [2][]string{cutSearch(text), cutAll(text)} {
		for _, raw := range cut {
			w := strings.TrimSpace(raw)
			if hasHanRe.MatchString(w) && len([]rune(w)) > 1 {
				add(w)
			}
		}
	}
	lower := goLower(text)
	for _, tok := range codeWordsRe.FindAllString(lower, -1) {
		add(tok)
	}
	return out
}

// TermsOf returns the set of extracted search/similarity terms for text.
func termsOf(text string) map[string]struct{} {
	list := termsList(text)
	set := make(map[string]struct{}, len(list))
	for _, t := range list {
		set[t] = struct{}{}
	}
	return set
}

func inCommon(a, b map[string]struct{}) int {
	n := 0
	for k := range a {
		if _, ok := b[k]; ok {
			n++
		}
	}
	return n
}

// Likeness computes the Jaccard similarity between two term sets.
func likeness(a, b map[string]struct{}) float64 {
	shared := inCommon(a, b)
	all := len(a) + len(b) - shared
	if all == 0 {
		return 0.0
	}
	return float64(shared) / float64(all)
}

// IsSimilar reports whether a and b are identical (trimmed) or have >= 0.8 term Jaccard likeness.
func isSimilar(a, b string) bool {
	return strings.TrimSpace(a) == strings.TrimSpace(b) || likeness(termsOf(a), termsOf(b)) >= 0.8
}

// IsNewNote reports whether no existing note in the same repo scope is similar to text.
func isNewNote(memories []memoryRow, text string, repo *string) bool {
	for _, m := range memories {
		if m.Kind == memoryKindNote && optStrEq(m.Repo, repo) && isSimilar(m.Text, text) {
			return false
		}
	}
	return true
}

func optStrEq(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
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

// Clip collapses whitespace onto one line and truncates to at most max UTF-16
// code units with a trailing ellipsis.
func clip(s string, maxUnits int) string {
	flat := strings.Join(strings.Fields(s), " ")
	if utf16Len(flat) <= maxUnits {
		return flat
	}
	var out strings.Builder
	cur := 0
	for _, r := range flat {
		rl := 1
		if r >= 0x10000 {
			rl = 2
		}
		if cur+rl > maxUnits-1 {
			break
		}
		out.WriteRune(r)
		cur += rl
	}
	out.WriteRune('…')
	return out.String()
}

func whereWords(m *memoryRow, repo string) string {
	if m.Repo == nil {
		return "所有仓库"
	}
	if *m.Repo == repo {
		return "这个仓库"
	}
	return "仓库 " + *m.Repo
}

// ProfilePromptLine formats a farm-wide profile memory line without a leading bullet.
func profilePromptLine(m *memoryRow) string {
	prefix := ""
	if m.Author == actorKindUser {
		prefix = fromUser
	}
	if m.Title != nil && strings.TrimSpace(*m.Title) != "" {
		return fmt.Sprintf("[全局] %s%s：%s", prefix, strings.TrimSpace(*m.Title), m.Text)
	}
	return fmt.Sprintf("[全局] %s%s", prefix, m.Text)
}

// LineOf formats a recalled memory row for prompt injection.
func lineOf(m *memoryRow, repo string) string {
	w := whereWords(m, repo)
	switch m.Kind {
	case memoryKindIssue:
		return fmt.Sprintf("- 做过（%s）：%s", w, m.Text)
	case memoryKindNote:
		return fmt.Sprintf("- （%s）%s", w, m.Text)
	case memoryKindProfile:
		return "- " + profilePromptLine(m)
	case memoryKindEpisode:
		if m.Title != nil && strings.TrimSpace(*m.Title) != "" {
			return fmt.Sprintf("- 经历（%s）%s：%s", w, strings.TrimSpace(*m.Title), m.Text)
		}
		return fmt.Sprintf("- 经历（%s）：%s", w, m.Text)
	default:
		return fmt.Sprintf("- （%s）%s", w, m.Text)
	}
}

// IssueMemoryText formats a finished issue round's summary memory.
func issueMemoryText(brief, summary string, failed bool) string {
	prefix := ""
	if failed {
		prefix = "没做成："
	}
	return fmt.Sprintf("%s → %s%s", clip(brief, 100), prefix, clip(summary, 200))
}

// Cue describes the context used to score and recall memories for a turn.
type intCue struct {
	Session *string
	Repo    string
	Text    string
	Skip    map[string]struct{}
	Now     int64
	Matches map[string]float64
}

func relevance(m *memoryRow, cue *intCue, terms map[string]struct{}) (float64, bool) {
	if m.ReplacedBy != nil {
		return 0, false
	}
	if _, skipped := cue.Skip[m.ID]; skipped {
		return 0, false
	}
	if m.Session != nil && cue.Session != nil && *m.Session == *cue.Session {
		return 0, false
	}
	shared := inCommon(termsOf(m.Text), terms)
	here := m.Repo != nil && *m.Repo == cue.Repo
	everywhere := m.Repo == nil
	switch m.Kind {
	case memoryKindIssue:
		if !here {
			return 0, false
		}
	case memoryKindNote:
		if !here && !everywhere && shared < recallElsewhere {
			return 0, false
		}
	case memoryKindProfile, memoryKindEpisode:
		return 0, false
	}
	used := m.At
	if m.RecalledAt != nil {
		used = *m.RecalledAt
	}
	diff := max(cue.Now-used, 0)
	age := float64(diff) / dayMs
	kindScore := 0.5
	if m.Kind == memoryKindNote {
		kindScore = 2.0
	}
	place := 0.0
	if here {
		place = 2.0
	} else if everywhere {
		place = 1.0
	}
	matchedRaw := 0.0
	if cue.Matches != nil {
		matchedRaw = cue.Matches[m.ID]
	}
	if matchedRaw > recallMatchMost {
		matchedRaw = recallMatchMost
	}
	matched := matchedRaw * recallMatchWeight
	sharedCapped := min(shared, 8)
	score := kindScore + place + float64(sharedCapped)*recallSharedWt + matched + math.Exp(-age/30.0)
	return score, true
}

// Pick selects the most relevant memories for a turn within RecallCount,
// recallIssues, and RecallChars budgets.
func pick(memories []memoryRow, cue *intCue) []memoryRow {
	terms := termsOf(cue.Text)
	type scored struct {
		row   memoryRow
		score float64
	}
	ranked := make([]scored, 0, len(memories))
	for i := range memories {
		if s, ok := relevance(&memories[i], cue, terms); ok {
			ranked = append(ranked, scored{row: memories[i], score: s})
		}
	}
	slices.SortStableFunc(ranked, func(a, b scored) int {
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(b.row.At, a.row.At))
	})

	picked := make([]memoryRow, 0, recallCount)
	chars, issues := 0, 0
	for _, item := range ranked {
		if len(picked) == recallCount {
			break
		}
		length := utf16Len(lineOf(&item.row, cue.Repo)) + 1
		if (item.row.Kind == memoryKindIssue && issues == recallIssues) || chars+length > recallChars {
			continue
		}
		chars += length
		if item.row.Kind == memoryKindIssue {
			issues++
		}
		picked = append(picked, item.row)
	}
	return picked
}

// NextForgotten returns IDs to evict before adding `coming` new memories
// (longest unused first, never evicting Profile, user-authored, or superseded rows).
func nextForgotten(memories []memoryRow, coming int) []string {
	eligible := make([]memoryRow, 0, len(memories))
	for _, m := range memories {
		if m.ReplacedBy == nil && m.Kind != memoryKindProfile && m.Author != actorKindUser {
			eligible = append(eligible, m)
		}
	}
	over := len(eligible) + coming - memoryKeep
	if over <= 0 {
		return nil
	}
	slices.SortStableFunc(eligible, func(a, b memoryRow) int {
		ua := a.At
		if a.RecalledAt != nil {
			ua = *a.RecalledAt
		}
		ub := b.At
		if b.RecalledAt != nil {
			ub = *b.RecalledAt
		}
		return cmp.Compare(ua, ub)
	})
	if over > len(eligible) {
		over = len(eligible)
	}
	out := make([]string, over)
	for i := 0; i < over; i++ {
		out[i] = eligible[i].ID
	}
	return out
}

// ScoredMemory pairs a MemoryRow with its search relevance score.
type scoredMemory struct {
	Memory memoryRow
	Score  float64
}

// Search scores and filters memories for memory_search.
func search(memories []memoryRow, repo, text string, kind *memoryKind, limit int, matches map[string]float64) []scoredMemory {
	if limit <= 0 {
		limit = searchLimit
	}
	terms := termsOf(text)
	whole := strings.TrimSpace(strings.ToLower(text))
	out := make([]scoredMemory, 0, len(memories))
	for _, m := range memories {
		if m.ReplacedBy != nil {
			continue
		}
		isFarm := m.Scope != nil && *m.Scope == "farm"
		inRepo := repo == "" || isFarm || m.Repo == nil || *m.Repo == repo
		if (kind != nil && *kind != m.Kind) || !inRepo {
			continue
		}
		docTerms := termsOf(m.Text)
		if m.Title != nil {
			for k := range termsOf(*m.Title) {
				docTerms[k] = struct{}{}
			}
		}
		score := float64(inCommon(docTerms, terms)) * recallSharedWt
		if matches != nil {
			score += matches[m.ID]
		}
		if whole != "" {
			titleMatch := m.Title != nil && strings.Contains(strings.ToLower(*m.Title), whole)
			if strings.Contains(strings.ToLower(m.Text), whole) || titleMatch {
				score += 2.0
			}
		}
		if whole != "" && score == 0.0 {
			continue
		}
		if repo != "" && m.Repo != nil {
			score += 0.5
		}
		out = append(out, scoredMemory{Memory: m, Score: score})
	}
	slices.SortStableFunc(out, func(a, b scoredMemory) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(b.Memory.At, a.Memory.At))
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

var (
	secretShapeRes = []*regexp.Regexp{
		regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`),
		regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}`),
		regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})`),
		regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`),
		regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{30,}`),
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`),
		regexp.MustCompile(`\bhb_[A-Za-z0-9]+_[A-Za-z0-9_-]{16,}`),
	}
	bearerRe = regexp.MustCompile(`(?i)(\bbearer\s+)[A-Za-z0-9._~+/=-]{8,}`)
	namedRe  = regexp.MustCompile(`(?i)(\b[a-z0-9_.-]*(?:api[_-]?key|secret|token|password|passwd|access[_-]?key|certificate)[a-z0-9_]*["']?\s*[=:]\s*["']?)([^\s"',;]{6,})`)
)

// Redact masks secrets before text is persisted into memory or leaves the machine.
func redact(text string) string {
	out := text
	for _, re := range secretShapeRes {
		out = re.ReplaceAllString(out, redactedToken)
	}
	out = bearerRe.ReplaceAllString(out, "${1}"+redactedToken)
	out = namedRe.ReplaceAllStringFunc(out, func(match string) string {
		sub := namedRe.FindStringSubmatch(match)
		if len(sub) < 3 {
			return match
		}
		if sub[2] == redactedToken {
			return sub[0]
		}
		return sub[1] + redactedToken
	})
	return out
}

// RecalledLine represents a single recalled line from one memory source.
type recalledLine struct {
	ID    string
	Line  string
	Score float64
}

// SourceID formats a user-facing memory id for source.
func sourceID(source, id string) string {
	if source == localSource || id == "" {
		return id
	}
	return source + ":" + id
}

// SplitSourceID splits a prefixed memory id into (source, rawID).
func splitSourceID(sources []string, id string) (string, string) {
	if name, rest, ok := strings.Cut(id, ":"); ok {
		for _, s := range sources {
			if s == name {
				return s, rest
			}
		}
	}
	if len(sources) > 0 {
		return sources[0], id
	}
	return localSource, id
}

// Interleave merges ranked groups round-robin, dropping exact/near-duplicates (>= 0.8 likeness).
func interleave[T any](groups [][]T, text func(T) string, keep func(T) bool) []T {
	var out []T
	var seen []map[string]struct{}
	var texts []string
	for rank := 0; ; rank++ {
		more := false
		for _, g := range groups {
			if rank >= len(g) {
				continue
			}
			more = true
			one := g[rank]
			words := text(one)
			terms := termsOf(words)
			dup := slices.Contains(texts, words)
			if !dup {
				for _, s := range seen {
					if likeness(s, terms) >= 0.8 {
						dup = true
						break
					}
				}
			}
			if dup || !keep(one) {
				continue
			}
			seen = append(seen, terms)
			texts = append(texts, words)
			out = append(out, one)
		}
		if !more {
			break
		}
	}
	return out
}

// MergeRecalled merges recalled lines from multiple sources within recall budgets.
func mergeRecalled(groups [][]recalledLine) []recalledLine {
	nonEmpty := make([][]recalledLine, 0, len(groups))
	for _, g := range groups {
		if len(g) > 0 {
			nonEmpty = append(nonEmpty, g)
		}
	}
	if len(nonEmpty) == 0 {
		return nil
	}
	if len(nonEmpty) == 1 {
		out := make([]recalledLine, len(nonEmpty[0]))
		copy(out, nonEmpty[0])
		return out
	}
	count, chars := 0, 0
	return interleave(
		nonEmpty,
		func(l recalledLine) string { return l.Line },
		func(l recalledLine) bool {
			length := utf16Len(l.Line) + 1
			if count == recallCount || chars+length > recallChars {
				return false
			}
			count++
			chars += length
			return true
		},
	)
}
