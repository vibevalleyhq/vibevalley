use std::future::Future;
use std::sync::Arc;
use std::time::Duration;

use super::lifecycle::{Lifecycle, ServiceProvider, ShutdownPhase};
use crate::Kit;

/// Fluent builder configuring [`ServiceProvider`] boot order and phased shutdown hooks (`Application::configure`).
pub struct ApplicationBuilder {
    kit: Kit,
    providers: Vec<Arc<dyn ServiceProvider>>,
}

impl ApplicationBuilder {
    pub fn new(kit: Kit) -> Self {
        Self { kit, providers: Vec::new() }
    }

    /// Registers a [`ServiceProvider`] to boot in registration order and close in its [`ShutdownPhase`].
    pub fn provider<P: ServiceProvider>(mut self, provider: P) -> Self {
        self.providers.push(Arc::new(provider));
        self
    }

    /// Registers an ad-hoc async teardown hook in `phase`.
    pub fn on_shutdown_async<F, Fut>(self, phase: ShutdownPhase, name: &'static str, f: F) -> Self
    where
        F: FnOnce() -> Fut + Send + 'static,
        Fut: Future<Output = ()> + Send + 'static,
    {
        self.kit.lifecycle.on_shutdown_async(phase, name, f);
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

    /// Boots every registered [`ServiceProvider`] in order and returns the running [`Application`].
    ///
    /// If any provider fails `boot`, already-booted providers are drained before returning `Err`.
    pub async fn boot(self) -> Result<Application, String> {
        for provider in self.providers {
            if let Err(err) = provider.boot(&self.kit).await {
                let name = provider.name();
                let _ = self
                    .kit
                    .lifecycle
                    .shutdown_all(&self.kit.task, Duration::from_secs(5), Duration::from_secs(2))
                    .await;
                return Err(format!("{name}: {err}"));
            }
            self.kit.lifecycle.register_provider(provider);
        }
        Ok(Application { kit: self.kit })
    }
}

/// Running application kernel wrapping [`Kit`] and its phased [`Lifecycle`].
#[derive(Clone)]
pub struct Application {
    kit: Kit,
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

    /// Cancels and drains modules, tracked background tasks, runtimes, and persistence pools in order.
    pub async fn shutdown(&self, module_grace: Duration, task_grace: Duration) -> bool {
        self.kit.lifecycle.shutdown_all(&self.kit.task, module_grace, task_grace).await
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

        fn boot<'a>(&'a self, _kit: &'a Kit) -> BoxFuture<'a, Result<(), String>> {
            Box::pin(async move {
                if self.fail_boot {
                    return Err("boom".into());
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
        assert_eq!(err, "broken: boom");
        assert_eq!(*rollback_log.lock(), vec!["boot:first", "close:first"]);
    }
}
