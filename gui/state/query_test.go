package state

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestQueryStaleWhileRevalidateAndDedupe(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	q := NewQuery[string](nil, QueryOptions[string]{
		StaleTime: 30 * time.Second,
		Now:       func() time.Time { return now },
	})

	// Initial load populates cache and clears Fetching.
	v, err := q.Load(context.Background(), false, func(context.Context) (string, error) {
		return "v1", nil
	})
	if err != nil || v != "v1" {
		t.Fatalf("initial load = (%q, %v), want (v1, nil)", v, err)
	}
	snap := q.Snapshot()
	if !snap.HasData || snap.Data != "v1" || snap.Fetching || snap.Stale {
		t.Fatalf("unexpected snapshot after initial load: %+v", snap)
	}

	// Advancing clock past StaleTime marks snapshot stale while preserving cached Data.
	now = now.Add(31 * time.Second)
	snap = q.Snapshot()
	if !snap.HasData || snap.Data != "v1" || !snap.Stale {
		t.Fatalf("expected stale cached snapshot, got %+v", snap)
	}

	// Concurrent callers coalesce onto one in-flight fetch; during fetch, stale v1 stays readable.
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	fetch := func(context.Context) (string, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
		}
		return "v2", nil
	}

	var wg sync.WaitGroup
	results := make([]string, 3)
	for i := range 3 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			got, _ := q.Load(context.Background(), false, fetch)
			results[idx] = got
		}(i)
	}

	<-started
	mid := q.Snapshot()
	if !mid.HasData || mid.Data != "v1" || !mid.Fetching {
		t.Fatalf("expected stale-while-revalidate during fetch (v1 + Fetching=true), got %+v", mid)
	}
	if !q.FetchingSig().Peek() {
		t.Fatal("expected FetchingSig true while fetch in flight")
	}

	close(release)
	wg.Wait()

	if calls.Load() != 1 {
		t.Fatalf("expected single-flight dedupe (1 call), got %d", calls.Load())
	}
	for i, r := range results {
		if r != "v2" {
			t.Fatalf("caller %d got %q, want v2", i, r)
		}
	}
	if q.FetchingSig().Peek() {
		t.Fatal("expected FetchingSig false after fetch settled")
	}
}

func TestQueryPreservesStaleDataOnErrorAndDropsSupersededResponses(t *testing.T) {
	q := NewQuery[string](nil)
	q.SetData("initial")

	// Failed force refresh preserves prior cached value and records Error.
	val, err := q.Load(context.Background(), true, func(context.Context) (string, error) {
		return "", errors.New("network timeout")
	})
	if err == nil || val != "initial" {
		t.Fatalf("expected error with preserved data, got (%q, %v)", val, err)
	}
	snap := q.Snapshot()
	if !snap.HasData || snap.Data != "initial" || snap.Error == "" {
		t.Fatalf("expected preserved data + error text, got %+v", snap)
	}

	// SetData during an in-flight fetch supersedes the late fetch response.
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = q.Load(context.Background(), true, func(context.Context) (string, error) {
			close(started)
			<-release
			return "stale-server-response", nil
		})
	}()
	<-started
	q.SetData("newer-mutation")
	close(release)
	<-done

	got, ok := q.Peek()
	if !ok || got != "newer-mutation" {
		t.Fatalf("expected superseded response dropped, got (%q, %v)", got, ok)
	}
}

type blockingRefreshBackend struct {
	started chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (b *blockingRefreshBackend) SnapshotBundle() protocol.SliceBundle { return protocol.SliceBundle{} }
func (b *blockingRefreshBackend) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}
func (b *blockingRefreshBackend) Call(_ context.Context, op string, _ json.RawMessage) (bridge.CallReply, error) {
	if op == protocol.EndpointRuntimeRefresh.Op() {
		if b.calls.Add(1) == 1 {
			close(b.started)
			<-b.release
		}
		preset := protocol.RuntimePreset{Label: "Claude", Look: protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded}}
		raw, _ := json.Marshal(protocol.RuntimeInfo{Id: "claude", Preset: preset, Installation: protocol.NewInstallationNotFound()})
		return bridge.CallReply{Payload: raw}, nil
	}
	return bridge.CallReply{Payload: json.RawMessage("null")}, nil
}

func TestCatalogStoreRefreshRuntimeDeduplicatesAndTracksRefreshingState(t *testing.T) {
	synctest.Test(t, checkConcurrentRuntimeRefresh)
}

func checkConcurrentRuntimeRefresh(t *testing.T) {
	stub := &blockingRefreshBackend{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	br := bridge.NewBridge(nil)
	defer br.Close()
	if err := br.AttachEmbedded(stub); err != nil {
		t.Fatal(err)
	}
	st := NewStoreWithBridge(br, false, nil)

	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = st.Catalog.RefreshRuntime(context.Background(), "claude")
		}()
	}

	<-stub.started
	// Wait until both callers have parked before releasing the first RPC.
	synctest.Wait()
	if !st.Catalog.IsRuntimeRefreshing("claude") {
		t.Fatal("expected IsRuntimeRefreshing(claude) == true while refresh is in flight")
	}
	close(stub.release)
	wg.Wait()

	if stub.calls.Load() != 1 {
		t.Fatalf("expected 1 single-flight runtime.refresh RPC, got %d", stub.calls.Load())
	}
	if st.Catalog.IsRuntimeRefreshing("claude") {
		t.Fatal("expected IsRuntimeRefreshing(claude) == false after refresh completes")
	}
	if rt, ok := st.Catalog.RuntimeByID("claude"); !ok || rt.Id != "claude" {
		t.Fatalf("expected refreshed runtime cached in CatalogStore, got (%+v, %v)", rt, ok)
	}
}
