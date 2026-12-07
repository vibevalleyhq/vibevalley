//! Pure 6-slice projections ([`project_slices_batch_typed`]) and feed boot helper
//! ([`finish_boot_and_start_feeds`]).

use std::sync::Arc;

use v_net::net::gateway::feed::FeedPublish;
use vibevalley_core::SliceMask;
use vibevalley_core::projection::{
    CollabInput, OpsInput, prepare_shared_context, project_board_shared, project_collab, project_farm_shared, project_inbox_shared, project_ops,
    project_sessions_shared,
};
use vibevalley_protocol::{ApiError, Chat as ProtocolChat, SliceKind};

use crate::channel::Chat;
use crate::context::feed::{ProjectedSlice, TypedBatchOutcome};
use crate::context::{Context, SliceFeed, encode_slice};
use crate::cron::Scheduler as CronScheduler;
use crate::game::Game;
use crate::issue::Board;
use crate::note::Manager as NoteManager;
use crate::repo::Repo;
use crate::service::DbError;

/// Narrow domain handles required to project the six server slices.
#[derive(Clone)]
pub(crate) struct SliceSources {
    pub ctx: Arc<Context>,
    pub board: Arc<Board>,
    pub channel: Arc<Chat>,
    pub cron: Arc<CronScheduler>,
    pub note: Arc<NoteManager>,
    pub game: Arc<Game>,
    pub repo: Arc<Repo>,
}

#[derive(Debug, Clone, thiserror::Error)]
#[error("{0}")]
pub(crate) struct ProjectionError(String);

fn encode_projected<T: serde::Serialize>(
    feed: &SliceFeed,
    slice: &T,
    wrap: impl FnOnce() -> ProjectedSlice,
) -> Result<(FeedPublish, Option<ProjectedSlice>), ProjectionError> {
    match encode_slice(slice) {
        Ok(json) => {
            let projected = wrap();
            feed.record_typed_value(json.clone(), projected.clone());
            Ok((FeedPublish::Payload(json), Some(projected)))
        }
        Err(e) => Err(ProjectionError(e.message)),
    }
}

/// Projects a batch of dirty slices sharing a single `(raw_issues, raw_sessions)` DB read,
/// a single `derive_issues` pass across `Board`, `Sessions`, `Inbox`, and `Farm`, and a
/// single batched `(channels, user_mentions)` lookup shared across `Board`, `Collab`, and `Inbox`.
pub(crate) async fn project_slices_batch_typed(sources: &SliceSources, batch: &[(SliceKind, i64)], can_defer: bool) -> Vec<TypedBatchOutcome<ProjectionError>> {
    if batch.is_empty() {
        return Vec::new();
    }
    let err = |e: ApiError| ProjectionError(e.message);
    let dberr = |e: DbError| ProjectionError(e.to_string());

    let needs_farm = batch.iter().any(|(k, _)| *k == SliceKind::Farm);
    let defer_farm = needs_farm && can_defer && sources.ctx.live.has_pending_farm_effects();

    let needs_core_snapshot = batch.iter().any(|(k, _)| match k {
        SliceKind::Board | SliceKind::Sessions | SliceKind::Inbox => true,
        SliceKind::Farm => !defer_farm,
        SliceKind::Collab | SliceKind::Ops => false,
    });
    let needs_channels = batch.iter().any(|(k, _)| matches!(k, SliceKind::Board | SliceKind::Collab));
    let needs_mentions = batch.iter().any(|(k, _)| matches!(k, SliceKind::Collab | SliceKind::Inbox));
    let needs_crons = batch.iter().any(|(k, _)| matches!(k, SliceKind::Inbox | SliceKind::Ops));
    let project_farm_now = needs_farm && !defer_farm;

    let core_fut = async {
        if !needs_core_snapshot {
            return Ok(None);
        }
        match sources.board.projection_snapshot().await {
            Ok((raw_sessions, mut raw_issues)) => {
                let issue_ids: Vec<String> = raw_issues.iter().map(|i| i.id.clone()).collect();
                let (crons_res, pulls_res) = tokio::join!(sources.ctx.service.cron.cron_by_issue_map(), sources.ctx.service.pull.by_issue_map(&issue_ids),);
                let crons_by_issue = crons_res.unwrap_or_default();
                let pulls_by_issue = pulls_res.unwrap_or_default();
                for issue in &mut raw_issues {
                    issue.cron = crons_by_issue.get(&issue.id).cloned();
                    issue.pull_request = pulls_by_issue.get(&issue.id).cloned();
                }
                let mut live = sources.ctx.live.to_core_snapshot(project_farm_now);
                if project_farm_now {
                    live.plays = sources.game.plays_snapshot();
                }
                let shared = prepare_shared_context(&raw_issues, &raw_sessions, &live);
                Ok(Some((raw_issues, live, shared)))
            }
            Err(e) => Err(ProjectionError(e.to_string())),
        }
    };

    let chat_fut = async {
        if !needs_channels && !needs_mentions {
            return Ok(Default::default());
        }
        match sources.channel.projection_chat_bundle(needs_channels, needs_mentions).await {
            Ok(bundle) => Ok(bundle),
            Err(e) => Err(ProjectionError(e.message)),
        }
    };

    let crons_fut = async {
        if !needs_crons {
            return Vec::new();
        }
        sources.cron.list().await.unwrap_or_default()
    };

    let (shared_bundle, chat_bundle, shared_crons) = tokio::join!(core_fut, chat_fut, crons_fut);

    let mut out = Vec::with_capacity(batch.len());
    for &(kind, seq) in batch {
        let result = match kind {
            SliceKind::Board => match (&shared_bundle, &chat_bundle) {
                (Ok(Some((_, _, shared))), Ok(chat)) => {
                    let slice = Arc::new(project_board_shared(
                        shared,
                        chat.channels.as_deref().unwrap_or(&[]),
                        sources.ctx.live.commits_snapshot(),
                        &sources.repo.cached_health_inputs(),
                        Some(sources.ctx.clock.now_ms()),
                        seq,
                    ));
                    encode_projected(sources.ctx.feed.feed(SliceKind::Board), slice.as_ref(), || {
                        ProjectedSlice::Board(Arc::clone(&slice))
                    })
                }
                (Err(e), _) | (_, Err(e)) => Err(e.clone()),
                (Ok(None), Ok(_)) => unreachable!("core snapshot always loaded for Board"),
            },
            SliceKind::Sessions => match &shared_bundle {
                Ok(Some((raw_issues, live, shared))) => {
                    let resting_ids: Vec<String> = shared
                        .overlaid_sessions
                        .iter()
                        .filter(|s| !live.sessions.get(&s.id).is_some_and(|o| o.telemetry.is_some()))
                        .map(|s| s.id.clone())
                        .collect();
                    match sources.ctx.service.session.telemetry_by_session_for(&resting_ids).await {
                        Ok(mut telemetry_map) => {
                            let slice = Arc::new(project_sessions_shared(
                                shared,
                                raw_issues,
                                live,
                                &mut telemetry_map,
                                sources.ctx.live.machines_snapshot(),
                                seq,
                            ));
                            encode_projected(sources.ctx.feed.feed(SliceKind::Sessions), slice.as_ref(), || {
                                ProjectedSlice::Sessions(Arc::clone(&slice))
                            })
                        }
                        Err(e) => Err(dberr(e)),
                    }
                }
                Ok(None) => unreachable!("core snapshot always loaded for Sessions"),
                Err(e) => Err(e.clone()),
            },
            SliceKind::Collab => match &chat_bundle {
                Ok(chat) => {
                    let input = CollabInput {
                        chat: Some(ProtocolChat {
                            channels: chat.channels.clone().unwrap_or_default(),
                            user_mentions: chat.user_mentions.clone().unwrap_or_default(),
                        }),
                        connectors: sources.ctx.live.connectors_snapshot(),
                    };
                    let slice = Arc::new(project_collab(&input, seq));
                    encode_projected(sources.ctx.feed.feed(SliceKind::Collab), slice.as_ref(), || {
                        ProjectedSlice::Collab(Arc::clone(&slice))
                    })
                }
                Err(e) => Err(e.clone()),
            },
            SliceKind::Inbox => match (&shared_bundle, &chat_bundle) {
                (Ok(Some((_, _, shared))), Ok(chat)) => {
                    let (call, call_reason) = sources.ctx.live.call_snapshot();
                    let slice = Arc::new(project_inbox_shared(
                        shared,
                        &shared_crons,
                        chat.user_mentions.as_deref().unwrap_or(&[]),
                        &sources.ctx.live.runtime_inbox_snapshot(),
                        call,
                        call_reason,
                        seq,
                    ));
                    encode_projected(sources.ctx.feed.feed(SliceKind::Inbox), slice.as_ref(), || {
                        ProjectedSlice::Inbox(Arc::clone(&slice))
                    })
                }
                (Err(e), _) | (_, Err(e)) => Err(e.clone()),
                (Ok(None), Ok(_)) => unreachable!("core snapshot always loaded for Inbox"),
            },
            SliceKind::Ops => match sources.note.media.list().await {
                Ok(media) => {
                    let input = OpsInput {
                        crons: shared_crons.clone(),
                        media: Some(media),
                    };
                    let slice = Arc::new(project_ops(&input, seq));
                    encode_projected(sources.ctx.feed.feed(SliceKind::Ops), slice.as_ref(), || {
                        ProjectedSlice::Ops(Arc::clone(&slice))
                    })
                }
                Err(e) => Err(err(e)),
            },
            SliceKind::Farm => {
                if defer_farm {
                    Ok((FeedPublish::Defer, None))
                } else {
                    match &shared_bundle {
                        Ok(Some((_, live, shared))) => {
                            let frame = project_farm_shared(shared, live, sources.ctx.live.progress_snapshot(), sources.ctx.live.commits_snapshot(), seq);
                            let has_effects = !frame.effects.is_empty();
                            let arc_frame = Arc::new(frame);
                            match encode_slice(arc_frame.as_ref()) {
                                Ok(burst_json) => {
                                    let farm_feed = sources.ctx.feed.feed(SliceKind::Farm);
                                    farm_feed.record_typed_value(burst_json.clone(), ProjectedSlice::Farm(Arc::clone(&arc_frame)));
                                    if !has_effects {
                                        farm_feed.record_clean_farm(burst_json.clone(), burst_json.clone());
                                        Ok((FeedPublish::Payload(burst_json), Some(ProjectedSlice::Farm(arc_frame))))
                                    } else {
                                        farm_feed.record_clean_farm_lazy(burst_json.clone(), Arc::clone(&arc_frame));
                                        Ok((FeedPublish::Force(burst_json), Some(ProjectedSlice::Farm(arc_frame))))
                                    }
                                }
                                Err(e) => Err(ProjectionError(e.message)),
                            }
                        }
                        Ok(None) => unreachable!("core snapshot always loaded for Farm"),
                        Err(e) => Err(e.clone()),
                    }
                }
            }
        };
        out.push((kind, seq, result));
    }
    out
}

#[allow(clippy::too_many_arguments)]
pub(crate) fn finish_boot_and_start_feeds(
    ctx: &Arc<Context>,
    board: &Arc<Board>,
    channel: &Arc<Chat>,
    cron: &Arc<CronScheduler>,
    note: &Arc<NoteManager>,
    game: &Arc<Game>,
    repo: &Arc<Repo>,
) {
    let sources = SliceSources {
        ctx: ctx.clone(),
        board: board.clone(),
        channel: channel.clone(),
        cron: cron.clone(),
        note: note.clone(),
        game: game.clone(),
        repo: repo.clone(),
    };
    sources.ctx.outbox.start(&sources.ctx.task);
    sources.ctx.feed.start_batch_typed(&sources.ctx.task, {
        let sources = sources.clone();
        move |batch, can_defer| {
            let sources = sources.clone();
            async move { project_slices_batch_typed(&sources, &batch, can_defer).await }
        }
    });
    sources.ctx.mark_dirty(SliceMask::ALL);
    let warmup_ctx = ctx.clone();
    let warmup_repo = repo.clone();
    let warmup_cancel = ctx.task.child_token();
    ctx.task.spawn_named("repo.health.warmup", async move {
        if warmup_cancel.is_cancelled() {
            return;
        }
        let summaries = warmup_repo.list_summaries().await;
        if !summaries.is_empty() && !warmup_cancel.is_cancelled() {
            warmup_ctx.mark_dirty(SliceMask::BOARD);
        }
    });
}
