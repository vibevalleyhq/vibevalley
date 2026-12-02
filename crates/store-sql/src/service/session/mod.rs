//! Dual-backend persistence for agent sessions (`session`), runs (`session_run`),
//! cursor-paged event trajectories (`session_event`), and durable delivery mailboxes (`session_mailbox`).

use std::sync::Arc;

use vibevalley_kit::sync::Mutex;

use crate::db::Database;

mod host;
mod mailbox;
mod query;
mod trajectory;

pub use host::{RuntimeEnv, SqlRuntimeHost};
pub use mailbox::DEFAULT_MAILBOX_LEASE_MS;
use trajectory::TelemetryCache;
pub use vibevalley_execution::store_types::{MailboxEntry, MailboxSource, MailboxStatus, SessionConfig, SessionExtra};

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
