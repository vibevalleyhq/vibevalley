package memory

import (
	"context"
	"strings"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/internal/agent/storetypes"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type fakeMemoryHost struct {
	mu       sync.Mutex
	now      int64
	rows     []protocol.Memory
	recalled []string
}

func (h *fakeMemoryHost) Now() int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.now += 10
	return h.now
}

func (h *fakeMemoryHost) MemoryGet(_ context.Context, id string) (*protocol.Memory, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range h.rows {
		if r.Id == id {
			cp := r
			return &cp, nil
		}
	}
	return nil, nil
}

func (h *fakeMemoryHost) MemoryList(_ context.Context, agent string) ([]protocol.Memory, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []protocol.Memory
	for _, r := range h.rows {
		if r.Agent == agent && r.ReplacedBy == nil {
			out = append(out, r)
		}
	}
	return out, nil
}

func (h *fakeMemoryHost) MemoryListAll(_ context.Context, agent string) ([]protocol.Memory, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []protocol.Memory
	for _, r := range h.rows {
		if r.Agent == agent {
			out = append(out, r)
		}
	}
	return out, nil
}

func (h *fakeMemoryHost) MemoryListAllActive(_ context.Context) ([]protocol.Memory, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []protocol.Memory
	for _, r := range h.rows {
		if r.ReplacedBy == nil {
			out = append(out, r)
		}
	}
	return out, nil
}

func (h *fakeMemoryHost) MemoryListFarmProfiles(_ context.Context) ([]protocol.Memory, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []protocol.Memory
	for _, r := range h.rows {
		if r.Kind == protocol.MemoryKindProfile && r.ReplacedBy == nil {
			out = append(out, r)
		}
	}
	return out, nil
}

func (h *fakeMemoryHost) MemorySearch(_ context.Context, _, _ string, _ uint64) ([]protocol.Memory, error) {
	return nil, nil
}

func (h *fakeMemoryHost) MemoryInsertSuperseding(_ context.Context, entry *storetypes.NewMemory, isSimilar func(existing *protocol.Memory) bool) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.rows {
		r := &h.rows[i]
		if r.Agent == entry.Agent && r.Kind == entry.Kind && r.ReplacedBy == nil && isSimilar(r) {
			rep := entry.ID
			r.ReplacedBy = &rep
		}
	}
	var sess *protocol.SessionId
	if entry.Session != nil {
		s := protocol.SessionId(*entry.Session)
		sess = &s
	}
	sc := entry.Scope
	imp := entry.Importance
	h.rows = append(h.rows, protocol.Memory{
		Id:         entry.ID,
		Agent:      entry.Agent,
		Kind:       entry.Kind,
		Text:       entry.Body,
		Author:     entry.Author,
		Repo:       entry.Repo,
		Session:    sess,
		At:         entry.CreatedAt,
		Scope:      &sc,
		Title:      entry.Title,
		Importance: &imp,
	})
	return nil
}

func (h *fakeMemoryHost) MemoryRewriteAgentNotes(_ context.Context, agent string, entries []storetypes.NewMemory) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	kept := h.rows[:0]
	for _, r := range h.rows {
		if r.Agent == agent && r.Kind == protocol.MemoryKindNote && r.Author != protocol.ActorKindUser {
			continue
		}
		kept = append(kept, r)
	}
	h.rows = kept
	for _, e := range entries {
		sc := e.Scope
		imp := e.Importance
		h.rows = append(h.rows, protocol.Memory{
			Id:         e.ID,
			Agent:      e.Agent,
			Kind:       e.Kind,
			Text:       e.Body,
			Author:     e.Author,
			At:         e.CreatedAt,
			Scope:      &sc,
			Importance: &imp,
		})
	}
	return len(entries), nil
}

func (h *fakeMemoryHost) MemoryDelete(_ context.Context, agent, id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	kept := h.rows[:0]
	for _, r := range h.rows {
		if r.Agent == agent && r.Id == id {
			continue
		}
		kept = append(kept, r)
	}
	h.rows = kept
	return nil
}

func (h *fakeMemoryHost) MemoryRecordRecalled(_ context.Context, ids []string, at int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.recalled = append(h.recalled, ids...)
	for i := range h.rows {
		for _, id := range ids {
			if h.rows[i].Id == id {
				h.rows[i].Recalled++
				v := at
				h.rows[i].RecalledAt = &v
			}
		}
	}
	return nil
}

func (h *fakeMemoryHost) MemoryKeepIssueRun(_ context.Context, agent string, entry *storetypes.NewMemory, nextForgotten ForgetSelector) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if entry != nil {
		sc := entry.Scope
		h.rows = append(h.rows, protocol.Memory{
			Id:     entry.ID,
			Agent:  entry.Agent,
			Kind:   entry.Kind,
			Text:   entry.Body,
			Author: entry.Author,
			Repo:   entry.Repo,
			At:     entry.CreatedAt,
			Scope:  &sc,
		})
	}
	var agentRows []protocol.Memory
	for _, r := range h.rows {
		if r.Agent == agent && r.ReplacedBy == nil {
			agentRows = append(agentRows, r)
		}
	}
	drop := make(map[string]struct{})
	for _, id := range nextForgotten(agentRows) {
		drop[id] = struct{}{}
	}
	kept := h.rows[:0]
	for _, r := range h.rows {
		if _, ok := drop[r.Id]; !ok {
			kept = append(kept, r)
		}
	}
	h.rows = kept
	return nil
}

func (h *fakeMemoryHost) IssueIDForSession(_ context.Context, _ string) (*string, error) {
	return nil, nil
}

func TestMemoryServiceWriteRecallCarriedPortAndSearch(t *testing.T) {
	ctx := context.Background()
	host := &fakeMemoryHost{now: 1000}
	svc := Open(host)

	port := svc.Port(ctx, "backend", ByOrchestratorAuthor())
	defer port.Close()

	// Write a farm-wide profile and verify live CarriedPort refreshes automatically.
	title := "CI 规则"
	if _, apiErr := svc.WriteProfile(ctx, &title, "永远跑 go test -race", 90, ByUserAuthor()); apiErr != nil {
		t.Fatalf("WriteProfile: %v", apiErr)
	}
	if !strings.Contains(port.Prompt(), "永远跑 go test -race") {
		t.Fatalf("expected CarriedPort prompt refresh, got %q", port.Prompt())
	}

	// Agent write redacts secrets; user write stays intact.
	item, apiErr := svc.Write(ctx, Note{
		Agent: "backend",
		Text:  "不要泄露 api_key=sk-1234567890abcdef1234",
		Repo:  "vibevalley",
		By:    BySessionAuthor("w1"),
	})
	if apiErr != nil {
		t.Fatalf("Write: %v", apiErr)
	}
	if strings.Contains(item.Text, "sk-1234567890") || !strings.Contains(item.Text, "[redacted]") {
		t.Fatalf("expected secret redaction, got %q", item.Text)
	}

	// Recall includes both farm profile and repo note.
	recalled := svc.RecalledText(ctx, "backend", nil, "vibevalley", "go test api_key")
	if !strings.Contains(recalled, "CI 规则") || !strings.Contains(recalled, "不要泄露") {
		t.Fatalf("unexpected recalled text: %q", recalled)
	}

	// Rewrite preserves user notes while replacing agent notes.
	if _, apiErr := svc.Write(ctx, Note{Agent: "backend", Text: "用户偏好：中文回复", By: ByUserAuthor()}); apiErr != nil {
		t.Fatal(apiErr)
	}
	n, err := port.Rewrite(ctx, "- 用户交代：用户偏好：中文回复\n- 新的 Agent 笔记")
	if err != nil || n != 1 {
		t.Fatalf("Rewrite: n=%d err=%v", n, err)
	}
	searchRes := svc.SearchMemories(ctx, "backend", "vibevalley", "新的 Agent", 10)
	if len(searchRes.Found) != 1 {
		t.Fatalf("expected 1 search result, got %d", len(searchRes.Found))
	}
	if txt := FoundText(&searchRes, "backend", "vibevalley", "新的 Agent"); !strings.Contains(txt, "新的 Agent 笔记") {
		t.Fatalf("unexpected FoundText: %q", txt)
	}
}
