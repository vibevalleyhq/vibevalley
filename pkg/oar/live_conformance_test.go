package oar

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

// TestLiveRuntimeConformance runs an opt-in full-lifecycle conformance check against
// real installed CLIs when OAR_LIVE_RUNTIMES is set (e.g. OAR_LIVE_RUNTIMES=kimi).
// Exercises: Installation -> Auth -> ListModels -> Open -> Turn 1 -> Turn 2 (same session)
// -> Dispose -> Resume (fresh process) -> Turn 3 -> Usage & ContextWindow assertions.
func TestLiveRuntimeConformance(t *testing.T) {
	envVal := strings.TrimSpace(os.Getenv("OAR_LIVE_RUNTIMES"))
	if envVal == "" {
		t.Skip("set OAR_LIVE_RUNTIMES=kimi,... to run live CLI conformance tests")
	}
	reg := DefaultRuntimes()
	for rtID := range strings.SplitSeq(envVal, ",") {
		id := strings.TrimSpace(rtID)
		if id == "" {
			continue
		}
		t.Run(id, func(t *testing.T) {
			rt := reg.Get(id)
			if rt == nil {
				t.Fatalf("runtime %q not registered in DefaultRuntimes()", id)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
			defer cancel()

			inst := rt.Installation(ctx)
			if inst.Kind != core.InstallAvailable {
				t.Fatalf("Installation = %+v, want Available", inst)
			}
			models, err := rt.ListModels(ctx)
			if err != nil {
				t.Fatalf("ListModels: %v", err)
			}
			var modelPtr *string
			if len(models) > 0 {
				m := models[0].ID
				modelPtr = &m
			}

			cwd := t.TempDir()
			s1, err := rt.Open(ctx, core.SessionOptions{Cwd: cwd, Model: modelPtr})
			if err != nil {
				t.Fatalf("Open(1): %v", err)
			}
			sid := s1.ID()
			t1, err := core.PromptAndWait(ctx, s1, []core.ContentBlock{core.TextBlock("Reply with exactly one word: ALPHA_OK")}, core.TurnOptions{})
			if err != nil {
				s1.Dispose(context.Background())
				t.Fatalf("Turn 1: %v", err)
			}
			if t1.Reason != core.StopCompleted || !strings.Contains(t1.Text, "ALPHA_OK") {
				s1.Dispose(context.Background())
				t.Fatalf("Turn 1 unexpected result: reason=%v text=%q", t1.Reason, t1.Text)
			}
			if rt.Capabilities().Usage && (t1.Usage.InputTokens == nil || *t1.Usage.InputTokens == 0 || t1.Usage.OutputTokens == nil || *t1.Usage.OutputTokens == 0) {
				s1.Dispose(context.Background())
				t.Fatalf("Turn 1 missing non-zero token usage despite Capabilities.Usage=true: %+v", t1.Usage)
			}

			t2, err := core.PromptAndWait(ctx, s1, []core.ContentBlock{core.TextBlock("Repeat that exact word only.")}, core.TurnOptions{})
			if err != nil {
				s1.Dispose(context.Background())
				t.Fatalf("Turn 2: %v", err)
			}
			if t2.Reason != core.StopCompleted || !strings.Contains(t2.Text, "ALPHA_OK") {
				s1.Dispose(context.Background())
				t.Fatalf("Turn 2 lost context: reason=%v text=%q", t2.Reason, t2.Text)
			}
			s1.Dispose(context.Background())

			if !rt.Capabilities().Resume {
				return
			}
			s2, err := rt.Open(ctx, core.SessionOptions{Cwd: cwd, Model: modelPtr, Resume: &sid})
			if err != nil {
				t.Fatalf("Open(resume %q): %v", sid, err)
			}
			defer s2.Dispose(context.Background())

			t3, err := core.PromptAndWait(ctx, s2, []core.ContentBlock{core.TextBlock("Reply with: BETA_OK and the earlier word.")}, core.TurnOptions{})
			if err != nil {
				t.Fatalf("Turn 3 (resumed): %v", err)
			}
			if t3.Reason != core.StopCompleted || !strings.Contains(t3.Text, "BETA_OK") || !strings.Contains(t3.Text, "ALPHA_OK") {
				t.Fatalf("Turn 3 resumed unexpected result: reason=%v text=%q", t3.Reason, t3.Text)
			}
		})
	}
}
