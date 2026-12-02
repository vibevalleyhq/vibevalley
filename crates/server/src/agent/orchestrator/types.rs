use std::num::NonZeroUsize;
use std::sync::Arc;
use std::sync::atomic::AtomicBool;

use tokio::sync::Notify;
use vibevalley_kit::cache::LruCache;
use vibevalley_kit::sync::Mutex;
use vibevalley_kit::sync::Snapshot;

use super::words::Source;
use crate::agent::tool::Route;
use crate::channel::Picked;

const CANNOT_CACHE_CAPACITY: NonZeroUsize = NonZeroUsize::new(128).expect("non-zero capacity");

/// One input to an orchestrator (`Handed`).
#[derive(Debug, Clone, serde::Serialize, serde::Deserialize)]
pub struct Input {
    /// The orchestrator it is for; none is the place's.
    pub agent: Option<String>,
    /// The place it came from, where the answer goes.
    pub channel: String,
    pub source: Source,
    /// The input's words, after the source's head.
    pub line: String,
    pub user: bool,
    pub picked: Option<Picked>,
    /// The messages it carries.
    pub messages: Vec<String>,
    /// The live answer waiting for this turn's words (`Orchestrator::answer_async`, `brief`).
    pub port: Option<String>,
    /// Owning cron id when `source == Source::Cron`.
    #[serde(default)]
    pub cron_id: Option<String>,
}

pub(super) struct InstanceState {
    /// What it last said it cannot start for, per place.
    pub(super) cannot: LruCache<String, String>,
}

impl Default for InstanceState {
    fn default() -> Self {
        Self {
            cannot: LruCache::new(CANNOT_CACHE_CAPACITY),
        }
    }
}

pub(super) struct Instance {
    pub(super) id: String,
    pub(super) pending: AtomicBool,
    pub(super) more: Arc<Notify>,
    pub(super) route: Arc<Snapshot<Route>>,
    /// The situation it was last shown whole; "" shows it whole again.
    pub(super) shown: Snapshot<String>,
    pub(super) state: Mutex<InstanceState>,
}
