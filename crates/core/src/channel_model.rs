//! Pure-Rust channel composer mentions, `#ref` triggers, internal link extraction,
//! receipt deduplication, and active channel stop-target resolution (`#379`).

use std::collections::{HashMap, HashSet};

use vibevalley_protocol::ParticipantId;

fn is_human_participant(raw: &str) -> bool {
    ParticipantId::parse(raw).is_some_and(|p| p.is_human())
}

fn participant_raw_id(raw: &str) -> &str {
    raw.split_once(':').map_or(raw, |(_, id)| id)
}

/// Lightweight reaction entry needed for receipt deduplication.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ReactionReceipt {
    pub emoji: String,
    pub by: Vec<String>,
}

/// Lightweight message receipt slice needed by [`latest_handed_by_message`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct MessageReceipts {
    pub id: String,
    pub reactions: Vec<ReactionReceipt>,
}

/// Lightweight session slice needed by [`active_channel_stop_target`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct StopSession {
    pub id: String,
    pub role: Option<String>,
    pub profile: Option<String>,
    pub channel: Option<String>,
    pub free_user: bool,
    pub working: bool,
}

/// Lightweight channel slice needed by [`active_channel_stop_target`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct StopChannel {
    pub id: String,
    pub kind: String,
    pub peer: Option<String>,
}

/// A picked display mention mapped back to its canonical wire token (`@名字` -> `@agent:id`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PickedMention {
    pub shown: String,
    pub token: String,
}

/// Active `@name` or `#ref` trigger before a UTF-16 caret offset.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ComposerTrigger {
    pub start: u32,
    pub query: String,
}

/// One extracted internal `/chat/...?m=N` message link.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct LinkedChatMessage {
    pub channel: String,
    pub number: u32,
}

/// One message ID paired with the automated participants whose latest `👀` receipt landed on it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct HandedReceiptGroup {
    pub message_id: String,
    pub participants: Vec<String>,
}

fn utf16_to_byte(s: &str, utf16_offset: usize) -> usize {
    let mut acc = 0usize;
    for (byte_idx, ch) in s.char_indices() {
        if acc >= utf16_offset {
            return byte_idx;
        }
        acc += ch.len_utf16();
    }
    s.len()
}

fn byte_to_utf16(s: &str, byte_idx: usize) -> usize {
    s[..byte_idx.min(s.len())].encode_utf16().count()
}

fn is_mention_boundary(ch: char) -> bool {
    ch.is_whitespace() || ch.is_ascii_punctuation() || is_unicode_punctuation(ch)
}

fn is_unicode_punctuation(ch: char) -> bool {
    matches!(
        ch,
        '，' | '。' | '、' | '；' | '：' | '！' | '？' | '（' | '）' | '【' | '】' | '「' | '」' | '『' | '』' | '《' | '》' | '—' | '…' | '·' | '\u{2018}'
            ..='\u{201F}'
    )
}

/// Replaces each picked `@名字` in `text` (when followed by whitespace, punctuation, or end) with its canonical token.
pub fn spelled_out(text: &str, picked: &[PickedMention]) -> String {
    let mut out = text.to_owned();
    for p in picked {
        if p.shown.is_empty() {
            continue;
        }
        let mut from = 0usize;
        while from <= out.len().saturating_sub(p.shown.len()) {
            let Some(rel) = out[from..].find(&p.shown) else {
                break;
            };
            let at = from + rel;
            let after_idx = at + p.shown.len();
            let after_ok = out[after_idx..].chars().next().is_none_or(is_mention_boundary);
            if after_ok {
                out.replace_range(at..after_idx, &p.token);
                break;
            }
            let step = out[at..].chars().next().map_or(1, char::len_utf8);
            from = at + step;
        }
    }
    out
}

fn is_latin_letter(ch: char) -> bool {
    ch.is_ascii_alphabetic() || matches!(ch as u32, 0x00C0..=0x00D6 | 0x00D8..=0x00F6 | 0x00F8..=0x024F | 0x1E00..=0x1EFF)
}

/// Detects an active `@query` mention before UTF-16 `caret` (not preceded by a Latin letter, digit, `_`, or `@`).
pub fn typed_mention_trigger(text: &str, caret_utf16: i32) -> Option<ComposerTrigger> {
    let total_utf16 = text.encode_utf16().count();
    if caret_utf16 < 0 || (caret_utf16 as usize) > total_utf16 {
        return None;
    }
    let head = &text[..utf16_to_byte(text, caret_utf16 as usize)];
    let at_byte = head.rfind('@')?;
    let query = &head[at_byte + 1..];
    if !query.chars().all(|c| c.is_alphanumeric() || c == '_') {
        return None;
    }
    if at_byte > 0 {
        let prev = head[..at_byte].chars().next_back()?;
        if is_latin_letter(prev) || prev.is_numeric() || prev == '_' || prev == '@' {
            return None;
        }
    }
    Some(ComposerTrigger {
        start: byte_to_utf16(text, at_byte) as u32,
        query: query.to_owned(),
    })
}

/// Detects an active `#query` reference before UTF-16 `caret` (not preceded by a letter, digit, `_`, `#`, or `&`).
pub fn typed_hash_ref_trigger(text: &str, caret_utf16: i32) -> Option<ComposerTrigger> {
    let total_utf16 = text.encode_utf16().count();
    if caret_utf16 < 0 || (caret_utf16 as usize) > total_utf16 {
        return None;
    }
    let head = &text[..utf16_to_byte(text, caret_utf16 as usize)];
    let hash_byte = head.rfind('#')?;
    let query = &head[hash_byte + 1..];
    if !query.chars().all(|c| c.is_alphanumeric() || c == '_' || c == '-') {
        return None;
    }
    if hash_byte > 0 {
        let prev = head[..hash_byte].chars().next_back()?;
        if prev.is_alphanumeric() || prev == '_' || prev == '#' || prev == '&' {
            return None;
        }
    }
    Some(ComposerTrigger {
        start: byte_to_utf16(text, hash_byte) as u32,
        query: query.to_owned(),
    })
}

fn is_uuid_36(s: &str) -> bool {
    s.len() == 36 && s.bytes().all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b) || b == b'-')
}

/// Extracts up to 3 distinct internal `/chat[/<uuid>]?m=<N>` message links from `text`.
pub fn extract_linked_messages(text: &str, valid_channel_ids: &[String], default_channel_id: Option<&str>, host: &str) -> Vec<LinkedChatMessage> {
    let valid: HashSet<&str> = valid_channel_ids.iter().map(String::as_str).collect();
    let mut out: Vec<LinkedChatMessage> = Vec::new();
    let mut search_from = 0usize;
    while search_from < text.len() && out.len() < 3 {
        let Some(rel) = text[search_from..].find("/chat") else {
            break;
        };
        let chat_pos = search_from + rel;
        search_from = chat_pos + 5;

        // Check prefix: either `http(s)://<host>` or start / whitespace / delimiter.
        let mut link_host: Option<&str> = None;
        let prefix = &text[..chat_pos];
        let scheme_pos = [prefix.rfind("http://"), prefix.rfind("https://")].into_iter().flatten().max();
        let valid_prefix = if let Some(scheme_pos) = scheme_pos {
            let after_scheme = if prefix[scheme_pos..].starts_with("https://") {
                &prefix[scheme_pos + 8..]
            } else {
                &prefix[scheme_pos + 7..]
            };
            if !after_scheme.is_empty() && !after_scheme.contains('/') && !after_scheme.chars().any(char::is_whitespace) {
                link_host = Some(after_scheme);
                true
            } else {
                prefix
                    .chars()
                    .next_back()
                    .is_none_or(|c| c.is_whitespace() || matches!(c, '(' | '[' | '「' | '『' | '"' | '\'' | '`'))
            }
        } else {
            prefix
                .chars()
                .next_back()
                .is_none_or(|c| c.is_whitespace() || matches!(c, '(' | '[' | '「' | '『' | '"' | '\'' | '`'))
        };
        if !valid_prefix {
            continue;
        }

        let tail = &text[chat_pos + 5..];
        let (chan_id_opt, after_chan) = if let Some(rest) = tail.strip_prefix('/') {
            if rest.len() >= 36 && is_uuid_36(&rest[..36]) {
                (Some(&rest[..36]), &rest[36..])
            } else {
                continue;
            }
        } else {
            (None, tail)
        };
        let Some(after_q) = after_chan.strip_prefix("?m=") else {
            continue;
        };
        let digits_len = after_q.bytes().take_while(|b| b.is_ascii_digit()).count();
        if digits_len == 0 {
            continue;
        }
        let Ok(number) = after_q[..digits_len].parse::<u32>() else {
            continue;
        };
        let resolved_channel = match chan_id_opt {
            Some(cid) => valid.contains(cid).then_some(cid),
            None => {
                if link_host.is_none() || link_host == Some(host) {
                    default_channel_id
                } else {
                    None
                }
            }
        };
        if let Some(ch) = resolved_channel
            && !out.iter().any(|l| l.channel == ch && l.number == number)
        {
            out.push(LinkedChatMessage {
                channel: ch.to_owned(),
                number,
            });
        }
    }
    out
}

/// Maps each message ID to automated non-human participants whose latest `👀` receipt landed on that message.
pub fn latest_handed_by_message(messages: &[MessageReceipts]) -> Vec<HandedReceiptGroup> {
    let mut latest_by_participant: HashMap<&str, &str> = HashMap::new();
    let mut participant_order: Vec<&str> = Vec::new();
    for m in messages {
        for r in &m.reactions {
            if r.emoji != "👀" {
                continue;
            }
            for participant in &r.by {
                if !is_human_participant(participant) {
                    if !latest_by_participant.contains_key(participant.as_str()) {
                        participant_order.push(participant.as_str());
                    }
                    latest_by_participant.insert(participant.as_str(), m.id.as_str());
                }
            }
        }
    }
    let mut by_msg: HashMap<&str, Vec<String>> = HashMap::new();
    let mut msg_order: Vec<&str> = Vec::new();
    for participant in participant_order {
        if let Some(&msg_id) = latest_by_participant.get(participant) {
            if !by_msg.contains_key(msg_id) {
                msg_order.push(msg_id);
            }
            by_msg.entry(msg_id).or_default().push(participant.to_owned());
        }
    }
    msg_order
        .into_iter()
        .map(|msg_id| HandedReceiptGroup {
            message_id: msg_id.to_owned(),
            participants: by_msg.remove(msg_id).unwrap_or_default(),
        })
        .collect()
}

/// Resolves the active running session ID inside `channel` (worker or channel-scoped orchestrator), never crossing channels.
pub fn active_channel_stop_target(sessions: &[StopSession], channel: Option<&StopChannel>, orchestrator: &str) -> Option<String> {
    if sessions.is_empty() {
        return None;
    }
    let active_orch = |agent_id: &str| {
        sessions.iter().find(|s| {
            s.role.as_deref() == Some("orchestrator")
                && (s.profile.as_deref() == Some(agent_id) || s.id == agent_id)
                && s.working
                && (channel.is_none() || s.channel.is_none() || s.channel.as_deref() == channel.map(|c| c.id.as_str()))
        })
    };
    if let Some(ch) = channel
        && ch.kind == "direct"
        && let Some(peer) = ch.peer.as_deref().map(participant_raw_id)
    {
        if let Some(worker) = sessions.iter().find(|s| {
            s.role.as_deref() == Some("worker")
                && !s.free_user
                && s.working
                && (s.id == peer || s.profile.as_deref() == Some(peer) || s.channel.as_deref() == Some(ch.id.as_str()))
        }) {
            return Some(worker.id.clone());
        }
        return active_orch(peer).map(|s| s.id.clone());
    }
    if let Some(ch) = channel
        && let Some(worker) = sessions
            .iter()
            .find(|s| s.role.as_deref() == Some("worker") && !s.free_user && s.working && s.channel.as_deref() == Some(ch.id.as_str()))
    {
        return Some(worker.id.clone());
    }
    if let Some(orch) = active_orch(orchestrator) {
        return Some(orch.id.clone());
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn spelled_out_and_triggers_respect_boundaries_and_utf16() {
        let picked = vec![PickedMention {
            shown: "@沈括".into(),
            token: "@agent:arch".into(),
        }];
        assert_eq!(spelled_out("请 @沈括 评审一下", &picked), "请 @agent:arch 评审一下");
        assert_eq!(spelled_out("不要替换 @沈括君", &picked), "不要替换 @沈括君");

        assert!(typed_mention_trigger("a@b.com", 3).is_none());
        let m = typed_mention_trigger("你好@周", 4).unwrap();
        assert_eq!(m.start, 2);
        assert_eq!(m.query, "周");

        assert!(typed_hash_ref_trigger("a#b", 3).is_none());
        let h = typed_hash_ref_trigger("看 #123", 6).unwrap();
        assert_eq!(h.start, 2);
        assert_eq!(h.query, "123");
    }

    #[test]
    fn extracts_internal_chat_links_with_dedup_and_host_check() {
        let valid = vec!["11111111-1111-1111-1111-111111111111".to_owned()];
        let text = "see /chat?m=5 and https://local.vv/chat/11111111-1111-1111-1111-111111111111?m=9 and /chat?m=5";
        let links = extract_linked_messages(text, &valid, Some("general"), "local.vv");
        assert_eq!(
            links,
            vec![
                LinkedChatMessage {
                    channel: "general".into(),
                    number: 5
                },
                LinkedChatMessage {
                    channel: "11111111-1111-1111-1111-111111111111".into(),
                    number: 9
                },
            ]
        );
    }
}
