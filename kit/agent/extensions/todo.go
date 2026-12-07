package extensions

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/kit/agent/core"
	"vibevalley.dev/vibevalley/kit/agent/durable"
	"vibevalley.dev/vibevalley/kit/agent/prompts"
)

// Re-export todo types from core for Rust-parity ergonomic imports.
type (
	Todo      = core.TodoItem
	TodoState = core.TodoState
)

// maxTodos caps a single conversation's todo graph size.
const maxTodos = 30

func isASCIIAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func todoIDValid(id string) bool {
	if len(id) == 0 || len(id) > 32 {
		return false
	}
	if !isASCIIAlnum(id[0]) {
		return false
	}
	for i := 1; i < len(id); i++ {
		b := id[i]
		if !isASCIIAlnum(b) && b != '_' && b != '-' {
			return false
		}
	}
	return true
}

func truncateRunes(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}

// edgeProblems checks duplicate IDs, self-waits, missing dependencies, and Kahn cycles.
func edgeProblems(g []Todo) []string {
	p := prompts.Get().Todo
	var problems []string
	ids := make(map[string]struct{}, len(g))
	for _, t := range g {
		if _, dup := ids[t.ID]; dup {
			problems = append(problems, prompts.Render(p.DupID, prompts.Var{Key: "id", Value: t.ID}))
		} else {
			ids[t.ID] = struct{}{}
		}
	}
	for _, t := range g {
		for _, dep := range t.After {
			if dep == t.ID {
				problems = append(problems, prompts.Render(p.SelfWait, prompts.Var{Key: "id", Value: t.ID}))
			} else if _, ok := ids[dep]; !ok {
				problems = append(problems, prompts.Render(p.MissingDep, prompts.Var{Key: "id", Value: t.ID}, prompts.Var{Key: "dep", Value: dep}))
			}
		}
	}
	if len(problems) > 0 {
		return problems
	}

	// Kahn: any node that never becomes free sits in or behind a dependency cycle.
	laid := make(map[string]struct{}, len(g))
	for {
		before := len(laid)
		for _, t := range g {
			if _, ok := laid[t.ID]; ok {
				continue
			}
			allLaid := true
			for _, dep := range t.After {
				if _, ok := laid[dep]; !ok {
					allLaid = false
					break
				}
			}
			if allLaid {
				laid[t.ID] = struct{}{}
			}
		}
		if len(laid) == before {
			break
		}
	}

	var circle []string
	for _, t := range g {
		if _, ok := laid[t.ID]; !ok {
			circle = append(circle, t.ID)
		}
	}
	if len(circle) > 0 {
		joined := strings.Join(circle, p.ListSep)
		problems = append(problems, prompts.Render(p.Cycle, prompts.Var{Key: "circle", Value: joined}))
	}
	return problems
}

func todoReady(g []Todo, t Todo) bool {
	if t.State != core.TodoWaiting {
		return false
	}
	for _, dep := range t.After {
		settled := false
		for _, item := range g {
			if item.ID == dep && item.State.Settled() {
				settled = true
				break
			}
		}
		if !settled {
			return false
		}
	}
	return true
}

// TodoText renders the todo DAG as a localized status summary.
func TodoText(g []Todo) string {
	p := prompts.Get().Todo
	if len(g) == 0 {
		return p.Empty
	}
	readyCount := 0
	for _, t := range g {
		if todoReady(g, t) {
			readyCount++
		}
	}
	lines := make([]string, 0, len(g)+1)
	lines = append(lines, prompts.Render(
		p.SummaryHead,
		prompts.Var{Key: "total", Value: strconv.Itoa(len(g))},
		prompts.Var{Key: "ready", Value: strconv.Itoa(readyCount)},
	))
	for _, t := range g {
		var mark string
		if t.State == core.TodoWaiting {
			if todoReady(g, t) {
				mark = p.Ready
			} else {
				mark = p.Waiting
			}
		} else {
			mark = t.State.Word()
		}
		var b strings.Builder
		fmt.Fprintf(&b, "- [%s] %s %s", mark, t.ID, t.Title)
		if len(t.After) > 0 && !t.State.Settled() {
			afterJoined := strings.Join(t.After, p.ListSep)
			b.WriteString(prompts.Render(p.AfterSuffix, prompts.Var{Key: "after", Value: afterJoined}))
		}
		if t.Result != nil {
			flat := truncateRunes(strings.Join(strings.Fields(*t.Result), " "), 80)
			b.WriteString(" → ")
			b.WriteString(flat)
		}
		lines = append(lines, b.String())
	}
	return strings.Join(lines, "\n")
}

// NewTodo specifies one task to add to the todo DAG.
type NewTodo struct {
	ID    string   `json:"id"`
	Title string   `json:"title,omitempty"`
	Brief string   `json:"brief"`
	After []string `json:"after,omitempty"`
}

func cloneTodos(g []Todo) []Todo {
	out := make([]Todo, len(g))
	for i, item := range g {
		cp := item
		cp.After = slices.Clone(item.After)
		if cp.After == nil {
			cp.After = []string{}
		}
		if item.Result != nil {
			r := *item.Result
			cp.Result = &r
		}
		out[i] = cp
	}
	return out
}

// TodoAdd validates and atomically adds more items to g (all-or-nothing), returning localized problems on failure.
func TodoAdd(g []Todo, more []NewTodo) ([]Todo, []string) {
	p := prompts.Get().Todo
	var problems []string
	if len(more) == 0 {
		problems = append(problems, p.NoneGiven)
	}
	next := cloneTodos(g)
	for _, t := range more {
		id := strings.TrimSpace(t.ID)
		brief := strings.TrimSpace(t.Brief)
		if !todoIDValid(id) {
			problems = append(problems, prompts.Render(p.BadID, prompts.Var{Key: "id", Value: id}))
		}
		if brief == "" {
			problems = append(problems, prompts.Render(p.EmptyBriefFor, prompts.Var{Key: "id", Value: id}))
		}
		title := strings.TrimSpace(t.Title)
		if title == "" {
			title = truncateRunes(brief, 20)
		}
		after := slices.Clone(t.After)
		if after == nil {
			after = []string{}
		}
		next = append(next, Todo{
			ID:     id,
			Title:  title,
			Brief:  brief,
			After:  after,
			State:  core.TodoWaiting,
			Result: nil,
			Tries:  0,
		})
	}
	if len(next) > maxTodos {
		problems = append(problems, prompts.Render(
			p.TooMany,
			prompts.Var{Key: "max", Value: strconv.Itoa(maxTodos)},
			prompts.Var{Key: "count", Value: strconv.Itoa(len(next))},
		))
	}
	allProblems := problems
	if len(allProblems) == 0 {
		allProblems = edgeProblems(next)
	}
	if len(allProblems) == 0 {
		return next, nil
	}
	return cloneTodos(g), allProblems
}

// TodoChange describes a partial mutation to an existing Todo item.
type TodoChange struct {
	State  *TodoState `json:"state,omitempty"`
	Result *string    `json:"result,omitempty"`
	Brief  *string    `json:"brief,omitempty"`
	After  *[]string  `json:"after,omitempty"`
}

// TodoUpdate validates and applies c to item id in g.
func TodoUpdate(g []Todo, id string, c TodoChange) ([]Todo, error) {
	p := prompts.Get().Todo
	idx := -1
	for i, item := range g {
		if item.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, core.NewToolNotFoundError(prompts.Render(p.MissingTask, prompts.Var{Key: "id", Value: id}))
	}

	next := cloneTodos(g)
	t := next[idx]
	open := t.State == core.TodoWaiting || t.State == core.TodoFailed
	if (c.Brief != nil || c.After != nil) && !open {
		return nil, core.NewToolInvalidInputError(prompts.Render(
			p.CannotEditClosed,
			prompts.Var{Key: "id", Value: id},
			prompts.Var{Key: "state", Value: t.State.Word()},
		))
	}
	if c.Brief != nil {
		trimmed := strings.TrimSpace(*c.Brief)
		if trimmed == "" {
			return nil, core.NewToolInvalidInputError(p.EmptyBrief)
		}
		t.Brief = trimmed
	}
	if c.After != nil {
		after := slices.Clone(*c.After)
		if after == nil {
			after = []string{}
		}
		t.After = after
	}
	if c.Result != nil {
		res := strings.TrimSpace(*c.Result)
		t.Result = &res
	}
	if c.State != nil && *c.State != t.State {
		to := *c.State
		switch {
		case (t.State == core.TodoFailed || t.State == core.TodoSkipped) && to == core.TodoWaiting:
			t.Tries++
			t.State = core.TodoWaiting
		case (t.State == core.TodoWaiting || t.State == core.TodoWorking) && (to == core.TodoDone || to == core.TodoFailed || to == core.TodoSkipped):
			t.State = to
		default:
			return nil, core.NewToolInvalidInputError(prompts.Render(
				p.BadTransition,
				prompts.Var{Key: "id", Value: id},
				prompts.Var{Key: "from", Value: t.State.Word()},
				prompts.Var{Key: "to", Value: to.Word()},
			))
		}
	}

	next[idx] = t
	if c.After != nil {
		problems := edgeProblems(next)
		if len(problems) > 0 {
			return nil, core.NewToolInvalidInputError(strings.Join(problems, "；"))
		}
	}
	return next, nil
}

// TodoGraph is a concurrency-safe fallback in-memory todo graph used when tools run outside a durable store.
type TodoGraph struct {
	mu    sync.Mutex
	items []Todo
}

// NewTodoGraph creates an empty TodoGraph.
func NewTodoGraph() *TodoGraph {
	return &TodoGraph{}
}

// Items returns a cloned snapshot of the graph's items.
func (g *TodoGraph) Items() []Todo {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return cloneTodos(g.items)
}

// TodoAddArgs decodes arguments for `todo_add`.
type TodoAddArgs struct {
	Tasks []NewTodo `json:"tasks"`
}

// TodoUpdateArgs decodes arguments for `todo_update`.
type TodoUpdateArgs struct {
	ID     string    `json:"id"`
	State  *string   `json:"state,omitempty" enum:"done,failed,skipped,waiting"`
	Result *string   `json:"result,omitempty"`
	Brief  *string   `json:"brief,omitempty"`
	After  *[]string `json:"after,omitempty"`
}

// TodoListArgs decodes arguments for `todo_list`.
type TodoListArgs struct{}

// TodoDetails carries structured metadata returned by todo tools.
type TodoDetails struct {
	Count int `json:"count"`
}

func parseTodoUpdateState(raw string) (TodoState, error) {
	switch raw {
	case string(core.TodoDone):
		return core.TodoDone, nil
	case string(core.TodoFailed):
		return core.TodoFailed, nil
	case string(core.TodoSkipped):
		return core.TodoSkipped, nil
	case string(core.TodoWaiting):
		return core.TodoWaiting, nil
	default:
		return "", core.NewToolInvalidInputError(fmt.Sprintf("invalid todo state %q: expected done, failed, skipped, or waiting", raw))
	}
}

func readTodos(ctx context.Context, fallback *TodoGraph, tctx *core.ToolContext) ([]Todo, error) {
	if tctx != nil && tctx.Store != nil && tctx.ConversationID != "" {
		var items []Todo
		if err := tctx.Store.Read(ctx, func(r *durable.Read) error {
			doc, err := core.ReadDoc(r, core.TodoDoc, core.ConversationScope, tctx.ConversationID)
			if err != nil {
				return err
			}
			items = doc.Items
			return nil
		}); err != nil {
			return nil, core.WrapToolError(core.ToolErrDurable, "read todo doc", err)
		}
		return items, nil
	}
	return fallback.Items(), nil
}

func mutateTodos[R any](ctx context.Context, fallback *TodoGraph, tctx *core.ToolContext, fn func(items *[]Todo) (R, error)) (R, error) {
	var zero R
	if tctx != nil && tctx.Store != nil && tctx.ConversationID != "" {
		var out R
		var toolErr error
		err := tctx.Store.Write(ctx, func(tx *durable.Tx) error {
			doc, err := core.ReadDoc(tx.Read, core.TodoDoc, core.ConversationScope, tctx.ConversationID)
			if err != nil {
				return err
			}
			res, ferr := fn(&doc.Items)
			if ferr != nil {
				toolErr = ferr
				return durable.NewError(durable.ErrInvalid, ferr.Error())
			}
			if doc.Items == nil {
				doc.Items = []Todo{}
			}
			if _, err := core.WriteDoc(tx, core.TodoDoc, core.ConversationScope, tctx.ConversationID, &doc); err != nil {
				return err
			}
			out = res
			return nil
		})
		if toolErr != nil {
			return zero, toolErr
		}
		if err != nil {
			return zero, core.WrapToolError(core.ToolErrDurable, "write todo doc", err)
		}
		return out, nil
	}
	fallback.mu.Lock()
	defer fallback.mu.Unlock()
	return fn(&fallback.items)
}

// TodoAddTool implements the `todo_add` typed tool.
type TodoAddTool struct {
	Graph *TodoGraph
}

func (*TodoAddTool) Name() string {
	return "todo_add"
}

func (*TodoAddTool) Description() string {
	return prompts.Get().Todo.AddDescription
}

func (*TodoAddTool) Replay() core.ReplayPolicy {
	return core.ReplayUnsafe
}

func (t *TodoAddTool) ExecuteTyped(ctx context.Context, args TodoAddArgs, tctx *core.ToolContext) (core.TypedToolOutput[TodoDetails], error) {
	return mutateTodos(ctx, t.Graph, tctx, func(g *[]Todo) (core.TypedToolOutput[TodoDetails], error) {
		next, problems := TodoAdd(*g, args.Tasks)
		*g = next
		if len(problems) == 0 {
			return core.TypedOKWith(TodoText(*g), TodoDetails{Count: len(*g)}), nil
		}
		joined := strings.Join(problems, "；")
		board := TodoText(*g)
		msg := prompts.Render(
			prompts.Get().Todo.Rejected,
			prompts.Var{Key: "problems", Value: joined},
			prompts.Var{Key: "board", Value: board},
		)
		return core.TypedToolOutput[TodoDetails]{}, core.NewToolInvalidInputError(msg)
	})
}

// TodoUpdateTool implements the `todo_update` typed tool.
type TodoUpdateTool struct {
	Graph *TodoGraph
}

func (*TodoUpdateTool) Name() string {
	return "todo_update"
}

func (*TodoUpdateTool) Description() string {
	return prompts.Get().Todo.UpdateDescription
}

func (*TodoUpdateTool) Replay() core.ReplayPolicy {
	return core.ReplayUnsafe
}

func (t *TodoUpdateTool) ExecuteTyped(ctx context.Context, args TodoUpdateArgs, tctx *core.ToolContext) (core.TypedToolOutput[TodoDetails], error) {
	var statePtr *TodoState
	if args.State != nil {
		parsed, err := parseTodoUpdateState(*args.State)
		if err != nil {
			return core.TypedToolOutput[TodoDetails]{}, err
		}
		statePtr = &parsed
	}
	change := TodoChange{
		State:  statePtr,
		Result: args.Result,
		Brief:  args.Brief,
		After:  args.After,
	}
	return mutateTodos(ctx, t.Graph, tctx, func(g *[]Todo) (core.TypedToolOutput[TodoDetails], error) {
		next, err := TodoUpdate(*g, args.ID, change)
		if err != nil {
			return core.TypedToolOutput[TodoDetails]{}, err
		}
		finished := len(next) > 0
		for _, item := range next {
			if !item.State.Settled() {
				finished = false
				break
			}
		}
		text := TodoText(next)
		if finished {
			*g = []Todo{}
			text += prompts.Get().Todo.AllDoneSuffix
		} else {
			*g = next
		}
		return core.TypedOKWith(text, TodoDetails{Count: len(*g)}), nil
	})
}

// TodoListTool implements the `todo_list` typed tool.
type TodoListTool struct {
	Graph *TodoGraph
}

func (*TodoListTool) Name() string {
	return "todo_list"
}

func (*TodoListTool) Description() string {
	return prompts.Get().Todo.ListDescription
}

func (*TodoListTool) Replay() core.ReplayPolicy {
	return core.ReplaySafe
}

func (t *TodoListTool) ExecuteTyped(ctx context.Context, _ TodoListArgs, tctx *core.ToolContext) (core.TypedToolOutput[TodoDetails], error) {
	g, err := readTodos(ctx, t.Graph, tctx)
	if err != nil {
		return core.TypedToolOutput[TodoDetails]{}, err
	}
	return core.TypedOKWith(TodoText(g), TodoDetails{Count: len(g)}), nil
}

// TodoTools returns todo_add, todo_update, and todo_list backed by one shared graph / durable store.
func TodoTools(graph *TodoGraph) []core.Tool {
	if graph == nil {
		graph = NewTodoGraph()
	}
	return []core.Tool{
		core.AdaptTypedTool(&TodoAddTool{Graph: graph}),
		core.AdaptTypedTool(&TodoUpdateTool{Graph: graph}),
		core.AdaptTypedTool(&TodoListTool{Graph: graph}),
	}
}

// TodoExtension registers the todo DAG tools onto a durable Engine.
type TodoExtension struct {
	core.BaseExtension
	fallback    *TodoGraph
	exposeTools bool
}

// DefaultTodoExtension creates a TodoExtension with global todo tools enabled.
func DefaultTodoExtension() *TodoExtension {
	return &TodoExtension{
		fallback:    NewTodoGraph(),
		exposeTools: true,
	}
}

// WithoutGlobalTools hides todo tools from the global tool list.
func (e *TodoExtension) WithoutGlobalTools() *TodoExtension {
	e.exposeTools = false
	return e
}

func (*TodoExtension) Name() string {
	return "todo"
}

func (e *TodoExtension) Tools() []core.Tool {
	if !e.exposeTools {
		return nil
	}
	return TodoTools(e.fallback)
}
