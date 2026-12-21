// Package tools defines the agent Tool/TypedTool contract and provides
// workspace-confined coding tools (read, write, edit, bash, ls, find, grep)
// and SSRF-guarded web research tools (web_search, web_fetch, deep_search).
package tools

import "context"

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
	return tctx.MergeContext(ctx)
}

func pathIOError(path string, err error) *ToolError {
	return WrapToolError(ToolErrIO, path, err)
}
