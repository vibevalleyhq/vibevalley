//! One `session.watch` watcher's chat view, folded event by event. The server sends the snapshot once
//! ([`ChatWatch::projection`]) and then one [`ChatProjectionDelta`] per event; a client applies each delta's splices
//! and holds exactly [`project_chat_session`] of the same events, so no client folds events itself.

use std::collections::HashMap;

use vibevalley_protocol::{
    ChatFeedSplice, ChatProjectionDelta, ChatSessionProjection, ChatStepSplice, ChatToolSplice, EventTokens, SessionEvent, SessionEventType,
};

use crate::trajectory::{
    chat_tool_entry, compute_telemetry, group_chat_steps_from, group_chat_steps_from_with_roots, is_chat_hidden, latest_session_todos, parse_todo_checklist,
    project_chat_session, subagent_roots,
};

/// The events of one watched session and the chat projection over them, kept so each new event costs only the tail it
/// changes: the feed is regrouped from the item before the first changed step, tool entries from that step on.
pub struct ChatWatch {
    /// Merged by `(seq, revision)`, ascending by seq, at most `limit`.
    events: Vec<SessionEvent>,
    limit: usize,
    default_window: i64,
    /// `tool/result` events by the seq of the call they answer.
    results: HashMap<i64, SessionEvent>,
    projection: ChatSessionProjection,
    /// The visible index each feed item starts at.
    item_starts: Vec<usize>,
}

/// Where a merged event left the log.
enum Merged {
    /// Older than or equal to what is kept: nothing changed.
    Stale,
    Appended,
    Replaced,
    /// Inserted out of order or capped from the front: everything is rebuilt.
    Reshaped,
}

impl ChatWatch {
    pub fn new(events: Vec<SessionEvent>, latest_tokens: Option<&EventTokens>, limit: usize, default_window: i64) -> Self {
        let mut watch = Self {
            events,
            limit,
            default_window,
            results: HashMap::new(),
            projection: ChatSessionProjection::default(),
            item_starts: Vec::new(),
        };
        watch.rebuild(latest_tokens);
        watch
    }

    pub fn projection(&self) -> &ChatSessionProjection {
        &self.projection
    }

    pub fn events(&self) -> &[SessionEvent] {
        &self.events
    }

    /// Folds `event` in and says how the projection changed. `latest_tokens` is the session's snapshot tokens, which
    /// telemetry falls back on.
    pub fn apply(&mut self, event: &SessionEvent, latest_tokens: Option<&EventTokens>) -> ChatProjectionDelta {
        // A step that leaves a subagent group changes that group's item, which comes before the step.
        // Skip scanning `subagent_roots` unless the existing step actually belonged to a subagent.
        let held_by = self.visible_index(event.seq).and_then(|at| {
            self.projection.visible_steps[at]
                .under
                .is_some()
                .then(|| self.item_holding(&subagent_roots(&self.projection.visible_steps), at))
        });
        let merged = self.merge(event);
        let dirty = match merged {
            Merged::Stale => None,
            Merged::Reshaped => {
                self.rebuild(latest_tokens);
                Some(0)
            }
            Merged::Appended | Merged::Replaced => self.restep(event),
        };
        let visible_len = self.projection.visible_steps.len();
        let dirty = dirty.unwrap_or(visible_len);
        let feed_from = self.refeed(dirty, held_by);
        let tools_from = self.retool(dirty);
        if matches!(merged, Merged::Reshaped) {
            self.projection.latest_todos = latest_session_todos(&self.projection.visible_steps);
        } else if event.event_type() == SessionEventType::ToolCall {
            if let Some(parsed) = parse_todo_checklist(event.seq, event.event_type(), event.tool(), event.input()) {
                let replace = self.projection.latest_todos.as_ref().is_none_or(|cur| parsed.seq >= cur.seq);
                if replace {
                    self.projection.latest_todos = Some(parsed);
                }
            } else if self.projection.latest_todos.as_ref().is_some_and(|cur| cur.seq == event.seq) {
                self.projection.latest_todos = latest_session_todos(&self.projection.visible_steps);
            }
        }
        if matches!(merged, Merged::Reshaped)
            || latest_tokens.is_some()
            || matches!(
                event.event_type(),
                SessionEventType::LlmUsage | SessionEventType::UserMessage | SessionEventType::ToolCall | SessionEventType::ContextCompacted
            )
        {
            self.projection.telemetry = compute_telemetry(&self.events, latest_tokens, self.default_window);
        }
        ChatProjectionDelta {
            visible: ChatStepSplice {
                from: dirty as u32,
                steps: self.projection.visible_steps[dirty..].to_vec(),
            },
            feed: ChatFeedSplice {
                from: feed_from as u32,
                items: self.projection.feed_items[feed_from..].to_vec(),
            },
            tools: ChatToolSplice {
                from: tools_from as u32,
                entries: self.projection.tool_entries[tools_from..].to_vec(),
            },
            latest_todos: self.projection.latest_todos.clone(),
            telemetry: self.projection.telemetry.clone(),
        }
    }

    fn rebuild(&mut self, latest_tokens: Option<&EventTokens>) {
        self.results = self.events.iter().filter_map(|e| e.call().map(|call| (call, e.clone()))).collect();
        self.projection = project_chat_session(&self.events, latest_tokens, self.default_window);
        self.item_starts = item_starts_of(&self.projection);
    }

    fn merge(&mut self, event: &SessionEvent) -> Merged {
        match self.events.last() {
            None => {
                self.events.push(event.clone());
                Merged::Appended
            }
            Some(last) if event.seq > last.seq => {
                self.events.push(event.clone());
                if self.events.len() > self.limit {
                    self.events.drain(0..self.events.len() - self.limit);
                    return Merged::Reshaped;
                }
                Merged::Appended
            }
            Some(_) => match self.events.binary_search_by_key(&event.seq, |e| e.seq) {
                Ok(at) if event.revision < self.events[at].revision => Merged::Stale,
                // A result moved to another call leaves the old call's output behind: regroup it all.
                Ok(at) if self.events[at].event_type() != event.event_type() || self.events[at].call() != event.call() => {
                    self.events[at] = event.clone();
                    Merged::Reshaped
                }
                Ok(at) => {
                    self.events[at] = event.clone();
                    Merged::Replaced
                }
                Err(at) => {
                    self.events.insert(at, event.clone());
                    if self.events.len() > self.limit {
                        self.events.drain(0..self.events.len() - self.limit);
                    }
                    Merged::Reshaped
                }
            },
        }
    }

    /// Updates the visible steps for an appended or replaced `event`; returns the first visible index that changed.
    fn restep(&mut self, event: &SessionEvent) -> Option<usize> {
        if let Some(call) = event.call() {
            // The log keeps every result; the chat shows the one latest in the log, as `project_chat_session` does.
            if self.results.get(&call).is_some_and(|kept| kept.seq > event.seq) {
                return None;
            }
            self.results.insert(call, event.clone());
            let at = self.visible_index(call)?;
            self.projection.visible_steps[at] = self.shown(call)?;
            return Some(at);
        }
        if is_chat_hidden(event.event_type()) {
            return None;
        }
        let step = self.shown(event.seq)?;
        match self.visible_index(event.seq) {
            Some(at) => {
                self.projection.visible_steps[at] = step;
                Some(at)
            }
            None => {
                self.projection.visible_steps.push(step);
                Some(self.projection.visible_steps.len() - 1)
            }
        }
    }

    /// The kept event `seq` as the chat shows it: a call carries its result's output and outcome.
    fn shown(&self, seq: i64) -> Option<SessionEvent> {
        let at = self.events.binary_search_by_key(&seq, |e| e.seq).ok()?;
        let mut step = self.events[at].clone();
        if let vibevalley_protocol::SessionEventKind::ToolCall { output, ok, attachments, .. } = &mut step.kind
            && let Some(result) = self.results.get(&seq)
        {
            if let Some(res_out) = result.output() {
                *output = Some(res_out.to_string());
            }
            if let Some(res_ok) = result.ok() {
                *ok = Some(res_ok);
            }
            if let Some(res_att) = result.attachments() {
                *attachments = Some(res_att.to_vec());
            }
        }
        Some(step)
    }

    fn visible_index(&self, seq: i64) -> Option<usize> {
        self.projection.visible_steps.binary_search_by_key(&seq, |s| s.seq).ok()
    }

    /// Regroups the feed from the item holding the step before `dirty` (its duration and `trailing` read the next step);
    /// returns the first feed index that changed.
    fn refeed(&mut self, dirty: usize, held_by: Option<usize>) -> usize {
        let steps = &self.projection.visible_steps;
        if dirty == steps.len() {
            return self.projection.feed_items.len();
        }
        // A subagent's steps live in its call's item: regroup from the call of every subagent step that changed, and of
        // the step before them (its item's `trailing` and durations read the next step).
        let roots = subagent_roots(steps);
        let mut item = dirty.checked_sub(1).map_or(0, |before| self.item_holding(&roots, before));
        for idx in dirty..steps.len() {
            if roots[idx].is_some() {
                item = item.min(self.item_holding(&roots, idx));
            }
        }
        if let Some(held) = held_by {
            item = item.min(held);
        }
        let steps = &self.projection.visible_steps;
        let start = self.item_starts.get(item).copied().unwrap_or(0);
        let (items, starts) = group_chat_steps_from_with_roots(steps, start, &roots);
        self.projection.feed_items.truncate(item);
        self.projection.feed_items.extend(items);
        self.item_starts.truncate(item);
        self.item_starts.extend(starts);
        item
    }

    /// The feed item visible step `idx` sits in: its subagent call's, or the one starting at or before it.
    fn item_holding(&self, roots: &[Option<usize>], idx: usize) -> usize {
        let at = roots.get(idx).copied().flatten().unwrap_or(idx);
        self.item_starts.partition_point(|&start| start <= at).saturating_sub(1)
    }

    /// Re-projects tool entries for the visible tool calls from `dirty` on; returns the first entry index that changed.
    fn retool(&mut self, dirty: usize) -> usize {
        let steps = &self.projection.visible_steps;
        let from = steps[..dirty.min(steps.len())]
            .iter()
            .filter(|s| s.event_type() == SessionEventType::ToolCall)
            .count();
        let entries: Vec<_> = steps[dirty.min(steps.len())..]
            .iter()
            .filter(|s| s.event_type() == SessionEventType::ToolCall)
            .map(chat_tool_entry)
            .collect();
        self.projection.tool_entries.truncate(from);
        self.projection.tool_entries.extend(entries);
        from
    }
}

fn item_starts_of(projection: &ChatSessionProjection) -> Vec<usize> {
    group_chat_steps_from(&projection.visible_steps, 0).1
}

/// A client's half of the fold: the projection a delta leaves. Clients do the same splices (`applyChatDelta`).
pub fn apply_chat_delta(projection: &mut ChatSessionProjection, delta: ChatProjectionDelta) {
    projection.visible_steps.truncate(delta.visible.from as usize);
    projection.visible_steps.extend(delta.visible.steps);
    projection.feed_items.truncate(delta.feed.from as usize);
    projection.feed_items.extend(delta.feed.items);
    projection.tool_entries.truncate(delta.tools.from as usize);
    projection.tool_entries.extend(delta.tools.entries);
    projection.latest_todos = delta.latest_todos;
    projection.telemetry = delta.telemetry;
}

#[cfg(test)]
mod tests {
    use vibevalley_protocol::{EventTokens, SessionEvent, SessionEventType};

    use super::*;
    use crate::trajectory::merge_steps;

    fn event(seq: i64, revision: i64, r#type: SessionEventType) -> SessionEvent {
        SessionEvent::new(
            seq,
            revision,
            1_700_000_000_000 + seq * 1_000,
            vibevalley_protocol::SessionEventKind::from_type_and_text(r#type, format!("{seq}.{revision}")),
        )
    }

    /// A small deterministic generator, so a failing sequence replays.
    struct Lcg(u64);
    impl Lcg {
        fn below(&mut self, n: u64) -> u64 {
            self.0 = self.0.wrapping_mul(6_364_136_223_846_793_005).wrapping_add(1_442_695_040_888_963_407);
            (self.0 >> 33) % n
        }
    }

    const TYPES: [SessionEventType; 9] = [
        SessionEventType::UserMessage,
        SessionEventType::AssistantMessage,
        SessionEventType::AssistantThinking,
        SessionEventType::ToolCall,
        SessionEventType::ToolResult,
        SessionEventType::RunStart,
        SessionEventType::RunEnd,
        SessionEventType::MemoryRecalled,
        SessionEventType::PermissionRequest,
    ];

    /// One arriving event: mostly new ones, some later revisions of kept ones, some late arrivals out of order.
    fn arriving(rng: &mut Lcg, next_seq: &mut i64, kept: &[SessionEvent]) -> SessionEvent {
        let roll = rng.below(10);
        if roll < 2 && !kept.is_empty() {
            let old = &kept[rng.below(kept.len() as u64) as usize];
            let mut again = old.clone();
            again.revision += 1;
            *again.text_mut() = format!("{}.{}", again.seq, again.revision);
            if let vibevalley_protocol::SessionEventKind::ToolCall { input, .. } = &mut again.kind {
                *input = Some(format!("{{\"command\":\"echo {}\"}}", again.revision));
            }
            return again;
        }
        let seq = if roll == 2 && *next_seq > 3 {
            *next_seq - 2 - rng.below(2) as i64
        } else {
            *next_seq
        };
        if seq == *next_seq {
            *next_seq += 1;
        }
        let r#type = TYPES[rng.below(TYPES.len() as u64) as usize];
        let mut e = event(seq, 1, r#type);
        if let vibevalley_protocol::SessionEventKind::ToolResult { call, output, ok, .. } = &mut e.kind {
            *call = kept.iter().rev().find(|k| k.event_type() == SessionEventType::ToolCall).map(|k| k.seq);
            *output = Some(format!("out {seq}"));
            *ok = Some(rng.below(2) == 0);
        }
        if rng.below(4) == 0
            && let vibevalley_protocol::SessionEventKind::LlmUsage { tokens, .. } = &mut e.kind
        {
            *tokens = Some(EventTokens {
                input: 100 + seq,
                output: 10,
                cache_read: 50,
                ..EventTokens::default()
            });
        }
        e
    }

    #[test]
    fn the_fold_of_deltas_is_the_projection_of_the_same_events() {
        for seed in 0..200_u64 {
            let mut rng = Lcg(seed);
            let limit = 8 + rng.below(30) as usize;
            let mut next_seq = 1_i64;
            let mut kept: Vec<SessionEvent> = Vec::new();
            for _ in 0..rng.below(12) {
                let e = arriving(&mut rng, &mut next_seq, &kept);
                kept = merge_steps(kept, std::slice::from_ref(&e), Some(limit), true);
            }
            let mut watch = ChatWatch::new(kept.clone(), None, limit, 200_000);
            let mut client = watch.projection().clone();
            for step in 0..60 {
                let e = arriving(&mut rng, &mut next_seq, &kept);
                kept = merge_steps(kept, std::slice::from_ref(&e), Some(limit), true);
                let delta = watch.apply(&e, None);
                apply_chat_delta(&mut client, delta);
                assert_eq!(watch.events(), kept.as_slice(), "seed {seed} step {step}: the kept events");
                let truth = project_chat_session(&kept, None, 200_000);
                assert_eq!(watch.projection(), &truth, "seed {seed} step {step}: the server's projection");
                assert_eq!(client, truth, "seed {seed} step {step}: the client's fold");
            }
        }
    }

    /// [`arriving`], where some calls run subagents and some new steps run under an earlier one (nested too).
    fn arriving_with_subagents(rng: &mut Lcg, next_seq: &mut i64, kept: &[SessionEvent]) -> SessionEvent {
        let mut e = arriving(rng, next_seq, kept);
        if e.revision > 1 {
            return e;
        }
        if let vibevalley_protocol::SessionEventKind::ToolCall { tool, .. } = &mut e.kind
            && rng.below(3) == 0
        {
            *tool = Some("Task".into());
        }
        let calls: Vec<i64> = kept.iter().filter(|k| k.tool() == Some("Task") && k.seq < e.seq).map(|k| k.seq).collect();
        if !calls.is_empty() && rng.below(2) == 0 {
            e.under = Some(calls[rng.below(calls.len() as u64) as usize]);
        }
        e
    }

    #[test]
    fn regression_the_fold_with_subagent_groups_is_the_projection() {
        for seed in 0..1500_u64 {
            let mut rng = Lcg(seed);
            let limit = 8 + rng.below(30) as usize;
            let mut next_seq = 1_i64;
            let mut kept: Vec<SessionEvent> = Vec::new();
            for _ in 0..rng.below(12) {
                let e = arriving_with_subagents(&mut rng, &mut next_seq, &kept);
                kept = merge_steps(kept, std::slice::from_ref(&e), Some(limit), true);
            }
            let mut watch = ChatWatch::new(kept.clone(), None, limit, 200_000);
            let mut client = watch.projection().clone();
            for step in 0..60 {
                let e = arriving_with_subagents(&mut rng, &mut next_seq, &kept);
                kept = merge_steps(kept, std::slice::from_ref(&e), Some(limit), true);
                apply_chat_delta(&mut client, watch.apply(&e, None));
                let truth = project_chat_session(&kept, None, 200_000);
                assert_eq!(watch.projection(), &truth, "seed {seed} step {step}: the server's projection");
                assert_eq!(client, truth, "seed {seed} step {step}: the client's fold");
            }
        }
    }

    #[test]
    fn regression_a_result_moved_to_another_call_leaves_no_output_on_the_first() {
        let call = |seq| event(seq, 1, SessionEventType::ToolCall);
        let result = |seq, to| {
            SessionEvent::new(
                seq,
                1,
                1_700_000_000_000 + seq * 1_000,
                vibevalley_protocol::SessionEventKind::ToolResult {
                    call: Some(to),
                    text: format!("{seq}.1"),
                    output: Some("out".into()),
                    ok: Some(true),
                    attachments: None,
                },
            )
        };
        let mut watch = ChatWatch::new(vec![call(1), call(2), result(3, 1)], None, 240, 200_000);
        let mut client = watch.projection().clone();
        let moved = result(3, 2);
        apply_chat_delta(&mut client, watch.apply(&moved, None));
        let truth = project_chat_session(&[call(1), call(2), moved], None, 200_000);
        assert_eq!(watch.projection(), &truth);
        assert_eq!(client, truth);
        assert_eq!(truth.visible_steps[0].output(), None);
    }

    #[test]
    fn an_appended_step_sends_only_the_tail() {
        let events: Vec<_> = (1..=50).map(|seq| event(seq, 1, SessionEventType::AssistantMessage)).collect();
        let mut watch = ChatWatch::new(events, None, 240, 200_000);
        let delta = watch.apply(&event(51, 1, SessionEventType::AssistantMessage), None);
        assert_eq!((delta.visible.from, delta.visible.steps.len()), (50, 1));
        // The step before gains its duration and stops trailing, so the feed resends it with the new one.
        assert_eq!((delta.feed.from, delta.feed.items.len()), (49, 2));
        assert_eq!((delta.tools.from, delta.tools.entries.len()), (0, 0));
    }

    /// The fold clients do, pinned for TypeScript: `packages/protocol/src/store/store.test.ts` applies these deltas to
    /// the snapshot and must reach `final`. `just gen-goldens` rewrites the file after a deliberate change.
    #[test]
    fn the_shared_golden_folds_to_the_same_projection() {
        let path = format!("{}/../protocol/golden/chat_watch.json", env!("CARGO_MANIFEST_DIR"));
        let mut rng = Lcg(7);
        let mut next_seq = 1_i64;
        let mut kept: Vec<SessionEvent> = Vec::new();
        for _ in 0..6 {
            let e = arriving(&mut rng, &mut next_seq, &kept);
            kept = merge_steps(kept, std::slice::from_ref(&e), Some(240), true);
        }
        let mut watch = ChatWatch::new(kept.clone(), None, 240, 200_000);
        let snapshot = watch.projection().clone();
        let mut deltas = Vec::new();
        for _ in 0..40 {
            let e = arriving(&mut rng, &mut next_seq, &kept);
            kept = merge_steps(kept, std::slice::from_ref(&e), Some(240), true);
            deltas.push(watch.apply(&e, None));
        }
        let golden = serde_json::json!({ "snapshot": snapshot, "deltas": deltas, "final": watch.projection() });
        if std::env::var_os("VIBEVALLEY_WRITE_GOLDENS").is_some() {
            std::fs::write(&path, format!("{}\n", serde_json::to_string_pretty(&golden).expect("golden json"))).expect("write golden");
        }
        // Compared as JSON values: the formatter may lay the file out its own way.
        let kept: serde_json::Value = serde_json::from_str(&std::fs::read_to_string(&path).unwrap_or_default()).unwrap_or_default();
        assert_eq!(kept, golden, "{path} is stale: run `just gen-goldens`");
    }
}
