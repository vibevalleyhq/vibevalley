//! Papertrails farm domain (`game/`): ledger folding, daily tasks, shop catalog,
//! plot state rules, and the [`Game`] service.

mod service;

use std::path::Path;
use std::sync::Arc;

pub use service::*;

use crate::context::Context;
use crate::repo::Repo;

pub async fn open_game(home: &Path, ctx: Arc<Context>, repo: Arc<Repo>) -> Arc<Game> {
    Game::open(home, ctx, Some(repo)).await
}
