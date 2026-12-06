//! Dual-backend persistence for agent sessions (`session`), runs (`session_run`),
//! cursor-paged event trajectories (`session_event`), and durable delivery mailboxes (`session_mailbox`).

use std::sync::Arc;

use v_core::sync::Mutex;

use crate::db::Database;

mod mailbox;
mod query;
mod trajectory;

pub use mailbox::DEFAULT_MAILBOX_LEASE_MS;
pub(in crate::service) use query::set_owner_impl as set_owner_raw;
use trajectory::TelemetryCache;
pub use vibevalley_core::store_types::{MailboxEntry, MailboxSource, MailboxStatus, SessionConfig, SessionExtra};

#[derive(Clone)]
pub struct SessionService {
    db: Arc<Database>,
    telemetry_cache: Arc<Mutex<TelemetryCache>>,
}

impl SessionService {
    pub(super) fn new(db: Arc<Database>) -> Self {
        Self {
            db,
            telemetry_cache: Arc::new(Mutex::new(TelemetryCache::new())),
        }
    }
}
