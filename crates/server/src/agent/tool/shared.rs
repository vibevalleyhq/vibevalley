//! Shared input decoders, common tool argument shapes, and single-source domain
//! execution helpers reused across built-in agent tools and external `/mcp` tools.

use std::path::PathBuf;

use schemars::JsonSchema;
use serde::{Deserialize, Deserializer, Serialize};
use serde_json::{Value, json};
use vibevalley_core::{CanonicalLink, SliceMask, reject_hard_blocker_relation_name};
use vibevalley_note::canvas::{parse_board_json, render_meeting_minutes_markdown, summarize_canvas};
use vibevalley_note::collab::CommitMeta;
use vibevalley_note::doc::{DocDocument, blocks_to_markdown, markdown_to_blocks, parse_doc_document, serialize_doc_document};
use vibevalley_protocol::{
    AcceptancePreset, ActorRef, ApiError, BaseColumnMutateRequest, BaseCreateRequest, BaseCreateResult, BaseRowMutateRequest, BaseRunAgentColumnRequest,
    BaseRunAgentColumnResult, BaseUpsertRowRequest, BaseViewMutateRequest, BaseViewRequest, BaseViewSnapshot, DocView, EntityKind, EntityLink,
    EntityLinkListRequest, EntityLinkListResult, EntityRef, IssueRequest, IssueStatus, IssueUpdate, IssueUpdateInput, JsNumber, LinkOrigin, Note,
    NoteAssetImportRequest, NoteAssetImportResult, NoteCanvasAddStickyRequest, NoteCanvasAllocateFrameRequest, NoteCanvasApplyTemplateRequest,
    NoteCanvasApplyTemplateResult, NoteCanvasDrawFlowchartRequest, NoteCanvasFrameResult, NoteCanvasMeetingWrapUpRequest, NoteCanvasMeetingWrapUpResult,
    NoteCanvasMutationResult, NoteCanvasPinImageRequest, NoteCanvasWrapUpIssue, NoteCard, NoteCoverSetRequest, NoteDocAppendBlockRequest, NoteFileGetRequest,
    NoteFileListRequest, NoteFileWriteRequest, NoteFileWriteResult, NoteListRequest, NoteRequest, NoteSuggestionCreateInput, NoteType, Priority, RelationKind,
    RepoHealthStatus, Session, SuggestionChange,
};

use super::registry::{Route, ToolRegistry, Who};
use crate::agent::profile::text;
use crate::issue::NewIssue;
use crate::note::{ExecutedAgentCellOutcome, Maker, Manager as NoteManager};

pub(super) const DEFAULT_MCP_ORIGIN: &str = "agent:mcp";
pub(super) const PRIORITIES: &str = include_str!("../../../assets/tools/priorities.txt");

/// Recursively strips redundant `$schema` and Rust struct `title` keys to keep
/// upfront MCP JSON Schemas concise without dropping types, enums, or descriptions.
fn slim_schema(value: &mut Value) {
    match value {
        Value::Object(map) => {
            map.remove("$schema");
            map.remove("title");
            for (k, v) in map.iter_mut() {
                if k == "properties" {
                    if let Value::Object(props) = v {
                        for prop_schema in props.values_mut() {
                            slim_schema(prop_schema);
                        }
                    }
                } else {
                    slim_schema(v);
                }
            }
        }
        Value::Array(items) => {
            for item in items {
                slim_schema(item);
            }
        }
        _ => {}
    }
}

/// Derives a compact JSON Schema object for an MCP tool's input type `T`.
pub(super) fn mcp_input_schema<T: JsonSchema>() -> serde_json::Value {
    let mut value = schemars::schema_for!(T).to_value();
    slim_schema(&mut value);
    value
}

fn schema_placeholder<'a>(root: &'a Value, mut schema: &'a Value, depth: u8) -> Value {
    if depth >= 3 {
        return json!("...");
    }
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
            if let Some(first) = non_null.first() {
                schema = first;
                continue;
            }
        }
        break;
    }
    if let Some(values) = schema.get("enum").and_then(Value::as_array)
        && let Some(first) = values.first()
    {
        return first.clone();
    }
    if let Some(const_val) = schema.get("const") {
        return const_val.clone();
    }
    let kind = match schema.get("type") {
        Some(Value::String(s)) => s.as_str(),
        Some(Value::Array(arr)) => arr.iter().filter_map(Value::as_str).find(|&s| s != "null").unwrap_or(""),
        _ => "",
    };
    match kind {
        "string" => json!("<string>"),
        "integer" => json!(1),
        "number" => json!(1.0),
        "boolean" => json!(true),
        "array" => match schema.get("items") {
            Some(item_schema) => json!([schema_placeholder(root, item_schema, depth + 1)]),
            None => json!([]),
        },
        "object" => {
            let mut obj = serde_json::Map::new();
            if let Some(props) = schema.get("properties").and_then(Value::as_object) {
                let required: Vec<&str> = schema
                    .get("required")
                    .and_then(Value::as_array)
                    .map(|arr| arr.iter().filter_map(Value::as_str).collect())
                    .unwrap_or_default();
                if !required.is_empty() {
                    for key in required {
                        if let Some(prop_schema) = props.get(key) {
                            obj.insert(key.to_owned(), schema_placeholder(root, prop_schema, depth + 1));
                        }
                    }
                } else {
                    for (key, prop_schema) in props.iter().take(2) {
                        obj.insert(key.clone(), schema_placeholder(root, prop_schema, depth + 1));
                    }
                }
            }
            Value::Object(obj)
        }
        _ => json!("<value>"),
    }
}

/// Builds a compact minimal valid JSON example object from a tool's JSON Schema for actionable error messages.
pub(super) fn minimal_example_from_schema(schema: &Value) -> Value {
    schema_placeholder(schema, schema, 0)
}

/// Unified caller identity across internal orchestrator, helper session, and external MCP tools.
#[derive(Clone, Copy)]
pub(super) enum ToolCaller<'a> {
    Orchestrator(&'a Route),
    Helper(&'a Session),
    ExternalMcp { origin: Option<&'a str> },
}

impl<'a> ToolCaller<'a> {
    pub(super) fn from_who(who: &'a Who) -> Self {
        match who {
            Who::Orchestrator(route) => Self::Orchestrator(route),
            Who::Helper { session, .. } => Self::Helper(session),
            Who::LocalReadOnly => Self::ExternalMcp {
                origin: Some("local:readonly"),
            },
        }
    }

    pub(super) fn external(origin: Option<&'a str>) -> Self {
        Self::ExternalMcp { origin }
    }

    pub(super) fn resolved_origin(&self) -> String {
        match self {
            Self::ExternalMcp { origin } => origin.map(str::trim).filter(|s| !s.is_empty()).unwrap_or(DEFAULT_MCP_ORIGIN).to_owned(),
            Self::Helper(me) => format!("session:{}", me.id),
            Self::Orchestrator(here) => format!("orchestrator:{}", here.agent),
        }
    }

    pub(super) fn maker(&self) -> Maker {
        match self {
            Self::Helper(me) => Maker {
                from: me.id.clone(),
                by: me.profile.clone().unwrap_or_default(),
                run: None,
            },
            Self::Orchestrator(here) => Maker {
                from: here.agent.clone(),
                by: here.agent.clone(),
                run: None,
            },
            Self::ExternalMcp { .. } => Maker {
                from: crate::channel::local_user_id(),
                by: self.resolved_origin(),
                run: None,
            },
        }
    }

    pub(super) fn actor(&self) -> String {
        match self {
            Self::Helper(me) => me.profile.clone().unwrap_or_default(),
            Self::Orchestrator(here) => here.agent.clone(),
            Self::ExternalMcp { .. } => self.resolved_origin(),
        }
    }

    pub(super) fn commit_meta(&self, tools: &ToolRegistry, summary: Option<String>) -> CommitMeta {
        let at = tools.ctx.now();
        match self {
            Self::Helper(me) => CommitMeta::session(&me.name, me.profile.as_deref().unwrap_or(""), &me.id, me.runs.max(1) as u32, summary, at),
            Self::Orchestrator(here) => CommitMeta {
                author: here.agent.clone(),
                agent: Some(here.agent.clone()),
                session_id: None,
                turn: None,
                origin: format!("orchestrator:{}", here.agent),
                summary,
                at,
            },
            Self::ExternalMcp { .. } => {
                let origin = self.resolved_origin();
                CommitMeta {
                    author: origin.clone(),
                    agent: Some("mcp".to_owned()),
                    session_id: None,
                    turn: None,
                    origin,
                    summary,
                    at,
                }
            }
        }
    }

    pub(super) fn format_err(&self, err: ApiError) -> String {
        match self {
            Self::ExternalMcp { .. } => format_api_error(&err),
            Self::Orchestrator(_) | Self::Helper(_) => err.message,
        }
    }

    pub(super) fn prepare_origin(&self, origin: &mut Option<String>) -> Maker {
        if matches!(self, Self::ExternalMcp { .. }) {
            let resolved = non_empty_trimmed(origin.take()).unwrap_or_else(|| self.resolved_origin());
            let maker = ToolCaller::external(Some(&resolved)).maker();
            *origin = Some(resolved);
            maker
        } else {
            self.maker()
        }
    }
}

struct LenientId(String);

impl<'de> Deserialize<'de> for LenientId {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        struct Visitor;
        impl serde::de::Visitor<'_> for Visitor {
            type Value = LenientId;

            fn expecting(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
                f.write_str("a string or integer id")
            }

            fn visit_str<E: serde::de::Error>(self, v: &str) -> Result<Self::Value, E> {
                Ok(LenientId(v.to_owned()))
            }

            fn visit_string<E: serde::de::Error>(self, v: String) -> Result<Self::Value, E> {
                Ok(LenientId(v))
            }

            fn visit_i64<E: serde::de::Error>(self, v: i64) -> Result<Self::Value, E> {
                Ok(LenientId(v.to_string()))
            }

            fn visit_u64<E: serde::de::Error>(self, v: u64) -> Result<Self::Value, E> {
                Ok(LenientId(v.to_string()))
            }
        }
        deserializer.deserialize_any(Visitor)
    }
}

pub(super) fn lenient_id<'de, D: Deserializer<'de>>(d: D) -> Result<String, D::Error> {
    Ok(LenientId::deserialize(d)?.0)
}

pub(super) fn opt_lenient_id<'de, D: Deserializer<'de>>(d: D) -> Result<Option<String>, D::Error> {
    Ok(Option::<LenientId>::deserialize(d)?.map(|x| x.0))
}

pub(super) fn opt_lenient_id_list<'de, D: Deserializer<'de>>(d: D) -> Result<Option<Vec<String>>, D::Error> {
    Ok(Option::<Vec<LenientId>>::deserialize(d)?.map(|items| items.into_iter().map(|x| x.0).collect()))
}

#[derive(Debug, Default, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct EmptyArgs {}

#[derive(Debug, Default, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct LooseIdArgs {
    #[serde(default, deserialize_with = "lenient_id")]
    #[schemars(required)]
    pub id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct RequiredIdArgs {
    /// Target resource id (or issue `#number` / number).
    #[serde(deserialize_with = "lenient_id")]
    pub id: String,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(untagged)]
pub(super) enum OneOrMany {
    One(String),
    Many(Vec<String>),
}

impl OneOrMany {
    pub(super) fn into_vec(self) -> Vec<String> {
        match self {
            Self::One(one) => vec![one],
            Self::Many(many) => many,
        }
    }
}

/// Common issue metadata fields shared across `issue_create`, `issue_update`, `vv_issue_create`, and `vv_issue_update`.
#[derive(Debug, Default, Clone, PartialEq, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct IssueFields {
    #[serde(default)]
    pub description: Option<String>,
    #[serde(default)]
    pub repo: Option<String>,
    #[serde(default)]
    pub agent: Option<String>,
    #[serde(default, deserialize_with = "opt_lenient_id")]
    pub parent: Option<String>,
    #[serde(default, deserialize_with = "opt_lenient_id_list")]
    pub blocked_by: Option<Vec<String>>,
    #[serde(default)]
    pub tags: Option<Vec<String>>,
    #[serde(default)]
    pub start_at: Option<JsNumber>,
    #[serde(default)]
    pub due_at: Option<JsNumber>,
    #[serde(default)]
    pub acceptance: Option<Vec<String>>,
    #[serde(default)]
    pub attachments: Option<Vec<String>>,
    #[serde(default)]
    pub owner: Option<ActorRef>,
}

impl IssueFields {
    pub(super) fn into_create_request(
        self,
        title: String,
        body_note_id: Option<String>,
        priority: Option<Priority>,
        acceptance_preset: Option<AcceptancePreset>,
    ) -> IssueRequest {
        IssueRequest {
            title,
            description: non_empty_trimmed(self.description),
            body_note_id: non_empty_trimmed(body_note_id),
            repo: non_empty_trimmed(self.repo),
            agent: non_empty_trimmed(self.agent),
            parent: non_empty_trimmed(self.parent).map(|p| issue_ref(&p)),
            blocked_by: self
                .blocked_by
                .map(|items| items.into_iter().map(|i| issue_ref(&i)).filter(|i| !i.is_empty()).collect()),
            tags: self.tags.filter(|t| !t.is_empty()),
            start_at: self.start_at,
            due_at: self.due_at,
            priority,
            acceptance: self.acceptance.filter(|c| !c.is_empty()),
            acceptance_preset,
            attachments: self.attachments.filter(|a| !a.is_empty()),
            owner: self.owner,
            ..Default::default()
        }
    }

    pub(super) fn into_update(self, title: Option<String>, priority: Option<Priority>, trim_strings: bool) -> IssueUpdate {
        let trim_opt = |v: Option<String>| if trim_strings { non_empty_trimmed(v) } else { v };
        IssueUpdate {
            title: trim_opt(title),
            description: self.description,
            repo: trim_opt(self.repo),
            agent: trim_opt(self.agent),
            owner: self.owner,
            parent: self.parent.map(|p| {
                let t = p.trim();
                if !trim_strings {
                    p
                } else if t.is_empty() {
                    String::new()
                } else {
                    issue_ref(t)
                }
            }),
            blocked_by: if trim_strings {
                self.blocked_by
                    .map(|items| items.into_iter().map(|i| issue_ref(&i)).filter(|i| !i.is_empty()).collect())
            } else {
                self.blocked_by
            },
            tags: self.tags,
            start_at: self.start_at,
            due_at: self.due_at,
            priority,
            acceptance: self.acceptance,
            attachments: self.attachments,
            ..Default::default()
        }
    }
}

pub(super) fn issue_update_input(id: String, upd: IssueUpdate) -> IssueUpdateInput {
    IssueUpdateInput {
        id,
        title: upd.title,
        description: upd.description,
        repo: upd.repo,
        agent: upd.agent,
        machine_id: upd.machine_id,
        priority: upd.priority,
        acceptance: upd.acceptance,
        deliver: upd.deliver,
        delivery_receipt: upd.delivery_receipt,
        before: upd.before,
        attachments: upd.attachments,
        parent: upd.parent,
        blocked_by: upd.blocked_by,
        tags: upd.tags,
        start_at: upd.start_at,
        due_at: upd.due_at,
        owner: upd.owner,
        relations: upd.relations,
    }
}

#[derive(Debug, Default, Clone, Copy, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct PageArgs {
    /// Maximum items to return (clamped to 1..=200).
    #[serde(default)]
    pub limit: Option<usize>,
    /// Zero-based item offset for pagination (default 0).
    #[serde(default)]
    pub offset: Option<usize>,
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub(super) struct PageMeta {
    pub total: usize,
    pub count: usize,
    pub offset: usize,
    pub limit: usize,
    pub has_more: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub next_offset: Option<usize>,
}

impl PageMeta {
    pub(super) fn to_envelope(&self, key: &str, items: impl Serialize) -> Value {
        json!({
            "total": self.total,
            "count": self.count,
            "offset": self.offset,
            "limit": self.limit,
            "hasMore": self.has_more,
            "nextOffset": self.next_offset,
            key: items,
        })
    }
}

/// Laravel-style length-aware slice pagination for MCP list tools.
pub(super) fn paginate_vec<T>(items: Vec<T>, page: PageArgs, default_limit: usize, max_limit: usize) -> (Vec<T>, PageMeta) {
    let total = items.len();
    let limit = page.limit.unwrap_or(default_limit).clamp(1, max_limit);
    let offset = page.offset.unwrap_or(0).min(total);
    let page_items: Vec<T> = items.into_iter().skip(offset).take(limit).collect();
    let count = page_items.len();
    let has_more = offset + count < total;
    let next_offset = has_more.then_some(offset + count);
    (
        page_items,
        PageMeta {
            total,
            count,
            offset,
            limit,
            has_more,
            next_offset,
        },
    )
}

#[derive(Debug, Default, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct NoteListArgs {
    #[serde(default, alias = "type")]
    pub note_type: Option<NoteType>,
    #[serde(default)]
    pub channel: Option<String>,
    #[serde(default, deserialize_with = "opt_lenient_id")]
    pub issue: Option<String>,
    #[serde(default)]
    pub parent_id: Option<String>,
    #[serde(flatten)]
    pub page: PageArgs,
}

#[derive(Debug, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct EntityLinkCreateArgs {
    pub source_kind: EntityKind,
    #[serde(deserialize_with = "lenient_id")]
    pub source_id: String,
    pub kind: String,
    pub target_kind: EntityKind,
    #[serde(deserialize_with = "lenient_id")]
    pub target_id: String,
    pub reason: String,
}

/// A string argument given and not blank.
pub(super) fn given(s: &Option<String>) -> Option<&str> {
    s.as_deref().map(str::trim).filter(|s| !s.is_empty())
}

pub(super) fn non_empty_trimmed(raw: Option<String>) -> Option<String> {
    raw.and_then(|s| {
        let t = s.trim();
        (!t.is_empty()).then(|| t.to_owned())
    })
}

pub(super) fn require_non_empty(tool_name: &str, field: &str, raw: &str) -> Result<String, String> {
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        Err(format!("{tool_name} requires a non-empty {field}"))
    } else {
        Ok(trimmed.to_owned())
    }
}

pub(super) fn issue_ref(raw: &str) -> String {
    let trimmed = raw.trim();
    if let Some(rest) = trimmed.strip_prefix('#')
        && !rest.is_empty()
        && rest.bytes().all(|b| b.is_ascii_digit())
    {
        return rest.to_owned();
    }
    trimmed.to_owned()
}

pub(super) fn parse_status(raw: &str) -> Result<IssueStatus, String> {
    text::status_named(raw).ok_or_else(|| format!("Expected one of: {}", text::STATUS_WORDS))
}

pub(super) fn parse_status_opt(raw: &Option<String>) -> Result<Option<IssueStatus>, String> {
    given(raw).map(parse_status).transpose()
}

pub(super) fn parse_priority_opt(raw: &Option<String>) -> Result<Option<Priority>, String> {
    given(raw).map(|p| text::priority_named(p).ok_or_else(|| PRIORITIES.to_owned())).transpose()
}

pub(super) fn repo_health_str(status: RepoHealthStatus) -> &'static str {
    match status {
        RepoHealthStatus::OnTrack => "on_track",
        RepoHealthStatus::AtRisk => "at_risk",
        RepoHealthStatus::OffTrack => "off_track",
    }
}

pub(super) fn format_api_error(err: &ApiError) -> String {
    format!("{}: {} (bizCode {})", err.biz_code.name(), err.message, err.biz_code.code())
}

/// Result helpers turning [`ApiError`] into tool-facing error strings without repeating `.map_err(...)`.
pub(super) trait ToolApiExt<T> {
    fn tool_msg(self) -> Result<T, String>;
    fn tool_api(self) -> Result<T, String>;
    fn for_caller(self, caller: &ToolCaller<'_>) -> Result<T, String>;
}

impl<T> ToolApiExt<T> for Result<T, ApiError> {
    fn tool_msg(self) -> Result<T, String> {
        self.map_err(|e| e.message)
    }

    fn tool_api(self) -> Result<T, String> {
        self.map_err(|e| format_api_error(&e))
    }

    fn for_caller(self, caller: &ToolCaller<'_>) -> Result<T, String> {
        self.map_err(|e| caller.format_err(e))
    }
}

/// Result helpers turning `Display` errors into tool-facing error strings.
pub(super) trait ToolDisplayExt<T> {
    fn str_err(self) -> Result<T, String>;
    fn tool_ctx(self, prefix: impl std::fmt::Display) -> Result<T, String>;
}

impl<T, E: std::fmt::Display> ToolDisplayExt<T> for Result<T, E> {
    fn str_err(self) -> Result<T, String> {
        self.map_err(|e| e.to_string())
    }

    fn tool_ctx(self, prefix: impl std::fmt::Display) -> Result<T, String> {
        self.map_err(|e| format!("{prefix}: {e}"))
    }
}

pub(super) fn json_string<T: Serialize>(v: &T) -> Result<String, String> {
    serde_json::to_string(v).str_err()
}

pub(super) fn serialize_markdown_doc(markdown: &str) -> Result<String, String> {
    let doc = DocDocument {
        version: 1,
        blocks: markdown_to_blocks(markdown),
    };
    serialize_doc_document(&doc)
}

/// Diverts an external agent's issue description edit into a reviewable `note_suggestion` on `body_note_id`.
pub(super) async fn divert_issue_body_suggestion(tools: &ToolRegistry, issue_id: &str, author: &str, markdown: &str) -> Result<bool, String> {
    let Ok(current) = tools.issue.get(issue_id).await else {
        return Ok(false);
    };
    let existing_note = tools.note.get(&current.body_note_id).await.tool_api()?;
    let proposed_json = serialize_markdown_doc(markdown)?;
    tools
        .note
        .create_suggestion(
            author,
            &NoteSuggestionCreateInput {
                id: current.body_note_id,
                path: "structure/doc.json".to_owned(),
                base_rev: existing_note.seq,
                base_hash: None,
                change: SuggestionChange {
                    content: Some(proposed_json),
                    patch: None,
                    target: None,
                    delete: None,
                    summary: Some("Proposed update to issue body".to_owned()),
                },
                cursor_start: None,
                cursor_end: None,
                start_offset: None,
                end_offset: None,
            },
        )
        .await
        .tool_api()?;
    Ok(true)
}

pub(super) async fn resolve_entity_ref(tools: &ToolRegistry, kind: EntityKind, raw_id: &str) -> Result<EntityRef, String> {
    let trimmed = raw_id.trim();
    if trimmed.is_empty() {
        return Err("entityId must not be empty".to_owned());
    }
    let resolved = if kind == EntityKind::Issue {
        match tools.issue(trimmed).await {
            Ok(issue) => issue.id,
            Err(_) => issue_ref(trimmed),
        }
    } else {
        trimmed.to_owned()
    };
    Ok(EntityRef::from_parts(kind, resolved))
}

pub(super) fn parse_relation_kind(raw: &str) -> Result<RelationKind, String> {
    let clean = raw.trim().to_ascii_lowercase().replace('-', "_");
    reject_hard_blocker_relation_name(&clean).str_err()?;
    serde_json::from_value::<RelationKind>(serde_json::Value::String(clean)).map_err(|_| format!("unsupported relation kind `{}`", raw.trim()))
}

pub(super) async fn list_entity_links(tools: &ToolRegistry, mut req: EntityLinkListRequest) -> Result<EntityLinkListResult, String> {
    let resolved = resolve_entity_ref(tools, req.entity_kind, &req.entity_id).await?;
    req.entity_id = resolved.id().to_owned();
    tools.ctx.service.link.list_for_entity(&req).await.str_err()
}

pub(super) async fn upsert_entity_link(tools: &ToolRegistry, args: EntityLinkCreateArgs, created_by: &str) -> Result<EntityLink, String> {
    let rel = parse_relation_kind(&args.kind)?;
    let source = resolve_entity_ref(tools, args.source_kind, &args.source_id).await?;
    let target = resolve_entity_ref(tools, args.target_kind, &args.target_id).await?;
    let canon = CanonicalLink::from_wire(source, rel, target, LinkOrigin::Agent, Some(args.reason), created_by, tools.ctx.now()).str_err()?;
    let link = tools.ctx.service.link.upsert(&canon).await.str_err()?;
    tools.ctx.mark_dirty(SliceMask::BOARD | SliceMask::COLLAB);
    Ok(link)
}

pub(super) async fn delete_entity_link(
    tools: &ToolRegistry,
    source_kind: EntityKind,
    source_id: &str,
    kind: RelationKind,
    target_kind: EntityKind,
    target_id: &str,
) -> Result<(), String> {
    let source = resolve_entity_ref(tools, source_kind, source_id).await?;
    let target = resolve_entity_ref(tools, target_kind, target_id).await?;
    tools.ctx.service.link.delete(&source, kind, &target).await.str_err()?;
    tools.ctx.mark_dirty(SliceMask::BOARD | SliceMask::COLLAB);
    Ok(())
}

pub(super) async fn post_note_card(tools: &ToolRegistry, maker: &Maker, channel: &str, event_key: &str, note: &Note, body_note: &str, send_key: String) {
    let say = NoteManager::say_for_note_event(event_key, &note.title, body_note);
    let card = NoteCard {
        id: note.id.clone(),
        title: note.title.clone(),
        note_type: note.note_type,
        version: note.version.max(1),
        note: body_note.to_owned(),
    };
    let _ = tools.chat.post_card(&maker.from, channel, &say, card, maker.run.clone(), send_key).await;
}

pub(super) async fn create_note_with_card(tools: &ToolRegistry, maker: &Maker, req: &NoteRequest) -> Result<Note, ApiError> {
    let created = tools.note.create(maker, req).await?;
    if req.announce != Some(false)
        && let Some(ch) = req.channel.as_deref().map(str::trim).filter(|s| !s.is_empty())
    {
        post_note_card(
            tools,
            maker,
            ch,
            "server.note.created",
            &created,
            req.note.as_deref().unwrap_or(""),
            format!("note:{}:v1", created.id),
        )
        .await;
    }
    Ok(created)
}

pub(super) async fn write_note_files(
    tools: &ToolRegistry,
    maker: &Maker,
    meta: &CommitMeta,
    req: &NoteFileWriteRequest,
) -> Result<NoteFileWriteResult, ApiError> {
    let written = tools.note.write_files_with_meta(maker, req, meta).await?;
    if req.announce == Some(true)
        && let Ok(note) = tools.note.get(&req.id).await
        && let Ok(channels) = tools.ctx.service.link.linked_channel_ids_for_note(&note.id).await
        && let Some(ch) = channels.first().map(String::as_str)
    {
        post_note_card(
            tools,
            maker,
            ch,
            "server.note.revised",
            &note,
            req.summary.as_deref().unwrap_or(""),
            format!("note:{}:seq{}", note.id, written.seq),
        )
        .await;
    }
    Ok(written)
}

pub(super) async fn list_notes(
    tools: &ToolRegistry,
    channel: Option<String>,
    issue: Option<String>,
    note_type: Option<NoteType>,
    parent_id: Option<String>,
) -> Result<Vec<Note>, ApiError> {
    let channel = match non_empty_trimmed(channel) {
        Some(ch) => Some(tools.chat.place_of(&crate::channel::local_user_id(), &ch).await?),
        None => None,
    };
    tools
        .note
        .list(&NoteListRequest {
            channel,
            issue,
            note_type,
            parent_id: non_empty_trimmed(parent_id),
        })
        .await
}

pub(super) async fn create_base_with_links(
    tools: &ToolRegistry,
    maker: &Maker,
    mut req: BaseCreateRequest,
    resolved_issue: Option<String>,
) -> Result<BaseCreateResult, ApiError> {
    req.channel = match non_empty_trimmed(req.channel.take()) {
        Some(ch) => Some(tools.chat.place_of(&maker.from, &ch).await?),
        None => None,
    };
    req.issue = resolved_issue;
    req.parent_id = non_empty_trimmed(req.parent_id);
    tools.note.base_create(maker, &req).await
}

pub(crate) async fn execute_base_agent_column(
    note: &NoteManager,
    board: &crate::issue::Board,
    maker: &Maker,
    req: &BaseRunAgentColumnRequest,
) -> Result<BaseRunAgentColumnResult, ApiError> {
    let plan = note.prepare_base_agent_column(req).await?;
    let mut outcomes = Vec::with_capacity(plan.tasks.len());
    for task in &plan.tasks {
        let mut outcome = ExecutedAgentCellOutcome {
            row_id: task.row_id.clone(),
            column_id: plan.column_id.clone(),
            target_column_id: task.target_column_id.clone(),
            status: "done".to_owned(),
            summary: format!("Prepared task: {}", task.row_title),
            session_id: None,
            spawned_issue_id: None,
        };
        if let Some(repo) = &task.spawn_issue_repo {
            match board
                .create(NewIssue {
                    title: task.row_title.clone(),
                    description: task.rendered_prompt.clone(),
                    repo: Some(PathBuf::from(repo)),
                    agent: task.agent_id.clone().unwrap_or_default(),
                    ..Default::default()
                })
                .await
            {
                Ok(issue) => {
                    outcome.status = "spawned".to_owned();
                    outcome.summary = format!("Spawned issue #{}", issue.number);
                    outcome.spawned_issue_id = Some(issue.id);
                }
                Err(err) => {
                    outcome.status = "error".to_owned();
                    outcome.summary = err.to_string();
                }
            }
        }
        outcomes.push(outcome);
    }
    note.apply_base_agent_column_outcomes(maker, &plan, &outcomes).await
}

pub(super) async fn run_base_agent_column(tools: &ToolRegistry, maker: &Maker, req: &BaseRunAgentColumnRequest) -> Result<BaseRunAgentColumnResult, ApiError> {
    execute_base_agent_column(&tools.note, &tools.issue, maker, req).await
}

macro_rules! note_mut_tool {
    ($fn_name:ident, $method:ident, $req:ty, $res:ty, req_fields: [$($rf:ident => $rn:literal),*], trim: [$($tf:ident),*]) => {
        pub(super) async fn $fn_name(tools: &ToolRegistry, caller: &ToolCaller<'_>, tool_name: &str, mut req: $req) -> Result<$res, String> {
            req.id = require_non_empty(tool_name, "id", &req.id)?;
            $(req.$rf = require_non_empty(tool_name, $rn, &req.$rf)?;)*
            let maker = caller.prepare_origin(&mut req.origin);
            $(req.$tf = non_empty_trimmed(req.$tf);)*
            tools.note.$method(&maker, &req).await.for_caller(caller)
        }
    };
}

pub(super) async fn doc_view(tools: &ToolRegistry, caller: &ToolCaller<'_>, tool_name: &str, id: &str) -> Result<DocView, String> {
    let id = require_non_empty(tool_name, "id", id)?;
    tools.note.doc_view(&id).await.for_caller(caller)
}

note_mut_tool!(doc_append_block, doc_append_block, NoteDocAppendBlockRequest, DocView, req_fields: [], trim: [after_block_id]);
note_mut_tool!(canvas_allocate_frame, canvas_allocate_frame, NoteCanvasAllocateFrameRequest, NoteCanvasFrameResult, req_fields: [title => "title"], trim: []);
note_mut_tool!(canvas_draw_flowchart, canvas_draw_flowchart, NoteCanvasDrawFlowchartRequest, NoteCanvasMutationResult, req_fields: [], trim: []);
note_mut_tool!(canvas_add_sticky, canvas_add_sticky, NoteCanvasAddStickyRequest, NoteCanvasMutationResult, req_fields: [title => "title"], trim: []);
note_mut_tool!(canvas_pin_image, canvas_pin_image, NoteCanvasPinImageRequest, NoteCanvasMutationResult, req_fields: [], trim: []);
note_mut_tool!(canvas_apply_template, canvas_apply_template, NoteCanvasApplyTemplateRequest, NoteCanvasApplyTemplateResult, req_fields: [], trim: []);

pub(super) async fn canvas_meeting_wrap_up(
    tools: &ToolRegistry,
    caller: &ToolCaller<'_>,
    tool_name: &str,
    mut req: NoteCanvasMeetingWrapUpRequest,
) -> Result<NoteCanvasMeetingWrapUpResult, String> {
    req.id = require_non_empty(tool_name, "id", &req.id)?;
    req.doc_title = non_empty_trimmed(req.doc_title);
    req.repo = non_empty_trimmed(req.repo);
    req.channel = non_empty_trimmed(req.channel);
    let prepared = tools
        .note
        .canvas_prepare_meeting_wrap_up(&req.id, req.doc_title.as_deref())
        .await
        .for_caller(caller)?;
    let maker = caller.maker();
    let actor = caller.actor();
    let created_doc = tools
        .note
        .create(
            &maker,
            &NoteRequest {
                title: prepared.doc_title.clone(),
                note_type: NoteType::Doc,
                parent_id: Some(prepared.board_note_id.clone()),
                sort_order: None,
                in_tree: Some(true),
                content: Some(prepared.doc_json),
                markdown: None,
                files: None,
                announce: Some(false),
                note: None,
                channel: req.channel.clone(),
                issue: None,
            },
        )
        .await
        .for_caller(caller)?;
    let _ = upsert_entity_link(
        tools,
        EntityLinkCreateArgs {
            source_kind: EntityKind::Note,
            source_id: created_doc.id.clone(),
            kind: RelationKind::Link.as_str().to_owned(),
            target_kind: EntityKind::Note,
            target_id: prepared.board_note_id.clone(),
            reason: "Meeting minutes archived from whiteboard".to_owned(),
        },
        &actor,
    )
    .await;
    let mut created_issues = Vec::new();
    if req.create_issues == Some(true) {
        let repo_path = req.repo.as_deref().map(PathBuf::from);
        for (title, description) in prepared.todo_items {
            if let Ok(issue) = tools
                .issue
                .create(NewIssue {
                    title,
                    description,
                    repo: repo_path.clone(),
                    ..Default::default()
                })
                .await
            {
                let _ = upsert_entity_link(
                    tools,
                    EntityLinkCreateArgs {
                        source_kind: EntityKind::Note,
                        source_id: created_doc.id.clone(),
                        kind: RelationKind::Link.as_str().to_owned(),
                        target_kind: EntityKind::Issue,
                        target_id: issue.id.clone(),
                        reason: "Action item from whiteboard meeting".to_owned(),
                    },
                    &actor,
                )
                .await;
                created_issues.push(NoteCanvasWrapUpIssue {
                    id: issue.id,
                    number: issue.number,
                    title: issue.title,
                });
            }
        }
    }
    Ok(NoteCanvasMeetingWrapUpResult {
        doc_id: created_doc.id,
        doc_title: created_doc.title,
        created_issues,
    })
}
note_mut_tool!(base_column_mutate, base_column_mutate, BaseColumnMutateRequest, BaseViewSnapshot, req_fields: [], trim: [sheet_id, column_id]);
note_mut_tool!(base_view_mutate, base_view_mutate, BaseViewMutateRequest, BaseViewSnapshot, req_fields: [], trim: [sheet_id, view_id]);
note_mut_tool!(base_row_mutate, base_row_mutate, BaseRowMutateRequest, BaseViewSnapshot, req_fields: [], trim: [sheet_id]);
note_mut_tool!(base_upsert_row, base_upsert_row, BaseUpsertRowRequest, BaseViewSnapshot, req_fields: [], trim: [sheet_id, row_id]);

pub(super) async fn base_view(tools: &ToolRegistry, caller: &ToolCaller<'_>, tool_name: &str, mut req: BaseViewRequest) -> Result<BaseViewSnapshot, String> {
    req.id = require_non_empty(tool_name, "id", &req.id)?;
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    req.view_id = non_empty_trimmed(req.view_id);
    tools.note.base_view(&req).await.for_caller(caller)
}

pub(super) async fn base_run_agent_column(
    tools: &ToolRegistry,
    caller: &ToolCaller<'_>,
    tool_name: &str,
    mut req: BaseRunAgentColumnRequest,
) -> Result<BaseRunAgentColumnResult, String> {
    req.id = require_non_empty(tool_name, "id", &req.id)?;
    req.column_id = require_non_empty(tool_name, "columnId", &req.column_id)?;
    let maker = caller.prepare_origin(&mut req.origin);
    req.sheet_id = non_empty_trimmed(req.sheet_id);
    run_base_agent_column(tools, &maker, &req).await.for_caller(caller)
}

pub(super) async fn set_note_cover(tools: &ToolRegistry, caller: &ToolCaller<'_>, tool_name: &str, mut req: NoteCoverSetRequest) -> Result<Value, String> {
    req.id = require_non_empty(tool_name, "id", &req.id)?;
    Ok(match tools.note.set_cover(&req).await.for_caller(caller)? {
        Some(cover) => json!(cover),
        None => json!({ "cleared": true, "cover": null }),
    })
}

pub(super) async fn import_note_asset(
    tools: &ToolRegistry,
    caller: &ToolCaller<'_>,
    tool_name: &str,
    mut req: NoteAssetImportRequest,
) -> Result<NoteAssetImportResult, String> {
    req.id = require_non_empty(tool_name, "id", &req.id)?;
    req.origin = Some(non_empty_trimmed(req.origin.take()).unwrap_or_else(|| caller.resolved_origin()));
    tools.note.import_asset(&req).await.for_caller(caller)
}

#[derive(Debug, Clone, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct WorkspaceSearchArgs {
    /// Free-text search query across issues, notes, and memories.
    #[serde(default)]
    pub query: String,
    /// Optional subset of entity kinds to search (`"issue"`, `"note"`, `"memory"`). Defaults to all three.
    #[serde(default)]
    pub kinds: Option<Vec<String>>,
    /// Optional repository name filter.
    #[serde(default)]
    pub repo: Option<String>,
    /// Maximum hits to return (default 20, max 50).
    #[serde(default)]
    pub limit: Option<usize>,
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub(super) struct WorkspaceSearchHit {
    pub kind: &'static str,
    pub id: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub number: Option<i64>,
    pub title: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub status: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub note_type: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub snippet: Option<String>,
    pub uri: String,
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub(super) struct WorkspaceSearchResult {
    pub hits: Vec<WorkspaceSearchHit>,
    pub total: usize,
    pub truncated: bool,
}

#[derive(Debug, Clone, Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct WorkspaceFetchArgs {
    /// Target reference: `vv://...` resource URI, `#42` / issue id, or note id.
    #[serde(deserialize_with = "lenient_id")]
    pub target: String,
    /// Optional UTF-16 offset when fetching `vv://` resources.
    #[serde(default)]
    pub offset: Option<i64>,
    /// Optional UTF-16 character limit when fetching `vv://` resources.
    #[serde(default)]
    pub limit: Option<i64>,
}

#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub(super) struct WorkspaceFetchResult {
    pub kind: &'static str,
    pub id: String,
    pub title: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub number: Option<i64>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub status: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub priority: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub note_type: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub repo: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub acceptance_note_id: Option<String>,
    pub markdown: String,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub files: Vec<String>,
    pub uri: String,
}

fn compact_snippet(raw: &str, max_chars: usize) -> Option<String> {
    let single: String = raw.split_whitespace().collect::<Vec<_>>().join(" ");
    if single.is_empty() {
        return None;
    }
    let truncated: String = single.chars().take(max_chars).collect();
    if single.chars().count() > max_chars {
        Some(format!("{truncated}…"))
    } else {
        Some(truncated)
    }
}

pub(super) async fn workspace_search(
    tools: &ToolRegistry,
    caller: &ToolCaller<'_>,
    _tool_name: &str,
    args: WorkspaceSearchArgs,
) -> Result<WorkspaceSearchResult, String> {
    let needle = args.query.trim().to_ascii_lowercase();
    let repo_filter = args.repo.as_deref().map(str::trim).filter(|s| !s.is_empty()).map(str::to_ascii_lowercase);
    let limit = args.limit.unwrap_or(20).clamp(1, 50);
    let want_kind = |k: &str| match &args.kinds {
        None => true,
        Some(list) if list.is_empty() => true,
        Some(list) => list.iter().any(|x| x.trim().eq_ignore_ascii_case(k)),
    };

    let (issues_res, notes_res, mems) = tokio::join!(
        async {
            if want_kind("issue") {
                tools.issue.issues().await.ok().unwrap_or_default()
            } else {
                Vec::new()
            }
        },
        async {
            if want_kind("note") {
                tools.note.list(&NoteListRequest::default()).await.ok().unwrap_or_default()
            } else {
                Vec::new()
            }
        },
        async {
            if want_kind("memory") {
                let agent = match caller {
                    ToolCaller::Helper(me) => me.profile.clone().unwrap_or_default(),
                    ToolCaller::Orchestrator(_) | ToolCaller::ExternalMcp { .. } => String::new(),
                };
                let repo = args.repo.as_deref().unwrap_or("").trim();
                tools.memory.search_memories(&agent, repo, args.query.trim(), 0).await.found
            } else {
                Vec::new()
            }
        }
    );

    let mut hits: Vec<WorkspaceSearchHit> = Vec::new();
    for iss in issues_res {
        if let Some(rf) = &repo_filter
            && !iss.repo.as_deref().is_some_and(|r| r.to_ascii_lowercase().contains(rf))
        {
            continue;
        }
        let num_str = format!("#{}", iss.number);
        let matched = needle.is_empty()
            || iss.title.to_ascii_lowercase().contains(&needle)
            || iss.description.to_ascii_lowercase().contains(&needle)
            || num_str == needle
            || iss.id.to_ascii_lowercase() == needle;
        if !matched {
            continue;
        }
        hits.push(WorkspaceSearchHit {
            kind: "issue",
            id: iss.id.clone(),
            number: Some(iss.number),
            title: iss.title,
            status: Some(iss.status.as_str().to_owned()),
            note_type: None,
            snippet: compact_snippet(&iss.description, 140),
            uri: format!("vv://issue/{}", iss.id),
        });
    }

    for note in notes_res {
        let matched = needle.is_empty()
            || note.title.to_ascii_lowercase().contains(&needle)
            || note.id.to_ascii_lowercase() == needle
            || note.note_type.as_str().eq_ignore_ascii_case(&needle);
        if !matched {
            continue;
        }
        hits.push(WorkspaceSearchHit {
            kind: "note",
            id: note.id.clone(),
            number: None,
            title: note.title,
            status: None,
            note_type: Some(note.note_type.as_str().to_owned()),
            snippet: None,
            uri: format!("vv://note/{}", note.id),
        });
    }

    for mem in mems {
        hits.push(WorkspaceSearchHit {
            kind: "memory",
            id: mem.id.clone(),
            number: None,
            title: mem.repo.clone().unwrap_or_else(|| "global".to_owned()),
            status: None,
            note_type: None,
            snippet: compact_snippet(&mem.text, 160),
            uri: format!("vv://memory/{}", mem.id),
        });
    }

    let total = hits.len();
    let truncated = total > limit;
    hits.truncate(limit);
    Ok(WorkspaceSearchResult { hits, total, truncated })
}

pub(super) async fn workspace_fetch(
    tools: &ToolRegistry,
    caller: &ToolCaller<'_>,
    tool_name: &str,
    args: WorkspaceFetchArgs,
) -> Result<WorkspaceFetchResult, String> {
    let target = require_non_empty(tool_name, "target", &args.target)?;
    if target.starts_with("vv://") {
        let reader = match caller {
            ToolCaller::Helper(me) => Some((*me).clone()),
            ToolCaller::Orchestrator(_) | ToolCaller::ExternalMcp { .. } => None,
        };
        let text = tools
            .resource
            .read(
                reader.as_ref(),
                &super::resource::ResourceReadArgs {
                    uri: target.clone(),
                    offset: args.offset,
                    limit: args.limit,
                },
            )
            .await?;
        return Ok(WorkspaceFetchResult {
            kind: "resource",
            id: target.clone(),
            title: target.clone(),
            number: None,
            status: None,
            priority: None,
            note_type: None,
            repo: None,
            acceptance_note_id: None,
            markdown: text,
            files: Vec::new(),
            uri: target,
        });
    }

    let looks_like_note = target.starts_with("note_") || target.starts_with("n_");
    if !looks_like_note && let Ok(iss) = tools.issue(&target).await {
        let mut md = iss.description.clone();
        if let Ok(file) = tools
            .note
            .get_file(&NoteFileGetRequest {
                id: iss.body_note_id.clone(),
                path: "structure/doc.json".to_owned(),
                version: None,
            })
            .await
            && let Ok(doc) = parse_doc_document(&file.content)
        {
            let rendered = blocks_to_markdown(&doc.blocks);
            if !rendered.trim().is_empty() {
                md = rendered;
            }
        }
        return Ok(WorkspaceFetchResult {
            kind: "issue",
            id: iss.id.clone(),
            title: iss.title,
            number: Some(iss.number),
            status: Some(iss.status.as_str().to_owned()),
            priority: Some(iss.priority.as_str().to_owned()),
            note_type: None,
            repo: iss.repo,
            acceptance_note_id: iss.acceptance_note_id,
            markdown: md,
            files: Vec::new(),
            uri: format!("vv://issue/{}", iss.id),
        });
    }

    let note = tools.note.get(&target).await.for_caller(caller)?;
    let files: Vec<String> = tools
        .note
        .list_files(&NoteFileListRequest {
            id: note.id.clone(),
            prefix: None,
        })
        .await
        .map(|r| r.files.into_iter().map(|f| f.path).collect())
        .unwrap_or_default();

    let markdown = match note.note_type {
        NoteType::Doc => match tools
            .note
            .get_file(&NoteFileGetRequest {
                id: note.id.clone(),
                path: "structure/doc.json".to_owned(),
                version: None,
            })
            .await
        {
            Ok(file) => parse_doc_document(&file.content)
                .map(|doc| blocks_to_markdown(&doc.blocks))
                .unwrap_or(file.content),
            Err(_) => String::new(),
        },
        NoteType::Canvas => match tools
            .note
            .get_file(&NoteFileGetRequest {
                id: note.id.clone(),
                path: "structure/board.json".to_owned(),
                version: None,
            })
            .await
        {
            Ok(file) => parse_board_json(&file.content)
                .map(|board| render_meeting_minutes_markdown(&note.title, &note.id, &summarize_canvas(&board)))
                .unwrap_or(file.content),
            Err(_) => String::new(),
        },
        NoteType::Base => match tools
            .note
            .base_view(&BaseViewRequest {
                id: note.id.clone(),
                sheet_id: None,
                view_id: None,
                query: None,
            })
            .await
        {
            Ok(snap) => {
                let sheet_name = snap
                    .sheets
                    .iter()
                    .find(|s| s.id == snap.active_sheet_id)
                    .map_or(snap.active_sheet_id.as_str(), |s| s.name.as_str());
                let cols: Vec<&str> = snap.columns.iter().map(|c| c.name.as_str()).collect();
                format!(
                    "# {}\n\n- Sheet: {}\n- Columns: {}\n- Rows: {}",
                    note.title,
                    sheet_name,
                    cols.join(", "),
                    snap.rows.len()
                )
            }
            Err(_) => String::new(),
        },
        NoteType::Media => tools
            .note
            .get_file(&NoteFileGetRequest {
                id: note.id.clone(),
                path: "structure/media.json".to_owned(),
                version: None,
            })
            .await
            .map(|f| f.content)
            .unwrap_or_default(),
    };

    Ok(WorkspaceFetchResult {
        kind: "note",
        id: note.id.clone(),
        title: note.title,
        number: None,
        status: None,
        priority: None,
        note_type: Some(note.note_type.as_str().to_owned()),
        repo: None,
        acceptance_note_id: None,
        markdown,
        files,
        uri: format!("vv://note/{}", note.id),
    })
}
