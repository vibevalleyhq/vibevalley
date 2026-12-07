//! `v_ward`: domain-agnostic codebase governance engine uniting incremental AST indexing
//! with four orthogonal roles:
//! - `guard` (保安): deterministic boundary, DAG, forbidden-pattern, security, and SSOT gates
//! - `doctor` (医生): numerical LOC/token ledgers, shrink-only watermarks, and hotspot prescriptions
//! - `clean` (保洁): structural clone radar, retired relic sweep, and ephemeral cache GC
//! - `tend` (保姆): incremental task orchestration, `.rmeta` clippy cutoff, doc budgets, and lock tightening

pub mod arch;
pub(crate) mod arch_detectors;
pub mod clean;
pub mod config;
pub mod doctor;
pub mod guard;
mod guard_checks;
pub mod index;
pub(crate) mod obs_detectors;
pub mod scan;
pub mod tend;
pub mod toml_lite;
pub mod ts_guard;
