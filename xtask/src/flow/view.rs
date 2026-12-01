//! A view is a selection of steps from the one graph. `check`, `pr`, `ci`, `gen`, `gen-check` and `fix` are
//! views, not copied lists: a step's command, deps and resources come from its spec whichever view selects it.

use std::collections::BTreeSet;

use clap::ValueEnum;

use super::step::{ALL, Lane, Resource, Stage, StepId};

#[derive(Clone, Copy, Debug, PartialEq, Eq, ValueEnum)]
pub enum View {
    /// The everyday gate: fast scoped checks, `rust-fmt` + scoped `rust-clippy` (no `rust-nextest`), desktop, mobile and docs.
    Check,
    /// Fast scoped PR gate: `check` plus `deadcode`.
    Pr,
    /// Full release gate: every gate step unscoped, full nextest profile (`default`), doctests, sandbox and all audits.
    #[value(name = "release-check")]
    Release,
    /// What CI runs on Linux: no Rust compile and no native pages.
    Ci,
    /// Every generator writes its files.
    Gen,
    /// Every generator checks that its files are current.
    GenCheck,
    /// Apply formatting and lint fixes.
    Fix,
}

impl View {
    pub fn name(self) -> &'static str {
        match self {
            View::Check => "check",
            View::Pr => "pr",
            View::Release => "release-check",
            View::Ci => "ci",
            View::Gen => "gen",
            View::GenCheck => "gen-check",
            View::Fix => "fix",
        }
    }

    fn selects(self, id: StepId) -> bool {
        let spec = id.spec();
        let gate = !matches!(spec.lane, Lane::Fix | Lane::Site) && spec.stage != Stage::Slow && !is_writer(id);
        match self {
            View::Check => is_fast_gate(id),
            View::Pr => is_fast_gate(id) || id == StepId::Deadcode,
            View::Release => gate,
            View::Ci => {
                gate && !id.needs_nsh()
                    && match spec.lane {
                        Lane::Rust | Lane::Mac | Lane::Mobile => false,
                        // The Rust audits run the xtask binary; the contract audit is TS.
                        Lane::Audit => id == StepId::AuditContract,
                        // The sandbox needs the Rust binaries that CI does not build.
                        Lane::Ts if id == StepId::VerifyServerTest => false,
                        _ => spec.resource != Resource::Cargo,
                    }
            }
            View::Gen => is_writer(id),
            View::GenCheck => spec.lane == Lane::Gen && !is_writer(id),
            View::Fix => spec.lane == Lane::Fix,
        }
    }

    /// The arguments a view passes to a parameterized atom.
    pub fn args(self, id: StepId) -> Vec<String> {
        match (self, id) {
            (_, StepId::RustNextest) => vec!["default".to_owned()],
            _ => Vec::new(),
        }
    }

    /// The selected steps plus every step they depend on.
    pub fn steps(self) -> BTreeSet<StepId> {
        let mut out: BTreeSet<StepId> = ALL.iter().copied().filter(|id| self.selects(*id)).collect();
        let mut todo: Vec<StepId> = out.iter().copied().collect();
        while let Some(id) = todo.pop() {
            for dep in id.spec().deps {
                if out.insert(*dep) {
                    todo.push(*dep);
                }
            }
        }
        out
    }
}

/// The generators that write files; the fixes write too but belong to their own view.
fn is_writer(id: StepId) -> bool {
    id.writes() && id.spec().lane != Lane::Fix
}

/// Fast-gate steps: the full gate minus `rust-nextest`, doctests, release binaries, heavy audits, stale-names, and deadcode.
fn is_fast_gate(id: StepId) -> bool {
    let spec = id.spec();
    let gate = !matches!(spec.lane, Lane::Fix | Lane::Site) && spec.stage != Stage::Slow && !is_writer(id);
    gate && !matches!(
        id,
        StepId::RustNextest
            | StepId::RustDoctest
            | StepId::BuildServerFake
            | StepId::BuildCli
            | StepId::VerifyServerTest
            | StepId::AuditRatchets
            | StepId::AuditArch
            | StepId::AuditUml
            | StepId::AuditDepsUi
            | StepId::AuditDepsBudget
            | StepId::AuditRustSsot
            | StepId::DocsStaleNames
            | StepId::Deadcode
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn check_is_subset_of_pr_which_is_subset_of_release() {
        let check = View::Check.steps();
        let pr = View::Pr.steps();
        let release = View::Release.steps();
        assert!(check.is_subset(&pr));
        assert!(pr.is_subset(&release));
        let pr_extra: BTreeSet<_> = pr.difference(&check).copied().collect();
        assert_eq!(pr_extra, [StepId::Deadcode].into_iter().collect());
        let release_extra: BTreeSet<_> = release.difference(&pr).copied().collect();
        let expected_release_extra: BTreeSet<_> = [
            StepId::RustNextest,
            StepId::RustDoctest,
            StepId::BuildServerFake,
            StepId::BuildCli,
            StepId::VerifyServerTest,
            StepId::AuditRatchets,
            StepId::AuditArch,
            StepId::AuditUml,
            StepId::AuditDepsUi,
            StepId::AuditDepsBudget,
            StepId::AuditRustSsot,
            StepId::DocsStaleNames,
        ]
        .into_iter()
        .collect();
        assert_eq!(release_extra, expected_release_extra);
        assert!(!check.contains(&StepId::RustNextest));
        assert!(!pr.contains(&StepId::RustNextest));
        assert!(release.contains(&StepId::RustNextest));
        assert_eq!(View::Release.args(StepId::RustNextest), vec!["default"]);
    }

    #[test]
    fn ci_runs_no_cargo_and_no_native_pages() {
        for id in View::Ci.steps() {
            let spec = id.spec();
            assert_ne!(spec.resource, Resource::Cargo, "{id:?}");
            assert!(!matches!(spec.lane, Lane::Rust | Lane::Mac | Lane::Mobile), "{id:?}");
            assert!(!id.needs_nsh(), "{id:?}");
        }
        assert!(View::Ci.steps().contains(&StepId::AuditContract));
        assert!(!View::Ci.steps().contains(&StepId::BuildServerFake));
        assert!(!View::Check.steps().contains(&StepId::VerifyServerTest));
        assert!(!View::Pr.steps().contains(&StepId::VerifyServerTest));
        assert!(View::Release.steps().contains(&StepId::VerifyServerTest));
    }

    #[test]
    fn gen_writes_and_gen_check_only_checks() {
        // The workbench writer reads the packages' declarations, so gen builds them first; nothing else.
        assert!(View::Gen.steps().iter().all(|id| is_writer(*id) || *id == StepId::PackagesBuild));
        assert!(View::Gen.steps().contains(&StepId::GenWorkbench));
        assert!(View::GenCheck.steps().iter().all(|id| !is_writer(*id)));
        assert!(View::GenCheck.steps().contains(&StepId::GenProtocolCheck));
    }

    #[test]
    fn a_view_pulls_in_the_deps_of_what_it_selects() {
        assert!(View::Fix.steps().contains(&StepId::PackagesBuild));
    }
}
