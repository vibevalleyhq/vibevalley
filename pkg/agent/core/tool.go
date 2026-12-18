package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
)

// ToolErrorKind classifies structured errors returned by TypedTool implementations.
type ToolErrorKind uint8

const (
	ToolErrCancelled ToolErrorKind = iota + 1
	ToolErrInvalidInput
	ToolErrNotFound
	ToolErrPermissionDenied
	ToolErrExecution
	ToolErrIO
	ToolErrJSON
	ToolErrHTTP
	ToolErrDurable
	ToolErrOAR
)

// ToolError is a structured error returned by tool execution.
type ToolError struct {
	Kind    ToolErrorKind
	Message string
	Cause   error
}

func (e *ToolError) Error() string {
	if e == nil {
		return ""
	}
	if e.Kind == ToolErrCancelled && e.Message == "" {
		return "aborted by the user"
	}
	if e.Message != "" && e.Cause != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Cause)
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return "tool error"
}

func (e *ToolError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// IsCancelled reports whether err is a cancellation ToolError or context.Canceled.
func (e *ToolError) IsCancelled() bool {
	if e == nil {
		return false
	}
	return e.Kind == ToolErrCancelled || errors.Is(e.Cause, context.Canceled)
}

// IsToolCancelled reports whether err represents tool cancellation.
func IsToolCancelled(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return true
	}
	te, ok := errors.AsType[*ToolError](err)
	return ok && te.IsCancelled()
}

func NewToolCancelledError() *ToolError {
	return &ToolError{Kind: ToolErrCancelled, Message: "aborted by the user"}
}

func NewToolInvalidInputError(msg string) *ToolError {
	return &ToolError{Kind: ToolErrInvalidInput, Message: msg}
}

func NewToolNotFoundError(msg string) *ToolError {
	return &ToolError{Kind: ToolErrNotFound, Message: msg}
}

func NewToolPermissionDeniedError(msg string) *ToolError {
	return &ToolError{Kind: ToolErrPermissionDenied, Message: msg}
}

func NewToolExecutionError(msg string) *ToolError {
	return &ToolError{Kind: ToolErrExecution, Message: msg}
}

func WrapToolError(kind ToolErrorKind, msg string, cause error) *ToolError {
	return &ToolError{Kind: kind, Message: msg, Cause: cause}
}

// ReplayPolicy indicates whether a tool can safely be re-executed after a crash mid-run.
type ReplayPolicy uint8

const (
	ReplayUnsafe ReplayPolicy = iota
	ReplaySafe
)

// ToolUpdate carries incremental streaming output from a running tool.
type ToolUpdate struct {
	Text string
}

// ToolContext passes cancellation, progress callbacks, and durable context into tool execution.
type ToolContext struct {
	Cancel         ai.CancelToken
	OnUpdate       func(ToolUpdate)
	ConversationID string
	TaskID         string
	Store          *durable.Store
	Scheduler      *durable.Scheduler
}

// BackgroundToolContext returns a default non-cancellable ToolContext.
func BackgroundToolContext() *ToolContext {
	return &ToolContext{
		Cancel: ai.NeverCancel(),
	}
}

// ToolContextWithCancel creates a ToolContext observing cancel.
func ToolContextWithCancel(cancel ai.CancelToken) *ToolContext {
	return &ToolContext{
		Cancel: cancel,
	}
}

// Context returns the cancellation context for this tool call.
func (c *ToolContext) Context() context.Context {
	if c == nil {
		return context.Background()
	}
	return c.Cancel.Context()
}

// IsCancelled reports whether the tool context has been cancelled.
func (c *ToolContext) IsCancelled() bool {
	return c != nil && c.Cancel.IsCancelled()
}

// EmitUpdate delivers a streaming progress update if a callback is registered.
func (c *ToolContext) EmitUpdate(text string) {
	if c != nil && c.OnUpdate != nil {
		c.OnUpdate(ToolUpdate{Text: text})
	}
}

// MergeContext returns a child context cancelled when either ctx or c is cancelled.
func (c *ToolContext) MergeContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if c == nil || c.Cancel.Context() == nil || c.Cancel.Context().Done() == nil {
		return context.WithCancel(ctx)
	}
	out, cancel := context.WithCancel(ctx)
	if c.IsCancelled() {
		cancel()
		return out, cancel
	}
	stop := context.AfterFunc(c.Cancel.Context(), cancel)
	return out, func() {
		stop()
		cancel()
	}
}

// MergeEnv overlays overrides onto base KEY=VALUE environment entries in sorted key order.
func MergeEnv(base []string, overrides map[string]string) []string {
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		if k, _, ok := strings.Cut(kv, "="); ok {
			if _, replaced := overrides[k]; replaced {
				continue
			}
		}
		out = append(out, kv)
	}
	for _, k := range slices.Sorted(maps.Keys(overrides)) {
		out = append(out, k+"="+overrides[k])
	}
	return out
}

// ToolOutput is the untyped text result returned to the model.
type ToolOutput struct {
	Text    string
	IsError bool
}

// ToolOutputOK constructs a non-error ToolOutput.
func ToolOutputOK(text string) ToolOutput {
	return ToolOutput{Text: text, IsError: false}
}

// ToolOutputError constructs an error ToolOutput.
func ToolOutputError(text string) ToolOutput {
	return ToolOutput{Text: text, IsError: true}
}

// TypedToolOutput pairs model-facing text with structured details of type D.
type TypedToolOutput[D any] struct {
	Text    string
	Details *D
	IsError bool
}

// TypedOK constructs a successful TypedToolOutput without details.
func TypedOK[D any](text string) TypedToolOutput[D] {
	return TypedToolOutput[D]{Text: text, IsError: false}
}

// TypedOKWith constructs a successful TypedToolOutput carrying details.
func TypedOKWith[D any](text string, details D) TypedToolOutput[D] {
	return TypedToolOutput[D]{Text: text, Details: &details, IsError: false}
}

// TypedErr constructs an error TypedToolOutput.
func TypedErr[D any](text string) TypedToolOutput[D] {
	return TypedToolOutput[D]{Text: text, IsError: true}
}

// Tool is the type-erased tool interface dispatched by the durable Engine.
type Tool interface {
	Spec() ai.ToolSpec
	IsMCP() bool
	ReplaySafe() bool
	Execute(ctx context.Context, args json.RawMessage, tctx *ToolContext) ToolOutput
}

// TypedTool is a strongly-typed tool whose Args are decoded once at the tool boundary.
type TypedTool[A any, D any] interface {
	Name() string
	Description() string
	Replay() ReplayPolicy
	ExecuteTyped(ctx context.Context, args A, tctx *ToolContext) (TypedToolOutput[D], error)
}

// TypedToolAdapter bridges a TypedTool[A, D] to the Tool interface.
type TypedToolAdapter[A any, D any] struct {
	Inner  TypedTool[A, D]
	Schema json.RawMessage
}

// AdaptTypedTool wraps a TypedTool[A, D] as a Tool with auto-derived JSON Schema.
func AdaptTypedTool[A any, D any](t TypedTool[A, D]) Tool {
	return &TypedToolAdapter[A, D]{
		Inner:  t,
		Schema: SchemaFromType[A](),
	}
}

// TypedSpec builds an ai.ToolSpec for a TypedTool.
func TypedSpec[A any, D any](t TypedTool[A, D]) ai.ToolSpec {
	return ai.ToolSpec{
		Name:        t.Name(),
		Description: t.Description(),
		Parameters:  SchemaFromType[A](),
	}
}

// TypedExecute decodes JSON arguments into A and runs the TypedTool.
func TypedExecute[A any, D any](ctx context.Context, t TypedTool[A, D], args json.RawMessage, tctx *ToolContext) ToolOutput {
	if tctx == nil {
		tctx = ToolContextWithCancel(ai.CancelTokenFromContext(ctx))
	}
	if tctx.IsCancelled() || (ctx != nil && ctx.Err() != nil) {
		return ToolOutputError("aborted by the user")
	}
	var parsed A
	raw := args
	if len(strings.TrimSpace(string(raw))) == 0 {
		raw = json.RawMessage("{}")
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ToolOutputError(fmt.Sprintf("invalid arguments for `%s`: %v", t.Name(), err))
	}
	out, err := t.ExecuteTyped(ctx, parsed, tctx)
	if err != nil {
		return ToolOutputError(err.Error())
	}
	return ToolOutput{
		Text:    out.Text,
		IsError: out.IsError,
	}
}

func (a *TypedToolAdapter[A, D]) Spec() ai.ToolSpec {
	params := a.Schema
	if len(params) == 0 {
		params = SchemaFromType[A]()
	}
	return ai.ToolSpec{
		Name:        a.Inner.Name(),
		Description: a.Inner.Description(),
		Parameters:  params,
	}
}

func (a *TypedToolAdapter[A, D]) IsMCP() bool {
	return false
}

func (a *TypedToolAdapter[A, D]) ReplaySafe() bool {
	return a.Inner.Replay() == ReplaySafe
}

func (a *TypedToolAdapter[A, D]) Execute(ctx context.Context, args json.RawMessage, tctx *ToolContext) ToolOutput {
	return TypedExecute(ctx, a.Inner, args, tctx)
}

type jsonSchemaNode struct {
	Type        string                    `json:"type,omitempty"`
	Description string                    `json:"description,omitempty"`
	Properties  map[string]jsonSchemaNode `json:"properties,omitempty"`
	Required    []string                  `json:"required,omitempty"`
	Items       *jsonSchemaNode           `json:"items,omitempty"`
	Enum        []string                  `json:"enum,omitempty"`
}

// SchemaFromType generates a JSON Schema object for Go struct type T using `json`, `desc`, and `enum` tags.
func SchemaFromType[T any]() json.RawMessage {
	var zero T
	node := schemaForReflectType(reflect.TypeOf(zero))
	b, err := json.Marshal(node)
	if err != nil {
		return json.RawMessage(`{"type":"object"}`)
	}
	return b
}

func schemaForReflectType(t reflect.Type) jsonSchemaNode {
	if t == nil {
		return jsonSchemaNode{Type: "object"}
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return jsonSchemaNode{Type: "string"}
	case reflect.Bool:
		return jsonSchemaNode{Type: "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return jsonSchemaNode{Type: "integer"}
	case reflect.Float32, reflect.Float64:
		return jsonSchemaNode{Type: "number"}
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return jsonSchemaNode{Type: "string"}
		}
		item := schemaForReflectType(t.Elem())
		return jsonSchemaNode{Type: "array", Items: &item}
	case reflect.Struct:
		props := make(map[string]jsonSchemaNode)
		var required []string
		for f := range t.Fields() {
			if !f.IsExported() {
				continue
			}
			tag := f.Tag.Get("json")
			if tag == "-" {
				continue
			}
			name := f.Name
			omitEmpty := false
			if tag != "" {
				parts := strings.Split(tag, ",")
				if parts[0] != "" {
					name = parts[0]
				}
				for _, opt := range parts[1:] {
					if opt == "omitempty" {
						omitEmpty = true
					}
				}
			}
			child := schemaForReflectType(f.Type)
			if desc := f.Tag.Get("desc"); desc != "" {
				child.Description = desc
			}
			if enumTag := f.Tag.Get("enum"); enumTag != "" {
				child.Enum = strings.Split(enumTag, ",")
			}
			props[name] = child
			if !omitEmpty && f.Type.Kind() != reflect.Pointer {
				required = append(required, name)
			}
		}
		return jsonSchemaNode{
			Type:       "object",
			Properties: props,
			Required:   required,
		}
	default:
		return jsonSchemaNode{Type: "object"}
	}
}

func (e *Engine) visitOrderedTools(
	ctx context.Context,
	conv string,
	brain *Brain,
	extTools []Tool,
	visit func(spec ai.ToolSpec, tool Tool) (stop bool),
) error {
	if brain != nil {
		for _, t := range brain.Tools {
			if visit(t.Spec(), t) {
				return nil
			}
		}
	}
	for _, t := range extTools {
		if visit(t.Spec(), t) {
			return nil
		}
	}
	var standin StandInState
	if err := e.store.Read(ctx, func(r *durable.Read) error {
		var err error
		standin, err = ReadDoc(r, StandInDoc, ConversationScope, conv)
		return err
	}); err != nil {
		return err
	}
	for _, spec := range standin.ToolSpecs {
		if visit(spec, standInStubTool{spec: spec}) {
			return nil
		}
	}
	return nil
}

func (e *Engine) collectToolSpecs(ctx context.Context, conv string, brain *Brain, runner *ExtensionRunner) ([]ai.ToolSpec, error) {
	var specs []ai.ToolSpec
	seen := make(map[string]struct{})
	if err := e.visitOrderedTools(ctx, conv, brain, runner.Tools(), func(spec ai.ToolSpec, _ Tool) bool {
		if _, dup := seen[spec.Name]; !dup {
			seen[spec.Name] = struct{}{}
			specs = append(specs, spec)
		}
		return false
	}); err != nil {
		return nil, err
	}
	return specs, nil
}

func (e *Engine) resolveTool(ctx context.Context, conv string, brain *Brain, extTools []Tool, name string) (Tool, error) {
	var found Tool
	if err := e.visitOrderedTools(ctx, conv, brain, extTools, func(spec ai.ToolSpec, tool Tool) bool {
		if spec.Name == name {
			found = tool
			return true
		}
		return false
	}); err != nil {
		return nil, err
	}
	return found, nil
}
