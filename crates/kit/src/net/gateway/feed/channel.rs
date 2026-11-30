use std::collections::hash_map::DefaultHasher;
use std::hash::Hasher;
use std::pin::Pin;
use std::sync::{Arc, OnceLock};

use parking_lot::Mutex;
use tokio::sync::watch;
use tokio_stream::Stream;
use tokio_stream::wrappers::WatchStream;

/// Pre-encoded snapshot published through [`FeedChannel`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct FeedFrame {
    pub seq: i64,
    pub generation: u64,
    pub payload: Arc<str>,
}

struct ChannelState {
    frame: FeedFrame,
    content_hash: Option<u64>,
}

type WatcherProbe = Arc<dyn Fn() -> usize + Send + Sync>;

/// Computes a fast process-local content hash of a serialized JSON slice payload
/// while excluding a top-level integer `"seq"` field so conservative dirty marks
/// with identical slice bodies skip redundant broadcasts.
pub(crate) fn body_content_hash(payload: &str) -> u64 {
    let bytes = payload.as_bytes();
    let mut hasher = DefaultHasher::new();

    // Fast path: all protocol slice structs serialize `seq` as the first top-level field
    // (`{"seq":123,...}` or `{"seq":123}`).
    const PREFIX: &[u8] = b"{\"seq\":";
    if bytes.starts_with(PREFIX) {
        let mut idx = PREFIX.len();
        if bytes.get(idx) == Some(&b'-') {
            idx += 1;
        }
        let digit_start = idx;
        while bytes.get(idx).is_some_and(u8::is_ascii_digit) {
            idx += 1;
        }
        if idx > digit_start {
            if bytes.get(idx) == Some(&b',') {
                hasher.write(b"{");
                hasher.write(&bytes[idx + 1..]);
                return hasher.finish();
            }
            if bytes.get(idx) == Some(&b'}') && idx + 1 == bytes.len() {
                hasher.write(b"{}");
                return hasher.finish();
            }
        }
    }

    // General path: find a top-level `"seq":<int>` member inside a JSON object at depth 1.
    if let Some((omit_start, omit_end)) = find_top_level_seq_field(bytes) {
        hasher.write(&bytes[..omit_start]);
        hasher.write(&bytes[omit_end..]);
        return hasher.finish();
    }

    hasher.write(bytes);
    hasher.finish()
}

fn find_top_level_seq_field(bytes: &[u8]) -> Option<(usize, usize)> {
    let mut i = 0;
    while bytes.get(i).is_some_and(u8::is_ascii_whitespace) {
        i += 1;
    }
    if bytes.get(i) != Some(&b'{') {
        return None;
    }
    i += 1;
    let mut depth = 1usize;
    let mut in_string = false;
    let mut escape = false;
    let mut prev_comma: Option<usize> = None;

    while i < bytes.len() {
        let b = bytes[i];
        if in_string {
            if escape {
                escape = false;
            } else if b == b'\\' {
                escape = true;
            } else if b == b'"' {
                in_string = false;
            }
            i += 1;
            continue;
        }

        match b {
            b'"' => {
                if depth == 1 && bytes[i..].starts_with(b"\"seq\"") {
                    let mut j = i + 5;
                    while bytes.get(j).is_some_and(u8::is_ascii_whitespace) {
                        j += 1;
                    }
                    if bytes.get(j) == Some(&b':') {
                        j += 1;
                        while bytes.get(j).is_some_and(u8::is_ascii_whitespace) {
                            j += 1;
                        }
                        if bytes.get(j) == Some(&b'-') {
                            j += 1;
                        }
                        let digit_start = j;
                        while bytes.get(j).is_some_and(u8::is_ascii_digit) {
                            j += 1;
                        }
                        if j > digit_start {
                            let mut after = j;
                            while bytes.get(after).is_some_and(u8::is_ascii_whitespace) {
                                after += 1;
                            }
                            if bytes.get(after) == Some(&b',') {
                                return Some((i, after + 1));
                            }
                            if bytes.get(after) == Some(&b'}') {
                                return Some((prev_comma.unwrap_or(i), j));
                            }
                        }
                    }
                }
                in_string = true;
                i += 1;
            }
            b'{' | b'[' => {
                depth += 1;
                i += 1;
            }
            b'}' | b']' => {
                depth = depth.saturating_sub(1);
                if depth == 0 {
                    break;
                }
                i += 1;
            }
            b',' => {
                if depth == 1 {
                    prev_comma = Some(i);
                }
                i += 1;
            }
            _ => {
                i += 1;
            }
        }
    }
    None
}

/// Pre-encoded `tokio::sync::watch<Arc<str>>` channel for a single topic.
pub struct FeedChannel {
    topic: &'static str,
    payload_tx: watch::Sender<Arc<str>>,
    frame_tx: watch::Sender<FeedFrame>,
    latest: Mutex<ChannelState>,
    extra_watchers: OnceLock<WatcherProbe>,
}

impl FeedChannel {
    pub fn new(topic: &'static str, initial_seq: i64, initial_payload: impl Into<Arc<str>>) -> Self {
        let payload: Arc<str> = initial_payload.into();
        let initial = FeedFrame {
            seq: initial_seq,
            generation: 0,
            payload: payload.clone(),
        };
        let (payload_tx, _) = watch::channel(payload);
        let (frame_tx, _) = watch::channel(initial.clone());
        Self {
            topic,
            payload_tx,
            frame_tx,
            latest: Mutex::new(ChannelState {
                frame: initial,
                content_hash: None,
            }),
            extra_watchers: OnceLock::new(),
        }
    }

    /// Registers an additional watcher count probe (e.g. typed in-process `watch::Sender`s)
    /// so lazy deferral accounts for typed subscribers alongside JSON subscribers.
    pub fn set_extra_watchers(&self, probe: impl Fn() -> usize + Send + Sync + 'static) {
        let _ = self.extra_watchers.set(Arc::new(probe));
    }

    pub fn topic(&self) -> &'static str {
        self.topic
    }

    pub fn seq(&self) -> i64 {
        self.latest.lock().frame.seq
    }

    pub fn snapshot(&self) -> Arc<str> {
        self.latest.lock().frame.payload.clone()
    }

    pub fn has_watchers(&self) -> bool {
        self.watcher_count() > 0
    }

    pub fn watcher_count(&self) -> usize {
        let extra = self.extra_watchers.get().map_or(0, |probe| probe());
        self.payload_tx.receiver_count() + self.frame_tx.receiver_count() + extra
    }

    /// Publishes `(seq, payload)` if `seq` is strictly greater than the current sequence
    /// and the body content (excluding top-level `seq`) changed since the last published frame.
    /// When the body is unchanged, advances the projected `seq` watermark without waking watchers.
    /// Returns `true` when a new frame was broadcast.
    pub fn publish_if_newer(&self, seq: i64, payload: impl Into<Arc<str>>) -> bool {
        self.publish_dedup(seq, payload, false)
    }

    /// Like [`Self::publish_if_newer`], but permits `seq == current_seq` while still
    /// deduplicating unchanged body payloads.
    pub fn publish_if_changed(&self, seq: i64, payload: impl Into<Arc<str>>) -> bool {
        self.publish_dedup(seq, payload, true)
    }

    fn publish_dedup(&self, seq: i64, payload: impl Into<Arc<str>>, allow_same_seq: bool) -> bool {
        let payload: Arc<str> = payload.into();
        let next_hash = body_content_hash(&payload);
        let frame = {
            let mut state = self.latest.lock();
            if !allow_same_seq && seq <= state.frame.seq {
                return false;
            }
            let clamped_seq = seq.max(state.frame.seq);
            if state.content_hash == Some(next_hash) {
                state.frame.seq = clamped_seq;
                return false;
            }
            let frame = FeedFrame {
                seq: clamped_seq,
                generation: state.frame.generation + 1,
                payload: payload.clone(),
            };
            state.frame = frame.clone();
            state.content_hash = Some(next_hash);
            frame
        };
        self.payload_tx.send_replace(payload);
        self.frame_tx.send_replace(frame);
        true
    }

    /// Unconditionally publishes a new frame, clamping `seq` to never regress.
    /// Resets the dedup hash so subsequent clean or burst frames are never suppressed.
    pub fn publish(&self, seq: i64, payload: impl Into<Arc<str>>) {
        let payload: Arc<str> = payload.into();
        let frame = {
            let mut state = self.latest.lock();
            let frame = FeedFrame {
                seq: seq.max(state.frame.seq),
                generation: state.frame.generation + 1,
                payload: payload.clone(),
            };
            state.frame = frame.clone();
            state.content_hash = None;
            frame
        };
        self.payload_tx.send_replace(payload);
        self.frame_tx.send_replace(frame);
    }

    pub fn subscribe_payload(&self) -> watch::Receiver<Arc<str>> {
        self.payload_tx.subscribe()
    }

    pub fn subscribe(&self) -> FeedSubscription {
        FeedSubscription {
            topic: self.topic,
            rx: self.frame_tx.subscribe(),
        }
    }
}

/// Subscription handle for a single [`FeedChannel`] preserving `seq` and resume semantics.
pub struct FeedSubscription {
    topic: &'static str,
    rx: watch::Receiver<FeedFrame>,
}

impl FeedSubscription {
    pub fn topic(&self) -> &'static str {
        self.topic
    }

    pub fn borrow_and_update(&mut self) -> FeedFrame {
        self.rx.borrow_and_update().clone()
    }

    pub async fn changed(&mut self) -> bool {
        self.rx.changed().await.is_ok()
    }

    /// Converts this subscription into a `WatchStream`-backed stream of `(seq, payload)`
    /// honoring `after_seq` (`Last-Event-ID` / `?after=<seq>`).
    ///
    /// `transform_initial` is invoked only on the first emitted frame when `after_seq` is `None`.
    pub fn into_watch_stream<F>(self, after_seq: Option<i64>, mut transform_initial: F) -> Pin<Box<dyn Stream<Item = (i64, Arc<str>)> + Send>>
    where
        F: FnMut(Arc<str>) -> Arc<str> + Send + 'static,
    {
        use futures_util::StreamExt;

        let (initial_seq, initial_gen) = {
            let initial = self.rx.borrow();
            (initial.seq, initial.generation)
        };
        let skip_initial = after_seq == Some(initial_seq);
        let stream = if skip_initial {
            WatchStream::from_changes(self.rx)
        } else {
            WatchStream::new(self.rx)
        };
        let mut seen_gen = skip_initial.then_some(initial_gen);
        let mut is_initial = !skip_initial && after_seq.is_none();

        Box::pin(stream.filter_map(move |frame| {
            let out = if seen_gen == Some(frame.generation) {
                None
            } else {
                seen_gen = Some(frame.generation);
                let payload = if is_initial {
                    is_initial = false;
                    transform_initial(frame.payload)
                } else {
                    is_initial = false;
                    frame.payload
                };
                Some((frame.seq, payload))
            };
            std::future::ready(out)
        }))
    }
}

#[cfg(all(test, not(feature = "loom")))]
mod tests {
    use super::*;

    #[test]
    fn body_content_hash_ignores_top_level_seq_only() {
        assert_eq!(
            body_content_hash(r#"{"seq":1,"issues":[],"commits":null}"#),
            body_content_hash(r#"{"seq":99,"issues":[],"commits":null}"#),
        );
        assert_eq!(body_content_hash(r#"{"seq":1}"#), body_content_hash(r#"{"seq":42}"#));
        assert_eq!(
            body_content_hash(r#"{"slice":"board","seq":1}"#),
            body_content_hash(r#"{"slice":"board","seq":7}"#),
        );
        assert_ne!(
            body_content_hash(r#"{"seq":1,"issues":[{"id":"a"}]}"#),
            body_content_hash(r#"{"seq":2,"issues":[{"id":"b"}]}"#),
        );
        assert_ne!(
            body_content_hash(r#"{"seq":1,"nested":{"seq":2}}"#),
            body_content_hash(r#"{"seq":1,"nested":{"seq":3}}"#),
        );
    }

    #[test]
    fn publish_if_newer_dedups_identical_body_while_advancing_seq() {
        let ch = FeedChannel::new("slice:board", 0, r#"{"seq":0,"issues":[]}"#);
        let mut sub = ch.subscribe();
        assert_eq!(sub.borrow_and_update().generation, 0);

        assert!(ch.publish_if_newer(1, r#"{"seq":1,"issues":[]}"#));
        let f1 = sub.borrow_and_update();
        assert_eq!(f1.seq, 1);
        assert_eq!(f1.generation, 1);

        assert!(!ch.publish_if_newer(2, r#"{"seq":2,"issues":[]}"#));
        assert_eq!(ch.seq(), 2);
        let f2 = sub.borrow_and_update();
        assert_eq!(f2.generation, 1, "deduped publish must not bump generation");

        assert!(ch.publish_if_newer(3, r#"{"seq":3,"issues":[{"id":"i1"}]}"#));
        let f3 = sub.borrow_and_update();
        assert_eq!(f3.seq, 3);
        assert_eq!(f3.generation, 2);
    }
}
