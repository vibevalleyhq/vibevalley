package extensions

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/kit/agent/core"
	"vibevalley.dev/vibevalley/kit/agent/prompts"
)

// MemoryErrorKind distinguishes invalid input from storage failures in MemoryPort.
type MemoryErrorKind uint8

const (
	MemoryErrInvalidInput MemoryErrorKind = iota + 1
	MemoryErrStorage
)

// MemoryError is the structured error returned by MemoryPort operations.
type MemoryError struct {
	Kind    MemoryErrorKind
	Message string
}

// NewMemoryInvalidInputError constructs an invalid-input MemoryError.
func NewMemoryInvalidInputError(msg string) *MemoryError {
	return &MemoryError{Kind: MemoryErrInvalidInput, Message: msg}
}

// NewMemoryStorageError constructs a storage-failure MemoryError.
func NewMemoryStorageError(msg string) *MemoryError {
	return &MemoryError{Kind: MemoryErrStorage, Message: msg}
}

func (e *MemoryError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// ToToolError converts a MemoryError into the matching core.ToolError.
func (e *MemoryError) ToToolError() *core.ToolError {
	if e == nil {
		return nil
	}
	if e.Kind == MemoryErrInvalidInput {
		return core.NewToolInvalidInputError(e.Message)
	}
	return core.NewToolExecutionError(e.Message)
}

func mapMemoryError(err error) error {
	if err == nil {
		return nil
	}
	if me, ok := errors.AsType[*MemoryError](err); ok {
		return me.ToToolError()
	}
	return core.NewToolExecutionError(err.Error())
}

// MemoryPort stores and retrieves an agent's persistent notes.
// Prompt never fails (an unreadable memory yields empty string);
// Remember and Rewrite report MemoryError or other errors.
type MemoryPort interface {
	Prompt() string
	Remember(ctx context.Context, note string) error
	// Rewrite replaces memory content and returns the resulting line count.
	Rewrite(ctx context.Context, content string) (int, error)
}

// RememberArgs decodes arguments for the `remember` tool.
type RememberArgs struct {
	Note string `json:"note"`
}

// RewriteMemoryArgs decodes arguments for the `rewrite_memory` tool.
type RewriteMemoryArgs struct {
	Content string `json:"content"`
}

// MemoryDetails carries structured metadata returned by memory tools.
type MemoryDetails struct {
	Lines *int `json:"lines"`
}

// Remember is the typed tool appending a single persistent memory note.
type Remember struct {
	Port MemoryPort
}

func (*Remember) Name() string {
	return "remember"
}

func (*Remember) Description() string {
	return prompts.Get().Memory.RememberDescription
}

func (*Remember) Replay() core.ReplayPolicy {
	return core.ReplayUnsafe
}

func (r *Remember) ExecuteTyped(ctx context.Context, args RememberArgs, tctx *core.ToolContext) (core.TypedToolOutput[MemoryDetails], error) {
	if tctx.IsCancelled() || ctx.Err() != nil {
		return core.TypedToolOutput[MemoryDetails]{}, core.NewToolCancelledError()
	}
	if strings.TrimSpace(args.Note) == "" {
		return core.TypedToolOutput[MemoryDetails]{}, core.NewToolInvalidInputError(prompts.Get().Memory.EmptyNote)
	}
	if err := r.Port.Remember(ctx, args.Note); err != nil {
		return core.TypedToolOutput[MemoryDetails]{}, mapMemoryError(err)
	}
	return core.TypedOKWith(prompts.Get().Memory.Remembered, MemoryDetails{Lines: nil}), nil
}

// RewriteMemory is the typed tool rewriting the full persistent memory body.
type RewriteMemory struct {
	Port MemoryPort
}

func (*RewriteMemory) Name() string {
	return "rewrite_memory"
}

func (*RewriteMemory) Description() string {
	return prompts.Get().Memory.RewriteDescription
}

func (*RewriteMemory) Replay() core.ReplayPolicy {
	return core.ReplayUnsafe
}

func (r *RewriteMemory) ExecuteTyped(ctx context.Context, args RewriteMemoryArgs, tctx *core.ToolContext) (core.TypedToolOutput[MemoryDetails], error) {
	if tctx.IsCancelled() || ctx.Err() != nil {
		return core.TypedToolOutput[MemoryDetails]{}, core.NewToolCancelledError()
	}
	n, err := r.Port.Rewrite(ctx, args.Content)
	if err != nil {
		return core.TypedToolOutput[MemoryDetails]{}, mapMemoryError(err)
	}
	lines := n
	text := prompts.Render(prompts.Get().Memory.Rewritten, prompts.Var{Key: "n", Value: strconv.Itoa(n)})
	return core.TypedOKWith(text, MemoryDetails{Lines: &lines}), nil
}

// MemoryExtension registers remember/rewrite_memory tools and injects the memory prompt section.
type MemoryExtension struct {
	core.BaseExtension
	port MemoryPort
}

// NewMemoryExtension constructs a MemoryExtension backed by port.
func NewMemoryExtension(port MemoryPort) *MemoryExtension {
	return &MemoryExtension{port: port}
}

func (*MemoryExtension) Name() string {
	return "memory"
}

func (m *MemoryExtension) Tools() []core.Tool {
	return []core.Tool{
		core.AdaptTypedTool(&Remember{Port: m.port}),
		core.AdaptTypedTool(&RewriteMemory{Port: m.port}),
	}
}

func (m *MemoryExtension) Sections() []core.PromptSection {
	if m.port == nil {
		return nil
	}
	body := m.port.Prompt()
	if strings.TrimSpace(body) == "" {
		return nil
	}
	content := prompts.Render(prompts.Get().Memory.SectionHeading, prompts.Var{Key: "body", Value: body})
	return []core.PromptSection{core.NewPromptSection("memory", content)}
}
