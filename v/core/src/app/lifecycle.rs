use std::future::Future;
use std::sync::Arc;
use std::time::Duration;

use parking_lot::Mutex;
use tokio::task::JoinSet;
use tracing::Instrument as _;

use crate::Kit;
use crate::task::TaskGroup;

/// Boxed `Send` future returned by [`ServiceProvider`] lifecycle hooks.
pub use crate::rt::BoxFuture;

/// Ordered shutdown phase guaranteeing upper-layer modules drain before runtimes and storage pools.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub enum ShutdownPhase {
    /// Domain services, connectors, pollers, and UI/gateway bridges (drained before `TaskGroup`).
    Modules = 0,
    /// Execution runtimes and child-process supervisors (drained after `TaskGroup`).
    Runtime = 1,
    /// Database pools and durable storage engines (drained last).
    Persistence = 2,
}

/// Typed error returned by [`ServiceProvider::boot`], [`super::ManagedService::ready`],
/// and [`super::ServiceSupervisor`] startup operations.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum AppBootError {
    #[error("supervisor is shut down")]
    ShutDown,
    #[error("{service}: supervisor is shut down")]
    ServiceShutDown { service: &'static str },
    #[error("{unit}: {message}")]
    UnitFailed { unit: &'static str, message: String },
    #[error("{0}")]
    Custom(String),
}

impl AppBootError {
    pub fn custom(msg: impl Into<String>) -> Self {
        Self::Custom(msg.into())
    }
}

impl crate::core::fault::Reportable for AppBootError {
    fn error_class(&self) -> crate::core::fault::ErrorClass {
        match self {
            Self::ShutDown | Self::ServiceShutDown { .. } => crate::core::fault::ErrorClass::Unavailable,
            Self::UnitFailed { .. } | Self::Custom(_) => crate::core::fault::ErrorClass::Internal,
        }
    }
}

/// Pluggable unit of boot and teardown registered with [`super::ApplicationBuilder`].
pub trait ServiceProvider: Send + Sync + 'static {
    fn name(&self) -> &'static str;

    fn phase(&self) -> ShutdownPhase {
        ShutdownPhase::Modules
    }

    fn boot<'a>(&'a self, _kit: &'a Kit) -> BoxFuture<'a, Result<(), AppBootError>> {
        Box::pin(async { Ok(()) })
    }

    fn close<'a>(&'a self) -> BoxFuture<'a, ()> {
        Box::pin(async {})
    }
}

enum HookKind {
    Async(Box<dyn FnOnce() -> BoxFuture<'static, ()> + Send>),
    Blocking(Box<dyn FnOnce() + Send>),
}

struct RegisteredHook {
    phase: ShutdownPhase,
    name: &'static str,
    kind: HookKind,
}

/// Shared registry of phased shutdown hooks embedded in [`Kit`].
///
/// Each registered hook is consumed at most once when its [`ShutdownPhase`] drains.
#[derive(Clone, Default)]
pub struct Lifecycle {
    hooks: Arc<Mutex<Vec<RegisteredHook>>>,
}

impl Lifecycle {
    pub fn new() -> Self {
        Self::default()
    }

    /// Registers an async teardown hook executed when `phase` drains.
    pub fn on_shutdown<F, Fut>(&self, phase: ShutdownPhase, name: &'static str, f: F)
    where
        F: FnOnce() -> Fut + Send + 'static,
        Fut: Future<Output = ()> + Send + 'static,
    {
        self.hooks.lock().push(RegisteredHook {
            phase,
            name,
            kind: HookKind::Async(Box::new(move || Box::pin(f()))),
        });
    }

    /// Registers a blocking teardown closure executed on Tokio's blocking pool when `phase` drains.
    pub fn on_shutdown_blocking<F>(&self, phase: ShutdownPhase, name: &'static str, f: F)
    where
        F: FnOnce() + Send + 'static,
    {
        self.hooks.lock().push(RegisteredHook {
            phase,
            name,
            kind: HookKind::Blocking(Box::new(f)),
        });
    }

    /// Registers a [`ServiceProvider`]'s `close` hook under its declared [`ShutdownPhase`].
    pub fn register_provider(&self, provider: Arc<dyn ServiceProvider>) {
        let phase = provider.phase();
        let name = provider.name();
        self.on_shutdown(phase, name, move || async move {
            provider.close().await;
        });
    }

    /// Number of teardown hooks not yet drained.
    pub fn pending_count(&self) -> usize {
        self.hooks.lock().len()
    }

    /// Concurrently drains all remaining hooks in `phase` up to `grace`, returning `true` if all completed in time.
    pub async fn drain_phase(&self, phase: ShutdownPhase, grace: Duration) -> bool {
        let taken: Vec<RegisteredHook> = {
            let mut guard = self.hooks.lock();
            let mut extracted = Vec::new();
            let mut i = 0;
            while i < guard.len() {
                if guard[i].phase == phase {
                    extracted.push(guard.remove(i));
                } else {
                    i += 1;
                }
            }
            extracted
        };
        if taken.is_empty() {
            return true;
        }

        let handle = crate::rt::current_or_global_handle();
        let mut set = JoinSet::new();
        for hook in taken {
            let name = hook.name;
            match hook.kind {
                HookKind::Async(f) => {
                    let span = tracing::debug_span!("kit.shutdown", phase = ?phase, module = name);
                    set.spawn_on(f().instrument(span), &handle);
                }
                HookKind::Blocking(f) => {
                    let dispatch = tracing::dispatcher::get_default(|d| d.clone());
                    let span = tracing::debug_span!("kit.shutdown", phase = ?phase, module = name);
                    set.spawn_blocking_on(move || tracing::dispatcher::with_default(&dispatch, || span.in_scope(f)), &handle);
                }
            }
        }

        if tokio::time::timeout(grace, async { while set.join_next().await.is_some() {} }).await.is_ok() {
            true
        } else {
            tracing::warn!(
                phase = ?phase,
                timeout_ms = grace.as_millis() as u64,
                "kit.lifecycle timed out draining shutdown phase"
            );
            false
        }
    }

    /// Orchestrates full ordered shutdown:
    /// 1. `ShutdownPhase::Modules` (concurrently up to `module_grace`)
    /// 2. `task.shutdown(task_grace)` (cancels root token and drains tracked tasks)
    /// 3. `ShutdownPhase::Runtime` (concurrently up to `module_grace`)
    /// 4. `ShutdownPhase::Persistence` (concurrently up to `module_grace`)
    pub async fn shutdown_all(&self, task: &TaskGroup, module_grace: Duration, task_grace: Duration) -> bool {
        let modules_ok = self.drain_phase(ShutdownPhase::Modules, module_grace).await;
        let tasks_ok = task.shutdown(task_grace).await;
        let runtime_ok = self.drain_phase(ShutdownPhase::Runtime, module_grace).await;
        let persistence_ok = self.drain_phase(ShutdownPhase::Persistence, module_grace).await;
        modules_ok && tasks_ok && runtime_ok && persistence_ok
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test(start_paused = true)]
    async fn phases_drain_in_strict_order_with_task_group_in_between() {
        let log: Arc<Mutex<Vec<&'static str>>> = Arc::new(Mutex::new(Vec::new()));
        let lifecycle = Lifecycle::new();
        let tasks = TaskGroup::new();

        let l_persist = log.clone();
        lifecycle.on_shutdown(ShutdownPhase::Persistence, "db", move || async move {
            l_persist.lock().push("persistence");
        });

        let l_rt = log.clone();
        lifecycle.on_shutdown(ShutdownPhase::Runtime, "runtime", move || async move {
            l_rt.lock().push("runtime");
        });

        let l_mod = log.clone();
        lifecycle.on_shutdown(ShutdownPhase::Modules, "board", move || async move {
            tokio::time::sleep(Duration::from_millis(20)).await;
            l_mod.lock().push("modules");
        });

        let cancel = tasks.child_token();
        let l_task = log.clone();
        tasks.spawn_named("bg", async move {
            cancel.cancelled().await;
            l_task.lock().push("tasks");
        });
        tokio::task::yield_now().await;

        let clean = lifecycle.shutdown_all(&tasks, Duration::from_secs(5), Duration::from_secs(5)).await;
        assert!(clean);
        assert_eq!(lifecycle.pending_count(), 0);
        assert_eq!(*log.lock(), vec!["modules", "tasks", "runtime", "persistence"]);
    }

    #[tokio::test(start_paused = true)]
    async fn drain_phase_reports_timeout_when_hook_exceeds_grace() {
        let lifecycle = Lifecycle::new();
        lifecycle.on_shutdown(ShutdownPhase::Modules, "hung", || async {
            tokio::time::sleep(Duration::from_secs(60)).await;
        });

        let ok = lifecycle.drain_phase(ShutdownPhase::Modules, Duration::from_secs(1)).await;
        assert!(!ok);
    }
}
