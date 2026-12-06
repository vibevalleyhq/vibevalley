//! VibeValley's in-process server: shallow composition root (`App`),
//! thin compile-time exhaustive [`Router`] implementing [`Server`], unified
//! `Context` (`Service`, `TaskGroup`, `LiveState`, `Outbox`, `StateFeed`),
//! and flat domain modules.

pub mod agent;
pub mod app;
mod boot;
pub mod channel;
pub mod config;
pub mod connector;
pub mod context;
pub mod cron;
pub mod debug;
mod debug_sources;
#[cfg(any(test, feature = "fake"))]
pub mod fake;
pub mod game;
pub mod gateway;
pub mod inbox;
pub mod issue;
pub mod log;
pub mod mcp;
pub mod note;
pub mod orchestration;
pub mod outbox;
mod projection;
pub mod provider;
pub(crate) mod reconcile;
pub mod repo;
pub mod router;
pub mod setting;
pub mod storage;
pub mod voice;

pub use vibevalley_env::home;
pub use vibevalley_store_sql::{db, service};

pub use crate::app::{App, Config, StartError, StartErrorKind, TestInternals, create_app};
pub use crate::context::{Sink, SliceFeed, SliceFrame, SliceSubscription, install_tls};
pub use crate::gateway::api::*;
pub use crate::log::spawn_blocking_traced;
pub use crate::router::{Router, SHUTDOWN_BUDGET};

#[cfg(test)]
pub(crate) static LOCALE_TEST_LOCK: tokio::sync::Mutex<()> = tokio::sync::Mutex::const_new(());
