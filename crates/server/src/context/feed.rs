//! Single-flight dirty slice coalescing (`StateFeed`) and pre-encoded
//! `tokio::sync::watch<Arc<str>>` slice feeds (`SliceFeed`) for `board`, `session`,
//! `collab`, `inbox`, `ops`, and `farm`, built on [`v_net::net::gateway::feed::FeedHub`].

use std::collections::BTreeMap;
use std::pin::Pin;
use std::sync::Arc;
use std::time::Duration;

use serde::Serialize;
use serde_json::Value;
use tokio::sync::watch;
use v_core::sync::{Mutex, Snapshot};
use v_net::net::gateway::feed::{FeedChannel, FeedFrame, FeedHub, FeedKey, FeedPublish, FeedSubscription};
use v_net::stream::Stream;
use vibevalley_core::SliceMask;
use vibevalley_protocol::{ApiError, BoardSlice, CollabSlice, FarmFrame, FarmLevel, FarmView, InboxSlice, OpsSlice, STATE_EVERY_MS, SessionsSlice, SliceKind};

use super::task::TaskGroup;

const SLICE_COUNT: usize = 6;
#[cfg(all(test, feature = "loom"))]
type SliceWakeGate = v_core::sync::WakeGate<SLICE_COUNT>;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
struct SliceKey(SliceKind);

const ALL_SLICE_KEYS: [SliceKey; SLICE_COUNT] = [
    SliceKey(SliceKind::Board),
    SliceKey(SliceKind::Sessions),
    SliceKey(SliceKind::Collab),
    SliceKey(SliceKind::Inbox),
    SliceKey(SliceKind::Ops),
    SliceKey(SliceKind::Farm),
];

const fn slice_topic(kind: SliceKind) -> &'static str {
    match kind {
        SliceKind::Board => "slice:board",
        SliceKind::Sessions => "slice:sessions",
        SliceKind::Collab => "slice:collab",
        SliceKind::Inbox => "slice:inbox",
        SliceKind::Ops => "slice:ops",
        SliceKind::Farm => "slice:farm",
    }
}

impl FeedKey for SliceKey {
    const COUNT: usize = SLICE_COUNT;

    fn all() -> &'static [Self] {
        &ALL_SLICE_KEYS
    }

    fn index(self) -> usize {
        match self.0 {
            SliceKind::Board => 0,
            SliceKind::Sessions => 1,
            SliceKind::Collab => 2,
            SliceKind::Inbox => 3,
            SliceKind::Ops => 4,
            SliceKind::Farm => 5,
        }
    }

    fn topic(self) -> &'static str {
        slice_topic(self.0)
    }

    fn name(self) -> &'static str {
        self.0.as_str()
    }

    fn coalesce_leading(self) -> bool {
        // Keep all six slices aligned on the leading edge so co-dirtied commits share one DB
        // snapshot. Transient `Farm` effect bursts defer dynamically via `FeedPublish::Defer`
        // only when `LiveState` actually has queued `GameEffect`s.
        false
    }

    fn allow_same_seq_publish(self) -> bool {
        self.0 == SliceKind::Farm
    }
}

/// Serializes a projected slice payload into pre-encoded `Arc<str>` JSON.
pub fn encode_slice<T: Serialize>(value: &T) -> Result<Arc<str>, ApiError> {
    use crate::context::ApiResultExt as _;
    serde_json::to_string(value).map(Arc::<str>::from).map_internal()
}

/// Pre-encoded slice snapshot published through [`SliceFeed`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SliceFrame {
    pub seq: i64,
    pub generation: u64,
    pub json: Arc<str>,
}

impl From<FeedFrame> for SliceFrame {
    fn from(frame: FeedFrame) -> Self {
        Self {
            seq: frame.seq,
            generation: frame.generation,
            json: frame.payload,
        }
    }
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct CleanFarmRef<'a> {
    seq: i64,
    view: &'a FarmView,
    #[serde(skip_serializing_if = "Option::is_none")]
    progress: &'a Option<vibevalley_protocol::Progress>,
    effects: &'static [vibevalley_protocol::GameEffect],
}

struct CleanFarmEntry {
    burst_json: Arc<str>,
    source: Option<Arc<FarmFrame>>,
    clean_json: std::sync::OnceLock<Arc<str>>,
    clean_value: std::sync::OnceLock<Option<Arc<Value>>>,
}

impl CleanFarmEntry {
    fn ready(burst_json: Arc<str>, clean_json: Arc<str>) -> Self {
        let cell = std::sync::OnceLock::new();
        let _ = cell.set(clean_json);
        Self {
            burst_json,
            source: None,
            clean_json: cell,
            clean_value: std::sync::OnceLock::new(),
        }
    }

    fn lazy(burst_json: Arc<str>, frame: Arc<FarmFrame>) -> Self {
        Self {
            burst_json,
            source: Some(frame),
            clean_json: std::sync::OnceLock::new(),
            clean_value: std::sync::OnceLock::new(),
        }
    }

    fn resolve_clean(&self) -> Arc<str> {
        self.clean_json
            .get_or_init(|| {
                let Some(frame) = &self.source else {
                    return self.burst_json.clone();
                };
                let clean = CleanFarmRef {
                    seq: frame.seq,
                    view: &frame.view,
                    progress: &frame.progress,
                    effects: &[],
                };
                encode_slice(&clean).unwrap_or_else(|_| self.burst_json.clone())
            })
            .clone()
    }

    fn resolve_clean_value(&self, json: &Arc<str>) -> Option<Arc<Value>> {
        let frame = self.source.as_ref()?;
        let clean_json = self.clean_json.get()?;
        if !Arc::ptr_eq(clean_json, json) {
            return None;
        }
        self.clean_value
            .get_or_init(|| {
                let clean = CleanFarmRef {
                    seq: frame.seq,
                    view: &frame.view,
                    progress: &frame.progress,
                    effects: &[],
                };
                serde_json::to_value(&clean).ok().map(Arc::new)
            })
            .clone()
    }
}

type CleanFarmPair = Arc<Snapshot<CleanFarmEntry>>;

enum SliceValueSource {
    Typed(ProjectedSlice),
    Ready(Arc<Value>),
}

struct SliceValueEntry {
    json: Arc<str>,
    source: SliceValueSource,
    value: std::sync::OnceLock<Option<Arc<Value>>>,
}

impl SliceValueEntry {
    fn lazy(json: Arc<str>, slice: ProjectedSlice) -> Self {
        Self {
            json,
            source: SliceValueSource::Typed(slice),
            value: std::sync::OnceLock::new(),
        }
    }

    fn ready(json: Arc<str>, value: Arc<Value>) -> Self {
        Self {
            json,
            source: SliceValueSource::Ready(value),
            value: std::sync::OnceLock::new(),
        }
    }

    fn resolve(&self) -> Option<Arc<Value>> {
        match &self.source {
            SliceValueSource::Ready(v) => Some(Arc::clone(v)),
            SliceValueSource::Typed(slice) => self.value.get_or_init(|| slice.to_json_value().ok().map(Arc::new)).clone(),
        }
    }
}

/// Bounded 2-slot-per-slice `Arc<Value>` cache keyed by `Arc<str>` pointer identity.
///
/// In-process [`StateFeed`] publishers populate lazy typed entries (`ProjectedSlice`) that convert
/// directly via `serde_json::to_value` without reparsing JSON text; multiple Bridge clients share
/// one `OnceLock`-cached `Arc<Value>`. External raw-JSON feeds fall back to parsing once per
/// unique `Arc<str>` and keep the 2 most recent revisions hot (e.g. burst + initial clean Farm).
#[derive(Default)]
struct SliceValueCache {
    slots: Mutex<[Option<Arc<SliceValueEntry>>; 2]>,
}

impl SliceValueCache {
    fn record(&self, entry: Arc<SliceValueEntry>) {
        let mut slots = self.slots.lock();
        if let Some(existing) = &slots[0]
            && Arc::ptr_eq(&existing.json, &entry.json)
        {
            return;
        }
        slots[1] = slots[0].take();
        slots[0] = Some(entry);
    }

    fn lookup(&self, json: &Arc<str>) -> Option<Arc<SliceValueEntry>> {
        let slots = self.slots.lock();
        for entry in slots.iter().flatten() {
            if Arc::ptr_eq(&entry.json, json) {
                return Some(Arc::clone(entry));
            }
        }
        None
    }

    fn resolve_or_parse(&self, json: &Arc<str>) -> Result<Arc<Value>, serde_json::Error> {
        if let Some(entry) = self.lookup(json)
            && let Some(value) = entry.resolve()
        {
            return Ok(value);
        }
        let parsed = Arc::new(serde_json::from_str::<Value>(json)?);
        self.record(Arc::new(SliceValueEntry::ready(Arc::clone(json), Arc::clone(&parsed))));
        Ok(parsed)
    }
}

/// Pre-encoded `tokio::sync::watch<Arc<str>>` feed for a single state slice.
pub struct SliceFeed {
    channel: Arc<FeedChannel>,
    clean_farm: Option<CleanFarmPair>,
    value_cache: Arc<SliceValueCache>,
}

impl SliceFeed {
    fn from_channel(channel: Arc<FeedChannel>, kind: SliceKind) -> Self {
        let clean_farm = (kind == SliceKind::Farm).then(|| {
            let initial = channel.snapshot();
            Arc::new(Snapshot::new(CleanFarmEntry::ready(initial.clone(), initial)))
        });
        Self {
            channel,
            clean_farm,
            value_cache: Arc::new(SliceValueCache::default()),
        }
    }

    fn new(kind: SliceKind, initial_seq: i64, initial_json: impl Into<Arc<str>>) -> Self {
        Self::from_channel(Arc::new(FeedChannel::new(slice_topic(kind), initial_seq, initial_json)), kind)
    }

    /// Creates a [`SliceFeed`] serialized from an initial typed slice value.
    pub fn from_value<T: Serialize>(kind: SliceKind, initial_seq: i64, value: &T) -> Self {
        let json: Arc<str> = Arc::from(serde_json::to_string(value).unwrap_or_else(|_| "null".into()));
        let feed = Self::new(kind, initial_seq, Arc::clone(&json));
        if let Ok(val) = serde_json::to_value(value) {
            feed.value_cache.record(Arc::new(SliceValueEntry::ready(json, Arc::new(val))));
        }
        feed
    }

    pub fn seq(&self) -> i64 {
        self.channel.seq()
    }

    pub fn snapshot_json(&self) -> Arc<str> {
        self.channel.snapshot()
    }

    pub fn has_watchers(&self) -> bool {
        self.channel.has_watchers()
    }

    pub fn watcher_count(&self) -> usize {
        self.channel.watcher_count()
    }

    /// Records the pre-encoded clean initial snapshot paired with a burst `farm` frame
    /// so initial subscribers resolve in O(1) without per-subscriber JSON reparsing.
    pub fn record_clean_farm(&self, burst_json: Arc<str>, clean_json: Arc<str>) {
        if let Some(pair) = &self.clean_farm {
            pair.set(CleanFarmEntry::ready(burst_json, clean_json));
        }
    }

    /// Records a burst `farm` frame whose clean (`effects: []`) JSON is encoded lazily on first
    /// initial subscriber connect without cloning `view`/`progress` or double-encoding on burst ticks.
    pub fn record_clean_farm_lazy(&self, burst_json: Arc<str>, frame: Arc<FarmFrame>) {
        if let Some(pair) = &self.clean_farm {
            pair.set(CleanFarmEntry::lazy(burst_json, frame));
        }
    }

    #[cfg(all(test, not(feature = "loom")))]
    fn publish_farm_if_newer(&self, frame: &FarmFrame) -> bool {
        let Ok(burst_json) = encode_slice(frame) else {
            return false;
        };
        let clean_json = if frame.effects.is_empty() {
            burst_json.clone()
        } else {
            let clean = FarmFrame {
                seq: frame.seq,
                view: frame.view.clone(),
                progress: frame.progress.clone(),
                effects: Vec::new(),
            };
            encode_slice(&clean).unwrap_or_else(|_| burst_json.clone())
        };
        self.record_clean_farm(burst_json.clone(), clean_json);
        self.channel.publish_if_newer(frame.seq, burst_json)
    }

    /// Associates a pre-encoded `json` frame with its typed Rust [`ProjectedSlice`] so
    /// in-process Bridge subscribers resolve `Arc<Value>` directly via `serde_json::to_value`
    /// without reparsing JSON text.
    pub(crate) fn record_typed_value(&self, json: Arc<str>, slice: ProjectedSlice) {
        self.value_cache.record(Arc::new(SliceValueEntry::lazy(json, slice)));
    }

    /// Unconditionally publishes a new frame (e.g. burst `FarmEffect` or locale refresh),
    /// clamping `seq` to at least the previous sequence so `seq` never regresses.
    pub fn publish(&self, seq: i64, json: impl Into<Arc<str>>) {
        self.channel.publish(seq, json);
    }

    /// Serializes `value` and publishes it at `seq`.
    pub fn publish_value<T: Serialize>(&self, seq: i64, value: &T) {
        if let Ok(json) = serde_json::to_string(value) {
            let json: Arc<str> = Arc::from(json);
            if let Ok(val) = serde_json::to_value(value) {
                self.value_cache
                    .record(Arc::new(SliceValueEntry::ready(Arc::clone(&json), Arc::new(val))));
            }
            self.publish(seq, json);
        }
    }

    /// Subscribes with `(seq, generation, json)` metadata for SSE `Last-Event-ID` streaming.
    pub fn subscribe(&self) -> SliceSubscription {
        SliceSubscription {
            inner: self.channel.subscribe(),
            clean_farm: self.clean_farm.clone(),
            value_cache: Arc::clone(&self.value_cache),
        }
    }
}

/// Subscription handle for a single [`SliceFeed`] preserving `seq` and SSE `Last-Event-ID` semantics.
pub struct SliceSubscription {
    inner: FeedSubscription,
    clean_farm: Option<CleanFarmPair>,
    value_cache: Arc<SliceValueCache>,
}

impl SliceSubscription {
    pub fn topic(&self) -> &'static str {
        self.inner.topic()
    }

    /// Reads the current snapshot, marks it seen, and swaps pre-encoded clean `farm` JSON when `is_initial`.
    pub fn borrow_and_update(&mut self, is_initial: bool) -> SliceFrame {
        let mut frame = SliceFrame::from(self.inner.borrow_and_update());
        if is_initial && let Some(clean_farm) = &self.clean_farm {
            frame.json = initial_farm_json(clean_farm, &frame.json);
        }
        frame
    }

    /// Resolves `frame` into a shared `Arc<Value>` for in-process Bridge outlets.
    ///
    /// For in-process [`StateFeed`] updates this converts directly from the typed Rust slice struct
    /// via a shared `OnceLock` (zero JSON text reparsing). External raw-JSON feeds parse once per
    /// unique `Arc<str>` and share the cached result across all attached subscribers.
    pub fn resolve_value(&self, frame: &SliceFrame) -> Result<Arc<Value>, serde_json::Error> {
        if let Some(clean_farm) = &self.clean_farm
            && let Some(val) = clean_farm.load().resolve_clean_value(&frame.json)
        {
            return Ok(val);
        }
        self.value_cache.resolve_or_parse(&frame.json)
    }

    /// Awaits the next published snapshot update; returns `false` when the feed drops.
    pub async fn changed(&mut self) -> bool {
        self.inner.changed().await
    }

    /// Converts this subscription into a `WatchStream`-backed stream of `(seq, json)`
    /// honoring `after_seq` (`Last-Event-ID` / `?after=<seq>`) without per-client serialization.
    pub fn into_json_watch_stream(self, after_seq: Option<i64>) -> Pin<Box<dyn Stream<Item = (i64, Arc<str>)> + Send>> {
        let clean_farm = self.clean_farm;
        self.inner.into_watch_stream(after_seq, move |json| match &clean_farm {
            Some(pair) => initial_farm_json(pair, &json),
            None => json,
        })
    }
}

fn initial_farm_json(clean_farm: &Snapshot<CleanFarmEntry>, json: &Arc<str>) -> Arc<str> {
    let entry = clean_farm.load();
    if Arc::ptr_eq(&entry.burst_json, json) || entry.burst_json.as_ref() == json.as_ref() {
        return entry.resolve_clean();
    }
    json.clone()
}

fn empty_inbox_slice() -> InboxSlice {
    InboxSlice {
        seq: 0,
        items: Vec::new(),
        call: vibevalley_protocol::CallState::Idle,
        call_reason: String::new(),
    }
}

fn empty_farm_frame() -> FarmFrame {
    FarmFrame {
        seq: 0,
        view: FarmView {
            level: FarmLevel::default(),
            plots: Default::default(),
            plays: Default::default(),
            decorations: Vec::new(),
        },
        progress: None,
        effects: Vec::new(),
    }
}

fn empty_slice_json(kind: SliceKind) -> Arc<str> {
    let raw = match kind {
        SliceKind::Board => serde_json::to_string(&BoardSlice::default()).expect("BoardSlice serializes"),
        SliceKind::Sessions => serde_json::to_string(&SessionsSlice::default()).expect("SessionsSlice serializes"),
        SliceKind::Collab => serde_json::to_string(&CollabSlice::default()).expect("CollabSlice serializes"),
        SliceKind::Inbox => serde_json::to_string(&empty_inbox_slice()).expect("InboxSlice serializes"),
        SliceKind::Ops => serde_json::to_string(&OpsSlice::default()).expect("OpsSlice serializes"),
        SliceKind::Farm => serde_json::to_string(&empty_farm_frame()).expect("FarmFrame serializes"),
    };
    Arc::<str>::from(raw)
}

/// Marker trait implemented by the six protocol slice structs that can be
/// subscribed directly as zero-JSON `Arc<T>` values via [`StateFeed::subscribe_typed`].
pub trait TypedSlice: serde::de::DeserializeOwned + Sized + Send + Sync + 'static {
    const KIND: SliceKind;
    fn subscribe_from(feed: &StateFeed) -> watch::Receiver<Arc<Self>>;
    fn snapshot_from(feed: &StateFeed) -> Arc<Self>;
}

macro_rules! impl_typed_slice {
    ($ty:ty, $kind:expr, $field:ident) => {
        impl TypedSlice for $ty {
            const KIND: SliceKind = $kind;
            fn subscribe_from(feed: &StateFeed) -> watch::Receiver<Arc<Self>> {
                let rx = feed.typed.$field.subscribe();
                feed.hub.wake_if_stale(SliceKey($kind));
                rx
            }
            fn snapshot_from(feed: &StateFeed) -> Arc<Self> {
                feed.typed.$field.borrow().clone()
            }
        }
    };
}

impl_typed_slice!(BoardSlice, SliceKind::Board, board);
impl_typed_slice!(SessionsSlice, SliceKind::Sessions, session);
impl_typed_slice!(CollabSlice, SliceKind::Collab, collab);
impl_typed_slice!(InboxSlice, SliceKind::Inbox, inbox);
impl_typed_slice!(OpsSlice, SliceKind::Ops, ops);
impl_typed_slice!(FarmFrame, SliceKind::Farm, farm);

/// Typed projected slice payload published alongside pre-encoded JSON in [`StateFeed::start_batch_typed`].
#[derive(Clone)]
pub(crate) enum ProjectedSlice {
    Board(Arc<BoardSlice>),
    Sessions(Arc<SessionsSlice>),
    Collab(Arc<CollabSlice>),
    Inbox(Arc<InboxSlice>),
    Ops(Arc<OpsSlice>),
    Farm(Arc<FarmFrame>),
}

impl ProjectedSlice {
    fn to_json_value(&self) -> Result<Value, serde_json::Error> {
        match self {
            Self::Board(v) => serde_json::to_value(v.as_ref()),
            Self::Sessions(v) => serde_json::to_value(v.as_ref()),
            Self::Collab(v) => serde_json::to_value(v.as_ref()),
            Self::Inbox(v) => serde_json::to_value(v.as_ref()),
            Self::Ops(v) => serde_json::to_value(v.as_ref()),
            Self::Farm(v) => serde_json::to_value(v.as_ref()),
        }
    }
}

/// Batch item outcome returned by typed server slice projectors.
pub(crate) type TypedBatchOutcome<E> = (SliceKind, i64, Result<(FeedPublish, Option<ProjectedSlice>), E>);

struct TypedSliceFeeds {
    board: watch::Sender<Arc<BoardSlice>>,
    session: watch::Sender<Arc<SessionsSlice>>,
    collab: watch::Sender<Arc<CollabSlice>>,
    inbox: watch::Sender<Arc<InboxSlice>>,
    ops: watch::Sender<Arc<OpsSlice>>,
    farm: watch::Sender<Arc<FarmFrame>>,
}

impl TypedSliceFeeds {
    fn new() -> Self {
        let (board, _) = watch::channel(Arc::new(BoardSlice::default()));
        let (session, _) = watch::channel(Arc::new(SessionsSlice::default()));
        let (collab, _) = watch::channel(Arc::new(CollabSlice::default()));
        let (inbox, _) = watch::channel(Arc::new(empty_inbox_slice()));
        let (ops, _) = watch::channel(Arc::new(OpsSlice::default()));
        let (farm, _) = watch::channel(Arc::new(empty_farm_frame()));
        Self {
            board,
            session,
            collab,
            inbox,
            ops,
            farm,
        }
    }

    fn publish(&self, slice: ProjectedSlice) {
        match slice {
            ProjectedSlice::Board(v) => {
                self.board.send_replace(v);
            }
            ProjectedSlice::Sessions(v) => {
                self.session.send_replace(v);
            }
            ProjectedSlice::Collab(v) => {
                self.collab.send_replace(v);
            }
            ProjectedSlice::Inbox(v) => {
                self.inbox.send_replace(v);
            }
            ProjectedSlice::Ops(v) => {
                self.ops.send_replace(v);
            }
            ProjectedSlice::Farm(v) => {
                self.farm.send_replace(v);
            }
        }
    }

    fn receiver_count(&self, kind: SliceKind) -> usize {
        match kind {
            SliceKind::Board => self.board.receiver_count(),
            SliceKind::Sessions => self.session.receiver_count(),
            SliceKind::Collab => self.collab.receiver_count(),
            SliceKind::Inbox => self.inbox.receiver_count(),
            SliceKind::Ops => self.ops.receiver_count(),
            SliceKind::Farm => self.farm.receiver_count(),
        }
    }

    fn snapshot(&self, kind: SliceKind) -> ProjectedSlice {
        match kind {
            SliceKind::Board => ProjectedSlice::Board(self.board.borrow().clone()),
            SliceKind::Sessions => ProjectedSlice::Sessions(self.session.borrow().clone()),
            SliceKind::Collab => ProjectedSlice::Collab(self.collab.borrow().clone()),
            SliceKind::Inbox => ProjectedSlice::Inbox(self.inbox.borrow().clone()),
            SliceKind::Ops => ProjectedSlice::Ops(self.ops.borrow().clone()),
            SliceKind::Farm => ProjectedSlice::Farm(self.farm.borrow().clone()),
        }
    }
}

/// Six pre-encoded slice feeds named in strict singular form, sharing the underlying [`FeedHub`] channels.
struct SliceFeedSet {
    pub board: SliceFeed,
    pub session: SliceFeed,
    pub collab: SliceFeed,
    pub inbox: SliceFeed,
    pub ops: SliceFeed,
    pub farm: SliceFeed,
}

impl SliceFeedSet {
    fn from_hub(hub: &FeedHub<SliceKey, SLICE_COUNT>) -> Self {
        Self {
            board: SliceFeed::from_channel(hub.channel_arc(SliceKey(SliceKind::Board)), SliceKind::Board),
            session: SliceFeed::from_channel(hub.channel_arc(SliceKey(SliceKind::Sessions)), SliceKind::Sessions),
            collab: SliceFeed::from_channel(hub.channel_arc(SliceKey(SliceKind::Collab)), SliceKind::Collab),
            inbox: SliceFeed::from_channel(hub.channel_arc(SliceKey(SliceKind::Inbox)), SliceKind::Inbox),
            ops: SliceFeed::from_channel(hub.channel_arc(SliceKey(SliceKind::Ops)), SliceKind::Ops),
            farm: SliceFeed::from_channel(hub.channel_arc(SliceKey(SliceKind::Farm)), SliceKind::Farm),
        }
    }

    fn get(&self, kind: SliceKind) -> &SliceFeed {
        match kind {
            SliceKind::Board => &self.board,
            SliceKind::Sessions => &self.session,
            SliceKind::Collab => &self.collab,
            SliceKind::Inbox => &self.inbox,
            SliceKind::Ops => &self.ops,
            SliceKind::Farm => &self.farm,
        }
    }
}

/// Single-flight dirty `SliceMask` coalescer and monotonic sequence projector.
pub struct StateFeed {
    hub: Arc<FeedHub<SliceKey, SLICE_COUNT>>,
    feeds: SliceFeedSet,
    typed: Arc<TypedSliceFeeds>,
}

impl StateFeed {
    /// Creates a [`StateFeed`] with the protocol `STATE_EVERY_MS` coalescing window.
    pub fn new() -> Self {
        Self::with_throttle(Duration::from_millis(STATE_EVERY_MS))
    }

    /// Creates a [`StateFeed`] with an explicit leading/trailing throttle duration.
    /// Passing `Duration::ZERO` projects every coalesced single-flight batch immediately.
    fn with_throttle(throttle: Duration) -> Self {
        let hub = Arc::new(FeedHub::new(throttle, |key: SliceKey| (0, empty_slice_json(key.0))));
        let typed = Arc::new(TypedSliceFeeds::new());
        for &key in SliceKey::all() {
            let weak = Arc::downgrade(&typed);
            hub.channel(key)
                .set_extra_watchers(move || weak.upgrade().map_or(0, |feeds| feeds.receiver_count(key.0)));
        }
        let feeds = SliceFeedSet::from_hub(&hub);
        for &key in SliceKey::all() {
            let feed = feeds.get(key.0);
            feed.record_typed_value(feed.snapshot_json(), typed.snapshot(key.0));
        }
        Self { hub, feeds, typed }
    }

    /// Latest global monotonic sequence number.
    pub fn seq(&self) -> i64 {
        self.hub.seq()
    }

    /// Latest sequence number that dirtied `kind`.
    pub fn dirty_seq(&self, kind: SliceKind) -> i64 {
        self.hub.dirty_seq(SliceKey(kind))
    }

    /// Current per-slice published sequence numbers keyed by slice name.
    pub fn slice_seqs(&self) -> BTreeMap<String, i64> {
        self.hub.seqs()
    }

    /// Current watcher counts per slice feed keyed by slice name.
    pub fn watcher_counts(&self) -> BTreeMap<String, u32> {
        self.hub.watcher_counts()
    }

    /// Returns the feed for `kind`.
    pub fn feed(&self, kind: SliceKind) -> &SliceFeed {
        self.feeds.get(kind)
    }

    /// Returns all 6 pre-encoded feeds.
    #[cfg(all(test, not(feature = "loom")))]
    fn feeds(&self) -> &SliceFeedSet {
        &self.feeds
    }

    /// Returns the current pre-encoded JSON snapshot for `kind`.
    pub fn snapshot_json(&self, kind: SliceKind) -> Arc<str> {
        self.hub.snapshot(SliceKey(kind))
    }

    /// Subscribes to pre-encoded JSON updates on `kind` via `tokio::sync::watch<Arc<str>>`.
    /// If `kind` was dirtied while watcherless, immediately schedules an on-demand projection.
    pub fn subscribe_json(&self, kind: SliceKind) -> watch::Receiver<Arc<str>> {
        self.hub.subscribe_payload(SliceKey(kind))
    }

    /// Subscribes to `kind` preserving `seq` and SSE `Last-Event-ID` semantics.
    /// If `kind` was dirtied while watcherless, immediately schedules an on-demand projection.
    pub fn subscribe(&self, kind: SliceKind) -> SliceSubscription {
        let feed = self.feeds.get(kind);
        SliceSubscription {
            inner: self.hub.subscribe(SliceKey(kind)),
            clean_farm: feed.clean_farm.clone(),
            value_cache: Arc::clone(&feed.value_cache),
        }
    }

    /// Subscribes to zero-JSON typed `Arc<T>` updates for slice `T`.
    /// If the slice was dirtied while watcherless, immediately schedules an on-demand projection.
    pub fn subscribe_typed<T: TypedSlice>(&self) -> watch::Receiver<Arc<T>> {
        T::subscribe_from(self)
    }

    /// Returns the latest typed `Arc<T>` snapshot for slice `T`.
    pub fn snapshot_typed<T: TypedSlice>(&self) -> Arc<T> {
        T::snapshot_from(self)
    }

    /// Type-erased typed slice subscription for [`crate::gateway::api::Server`].
    pub fn subscribe_typed_raw(&self, slice: SliceKind) -> Box<dyn std::any::Any + Send + Sync> {
        match slice {
            SliceKind::Board => Box::new(self.subscribe_typed::<BoardSlice>()),
            SliceKind::Sessions => Box::new(self.subscribe_typed::<SessionsSlice>()),
            SliceKind::Collab => Box::new(self.subscribe_typed::<CollabSlice>()),
            SliceKind::Inbox => Box::new(self.subscribe_typed::<InboxSlice>()),
            SliceKind::Ops => Box::new(self.subscribe_typed::<OpsSlice>()),
            SliceKind::Farm => Box::new(self.subscribe_typed::<FarmFrame>()),
        }
    }

    /// Returns `true` if any slice has an unprojected dirty watermark or lazy-deferred bit.
    pub fn has_unprojected_dirty(&self) -> bool {
        self.hub.has_unprojected_dirty()
    }

    /// Subscribes to `mark_dirty` sequence bumps (wakes even if `start` hasn't run).
    pub fn subscribe_dirty(&self) -> watch::Receiver<i64> {
        self.hub.subscribe_dirty()
    }

    /// Subscribes to projector cycle completions.
    pub fn subscribe_cycles(&self) -> watch::Receiver<u64> {
        self.hub.subscribe_cycles()
    }

    /// Marks the slices in `mask` dirty, advances the monotonic global `seq`,
    /// updates per-slice dirty watermarks, and wakes the single-flight projector loop.
    pub fn mark_dirty(&self, mask: SliceMask) -> i64 {
        self.hub.mark_dirty_bits(mask.bits())
    }

    /// Spawns the single-flight projector worker on `task` using single-slice `projector`.
    pub fn start<F, Fut, E>(self: &Arc<Self>, task: &TaskGroup, mut projector: F)
    where
        F: FnMut(SliceKind, i64) -> Fut + Send + 'static,
        Fut: std::future::Future<Output = Result<Arc<str>, E>> + Send + 'static,
        E: std::fmt::Display + Send + 'static,
    {
        self.hub.start(task, "state.feed", move |key: SliceKey, seq| projector(key.0, seq));
    }

    /// Spawns the single-flight batch projector worker on `task`.
    ///
    /// Slices dirtied in the same flush cycle are delivered together to `projector` so
    /// shared snapshots (`issues`, `sessions`) are queried from the database once per batch.
    /// Slices with no active watcher are deferred lazily until `subscribe` or `flush`.
    pub fn start_batch<F, Fut, E>(self: &Arc<Self>, task: &TaskGroup, mut projector: F)
    where
        F: FnMut(Vec<(SliceKind, i64)>) -> Fut + Send + 'static,
        Fut: std::future::Future<Output = Vec<(SliceKind, i64, Result<Arc<str>, E>)>> + Send + 'static,
        E: std::fmt::Display + Send + 'static,
    {
        self.hub.start_batch(task, "state.feed", move |batch: Vec<(SliceKey, i64)>| {
            let fut = projector(batch.into_iter().map(|(k, seq)| (k.0, seq)).collect());
            async move { fut.await.into_iter().map(|(k, seq, res)| (SliceKey(k), seq, res)).collect() }
        });
    }

    /// Spawns the single-flight typed batch projector worker on `task`, publishing
    /// both pre-encoded JSON frames and zero-JSON typed `Arc<T>` snapshots atomically
    /// only when body content changed (or when forced for burst effects).
    pub(crate) fn start_batch_typed<F, Fut, E>(self: &Arc<Self>, task: &TaskGroup, mut projector: F)
    where
        F: FnMut(Vec<(SliceKind, i64)>, bool) -> Fut + Send + 'static,
        Fut: std::future::Future<Output = Vec<TypedBatchOutcome<E>>> + Send + 'static,
        E: std::fmt::Display + Send + 'static,
    {
        let typed = Arc::clone(&self.typed);
        self.hub.start_batch_with_meta(
            task,
            "state.feed",
            move |batch: Vec<(SliceKey, i64)>, can_defer: bool| {
                let fut = projector(batch.into_iter().map(|(k, seq)| (k.0, seq)).collect(), can_defer);
                async move { fut.await.into_iter().map(|(k, seq, res)| (SliceKey(k), seq, res)).collect() }
            },
            move |_key, _seq, slice| {
                typed.publish(slice);
            },
        );
    }

    /// Wakes the projector immediately (bypassing throttle cooldown and watcherless deferral)
    /// and waits until all currently dirty slices are projected or the projector stops.
    pub async fn flush(&self) {
        self.hub.flush().await;
    }
}

impl Default for StateFeed {
    fn default() -> Self {
        Self::new()
    }
}

#[cfg(all(test, feature = "loom"))]
pub mod loom_models {
    use loom::sync::Arc;
    use loom::sync::Notify;
    use loom::sync::atomic::{AtomicU64, Ordering};
    use loom::thread;

    use super::SliceWakeGate;

    fn bounded_model(f: impl Fn() + Send + Sync + 'static) {
        let mut builder = loom::model::Builder::new();
        builder.max_branches = 100_000;
        builder.preemption_bound = Some(2);
        builder.check(f);
    }

    #[test]
    fn concurrent_commits_never_miss_wakeup_or_regress_dirty_seq() {
        bounded_model(|| {
            let gate = Arc::new(SliceWakeGate::new(0));
            let notify = Arc::new(Notify::new());

            let p1 = {
                let gate = gate.clone();
                let notify = notify.clone();
                thread::spawn(move || {
                    let (seq, should_wake) = gate.record_commit(1 << 0);
                    if should_wake {
                        notify.notify();
                    }
                    seq
                })
            };

            let p2 = {
                let gate = gate.clone();
                let notify = notify.clone();
                thread::spawn(move || {
                    let (seq, should_wake) = gate.record_commit(1 << 0);
                    if should_wake {
                        notify.notify();
                    }
                    seq
                })
            };

            let consumer = {
                let gate = gate.clone();
                let notify = notify.clone();
                thread::spawn(move || {
                    let mut published = 0i64;
                    while published < 2 {
                        let mask = gate.take_pending();
                        if mask == 0 {
                            notify.wait();
                            continue;
                        }
                        if (mask & (1 << 0)) != 0 {
                            let dirty = gate.dirty_seq(0);
                            assert!(dirty >= 1, "dirty_seq(0) must reflect at least the commit that set bit 0");
                            assert!(dirty >= published, "dirty_seq(0) must never regress");
                            published = dirty;
                        }
                    }
                    published
                })
            };

            let seq1 = p1.join().unwrap();
            let seq2 = p2.join().unwrap();
            let mut published = consumer.join().unwrap();

            if (gate.take_pending() & (1 << 0)) != 0 {
                let dirty = gate.dirty_seq(0);
                assert!(dirty >= published, "late pending bit must never regress dirty_seq");
                published = dirty;
            }

            assert_eq!(seq1.max(seq2), 2);
            assert_eq!(gate.seq(), 2);
            assert_eq!(gate.dirty_seq(0), 2);
            assert_eq!(published, 2);
            assert_eq!(gate.take_pending(), 0);
        });
    }

    #[test]
    fn acquire_release_edge_publishes_prior_writes_to_consumer() {
        bounded_model(|| {
            let gate = Arc::new(SliceWakeGate::new(0));
            let notify = Arc::new(Notify::new());
            let payload0 = Arc::new(AtomicU64::new(0));
            let payload1 = Arc::new(AtomicU64::new(0));

            let p1 = {
                let gate = gate.clone();
                let notify = notify.clone();
                let payload0 = payload0.clone();
                thread::spawn(move || {
                    payload0.store(0xA1, Ordering::Relaxed);
                    let (_seq, should_wake) = gate.record_commit(1 << 0);
                    if should_wake {
                        notify.notify();
                    }
                })
            };

            let p2 = {
                let gate = gate.clone();
                let notify = notify.clone();
                let payload1 = payload1.clone();
                thread::spawn(move || {
                    payload1.store(0xB2, Ordering::Relaxed);
                    let (_seq, should_wake) = gate.record_commit(1 << 2);
                    if should_wake {
                        notify.notify();
                    }
                })
            };

            let consumer = {
                let gate = gate.clone();
                let notify = notify.clone();
                thread::spawn(move || {
                    let mut seen = 0u8;
                    while seen != ((1 << 0) | (1 << 2)) {
                        let mask = gate.take_pending();
                        if mask == 0 {
                            notify.wait();
                            continue;
                        }
                        if (mask & (1 << 0)) != 0 {
                            assert_eq!(payload0.load(Ordering::Relaxed), 0xA1);
                            assert!(gate.dirty_seq(0) >= 1);
                            seen |= 1 << 0;
                        }
                        if (mask & (1 << 2)) != 0 {
                            assert_eq!(payload1.load(Ordering::Relaxed), 0xB2);
                            assert!(gate.dirty_seq(2) >= 1);
                            seen |= 1 << 2;
                        }
                    }
                })
            };

            p1.join().unwrap();
            p2.join().unwrap();
            consumer.join().unwrap();
            assert_eq!(gate.take_pending(), 0);
        });
    }

    #[test]
    fn lazy_deferral_and_concurrent_demand_never_miss_wakeup() {
        bounded_model(|| {
            let gate = Arc::new(SliceWakeGate::new(0));
            let notify = Arc::new(Notify::new());

            let (_seq, should_wake) = gate.record_commit(1 << 0);
            if should_wake {
                notify.notify();
            }

            let consumer = {
                let gate = gate.clone();
                let notify = notify.clone();
                thread::spawn(move || {
                    let mut projected = false;
                    for _ in 0..4 {
                        let pending = gate.take_pending();
                        let demanded = gate.take_demand();
                        let work = pending | demanded;
                        if work == 0 {
                            notify.wait();
                            continue;
                        }
                        if (demanded & (1 << 0)) != 0 {
                            assert!(gate.dirty_seq(0) >= 1);
                            projected = true;
                            break;
                        }
                        gate.mark_lazy_deferred(work);
                    }
                    projected
                })
            };

            let subscriber = {
                let gate = gate.clone();
                let notify = notify.clone();
                thread::spawn(move || {
                    let _ = gate.request_demand(1 << 0);
                    notify.notify();
                })
            };

            subscriber.join().unwrap();
            let projected = consumer.join().unwrap();
            assert!(
                projected || (gate.take_demand() & (1 << 0)) != 0 || (gate.take_pending() & (1 << 0)) != 0,
                "demanded lazy slice must either be projected or remain visibly pending"
            );
        });
    }
}

#[cfg(all(test, not(feature = "loom")))]
mod tests {
    use std::sync::atomic::{AtomicUsize, Ordering};

    use serde_json::json;
    use tokio::sync::{Notify, oneshot};
    use v_core::sync::Mutex;
    use v_net::stream::StreamExt;

    use super::*;

    #[tokio::test]
    async fn single_flight_coalesces_concurrent_dirty_marks_and_preserves_monotonic_seq() {
        let task = TaskGroup::new();
        let feed = Arc::new(StateFeed::with_throttle(Duration::ZERO));

        let in_flight = Arc::new(AtomicUsize::new(0));
        let max_concurrent = Arc::new(AtomicUsize::new(0));
        let calls = Arc::new(Mutex::new(Vec::<(SliceKind, i64)>::new()));
        let first_entered = Arc::new(Notify::new());
        let first_gate = Arc::new(Mutex::new(None::<oneshot::Receiver<()>>));
        let (release_tx, release_rx) = oneshot::channel();
        *first_gate.lock() = Some(release_rx);

        let in_flight_c = in_flight.clone();
        let max_concurrent_c = max_concurrent.clone();
        let calls_c = calls.clone();
        let first_entered_c = first_entered.clone();
        let first_gate_c = first_gate.clone();

        feed.start(&task, move |kind, seq| {
            let in_flight = in_flight_c.clone();
            let max_concurrent = max_concurrent_c.clone();
            let calls = calls_c.clone();
            let first_entered = first_entered_c.clone();
            let first_gate = first_gate_c.clone();
            Box::pin(async move {
                let active = in_flight.fetch_add(1, Ordering::SeqCst) + 1;
                max_concurrent.fetch_max(active, Ordering::SeqCst);
                calls.lock().push((kind, seq));
                let gate = first_gate.lock().take();
                if let Some(rx) = gate {
                    first_entered.notify_one();
                    let _ = rx.await;
                }
                in_flight.fetch_sub(1, Ordering::SeqCst);
                Ok::<_, String>(Arc::<str>::from(json!({ "slice": kind.as_str(), "seq": seq, "v": seq }).to_string()))
            })
        });

        let mut json_rx = feed.subscribe_json(SliceKind::Board);
        assert_eq!(feed.mark_dirty(SliceMask::NONE), 0);
        assert_eq!(feed.mark_dirty(SliceMask::BOARD), 1);

        first_entered.notified().await;
        assert_eq!(feed.mark_dirty(SliceMask::BOARD), 2);
        assert_eq!(feed.mark_dirty(SliceMask::BOARD), 3);
        assert_eq!(feed.mark_dirty(SliceMask::BOARD | SliceMask::INBOX), 4);
        release_tx.send(()).unwrap();

        feed.flush().await;

        assert_eq!(max_concurrent.load(Ordering::SeqCst), 1, "single-flight must never overlap projections");
        let recorded = calls.lock().clone();
        assert_eq!(recorded, vec![(SliceKind::Board, 1), (SliceKind::Board, 4), (SliceKind::Inbox, 4)]);
        assert_eq!(feed.feeds().board.seq(), 4);
        assert_eq!(feed.feeds().inbox.seq(), 4);
        assert_eq!(feed.feeds().session.seq(), 0);
        assert!(json_rx.borrow_and_update().contains("\"seq\":4"));

        assert!(task.shutdown(Duration::from_secs(1)).await);
    }

    #[tokio::test(start_paused = true)]
    async fn trailing_throttle_coalesces_burst_over_state_every_ms() {
        let task = TaskGroup::new();
        let feed = Arc::new(StateFeed::new());
        let calls = Arc::new(Mutex::new(Vec::<i64>::new()));
        let calls_c = calls.clone();

        feed.start(&task, move |kind, seq| {
            let calls = calls_c.clone();
            Box::pin(async move {
                if kind == SliceKind::Ops {
                    calls.lock().push(seq);
                }
                Ok::<_, String>(Arc::<str>::from(json!({ "seq": seq, "v": seq }).to_string()))
            })
        });

        let mut sub = feed.subscribe(SliceKind::Ops);
        assert_eq!(sub.borrow_and_update(true).seq, 0);

        assert_eq!(feed.mark_dirty(SliceMask::OPS), 1);
        assert!(sub.changed().await);
        assert_eq!(sub.borrow_and_update(false).seq, 1);

        assert_eq!(feed.mark_dirty(SliceMask::OPS), 2);
        assert_eq!(feed.mark_dirty(SliceMask::OPS), 3);
        assert_eq!(feed.mark_dirty(SliceMask::OPS), 4);
        tokio::time::advance(Duration::from_millis(STATE_EVERY_MS - 1)).await;
        tokio::task::yield_now().await;
        assert_eq!(feed.feeds().ops.seq(), 1, "burst must hold until STATE_EVERY_MS elapses");

        tokio::time::advance(Duration::from_millis(1)).await;
        assert!(sub.changed().await);
        assert_eq!(sub.borrow_and_update(false).seq, 4);
        assert_eq!(*calls.lock(), vec![1, 4]);

        assert!(task.shutdown(Duration::from_secs(1)).await);
    }

    #[tokio::test]
    async fn sse_last_event_id_and_farm_initial_effect_stripping() {
        let feed = Arc::new(StateFeed::new());
        let farm_feed = &feed.feeds().farm;

        let empty_view = FarmView {
            level: FarmLevel::default(),
            plots: Default::default(),
            plays: Default::default(),
            decorations: Vec::new(),
        };
        let frame_with_effect = FarmFrame {
            seq: 5,
            view: empty_view.clone(),
            progress: None,
            effects: vec![vibevalley_protocol::GameEffect::LevelUp(vibevalley_protocol::GameEffectLevelUp { level: 2 })],
        };
        assert!(farm_feed.publish_farm_if_newer(&frame_with_effect));

        let mut initial_stream = feed.subscribe(SliceKind::Farm).into_json_watch_stream(None);
        let (seq, json_str) = initial_stream.next().await.unwrap();
        assert_eq!(seq, 5);
        let parsed: serde_json::Value = serde_json::from_str(&json_str).unwrap();
        assert_eq!(parsed["effects"], json!([]));

        let mut initial_sub = feed.subscribe(SliceKind::Farm);
        let initial_frame = initial_sub.borrow_and_update(true);
        let parsed_sub: serde_json::Value = serde_json::from_str(&initial_frame.json).unwrap();
        assert_eq!(parsed_sub["effects"], json!([]));

        let mut resume_stream = feed.subscribe(SliceKind::Farm).into_json_watch_stream(Some(5));
        assert!(
            v_core::task::timeout(Duration::from_millis(30), resume_stream.next()).await.is_err(),
            "matching Last-Event-ID must skip initial snapshot"
        );

        let next_frame = FarmFrame {
            seq: 6,
            view: empty_view,
            progress: None,
            effects: vec![vibevalley_protocol::GameEffect::LevelUp(vibevalley_protocol::GameEffectLevelUp { level: 3 })],
        };
        assert!(farm_feed.publish_farm_if_newer(&next_frame));

        let (seq6, json6) = resume_stream.next().await.unwrap();
        assert_eq!(seq6, 6);
        let parsed6: serde_json::Value = serde_json::from_str(&json6).unwrap();
        assert_eq!(parsed6["effects"].as_array().map(Vec::len), Some(1));
        assert_eq!(parsed6["effects"][0]["level"], 3);
    }

    #[tokio::test]
    async fn watcherless_slices_defer_lazily_until_subscribe_or_flush() {
        let task = TaskGroup::new();
        let feed = Arc::new(StateFeed::with_throttle(Duration::ZERO));
        let batches = Arc::new(Mutex::new(Vec::<Vec<(SliceKind, i64)>>::new()));
        let batches_c = batches.clone();

        feed.start_batch(&task, move |batch| {
            let batches = batches_c.clone();
            async move {
                batches.lock().push(batch.clone());
                batch
                    .into_iter()
                    .map(|(k, seq)| {
                        (
                            k,
                            seq,
                            Ok::<_, String>(Arc::<str>::from(json!({ "slice": k.as_str(), "seq": seq }).to_string())),
                        )
                    })
                    .collect()
            }
        });

        let mut board_sub = feed.subscribe(SliceKind::Board);
        assert_eq!(board_sub.borrow_and_update(true).seq, 0);

        let seq = feed.mark_dirty(SliceMask::BOARD | SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM);
        assert_eq!(seq, 1);
        assert!(board_sub.changed().await);
        assert_eq!(board_sub.borrow_and_update(false).seq, 1);

        tokio::task::yield_now().await;
        assert_eq!(batches.lock().len(), 1);
        assert_eq!(batches.lock()[0], vec![(SliceKind::Board, 1)]);
        assert_eq!(feed.feeds().session.seq(), 0);
        assert_eq!(feed.feeds().inbox.seq(), 0);
        assert_eq!(feed.feeds().farm.seq(), 0);

        let mut inbox_sub = feed.subscribe(SliceKind::Inbox);
        assert!(inbox_sub.changed().await);
        assert_eq!(inbox_sub.borrow_and_update(false).seq, 1);
        assert_eq!(feed.feeds().session.seq(), 0);
        assert_eq!(feed.feeds().farm.seq(), 0);

        feed.flush().await;
        assert_eq!(feed.feeds().session.seq(), 1);
        assert_eq!(feed.feeds().farm.seq(), 1);
        let recorded = batches.lock().clone();
        assert_eq!(
            recorded.last().unwrap(),
            &vec![(SliceKind::Sessions, 1), (SliceKind::Farm, 1)],
            "flush must coalesce remaining dirty slices into a single shared batch"
        );

        assert!(task.shutdown(Duration::from_secs(1)).await);
    }

    #[tokio::test]
    async fn watched_four_slice_dirty_mark_delivers_single_shared_batch() {
        let task = TaskGroup::new();
        let feed = Arc::new(StateFeed::with_throttle(Duration::ZERO));
        let batches = Arc::new(Mutex::new(Vec::<Vec<(SliceKind, i64)>>::new()));
        let batches_c = batches.clone();

        feed.start_batch(&task, move |batch| {
            let batches = batches_c.clone();
            async move {
                batches.lock().push(batch.clone());
                batch
                    .into_iter()
                    .map(|(k, seq)| (k, seq, Ok::<_, String>(Arc::<str>::from(json!({ "seq": seq }).to_string()))))
                    .collect()
            }
        });

        let _w_board = feed.subscribe(SliceKind::Board);
        let _w_sessions = feed.subscribe(SliceKind::Sessions);
        let _w_inbox = feed.subscribe(SliceKind::Inbox);
        let _w_farm = feed.subscribe(SliceKind::Farm);

        feed.mark_dirty(SliceMask::BOARD | SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM);
        feed.flush().await;

        let recorded = batches.lock().clone();
        assert_eq!(recorded.len(), 1, "all 4 dirty watched slices must be delivered in 1 batch: {recorded:?}");
        assert_eq!(
            recorded[0],
            vec![(SliceKind::Board, 1), (SliceKind::Sessions, 1), (SliceKind::Inbox, 1), (SliceKind::Farm, 1),]
        );

        assert!(task.shutdown(Duration::from_secs(1)).await);
    }

    #[tokio::test(start_paused = true)]
    async fn watched_four_slice_dirty_mark_with_throttle_delivers_single_leading_batch() {
        let task = TaskGroup::new();
        let feed = Arc::new(StateFeed::new());
        let batches = Arc::new(Mutex::new(Vec::<Vec<(SliceKind, i64)>>::new()));
        let batches_c = batches.clone();

        feed.start_batch(&task, move |batch| {
            let batches = batches_c.clone();
            async move {
                batches.lock().push(batch.clone());
                batch
                    .into_iter()
                    .map(|(k, seq)| (k, seq, Ok::<_, String>(Arc::<str>::from(json!({ "seq": seq, "v": seq }).to_string()))))
                    .collect()
            }
        });

        let mut w_board = feed.subscribe(SliceKind::Board);
        let mut w_sessions = feed.subscribe(SliceKind::Sessions);
        let mut w_inbox = feed.subscribe(SliceKind::Inbox);
        let mut w_farm = feed.subscribe(SliceKind::Farm);
        assert_eq!(w_board.borrow_and_update(true).seq, 0);
        assert_eq!(w_sessions.borrow_and_update(true).seq, 0);
        assert_eq!(w_inbox.borrow_and_update(true).seq, 0);
        assert_eq!(w_farm.borrow_and_update(true).seq, 0);

        feed.mark_dirty(SliceMask::BOARD | SliceMask::SESSIONS | SliceMask::INBOX | SliceMask::FARM);
        assert!(w_farm.changed().await);
        assert_eq!(w_farm.borrow_and_update(false).seq, 1);

        tokio::time::advance(Duration::from_millis(STATE_EVERY_MS + 10)).await;
        tokio::task::yield_now().await;

        let recorded = batches.lock().clone();
        assert_eq!(
            recorded.len(),
            1,
            "co-dirtied 4 slices must not split across leading + trailing batches: {recorded:?}"
        );
        assert_eq!(
            recorded[0],
            vec![(SliceKind::Board, 1), (SliceKind::Sessions, 1), (SliceKind::Inbox, 1), (SliceKind::Farm, 1)]
        );

        assert!(task.shutdown(Duration::from_secs(1)).await);
    }

    #[tokio::test]
    async fn content_hash_dedup_skips_unchanged_broadcast_and_typed_subscriptions_wake_lazy_slices() {
        let task = TaskGroup::new();
        let feed = Arc::new(StateFeed::with_throttle(Duration::ZERO));
        let rev = Arc::new(AtomicUsize::new(1));
        let rev_c = rev.clone();

        feed.start_batch_typed(&task, move |batch, _can_defer| {
            let rev = rev_c.clone();
            async move {
                let count = rev.load(Ordering::SeqCst);
                batch
                    .into_iter()
                    .map(|(k, seq)| match k {
                        SliceKind::Board => {
                            let slice = Arc::new(BoardSlice {
                                seq,
                                commits: Some(vibevalley_protocol::CommitCount {
                                    total: count as i64,
                                    repos: Vec::new(),
                                }),
                                ..BoardSlice::default()
                            });
                            let json = encode_slice(slice.as_ref()).unwrap();
                            (k, seq, Ok::<_, String>((FeedPublish::Payload(json), Some(ProjectedSlice::Board(slice)))))
                        }
                        other => (
                            other,
                            seq,
                            Ok::<_, String>((FeedPublish::Payload(Arc::<str>::from(json!({ "seq": seq }).to_string())), None)),
                        ),
                    })
                    .collect()
            }
        });

        // Mark dirty while watcherless: must stay lazily deferred.
        assert_eq!(feed.mark_dirty(SliceMask::BOARD), 1);
        tokio::task::yield_now().await;
        assert_eq!(feed.feeds().board.seq(), 0);

        // Subscribing typed wakes the lazily deferred slice and receives the Arc<BoardSlice>.
        let mut board_rx = feed.subscribe_typed::<BoardSlice>();
        assert_eq!(feed.watcher_counts().get("board"), Some(&1));
        assert!(board_rx.changed().await.is_ok());
        assert_eq!(board_rx.borrow_and_update().commits.as_ref().map(|c| c.total), Some(1));

        // Conservative dirty mark with identical body must advance seq without waking typed or JSON watchers.
        assert_eq!(feed.mark_dirty(SliceMask::BOARD), 2);
        feed.flush().await;
        assert_eq!(feed.feeds().board.seq(), 2);
        assert!(!board_rx.has_changed().unwrap(), "unchanged body modulo seq must not wake typed subscribers");

        // Real body change wakes typed subscribers with the new Arc<BoardSlice>.
        rev.store(2, Ordering::SeqCst);
        assert_eq!(feed.mark_dirty(SliceMask::BOARD), 3);
        assert!(board_rx.changed().await.is_ok());
        assert_eq!(board_rx.borrow_and_update().commits.as_ref().map(|c| c.total), Some(2));
        assert_eq!(feed.snapshot_typed::<BoardSlice>().commits.as_ref().map(|c| c.total), Some(2));

        drop(board_rx);
        assert_eq!(feed.watcher_counts().get("board"), Some(&0));
        assert!(task.shutdown(Duration::from_secs(1)).await);
    }

    #[test]
    fn slice_value_cache_shares_typed_and_parsed_arc_values_with_two_slots() {
        let cache = SliceValueCache::default();
        let burst: Arc<str> = Arc::from(r#"{"seq":1,"effects":[{"kind":"coin"}]}"#);
        let clean: Arc<str> = Arc::from(r#"{"seq":1,"effects":[]}"#);
        let next: Arc<str> = Arc::from(r#"{"seq":2,"effects":[]}"#);

        let v_burst_1 = cache.resolve_or_parse(&burst).unwrap();
        let v_burst_2 = cache.resolve_or_parse(&burst).unwrap();
        assert!(Arc::ptr_eq(&v_burst_1, &v_burst_2));

        let v_clean_1 = cache.resolve_or_parse(&clean).unwrap();
        let v_burst_3 = cache.resolve_or_parse(&burst).unwrap();
        let v_clean_2 = cache.resolve_or_parse(&clean).unwrap();
        assert!(Arc::ptr_eq(&v_burst_1, &v_burst_3), "both burst and clean stay cached");
        assert!(Arc::ptr_eq(&v_clean_1, &v_clean_2));

        let v_next = cache.resolve_or_parse(&next).unwrap();
        assert_eq!(v_next["seq"], 2);
        let v_clean_3 = cache.resolve_or_parse(&clean).unwrap();
        assert!(Arc::ptr_eq(&v_clean_1, &v_clean_3), "most recent previous slot stays resident");
    }

    #[test]
    fn slice_subscription_resolve_value_uses_typed_struct_without_reparsing_json() {
        let feed = StateFeed::new();
        let board = Arc::new(BoardSlice {
            seq: 7,
            commits: Some(vibevalley_protocol::CommitCount {
                total: 42,
                repos: Vec::new(),
            }),
            ..BoardSlice::default()
        });
        // Intentionally associate a sentinel non-JSON Arc<str> to prove `resolve_value`
        // converts directly from `ProjectedSlice::Board` without calling `serde_json::from_str`.
        let sentinel: Arc<str> = Arc::from("not-parsed-when-typed-entry-is-present");
        feed.feed(SliceKind::Board)
            .record_typed_value(Arc::clone(&sentinel), ProjectedSlice::Board(board));
        feed.feed(SliceKind::Board).publish(7, sentinel);

        let mut sub_a = feed.subscribe(SliceKind::Board);
        let mut sub_b = feed.subscribe(SliceKind::Board);
        let frame_a = sub_a.borrow_and_update(true);
        let frame_b = sub_b.borrow_and_update(true);

        let val_a = sub_a.resolve_value(&frame_a).expect("typed slice resolves directly");
        let val_b = sub_b.resolve_value(&frame_b).expect("second subscriber reuses OnceLock value");
        assert_eq!(val_a["seq"], 7);
        assert_eq!(val_a["commits"]["total"], 42);
        assert!(Arc::ptr_eq(&val_a, &val_b), "all bridge clients share one Arc<Value>");
    }
}
