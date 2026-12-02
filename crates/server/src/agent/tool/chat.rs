//! Channels and threads.

use schemars::JsonSchema;
use serde::Deserialize;
use vibevalley_protocol::{Actor, AgentRole, ChannelUpdate};

use super::registry::{ToolRegistry, Who};
use super::shared::{EmptyArgs, ToolApiExt, given};
use crate::agent::profile::text;
use crate::channel::{AddressedMessage, ReadOptions, Speaking, Spoken};
use crate::context::text::{Untrusted, format_note_view_context};

/// `messageLine`: line breaks are marked, so no message can pass for a header.
pub fn message_line(m: &AddressedMessage) -> String {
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
        return format!("{head} （这条已删除）");
    }
    let files: String = m
        .attachments
        .iter()
        .flatten()
        .map(|a| format!("\n  │ [附件 {}：{}]", Untrusted::new("attachment-name", &a.name).fence_inline(), a.path))
        .collect();
    let made = m
        .note
        .as_ref()
        .map(|a| {
            format!(
                "\n  │ [笔记「{}」第 {} 稿：id={}，原文用 note_content_get 读]",
                Untrusted::new("note-title", &a.title).fence_inline(),
                a.version,
                a.id
            )
        })
        .unwrap_or_default();
    let view = m
        .view_context
        .as_ref()
        .map(|vc| format!("\n  │ {}", format_note_view_context(vc).replace('\n', "\n  │ ")))
        .unwrap_or_default();
    let edited = if m.edited == Some(true) { "（改过）" } else { "" };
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

pub(super) async fn read(f: &ToolRegistry, who: &Who, a: ReadArgs) -> Result<String, String> {
    let (me, target) = match who {
        Who::Orchestrator(r) => {
            let target = given(&a.id).map(String::from).unwrap_or_else(|| f.chat.address_of(&r.channel).1);
            (f.chat.orchestrator_in(&r.channel), Some(target))
        }
        Who::Helper(h) => (h.id.clone(), given(&a.id).map(String::from)),
    };
    let opt = ReadOptions {
        target,
        unread: a.unread,
        before: a.before.filter(|b| *b != 0),
        limit: a.limit.filter(|b| *b != 0),
    };
    Ok(match f.chat.read_async(&me, opt).await {
        Ok(r) => match r.messages.first() {
            None if a.unread => format!("{} 里没有你没读的消息", r.target),
            None => format!("{} 里还没有话", r.target),
            Some(first) => {
                let older = if r.older {
                    format!("（更早的还有：before:{} 往前翻）", first.number)
                } else {
                    String::new()
                };
                let lines: Vec<String> = r.messages.iter().map(message_line).collect();
                format!("{}{older}：\n{}", r.target, lines.join("\n"))
            }
        },
        Err(e) => format!("读不了：{}", e.message),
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

pub(super) async fn send(f: &ToolRegistry, who: &Who, a: SendArgs) -> Result<String, String> {
    let Who::Helper(me) = who else {
        return Err("助手的话就是它的回答，不用这个工具发".into());
    };
    let spoken = f
        .chat
        .speak_async(Speaking {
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

pub(super) async fn unread(f: &ToolRegistry, who: &Who, _: EmptyArgs) -> Result<String, String> {
    let me = match who {
        Who::Orchestrator(r) => f.chat.orchestrator_in(&r.channel),
        Who::Helper(h) => h.id.clone(),
    };
    let rows = f.chat.unread_async(&me, None).await;
    let Some(first) = rows.first() else {
        return Ok("没有没读的消息。".into());
    };
    let mut lines: Vec<String> = rows
        .iter()
        .map(|r| {
            let mut line = format!("- {}：{} 条", r.channel, r.unread);
            if r.mentions_you {
                line += "，提到了你";
            }
            if let Some(latest) = r.latest.as_deref().filter(|l| !l.is_empty()) {
                line += &format!("，最后是 {latest}");
            }
            line
        })
        .collect();
    lines.push(format!("下一步：channel_message_list id={} unread=true", first.channel));
    Ok(lines.join("\n"))
}

pub(super) async fn channels(f: &ToolRegistry, _who: &Who, _: EmptyArgs) -> Result<String, String> {
    let list = f.chat.list_async().await.tool_msg()?;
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

pub(super) async fn open(f: &ToolRegistry, _who: &Who, a: OpenArgs) -> Result<String, String> {
    let info = f.chat.open_channel_async(a.name.trim(), a.description.trim(), a.repo.trim()).await.tool_msg()?;
    let repo = if info.repo.is_empty() {
        String::new()
    } else {
        format!("，默认仓库 {}", info.repo)
    };
    Ok(format!("开好了 #{}{repo}。", info.name))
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

pub(super) async fn update(f: &ToolRegistry, _who: &Who, a: UpdateArgs) -> Result<String, String> {
    let id = a.id.trim();
    let c = f
        .chat
        .channel_by_name(id)
        .or_else(|| f.chat.channels().into_iter().find(|c| c.id == id))
        .ok_or_else(|| format!("没有 {id} 这个频道"))?;
    f.chat
        .update_channel_async(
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
    Ok(format!("改好了 #{}。", c.name))
}

fn spoken_text(spoken: &Spoken) -> String {
    match spoken {
        Spoken::Held { target, shown, more } => {
            let lines: Vec<String> = shown.iter().map(message_line).collect();
            let latest = if *more > 0 {
                format!("（这里是最新的 {} 条）", shown.len())
            } else {
                String::new()
            };
            [
                format!("先没发：{target} 里有 {} 条你还没看过的新消息{latest}：", shown.len() + more),
                lines.join("\n"),
                String::new(),
                "看过了：要改就改了再发；原样发就加 anyway: true；不用发了就不发。".into(),
            ]
            .join("\n")
        }
        Spoken::Confirm { target, last_read } => {
            format!(
                "先没发：你刚读的是 {last_read}，这条却要发到 {target} 顶层。要回在那个串里，就把 id 写成 {last_read}；确实要发到顶层，就加 confirm: true。"
            )
        }
        Spoken::Sent { message, target, absent } => {
            let absent = if absent.is_empty() {
                String::new()
            } else {
                format!("。{} 不在场，没送到", absent.iter().map(|m| format!("@{m}")).collect::<Vec<_>>().join("、"))
            };
            format!("发出去了：{target} msg={}{absent}", message.number)
        }
    }
}
