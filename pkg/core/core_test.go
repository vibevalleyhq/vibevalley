package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestClockAndManualClock(t *testing.T) {
	now := DefaultClock().NowMS()
	if now < 1_600_000_000_000 {
		t.Fatalf("unexpected system clock ms: %d", now)
	}
	mc := NewManualClock(1_700_000_000_000)
	if mc.NowMS() != 1_700_000_000_000 {
		t.Fatalf("unexpected manual clock start: %d", mc.NowMS())
	}
	mc.Advance(5 * time.Second)
	if mc.NowMS() != 1_700_000_005_000 {
		t.Fatalf("unexpected manual clock after advance: %d", mc.NowMS())
	}
}

func TestBizErrorAndErrorClass(t *testing.T) {
	if !ErrorRateLimited.IsRetryable() || !ErrorUnavailable.IsRetryable() || ErrorInvalidInput.IsRetryable() {
		t.Fatalf("retryability mismatch")
	}
	if !ErrorInternal.IsServerFault() || ErrorForbidden.IsServerFault() {
		t.Fatalf("server fault mismatch")
	}
	if ErrorForbidden.HTTPStatus() != 403 || ErrorClassFromHTTPStatus(429) != ErrorRateLimited {
		t.Fatalf("http status mapping mismatch")
	}
	cause := errors.New("root cause")
	biz := WrapBizError("NOTE_REFUSED", ErrorConflict, "stale hash", cause).
		WithRetryAfter(1200).
		WithAttr(slog.String("note_id", "n-1"))
	if !errors.Is(biz, cause) {
		t.Fatalf("Unwrap did not preserve cause")
	}
	if ClassifyError(biz) != ErrorConflict {
		t.Fatalf("ClassifyError mismatch")
	}
	wire := biz.ToWire()
	if wire.Code != "NOTE_REFUSED" || wire.Class != ErrorConflict || wire.RetryAfterMS != 1200 {
		t.Fatalf("unexpected wire error: %+v", wire)
	}
}

func TestSecretAndRedactor(t *testing.T) {
	sec := NewSecret("vv_dev_0123456789abcdef")
	if sec.String() != Redacted || fmt.Sprintf("%#v", sec) != "Secret([REDACTED])" {
		t.Fatalf("secret leaked via fmt: %q / %#v", sec.String(), sec)
	}
	if sec.LogValue().String() != Redacted {
		t.Fatalf("secret leaked via slog: %q", sec.LogValue().String())
	}
	rawJSON, err := json.Marshal(struct {
		Token Secret[string] `json:"token"`
	}{Token: sec})
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	if strings.Contains(string(rawJSON), "0123456789") || !strings.Contains(string(rawJSON), Redacted) {
		t.Fatalf("secret leaked in JSON: %s", string(rawJSON))
	}
	var decoded Secret[string]
	if err := json.Unmarshal([]byte(`"plain-secret-value"`), &decoded); err != nil {
		t.Fatalf("unmarshal secret failed: %v", err)
	}
	if decoded.Expose() != "plain-secret-value" {
		t.Fatalf("unexpected exposed secret: %q", decoded.Expose())
	}
	if sec.Hint() != "…cdef" {
		t.Fatalf("unexpected hint: %q", sec.Hint())
	}

	r := NewRedactor([]string{"my-super-live-secret-999", "short"})
	input := `{"apiKey":"plain-api-key","api_key":"snake","authorization":"Bearer eyJabc.def","note":"leaked my-super-live-secret-999 and sk-live123456 and ghp_abcdefghij and task-1234","tokens":{"input":1200,"inputTokens":1200}}`
	cleaned, n := r.RedactJSON([]byte(input))
	if n < 5 {
		t.Fatalf("expected >=5 redactions, got %d: %s", n, string(cleaned))
	}
	outStr := string(cleaned)
	for _, leaked := range []string{"plain-api-key", "eyJabc", "my-super-live-secret-999", "sk-live123456", "ghp_abcdefghij"} {
		if strings.Contains(outStr, leaked) {
			t.Fatalf("secret leaked after RedactJSON: %s in %s", leaked, outStr)
		}
	}
	if !strings.Contains(outStr, "task-1234") || !strings.Contains(outStr, "1200") {
		t.Fatalf("non-secret fields corrupted: %s", outStr)
	}
	if reason, leaked := r.ContainsLeak(cleaned); leaked {
		t.Fatalf("unexpected leak detected: %s", reason)
	}
}

func TestTaskGroupPanicRecoveryAndLifecycleOrder(t *testing.T) {
	var panicCaught atomic.Bool
	kit, _ := NewFakeKit(1_700_000_000_000)
	kit.Tasks.SetPanicHandler(func(name string, recovered any, _ []byte) {
		if name == "boom" && recovered == "kaboom" {
			panicCaught.Store(true)
		}
	})

	kit.Tasks.Go("boom", func(_ context.Context) {
		panic("kaboom")
	})

	var mu sync.Mutex
	var order []string
	record := func(s string) {
		mu.Lock()
		order = append(order, s)
		mu.Unlock()
	}

	kit.Lifecycle.OnShutdown(PhasePersistence, "db", func(_ context.Context) { record("persistence") })
	kit.Lifecycle.OnShutdown(PhaseRuntime, "rt", func(_ context.Context) { record("runtime") })
	kit.Lifecycle.OnShutdown(PhaseModules, "mod", func(_ context.Context) {
		runtime.Gosched()
		record("modules")
	})

	started := make(chan struct{})
	kit.Tasks.Go("worker", func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		record("tasks")
	})
	<-started

	// Test wake notifications.
	wakeCh, unsub := kit.Tasks.SubscribeWake()
	defer unsub()
	if seq := kit.Tasks.NotifyWake(); seq != 1 {
		t.Fatalf("expected wake seq 1, got %d", seq)
	}
	if got := <-wakeCh; got != 1 {
		t.Fatalf("expected wake channel 1, got %d", got)
	}

	ok := kit.Close(2 * time.Second)
	if !ok {
		t.Fatalf("expected clean shutdown")
	}
	if !panicCaught.Load() {
		t.Fatalf("expected panic handler to fire")
	}
	want := "modules,tasks,runtime,persistence"
	if got := strings.Join(order, ","); got != want {
		t.Fatalf("shutdown order mismatch: got %q, want %q", got, want)
	}
}

type orderPlacedEvent struct{ id int }

func (orderPlacedEvent) EventName() string { return "order.placed" }

func TestEventBusAndKeyLockAndSingleFlight(t *testing.T) {
	bus := NewEventBus()
	var mu sync.Mutex
	var seen []int
	ListenSync(bus, "audit", func(ev orderPlacedEvent) {
		mu.Lock()
		seen = append(seen, ev.id)
		mu.Unlock()
	})
	Dispatch(context.Background(), bus, orderPlacedEvent{id: 7})

	tg := NewTaskGroup(context.Background())
	Emit(bus, tg, orderPlacedEvent{id: 42})
	if !tg.Shutdown(time.Second) {
		t.Fatalf("taskgroup did not drain")
	}
	if len(seen) != 2 || seen[0] != 7 || seen[1] != 42 {
		t.Fatalf("unexpected events seen: %v", seen)
	}

	// KeyLock serialization & reclamation.
	kl := NewKeyLock[string]()
	var active, maxActive atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			unlock, err := kl.Lock(context.Background(), "doc-1")
			if err != nil {
				t.Errorf("lock failed: %v", err)
				return
			}
			cur := active.Add(1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}
			runtime.Gosched()
			active.Add(-1)
			unlock()
		})
	}
	wg.Wait()
	if maxActive.Load() != 1 {
		t.Fatalf("KeyLock allowed concurrent holders: %d", maxActive.Load())
	}
	if !kl.IsEmpty() {
		t.Fatalf("KeyLock leaked entries: %d", kl.Len())
	}

	// Cancelled waiter reclaims slot cleanly.
	unlockA, err := kl.Lock(context.Background(), "a")
	if err != nil {
		t.Fatalf("lock a failed: %v", err)
	}
	cancelCtx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
	defer cancel()
	if _, err := kl.Lock(cancelCtx, "a"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
	unlockA()
	if !kl.IsEmpty() {
		t.Fatalf("KeyLock leaked after cancelled waiter: %d", kl.Len())
	}

	// SingleFlight deduplication (deterministic via testing/synctest).
	synctest.Test(t, func(t *testing.T) {
		sf := NewSingleFlight[string, int]()
		var runs atomic.Int32
		gate := make(chan struct{})
		var sfWG sync.WaitGroup
		for range 4 {
			sfWG.Go(func() {
				val, err, _ := sf.Do("k", func() (int, error) {
					runs.Add(1)
					<-gate
					return 99, nil
				})
				if err != nil || val != 99 {
					t.Errorf("unexpected sf result: %d, %v", val, err)
				}
			})
		}
		synctest.Wait()
		close(gate)
		sfWG.Wait()
		if runs.Load() != 1 {
			t.Fatalf("expected singleflight to run once, ran %d times", runs.Load())
		}
	})
}

func TestRetryPolicy(t *testing.T) {
	t.Parallel()
	p := RetryPolicy{MaxRetries: 3, InitialBackoff: 5 * time.Millisecond, MaxBackoff: 20 * time.Millisecond}
	if p.DelayFor(0, 0) != 5*time.Millisecond || p.DelayFor(1, 0) != 10*time.Millisecond || p.DelayFor(5, 0) != 20*time.Millisecond {
		t.Fatalf("unexpected backoff progression")
	}
	if p.DelayFor(0, 120*time.Second) != MaxRetryAfter {
		t.Fatalf("Retry-After not capped")
	}
	errTransient := errors.New("transient")
	attempts := 0
	val, err := RunWithRetry(context.Background(), p, func(e error) RetryDecision {
		if errors.Is(e, errTransient) {
			return RetryNow()
		}
		return StopRetry()
	}, func(_ context.Context, attempt int) (string, error) {
		attempts++
		if attempt < 2 {
			return "", errTransient
		}
		return "ok", nil
	})
	if err != nil || val != "ok" || attempts != 3 {
		t.Fatalf("unexpected retry outcome: val=%q err=%v attempts=%d", val, err, attempts)
	}
}

func TestAtomicFSAndRootedPath(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "sub", "config.json")
	if err := WriteAtomic(target, []byte(`{"v":1}`)); err != nil {
		t.Fatalf("WriteAtomic failed: %v", err)
	}
	if err := WriteAtomicPrivate(target, []byte(`{"v":2}`)); err != nil {
		t.Fatalf("WriteAtomicPrivate failed: %v", err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(target)
		if err != nil {
			t.Fatalf("stat failed: %v", err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("expected 0600 permissions, got %o", info.Mode().Perm())
		}
	}
	entries, err := os.ReadDir(filepath.Join(dir, "sub"))
	if err != nil {
		t.Fatalf("readdir failed: %v", err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("leftover tmp file: %s", e.Name())
		}
	}

	root, err := NewRootedPath(dir)
	if err != nil {
		t.Fatalf("NewRootedPath failed: %v", err)
	}
	if _, err := root.Join("../escape"); !errors.Is(err, ErrPathEscape) {
		t.Fatalf("expected ErrPathEscape, got %v", err)
	}
	safe, err := root.Join("sub/config.json")
	if err != nil || safe != target {
		t.Fatalf("unexpected safe join: %q %v", safe, err)
	}
}

func TestProcessAndGit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sh test")
	}
	out, err := Command("sh", "-c", "printf '0123456789'").MaxOutputBytes(4).Output(context.Background())
	if err != nil || !out.Success() || string(out.Stdout) != "0123" || !out.StdoutTruncated {
		t.Fatalf("unexpected capped output: %+v %v", out, err)
	}

	_, err = Command("sh", "-c", "sleep 5").ProcessGroup(true).Timeout(40 * time.Millisecond).Output(context.Background())
	var pe *ProcessError
	if !errors.As(err, &pe) || !pe.IsTimeout() {
		t.Fatalf("expected ProcessErrTimeout, got %v", err)
	}

	// Process trapping SIGTERM in a process group is still reaped via WaitDelay + SIGKILL.
	_, err = Command("sh", "-c", "trap '' TERM; sleep 5").ProcessGroup(true).Timeout(40 * time.Millisecond).Output(context.Background())
	if !errors.As(err, &pe) || !pe.IsTimeout() {
		t.Fatalf("expected ProcessErrTimeout for SIGTERM-trapping child, got %v", err)
	}

	// Context cancellation returns ProcessErrCancelled.
	cancelCtx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(30 * time.Millisecond)
		cancel()
	}()
	_, err = Command("sh", "-c", "sleep 5").ProcessGroup(true).Output(cancelCtx)
	if !errors.As(err, &pe) || !pe.IsCancelled() {
		t.Fatalf("expected ProcessErrCancelled, got %v", err)
	}

	// Test porcelain v2 parser directly.
	sample := "# branch.oid abc123\x00# branch.head main\x00# branch.upstream origin/main\x00# branch.ab +2 -1\x001 M. N... 100644 100644 100644 a b modified file.go\x00? untracked.txt\x00"
	st, err := ParsePorcelainV2Z([]byte(sample))
	if err != nil {
		t.Fatalf("ParsePorcelainV2Z failed: %v", err)
	}
	if st.Head != "abc123" || st.Branch != "main" || st.Ahead != 2 || st.Behind != 1 || len(st.Entries) != 2 {
		t.Fatalf("unexpected parsed git status: %+v", st)
	}
	if st.Entries[0].Path != "modified file.go" || st.Entries[0].Index != GitModified || st.Entries[1].Worktree != GitUntracked {
		t.Fatalf("unexpected entries: %+v", st.Entries)
	}

	// Real temp git repo smoke test.
	repoDir := t.TempDir()
	if _, err := Command("git", "init", "-q").Dir(repoDir).Run(context.Background()); err != nil {
		t.Skipf("git not available: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "hello.txt"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := NewGitRepo(repoDir)
	gst, err := repo.Status(context.Background())
	if err != nil {
		t.Fatalf("git status failed: %v", err)
	}
	if len(gst.Entries) != 1 || gst.Entries[0].Path != "hello.txt" || gst.Entries[0].Worktree != GitUntracked {
		t.Fatalf("unexpected real git status: %+v", gst)
	}
}
