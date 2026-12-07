//! Persistence, recall, search, and endpoint handlers for [`Memory`].

use std::collections::{HashMap, HashSet};
use std::future::Future;
use std::sync::{Arc, Weak};

use serde::{Deserialize, Serialize};
use v_core::cache::Cache;
use v_core::sync::{FlightGroup, Mutex, Snapshot};
use vibevalley_core::i18n::t;
use vibevalley_protocol::{
    ActorKind, ApiError, BizCode, Caller, Memory as MemoryItem, MemoryCreateInput, MemoryFound, MemoryKind, MemoryList, MemoryRecallInput, MemoryScope,
    MemorySearch, MemorySearchInput, MemorySourceInfo, Outcome, Preview, RecallPreview, Session,
};

use super::rules as m;
use crate::profile::Profile;
use crate::store_types::NewMemory;

v_core::mirror_enum!(
    fn static_memory_caller(Caller) -> Option<By> {
        Orchestrator
    }
    extra {
        Caller::User | Caller::Remote => Some(By::User),
        Caller::Session => None,
    }
);

pub use v_core::rt::BoxFuture as MemoryBoxFuture;
pub type ForgetSelector = Arc<dyn Fn(&[MemoryItem]) -> Vec<String> + Send + Sync>;

/// Typed storage error returned by [`MemoryHost`] implementations.
#[derive(Debug, Clone, thiserror::Error)]
#[error("memory storage error: {0}")]
pub struct MemoryStoreError(pub String);

impl MemoryStoreError {
    pub fn storage(err: impl std::fmt::Display) -> Self {
        Self(err.to_string())
    }
}

impl v_core::core::fault::Reportable for MemoryStoreError {
    fn error_class(&self) -> v_core::core::fault::ErrorClass {
        v_core::core::fault::ErrorClass::Internal
    }
}

pub type MemoryHostResult<T> = Result<T, MemoryStoreError>;

pub trait MemoryHost: Send + Sync + 'static {
    fn now(&self) -> i64;
    fn memory_get<'a>(&'a self, id: &'a str) -> MemoryBoxFuture<'a, MemoryHostResult<Option<MemoryItem>>>;
    fn memory_list<'a>(&'a self, agent: &'a str) -> MemoryBoxFuture<'a, MemoryHostResult<Vec<MemoryItem>>>;
    fn memory_list_all<'a>(&'a self, agent: &'a str) -> MemoryBoxFuture<'a, MemoryHostResult<Vec<MemoryItem>>>;
    fn memory_list_all_active<'a>(&'a self) -> MemoryBoxFuture<'a, MemoryHostResult<Vec<MemoryItem>>>;
    fn memory_list_farm_profiles<'a>(&'a self) -> MemoryBoxFuture<'a, MemoryHostResult<Vec<MemoryItem>>>;
    /// Optional indexed FTS5/trigram candidate prefilter for `agent` and `text`; returns `None` to fall back to `memory_list`.
    fn memory_search<'a>(&'a self, _agent: &'a str, _text: &'a str, _limit: u64) -> MemoryBoxFuture<'a, MemoryHostResult<Option<Vec<MemoryItem>>>> {
        Box::pin(async { Ok(None) })
    }
    fn memory_insert_superseding<'a>(
        &'a self,
        entry: &'a NewMemory,
        is_similar: Arc<dyn Fn(&MemoryItem) -> bool + Send + Sync>,
    ) -> MemoryBoxFuture<'a, MemoryHostResult<()>>;
    fn memory_rewrite_agent_notes<'a>(&'a self, agent: &'a str, entries: &'a [NewMemory]) -> MemoryBoxFuture<'a, MemoryHostResult<usize>>;
    fn memory_delete<'a>(&'a self, agent: &'a str, id: &'a str) -> MemoryBoxFuture<'a, MemoryHostResult<()>>;
    fn memory_record_recalled<'a>(&'a self, ids: &'a [String], at: i64) -> MemoryBoxFuture<'a, MemoryHostResult<()>>;
    fn memory_keep_issue_run<'a>(
        &'a self,
        agent: &'a str,
        entry: Option<&'a NewMemory>,
        next_forgotten: ForgetSelector,
    ) -> MemoryBoxFuture<'a, MemoryHostResult<()>>;
    fn issue_id_for_session<'a>(&'a self, session_id: &'a str) -> MemoryBoxFuture<'a, MemoryHostResult<Option<String>>>;
}

const REQUEST_KEY_CACHE_CAPACITY: usize = 1024;

struct RequestKeyCache<T, E> {
    flights: FlightGroup<String, T, E>,
    done: Cache<String, T>,
}

impl<T, E> Default for RequestKeyCache<T, E> {
    fn default() -> Self {
        Self::with_capacity(REQUEST_KEY_CACHE_CAPACITY)
    }
}

impl<T, E> RequestKeyCache<T, E> {
    fn with_capacity(capacity: usize) -> Self {
        Self {
            flights: FlightGroup::new(),
            done: Cache::new(capacity),
        }
    }
}

impl<T: Clone, E: Clone> RequestKeyCache<T, E> {
    async fn once<F, Fut>(&self, key: Option<&str>, mut f: F) -> Result<T, E>
    where
        F: FnMut() -> Fut,
        Fut: Future<Output = Result<T, E>>,
    {
        let Some(k) = key.map(str::trim).filter(|k| !k.is_empty()).map(str::to_string) else {
            return f().await;
        };
        if let Some(val) = self.done.get(&k) {
            return Ok(val);
        }
        self.flights
            .run(k.clone(), || {
                let done = &self.done;
                let k = k.clone();
                let cached = done.get(&k);
                let fut = cached.is_none().then(&mut f);
                async move {
                    if let Some(val) = cached {
                        return Ok(val);
                    }
                    let res = fut.expect("future built when cache misses").await;
                    if let Ok(ref v) = res {
                        done.put(k, v.clone());
                    }
                    res
                }
            })
            .await
    }
}

/// Fading marks the ones that would go if this many more were kept.
const FADING_SOON: usize = 10;
pub const LOCAL: &str = "local";
const SCOPE_AGENT: &str = "agent";
const SCOPE_REPO: &str = "repo";
const SCOPE_FARM: &str = "farm";

fn db_failed(e: impl std::fmt::Display) -> ApiError {
    ApiError::new(BizCode::MemoryRefused, format!("{}: {e}", t("server.memory.dbFailed", &[])))
}

fn refused(text: String) -> ApiError {
    vibevalley_core::error::refused(BizCode::MemoryRefused, text)
}

/// Who writes a note: the user, an orchestrator, or a session (kept with it).
#[derive(Debug, Clone, Serialize, Deserialize)]
pub enum By {
    User,
    Orchestrator,
    Session(String),
}

/// A memory written outside a run.
#[derive(Debug, Clone)]
pub struct Note {
    pub agent: String,
    pub text: String,
    pub repo: String,
    pub by: By,
}

/// A structured memory write supporting `note`, `profile`, and `episode` entries.
#[derive(Debug, Clone)]
pub struct WriteMemory {
    pub agent: String,
    pub kind: MemoryKind,
    pub scope: Option<String>,
    pub title: Option<String>,
    pub text: String,
    pub repo: String,
    pub by: By,
    pub importance: i64,
}

/// One finished run, as the memory keeps it.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct FinishedRun {
    pub agent: String,
    pub session: String,
    pub issue: Option<String>,
    pub repo: String,
    pub brief: String,
    pub outcome: Outcome,
    pub summary: String,
}

/// Agent memory service backed by [`MemoryHost`].
pub struct Memory {
    host: Arc<dyn MemoryHost>,
    profile: Arc<Profile>,
    create_keys: RequestKeyCache<MemoryItem, ApiError>,
    prompt_caches: Mutex<Vec<(String, Weak<Snapshot<String>>)>>,
}

pub(super) fn to_rules(x: MemoryItem) -> m::Memory {
    m::Memory {
        id: x.id,
        agent: x.agent,
        kind: x.kind,
        text: x.text,
        author: x.author,
        repo: x.repo,
        session: x.session,
        at: x.at,
        recalled: x.recalled,
        recalled_at: x.recalled_at,
        fading: x.fading,
        source: x.source,
        scope: x.scope,
        title: x.title,
        importance: x.importance,
        replaced_by: x.replaced_by,
    }
}

fn to_wire(x: m::Memory) -> MemoryItem {
    MemoryItem {
        id: x.id,
        agent: x.agent,
        kind: x.kind,
        text: x.text,
        author: x.author,
        repo: x.repo,
        session: x.session,
        at: x.at,
        recalled: x.recalled,
        recalled_at: x.recalled_at,
        fading: x.fading,
        source: x.source,
        scope: x.scope,
        title: x.title,
        importance: x.importance,
        replaced_by: x.replaced_by,
    }
}

fn max_chars_for(kind: MemoryKind) -> usize {
    match kind {
        MemoryKind::Note | MemoryKind::Issue => m::NOTE_MAX_CHARS,
        MemoryKind::Profile => m::PROFILE_MAX_CHARS,
        MemoryKind::Episode => m::EPISODE_MAX_CHARS,
    }
}

fn resolve_scope(kind: MemoryKind, repo: Option<&str>, raw_scope: Option<&str>) -> Result<String, ApiError> {
    if let Some(s) = raw_scope.map(str::trim).filter(|s| !s.is_empty()) {
        return match s {
            SCOPE_AGENT | SCOPE_REPO | SCOPE_FARM => Ok(s.to_string()),
            other => Err(refused(t("server.memory.invalidScope", &[("scope", other.into())]))),
        };
    }
    Ok(match kind {
        MemoryKind::Profile => SCOPE_FARM.to_string(),
        MemoryKind::Note | MemoryKind::Issue | MemoryKind::Episode => {
            if repo.is_some() {
                SCOPE_REPO.to_string()
            } else {
                SCOPE_AGENT.to_string()
            }
        }
    })
}

fn build_memory_entry(w: &WriteMemory, at: i64) -> Result<(NewMemory, MemoryItem), ApiError> {
    let raw = match &w.by {
        By::User => std::borrow::Cow::Borrowed(w.text.as_str()),
        By::Orchestrator | By::Session(_) => std::borrow::Cow::Owned(m::redact(&w.text)),
    };
    let body = m::clip(&raw, max_chars_for(w.kind));
    if body.is_empty() {
        return Err(refused(t("server.memory.empty", &[])));
    }
    let repo = Some(w.repo.trim().to_string()).filter(|r| !r.is_empty());
    let scope = resolve_scope(w.kind, repo.as_deref(), w.scope.as_deref())?;
    let title = w.title.as_deref().map(str::trim).filter(|s| !s.is_empty()).map(str::to_string);
    let (author, session) = match &w.by {
        By::User => (ActorKind::User, None),
        By::Orchestrator => (ActorKind::Agent, None),
        By::Session(s) => (ActorKind::Agent, Some(s.clone()).filter(|s| !s.is_empty())),
    };
    let id = uuid::Uuid::now_v7().to_string();
    let entry = NewMemory {
        id: id.clone(),
        agent: w.agent.clone(),
        kind: w.kind,
        scope: scope.clone(),
        title: title.clone(),
        body: body.clone(),
        repo: repo.clone(),
        session: session.clone(),
        author,
        importance: w.importance,
        created_at: at,
    };
    let wire = MemoryItem {
        id,
        agent: w.agent.clone(),
        kind: w.kind,
        text: body,
        author,
        repo,
        session,
        at,
        recalled: 0,
        recalled_at: None,
        fading: false,
        source: None,
        scope: Some(scope),
        title,
        importance: Some(w.importance),
        replaced_by: None,
    };
    Ok((entry, wire))
}

impl Memory {
    pub fn open(host: Arc<dyn MemoryHost>, profile: Arc<Profile>) -> Arc<Memory> {
        Arc::new(Memory {
            host,
            profile,
            create_keys: RequestKeyCache::default(),
            prompt_caches: Mutex::new(Vec::new()),
        })
    }

    pub(super) fn register_prompt_cache(&self, agent: String, slot: &Arc<Snapshot<String>>) {
        let mut caches = self.prompt_caches.lock();
        caches.retain(|(_, weak)| weak.strong_count() > 0);
        caches.push((agent, Arc::downgrade(slot)));
    }

    /// Re-renders carried memory prompts for live [`AgentMemory`] ports affected by a mutation.
    /// `affected_agent = None` refreshes every live port (e.g. when a farm-wide profile changes).
    pub(super) async fn refresh_prompt_caches(&self, affected_agent: Option<&str>) {
        let targets: Vec<(String, Arc<Snapshot<String>>)> = {
            let mut caches = self.prompt_caches.lock();
            caches.retain(|(_, weak)| weak.strong_count() > 0);
            caches
                .iter()
                .filter_map(|(agent, weak)| {
                    if affected_agent.is_some_and(|a| a != agent) {
                        return None;
                    }
                    weak.upgrade().map(|slot| (agent.clone(), slot))
                })
                .collect()
        };
        if targets.is_empty() {
            return;
        }
        let mut rendered_by_agent: HashMap<String, String> = HashMap::new();
        for (agent, slot) in targets {
            let rendered = if let Some(existing) = rendered_by_agent.get(&agent) {
                existing.clone()
            } else {
                let text = self.render_prompt(&agent).await;
                rendered_by_agent.insert(agent, text.clone());
                text
            };
            slot.set(rendered);
        }
    }

    pub async fn get(&self, id: &str) -> Result<Option<m::Memory>, ApiError> {
        let row = self.host.memory_get(id).await.map_err(db_failed)?;
        Ok(row.map(to_rules))
    }

    pub async fn list_memories(&self, agent: &str) -> Result<Vec<m::Memory>, ApiError> {
        let rows = self.host.memory_list(agent).await.map_err(db_failed)?;
        Ok(rows.into_iter().map(to_rules).collect())
    }

    /// Lists all rows for `agent` including entries superseded via `replaced_by`.
    pub async fn list_all(&self, agent: &str) -> Result<Vec<m::Memory>, ApiError> {
        let rows = self.host.memory_list_all(agent).await.map_err(db_failed)?;
        Ok(rows.into_iter().map(to_rules).collect())
    }

    /// Lists active farm-wide `profile` memories ordered by descending `importance`.
    pub async fn list_farm_profiles(&self) -> Result<Vec<m::Memory>, ApiError> {
        let rows = self.host.memory_list_farm_profiles().await.map_err(db_failed)?;
        Ok(rows.into_iter().map(to_rules).collect())
    }

    /// The memories with the ones that would go next marked fading.
    #[doc(hidden)]
    pub async fn listed(&self, agent: &str) -> Vec<m::Memory> {
        let all = self.list_memories(agent).await.unwrap_or_default();
        let fading: HashSet<String> = m::next_forgotten(&all, FADING_SOON).into_iter().collect();
        all.into_iter()
            .map(|x| m::Memory {
                fading: fading.contains(&x.id),
                ..x
            })
            .collect()
    }

    /// How well each memory shares the text's words (the store's index).
    fn matches(&self, memories: &[m::Memory], text: &str) -> HashMap<String, f64> {
        let words = m::terms_of(text);
        if words.is_empty() {
            return HashMap::new();
        }
        memories
            .iter()
            .filter_map(|x| {
                let mut doc_terms = m::terms_of(&x.text);
                if let Some(title) = &x.title {
                    doc_terms.extend(m::terms_of(title));
                }
                let shared = doc_terms.intersection(&words).count();
                (shared > 0).then(|| (x.id.clone(), 0.1 * shared as f64 / words.len() as f64))
            })
            .collect()
    }

    pub async fn write_entry(&self, w: &WriteMemory) -> Result<MemoryItem, ApiError> {
        let (entry, wire) = build_memory_entry(w, self.host.now())?;
        let candidate_body = entry.body.clone();
        let candidate_terms = m::terms_of(&candidate_body);
        self.host
            .memory_insert_superseding(
                &entry,
                Arc::new(move |existing| m::is_similar_with_terms(&existing.text, &candidate_body, &candidate_terms)),
            )
            .await
            .map_err(db_failed)?;
        match w.kind {
            MemoryKind::Profile => self.refresh_prompt_caches(None).await,
            MemoryKind::Note => self.refresh_prompt_caches(Some(&w.agent)).await,
            MemoryKind::Issue | MemoryKind::Episode => {}
        }
        Ok(wire)
    }

    pub async fn write(&self, n: &Note) -> Result<MemoryItem, ApiError> {
        self.write_entry(&WriteMemory {
            agent: n.agent.clone(),
            kind: MemoryKind::Note,
            scope: None,
            title: None,
            text: n.text.clone(),
            repo: n.repo.clone(),
            by: n.by.clone(),
            importance: 0,
        })
        .await
    }

    pub async fn write_profile(&self, title: Option<&str>, text: &str, importance: i64, by: By) -> Result<MemoryItem, ApiError> {
        let agent = match &by {
            By::User => String::new(),
            By::Orchestrator => vibevalley_protocol::DEFAULT_ORCHESTRATOR.to_string(),
            By::Session(s) => s.clone(),
        };
        self.write_entry(&WriteMemory {
            agent,
            kind: MemoryKind::Profile,
            scope: Some(SCOPE_FARM.into()),
            title: title.map(str::to_string),
            text: text.to_string(),
            repo: String::new(),
            by,
            importance,
        })
        .await
    }

    pub async fn record_episode(
        &self,
        agent: &str,
        title: Option<&str>,
        text: &str,
        repo: Option<&str>,
        session: Option<&str>,
        author: ActorKind,
    ) -> Result<Option<MemoryItem>, ApiError> {
        let sanitized = match author {
            ActorKind::User => std::borrow::Cow::Borrowed(text),
            ActorKind::Agent | ActorKind::System => std::borrow::Cow::Owned(m::redact(text)),
        };
        let body = m::clip(&sanitized, m::EPISODE_MAX_CHARS);
        if body.is_empty() {
            return Ok(None);
        }
        let repo = repo.map(str::trim).filter(|r| !r.is_empty()).map(str::to_string);
        let scope = if repo.is_some() { SCOPE_REPO } else { SCOPE_AGENT }.to_string();
        let title = title.map(str::trim).filter(|s| !s.is_empty()).map(str::to_string);
        let session = session.map(str::trim).filter(|s| !s.is_empty()).map(str::to_string);
        let at = self.host.now();
        let id = uuid::Uuid::now_v7().to_string();
        let entry = NewMemory {
            id: id.clone(),
            agent: agent.to_string(),
            kind: MemoryKind::Episode,
            scope: scope.clone(),
            title: title.clone(),
            body: body.clone(),
            repo: repo.clone(),
            session: session.clone(),
            author,
            importance: 0,
            created_at: at,
        };
        let candidate_body = entry.body.clone();
        let candidate_terms = m::terms_of(&candidate_body);
        self.host
            .memory_insert_superseding(
                &entry,
                Arc::new(move |existing| m::is_similar_with_terms(&existing.text, &candidate_body, &candidate_terms)),
            )
            .await
            .map_err(db_failed)?;
        Ok(Some(MemoryItem {
            id,
            agent: agent.to_string(),
            kind: MemoryKind::Episode,
            text: body,
            author,
            repo,
            session,
            at,
            recalled: 0,
            recalled_at: None,
            fading: false,
            source: None,
            scope: Some(scope),
            title,
            importance: Some(0),
            replaced_by: None,
        }))
    }

    pub async fn record_compaction_episode(&self, agent: &str, session_or_run: &str, level: &str, summary: &str, repo: Option<&str>) {
        if summary.trim().is_empty() {
            return;
        }
        let title = format!("对话压缩（{level}）");
        if let Err(error) = self
            .record_episode(agent, Some(&title), summary, repo, Some(session_or_run), ActorKind::System)
            .await
        {
            tracing::warn!(agent = %agent, session_or_run = %session_or_run, error = %error.message, "could not record compaction episode");
        }
    }

    /// `rewrite`: the agent's own notes replaced atomically; the user's stay.
    pub async fn rewrite(&self, agent: &str, texts: &[String], by: By) -> Result<usize, ApiError> {
        let mut entries = Vec::with_capacity(texts.len());
        for text in texts {
            let (entry, _) = build_memory_entry(
                &WriteMemory {
                    agent: agent.into(),
                    kind: MemoryKind::Note,
                    scope: None,
                    title: None,
                    text: text.clone(),
                    repo: String::new(),
                    by: by.clone(),
                    importance: 0,
                },
                self.host.now(),
            )?;
            entries.push(entry);
        }
        let count = self.host.memory_rewrite_agent_notes(agent, &entries).await.map_err(db_failed)?;
        self.refresh_prompt_caches(Some(agent)).await;
        Ok(count)
    }

    async fn forgettable(&self, agent: &str, id: &str) -> Result<m::Memory, ApiError> {
        self.list_memories(agent).await?.into_iter().find(|x| x.id == id).ok_or_else(|| {
            ApiError::new(
                BizCode::MemoryNotFound,
                t("server.memory.noMemory", &[("agent", agent.into()), ("id", id.into())]),
            )
            .with_next(vec![vibevalley_protocol::Next {
                say: t("server.lookIn.memories", &[]),
                run: Some(vec!["memory".into(), "list".into(), agent.into()]),
            }])
        })
    }

    pub async fn forget(&self, agent: &str, id: &str) -> Result<(), ApiError> {
        let removed = self.forgettable(agent, id).await?;
        self.host.memory_delete(agent, id).await.map_err(db_failed)?;
        match removed.kind {
            MemoryKind::Profile => self.refresh_prompt_caches(None).await,
            MemoryKind::Note => self.refresh_prompt_caches(Some(agent)).await,
            MemoryKind::Issue | MemoryKind::Episode => {}
        }
        Ok(())
    }

    pub async fn preview_forget(&self, agent: &str, id: &str) -> Result<Preview, ApiError> {
        let x = self.forgettable(agent, id).await?;
        Ok(Preview {
            does: vec![t("server.memory.forget", &[("agent", agent.into()), ("text", x.text.into())])],
        })
    }

    /// What a run on `agent` recalls (`recallable`) plus farm-wide `profile` memories
    /// ordered by `importance`; with `peek` nothing is counted and a cue with no repo recalls nothing.
    pub async fn recall(&self, agent: &str, session: Option<&str>, repo: &str, text: &str, peek: bool) -> Vec<(String, String)> {
        if peek && repo.is_empty() {
            return vec![];
        }
        let (profiles_res, notes_res) = tokio::join!(self.list_farm_profiles(), async {
            if agent.is_empty() { Ok(Vec::new()) } else { self.list_memories(agent).await }
        });
        let profiles = profiles_res.unwrap_or_default();
        let all = notes_res.unwrap_or_default();
        let cue = m::Cue {
            session: if peek { None } else { session },
            repo,
            text,
            skip: HashSet::new(),
            now: self.host.now(),
            matches: self.matches(&all, text),
        };
        let picked = m::pick(&all, &cue);
        let mut out = Vec::with_capacity(profiles.len() + picked.len());
        let mut seen = HashSet::new();
        for p in profiles {
            if seen.insert(p.id.clone()) {
                let line = m::line_of(&p, repo);
                out.push((p.id, line));
            }
        }
        for x in picked {
            if seen.insert(x.id.clone()) {
                let line = m::line_of(&x, repo);
                out.push((x.id, line));
            }
        }
        if !peek && !out.is_empty() {
            let at = self.host.now();
            let ids: Vec<String> = out.iter().map(|(id, _)| id.clone()).collect();
            let _ = self.host.memory_record_recalled(&ids, at).await;
        }
        out
    }

    /// The lines a run is told; "" when none.
    pub async fn recalled_text(&self, agent: &str, session: Option<&str>, repo: &str, text: &str) -> String {
        self.recall(agent, session, repo, text, false)
            .await
            .into_iter()
            .map(|(_, l)| l)
            .collect::<Vec<_>>()
            .join("\n")
    }

    /// `keep`: a finished round's issue memory, then the oldest past the limit go.
    pub async fn keep(&self, run: &FinishedRun) {
        if run.outcome == Outcome::Interrupted {
            return;
        }
        let issue_entry = run.issue.as_ref().map(|_| {
            let repo = Some(run.repo.clone()).filter(|r| !r.trim().is_empty());
            NewMemory {
                id: uuid::Uuid::now_v7().to_string(),
                agent: run.agent.clone(),
                kind: MemoryKind::Issue,
                scope: if repo.is_some() { SCOPE_REPO } else { SCOPE_AGENT }.to_string(),
                title: None,
                body: m::issue_memory_text(&run.brief, &run.summary, run.outcome == Outcome::Failed),
                repo,
                session: Some(run.session.clone()),
                author: ActorKind::System,
                importance: 0,
                created_at: self.host.now(),
            }
        });
        let res = self
            .host
            .memory_keep_issue_run(
                &run.agent,
                issue_entry.as_ref(),
                Arc::new(|all| {
                    let rules: Vec<m::Memory> = all.iter().cloned().map(to_rules).collect();
                    m::next_forgotten(&rules, 0)
                }),
            )
            .await;
        if let Err(error) = res {
            tracing::warn!(session_id = %run.session, error = %error, "could not keep the completed run");
        }
    }

    /// `search_memories`: one agent's (plus farm-wide profiles), or every active memory when none is named.
    /// Uses indexed FTS5/trigram prefiltering when `agent` is named and `text` is a single multi-character query.
    pub async fn search_memories(&self, agent: &str, repo: &str, text: &str, limit: usize) -> MemorySearch {
        let trimmed = text.trim();
        let all: Vec<m::Memory> = if agent.is_empty() {
            self.host.memory_list_all_active().await.unwrap_or_default().into_iter().map(to_rules).collect()
        } else {
            let fts_candidates = if !trimmed.is_empty() && !trimmed.contains(char::is_whitespace) && trimmed.chars().count() >= 3 {
                let prefilter_limit = u64::try_from(limit.max(64)).unwrap_or(64);
                self.host
                    .memory_search(agent, trimmed, prefilter_limit)
                    .await
                    .ok()
                    .flatten()
                    .filter(|rows| !rows.is_empty())
                    .map(|rows| rows.into_iter().map(to_rules).collect::<Vec<_>>())
            } else {
                None
            };
            let mut combined = match fts_candidates {
                Some(rows) => rows,
                None => self.list_memories(agent).await.unwrap_or_default(),
            };
            let mut seen: HashSet<String> = combined.iter().map(|m| m.id.clone()).collect();
            for p in self.list_farm_profiles().await.unwrap_or_default() {
                if seen.insert(p.id.clone()) {
                    combined.push(p);
                }
            }
            combined
        };
        let matches = self.matches(&all, text);
        let found = m::search(&all, repo, text, None, limit, &matches)
            .into_iter()
            .map(|(x, score)| {
                let scope = if x.scope.as_deref() == Some(SCOPE_FARM) {
                    MemoryScope::Farm {}
                } else {
                    match &x.repo {
                        None => MemoryScope::Global {},
                        Some(r) => MemoryScope::Repo { repo: r.clone() },
                    }
                };
                let w = to_wire(x);
                MemoryFound {
                    id: w.id,
                    agent: w.agent,
                    kind: w.kind,
                    text: w.text,
                    author: w.author,
                    repo: w.repo,
                    session: w.session,
                    at: w.at,
                    recalled: w.recalled,
                    recalled_at: w.recalled_at,
                    fading: w.fading,
                    source: LOCAL.into(),
                    score: score.into(),
                    scope,
                    title: w.title,
                    importance: w.importance,
                    replaced_by: w.replaced_by,
                }
            })
            .collect();
        MemorySearch { found, coverage: vec![] }
    }

    pub fn sources(&self) -> Vec<MemorySourceInfo> {
        vec![MemorySourceInfo {
            name: LOCAL.into(),
            label: vibevalley_core::i18n::maybe(&format!("server.memory.source.{LOCAL}")).unwrap_or_else(|| LOCAL.into()),
            on: true,
            off: String::new(),
            can_list: true,
            can_forget: true,
            transcripts: false,
        }]
    }

    pub async fn keep_session_reported(&self, session: &Session) {
        if !(session.is_board_worker() || session.is_direct_talker()) {
            return;
        }
        let Some(agent) = session.profile.clone() else { return };
        let summary = session.last_run.as_ref().map(|l| l.summary.clone()).unwrap_or_default();
        let outcome = session.last_run.as_ref().map(|l| l.outcome).unwrap_or(Outcome::Completed);
        let issue = self.host.issue_id_for_session(&session.id).await.ok().flatten();
        self.keep(&FinishedRun {
            agent,
            session: session.id.clone(),
            issue,
            repo: session.repo_name().unwrap_or_default().to_string(),
            brief: session.brief.clone(),
            outcome,
            summary,
        })
        .await;
    }

    pub async fn list(&self, agent: &str) -> MemoryList {
        MemoryList {
            memories: self.listed(agent).await.into_iter().map(to_wire).collect(),
            sources: self.sources(),
        }
    }

    pub async fn recall_preview(&self, input: MemoryRecallInput) -> RecallPreview {
        let lines: Vec<String> = self
            .recall(
                &input.agent,
                None,
                input.repo.as_deref().unwrap_or(""),
                input.text.as_deref().unwrap_or(""),
                true,
            )
            .await
            .into_iter()
            .map(|(_, l)| l)
            .collect();
        let chars = lines.iter().map(|l| l.encode_utf16().count() as i64 + 1).sum();
        RecallPreview {
            lines,
            chars,
            limit: m::RECALL_CHARS as i64,
        }
    }

    pub async fn create_endpoint(&self, caller: Caller, client_id: Option<&str>, input: MemoryCreateInput) -> Result<MemoryItem, ApiError> {
        let by = static_memory_caller(caller).unwrap_or_else(|| By::Session(client_id.unwrap_or_default().to_string()));
        let entry = WriteMemory {
            agent: input.agent.clone(),
            kind: input.kind.unwrap_or(MemoryKind::Note),
            scope: input.scope.clone(),
            title: input.title.clone(),
            text: input.text.clone(),
            repo: input.repo.clone().unwrap_or_default(),
            by,
            importance: input.importance.unwrap_or(0),
        };
        self.create_keys.once(input.request_key.as_deref(), || self.write_entry(&entry)).await
    }

    pub async fn search(&self, input: MemorySearchInput) -> MemorySearch {
        let agent = input
            .agent
            .as_deref()
            .map(|a| self.profile.named(a).map(|p| p.id).unwrap_or_else(|| a.to_string()));
        self.search_memories(
            agent.as_deref().unwrap_or(""),
            input.repo.as_deref().unwrap_or(""),
            input.text.as_deref().unwrap_or(""),
            0,
        )
        .await
    }
}

#[cfg(test)]
mod tests {
    use std::sync::atomic::{AtomicUsize, Ordering};

    use super::*;

    #[tokio::test]
    async fn request_key_cache_coalesces_concurrent_calls_and_bounds_lru_memory() {
        let cache = Arc::new(RequestKeyCache::<usize, &'static str>::with_capacity(2));
        let calls = Arc::new(AtomicUsize::new(0));
        let entered = Arc::new(tokio::sync::Notify::new());
        let release = Arc::new(tokio::sync::Notify::new());

        let c1 = cache.clone();
        let n1 = calls.clone();
        let e1 = entered.clone();
        let r1 = release.clone();
        let t1 = v_core::task::spawn(async move {
            c1.once(Some("k1"), || {
                let n = n1.clone();
                let e = e1.clone();
                let r = r1.clone();
                async move {
                    n.fetch_add(1, Ordering::SeqCst);
                    e.notify_one();
                    r.notified().await;
                    Ok(10)
                }
            })
            .await
        });

        entered.notified().await;
        let c2 = cache.clone();
        let n2 = calls.clone();
        let t2 = v_core::task::spawn(async move {
            c2.once(Some("k1"), || {
                let n = n2.clone();
                async move {
                    n.fetch_add(1, Ordering::SeqCst);
                    Ok(99)
                }
            })
            .await
        });
        tokio::task::yield_now().await;
        release.notify_waiters();

        assert_eq!(t1.await.unwrap(), Ok(10));
        assert_eq!(t2.await.unwrap(), Ok(10));
        assert_eq!(calls.load(Ordering::SeqCst), 1);

        // Errors are not cached.
        assert_eq!(cache.once(Some("err"), || async { Err("boom") }).await, Err("boom"));
        assert_eq!(cache.once(Some("err"), || async { Ok(7) }).await, Ok(7));

        // Capacity is 2 (`k1`, `err` currently cached); inserting `k3` evicts `k1`.
        assert_eq!(cache.once(Some("k3"), || async { Ok(30) }).await, Ok(30));
        assert_eq!(cache.done.len(), 2);
        assert_eq!(cache.once(Some("k1"), || async { Ok(11) }).await, Ok(11));
    }
}
