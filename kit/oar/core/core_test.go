package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestVoyageRoundTripAndValidation(t *testing.T) {
	fixturePath := filepath.Join("..", "..", "..", "v", "oar", "tests", "fixtures", "go-voyage.jsonl")
	gold, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read fixture %s: %v", fixturePath, err)
	}
	reader, err := NewVoyageReader(bytes.NewReader(gold))
	if err != nil {
		t.Fatalf("NewVoyageReader: %v", err)
	}
	var out bytes.Buffer
	writer, err := NewVoyageWriter(&out, reader.Header)
	if err != nil {
		t.Fatalf("NewVoyageWriter: %v", err)
	}
	var rows []*VoyageRecord
	for {
		rec, err := reader.Read()
		if err != nil {
			t.Fatalf("reader.Read: %v", err)
		}
		if rec == nil {
			break
		}
		if err := writer.Write(rec); err != nil {
			t.Fatalf("writer.Write: %v", err)
		}
		rows = append(rows, rec)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	if !bytes.Equal(rows[0].Raw, []byte{0, 1, 255}) {
		t.Fatalf("unexpected raw bytes: %v", rows[0].Raw)
	}
	if len(rows[0].AgentPath) != 0 {
		t.Fatalf("expected empty root path, got %v", rows[0].AgentPath)
	}
	if len(rows[1].AgentPath) != 1 || rows[1].AgentPath[0] != "child" {
		t.Fatalf("expected [child], got %v", rows[1].AgentPath)
	}
	// Non-monotonic seq rejected.
	if err := writer.Write(rows[2]); err == nil {
		t.Fatalf("expected non-monotonic write error")
	}

	restored, err := NewVoyageReader(bytes.NewReader(out.Bytes()))
	if err != nil {
		t.Fatalf("restored NewVoyageReader: %v", err)
	}
	for i, want := range rows {
		got, err := restored.Read()
		if err != nil {
			t.Fatalf("restored Read[%d]: %v", i, err)
		}
		if got == nil {
			t.Fatalf("unexpected EOF at row %d", i)
		}
		bWant, _ := json.Marshal(want)
		bGot, _ := json.Marshal(got)
		if !bytes.Equal(bWant, bGot) {
			t.Fatalf("row %d mismatch:\nwant=%s\ngot =%s", i, bWant, bGot)
		}
	}
	if extra, err := restored.Read(); err != nil || extra != nil {
		t.Fatalf("expected clean EOF, got rec=%v err=%v", extra, err)
	}

	// Broken evidence lines must be rejected.
	badLines := []string{
		`{"seq":0,"kind":"frame","sessionId":"1","agentPath":null}`,
		`{"seq":-1,"kind":"frame","sessionId":"1","agentPath":[]}`,
		`{"seq":0,"kind":"frame","sessionId":"","agentPath":[]}`,
		`{"seq":0,"kind":"frame","sessionId":"1","agentPath":[],"raw":"!"}`,
	}
	for _, bad := range badLines {
		stream := "{\"format\":\"oar-voyage/3\",\"version\":3}\n" + bad + "\n"
		r, err := NewVoyageReader(strings.NewReader(stream))
		if err != nil {
			t.Fatalf("header should parse: %v", err)
		}
		if _, err := r.Read(); err == nil {
			t.Fatalf("expected error for malformed record: %s", bad)
		}
	}
}

func TestBufferedRecorderTailReopenAndLargeTrailingRecord(t *testing.T) {
	dir := t.TempDir()

	// 1. Header-only file reopens cleanly with Last == nil.
	hdrOnly := filepath.Join(dir, "header_only.jsonl")
	f, err := os.Create(hdrOnly)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewVoyageWriter(f, NewVoyageHeader("scripted", "s-hdr", 100)); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	rfHdr, err := OpenRecordFile(hdrOnly)
	if err != nil {
		t.Fatal(err)
	}
	if !rfHdr.HasHeader || rfHdr.Last != nil {
		t.Fatalf("expected HasHeader=true Last=nil, got HasHeader=%v Last=%v", rfHdr.HasHeader, rfHdr.Last)
	}
	_ = rfHdr.file.Close()

	// 2. Buffered writes flush on explicit Flush and Close; tail reopen recovers last_seq.
	path := filepath.Join(dir, "session.jsonl")
	rf, err := OpenRecordFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rec := StartRecorder(rf, "scripted", "s1", dir, nil)
	r0 := NewVoyageRecord(VoyageFrame, "s1", 100)
	r0.Seq = 0
	r0.FrameType = "text_delta"
	if err := rec.Write(&r0); err != nil {
		t.Fatal(err)
	}
	r1 := NewVoyageRecord(VoyageFrame, "s1", 101)
	r1.Seq = 1
	r1.FrameType = "text_delta"
	if err := rec.Write(&r1); err != nil {
		t.Fatal(err)
	}
	if err := rec.Flush(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenRecordFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reopened.HasHeader || reopened.Last == nil || *reopened.Last != 1 {
		t.Fatalf("expected Last=1, got %v", reopened.Last)
	}
	_ = reopened.file.Close()
	_ = rec.Close()

	// 3. Large trailing record (>64 KiB) falls back to full scan cleanly.
	rf2, err := OpenRecordFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rec2 := StartRecorder(rf2, "scripted", "s1", dir, nil)
	if rec2.Base() != 2 {
		t.Fatalf("expected base=2, got %d", rec2.Base())
	}
	big := NewVoyageRecord(VoyageFrame, "s1", 102)
	big.Seq = 0
	big.FrameType = "raw_chunk"
	big.Raw = bytes.Repeat([]byte{'x'}, 80*1024)
	if err := rec2.Write(&big); err != nil {
		t.Fatal(err)
	}
	if err := rec2.Close(); err != nil {
		t.Fatal(err)
	}
	reopenedBig, err := OpenRecordFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopenedBig.file.Close() }()
	if !reopenedBig.HasHeader || reopenedBig.Last == nil || *reopenedBig.Last != 2 {
		t.Fatalf("expected Last=2, got %v", reopenedBig.Last)
	}
}

func TestCoreStateCompactionAndAccounting(t *testing.T) {
	// CompactionState eliminates illegal combinations.
	var c CompactionState
	if c.IsActive() || c.IsManual() {
		t.Fatalf("zero CompactionState must be Idle")
	}
	c = CompactionAuto
	if !c.IsActive() || c.IsManual() {
		t.Fatalf("CompactionAuto must be active and not manual")
	}
	c = CompactionManual
	if !c.IsActive() || !c.IsManual() {
		t.Fatalf("CompactionManual must be active and manual")
	}

	// Only root usage reported in this turn is charged (qwen).
	sc := NewSessionCore("qwen", "meter", nil)
	rx := sc.Subscribe(false)
	runTurn := func(rootUsage, childUsage string) (*uint64, *uint64) {
		if err := sc.BeginTurn("run"); err != nil {
			t.Fatal(err)
		}
		if rootUsage != "" {
			msg := `{"type":"result","usage":` + rootUsage + `}`
			sc.RecordRaw("result", nil, msg, json.RawMessage(msg)).Close()
		}
		if childUsage != "" {
			msg := `{"type":"result","usage":` + childUsage + `}`
			sc.RecordRaw("result", []string{"child"}, msg, json.RawMessage(msg)).Close()
		}
		sc.EmitRoot(EventKind{Type: EventTurnFinished, Reason: StopCompleted})
		for {
			ev := <-rx
			if ev.Kind.Type == EventTurnFinished {
				return ev.Kind.Usage.InputTokens, ev.Kind.Usage.OutputTokens
			}
		}
	}
	in, out := runTurn(`{"input_tokens":30,"output_tokens":12}`, `{"input_tokens":999,"output_tokens":88}`)
	if in == nil || *in != 30 || out == nil || *out != 12 {
		t.Fatalf("expected (30, 12), got (%v, %v)", in, out)
	}
	in, out = runTurn("", "")
	if in != nil || out != nil {
		t.Fatalf("expected (nil, nil), got (%v, %v)", in, out)
	}
	in, out = runTurn(`{"input_tokens":35}`, "")
	if in != nil || out != nil {
		t.Fatalf("expected (nil, nil) on incomplete usage, got (%v, %v)", in, out)
	}
	in, out = runTurn(`{"input_tokens":2,"output_tokens":0}`, "")
	if in == nil || *in != 2 || out == nil || *out != 0 {
		t.Fatalf("expected (2, 0), got (%v, %v)", in, out)
	}
	in, out = runTurn("", `{"input_tokens":100,"output_tokens":50}`)
	if in != nil || out != nil {
		t.Fatalf("expected (nil, nil) for child-only usage, got (%v, %v)", in, out)
	}

	// Cumulative usage requires known preceding turn boundary (claude).
	sc2 := NewSessionCore("claude", "cumulative", nil)
	rx2 := sc2.Subscribe(false)
	runCum := func(inTok, outTok *uint64) (*uint64, *uint64) {
		if err := sc2.BeginTurn("work"); err != nil {
			t.Fatal(err)
		}
		if inTok != nil && outTok != nil {
			frame := mustJSON(struct {
				Type       string `json:"type"`
				ModelUsage map[string]struct {
					InputTokens  uint64 `json:"inputTokens"`
					OutputTokens uint64 `json:"outputTokens"`
				} `json:"modelUsage"`
			}{
				Type: "result",
				ModelUsage: map[string]struct {
					InputTokens  uint64 `json:"inputTokens"`
					OutputTokens uint64 `json:"outputTokens"`
				}{"model": {InputTokens: *inTok, OutputTokens: *outTok}},
			})
			sc2.RecordRaw("result", nil, string(frame), frame).Close()
		}
		sc2.EmitRoot(EventKind{Type: EventTurnFinished, Reason: StopCompleted})
		for {
			ev := <-rx2
			if ev.Kind.Type == EventTurnFinished {
				return ev.Kind.Usage.InputTokens, ev.Kind.Usage.OutputTokens
			}
		}
	}
	u := func(v uint64) *uint64 { return &v }
	in, out = runCum(u(8), u(2))
	if in == nil || *in != 8 || out == nil || *out != 2 {
		t.Fatalf("expected (8, 2), got (%v, %v)", in, out)
	}
	in, out = runCum(nil, nil)
	if in != nil || out != nil {
		t.Fatalf("expected (nil, nil), got (%v, %v)", in, out)
	}
	in, out = runCum(u(21), u(6))
	if in != nil || out != nil {
		t.Fatalf("expected (nil, nil) after gap, got (%v, %v)", in, out)
	}
	in, out = runCum(u(24), u(7))
	if in == nil || *in != 3 || out == nil || *out != 1 {
		t.Fatalf("expected (3, 1), got (%v, %v)", in, out)
	}

	// Antigravity additive Gemini totals even when resumed.
	sc3 := NewSessionCore("antigravity", "agy-meter", nil)
	sc3.ResumeMeter(json.RawMessage("null"), "acp_resume_baseline_unknown")
	rx3 := sc3.Subscribe(false)
	if err := sc3.BeginTurn("first"); err != nil {
		t.Fatal(err)
	}
	agyFrame := `{"sessionId":"agy-meter","update":{"sessionUpdate":"usage_update","used":12000,"size":1000000,"usage":{"inputTokens":400,"cachedReadTokens":1600,"cachedWriteTokens":200,"outputTokens":150,"thoughtTokens":350}}}`
	sc3.RecordRaw("session/update/usage_update", nil, agyFrame, json.RawMessage(agyFrame)).Close()
	sc3.EmitRoot(EventKind{Type: EventTurnFinished, Reason: StopCompleted})
	var gotUsage Usage
	for {
		ev := <-rx3
		if ev.Kind.Type == EventTurnFinished {
			gotUsage = ev.Kind.Usage
			break
		}
	}
	if gotUsage.InputTokens == nil || *gotUsage.InputTokens != 2000 {
		t.Fatalf("expected input_tokens=2000, got %v", gotUsage.InputTokens)
	}
	if gotUsage.OutputTokens == nil || *gotUsage.OutputTokens != 500 {
		t.Fatalf("expected output_tokens=500, got %v", gotUsage.OutputTokens)
	}
	if gotUsage.CacheReadTokens == nil || *gotUsage.CacheReadTokens != 1600 {
		t.Fatalf("expected cache_read_tokens=1600, got %v", gotUsage.CacheReadTokens)
	}
	if gotUsage.CacheWriteTokens == nil || *gotUsage.CacheWriteTokens != 200 {
		t.Fatalf("expected cache_write_tokens=200, got %v", gotUsage.CacheWriteTokens)
	}
	if gotUsage.ReasoningTokens == nil || *gotUsage.ReasoningTokens != 350 {
		t.Fatalf("expected reasoning_tokens=350, got %v", gotUsage.ReasoningTokens)
	}
	if gotUsage.ContextUsedTokens == nil || *gotUsage.ContextUsedTokens != 12000 {
		t.Fatalf("expected context_used_tokens=12000, got %v", gotUsage.ContextUsedTokens)
	}
	if gotUsage.ContextWindowTokens == nil || *gotUsage.ContextWindowTokens != 1000000 {
		t.Fatalf("expected context_window_tokens=1000000, got %v", gotUsage.ContextWindowTokens)
	}
}

func TestSlowEventSubscriberEvictedWithoutBlockingFastSubscriber(t *testing.T) {
	sc := NewSessionCore("scripted", "sess-backpressure", nil)
	slowRx := sc.SubscribeWithCapacity(4)
	fastRx := sc.SubscribeWithCapacity(64)

	for i := 0; i < 20; i++ {
		sc.EmitRoot(EventKind{Type: EventTextDelta, Text: "chunk"})
	}

	var fastGot []Event
	for len(fastGot) < 20 {
		select {
		case ev := <-fastRx:
			fastGot = append(fastGot, ev)
		default:
			t.Fatalf("fast subscriber missing events, got %d", len(fastGot))
		}
	}
	if fastGot[0].Seq != 0 || fastGot[19].Seq != 19 {
		t.Fatalf("unexpected fast seqs: %d..%d", fastGot[0].Seq, fastGot[19].Seq)
	}

	var slowGot []Event
	for ev := range slowRx {
		slowGot = append(slowGot, ev)
	}
	if len(slowGot) != 4 || slowGot[3].Seq != 3 {
		t.Fatalf("expected 4 evicted slow events ending at seq 3, got len=%d", len(slowGot))
	}
}

func TestRemoteDispatchMetaRedactsTokenAndWireTraceRedacts(t *testing.T) {
	tok := "super-secret-token-value"
	sid := "sess-1"
	meta := RemoteDispatchMeta{
		SessionID:       &sid,
		McpSessionToken: &tok,
	}
	rendered := meta.String()
	if strings.Contains(rendered, tok) || !strings.Contains(rendered, "[REDACTED]") {
		t.Fatalf("RemoteDispatchMeta did not redact token: %s", rendered)
	}

	ring := newWireTraceRing(2)
	s1 := ring.register("claude", 101)
	s1.push("send", "hello-1")
	s2 := ring.register("codex", 102)
	s2.push("recv", "hello-2")
	s3 := ring.register("acp", 103)
	s3.push("send", "hello-3")
	snaps := ring.snapshots()
	if len(snaps) != 2 || snaps[0].PID != 102 || snaps[1].PID != 103 {
		t.Fatalf("unexpected ring snapshots: %+v", snaps)
	}

	wt := OpenWireTrace("test-wire-redact", 99999, nil)
	wt.Log("send", `{"apiKey":"sk-fake-wire-secret-1234"}`)
	global := RecentWireTraces()
	var found *WireTraceSnapshot
	for i := range global {
		if global[i].Label == "test-wire-redact" && global[i].PID == 99999 {
			found = &global[i]
			break
		}
	}
	if found == nil || len(found.Entries) == 0 {
		t.Fatalf("wire trace session not recorded")
	}
	last := found.Entries[len(found.Entries)-1].Line
	if !strings.Contains(last, "[REDACTED]") || strings.Contains(last, "sk-fake-wire-secret-1234") {
		t.Fatalf("expected secret redaction in wire trace, got %s", last)
	}
}

func TestLineChildAndRunOutputWithTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix shell process test")
	}

	// LineChild streams stdout, stderr, and exit code.
	lineCh := make(chan string, 8)
	exitCh := make(chan struct {
		code   *int
		stderr string
	}, 1)
	child, err := SpawnLineChild(SpawnSpec{
		Label:  "test-stream",
		Binary: "/bin/sh",
		Args:   []string{"-c", "echo first; echo errline >&2; echo second; exit 7"},
		Cwd:    os.TempDir(),
	}, func(line string) {
		lineCh <- line
	}, func(code *int, stderr string) {
		exitCh <- struct {
			code   *int
			stderr string
		}{code: code, stderr: stderr}
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case res := <-exitCh:
		if res.code == nil || *res.code != 7 {
			t.Fatalf("expected exit code 7, got %v", res.code)
		}
		if !strings.Contains(res.stderr, "errline") {
			t.Fatalf("expected stderr to contain errline, got %q", res.stderr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for LineChild exit")
	}
	var lines []string
	for len(lineCh) > 0 {
		lines = append(lines, <-lineCh)
	}
	if len(lines) != 2 || lines[0] != "first" || lines[1] != "second" {
		t.Fatalf("unexpected stdout lines: %v", lines)
	}
	code, sig, ok := child.Status()
	if !ok || code != 7 || sig != "" {
		t.Fatalf("unexpected child status: code=%d sig=%q ok=%v", code, sig, ok)
	}

	// RunOutputWithTimeout: capture, truncate, timeout, missing binary.
	ctx := context.Background()
	cmd := exec.Command("/bin/sh", "-c", "printf 'hello-out'; printf 'hello-err' >&2; exit 3")
	out, err := RunOutputWithTimeout(ctx, cmd, 5*time.Second, -1)
	if err != nil {
		t.Fatal(err)
	}
	if out.TimedOut || out.Success() {
		t.Fatalf("expected non-zero non-timeout output")
	}
	if c, ok := out.Code(); !ok || c != 3 {
		t.Fatalf("expected code 3, got %d (%v)", c, ok)
	}
	if out.StdoutLossy() != "hello-out" || out.StderrLossy() != "hello-err" {
		t.Fatalf("unexpected streams: out=%q err=%q", out.StdoutLossy(), out.StderrLossy())
	}

	truncCmd := exec.Command("/bin/sh", "-c", "printf '0123456789abcdef'")
	trunc, err := RunOutputWithTimeout(ctx, truncCmd, 5*time.Second, 6)
	if err != nil {
		t.Fatal(err)
	}
	if !trunc.Success() || !trunc.StdoutTruncated || trunc.StdoutLossy() != "012345\n[truncated]" {
		t.Fatalf("unexpected truncated output: %+v", trunc)
	}

	timeoutCmd := exec.Command("/bin/sh", "-c", "echo partial; sleep 30")
	timed, err := RunOutputWithTimeout(ctx, timeoutCmd, 150*time.Millisecond, 1024)
	if err != nil {
		t.Fatal(err)
	}
	if !timed.TimedOut || timed.Success() || !strings.Contains(timed.StdoutLossy(), "partial") {
		t.Fatalf("unexpected timeout output: timed=%v out=%q", timed.TimedOut, timed.StdoutLossy())
	}

	_, err = RunOutputWithTimeout(ctx, exec.Command("/definitely/missing/vibevalley-binary"), time.Second, -1)
	if err == nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected NotExist error, got %v", err)
	}
}

func TestAbortWatchdogFiresAndDisarms(t *testing.T) {
	sc := NewSessionCore("claude", "wd-timeout", nil)
	rx := sc.Subscribe(true)
	if err := sc.BeginTurn("slow"); err != nil {
		t.Fatal(err)
	}
	wd := NewAbortWatchdog()
	var killed atomic.Bool
	done := wd.ArmWith(40*time.Millisecond, sc, func() {
		killed.Store(true)
	})
	<-done
	if !killed.Load() {
		t.Fatalf("expected watchdog to fire")
	}
	wd.FinishOnExit(sc, "process exited with status 143")
	var gotAborted, gotError, gotEnded bool
	for ev := range rx {
		switch ev.Kind.Type {
		case EventTurnFinished:
			if ev.Kind.Reason == StopAborted {
				gotAborted = true
			}
		case EventError:
			gotError = true
		case EventSessionEnded:
			gotEnded = true
		}
	}
	if !gotAborted || gotError || !gotEnded {
		t.Fatalf("unexpected abort watchdog events: aborted=%v error=%v ended=%v", gotAborted, gotError, gotEnded)
	}

	// Disarm path
	sc2 := NewSessionCore("codex", "wd-disarm", nil)
	rx2 := sc2.Subscribe(true)
	if err := sc2.BeginTurn("work"); err != nil {
		t.Fatal(err)
	}
	wd2 := NewAbortWatchdog()
	var killed2 atomic.Bool
	done2 := wd2.ArmWith(200*time.Millisecond, sc2, func() {
		killed2.Store(true)
	})
	wd2.OnTurnFinished()
	sc2.EmitRoot(EventKind{Type: EventTurnFinished, Reason: StopAborted})
	<-done2
	if killed2.Load() {
		t.Fatalf("disarmed watchdog must not fire")
	}
	wd2.FinishOnExit(sc2, "unexpected crash")
	sawErr := false
	for ev := range rx2 {
		if ev.Kind.Type == EventError && ev.Kind.Message == "unexpected crash" {
			sawErr = true
		}
	}
	if !sawErr {
		t.Fatalf("non-abort-killed exit should emit Error")
	}
}
