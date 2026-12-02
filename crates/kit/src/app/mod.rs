//! Declarative application container (`Application`) and phased shutdown [`Lifecycle`].

mod builder;
mod lifecycle;

pub use builder::{Application, ApplicationBuilder};
pub use lifecycle::{BoxFuture, Lifecycle, ServiceProvider, ShutdownPhase};
