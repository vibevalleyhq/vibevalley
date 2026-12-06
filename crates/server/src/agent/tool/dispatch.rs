use std::path::Path;
use std::sync::Arc;

use serde::de::DeserializeOwned;
use serde_json::{Value, json};
use v_core::sync::Snapshot;
use v_oar::mcp::{ToolCallResult, ToolDef};
use vibevalley_protocol::{Agent, ExecutionPolicy, Session, SessionController, SessionPermissionMode};

use super::registry::{Route, ToolRegistry, Who, Words};
use super::replies::{render, replies};
use super::resource::{McpResourceContentWire, McpResourceTemplateWire, McpResourceWire, ResourceReader};
use super::{catalog, external, toolset};
use crate::BoxFuture;
use crate::agent::runtime::RunMode;

pub fn run_mode_label_zh(mode: RunMode) -> &'static str {
    let p = &crate::agent::profile::prompts::runtime_prompts().mcp;
    match mode {
        RunMode::Execution => &p.mode_execution,
        RunMode::Drafting => &p.mode_drafting,
        RunMode::ReadOnlyAnswer => &p.mode_read_only_answer,
        RunMode::ReadOnlyReview => &p.mode_read_only_review,
        RunMode::ReadOnlyCollaborator => &p.mode_read_only_collaborator,
    }
}

/// Authenticated MCP caller resolved once at the gateway boundary.
pub enum ResolvedCaller {
    Anonymous { caller_hint: Option<String> },
    Session { session: Box<Session>, mode: RunMode },
}

/// Returns whether MCP tool `name` is a strictly read-only inspection tool.
pub fn is_readonly_tool(name: &str) -> bool {
    matches!(
        name,
        "resource_read"
            | "channel_message_list"
            | "channel_unread_list"
            | "session_list"
            | "memory_search"
            | "issue_list"
            | "issue_get"
            | "note_list"
            | "note_get"
            | "note_content_get"
            | "note_type_list"
            | "note_type_read"
            | "note_link_list"
            | "entity_link_list"
            | "note_doc_view"
            | "note_base_view"
            | "note_file_list"
            | "note_file_get"
            | "note_suggestion_list"
            | "library_item_list"
            | "media_job_get"
            | "media_job_list"
    )
}

/// Returns whether `session` is a user-controlled workspace session running in ReadOnly (Plan) mode.
pub fn is_readonly_workspace_session(session: &Session) -> bool {
    session.controller == SessionController::User
        && matches!(
            session.policy,
            ExecutionPolicy::DirectCwd {
                permission_mode: SessionPermissionMode::ReadOnly,
                ..
            }
        )
}

/// Returns whether MCP tool `name` is exposed and callable in `mode`.
pub fn tool_allowed_in_mode(name: &str, mode: RunMode) -> bool {
    let readonly = is_readonly_tool(name);
    match mode {
        RunMode::Execution => !matches!(name, "issue_diff_get" | "issue_review"),
        RunMode::Drafting => readonly,
        RunMode::ReadOnlyAnswer => readonly || name == "issue_report",
        RunMode::ReadOnlyReview => readonly || matches!(name, "issue_diff_get" | "issue_review" | "issue_report"),
        RunMode::ReadOnlyCollaborator => readonly || matches!(name, "issue_diff_get" | "channel_message_send" | "issue_report"),
    }
}

<<<<<<< HEAD
fn helper_candidates(include_review_extras: bool) -> impl Iterator<Item = &'static Tool> {
    let extras: &'static [&'static Tool] = if include_review_extras { catalog::review_extra_tools() } else { &[] };
    catalog::helper_tools_slice().iter().chain(extras.iter().copied())
||||||| parent of efb005f53 (Unify MCP Principal, remove LocalReadOnly spoofing, and enforce ReadOnly workspace policy)
fn helper_candidates(include_review_extras: bool) -> impl Iterator<Item = Tool> {
    let extras = if include_review_extras {
        orchestrator()
            .into_iter()
            .filter(|t| matches!(t.words.name.as_str(), "issue_diff_get" | "issue_review"))
            .collect()
    } else {
        Vec::new()
    };
    helper().into_iter().chain(extras)
=======
/// Returns whether MCP tool `name` is permitted for `session` in `mode`, honoring
/// workspace `SessionPermissionMode::ReadOnly` as well as issue `RunMode`.
pub fn tool_allowed_for_session(session: &Session, name: &str, mode: RunMode) -> bool {
    if is_readonly_workspace_session(session) {
        return is_readonly_tool(name);
    }
    tool_allowed_in_mode(name, mode)
}

fn helper_candidates(include_review_extras: bool) -> impl Iterator<Item = Tool> {
    let extras = if include_review_extras {
        orchestrator()
            .into_iter()
            .filter(|t| matches!(t.words.name.as_str(), "issue_diff_get" | "issue_review"))
            .collect()
    } else {
        Vec::new()
    };
    helper().into_iter().chain(extras)
>>>>>>> efb005f53 (Unify MCP Principal, remove LocalReadOnly spoofing, and enforce ReadOnly workspace policy)
}

impl ToolRegistry {
    pub fn helper_tool_defs(&self, session: Option<&Session>, mode: Option<RunMode>) -> Vec<ToolDef> {
        let profile = session.and_then(|s| s.profile.as_deref()).and_then(|id| self.profile.agent(id));
        let readonly_workspace = session.is_some_and(is_readonly_workspace_session);
        let include_extras = !readonly_workspace && matches!(mode, Some(RunMode::ReadOnlyReview | RunMode::ReadOnlyCollaborator));
        helper_candidates(include_extras)
            .filter(|t| toolset::allows(profile.as_ref(), &t.words.op, &t.words.name, toolset::Role::Helper))
            .filter(|t| match (session, mode) {
                (Some(s), Some(m)) => tool_allowed_for_session(s, &t.words.name, m),
                (Some(s), None) if is_readonly_workspace_session(s) => is_readonly_tool(&t.words.name),
                (_, Some(m)) => tool_allowed_in_mode(&t.words.name, m),
                (_, None) => true,
            })
            .map(|t| {
                let mut schema = t.words.parameters.clone();
                schema["type"] = json!("object");
                ToolDef {
                    name: t.words.name.clone(),
                    description: t.words.description.clone(),
                    input_schema: schema,
                }
            })
            .collect()
    }

    /// Resolves the authenticated MCP caller (anonymous or bearer-authenticated session + `RunMode`) once.
    pub async fn resolve_mcp_caller(&self, bearer_token: Option<&str>, caller_hint: Option<&str>) -> Option<ResolvedCaller> {
        let token = bearer_token.unwrap_or("");
        if token.is_empty() {
            return Some(ResolvedCaller::Anonymous {
                caller_hint: caller_hint.map(str::to_owned),
            });
        }
        let session = self.session_for_token(token).await?;
        let mode = self.session_mode(&session).await;
        Some(ResolvedCaller::Session {
            session: Box::new(session),
            mode,
        })
    }

    pub fn external_tools(&self) -> Vec<ToolDef> {
        external::external_tool_definitions()
    }

    pub fn is_external_tool(&self, name: &str) -> bool {
        external::is_external_tool(name)
    }

    pub async fn call_external(&self, server_home: Option<&Path>, name: &str, args_json: &str, caller_hint: Option<&str>) -> ToolCallResult {
        external::call_external_tool(self, server_home, name, args_json, caller_hint).await
    }

    pub async fn session_mode(&self, session: &Session) -> RunMode {
        let item = self.ctx.service.issue_for_session(&session.id).await.ok().flatten();
        self.runtime.session_engine().helper_mode(session, item.as_ref()).await
    }

    pub async fn call_helper(&self, session: Session, name: &str, args: &Value) -> Result<String, String> {
        let mode = self.session_mode(&session).await;
        self.call_helper_with_mode(session, mode, name, args).await
    }

    pub async fn call_helper_with_mode(&self, session: Session, mode: RunMode, name: &str, args: &Value) -> Result<String, String> {
        let r = &replies().dispatch;
        if !tool_allowed_for_session(&session, name, mode) {
            let label = if is_readonly_workspace_session(&session) {
                run_mode_label_zh(RunMode::Drafting)
            } else {
                run_mode_label_zh(mode)
            };
            return Err(render(&r.read_only_mode, &[("mode", label), ("name", name)]));
        }
        match catalog::helper_tool_by_name(name) {
            Some(t) => t.run(self, &Who::helper(session, mode), args).await,
            None => Err(render(&r.unknown_tool, &[("name", name)])),
        }
    }

    pub async fn call_readonly_issue_tool(&self, name: &str, args: &Value) -> Result<String, String> {
        let r = &replies().dispatch;
        if !matches!(name, "issue_list" | "issue_get") {
            return Err(r.unknown_caller.clone());
        }
        match catalog::helper_tool_by_name(name) {
            Some(t) => t.run(self, &Who::LocalReadOnly, args).await,
            None => Err(render(&r.unknown_tool, &[("name", name)])),
        }
    }

    pub async fn list_mcp_resources(&self) -> Vec<McpResourceWire> {
        self.resource.list_mcp_resources().await
    }

    pub fn list_mcp_resource_templates(&self) -> Vec<McpResourceTemplateWire> {
        self.resource.list_mcp_resource_templates()
    }

    pub async fn read_mcp_resource(&self, session: Option<Session>, uri: &str) -> Result<McpResourceContentWire, String> {
        let reader = match session.as_ref() {
            Some(s) if s.is_orchestrator() => ResourceReader::Orchestrator,
            Some(s) => ResourceReader::Helper(s),
            None => ResourceReader::LocalReadOnly,
        };
        self.resource.read_mcp(reader, uri, Some(&self.storage)).await
    }
}

pub(super) fn parse_args<T: DeserializeOwned>(schema: &Value, raw: &Value) -> Result<T, String> {
    let lenient = coerce(schema, schema, raw);
    serde_json::from_value(lenient).map_err(|e| render(&replies().dispatch.invalid_args, &[("err", &e.to_string())]))
}

fn resolve_schema<'a>(root: &'a Value, mut schema: &'a Value) -> &'a Value {
    for _ in 0..4 {
        if let Some(ref_path) = schema.get("$ref").and_then(Value::as_str)
            && let Some(name) = ref_path.strip_prefix("#/$defs/")
            && let Some(target) = root.get("$defs").and_then(|d| d.get(name))
        {
            schema = target;
            continue;
        }
        if let Some(variants) = schema.get("anyOf").or_else(|| schema.get("oneOf")).and_then(Value::as_array) {
            let non_null: Vec<&Value> = variants.iter().filter(|v| v.get("type").and_then(Value::as_str) != Some("null")).collect();
            if non_null.len() == 1 {
                schema = non_null[0];
                continue;
            }
        }
        break;
    }
    schema
}

fn schema_kind(schema: &Value) -> &str {
    match schema.get("type") {
        Some(Value::String(s)) => s.as_str(),
        Some(Value::Array(arr)) => arr.iter().filter_map(Value::as_str).find(|&s| s != "null").unwrap_or(""),
        _ => "",
    }
}

fn coerce(root: &Value, schema: &Value, v: &Value) -> Value {
    let schema = resolve_schema(root, schema);
    let kind = schema_kind(schema);
    match (kind, v) {
        ("object", Value::Object(o)) => {
            let props = schema.get("properties").and_then(Value::as_object);
            let allow_extra = props.is_none() || schema.get("additionalProperties").is_some_and(|a| !matches!(a, Value::Bool(false)));
            let mut out = serde_json::Map::new();
            for (k, x) in o {
                if x.is_null() {
                    continue;
                }
                match props.and_then(|p| p.get(k)) {
                    Some(s) => {
                        out.insert(k.clone(), coerce(root, s, x));
                    }
                    None if allow_extra => {
                        out.insert(k.clone(), x.clone());
                    }
                    None => {}
                }
            }
            Value::Object(out)
        }
        ("array", Value::Array(a)) => Value::Array(a.iter().map(|x| coerce(root, &schema["items"], x)).collect()),
        ("integer", Value::String(s)) => s.trim().parse::<i64>().map(Value::from).unwrap_or_else(|_| v.clone()),
        ("integer", Value::Number(n)) if n.as_i64().is_none() => n.as_f64().map(|f| json!(f.trunc() as i64)).unwrap_or_else(|| v.clone()),
        ("number", Value::String(s)) => s
            .trim()
            .parse::<f64>()
            .ok()
            .and_then(|f| serde_json::Number::from_f64(f).map(Value::Number))
            .unwrap_or_else(|| v.clone()),
        ("boolean", Value::String(s)) => match s.trim() {
            "true" => json!(true),
            "false" => json!(false),
            _ => v.clone(),
        },
        ("string", Value::Number(n)) => json!(n.to_string()),
        _ => v.clone(),
    }
}

pub(super) type Run = for<'a> fn(&'a ToolRegistry, &'a Who, &'a Words, &'a Value) -> BoxFuture<'a, Result<String, String>>;

#[derive(Clone)]
pub struct Tool {
    pub words: Words,
    run: Run,
}

impl Tool {
    pub(super) fn new(words: Words, run: Run) -> Self {
        Self { words, run }
    }

    pub(super) async fn run(&self, tools: &ToolRegistry, who: &Who, args: &Value) -> Result<String, String> {
        let profile = match who {
            Who::Orchestrator(route) if !route.agent.is_empty() => tools.profile.agent(&route.agent),
            Who::Orchestrator(_) | Who::LocalReadOnly => None,
            Who::Helper { session, .. } => session.profile.as_deref().and_then(|id| tools.profile.agent(id)),
        };
        let role = toolset::Role::from_who(who);
        if !toolset::allows(profile.as_ref(), &self.words.op, &self.words.name, role) {
            return Err(toolset::denied_message(profile.as_ref(), &self.words.op, &self.words.name, role));
        }
        (self.run)(tools, who, &self.words, args).await
    }

    pub fn replay_safe(&self) -> bool {
        let op = self.words.op.as_str();
        op.ends_with(".list") || op.ends_with(".get") || op.ends_with(".read") || op.ends_with(".view") || op == "memory.search"
    }
}

pub fn orchestrator() -> Vec<Tool> {
    catalog::orchestrator_tools()
}

pub fn helper() -> Vec<Tool> {
    catalog::helper_tools()
}

pub fn unrun() -> Vec<String> {
    Vec::new()
}

pub struct Held {
    pub tool: Tool,
    pub tools: Arc<ToolRegistry>,
    pub route: Arc<Snapshot<Route>>,
}

impl v_agent::Tool for Held {
    fn spec(&self) -> v_agent::ToolSpec {
        v_agent::ToolSpec {
            name: self.tool.words.name.clone(),
            description: self.tool.words.description.clone(),
            parameters: self.tool.words.parameters.clone(),
        }
    }

    fn replay_safe(&self) -> bool {
        self.tool.replay_safe()
    }

    fn execute<'a>(&'a self, args: &'a Value) -> v_oar::BoxFuture<'a, v_agent::ToolOutput> {
        let tool = self.tool.clone();
        let tools = self.tools.clone();
        let route = (**self.route.load()).clone();
        Box::pin(async move {
            match tool.run(&tools, &Who::Orchestrator(route), args).await {
                Ok(text) => v_agent::ToolOutput::ok(text),
                Err(why) => v_agent::ToolOutput::error(why),
            }
        })
    }
}

pub fn held(tools: &Arc<ToolRegistry>, route: &Arc<Snapshot<Route>>) -> Vec<Box<dyn v_agent::Tool>> {
    held_for(tools, route, None)
}

pub fn held_for(tools: &Arc<ToolRegistry>, route: &Arc<Snapshot<Route>>, agent: Option<&Agent>) -> Vec<Box<dyn v_agent::Tool>> {
    orchestrator()
        .into_iter()
        .filter(|t| toolset::allows(agent, &t.words.op, &t.words.name, toolset::Role::Orchestrator))
        .map(|tool| {
            Box::new(Held {
                tool,
                tools: tools.clone(),
                route: route.clone(),
            }) as Box<dyn v_agent::Tool>
        })
        .collect()
}
