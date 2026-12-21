package agent

import (
	"context"
	"encoding/json"
	"testing"
	"vibevalley.dev/vibevalley/pkg/agent/tools"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

type descTool struct {
	name string
	desc string
}

func (t descTool) Spec() ai.ToolSpec {
	return ai.ToolSpec{
		Name:        t.name,
		Description: t.desc,
		Parameters:  json.RawMessage(`{"type":"object"}`),
	}
}
func (descTool) IsMCP() bool      { return false }
func (descTool) ReplaySafe() bool { return true }
func (t descTool) Execute(context.Context, json.RawMessage, *tools.ToolContext) tools.ToolOutput {
	return tools.ToolOutputOK(t.desc)
}

type staticToolsExt struct {
	BaseExtension
	name  string
	tools []tools.Tool
}

func (e staticToolsExt) Name() string        { return e.name }
func (e staticToolsExt) Tools() []tools.Tool { return e.tools }

func TestToolPriorityDeduplicationStandInFallbackAndLazyReadError(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("OpenSQLiteMemoryStore: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	brain := NewBrain(&scriptedClient{}, "test-model", "sys")
	brain.Tools = []tools.Tool{
		descTool{name: "shared_all", desc: "brain-wins"},
		descTool{name: "dup_brain", desc: "brain-first"},
		descTool{name: "dup_brain", desc: "brain-second"},
	}

	runner := NewExtensionRunner([]Extension{
		staticToolsExt{
			name: "ext-1",
			tools: []tools.Tool{
				descTool{name: "shared_all", desc: "ext-shadowed"},
				descTool{name: "ext_vs_standin", desc: "ext-wins"},
				descTool{name: "dup_ext", desc: "ext-first"},
				descTool{name: "dup_ext", desc: "ext-second"},
			},
		},
	})

	const conv = "conv-tool-priority"
	if err := store.Write(ctx, func(tx *durable.Tx) error {
		_, wErr := WriteDoc(tx, StandInDoc, ConversationScope, conv, &StandInState{
			ToolSpecs: []ai.ToolSpec{
				{Name: "shared_all", Description: "standin-shadowed", Parameters: json.RawMessage(`{"type":"object"}`)},
				{Name: "ext_vs_standin", Description: "standin-shadowed", Parameters: json.RawMessage(`{"type":"object"}`)},
				{Name: "standin_only", Description: "standin-first", Parameters: json.RawMessage(`{"type":"object"}`)},
				{Name: "standin_only", Description: "standin-second", Parameters: json.RawMessage(`{"type":"object"}`)},
			},
		})
		return wErr
	}); err != nil {
		t.Fatalf("WriteDoc StandInDoc: %v", err)
	}

	eng := NewEngine(store, &fixedProvider{brain: brain})
	extTools := runner.Tools()

	// 1. Full listing deduplicates in exact priority order (brain -> extension -> stand-in), first duplicate wins.
	specs, err := eng.collectToolSpecs(ctx, conv, brain, runner)
	if err != nil {
		t.Fatalf("collectToolSpecs: %v", err)
	}
	wantOrder := []struct {
		name string
		desc string
	}{
		{"shared_all", "brain-wins"},
		{"dup_brain", "brain-first"},
		{"ext_vs_standin", "ext-wins"},
		{"dup_ext", "ext-first"},
		{"standin_only", "standin-first"},
	}
	if len(specs) != len(wantOrder) {
		t.Fatalf("len(specs) = %d, want %d (%+v)", len(specs), len(wantOrder), specs)
	}
	for i, w := range wantOrder {
		if specs[i].Name != w.name || specs[i].Description != w.desc {
			t.Fatalf("specs[%d] = (%q, %q), want (%q, %q)", i, specs[i].Name, specs[i].Description, w.name, w.desc)
		}
		// Every listed spec must resolve to a Tool with identical Spec().
		resolved, rErr := eng.resolveTool(ctx, conv, brain, extTools, w.name)
		if rErr != nil || resolved == nil {
			t.Fatalf("resolveTool(%q) = %v, err=%v", w.name, resolved, rErr)
		}
		if resolved.Spec().Description != w.desc {
			t.Fatalf("resolveTool(%q) desc = %q, want %q", w.name, resolved.Spec().Description, w.desc)
		}
	}

	// 2. Stand-in stub tool type & missing tool returns (nil, nil).
	standinTool, err := eng.resolveTool(ctx, conv, brain, extTools, "standin_only")
	if err != nil || standinTool == nil {
		t.Fatalf("expected standin_only tool, got %v err=%v", standinTool, err)
	}
	if _, ok := standinTool.(standInStubTool); !ok {
		t.Fatalf("expected standInStubTool for stand-in resolution, got %T", standinTool)
	}
	missing, err := eng.resolveTool(ctx, conv, brain, extTools, "nonexistent_tool")
	if err != nil || missing != nil {
		t.Fatalf("expected (nil, nil) for missing tool, got (%v, %v)", missing, err)
	}

	// 3. Corrupt StandInDoc read error: local brain/extension hits stop early without reading StandInDoc,
	//    while full listing and non-local lookup propagate the StandInDoc read error.
	const corruptConv = "conv-corrupt-standin"
	if err := store.Write(ctx, func(tx *durable.Tx) error {
		_, pErr := tx.PutDocument(ConversationScope, corruptConv, StandInDoc.Kind, json.RawMessage(`{"toolSpecs":"not-an-array"}`))
		return pErr
	}); err != nil {
		t.Fatalf("PutDocument corrupt StandInDoc: %v", err)
	}

	if hitBrain, rErr := eng.resolveTool(ctx, corruptConv, brain, extTools, "shared_all"); rErr != nil || hitBrain == nil || hitBrain.Spec().Description != "brain-wins" {
		t.Fatalf("expected brain hit to short-circuit before StandInDoc read, got tool=%v err=%v", hitBrain, rErr)
	}
	if hitExt, rErr := eng.resolveTool(ctx, corruptConv, brain, extTools, "dup_ext"); rErr != nil || hitExt == nil || hitExt.Spec().Description != "ext-first" {
		t.Fatalf("expected extension hit to short-circuit before StandInDoc read, got tool=%v err=%v", hitExt, rErr)
	}
	if _, listErr := eng.collectToolSpecs(ctx, corruptConv, brain, runner); listErr == nil {
		t.Fatalf("expected collectToolSpecs to return StandInDoc decode error")
	}
	if _, missErr := eng.resolveTool(ctx, corruptConv, brain, extTools, "standin_only"); missErr == nil {
		t.Fatalf("expected non-local resolveTool to return StandInDoc decode error")
	}
}
