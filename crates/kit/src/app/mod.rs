//! Declarative application container (`Application`), [`ManagedService`] supervision, and phased shutdown [`Lifecycle`].

mod builder;
mod lifecycle;
mod supervisor;

pub use builder::{Application, ApplicationBuilder};
pub use lifecycle::{BoxFuture, Lifecycle, ServiceProvider, ShutdownPhase};
pub use supervisor::{FnService, ManagedService, ServiceState, ServiceStatus, ServiceSupervisor, ShutdownReport, service};
