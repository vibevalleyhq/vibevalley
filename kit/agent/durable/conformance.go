package durable

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/kit/core"
)

const conformanceWait = 5 * time.Second

// StoreFactory constructs a fresh Store instance for conformance testing.
type StoreFactory func(t testing.TB) (*Store, error)

// RunConformanceSuite verifies a StorageBackend implementation against VibeValley's
// full durable semantics: conversations/forks/compaction/reset, documents/revs/alerts,
// atomic rollback & concurrency, submissions & settle wakeup, tasks/signals/scheduler
// wait modes & circuit breaker, and QuerySpec/CursorPage/UUIDv7 conformance.
func RunConformanceSuite(t testing.TB, factory StoreFactory) {
	t.Helper()

	mustStore := func() *Store {
		t.Helper()
		s, err := factory(t)
		if err != nil {
			t.Fatalf("create store: %v", err)
		}
		return s
	}

	testConversationsForksCompactionAndReset(t, mustStore())
	testDocumentsRevsOrderingAndAlert(t, mustStore())
	testAtomicRollbackAndConcurrency(t, mustStore())
	testSubmissionsAndSettleWakeup(t, mustStore())
	testTasksSignalsAndScheduler(t, mustStore())
	RunQuerySpecConformance(t, mustStore())
}

// RunReopenConformance verifies durable persistence and recovery across close + reopen.
func RunReopenConformance(t testing.TB, open StoreFactory) {
	t.Helper()
	ctx := context.Background()

	store, err := open(t)
	if err != nil {
		t.Fatalf("open initial store: %v", err)
	}
	var subID string
	if err := store.Write(ctx, func(tx *Tx) error {
		if _, err := tx.CreateConversation("root", "deepseek-flash"); err != nil {
			return err
		}
		for n := 1; n <= 5; n++ {
			if _, err := tx.AppendEntry("root", "pi.user", json.RawMessage(fmt.Sprintf(`{"n":%d}`, n))); err != nil {
				return err
			}
		}
		if _, err := tx.ForkConversation("root", "branch", "", "", 3); err != nil {
			return err
		}
		if _, err := tx.AppendEntry("branch", "pi.user", json.RawMessage(`{"branch":true}`)); err != nil {
			return err
		}
		if _, err := tx.PutDocument(ConversationScope, "root", "pi.agent", json.RawMessage(`{"model":"deepseek-flash"}`)); err != nil {
			return err
		}
		if _, err := tx.Compact("root", Compaction{
			Level:      "hard",
			BaseHead:   1,
			From:       1,
			Cut:        3,
			Summary:    "sum 1..3",
			TokenCount: 50,
		}); err != nil {
			return err
		}
		sub, _, err := tx.Submit("root", "req-reopen", "prompt", json.RawMessage(`{"text":"hi"}`), "parked-task")
		if err != nil {
			return err
		}
		subID = sub.ID
		task := NewTask("reopen", "park")
		task.ID = "parked-task"
		task.ConversationID = "root"
		task.Status = TaskSleeping
		task.WaitSignalName = "wake"
		_, _, err = tx.CreateTask(task)
		return err
	}); err != nil {
		t.Fatalf("seed reopen store: %v", err)
	}
	if err := store.Close(ctx); err != nil {
		t.Fatalf("close initial store: %v", err)
	}

	reopened, err := open(t)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = reopened.Close(ctx) }()

	if err := reopened.Read(ctx, func(r *Read) error {
		rootVis, err := r.VisibleEntries("root")
		if err != nil {
			return err
		}
		gotSeqs := make([]int64, len(rootVis))
		for i, e := range rootVis {
			gotSeqs[i] = e.Seq
		}
		if !slices.Equal(gotSeqs, []int64{6, 4, 5}) {
			t.Fatalf("root visible seqs = %v, want [6 4 5]", gotSeqs)
		}
		branchVis, err := r.VisibleEntries("branch")
		if err != nil {
			return err
		}
		if len(branchVis) != 4 {
			t.Fatalf("branch visible len = %d, want 4", len(branchVis))
		}
		if string(branchVis[3].Payload) != `{"branch":true}` {
			t.Fatalf("branch[3] payload = %s", string(branchVis[3].Payload))
		}
		doc, err := r.Document(ConversationScope, "root", "pi.agent")
		if err != nil || doc == nil {
			t.Fatalf("read pi.agent doc: %v (%v)", doc, err)
		}
		if string(doc.State) != `{"model":"deepseek-flash"}` {
			t.Fatalf("pi.agent state = %s", string(doc.State))
		}
		sub, err := r.Submission(subID)
		if err != nil {
			return err
		}
		if sub.RequestID != "req-reopen" {
			t.Fatalf("submission requestId = %q, want req-reopen", sub.RequestID)
		}
		return nil
	}); err != nil {
		t.Fatalf("verify reopened store: %v", err)
	}

	sched := NewScheduler(reopened, 1)
	defer sched.Close(ctx)
	sched.Register("reopen", "park", func(_ context.Context, tc *TaskContext) (Transition, error) {
		if tc.Signal == nil {
			return Fail("missing wake signal"), nil
		}
		return Complete(tc.Signal.Payload), nil
	})
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}
	if _, _, err := sched.SendSignal(ctx, "parked-task", "wake", "k1", json.RawMessage(`{"ok":true}`)); err != nil {
		t.Fatalf("send wake signal: %v", err)
	}
	done, err := sched.WaitTask(ctx, "parked-task", conformanceWait)
	if err != nil {
		t.Fatalf("wait parked-task: %v", err)
	}
	if string(done.Result) != `{"ok":true}` {
		t.Fatalf("parked-task result = %s, want {\"ok\":true}", string(done.Result))
	}
}

// RunQuerySpecConformance verifies unified UUID v7 ID generation and QuerySpec / CursorPage
// filtering, deterministic sorting, cursor pagination, and validation errors on any Store backend.
func RunQuerySpecConformance(t testing.TB, store *Store) {
	t.Helper()
	ctx := context.Background()
	defer func() { _ = store.Close(ctx) }()

	beforeMS := NowMS()
	var convIDs, taskIDs, subIDs, sigIDs []string

	if err := store.Write(ctx, func(tx *Tx) error {
		for _, provider := range []string{"deepseek-flash", "deepseek-pro", "deepseek-flash"} {
			c, err := tx.CreateConversation("", provider)
			if err != nil {
				return err
			}
			convIDs = append(convIDs, c.ID)
		}
		fork, err := tx.ForkConversation(convIDs[0], "", "owner-1", "", 0)
		if err != nil {
			return err
		}
		convIDs = append(convIDs, fork.ID)

		for idx := 1; idx <= 5; idx++ {
			kind := "pi.user"
			if idx%2 == 0 {
				kind = "pi.assistant"
			}
			if _, err := tx.AppendEntry(convIDs[0], kind, json.RawMessage(fmt.Sprintf(`{"idx":%d}`, idx))); err != nil {
				return err
			}
		}

		if _, err := tx.PutDocument(ConversationScope, convIDs[0], "alpha", json.RawMessage(`{"n":1}`)); err != nil {
			return err
		}
		if _, err := tx.PutDocument(ConversationScope, convIDs[0], "beta", json.RawMessage(`{"n":2}`)); err != nil {
			return err
		}
		if _, err := tx.PutDocument(ConversationScope, convIDs[1], "alpha", json.RawMessage(`{"n":3}`)); err != nil {
			return err
		}
		if _, err := tx.PutDocument(ConversationScope, convIDs[0], "alpha", json.RawMessage(`{"n":4}`)); err != nil {
			return err
		}

		type taskSpec struct {
			kind        string
			status      TaskStatus
			isModelTask bool
			createdAtMS int64
			owner       string
		}
		specs := []taskSpec{
			{"agent", TaskPending, true, 1000, "owner-a"},
			{"agent", TaskRunning, false, 1000, "owner-a"},
			{"tool", TaskSleeping, false, 2000, "owner-b"},
			{"agent", TaskTerminal, true, 2000, "owner-a"},
			{"tool", TaskPending, false, 3000, "owner-b"},
		}
		for _, sp := range specs {
			task := NewTask(sp.kind, "run")
			task.ID = "" // force store-side ID generation
			task.ConversationID = convIDs[0]
			task.OwnerTaskID = sp.owner
			task.Status = sp.status
			task.IsModelTask = sp.isModelTask
			task.CreatedAtMS = sp.createdAtMS
			saved, dup, err := tx.CreateTask(task)
			if err != nil {
				return err
			}
			if dup {
				t.Fatalf("unexpected task dedup")
			}
			taskIDs = append(taskIDs, saved.ID)
		}

		for i := 0; i < 3; i++ {
			sub, dup, err := tx.Submit(convIDs[0], fmt.Sprintf("req-%d", i), "prompt", json.RawMessage(fmt.Sprintf(`{"i":%d}`, i)), "")
			if err != nil {
				return err
			}
			if dup {
				t.Fatalf("unexpected sub dedup")
			}
			if i == 1 {
				if _, err := tx.SetSubmissionStatus(sub.ID, SubmissionPlaced); err != nil {
					return err
				}
			}
			subIDs = append(subIDs, sub.ID)
		}

		for i := 0; i < 3; i++ {
			sig, dup, err := tx.SendSignal(taskIDs[0], "wake", fmt.Sprintf("k-%d", i), json.RawMessage(fmt.Sprintf(`{"i":%d}`, i)))
			if err != nil {
				return err
			}
			if dup {
				t.Fatalf("unexpected signal dedup")
			}
			sigIDs = append(sigIDs, sig.ID)
		}
		consumed, err := tx.ConsumeFirstSignal(taskIDs[0], "wake")
		if err != nil {
			return err
		}
		if consumed == nil || consumed.ID != sigIDs[0] {
			t.Fatalf("consumed signal = %v, want %s", consumed, sigIDs[0])
		}
		return nil
	}); err != nil {
		t.Fatalf("seed query spec: %v", err)
	}
	afterMS := NowMS()

	for _, group := range [][]string{convIDs, taskIDs, subIDs, sigIDs} {
		for i := 1; i < len(group); i++ {
			if !(group[i-1] < group[i]) {
				t.Fatalf("expected strictly monotonic UUID v7s: %s < %s", group[i-1], group[i])
			}
		}
		for _, id := range group {
			if len(id) != 36 {
				t.Fatalf("expected 36-char UUID v7, got %q", id)
			}
			if id != strings.ToLower(id) {
				t.Fatalf("expected lowercase UUID v7, got %q", id)
			}
			ts, ok := V7TimestampMS(id)
			if !ok {
				t.Fatalf("invalid UUID v7 timestamp for %q", id)
			}
			if ts < beforeMS || ts > afterMS {
				t.Fatalf("timestamp %d not in [%d, %d]", ts, beforeMS, afterMS)
			}
		}
	}

	if err := store.Read(ctx, func(r *Read) error {
		// Filtering: eq, ne, in, bool, range
		modelTasks, err := r.QueryTasks(NewQuerySpec().
			WhereEq("conversation_id", TextFilter(convIDs[0])).
			WhereEq("is_model_task", BoolFilter(true)).
			OrderByCol("id", SortAsc))
		if err != nil {
			return err
		}
		if modelTasks.HasMore || modelTasks.NextCursor != nil {
			t.Fatalf("expected single page, got hasMore=%v cursor=%v", modelTasks.HasMore, modelTasks.NextCursor)
		}
		if got := taskIDSlice(modelTasks.Items); !slices.Equal(got, []string{taskIDs[0], taskIDs[3]}) {
			t.Fatalf("modelTasks = %v, want [%s %s]", got, taskIDs[0], taskIDs[3])
		}

		inStatuses, err := r.QueryTasks(NewQuerySpec().
			WhereInStrings("status", []string{"pending", "sleeping"}).
			WhereNe("owner_task_id", TextFilter("owner-z")).
			OrderByCol("created_at_ms", SortAsc))
		if err != nil {
			return err
		}
		if got := taskIDSlice(inStatuses.Items); !slices.Equal(got, []string{taskIDs[0], taskIDs[2], taskIDs[4]}) {
			t.Fatalf("inStatuses = %v, want [%s %s %s]", got, taskIDs[0], taskIDs[2], taskIDs[4])
		}

		// Empty IN list yields empty page on every backend.
		emptyIn, err := r.QueryTasks(NewQuerySpec().WhereInStrings("status", []string{}))
		if err != nil {
			return err
		}
		if len(emptyIn.Items) != 0 || emptyIn.HasMore {
			t.Fatalf("empty IN should yield empty page, got len=%d hasMore=%v", len(emptyIn.Items), emptyIn.HasMore)
		}

		// Multi-column cursor pagination with timestamp ties (created_at_ms DESC, id DESC).
		var collectedDesc []string
		var cursor *string
		for {
			spec := NewQuerySpec().
				WhereEq("conversation_id", TextFilter(convIDs[0])).
				OrderByCol("created_at_ms", SortDesc).
				WithLimit(2)
			if cursor != nil {
				spec = spec.WithCursor(*cursor)
			}
			page, err := r.QueryTasks(spec)
			if err != nil {
				return err
			}
			collectedDesc = append(collectedDesc, taskIDSlice(page.Items)...)
			if !page.HasMore {
				if page.NextCursor != nil {
					t.Fatalf("expected nil cursor on final page")
				}
				break
			}
			if page.NextCursor == nil {
				t.Fatalf("expected non-nil cursor when hasMore=true")
			}
			cursor = page.NextCursor
		}
		wantDesc := []string{taskIDs[4], taskIDs[3], taskIDs[2], taskIDs[1], taskIDs[0]}
		if !slices.Equal(collectedDesc, wantDesc) {
			t.Fatalf("collectedDesc = %v, want %v", collectedDesc, wantDesc)
		}

		// Single-column cursor pagination on id ASC (fast SQL keyset path).
		var collectedAsc []string
		cursor = nil
		for {
			spec := NewQuerySpec().OrderByCol("id", SortAsc).WithLimit(2)
			if cursor != nil {
				spec = spec.WithCursor(*cursor)
			}
			page, err := r.QueryTasks(spec)
			if err != nil {
				return err
			}
			collectedAsc = append(collectedAsc, taskIDSlice(page.Items)...)
			if !page.HasMore {
				if page.NextCursor != nil {
					t.Fatalf("expected nil cursor on final asc page")
				}
				break
			}
			cursor = page.NextCursor
		}
		if !slices.Equal(collectedAsc, taskIDs) {
			t.Fatalf("collectedAsc = %v, want %v", collectedAsc, taskIDs)
		}

		// limit(0) and offset without limit
		zero, err := r.QueryTasks(NewQuerySpec().WithLimit(0))
		if err != nil {
			return err
		}
		if len(zero.Items) != 0 || !zero.HasMore || zero.NextCursor != nil {
			t.Fatalf("limit(0) = %+v", zero)
		}
		offsetOnly, err := r.QueryTasks(NewQuerySpec().OrderByCol("id", SortAsc).WithOffset(3))
		if err != nil {
			return err
		}
		if got := taskIDSlice(offsetOnly.Items); !slices.Equal(got, []string{taskIDs[3], taskIDs[4]}) {
			t.Fatalf("offsetOnly = %v, want [%s %s]", got, taskIDs[3], taskIDs[4])
		}

		// Entries, documents, submissions, signals, conversations queries
		entryPage1, err := r.QueryEntries(NewQuerySpec().
			WhereEq("conversation_id", TextFilter(convIDs[0])).
			WhereEq("kind", TextFilter("pi.user")).
			OrderByCol("seq", SortDesc).
			WithLimit(2))
		if err != nil {
			return err
		}
		if got := entrySeqSlice(entryPage1.Items); !slices.Equal(got, []int64{5, 3}) || !entryPage1.HasMore || entryPage1.NextCursor == nil {
			t.Fatalf("entryPage1 = %+v", entryPage1)
		}
		entryPage2, err := r.QueryEntries(NewQuerySpec().
			WhereEq("conversation_id", TextFilter(convIDs[0])).
			WhereEq("kind", TextFilter("pi.user")).
			OrderByCol("seq", SortDesc).
			WithLimit(2).
			WithCursor(*entryPage1.NextCursor))
		if err != nil {
			return err
		}
		if got := entrySeqSlice(entryPage2.Items); !slices.Equal(got, []int64{1}) || entryPage2.HasMore {
			t.Fatalf("entryPage2 = %+v", entryPage2)
		}

		docs, err := r.QueryDocuments(NewQuerySpec().
			WhereEq("scope_kind", TextFilter(ConversationScope)).
			WhereGte("rev", IntFilter(2)).
			OrderByCol("rev", SortDesc))
		if err != nil {
			return err
		}
		if len(docs.Items) != 1 || docs.Items[0].DocKind != "alpha" || docs.Items[0].Rev != 2 {
			t.Fatalf("docs = %+v", docs.Items)
		}

		placedSubs, err := r.QuerySubmissions(NewQuerySpec().WhereEq("status", TextFilter(string(SubmissionPlaced))))
		if err != nil {
			return err
		}
		if len(placedSubs.Items) != 1 || placedSubs.Items[0].ID != subIDs[1] {
			t.Fatalf("placedSubs = %+v", placedSubs.Items)
		}

		pendingSigs1, err := r.QuerySignals(NewQuerySpec().
			WhereEq("task_id", TextFilter(taskIDs[0])).
			WhereEq("consumed", BoolFilter(false)).
			OrderByCol("insert_seq", SortAsc).
			WithLimit(1))
		if err != nil {
			return err
		}
		if len(pendingSigs1.Items) != 1 || pendingSigs1.Items[0].ID != sigIDs[1] || !pendingSigs1.HasMore || pendingSigs1.NextCursor == nil {
			t.Fatalf("pendingSigs1 = %+v", pendingSigs1)
		}
		pendingSigs2, err := r.QuerySignals(NewQuerySpec().
			WhereEq("task_id", TextFilter(taskIDs[0])).
			WhereEq("consumed", BoolFilter(false)).
			OrderByCol("insert_seq", SortAsc).
			WithLimit(1).
			WithCursor(*pendingSigs1.NextCursor))
		if err != nil {
			return err
		}
		if len(pendingSigs2.Items) != 1 || pendingSigs2.Items[0].ID != sigIDs[2] || pendingSigs2.HasMore {
			t.Fatalf("pendingSigs2 = %+v", pendingSigs2)
		}

		flashConvs, err := r.QueryConversations(NewQuerySpec().
			WhereEq("provider_affinity", TextFilter("deepseek-flash")).
			OrderByCol("id", SortAsc))
		if err != nil {
			return err
		}
		if len(flashConvs.Items) != 3 {
			t.Fatalf("flashConvs len = %d, want 3", len(flashConvs.Items))
		}

		// Validation errors identical across all backends.
		if _, err := r.QueryTasks(NewQuerySpec().WhereEq("nonexistent_col", TextFilter("x"))); err == nil {
			t.Fatalf("expected error for nonexistent column")
		}
		if _, err := r.QueryTasks(NewQuerySpec().OrderByCol("id", SortAsc).WithCursor("not-json")); err == nil {
			t.Fatalf("expected error for invalid cursor JSON")
		}
		if _, err := r.QueryTasks(NewQuerySpec().OrderByCol("created_at_ms", SortAsc).WithCursor(`["only-one"]`)); err == nil {
			t.Fatalf("expected error for cursor arity mismatch")
		}
		return nil
	}); err != nil {
		t.Fatalf("read query spec: %v", err)
	}
}

func testConversationsForksCompactionAndReset(t testing.TB, store *Store) {
	t.Helper()
	ctx := context.Background()
	defer func() { _ = store.Close(ctx) }()

	if err := store.Write(ctx, func(tx *Tx) error {
		if _, err := tx.CreateConversation("root", "deepseek-flash"); err != nil {
			return err
		}
		if _, err := tx.CreateConversation("root", "deepseek-flash"); err == nil {
			t.Fatalf("expected error on duplicate conversation id")
		}
		for n := int64(1); n <= 7; n++ {
			e, err := tx.AppendEntry("root", "pi.user", json.RawMessage(fmt.Sprintf("%d", n)))
			if err != nil {
				return err
			}
			if e.Seq != n {
				t.Fatalf("entry seq = %d, want %d", e.Seq, n)
			}
		}
		child, err := tx.ForkConversation("root", "child", "t-owner", "", 3)
		if err != nil {
			return err
		}
		if child.NextSeq != 4 || child.ProviderAffinity != "deepseek-flash" {
			t.Fatalf("child = %+v", child)
		}
		if _, err := tx.AppendEntry("child", "pi.user", json.RawMessage(`"branch"`)); err != nil {
			return err
		}
		if _, err := tx.ForkConversation("child", "zero", "", "", 0); err != nil {
			return err
		}
		owned, err := tx.ConversationsByOwnerTask("t-owner")
		if err != nil {
			return err
		}
		if len(owned) != 1 || owned[0].ID != "child" {
			t.Fatalf("owned = %+v", owned)
		}
		c1, err := tx.Compact("root", Compaction{Level: "hard", BaseHead: 1, From: 1, Cut: 5, Summary: "summary", TokenCount: 100})
		if err != nil || c1 == nil {
			t.Fatalf("first compaction failed: %v (%v)", c1, err)
		}
		c2, err := tx.Compact("root", Compaction{Level: "soft", BaseHead: 1, From: 1, Cut: 4, Summary: "stale", TokenCount: 30})
		if err != nil || c2 != nil {
			t.Fatalf("stale compaction should return nil: %v (%v)", c2, err)
		}
		vis, err := tx.VisibleEntries("root")
		if err != nil {
			return err
		}
		if got := entrySeqSlice(vis); !slices.Equal(got, []int64{8, 6, 7}) {
			t.Fatalf("root visible = %v, want [8 6 7]", got)
		}
		if _, err := tx.Reset("root", json.RawMessage("null")); err != nil {
			return err
		}
		visAfterReset, err := tx.VisibleEntries("root")
		if err != nil {
			return err
		}
		if len(visAfterReset) != 0 {
			t.Fatalf("expected empty visible after reset, got %d", len(visAfterReset))
		}
		return nil
	}); err != nil {
		t.Fatalf("conversations write: %v", err)
	}

	if err := store.Read(ctx, func(r *Read) error {
		convs, err := r.Conversations()
		if err != nil {
			return err
		}
		ids := make([]string, len(convs))
		for i, c := range convs {
			ids[i] = c.ID
		}
		sort.Strings(ids)
		if !slices.Equal(ids, []string{"child", "root", "zero"}) {
			t.Fatalf("conv ids = %v", ids)
		}
		for i := 1; i < len(convs); i++ {
			a, b := convs[i-1], convs[i]
			if a.CreatedAtMS > b.CreatedAtMS || (a.CreatedAtMS == b.CreatedAtMS && a.ID > b.ID) {
				t.Fatalf("conversations not sorted: %+v vs %+v", a, b)
			}
		}
		zeroVis, err := r.VisibleEntries("zero")
		if err != nil {
			return err
		}
		if len(zeroVis) != 0 {
			t.Fatalf("zero visible = %+v", zeroVis)
		}
		childVis, err := r.VisibleEntries("child")
		if err != nil {
			return err
		}
		gotPayloads := make([]string, len(childVis))
		for i, e := range childVis {
			gotPayloads[i] = string(e.Payload)
		}
		if !slices.Equal(gotPayloads, []string{"1", "2", "3", `"branch"`}) {
			t.Fatalf("child payloads = %v", gotPayloads)
		}
		return nil
	}); err != nil {
		t.Fatalf("conversations read: %v", err)
	}
}

func testDocumentsRevsOrderingAndAlert(t testing.TB, store *Store) {
	t.Helper()
	ctx := context.Background()
	defer func() { _ = store.Close(ctx) }()

	docCh, unsub, err := store.SubscribeDocuments()
	if err != nil {
		t.Fatalf("subscribe docs: %v", err)
	}
	defer unsub()

	if err := store.Write(ctx, func(tx *Tx) error {
		d1, err := tx.PutDocument(ConversationScope, "b-conv", "z-doc", json.RawMessage(`{"v":1}`))
		if err != nil || d1.Rev != 1 {
			t.Fatalf("d1 = %+v, err=%v", d1, err)
		}
		d2, err := tx.PutDocument(ConversationScope, "b-conv", "z-doc", json.RawMessage(`{"v":2}`))
		if err != nil || d2.Rev != 2 {
			t.Fatalf("d2 = %+v, err=%v", d2, err)
		}
		if _, err := tx.PutDocument(ConversationScope, "a-conv", "z-doc", json.RawMessage(`{"v":1}`)); err != nil {
			return err
		}
		if _, err := tx.PutDocument(ConversationScope, "b-conv", "a-doc", json.RawMessage(`{"v":1}`)); err != nil {
			return err
		}
		if _, err := tx.Alert("b-conv", json.RawMessage(`{"kind":"budget_reached"}`)); err != nil {
			return err
		}

		byKind, err := tx.DocumentsByKind(ConversationScope, "z-doc")
		if err != nil {
			return err
		}
		if got := docScopeIDs(byKind); !slices.Equal(got, []string{"a-conv", "b-conv"}) {
			t.Fatalf("byKind = %v", got)
		}
		byScope, err := tx.DocumentsByScope(ConversationScope, "b-conv")
		if err != nil {
			return err
		}
		if got := docKinds(byScope); !slices.Equal(got, []string{"a-doc", "pi.inbox", "z-doc"}) {
			t.Fatalf("byScope = %v", got)
		}
		if err := tx.DeleteDocument(ConversationScope, "b-conv", "a-doc"); err != nil {
			return err
		}
		after, err := tx.Document(ConversationScope, "b-conv", "a-doc")
		if err != nil || after != nil {
			t.Fatalf("expected deleted doc to be nil, got %+v, err=%v", after, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("documents write: %v", err)
	}

	var events []DocumentEvent
	for {
		select {
		case ev, ok := <-docCh:
			if !ok {
				goto doneDrain
			}
			events = append(events, ev)
		default:
			goto doneDrain
		}
	}
doneDrain:
	foundRetired := false
	for _, ev := range events {
		if ev.Retired && ev.Document.DocKind == "a-doc" {
			foundRetired = true
		}
	}
	if !foundRetired {
		t.Fatalf("expected retired event for a-doc in %+v", events)
	}
}

func testAtomicRollbackAndConcurrency(t testing.TB, store *Store) {
	t.Helper()
	ctx := context.Background()
	defer func() { _ = store.Close(ctx) }()

	docCh, unsub, err := store.SubscribeDocuments()
	if err != nil {
		t.Fatalf("subscribe docs: %v", err)
	}
	defer unsub()

	if err := store.Write(ctx, func(tx *Tx) error {
		_, err := tx.CreateConversation("atomic", "deepseek-flash")
		return err
	}); err != nil {
		t.Fatalf("create atomic conv: %v", err)
	}

	// Intentional error rollback
	err = store.Write(ctx, func(tx *Tx) error {
		if _, err := tx.PutDocument(ConversationScope, "atomic", "pi.test", json.RawMessage(`{"rolledBack":true}`)); err != nil {
			return err
		}
		if _, err := tx.AppendEntry("atomic", "pi.user", json.RawMessage(`{"text":"should vanish"}`)); err != nil {
			return err
		}
		task := NewTask("ephemeral", "run")
		task.ID = "rolled-back-task"
		if _, _, err := tx.CreateTask(task); err != nil {
			return err
		}
		return NewError(ErrInvalid, "intentional abort")
	})
	if err == nil {
		t.Fatalf("expected error on intentional abort")
	}
	select {
	case ev := <-docCh:
		t.Fatalf("unexpected doc event after rollback: %+v", ev)
	default:
	}

	if err := store.Read(ctx, func(r *Read) error {
		if doc, err := r.Document(ConversationScope, "atomic", "pi.test"); err != nil || doc != nil {
			t.Fatalf("expected nil doc after rollback, got %+v, %v", doc, err)
		}
		if entries, err := r.Entries("atomic", 1); err != nil || len(entries) != 0 {
			t.Fatalf("expected 0 entries after rollback, got %d, %v", len(entries), err)
		}
		if _, err := r.Task("rolled-back-task"); err == nil {
			t.Fatalf("expected missing task after rollback")
		}
		return nil
	}); err != nil {
		t.Fatalf("verify rollback: %v", err)
	}

	// Panic rollback
	var recovered any
	func() {
		defer func() {
			recovered = recover()
		}()
		_ = store.Write(ctx, func(tx *Tx) error {
			if _, err := tx.PutDocument(ConversationScope, "atomic", "pi.panic", json.RawMessage("1")); err != nil {
				return err
			}
			panic("simulated panic in tx")
		})
	}()
	if recovered == nil {
		t.Fatalf("expected panic to propagate")
	}
	select {
	case ev := <-docCh:
		t.Fatalf("unexpected doc event after panic rollback: %+v", ev)
	default:
	}
	if err := store.Read(ctx, func(r *Read) error {
		doc, err := r.Document(ConversationScope, "atomic", "pi.panic")
		if err != nil || doc != nil {
			t.Fatalf("expected nil doc after panic rollback, got %+v, %v", doc, err)
		}
		return nil
	}); err != nil {
		t.Fatalf("verify panic rollback: %v", err)
	}

	// 16 concurrent writers: failing transactions must not publish events or advance rev.
	var readyWG sync.WaitGroup
	var doneWG sync.WaitGroup
	startCh := make(chan struct{})
	var committedOK atomic.Int64
	tg := core.NewTaskGroup(ctx)
	readyWG.Add(16)
	doneWG.Add(16)
	for i := 0; i < 16; i++ {
		idx := i
		tg.Go(fmt.Sprintf("conformance.writer.%d", idx), func(wCtx context.Context) {
			defer doneWG.Done()
			readyWG.Done()
			<-startCh
			wErr := store.Write(wCtx, func(tx *Tx) error {
				okVal := idx%4 != 0
				if _, err := tx.PutDocument(ConversationScope, "concurrent", "pi.usage", json.RawMessage(fmt.Sprintf(`{"ok":%v}`, okVal))); err != nil {
					return err
				}
				if !okVal {
					return NewError(ErrInvalid, "reject")
				}
				return nil
			})
			if wErr == nil {
				committedOK.Add(1)
			}
		})
	}
	readyWG.Wait()
	close(startCh)
	doneWG.Wait()
	if !tg.Shutdown(5 * time.Second) {
		t.Fatalf("concurrent writers did not drain")
	}
	if got := committedOK.Load(); got != 12 {
		t.Fatalf("committedOK = %d, want 12", got)
	}
	var revs []int64
	for {
		select {
		case ev, ok := <-docCh:
			if !ok {
				goto doneConcurrent
			}
			if string(ev.Document.State) != `{"ok":true}` || !ev.Durable {
				t.Fatalf("unexpected concurrent doc event: %+v", ev)
			}
			revs = append(revs, ev.Document.Rev)
		default:
			goto doneConcurrent
		}
	}
doneConcurrent:
	wantRevs := []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	if !slices.Equal(revs, wantRevs) {
		t.Fatalf("revs = %v, want %v", revs, wantRevs)
	}
}

func testSubmissionsAndSettleWakeup(t testing.TB, store *Store) {
	t.Helper()
	ctx := context.Background()
	defer func() { _ = store.Close(ctx) }()

	if err := store.Write(ctx, func(tx *Tx) error {
		_, err := tx.CreateConversation("sub-conv", "deepseek-flash")
		return err
	}); err != nil {
		t.Fatalf("create sub-conv: %v", err)
	}

	var sub Submission
	if err := store.Write(ctx, func(tx *Tx) error {
		var dup bool
		var err error
		sub, dup, err = tx.Submit("sub-conv", "req-1", "prompt", json.RawMessage(`"first"`), "parent-task")
		if err != nil {
			return err
		}
		if dup {
			t.Fatalf("unexpected dedup on first submit")
		}
		return nil
	}); err != nil {
		t.Fatalf("submit 1: %v", err)
	}

	if err := store.Write(ctx, func(tx *Tx) error {
		again, dup, err := tx.Submit("sub-conv", "req-1", "prompt", json.RawMessage(`"second"`), "parent-task")
		if err != nil {
			return err
		}
		if !dup || again.ID != sub.ID || string(again.Payload) != `"first"` {
			t.Fatalf("expected idempotent submit, got dup=%v again=%+v", dup, again)
		}
		return nil
	}); err != nil {
		t.Fatalf("submit 2: %v", err)
	}

	if err := store.Write(ctx, func(tx *Tx) error {
		_, err := tx.SetSubmissionStatus(sub.ID, SubmissionPlaced)
		return err
	}); err != nil {
		t.Fatalf("set status placed: %v", err)
	}
	if err := store.Read(ctx, func(r *Read) error {
		got, err := r.Submission(sub.ID)
		if err != nil {
			return err
		}
		if got.Status != SubmissionPlaced {
			t.Fatalf("status = %s, want placed", got.Status)
		}
		return nil
	}); err != nil {
		t.Fatalf("read submission: %v", err)
	}

	sched := NewScheduler(store, 1)
	defer sched.Close(ctx)
	parent := NewTask("waiter", "wait")
	parent.ID = "parent-task"
	parent.Status = TaskSleeping
	parent.WaitSignalName = "pi.submission_settled"
	sched.Register("waiter", "wait", func(_ context.Context, tc *TaskContext) (Transition, error) {
		if tc.Signal == nil {
			return Fail("missing settlement signal"), nil
		}
		return Complete(tc.Signal.Payload), nil
	})
	if _, _, err := sched.Start(ctx, parent); err != nil {
		t.Fatalf("start parent: %v", err)
	}
	if err := store.Read(ctx, func(r *Read) error {
		got, err := r.Task("parent-task")
		if err != nil {
			return err
		}
		if got.Status != TaskSleeping {
			t.Fatalf("parent status = %s, want sleeping", got.Status)
		}
		return nil
	}); err != nil {
		t.Fatalf("read parent: %v", err)
	}

	if err := store.Write(ctx, func(tx *Tx) error {
		if _, err := tx.Settle(sub.ID, SubmissionDone, json.RawMessage(`{"answer":42}`)); err != nil {
			return err
		}
		if _, err := tx.Settle(sub.ID, SubmissionDone, json.RawMessage(`{"answer":99}`)); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("settle: %v", err)
	}

	done, err := sched.WaitTask(ctx, "parent-task", conformanceWait)
	if err != nil {
		t.Fatalf("wait parent-task: %v", err)
	}
	var payload submissionSettledSignalPayload
	if err := json.Unmarshal(done.Result, &payload); err != nil {
		t.Fatalf("decode parent result: %v (%s)", err, string(done.Result))
	}
	if payload.Status != SubmissionDone || string(payload.Result) != `{"answer":42}` {
		t.Fatalf("settled payload = %+v", payload)
	}
	if err := store.Read(ctx, func(r *Read) error {
		sigs, err := r.Signals("parent-task", true)
		if err != nil {
			return err
		}
		if len(sigs) != 1 {
			t.Fatalf("expected 1 signal, got %d", len(sigs))
		}
		return nil
	}); err != nil {
		t.Fatalf("read signals: %v", err)
	}
}

func testTasksSignalsAndScheduler(t testing.TB, store *Store) {
	t.Helper()
	ctx := context.Background()
	defer func() { _ = store.Close(ctx) }()

	sched := NewScheduler(store, 2)
	defer sched.Close(ctx)

	waiter := NewTask("sig", "wait")
	tid := waiter.ID
	sched.Register("sig", "wait", func(_ context.Context, tc *TaskContext) (Transition, error) {
		if tc.Signal == nil {
			return Complete(json.RawMessage("null")), nil
		}
		return Complete(tc.Signal.Payload), nil
	})

	if err := store.Write(ctx, func(tx *Tx) error {
		dup1 := NewTask("kind", "phase")
		dup1.DedupKey = "same"
		first, wasDup1, err := tx.CreateTask(dup1)
		if err != nil || wasDup1 {
			t.Fatalf("first dedup create: %v %v", wasDup1, err)
		}
		second, wasDup2, err := tx.CreateTask(dup1)
		if err != nil || !wasDup2 || first.ID != second.ID {
			t.Fatalf("second dedup create: dup=%v id=%s vs %s err=%v", wasDup2, first.ID, second.ID, err)
		}

		// Empty dedup_key must NOT dedup
		a, dupA, err := tx.CreateTask(NewTask("kind", "phase"))
		if err != nil {
			return err
		}
		b, dupB, err := tx.CreateTask(NewTask("kind", "phase"))
		if err != nil {
			return err
		}
		if dupA || dupB || a.ID == b.ID {
			t.Fatalf("empty dedup_key should not deduplicate")
		}

		if _, _, err := tx.SendSignal(tid, "ev", "k1", json.RawMessage("1")); err != nil {
			return err
		}
		if _, dup, err := tx.SendSignal(tid, "ev", "k1", json.RawMessage("99")); err != nil || !dup {
			t.Fatalf("expected signal key dedup, got dup=%v err=%v", dup, err)
		}
		if _, _, err := tx.SendSignal(tid, "ev", "k2", json.RawMessage("2")); err != nil {
			return err
		}
		return nil
	}); err != nil {
		t.Fatalf("seed dedup & signals: %v", err)
	}

	waiter.Status = TaskSleeping
	waiter.WaitSignalName = "ev"
	if _, _, err := sched.Start(ctx, waiter); err != nil {
		t.Fatalf("start waiter: %v", err)
	}
	doneWaiter, err := sched.WaitTask(ctx, tid, conformanceWait)
	if err != nil {
		t.Fatalf("wait waiter: %v", err)
	}
	if string(doneWaiter.Result) != "1" {
		t.Fatalf("waiter result = %s, want 1", string(doneWaiter.Result))
	}
	if err := store.Read(ctx, func(r *Read) error {
		rem, err := r.Signals(tid, false)
		if err != nil {
			return err
		}
		if len(rem) != 1 {
			t.Fatalf("remaining unconsumed signals = %d, want 1", len(rem))
		}
		return nil
	}); err != nil {
		t.Fatalf("read remaining signals: %v", err)
	}

	// Child wait modes: Any, AllSettled, FailFast
	for _, mode := range []WaitMode{WaitModeAny, WaitModeAllSettled, WaitModeFailFast} {
		m := mode
		seen := make(chan string, 1)
		parentKind := fmt.Sprintf("fam-%s", m)
		sched.Register(parentKind, "spawn", func(hCtx context.Context, tc *TaskContext) (Transition, error) {
			var kids []string
			for _, phase := range []string{"fast", "park"} {
				child := NewTask("kid-"+string(m), phase)
				child.DedupKey = phase
				created, _, err := tc.SpawnChild(hCtx, child)
				if err != nil {
					return Transition{}, err
				}
				kids = append(kids, created.ID)
			}
			seen <- kids[1]
			return WaitChildren("join", nil, m, kids), nil
		})
		sched.Register(parentKind, "join", func(_ context.Context, tc *TaskContext) (Transition, error) {
			term := 0
			for _, c := range tc.Children {
				if c.Status == TaskTerminal {
					term++
				}
			}
			return Complete(json.RawMessage(fmt.Sprintf("%d", term))), nil
		})
		sched.Register("kid-"+string(m), "fast", func(_ context.Context, _ *TaskContext) (Transition, error) {
			if m == WaitModeFailFast {
				return Fail("boom"), nil
			}
			return Complete(json.RawMessage("null")), nil
		})
		sched.Register("kid-"+string(m), "park", func(_ context.Context, _ *TaskContext) (Transition, error) {
			return WaitSignal("done", nil, "go"), nil
		})
		sched.Register("kid-"+string(m), "done", func(_ context.Context, _ *TaskContext) (Transition, error) {
			return Complete(json.RawMessage("null")), nil
		})

		p, _, err := sched.Start(ctx, NewTask(parentKind, "spawn"))
		if err != nil {
			t.Fatalf("start %s: %v", parentKind, err)
		}
		var parkedID string
		select {
		case parkedID = <-seen:
		case <-time.After(conformanceWait):
			t.Fatalf("timed out waiting for parked child (%s)", m)
		}
		if m == WaitModeAllSettled {
			if _, _, err := sched.SendSignal(ctx, parkedID, "go", "", json.RawMessage("null")); err != nil {
				t.Fatalf("wake parked child: %v", err)
			}
		}
		done, err := sched.WaitTask(ctx, p.ID, conformanceWait)
		if err != nil {
			t.Fatalf("wait parent (%s): %v", m, err)
		}
		want := "1"
		if m == WaitModeAllSettled {
			want = "2"
		}
		if string(done.Result) != want {
			t.Fatalf("mode %s result = %s, want %s", m, string(done.Result), want)
		}
	}

	// Abort tree children-first & circuit breaker on Recover
	if err := store.Write(ctx, func(tx *Tx) error {
		for _, pair := range [][2]string{{"p", ""}, {"c", "p"}, {"g", "c"}} {
			task := NewTask("breaker", "run")
			task.ID = pair[0]
			task.OwnerTaskID = pair[1]
			task.RestartCount = 4
			if pair[1] == "" {
				task.Status = TaskRunning
			} else {
				task.Status = TaskSleeping
			}
			if _, _, err := tx.CreateTask(task); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("seed breaker tree: %v", err)
	}
	sched.Register("breaker", "run", func(_ context.Context, _ *TaskContext) (Transition, error) {
		return Complete(json.RawMessage("null")), nil
	})
	if err := sched.Recover(ctx); err != nil {
		t.Fatalf("recover breaker: %v", err)
	}
	tripped, err := sched.WaitTask(ctx, "p", conformanceWait)
	if err != nil {
		t.Fatalf("wait tripped: %v", err)
	}
	if tripped.TerminalReason != "restart_limit" {
		t.Fatalf("tripped reason = %q, want restart_limit", tripped.TerminalReason)
	}
	if err := store.Read(ctx, func(r *Read) error {
		for _, id := range []string{"g", "c"} {
			child, err := r.Task(id)
			if err != nil {
				return err
			}
			if child.Status != TaskTerminal || child.TerminalReason != "aborted" {
				t.Fatalf("task %s = (%s, %s), want (terminal, aborted)", id, child.Status, child.TerminalReason)
			}
		}
		root, err := r.Task("p")
		if err != nil {
			return err
		}
		if root.Status != TaskTerminal {
			t.Fatalf("root status = %s, want terminal", root.Status)
		}
		return nil
	}); err != nil {
		t.Fatalf("verify breaker tree: %v", err)
	}
}

func taskIDSlice(tasks []Task) []string {
	out := make([]string, len(tasks))
	for i, t := range tasks {
		out[i] = t.ID
	}
	return out
}

func entrySeqSlice(entries []Entry) []int64 {
	out := make([]int64, len(entries))
	for i, e := range entries {
		out[i] = e.Seq
	}
	return out
}

func docScopeIDs(docs []Document) []string {
	out := make([]string, len(docs))
	for i, d := range docs {
		out[i] = d.ScopeID
	}
	return out
}

func docKinds(docs []Document) []string {
	out := make([]string, len(docs))
	for i, d := range docs {
		out[i] = d.DocKind
	}
	return out
}

func jsonBytesEqual(a, b json.RawMessage) bool {
	na, errA := normalizeJSON(a, "null")
	nb, errB := normalizeJSON(b, "null")
	if errA != nil || errB != nil {
		return bytes.Equal(a, b)
	}
	return bytes.Equal(na, nb)
}
