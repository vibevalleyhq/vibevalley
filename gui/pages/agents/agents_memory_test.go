package agents

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type stubMemoryCall struct {
	Op      string
	Payload json.RawMessage
}

type stubAgentsTransport struct {
	mu     sync.Mutex
	bundle protocol.SliceBundle
	calls  []stubMemoryCall
	callFn func(op string, payload json.RawMessage) (bridge.CallReply, error)
}

func (t *stubAgentsTransport) Call(_ context.Context, op string, payload json.RawMessage) (bridge.CallReply, error) {
	t.mu.Lock()
	t.calls = append(t.calls, stubMemoryCall{Op: op, Payload: append(json.RawMessage(nil), payload...)})
	t.bundle.Seq++
	seq := t.bundle.Seq
	fn := t.callFn
	t.mu.Unlock()
	if fn != nil {
		reply, err := fn(op, payload)
		if reply.Seq == 0 {
			reply.Seq = seq
		}
		return reply, err
	}
	return bridge.CallReply{Seq: seq}, nil
}

func (t *stubAgentsTransport) SnapshotBundle() protocol.SliceBundle {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.bundle
}

func (t *stubAgentsTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func (t *stubAgentsTransport) CallOps() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	ops := make([]string, 0, len(t.calls))
	for _, c := range t.calls {
		ops = append(ops, c.Op)
	}
	return ops
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %T: %v", v, err)
	}
	return raw
}

func newAgentMemoryHarness(t *testing.T, callFn func(op string, payload json.RawMessage) (bridge.CallReply, error)) (*Page, *shell.Shell, *stubAgentsTransport) {
	t.Helper()
	prof := "worker-claude"
	bundle := protocol.SliceBundle{
		Seq: 1,
		Sessions: protocol.SessionsSlice{
			Seq: 1,
			Sessions: []protocol.SessionView{
				{
					Id:      "sess-42",
					Name:    "Claude Session",
					Runtime: "claude",
					Profile: &prof,
				},
			},
		},
	}
	stub := &stubAgentsTransport{bundle: bundle, callFn: callFn}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh := shell.NewShell(b, platform.NewHost(), true)
	sh.OnSelectTarget = func(route shell.RouteID, id string) bool {
		return route == shell.RouteSessions && id == string(bundle.Sessions.Sessions[0].Id)
	}
	pg := New()
	sh.ReactiveMainView = true
	sh.RenderMainView = func(s *shell.Shell) { pg.Render(s) }
	sh.Navigate(string(shell.RouteAgents))
	selectAgentItem(pg, protocol.Agent{
		Id:      "worker-claude",
		Code:    "W-01",
		Name:    "Claude Code",
		Role:    protocol.AgentRoleWorker,
		Mode:    protocol.AgentExecutionModeManaged,
		Duty:    "Coding agent",
		Enabled: true,
		Runtime: "claude",
	})
	t.Cleanup(func() {
		sh.Close()
		b.Close()
	})
	return pg, sh, stub
}

func mustClick(t *testing.T, tt *myui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v", label, err)
	}
	tt.Frame()
}

func assertCleanTester(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("expected 0 untracked signal reads, got %d: %v", len(got), got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Fatalf("expected 0 static effects, got %d: %v", len(got), got)
	}
}

func TestAgentMemoryListScopeFilterSearchRecallCreateDelete(t *testing.T) {
	nowMs := time.Now().UnixMilli()
	recalledAt := nowMs - 120_000
	repoA := "vibevalley"
	repoB := "mygo"

	var mu sync.Mutex
	stored := []protocol.Memory{
		{
			Id:         "mem-global",
			Agent:      "worker-claude",
			Kind:       protocol.MemoryKindNote,
			Text:       "Always run CGO_ENABLED=0 go test",
			Author:     protocol.ActorKindUser,
			At:         nowMs - 300_000,
			Recalled:   3,
			RecalledAt: &recalledAt,
		},
		{
			Id:       "mem-repo-a",
			Agent:    "worker-claude",
			Kind:     protocol.MemoryKindIssue,
			Text:     "Prefer storesql for persistence",
			Author:   protocol.ActorKindAgent,
			Repo:     &repoA,
			At:       nowMs - 200_000,
			Recalled: 0,
		},
		{
			Id:       "mem-repo-b",
			Agent:    "worker-claude",
			Kind:     protocol.MemoryKindProfile,
			Text:     "Use myui.NewTester without time.Sleep",
			Author:   protocol.ActorKindUser,
			Repo:     &repoB,
			At:       nowMs - 100_000,
			Recalled: 1,
		},
	}

	var gotCreate protocol.MemoryCreateInput
	var gotSearch protocol.MemorySearchInput
	var gotRecall protocol.MemoryRecallInput
	var gotPreviewDel protocol.MemoryDeleteInput
	var gotDel protocol.MemoryDeleteInput

	pg, sh, stub := newAgentMemoryHarness(t, func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointMemoryList.Op():
			mu.Lock()
			list := protocol.MemoryList{Memories: slices.Clone(stored)}
			mu.Unlock()
			return bridge.CallReply{Payload: mustJSON(t, list)}, nil
		case protocol.EndpointMemorySearch.Op():
			_ = json.Unmarshal(payload, &gotSearch)
			res := protocol.MemorySearch{
				Found: []protocol.MemoryFound{
					{
						Id:     "hit-1",
						Agent:  "worker-claude",
						Kind:   protocol.MemoryKindNote,
						Author: protocol.ActorKindUser,
						Text:   "Matched storesql memory",
						Score:  protocol.JsNumber(0.92),
						Scope:  protocol.MemoryScopeRepo(repoA),
					},
				},
			}
			return bridge.CallReply{Payload: mustJSON(t, res)}, nil
		case protocol.EndpointMemoryRecall.Op():
			_ = json.Unmarshal(payload, &gotRecall)
			res := protocol.RecallPreview{
				Lines: []string{"- Always run CGO_ENABLED=0 go test"},
				Chars: 34,
				Limit: 1200,
			}
			return bridge.CallReply{Payload: mustJSON(t, res)}, nil
		case protocol.EndpointMemoryCreate.Op():
			_ = json.Unmarshal(payload, &gotCreate)
			created := protocol.Memory{
				Id:     "mem-new",
				Agent:  gotCreate.Agent,
				Kind:   protocol.MemoryKindEpisode,
				Text:   gotCreate.Text,
				Repo:   gotCreate.Repo,
				Author: protocol.ActorKindUser,
				At:     nowMs,
			}
			if gotCreate.Kind != nil {
				created.Kind = *gotCreate.Kind
			}
			mu.Lock()
			stored = append([]protocol.Memory{created}, stored...)
			mu.Unlock()
			return bridge.CallReply{Payload: mustJSON(t, created)}, nil
		case protocol.EndpointMemoryPreviewDelete.Op():
			_ = json.Unmarshal(payload, &gotPreviewDel)
			prev := protocol.Preview{Does: []string{"Will permanently forget memory mem-global"}}
			return bridge.CallReply{Payload: mustJSON(t, prev)}, nil
		case protocol.EndpointMemoryDelete.Op():
			_ = json.Unmarshal(payload, &gotDel)
			mu.Lock()
			next := make([]protocol.Memory, 0, len(stored))
			for _, m := range stored {
				if m.Id != gotDel.Memory {
					next = append(next, m)
				}
			}
			stored = next
			mu.Unlock()
			return bridge.CallReply{Payload: json.RawMessage("null")}, nil
		default:
			return bridge.CallReply{}, nil
		}
	})

	tt := myui.NewTester(sh.View, 1440, 1200)
	defer tt.Close()
	tt.Frame()

	// Switch to Memory tab in the detail stage.
	mustClick(t, tt, "agent-detail-tab-memory")

	// 1. Initial memory.list loaded all 3 memories
	for _, id := range []string{"memory-panel", "memory-mem-global", "memory-mem-repo-a", "memory-mem-repo-b"} {
		if _, ok := tt.Find(id); !ok {
			t.Fatalf("expected element %q to render", id)
		}
	}

	// 2. Scope filtering: Everywhere (*) shows only global memory
	mustClick(t, tt, "memory-scope-global")
	if _, ok := tt.Find("memory-mem-global"); !ok {
		t.Fatalf("expected memory-mem-global under global scope")
	}
	if _, ok := tt.Find("memory-mem-repo-a"); ok {
		t.Fatalf("did not expect memory-mem-repo-a under global scope")
	}

	// Filter to repoA
	mustClick(t, tt, "memory-scope-"+repoA)
	if _, ok := tt.Find("memory-mem-repo-a"); !ok {
		t.Fatalf("expected memory-mem-repo-a under %s scope", repoA)
	}
	if _, ok := tt.Find("memory-mem-global"); ok {
		t.Fatalf("did not expect memory-mem-global under %s scope", repoA)
	}

	// 3. Search RPC
	pg.MemoryQueryInput().Set("storesql")
	mustClick(t, tt, "memory-query-run")
	if _, ok := tt.Find("memory-search-results"); !ok {
		t.Fatalf("expected memory-search-results")
	}
	if gotSearch.Text == nil || *gotSearch.Text != "storesql" || gotSearch.Repo == nil || *gotSearch.Repo != repoA {
		t.Fatalf("unexpected search input: %+v", gotSearch)
	}

	// 4. Recall RPC
	mustClick(t, tt, "memory-mode-recall")
	mustClick(t, tt, "memory-query-run")
	if _, ok := tt.Find("memory-recall-results"); !ok {
		t.Fatalf("expected memory-recall-results")
	}
	if gotRecall.Agent != "worker-claude" || gotRecall.Text == nil || *gotRecall.Text != "storesql" {
		t.Fatalf("unexpected recall input: %+v", gotRecall)
	}

	// Back to All scope
	mustClick(t, tt, "memory-scope-all")

	// 5. Create memory
	pg.MemoryNoteInput().Set("Keep files under 700 lines")
	pg.MemoryNoteRepoInput().Set(repoA)
	mustClick(t, tt, "memory-kind-episode")
	mustClick(t, tt, "memory-note-write")
	if gotCreate.Text != "Keep files under 700 lines" || gotCreate.Repo == nil || *gotCreate.Repo != repoA || gotCreate.Kind == nil || *gotCreate.Kind != protocol.MemoryKindEpisode {
		t.Fatalf("unexpected create input: %+v", gotCreate)
	}
	if _, ok := tt.Find("memory-mem-new"); !ok {
		t.Fatalf("expected newly created memory-mem-new in list")
	}

	// 6. PreviewDelete + Delete
	mustClick(t, tt, "memory-forget-mem-global")
	if _, ok := tt.Find("memory-delete-preview-mem-global"); !ok {
		t.Fatalf("expected preview-delete confirmation banner")
	}
	if gotPreviewDel.Agent != "worker-claude" || gotPreviewDel.Memory != "mem-global" {
		t.Fatalf("unexpected previewDelete input: %+v", gotPreviewDel)
	}
	mustClick(t, tt, "memory-delete-confirm-mem-global")
	if gotDel.Agent != "worker-claude" || gotDel.Memory != "mem-global" {
		t.Fatalf("unexpected delete input: %+v", gotDel)
	}
	if _, ok := tt.Find("memory-mem-global"); ok {
		t.Fatalf("expected memory-mem-global to be removed after delete")
	}

	// 7. Open Trajectory button navigates to /sessions/sess-42
	mustClick(t, tt, "agent-open-trajectory")
	if sh.Route != shell.RouteSessions || sh.SubRoute != "/sess-42" {
		t.Fatalf("expected navigation to /sessions/sess-42, got route=%q sub=%q", sh.Route, sh.SubRoute)
	}

	ops := stub.CallOps()
	for _, ep := range []protocol.EndpointId{
		protocol.EndpointMemoryList,
		protocol.EndpointMemorySearch,
		protocol.EndpointMemoryRecall,
		protocol.EndpointMemoryCreate,
		protocol.EndpointMemoryPreviewDelete,
		protocol.EndpointMemoryDelete,
	} {
		if !slices.Contains(ops, ep.Op()) {
			t.Fatalf("expected RPC op %q in %v", ep.Op(), ops)
		}
	}

	assertCleanTester(t, tt)
}

func TestAgentMemoryErrorAndRetry(t *testing.T) {
	var mu sync.Mutex
	attempts := 0

	_, sh, _ := newAgentMemoryHarness(t, func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.EndpointMemoryList.Op() {
			mu.Lock()
			attempts++
			cur := attempts
			mu.Unlock()
			if cur == 1 {
				return bridge.CallReply{}, errors.New("memory store offline")
			}
			list := protocol.MemoryList{
				Memories: []protocol.Memory{
					{
						Id:     "mem-recovered",
						Agent:  "worker-claude",
						Kind:   protocol.MemoryKindNote,
						Text:   "Recovered memory item",
						Author: protocol.ActorKindUser,
						At:     time.Now().UnixMilli(),
					},
				},
			}
			return bridge.CallReply{Payload: mustJSON(t, list)}, nil
		}
		return bridge.CallReply{}, nil
	})

	tt := myui.NewTester(sh.View, 1440, 1200)
	defer tt.Close()
	tt.Frame()
	mustClick(t, tt, "agent-detail-tab-memory")

	if _, ok := tt.Find("memory-error"); !ok {
		t.Fatalf("expected memory-error banner on initial load failure")
	}
	mustClick(t, tt, "memory-retry")

	if _, ok := tt.Find("memory-error"); ok {
		t.Fatalf("expected memory-error banner to clear after retry")
	}
	if _, ok := tt.Find("memory-mem-recovered"); !ok {
		t.Fatalf("expected memory-mem-recovered after retry")
	}

	assertCleanTester(t, tt)
}
