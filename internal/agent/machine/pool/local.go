package pool

import (
	"context"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

// LocalRuntimeProvider provides the list/lookup of in-process OAR runtimes
// (satisfied by *oar.Registry).
type LocalRuntimeProvider interface {
	List() []oarcore.Runtime
	Get(id string) oarcore.Runtime
}

// LocalMachine wraps an in-process OAR runtime provider with zero network
// serialization.
type LocalMachine struct {
	mu       sync.RWMutex
	label    string
	provider LocalRuntimeProvider
}

// NewLocalMachine creates a LocalMachine backed by provider.
func NewLocalMachine(provider LocalRuntimeProvider) *LocalMachine {
	return &LocalMachine{
		label:    "Local",
		provider: provider,
	}
}

// NewLocalMachineFromRuntimes constructs a LocalMachine over a static slice of runtimes.
func NewLocalMachineFromRuntimes(runtimes []oarcore.Runtime) *LocalMachine {
	cp := make([]oarcore.Runtime, len(runtimes))
	copy(cp, runtimes)
	return NewLocalMachine(&staticRuntimeProvider{runtimes: cp})
}

type staticRuntimeProvider struct {
	runtimes []oarcore.Runtime
}

func (s *staticRuntimeProvider) List() []oarcore.Runtime {
	cp := make([]oarcore.Runtime, len(s.runtimes))
	copy(cp, s.runtimes)
	return cp
}

func (s *staticRuntimeProvider) Get(id string) oarcore.Runtime {
	return oarcore.FindRuntime(s.runtimes, id)
}

// WithLabel updates the local machine display label and returns the receiver.
func (m *LocalMachine) WithLabel(label string) *LocalMachine {
	m.mu.Lock()
	m.label = label
	m.mu.Unlock()
	return m
}

// Descriptor implements Machine.
func (m *LocalMachine) Descriptor() MachineDescriptor {
	m.mu.RLock()
	label := m.label
	m.mu.RUnlock()
	return MachineDescriptor{
		MachineID: LocalMachineID,
		Label:     label,
		Platform:  CurrentPlatform(),
		Status:    protocol.MachineStatusOnline,
		Ephemeral: false,
		Local:     true,
	}
}

// MachineID implements Machine.
func (m *LocalMachine) MachineID() string {
	return LocalMachineID
}

// Runtimes implements Machine.
func (m *LocalMachine) Runtimes() []oarcore.Runtime {
	if m.provider == nil {
		return nil
	}
	return m.provider.List()
}

// Runtime implements Machine.
func (m *LocalMachine) Runtime(runtimeID string) oarcore.Runtime {
	if m.provider == nil {
		return nil
	}
	if rt := m.provider.Get(runtimeID); rt != nil {
		return rt
	}
	return oarcore.FindRuntime(m.provider.List(), runtimeID)
}

// Exec implements Machine by executing req locally with bounded timeout and output.
func (m *LocalMachine) Exec(ctx context.Context, req ExecRequest) (ExecResult, error) {
	return RunLocalBash(ctx, req)
}
