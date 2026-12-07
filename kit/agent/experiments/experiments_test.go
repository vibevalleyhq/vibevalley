package experiments_test

import (
	"context"
	"slices"
	"testing"

	"vibevalley.dev/vibevalley/kit/agent/durable"
	"vibevalley.dev/vibevalley/kit/agent/experiments"
	"vibevalley.dev/vibevalley/kit/agent/extensions"
	"vibevalley.dev/vibevalley/kit/agent/harness"
	"vibevalley.dev/vibevalley/kit/oar"
)

func TestDefaultExperimentFlagsMountNothing(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open sqlite memory store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	h := harness.WorkersOnlyHarness(store)
	defer h.Close(ctx)

	experiments.MountExperiments(h, experiments.ExperimentFlags{}, &experiments.OarMountConfig{
		Registry: oar.NewRegistry(),
		Policy:   extensions.DefaultOarPolicy(),
	})
	if got := h.ExtensionNames(); len(got) != 0 {
		t.Fatalf("extension names = %v, want empty", got)
	}
}

func TestEnabledExperimentFlagsMountExpectedExtensions(t *testing.T) {
	ctx := context.Background()
	store, err := durable.OpenSQLiteMemoryStore(ctx)
	if err != nil {
		t.Fatalf("open sqlite memory store: %v", err)
	}
	defer func() { _ = store.Close(ctx) }()

	h := harness.WorkersOnlyHarness(store)
	defer h.Close(ctx)

	experiments.MountExperiments(h, experiments.ExperimentFlags{
		CodeMode:    true,
		OarDelegate: true,
	}, &experiments.OarMountConfig{
		Registry: oar.NewRegistry(),
		Policy:   extensions.DefaultOarPolicy(),
	})
	want := []string{"codemode", "oar"}
	if got := h.ExtensionNames(); !slices.Equal(got, want) {
		t.Fatalf("extension names = %v, want %v", got, want)
	}
}
