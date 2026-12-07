package js

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSandboxBasicEvalAndToolBindings(t *testing.T) {
	sb, err := New(Options{Limits: DefaultLimits()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	type addArgs struct {
		A int `json:"a"`
		B int `json:"b"`
	}
	type addRes struct {
		Sum int `json:"sum"`
	}

	if err := sb.BindTool("add", func(_ context.Context, raw json.RawMessage) (json.RawMessage, error) {
		var args addArgs
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, err
		}
		return json.Marshal(addRes{Sum: args.A + args.B})
	}); err != nil {
		t.Fatalf("BindTool: %v", err)
	}

	if err := sb.NewObject().
		SetString("name", "vibevalley").
		SetInt("version", 2).
		SetTool("double", func(_ context.Context, raw json.RawMessage) (json.RawMessage, error) {
			var n int
			if err := json.Unmarshal(raw, &n); err != nil {
				return nil, err
			}
			return json.Marshal(n * 2)
		}).
		Freeze().
		BindGlobal("host"); err != nil {
		t.Fatalf("BindGlobal: %v", err)
	}

	out, err := sb.EvalJSON(context.Background(), "test.js", `
		const r = add({ a: 19, b: 23 });
		({ sum: r.sum, doubled: host.double(r.sum), name: host.name, ver: host.version })
	`)
	if err != nil {
		t.Fatalf("EvalJSON: %v", err)
	}

	var got struct {
		Sum     int    `json:"sum"`
		Doubled int    `json:"doubled"`
		Name    string `json:"name"`
		Ver     int    `json:"ver"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Sum != 42 || got.Doubled != 84 || got.Name != "vibevalley" || got.Ver != 2 {
		t.Fatalf("unexpected output: %+v", got)
	}
}

func TestSandboxZeroAmbientIO(t *testing.T) {
	sb, err := New(Options{Limits: DefaultLimits()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	out, err := sb.EvalJSON(context.Background(), "ambient.js", `
		["fs", "fetch", "XMLHttpRequest", "WebSocket", "process", "env", "require", "window", "document", "os", "std"]
			.map(function(k) { return typeof globalThis[k]; })
	`)
	if err != nil {
		t.Fatalf("EvalJSON: %v", err)
	}
	var types []string
	if err := json.Unmarshal(out, &types); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for i, typ := range types {
		if typ != "undefined" {
			t.Fatalf("ambient global #%d leaked: got %q", i, typ)
		}
	}
}

func TestSandboxPreemptiveTimeout(t *testing.T) {
	lim := DefaultLimits()
	lim.Timeout = 40 * time.Millisecond
	sb, err := New(Options{Limits: lim})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	start := time.Now()
	_, err = sb.Eval(context.Background(), "loop.js", "while (true) {}")
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected timeout error, got nil")
	}
	if !IsKind(err, ErrTimeout) {
		t.Fatalf("expected ErrTimeout, got %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("interrupt took too long: %v", elapsed)
	}
}

func TestSandboxContextCancellation(t *testing.T) {
	lim := DefaultLimits()
	lim.Timeout = 5 * time.Second
	sb, err := New(Options{Limits: lim})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(30*time.Millisecond, cancel)

	_, err = sb.Eval(ctx, "cancel.js", "while (true) {}")
	if err == nil {
		t.Fatal("expected cancel error, got nil")
	}
	if !IsKind(err, ErrCancelled) {
		t.Fatalf("expected ErrCancelled, got %v", err)
	}
}

func TestSandboxStackOverflowLimit(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxCallStackSize = 64
	sb, err := New(Options{Limits: lim})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	_, err = sb.Eval(context.Background(), "stack.js", "function f() { return f(); } f();")
	if err == nil {
		t.Fatal("expected stack overflow error")
	}
	if !IsKind(err, ErrStackOverflow) {
		t.Fatalf("expected ErrStackOverflow, got %v", err)
	}
}

func TestSandboxMemoryAndStringGuards(t *testing.T) {
	lim := DefaultLimits()
	lim.MaxMemoryBytes = 64 * 1024
	lim.MaxStringBytes = 1024
	sb, err := New(Options{Limits: lim})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if _, err := sb.Eval(context.Background(), "repeat.js", `'a'.repeat(4096)`); !IsKind(err, ErrQuotaExceeded) {
		t.Fatalf("expected ErrQuotaExceeded on repeat, got %v", err)
	}

	sb2, err := New(Options{Limits: lim})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := sb2.Eval(context.Background(), "ab.js", `new ArrayBuffer(128 * 1024)`); !IsKind(err, ErrMemoryLimit) {
		t.Fatalf("expected ErrMemoryLimit on ArrayBuffer, got %v", err)
	}
}

func TestSandboxDeterministicClockAndPRNG(t *testing.T) {
	runOnce := func() string {
		sb, err := New(Options{
			Limits: DefaultLimits(),
			Deterministic: &DeterministicConfig{
				StartTimeMs: 1700000000000,
				Seed:        42,
			},
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		out, err := sb.EvalJSON(context.Background(), "det.js", `
			({ now: Date.now(), r1: Math.random(), r2: Math.random() })
		`)
		if err != nil {
			t.Fatalf("EvalJSON: %v", err)
		}
		return string(out)
	}

	a := runOnce()
	b := runOnce()
	if a != b {
		t.Fatalf("deterministic eval mismatch: %s vs %s", a, b)
	}
	if !strings.Contains(a, "1700000000000") {
		t.Fatalf("expected fixed timestamp in %s", a)
	}
}

func TestInstrumentStepMeteringAndVarQuota(t *testing.T) {
	guards := NewGuards("let x = 1; while (x < 5) { x++; } return x;", 99)
	src, err := Instrument("let x = 1; while (x < 5) { x++; } return x;", guards, 16)
	if err != nil {
		t.Fatalf("Instrument: %v", err)
	}

	lim := CodeModeLimits()
	lim.MaxSteps = 100
	sb, err := New(Options{Limits: lim})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := sb.BindFunc(guards.Tick, func() {
		if err := sb.Tick(); err != nil {
			panic(sb.Runtime().NewGoError(err))
		}
	}); err != nil {
		t.Fatalf("BindFunc tick: %v", err)
	}
	if err := sb.BindFunc(guards.String, func(v any) any { return v }); err != nil {
		t.Fatalf("BindFunc string: %v", err)
	}

	out, err := sb.EvalJSON(context.Background(), "inst.js", src)
	if err != nil {
		t.Fatalf("EvalJSON: %v", err)
	}
	if string(out) != "5" {
		t.Fatalf("expected 5, got %s", out)
	}
	if sb.Steps() == 0 {
		t.Fatal("expected steps > 0")
	}

	// Variable quota rejection.
	_, err = Instrument("let a=1, b=2, c=3;", guards, 2)
	if !IsKind(err, ErrVariableQuota) {
		t.Fatalf("expected ErrVariableQuota, got %v", err)
	}

	// Step quota enforcement.
	guards2 := NewGuards("while (true) {}", 7)
	src2, err := Instrument("while (true) {}", guards2, 16)
	if err != nil {
		t.Fatalf("Instrument loop: %v", err)
	}
	lim2 := CodeModeLimits()
	lim2.MaxSteps = 20
	sb2, err := New(Options{Limits: lim2})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	_ = sb2.BindFunc(guards2.Tick, func() {
		if err := sb2.Tick(); err != nil {
			panic(sb2.Runtime().NewGoError(err))
		}
	})
	_ = sb2.BindFunc(guards2.String, func(v any) any { return v })
	_, err = sb2.Eval(context.Background(), "loop.js", src2)
	if !IsKind(err, ErrStepQuota) {
		t.Fatalf("expected ErrStepQuota, got %v", err)
	}
}

func TestSandboxCallJSON(t *testing.T) {
	sb, err := New(Options{Limits: DefaultLimits()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := sb.Eval(context.Background(), "mod.js", `
		function render(state, ctx) {
			return { title: ctx.title, count: state.count + 1 };
		}
	`); err != nil {
		t.Fatalf("Eval: %v", err)
	}
	out, err := sb.CallJSON(
		context.Background(),
		"render",
		json.RawMessage(`{"count":4}`),
		json.RawMessage(`{"title":"hello"}`),
	)
	if err != nil {
		t.Fatalf("CallJSON: %v", err)
	}
	if string(out) != `{"title":"hello","count":5}` {
		t.Fatalf("unexpected CallJSON result: %s", out)
	}
}
