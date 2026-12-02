//! Transactional post-commit hooks and dirty-mask propagation.

pub mod builder;
pub mod hook;

pub use builder::{ConflictCheck, EventTxBuilder, FnConflict, NeverConflict, TxBackend, TxBuilder, TxContext, tx};
pub use hook::{PostCommitHooks, TxHooks};
