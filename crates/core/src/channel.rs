//! The chat as the state keeps it, the order pages show its channels in, and how a follower merges messages.

use vibevalley_protocol::*;

use crate::rules::{actor_role_of, compare_text};

/// The state keeps at most these many channels; the database keeps all.
const KEEP_CHANNELS: usize = 100;

fn empty_chat() -> Chat {
    Chat {
        channels: vec![],
        user_mentions: vec![],
    }
}

/// `withUserMentions`.
pub(crate) fn with_user_mentions(chat: &mut Option<Chat>, mentions: Vec<UserMention>) {
    chat.get_or_insert_with(empty_chat).user_mentions = mentions;
}

/// `withMessage`: news when its number is past what the state knows of its
/// channel, or when the state does not keep that channel.
pub(crate) fn with_message(chat: &mut Option<Chat>, m: &ChatMessage) -> bool {
    let Some(chat) = chat else { return true };
    let Some(c) = chat.channels.iter_mut().find(|x| x.id == m.channel) else {
        return true;
    };
    if m.number <= c.last_number.unwrap_or(0) {
        return false;
    }
    c.last_number = Some(m.number);
    true
}

/// Keeps at most `KEEP_CHANNELS`, dropping the quietest threads.
pub(crate) fn trim_channels(channels: &mut Vec<Channel>) {
    if channels.len() > KEEP_CHANNELS {
        let top = |x: &Channel| i32::from(x.r#type != ChannelType::Thread);
        let mut ranked: Vec<&Channel> = channels.iter().collect();
        ranked.sort_by(|a, b| top(b).cmp(&top(a)).then(b.last_number.unwrap_or(0).cmp(&a.last_number.unwrap_or(0))));
        let keep: std::collections::HashSet<String> = ranked[..KEEP_CHANNELS].iter().map(|x| x.id.clone()).collect();
        channels.retain(|x| keep.contains(&x.id));
    }
}

/// Keeps at most `KEEP_CHANNELS`, dropping the quietest threads and sorting by id.
pub(crate) fn trim_and_sort_channels(channels: &mut Vec<Channel>) {
    trim_channels(channels);
    channels.sort_by(|a, b| compare_text(&a.id, &b.id));
}

/// The order the collab slice sends channels in, which every page shows as it comes (a page only filters): the default
/// channel first; open ones before archived ones; open ones the user placed (`position`) first, ascending, then the
/// rest by latest activity (`last.at`, else `at`), newest first; archived ones by when they were archived, newest
/// first; ties by id.
pub fn sort_channels_for_sidebar(channels: &mut [Channel]) {
    let activity = |c: &Channel| c.last.as_ref().map_or(c.at, |l| l.at);
    channels.sort_by(|a, b| {
        b.default
            .cmp(&a.default)
            .then(a.archived.is_some().cmp(&b.archived.is_some()))
            .then(b.archived.cmp(&a.archived))
            .then(a.position.is_none().cmp(&b.position.is_none()))
            .then(a.position.cmp(&b.position))
            .then(activity(b).cmp(&activity(a)))
            .then_with(|| compare_text(&a.id, &b.id))
    });
}

/// What a follower of one channel holds after `more` arrives (a `channel.message.list` page or a `channel.follow`
/// event): one copy per message number, ascending. An arriving copy replaces the held one unless its `revision` is
/// older: a page read and an event can cross in flight. `mergeChannelMessages` in `packages/protocol/src/store` is its
/// client half, held to this by `crates/protocol/golden/channel_messages.json`.
pub fn merge_channel_messages(held: &mut Vec<ChatMessage>, more: &[ChatMessage]) {
    for m in more {
        match held.binary_search_by_key(&m.number, |h| h.number) {
            Ok(at) if m.revision < held[at].revision => {}
            Ok(at) => held[at] = m.clone(),
            Err(at) => held.insert(at, m.clone()),
        }
    }
}

/// `withChannel`: beyond `KEEP_CHANNELS` the quietest threads go.
pub(crate) fn with_channel(chat: &mut Option<Chat>, c: Channel) {
    let base = chat.get_or_insert_with(empty_chat);
    base.channels.retain(|x| x.id != c.id);
    base.channels.push(c);
    trim_and_sort_channels(&mut base.channels);
}

/// `forUser`: whether a message is for the user to read.
pub fn for_user(m: &ChatMessage, notify: Notify) -> bool {
    let mentions_user = m
        .mentions
        .iter()
        .any(|x| x == EVERYONE || ParticipantId::parse(x).is_some_and(|p| p.is_human()));
    if m.actor.is_human() || notify == Notify::None {
        return false;
    }
    if notify == Notify::Mentions {
        return mentions_user;
    }
    match m.kind {
        MessageKind::Report | MessageKind::Dispatch => true,
        MessageKind::Chat => actor_role_of(&m.actor) == Some(AgentRole::Orchestrator) || mentions_user,
        MessageKind::Notice => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    struct Lcg(u64);
    impl Lcg {
        fn below(&mut self, n: u64) -> u64 {
            self.0 = self.0.wrapping_mul(6_364_136_223_846_793_005).wrapping_add(1_442_695_040_888_963_407);
            (self.0 >> 33) % n
        }
    }

    fn message(number: i64, revision: i64) -> ChatMessage {
        ChatMessage {
            id: format!("m-{number}"),
            number,
            channel: "general".into(),
            from: "agent:orchestrator".into(),
            actor: Actor::System {
                id: "system".into(),
                name: None,
            },
            name: "orchestrator".into(),
            agent: None,
            kind: MessageKind::Chat,
            text: format!("{number}.{revision}"),
            mentions: vec![],
            session: None,
            run: None,
            outcome: None,
            spent: None,
            spoken: false,
            send_key: None,
            at: number * 1000,
            revision,
            reply_to: None,
            edited: (revision > number).then_some(revision * 1000),
            deleted: None,
            pinned: None,
            reactions: vec![],
            attachments: vec![],
            embeds: vec![],
            note: None,
            view_context: None,
        }
    }

    /// What a follower sees arrive: the newest page first, then events (new messages, edits, copies older than held
    /// ones), and older pages read late, some with copies older than an edit already heard.
    fn arrivals(rng: &mut Lcg) -> Vec<Vec<ChatMessage>> {
        let mut revision_of: Vec<i64> = (0..=40).collect();
        let mut out = vec![(21..=40).map(|n| message(n, n)).collect::<Vec<_>>()];
        let mut next = 41_i64;
        let mut revision = 40_i64;
        for step in 0..40 {
            let roll = rng.below(10);
            let batch = if step % 10 == 9 {
                let to = 1 + rng.below(20) as i64;
                ((to - 5).max(1)..=to)
                    .map(|n| message(n, revision_of[n as usize] - i64::from(rng.below(3) == 0)))
                    .collect()
            } else if roll < 4 {
                let n = 1 + rng.below(next as u64 - 1) as i64;
                revision += 1;
                revision_of[n as usize] = revision;
                vec![message(n, revision)]
            } else if roll < 6 {
                let n = 1 + rng.below(next as u64 - 1) as i64;
                vec![message(n, revision_of[n as usize] - 1)]
            } else {
                revision += 1;
                revision_of.push(revision);
                next += 1;
                vec![message(next - 1, revision)]
            };
            out.push(batch);
        }
        out
    }

    #[test]
    fn a_follower_keeps_the_newest_copy_of_each_message_in_number_order() {
        let mut held = vec![];
        merge_channel_messages(&mut held, &[message(3, 3), message(1, 1)]);
        merge_channel_messages(&mut held, &[message(1, 5), message(2, 2), message(3, 2)]);
        let kept: Vec<_> = held.iter().map(|m| (m.number, m.revision)).collect();
        assert_eq!(kept, [(1, 5), (2, 2), (3, 3)]);
    }

    fn channel(id: &str, at: i64) -> Channel {
        Channel {
            id: id.into(),
            r#type: ChannelType::Channel,
            default: false,
            peer: None,
            orchestrator: None,
            members: None,
            parent: None,
            category: String::new(),
            position: None,
            archived: None,
            notify: Notify::All,
            root: None,
            root_number: None,
            name: Some(id.into()),
            description: String::new(),
            repo: None,
            subject_kind: None,
            subject_id: None,
            last_number: None,
            replies: 0,
            read: None,
            unread: None,
            title: id.into(),
            last: None,
            at,
        }
    }

    #[test]
    fn the_sidebar_puts_the_default_first_then_placed_then_recent_then_archived() {
        let mut channels = vec![
            Channel {
                archived: Some(5),
                ..channel("archived-first", 1)
            },
            Channel {
                archived: Some(9),
                ..channel("archived-last", 1)
            },
            channel("quiet", 1),
            Channel {
                last: Some(ChannelLast {
                    at: 50,
                    ..ChannelLast::default()
                }),
                ..channel("busy", 2)
            },
            Channel {
                position: Some(1),
                ..channel("placed-second", 0)
            },
            Channel {
                position: Some(0),
                ..channel("placed-first", 0)
            },
            Channel {
                default: true,
                ..channel("general", 0)
            },
        ];
        sort_channels_for_sidebar(&mut channels);
        let ids: Vec<_> = channels.iter().map(|c| c.id.as_str()).collect();
        assert_eq!(
            ids,
            ["general", "placed-first", "placed-second", "busy", "quiet", "archived-last", "archived-first"]
        );
    }

    /// The merge clients do, pinned for TypeScript: `packages/protocol/src/store/store.test.ts` merges these batches
    /// into nothing and must reach `final`. `just gen-goldens` rewrites the file after a deliberate change.
    #[test]
    fn the_shared_golden_merges_to_the_same_messages() {
        let path = format!("{}/../protocol/golden/channel_messages.json", env!("CARGO_MANIFEST_DIR"));
        let batches = arrivals(&mut Lcg(11));
        let mut held = vec![];
        for batch in &batches {
            merge_channel_messages(&mut held, batch);
        }
        let golden = serde_json::json!({ "batches": batches, "final": held });
        if std::env::var_os("VIBEVALLEY_WRITE_GOLDENS").is_some() {
            std::fs::write(&path, format!("{}\n", serde_json::to_string_pretty(&golden).expect("golden json"))).expect("write golden");
        }
        // Compared as JSON values: the formatter may lay the file out its own way.
        let kept: serde_json::Value = serde_json::from_str(&std::fs::read_to_string(&path).unwrap_or_default()).unwrap_or_default();
        assert_eq!(kept, golden, "{path} is stale: run `just gen-goldens`");
    }
}

/// Messages by the same sender within this many milliseconds share one header.
const RUN_MS: i64 = 5 * 60_000;

/// Which messages join the run above them and which start a new day: a run breaks at a reply, after a message
/// with reactions or a thread, at a notice, after five minutes, and at a new day.
pub fn fold_feed(entries: &[FeedFoldEntry]) -> Vec<FeedFoldRow> {
    let mut day: Option<&str> = None;
    entries
        .iter()
        .enumerate()
        .map(|(i, e)| {
            let new_day = day != Some(e.day_key.as_str());
            day = Some(e.day_key.as_str());
            let continues = !new_day
                && i.checked_sub(1).and_then(|p| entries.get(p)).is_some_and(|before| {
                    !e.is_reply
                        && !before.has_reactions
                        && !before.starts_thread
                        && !e.sender.is_empty()
                        && before.sender == e.sender
                        && e.at - before.at < RUN_MS
                        && before.day_key == e.day_key
                });
            FeedFoldRow { continues, new_day }
        })
        .collect()
}

/// The switcher's rows for `query`, best first, as indices into `targets`: a leading `#` keeps channels and threads,
/// `@` keeps people (full-width `＃` and `＠` too); labels that start with the words come first, then the most unread,
/// the newest, and the id. `spelled` says whether a label contains the words (case and pinyin are its business).
pub fn rank_switch_targets(targets: &[SwitchTarget], query: &str, max: usize, spelled: impl Fn(&str, &str) -> bool) -> Vec<u32> {
    let typed = query.trim().to_lowercase();
    let typed = typed.strip_prefix('＃').map_or_else(|| typed.clone(), |rest| format!("#{rest}"));
    let typed = typed.strip_prefix('＠').map_or_else(|| typed.clone(), |rest| format!("@{rest}"));
    let only = typed.chars().next().filter(|c| *c == '#' || *c == '@');
    let words = if only.is_some() { &typed[1..] } else { typed.as_str() };
    let starts = |t: &SwitchTarget| {
        let label = t.label.to_lowercase();
        let bare = label.strip_prefix(['#', '@']).unwrap_or(&label);
        u8::from(words.is_empty() || !bare.starts_with(words))
    };
    let mut kept: Vec<u32> = (0..targets.len() as u32)
        .filter(|&i| {
            let t = &targets[i as usize];
            let kind_ok = match only {
                Some('#') => matches!(t.kind, SwitchTargetKind::Channel | SwitchTargetKind::Thread),
                Some(_) => matches!(t.kind, SwitchTargetKind::Direct | SwitchTargetKind::Profile),
                None => true,
            };
            kind_ok && spelled(&t.label, words)
        })
        .collect();
    kept.sort_by(|&a, &b| {
        let (a, b) = (&targets[a as usize], &targets[b as usize]);
        starts(a)
            .cmp(&starts(b))
            .then(b.unread.cmp(&a.unread))
            .then(b.at.cmp(&a.at))
            .then(compare_text(&a.id, &b.id))
    });
    kept.truncate(max);
    kept
}

#[cfg(test)]
mod switch_tests {
    use super::*;

    fn target(kind: SwitchTargetKind, id: &str, label: &str, unread: i64, at: i64) -> SwitchTarget {
        SwitchTarget {
            kind,
            id: id.into(),
            label: label.into(),
            hint: String::new(),
            unread,
            at,
        }
    }

    fn ranked(targets: &[SwitchTarget], query: &str) -> Vec<String> {
        let contains = |text: &str, q: &str| text.to_lowercase().contains(q);
        rank_switch_targets(targets, query, 12, contains)
            .into_iter()
            .map(|i| targets[i as usize].id.clone())
            .collect()
    }

    #[test]
    fn prefixes_pick_kinds_and_starting_labels_rank_first() {
        let all = [
            target(SwitchTargetKind::Channel, "c1", "#design", 0, 10),
            target(SwitchTargetKind::Channel, "c2", "#redesign", 3, 20),
            target(SwitchTargetKind::Direct, "d1", "@Dana", 1, 5),
            target(SwitchTargetKind::Profile, "p1", "@Desi", 0, 0),
            target(SwitchTargetKind::Thread, "t1", "Design review", 0, 30),
        ];
        assert_eq!(ranked(&all, "des"), vec!["t1", "c1", "p1", "c2"]);
        assert_eq!(ranked(&all, "#des"), vec!["t1", "c1", "c2"]);
        assert_eq!(ranked(&all, "＠d"), vec!["d1", "p1"]);
        assert_eq!(ranked(&all, ""), vec!["c2", "d1", "t1", "c1", "p1"]);
    }
}

#[cfg(test)]
mod feed_tests {
    use super::*;

    fn entry(sender: &str, at: i64, day: &str) -> FeedFoldEntry {
        FeedFoldEntry {
            sender: sender.into(),
            at,
            day_key: day.into(),
            is_reply: false,
            has_reactions: false,
            starts_thread: false,
        }
    }

    fn folded(entries: &[FeedFoldEntry]) -> Vec<(bool, bool)> {
        fold_feed(entries).iter().map(|r| (r.continues, r.new_day)).collect()
    }

    #[test]
    fn a_sender_run_shares_a_header_until_a_break() {
        let min = 60_000;
        let mut reply = entry("a", 3 * min, "d1");
        reply.is_reply = true;
        let mut reacted = entry("a", 4 * min, "d1");
        reacted.has_reactions = true;
        let rows = folded(&[
            entry("a", 0, "d1"),
            entry("a", min, "d1"),
            entry("b", 2 * min, "d1"),
            reply,
            reacted,
            entry("a", 5 * min, "d1"),
            entry("a", 20 * min, "d1"),
            entry("", 21 * min, "d1"),
            entry("", 22 * min, "d1"),
            entry("a", 23 * min, "d2"),
        ]);
        assert_eq!(
            rows,
            vec![
                (false, true),
                (true, false),
                (false, false),
                (false, false),
                (true, false),
                (false, false),
                (false, false),
                (false, false),
                (false, false),
                (false, true),
            ]
        );
    }

    #[test]
    fn a_message_after_a_thread_starts_its_own_header() {
        let mut root = entry("a", 0, "d1");
        root.starts_thread = true;
        assert_eq!(folded(&[root, entry("a", 1, "d1")]), vec![(false, true), (false, false)]);
    }
}
