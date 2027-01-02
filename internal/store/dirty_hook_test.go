package store

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
)

func TestStoreOnDomainDirtyFiresOnCommitAndSkipsRollback(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)

	var mu sync.Mutex
	var gotMask protocol.SliceMask
	var gotStamps []protocol.DomainStampKind
	st.SetOnDomainDirty(func(mask protocol.SliceMask, stamps []protocol.DomainStampKind) {
		mu.Lock()
		gotMask |= mask
		gotStamps = append(gotStamps, stamps...)
		mu.Unlock()
	})
	reset := func() (protocol.SliceMask, []protocol.DomainStampKind) {
		mu.Lock()
		m := gotMask
		s := append([]protocol.DomainStampKind(nil), gotStamps...)
		gotMask = 0
		gotStamps = nil
		mu.Unlock()
		return m, s
	}

	// Rolled-back WriteTx must NOT fire OnDomainDirty or DomainStamps.
	issRB := protocol.Issue{Id: "iss-rb", Number: 1, Title: "rollback test", Status: protocol.IssueStatusTodo, Priority: protocol.PriorityMedium, Deliver: protocol.DeliverableChange, CreatedAt: 1000}
	seedTestIssue(t, st, &issRB)
	reset()
	err := st.WriteTx(ctx, protocol.SliceMaskBoard, []protocol.DomainStampKind{protocol.StampIssues}, func(tx *Tx) error {
		if err := st.Issue.PutInTx(ctx, tx, &issRB); err != nil {
			return err
		}
		return errors.New("abort")
	})
	if err == nil {
		t.Fatal("expected rollback error")
	}
	if m, s := reset(); m != 0 || len(s) != 0 {
		t.Fatalf("expected 0 dirty mask and 0 stamps on rollback, got mask=%v stamps=%v", m, s)
	}

	// WriteTxRetry fires OnDomainDirty strictly ONCE on winning attempt.
	attempts := 0
	err = st.WriteTxRetry(ctx, protocol.SliceMaskOps, []protocol.DomainStampKind{protocol.StampProjects}, func(tx *Tx) error {
		attempts++
		if attempts == 1 {
			return &db.RevisionConflictError{Table: "cron", ID: "c1", Expected: 1}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WriteTxRetry: %v", err)
	}
	if attempts != 2 {
		t.Fatalf("expected 2 retry attempts, got %d", attempts)
	}
	if m, s := reset(); m != protocol.SliceMaskOps || len(s) != 1 || s[0] != protocol.StampProjects {
		t.Fatalf("expected single (SliceMaskOps, [StampProjects]) on retry commit, got mask=%v stamps=%v", m, s)
	}

	// Committed Issue.Put fires SliceMaskBoard + StampIssues.
	iss := protocol.Issue{Id: "iss-ok", Number: 2, Title: "commit test", Status: protocol.IssueStatusTodo, Priority: protocol.PriorityMedium, Deliver: protocol.DeliverableChange, CreatedAt: 1000}
	seedTestIssue(t, st, &iss)
	reset()
	if err := st.Issue.Put(ctx, &iss); err != nil {
		t.Fatalf("Issue.Put: %v", err)
	}
	if m, s := reset(); m&protocol.SliceMaskBoard == 0 || !slices.Contains(s, protocol.StampIssues) {
		t.Fatalf("expected (SliceMaskBoard, StampIssues) after Issue.Put, got mask=%v stamps=%v", m, s)
	}

	// Committed Project.Upsert fires SliceMaskSessions|SliceMaskOps + StampProjects.
	if err := st.Project.Upsert(ctx, protocol.Project{Id: "proj-1", Name: "Alpha", CreatedAt: 1000, UpdatedAt: 1000}); err != nil {
		t.Fatalf("Project.Upsert: %v", err)
	}
	if m, s := reset(); m&(protocol.SliceMaskSessions|protocol.SliceMaskOps) != (protocol.SliceMaskSessions|protocol.SliceMaskOps) || !slices.Contains(s, protocol.StampProjects) {
		t.Fatalf("expected (SliceMaskSessions|SliceMaskOps, StampProjects) after Project.Upsert, got mask=%v stamps=%v", m, s)
	}

	// Committed Session.Put fires SliceMaskSessions.
	sess := protocol.Session{
		Id:         "sess-dirty-1",
		Controller: protocol.SessionControllerUser,
		Name:       "s",
		Runtime:    "vivian",
		Policy:     protocol.ExecutionPolicySandboxDir(),
		HiredAt:    1000,
		Phase:      protocol.NewPhaseResting(),
	}
	if err := st.Session.Put(ctx, &sess, false); err != nil {
		t.Fatalf("Session.Put: %v", err)
	}
	if m, _ := reset(); m&protocol.SliceMaskSessions == 0 {
		t.Fatalf("expected SliceMaskSessions after Session.Put, got %v", m)
	}

	// Committed Memory.InsertSuperseding fires SliceMaskOps + StampMemory.
	if _, err := st.Memory.InsertSuperseding(ctx, NewMemory{
		ID: "mem-dirty-1", Agent: "vivian", Kind: protocol.MemoryKindNote, Scope: "agent",
		Body: "hello", Author: protocol.ActorKindUser, Importance: 3, CreatedAt: 1000,
	}, nil); err != nil {
		t.Fatalf("Memory.InsertSuperseding: %v", err)
	}
	if m, s := reset(); m&protocol.SliceMaskOps == 0 || !slices.Contains(s, protocol.StampMemory) {
		t.Fatalf("expected (SliceMaskOps, StampMemory), got mask=%v stamps=%v", m, s)
	}

	// Committed Connector.Connect fires SliceMaskOps|SliceMaskCollab + StampConnectors.
	if err := st.Connector.Connect(ctx, protocol.ConnectorIDWeixin, "{}", "u1", nil, 1000, "retired"); err != nil {
		t.Fatalf("Connector.Connect: %v", err)
	}
	if m, s := reset(); m&(protocol.SliceMaskOps|protocol.SliceMaskCollab) != (protocol.SliceMaskOps|protocol.SliceMaskCollab) || !slices.Contains(s, protocol.StampConnectors) {
		t.Fatalf("expected (SliceMaskOps|SliceMaskCollab, StampConnectors), got mask=%v stamps=%v", m, s)
	}

	// Committed Media.SaveJob fires SliceMaskOps + StampMedia.
	if err := st.Media.SaveJob(ctx, protocol.MediaJobRow{Id: "mj-1", Kind: "image", Phase: "queued", Data: "{}", CreatedAt: 1000, UpdatedAt: 1000}); err != nil {
		t.Fatalf("Media.SaveJob: %v", err)
	}
	if m, s := reset(); m&protocol.SliceMaskOps == 0 || !slices.Contains(s, protocol.StampMedia) {
		t.Fatalf("expected (SliceMaskOps, StampMedia), got mask=%v stamps=%v", m, s)
	}

	// Committed Channel.CreateChannel fires SliceMaskCollab + StampChannels.
	if err := st.Channel.CreateChannel(ctx, NewChannel{ID: "ch-dirty-1", Name: "general", At: 1000}); err != nil {
		t.Fatalf("Channel.CreateChannel: %v", err)
	}
	if m, s := reset(); m&protocol.SliceMaskCollab == 0 || !slices.Contains(s, protocol.StampChannels) {
		t.Fatalf("expected (SliceMaskCollab, StampChannels), got mask=%v stamps=%v", m, s)
	}

	// Multi-mutation WriteTx deduplicates repeated stamps across *InTx helpers to a single increment.
	if err := st.WriteTx(ctx, protocol.SliceMaskCollab, []protocol.DomainStampKind{protocol.StampChannels}, func(tx *Tx) error {
		n := "renamed-ch"
		if err := st.Channel.RenameChannelInTx(ctx, tx, "ch-dirty-1", &n); err != nil {
			return err
		}
		cat := "ops"
		return st.Channel.SetCategoryInTx(ctx, tx, "ch-dirty-1", &cat)
	}); err != nil {
		t.Fatalf("multi-mutation WriteTx: %v", err)
	}
	if m, s := reset(); m&protocol.SliceMaskCollab == 0 || len(s) != 1 || s[0] != protocol.StampChannels {
		t.Fatalf("expected deduplicated single StampChannels, got mask=%v stamps=%v", m, s)
	}

	// KV.Put / KV.Delete without dirty args emit nothing; PutDirty / DeleteDirty fire on commit.
	if err := st.KV.Put(ctx, "silent", "k1", `{}`, 1000); err != nil {
		t.Fatalf("KV.Put: %v", err)
	}
	if err := st.KV.Delete(ctx, "silent", "k1"); err != nil {
		t.Fatalf("KV.Delete: %v", err)
	}
	if m, s := reset(); m != 0 || len(s) != 0 {
		t.Fatalf("expected silent KV.Put/Delete, got mask=%v stamps=%v", m, s)
	}
	if err := st.KV.PutDirty(ctx, "game", "ledger", `{"coins":1}`, 1000, protocol.SliceMaskFarm, protocol.StampRepos); err != nil {
		t.Fatalf("KV.PutDirty: %v", err)
	}
	if m, s := reset(); m != protocol.SliceMaskFarm || len(s) != 1 || s[0] != protocol.StampRepos {
		t.Fatalf("expected (SliceMaskFarm, [StampRepos]) after KV.PutDirty, got mask=%v stamps=%v", m, s)
	}
	if err := st.KV.DeleteDirty(ctx, "game", "ledger", 0, protocol.StampAgents); err != nil {
		t.Fatalf("KV.DeleteDirty: %v", err)
	}
	if m, s := reset(); m != 0 || len(s) != 1 || s[0] != protocol.StampAgents {
		t.Fatalf("expected (0, [StampAgents]) after KV.DeleteDirty, got mask=%v stamps=%v", m, s)
	}
}
