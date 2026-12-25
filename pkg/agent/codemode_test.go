package agent

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

func makeSpec(script string) codeModeSpec {
	return codeModeSpec{
		Script:      script,
		Seed:        42,
		StartTimeMs: 1700000000000,
	}
}

func makeTask(t *testing.T, spec codeModeSpec) durable.Task {
	t.Helper()
	task := durable.NewTask(intKind, intExec)
	b, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("marshal spec: %v", err)
	}
	task.Checkpoint = b
	return task
}

func runTask(t *testing.T, s *durable.Scheduler, spec codeModeSpec) durable.Task {
	t.Helper()
	ctx := context.Background()
	started, _, err := s.Start(ctx, makeTask(t, spec))
	if err != nil {
		t.Fatalf("start task: %v", err)
	}
	done, err := s.Wait(ctx, started.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("wait task: %v", err)
	}
	return done
}

func decodeDone(t *testing.T, task durable.Task) codeModeResult {
	t.Helper()
	if task.TerminalReason != "completed" {
		t.Fatalf("terminal_reason = %q (err=%q), want completed", task.TerminalReason, task.ErrorText)
	}
	var res codeModeResult
	if err := json.Unmarshal(task.Result, &res); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
	return res
}

func TestCodeModeDeterministicReplayOverDurableScheduler(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	sched := durable.NewScheduler(store, 2)
	defer sched.Close(ctx)

	var calls atomic.Int64
	register(sched, func(_ context.Context, _ *durable.TaskContext, name string, args json.RawMessage) (json.RawMessage, error) {
		calls.Add(1)
		if name == "values" {
			return json.RawMessage(`{"items":[1,2,3]}`), nil
		}
		return args, nil
	})

	spec := makeSpec(`
		class Acc { sum(xs) { return xs.reduce((a,b)=>a+b,0); } }
		const {items}=callTool("values", {});
		const r0=rand(), r1=Math.random();
		const t0=new Date().toISOString(); vibe.sleep(0); sleep(3);
		const v=vibe.call("sum",{sum:new Acc().sum(items.map(x=>x*2)), label:` + "`t=${clock.now()}`" + `});
		return {v,t0,t1:new Date().getTime(),t2:Date.now(),r0,r1};
	`)

	r1 := decodeDone(t, runTask(t, sched, spec))
	if r1.VirtualNowMs != 1700000000003 {
		t.Fatalf("virtualNowMs = %d", r1.VirtualNowMs)
	}
	if r1.ReplayedCalls != 2 || r1.ReplayedSleeps != 2 {
		t.Fatalf("replayed calls=%d sleeps=%d", r1.ReplayedCalls, r1.ReplayedSleeps)
	}
	if r1.ExecutedSteps <= 5 {
		t.Fatalf("executedSteps = %d", r1.ExecutedSteps)
	}
	r2 := decodeDone(t, runTask(t, sched, spec))
	if string(r1.Value) != string(r2.Value) {
		t.Fatalf("non-deterministic output:\n%s\nvs\n%s", string(r1.Value), string(r2.Value))
	}
	if calls.Load() != 4 {
		t.Fatalf("calls = %d, want 4", calls.Load())
	}
}

func TestCodeModeCrashRecoveryWithoutRepeatingSiblingOrSleep(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "server.db")
	store, err := durable.OpenSQLiteFileStore(ctx, dbPath)
	if err != nil {
		t.Fatalf("open file store: %v", err)
	}
	sched := durable.NewScheduler(store, 2)

	entered := make(chan struct{}, 1)
	var firstCalls atomic.Int64
	register(sched, func(ctx context.Context, tc *durable.TaskContext, name string, _ json.RawMessage) (json.RawMessage, error) {
		if name == "first" {
			firstCalls.Add(1)
			return json.RawMessage(`"product"`), nil
		}
		select {
		case entered <- struct{}{}:
		default:
		}
		select {
		case <-tc.Context().Done():
		case <-time.After(10 * time.Second):
		}
		return nil, durable.NewError(durable.ErrInvalid, "interrupted")
	})

	started, _, err := sched.Start(ctx, makeTask(t, makeSpec("const a=call('first'); sleep(1); return call('second', {a});")))
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for second tool entry")
	}
	sched.Close(ctx)
	if err := store.Close(ctx); err != nil {
		t.Fatalf("close store: %v", err)
	}

	fresh, err := durable.OpenSQLiteFileStore(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = fresh.Close(ctx) }()
	sched2 := durable.NewScheduler(fresh, 2)
	defer sched2.Close(ctx)
	register(sched2, func(_ context.Context, _ *durable.TaskContext, name string, args json.RawMessage) (json.RawMessage, error) {
		if name != "second" {
			t.Errorf("unexpected re-execution of %q", name)
		}
		return args, nil
	})
	if err := sched2.Recover(ctx); err != nil {
		t.Fatalf("recover: %v", err)
	}
	done, err := sched2.Wait(ctx, started.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("wait recovered: %v", err)
	}
	r := decodeDone(t, done)
	if string(r.Value) != `{"a":"product"}` {
		t.Fatalf("value = %s", string(r.Value))
	}
	if r.ReplayedCalls != 2 || r.ReplayedSleeps != 1 || firstCalls.Load() != 1 {
		t.Fatalf("replayed calls=%d sleeps=%d firstCalls=%d", r.ReplayedCalls, r.ReplayedSleeps, firstCalls.Load())
	}
}

func TestCodeModeCatchableToolFailureAndParkedApproval(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()
	sched := durable.NewScheduler(store, 1)
	defer sched.Close(ctx)

	register(sched, func(_ context.Context, _ *durable.TaskContext, name string, args json.RawMessage) (json.RawMessage, error) {
		if name == "flaky" {
			return nil, durable.NewError(durable.ErrInvalid, "empty harvest")
		}
		return args, nil
	})
	res := decodeDone(t, runTask(t, sched, makeSpec("let caught=''; try{vibe.call('flaky');}catch(e){caught=e.message;} sleep(0); return callTool('ok',{caught});")))
	if !strings.Contains(string(res.Value), "empty harvest") || res.ReplayedCalls != 2 {
		t.Fatalf("unexpected catchable failure result: %+v (%s)", res, string(res.Value))
	}

	// Parked tool retains conversation identity and resumes on approval.
	store2, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open2: %v", err)
	}
	defer func() { _ = store2.Close(ctx) }()
	sched2 := durable.NewScheduler(store2, 1)
	defer sched2.Close(ctx)

	parkedID := make(chan string, 1)
	registerWith(sched2, func(_ context.Context, tc *durable.TaskContext, name string, args json.RawMessage) (durable.Transition, error) {
		if tc.Task.IsModelTask || tc.Task.ConversationID != "conv" || name != "remember" {
			t.Errorf("unexpected tool context: %+v name=%s", tc.Task, name)
		}
		if tc.Signal == nil {
			parkedID <- tc.Task.ID
			return durable.WaitSignal(run, nil, "approved"), nil
		}
		return durable.Complete(args), nil
	})
	task := makeTask(t, makeSpec("return vibe.call('remember',{value:'keep'})"))
	task.ConversationID = "conv"
	parent, _, err := sched2.Start(ctx, task)
	if err != nil {
		t.Fatalf("start parked: %v", err)
	}
	childID := <-parkedID
	if _, _, err := sched2.SendSignal(ctx, childID, "approved", "one", json.RawMessage(`"ok"`)); err != nil {
		t.Fatalf("send signal: %v", err)
	}
	done, err := sched2.Wait(ctx, parent.ID, 5*time.Second)
	if err != nil {
		t.Fatalf("wait parked parent: %v", err)
	}
	r2 := decodeDone(t, done)
	if string(r2.Value) != `{"value":"keep"}` {
		t.Fatalf("parked result = %s", string(r2.Value))
	}
}
