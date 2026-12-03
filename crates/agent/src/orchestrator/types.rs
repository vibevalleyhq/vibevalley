//! Core domain-agnostic orchestrator types: wake sources, turn envelopes,
//! live reply channels, and eval transcript entries.

use std::time::Duration;

use serde::{Deserialize, Serialize};
use tokio::sync::mpsc;

use crate::Message;

const DEFAULT_REPLY_CAPACITY: usize = 64;

/// Who woke the orchestrator: determines prompt framing and intake priority.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
pub enum Source {
    User,
    Chat,
    Issue,
    Cron,
    Patrol,
    /// A live voice call under way: what to tell the user on it, or what its model passes on.
    Call,
}

impl Source {
    /// Whether this source goes into the turn under way immediately rather than waiting to batch.
    pub fn now(self) -> bool {
        self == Source::User
    }
}

/// Domain-agnostic turn input envelope routed to an orchestrator loop.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct TurnEnvelope {
    /// Target orchestrator id (`None` means the default orchestrator for the channel).
    pub agent: Option<String>,
    /// Origin channel or room identifier where replies are delivered.
    pub channel: String,
    pub source: Source,
    /// Formatted prompt body for this input.
    pub line: String,
    pub from_user: bool,
    /// Message ids carried by this input.
    #[serde(default)]
    pub messages: Vec<String>,
    /// Optional live reply port id awaiting streaming text for this turn.
    #[serde(default)]
    pub port: Option<String>,
}

/// Sender half of a live orchestrator reply port.
pub type ReplySender = mpsc::Sender<String>;

/// Receiver half of a live orchestrator reply port: yields text chunks as they are produced.
pub struct ReplyReceiver {
    rx: mpsc::Receiver<String>,
}

impl ReplyReceiver {
    pub fn new(rx: mpsc::Receiver<String>) -> Self {
        Self { rx }
    }

    /// Next text chunk, or `None` once the turn ends or `wait` elapses.
    pub async fn next(&mut self, wait: Duration) -> Option<String> {
        vibevalley_kit::task::timeout(wait, self.rx.recv()).await.ok().flatten()
    }

    /// Collects all chunks emitted until the turn ends or `wait` elapses between chunks.
    pub async fn whole(&mut self, wait: Duration) -> String {
        let mut said = Vec::new();
        while let Some(words) = self.next(wait).await {
            said.push(words);
        }
        said.join("\n").trim().to_string()
    }
}

/// Creates a bounded live reply channel pair.
pub fn reply_channel(capacity: usize) -> (ReplySender, ReplyReceiver) {
    let cap = if capacity == 0 { DEFAULT_REPLY_CAPACITY } else { capacity };
    let (tx, rx) = mpsc::channel(cap);
    (tx, ReplyReceiver::new(rx))
}

/// One entry from a durable orchestrator conversation reconstructed for evaluation/replay.
#[derive(Debug, Clone)]
pub enum EvalEntry {
    TurnStarted { input: String },
    Message(Message),
    Compacted { summary: String },
}

/// Reconstructs the model context prior to a turn: the last compaction summary (if any)
/// followed by every message and turn prompt since.
pub fn told_before(entries: &[EvalEntry]) -> Vec<Message> {
    let from = entries.iter().rposition(|e| matches!(e, EvalEntry::Compacted { .. })).unwrap_or(0);
    entries[from..]
        .iter()
        .map(|e| match e {
            EvalEntry::Compacted { summary } => Message::system(summary.clone()),
            EvalEntry::Message(message) => message.clone(),
            EvalEntry::TurnStarted { input } => Message::user(input.clone()),
        })
        .collect()
}

/// Extracts a turn's own messages up to where the next turn starts (`None` stops iteration).
pub fn message_of_turn(entry: &EvalEntry) -> Option<Option<Message>> {
    match entry {
        EvalEntry::TurnStarted { .. } => None,
        EvalEntry::Message(message) => Some(Some(message.clone())),
        EvalEntry::Compacted { .. } => Some(None),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn source_now_only_for_user() {
        assert!(Source::User.now());
        for s in [Source::Chat, Source::Issue, Source::Cron, Source::Patrol, Source::Call] {
            assert!(!s.now());
        }
    }

    #[test]
    fn told_before_starts_at_last_compaction() {
        let entries = vec![
            EvalEntry::TurnStarted { input: "old".into() },
            EvalEntry::Message(Message::assistant("old reply")),
            EvalEntry::Compacted { summary: "summary-1".into() },
            EvalEntry::TurnStarted { input: "recent".into() },
            EvalEntry::Message(Message::assistant("recent reply")),
        ];
        let msgs = told_before(&entries);
        assert_eq!(msgs.len(), 3);
        assert_eq!(msgs[0].content.as_deref(), Some("summary-1"));
        assert_eq!(msgs[1].content.as_deref(), Some("recent"));
        assert_eq!(msgs[2].content.as_deref(), Some("recent reply"));
    }

    #[test]
    fn message_of_turn_stops_at_next_turn_started() {
        let entries = vec![
            EvalEntry::Message(Message::assistant("step 1")),
            EvalEntry::Compacted { summary: "ignored".into() },
            EvalEntry::Message(Message::assistant("step 2")),
            EvalEntry::TurnStarted { input: "next turn".into() },
            EvalEntry::Message(Message::assistant("should not appear")),
        ];
        let did: Vec<Message> = entries.iter().map_while(message_of_turn).flatten().collect();
        assert_eq!(did.len(), 2);
        assert_eq!(did[0].content.as_deref(), Some("step 1"));
        assert_eq!(did[1].content.as_deref(), Some("step 2"));
    }

    #[tokio::test]
    async fn reply_channel_collects_chunks_until_closed() {
        let (tx, mut rx) = reply_channel(8);
        tx.send("hello".into()).await.unwrap();
        tx.send("world".into()).await.unwrap();
        drop(tx);
        let text = rx.whole(Duration::from_secs(1)).await;
        assert_eq!(text, "hello\nworld");
    }
}
