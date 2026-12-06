//! Runtime and channel event bridge feeding the Papertrails farm skin.

use std::collections::{HashMap, HashSet};
use std::sync::Arc;

use v_core::broadcast::{Broadcaster, RecvOutcome};
use vibevalley_protocol::Phase;

use crate::agent::runtime::{Runtime, SessionLifecycleEvent};
use crate::channel::{ChannelMessageEvent, Chat};
use crate::context::Context;
use crate::game::Game;

fn index_sessions(sessions: Vec<vibevalley_protocol::Session>, known: &mut HashMap<String, vibevalley_protocol::Session>, working: &mut HashSet<String>) {
    known.clear();
    working.clear();
    for s in sessions {
        if s.phase.is_working() {
            working.insert(s.id.clone());
        }
        known.insert(s.id.clone(), s);
    }
}

pub(crate) async fn spawn_skin_event_bridge(ctx: &Context, game: &Arc<Game>, runtime: &Arc<Runtime>, channel: &Arc<Chat>) {
    let (mut session_rx, mut doing_rx, mut message_rx) = (runtime.subscribe_events(), runtime.subscribe_doing(), channel.subscribe_message_events());
    let initial_sessions = runtime.list().await;
    game.seed_sessions(&initial_sessions);
    let (game, runtime_ref, service, cancel) = (Arc::downgrade(game), Arc::downgrade(runtime), ctx.service.clone(), ctx.task.child_token());

    ctx.spawn("game.event_bridge", async move {
        let (mut known_sessions, mut was_working) = (HashMap::new(), HashSet::new());
        index_sessions(initial_sessions, &mut known_sessions, &mut was_working);
        loop {
            tokio::select! {
                biased;
                _ = cancel.cancelled() => return,
                ev = Broadcaster::recv_logged(&mut session_rx, "game.event_bridge.session") => match ev {
                    RecvOutcome::Item(SessionLifecycleEvent::Changed(session)) => {
                        let Some(g) = game.upgrade() else { return };
                        let others: Vec<&vibevalley_protocol::Session> = known_sessions.values().filter(|s| s.id != session.id).collect();
                        if known_sessions.contains_key(&session.id) { g.on_session_changed(&session, &others); } else { g.on_session_hired(&session, &others); }
                        match &session.phase {
                            Phase::Working(w) => {
                                g.on_session_working(&session, was_working.contains(&session.id), &w.doing);
                                was_working.insert(session.id.clone());
                            }
                            Phase::Done(_) | Phase::Failed(_) | Phase::Resting(_) | Phase::Closed(_) => { was_working.remove(&session.id); }
                        }
                        known_sessions.insert(session.id.clone(), *session);
                    }
                    RecvOutcome::Item(SessionLifecycleEvent::Left { id, closed, merged_commits, .. }) => {
                        was_working.remove(&id);
                        if let Some(g) = game.upgrade() {
                            if let Some(removed) = known_sessions.remove(&id) { g.on_session_left(&removed, closed, merged_commits); } else { g.remove_play(&id); }
                        }
                    }
                    RecvOutcome::Lagged(_) => {
                        if let Some(rt) = runtime_ref.upgrade() {
                            let current = rt.list().await;
                            if let Some(g) = game.upgrade() { g.seed_sessions(&current); }
                            index_sessions(current, &mut known_sessions, &mut was_working);
                        }
                    },
                    RecvOutcome::Closed => return,
                },
                ev = Broadcaster::recv_logged(&mut doing_rx, "game.event_bridge.doing") => match ev {
                    RecvOutcome::Item((id, at, doing)) => if let (Some(g), Some(s)) = (game.upgrade(), known_sessions.get(&id)) { g.on_session_doing(s, at, &doing); },
                    RecvOutcome::Lagged(_) => {}
                    RecvOutcome::Closed => return,
                },
                ev = Broadcaster::recv_logged(&mut message_rx, "game.event_bridge.message") => match ev {
                    RecvOutcome::Item(ChannelMessageEvent::Posted { message, thread_issue_id, answers }) => {
                        let Some(g) = game.upgrade() else { return };
                        let thread_worker = if let Some(iid) = thread_issue_id.as_deref() {
                            service
                                .issue
                                .get(iid)
                                .await
                                .ok()
                                .flatten()
                                .and_then(|issue| issue.latest_session_id().cloned())
                                .filter(|sid| known_sessions.get(sid).is_some_and(|s| s.is_board_worker()))
                        } else {
                            None
                        };
                        let mentioned: Vec<String> = message.mentions.iter().filter(|m| known_sessions.contains_key(m.as_str())).cloned().collect();
                        g.on_message_posted(&message.actor, thread_worker.as_deref(), &mentioned, answers.is_some());
                    }
                    RecvOutcome::Item(ChannelMessageEvent::Edited(_)) | RecvOutcome::Lagged(_) => {}
                    RecvOutcome::Closed => return,
                }
            }
        }
    });
}

#[cfg(test)]
mod tests {
    use std::time::Duration;

    use v_oar::Registry;
    use vibevalley_protocol::{Assignment, Execution, ExecutionPolicy, Issue, Session, SessionClose, SessionController, SessionPermissionMode};

    use super::*;
    use crate::agent::runtime::RuntimeConfig;
    use crate::context::{Http, LiveState, Outbox, PublicDownload, StateFeed, TaskGroup};
    use crate::repo::Repo;
    use crate::service::Service;
    use crate::storage::Storage;

    #[tokio::test]
    async fn skin_event_bridge_clears_play_when_completed_session_leaves_game() {
        let dir = tempfile::tempdir().unwrap();
        let home = dir.path().join("home");
        let work_root = dir.path().join("work");
        let repos_dir = work_root.join("repos");
        tokio::fs::create_dir_all(&home).await.unwrap();
        tokio::fs::create_dir_all(&repos_dir).await.unwrap();

        let service = Service::open(&home).await.unwrap();
        let outbox = Arc::new(Outbox::new(service.clone()));
        let ctx = Arc::new(Context::new(
            service.clone(),
            TaskGroup::new(),
            Arc::new(LiveState::new()),
            outbox,
            Arc::new(StateFeed::new()),
            v_core::core::time::system_clock(),
            Arc::new(Http),
            Arc::new(PublicDownload),
        ));
        let storage = Storage::open(
            &home,
            crate::storage::StorageEnv::new(ctx.service.clone(), ctx.clock.clone(), ctx.task.clone(), ctx.supervisor.clone()),
        )
        .await
        .unwrap();
        let channel = crate::channel::open_chat(ctx.clone(), storage, false).await.unwrap();
        let repo = Repo::open(&work_root, 2).await.unwrap();
        let cfg = RuntimeConfig {
            data_dir: home.join("issues"),
            repos_dir: Some(repos_dir.clone()),
            ..RuntimeConfig::under(&home)
        };
        let drivers = Arc::new(crate::agent::runtime::RuntimeDriver {
            registry: Arc::new(Registry::new()),
            model: cfg.model.clone(),
        });
        let (runtime, _) = crate::agent::runtime::open_runtime(ctx.clone(), None, drivers, cfg).await.unwrap();
        let game = crate::game::open_game(&home, ctx.clone(), repo).await;

        let mut issue = Issue::new("i1", 1, "Ship harvest", 10);
        issue.repo = Some("demo".into());
        issue.assignments.push(Assignment {
            id: "a1".into(),
            issue: "i1".into(),
            agent: "backend".into(),
            assigned_at: 10,
            ended_at: None,
            executions: vec![Execution::Worker {
                session: "w1".into(),
                started_at: 10,
            }],
        });
        ctx.service.issue.put(&issue).await.unwrap();

        let mut worker = Session::new(
            "w1",
            SessionController::IssueBoard,
            "worker-w1",
            "scripted",
            ExecutionPolicy::DirectCwd {
                repo: Some("demo".into()),
                permission_mode: SessionPermissionMode::Bypass,
            },
            10,
        );
        worker.profile = Some("backend".into());
        ctx.service.session.put(&worker, false).await.unwrap();

        spawn_skin_event_bridge(&ctx, &game, &runtime, &channel).await;
        let mut events = runtime.subscribe_events();
        assert!(game.plays_snapshot().contains_key("w1"));

        runtime.session_engine().dismiss_with_close("w1", Some(SessionClose::Completed)).await.unwrap();

        let left = v_core::task::timeout(Duration::from_secs(2), events.recv())
            .await
            .expect("timed out waiting for SessionLifecycleEvent::Left")
            .unwrap();
        assert!(
            matches!(
                left,
                SessionLifecycleEvent::Left {
                    ref id,
                    closed: Some(SessionClose::Completed),
                    ..
                } if id == "w1"
            ),
            "expected Completed, got {left:?}"
        );

        let deadline = tokio::time::Instant::now() + Duration::from_secs(2);
        while game.plays_snapshot().contains_key("w1") && tokio::time::Instant::now() < deadline {
            v_core::task::sleep(Duration::from_millis(10)).await;
        }
        assert!(!game.plays_snapshot().contains_key("w1"));

        game.close().await;
        runtime.close().await;
        let _ = ctx.shutdown(Duration::from_secs(2)).await;
        ctx.service.close().await;
    }
}
