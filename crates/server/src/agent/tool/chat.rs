//! Channels and threads.

use schemars::JsonSchema;
use serde::Deserialize;
use vibevalley_protocol::{Actor, AgentRole, ChannelUpdate};

use super::registry::{ToolRegistry, Who};
use super::replies::{render, replies};
use super::shared::{EmptyArgs, ToolApiExt, ToolCallError, ToolTextResult, given};
use crate::agent::profile::text;
use crate::channel::{AddressedMessage, ReadOptions, Speaking, Spoken};
use crate::context::text::{Untrusted, format_note_view_context};

/// `messageLine`: line breaks are marked, so no message can pass for a header.
pub fn message_line(m: &AddressedMessage) -> String {
    let r = &replies().chat;
    let from = match &m.actor {
        Actor::Agent { role: AgentRole::Worker, .. } => format!("{} {}", m.from, m.name),
        _ => m.name.clone(),
    };
    let head = if m.number == 0 {
        format!("[input={} from={from}]", m.id)
    } else {
        let reply = m.reply_to.map(|n| format!(" reply={n}")).unwrap_or_default();
        format!("[target={} msg={}{reply} from={from}]", m.target, m.number)
    };
    if m.deleted == Some(true) {
        return render(&r.deleted_line, &[("head", &head)]);
    }
    let files: String = m
        .attachments
        .iter()
        .flatten()
        .map(|a| {
            let name = Untrusted::new("attachment-name", &a.name).fence_inline();
            render(&r.attachment_line, &[("name", &name), ("path", &a.path)])
        })
        .collect();
    let made = m
        .note
        .as_ref()
        .map(|a| {
            let title = Untrusted::new("note-title", &a.title).fence_inline();
            let version = a.version.to_string();
            render(&r.note_line, &[("title", &title), ("version", &version), ("id", &a.id)])
        })
        .unwrap_or_default();
    let view = m
        .view_context
        .as_ref()
        .map(|vc| format!("\n  │ {}", format_note_view_context(vc).replace('\n', "\n  │ ")))
        .unwrap_or_default();
    let edited = if m.edited == Some(true) { r.edited_tag.as_str() } else { "" };
    format!("{head}{edited} {}{files}{made}{view}", m.text.trim().replace('\n', "\n  │ "))
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct ReadArgs {
    id: Option<String>,
    #[serde(default)]
    unread: bool,
    before: Option<i64>,
    limit: Option<i64>,
}

pub(super) async fn read(f: &ToolRegistry, who: &Who, a: ReadArgs) -> ToolTextResult {
    let (me, target) = match who {
        Who::Orchestrator(r) => {
            let target = given(&a.id).map(String::from).unwrap_or_else(|| f.chat.address_of(&r.channel).1);
            (f.chat.orchestrator_in(&r.channel), Some(target))
        }
        Who::Helper { session: h, .. } => (h.id.clone(), given(&a.id).map(String::from)),
        Who::LocalReadOnly => return Err(ToolCallError::denied(replies().dispatch.unknown_caller.clone())),
    };
    let opt = ReadOptions {
        target,
        unread: a.unread,
        before: a.before.filter(|b| *b != 0),
        limit: a.limit.filter(|b| *b != 0),
    };
    let rep = &replies().chat;
    Ok(match f.chat.read(&me, opt).await {
        Ok(r) => match r.messages.first() {
            None if a.unread => render(&rep.no_unread_in, &[("target", &r.target)]),
            None => render(&rep.no_messages_in, &[("target", &r.target)]),
            Some(first) => {
                let older = if r.older {
                    let before = first.number.to_string();
                    render(&rep.older_hint, &[("before", &before)])
                } else {
                    String::new()
                };
                let lines: Vec<String> = r.messages.iter().map(message_line).collect();
                render(&rep.read_header, &[("target", &r.target), ("older", &older), ("lines", &lines.join("\n"))])
            }
        },
        Err(e) => render(&rep.cannot_read, &[("msg", &e.message)]),
    })
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct SendArgs {
    #[serde(default)]
    #[schemars(required)]
    text: String,
    id: Option<String>,
    #[serde(default)]
    anyway: bool,
    #[serde(default)]
    confirm: bool,
    #[serde(rename = "replyTo")]
    reply_to: Option<i64>,
}

pub(super) async fn send(f: &ToolRegistry, who: &Who, a: SendArgs) -> ToolTextResult {
    let Who::Helper { session: me, .. } = who else {
        return Err(ToolCallError::denied(replies().chat.orchestrator_no_send.clone()));
    };
    let spoken = f
        .chat
        .speak(Speaking {
            from: me.id.clone(),
            text: a.text,
            run: None,
            target: given(&a.id).map(String::from),
            anyway: a.anyway,
            confirm: a.confirm,
            reply: a.reply_to,
        })
        .await
        .tool_msg()?;
    Ok(spoken_text(&spoken))
}

pub(super) async fn unread(f: &ToolRegistry, who: &Who, _: EmptyArgs) -> ToolTextResult {
    let me = match who {
        Who::Orchestrator(r) => f.chat.orchestrator_in(&r.channel),
        Who::Helper { session: h, .. } => h.id.clone(),
        Who::LocalReadOnly => return Err(ToolCallError::denied(replies().dispatch.unknown_caller.clone())),
    };
    let rep = &replies().chat;
    let rows = f.chat.unread(&me, None).await;
    let Some(first) = rows.first() else {
        return Ok(rep.no_unread.clone());
    };
    let mut lines: Vec<String> = rows
        .iter()
        .map(|r| {
            let count = r.unread.to_string();
            let mut line = render(&rep.unread_row, &[("channel", &r.channel), ("count", &count)]);
            if r.mentions_you {
                line += &rep.mentions_you;
            }
            if let Some(latest) = r.latest.as_deref().filter(|l| !l.is_empty()) {
                line += &render(&rep.latest_suffix, &[("latest", latest)]);
            }
            line
        })
        .collect();
    lines.push(render(&rep.unread_next_step, &[("channel", &first.channel)]));
    Ok(lines.join("\n"))
}

pub(super) async fn channels(f: &ToolRegistry, _who: &Who, _: EmptyArgs) -> ToolTextResult {
    let list = f.chat.list().await.tool_msg()?;
    Ok(list
        .iter()
        .map(|c| {
            format!(
                "- {}",
                text::channel_line(c.name.as_deref().unwrap_or(""), c.default, &c.description, c.repo.as_deref().unwrap_or(""))
            )
        })
        .collect::<Vec<_>>()
        .join("\n"))
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct OpenArgs {
    #[serde(default)]
    #[schemars(required)]
    name: String,
    #[serde(default)]
    description: String,
    #[serde(default)]
    repo: String,
}

pub(super) async fn open(f: &ToolRegistry, _who: &Who, a: OpenArgs) -> ToolTextResult {
    let rep = &replies().chat;
    let info = f.chat.open_channel(a.name.trim(), a.description.trim(), a.repo.trim()).await.tool_msg()?;
    let repo = if info.repo.is_empty() {
        String::new()
    } else {
        render(&rep.default_repo_suffix, &[("repo", &info.repo)])
    };
    Ok(render(&rep.channel_opened, &[("name", &info.name), ("repo", &repo)]))
}

#[derive(Deserialize, JsonSchema)]
#[serde(rename_all = "camelCase")]
pub(super) struct UpdateArgs {
    #[serde(default)]
    #[schemars(required)]
    id: String,
    description: Option<String>,
    repo: Option<String>,
}

pub(super) async fn update(f: &ToolRegistry, _who: &Who, a: UpdateArgs) -> ToolTextResult {
    let rep = &replies().chat;
    let id = a.id.trim();
    let c = f
        .chat
        .channel_by_name(id)
        .or_else(|| f.chat.channels().into_iter().find(|c| c.id == id))
        .ok_or_else(|| ToolCallError::not_found(render(&rep.channel_not_found, &[("id", id)])))?;
    f.chat
        .update_channel(
            &c.id,
            ChannelUpdate {
                name: None,
                description: a.description,
                repo: a.repo,
                category: None,
                before: None,
                members: None,
            },
        )
        .await
        .tool_msg()?;
    Ok(render(&rep.channel_updated, &[("name", &c.name)]))
}

fn spoken_text(spoken: &Spoken) -> String {
    let rep = &replies().chat;
    match spoken {
        Spoken::Held { target, shown, more } => {
            let lines: Vec<String> = shown.iter().map(message_line).collect();
            let latest = if *more > 0 {
                let count = shown.len().to_string();
                render(&rep.held_latest, &[("count", &count)])
            } else {
                String::new()
            };
            let total = (shown.len() + more).to_string();
            [
                render(&rep.held_header, &[("target", target), ("count", &total), ("latest", &latest)]),
                lines.join("\n"),
                String::new(),
                rep.held_footer.clone(),
            ]
            .join("\n")
        }
        Spoken::Confirm { target, last_read } => render(&rep.confirm_top_level, &[("last_read", last_read), ("target", target)]),
        Spoken::Sent { message, target, absent } => {
            let absent = if absent.is_empty() {
                String::new()
            } else {
                let names = absent.iter().map(|m| format!("@{m}")).collect::<Vec<_>>().join(&rep.list_sep);
                render(&rep.absent_suffix, &[("names", &names)])
            };
            let number = message.number.to_string();
            render(&rep.sent, &[("target", target), ("number", &number), ("absent", &absent)])
        }
    }
}
