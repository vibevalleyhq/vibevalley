//! `resource_read` and MCP `resources/*`: reads of `vv://` resources.
//! Covers open issues (`vv://issues`), single issues (`vv://issue/{id}`) with
//! resolved local attachment CAS paths, channel messages, session trajectories,
//! and GitHub pulls; triggers and envelopes are absent here and read as missing.

use std::collections::{HashMap, VecDeque};
use std::path::PathBuf;
use std::sync::Arc;

use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use vibevalley_kit::sync::Mutex;
use vibevalley_protocol::{ChannelChild, EntityKind, EntityLinkListRequest, Issue, NoteChild, PullSection, ResourceCaller, ResourceUri, Session, SessionChild};

use crate::channel::Chat;
use crate::context::Context;
use crate::issue::Pull;
use crate::runtime::Runtime;
use crate::storage::Storage;

#[derive(Deserialize)]
pub struct ResourceReadArgs {
    pub uri: String,
    pub offset: Option<i64>,
    pub limit: Option<i64>,
}

/// Caller identity governing `vv://` resource visibility.
#[derive(Clone, Copy)]
pub enum ResourceReader<'a> {
    Orchestrator,
    Helper(&'a Session),
    /// Unauthenticated loopback MCP caller restricted to read-only issue URIs.
    LocalReadOnly,
}

vibevalley_kit::mirror_enum!(
    fn static_resource_caller(ResourceReader<'_>) -> Option<ResourceCaller> {
        LocalReadOnly
    }
    extra {
        ResourceReader::Orchestrator => Some(ResourceCaller::Orchestrator { agent_id: None }),
        ResourceReader::Helper(_) => None,
    }
);

/// Standard MCP resource listing entry (`resources/list`).
#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct McpResourceWire {
    pub uri: String,
    pub name: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub description: Option<String>,
    pub mime_type: String,
}

/// Standard MCP resource template entry (`resources/templates/list`).
#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct McpResourceTemplateWire {
    pub uri_template: String,
    pub name: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub description: Option<String>,
    pub mime_type: String,
}

/// Standard MCP resource read item (`resources/read`).
#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct McpResourceContentWire {
    pub uri: String,
    pub mime_type: String,
    pub text: String,
}

const DEFAULT_LIMIT: usize = 4000;
const MAX_LIMIT: usize = 16000;
/// What all snapshots together may hold, in UTF-16 units.
const CACHE_UNITS: usize = 8 * 1024 * 1024;

fn invalid_uri(uri: &str) -> String {
    crate::agent::profile::prompts::runtime_prompts().mcp.unknown_uri.replace("{uri}", uri)
}
fn forbidden(uri: &str) -> String {
    crate::agent::profile::prompts::runtime_prompts().mcp.forbidden_uri.replace("{uri}", uri)
}
fn missing(uri: &str) -> String {
    crate::agent::profile::prompts::runtime_prompts().mcp.missing_uri.replace("{uri}", uri)
}

/// Snapshots by `<session>:<uri>`, oldest dropped first.
#[derive(Default)]
struct Cache {
    texts: HashMap<String, Vec<u16>>,
    order: VecDeque<String>,
    units: usize,
}

impl Cache {
    fn put(&mut self, key: String, text: Vec<u16>) -> bool {
        if text.len() > CACHE_UNITS {
            return false;
        }
        if let Some(old) = self.texts.remove(&key) {
            self.units -= old.len();
            self.order.retain(|k| k != &key);
        }
        while self.units + text.len() > CACHE_UNITS {
            let Some(oldest) = self.order.pop_front() else { break };
            if let Some(t) = self.texts.remove(&oldest) {
                self.units -= t.len();
            }
        }
        self.units += text.len();
        self.order.push_back(key.clone());
        self.texts.insert(key, text);
        true
    }
}

/// Paged `vv://` resource reader backed by `ctx.service`, `Chat`, `Runtime`, and optional `Pull`.
pub struct Resource {
    ctx: Arc<Context>,
    chat: Arc<Chat>,
    runtime: Arc<Runtime>,
    pull: Option<Arc<Pull>>,
    cache: Mutex<Cache>,
}

impl Resource {
    pub fn new(ctx: Arc<Context>, chat: Arc<Chat>, runtime: Arc<Runtime>) -> Arc<Resource> {
        Arc::new(Resource {
            ctx,
            chat,
            runtime,
            pull: None,
            cache: Mutex::new(Cache::default()),
        })
    }

    pub fn with_pull(ctx: Arc<Context>, chat: Arc<Chat>, runtime: Arc<Runtime>, pull: Arc<Pull>) -> Arc<Resource> {
        Arc::new(Resource {
            ctx,
            chat,
            runtime,
            pull: Some(pull),
            cache: Mutex::new(Cache::default()),
        })
    }

    /// One page as `resource_read` answers it (JSON text), or the refusal.
    /// `reader` is a session; `None` reads as the orchestrator.
    pub async fn read(&self, reader: Option<&Session>, args: &ResourceReadArgs) -> Result<String, String> {
        let uri = args.uri.trim().to_string();
        let r = ResourceUri::parse(&uri).map_err(|_| invalid_uri(&uri))?;
        let offset = match args.offset {
            None => 0,
            Some(o) if o >= 0 => o as usize,
            Some(_) => return Err(crate::agent::profile::prompts::runtime_prompts().mcp.negative_offset.clone()),
        };
        let caller = match reader {
            Some(s) if s.is_orchestrator() => ResourceReader::Orchestrator,
            Some(s) => ResourceReader::Helper(s),
            None => ResourceReader::Orchestrator,
        };
        let key = format!("{}:{uri}", reader.map(|s| s.id.as_str()).unwrap_or("orchestrator"));
        let text: Vec<u16> = if offset == 0 {
            let loaded = self.load(r, caller, &uri, None).await?;
            let units: Vec<u16> = loaded.encode_utf16().collect();
            if !self.cache.lock().put(key, units.clone()) {
                return Err(crate::agent::profile::prompts::runtime_prompts().mcp.snapshot_too_large.clone());
            }
            units
        } else {
            let cache = self.cache.lock();
            cache
                .texts
                .get(&key)
                .cloned()
                .ok_or_else(|| crate::agent::profile::prompts::runtime_prompts().mcp.snapshot_missing.clone())?
        };
        let limit = args.limit.unwrap_or(DEFAULT_LIMIT as i64).clamp(1, MAX_LIMIT as i64) as usize;
        let start = offset.min(text.len());
        let end = (offset + limit).min(text.len());
        let mut page = json!({
            "uri": uri,
            "offset": offset,
            "totalChars": text.len(),
            "text": String::from_utf16_lossy(&text[start..end]),
        });
        if end < text.len() {
            page["nextOffset"] = json!(end);
        }
        serde_json::to_string_pretty(&page).map_err(|e| e.to_string())
    }

    /// Lists standard MCP resources (`vv://issues` plus each open `vv://issue/{id}`).
    pub async fn list_mcp_resources(&self) -> Vec<McpResourceWire> {
        let mut out = vec![McpResourceWire {
            uri: "vv://issues".into(),
            name: "Open Issues".into(),
            description: Some("All open VibeValley issues with attachment metadata and local file paths".into()),
            mime_type: "application/json".into(),
        }];
        let mut issues: Vec<Issue> = self
            .ctx
            .service
            .issue
            .all()
            .await
            .unwrap_or_default()
            .into_iter()
            .filter(|i| !i.status.is_closed())
            .collect();
        issues.sort_by_key(|i| i.number);
        for issue in issues {
            let mut desc_parts = Vec::new();
            if let Some(repo) = issue.repo.as_deref().filter(|r| !r.is_empty()) {
                desc_parts.push(repo.to_string());
            }
            if !issue.attachments.is_empty() {
                desc_parts.push(format!("{} attachment(s)", issue.attachments.len()));
            }
            let description = (!desc_parts.is_empty()).then(|| desc_parts.join(" · "));
            out.push(McpResourceWire {
                uri: format!("vv://issue/{}", issue.id),
                name: format!("#{} {}", issue.number, vibevalley_core::rules::short_title(&issue.title)),
                description,
                mime_type: "application/json".into(),
            });
        }
        out
    }

    /// Lists standard MCP resource URI templates.
    pub fn list_mcp_resource_templates(&self) -> Vec<McpResourceTemplateWire> {
        vec![
            McpResourceTemplateWire {
                uri_template: "vv://issue/{id}".into(),
                name: "Issue Detail".into(),
                description: Some("Read a VibeValley issue by id or number, including attachments with local file paths, runs, and messages".into()),
                mime_type: "application/json".into(),
            },
            McpResourceTemplateWire {
                uri_template: "vv://note/{id}".into(),
                name: "Note Detail".into(),
                description: Some("Read a VibeValley note metadata record by id".into()),
                mime_type: "application/json".into(),
            },
        ]
    }

    /// Reads one `vv://` resource for standard MCP `resources/read`.
    pub async fn read_mcp(&self, reader: ResourceReader<'_>, uri: &str, storage: Option<&Storage>) -> Result<McpResourceContentWire, String> {
        let uri = uri.trim();
        let r = ResourceUri::parse(uri).map_err(|_| invalid_uri(uri))?;
        let text = self.load(r, reader, uri, storage).await?;
        Ok(McpResourceContentWire {
            uri: uri.to_string(),
            mime_type: "application/json".into(),
            text,
        })
    }

    fn attachment_path(&self, id: &str, storage: Option<&Storage>) -> Option<PathBuf> {
        if let Some(storage) = storage {
            return Some(storage.path_of(id));
        }
        self.runtime.config().data_dir.parent().map(|home| home.join("attachments").join(id))
    }

    fn attachments_with_paths(&self, issue: &Issue, storage: Option<&Storage>) -> Vec<Value> {
        issue
            .attachments
            .iter()
            .map(|a| {
                let mut item = json!({
                    "id": a.id,
                    "name": a.name,
                    "type": a.r#type,
                    "size": a.size,
                });
                if let Some(path) = self.attachment_path(&a.id, storage) {
                    item["path"] = json!(path.to_string_lossy());
                }
                item
            })
            .collect()
    }

    fn issue_with_attachment_paths(&self, issue: &Issue, storage: Option<&Storage>) -> Result<Value, String> {
        let mut value = serde_json::to_value(issue).map_err(|e| e.to_string())?;
        if let Some(obj) = value.as_object_mut() {
            obj.insert("attachments".to_string(), Value::Array(self.attachments_with_paths(issue, storage)));
        }
        Ok(value)
    }

    fn caller_of(&self, reader: ResourceReader<'_>) -> ResourceCaller {
        if let Some(caller) = static_resource_caller(reader) {
            return caller;
        }
        match reader {
            ResourceReader::Helper(s) => {
                let mut allowed_channels = Vec::new();
                if let Some(ch) = s.channel_id() {
                    allowed_channels.push(ch.to_string());
                }
                if let Some(home) = self.chat.home_of(&s.id)
                    && !allowed_channels.iter().any(|c| c == &home)
                {
                    allowed_channels.push(home);
                }
                ResourceCaller::Helper {
                    session_id: s.id.clone(),
                    agent_id: s.profile.clone(),
                    allowed_channels,
                }
            }
            ResourceReader::Orchestrator => ResourceCaller::Orchestrator { agent_id: None },
            ResourceReader::LocalReadOnly => static_resource_caller(reader).unwrap_or(ResourceCaller::Orchestrator { agent_id: None }),
        }
    }

    async fn load(&self, r: ResourceUri, reader: ResourceReader<'_>, uri: &str, storage: Option<&Storage>) -> Result<String, String> {
        let caller = self.caller_of(reader);
        if !r.can_read(&caller) {
            return Err(forbidden(uri));
        }
        let pretty = |v: Value| serde_json::to_string_pretty(&v).map_err(|e| e.to_string());
        match r {
            ResourceUri::Absent { .. } => Err(missing(uri)),
            ResourceUri::Issues => {
                let mut open: Vec<Issue> = self
                    .ctx
                    .service
                    .issue
                    .all()
                    .await
                    .unwrap_or_default()
                    .into_iter()
                    .filter(|i| !i.status.is_closed())
                    .collect();
                open.sort_by_key(|i| i.number);
                let mut items = Vec::with_capacity(open.len());
                for issue in &open {
                    items.push(self.issue_with_attachment_paths(issue, storage)?);
                }
                pretty(Value::Array(items))
            }
            ResourceUri::Issue { id, child: None } => {
                let all_issues = self.ctx.service.issue.all().await.unwrap_or_default();
                let issue = find_issue(&all_issues, &id).ok_or_else(|| missing(uri))?;
                let mut sids: Vec<String> = issue.executions().map(|e| e.session().to_owned()).collect();
                if let Some(r) = &issue.refining
                    && !sids.contains(&r.session)
                {
                    sids.push(r.session.clone());
                }
                let runs = self.ctx.service.session.runs_for_sessions(&sids).await.unwrap_or_default();
                let messages = self.chat.issue_messages_async(&issue.id).await.unwrap_or_default();
                let issue_json = self.issue_with_attachment_paths(&issue, storage)?;
                let attachments = self.attachments_with_paths(&issue, storage);
                pretty(json!({
                    "issue": issue_json,
                    "attachments": attachments,
                    "runs": runs,
                    "messages": messages,
                }))
            }
            ResourceUri::Note { id, child: None } => {
                let note = self.ctx.service.note.get(&id).await.map_err(|e| e.to_string())?.ok_or_else(|| missing(uri))?;
                pretty(json!({
                    "id": note.id,
                    "title": note.title,
                    "noteType": note.note_type,
                    "parentId": note.parent_id,
                    "inTree": note.in_tree,
                    "version": note.version,
                    "seq": note.seq,
                    "by": note.by_id,
                    "byName": note.by_name,
                    "createdAt": note.created_at,
                    "updatedAt": note.updated_at,
                    "preview": note.preview,
                }))
            }
            ResourceUri::Note {
                id,
                child: Some(NoteChild::Links),
            } => {
                let links = self
                    .ctx
                    .service
                    .link
                    .list_for_entity(&EntityLinkListRequest {
                        entity_kind: EntityKind::Note,
                        entity_id: id,
                        kind: None,
                        origin: None,
                    })
                    .await
                    .map_err(|e| e.to_string())?;
                pretty(serde_json::to_value(&links).map_err(|e| e.to_string())?)
            }
            ResourceUri::Channel {
                id,
                child: Some(ChannelChild::Messages),
            } => {
                let messages = self.chat.history_async(&id, None, Some(200)).await.map_err(|e| e.message)?;
                let latest_page = messages.len() == 200;
                pretty(json!({ "messages": messages, "latestPage": latest_page }))
            }
            ResourceUri::Session {
                id,
                child: Some(SessionChild::Trajectory),
            } => {
                let events = self.runtime.trajectory().events_async(&id, None).await.ok_or_else(|| missing(uri))?;
                pretty(json!({ "events": events }))
            }
            ResourceUri::GithubPull { repo, number, section } => {
                let Some(pull) = &self.pull else {
                    return Err(missing(uri));
                };
                let snap = pull.snapshot_async(&repo, number).await.map_err(|e| e.message)?;
                match section {
                    None => pretty(serde_json::to_value(&snap).map_err(|e| e.to_string())?),
                    Some(PullSection::Checks) => pretty(json!({ "repo": snap.repo, "number": snap.number, "head": snap.head, "checks": snap.checks })),
                    Some(PullSection::Reviews) => pretty(json!({ "repo": snap.repo, "number": snap.number, "reviews": snap.reviews })),
                    Some(PullSection::Comments) => pretty(json!({ "repo": snap.repo, "number": snap.number, "comments": snap.comments })),
                }
            }
            ResourceUri::Cron { id } => {
                let cron = self
                    .ctx
                    .service
                    .cron
                    .list()
                    .await
                    .unwrap_or_default()
                    .into_iter()
                    .find(|c| c.id == id)
                    .ok_or_else(|| missing(uri))?;
                pretty(serde_json::to_value(&cron).map_err(|e| e.to_string())?)
            }
            ResourceUri::UserMemory { .. }
            | ResourceUri::Setting { .. }
            | ResourceUri::Agent { .. }
            | ResourceUri::Note { .. }
            | ResourceUri::Issue { .. }
            | ResourceUri::Session { .. }
            | ResourceUri::Channel { .. }
            | ResourceUri::Machine { .. }
            | ResourceUri::Runtime { .. }
            | ResourceUri::Mcp { .. }
            | ResourceUri::Provider { .. }
            | ResourceUri::Repo { .. }
            | ResourceUri::Attachment { .. }
            | ResourceUri::Connector { .. } => Err(missing(uri)),
        }
    }
}

fn find_issue(issues: &[Issue], key: &str) -> Option<Issue> {
    vibevalley_protocol::find_issue_by_ref(issues, key).cloned()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn uris_parse_via_typed_resource_uri() {
        assert!(matches!(ResourceUri::parse("vv://issues"), Ok(ResourceUri::Issues)));
        assert!(matches!(ResourceUri::parse("vv://issue/abc"), Ok(ResourceUri::Issue { id, child: None }) if id == "abc"));
        assert!(matches!(
            ResourceUri::parse("vv://channel/c%201/messages"),
            Ok(ResourceUri::Channel { id, child: Some(ChannelChild::Messages) }) if id == "c 1"
        ));
        assert!(matches!(
            ResourceUri::parse("vv://session/w3/trajectory"),
            Ok(ResourceUri::Session { id, child: Some(SessionChild::Trajectory) }) if id == "w3"
        ));
        assert!(matches!(ResourceUri::parse("vv://trigger/t1"), Ok(ResourceUri::Absent { .. })));
        assert!(matches!(
            ResourceUri::parse("vv://github/demo/pulls/3/checks"),
            Ok(ResourceUri::GithubPull { repo, number: 3, section: Some(PullSection::Checks) }) if repo == "demo"
        ));
        assert!(matches!(
            ResourceUri::parse("vv://github/acme/demo/pulls/7"),
            Ok(ResourceUri::GithubPull { repo, number: 7, section: None }) if repo == "acme/demo"
        ));
        assert!(ResourceUri::parse("vv://issue/a/b").is_err());
        assert!(ResourceUri::parse("vv://issue/a?x=1").is_err());
        assert!(ResourceUri::parse("https://issue/a").is_err());
        assert!(ResourceUri::parse("vv://github/demo/pulls/0/checks").is_err());
    }

    #[test]
    fn the_cache_drops_the_oldest_snapshot_first() {
        let mut c = Cache::default();
        assert!(c.put("a".into(), vec![0; CACHE_UNITS / 2]));
        assert!(c.put("b".into(), vec![0; CACHE_UNITS / 2]));
        assert!(c.put("c".into(), vec![0; 10]));
        assert!(!c.texts.contains_key("a"));
        assert!(c.texts.contains_key("b") && c.texts.contains_key("c"));
        assert!(!c.put("d".into(), vec![0; CACHE_UNITS + 1]));
    }
}
