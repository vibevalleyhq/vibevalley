use std::future::Future;
use std::sync::Arc;
use std::time::Duration;

use super::lifecycle::{AppBootError, Lifecycle, ServiceProvider, ShutdownPhase};
use super::supervisor::{ManagedService, ServiceSupervisor};
use crate::Kit;

/// Fluent builder configuring [`ServiceProvider`] boot order, [`ManagedService`] supervision,
/// and phased shutdown hooks (`Application::configure`).
pub struct ApplicationBuilder {
    kit: Kit,
    providers: Vec<Arc<dyn ServiceProvider>>,
    supervisor: ServiceSupervisor,
}

impl ApplicationBuilder {
    pub fn new(kit: Kit) -> Self {
        let supervisor = ServiceSupervisor::new(kit.clock.clone());
        Self {
            kit,
            providers: Vec::new(),
            supervisor,
        }
    }

    /// Registers a [`ServiceProvider`] to boot in registration order and close in its [`ShutdownPhase`].
    pub fn provider<P: ServiceProvider>(mut self, provider: P) -> Self {
        self.providers.push(Arc::new(provider));
        self
    }

    /// Registers a [`ManagedService`] to start in order after all [`ServiceProvider`]s boot.
    pub fn service<S: ManagedService>(self, service: S) -> Self {
        self.supervisor.register(service);
        self
    }

    /// Registers an ad-hoc async teardown hook in `phase`.
    pub fn on_shutdown<F, Fut>(self, phase: ShutdownPhase, name: &'static str, f: F) -> Self
    where
        F: FnOnce() -> Fut + Send + 'static,
        Fut: Future<Output = ()> + Send + 'static,
    {
        self.kit.lifecycle.on_shutdown(phase, name, f);
        self
    }

    /// Registers an ad-hoc blocking teardown hook in `phase`.
    pub fn on_shutdown_blocking<F>(self, phase: ShutdownPhase, name: &'static str, f: F) -> Self
    where
        F: FnOnce() + Send + 'static,
    {
        self.kit.lifecycle.on_shutdown_blocking(phase, name, f);
        self
    }

    /// Boots every registered [`ServiceProvider`] in order, starts registered [`ManagedService`]s,
    /// and returns the running [`Application`].
    ///
    /// If any provider or service fails startup, already-started units are drained before returning `Err`.
    pub async fn boot(self) -> Result<Application, AppBootError> {
        for provider in self.providers {
            if let Err(err) = provider.boot(&self.kit).await {
                let name = provider.name();
                let _ = self
                    .kit
                    .lifecycle
                    .shutdown_all(&self.kit.task, Duration::from_secs(5), Duration::from_secs(2))
                    .await;
                return Err(AppBootError::UnitFailed {
                    unit: name,
                    message: err.to_string(),
                });
            }
            self.kit.lifecycle.register_provider(provider);
        }
        if let Err(err) = self.supervisor.start_all().await {
            let _ = self
                .kit
                .lifecycle
                .shutdown_all(&self.kit.task, Duration::from_secs(5), Duration::from_secs(2))
                .await;
            return Err(err);
        }
        Ok(Application {
            kit: self.kit,
            supervisor: self.supervisor,
        })
    }
}

/// Running application kernel wrapping [`Kit`], its phased [`Lifecycle`], and [`ServiceSupervisor`].
#[derive(Clone)]
pub struct Application {
    kit: Kit,
    supervisor: ServiceSupervisor,
}

impl Application {
    /// Starts configuring an [`Application`] over `kit` (Laravel `Application::configure` counterpart).
    pub fn configure(kit: Kit) -> ApplicationBuilder {
        ApplicationBuilder::new(kit)
    }

    pub fn kit(&self) -> &Kit {
        &self.kit
    }

    pub fn lifecycle(&self) -> &Lifecycle {
        &self.kit.lifecycle
    }

    /// Returns the [`ServiceSupervisor`] managing background [`ManagedService`]s.
    pub fn services(&self) -> &ServiceSupervisor {
        &self.supervisor
    }

    /// Registers and starts a [`ManagedService`] on this running [`Application`].
    pub async fn add_service<S: ManagedService>(&self, service: S) -> Result<(), AppBootError> {
        self.supervisor.start_service(service).await
    }

    /// Names of all currently running [`ManagedService`]s in registration order.
    pub fn running_services(&self) -> Vec<&'static str> {
        self.supervisor.running_services()
    }

    /// Cancels and drains supervised services, modules, tracked background tasks, runtimes, and persistence pools in order.
    pub async fn shutdown(&self, module_grace: Duration, task_grace: Duration) -> bool {
        let report = self.supervisor.shutdown(task_grace).await;
        let lifecycle_ok = self.kit.lifecycle.shutdown_all(&self.kit.task, module_grace, task_grace).await;
        report.is_clean() && lifecycle_ok
    }
}

#[cfg(test)]
mod tests {
    use parking_lot::Mutex;

    use super::*;
    use crate::app::BoxFuture;

    struct DemoProvider {
        name: &'static str,
        phase: ShutdownPhase,
        fail_boot: bool,
        log: Arc<Mutex<Vec<String>>>,
    }

    impl ServiceProvider for DemoProvider {
        fn name(&self) -> &'static str {
            self.name
        }

        fn phase(&self) -> ShutdownPhase {
            self.phase
        }

        fn boot<'a>(&'a self, _kit: &'a Kit) -> BoxFuture<'a, Result<(), AppBootError>> {
            Box::pin(async move {
                if self.fail_boot {
                    return Err(AppBootError::custom("boom"));
                }
                self.log.lock().push(format!("boot:{}", self.name));
                Ok(())
            })
        }

        fn close<'a>(&'a self) -> BoxFuture<'a, ()> {
            Box::pin(async move {
                self.log.lock().push(format!("close:{}", self.name));
            })
        }
    }

    #[tokio::test(start_paused = true)]
    async fn application_boots_in_order_and_rolls_back_booted_providers_on_failure() {
        let log = Arc::new(Mutex::new(Vec::new()));
        let app = Application::configure(Kit::new())
            .provider(DemoProvider {
                name: "db",
                phase: ShutdownPhase::Persistence,
                fail_boot: false,
                log: log.clone(),
            })
            .provider(DemoProvider {
                name: "board",
                phase: ShutdownPhase::Modules,
                fail_boot: false,
                log: log.clone(),
            })
            .boot()
            .await
            .unwrap();

        assert_eq!(*log.lock(), vec!["boot:db", "boot:board"]);
        assert!(app.shutdown(Duration::from_secs(2), Duration::from_secs(2)).await);
        assert_eq!(*log.lock(), vec!["boot:db", "boot:board", "close:board", "close:db"]);

        let rollback_log = Arc::new(Mutex::new(Vec::new()));
        let err = Application::configure(Kit::new())
            .provider(DemoProvider {
                name: "first",
                phase: ShutdownPhase::Modules,
                fail_boot: false,
                log: rollback_log.clone(),
            })
            .provider(DemoProvider {
                name: "broken",
                phase: ShutdownPhase::Modules,
                fail_boot: true,
                log: rollback_log.clone(),
            })
            .boot()
            .await
            .err()
            .unwrap();
        assert_eq!(err.to_string(), "broken: boom");
        assert_eq!(*rollback_log.lock(), vec!["boot:first", "close:first"]);
    }

    struct TrackedService {
        name: &'static str,
        log: Arc<Mutex<Vec<String>>>,
    }

    impl ManagedService for TrackedService {
        fn name(&self) -> &'static str {
            self.name
        }

        fn start(&self, cancel: crate::sync::CancellationToken) -> BoxFuture<'_, ()> {
            Box::pin(async move {
                self.log.lock().push(format!("svc-start:{}", self.name));
                cancel.cancelled().await;
                self.log.lock().push(format!("svc-stop:{}", self.name));
            })
        }
    }

    #[tokio::test(start_paused = true)]
    async fn application_supervises_managed_services_and_drains_before_persistence() {
        let (kit, _clock) = Kit::fake(10_000);
        let log = Arc::new(Mutex::new(Vec::new()));
        let app = Application::configure(kit)
            .provider(DemoProvider {
                name: "db",
                phase: ShutdownPhase::Persistence,
                fail_boot: false,
                log: log.clone(),
            })
            .service(TrackedService {
                name: "outbox",
                log: log.clone(),
            })
            .boot()
            .await
            .unwrap();

        app.add_service(TrackedService {
            name: "poller",
            log: log.clone(),
        })
        .await
        .unwrap();
        tokio::task::yield_now().await;

        assert_eq!(app.running_services(), vec!["outbox", "poller"]);
        assert!(app.shutdown(Duration::from_secs(2), Duration::from_secs(2)).await);
        assert!(app.running_services().is_empty());

        let events = log.lock().clone();
        let db_close_pos = events.iter().position(|e| e == "close:db").unwrap();
        let outbox_stop_pos = events.iter().position(|e| e == "svc-stop:outbox").unwrap();
        let poller_stop_pos = events.iter().position(|e| e == "svc-stop:poller").unwrap();
        assert!(outbox_stop_pos < db_close_pos);
        assert!(poller_stop_pos < db_close_pos);
    }
}
