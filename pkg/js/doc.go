// Package js provides a pure-Go (CGO_ENABLED=0) JavaScript capability sandbox
// built on github.com/MoeForge/moejs.
//
// It powers isolated JS/TS execution across VibeValley for:
//   - Agent deterministic codemode execution (pkg/agent/codemode)
//   - Direct TSX/TS motion video runtime (pkg/motion) and Dolly scripts (pkg/dolly)
//   - Sandboxed VvWidget evaluation (gui/components/rich)
//
// Key invariants:
//   - Isolated fresh moejs.Runtime realm per Sandbox instance.
//   - Zero ambient I/O (no filesystem, network, process, env, require, or DOM).
//   - Preemptive wall-clock timeout and context cancellation via RunContext/Interrupt.
//   - Engine-level memory limit, call-stack guard, source/output size limits,
//     JS string/buffer guards, and optional AST-level step & variable metering.
//   - Clean typed Go tool bindings without leaking map[string]any payloads.
package js
