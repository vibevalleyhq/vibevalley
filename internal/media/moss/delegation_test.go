package moss

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func createdEventJSON(id, objective, purpose string) string {
	b, _ := json.Marshal(struct {
		Action string `json:"action"`
		Data   struct {
			Delegation struct {
				ID     string `json:"id"`
				Type   string `json:"type"`
				Target string `json:"target"`
			} `json:"delegation"`
			Objective string        `json:"objective"`
			Purpose   string        `json:"purpose"`
			Context   []ContextLine `json:"context"`
		} `json:"data"`
	}{
		Action: "session.delegation.created",
		Data: struct {
			Delegation struct {
				ID     string `json:"id"`
				Type   string `json:"type"`
				Target string `json:"target"`
			} `json:"delegation"`
			Objective string        `json:"objective"`
			Purpose   string        `json:"purpose"`
			Context   []ContextLine `json:"context"`
		}{
			Delegation: struct {
				ID     string `json:"id"`
				Type   string `json:"type"`
				Target string `json:"target"`
			}{ID: id, Type: "delegation", Target: "client"},
			Objective: objective,
			Purpose:   purpose,
			Context:   []ContextLine{{Role: "user", Content: "please check"}},
		},
	})
	return string(b)
}

func attachedEventJSON(sessionID string) string {
	return fmt.Sprintf(`{"action":"session_attached","data":{"session_id":%q,"delegation":"client","memory_scope":"session"}}`, sessionID)
}

func ackEventJSON(action, eventID, delegationID string) string {
	return fmt.Sprintf(`{"action":%q,"data":{"client_event_id":%q,"delegation_id":%q}}`, action, eventID, delegationID)
}

func TestDelegationBridgeRunsTaskEmitsProgressAndClearsAcks(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	var sent []OutboundFrame

	runner := RunnerFn(func(rctx RunContext, task Task) (string, error) {
		if task.SessionID != "s-1" || task.DelegationID != "d-1" || task.Purpose != TaskPurposeTask {
			return "", fmt.Errorf("unexpected task: %+v", task)
		}
		if ok, err := rctx.ReportProgress("  scanning\tworkspace "); err != nil || !ok {
			return "", fmt.Errorf("first progress failed: %v %v", ok, err)
		}
		if ok, err := rctx.ReportProgress("scanning workspace"); err != nil || ok {
			return "", fmt.Errorf("dedup progress failed: %v %v", ok, err)
		}
		if ok, err := rctx.ReportProgressWith("found 2 files", SpokenProgressOptions()); err != nil || !ok {
			return "", fmt.Errorf("spoken progress failed: %v %v", ok, err)
		}
		return "All checks green.", nil
	})

	bridge, err := NewDelegationBridge(
		NewRunnerOptions(runner),
		"",
		func(_ context.Context, frame OutboundFrame) error {
			mu.Lock()
			sent = append(sent, frame)
			mu.Unlock()
			return nil
		},
	)
	if err != nil {
		t.Fatalf("NewDelegationBridge: %v", err)
	}
	defer func() { _ = bridge.Close(ctx) }()

	// Unrelated events return false.
	if handled, err := bridge.HandleText(`{"action":"input.transcript.done","data":{"text":"hi"}}`); err != nil || handled {
		t.Fatalf("unrelated event = (%v, %v)", handled, err)
	}
	// Delegation before attach fails.
	if _, err := bridge.HandleText(createdEventJSON("d-1", "check", "task")); err == nil {
		t.Fatal("expected SessionNotAttached")
	} else if code, _ := LiveErrorCodeOf(err); code != LiveErrSessionNotAttached {
		t.Fatalf("got code %s, want %s", code, LiveErrSessionNotAttached)
	}

	if handled, err := bridge.HandleText(attachedEventJSON("s-1")); err != nil || !handled {
		t.Fatalf("attach failed: %v %v", handled, err)
	}
	if bridge.SessionID() != "s-1" {
		t.Fatalf("SessionID = %q", bridge.SessionID())
	}
	if handled, err := bridge.HandleText(createdEventJSON("d-1", "check", "task")); err != nil || !handled {
		t.Fatalf("created failed: %v %v", handled, err)
	}

	if err := bridge.WhenIdle(ctx); err != nil {
		t.Fatalf("WhenIdle: %v", err)
	}
	if err := bridge.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	mu.Lock()
	frames := append([]OutboundFrame(nil), sent...)
	mu.Unlock()

	if len(frames) != 3 {
		t.Fatalf("expected 3 outbound frames, got %d", len(frames))
	}
	if frames[0].Kind != OutboundThinkingAppend || frames[0].Content != "scanning workspace" || *frames[0].Status != AppendStatusInProgress {
		t.Fatalf("frame[0] mismatch: %+v", frames[0])
	}
	if frames[1].Kind != OutboundCommentaryAppend || frames[1].Content != "found 2 files" || *frames[1].Status != AppendStatusInProgress {
		t.Fatalf("frame[1] mismatch: %+v", frames[1])
	}
	if frames[2].Kind != OutboundCommentaryAppend || frames[2].Content != "All checks green." || *frames[2].Status != AppendStatusCompleted {
		t.Fatalf("frame[2] mismatch: %+v", frames[2])
	}
	if bridge.Stats().Pending != 3 {
		t.Fatalf("pending = %d, want 3", bridge.Stats().Pending)
	}

	ev0, _ := frames[0].GetEventID()
	ev1, _ := frames[1].GetEventID()
	ev2, _ := frames[2].GetEventID()
	if handled, err := bridge.HandleText(ackEventJSON("session.thinking.appended", ev0, "d-1")); err != nil || !handled {
		t.Fatalf("ack 0 failed: %v %v", handled, err)
	}
	if handled, err := bridge.HandleText(ackEventJSON("session.commentary.appended", ev1, "d-1")); err != nil || !handled {
		t.Fatalf("ack 1 failed: %v %v", handled, err)
	}
	if handled, err := bridge.HandleText(ackEventJSON("session.commentary.appended", ev2, "d-1")); err != nil || !handled {
		t.Fatalf("ack 2 failed: %v %v", handled, err)
	}
	if bridge.Stats().Pending != 0 {
		t.Fatalf("pending after acks = %d, want 0", bridge.Stats().Pending)
	}
	if handled, err := bridge.HandleText(ackEventJSON("session.commentary.appended", "foreign-id", "d-1")); err != nil || handled {
		t.Fatalf("foreign ack = (%v, %v)", handled, err)
	}
	if err := bridge.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestTombstoneDeduplicationConflictAndQueueOverflow(t *testing.T) {
	ctx := context.Background()
	gate := make(chan struct{})
	started := make(chan struct{}, 2)
	var runs atomic.Int32
	var mu sync.Mutex
	var sent []OutboundFrame

	runner := RunnerFn(func(_ RunContext, task Task) (string, error) {
		runs.Add(1)
		started <- struct{}{}
		if task.DelegationID == "d-1" {
			<-gate
		}
		return "done " + task.DelegationID, nil
	})

	bridge, err := NewDelegationBridge(
		NewRunnerOptions(runner).WithMaxConcurrency(1).WithMaxQueue(1),
		"s-1",
		func(_ context.Context, frame OutboundFrame) error {
			mu.Lock()
			sent = append(sent, frame)
			mu.Unlock()
			return nil
		},
	)
	if err != nil {
		t.Fatalf("NewDelegationBridge: %v", err)
	}
	defer func() { _ = bridge.Close(ctx) }()

	if _, err := bridge.HandleText(createdEventJSON("d-1", "first", "task")); err != nil {
		t.Fatalf("d-1: %v", err)
	}
	<-started
	// Duplicate identical payload is a no-op.
	if _, err := bridge.HandleText(createdEventJSON("d-1", "first", "task")); err != nil {
		t.Fatalf("duplicate d-1: %v", err)
	}
	// Conflicting objective errors.
	if _, err := bridge.HandleText(createdEventJSON("d-1", "tampered", "task")); err == nil {
		t.Fatal("expected DelegationConflict")
	} else if code, _ := LiveErrorCodeOf(err); code != LiveErrDelegationConflict {
		t.Fatalf("got %s, want %s", code, LiveErrDelegationConflict)
	}

	if _, err := bridge.HandleText(createdEventJSON("d-2", "second", "reasoning")); err != nil {
		t.Fatalf("d-2: %v", err)
	}
	if _, err := bridge.HandleText(createdEventJSON("d-3", "third", "task")); err != nil {
		t.Fatalf("d-3: %v", err)
	}
	_ = bridge.Flush(ctx)

	mu.Lock()
	foundFull := false
	for _, f := range sent {
		if f.Kind == OutboundCommentaryAppend && f.DelegationID != nil && *f.DelegationID == "d-3" &&
			f.Content == "Task queue is full." && f.Status != nil && *f.Status == AppendStatusFailed {
			foundFull = true
		}
	}
	mu.Unlock()
	if !foundFull {
		t.Fatal("expected Task queue is full. failed commentary for d-3")
	}

	close(gate)
	if err := bridge.WhenIdle(ctx); err != nil {
		t.Fatalf("WhenIdle: %v", err)
	}
	_ = bridge.Flush(ctx)
	if runs.Load() != 2 {
		t.Fatalf("runs = %d, want 2", runs.Load())
	}
}

func TestOverlongResultUsesSummarizerOrReportsFailureAndCancelDropsReply(t *testing.T) {
	ctx := context.Background()

	// 1. With summarizer -> succeeds with bounded summary.
	var mu sync.Mutex
	var sent []OutboundFrame
	var errs []LiveErrorCode
	bridge, err := NewDelegationBridge(
		NewRunnerOptions(RunnerFn(func(_ RunContext, _ Task) (string, error) {
			return strings.Repeat("字", 2500), nil
		})).WithSummarizer(func(_ context.Context, raw string, _ Task, maxChars int) (string, error) {
			if maxChars != 2000 {
				return "", fmt.Errorf("unexpected maxChars=%d", maxChars)
			}
			return takeRunes(raw, 20), nil
		}).WithOnError(func(err *LiveError) {
			mu.Lock()
			errs = append(errs, err.Code)
			mu.Unlock()
		}),
		"s-1",
		func(_ context.Context, frame OutboundFrame) error {
			mu.Lock()
			sent = append(sent, frame)
			mu.Unlock()
			return nil
		},
	)
	if err != nil {
		t.Fatalf("NewDelegationBridge: %v", err)
	}
	if _, err := bridge.HandleText(createdEventJSON("d-sum", "long", "task")); err != nil {
		t.Fatalf("d-sum: %v", err)
	}
	_ = bridge.WhenIdle(ctx)
	_ = bridge.Flush(ctx)
	if len(errs) != 0 || len(sent) != 1 || runeCount(sent[0].Content) != 20 || *sent[0].Status != AppendStatusCompleted {
		t.Fatalf("summarizer outcome mismatch: errs=%v sent=%+v", errs, sent)
	}
	_ = bridge.Close(ctx)

	// 2. Without summarizer -> ExecutorFailed + Failed commentary.
	var sent2 []OutboundFrame
	var errs2 []LiveErrorCode
	bridge2, err := NewDelegationBridge(
		NewRunnerOptions(RunnerFn(func(_ RunContext, _ Task) (string, error) {
			return strings.Repeat("x", 2001), nil
		})).WithOnError(func(err *LiveError) {
			mu.Lock()
			errs2 = append(errs2, err.Code)
			mu.Unlock()
		}),
		"s-1",
		func(_ context.Context, frame OutboundFrame) error {
			mu.Lock()
			sent2 = append(sent2, frame)
			mu.Unlock()
			return nil
		},
	)
	if err != nil {
		t.Fatalf("NewDelegationBridge 2: %v", err)
	}
	if _, err := bridge2.HandleText(createdEventJSON("d-fail", "long", "task")); err != nil {
		t.Fatalf("d-fail: %v", err)
	}
	_ = bridge2.WhenIdle(ctx)
	_ = bridge2.Flush(ctx)
	if len(errs2) != 1 || errs2[0] != LiveErrExecutorFailed || len(sent2) != 1 ||
		sent2[0].Content != "Task execution failed." || *sent2[0].Status != AppendStatusFailed {
		t.Fatalf("overlong without summarizer mismatch: errs=%v sent=%+v", errs2, sent2)
	}
	_ = bridge2.Close(ctx)

	// 3. Explicit cancel immediately drops reply even if runner returns a string upon noticing cancel.
	var sent3 []OutboundFrame
	started3 := make(chan struct{}, 1)
	bridge3, err := NewDelegationBridge(
		NewRunnerOptions(RunnerFn(func(rctx RunContext, _ Task) (string, error) {
			started3 <- struct{}{}
			<-rctx.Ctx.Done()
			return "stale reply after cancel", nil
		})),
		"s-1",
		func(_ context.Context, frame OutboundFrame) error {
			mu.Lock()
			sent3 = append(sent3, frame)
			mu.Unlock()
			return nil
		},
	)
	if err != nil {
		t.Fatalf("NewDelegationBridge 3: %v", err)
	}
	if _, err := bridge3.HandleText(createdEventJSON("d-cancel", "work", "task")); err != nil {
		t.Fatalf("d-cancel: %v", err)
	}
	<-started3
	if _, err := bridge3.HandleText(`{"action":"session.delegation.cancelled","data":{"delegation_id":"d-cancel","reason":"user"}}`); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	_ = bridge3.WhenIdle(ctx)
	_ = bridge3.Flush(ctx)
	if len(sent3) != 0 {
		t.Fatalf("expected cancelled task reply dropped immediately, got %+v", sent3)
	}
	_ = bridge3.Close(ctx)
}

func TestExecutionTimeoutPreservesFailureDeliveryAndAckTimeoutClosesBridge(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	var sent []OutboundFrame
	var errs []LiveErrorCode
	errCh := make(chan LiveErrorCode, 4)

	execTO := 40 * time.Millisecond
	bridge, err := NewDelegationBridge(
		NewRunnerOptions(RunnerFn(func(rctx RunContext, _ Task) (string, error) {
			<-rctx.Ctx.Done()
			return "", NewRunnerTimedOutError("timed out")
		})).
			WithExecutionTimeout(&execTO).
			WithCancelGrace(200*time.Millisecond).
			WithAckTimeout(80*time.Millisecond).
			WithOnError(func(err *LiveError) {
				mu.Lock()
				errs = append(errs, err.Code)
				mu.Unlock()
				errCh <- err.Code
			}),
		"s-1",
		func(_ context.Context, frame OutboundFrame) error {
			mu.Lock()
			sent = append(sent, frame)
			mu.Unlock()
			return nil
		},
	)
	if err != nil {
		t.Fatalf("NewDelegationBridge: %v", err)
	}
	defer func() { _ = bridge.Close(ctx) }()

	if _, err := bridge.HandleText(createdEventJSON("d-to", "slow", "task")); err != nil {
		t.Fatalf("d-to: %v", err)
	}
	if err := bridge.WhenIdle(ctx); err != nil {
		t.Fatalf("WhenIdle: %v", err)
	}
	if err := bridge.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	mu.Lock()
	if len(sent) != 1 || sent[0].Content != "Task exceeded the execution time limit." || *sent[0].Status != AppendStatusFailed {
		t.Fatalf("unexpected timeout frame: %+v", sent)
	}
	mu.Unlock()

	select {
	case code := <-errCh:
		if code != LiveErrDeliveryUnconfirmed {
			t.Fatalf("got code %s, want %s", code, LiveErrDeliveryUnconfirmed)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for DeliveryUnconfirmed")
	}
	if !bridge.IsClosed() {
		t.Fatal("expected bridge closed after ack timeout")
	}
}

func TestUnconfirmedCancellationAndRejectedDeliveryFailFast(t *testing.T) {
	ctx := context.Background()

	// 1. Hung runner ignoring cancellation triggers CancellationUnconfirmed on Close.
	var mu sync.Mutex
	var hungErrs []LiveErrorCode
	started := make(chan struct{}, 1)
	unblockHung := make(chan struct{})
	defer close(unblockHung)

	hung, err := NewDelegationBridge(
		NewRunnerOptions(RunnerFn(func(_ RunContext, _ Task) (string, error) {
			started <- struct{}{}
			<-unblockHung
			return "", NewRunnerCancelledError()
		})).
			WithCancelGrace(40*time.Millisecond).
			WithOnError(func(err *LiveError) {
				mu.Lock()
				hungErrs = append(hungErrs, err.Code)
				mu.Unlock()
			}),
		"s-1",
		func(_ context.Context, _ OutboundFrame) error { return nil },
	)
	if err != nil {
		t.Fatalf("hung bridge: %v", err)
	}
	if _, err := hung.HandleText(createdEventJSON("d-hung", "hang", "task")); err != nil {
		t.Fatalf("d-hung: %v", err)
	}
	<-started
	closeErr := hung.Close(ctx)
	if code, _ := LiveErrorCodeOf(closeErr); code != LiveErrCancellationUnconfirmed {
		t.Fatalf("expected CancellationUnconfirmed, got %v", closeErr)
	}
	mu.Lock()
	foundUnconfirmed := false
	for _, c := range hungErrs {
		if c == LiveErrCancellationUnconfirmed {
			foundUnconfirmed = true
		}
	}
	mu.Unlock()
	if !foundUnconfirmed {
		t.Fatalf("expected CancellationUnconfirmed in observer, got %v", hungErrs)
	}

	// 2. Server error matching client_event_id triggers DeliveryRejected.
	var sent []OutboundFrame
	var rejErrs []LiveErrorCode
	rej, err := NewDelegationBridge(
		NewRunnerOptions(RunnerFn(func(_ RunContext, _ Task) (string, error) {
			return "answer", nil
		})).WithOnError(func(err *LiveError) {
			mu.Lock()
			rejErrs = append(rejErrs, err.Code)
			mu.Unlock()
		}),
		"s-1",
		func(_ context.Context, frame OutboundFrame) error {
			mu.Lock()
			sent = append(sent, frame)
			mu.Unlock()
			return nil
		},
	)
	if err != nil {
		t.Fatalf("rej bridge: %v", err)
	}
	if _, err := rej.HandleText(createdEventJSON("d-rej", "ask", "task")); err != nil {
		t.Fatalf("d-rej: %v", err)
	}
	_ = rej.WhenIdle(ctx)
	_ = rej.Flush(ctx)
	evID, _ := sent[0].GetEventID()
	errFrame := fmt.Sprintf(
		`{"action":"error","data":{"type":"error","error":{"code":"unknown_delegation_id","message":"gone","client_event_id":%q}}}`,
		evID,
	)
	if handled, err := rej.HandleText(errFrame); err != nil || !handled {
		t.Fatalf("error frame handling = (%v, %v)", handled, err)
	}
	if !rej.IsClosed() {
		t.Fatal("expected bridge closed on DeliveryRejected")
	}
	if len(rejErrs) != 1 || rejErrs[0] != LiveErrDeliveryRejected {
		t.Fatalf("expected DeliveryRejected, got %v", rejErrs)
	}
	_ = rej.Close(ctx)
}

func TestConnectLiveOverLoopbackWSRunsDelegationAndPassesMediaThrough(t *testing.T) {
	type receivedFrame struct {
		Action  string `json:"action"`
		EventID string `json:"event_id"`
		Content string `json:"content"`
		Status  string `json:"status"`
	}
	receivedCh := make(chan []receivedFrame, 1)

	srv := NewFakeMossServer(func(r *http.Request, conn *websocket.Conn) {
		ctx := r.Context()
		if got := r.Header.Get("Authorization"); got != "Bearer sk-live-test" {
			t.Errorf("unexpected auth: %q", got)
			return
		}
		typ, data, err := conn.Read(ctx)
		if err != nil || typ != websocket.MessageText {
			t.Errorf("read attach: %v", err)
			return
		}
		var attach struct {
			Action      string `json:"action"`
			MemoryScope string `json:"memory_scope"`
			Delegation  struct {
				Type string `json:"type"`
			} `json:"delegation"`
		}
		if err := json.Unmarshal(data, &attach); err != nil {
			t.Errorf("unmarshal attach: %v", err)
			return
		}
		if attach.Action != "attach_session" || attach.Delegation.Type != "client" || attach.MemoryScope != "user" {
			t.Errorf("unexpected attach: %+v", attach)
			return
		}

		_ = conn.Write(ctx, websocket.MessageText, []byte(attachedEventJSON("sess-ws-1")))
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"action":"output.transcript.done","data":{"text":"working on it"}}`))
		_ = conn.Write(ctx, websocket.MessageBinary, []byte{1, 2, 3, 4})
		_ = conn.Write(ctx, websocket.MessageText, []byte(createdEventJSON("del-ws-1", "find docs", "task")))

		var received []receivedFrame
		for len(received) < 2 {
			typ, msg, err := conn.Read(ctx)
			if err != nil {
				break
			}
			if typ != websocket.MessageText {
				continue
			}
			var rf receivedFrame
			if err := json.Unmarshal(msg, &rf); err != nil {
				continue
			}
			ackAction := "session.commentary.appended"
			if rf.Action == "session.thinking.append" {
				ackAction = "session.thinking.appended"
			}
			_ = conn.Write(ctx, websocket.MessageText, []byte(ackEventJSON(ackAction, rf.EventID, "del-ws-1")))
			received = append(received, rf)
		}
		receivedCh <- received
	})
	defer srv.Close()

	runner := RunnerFn(func(rctx RunContext, task Task) (string, error) {
		if task.Objective != "find docs" {
			return "", fmt.Errorf("unexpected objective: %q", task.Objective)
		}
		if _, err := rctx.ReportProgress("searching docs"); err != nil {
			return "", err
		}
		return "Found 3 docs.", nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := ConnectLive(ctx,
		NewConnectOptions(srv.WSURL(), "sk-live-test", NewRunnerOptions(runner)).
			WithModel("moss-live-1.0").
			WithUser("user-42").
			WithMemoryScope(MemoryScopeUser),
	)
	if err != nil {
		t.Fatalf("ConnectLive: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()

	if conn.SessionID != "sess-ws-1" {
		t.Fatalf("SessionID = %q", conn.SessionID)
	}

	first := <-conn.Passthrough()
	if first.Kind != PassthroughText || !strings.Contains(first.Text, "output.transcript.done") {
		t.Fatalf("first passthrough mismatch: %+v", first)
	}
	second := <-conn.Passthrough()
	if second.Kind != PassthroughBinary || len(second.Binary) != 4 || second.Binary[0] != 1 || second.Binary[3] != 4 {
		t.Fatalf("second passthrough mismatch: %+v", second)
	}

	serverReceived := <-receivedCh
	if len(serverReceived) != 2 {
		t.Fatalf("server received %d frames, want 2", len(serverReceived))
	}
	if serverReceived[0].Action != "session.thinking.append" || serverReceived[0].Content != "searching docs" {
		t.Fatalf("serverReceived[0] = %+v", serverReceived[0])
	}
	if serverReceived[1].Action != "session.commentary.append" || serverReceived[1].Status != "completed" || serverReceived[1].Content != "Found 3 docs." {
		t.Fatalf("serverReceived[1] = %+v", serverReceived[1])
	}

	if err := conn.Bridge().WhenIdle(ctx); err != nil {
		t.Fatalf("WhenIdle: %v", err)
	}
	if err := conn.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

// --- Contract verification tests (mirroring moss_delegation.rs) ---

type sampleAdapterFixture struct {
	id      int
	started chan struct{}
	stopped atomic.Bool
	mu      sync.Mutex
	touches []string
}

func (f *sampleAdapterFixture) Runner() TaskRunner {
	return RunnerFn(func(rctx RunContext, task Task) (string, error) {
		f.mu.Lock()
		f.touches = append(f.touches, fmt.Sprintf("fixture-%d:%s", f.id, task.DelegationID))
		f.mu.Unlock()
		if strings.Contains(task.DelegationID, "long") {
			select {
			case f.started <- struct{}{}:
			default:
			}
			<-rctx.Ctx.Done()
			f.stopped.Store(true)
			return "", NewRunnerCancelledError()
		}
		if _, err := rctx.ReportProgress("working"); err != nil {
			return "", err
		}
		return fmt.Sprintf("ok-%d", f.id), nil
	})
}

func (f *sampleAdapterFixture) Task() Task {
	return Task{
		SessionID:    fmt.Sprintf("sess-%d", f.id),
		DelegationID: fmt.Sprintf("short-%d", f.id),
		Objective:    "say hi",
		Purpose:      TaskPurposeTask,
		Context:      []ContextLine{{Role: "user", Content: "hi"}},
	}
}

func (f *sampleAdapterFixture) LongTask() Task {
	return Task{
		SessionID:    fmt.Sprintf("sess-%d", f.id),
		DelegationID: fmt.Sprintf("long-%d", f.id),
		Objective:    "wait forever",
		Purpose:      TaskPurposeTask,
	}
}

func (f *sampleAdapterFixture) WaitStarted(ctx context.Context) error {
	select {
	case <-f.started:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *sampleAdapterFixture) AssertCompleted(_ context.Context, result string) error {
	want := fmt.Sprintf("ok-%d", f.id)
	if result != want {
		return NewContractAssertionError(fmt.Sprintf("expected %s, got %s", want, result))
	}
	return nil
}

func (f *sampleAdapterFixture) AssertStopped(_ context.Context) error {
	if !f.stopped.Load() {
		return NewContractAssertionError("long task did not mark stopped")
	}
	return nil
}

func (f *sampleAdapterFixture) AssertIsolatedFrom(_ context.Context, other AdapterFixture) error {
	o := other.(*sampleAdapterFixture)
	f.mu.Lock()
	mine := append([]string(nil), f.touches...)
	f.mu.Unlock()
	o.mu.Lock()
	theirs := append([]string(nil), o.touches...)
	o.mu.Unlock()

	myPrefix := fmt.Sprintf("fixture-%d:", f.id)
	theirPrefix := fmt.Sprintf("fixture-%d:", o.id)
	for _, s := range mine {
		if !strings.HasPrefix(s, myPrefix) {
			return NewContractAssertionError("shared state leaked into mine")
		}
	}
	for _, s := range theirs {
		if !strings.HasPrefix(s, theirPrefix) {
			return NewContractAssertionError("shared state leaked into theirs")
		}
	}
	return nil
}

func (f *sampleAdapterFixture) Cleanup(_ context.Context) {}

type sampleProgressFixture struct {
	once sync.Once
	gate chan struct{}
}

func (f *sampleProgressFixture) Runner() TaskRunner {
	return RunnerFn(func(rctx RunContext, _ Task) (string, error) {
		if _, err := rctx.ReportProgress("step 1 complete"); err != nil {
			return "", err
		}
		select {
		case <-f.gate:
		case <-rctx.Ctx.Done():
			return "", NewRunnerCancelledError()
		}
		return "final result", nil
	})
}

func (f *sampleProgressFixture) Task() Task {
	return Task{
		SessionID:    "s-prog",
		DelegationID: "d-prog",
		Objective:    "stream progress",
		Purpose:      TaskPurposeTask,
	}
}

func (f *sampleProgressFixture) MaxProgressBytes() int { return MAX_PROGRESS_BYTES }

func (f *sampleProgressFixture) Release(_ context.Context) {
	f.once.Do(func() { close(f.gate) })
}

func (f *sampleProgressFixture) AssertProgress(_ context.Context, progress []string, result string) error {
	if len(progress) != 1 || progress[0] != "step 1 complete" || result != "final result" {
		return NewContractAssertionError(fmt.Sprintf("unexpected progress=%v result=%q", progress, result))
	}
	return nil
}

func (f *sampleProgressFixture) Cleanup(_ context.Context) {}

func TestAdapterAndProgressContractHarnessesVerifyRunners(t *testing.T) {
	ctx := context.Background()
	var seq atomic.Int64
	err := VerifyAdapterContract(ctx, func(_ context.Context) AdapterFixture {
		return &sampleAdapterFixture{
			id:      int(seq.Add(1)),
			started: make(chan struct{}, 1),
		}
	}, DefaultAdapterContractOptions())
	if err != nil {
		t.Fatalf("VerifyAdapterContract: %v", err)
	}

	prog := &sampleProgressFixture{gate: make(chan struct{})}
	if err := VerifyProgressContract(ctx, prog, 5*time.Second); err != nil {
		t.Fatalf("VerifyProgressContract: %v", err)
	}
}
