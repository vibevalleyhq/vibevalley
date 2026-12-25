package agent

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
)

// Todo aliases TodoItem for ergonomic usage in todo graph helpers.
type todo = todoItem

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
func edgeProblems(g []todo) []string {
	p := prompts().Todo
	var problems []string
	ids := make(map[string]struct{}, len(g))
	for _, t := range g {
		if _, dup := ids[t.ID]; dup {
			problems = append(problems, renderPrompt(p.DupID, promptVar{Key: "id", Value: t.ID}))
		} else {
			ids[t.ID] = struct{}{}
		}
	}
	for _, t := range g {
		for _, dep := range t.After {
			if dep == t.ID {
				problems = append(problems, renderPrompt(p.SelfWait, promptVar{Key: "id", Value: t.ID}))
			} else if _, ok := ids[dep]; !ok {
				problems = append(problems, renderPrompt(p.MissingDep, promptVar{Key: "id", Value: t.ID}, promptVar{Key: "dep", Value: dep}))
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
		problems = append(problems, renderPrompt(p.Cycle, promptVar{Key: "circle", Value: joined}))
	}
	return problems
}

func todoReady(g []todo, t todo) bool {
	if t.State != todoWaiting {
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
func todoText(g []todo) string {
	p := prompts().Todo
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
	lines = append(lines, renderPrompt(
		p.SummaryHead,
		promptVar{Key: "total", Value: strconv.Itoa(len(g))},
		promptVar{Key: "ready", Value: strconv.Itoa(readyCount)},
	))
	for _, t := range g {
		var mark string
		if t.State == todoWaiting {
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
			b.WriteString(renderPrompt(p.AfterSuffix, promptVar{Key: "after", Value: afterJoined}))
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
type newTodo struct {
	ID    string   `json:"id"`
	Title string   `json:"title,omitempty"`
	Brief string   `json:"brief"`
	After []string `json:"after,omitempty"`
}

func cloneTodos(g []todo) []todo {
	out := make([]todo, len(g))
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
func todoAdd(g []todo, more []newTodo) ([]todo, []string) {
	p := prompts().Todo
	var problems []string
	if len(more) == 0 {
		problems = append(problems, p.NoneGiven)
	}
	next := cloneTodos(g)
	for _, t := range more {
		id := strings.TrimSpace(t.ID)
		brief := strings.TrimSpace(t.Brief)
		if !todoIDValid(id) {
			problems = append(problems, renderPrompt(p.BadID, promptVar{Key: "id", Value: id}))
		}
		if brief == "" {
			problems = append(problems, renderPrompt(p.EmptyBriefFor, promptVar{Key: "id", Value: id}))
		}
		title := strings.TrimSpace(t.Title)
		if title == "" {
			title = truncateRunes(brief, 20)
		}
		after := slices.Clone(t.After)
		if after == nil {
			after = []string{}
		}
		next = append(next, todo{
			ID:     id,
			Title:  title,
			Brief:  brief,
			After:  after,
			State:  todoWaiting,
			Result: nil,
			Tries:  0,
		})
	}
	if len(next) > maxTodos {
		problems = append(problems, renderPrompt(
			p.TooMany,
			promptVar{Key: "max", Value: strconv.Itoa(maxTodos)},
			promptVar{Key: "count", Value: strconv.Itoa(len(next))},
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
type todoChange struct {
	State  *todoState `json:"state,omitempty"`
	Result *string    `json:"result,omitempty"`
	Brief  *string    `json:"brief,omitempty"`
	After  *[]string  `json:"after,omitempty"`
}

// TodoUpdate validates and applies c to item id in g.
func todoUpdate(g []todo, id string, c todoChange) ([]todo, error) {
	p := prompts().Todo
	idx := -1
	for i, item := range g {
		if item.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return nil, tools.NewToolNotFoundError(renderPrompt(p.MissingTask, promptVar{Key: "id", Value: id}))
	}

	next := cloneTodos(g)
	t := next[idx]
	open := t.State == todoWaiting || t.State == todoFailed
	if (c.Brief != nil || c.After != nil) && !open {
		return nil, tools.NewToolInvalidInputError(renderPrompt(
			p.CannotEditClosed,
			promptVar{Key: "id", Value: id},
			promptVar{Key: "state", Value: t.State.Word()},
		))
	}
	if c.Brief != nil {
		trimmed := strings.TrimSpace(*c.Brief)
		if trimmed == "" {
			return nil, tools.NewToolInvalidInputError(p.EmptyBrief)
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
		case (t.State == todoFailed || t.State == todoSkipped) && to == todoWaiting:
			t.Tries++
			t.State = todoWaiting
		case (t.State == todoWaiting || t.State == todoWorking) && (to == todoDone || to == todoFailed || to == todoSkipped):
			t.State = to
		default:
			return nil, tools.NewToolInvalidInputError(renderPrompt(
				p.BadTransition,
				promptVar{Key: "id", Value: id},
				promptVar{Key: "from", Value: t.State.Word()},
				promptVar{Key: "to", Value: to.Word()},
			))
		}
	}

	next[idx] = t
	if c.After != nil {
		problems := edgeProblems(next)
		if len(problems) > 0 {
			return nil, tools.NewToolInvalidInputError(strings.Join(problems, "；"))
		}
	}
	return next, nil
}

// TodoGraph is a concurrency-safe fallback in-memory todo graph used when tools run outside a durable store.
type todoGraph struct {
	mu    sync.Mutex
	items []todo
}

// NewTodoGraph creates an empty TodoGraph.
func newTodoGraph() *todoGraph {
	return &todoGraph{}
}

// Items returns a cloned snapshot of the graph's items.
func (g *todoGraph) Items() []todo {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return cloneTodos(g.items)
}

// TodoAddArgs decodes arguments for `todo_add`.
type todoAddArgs struct {
	Tasks []newTodo `json:"tasks"`
}

// TodoUpdateArgs decodes arguments for `todo_update`.
type todoUpdateArgs struct {
	ID     string    `json:"id"`
	State  *string   `json:"state,omitempty" enum:"done,failed,skipped,waiting"`
	Result *string   `json:"result,omitempty"`
	Brief  *string   `json:"brief,omitempty"`
	After  *[]string `json:"after,omitempty"`
}

// TodoListArgs decodes arguments for `todo_list`.
type todoListArgs struct{}

// TodoDetails carries structured metadata returned by todo tools.
type todoDetails struct {
	Count int `json:"count"`
}

func parseTodoUpdateState(raw string) (todoState, error) {
	switch raw {
	case string(todoDone):
		return todoDone, nil
	case string(todoFailed):
		return todoFailed, nil
	case string(todoSkipped):
		return todoSkipped, nil
	case string(todoWaiting):
		return todoWaiting, nil
	default:
		return "", tools.NewToolInvalidInputError(fmt.Sprintf("invalid todo state %q: expected done, failed, skipped, or waiting", raw))
	}
}

func readTodos(ctx context.Context, fallback *todoGraph, tctx *tools.ToolContext) ([]todo, error) {
	if tctx != nil && tctx.Store != nil && tctx.ConversationID != "" {
		var items []todo
		if err := tctx.Store.Read(ctx, func(r *durable.Read) error {
			doc, err := readDoc(r, todoDoc, conversationScope, tctx.ConversationID)
			if err != nil {
				return err
			}
			items = doc.Items
			return nil
		}); err != nil {
			return nil, tools.WrapToolError(tools.ToolErrDurable, "read todo doc", err)
		}
		return items, nil
	}
	return fallback.Items(), nil
}

func mutateTodos[R any](ctx context.Context, fallback *todoGraph, tctx *tools.ToolContext, fn func(items *[]todo) (R, error)) (R, error) {
	var zero R
	if tctx != nil && tctx.Store != nil && tctx.ConversationID != "" {
		var out R
		var toolErr error
		err := tctx.Store.Write(ctx, func(tx *durable.Tx) error {
			doc, err := readDoc(tx.Read, todoDoc, conversationScope, tctx.ConversationID)
			if err != nil {
				return err
			}
			res, ferr := fn(&doc.Items)
			if ferr != nil {
				toolErr = ferr
				return durable.NewError(durable.ErrInvalid, ferr.Error())
			}
			if doc.Items == nil {
				doc.Items = []todo{}
			}
			if _, err := writeDoc(tx, todoDoc, conversationScope, tctx.ConversationID, &doc); err != nil {
				return err
			}
			out = res
			return nil
		})
		if toolErr != nil {
			return zero, toolErr
		}
		if err != nil {
			return zero, tools.WrapToolError(tools.ToolErrDurable, "write todo doc", err)
		}
		return out, nil
	}
	fallback.mu.Lock()
	defer fallback.mu.Unlock()
	return fn(&fallback.items)
}

// TodoAddTool implements the `todo_add` typed tool.
type todoAddTool struct {
	Graph *todoGraph
}

func (*todoAddTool) Name() string {
	return "todo_add"
}

func (*todoAddTool) Description() string {
	return prompts().Todo.AddDescription
}

func (*todoAddTool) Replay() tools.ReplayPolicy {
	return tools.ReplayUnsafe
}

func (t *todoAddTool) ExecuteTyped(ctx context.Context, args todoAddArgs, tctx *tools.ToolContext) (tools.TypedToolOutput[todoDetails], error) {
	return mutateTodos(ctx, t.Graph, tctx, func(g *[]todo) (tools.TypedToolOutput[todoDetails], error) {
		next, problems := todoAdd(*g, args.Tasks)
		*g = next
		if len(problems) == 0 {
			return tools.TypedOKWith(todoText(*g), todoDetails{Count: len(*g)}), nil
		}
		joined := strings.Join(problems, "；")
		board := todoText(*g)
		msg := renderPrompt(
			prompts().Todo.Rejected,
			promptVar{Key: "problems", Value: joined},
			promptVar{Key: "board", Value: board},
		)
		return tools.TypedToolOutput[todoDetails]{}, tools.NewToolInvalidInputError(msg)
	})
}

// TodoUpdateTool implements the `todo_update` typed tool.
type todoUpdateTool struct {
	Graph *todoGraph
}

func (*todoUpdateTool) Name() string {
	return "todo_update"
}

func (*todoUpdateTool) Description() string {
	return prompts().Todo.UpdateDescription
}

func (*todoUpdateTool) Replay() tools.ReplayPolicy {
	return tools.ReplayUnsafe
}

func (t *todoUpdateTool) ExecuteTyped(ctx context.Context, args todoUpdateArgs, tctx *tools.ToolContext) (tools.TypedToolOutput[todoDetails], error) {
	var statePtr *todoState
	if args.State != nil {
		parsed, err := parseTodoUpdateState(*args.State)
		if err != nil {
			return tools.TypedToolOutput[todoDetails]{}, err
		}
		statePtr = &parsed
	}
	change := todoChange{
		State:  statePtr,
		Result: args.Result,
		Brief:  args.Brief,
		After:  args.After,
	}
	return mutateTodos(ctx, t.Graph, tctx, func(g *[]todo) (tools.TypedToolOutput[todoDetails], error) {
		next, err := todoUpdate(*g, args.ID, change)
		if err != nil {
			return tools.TypedToolOutput[todoDetails]{}, err
		}
		finished := len(next) > 0
		for _, item := range next {
			if !item.State.Settled() {
				finished = false
				break
			}
		}
		text := todoText(next)
		if finished {
			*g = []todo{}
			text += prompts().Todo.AllDoneSuffix
		} else {
			*g = next
		}
		return tools.TypedOKWith(text, todoDetails{Count: len(*g)}), nil
	})
}

// TodoListTool implements the `todo_list` typed tool.
type todoListTool struct {
	Graph *todoGraph
}

func (*todoListTool) Name() string {
	return "todo_list"
}

func (*todoListTool) Description() string {
	return prompts().Todo.ListDescription
}

func (*todoListTool) Replay() tools.ReplayPolicy {
	return tools.ReplaySafe
}

func (t *todoListTool) ExecuteTyped(ctx context.Context, _ todoListArgs, tctx *tools.ToolContext) (tools.TypedToolOutput[todoDetails], error) {
	g, err := readTodos(ctx, t.Graph, tctx)
	if err != nil {
		return tools.TypedToolOutput[todoDetails]{}, err
	}
	return tools.TypedOKWith(todoText(g), todoDetails{Count: len(g)}), nil
}

// TodoTools returns todo_add, todo_update, and todo_list backed by one shared graph / durable store.
func intTodoTools(graph *todoGraph) []tools.Tool {
	if graph == nil {
		graph = newTodoGraph()
	}
	return []tools.Tool{
		tools.AdaptTypedTool(&todoAddTool{Graph: graph}),
		tools.AdaptTypedTool(&todoUpdateTool{Graph: graph}),
		tools.AdaptTypedTool(&todoListTool{Graph: graph}),
	}
}

// TodoExtension registers the todo DAG tools onto a durable Engine.
type todoExtension struct {
	BaseExtension
	fallback    *todoGraph
	exposeTools bool
}

// DefaultTodoExtension creates a TodoExtension with global todo tools enabled.
func defaultTodoExtension() *todoExtension {
	return &todoExtension{
		fallback:    newTodoGraph(),
		exposeTools: true,
	}
}

// WithoutGlobalTools hides todo tools from the global tool list.
func (e *todoExtension) WithoutGlobalTools() *todoExtension {
	e.exposeTools = false
	return e
}

func (*todoExtension) Name() string {
	return "todo"
}

func (e *todoExtension) Tools() []tools.Tool {
	if !e.exposeTools {
		return nil
	}
	return intTodoTools(e.fallback)
}
