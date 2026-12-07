use std::future::Future;
use std::sync::Arc;
use std::time::Duration;

use parking_lot::Mutex;

use super::lifecycle::{AppBootError, BoxFuture};
use crate::core::time::{SharedClock, system_clock};
use crate::sync::CancellationToken;
use crate::task::TaskGroup;

/// Long-running background service managed by [`ServiceSupervisor`] and [`super::Application`].
///
/// Each service runs on the supervisor's [`TaskGroup`] with a child [`CancellationToken`] that is
/// cancelled during graceful shutdown. Services may override [`Self::ready`] to gate ordered startup
/// before subsequent services launch.
pub trait ManagedService: Send + Sync + 'static {
    /// Stable service identifier used in tracing spans, readiness tracking, and timeout reports.
    fn name(&self) -> &'static str;

    /// Optional readiness gate awaited before advancing to the next service during ordered startup.
    fn ready(&self) -> BoxFuture<'_, Result<(), AppBootError>> {
        Box::pin(async { Ok(()) })
    }

    /// Runs the service loop until `cancel` is triggered or the service exits cleanly.
    fn start(&self, cancel: CancellationToken) -> BoxFuture<'_, ()>;
}

type StartFn = Box<dyn FnOnce(CancellationToken) -> BoxFuture<'static, ()> + Send + 'static>;
type ReadyFn = Box<dyn FnOnce() -> BoxFuture<'static, Result<(), AppBootError>> + Send + 'static>;

/// Closure-backed [`ManagedService`] created by [`service`].
pub struct FnService {
    name: &'static str,
    start: Mutex<Option<StartFn>>,
    ready: Mutex<Option<ReadyFn>>,
}

/// Constructs a [`ManagedService`] from an `FnOnce(CancellationToken) -> Fut` closure without
/// boilerplate structs or manual `Box::pin`.
pub fn service<F, Fut>(name: &'static str, f: F) -> FnService
where
    F: FnOnce(CancellationToken) -> Fut + Send + 'static,
    Fut: Future<Output = ()> + Send + 'static,
{
    FnService {
        name,
        start: Mutex::new(Some(Box::new(move |cancel| Box::pin(f(cancel))))),
        ready: Mutex::new(None),
    }
}

impl FnService {
    /// Attaches an optional async readiness check awaited before advancing startup.
    pub fn ready<F, Fut>(self, f: F) -> Self
    where
        F: FnOnce() -> Fut + Send + 'static,
        Fut: Future<Output = Result<(), AppBootError>> + Send + 'static,
    {
        *self.ready.lock() = Some(Box::new(move || Box::pin(f())));
        self
    }
}

impl ManagedService for FnService {
    fn name(&self) -> &'static str {
        self.name
    }

    fn ready(&self) -> BoxFuture<'_, Result<(), AppBootError>> {
        match self.ready.lock().take() {
            Some(f) => f(),
            None => Box::pin(async { Ok(()) }),
        }
    }

    fn start(&self, cancel: CancellationToken) -> BoxFuture<'_, ()> {
        match self.start.lock().take() {
            Some(f) => f(cancel),
            None => Box::pin(async {}),
        }
    }
}

/// Runtime lifecycle state of a registered [`ManagedService`].
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ServiceState {
    Registered,
    Starting,
    Running,
    Stopping,
    Stopped,
    Failed,
}

/// Point-in-time health and lifecycle snapshot for a single [`ManagedService`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ServiceStatus {
    pub name: &'static str,
    pub state: ServiceState,
    pub started_at_ms: Option<i64>,
    pub stopped_at_ms: Option<i64>,
}

/// Structured outcome returned by [`ServiceSupervisor::shutdown`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ShutdownReport {
    /// Services that exited cleanly within the shutdown timeout.
    pub drained: Vec<&'static str>,
    /// Services that were still running when the shutdown timeout expired.
    pub timed_out: Vec<&'static str>,
}

impl ShutdownReport {
    /// Returns `true` when every started service drained cleanly before the timeout.
    pub fn is_clean(&self) -> bool {
        self.timed_out.is_empty()
    }
}

struct ServiceEntry {
    name: &'static str,
    service: Arc<dyn ManagedService>,
    state: ServiceState,
    started_at_ms: Option<i64>,
    stopped_at_ms: Option<i64>,
}

struct SupervisorInner {
    clock: SharedClock,
    tasks: TaskGroup,
    entries: Mutex<Vec<ServiceEntry>>,
}

/// Ordered lifecycle supervisor for [`ManagedService`] trees backed by a dedicated [`TaskGroup`].
#[derive(Clone)]
pub struct ServiceSupervisor {
    inner: Arc<SupervisorInner>,
}

impl Default for ServiceSupervisor {
    fn default() -> Self {
        Self::new(system_clock())
    }
}

impl ServiceSupervisor {
    pub fn new(clock: SharedClock) -> Self {
        Self {
            inner: Arc::new(SupervisorInner {
                clock,
                tasks: TaskGroup::new(),
                entries: Mutex::new(Vec::new()),
            }),
        }
    }

    /// Registers `service` in `Registered` state for ordered launch via [`Self::start_all`].
    pub fn register<S: ManagedService>(&self, service: S) {
        let name = service.name();
        self.inner.entries.lock().push(ServiceEntry {
            name,
            service: Arc::new(service),
            state: ServiceState::Registered,
            started_at_ms: None,
            stopped_at_ms: None,
        });
    }

    /// Starts every `Registered` service in registration order, awaiting each service's [`ManagedService::ready`].
    ///
    /// If any service fails readiness, already-started services are shut down before returning `Err`.
    pub async fn start_all(&self) -> Result<(), AppBootError> {
        if self.inner.tasks.is_cancelled() {
            return Err(AppBootError::ShutDown);
        }

        let pending: Vec<(usize, &'static str, Arc<dyn ManagedService>)> = {
            let entries = self.inner.entries.lock();
            entries
                .iter()
                .enumerate()
                .filter(|(_, e)| e.state == ServiceState::Registered)
                .map(|(idx, e)| (idx, e.name, Arc::clone(&e.service)))
                .collect()
        };

        for (idx, name, service) in pending {
            if let Err(err) = self.launch_entry(idx, name, service).await {
                let _ = self.shutdown(Duration::from_secs(5)).await;
                return Err(err);
            }
        }
        Ok(())
    }

    /// Registers and immediately starts a single [`ManagedService`] on the running supervisor.
    pub async fn start_service<S: ManagedService>(&self, service: S) -> Result<(), AppBootError> {
        let name = service.name();
        if self.inner.tasks.is_cancelled() {
            return Err(AppBootError::ServiceShutDown { service: name });
        }

        let svc: Arc<dyn ManagedService> = Arc::new(service);
        let idx = {
            let mut entries = self.inner.entries.lock();
            let idx = entries.len();
            entries.push(ServiceEntry {
                name,
                service: Arc::clone(&svc),
                state: ServiceState::Registered,
                started_at_ms: None,
                stopped_at_ms: None,
            });
            idx
        };

        self.launch_entry(idx, name, svc).await
    }

    async fn launch_entry(&self, idx: usize, name: &'static str, service: Arc<dyn ManagedService>) -> Result<(), AppBootError> {
        {
            let mut entries = self.inner.entries.lock();
            entries[idx].state = ServiceState::Starting;
        }

        if let Err(err) = service.ready().await {
            let mut entries = self.inner.entries.lock();
            entries[idx].state = ServiceState::Failed;
            return Err(AppBootError::UnitFailed {
                unit: name,
                message: err.to_string(),
            });
        }

        {
            let mut entries = self.inner.entries.lock();
            entries[idx].state = ServiceState::Running;
            entries[idx].started_at_ms = Some(self.inner.clock.now_ms());
        }

        let inner = Arc::clone(&self.inner);
        let cancel = self.inner.tasks.child_token();
        self.inner.tasks.spawn_named(name, async move {
            service.start(cancel).await;
            let mut entries = inner.entries.lock();
            entries[idx].state = ServiceState::Stopped;
            entries[idx].stopped_at_ms = Some(inner.clock.now_ms());
        });

        Ok(())
    }

    /// Names of all services currently in [`ServiceState::Running`] in registration order.
    pub fn running_services(&self) -> Vec<&'static str> {
        self.inner
            .entries
            .lock()
            .iter()
            .filter(|e| e.state == ServiceState::Running)
            .map(|e| e.name)
            .collect()
    }

    /// Returns `true` when a service named `name` is currently in [`ServiceState::Running`].
    pub fn is_running(&self, name: &str) -> bool {
        self.inner.entries.lock().iter().any(|e| e.name == name && e.state == ServiceState::Running)
    }

    /// Returns point-in-time [`ServiceStatus`] snapshots for all registered services in order.
    pub fn statuses(&self) -> Vec<ServiceStatus> {
        self.inner
            .entries
            .lock()
            .iter()
            .map(|e| ServiceStatus {
                name: e.name,
                state: e.state,
                started_at_ms: e.started_at_ms,
                stopped_at_ms: e.stopped_at_ms,
            })
            .collect()
    }

    /// Underlying [`TaskGroup`] hosting supervised service tasks.
    pub fn task_group(&self) -> &TaskGroup {
        &self.inner.tasks
    }

    /// Cancels all supervised services, awaits graceful drain up to `timeout` via [`TaskGroup`],
    /// logs any services that exceeded `timeout`, and returns a structured [`ShutdownReport`].
    pub async fn shutdown(&self, timeout: Duration) -> ShutdownReport {
        {
            let mut entries = self.inner.entries.lock();
            for entry in entries.iter_mut() {
                if matches!(entry.state, ServiceState::Running | ServiceState::Starting) {
                    entry.state = ServiceState::Stopping;
                }
            }
        }

        let _all_drained = self.inner.tasks.shutdown(timeout).await;

        let mut drained = Vec::new();
        let mut timed_out = Vec::new();
        {
            let entries = self.inner.entries.lock();
            for entry in entries.iter() {
                match entry.state {
                    ServiceState::Stopped => drained.push(entry.name),
                    ServiceState::Stopping | ServiceState::Running | ServiceState::Starting => timed_out.push(entry.name),
                    ServiceState::Registered | ServiceState::Failed => {}
                }
            }
        }

        if !timed_out.is_empty() {
            tracing::warn!(
                timed_out = ?timed_out,
                timeout_ms = timeout.as_millis() as u64,
                "kit.supervisor timed out waiting for managed services to stop"
            );
        }

        ShutdownReport { drained, timed_out }
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::time::Duration;

    use parking_lot::Mutex;
    use tokio::sync::Notify;

    use super::*;
    use crate::core::time::ManualClock;

    struct DemoService {
        name: &'static str,
        ready_err: Option<&'static str>,
        hang_on_cancel: bool,
        clock: Arc<ManualClock>,
        log: Arc<Mutex<Vec<String>>>,
        gate: Option<Arc<Notify>>,
    }

    impl ManagedService for DemoService {
        fn name(&self) -> &'static str {
            self.name
        }

        fn ready(&self) -> BoxFuture<'_, Result<(), AppBootError>> {
            Box::pin(async move {
                self.log.lock().push(format!("ready:{}", self.name));
                if let Some(err) = self.ready_err {
                    return Err(AppBootError::custom(err));
                }
                self.clock.advance(Duration::from_millis(10));
                Ok(())
            })
        }

        fn start(&self, cancel: CancellationToken) -> BoxFuture<'_, ()> {
            Box::pin(async move {
                self.log.lock().push(format!("start:{}", self.name));
                if self.hang_on_cancel {
                    if let Some(gate) = &self.gate {
                        gate.notified().await;
                    } else {
                        tokio::time::sleep(Duration::from_secs(3600)).await;
                    }
                    return;
                }
                cancel.cancelled().await;
                self.log.lock().push(format!("stop:{}", self.name));
            })
        }
    }

    #[tokio::test(start_paused = true)]
    async fn supervisor_starts_in_order_tracks_running_and_shuts_down_cleanly() {
        let clock = Arc::new(ManualClock::new(1_000));
        let log = Arc::new(Mutex::new(Vec::new()));
        let supervisor = ServiceSupervisor::new(clock.clone());

        supervisor.register(DemoService {
            name: "outbox",
            ready_err: None,
            hang_on_cancel: false,
            clock: clock.clone(),
            log: log.clone(),
            gate: None,
        });
        supervisor.register(DemoService {
            name: "cron",
            ready_err: None,
            hang_on_cancel: false,
            clock: clock.clone(),
            log: log.clone(),
            gate: None,
        });

        assert!(supervisor.running_services().is_empty());
        supervisor.start_all().await.unwrap();
        tokio::task::yield_now().await;

        assert_eq!(supervisor.running_services(), vec!["outbox", "cron"]);
        assert!(supervisor.is_running("outbox"));
        assert!(supervisor.is_running("cron"));

        let statuses = supervisor.statuses();
        assert_eq!(statuses[0].started_at_ms, Some(1_010));
        assert_eq!(statuses[1].started_at_ms, Some(1_020));

        clock.advance(Duration::from_millis(500));
        let report = supervisor.shutdown(Duration::from_secs(2)).await;
        assert!(report.is_clean());
        assert_eq!(report.drained, vec!["outbox", "cron"]);
        assert!(report.timed_out.is_empty());
        assert!(supervisor.running_services().is_empty());

        let final_statuses = supervisor.statuses();
        assert_eq!(final_statuses[0].state, ServiceState::Stopped);
        assert_eq!(final_statuses[0].stopped_at_ms, Some(1_520));
        assert_eq!(final_statuses[1].state, ServiceState::Stopped);
        assert_eq!(final_statuses[1].stopped_at_ms, Some(1_520));

        let events = log.lock().clone();
        assert_eq!(events[0], "ready:outbox");
        assert_eq!(events[1], "ready:cron");
        assert!(events.contains(&"stop:outbox".to_owned()));
        assert!(events.contains(&"stop:cron".to_owned()));
    }

    #[tokio::test(start_paused = true)]
    async fn supervisor_rolls_back_started_services_when_ready_fails() {
        let clock = Arc::new(ManualClock::new(2_000));
        let log = Arc::new(Mutex::new(Vec::new()));
        let supervisor = ServiceSupervisor::new(clock.clone());

        supervisor.register(DemoService {
            name: "first",
            ready_err: None,
            hang_on_cancel: false,
            clock: clock.clone(),
            log: log.clone(),
            gate: None,
        });
        supervisor.register(DemoService {
            name: "broken",
            ready_err: Some("port in use"),
            hang_on_cancel: false,
            clock: clock.clone(),
            log: log.clone(),
            gate: None,
        });

        let err = supervisor.start_all().await.unwrap_err();
        assert_eq!(err.to_string(), "broken: port in use");
        assert!(supervisor.running_services().is_empty());
        let statuses = supervisor.statuses();
        assert_eq!(statuses[0].state, ServiceState::Stopped);
        assert_eq!(statuses[1].state, ServiceState::Failed);
    }

    #[tokio::test(start_paused = true)]
    async fn supervisor_reports_timed_out_services_deterministically() {
        let clock = Arc::new(ManualClock::new(5_000));
        let log = Arc::new(Mutex::new(Vec::new()));
        let gate = Arc::new(Notify::new());
        let supervisor = ServiceSupervisor::new(clock.clone());

        supervisor
            .start_service(DemoService {
                name: "fast",
                ready_err: None,
                hang_on_cancel: false,
                clock: clock.clone(),
                log: log.clone(),
                gate: None,
            })
            .await
            .unwrap();
        supervisor
            .start_service(DemoService {
                name: "hung",
                ready_err: None,
                hang_on_cancel: true,
                clock: clock.clone(),
                log: log.clone(),
                gate: Some(gate.clone()),
            })
            .await
            .unwrap();
        tokio::task::yield_now().await;

        assert_eq!(supervisor.running_services(), vec!["fast", "hung"]);

        let report = supervisor.shutdown(Duration::from_millis(250)).await;
        assert!(!report.is_clean());
        assert_eq!(report.drained, vec!["fast"]);
        assert_eq!(report.timed_out, vec!["hung"]);

        // Release hung task so test cleans up without leaking background futures.
        gate.notify_one();
        tokio::task::yield_now().await;
    }

    #[tokio::test(start_paused = true)]
    async fn fn_service_supports_fnonce_captures_and_optional_ready() {
        let clock = Arc::new(ManualClock::new(10_000));
        let log = Arc::new(Mutex::new(Vec::new()));
        let supervisor = ServiceSupervisor::new(clock);
        let (tx, mut rx) = tokio::sync::mpsc::channel::<&'static str>(4);

        let log_r = Arc::clone(&log);
        let log_s = Arc::clone(&log);
        supervisor.register(
            service("worker", move |cancel| async move {
                log_s.lock().push("start");
                loop {
                    tokio::select! {
                        biased;
                        () = cancel.cancelled() => {
                            log_s.lock().push("stop");
                            break;
                        }
                        Some(msg) = rx.recv() => {
                            log_s.lock().push(msg);
                        }
                    }
                }
            })
            .ready(move || async move {
                log_r.lock().push("ready");
                Ok(())
            }),
        );

        supervisor.start_all().await.unwrap();
        tx.send("msg").await.unwrap();
        tokio::task::yield_now().await;

        let report = supervisor.shutdown(Duration::from_secs(1)).await;
        assert!(report.is_clean());
        assert_eq!(report.drained, vec!["worker"]);
        assert_eq!(*log.lock(), vec!["ready", "start", "msg", "stop"]);
    }
}
