//! What the helpers' profiles remember (direct async calls into [`crate::agent::memory::Memory`]).

use schemars::JsonSchema;
use serde::Deserialize;

use super::registry::{ToolRegistry, Who};
use super::replies::{render, replies};
use super::shared::{ToolCallError, ToolOutcome, ToolTextResult, given};
use crate::agent::memory::{By, Note};
use crate::agent::profile::text;

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct Args {
    agent: Option<String>,
    repo: Option<String>,
    #[serde(default)]
    text: String,
}

fn scope(f: &ToolRegistry, who: &Who, a: &Args, needed: bool) -> ToolOutcome<(String, String)> {
    match who {
        Who::Helper { session: me, .. } => {
            let repo = match &a.repo {
                Some(r) => r.trim().to_string(),
                None => me.repo_name().unwrap_or_default().to_string(),
            };
            Ok((me.profile.clone().unwrap_or_default(), repo))
        }
        Who::Orchestrator(_) => {
            let repo = a.repo.as_deref().unwrap_or("").trim().to_string();
            match given(&a.agent) {
                Some(k) => Ok((profile(f, k)?, repo)),
                None if needed => Ok((profile(f, "")?, repo)),
                None => Ok((String::new(), repo)),
            }
        }
        Who::LocalReadOnly => Err(ToolCallError::denied(replies().dispatch.unknown_caller.clone())),
    }
}

fn profile(f: &ToolRegistry, key: &str) -> ToolOutcome<String> {
    let all = replies();
    let own = &all.memory.own_memory;
    let k = key.trim();
    if k == all.registry.orchestrator_name {
        return Err(ToolCallError::denied(own.clone()));
    }
    let store = &f.profile.store;
    let a = store
        .named(k)
        .or_else(|| store.agent(k))
        .or_else(|| store.orchestrators().into_iter().find(|o| o.name == k));
    match a {
        Some(a) if store.is_orchestrator(&a.id) => Err(ToolCallError::denied(own.clone())),
        Some(a) => Ok(a.id),
        None => Err(ToolCallError::not_found(text::no_profile_named(k))),
    }
}

pub(super) async fn search(f: &ToolRegistry, who: &Who, a: Args) -> ToolTextResult {
    let (agent, repo) = match scope(f, who, &a, false) {
        Ok(s) => s,
        Err(why) => return Ok(text::failed(why.as_str())),
    };
    let found = f.memory.search_memories(&agent, &repo, &a.text, 0).await;
    Ok(text::memory_found_text(&found, &agent, &repo, &a.text))
}

pub(super) async fn create(f: &ToolRegistry, who: &Who, a: Args) -> ToolTextResult {
    let (agent, repo) = match scope(f, who, &a, true) {
        Ok(s) => s,
        Err(why) => return Ok(text::failed(why.as_str())),
    };
    let by = match who {
        Who::Helper { session: me, .. } => By::Session(me.id.clone()),
        Who::Orchestrator(_) => By::Orchestrator,
        Who::LocalReadOnly => return Err(ToolCallError::denied(replies().dispatch.unknown_caller.clone())),
    };
    let m = match f
        .memory
        .write(&Note {
            agent: agent.clone(),
            text: a.text,
            repo,
            by,
        })
        .await
    {
        Ok(m) => m,
        Err(e) if matches!(who, Who::Helper { .. }) => return Err(ToolCallError::from_api_message(e)),
        Err(e) => return Ok(text::failed(&e.message)),
    };
    let r = &replies().memory;
    let place = m
        .repo
        .as_deref()
        .map(|repo| render(&r.repo_scope, &[("repo", repo)]))
        .unwrap_or_else(|| r.all_repos.clone());
    Ok(match who {
        Who::Helper { .. } => render(&r.saved_helper, &[("place", &place), ("id", &m.id)]),
        Who::Orchestrator(_) => render(&r.saved_orchestrator, &[("agent", &agent), ("place", &place), ("id", &m.id)]),
        Who::LocalReadOnly => unreachable!("LocalReadOnly rejected before memory write"),
    })
}
