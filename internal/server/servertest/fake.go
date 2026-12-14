// Package servertest provides deterministic offline fakes for server integration tests and FakeMode.
package servertest

import (
	"context"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// FakeVoicePort is an offline in-memory LiveVoicePort for VIBEVALLEY_FAKE_SERVER=1 and tests.
type FakeVoicePort struct {
	mu      sync.Mutex
	state   protocol.CallState
	muted   bool
	ctxText string
	said    []string
	Started []string
	Stopped []string
}

// NewFakeVoicePort creates a scripted offline voice port.
func NewFakeVoicePort() *FakeVoicePort {
	return &FakeVoicePort{state: protocol.CallStateIdle}
}

func (f *FakeVoicePort) StartCall(_ context.Context, agentID string) error {
	f.mu.Lock()
	f.state = protocol.CallStateLive
	f.Started = append(f.Started, agentID)
	f.mu.Unlock()
	return nil
}

func (f *FakeVoicePort) StopCall(_ context.Context, reason string) error {
	f.mu.Lock()
	f.state = protocol.CallStateIdle
	f.Stopped = append(f.Stopped, reason)
	f.mu.Unlock()
	return nil
}

func (f *FakeVoicePort) State() protocol.CallState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

func (f *FakeVoicePort) SetCallContext(sceneCtx string) {
	f.mu.Lock()
	f.ctxText = sceneCtx
	f.mu.Unlock()
}

func (f *FakeVoicePort) MuteCall(muted bool) error {
	f.mu.Lock()
	f.muted = muted
	f.mu.Unlock()
	return nil
}

func (f *FakeVoicePort) SayCall(text string) error {
	f.mu.Lock()
	f.said = append(f.said, text)
	f.mu.Unlock()
	return nil
}

func (f *FakeVoicePort) ActiveTask() string { return "" }

// FakeRuntime provides scripted deterministic responses for offline testing (VIBEVALLEY_FAKE_SERVER=1).
type FakeRuntime struct {
	mu       sync.Mutex
	replies  []string
	idx      int
	Prompts  []string
	OnPrompt func(prompt string) string
}

// NewFakeRuntime creates a FakeRuntime with canned replies.
func NewFakeRuntime(replies ...string) *FakeRuntime {
	if len(replies) == 0 {
		replies = []string{"[fake-runtime] Task acknowledged and completed cleanly."}
	}
	return &FakeRuntime{replies: replies}
}

// NextReply returns the next deterministic response (cycling if exhausted).
func (f *FakeRuntime) NextReply() string {
	return f.NextReplyForPrompt("")
}

// NextReplyForPrompt records prompt, runs OnPrompt if set, or returns the next canned reply.
func (f *FakeRuntime) NextReplyForPrompt(prompt string) string {
	f.mu.Lock()
	if prompt != "" {
		f.Prompts = append(f.Prompts, prompt)
	}
	fn := f.OnPrompt
	f.mu.Unlock()
	if fn != nil {
		if custom := fn(prompt); custom != "" {
			return custom
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.replies[f.idx%len(f.replies)]
	f.idx++
	return out
}
