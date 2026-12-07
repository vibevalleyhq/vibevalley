//! Repos and timers (direct calls into [`crate::repo::Repo`] and [`crate::cron::Scheduler`]).

use schemars::JsonSchema;
use serde::Deserialize;
use vibevalley_protocol::{ActorKind, CronRequest, CronWhen, CronWhenDaily, CronWhenEvery, CronWhenExpr, CronWhenOnce, CronWhenWeekly};

use super::registry::{ToolRegistry, Who};
use super::replies::{render, replies};
use super::shared::{EmptyArgs, LooseIdArgs, ToolApiExt, ToolCallError, ToolTextResult, given, repo_health_str};
use crate::agent::profile::text;

pub(super) async fn repos(f: &ToolRegistry, _who: &Who, _: EmptyArgs) -> ToolTextResult {
    let p = &replies().plan;
    let all = f.repo.list().await;
    if all.is_empty() {
        return Ok(render(&p.no_repos, &[("root", &f.repos_root.display().to_string())]));
    }
    let healths = f.issue.repo_health_list(f.ctx.now()).await.unwrap_or_default();
    Ok(all
        .iter()
        .map(|r| {
            let git_note = if r.git { "" } else { p.not_git_note.as_str() };
            let health_note = match healths.iter().find(|h| h.repo == r.name) {
                Some(h) => format!(
                    " [health={}, open={}, blocked={}, stuck={}]",
                    repo_health_str(h.status),
                    h.open_issues,
                    h.blocked_issues,
                    h.stuck_issues
                ),
                None => String::new(),
            };
            format!("- {}{git_note}{health_note}", r.name)
        })
        .collect::<Vec<_>>()
        .join("\n"))
}

pub(super) async fn cron_list(f: &ToolRegistry, _who: &Who, _: EmptyArgs) -> ToolTextResult {
    let all = f.cron.list().await.tool_msg()?;
    if all.is_empty() {
        return Ok(replies().plan.no_crons.clone());
    }
    let names: std::collections::HashMap<String, String> = f.chat.channels().into_iter().map(|c| (c.id, c.name)).collect();
    Ok(all
        .iter()
        .map(|c| text::cron_line(c, names.get(&c.channel).map(String::as_str).unwrap_or("?")))
        .collect::<Vec<_>>()
        .join("\n"))
}

pub(super) async fn cron_delete(f: &ToolRegistry, _who: &Who, a: LooseIdArgs) -> ToolTextResult {
    let id = a.id.trim().to_string();
    let name = f.cron.find(&id).await.ok().map(|c| c.name);
    Ok(match f.cron.remove(&id).await {
        Ok(_) => render(&replies().plan.cron_deleted, &[("name", &name.unwrap_or(id))]),
        Err(e) => text::failed(&e.message),
    })
}

#[derive(Deserialize, JsonSchema)]
#[serde(tag = "kind", rename_all = "lowercase")]
pub(super) enum When {
    Once {
        #[serde(default)]
        at: String,
    },
    Every {
        #[serde(default)]
        minutes: f64,
    },
    Daily {
        #[serde(default)]
        time: String,
    },
    Weekly {
        #[serde(default)]
        days: Vec<f64>,
        #[serde(default)]
        time: String,
    },
    Cron {
        #[serde(default)]
        expr: String,
    },
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct CronArgs {
    #[serde(default)]
    #[schemars(required)]
    name: String,
    #[serde(default)]
    #[schemars(required)]
    text: String,
    channel: Option<String>,
    agent: Option<String>,
    repo: Option<String>,
    when: When,
    tz: Option<String>,
}

pub(super) async fn cron_create(f: &ToolRegistry, who: &Who, a: CronArgs) -> ToolTextResult {
    create(f, who, a).await.or_else(|why| Ok(text::failed(why.as_str())))
}

async fn create(f: &ToolRegistry, who: &Who, a: CronArgs) -> ToolTextResult {
    let p = &replies().plan;
    let Who::Orchestrator(here) = who else {
        return Err(ToolCallError::denied(p.cron_orchestrator_only.clone()));
    };
    let mut channel = f.chat.top_of(&here.channel);
    if let Some(name) = given(&a.channel) {
        channel = f
            .chat
            .channel_by_name(name)
            .ok_or_else(|| ToolCallError::not_found(render(&p.channel_not_found, &[("name", name)])))?;
    }
    let when = match a.when {
        When::Once { at } => {
            let ms = parse_time(&at).ok_or_else(|| {
                let shown = if at.is_empty() { p.empty_placeholder.as_str() } else { &at };
                ToolCallError::invalid_input(render(&p.invalid_at, &[("at", shown)]))
            })?;
            CronWhen::Once(CronWhenOnce { at: ms })
        }
        When::Every { minutes } => CronWhen::Every(CronWhenEvery {
            minutes: minutes.round() as i64,
        }),
        When::Daily { time } => CronWhen::Daily(CronWhenDaily { time }),
        When::Weekly { days, time } => CronWhen::Weekly(CronWhenWeekly {
            days: days.into_iter().map(|d| d.trunc() as i64).collect(),
            time,
        }),
        When::Cron { expr } => CronWhen::Cron(CronWhenExpr { expr }),
    };
    let req = CronRequest {
        name: a.name.trim().into(),
        text: a.text.trim().into(),
        channel: Some(channel.id.clone()),
        agent: given(&a.agent).map(Into::into),
        repo: given(&a.repo).map(Into::into),
        when,
        tz: given(&a.tz).map(Into::into),
    };
    let actor = if here.user { ActorKind::User } else { ActorKind::Agent };
    let resolved_agent = req.agent.as_deref().and_then(|name| f.profile.named(name).map(|p| p.id));
    let made = f
        .cron
        .add_resolved(req, actor, channel.id.clone(), channel.name.clone(), channel.repo.clone(), resolved_agent)
        .await
        .tool_msg()?;
    let line = text::cron_line(&made, &channel.name);
    Ok(if made.pending {
        render(&p.cron_created_pending, &[("line", &line)])
    } else {
        render(&p.cron_created, &[("line", &line)])
    })
}

fn parse_time(s: &str) -> Option<i64> {
    let text = s.trim();
    if text.is_empty() {
        return None;
    }
    if let Ok(t) = text.parse::<jiff::Timestamp>() {
        return Some(t.as_millisecond());
    }
    let local = text.parse::<jiff::civil::DateTime>().ok()?;
    local
        .to_zoned_datetime(jiff::tz::TimeZone::system())
        .ok()
        .map(|z| z.timestamp().as_millisecond())
}
