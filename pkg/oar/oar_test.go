package oar

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/oar/mcp"
)

const testEventTimeout = 10 * time.Second

func testOpts(t *testing.T) core.SessionOptions {
	t.Helper()
	return core.SessionOptions{Cwd: t.TempDir()}
}

func textContent(s string) []core.ContentBlock {
	return []core.ContentBlock{core.TextBlock(s)}
}

func untilEvent(t *testing.T, ch <-chan core.Event, stop func(*core.EventKind) bool) []core.Event {
	t.Helper()
	deadline := time.NewTimer(testEventTimeout)
	defer deadline.Stop()
	var out []core.Event
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				t.Fatalf("event channel closed before stop event (collected %d events)", len(out))
			}
			out = append(out, ev)
			if stop(&ev.Kind) {
				return out
			}
		case <-deadline.C:
			t.Fatalf("timed out waiting for event (collected %d events)", len(out))
		}
	}
}

func isTurnFinished(k *core.EventKind) bool {
	return k.Type == core.EventTurnFinished
}

func collectTexts(events []core.Event) string {
	var b strings.Builder
	for _, ev := range events {
		if ev.Kind.Type == core.EventTextDelta {
			b.WriteString(ev.Kind.Text)
		}
	}
	return b.String()
}

func fixturePath(t *testing.T, name string) string {
	t.Helper()
	return filepath.Join("testdata", "fixtures", name)
}

type fixtureWireRow struct {
	Dir  string          `json:"dir"`
	Line json.RawMessage `json:"line"`
}

func loadFixtureDir(t *testing.T, name, dir string) []json.RawMessage {
	t.Helper()
	data, err := os.ReadFile(fixturePath(t, name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	var out []json.RawMessage
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var row fixtureWireRow
		if json.Unmarshal(line, &row) == nil && row.Dir == dir && len(row.Line) > 0 {
			cp := make(json.RawMessage, len(row.Line))
			copy(cp, row.Line)
			out = append(out, cp)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("scan fixture %s: %v", name, err)
	}
	return out
}

// ---- Scripted runtime & session core tests ---------------------------------

func TestScriptedEverySubscriberGetsEveryEventInOrder(t *testing.T) {
	ctx := context.Background()
	rt := NewScriptedRuntime("s", EchoScript())
	sess, err := rt.Open(ctx, testOpts(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	a := sess.Events()
	b := sess.Events()
	if err := sess.Prompt(ctx, textContent("hello")); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	ea := untilEvent(t, a, isTurnFinished)
	eb := untilEvent(t, b, isTurnFinished)
	if len(ea) != len(eb) {
		t.Fatalf("subscriber event counts differ: %d vs %d", len(ea), len(eb))
	}
	for i := range ea {
		if ea[i].Seq != eb[i].Seq || ea[i].Kind.Type != eb[i].Kind.Type {
			t.Fatalf("event[%d] mismatch: %+v vs %+v", i, ea[i], eb[i])
		}
		if len(ea[i].AgentPath) != 0 {
			t.Fatalf("expected empty agent path, got %v", ea[i].AgentPath)
		}
		if i > 0 && ea[i-1].Seq >= ea[i].Seq {
			t.Fatalf("seq did not strictly increase: %d >= %d", ea[i-1].Seq, ea[i].Seq)
		}
	}
	if got := collectTexts(ea); got != "hello" {
		t.Fatalf("texts = %q, want %q", got, "hello")
	}
}

func TestScriptedStatusFollowsTurn(t *testing.T) {
	ctx := context.Background()
	rt := NewScriptedRuntime("s", NewScript().Turn([]Step{StepSleepMs(60), StepText("ok")}))
	sess, err := rt.Open(ctx, testOpts(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.Events()
	if sess.Status() != core.StatusIdle {
		t.Fatalf("initial status = %v, want idle", sess.Status())
	}
	if err := sess.Prompt(ctx, textContent("go")); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	untilEvent(t, rx, func(k *core.EventKind) bool { return k.Type == core.EventTurnStarted })
	if sess.Status() != core.StatusRunning {
		t.Fatalf("mid-turn status = %v, want running", sess.Status())
	}
	events := untilEvent(t, rx, isTurnFinished)
	if sess.Status() != core.StatusIdle {
		t.Fatalf("post-turn status = %v, want idle", sess.Status())
	}
	if core.DeriveStatus(events) != core.StatusIdle {
		t.Fatalf("derived status = %v, want idle", core.DeriveStatus(events))
	}
}

func TestScriptedSecondPromptRejectedBusy(t *testing.T) {
	ctx := context.Background()
	rt := NewScriptedRuntime("s", NewScript().Turn([]Step{StepSleepMs(120), StepText("ok")}))
	sess, err := rt.Open(ctx, testOpts(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.Events()
	if err := sess.Prompt(ctx, textContent("one")); err != nil {
		t.Fatalf("prompt one: %v", err)
	}
	untilEvent(t, rx, func(k *core.EventKind) bool { return k.Type == core.EventTurnStarted })
	err = sess.Prompt(ctx, textContent("two"))
	if code, ok := core.RejectionCodeOf(err); !ok || code != core.RejectionBusy {
		t.Fatalf("second prompt err = %v (code=%q, ok=%v), want busy", err, code, ok)
	}
	untilEvent(t, rx, isTurnFinished)
}

func TestScriptedQueueAndWithdraw(t *testing.T) {
	ctx := context.Background()
	rt := NewScriptedRuntime("s", NewScript().Turn([]Step{StepSleepMs(80), StepText("{prompt}")}))
	sess, err := rt.Open(ctx, testOpts(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.Events()
	if err := sess.Prompt(ctx, textContent("first")); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	out, err := sess.Control(ctx, core.ActionQueue, "drop-me", "drop-id", "")
	if err != nil || out.Status != core.ControlAccepted {
		t.Fatalf("queue drop: %+v, err=%v", out, err)
	}
	if err := sess.Queue(ctx, textContent("second")); err != nil {
		t.Fatalf("queue second: %v", err)
	}
	out, err = sess.Control(ctx, core.ActionWithdraw, "drop-id", "", "")
	if err != nil || out.Status != core.ControlAccepted {
		t.Fatalf("withdraw drop-id: %+v, err=%v", out, err)
	}
	out, err = sess.Control(ctx, core.ActionWithdraw, "drop-id", "", "")
	if err != nil || out.Code != "not_found" {
		t.Fatalf("second withdraw drop-id: %+v, err=%v, want not_found", out, err)
	}

	first := untilEvent(t, rx, isTurnFinished)
	second := untilEvent(t, rx, isTurnFinished)
	if collectTexts(first) != "first" {
		t.Fatalf("first text = %q", collectTexts(first))
	}
	if collectTexts(second) != "second" {
		t.Fatalf("second text = %q", collectTexts(second))
	}
}

func TestScriptedAbortEndsTurnAsAborted(t *testing.T) {
	ctx := context.Background()
	rt := NewScriptedRuntime("s", NewScript().Turn([]Step{StepSleepMs(3000), StepText("late")}))
	sess, err := rt.Open(ctx, testOpts(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer sess.Dispose(ctx)

	rx := sess.Events()
	if err := sess.Prompt(ctx, textContent("go")); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	untilEvent(t, rx, func(k *core.EventKind) bool { return k.Type == core.EventTurnStarted })
	if err := sess.Abort(ctx); err != nil {
		t.Fatalf("abort: %v", err)
	}
	events := untilEvent(t, rx, isTurnFinished)
	last := events[len(events)-1]
	if last.Kind.Type != core.EventTurnFinished || last.Kind.Reason != core.StopAborted {
		t.Fatalf("expected aborted turn finish, got %+v", last.Kind)
	}
	if strings.Contains(collectTexts(events), "late") {
		t.Fatalf("aborted turn emitted late text")
	}
	err = sess.Abort(ctx)
	if code, ok := core.RejectionCodeOf(err); !ok || code != core.RejectionNoActiveTurn {
		t.Fatalf("second abort err = %v, want no_active_turn", err)
	}
}

func TestScriptedPermissionAllowAndDenyBranches(t *testing.T) {
	ctx := context.Background()
	rt := DemoScriptedRuntime()
	denyMsg := "no"
	cases := []struct {
		name       string
		decision   core.PermissionDecision
		expectFile bool
	}{
		{name: "allow", decision: core.AllowOnce(), expectFile: true},
		{name: "deny", decision: core.Deny(&denyMsg), expectFile: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sess, err := rt.Open(ctx, testOpts(t))
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			defer sess.Dispose(ctx)
			rx := sess.Events()
			if err := sess.Prompt(ctx, textContent("write a note")); err != nil {
				t.Fatalf("prompt: %v", err)
			}
			before := untilEvent(t, rx, func(k *core.EventKind) bool { return k.Type == core.EventPermissionRequested })
			req := before[len(before)-1].Kind
			if req.Tool != "Write" {
				t.Fatalf("tool = %q, want Write", req.Tool)
			}
			if sess.Status() != core.StatusWaitingPermission {
				t.Fatalf("status = %v, want waiting_permission", sess.Status())
			}
			if err := sess.RespondPermission(ctx, req.RequestID, tc.decision); err != nil {
				t.Fatalf("respond permission: %v", err)
			}
			after := untilEvent(t, rx, isTurnFinished)
			if len(after) == 0 || after[0].Kind.Type != core.EventPermissionResolved {
				t.Fatalf("expected first post-answer event to be permission_resolved, got %+v", after)
			}
			wrote := false
			var subagentEvents []core.Event
			for _, ev := range after {
				if ev.Kind.Type == core.EventFileChanged {
					wrote = true
				}
				if len(ev.AgentPath) > 0 {
					subagentEvents = append(subagentEvents, ev)
				}
			}
			if wrote != tc.expectFile {
				t.Fatalf("file changed = %v, want %v", wrote, tc.expectFile)
			}
			if tc.expectFile {
				if len(subagentEvents) != 1 || !slices.Equal(subagentEvents[0].AgentPath, []string{"task-1"}) {
					t.Fatalf("subagent events = %+v, want single task-1 event", subagentEvents)
				}
			}
			err = sess.RespondPermission(ctx, req.RequestID, core.AllowOnce())
			if code, ok := core.RejectionCodeOf(err); !ok || code != core.RejectionUnknownRequest {
				t.Fatalf("duplicate respond err = %v, want unknown_request", err)
			}
		})
	}
}

func TestScriptedUnsupportedOptionsRefused(t *testing.T) {
	ctx := context.Background()
	rt := NewScriptedRuntime("s", EchoScript())
	resume := "abc"
	if _, err := rt.Open(ctx, core.SessionOptions{Cwd: t.TempDir(), Resume: &resume}); err == nil {
		t.Fatalf("expected resume refusal")
	} else if ae, ok := err.(*core.AgentError); !ok || ae.Kind != core.ErrUnsupported || ae.Option != "resume" {
		t.Fatalf("unexpected error: %v", err)
	}
	model := "no-such-model"
	if _, err := rt.Open(ctx, core.SessionOptions{Cwd: t.TempDir(), Model: &model}); err == nil {
		t.Fatalf("expected model refusal")
	} else if ae, ok := err.(*core.AgentError); !ok || ae.Kind != core.ErrUnsupported || ae.Option != "model" {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := rt.Open(ctx, core.SessionOptions{Cwd: filepath.Join(t.TempDir(), "missing-dir")}); err == nil {
		t.Fatalf("expected cwd refusal")
	} else if ae, ok := err.(*core.AgentError); !ok || ae.Kind != core.ErrUnsupported || ae.Option != "cwd" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestScriptedRecordRoundTrips(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "run.jsonl")
	rt := DemoScriptedRuntime()
	opts := testOpts(t)
	opts.RecordTo = path
	sess, err := rt.Open(ctx, opts)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	rx := sess.Events()
	if err := sess.Prompt(ctx, textContent("go")); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	seen := untilEvent(t, rx, func(k *core.EventKind) bool { return k.Type == core.EventPermissionRequested })
	reqID := seen[len(seen)-1].Kind.RequestID
	if err := sess.RespondPermission(ctx, reqID, core.AllowOnce()); err != nil {
		t.Fatalf("respond: %v", err)
	}
	seen = append(seen, untilEvent(t, rx, isTurnFinished)...)
	sess.Dispose(ctx)
	seen = append(seen, untilEvent(t, rx, func(k *core.EventKind) bool { return k.Type == core.EventSessionEnded })...)

	header, read, err := core.ReadRecordWithHeader(path)
	if err != nil {
		t.Fatalf("ReadRecordWithHeader: %v", err)
	}
	if header == nil {
		t.Fatalf("expected record header")
	}
	start := -1
	for i, ev := range read {
		if ev.Seq == seen[0].Seq {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("overlap seq %d not found in recorded events", seen[0].Seq)
	}
	slice := read[start:]
	if len(slice) != len(seen) {
		t.Fatalf("recorded len %d != seen len %d", len(slice), len(seen))
	}
	for i := range seen {
		if slice[i].Seq != seen[i].Seq || !slices.Equal(slice[i].AgentPath, seen[i].AgentPath) || slice[i].Kind.Type != seen[i].Kind.Type {
			t.Fatalf("record[%d] mismatch: %+v vs %+v", i, slice[i], seen[i])
		}
	}
}

type testRecordingObserver struct {
	targetSession string
	session       core.Session
	mu            sync.Mutex
	events        []core.Event
	doneCh        chan struct{}
	once          sync.Once
}

func (o *testRecordingObserver) OnEvent(sessionID string, event core.Event) {
	if sessionID != o.targetSession {
		return
	}
	// Re-entering session accessors proves observer runs outside SessionCore lock.
	_ = o.session.Status()
	_ = o.session.Records()
	o.mu.Lock()
	o.events = append(o.events, event)
	o.mu.Unlock()
	if event.Kind.Type == core.EventTurnFinished {
		o.once.Do(func() { close(o.doneCh) })
	}
}

func TestObserverReceivesEventsOutsideLockAndStopsWhenCleared(t *testing.T) {
	ctx := context.Background()
	core.SetObserver(nil)
	defer core.SetObserver(nil)
	if core.HasObserver() {
		t.Fatalf("expected no observer initially")
	}

	rt := NewScriptedRuntime("s", EchoScript())
	caps := rt.Capabilities()
	caps.Resume = true
	rt.WithCapabilities(caps)

	resumeID := "observer-test-session-1"
	opts := testOpts(t)
	opts.Resume = &resumeID
	sess, err := rt.Open(ctx, opts)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if sess.ID() != resumeID {
		t.Fatalf("session id = %q, want %q", sess.ID(), resumeID)
	}

	obs := &testRecordingObserver{
		targetSession: resumeID,
		session:       sess,
		doneCh:        make(chan struct{}),
	}
	core.SetObserver(obs)
	if !core.HasObserver() {
		t.Fatalf("expected HasObserver() true")
	}

	rx := sess.Events()
	if err := sess.Prompt(ctx, textContent("hello")); err != nil {
		t.Fatalf("prompt: %v", err)
	}
	untilEvent(t, rx, isTurnFinished)
	select {
	case <-obs.doneCh:
	case <-time.After(testEventTimeout):
		t.Fatalf("observer did not see TurnFinished")
	}

	obs.mu.Lock()
	firstCount := len(obs.events)
	sawHello := collectTexts(obs.events) == "hello"
	obs.mu.Unlock()
	if !sawHello {
		t.Fatalf("observer did not capture text delta 'hello'")
	}
	core.SetObserver(nil)
	if core.HasObserver() {
		t.Fatalf("expected HasObserver() false after clear")
	}

	if err := sess.Prompt(ctx, textContent("world")); err != nil {
		t.Fatalf("second prompt: %v", err)
	}
	untilEvent(t, rx, isTurnFinished)
	sess.Dispose(ctx)
	untilEvent(t, rx, func(k *core.EventKind) bool { return k.Type == core.EventSessionEnded })

	obs.mu.Lock()
	afterCount := len(obs.events)
	obs.mu.Unlock()
	if afterCount != firstCount {
		t.Fatalf("cleared observer received extra events: %d -> %d", firstCount, afterCount)
	}
}

func TestTraceIDPropagatesToVoyageAndOmitsNoneOrZero(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "traced.jsonl")
	rt := NewScriptedRuntime("s", NewScript().Turn([]Step{StepSleepMs(30), StepText("{prompt}")}))
	opts := testOpts(t)
	opts.RecordTo = path
	sess, err := rt.Open(ctx, opts)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	rx := sess.Events()

	if err := sess.PromptWith(ctx, textContent("turn-none"), core.TurnOptions{}); err != nil {
		t.Fatalf("turn-none: %v", err)
	}
	untilEvent(t, rx, isTurnFinished)

	zero := "0"
	if err := sess.PromptWith(ctx, textContent("turn-zero"), core.TurnOptions{TraceID: &zero}); err != nil {
		t.Fatalf("turn-zero: %v", err)
	}
	untilEvent(t, rx, isTurnFinished)

	traceA := "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	traceB := "01ARZ3NDEKTSV4RRFFQ69G5FAW"
	if err := sess.PromptWith(ctx, textContent("turn-traced"), core.TurnOptions{TraceID: &traceA}); err != nil {
		t.Fatalf("turn-traced: %v", err)
	}
	if err := sess.QueueWith(ctx, textContent("turn-queued"), core.TurnOptions{TraceID: &traceB}); err != nil {
		t.Fatalf("turn-queued: %v", err)
	}
	untilEvent(t, rx, isTurnFinished)
	untilEvent(t, rx, isTurnFinished)

	if err := sess.Prompt(ctx, textContent("turn-after")); err != nil {
		t.Fatalf("turn-after: %v", err)
	}
	untilEvent(t, rx, isTurnFinished)
	sess.Dispose(ctx)
	untilEvent(t, rx, func(k *core.EventKind) bool { return k.Type == core.EventSessionEnded })

	rawBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read jsonl: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawBytes)), "\n")
	rawRows := lines[1:]

	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open jsonl: %v", err)
	}
	defer f.Close()
	vr, err := core.NewVoyageReader(f)
	if err != nil {
		t.Fatalf("NewVoyageReader: %v", err)
	}
	var records []core.VoyageRecord
	for {
		rec, err := vr.Read()
		if err != nil {
			t.Fatalf("voyage read: %v", err)
		}
		if rec == nil {
			break
		}
		records = append(records, *rec)
	}
	if len(records) != len(rawRows) {
		t.Fatalf("records=%d != rawRows=%d", len(records), len(rawRows))
	}

	findText := func(needle string) (core.VoyageRecord, string) {
		for i, rec := range records {
			for _, evRaw := range rec.Events {
				var ev struct {
					Kind string `json:"kind"`
					Text string `json:"text"`
				}
				if json.Unmarshal(evRaw, &ev) == nil && ev.Kind == "text_delta" && ev.Text == needle {
					return rec, rawRows[i]
				}
			}
		}
		t.Fatalf("missing text_delta record for %q", needle)
		return core.VoyageRecord{}, ""
	}

	for _, unset := range []string{"turn-none", "turn-zero", "turn-after"} {
		rec, line := findText(unset)
		if rec.TraceID != nil {
			t.Fatalf("%s traceId = %q, want nil", unset, *rec.TraceID)
		}
		if strings.Contains(line, `"traceId"`) {
			t.Fatalf("%s raw JSON must omit traceId: %s", unset, line)
		}
	}
	for _, tc := range []struct{ label, want string }{
		{"turn-traced", traceA},
		{"turn-queued", traceB},
	} {
		rec, line := findText(tc.label)
		if rec.TraceID == nil || *rec.TraceID != tc.want {
			t.Fatalf("%s traceId = %v, want %q", tc.label, rec.TraceID, tc.want)
		}
		if !strings.Contains(line, tc.want) {
			t.Fatalf("%s raw JSON missing %q: %s", tc.label, tc.want, line)
		}
	}
}

func TestSessionLevelTraceIDAndTurnOverride(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "session-traced.jsonl")
	rt := NewScriptedRuntime("s", NewScript().Turn([]Step{StepText("{prompt}")}))
	sessionTrace := "01ARZ3NDEKTSV4RRFFQ69G5FAV"
	turnTrace := "01ARZ3NDEKTSV4RRFFQ69G5FAW"
	opts := testOpts(t)
	opts.RecordTo = path
	opts.TraceID = &sessionTrace
	sess, err := rt.Open(ctx, opts)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	rx := sess.Events()

	_ = sess.Prompt(ctx, textContent("inherits-session"))
	untilEvent(t, rx, isTurnFinished)
	_ = sess.PromptWith(ctx, textContent("overrides-turn"), core.TurnOptions{TraceID: &turnTrace})
	untilEvent(t, rx, isTurnFinished)
	_ = sess.Prompt(ctx, textContent("back-to-session"))
	untilEvent(t, rx, isTurnFinished)
	sess.Dispose(ctx)
	untilEvent(t, rx, func(k *core.EventKind) bool { return k.Type == core.EventSessionEnded })

	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer f.Close()
	vr, err := core.NewVoyageReader(f)
	if err != nil {
		t.Fatalf("voyage reader: %v", err)
	}
	var records []core.VoyageRecord
	for {
		rec, err := vr.Read()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if rec == nil {
			break
		}
		records = append(records, *rec)
	}
	traceFor := func(needle string) string {
		for _, rec := range records {
			for _, evRaw := range rec.Events {
				var ev struct {
					Kind string `json:"kind"`
					Text string `json:"text"`
				}
				if json.Unmarshal(evRaw, &ev) == nil && ev.Kind == "text_delta" && ev.Text == needle {
					if rec.TraceID == nil {
						return ""
					}
					return *rec.TraceID
				}
			}
		}
		t.Fatalf("missing %q", needle)
		return ""
	}
	if got := traceFor("inherits-session"); got != sessionTrace {
		t.Fatalf("inherits-session = %q, want %q", got, sessionTrace)
	}
	if got := traceFor("overrides-turn"); got != turnTrace {
		t.Fatalf("overrides-turn = %q, want %q", got, turnTrace)
	}
	if got := traceFor("back-to-session"); got != sessionTrace {
		t.Fatalf("back-to-session = %q, want %q", got, sessionTrace)
	}
}

func TestCoreSessionRecordsDiskBackedAndInMemoryCap(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "recorded.jsonl")
	rt := NewScriptedRuntime("s", EchoScript())
	opts := testOpts(t)
	opts.RecordTo = path
	sess, err := rt.Open(ctx, opts)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	rx := sess.Events()
	_ = sess.Prompt(ctx, textContent("disk-backed"))
	untilEvent(t, rx, isTurnFinished)
	fromDisk := sess.Records()
	foundDisk := false
	for _, rec := range fromDisk {
		for _, evRaw := range rec.Events {
			if strings.Contains(string(evRaw), `"disk-backed"`) {
				foundDisk = true
			}
		}
	}
	if !foundDisk {
		t.Fatalf("records() did not return persisted disk-backed text_delta")
	}
	sess.Dispose(ctx)
	untilEvent(t, rx, func(k *core.EventKind) bool { return k.Type == core.EventSessionEnded })

	// Unrecorded history capped at 1024 records.
	steps := make([]Step, 0, 1100)
	for range 1100 {
		steps = append(steps, StepText("chunk"))
	}
	bigRt := NewScriptedRuntime("s", NewScript().Turn(steps))
	memSess, err := bigRt.Open(ctx, testOpts(t))
	if err != nil {
		t.Fatalf("open mem: %v", err)
	}
	memRx := memSess.Events()
	_ = memSess.Prompt(ctx, textContent("go"))
	untilEvent(t, memRx, isTurnFinished)
	capped := memSess.Records()
	if len(capped) != core.RecordHistoryLimit {
		t.Fatalf("in-memory record len = %d, want %d", len(capped), core.RecordHistoryLimit)
	}
	for i := 1; i < len(capped); i++ {
		if capped[i-1].Seq >= capped[i].Seq {
			t.Fatalf("records not strictly ordered at %d", i)
		}
	}
	memSess.Dispose(ctx)
	untilEvent(t, memRx, func(k *core.EventKind) bool { return k.Type == core.EventSessionEnded })
}

func TestAntigravityProbesStartAgent(t *testing.T) {
	reg := DefaultRuntimes()
	agy := reg.Get("antigravity")
	if agy == nil {
		agy = reg.Get("acp:antigravity")
	}
	if agy == nil {
		t.Fatalf("antigravity runtime not registered in DefaultRuntimes()")
	}
	if agy.ProbesStartAgent() {
		t.Fatalf("antigravity ProbesStartAgent() = true, want false")
	}
	generic := reg.Get("opencode")
	if generic == nil {
		generic = reg.Get("acp:opencode")
	}
	if generic == nil {
		t.Fatalf("opencode runtime not registered in DefaultRuntimes()")
	}
	if !generic.ProbesStartAgent() {
		t.Fatalf("generic ACP ProbesStartAgent() = false, want true")
	}
}

func TestAccountingRootOnlyCumulativeAndAntigravityAdditive(t *testing.T) {
	// 1) Root-only per-turn accounting (qwen).
	sc := core.NewSessionCore("qwen", "meter", nil)
	rx := sc.Subscribe(false)
	runTurn := func(rootUsage, childUsage string) (*uint64, *uint64) {
		if err := sc.BeginTurn("run"); err != nil {
			t.Fatalf("BeginTurn: %v", err)
		}
		if rootUsage != "" {
			raw := `{"type":"result","usage":` + rootUsage + `}`
			sc.RecordRaw("result", nil, raw, json.RawMessage(raw)).Close()
		}
		if childUsage != "" {
			raw := `{"type":"result","usage":` + childUsage + `}`
			sc.RecordRaw("result", []string{"child"}, raw, json.RawMessage(raw)).Close()
		}
		sc.EmitRoot(core.EventKind{Type: core.EventTurnFinished, Reason: core.StopCompleted})
		for {
			ev := <-rx
			if ev.Kind.Type == core.EventTurnFinished {
				return ev.Kind.Usage.InputTokens, ev.Kind.Usage.OutputTokens
			}
		}
	}
	in, out := runTurn(`{"input_tokens":30,"output_tokens":12}`, `{"input_tokens":999,"output_tokens":88}`)
	if in == nil || *in != 30 || out == nil || *out != 12 {
		t.Fatalf("turn 1 = (%v,%v), want (30,12)", in, out)
	}
	if in, out = runTurn("", ""); in != nil || out != nil {
		t.Fatalf("turn 2 = (%v,%v), want (nil,nil)", in, out)
	}
	if in, out = runTurn(`{"input_tokens":35}`, ""); in != nil || out != nil {
		t.Fatalf("turn 3 = (%v,%v), want (nil,nil)", in, out)
	}
	if in, out = runTurn(`{"input_tokens":2,"output_tokens":0}`, ""); in == nil || *in != 2 || out == nil || *out != 0 {
		t.Fatalf("turn 4 = (%v,%v), want (2,0)", in, out)
	}
	if in, out = runTurn("", `{"input_tokens":100,"output_tokens":50}`); in != nil || out != nil {
		t.Fatalf("turn 5 = (%v,%v), want (nil,nil)", in, out)
	}

	// 2) Cumulative requires known preceding boundary (claude).
	csc := core.NewSessionCore("claude", "cumulative", nil)
	crx := csc.Subscribe(false)
	runCum := func(has bool, inp, outp uint64) (*uint64, *uint64) {
		_ = csc.BeginTurn("work")
		if has {
			raw, _ := json.Marshal(struct {
				Type       string `json:"type"`
				ModelUsage struct {
					Model struct {
						InputTokens  uint64 `json:"inputTokens"`
						OutputTokens uint64 `json:"outputTokens"`
					} `json:"model"`
				} `json:"modelUsage"`
			}{
				Type: "result",
				ModelUsage: struct {
					Model struct {
						InputTokens  uint64 `json:"inputTokens"`
						OutputTokens uint64 `json:"outputTokens"`
					} `json:"model"`
				}{Model: struct {
					InputTokens  uint64 `json:"inputTokens"`
					OutputTokens uint64 `json:"outputTokens"`
				}{InputTokens: inp, OutputTokens: outp}},
			})
			csc.RecordRaw("result", nil, string(raw), raw).Close()
		}
		csc.EmitRoot(core.EventKind{Type: core.EventTurnFinished, Reason: core.StopCompleted})
		for {
			ev := <-crx
			if ev.Kind.Type == core.EventTurnFinished {
				return ev.Kind.Usage.InputTokens, ev.Kind.Usage.OutputTokens
			}
		}
	}
	if in, out = runCum(true, 8, 2); in == nil || *in != 8 || out == nil || *out != 2 {
		t.Fatalf("cum 1 = (%v,%v), want (8,2)", in, out)
	}
	if in, out = runCum(false, 0, 0); in != nil || out != nil {
		t.Fatalf("cum 2 = (%v,%v), want (nil,nil)", in, out)
	}
	if in, out = runCum(true, 21, 6); in != nil || out != nil {
		t.Fatalf("cum 3 = (%v,%v), want (nil,nil)", in, out)
	}
	if in, out = runCum(true, 24, 7); in == nil || *in != 3 || out == nil || *out != 1 {
		t.Fatalf("cum 4 = (%v,%v), want (3,1)", in, out)
	}

	// 3) Antigravity additive Gemini totals even when resumed.
	asc := core.NewSessionCore("antigravity", "agy-meter", nil)
	asc.ResumeMeter(json.RawMessage("null"), "acp_resume_baseline_unknown")
	arx := asc.Subscribe(false)
	_ = asc.BeginTurn("first")
	frame := `{"sessionId":"agy-meter","update":{"sessionUpdate":"usage_update","used":12000,"size":1000000,"usage":{"inputTokens":400,"cachedReadTokens":1600,"cachedWriteTokens":200,"outputTokens":150,"thoughtTokens":350}}}`
	asc.RecordRaw("session/update/usage_update", nil, frame, json.RawMessage(frame)).Close()
	asc.EmitRoot(core.EventKind{Type: core.EventTurnFinished, Reason: core.StopCompleted})
	var agyUsage core.Usage
	for {
		ev := <-arx
		if ev.Kind.Type == core.EventTurnFinished {
			agyUsage = ev.Kind.Usage
			break
		}
	}
	if agyUsage.InputTokens == nil || *agyUsage.InputTokens != 2000 {
		t.Fatalf("agy input = %v, want 2000", agyUsage.InputTokens)
	}
	if agyUsage.OutputTokens == nil || *agyUsage.OutputTokens != 500 {
		t.Fatalf("agy output = %v, want 500", agyUsage.OutputTokens)
	}
	if agyUsage.CacheReadTokens == nil || *agyUsage.CacheReadTokens != 1600 {
		t.Fatalf("agy cache_read = %v, want 1600", agyUsage.CacheReadTokens)
	}
	if agyUsage.CacheWriteTokens == nil || *agyUsage.CacheWriteTokens != 200 {
		t.Fatalf("agy cache_write = %v, want 200", agyUsage.CacheWriteTokens)
	}
	if agyUsage.ReasoningTokens == nil || *agyUsage.ReasoningTokens != 350 {
		t.Fatalf("agy reasoning = %v, want 350", agyUsage.ReasoningTokens)
	}
	if agyUsage.ContextUsedTokens == nil || *agyUsage.ContextUsedTokens != 12000 {
		t.Fatalf("agy ctx used = %v, want 12000", agyUsage.ContextUsedTokens)
	}
	if agyUsage.ContextWindowTokens == nil || *agyUsage.ContextWindowTokens != 1000000 {
		t.Fatalf("agy ctx window = %v, want 1000000", agyUsage.ContextWindowTokens)
	}
}

// ---- Voyage golden fixture, SubagentPool, Registry -------------------------

func TestGoVoyageGoldenRoundTripAndRejectsBrokenEvidence(t *testing.T) {
	gold, err := os.ReadFile(fixturePath(t, "go-voyage.jsonl"))
	if err != nil {
		t.Fatalf("read go-voyage.jsonl: %v", err)
	}
	reader, err := core.NewVoyageReader(bytes.NewReader(gold))
	if err != nil {
		t.Fatalf("NewVoyageReader: %v", err)
	}
	var buf bytes.Buffer
	writer, err := core.NewVoyageWriter(&buf, reader.Header)
	if err != nil {
		t.Fatalf("NewVoyageWriter: %v", err)
	}
	var rows []core.VoyageRecord
	for {
		rec, err := reader.Read()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if rec == nil {
			break
		}
		if err := writer.Write(rec); err != nil {
			t.Fatalf("write: %v", err)
		}
		rows = append(rows, *rec)
	}
	if len(rows) != 3 {
		t.Fatalf("rows len = %d, want 3", len(rows))
	}
	if !bytes.Equal(rows[0].Raw, []byte{0, 1, 255}) {
		t.Fatalf("rows[0].Raw = %v, want [0 1 255]", rows[0].Raw)
	}
	if len(rows[0].AgentPath) != 0 || !slices.Equal(rows[1].AgentPath, []string{"child"}) {
		t.Fatalf("unexpected agent paths: %v, %v", rows[0].AgentPath, rows[1].AgentPath)
	}
	if err := writer.Write(&rows[2]); err == nil {
		t.Fatalf("expected non-monotonic seq write error")
	}

	restored, err := core.NewVoyageReader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("restored reader: %v", err)
	}
	for i, want := range rows {
		got, err := restored.Read()
		if err != nil || got == nil {
			t.Fatalf("restored[%d]: got=%v err=%v", i, got, err)
		}
		if got.Seq != want.Seq || got.SessionID != want.SessionID || !bytes.Equal(got.Raw, want.Raw) {
			t.Fatalf("restored[%d] mismatch: %+v vs %+v", i, got, want)
		}
	}
	if rec, err := restored.Read(); err != nil || rec != nil {
		t.Fatalf("expected EOF, got rec=%v err=%v", rec, err)
	}

	header := `{"format":"oar-voyage/3","version":3}` + "\n"
	for _, bad := range []string{
		`{"seq":0,"kind":"frame","sessionId":"1","agentPath":null}`,
		`{"seq":-1,"kind":"frame","sessionId":"1","agentPath":[]}`,
		`{"seq":0,"kind":"frame","sessionId":"","agentPath":[]}`,
		`{"seq":0,"kind":"frame","sessionId":"1","agentPath":[],"raw":"!"}`,
	} {
		r, err := core.NewVoyageReader(strings.NewReader(header + bad + "\n"))
		if err != nil {
			t.Fatalf("reader for bad: %v", err)
		}
		if _, err := r.Read(); err == nil {
			t.Fatalf("expected error for broken record %s", bad)
		}
	}
}

func TestSubagentPoolSlotsAndLimits(t *testing.T) {
	ctx := context.Background()
	zero := 0
	pool := NewSubagentPoolWithLimits(DefaultRuntimes(), 1, 1, &zero)
	cwd := t.TempDir()
	mkOpts := func() core.SessionOptions { return core.SessionOptions{Cwd: cwd} }

	if _, err := pool.Spawn(ctx, "missing", mkOpts()); err == nil {
		t.Fatalf("expected missing runtime error")
	}
	if pool.Active() != 0 {
		t.Fatalf("active = %d, want 0", pool.Active())
	}
	first, err := pool.Spawn(ctx, "scripted", mkOpts())
	if err != nil {
		t.Fatalf("spawn first: %v", err)
	}
	if _, err := pool.Spawn(ctx, "scripted", mkOpts()); err == nil {
		t.Fatalf("expected concurrency_limit")
	} else if code, _ := core.RejectionCodeOf(err); code != "concurrency_limit" {
		t.Fatalf("expected concurrency_limit, got %v", err)
	}
	first.Dispose(ctx)
	if pool.Active() != 0 {
		t.Fatalf("active after dispose = %d, want 0", pool.Active())
	}
	next, err := pool.Spawn(ctx, "scripted", mkOpts())
	if err != nil {
		t.Fatalf("spawn next: %v", err)
	}
	pool.Close(ctx)
	if pool.Active() != 0 {
		t.Fatalf("active after close = %d, want 0", pool.Active())
	}
	res, err := next.Control(ctx, core.ActionPrompt, "later", "", "")
	if err != nil || res.Status != core.ControlNotRunning {
		t.Fatalf("control after pool close = %+v, err=%v, want NotRunning", res, err)
	}
	if _, err := pool.Spawn(ctx, "scripted", mkOpts()); err == nil {
		t.Fatalf("expected pool_closed")
	} else if code, _ := core.RejectionCodeOf(err); code != "pool_closed" {
		t.Fatalf("expected pool_closed, got %v", err)
	}
	if d, err := ParseDepth(""); err != nil || d != 0 {
		t.Fatalf("ParseDepth('') = %d, %v", d, err)
	}
	if _, err := ParseDepth("-1"); err == nil {
		t.Fatalf("expected negative depth error")
	}
	one := 1
	capped := NewSubagentPoolWithLimits(DefaultRuntimes(), 1, 1, &one)
	if _, err := capped.Spawn(ctx, "scripted", mkOpts()); err == nil {
		t.Fatalf("expected depth_limit")
	} else if code, _ := core.RejectionCodeOf(err); code != "depth_limit" {
		t.Fatalf("expected depth_limit, got %v", err)
	}
}

func TestDefaultRegistrySpecsAndRefusalsPrecedeSpawn(t *testing.T) {
	ctx := context.Background()
	if _, ok := core.LookupRuntimeSpec("unknown-harness"); ok {
		t.Fatalf("unknown-harness must not be in BuiltinRuntimeSpecs")
	}
	reg := DefaultRuntimes()
	for _, id := range []string{"claude", "codex", "antigravity", "dsh", "grok", "kimi", "codebuddy", "opencode", "qwen", "qoder", "scripted"} {
		if reg.Get(id) == nil {
			t.Fatalf("missing default runtime %q", id)
		}
	}
	if reg.Get("vibevalley") != nil || reg.Get("acp:gemini") != nil {
		t.Fatalf("unexpected runtime registered")
	}
	if _, err := reg.Require("nope"); err == nil {
		t.Fatalf("expected UnknownRuntimeError")
	} else if ae, ok := err.(*core.AgentError); !ok || ae.Kind != core.ErrUnknownRuntime {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, spec := range core.BuiltinRuntimeSpecs {
		if spec.ID == "vivian" {
			continue
		}
		rt := reg.Get(spec.ID)
		if rt == nil {
			t.Fatalf("missing builtin runtime %s", spec.ID)
		}
		if rt.DisplayName() != spec.DisplayName {
			t.Fatalf("%s displayName = %q, want %q", spec.ID, rt.DisplayName(), spec.DisplayName)
		}
		if rt.Capabilities() != spec.Capabilities {
			t.Fatalf("%s capabilities drift: %+v vs %+v", spec.ID, rt.Capabilities(), spec.Capabilities)
		}
		if !slices.Equal(core.RuntimeRefusedOptions(spec.ID), spec.RefusedOptions) {
			t.Fatalf("%s refused options drift", spec.ID)
		}
	}
	for _, rt := range reg.List() {
		if rt.ID() == "scripted" {
			continue
		}
		if _, ok := core.LookupRuntimeSpec(rt.ID()); !ok {
			t.Fatalf("registered runtime %s missing from BuiltinRuntimeSpecs", rt.ID())
		}
	}

	dir := t.TempDir()
	missingBin := filepath.Join(dir, "does-not-exist")
	for _, id := range []string{"claude", "codex", "dsh", "opencode", "grok", "kimi", "codebuddy", "qwen", "qoder"} {
		rt, err := reg.Require(id)
		if err != nil {
			t.Fatalf("require %s: %v", id, err)
		}
		for _, opt := range rt.RefusedOptions() {
			o := core.SessionOptions{Cwd: dir, BinPath: missingBin}
			s := "val"
			switch opt {
			case core.OptSystemPrompt:
				o.SystemPrompt = &s
			case core.OptAppendSystemPrompt:
				o.AppendSystemPrompt = &s
			case core.OptEffort:
				o.Effort = &s
			case core.OptDisallowedTools:
				o.DisallowedTools = []string{"write"}
			case core.OptAllowedTools:
				o.AllowedTools = []string{"read"}
			case core.OptAdditionalDirectories:
				o.AdditionalDirectories = []string{dir}
			case core.OptOutputSchema:
				o.OutputSchema = json.RawMessage(`{"type":"object"}`)
			case core.OptName:
				o.Name = &s
			case core.OptServiceTier:
				o.ServiceTier = &s
			case core.OptLaunchArgs:
				o.LaunchArgs = []string{"flag"}
			}
			_, openErr := rt.Open(ctx, o)
			if ae, ok := openErr.(*core.AgentError); !ok || ae.Kind != core.ErrUnsupported {
				t.Fatalf("%s %v: expected ErrUnsupported before spawn, got %v", id, opt, openErr)
			}
		}
	}
}

func TestSetBinaryWinsOverPathAndCanBeDropped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("executable bit check is POSIX-specific")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "my-claude")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho 9.9.9\n"), 0o755); err != nil {
		t.Fatalf("write fake: %v", err)
	}
	const cmd = "vibevalley-test-agent"
	defer core.SetBinary(cmd, "")
	core.SetBinary(cmd, fake)
	if got, ok := core.FindBinary(cmd); !ok || got != fake {
		t.Fatalf("FindBinary = (%q, %v), want (%q, true)", got, ok, fake)
	}
	core.SetBinary(cmd, filepath.Join(dir, "missing"))
	if _, ok := core.FindBinary(cmd); ok {
		t.Fatalf("missing override should not resolve")
	}
	core.SetBinary(cmd, "")
	if _, ok := core.FindBinary(cmd); ok {
		t.Fatalf("cleared override should not resolve")
	}
}

// ---- Claude projector & driver offline tests -------------------------------

func runClaudeFixture(t *testing.T, name string) []ClaudeOut {
	t.Helper()
	p := NewClaudeProjector()
	var out []ClaudeOut
	for _, msg := range loadFixtureDir(t, name, "recv") {
		out = append(out, p.Feed(msg)...)
	}
	return out
}

func claudeOutKinds(out []ClaudeOut) []core.EventKind {
	var kinds []core.EventKind
	for _, o := range out {
		if o.Kind == ClaudeOutEvent {
			kinds = append(kinds, o.Event)
		}
	}
	return kinds
}

func TestClaudeFixturesProjection(t *testing.T) {
	t.Run("reply", func(t *testing.T) {
		out := runClaudeFixture(t, "claude-reply.jsonl")
		kinds := claudeOutKinds(out)
		var text strings.Builder
		var finished []core.EventKind
		for _, k := range kinds {
			if k.Type == core.EventTextDelta {
				text.WriteString(k.Text)
			}
			if k.Type == core.EventTurnFinished {
				finished = append(finished, k)
			}
		}
		got := strings.TrimRight(strings.ToLower(strings.TrimSpace(text.String())), ".")
		if got != "ok" {
			t.Fatalf("reply text = %q, want ok", got)
		}
		if len(finished) != 1 || finished[0].Reason != core.StopCompleted {
			t.Fatalf("finished = %+v", finished)
		}
		if finished[0].Usage.CostUSD == nil || *finished[0].Usage.CostUSD <= 0 {
			t.Fatalf("expected positive cost_usd, got %+v", finished[0].Usage)
		}
		if finished[0].Usage.OutputTokens == nil || *finished[0].Usage.OutputTokens == 0 {
			t.Fatalf("expected positive output_tokens, got %+v", finished[0].Usage)
		}
	})

	t.Run("edit", func(t *testing.T) {
		out := runClaudeFixture(t, "claude-edit.jsonl")
		var permTool string
		for _, o := range out {
			if o.Kind == ClaudeOutPermission {
				permTool = o.Tool
				break
			}
		}
		if permTool != "Write" {
			t.Fatalf("permission tool = %q, want Write", permTool)
		}
		kinds := claudeOutKinds(out)
		var startID string
		for _, k := range kinds {
			if k.Type == core.EventToolCallStarted && k.Name == "Write" {
				startID = k.ID
				break
			}
		}
		if startID == "" {
			t.Fatalf("missing Write tool_call_started")
		}
		foundFinish, foundFile := false, false
		for _, k := range kinds {
			if k.Type == core.EventToolCallFinished && k.ID == startID && k.OK {
				foundFinish = true
			}
			if k.Type == core.EventFileChanged && k.Change == core.FileCreated && strings.HasSuffix(k.Path, "hello.txt") {
				foundFile = true
			}
		}
		if !foundFinish || !foundFile {
			t.Fatalf("foundFinish=%v foundFile=%v", foundFinish, foundFile)
		}
	})

	t.Run("ask", func(t *testing.T) {
		out := runClaudeFixture(t, "claude-ask.jsonl")
		var askInput json.RawMessage
		var questions []AskQuestion
		for _, o := range out {
			if o.Kind == ClaudeOutAsk {
				askInput = o.Input
				questions = o.Questions
				break
			}
		}
		if len(questions) != 2 {
			t.Fatalf("questions len = %d, want 2", len(questions))
		}
		if questions[0].Header == nil || *questions[0].Header != "Color" || questions[0].MultiSelect || !questions[1].MultiSelect {
			t.Fatalf("unexpected question metadata: %+v", questions)
		}
		for _, k := range claudeOutKinds(out) {
			if k.Type == core.EventQuestion {
				t.Fatalf("AskUserQuestion should not emit legacy EventQuestion")
			}
		}
		cAns, cHas, cOK := questions[0].Answer(core.InteractionDecision{Kind: core.InteractionSelect, OptionID: "o1"})
		tAns, tHas, tOK := questions[1].Answer(core.InteractionDecision{Kind: core.InteractionSelectMany, OptionIDs: []string{"o0", "o1"}})
		if !cOK || !cHas || !tOK || !tHas {
			t.Fatalf("answers failed: (%q,%v,%v) (%q,%v,%v)", cAns, cHas, cOK, tAns, tHas, tOK)
		}
		oursRaw := ClaudeAnsweredInput(askInput, questions, []string{cAns, tAns})
		var ours struct {
			Answers map[string]string `json:"answers"`
		}
		_ = json.Unmarshal(oursRaw, &ours)

		var acceptedAnswers map[string]string
		for _, s := range loadFixtureDir(t, "claude-ask.jsonl", "send") {
			var env struct {
				Response struct {
					Response struct {
						UpdatedInput struct {
							Answers map[string]string `json:"answers"`
						} `json:"updatedInput"`
					} `json:"response"`
				} `json:"response"`
			}
			if json.Unmarshal(s, &env) == nil && len(env.Response.Response.UpdatedInput.Answers) > 0 {
				acceptedAnswers = env.Response.Response.UpdatedInput.Answers
				break
			}
		}
		if len(acceptedAnswers) == 0 || len(ours.Answers) != len(acceptedAnswers) {
			t.Fatalf("ours=%v vs accepted=%v", ours.Answers, acceptedAnswers)
		}
		for k, v := range acceptedAnswers {
			if ours.Answers[k] != v {
				t.Fatalf("answer[%q] = %q, want %q", k, ours.Answers[k], v)
			}
		}
		if _, _, ok := questions[0].Answer(core.InteractionDecision{Kind: core.InteractionSelect, OptionID: "o9"}); ok {
			t.Fatalf("invalid option o9 must fail")
		}
		if _, has, ok := questions[0].Answer(core.InteractionDecision{Kind: core.InteractionCancel}); !ok || has {
			t.Fatalf("cancel must succeed with hasAnswer=false")
		}
	})

	t.Run("plan", func(t *testing.T) {
		out := runClaudeFixture(t, "claude-plan.jsonl")
		var plans []string
		for _, o := range out {
			if o.Kind == ClaudeOutPlan {
				plans = append(plans, o.Plan)
			}
			if o.Kind == ClaudeOutPermission && o.Tool == "ExitPlanMode" {
				t.Fatalf("ExitPlanMode must not become generic permission")
			}
		}
		if len(plans) != 2 || !strings.HasPrefix(plans[0], "# Plan") || strings.Contains(plans[0], "bye.txt") || !strings.Contains(plans[1], "bye.txt") {
			t.Fatalf("unexpected plans: %+v", plans)
		}
		foundAcceptEdits := false
		for _, k := range claudeOutKinds(out) {
			if k.Type == core.EventPermissionModeChanged && k.Mode == core.PermissionAcceptEdits {
				foundAcceptEdits = true
			}
		}
		if !foundAcceptEdits {
			t.Fatalf("expected PermissionModeChanged(AcceptEdits)")
		}
	})

	t.Run("config", func(t *testing.T) {
		out := runClaudeFixture(t, "claude-config.jsonl")
		var modes []core.PermissionMode
		foundCompact := false
		for _, k := range claudeOutKinds(out) {
			if k.Type == core.EventPermissionModeChanged {
				modes = append(modes, k.Mode)
			}
			if k.Type == core.EventContextCompacted && k.Trigger == "manual" && k.TokensBefore != nil && k.TokensAfter != nil && *k.TokensBefore > *k.TokensAfter {
				foundCompact = true
			}
		}
		if !slices.Equal(modes, []core.PermissionMode{core.PermissionBypass, core.PermissionPlan}) {
			t.Fatalf("modes = %v, want [bypass plan]", modes)
		}
		if !foundCompact {
			t.Fatalf("expected manual context compaction")
		}
		var refusedErr string
		for _, o := range out {
			if o.Kind == ClaudeOutControlResponse && o.RequestID == "vibevalley-4" && !o.ControlResult.OK {
				refusedErr = o.ControlResult.Err
			}
		}
		if refusedErr != "Model 'no-such-model-xyz' not found" {
			t.Fatalf("refusedErr = %q", refusedErr)
		}
		var initPayload json.RawMessage
		for _, msg := range loadFixtureDir(t, "claude-config.jsonl", "recv") {
			var env struct {
				Response struct {
					RequestID string          `json:"request_id"`
					Response  json.RawMessage `json:"response"`
				} `json:"response"`
			}
			if json.Unmarshal(msg, &env) == nil && env.Response.RequestID == "vibevalley-1" {
				initPayload = env.Response.Response
				break
			}
		}
		cmds := ClaudeCommandsOf(initPayload)
		foundCompactCmd, foundDeploy := false, false
		for _, c := range cmds {
			if c.Name == "compact" {
				foundCompactCmd = true
			}
			if c.Name == "deploy-check" && c.ArgumentHint == "<env>" {
				foundDeploy = true
			}
		}
		if !foundCompactCmd || !foundDeploy {
			t.Fatalf("commands = %+v", cmds)
		}
	})

	t.Run("hook-image", func(t *testing.T) {
		out := runClaudeFixture(t, "claude-hook-image.jsonl")
		kinds := claudeOutKinds(out)
		var imgs []core.ImageData
		var hooks []core.EventKind
		for _, k := range kinds {
			if k.Type == core.EventToolImages {
				imgs = append(imgs, k.Images...)
			}
			if k.Type == core.EventHookNotice {
				hooks = append(hooks, k)
			}
		}
		if len(imgs) != 1 || imgs[0].MediaType != "image/png" {
			t.Fatalf("images = %+v", imgs)
		}
		decoded, err := base64.StdEncoding.DecodeString(imgs[0].Data)
		if err != nil || !bytes.HasPrefix(decoded, []byte{0x89, 'P', 'N', 'G'}) {
			t.Fatalf("decoded png invalid: err=%v", err)
		}
		if len(hooks) != 1 || hooks[0].Hook != "PreToolUse:Bash" || !hooks[0].Blocked || hooks[0].Message != "no shell today" {
			t.Fatalf("hooks = %+v", hooks)
		}
	})
}

func TestClaudeLaunchAndCodexOpenOptions(t *testing.T) {
	effort := "high"
	sysPrompt := "own"
	opts := core.SessionOptions{
		Cwd:             t.TempDir(),
		PermissionMode:  core.PermissionPlan,
		Effort:          &effort,
		SystemPrompt:    &sysPrompt,
		DisallowedTools: []string{"Bash", "Write"},
		McpServers:      []core.McpServer{core.NewStdioMcpServer("fs", "mcp-fs", []string{"/tmp"}, []core.EnvVar{{Key: "K", Value: "v"}}, nil), core.NewHttpMcpServer("web", "http://127.0.0.1:9/mcp", []core.EnvVar{{Key: "Authorization", Value: "Bearer t"}})},
	}
	launch, err := buildClaudeLaunch("s1", &opts)
	if err != nil {
		t.Fatalf("buildClaudeLaunch: %v", err)
	}
	if launch.secretsDir != "" {
		defer os.RemoveAll(launch.secretsDir)
	}
	after := func(flag string) string {
		for i := 0; i+1 < len(launch.args); i++ {
			if launch.args[i] == flag {
				return launch.args[i+1]
			}
		}
		return ""
	}
	if !slices.Contains(launch.args, "--allow-dangerously-skip-permissions") || !slices.Contains(launch.args, "--include-hook-events") {
		t.Fatalf("missing required claude launch flags: %v", launch.args)
	}
	if after("--permission-mode") != "plan" || after("--effort") != "high" || after("--system-prompt") != "own" {
		t.Fatalf("unexpected claude launch flags: %v", launch.args)
	}
	if after("--disallowed-tools") != "Bash" || !slices.Contains(launch.args, "Write") {
		t.Fatalf("unexpected disallowed-tools: %v", launch.args)
	}
	for _, a := range launch.args {
		if strings.Contains(a, "Bearer t") {
			t.Fatalf("secret leaked into argv: %v", launch.args)
		}
	}
	mcpPath := after("--mcp-config")
	mcpBytes, err := os.ReadFile(mcpPath)
	if err != nil {
		t.Fatalf("read mcp config: %v", err)
	}
	if !strings.Contains(string(mcpBytes), `"mcp-fs"`) || !strings.Contains(string(mcpBytes), `"Bearer t"`) {
		t.Fatalf("unexpected mcp config: %s", string(mcpBytes))
	}

	method, paramsRaw := CodexOpenRequest(&opts)
	if method != "thread/start" {
		t.Fatalf("method = %q, want thread/start", method)
	}
	var params struct {
		BaseInstructions string `json:"baseInstructions"`
		Config           struct {
			ModelReasoningEffort string   `json:"model_reasoning_effort"`
			DisallowedTools      []string `json:"disallowed_tools"`
			McpServers           struct {
				Fs struct {
					Args []string `json:"args"`
				} `json:"fs"`
				Web struct {
					HTTPHeaders map[string]string `json:"http_headers"`
				} `json:"web"`
			} `json:"mcp_servers"`
		} `json:"config"`
	}
	if err := json.Unmarshal(paramsRaw, &params); err != nil {
		t.Fatalf("unmarshal codex params: %v", err)
	}
	if params.BaseInstructions != "own" || params.Config.ModelReasoningEffort != "high" {
		t.Fatalf("unexpected codex params: %+v", params)
	}
	if !slices.Equal(params.Config.DisallowedTools, []string{"Bash", "Write"}) {
		t.Fatalf("disallowed_tools = %v", params.Config.DisallowedTools)
	}
	if !slices.Equal(params.Config.McpServers.Fs.Args, []string{"/tmp"}) || params.Config.McpServers.Web.HTTPHeaders["Authorization"] != "Bearer t" {
		t.Fatalf("codex mcp_servers mismatch: %+v", params.Config.McpServers)
	}
}

func TestClaudeUserContentImageSniffing(t *testing.T) {
	dir := t.TempDir()
	// Extensionless CAS blob with PNG magic bytes.
	blob := filepath.Join(dir, "sha256_deadbeef")
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 0}
	if err := os.WriteFile(blob, png, 0o600); err != nil {
		t.Fatalf("write blob: %v", err)
	}
	parts, err := ClaudeUserContent(dir, []core.ContentBlock{core.TextBlock("look"), core.ImageBlock(blob)})
	if err != nil {
		t.Fatalf("ClaudeUserContent: %v", err)
	}
	if len(parts) != 2 {
		t.Fatalf("parts len = %d, want 2", len(parts))
	}
	var imgPart struct {
		Type   string `json:"type"`
		Source struct {
			MediaType string `json:"media_type"`
			Data      string `json:"data"`
		} `json:"source"`
	}
	if err := json.Unmarshal(parts[1], &imgPart); err != nil {
		t.Fatalf("unmarshal imgPart: %v", err)
	}
	if imgPart.Type != "image" || imgPart.Source.MediaType != "image/png" {
		t.Fatalf("imgPart = %+v, want image/png", imgPart)
	}
}

func TestLoginStatusAndAccountUsageProjection(t *testing.T) {
	if ClaudeLoginStatus(true, `{"loggedIn": true, "authMethod": "claude.ai"}`) != core.LoginSignedIn {
		t.Fatalf("claude signed in failed")
	}
	if ClaudeLoginStatus(true, `{"loggedIn": false}`) != core.LoginSignedOut {
		t.Fatalf("claude signed out failed")
	}
	if ClaudeLoginStatus(false, `{"loggedIn":false}`) != core.LoginSignedOut {
		t.Fatalf("claude signed out exit!=0 failed")
	}
	if ClaudeLoginStatus(false, "connection reset") != core.LoginUnknown {
		t.Fatalf("claude unknown failed")
	}
	if CodexLoginStatus(true, "Logged in using ChatGPT\n") != core.LoginSignedIn {
		t.Fatalf("codex signed in failed")
	}
	if CodexLoginStatus(false, "Not logged in\n") != core.LoginSignedOut {
		t.Fatalf("codex signed out failed")
	}
	if CodexLoginStatus(true, "Not logged in\n") != core.LoginSignedOut {
		t.Fatalf("codex signed out ok=true failed")
	}
	if CodexLoginStatus(false, "connection reset") != core.LoginUnknown {
		t.Fatalf("codex unknown failed")
	}

	codexPayload := json.RawMessage(`{
		"rateLimits": { "limitId": "codex", "limitName": null, "primary": { "usedPercent": 50, "windowDurationMins": 10080, "resetsAt": 1787820410 }, "secondary": null, "planType": "pro", "rateLimitReachedType": null },
		"rateLimitsByLimitId": {
			"codex_bengalfox": { "limitId": "codex_bengalfox", "limitName": "GPT-5.3-Codex-Spark", "primary": { "usedPercent": 0, "windowDurationMins": 300, "resetsAt": 1787322278 }, "secondary": { "usedPercent": 100, "windowDurationMins": 10080, "resetsAt": 1787909078 }, "planType": "pro" },
			"codex": { "limitId": "codex", "primary": { "usedPercent": 50, "windowDurationMins": 10080, "resetsAt": 1787820410 }, "planType": "pro" }
		}
	}`)
	cu, ok := CodexUsageOf(codexPayload, nil)
	if !ok || cu.Kind != core.AccountUsageAvailable || cu.Plan == nil || *cu.Plan != "pro" || !cu.RateLimited {
		t.Fatalf("codex usage = %+v, ok=%v", cu, ok)
	}
	if len(cu.Windows) != 3 || cu.Windows[0].Label != "Codex · 1 week" || cu.Windows[0].UsedRatio != 0.5 {
		t.Fatalf("codex windows = %+v", cu.Windows)
	}
	if cu.Windows[0].ResetsAt == nil || *cu.Windows[0].ResetsAt != "2026-08-27T08:46:50.000Z" {
		t.Fatalf("codex resetsAt = %v", cu.Windows[0].ResetsAt)
	}

	claudePayload := json.RawMessage(`{
		"subscription_type": "team",
		"rate_limits_available": true,
		"rate_limits": {
			"five_hour": { "utilization": 82, "resets_at": "2026-11-13T06:09:59.661724+00:00" },
			"seven_day": { "utilization": 14, "resets_at": "2026-11-19T19:59:59.661743+00:00" },
			"seven_day_opus": null,
			"extra_usage": { "is_enabled": false, "utilization": null }
		}
	}`)
	email := "a@b.c"
	clu, ok := ClaudeUsageOf(claudePayload, &email)
	if !ok || clu.Kind != core.AccountUsageAvailable || clu.Plan == nil || *clu.Plan != "team" || clu.Email == nil || *clu.Email != "a@b.c" || clu.RateLimited {
		t.Fatalf("claude usage = %+v, ok=%v", clu, ok)
	}
	if len(clu.Windows) != 2 || clu.Windows[0].Label != "Current session" || clu.Windows[0].UsedRatio != 0.82 || clu.Windows[1].UsedRatio != 0.14 {
		t.Fatalf("claude windows = %+v", clu.Windows)
	}
}

// ---- Codex projector & subagents offline tests -----------------------------

func runCodexFixture(t *testing.T, name string) ([]core.EventKind, []CodexServerRequest) {
	t.Helper()
	msgs := loadFixtureDir(t, name, "recv")
	var rootThread string
	for _, m := range msgs {
		var env struct {
			Result struct {
				Thread struct {
					ID string `json:"id"`
				} `json:"thread"`
			} `json:"result"`
		}
		if json.Unmarshal(m, &env) == nil && env.Result.Thread.ID != "" {
			rootThread = env.Result.Thread.ID
			break
		}
	}
	if rootThread == "" {
		t.Fatalf("fixture %s missing thread/start result", name)
	}
	p := NewCodexProjector(rootThread)
	var events []core.EventKind
	var requests []CodexServerRequest
	for _, m := range msgs {
		var env struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(m, &env) != nil || env.Method == "" {
			continue
		}
		trimmedID := bytes.TrimSpace(env.ID)
		if len(trimmedID) > 0 && !bytes.Equal(trimmedID, []byte("null")) {
			requests = append(requests, p.ServerRequest(env.Method, env.Params))
		} else {
			for _, ev := range p.Notification(env.Method, env.Params) {
				events = append(events, ev.Kind)
			}
		}
	}
	return events, requests
}

func TestCodexFixturesProjection(t *testing.T) {
	t.Run("reply", func(t *testing.T) {
		events, reqs := runCodexFixture(t, "codex-reply.jsonl")
		if len(reqs) != 0 {
			t.Fatalf("unexpected requests: %+v", reqs)
		}
		var text strings.Builder
		var finished []core.EventKind
		for _, k := range events {
			if k.Type == core.EventTextDelta {
				text.WriteString(k.Text)
			}
			if k.Type == core.EventTurnFinished {
				finished = append(finished, k)
			}
		}
		got := strings.TrimRight(strings.ToLower(strings.TrimSpace(text.String())), ".")
		if got != "ok" {
			t.Fatalf("reply = %q, want ok", got)
		}
		if len(finished) != 1 || finished[0].Reason != core.StopCompleted || finished[0].Usage.InputTokens == nil || *finished[0].Usage.InputTokens == 0 {
			t.Fatalf("finished = %+v", finished)
		}
	})

	t.Run("edit", func(t *testing.T) {
		events, reqs := runCodexFixture(t, "codex-edit.jsonl")
		hasPerm := false
		for _, r := range reqs {
			if r.Kind == CodexReqPermission {
				hasPerm = true
			}
		}
		if !hasPerm {
			t.Fatalf("expected permission request in codex-edit.jsonl")
		}
		hasStart, hasFinish, hasTurnFinish := false, false, false
		for _, k := range events {
			if k.Type == core.EventToolCallStarted {
				hasStart = true
			}
			if k.Type == core.EventToolCallFinished && k.OK {
				hasFinish = true
			}
			if k.Type == core.EventTurnFinished {
				hasTurnFinish = true
			}
		}
		if !hasStart || !hasFinish || !hasTurnFinish {
			t.Fatalf("hasStart=%v hasFinish=%v hasTurnFinish=%v", hasStart, hasFinish, hasTurnFinish)
		}
	})
}

func TestCodexSubagentCollaborationRegressions(t *testing.T) {
	mkCollab := func(caller, id, tool string, targets []string, statesJSON string) json.RawMessage {
		raw, _ := json.Marshal(struct {
			ThreadID string `json:"threadId"`
			Item     struct {
				Type              string          `json:"type"`
				ID                string          `json:"id"`
				SenderThreadID    string          `json:"senderThreadId"`
				Tool              string          `json:"tool"`
				ReceiverThreadIDs []string        `json:"receiverThreadIds"`
				AgentsStates      json.RawMessage `json:"agentsStates"`
				Prompt            string          `json:"prompt"`
			} `json:"item"`
		}{
			ThreadID: caller,
			Item: struct {
				Type              string          `json:"type"`
				ID                string          `json:"id"`
				SenderThreadID    string          `json:"senderThreadId"`
				Tool              string          `json:"tool"`
				ReceiverThreadIDs []string        `json:"receiverThreadIds"`
				AgentsStates      json.RawMessage `json:"agentsStates"`
				Prompt            string          `json:"prompt"`
			}{
				Type:              "collabAgentToolCall",
				ID:                id,
				SenderThreadID:    caller,
				Tool:              tool,
				ReceiverThreadIDs: targets,
				AgentsStates:      json.RawMessage(statesJSON),
				Prompt:            "Find the change",
			},
		})
		return raw
	}
	mkTurn := func(threadID, turnID, status string) json.RawMessage {
		raw, _ := json.Marshal(struct {
			ThreadID string `json:"threadId"`
			Turn     struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"turn"`
		}{
			ThreadID: threadID,
			Turn: struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			}{ID: turnID, Status: status},
		})
		return raw
	}

	t.Run("wait_and_send_never_claim_child", func(t *testing.T) {
		p := NewCodexProjector("root")
		for i, tool := range []string{"wait", "sendMessage", "wait"} {
			ev := p.Notification("item/started", mkCollab("b", "c"+string(rune('0'+i)), tool, []string{"c"}, `{}`))
			for _, e := range ev {
				if e.Kind.Type == core.EventSubagentSpawned {
					t.Fatalf("wait/send must never emit SubagentSpawned")
				}
			}
		}
		if got := p.Path(json.RawMessage(`{"threadId":"c"}`)); !slices.Equal(got, []string{"c"}) {
			t.Fatalf("path(c) = %v, want [c]", got)
		}
		ev := p.Notification("item/completed", mkCollab("a", "spawn", "spawnAgent", []string{"c"}, `{}`))
		foundSpawn := false
		for _, e := range ev {
			if e.Kind.Type == core.EventSubagentSpawned && e.Kind.ParentThreadID == "a" && e.Kind.ThreadID == "c" && e.Kind.Task != nil && *e.Kind.Task == "Find the change" {
				foundSpawn = true
			}
		}
		if !foundSpawn {
			t.Fatalf("expected SubagentSpawned(a -> c), got %+v", ev)
		}
		p.Notification("thread/started", json.RawMessage(`{"thread":{"id":"a","parentThreadId":"ancestor"}}`))
		if got := p.Path(json.RawMessage(`{"threadId":"c"}`)); !slices.Equal(got, []string{"ancestor", "a", "c"}) {
			t.Fatalf("path(c) with grandparent = %v", got)
		}
	})

	t.Run("duplicate_terminal_delivery_settles_once", func(t *testing.T) {
		p := NewCodexProjector("root")
		p.Notification("turn/started", mkTurn("child", "work", "inProgress"))
		count := 0
		for range 6 {
			for _, e := range p.Notification("turn/completed", mkTurn("child", "work", "failed")) {
				if !slices.Equal(e.Path, []string{"child"}) {
					t.Fatalf("unexpected path %v", e.Path)
				}
				if e.Kind.Type == core.EventSubagentStatusChanged && e.Kind.Status == core.SubagentErrored {
					count++
				}
			}
		}
		if count != 1 {
			t.Fatalf("terminal errored emitted %d times, want 1", count)
		}
	})

	t.Run("stale_wait_snapshot_and_old_turn_cannot_overwrite", func(t *testing.T) {
		p := NewCodexProjector("root")
		p.Notification("turn/started", mkTurn("worker", "old", "inProgress"))
		p.Notification("item/started", mkCollab("root", "w", "wait", []string{"worker"}, `{}`))
		p.Notification("turn/completed", mkTurn("worker", "old", "completed"))
		ev := p.Notification("turn/started", mkTurn("worker", "new", "inProgress"))
		if len(ev) != 1 || ev[0].Kind.Type != core.EventSubagentStatusChanged || ev[0].Kind.TurnIDOpt == nil || *ev[0].Kind.TurnIDOpt != "new" || ev[0].Kind.Status != core.SubagentRunning {
			t.Fatalf("new turn start = %+v", ev)
		}
		late := p.Notification("item/completed", mkCollab("root", "w", "wait", []string{"worker"}, `{"worker":{"status":"completed"}}`))
		for _, e := range late {
			if e.Kind.Type == core.EventSubagentStatusChanged {
				t.Fatalf("stale wait snapshot overwrote newer turn: %+v", e)
			}
		}
		if len(p.Notification("turn/completed", mkTurn("worker", "old", "failed"))) != 0 {
			t.Fatalf("old turn completion must be ignored")
		}
		if len(p.Notification("item/agentMessage/delta", json.RawMessage(`{"threadId":"worker","turnId":"old","delta":"stale"}`))) != 0 {
			t.Fatalf("old turn delta must be ignored")
		}
		plan := p.Notification("turn/plan/updated", json.RawMessage(`{"threadId":"worker","turnId":"new","plan":[{"step":"review changes","status":"inProgress"}]}`))
		if len(plan) != 1 || !slices.Equal(plan[0].Path, []string{"worker"}) || plan[0].Kind.Type != core.EventSubagentPlanUpdated || len(plan[0].Kind.Steps) != 1 || plan[0].Kind.Steps[0].Status != core.SubagentPlanInProgress {
			t.Fatalf("plan update = %+v", plan)
		}
	})

	t.Run("tools_keep_original_name_and_domain_action", func(t *testing.T) {
		p := NewCodexProjector("root")
		cases := []struct {
			kind   string
			raw    string
			action core.ToolAction
		}{
			{"commandExecution", "commandExecution", core.ToolActionRunCommand},
			{"fileChange", "fileChange", core.ToolActionEditFile},
			{"webSearch", "webSearch", core.ToolActionWeb},
			{"mcpToolCall", "mcp:fs/stat", core.ToolActionMcp},
			{"collabAgentToolCall", "collabAgentToolCall", core.ToolActionWait},
		}
		for _, tc := range cases {
			tool := "stat"
			if tc.kind == "collabAgentToolCall" {
				tool = "wait"
			}
			msg, _ := json.Marshal(struct {
				ThreadID string `json:"threadId"`
				Item     struct {
					ID     string `json:"id"`
					Type   string `json:"type"`
					Tool   string `json:"tool"`
					Server string `json:"server"`
				} `json:"item"`
			}{
				ThreadID: "worker",
				Item: struct {
					ID     string `json:"id"`
					Type   string `json:"type"`
					Tool   string `json:"tool"`
					Server string `json:"server"`
				}{ID: tc.kind, Type: tc.kind, Tool: tool, Server: "fs"},
			})
			ev := p.Notification("item/started", msg)
			matched := false
			for _, e := range ev {
				if e.Kind.Type == core.EventToolCallStarted && e.Kind.Name == tc.raw && core.ClassifyToolAction(e.Kind.Name, e.Kind.Input) == tc.action {
					matched = true
				}
			}
			if !matched {
				t.Fatalf("case %+v did not match in %+v", tc, ev)
			}
		}
	})

	t.Run("v2_collaboration_trace_and_snapshot", func(t *testing.T) {
		raw, err := os.ReadFile(fixturePath(t, "codex-0.170.0-collaboration.json"))
		if err != nil {
			t.Fatalf("read codex-0.170.0-collaboration.json: %v", err)
		}
		var trace struct {
			Notifications []struct {
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			} `json:"notifications"`
			Reads []json.RawMessage `json:"reads"`
		}
		if err := json.Unmarshal(raw, &trace); err != nil {
			t.Fatalf("unmarshal trace: %v", err)
		}
		p := NewCodexProjector("root-thread")
		var spawned []string
		var waits []bool
		var ended []string
		var msgs []string
		for _, n := range trace.Notifications {
			for _, ev := range p.Notification(n.Method, n.Params) {
				switch ev.Kind.Type {
				case core.EventSubagentSpawned:
					name := ""
					if ev.Kind.AgentName != nil {
						name = *ev.Kind.AgentName
					}
					spawned = append(spawned, ev.Kind.ThreadID+":"+name)
				case core.EventSubagentWait:
					waits = append(waits, ev.Kind.Waiting)
				case core.EventSubagentStatusChanged:
					if ev.Kind.Status != core.SubagentRunning {
						ended = append(ended, ev.Kind.ThreadID+":"+string(ev.Kind.Status))
					}
				case core.EventSubagentMessage:
					msgs = append(msgs, ev.Kind.ThreadID+":"+ev.Kind.Text)
				}
			}
		}
		slices.Sort(spawned)
		slices.Sort(ended)
		if !slices.Equal(spawned, []string{"audit-thread:/root/audit", "verify-thread:/root/verify"}) {
			t.Fatalf("spawned = %v", spawned)
		}
		if !slices.Equal(ended, []string{"audit-thread:completed", "verify-thread:errored"}) {
			t.Fatalf("ended = %v", ended)
		}
		if !slices.Equal(waits, []bool{true, false}) {
			t.Fatalf("waits = %v", waits)
		}
		if !slices.Equal(msgs, []string{"audit-thread:Done."}) {
			t.Fatalf("messages = %v", msgs)
		}

		// Find verify-thread read payload and verify CodexReadSubagentSnapshot.
		var verifyRead json.RawMessage
		for _, r := range trace.Reads {
			if strings.Contains(string(r), `"verify-thread"`) {
				verifyRead = r
				break
			}
		}
		vTurn := "verify-turn"
		snap, err := CodexReadSubagentSnapshot(verifyRead, "verify-thread", &vTurn)
		if err != nil {
			t.Fatalf("CodexReadSubagentSnapshot: %v", err)
		}
		if snap.Status == nil || *snap.Status != core.SubagentErrored || snap.AgentName == nil || *snap.AgentName != "/root/verify" || snap.ParentThreadID == nil || *snap.ParentThreadID != "root-thread" || snap.Message == nil || *snap.Message != "Fixture failure" {
			t.Fatalf("unexpected verify snapshot: %+v", snap)
		}
		otherTurn := "other-turn"
		otherSnap, err := CodexReadSubagentSnapshot(verifyRead, "verify-thread", &otherTurn)
		if err != nil || otherSnap.Status != nil {
			t.Fatalf("other turn snapshot = %+v, err=%v", otherSnap, err)
		}
		nilTurnSnap, err := CodexReadSubagentSnapshot(verifyRead, "verify-thread", nil)
		if err != nil || nilTurnSnap.Status != nil {
			t.Fatalf("nil turn snapshot = %+v, err=%v", nilTurnSnap, err)
		}
		if _, err := CodexReadSubagentSnapshot(verifyRead, "different-thread", &vTurn); err == nil {
			t.Fatalf("expected error for mismatched thread id")
		}
	})
}

func TestMcpServerConfigRoundTrip(t *testing.T) {
	cfg := mcp.NewStreamableHTTPConfig("vibevalley", "http://127.0.0.1:8789/mcp", true).
		WithHeader("Authorization", "Bearer tok-xyz").
		WithHeader("X-VibeValley-Session", "sess-1")
	converted := core.McpServerFromConfig(&cfg)
	back := converted.ToMcpConfig()
	if back == nil {
		t.Fatalf("expected HTTP McpServer to convert back to McpServerConfig")
	}
	if back.Name != "vibevalley" || back.Transport.URL != "http://127.0.0.1:8789/mcp" || !back.Transport.Stateless {
		t.Fatalf("round-trip mismatch: %+v", back)
	}
	if back.Transport.Headers["Authorization"] != "Bearer tok-xyz" || back.Transport.Headers[mcp.HeaderProtocolVersion] != mcp.ProtocolStateless {
		t.Fatalf("headers mismatch: %+v", back.Transport.Headers)
	}
	stdio := core.NewStdioMcpServer("local-tools", "/usr/local/bin/vibevalley", []string{"mcp"}, nil, nil)
	if stdio.ToMcpConfig() != nil {
		t.Fatalf("stdio server should not convert to StreamableHttp McpServerConfig")
	}
}
