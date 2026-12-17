package board

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/pinyin"
)

// Unified activity filter values.
const (
	UnifiedFilterAll      = "all"
	UnifiedFilterComments = "comments"
)

// UnifiedActivityItem is one entry of the merged chronological activity stream:
// either a milestone (optionally resolved to its Run) or a standalone comment.
type UnifiedActivityItem struct {
	Kind string // "milestone" | "comment"
	Key  string
	At   int64

	Milestone protocol.Milestone
	// Run is the matched run record when Milestone.Run resolves to a known run.
	Run *protocol.Run
	// AttachRunSteps is true on the single milestone responsible for the per-run steps slot.
	AttachRunSteps bool

	Comment protocol.IssueComment
}

// UnifiedActivityRow is one display row after day grouping and quiet-milestone folding.
type UnifiedActivityRow struct {
	Kind  string // "day" | "item" | "fold"
	Key   string
	At    int64
	Item  UnifiedActivityItem   // Kind == "item"
	Quiet bool                  // Kind == "item": render the compact quiet milestone row
	Items []UnifiedActivityItem // Kind == "fold": the folded quiet milestones
}

type uaRanked struct {
	item  UnifiedActivityItem
	rank  int
	index int
}

// UnifiedMergeActivity merges milestones, standalone comments and run metadata into one
// oldest-first stream. Per-run steps attach once to the latest milestone of each run.
func UnifiedMergeActivity(milestones []protocol.Milestone, comments []protocol.IssueComment, runs []protocol.Run) []UnifiedActivityItem {
	runByID := make(map[string]*protocol.Run, len(runs))
	for i := range runs {
		runByID[runs[i].Id] = &runs[i]
	}
	ms := slices.Clone(milestones)
	slices.SortStableFunc(ms, func(a, b protocol.Milestone) int { return uaCmpInt64(a.At, b.At) })

	lastByRun := map[string]int{}
	for i, m := range ms {
		if m.Run != nil {
			lastByRun[*m.Run] = i
		}
	}
	occ := map[string]int{}
	ranked := make([]uaRanked, 0, len(ms)+len(comments))
	for i, m := range ms {
		runID := ""
		if m.Run != nil {
			runID = *m.Run
		}
		base := fmt.Sprintf("%d:%s:%s", m.At, m.Kind, runID)
		n := occ[base]
		occ[base] = n + 1
		it := UnifiedActivityItem{Kind: "milestone", Key: fmt.Sprintf("ms:%s:%d", base, n), At: m.At, Milestone: m}
		if m.Run != nil {
			it.Run = runByID[*m.Run]
			it.AttachRunSteps = lastByRun[*m.Run] == i
		}
		rank := 2
		if m.Kind == protocol.MilestoneKindOpened {
			rank = 0
		}
		ranked = append(ranked, uaRanked{item: it, rank: rank, index: i})
	}
	cs := slices.Clone(comments)
	slices.SortStableFunc(cs, func(a, b protocol.IssueComment) int { return uaCmpInt64(a.CreatedAt, b.CreatedAt) })
	for i, c := range cs {
		ranked = append(ranked, uaRanked{
			item: UnifiedActivityItem{Kind: "comment", Key: "cmt:" + c.Id, At: c.CreatedAt, Comment: c},
			rank: 1, index: i,
		})
	}
	slices.SortStableFunc(ranked, func(a, b uaRanked) int {
		if c := uaCmpInt64(a.item.At, b.item.At); c != 0 {
			return c
		}
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		return a.index - b.index
	})
	out := make([]UnifiedActivityItem, len(ranked))
	for i, r := range ranked {
		out[i] = r.item
	}
	return out
}

func uaCmpInt64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// UnifiedDayKey is the local calendar day (in loc, UTC when nil) of an epoch-ms timestamp.
func UnifiedDayKey(at int64, loc *time.Location) string {
	return time.UnixMilli(at).In(uaLoc(loc)).Format("2006-01-02")
}

func uaLoc(loc *time.Location) *time.Location {
	if loc == nil {
		return time.UTC
	}
	return loc
}

// UnifiedArrangeActivity groups items by local day, applies the All/Comments filter and folds
// runs of consecutive quiet milestones (via core.FoldActivity) unless their fold key is expanded.
func UnifiedArrangeActivity(items []UnifiedActivityItem, commentsOnly bool, expanded []string, loc *time.Location) []UnifiedActivityRow {
	entries := make([]core.ActivityFoldEntry, len(items))
	for i, it := range items {
		e := core.ActivityFoldEntry{Key: it.Key, At: it.At, DayKey: UnifiedDayKey(it.At, loc)}
		if it.Kind == "comment" {
			e.IsMessage = true
		} else {
			kind := it.Milestone.Kind
			e.MilestoneKind = &kind
			e.HasSaid = it.Milestone.Said != nil && *it.Milestone.Said != ""
			e.AttachRunSteps = it.AttachRunSteps
		}
		entries[i] = e
	}
	folded := core.FoldActivity(entries, commentsOnly, expanded)
	rows := make([]UnifiedActivityRow, 0, len(folded))
	for _, r := range folded {
		switch r.Kind {
		case core.ActivityFoldRowKindDay:
			rows = append(rows, UnifiedActivityRow{Kind: "day", Key: r.Key, At: r.At})
		case core.ActivityFoldRowKindItem:
			if int(r.Index) < len(items) {
				rows = append(rows, UnifiedActivityRow{Kind: "item", Key: r.Key, Item: items[r.Index], Quiet: r.Quiet})
			}
		case core.ActivityFoldRowKindFold:
			group := make([]UnifiedActivityItem, 0, len(r.Indices))
			for _, idx := range r.Indices {
				if int(idx) < len(items) {
					group = append(group, items[idx])
				}
			}
			if len(group) > 0 {
				rows = append(rows, UnifiedActivityRow{Kind: "fold", Key: r.Key, Items: group})
			}
		}
	}
	return rows
}

// UnifiedMilestoneIcon maps a milestone kind to its icon name.
func UnifiedMilestoneIcon(kind protocol.MilestoneKind) string {
	switch kind {
	case protocol.MilestoneKindOpened:
		return "issues"
	case protocol.MilestoneKindStatusChanged:
		return "arrowRight"
	case protocol.MilestoneKindRefined, protocol.MilestoneKindTitleChanged:
		return "edit"
	case protocol.MilestoneKindStarted:
		return "play"
	case protocol.MilestoneKindReported, protocol.MilestoneKindClosed:
		return "check"
	case protocol.MilestoneKindAsked:
		return "chat"
	case protocol.MilestoneKindFailed:
		return "warn"
	case protocol.MilestoneKindStopped:
		return "stop"
	case protocol.MilestoneKindRejected:
		return "undo"
	case protocol.MilestoneKindAccepted:
		return "ticked"
	case protocol.MilestoneKindDatesChanged:
		return "calendar"
	case protocol.MilestoneKindAssigneeChanged, protocol.MilestoneKindOwnerChanged:
		return "agents"
	case protocol.MilestoneKindPriorityChanged:
		return "priority"
	case protocol.MilestoneKindTagsChanged:
		return "tag"
	case protocol.MilestoneKindParentChanged:
		return "indent"
	case protocol.MilestoneKindDependenciesChanged:
		return "lock"
	case protocol.MilestoneKindRelationsChanged:
		return "link"
	case protocol.MilestoneKindRepoChanged:
		return "repos"
	case protocol.MilestoneKindMentionDispatched:
		return "mention"
	default:
		return "partly"
	}
}

// UnifiedMilestoneTone maps a milestone kind to a semantic tone: berry | wheat | leaf | muted | faint.
func UnifiedMilestoneTone(kind protocol.MilestoneKind) string {
	switch kind {
	case protocol.MilestoneKindFailed, protocol.MilestoneKindRejected:
		return "berry"
	case protocol.MilestoneKindAsked:
		return "wheat"
	case protocol.MilestoneKindClosed, protocol.MilestoneKindAccepted:
		return "leaf"
	case protocol.MilestoneKindStatusChanged, protocol.MilestoneKindPriorityChanged,
		protocol.MilestoneKindStarted, protocol.MilestoneKindReported:
		return "muted"
	default:
		return "faint"
	}
}

// UnifiedDayLabel renders "Today", "Yesterday", "Jan 2" (same year) or "Jan 2, 2006".
func UnifiedDayLabel(at, now int64, loc *time.Location) string {
	l := uaLoc(loc)
	d, n := time.UnixMilli(at).In(l), time.UnixMilli(now).In(l)
	mid := func(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, time.UTC) }
	days := int(mid(n).Sub(mid(d)).Hours() / 24)
	switch {
	case days == 0:
		return strings.TrimSpace(locales.BoardToday())
	case days == 1:
		return locales.BoardYesterday()
	case d.Year() == n.Year():
		return d.Format(locales.BoardMonthDayFormat())
	default:
		return d.Format(locales.BoardDateFormat())
	}
}

// UnifiedShortMoment is the compact timestamp: "just now", "5m", "14:03" (today) or "Jan 2".
func UnifiedShortMoment(at, now int64, loc *time.Location) string {
	if at <= 0 {
		return ""
	}
	l := uaLoc(loc)
	diff := now - at
	switch {
	case diff < 60_000:
		return locales.DashboardJustNow()
	case diff < 3_600_000:
		return locales.DashboardDmAgo(int(diff / 60_000))
	}
	d, n := time.UnixMilli(at).In(l), time.UnixMilli(now).In(l)
	if d.Year() == n.Year() && d.YearDay() == n.YearDay() {
		return d.Format("15:04")
	}
	if d.Year() == n.Year() {
		return d.Format(locales.BoardMonthDayFormat())
	}
	return d.Format(locales.BoardDateFormat())
}

// UnifiedTookText formats a duration in ms as "42s", "3m 05s" or "1h 02m".
func UnifiedTookText(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	s := ms / 1000
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm %02ds", s/60, s%60)
	default:
		return fmt.Sprintf("%dh %02dm", s/3600, (s%3600)/60)
	}
}

// UnifiedRunMeta is the per-run "took · ¥cost" caption; an unfinished run measures up to nowMs.
func UnifiedRunMeta(run protocol.Run, nowMs int64) string {
	end := nowMs
	if run.EndedAt != nil {
		end = *run.EndedAt
	}
	parts := []string{UnifiedTookText(end - run.StartedAt)}
	if run.Spent != nil && run.Spent.Cny != nil {
		parts = append(parts, fmt.Sprintf("¥%.2f", run.Spent.Cny.Get()))
	}
	return strings.Join(parts, " · ")
}

// ---- @ mention composer model (rune-based caret, like mygo TextSelection) ----

// UnifiedMentionMenuMax caps the autocomplete popup.
const UnifiedMentionMenuMax = 6

// UnifiedMentionAgent is one agent that can be @mentioned.
type UnifiedMentionAgent struct {
	ID   string
	Name string
	Duty string
}

// UnifiedMentionOption is one autocomplete candidate.
type UnifiedMentionOption struct {
	Key       string
	Token     string // canonical handle: @agent:<id> | @user
	Shown     string // human label inserted into the draft: @Name
	Name      string
	Note      string
	ActorKind protocol.ActorRefKind
	ActorID   string
}

// UnifiedPickedMention records a picked option so the draft can be rewritten to canonical handles on send.
type UnifiedPickedMention struct {
	Shown string
	Token string
}

// UnifiedMentionOptions builds the candidate list: every agent plus the user.
func UnifiedMentionOptions(agents []UnifiedMentionAgent) []UnifiedMentionOption {
	out := make([]UnifiedMentionOption, 0, len(agents)+1)
	for _, a := range agents {
		name := a.Name
		if name == "" {
			name = a.ID
		}
		note := a.Duty
		if note == "" {
			note = a.ID
		}
		out = append(out, UnifiedMentionOption{
			Key: "agent:" + a.ID, Token: "@agent:" + a.ID, Shown: "@" + name, Name: name, Note: note,
			ActorKind: protocol.ActorRefKindAgent, ActorID: a.ID,
		})
	}
	return append(out, UnifiedMentionOption{
		Key: "user:self", Token: "@user", Shown: "@User", Name: "User", Note: "@user",
		ActorKind: protocol.ActorRefKindUser, ActorID: "self",
	})
}

func uaMentionNameRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' || r == ':' || r == '-'
}

func uaMentionBlocksBefore(r rune) bool {
	return unicode.Is(unicode.Latin, r) || unicode.IsNumber(r) || r == '_' || r == '@'
}

// UnifiedTypedMention detects an `@query` being typed that ends at caret (rune offset).
// start is the rune offset of the '@'.
func UnifiedTypedMention(text string, caret int) (start int, query string, ok bool) {
	rs := []rune(text)
	if caret < 0 || caret > len(rs) {
		return 0, "", false
	}
	i := caret
	for i > 0 && uaMentionNameRune(rs[i-1]) {
		i--
	}
	if i == 0 || rs[i-1] != '@' {
		return 0, "", false
	}
	at := i - 1
	if at > 0 && uaMentionBlocksBefore(rs[at-1]) {
		return 0, "", false
	}
	return at, string(rs[i:caret]), true
}

// UnifiedFilterMentions narrows options by query (token prefix, agent id prefix, name incl. pinyin, note
// substring), capped at UnifiedMentionMenuMax. An empty query returns the first options unfiltered.
func UnifiedFilterMentions(options []UnifiedMentionOption, query string) []UnifiedMentionOption {
	q := strings.ToLower(strings.TrimSpace(query))
	var out []UnifiedMentionOption
	for _, o := range options {
		if q == "" ||
			strings.HasPrefix(strings.ToLower(strings.TrimPrefix(o.Token, "@")), q) ||
			(o.ActorKind == protocol.ActorRefKindAgent && strings.HasPrefix(strings.ToLower(o.ActorID), q)) ||
			pinyin.Match(o.Name, q) ||
			strings.Contains(strings.ToLower(o.Note), q) {
			out = append(out, o)
			if len(out) == UnifiedMentionMenuMax {
				break
			}
		}
	}
	return out
}

// UnifiedInsertMention replaces the typed `@query` (rune range start..caret) with `shown ` and
// returns the new text and caret (rune offsets).
func UnifiedInsertMention(text string, caret, start int, shown string) (string, int) {
	rs := []rune(text)
	caret = min(max(caret, start), len(rs))
	start = min(max(start, 0), len(rs))
	next := string(rs[:start]) + shown + " " + string(rs[caret:])
	return next, start + len([]rune(shown)) + 1
}

// UnifiedExpandPickedMentions rewrites picked `@Name` labels back to canonical handles on send.
func UnifiedExpandPickedMentions(text string, picked []UnifiedPickedMention) string {
	rs := []rune(text)
	for _, p := range picked {
		if p.Shown == "" || p.Shown == p.Token {
			continue
		}
		shown, token := []rune(p.Shown), []rune(p.Token)
		from := 0
		for from+len(shown) <= len(rs) {
			idx := uaIndexRunes(rs, shown, from)
			if idx < 0 {
				break
			}
			end := idx + len(shown)
			if end == len(rs) || unicode.IsSpace(rs[end]) || unicode.IsPunct(rs[end]) {
				rs = append(slices.Clone(rs[:idx]), append(slices.Clone(token), rs[end:]...)...)
				from = idx + len(token)
			} else {
				from = idx + 1
			}
		}
	}
	return string(rs)
}

func uaIndexRunes(hay, needle []rune, from int) int {
	for i := from; i+len(needle) <= len(hay); i++ {
		if slices.Equal(hay[i:i+len(needle)], needle) {
			return i
		}
	}
	return -1
}

// UnifiedFormatCommentMentions replaces canonical `@agent:<id>` handles in a comment body with `@Name`.
func UnifiedFormatCommentMentions(body string, nameOf func(agentID string) string) string {
	if !strings.Contains(body, "@agent:") {
		return body
	}
	rs := []rune(body)
	const prefix = "@agent:"
	pre := []rune(prefix)
	var b strings.Builder
	for i := 0; i < len(rs); {
		if i+len(pre) <= len(rs) && slices.Equal(rs[i:i+len(pre)], pre) && (i == 0 || !uaMentionBlocksBefore(rs[i-1])) {
			j := i + len(pre)
			for j < len(rs) && (unicode.IsLetter(rs[j]) || unicode.IsNumber(rs[j]) || rs[j] == '_' || rs[j] == '-') {
				j++
			}
			if j > i+len(pre) {
				id := string(rs[i+len(pre) : j])
				name := id
				if nameOf != nil {
					if n := nameOf(id); n != "" {
						name = n
					}
				}
				b.WriteString("@" + name)
				i = j
				continue
			}
		}
		b.WriteRune(rs[i])
		i++
	}
	return b.String()
}
