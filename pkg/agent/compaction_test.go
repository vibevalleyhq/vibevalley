package agent

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

type mockModel struct {
	mu    sync.Mutex
	reply string
	seen  []ai.ChatRequest
}

func (m *mockModel) Complete(_ context.Context, req *ai.ChatRequest, on func(ai.Delta)) (*ai.Completion, error) {
	m.mu.Lock()
	m.seen = append(m.seen, req.Clone())
	reply := m.reply
	m.mu.Unlock()
	if on != nil {
		on(ai.TextDelta(reply))
	}
	return &ai.Completion{
		Message: ai.AssistantMessage(reply),
		Finish:  ai.StopReason(),
		Usage:   ai.Usage{Input: 100, Output: 30},
	}, nil
}

func TestCJKAwareTokenEstimation(t *testing.T) {
	if got := estimateStrTokens("abcdefgh"); got != 2 {
		t.Fatalf("EstimateStrTokens(abcdefgh) = %d, want 2", got)
	}
	if got := estimateStrTokens("你好世界测试"); got != 4 {
		t.Fatalf("EstimateStrTokens(CJK6) = %d, want 4", got)
	}
	entries := []durable.Entry{{
		ConversationID: "c",
		Seq:            1,
		Kind:           "pi.user",
		Payload:        json.RawMessage(`{"text":"你好世界测试"}`),
	}}
	if got := estimateTokens(entries); got <= 16 {
		t.Fatalf("EstimateTokens = %d, want > 16", got)
	}
}

func TestExtractFileOpsAndMerge(t *testing.T) {
	entries := []durable.Entry{
		{
			ConversationID: "c",
			Seq:            1,
			Kind:           "pi.compaction",
			Payload:        json.RawMessage(`{"summary":"## Goal\nkeep\n\n<file_ops>\nread:\n- old.rs\nmodified:\n- prev.rs\n</file_ops>","fileOps":{"read":["extra.rs"],"modified":[]}}`),
		},
		{
			ConversationID: "c",
			Seq:            2,
			Kind:           "pi.assistant",
			Payload: json.RawMessage(`{"toolCalls":[
				{"id":"1","toolName":"read","argsJson":{"path":"src/lib.rs"}},
				{"id":"2","toolName":"grep","argsJson":{"path":"src/"}},
				{"id":"3","toolName":"find","argsJson":{"path":"crates/"}},
				{"id":"4","toolName":"write","argsJson":{"path":"src/new.rs"}},
				{"id":"5","toolName":"edit","rawArguments":"{\"path\":\"src/lib.rs\"}"}
			]}`),
		},
	}
	ops := extractFileOps(entries)
	wantRead := []string{"crates/", "extra.rs", "old.rs", "src/", "src/lib.rs"}
	wantMod := []string{"prev.rs", "src/lib.rs", "src/new.rs"}
	if !reflect.DeepEqual(ops.Read, wantRead) {
		t.Fatalf("Read = %v, want %v", ops.Read, wantRead)
	}
	if !reflect.DeepEqual(ops.Modified, wantMod) {
		t.Fatalf("Modified = %v, want %v", ops.Modified, wantMod)
	}
}

func TestLlmSummarizerFormatsSummaryAndFileOps(t *testing.T) {
	model := &mockModel{reply: "## Goal\nShip compaction\n## Decisions\nUse SQLite"}
	s := &llmSummarizer{Client: model, Model: "deepseek-flash"}
	var ops intFileOps
	ops.AddRead("a.rs")
	ops.AddModified("b.rs")
	entries := []durable.Entry{{
		ConversationID: "c",
		Seq:            1,
		Kind:           "pi.user",
		Payload:        json.RawMessage(`{"text":"compact please"}`),
	}}
	out, err := s.Summarize(context.Background(), LevelManual, entries, &ops)
	if err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	for _, want := range []string{"## Goal", "<file_ops>", "- a.rs", "- b.rs"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output missing %q: %s", want, out)
		}
	}
	if renderFileOps(&intFileOps{}) != "" {
		t.Fatalf("empty RenderFileOps should be empty")
	}
}

func TestCompactorPersistsSummaryAndChecksBaseHead(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open sqlite memory: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	err = store.Write(ctx, func(tx *durable.Tx) error {
		if _, err := tx.CreateConversation("conv", "deepseek-flash"); err != nil {
			return err
		}
		if _, err := tx.AppendEntry("conv", "pi.user", json.RawMessage(`{"text":"first"}`)); err != nil {
			return err
		}
		if _, err := tx.AppendEntry("conv", "pi.assistant", json.RawMessage(`{"text":"checking","toolCalls":[{"id":"t1","toolName":"read","argsJson":{"path":"Cargo.toml"}},{"id":"t2","toolName":"edit","argsJson":{"path":"src/lib.rs"}}]}`)); err != nil {
			return err
		}
		if _, err := tx.AppendEntry("conv", "pi.user", json.RawMessage(`{"text":"second"}`)); err != nil {
			return err
		}
		_, err := tx.AppendEntry("conv", "pi.user", json.RawMessage(`{"text":"third"}`))
		return err
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	model := &mockModel{reply: "## Goal\nTest\n## Decisions\nNone\n## Progress\nDone\n## Remaining\nMore\n## User Constraints\nKeep tests"}
	compactor := withLLM(store, model, "deepseek-flash")
	compactor.KeepRecent = 2
	entry, err := compactor.Compact(ctx, "conv", LevelManual, nil)
	if err != nil || entry == nil {
		t.Fatalf("Compact: entry=%v err=%v", entry, err)
	}
	var p struct {
		Summary string `json:"summary"`
	}
	if err := json.Unmarshal(entry.Payload, &p); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if entry.Kind != "pi.compaction" || !strings.Contains(p.Summary, "<file_ops>") {
		t.Fatalf("unexpected entry: %+v", entry)
	}

	var doc *durable.Document
	if err := store.Read(ctx, func(r *durable.Read) error {
		doc, err = r.Document(durable.ConversationScope, "conv", "pi.file_ops")
		return err
	}); err != nil || doc == nil {
		t.Fatalf("read pi.file_ops: doc=%v err=%v", doc, err)
	}
	var gotOps intFileOps
	if err := json.Unmarshal(doc.State, &gotOps); err != nil {
		t.Fatalf("unmarshal file_ops: %v", err)
	}
	if !reflect.DeepEqual(gotOps.Read, []string{"Cargo.toml"}) || !reflect.DeepEqual(gotOps.Modified, []string{"src/lib.rs"}) {
		t.Fatalf("gotOps = %+v", gotOps)
	}

	// Overflow compaction keeps at most 1 recent entry and merges prior file_ops.
	if err := store.Write(ctx, func(tx *durable.Tx) error {
		if _, err := tx.AppendEntry("conv", "pi.assistant", json.RawMessage(`{"toolCalls":[{"id":"t3","toolName":"write","argsJson":{"path":"src/new.rs"}}]}`)); err != nil {
			return err
		}
		_, err := tx.AppendEntry("conv", "pi.user", json.RawMessage(`{"text":"latest"}`))
		return err
	}); err != nil {
		t.Fatalf("append: %v", err)
	}
	overflow, err := compactor.Compact(ctx, "conv", LevelOverflow, nil)
	if err != nil || overflow == nil {
		t.Fatalf("overflow compact: %v %v", overflow, err)
	}
	if !strings.Contains(string(overflow.Payload), "Cargo.toml") || !strings.Contains(string(overflow.Payload), "src/new.rs") {
		t.Fatalf("overflow payload missing merged file_ops: %s", string(overflow.Payload))
	}
	var visible []durable.Entry
	if err := store.Read(ctx, func(r *durable.Read) error {
		visible, err = r.VisibleEntries("conv")
		return err
	}); err != nil {
		t.Fatalf("visible: %v", err)
	}
	if len(visible) != 2 {
		t.Fatalf("visible len = %d, want 2", len(visible))
	}

	// Subsequent hard compaction via BeforeRequest preserves prior file_ops.
	compactor.HardTokens = 1
	compactor.KeepRecent = 0
	if err := compactor.BeforeRequest(ctx, "conv"); err != nil {
		t.Fatalf("BeforeRequest hard: %v", err)
	}
	if err := store.Read(ctx, func(r *durable.Read) error {
		doc, err = r.Document(durable.ConversationScope, "conv", "pi.file_ops")
		return err
	}); err != nil || doc == nil {
		t.Fatalf("read pi.file_ops 2: %v %v", doc, err)
	}
	var gotOps2 intFileOps
	if err := json.Unmarshal(doc.State, &gotOps2); err != nil {
		t.Fatalf("unmarshal file_ops 2: %v", err)
	}
	if !reflect.DeepEqual(gotOps2.Read, []string{"Cargo.toml"}) || !reflect.DeepEqual(gotOps2.Modified, []string{"src/lib.rs", "src/new.rs"}) {
		t.Fatalf("gotOps2 = %+v", gotOps2)
	}

	// Stale base_head returns nil.
	if err := store.Write(ctx, func(tx *durable.Tx) error {
		if _, err := tx.AppendEntry("conv", "pi.user", json.RawMessage(`{"text":"after"}`)); err != nil {
			return err
		}
		conv, err := tx.Conversation("conv")
		if err != nil {
			return err
		}
		stale, err := tx.Compact("conv", durable.Compaction{
			Level:      "manual",
			BaseHead:   conv.HeadSeq - 1,
			From:       conv.HeadSeq,
			Cut:        conv.NextSeq - 1,
			Summary:    "stale",
			TokenCount: 1,
		})
		if err != nil {
			return err
		}
		if stale != nil {
			t.Fatalf("expected nil for stale base_head, got %+v", stale)
		}
		return nil
	}); err != nil {
		t.Fatalf("stale test: %v", err)
	}
}
