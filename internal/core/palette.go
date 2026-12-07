package core

import (
	"sort"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// PaletteRanking holds ranked command palette matches across issues, notes, and runs for a single query.
type PaletteRanking struct {
	// Indices into the input issues slice, best first.
	IssueIndices []uint32
	// Indices into the input notes slice, best first.
	NoteIndices []uint32
	// Session IDs across merged sessions + liveSessions, best first.
	RunIds []string
}

func paletteMatchesAllWords(words []string, fields []string, spelled func(text, q string) bool) bool {
	if len(words) == 0 {
		return true
	}
	present := make([]string, 0, len(fields))
	for _, f := range fields {
		if f != "" {
			present = append(present, f)
		}
	}
	for _, w := range words {
		matched := false
		for _, field := range present {
			if spelled(field, w) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func paletteNoteTypeKey(nt protocol.NoteType) string {
	switch nt {
	case protocol.NoteTypeDoc:
		return "doc"
	case protocol.NoteTypeBase:
		return "base"
	case protocol.NoteTypeCanvas:
		return "canvas"
	case protocol.NoteTypeMedia:
		return "media"
	default:
		return string(nt)
	}
}

func paletteNoteTypeLocalized(nt protocol.NoteType) string {
	switch nt {
	case protocol.NoteTypeDoc:
		return "块文档"
	case protocol.NoteTypeBase:
		return "多维库"
	case protocol.NoteTypeCanvas:
		return "自由画布"
	case protocol.NoteTypeMedia:
		return "媒体记录"
	default:
		return ""
	}
}

func palettePolicyRepo(policy protocol.ExecutionPolicy) *string {
	if policy.Kind == protocol.ExecutionPolicyKindDirectCwd {
		return policy.Repo
	}
	return nil
}

func paletteSingleLineFirst(raw string) string {
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line != "" {
			return line
		}
	}
	return ""
}

type paletteMergedRun struct {
	id         string
	name       string
	profile    *string
	runtime    string
	repo       *string
	brief      string
	working    bool
	activityAt int64
}

func paletteSessionActivity(phase protocol.Phase, lastRunAt *int64, hiredAt int64) (bool, int64) {
	switch phase.Tag {
	case protocol.PhaseKindWorking:
		if phase.Working != nil {
			return true, phase.Working.Since
		}
		return true, hiredAt
	case protocol.PhaseKindClosed:
		if phase.Closed != nil {
			return false, phase.Closed.At
		}
		return false, hiredAt
	default:
		if lastRunAt != nil {
			return false, *lastRunAt
		}
		return false, hiredAt
	}
}

func paletteSessionViewActivity(phase protocol.PhaseView, lastRunAt *int64, hiredAt int64) (bool, int64) {
	switch phase.Tag {
	case protocol.PhaseKindWorking:
		if phase.Working != nil {
			return true, phase.Working.Since
		}
		return true, hiredAt
	case protocol.PhaseKindClosed:
		if phase.Closed != nil {
			return false, phase.Closed.At
		}
		return false, hiredAt
	default:
		if lastRunAt != nil {
			return false, *lastRunAt
		}
		return false, hiredAt
	}
}

// RankPaletteEntities filters and ranks issues, notes, and runs for the workspace command palette.
func RankPaletteEntities(
	issues []protocol.Issue,
	notes []protocol.Note,
	sessions []protocol.Session,
	liveSessions []protocol.SessionView,
	query string,
	max int,
	spelled func(text, q string) bool,
) PaletteRanking {
	qLower := strings.ToLower(strings.TrimSpace(query))
	if qLower == "" || max <= 0 {
		return PaletteRanking{
			IssueIndices: []uint32{},
			NoteIndices:  []uint32{},
			RunIds:       []string{},
		}
	}
	words := strings.Fields(qLower)

	// 1. Issues: exact `#N`/`N` first, open before closed, highest number first.
	issueIndices := make([]uint32, 0)
	for idx := range issues {
		issue := &issues[idx]
		numStr := strconv.FormatInt(issue.Number, 10)
		hashNum := "#" + numStr
		fields := make([]string, 0, 7+len(issue.Tags))
		fields = append(fields, hashNum, numStr, issue.Title, issue.Id)
		if issue.Repo != nil {
			fields = append(fields, *issue.Repo)
		}
		fields = append(fields, string(issue.Status), string(issue.Stage.State))
		fields = append(fields, issue.Tags...)
		if paletteMatchesAllWords(words, fields, spelled) {
			issueIndices = append(issueIndices, uint32(idx))
		}
	}
	exactRank := func(n int64) int {
		s := strconv.FormatInt(n, 10)
		if qLower == s || (strings.HasPrefix(qLower, "#") && qLower[1:] == s) {
			return 0
		}
		return 1
	}
	sort.SliceStable(issueIndices, func(i, j int) bool {
		ia := &issues[issueIndices[i]]
		ib := &issues[issueIndices[j]]
		ea, eb := exactRank(ia.Number), exactRank(ib.Number)
		if ea != eb {
			return ea < eb
		}
		ca, cb := ia.Status.IsClosed(), ib.Status.IsClosed()
		if ca != cb {
			return !ca
		}
		return ia.Number > ib.Number
	})
	if len(issueIndices) > max {
		issueIndices = issueIndices[:max]
	}

	// 2. Notes: title hit first, newest `updated` first.
	noteIndices := make([]uint32, 0)
	for idx := range notes {
		note := &notes[idx]
		fields := []string{
			note.Title,
			paletteNoteTypeKey(note.NoteType),
			paletteNoteTypeLocalized(note.NoteType),
			note.ByName,
			note.ID,
		}
		if paletteMatchesAllWords(words, fields, spelled) {
			noteIndices = append(noteIndices, uint32(idx))
		}
	}
	sort.SliceStable(noteIndices, func(i, j int) bool {
		na := &notes[noteIndices[i]]
		nb := &notes[noteIndices[j]]
		ta := !spelled(na.Title, qLower)
		tb := !spelled(nb.Title, qLower)
		if ta != tb {
			return !ta
		}
		return na.Updated > nb.Updated
	})
	if len(noteIndices) > max {
		noteIndices = noteIndices[:max]
	}

	// 3. Runs: merge `sessions` with `liveSessions` (live wins on same id), working first, newest activity first.
	issueBySession := make(map[string]*protocol.Issue)
	for idx := range issues {
		iss := &issues[idx]
		for _, sid := range iss.Sessions {
			issueBySession[sid] = iss
		}
	}
	merged := make(map[string]paletteMergedRun, len(sessions)+len(liveSessions))
	for idx := range sessions {
		s := &sessions[idx]
		var lastRunAt *int64
		if s.LastRun != nil {
			at := s.LastRun.At
			lastRunAt = &at
		}
		working, activityAt := paletteSessionActivity(s.Phase, lastRunAt, s.HiredAt)
		merged[s.Id] = paletteMergedRun{
			id:         s.Id,
			name:       s.Name,
			profile:    s.Profile,
			runtime:    s.Runtime,
			repo:       palettePolicyRepo(s.Policy),
			brief:      paletteSingleLineFirst(s.Brief),
			working:    working,
			activityAt: activityAt,
		}
	}
	for idx := range liveSessions {
		s := &liveSessions[idx]
		var lastRunAt *int64
		if s.LastRun != nil {
			at := s.LastRun.At
			lastRunAt = &at
		}
		working, activityAt := paletteSessionViewActivity(s.Phase, lastRunAt, s.HiredAt)
		merged[s.Id] = paletteMergedRun{
			id:         s.Id,
			name:       s.Name,
			profile:    s.Profile,
			runtime:    s.Runtime,
			repo:       palettePolicyRepo(s.Policy),
			brief:      paletteSingleLineFirst(s.Brief),
			working:    working,
			activityAt: activityAt,
		}
	}

	matchedRuns := make([]paletteMergedRun, 0, len(merged))
	for _, r := range merged {
		linked := issueBySession[r.id]
		fields := make([]string, 0, 8)
		fields = append(fields, r.id, r.name)
		if r.profile != nil {
			fields = append(fields, *r.profile)
		}
		fields = append(fields, r.runtime)
		if r.repo != nil {
			fields = append(fields, *r.repo)
		}
		fields = append(fields, r.brief)
		if linked != nil {
			fields = append(fields, "#"+strconv.FormatInt(linked.Number, 10), linked.Title)
		}
		if paletteMatchesAllWords(words, fields, spelled) {
			matchedRuns = append(matchedRuns, r)
		}
	}
	sort.Slice(matchedRuns, func(i, j int) bool {
		a, b := matchedRuns[i], matchedRuns[j]
		if a.working != b.working {
			return a.working
		}
		if a.activityAt != b.activityAt {
			return a.activityAt > b.activityAt
		}
		return a.id < b.id
	})
	if len(matchedRuns) > max {
		matchedRuns = matchedRuns[:max]
	}

	runIds := make([]string, len(matchedRuns))
	for i, r := range matchedRuns {
		runIds[i] = r.id
	}

	return PaletteRanking{
		IssueIndices: issueIndices,
		NoteIndices:  noteIndices,
		RunIds:       runIds,
	}
}
