//! Unified ordered inbox delivery router (`crate::inbox`):
//!
//! Consumes committed [`ChannelDispatched`] batches (plus boot/lag replay of
//! pending `channel_delivery` rows) and dispatches every [`QueuedDelivery`]
//! through a single bounded per-[`ParticipantId`] FIFO [`KeyedLane`],
//! cleanly splitting [`HumanAdapter`] (UI Inbox + external IM Outbox) and
//! [`AgentAdapter`] (daemon built-in sessions, direct-talk helper profiles,
//! and issue/worker sessions via [`InboxTargets`]).

use std::num::NonZeroUsize;
use std::sync::Arc;

use tokio::sync::Notify;
use v_core::app::service;
use v_core::broadcast::subscribe;
use v_core::queue::{KeyedLane, LaneConfig};
use v_core::sync::CancellationToken;
use vibevalley_protocol::ParticipantId;

use crate::BoxFuture;
use crate::agent::Orchestrator;
use crate::channel::{ChannelDispatched, Chat, Committed, QueuedDelivery};
use crate::context::{Context, DomainEvent};

/// L4 workflow callbacks injected into [`DeliveryRouter`] so `crate::inbox` stays
/// strictly below `crate::orchestration` in the server module DAG.
pub trait InboxTargets: Send + Sync + 'static {
    fn pre_enqueue_direct_mailbox<'a>(&'a self, profile: &'a str, delivery: &'a QueuedDelivery, committed: Option<&'a Committed>) -> BoxFuture<'a, ()>;
    fn deliver_direct(&self, profile: String, delivery: QueuedDelivery, committed: Arc<Committed>) -> BoxFuture<'_, ()>;
    fn session_issue(&self, session_id: String) -> BoxFuture<'_, Option<String>>;
    fn deliver_session(&self, session_id: String, issue_id: String, delivery: QueuedDelivery, committed: Arc<Committed>) -> BoxFuture<'_, ()>;
}

const DELIVERY_LANE_CAPACITY: NonZeroUsize = NonZeroUsize::new(256).expect("non-zero capacity");

#[derive(Clone)]
struct DeliveryWork {
    delivery: QueuedDelivery,
    committed: Option<Arc<Committed>>,
}

/// Delivers channel notifications addressed to human participants (`user:<id>`):
/// dirties Inbox/Collab slices for immediate UI projection and settles durable rows.
struct HumanAdapter {
    ctx: Arc<Context>,
    channel: Arc<Chat>,
}

impl HumanAdapter {
    async fn deliver(&self, _user_id: &str, delivery: QueuedDelivery, _committed: Arc<Committed>) {
        self.ctx
            .dispatch_domain_events(vec![DomainEvent::HumanDeliverySettled { delivery_id: delivery.id }]);
        if let Err(err) = self.channel.settle_delivery(delivery.id, true).await {
            tracing::warn!(delivery_id = delivery.id, message_id = %delivery.message_id, error = %err.message, "human adapter failed to settle delivery");
        }
    }
}

/// Delivers channel messages addressed to agent profiles (`agent:<profile>`)
/// and live sessions (`session:<id>`):
/// - Daemon built-in orchestrator profiles -> `Orchestrator::deliver_channel`
///   (`wakes: true` triggers turn; `wakes: false` appends durable `PassiveContext` mailbox).
/// - Helper profile DMs -> `SessionChat::deliver_direct`.
/// - Worker sessions mentioned in public channels -> `IssueChat::deliver_session`.
struct AgentAdapter {
    channel: Arc<Chat>,
    targets: Arc<dyn InboxTargets>,
    orchestrator: Arc<Orchestrator>,
    orchestrator_listens: bool,
}

impl AgentAdapter {
    async fn deliver(&self, delivery: QueuedDelivery, committed: Arc<Committed>) {
        match delivery.recipient.clone() {
            ParticipantId::Agent(profile) => {
                if self.orchestrator.is_daemon_profile(&profile) {
                    if !self.orchestrator_listens {
                        return;
                    }
                    match self.orchestrator.deliver_channel(&profile, &delivery, &committed).await {
                        Ok(delivered) => {
                            if let Err(err) = self.channel.settle_delivery(delivery.id, delivered).await {
                                tracing::warn!(delivery_id = delivery.id, profile = %profile, error = %err.message, "agent adapter failed to settle daemon delivery");
                            }
                        }
                        Err(err) => {
                            tracing::warn!(delivery_id = delivery.id, profile = %profile, error = %err.message, "agent adapter daemon delivery error");
                            if let Err(settle_err) = self.channel.settle_delivery(delivery.id, false).await {
                                tracing::warn!(delivery_id = delivery.id, profile = %profile, error = %settle_err.message, "agent adapter failed to settle failed daemon delivery");
                            }
                        }
                    }
                } else {
                    self.targets.deliver_direct(profile, delivery, committed).await;
                }
            }
            ParticipantId::Session(sid) => {
                if !delivery.wakes {
                    // Passive ambient deliveries for worker sessions remain pending in `channel_delivery`
                    // so `IssueChat::deliver_session` drains them together on the session's next wake.
                    return;
                }
                if let Some(issue_id) = self.targets.session_issue(sid.clone()).await {
                    self.targets.deliver_session(sid, issue_id, delivery, committed).await;
                    return;
                }
                if let Err(err) = self.channel.settle_delivery(delivery.id, true).await {
                    tracing::warn!(delivery_id = delivery.id, session_id = %sid, error = %err.message, "agent adapter failed to settle orphaned session delivery");
                }
            }
            ParticipantId::User(_) => {}
        }
    }
}

struct RouterCore {
    ctx: Arc<Context>,
    channel: Arc<Chat>,
    human: HumanAdapter,
    agent: AgentAdapter,
}

impl RouterCore {
    async fn withdraw_mailbox_and_delivery(&self, delivery_id: i64, message_id: &str, also_delivery: bool) {
        if let Err(err) = self.ctx.service.session.withdraw_mailbox_by_message(message_id, self.ctx.now()).await {
            tracing::warn!(delivery_id, message_id, error = %err, "delivery router failed to withdraw mailbox");
        }
        if also_delivery && let Err(err) = self.channel.withdraw_delivery(delivery_id).await {
            tracing::warn!(delivery_id, message_id, error = %err.message, "delivery router failed to withdraw delivery");
        }
    }

    async fn handle_work(&self, _key: ParticipantId, work: DeliveryWork) {
        let delivery = work.delivery;
        if !self.channel.delivery_is_pending(delivery.id).await.unwrap_or(false) {
            self.withdraw_mailbox_and_delivery(delivery.id, &delivery.message_id, false).await;
            return;
        }
        let committed = match work.committed {
            Some(c) => Some(c),
            None => match self.channel.committed_of(&delivery.message_id).await {
                Ok(found) => found.map(Arc::new),
                Err(err) => {
                    tracing::warn!(delivery_id = delivery.id, message_id = %delivery.message_id, error = %err.message, "delivery router failed to load committed message");
                    None
                }
            },
        };
        let Some(committed) = committed else {
            self.withdraw_mailbox_and_delivery(delivery.id, &delivery.message_id, true).await;
            return;
        };
        if committed.row.deleted_at.is_some() {
            self.withdraw_mailbox_and_delivery(delivery.id, &delivery.message_id, true).await;
            return;
        }
        match &delivery.recipient {
            ParticipantId::User(uid) => {
                let uid = uid.clone();
                self.human.deliver(&uid, delivery, committed).await;
            }
            ParticipantId::Agent(_) | ParticipantId::Session(_) => {
                self.agent.deliver(delivery, committed).await;
            }
        }
    }
}

type DeliveryHandler = Box<dyn Fn(ParticipantId, DeliveryWork) -> crate::BoxFuture<'static, ()> + Send + Sync>;

/// Unified channel delivery router backed by [`v_core::queue::KeyedLane`].
pub struct DeliveryRouter {
    channel: Arc<Chat>,
    core: Arc<RouterCore>,
    cancel: CancellationToken,
    wake: Arc<Notify>,
    lane: KeyedLane<ParticipantId, DeliveryWork, DeliveryHandler>,
}

impl DeliveryRouter {
    pub fn start(
        ctx: Arc<Context>,
        channel: Arc<Chat>,
        targets: Arc<dyn InboxTargets>,
        orchestrator: Arc<Orchestrator>,
        orchestrator_listens: bool,
    ) -> Arc<Self> {
        let dispatches = channel.subscribe_dispatches();
        let cancel = ctx.task.child_token();
        let wake = Arc::new(Notify::new());
        let core = Arc::new(RouterCore {
            ctx: ctx.clone(),
            channel: channel.clone(),
            human: HumanAdapter {
                ctx: ctx.clone(),
                channel: channel.clone(),
            },
            agent: AgentAdapter {
                channel: channel.clone(),
                targets,
                orchestrator,
                orchestrator_listens,
            },
        });
        let core_handler = core.clone();
        let handler: DeliveryHandler = Box::new(move |key, work| {
            let core = core_handler.clone();
            Box::pin(async move {
                core.handle_work(key, work).await;
            })
        });
        let lane = KeyedLane::new(
            ctx.task.clone(),
            LaneConfig {
                capacity: DELIVERY_LANE_CAPACITY,
            },
            handler,
        );
        let router = Arc::new(Self {
            channel,
            core,
            cancel,
            wake: wake.clone(),
            lane,
        });
        let weak_router = Arc::downgrade(&router);
        let stop = router.cancel.clone();
        ctx.supervisor.register(service("orchestration.delivery", move |cancel| async move {
            let on_start_router = weak_router.clone();
            let on_lag_router = weak_router.clone();
            let item_router = weak_router.clone();
            let door_router = weak_router.clone();
            let door_cancel = cancel.clone();
            let door_stop = stop.clone();
            let doorbell = async move {
                loop {
                    tokio::select! {
                        biased;
                        () = door_cancel.cancelled() => break,
                        () = door_stop.cancelled() => break,
                        () = wake.notified() => {
                            let Some(router) = door_router.upgrade() else { break };
                            router.replay_pending().await;
                        }
                    }
                }
            };
            let stream = subscribe("orchestration.delivery", dispatches)
                .cancel(cancel)
                .cancel(stop)
                .on_start(move || async move {
                    let Some(router) = on_start_router.upgrade() else { return false };
                    router.replay_pending().await;
                    true
                })
                .on_lag(move |_| {
                    let on_lag_router = on_lag_router.clone();
                    async move {
                        let Some(router) = on_lag_router.upgrade() else { return false };
                        router.replay_pending().await;
                        true
                    }
                })
                .run(move |batch| {
                    let item_router = item_router.clone();
                    async move {
                        let Some(router) = item_router.upgrade() else { return false };
                        router.enqueue_batch(batch).await;
                        true
                    }
                });
            tokio::join!(stream, doorbell);
            if let Some(router) = weak_router.upgrade() {
                router.lane.close();
            }
        }));
        router
    }

    /// Rings the in-process doorbell so pending deliveries are replayed immediately.
    pub fn wake(&self) {
        self.wake.notify_one();
    }

    async fn should_enqueue_and_prepare(&self, delivery: &QueuedDelivery, committed: Option<&Committed>) -> bool {
        match &delivery.recipient {
            ParticipantId::Agent(profile) if self.core.agent.orchestrator.is_daemon_profile(profile) => self.core.agent.orchestrator_listens,
            ParticipantId::Agent(profile) => {
                self.core.agent.targets.pre_enqueue_direct_mailbox(profile, delivery, committed).await;
                true
            }
            ParticipantId::Session(_) if !delivery.wakes => false,
            _ => true,
        }
    }

    async fn replay_pending(&self) {
        match self.channel.pending_deliveries_all().await {
            Ok(pending) => {
                for delivery in pending {
                    if self.cancel.is_cancelled() {
                        return;
                    }
                    if !self.should_enqueue_and_prepare(&delivery, None).await {
                        continue;
                    }
                    let key = delivery.recipient.clone();
                    let delivery_id = delivery.id;
                    if let Err(err) = self.lane.send(key, DeliveryWork { delivery, committed: None }).await {
                        tracing::warn!(delivery_id, error = %err, "delivery router lane dropped replay work");
                    }
                }
            }
            Err(err) => {
                tracing::warn!(error = %err.message, "delivery router failed to load pending deliveries on replay");
            }
        }
    }

    async fn enqueue_batch(&self, dispatched: ChannelDispatched) {
        for delivery in dispatched.deliveries {
            if self.cancel.is_cancelled() {
                return;
            }
            if !self.should_enqueue_and_prepare(&delivery, Some(&dispatched.committed)).await {
                continue;
            }
            let key = delivery.recipient.clone();
            let delivery_id = delivery.id;
            if let Err(err) = self
                .lane
                .send(
                    key,
                    DeliveryWork {
                        delivery,
                        committed: Some(dispatched.committed.clone()),
                    },
                )
                .await
            {
                tracing::warn!(delivery_id, error = %err, "delivery router lane dropped live batch work");
            }
        }
    }

    pub async fn close(&self) {
        self.cancel.cancel();
        self.lane.close();
    }
}
