//! Synchronization primitive shim delegating to [`v_core::sync::loom`].

#![allow(unused_imports)]
#![allow(clippy::disallowed_types, reason = "loom concurrency model shim")]

pub(crate) use v_core::sync::loom::{Arc, AtomicBool, AtomicU8, AtomicU64, Condvar, Mutex, Ordering};
