//! In-process strongly typed domain event dispatcher (`Event`, `EventBus`, `CommitEvents`).

mod bus;
mod commit;

pub use bus::{Event, EventBus};
pub use commit::CommitEvents;
