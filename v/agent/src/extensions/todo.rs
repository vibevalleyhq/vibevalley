use std::collections::HashSet;
use std::sync::Arc;

use v_core::sync::Mutex;

use schemars::JsonSchema;
use serde::{Deserialize, Serialize};

use crate::core::doc::{CONVERSATION_SCOPE, TodoDoc, read_doc, write_doc};
use crate::core::extension::Extension;
use crate::core::tool::{ReplayPolicy, Tool, ToolContext, ToolError, TypedTool, TypedToolAdapter, TypedToolOutput};
use v_oar::BoxFuture;

pub use crate::core::doc::{TodoItem as Todo, TodoState};

/// A graph past this is a repo, not one piece of work: it belongs in issues.
const MAX_TODOS: usize = 30;

fn id_valid(id: &str) -> bool {
    let mut chars = id.chars();
    chars.next().is_some_and(|c| c.is_ascii_alphanumeric()) && id.len() <= 32 && chars.all(|c| c.is_ascii_alphanumeric() || c == '_' || c == '-')
}

/// Duplicates, self-waits and missing ids first; a circle only when the
/// edges are otherwise sound.
fn edge_problems(g: &[Todo]) -> Vec<String> {
    let p = &crate::prompts::prompts().todo;
    let mut problems = vec![];
    let mut ids = HashSet::new();
    for t in g {
        if !ids.insert(t.id.as_str()) {
            problems.push(crate::prompts::render(&p.dup_id, &[("id", &t.id)]));
        }
    }
    for t in g {
        for x in &t.after {
            if *x == t.id {
                problems.push(crate::prompts::render(&p.self_wait, &[("id", &t.id)]));
            } else if !ids.contains(x.as_str()) {
                problems.push(crate::prompts::render(&p.missing_dep, &[("id", &t.id), ("dep", x)]));
            }
        }
    }
    if !problems.is_empty() {
        return problems;
    }
    // Kahn: what never becomes free sits in a circle.
    let mut laid: HashSet<&str> = HashSet::new();
    loop {
        let before = laid.len();
        for t in g {
            if !laid.contains(t.id.as_str()) && t.after.iter().all(|x| laid.contains(x.as_str())) {
                laid.insert(t.id.as_str());
            }
        }
        if laid.len() == before {
            break;
        }
    }
    let circle: Vec<&str> = g.iter().map(|t| t.id.as_str()).filter(|id| !laid.contains(id)).collect();
    if !circle.is_empty() {
        let joined = circle.join(&p.list_sep);
        problems.push(crate::prompts::render(&p.cycle, &[("circle", &joined)]));
    }
    problems
}

fn ready(g: &[Todo], t: &Todo) -> bool {
    t.state == TodoState::Waiting && t.after.iter().all(|x| g.iter().any(|d| d.id == *x && d.state.settled()))
}

pub fn todo_text(g: &[Todo]) -> String {
    let p = &crate::prompts::prompts().todo;
    if g.is_empty() {
        return p.empty.clone();
    }
    let ready_count = g.iter().filter(|t| ready(g, t)).count();
    let total_str = g.len().to_string();
    let ready_str = ready_count.to_string();
    let mut lines = vec![crate::prompts::render(&p.summary_head, &[("total", &total_str), ("ready", &ready_str)])];
    for t in g {
        let mark = if t.state == TodoState::Waiting {
            if ready(g, t) { p.ready.as_str() } else { p.waiting.as_str() }
        } else {
            t.state.word()
        };
        let mut line = format!("- [{mark}] {} {}", t.id, t.title);
        if !t.after.is_empty() && !t.state.settled() {
            let after_joined = t.after.join(&p.list_sep);
            line.push_str(&crate::prompts::render(&p.after_suffix, &[("after", &after_joined)]));
        }
        if let Some(r) = &t.result {
            let flat: String = r.split_whitespace().collect::<Vec<_>>().join(" ").chars().take(80).collect();
            line.push_str(&format!(" → {flat}"));
        }
        lines.push(line);
    }
    lines.join("\n")
}

#[derive(Debug, Clone, Default, Deserialize, JsonSchema)]
pub struct NewTodo {
    pub id: String,
    #[serde(default)]
    pub title: String,
    pub brief: String,
    #[serde(default)]
    pub after: Vec<String>,
}

/// Adds all or none; the problems say why.
pub fn todo_add(g: &[Todo], more: &[NewTodo]) -> (Vec<Todo>, Vec<String>) {
    let p = &crate::prompts::prompts().todo;
    let mut problems = vec![];
    if more.is_empty() {
        problems.push(p.none_given.clone());
    }
    let mut next = g.to_vec();
    for t in more {
        let id = t.id.trim().to_string();
        let brief = t.brief.trim().to_string();
        if !id_valid(&id) {
            problems.push(crate::prompts::render(&p.bad_id, &[("id", &id)]));
        }
        if brief.is_empty() {
            problems.push(crate::prompts::render(&p.empty_brief_for, &[("id", &id)]));
        }
        let title = if t.title.trim().is_empty() {
            brief.chars().take(20).collect()
        } else {
            t.title.trim().to_string()
        };
        next.push(Todo {
            id,
            title,
            brief,
            after: t.after.clone(),
            state: TodoState::Waiting,
            result: None,
            tries: 0,
        });
    }
    if next.len() > MAX_TODOS {
        let max_str = MAX_TODOS.to_string();
        let count_str = next.len().to_string();
        problems.push(crate::prompts::render(&p.too_many, &[("max", &max_str), ("count", &count_str)]));
    }
    let all = if problems.is_empty() { edge_problems(&next) } else { problems };
    if all.is_empty() { (next, vec![]) } else { (g.to_vec(), all) }
}

#[derive(Debug, Clone, Default, Deserialize)]
pub struct TodoChange {
    pub state: Option<TodoState>,
    pub result: Option<String>,
    pub brief: Option<String>,
    pub after: Option<Vec<String>>,
}

pub fn todo_update(g: &[Todo], id: &str, c: &TodoChange) -> Result<Vec<Todo>, ToolError> {
    let p = &crate::prompts::prompts().todo;
    let i = g
        .iter()
        .position(|t| t.id == id)
        .ok_or_else(|| ToolError::not_found(crate::prompts::render(&p.missing_task, &[("id", id)])))?;
    let mut t = g[i].clone();
    let open = matches!(t.state, TodoState::Waiting | TodoState::Failed);
    if (c.brief.is_some() || c.after.is_some()) && !open {
        return Err(ToolError::invalid_input(crate::prompts::render(
            &p.cannot_edit_closed,
            &[("id", id), ("state", t.state.word())],
        )));
    }
    if let Some(brief) = &c.brief {
        if brief.trim().is_empty() {
            return Err(ToolError::invalid_input(p.empty_brief.clone()));
        }
        t.brief = brief.trim().to_string();
    }
    if let Some(after) = &c.after {
        t.after = after.clone();
    }
    if let Some(result) = &c.result {
        t.result = Some(result.trim().to_string());
    }
    if let Some(to) = c.state
        && to != t.state
    {
        match (t.state, to) {
            (TodoState::Failed | TodoState::Skipped, TodoState::Waiting) => {
                t.tries += 1;
                t.state = TodoState::Waiting;
            }
            (TodoState::Waiting | TodoState::Working, TodoState::Done | TodoState::Failed | TodoState::Skipped) => t.state = to,
            (from, to) => {
                return Err(ToolError::invalid_input(crate::prompts::render(
                    &p.bad_transition,
                    &[("id", id), ("from", from.word()), ("to", to.word())],
                )));
            }
        }
    }
    let mut next = g.to_vec();
    next[i] = t;
    if c.after.is_some() {
        let problems = edge_problems(&next);
        if !problems.is_empty() {
            return Err(ToolError::invalid_input(problems.join("；")));
        }
    }
    Ok(next)
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize, JsonSchema)]
#[serde(rename_all = "snake_case")]
pub enum TodoUpdateState {
    Done,
    Failed,
    Skipped,
    Waiting,
}

v_core::mirror_enum!(
    impl From<TodoUpdateState> for TodoState {
        Done,
        Failed,
        Skipped,
        Waiting,
    }
);

#[derive(Debug, Clone, Deserialize, JsonSchema)]
pub struct TodoAddArgs {
    pub tasks: Vec<NewTodo>,
}

#[derive(Debug, Clone, Deserialize, JsonSchema)]
pub struct TodoUpdateArgs {
    pub id: String,
    #[serde(default)]
    pub state: Option<TodoUpdateState>,
    #[serde(default)]
    pub result: Option<String>,
    #[serde(default)]
    pub brief: Option<String>,
    #[serde(default)]
    pub after: Option<Vec<String>>,
}

#[derive(Debug, Clone, Default, Deserialize, JsonSchema)]
pub struct TodoListArgs {}

#[derive(Debug, Clone, Serialize, PartialEq, Eq)]
#[serde(rename_all = "camelCase")]
pub struct TodoDetails {
    pub count: usize,
}

async fn read_todos(fallback: &Mutex<Vec<Todo>>, ctx: &ToolContext) -> Result<Vec<Todo>, ToolError> {
    if let Some(store) = &ctx.store
        && !ctx.conversation_id.is_empty()
    {
        let conv = ctx.conversation_id.clone();
        let doc = store
            .read(move |tx| Box::pin(async move { read_doc::<TodoDoc>(tx, CONVERSATION_SCOPE, &conv).await }))
            .await?;
        return Ok(doc.items);
    }
    Ok(fallback.lock().clone())
}

async fn mutate_todos<R: Send + 'static>(
    fallback: &Mutex<Vec<Todo>>,
    ctx: &ToolContext,
    f: impl FnOnce(&mut Vec<Todo>) -> Result<R, ToolError> + Send + 'static,
) -> Result<R, ToolError> {
    if let Some(store) = &ctx.store
        && !ctx.conversation_id.is_empty()
    {
        let conv = ctx.conversation_id.clone();
        let res = store
            .write(move |tx| {
                Box::pin(async move {
                    let mut doc = read_doc::<TodoDoc>(tx, CONVERSATION_SCOPE, &conv).await?;
                    let res = f(&mut doc.items).map_err(|e| crate::durable::Error::Invalid(e.to_string()))?;
                    write_doc::<TodoDoc>(tx, CONVERSATION_SCOPE, &conv, &doc).await?;
                    Ok(res)
                })
            })
            .await?;
        return Ok(res);
    }
    let mut g = fallback.lock();
    f(&mut g)
}

pub struct TodoAdd(pub Arc<Mutex<Vec<Todo>>>);
pub struct TodoUpdate(pub Arc<Mutex<Vec<Todo>>>);
pub struct TodoList(pub Arc<Mutex<Vec<Todo>>>);

impl TypedTool for TodoAdd {
    type Args = TodoAddArgs;
    type Details = TodoDetails;

    fn name(&self) -> &'static str {
        "todo_add"
    }

    fn description(&self) -> &'static str {
        &crate::prompts::prompts().todo.add_description
    }

    fn replay(&self) -> ReplayPolicy {
        ReplayPolicy::Unsafe
    }

    fn execute<'a>(&'a self, args: Self::Args, ctx: &'a ToolContext) -> BoxFuture<'a, Result<TypedToolOutput<Self::Details>, ToolError>> {
        Box::pin(async move {
            mutate_todos(&self.0, ctx, move |g| {
                let (next, problems) = todo_add(g, &args.tasks);
                *g = next;
                if problems.is_empty() {
                    Ok(TypedToolOutput::ok_with(todo_text(g), TodoDetails { count: g.len() }))
                } else {
                    let joined = problems.join("；");
                    let board = todo_text(g);
                    Err(ToolError::invalid_input(crate::prompts::render(
                        &crate::prompts::prompts().todo.rejected,
                        &[("problems", &joined), ("board", &board)],
                    )))
                }
            })
            .await
        })
    }
}

impl TypedTool for TodoUpdate {
    type Args = TodoUpdateArgs;
    type Details = TodoDetails;

    fn name(&self) -> &'static str {
        "todo_update"
    }

    fn description(&self) -> &'static str {
        &crate::prompts::prompts().todo.update_description
    }

    fn replay(&self) -> ReplayPolicy {
        ReplayPolicy::Unsafe
    }

    fn execute<'a>(&'a self, args: Self::Args, ctx: &'a ToolContext) -> BoxFuture<'a, Result<TypedToolOutput<Self::Details>, ToolError>> {
        Box::pin(async move {
            let change = TodoChange {
                state: args.state.map(Into::into),
                result: args.result,
                brief: args.brief,
                after: args.after,
            };
            mutate_todos(&self.0, ctx, move |g| {
                let next = todo_update(g, &args.id, &change)?;
                let finished = !next.is_empty() && next.iter().all(|t| t.state.settled());
                let text = todo_text(&next);
                *g = if finished { vec![] } else { next };
                let out = if finished {
                    text + &crate::prompts::prompts().todo.all_done_suffix
                } else {
                    text
                };
                Ok(TypedToolOutput::ok_with(out, TodoDetails { count: g.len() }))
            })
            .await
        })
    }
}

impl TypedTool for TodoList {
    type Args = TodoListArgs;
    type Details = TodoDetails;

    fn name(&self) -> &'static str {
        "todo_list"
    }

    fn description(&self) -> &'static str {
        &crate::prompts::prompts().todo.list_description
    }

    fn replay(&self) -> ReplayPolicy {
        ReplayPolicy::Safe
    }

    fn execute<'a>(&'a self, _args: Self::Args, ctx: &'a ToolContext) -> BoxFuture<'a, Result<TypedToolOutput<Self::Details>, ToolError>> {
        Box::pin(async move {
            let g = read_todos(&self.0, ctx).await?;
            Ok(TypedToolOutput::ok_with(todo_text(&g), TodoDetails { count: g.len() }))
        })
    }
}

/// todo_add, todo_update and todo_list over one shared graph / durable store.
pub fn todo_tools(graph: Arc<Mutex<Vec<Todo>>>) -> Vec<Box<dyn Tool>> {
    vec![
        Box::new(TypedToolAdapter(TodoAdd(graph.clone()))),
        Box::new(TypedToolAdapter(TodoUpdate(graph.clone()))),
        Box::new(TypedToolAdapter(TodoList(graph))),
    ]
}

#[derive(Clone)]
pub struct TodoExtension {
    fallback: Arc<Mutex<Vec<Todo>>>,
    expose_tools: bool,
}

impl Default for TodoExtension {
    fn default() -> Self {
        Self {
            fallback: Default::default(),
            expose_tools: true,
        }
    }
}

impl TodoExtension {
    pub fn without_global_tools(mut self) -> Self {
        self.expose_tools = false;
        self
    }
}

impl Extension for TodoExtension {
    fn name(&self) -> &str {
        "todo"
    }

    fn tools(&self) -> Vec<Box<dyn Tool>> {
        if self.expose_tools { todo_tools(self.fallback.clone()) } else { vec![] }
    }
}
