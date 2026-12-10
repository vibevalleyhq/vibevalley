// Package tools provides workspace-confined coding tools (read, write, edit,
// bash, ls, find, grep) and SSRF-guarded web research tools (web_search,
// web_fetch, deep_search) implementing kit/agent/core.TypedTool.
package tools

import (
	"context"
	"encoding/json"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/core"
)

// Re-exported core tool types via Go type aliases.
type (
	Tool                       = core.Tool
	TypedTool[A any, D any]    = core.TypedTool[A, D]
	TypedToolAdapter[A, D any] = core.TypedToolAdapter[A, D]
	ToolContext                = core.ToolContext
	ToolOutput                 = core.ToolOutput
	TypedToolOutput[D any]     = core.TypedToolOutput[D]
	ToolError                  = core.ToolError
	ToolErrorKind              = core.ToolErrorKind
	ToolUpdate                 = core.ToolUpdate
	ReplayPolicy               = core.ReplayPolicy
)

// Re-exported core replay policy and error kind constants.
const (
	ReplayUnsafe = core.ReplayUnsafe
	ReplaySafe   = core.ReplaySafe

	ToolErrCancelled        = core.ToolErrCancelled
	ToolErrInvalidInput     = core.ToolErrInvalidInput
	ToolErrNotFound         = core.ToolErrNotFound
	ToolErrPermissionDenied = core.ToolErrPermissionDenied
	ToolErrExecution        = core.ToolErrExecution
	ToolErrIO               = core.ToolErrIO
	ToolErrJSON             = core.ToolErrJSON
	ToolErrHTTP             = core.ToolErrHTTP
	ToolErrDurable          = core.ToolErrDurable
	ToolErrOAR              = core.ToolErrOAR
)

// Re-exported core helper functions.
var (
	BackgroundToolContext        = core.BackgroundToolContext
	ToolContextWithCancel        = core.ToolContextWithCancel
	ToolOutputOK                 = core.ToolOutputOK
	ToolOutputError              = core.ToolOutputError
	IsToolCancelled              = core.IsToolCancelled
	NewToolCancelledError        = core.NewToolCancelledError
	NewToolInvalidInputError     = core.NewToolInvalidInputError
	NewToolNotFoundError         = core.NewToolNotFoundError
	NewToolPermissionDeniedError = core.NewToolPermissionDeniedError
	NewToolExecutionError        = core.NewToolExecutionError
	WrapToolError                = core.WrapToolError
)

// AdaptTypedTool wraps a TypedTool[A, D] as a Tool with auto-derived JSON Schema.
func AdaptTypedTool[A any, D any](t TypedTool[A, D]) Tool {
	return core.AdaptTypedTool(t)
}

// TypedSpec builds an ai.ToolSpec for a TypedTool.
func TypedSpec[A any, D any](t TypedTool[A, D]) ai.ToolSpec {
	return core.TypedSpec(t)
}

// TypedExecute decodes JSON arguments into A and runs the TypedTool.
func TypedExecute[A any, D any](ctx context.Context, t TypedTool[A, D], args json.RawMessage, tctx *ToolContext) ToolOutput {
	return core.TypedExecute(ctx, t, args, tctx)
}

// SchemaFromType generates a JSON Schema object for Go struct type T.
func SchemaFromType[T any]() json.RawMessage {
	return core.SchemaFromType[T]()
}

// TypedOK constructs a successful TypedToolOutput without details.
func TypedOK[D any](text string) TypedToolOutput[D] {
	return core.TypedOK[D](text)
}

// TypedOKWith constructs a successful TypedToolOutput carrying details.
func TypedOKWith[D any](text string, details D) TypedToolOutput[D] {
	return core.TypedOKWith(text, details)
}

// TypedErr constructs an error TypedToolOutput.
func TypedErr[D any](text string) TypedToolOutput[D] {
	return core.TypedErr[D](text)
}

// CodingTools returns read, write, edit, bash, grep, find, and ls bound to ws.
func CodingTools(ws Workspace) []Tool {
	return []Tool{
		AdaptTypedTool(NewReadFile(ws)),
		AdaptTypedTool(NewWriteFile(ws)),
		AdaptTypedTool(NewEditFile(ws)),
		AdaptTypedTool(NewBash(ws)),
		AdaptTypedTool(NewGrep(ws)),
		AdaptTypedTool(NewFind(ws)),
		AdaptTypedTool(NewLs(ws)),
	}
}

// ReadOnlyTools returns read, grep, find, and ls bound to ws.
func ReadOnlyTools(ws Workspace) []Tool {
	return []Tool{
		AdaptTypedTool(NewReadFile(ws)),
		AdaptTypedTool(NewGrep(ws)),
		AdaptTypedTool(NewFind(ws)),
		AdaptTypedTool(NewLs(ws)),
	}
}

// WebTools returns web_search, web_fetch, and deep_search sharing TTL caches.
func WebTools(resolver SearchResolver) []Tool {
	search := NewWebSearchTool(resolver)
	fetch := NewWebFetchTool()
	deep := NewDeepSearchTool(search, fetch)
	return []Tool{
		AdaptTypedTool(search),
		AdaptTypedTool(fetch),
		AdaptTypedTool(deep),
	}
}

func isCancelled(ctx context.Context, tctx *ToolContext) bool {
	if ctx != nil && ctx.Err() != nil {
		return true
	}
	return tctx != nil && tctx.IsCancelled()
}

func mergedContext(ctx context.Context, tctx *ToolContext) (context.Context, context.CancelFunc) {
	base := ctx
	if base == nil {
		base = context.Background()
	}
	if tctx == nil || tctx.Cancel.Context() == nil || tctx.Cancel.Context().Done() == nil {
		return context.WithCancel(base)
	}
	out, cancel := context.WithCancel(base)
	if tctx.IsCancelled() {
		cancel()
		return out, cancel
	}
	stop := context.AfterFunc(tctx.Cancel.Context(), cancel)
	return out, func() {
		stop()
		cancel()
	}
}

func pathIOError(path string, err error) *ToolError {
	return WrapToolError(ToolErrIO, path, err)
}
