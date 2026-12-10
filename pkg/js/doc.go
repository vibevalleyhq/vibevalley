// Package js provides a pure-Go (CGO_ENABLED=0) JavaScript capability sandbox
// built on github.com/dop251/goja.
//
// It replaces rquickjs across VibeValley for:
//   - Agent deterministic codemode execution (kit/agent/codemode)
//   - Dolly motion/poster scene scripts (kit/dolly)
//   - Sandboxed VvWidget evaluation (internal/rich)
//
// Key invariants:
//   - Isolated fresh goja.Runtime realm per Sandbox instance.
//   - Zero ambient I/O (no filesystem, network, process, env, require, or DOM).
//   - Preemptive wall-clock timeout and context cancellation via vm.Interrupt.
//   - Call-stack depth limit, source/output size limits, JS allocation/string
//     guards, and optional AST-level step & variable metering.
//   - Clean typed Go tool bindings without leaking map[string]any payloads.
package js
