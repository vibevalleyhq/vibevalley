use std::path::Path;
use std::sync::Arc;

use serde::de::DeserializeOwned;
use serde_json::{Value, json};
use vibevalley_kit::sync::Snapshot;
use vibevalley_mcp::{ToolCallResult, ToolDef};
use vibevalley_protocol::{Agent, Session};

use super::registry::{Route, ToolRegistry, Who, Words};
use super::replies::{render, replies};
use super::{catalog, external, toolset};
use crate::BoxFuture;
use crate::agent::mcp::{
    HelperRunMode, McpResourceContentWire, McpResourceTemplateWire, McpResourceWire, ResourceReader, ToolDispatchPort, ToolSpecWire, tool_allowed_in_mode,
};

vibevalley_kit::mirror_enum!(
    fn to_helper_run_mode(crate::agent::runtime::RunMode) -> HelperRunMode {
        Execution, Drafting, ReadOnlyAnswer, ReadOnlyReview, ReadOnlyCollaborator
    }
);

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
}

impl ToolRegistry {
    pub fn helper_tools_wire(&self) -> Vec<ToolSpecWire> {
        self.helper_tools_for(None)
    }

    pub fn helper_tools_for(&self, session: Option<&Session>) -> Vec<ToolSpecWire> {
        self.collect_helper_tools(session, None)
    }

    pub fn helper_tools_for_mode(&self, session: Option<&Session>, mode: HelperRunMode) -> Vec<ToolSpecWire> {
        self.collect_helper_tools(session, Some(mode))
    }

    fn collect_helper_tools(&self, session: Option<&Session>, mode: Option<HelperRunMode>) -> Vec<ToolSpecWire> {
        let profile = session.and_then(|s| s.profile.as_deref()).and_then(|id| self.profile.agent(id));
        let include_extras = matches!(mode, Some(HelperRunMode::ReadOnlyReview | HelperRunMode::ReadOnlyCollaborator));
        helper_candidates(include_extras)
            .filter(|t| toolset::allows(profile.as_ref(), &t.words.op, &t.words.name, toolset::Role::Helper))
            .filter(|t| mode.is_none_or(|m| tool_allowed_in_mode(&t.words.name, m)))
            .map(|t| ToolSpecWire {
                name: t.words.name,
                description: t.words.description,
                parameters_json: t.words.parameters.to_string(),
            })
            .collect()
    }

    pub(super) async fn session_mode(&self, session: &Session) -> HelperRunMode {
        let item = self.ctx.service.issue_for_session(&session.id).await.ok().flatten();
        to_helper_run_mode(self.runtime.session_engine().helper_mode(session, item.as_ref()).await)
    }

    pub(super) async fn call_helper(&self, session: Session, name: &str, args_json: &str) -> Result<String, String> {
        let r = &replies().dispatch;
        let mode = self.session_mode(&session).await;
        if !tool_allowed_in_mode(name, mode) {
            return Err(render(&r.read_only_mode, &[("mode", mode.label_zh()), ("name", name)]));
        }
        match helper_candidates(true).find(|t| t.words.name == name) {
            Some(t) => t.run(self, &Who::Helper(Box::new(session)), args_json).await,
            None => Err(render(&r.unknown_tool, &[("name", name)])),
        }
    }

    pub(super) async fn call_readonly_issue_tool(&self, name: &str, args_json: &str) -> Result<String, String> {
        let r = &replies().dispatch;
        if !matches!(name, "issue_list" | "issue_get") {
            return Err(r.unknown_caller.clone());
        }
        match helper().into_iter().find(|t| t.words.name == name) {
            Some(t) => t.run(self, &Who::Orchestrator(Route::default()), args_json).await,
            None => Err(render(&r.unknown_tool, &[("name", name)])),
        }
    }
}

impl ToolDispatchPort for ToolRegistry {
    fn helper_tools(&self) -> Vec<ToolSpecWire> {
        self.helper_tools_wire()
    }

    fn helper_tools_for(&self, session: Option<&Session>) -> Vec<ToolSpecWire> {
        ToolRegistry::helper_tools_for(self, session)
    }

    fn helper_tools_for_mode(&self, session: Option<&Session>, mode: HelperRunMode) -> Vec<ToolSpecWire> {
        ToolRegistry::helper_tools_for_mode(self, session, mode)
    }

    fn external_tools(&self) -> Vec<ToolDef> {
        external::external_tool_definitions()
    }

    fn is_external_tool(&self, name: &str) -> bool {
        external::is_external_tool(name)
    }

    fn call_external_async<'a>(
        &'a self,
        server_home: Option<&'a Path>,
        name: &'a str,
        args_json: &'a str,
        caller_hint: Option<&'a str>,
    ) -> BoxFuture<'a, ToolCallResult> {
        Box::pin(external::call_external_tool(self, server_home, name, args_json, caller_hint))
    }

    fn session_for_token<'a>(&'a self, token: &'a str) -> BoxFuture<'a, Option<Session>> {
        Box::pin(self.session_for_token(token))
    }

    fn session_mode_async<'a>(&'a self, session: &'a Session) -> BoxFuture<'a, HelperRunMode> {
        Box::pin(self.session_mode(session))
    }

    fn call_helper_async<'a>(&'a self, session: Session, name: &'a str, args_json: &'a str) -> BoxFuture<'a, Result<String, String>> {
        Box::pin(self.call_helper(session, name, args_json))
    }

    fn call_readonly_issue_tool_async<'a>(&'a self, name: &'a str, args_json: &'a str) -> BoxFuture<'a, Result<String, String>> {
        Box::pin(self.call_readonly_issue_tool(name, args_json))
    }

    fn list_resources_async<'a>(&'a self) -> BoxFuture<'a, Vec<McpResourceWire>> {
        Box::pin(self.resource.list_mcp_resources())
    }

    fn list_resource_templates(&self) -> Vec<McpResourceTemplateWire> {
        self.resource.list_mcp_resource_templates()
    }

    fn read_resource_async<'a>(&'a self, session: Option<Session>, uri: &'a str) -> BoxFuture<'a, Result<McpResourceContentWire, String>> {
        Box::pin(async move {
            let reader = match session.as_ref() {
                Some(s) if s.is_orchestrator() => ResourceReader::Orchestrator,
                Some(s) => ResourceReader::Helper(s),
                None => ResourceReader::LocalReadOnly,
            };
            self.resource.read_mcp(reader, uri, Some(&self.storage)).await
        })
    }
}

pub(super) fn parse_args<T: DeserializeOwned>(schema: &Value, raw_json: &str) -> Result<T, String> {
    let raw: Value = serde_json::from_str(raw_json).unwrap_or_else(|_| json!({}));
    let lenient = coerce(schema, schema, &raw);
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

pub(super) type Run = for<'a> fn(&'a ToolRegistry, &'a Who, &'a Words, &'a str) -> BoxFuture<'a, Result<String, String>>;

#[derive(Clone)]
pub struct Tool {
    pub words: Words,
    run: Run,
}

impl Tool {
    pub(super) fn new(words: Words, run: Run) -> Self {
        Self { words, run }
    }

    pub(super) async fn run(&self, tools: &ToolRegistry, who: &Who, raw_json: &str) -> Result<String, String> {
        let profile = match who {
            Who::Orchestrator(route) if !route.agent.is_empty() => tools.profile.agent(&route.agent),
            Who::Orchestrator(_) => None,
            Who::Helper(session) => session.profile.as_deref().and_then(|id| tools.profile.agent(id)),
        };
        let role = toolset::Role::from_who(who);
        if !toolset::allows(profile.as_ref(), &self.words.op, &self.words.name, role) {
            return Err(toolset::denied_message(profile.as_ref(), &self.words.op, &self.words.name, role));
        }
        (self.run)(tools, who, &self.words, raw_json).await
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

impl vibevalley_agent::Tool for Held {
    fn spec(&self) -> vibevalley_agent::ToolSpec {
        vibevalley_agent::ToolSpec {
            name: self.tool.words.name.clone(),
            description: self.tool.words.description.clone(),
            parameters: self.tool.words.parameters.clone(),
        }
    }

    fn replay_safe(&self) -> bool {
        self.tool.replay_safe()
    }

    fn execute<'a>(&'a self, args: &'a Value) -> vibevalley_oar::BoxFuture<'a, vibevalley_agent::ToolOutput> {
        let tool = self.tool.clone();
        let tools = self.tools.clone();
        let route = (**self.route.load()).clone();
        let raw_json = args.to_string();
        Box::pin(async move {
            match tool.run(&tools, &Who::Orchestrator(route), &raw_json).await {
                Ok(text) => vibevalley_agent::ToolOutput::ok(text),
                Err(why) => vibevalley_agent::ToolOutput::error(why),
            }
        })
    }
}

pub fn held(tools: &Arc<ToolRegistry>, route: &Arc<Snapshot<Route>>) -> Vec<Box<dyn vibevalley_agent::Tool>> {
    held_for(tools, route, None)
}

pub fn held_for(tools: &Arc<ToolRegistry>, route: &Arc<Snapshot<Route>>, agent: Option<&Agent>) -> Vec<Box<dyn vibevalley_agent::Tool>> {
    orchestrator()
        .into_iter()
        .filter(|t| toolset::allows(agent, &t.words.op, &t.words.name, toolset::Role::Orchestrator))
        .map(|tool| {
            Box::new(Held {
                tool,
                tools: tools.clone(),
                route: route.clone(),
            }) as Box<dyn vibevalley_agent::Tool>
        })
        .collect()
}
