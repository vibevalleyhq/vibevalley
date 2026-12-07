//! Shared runtime context (`Context`) and L0 infrastructure primitives passed
//! into every flat server domain module.

pub mod api;
pub mod error;
pub mod events;
pub mod feed;
pub mod http;
pub mod live;
pub mod task;
pub mod text;

use std::future::Future;
use std::sync::Arc;
use std::time::Duration;

use tokio::task::JoinHandle;
use v_core::Kit;
use v_core::app::{ManagedService, ServiceStatus, ServiceSupervisor};
use v_core::core::time::SharedClock;
use v_core::sync::CancellationToken;
use vibevalley_core::SliceMask;
use vibevalley_protocol::Millis;

pub use crate::outbox::{
    OUTBOX_CRON_DUE, OUTBOX_ISSUE_ASSIGNED, OUTBOX_ISSUE_COMMENTED, OUTBOX_ISSUE_SETTLED, OUTBOX_SESSION_REPORTED, Outbox, OutboxCronDue, OutboxDeadLetter,
    OutboxDelivery, OutboxEvent, OutboxIssueAssigned, OutboxIssueCommented, OutboxIssueSettled, OutboxSessionReported,
};
pub use api::{
    BoxFuture, CallerContext, CallerPrincipal, ClientIdentity, ClientKind, FaultGate, GatewayPorts, HostDebugBridge, LiveVoiceLine, LiveVoiceOutbound,
    LiveVoicePort, MachineBus, MachineConnection, Mcp, RemoteAuth, RemoteDeviceIdentity, SharedFaultGate, SharedHostDebug, SharedLiveVoice, SharedMachineBus,
    SharedMcp, SharedRemoteAuth, dispatch_mcp_tunnel, refusal,
};
pub use error::{ApiResultExt, AsyncRequestKeys, LookIn, internal, internal_ctx, missing, refused, refused_t};
pub use events::{DomainEvent, slice_mask_from_dirty, stage_domain_event, stage_domain_events};
pub use feed::{SliceFeed, SliceFrame, SliceSubscription, StateFeed, TypedSlice, encode_slice};
pub use http::{
    Fetch, FetchError, Http, PublicBytes, PublicDownload, PublicDownloadError, ReadError, Request, Response, install_tls, read_max, read_max_until,
};
pub use live::{FarmEffect, LiveSessionSnapshot, LiveState, Sink, bridge_live_receiver};
pub use task::{TaskGroup, Ticker};

use crate::service::Service;

/// Shared L0 execution context passed to server domain services, replacing
/// multi-argument infrastructure plumbing.
#[derive(Clone)]
pub struct Context {
    pub kit: Arc<Kit>,
    pub supervisor: ServiceSupervisor,
    pub service: Arc<Service>,
    pub task: TaskGroup,
    pub live: Arc<LiveState>,
    pub outbox: Arc<Outbox>,
    pub feed: Arc<StateFeed>,
    pub clock: SharedClock,
    pub http: Arc<dyn Fetch>,
    pub download: Arc<dyn Fetch>,
}

impl Context {
    #[allow(clippy::too_many_arguments)]
    pub fn new(
        service: Arc<Service>,
        task: TaskGroup,
        live: Arc<LiveState>,
        outbox: Arc<Outbox>,
        feed: Arc<StateFeed>,
        clock: SharedClock,
        http: Arc<dyn Fetch>,
        download: Arc<dyn Fetch>,
    ) -> Self {
        let kit = Arc::new(Kit::from_parts(clock.clone(), task.clone()));
        let supervisor = ServiceSupervisor::new(clock.clone());
        Self {
            kit,
            supervisor,
            service,
            task,
            live,
            outbox,
            feed,
            clock,
            http,
            download,
        }
    }

    /// Constructs a [`Context`] backed by an explicit Ring-0 [`Kit`] handle.
    #[allow(clippy::too_many_arguments)]
    pub fn from_kit(
        kit: Arc<Kit>,
        service: Arc<Service>,
        live: Arc<LiveState>,
        outbox: Arc<Outbox>,
        feed: Arc<StateFeed>,
        http: Arc<dyn Fetch>,
        download: Arc<dyn Fetch>,
    ) -> Self {
        let task = kit.task.clone();
        let clock = kit.clock.clone();
        let supervisor = ServiceSupervisor::new(clock.clone());
        Self {
            kit,
            supervisor,
            service,
            task,
            live,
            outbox,
            feed,
            clock,
            http,
            download,
        }
    }

    /// Current timestamp in Unix milliseconds from the configured [`SharedClock`].
    pub fn now(&self) -> Millis {
        self.clock.now_ms()
    }

    /// Spawns a named, tracked async task on [`Self::task`].
    pub fn spawn<F>(&self, name: &'static str, fut: F) -> JoinHandle<F::Output>
    where
        F: Future + Send + 'static,
        F::Output: Send + 'static,
    {
        self.task.spawn_named(name, fut)
    }

    /// Spawns a named, tracked periodic ticker on [`Self::task`].
    pub fn every<F, Fut>(&self, name: &'static str, interval: Duration, f: F) -> Ticker
    where
        F: FnMut() -> Fut + Send + 'static,
        Fut: Future<Output = bool> + Send + 'static,
    {
        self.task.every(name, interval, f)
    }

    /// Returns a fluent [`v_core::schedule::Schedule`] builder bound to [`Self::kit`].
    pub fn schedule(&self) -> v_core::schedule::Schedule {
        self.kit.schedule()
    }

    /// Registers and immediately starts a [`ManagedService`] on [`Self::supervisor`].
    pub async fn start_service<S: ManagedService>(&self, service: S) -> Result<(), v_core::app::AppBootError> {
        self.supervisor.start_service(service).await
    }

    /// Names of all currently running supervised services in registration order.
    pub fn running_services(&self) -> Vec<&'static str> {
        self.supervisor.running_services()
    }

    /// Point-in-time lifecycle status snapshots for all registered supervised services.
    pub fn service_statuses(&self) -> Vec<ServiceStatus> {
        self.supervisor.statuses()
    }

    /// Marks the slices in `mask` dirty on [`Self::feed`] and returns the new sequence.
    pub fn mark_dirty(&self, mask: SliceMask) -> i64 {
        self.feed.mark_dirty(mask)
    }

    /// Root cancellation token for this server context.
    pub fn token(&self) -> CancellationToken {
        self.task.token()
    }

    /// Cancels supervised services and tracked tasks, awaiting graceful drain up to `grace`.
    pub async fn shutdown(&self, grace: Duration) -> bool {
        let report = self.supervisor.shutdown(grace).await;
        let tasks_ok = self.task.shutdown(grace).await;
        report.is_clean() && tasks_ok
    }

    #[cfg(test)]
    pub(crate) fn test_with_clock(service: Arc<Service>, clock: SharedClock) -> Arc<Self> {
        let outbox = Arc::new(Outbox::new(service.clone()).with_clock(clock.clone()));
        Arc::new(Self::new(
            service,
            TaskGroup::new(),
            Arc::new(LiveState::new()),
            outbox,
            Arc::new(StateFeed::new()),
            clock,
            Arc::new(Http),
            Arc::new(PublicDownload),
        ))
    }

    #[cfg(test)]
    pub(crate) fn test_default(service: Arc<Service>) -> Arc<Self> {
        Self::test_with_clock(service, Arc::new(v_core::core::time::SystemClock))
    }

    #[cfg(test)]
    pub(crate) async fn test_in(dir: &std::path::Path) -> Arc<Self> {
        Self::test_default(Service::open(dir).await.unwrap())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn context_embeds_kit_and_from_kit_shares_clock_and_task_group() {
        let dir = tempfile::tempdir().unwrap();
        let service = Service::open(dir.path()).await.unwrap();
        let outbox = Arc::new(Outbox::new(service.clone()));

        let core_clock = Arc::new(v_core::core::time::ManualClock::new(1_700_000_000_000));
        let ctx = Context::new(
            service.clone(),
            TaskGroup::new(),
            Arc::new(LiveState::new()),
            outbox.clone(),
            Arc::new(StateFeed::new()),
            core_clock.clone(),
            Arc::new(Http),
            Arc::new(PublicDownload),
        );
        assert_eq!(ctx.now(), 1_700_000_000_000);
        assert_eq!(ctx.kit.clock.now_ms(), 1_700_000_000_000);
        core_clock.advance(Duration::from_secs(5));
        assert_eq!(ctx.kit.clock.now_ms(), 1_700_000_005_000);

        let kit_clock = Arc::new(v_core::core::time::ManualClock::new(1_800_000_000_000));
        let kit = Arc::new(Kit::with_clock(kit_clock.clone()));
        let ctx_from_kit = Context::from_kit(
            kit.clone(),
            service.clone(),
            Arc::new(LiveState::new()),
            outbox,
            Arc::new(StateFeed::new()),
            Arc::new(Http),
            Arc::new(PublicDownload),
        );
        assert_eq!(ctx_from_kit.now(), 1_800_000_000_000);
        kit_clock.advance(Duration::from_millis(250));
        assert_eq!(ctx_from_kit.now(), 1_800_000_000_250);
        assert!(ctx_from_kit.kit.close(Duration::from_secs(1)).await);
        assert!(ctx_from_kit.token().is_cancelled());

        assert!(ctx.shutdown(Duration::from_secs(1)).await);
        service.close().await;
    }
}
