package codemode

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestExecuteVMDeterminismAndQuotas(t *testing.T) {
	ctx := context.Background()

	// Test deterministic clock, PRNG, and replayed tool/sleep.
	spec := &CodeModeSpec{
		Script: `
			class Acc { sum(xs) { return xs.reduce((a,b)=>a+b,0); } }
			const {items} = callTool("values", {});
			const r0 = rand(), r1 = Math.random();
			const t0 = new Date().toISOString();
			vibe.sleep(0);
			sleep(3);
			const v = vibe.call("sum", {sum: new Acc().sum(items.map(x=>x*2)), label: "t=" + clock.now()});
			return {v, t0, t1: new Date().getTime(), t2: Date.now(), r0, r1};
		`,
		Seed:        42,
		StartTimeMs: 1700000000000,
	}

	records := map[string]toolRecord{}
	sleeps := map[string]struct{}{}

	var out vmOutcome
	for iter := 0; iter < 10; iter++ {
		o, err := executeVM(ctx, "t1", 1700000000000, spec, records, sleeps)
		if err != nil {
			t.Fatalf("iter %d unexpected error: %v", iter, err)
		}
		if o.kind == outcomeTool {
			if o.toolCall.ToolName == "values" {
				records[o.toolKey] = toolRecord{ToolName: "values", Ok: true, Result: json.RawMessage(`{"items":[1,2,3]}`)}
			} else {
				records[o.toolKey] = toolRecord{ToolName: o.toolCall.ToolName, Ok: true, Result: o.toolCall.Args}
			}
			continue
		}
		if o.kind == outcomeSleep {
			sleeps[o.sleepKey] = struct{}{}
			continue
		}
		out = o
		break
	}
	if out.kind != outcomeComplete {
		t.Fatalf("expected complete outcome, got %v", out.kind)
	}
	if out.result.VirtualNowMs != 1700000000003 {
		t.Fatalf("virtualNowMs = %d, want 1700000000003", out.result.VirtualNowMs)
	}
	if out.result.ReplayedCalls != 2 || out.result.ReplayedSleeps != 2 {
		t.Fatalf("replayed calls=%d sleeps=%d, want 2, 2", out.result.ReplayedCalls, out.result.ReplayedSleeps)
	}
	var parsed struct {
		T0 string  `json:"t0"`
		T1 int64   `json:"t1"`
		T2 int64   `json:"t2"`
		R0 float64 `json:"r0"`
		R1 float64 `json:"r1"`
	}
	if err := json.Unmarshal(out.result.Value, &parsed); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
	if parsed.T0 != "2023-11-14T22:13:20.000Z" {
		t.Fatalf("t0 = %q", parsed.T0)
	}
	if parsed.T1 != parsed.T2 || parsed.T1 != 1700000000003 {
		t.Fatalf("t1=%d t2=%d", parsed.T1, parsed.T2)
	}
	if parsed.R0 != 0.7415648787718233 || parsed.R1 != 0.1599103928769201 {
		t.Fatalf("r0=%v r1=%v", parsed.R0, parsed.R1)
	}

	// Quota tests mirroring codemode_parity.rs
	cases := []struct {
		script   string
		mod      func(*CodeModeSpec)
		expected string
	}{
		{"while(true){}", func(s *CodeModeSpec) { s.MaxSteps = 30 }, "step quota"},
		{"while(true);", func(s *CodeModeSpec) { s.MaxSteps = 30 }, "step quota"},
		{"try{while(true){}}catch(e){return 'ignored';}", func(s *CodeModeSpec) { s.MaxSteps = 30 }, "step quota"},
		{"eval('while(true){}')", func(s *CodeModeSpec) { s.MaxSteps = 30 }, "step quota"},
		{"const f=(()=>{}).constructor('while(true){}'); f();", func(s *CodeModeSpec) { s.MaxSteps = 30 }, "step quota"},
		{"while(true){}", func(s *CodeModeSpec) { s.MaxSteps = 100000000; s.TimeoutMs = 25 }, "timeout"},
		{"let s='x'; for(let i=0;i<20;i++){s+=s;} return s.length", func(s *CodeModeSpec) { s.MaxStringBytes = 4096 }, "quota"},
		{"let s='x'; for(let i=0;i<20;i++){s=`${s}${s}`;} return s.length", func(s *CodeModeSpec) { s.MaxStringBytes = 4096 }, "quota"},
		{"return 'x'.repeat(200000)", func(s *CodeModeSpec) { s.MaxStringBytes = 256 }, "quota"},
		{"return new Array(200000).join('a')", func(s *CodeModeSpec) { s.MaxStringBytes = 256 }, "quota"},
		{"return new Uint8Array(1<<20).byteLength", func(s *CodeModeSpec) { s.MaxMemoryBytes = 65536 }, "quota"},
		{"return 'x'.repeat(100)", func(s *CodeModeSpec) { s.MaxOutputBytes = 64 }, "quota"},
		{"let a=1;let b=1;let c=1;return a+b+c", func(s *CodeModeSpec) { s.MaxVars = 2 }, "variable limit"},
		{"for(let i=0;i<32;i++)globalThis['key'+i]=i", func(s *CodeModeSpec) { s.MaxVars = 3 }, "variable limit"},
		{"let x='xy';for(let i=0;i<20;i++)x=x+x;return x.length", func(s *CodeModeSpec) { s.MaxStringBytes = 1024 }, "quota"},
		{"return 'x'.padStart(16000,'z')", func(s *CodeModeSpec) { s.MaxStringBytes = 1024 }, "quota"},
		{"const b=new ArrayBuffer(65536);return b.byteLength", func(s *CodeModeSpec) { s.MaxMemoryBytes = 32768 }, "quota"},
		{"function deep(){return deep()+1;}return deep()", func(s *CodeModeSpec) { s.MaxSteps = 100000 }, "quota"},
		{"let x=;", func(s *CodeModeSpec) {}, "syntax"},
	}

	for _, tc := range cases {
		s := &CodeModeSpec{
			Script:      tc.script,
			Seed:        42,
			StartTimeMs: 1700000000000,
		}
		tc.mod(s)
		_, err := executeVM(ctx, "tq", 1700000000000, s, nil, nil)
		if err == nil {
			t.Errorf("script %q: expected error containing %q, got nil", tc.script, tc.expected)
			continue
		}
		if !strings.Contains(strings.ToLower(err.Error()), tc.expected) {
			t.Errorf("script %q: error = %q, want substring %q", tc.script, err.Error(), tc.expected)
		}
	}
}
