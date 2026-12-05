//! Domain-agnostic transactional outbox primitives (`OutboxStore`, `OutboxDispatcher`,
//! `MemoryOutbox`, `SqlOutbox`, dead-letter DTOs, retry policy, and conformance tests).

pub mod dead_letter;
pub mod dispatcher;
pub mod memory;
mod store;

pub use dead_letter::{DeadLetterSummary, OutboxDeadLetter};
pub use dispatcher::{DEFAULT_OUTBOX_LEASE_MS, OutboxDelivery, OutboxDispatcher, OutboxDispatcherConfig};
pub use memory::MemoryOutbox;
pub use store::*;

#[cfg(test)]
mod conformance_tests {
    use super::*;

    #[tokio::test]
    async fn memory_outbox_satisfies_conformance_contract() {
        let store = MemoryOutbox::new();
        assert_outbox_conformance(&store).await;
    }
}
