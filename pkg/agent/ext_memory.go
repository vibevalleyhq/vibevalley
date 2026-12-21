package agent

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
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

// ToToolError converts a MemoryError into the matching tools.ToolError.
func (e *MemoryError) ToToolError() *tools.ToolError {
	if e == nil {
		return nil
	}
	if e.Kind == MemoryErrInvalidInput {
		return tools.NewToolInvalidInputError(e.Message)
	}
	return tools.NewToolExecutionError(e.Message)
}

func mapMemoryError(err error) error {
	if err == nil {
		return nil
	}
	if me, ok := errors.AsType[*MemoryError](err); ok {
		return me.ToToolError()
	}
	return tools.NewToolExecutionError(err.Error())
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
	return Prompts().Memory.RememberDescription
}

func (*Remember) Replay() tools.ReplayPolicy {
	return tools.ReplayUnsafe
}

func (r *Remember) ExecuteTyped(ctx context.Context, args RememberArgs, tctx *tools.ToolContext) (tools.TypedToolOutput[MemoryDetails], error) {
	if tctx.IsCancelled() || ctx.Err() != nil {
		return tools.TypedToolOutput[MemoryDetails]{}, tools.NewToolCancelledError()
	}
	if strings.TrimSpace(args.Note) == "" {
		return tools.TypedToolOutput[MemoryDetails]{}, tools.NewToolInvalidInputError(Prompts().Memory.EmptyNote)
	}
	if err := r.Port.Remember(ctx, args.Note); err != nil {
		return tools.TypedToolOutput[MemoryDetails]{}, mapMemoryError(err)
	}
	return tools.TypedOKWith(Prompts().Memory.Remembered, MemoryDetails{Lines: nil}), nil
}

// RewriteMemory is the typed tool rewriting the full persistent memory body.
type RewriteMemory struct {
	Port MemoryPort
}

func (*RewriteMemory) Name() string {
	return "rewrite_memory"
}

func (*RewriteMemory) Description() string {
	return Prompts().Memory.RewriteDescription
}

func (*RewriteMemory) Replay() tools.ReplayPolicy {
	return tools.ReplayUnsafe
}

func (r *RewriteMemory) ExecuteTyped(ctx context.Context, args RewriteMemoryArgs, tctx *tools.ToolContext) (tools.TypedToolOutput[MemoryDetails], error) {
	if tctx.IsCancelled() || ctx.Err() != nil {
		return tools.TypedToolOutput[MemoryDetails]{}, tools.NewToolCancelledError()
	}
	n, err := r.Port.Rewrite(ctx, args.Content)
	if err != nil {
		return tools.TypedToolOutput[MemoryDetails]{}, mapMemoryError(err)
	}
	lines := n
	text := RenderPrompt(Prompts().Memory.Rewritten, PromptVar{Key: "n", Value: strconv.Itoa(n)})
	return tools.TypedOKWith(text, MemoryDetails{Lines: &lines}), nil
}

// MemoryExtension registers remember/rewrite_memory tools and injects the memory prompt section.
type MemoryExtension struct {
	BaseExtension
	port MemoryPort
}

// NewMemoryExtension constructs a MemoryExtension backed by port.
func NewMemoryExtension(port MemoryPort) *MemoryExtension {
	return &MemoryExtension{port: port}
}

func (*MemoryExtension) Name() string {
	return "memory"
}

func (m *MemoryExtension) Tools() []tools.Tool {
	return []tools.Tool{
		tools.AdaptTypedTool(&Remember{Port: m.port}),
		tools.AdaptTypedTool(&RewriteMemory{Port: m.port}),
	}
}

func (m *MemoryExtension) Sections() []PromptSection {
	if m.port == nil {
		return nil
	}
	body := m.port.Prompt()
	if strings.TrimSpace(body) == "" {
		return nil
	}
	content := RenderPrompt(Prompts().Memory.SectionHeading, PromptVar{Key: "body", Value: body})
	return []PromptSection{NewPromptSection("memory", content)}
}
