// Package agent is VibeValley's L1 agent execution domain: profiles, memory,
// execution machine pool, and runtime session orchestration.
package agent

import (
	"vibevalley.dev/vibevalley/internal/agent/machine"
	"vibevalley.dev/vibevalley/internal/agent/memory"
	"vibevalley.dev/vibevalley/internal/agent/profile"
	"vibevalley.dev/vibevalley/internal/agent/runtime"
)

// Re-export the narrow L1 host ports at package agent level.
type (
	ProfileHost           = profile.ProfileHost
	MemoryHost            = memory.MemoryHost
	MachineHost           = machine.MachineHost
	RuntimeHost           = runtime.RuntimeHost
	WorkspaceRepoResolver = runtime.WorkspaceRepoResolver
)
