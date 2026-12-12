package memory

import (
	"context"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func computeMatches(memories []MemoryRow, text string) map[string]float64 {
	words := TermsOf(text)
	if len(words) == 0 {
		return nil
	}
	out := make(map[string]float64)
	for i := range memories {
		docTerms := TermsOf(memories[i].Text)
		if memories[i].Title != nil {
			for k := range TermsOf(*memories[i].Title) {
				docTerms[k] = struct{}{}
			}
		}
		shared := inCommon(docTerms, words)
		if shared > 0 {
			out[memories[i].ID] = 0.1 * float64(shared) / float64(len(words))
		}
	}
	return out
}

// RecalledPair pairs a recalled memory's ID with its formatted prompt line.
type RecalledPair struct {
	ID   string
	Line string
}

// Recall returns farm-wide profile memories plus cue-picked agent memories.
func (s *Service) Recall(ctx context.Context, agent string, session *string, repo, text string, peek bool) []RecalledPair {
	if peek && repo == "" {
		return nil
	}
	profiles, _ := s.ListFarmProfiles(ctx)
	var all []MemoryRow
	if agent != "" {
		all, _ = s.ListMemories(ctx, agent)
	}
	var sessArg *string
	if !peek {
		sessArg = session
	}
	cue := &Cue{
		Session: sessArg,
		Repo:    repo,
		Text:    text,
		Now:     s.host.Now(),
		Matches: computeMatches(all, text),
	}
	picked := Pick(all, cue)
	out := make([]RecalledPair, 0, len(profiles)+len(picked))
	seen := make(map[string]struct{}, len(profiles)+len(picked))
	for i := range profiles {
		if _, dup := seen[profiles[i].ID]; !dup {
			seen[profiles[i].ID] = struct{}{}
			out = append(out, RecalledPair{ID: profiles[i].ID, Line: LineOf(&profiles[i], repo)})
		}
	}
	for i := range picked {
		if _, dup := seen[picked[i].ID]; !dup {
			seen[picked[i].ID] = struct{}{}
			out = append(out, RecalledPair{ID: picked[i].ID, Line: LineOf(&picked[i], repo)})
		}
	}
	if !peek && len(out) > 0 {
		ids := make([]string, len(out))
		for i, p := range out {
			ids[i] = p.ID
		}
		_ = s.host.MemoryRecordRecalled(ctx, ids, s.host.Now())
	}
	return out
}

// RecalledText formats recalled memories into newline-separated prompt text.
func (s *Service) RecalledText(ctx context.Context, agent string, session *string, repo, text string) string {
	pairs := s.Recall(ctx, agent, session, repo, text, false)
	if len(pairs) == 0 {
		return ""
	}
	lines := make([]string, len(pairs))
	for i, p := range pairs {
		lines[i] = p.Line
	}
	return strings.Join(lines, "\n")
}

// SearchMemories searches one agent's memories (plus farm profiles), or all active memories when agent is empty.
func (s *Service) SearchMemories(ctx context.Context, agent, repo, text string, limit int) protocol.MemorySearch {
	trimmed := strings.TrimSpace(text)
	var all []MemoryRow
	if agent == "" {
		rows, _ := s.host.MemoryListAllActive(ctx)
		all = make([]MemoryRow, len(rows))
		for i, r := range rows {
			all[i] = toRulesRow(r)
		}
	} else {
		var ftsRows []protocol.Memory
		if trimmed != "" && !strings.ContainsAny(trimmed, " \t\n\r") && len([]rune(trimmed)) >= 3 {
			preLimit := max(uint64(limit), 64)
			if rows, err := s.host.MemorySearch(ctx, agent, trimmed, preLimit); err == nil && len(rows) > 0 {
				ftsRows = rows
			}
		}
		if len(ftsRows) > 0 {
			all = make([]MemoryRow, len(ftsRows))
			for i, r := range ftsRows {
				all[i] = toRulesRow(r)
			}
		} else {
			all, _ = s.ListMemories(ctx, agent)
		}
		seen := make(map[string]struct{}, len(all))
		for _, m := range all {
			seen[m.ID] = struct{}{}
		}
		profiles, _ := s.ListFarmProfiles(ctx)
		for _, p := range profiles {
			if _, ok := seen[p.ID]; !ok {
				seen[p.ID] = struct{}{}
				all = append(all, p)
			}
		}
	}

	matches := computeMatches(all, text)
	scored := Search(all, repo, text, nil, limit, matches)
	found := make([]protocol.MemoryFound, 0, len(scored))
	for _, item := range scored {
		var scope protocol.MemoryScope
		if item.Memory.Scope != nil && *item.Memory.Scope == scopeFarm {
			scope = protocol.MemoryScopeFarm()
		} else if item.Memory.Repo != nil {
			scope = protocol.MemoryScopeRepo(*item.Memory.Repo)
		} else {
			scope = protocol.MemoryScopeGlobal()
		}
		w := toWireRow(item.Memory)
		found = append(found, protocol.MemoryFound{
			Id:         w.Id,
			Agent:      w.Agent,
			Kind:       w.Kind,
			Text:       w.Text,
			Author:     w.Author,
			Repo:       w.Repo,
			Session:    w.Session,
			At:         w.At,
			Recalled:   w.Recalled,
			RecalledAt: w.RecalledAt,
			Fading:     w.Fading,
			Source:     LocalSource,
			Score:      protocol.JsNumber(item.Score),
			Scope:      scope,
			Title:      w.Title,
			Importance: w.Importance,
			ReplacedBy: w.ReplacedBy,
		})
	}
	return protocol.MemorySearch{Found: found, Coverage: []string{}}
}
