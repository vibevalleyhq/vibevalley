package agent_test

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/agent"
	"vibevalley.dev/vibevalley/internal/protocol"
	pkgagent "vibevalley.dev/vibevalley/pkg/agent"
	"vibevalley.dev/vibevalley/pkg/agent/ai"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

type fakeDSHBridgeRuntime struct {
	oarcore.Runtime
	mu       sync.Mutex
	openOpts []oarcore.SessionOptions
	prompts  []string
	allowOne int32
}

func (f *fakeDSHBridgeRuntime) ID() string          { return "dsh" }
func (f *fakeDSHBridgeRuntime) DisplayName() string { return "DeepSeek Harness" }
func (f *fakeDSHBridgeRuntime) Capabilities() oarcore.Capabilities {
	spec, _ := oarcore.LookupRuntimeSpec("dsh")
	return spec.Capabilities
}
func (f *fakeDSHBridgeRuntime) RefusedOptions() []oarcore.RefusableOption {
	return oarcore.RuntimeRefusedOptions("dsh")
}
func (f *fakeDSHBridgeRuntime) ProbesStartAgent() bool { return true }
func (f *fakeDSHBridgeRuntime) Installation(context.Context) oarcore.Installation {
	return oarcore.Installation{Kind: oarcore.InstallAvailable, Path: "/usr/local/bin/dsh"}
}
func (f *fakeDSHBridgeRuntime) AccountUsage(context.Context) (oarcore.AccountUsage, error) {
	return oarcore.AccountUsage{Kind: oarcore.AccountUsageUnsupported}, nil
}
func (f *fakeDSHBridgeRuntime) ListModels(context.Context) ([]oarcore.ModelInfo, error) {
	return []oarcore.ModelInfo{oarcore.NewModelInfo(`["deepseek-official","deepseek-chat"]`, "deepseek-chat")}, nil
}
func (f *fakeDSHBridgeRuntime) Open(_ context.Context, opts oarcore.SessionOptions) (oarcore.Session, error) {
	if err := opts.ValidateFor("dsh"); err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.openOpts = append(f.openOpts, opts)
	f.mu.Unlock()
	return &fakeDSHBridgeSession{
		rt:     f,
		events: make(chan oarcore.Event, 16),
	}, nil
}

type fakeDSHBridgeSession struct {
	oarcore.Session
	rt        *fakeDSHBridgeRuntime
	events    chan oarcore.Event
	closeOnce sync.Once
}

func (s *fakeDSHBridgeSession) ID() string                    { return "dsh-upstream-1" }
func (s *fakeDSHBridgeSession) RuntimeID() string             { return "dsh" }
func (s *fakeDSHBridgeSession) Status() oarcore.SessionStatus { return oarcore.StatusIdle }
func (s *fakeDSHBridgeSession) Events() <-chan oarcore.Event  { return s.events }
func (s *fakeDSHBridgeSession) ResumeID() *string {
	id := "dsh-upstream-1"
	return &id
}
func (s *fakeDSHBridgeSession) SessionTitle() *string       { return nil }
func (s *fakeDSHBridgeSession) Abort(context.Context) error { return nil }
func (s *fakeDSHBridgeSession) Dispose(context.Context)     { s.closeOnce.Do(func() { close(s.events) }) }
func (s *fakeDSHBridgeSession) Prompt(_ context.Context, prompt []oarcore.ContentBlock) error {
	var text string
	for _, b := range prompt {
		if b.Kind == oarcore.ContentText {
			text += b.Text
		}
	}
	s.rt.mu.Lock()
	s.rt.prompts = append(s.rt.prompts, text)
	s.rt.mu.Unlock()
	s.events <- oarcore.Event{
		Kind: oarcore.EventKind{
			Type:      oarcore.EventPermissionRequested,
			RequestID: "perm-1",
			Tool:      "bash",
			Summary:   "ls",
		},
	}
	return nil
}
func (s *fakeDSHBridgeSession) RespondPermission(_ context.Context, _ string, dec oarcore.PermissionDecision) error {
	if dec.Kind == oarcore.DecisionAllowAlways {
		return oarcore.UnsupportedError("AllowAlways", "dsh only supports allow_once")
	}
	if dec.Kind == oarcore.DecisionAllowOnce {
		atomic.AddInt32(&s.rt.allowOne, 1)
		s.events <- oarcore.Event{Kind: oarcore.EventKind{Type: oarcore.EventTextDelta, Text: "approved"}}
		s.events <- oarcore.Event{Kind: oarcore.EventKind{Type: oarcore.EventTurnFinished, Reason: oarcore.StopCompleted}}
	}
	return nil
}

func TestBridgeDeepSeekHarnessEnvSystemPromptAndPermissionFallback(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "")
	ctx := context.Background()
	br, err := agent.OpenBridge(ctx, agent.Options{
		Home: t.TempDir(),
		ChatRouting: &pkgagent.ChatRouting{
			Resolve: func(model string) ai.RoutedPlan {
				return ai.RoutedPlan{
					Targets: []ai.ResolvedTarget{{
						Endpoint: ai.OpenAiCompatEndpoint("https://api.deepseek.com", ai.DialectDeepSeek, "sk-from-settings"),
						Model:    model,
					}},
				}
			},
			HasReadyKey: func() bool { return true },
		},
	})
	if err != nil {
		t.Fatalf("OpenBridge: %v", err)
	}
	defer br.Close(ctx)

	fakeDSH := &fakeDSHBridgeRuntime{}
	br.RegisterRuntime(fakeDSH)

	sysPrompt := "Channel resident researcher instructions"
	var gotReply string
	errCh := make(chan error, 1)
	go func() {
		errCh <- br.SendTurn(ctx, agent.LiveTurnRequest{
			Open: agent.LiveSessionOpen{
				SessionID:          "sess_dsh_1",
				RuntimeID:          "deepseek-harness",
				Cwd:                t.TempDir(),
				PermissionMode:     protocol.SessionPermissionModeAsk,
				AppendSystemPrompt: &sysPrompt,
			},
			RunID:  "run_1",
			Prompt: "check issue #42",
		}, agent.LiveTurnSink{
			OnTextDelta: func(delta string) { gotReply += delta },
			OnPermissionRequest: func(req protocol.SessionPermissionRequest) {
				go func() {
					_ = br.RespondPermission(ctx, "sess_dsh_1", req.RequestId, protocol.SessionPermissionDecisionAllowAlways, nil)
				}()
			},
		})
	}()

	select {
	case turnErr := <-errCh:
		if turnErr != nil {
			t.Fatalf("SendTurn failed: %v", turnErr)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("SendTurn timed out")
	}

	if gotReply != "approved" || atomic.LoadInt32(&fakeDSH.allowOne) != 1 {
		t.Fatalf("expected AllowAlways->AllowOnce fallback reply 'approved', got %q (allowOne=%d)", gotReply, atomic.LoadInt32(&fakeDSH.allowOne))
	}
	fakeDSH.mu.Lock()
	defer fakeDSH.mu.Unlock()
	if len(fakeDSH.openOpts) != 1 {
		t.Fatalf("expected 1 Open call, got %d", len(fakeDSH.openOpts))
	}
	foundKey := false
	for _, ev := range fakeDSH.openOpts[0].Env {
		if ev.Key == "DEEPSEEK_API_KEY" && ev.Value == "sk-from-settings" {
			foundKey = true
		}
	}
	if !foundKey {
		t.Fatalf("expected DEEPSEEK_API_KEY injected from ChatRouting, got env=%+v", fakeDSH.openOpts[0].Env)
	}
	if len(fakeDSH.prompts) != 1 || !strings.Contains(fakeDSH.prompts[0], sysPrompt) || !strings.HasSuffix(fakeDSH.prompts[0], "check issue #42") {
		t.Fatalf("expected AppendSystemPrompt inlined once into opening prompt, got %+v", fakeDSH.prompts)
	}
}
