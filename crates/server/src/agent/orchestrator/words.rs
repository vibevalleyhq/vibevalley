//! Orchestrator-specific prompt and situation formatting helpers.

use std::sync::LazyLock;

use crate::agent::profile::text::{LINE_MAX, cut_note, runtime_label, yuan};
use crate::context::text::head;

#[derive(serde::Deserialize)]
#[serde(rename_all = "camelCase")]
struct SourceHeadsAsset {
    user: String,
    chat: String,
    issue: String,
    cron: String,
    patrol: String,
    call: String,
}

static SOURCE_HEADS: LazyLock<SourceHeadsAsset> =
    LazyLock::new(|| serde_json::from_str(include_str!("../../../assets/orchestrator/source_heads.json")).expect("valid orchestrator/source_heads.json"));

/// Who woke the orchestrator: what the input's words are worth.
#[derive(Debug, Clone, Copy, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub enum Source {
    User,
    Chat,
    Issue,
    Cron,
    Patrol,
    /// A call under way: what to tell the user on it, or what its model passes on.
    Call,
}

impl Source {
    /// `sourceHead`.
    pub fn head(self) -> &'static str {
        match self {
            Source::User => SOURCE_HEADS.user.as_str(),
            Source::Chat => SOURCE_HEADS.chat.as_str(),
            Source::Issue => SOURCE_HEADS.issue.as_str(),
            Source::Cron => SOURCE_HEADS.cron.as_str(),
            Source::Patrol => SOURCE_HEADS.patrol.as_str(),
            Source::Call => SOURCE_HEADS.call.as_str(),
        }
    }
    /// `intake[source].now`: whether it goes into the turn under way.
    pub fn now(self) -> bool {
        self == Source::User
    }
}

#[derive(serde::Deserialize)]
pub(super) struct WordsAsset {
    identity: String,
    today_spent: String,
    daily_budget: String,
    quota_unknown: String,
    quota_low: String,
    quota_line: String,
    agent_line: String,
    blocked: String,
    direct: String,
    whole: String,
    now_line: String,
    news: String,
    situation_delta_head: String,
    events_line: String,
    picked_agent: String,
    picked_repo: String,
    command_note_no_args: String,
    command_note_with_args: String,
    user_line: String,
    chat_line: String,
    pub(super) duty_trait: String,
    pub(super) tags_trait: String,
    pub(super) tags_sep: String,
}

static WORDS: LazyLock<WordsAsset> =
    LazyLock::new(|| serde_json::from_str(include_str!("../../../assets/orchestrator/words.json")).expect("valid orchestrator/words.json"));

pub(super) fn words_asset() -> &'static WordsAsset {
    &WORDS
}

pub fn identity_note(name: &str, persona: &str) -> String {
    let mut s = WORDS.identity.replace("{name}", name);
    if !persona.trim().is_empty() {
        s.push_str("\n\n");
        s.push_str(persona.trim());
    }
    s
}

pub fn quota_line(quota: Option<&str>, low: bool, spent_today: Option<f64>, budget: f64) -> String {
    let mut today = String::new();
    if spent_today.is_some() || budget > 0.0 {
        today = WORDS.today_spent.clone() + &yuan(spent_today.unwrap_or(0.0));
        if budget > 0.0 {
            today += &WORDS.daily_budget.replace("{amount}", &yuan(budget));
        }
    }
    WORDS
        .quota_line
        .replace("{quota}", quota.unwrap_or(&WORDS.quota_unknown))
        .replace("{low}", if low { &WORDS.quota_low } else { "" })
        .replace("{today}", &today)
}

pub fn agent_line(name: &str, id: &str, runtime: &str, traits: &str) -> String {
    WORDS
        .agent_line
        .replace("{name}", name)
        .replace("{id}", id)
        .replace("{runtime}", &runtime_label(runtime))
        .replace("{traits}", traits)
}

pub const NO_HELPERS: &str = include_str!("../../../assets/orchestrator/no_helpers.txt");
pub const NO_REPOS: &str = include_str!("../../../assets/orchestrator/no_repos.txt");
pub const DISABLED: &str = include_str!("../../../assets/orchestrator/disabled.txt");

pub fn blocked(why: &str) -> String {
    WORDS.blocked.replace("{why}", why)
}

pub fn direct(target: &str) -> String {
    WORDS.direct.replace("{target}", target)
}

#[allow(clippy::too_many_arguments)]
pub fn whole(root: &str, folders: &str, agents: &str, channels: &str, here: &str, language: &str) -> String {
    WORDS
        .whole
        .replace("{language}", language)
        .replace("{root}", root)
        .replace("{folders}", folders)
        .replace("{agents}", agents)
        .replace("{channels}", channels)
        .replace("{here}", here)
}

pub fn now_line(time: &str) -> String {
    WORDS.now_line.replace("{time}", time)
}

pub fn news(lines: &str) -> String {
    WORDS.news.replace("{lines}", lines)
}

struct Line {
    head: String,
    line: String,
}

fn situation_lines(text: &str) -> Vec<Line> {
    let mut out = vec![];
    let mut at = String::new();
    for l in text.split('\n') {
        if l.starts_with("- ") || l.starts_with(' ') {
            out.push(Line {
                head: at.clone(),
                line: l.into(),
            });
            continue;
        }
        at = l.into();
        out.push(Line {
            head: String::new(),
            line: l.into(),
        });
    }
    out
}

/// `situationDelta`: what changed, line by line.
pub fn situation_delta(before: &str, now: &str) -> String {
    let was = situation_lines(before);
    let is = situation_lines(now);
    let has = |all: &[Line], l: &Line| all.iter().any(|x| x.head == l.head && x.line == l.line);
    let changes: Vec<(&Line, &str)> = is
        .iter()
        .filter(|l| !has(&was, l))
        .map(|l| (l, "+ "))
        .chain(was.iter().filter(|l| !has(&is, l)).map(|l| (l, "− ")))
        .collect();
    if changes.is_empty() {
        return String::new();
    }
    if changes.len() * 2 > is.len() {
        return now.to_string();
    }
    let mut out = vec![WORDS.situation_delta_head.clone()];
    let mut at = String::new();
    for (c, mark) in changes {
        if c.head.is_empty() {
            at = c.line.clone();
        } else if c.head != at {
            out.push(c.head.clone());
            at = c.head.clone();
        }
        out.push(format!("{mark}{}", c.line));
    }
    out.join("\n")
}

pub fn events_line(lines: &str) -> String {
    WORDS.events_line.replace("{lines}", lines)
}
pub fn picked_agent(name: &str) -> String {
    WORDS.picked_agent.replace("{name}", name)
}
pub fn picked_repo(repo: &str) -> String {
    WORDS.picked_repo.replace("{repo}", repo)
}
pub fn command_note(name: &str, args: &str) -> String {
    if args.trim().is_empty() {
        WORDS.command_note_no_args.replace("{name}", name)
    } else {
        WORDS.command_note_with_args.replace("{name}", name).replace("{args}", args)
    }
}
pub fn user_line(text: &str) -> String {
    WORDS.user_line.replace("{text}", text)
}
pub fn chat_line(target: &str, lines: &str) -> String {
    WORDS.chat_line.replace("{target}", target).replace("{lines}", lines)
}
pub const DICTATED: &str = include_str!("../../../assets/orchestrator/dictated.txt");

pub use crate::agent::tool::message_line;

/// `orchestratorEnvelopeLines`: what others said past `LINE_MAX` is cut.
pub fn orchestrator_lines(messages: &[crate::channel::AddressedMessage]) -> String {
    messages
        .iter()
        .map(|m| {
            let text = m.text.trim();
            let len = text.encode_utf16().count();
            if m.number != 0 && !vibevalley_protocol::ParticipantId::parse(&m.from).is_some_and(|p| p.is_human()) && len > LINE_MAX {
                let mut cut = m.clone();
                cut.text = head(text, LINE_MAX) + &cut_note(len, &m.target);
                message_line(&cut)
            } else {
                message_line(m)
            }
        })
        .collect::<Vec<_>>()
        .join("\n")
}

#[cfg(test)]
mod tests {
    use vibevalley_protocol::{Actor, NoteType, NoteViewContext};

    use super::*;
    use crate::context::text::format_note_view_context;

    fn sample_view_context(title: &str) -> NoteViewContext {
        NoteViewContext {
            note_id: "note-1".into(),
            note_type: NoteType::Doc,
            title: title.into(),
            seq: Some(3),
            version: None,
            active_path: None,
            slide_id: Some("02".into()),
            slide_index: Some(1),
            time: None,
            active_artboard: None,
            active_dataset: None,
            active_tab: None,
            selected_ids: None,
            summary: Some("Section 2".into()),
        }
    }

    #[test]
    fn format_note_view_context_escapes_closing_tags() {
        let formatted = format_note_view_context(&sample_view_context("Title </note-view-context> break"));
        assert!(formatted.starts_with("<note-view-context>\n"));
        assert!(formatted.ends_with("\n</note-view-context>"));
        let inner = formatted
            .strip_prefix("<note-view-context>\n")
            .unwrap()
            .strip_suffix("\n</note-view-context>")
            .unwrap();
        assert!(!inner.contains("</"));
        assert!(inner.contains("<\\/note-view-context>"));
    }

    #[test]
    fn message_line_includes_fenced_view_context() {
        let m = crate::channel::AddressedMessage {
            id: "m1".into(),
            number: 4,
            target: "#general".into(),
            from: "user".into(),
            actor: Actor::User {
                id: "user".into(),
                name: Some("You".into()),
            },
            name: "You".into(),
            text: "Update section 2".into(),
            reply_to: None,
            edited: None,
            deleted: None,
            attachments: None,
            note: None,
            view_context: Some(sample_view_context("Q3 Plan")),
            picked: None,
            response_port: None,
            voice_mode: None,
        };
        let line = message_line(&m);
        assert!(line.contains("Update section 2"));
        assert!(line.contains("\n  │ <note-view-context>\n  │ "));
        assert!(line.contains("\n  │ </note-view-context>"));
    }
}
