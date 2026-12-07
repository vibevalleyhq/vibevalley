package moss

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"vibevalley.dev/vibevalley/kit/core"
)

const defaultContractTimeout = 10 * time.Second

// ContractErrorKind classifies failures reported by VerifyAdapterContract and VerifyProgressContract.
type ContractErrorKind string

const (
	ContractErrLive                      ContractErrorKind = "live"
	ContractErrAdapterTimeout            ContractErrorKind = "adapter_timeout"
	ContractErrAdapterFailed             ContractErrorKind = "adapter_failed"
	ContractErrSummarizerTimeout         ContractErrorKind = "summarizer_timeout"
	ContractErrSummarizerFailed          ContractErrorKind = "summarizer_failed"
	ContractErrInvalidProgressText       ContractErrorKind = "invalid_progress_text"
	ContractErrInvalidResultLength       ContractErrorKind = "invalid_result_length"
	ContractErrLongTaskStartTimeout      ContractErrorKind = "long_task_start_timeout"
	ContractErrLongTaskSettledEarly      ContractErrorKind = "long_task_settled_early"
	ContractErrCancelSettleTimeout       ContractErrorKind = "cancel_settle_timeout"
	ContractErrConcurrentTimeout         ContractErrorKind = "concurrent_timeout"
	ContractErrFixtureAFailed            ContractErrorKind = "fixture_a_failed"
	ContractErrFixtureBFailed            ContractErrorKind = "fixture_b_failed"
	ContractErrProgressTimeout           ContractErrorKind = "progress_timeout"
	ContractErrNoProgressBeforeSettle    ContractErrorKind = "no_progress_before_settlement"
	ContractErrReleaseTimeout            ContractErrorKind = "release_timeout"
	ContractErrRunnerFailed              ContractErrorKind = "runner_failed"
	ContractErrMissingProgress           ContractErrorKind = "missing_progress"
	ContractErrSpokenProgressNotAllowed  ContractErrorKind = "spoken_progress_not_allowed"
	ContractErrProgressAfterCompletion   ContractErrorKind = "progress_after_completion"
	ContractErrAssertion                 ContractErrorKind = "assertion"
)

// ContractError is returned by VerifyAdapterContract, VerifyProgressContract, and fixture assertions.
type ContractError struct {
	Kind    ContractErrorKind
	Message string
	Cause   error
}

// NewContractAssertionError builds an Assertion ContractError.
func NewContractAssertionError(msg string) *ContractError {
	return &ContractError{Kind: ContractErrAssertion, Message: msg}
}

func (e *ContractError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return fmt.Sprintf("%s: %v", e.Kind, e.Cause)
	}
	return string(e.Kind)
}

func (e *ContractError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// AdapterFixture drives VerifyAdapterContract against a TaskRunner.
type AdapterFixture interface {
	Runner() TaskRunner
	Task() Task
	LongTask() Task
	WaitStarted(ctx context.Context) error
	AssertCompleted(ctx context.Context, result string) error
	AssertStopped(ctx context.Context) error
	AssertIsolatedFrom(ctx context.Context, other AdapterFixture) error
	Cleanup(ctx context.Context)
}

// AdapterContractOptions configures VerifyAdapterContract.
type AdapterContractOptions struct {
	Timeout          time.Duration
	MaxProgressBytes int
	SummarizeResult  ResultSummarizer
}

// DefaultAdapterContractOptions returns the documented default contract options.
func DefaultAdapterContractOptions() AdapterContractOptions {
	return AdapterContractOptions{
		Timeout:          defaultContractTimeout,
		MaxProgressBytes: MAX_PROGRESS_BYTES,
	}
}

// VerifyAdapterContract runs the three `@mossai/mosslive/testing` adapter contract assertions:
// 1. Returns a non-empty final answer within 2000 chars and emits only valid bounded progress.
// 2. Cancellation stops owned work before the runner returns.
// 3. Separate fixtures execute concurrently without sharing state.
func VerifyAdapterContract(
	ctx context.Context,
	createFixture func(ctx context.Context) AdapterFixture,
	opts AdapterContractOptions,
) error {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultContractTimeout
	}
	maxProgressBytes := opts.MaxProgressBytes
	if maxProgressBytes <= 0 {
		maxProgressBytes = MAX_PROGRESS_BYTES
	}
	limits := RunLimits{
		MaxProgressBytes: maxProgressBytes,
		MaxResultChars:   MAX_CONTENT_CHARS,
	}

	tg := core.NewTaskGroup(ctx)
	defer tg.Shutdown(timeout)

	// 1. Bounded final answer + valid progress.
	{
		fixture := createFixture(ctx)
		runCtx, cancel := context.WithCancel(ctx)
		var badMu sync.Mutex
		var badText string
		sink, err := NewProgressSink(
			func(text string, _ ProgressOptions) bool {
				if _, ok, err := NormalizeProgressText(text, maxProgressBytes); err != nil || !ok {
					badMu.Lock()
					badText = text
					badMu.Unlock()
				}
				return true
			},
			func() bool { return true },
			maxProgressBytes,
		)
		if err != nil {
			cancel()
			fixture.Cleanup(ctx)
			return &ContractError{Kind: ContractErrLive, Cause: err}
		}

		task := fixture.Task()
		type runRes struct {
			text string
			err  error
		}
		resCh := make(chan runRes, 1)
		tg.Go("contract-run", func(_ context.Context) {
			text, rErr := fixture.Runner().Run(RunContext{
				Ctx:      runCtx,
				Limits:   limits,
				Progress: sink,
			}, task)
			resCh <- runRes{text: text, err: rErr}
		})

		var checkErr error
		t := time.NewTimer(timeout)
		select {
		case res := <-resCh:
			t.Stop()
			if res.err != nil {
				checkErr = &ContractError{Kind: ContractErrAdapterFailed, Message: fmt.Sprintf("adapter returned error: %v", res.err), Cause: res.err}
			} else {
				badMu.Lock()
				bt := badText
				badMu.Unlock()
				if bt != "" {
					checkErr = &ContractError{Kind: ContractErrInvalidProgressText, Message: fmt.Sprintf("invalid progress text: %s", bt)}
				} else {
					result := res.text
					if runeCount(result) > MAX_CONTENT_CHARS && opts.SummarizeResult != nil {
						sumCtx, sumCancel := context.WithTimeout(runCtx, timeout)
						sumCh := make(chan runRes, 1)
						tg.Go("contract-summarize", func(_ context.Context) {
							s, sErr := opts.SummarizeResult(sumCtx, result, task, MAX_CONTENT_CHARS)
							sumCh <- runRes{text: s, err: sErr}
						})
						select {
						case sRes := <-sumCh:
							if sRes.err != nil {
								checkErr = &ContractError{Kind: ContractErrSummarizerFailed, Message: fmt.Sprintf("summarizer failed: %v", sRes.err), Cause: sRes.err}
							} else {
								result = sRes.text
							}
						case <-sumCtx.Done():
							checkErr = &ContractError{Kind: ContractErrSummarizerTimeout, Message: "summarizer did not settle within test timeout"}
						}
						sumCancel()
					}
					if checkErr == nil {
						if strings.TrimSpace(result) == "" || runeCount(result) > MAX_CONTENT_CHARS {
							checkErr = &ContractError{
								Kind:    ContractErrInvalidResultLength,
								Message: fmt.Sprintf("final result must be 1..=%d chars, got %d", MAX_CONTENT_CHARS, runeCount(result)),
							}
						} else if aErr := fixture.AssertCompleted(ctx, result); aErr != nil {
							checkErr = aErr
						}
					}
				}
			}
		case <-t.C:
			checkErr = &ContractError{Kind: ContractErrAdapterTimeout, Message: "adapter did not settle within test timeout"}
		}

		cancel()
		cleanCtx, cleanCancel := context.WithTimeout(ctx, timeout)
		fixture.Cleanup(cleanCtx)
		cleanCancel()
		if checkErr != nil {
			return checkErr
		}
	}

	// 2. Cancellation stops owned work before settlement.
	{
		fixture := createFixture(ctx)
		runCtx, cancel := context.WithCancel(ctx)
		var settled atomic.Bool
		sink, err := NewProgressSink(func(string, ProgressOptions) bool { return true }, func() bool { return true }, maxProgressBytes)
		if err != nil {
			cancel()
			fixture.Cleanup(ctx)
			return &ContractError{Kind: ContractErrLive, Cause: err}
		}

		doneCh := make(chan error, 1)
		tg.Go("contract-long-task", func(_ context.Context) {
			_, rErr := fixture.Runner().Run(RunContext{
				Ctx:      runCtx,
				Limits:   limits,
				Progress: sink,
			}, fixture.LongTask())
			settled.Store(true)
			doneCh <- rErr
		})

		var checkErr error
		startCtx, startCancel := context.WithTimeout(ctx, timeout)
		if wErr := fixture.WaitStarted(startCtx); wErr != nil {
			checkErr = &ContractError{Kind: ContractErrLongTaskStartTimeout, Message: "long_task did not start within test timeout", Cause: wErr}
		}
		startCancel()

		if checkErr == nil && settled.Load() {
			checkErr = &ContractError{Kind: ContractErrLongTaskSettledEarly, Message: "long_task fixture must remain active until cancelled"}
		}
		if checkErr == nil {
			cancel()
			t := time.NewTimer(timeout)
			select {
			case <-doneCh:
				t.Stop()
				if sErr := fixture.AssertStopped(ctx); sErr != nil {
					checkErr = sErr
				}
			case <-t.C:
				checkErr = &ContractError{Kind: ContractErrCancelSettleTimeout, Message: "cancelled runner did not settle within test timeout"}
			}
		}

		cancel()
		cleanCtx, cleanCancel := context.WithTimeout(ctx, timeout)
		fixture.Cleanup(cleanCtx)
		cleanCancel()
		if checkErr != nil {
			return checkErr
		}
	}

	// 3. Separate fixtures execute concurrently without sharing state.
	{
		a := createFixture(ctx)
		b := createFixture(ctx)
		ctxA, cancelA := context.WithCancel(ctx)
		ctxB, cancelB := context.WithCancel(ctx)
		sinkA, err := NewProgressSink(func(string, ProgressOptions) bool { return true }, func() bool { return true }, maxProgressBytes)
		if err != nil {
			cancelA()
			cancelB()
			return &ContractError{Kind: ContractErrLive, Cause: err}
		}
		sinkB, err := NewProgressSink(func(string, ProgressOptions) bool { return true }, func() bool { return true }, maxProgressBytes)
		if err != nil {
			cancelA()
			cancelB()
			return &ContractError{Kind: ContractErrLive, Cause: err}
		}

		var errA, errB error
		done := make(chan struct{})
		tg.Go("contract-concurrent", func(_ context.Context) {
			var wg sync.WaitGroup
			wg.Add(2)
			tg.Go("contract-concurrent-a", func(_ context.Context) {
				defer wg.Done()
				_, errA = a.Runner().Run(RunContext{Ctx: ctxA, Limits: limits, Progress: sinkA}, a.Task())
			})
			tg.Go("contract-concurrent-b", func(_ context.Context) {
				defer wg.Done()
				_, errB = b.Runner().Run(RunContext{Ctx: ctxB, Limits: limits, Progress: sinkB}, b.Task())
			})
			wg.Wait()
			close(done)
		})

		var checkErr error
		t := time.NewTimer(timeout)
		select {
		case <-done:
			t.Stop()
			if errA != nil {
				checkErr = &ContractError{Kind: ContractErrFixtureAFailed, Message: fmt.Sprintf("fixture A failed: %v", errA), Cause: errA}
			} else if errB != nil {
				checkErr = &ContractError{Kind: ContractErrFixtureBFailed, Message: fmt.Sprintf("fixture B failed: %v", errB), Cause: errB}
			} else if isoErr := a.AssertIsolatedFrom(ctx, b); isoErr != nil {
				checkErr = isoErr
			}
		case <-t.C:
			checkErr = &ContractError{Kind: ContractErrConcurrentTimeout, Message: "concurrent fixtures did not settle within test timeout"}
		}

		cancelA()
		cancelB()
		cleanCtx, cleanCancel := context.WithTimeout(ctx, timeout)
		var cwg sync.WaitGroup
		cwg.Add(2)
		tg.Go("contract-cleanup-a", func(_ context.Context) { defer cwg.Done(); a.Cleanup(cleanCtx) })
		tg.Go("contract-cleanup-b", func(_ context.Context) { defer cwg.Done(); b.Cleanup(cleanCtx) })
		cwg.Wait()
		cleanCancel()
		if checkErr != nil {
			return checkErr
		}
	}

	return nil
}

// ProgressFixture drives VerifyProgressContract against a streaming TaskRunner.
type ProgressFixture interface {
	Runner() TaskRunner
	Task() Task
	MaxProgressBytes() int
	Release(ctx context.Context)
	AssertProgress(ctx context.Context, progress []string, result string) error
	Cleanup(ctx context.Context)
}

// VerifyProgressContract verifies that progress arrives before completion, never forces spoken=true,
// stays within byte/character limits, and never fires after settlement.
func VerifyProgressContract(ctx context.Context, fixture ProgressFixture, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = defaultContractTimeout
	}
	maxBytes := fixture.MaxProgressBytes()
	if maxBytes <= 0 {
		maxBytes = MAX_PROGRESS_BYTES
	}

	runCtx, cancel := context.WithCancel(ctx)
	type seenEntry struct {
		text string
		opts ProgressOptions
	}
	var seenMu sync.Mutex
	var seen []seenEntry
	var settled atomic.Bool
	var late atomic.Bool
	firstProgress := make(chan struct{}, 1)

	sink, err := NewProgressSink(
		func(text string, opts ProgressOptions) bool {
			if settled.Load() {
				late.Store(true)
			}
			seenMu.Lock()
			seen = append(seen, seenEntry{text: text, opts: opts})
			seenMu.Unlock()
			select {
			case firstProgress <- struct{}{}:
			default:
			}
			return true
		},
		func() bool { return true },
		maxBytes,
	)
	if err != nil {
		cancel()
		return &ContractError{Kind: ContractErrLive, Cause: err}
	}

	type runOutcome struct {
		result string
		err    error
	}
	tg := core.NewTaskGroup(ctx)
	defer tg.Shutdown(timeout)
	doneCh := make(chan runOutcome, 1)
	tg.Go("contract-progress-run", func(_ context.Context) {
		res, rErr := fixture.Runner().Run(RunContext{
			Ctx: runCtx,
			Limits: RunLimits{
				MaxProgressBytes: maxBytes,
				MaxResultChars:   MAX_CONTENT_CHARS,
			},
			Progress: sink,
		}, fixture.Task())
		settled.Store(true)
		doneCh <- runOutcome{result: res, err: rErr}
	})

	var checkErr error
	var outcome runOutcome
	haveOutcome := false

	t := time.NewTimer(timeout)
	select {
	case <-firstProgress:
		t.Stop()
		if settled.Load() {
			checkErr = &ContractError{Kind: ContractErrNoProgressBeforeSettle, Message: "runner must report progress while work remains"}
		}
	case out := <-doneCh:
		t.Stop()
		outcome = out
		haveOutcome = true
		checkErr = &ContractError{Kind: ContractErrNoProgressBeforeSettle, Message: "runner must report progress while work remains"}
	case <-t.C:
		checkErr = &ContractError{Kind: ContractErrProgressTimeout, Message: "progress was not observable before timeout"}
	}

	if checkErr == nil {
		fixture.Release(ctx)
		t2 := time.NewTimer(timeout)
		select {
		case out := <-doneCh:
			t2.Stop()
			outcome = out
			haveOutcome = true
			if out.err != nil {
				checkErr = &ContractError{Kind: ContractErrRunnerFailed, Message: fmt.Sprintf("runner returned error: %v", out.err), Cause: out.err}
			}
		case <-t2.C:
			checkErr = &ContractError{Kind: ContractErrReleaseTimeout, Message: "runner did not complete after release()"}
		}
	}

	if checkErr == nil {
		seenMu.Lock()
		snap := append([]seenEntry(nil), seen...)
		seenMu.Unlock()

		if len(snap) == 0 {
			checkErr = &ContractError{Kind: ContractErrMissingProgress, Message: "expected at least one progress update"}
		} else {
			texts := make([]string, 0, len(snap))
			for _, item := range snap {
				if _, ok, nErr := NormalizeProgressText(item.text, maxBytes); nErr != nil || !ok {
					checkErr = &ContractError{Kind: ContractErrInvalidProgressText, Message: fmt.Sprintf("invalid progress text: %s", item.text)}
					break
				}
				if item.opts.Spoken {
					checkErr = &ContractError{Kind: ContractErrSpokenProgressNotAllowed, Message: "automatic progress must not force speech (spoken = true)"}
					break
				}
				texts = append(texts, item.text)
			}
			if checkErr == nil {
				if aErr := fixture.AssertProgress(ctx, texts, outcome.result); aErr != nil {
					checkErr = aErr
				}
			}
		}
	}

	cancel()
	fixture.Release(ctx)
	if !haveOutcome {
		t3 := time.NewTimer(timeout)
		select {
		case <-doneCh:
			t3.Stop()
		case <-t3.C:
		}
	}
	fixture.Cleanup(ctx)

	if checkErr != nil {
		return checkErr
	}
	if late.Load() {
		return &ContractError{Kind: ContractErrProgressAfterCompletion, Message: "progress reported after completion"}
	}
	return nil
}

// FakeMossServer is an offline loopback WebSocket test harness built on httptest + coder/websocket.
type FakeMossServer struct {
	server *httptest.Server
	wg     sync.WaitGroup
}

// NewFakeMossServer starts a loopback HTTP/WS server that invokes handler for each accepted connection.
func NewFakeMossServer(handler func(r *http.Request, conn *websocket.Conn)) *FakeMossServer {
	f := &FakeMossServer{}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			InsecureSkipVerify: true,
		})
		if err != nil {
			return
		}
		f.wg.Add(1)
		defer f.wg.Done()
		defer func() { _ = conn.CloseNow() }()
		handler(r, conn)
	}))
	return f
}

// WSURL returns the ws://127.0.0.1:<port> URL for this fake server.
func (f *FakeMossServer) WSURL() string {
	return "ws" + strings.TrimPrefix(f.server.URL, "http")
}

// Close shuts down the fake server and waits for active handlers to finish.
func (f *FakeMossServer) Close() {
	f.server.Close()
	f.wg.Wait()
}
