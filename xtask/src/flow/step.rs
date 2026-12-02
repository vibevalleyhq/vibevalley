//! The steps the flow composes. A step is one justfile atom plus where it runs: stage, lane, what it waits for and
//! which shared resources it holds. The command line itself lives only in the justfile.

use serde::Serialize;

#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash, PartialOrd, Ord, Serialize)]
pub enum StepId {
    RustFmt,
    BuildXtask,
    BuildServerFake,
    BuildCli,
    AuditAst,
    AuditBoundaries,
    AuditRatchets,
    AuditArch,
    AuditUml,
    AuditDepsUi,
    AuditDepsBudget,
    AuditRustSsot,
    AuditContract,
    Deadcode,
    GenProtocolCheck,
    GenWorkbenchCheck,
    GenCapabilitiesCheck,
    GenPrimitivesCheck,
    GenIconsCheck,
    GenRichCheck,
    GenTokensCheck,
    GenI18nCheck,
    GenProtocol,
    GenCapabilities,
    GenPrimitives,
    GenIcons,
    GenRich,
    GenTokens,
    GenI18n,
    GenGoldens,
    GenScenarios,
    GenWorkbench,
    GenFixturesFmt,
    PackagesBuild,
    PackagesBuiltTypes,
    PackagesTest,
    TsCheck,
    ScriptsTest,
    VerifyServerTest,
    DocsSkills,
    DocsLinks,
    DocsStaleNames,
    DocsGlossary,
    RustClippy,
    RustTests,
    RustDoctest,
    RustLoom,
    MacNshCheck,
    MacBuildApp,
    MacBuildShell,
    MacTests,
    MacUiTokens,
    MacLint,
    MobileNshCheck,
    MobileBuild,
    MobileTests,
    MobileLint,
    SiteCheck,
    SiteBuild,
    FixRust,
    FixTs,
}

/// Stages run in order: a later stage starts only when every selected step of the earlier one passed, so a
/// formatting or lint error fails before any Rust test compiles.
#[derive(Clone, Copy, Debug, PartialEq, Eq, PartialOrd, Ord, Serialize)]
pub enum Stage {
    Static,
    Lanes,
    Slow,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, PartialOrd, Ord, Serialize)]
#[serde(rename_all = "kebab-case")]
pub enum Lane {
    Rust,
    Audit,
    Gen,
    Ts,
    Mac,
    Mobile,
    Docs,
    Site,
    Fix,
}

impl Lane {
    pub fn name(self) -> &'static str {
        match self {
            Lane::Rust => "rust",
            Lane::Audit => "audit",
            Lane::Gen => "gen",
            Lane::Ts => "ts",
            Lane::Mac => "mac",
            Lane::Mobile => "mobile",
            Lane::Docs => "docs",
            Lane::Site => "site",
            Lane::Fix => "fix",
        }
    }
}

/// What a step holds while it runs. `Cargo` is one token: AGENTS.md allows one Cargo process on the lock at a
/// time. `Heavy` steps share a few CPU tokens so two test suites do not starve each other into timeouts.
#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize)]
#[serde(rename_all = "kebab-case")]
pub enum Resource {
    Light,
    Cargo,
    Heavy,
}

pub struct StepSpec {
    pub recipe: &'static str,
    pub stage: Stage,
    pub lane: Lane,
    pub resource: Resource,
    pub deps: &'static [StepId],
}

const fn spec(recipe: &'static str, stage: Stage, lane: Lane, resource: Resource, deps: &'static [StepId]) -> StepSpec {
    StepSpec {
        recipe,
        stage,
        lane,
        resource,
        deps,
    }
}

use Lane as L;
use Resource as R;
use Stage as S;
use StepId as I;

pub const ALL: &[StepId] = &[
    I::RustFmt,
    I::BuildXtask,
    I::BuildServerFake,
    I::BuildCli,
    I::AuditAst,
    I::AuditBoundaries,
    I::AuditRatchets,
    I::AuditArch,
    I::AuditUml,
    I::AuditDepsUi,
    I::AuditDepsBudget,
    I::AuditRustSsot,
    I::AuditContract,
    I::Deadcode,
    I::GenProtocolCheck,
    I::GenWorkbenchCheck,
    I::GenCapabilitiesCheck,
    I::GenPrimitivesCheck,
    I::GenIconsCheck,
    I::GenRichCheck,
    I::GenTokensCheck,
    I::GenI18nCheck,
    I::GenProtocol,
    I::GenCapabilities,
    I::GenPrimitives,
    I::GenIcons,
    I::GenRich,
    I::GenTokens,
    I::GenI18n,
    I::GenGoldens,
    I::GenScenarios,
    I::GenWorkbench,
    I::GenFixturesFmt,
    I::PackagesBuild,
    I::PackagesBuiltTypes,
    I::PackagesTest,
    I::TsCheck,
    I::ScriptsTest,
    I::VerifyServerTest,
    I::DocsSkills,
    I::DocsLinks,
    I::DocsStaleNames,
    I::DocsGlossary,
    I::RustClippy,
    I::RustTests,
    I::RustDoctest,
    I::RustLoom,
    I::MacNshCheck,
    I::MacBuildApp,
    I::MacBuildShell,
    I::MacTests,
    I::MacUiTokens,
    I::MacLint,
    I::MobileNshCheck,
    I::MobileBuild,
    I::MobileTests,
    I::MobileLint,
    I::SiteCheck,
    I::SiteBuild,
    I::FixRust,
    I::FixTs,
];

impl StepId {
    pub fn spec(self) -> StepSpec {
        match self {
            I::RustFmt => spec("rust-fmt", S::Static, L::Rust, R::Light, &[]),
            I::BuildServerFake => spec("build-server-fake", S::Lanes, L::Rust, R::Cargo, &[]),
            I::BuildCli => spec("build-cli", S::Lanes, L::Rust, R::Cargo, &[]),
            I::BuildXtask => spec("build-xtask", S::Static, L::Audit, R::Cargo, &[]),
            I::AuditAst => spec("audit-ast", S::Static, L::Audit, R::Light, &[]),
            I::AuditBoundaries => spec("audit-boundaries", S::Static, L::Audit, R::Light, &[I::BuildXtask]),
            I::AuditRatchets => spec("audit-ratchets", S::Static, L::Audit, R::Light, &[I::BuildXtask]),
            I::AuditArch => spec("audit-arch", S::Static, L::Audit, R::Light, &[I::BuildXtask]),
            I::AuditUml => spec("audit-uml", S::Static, L::Audit, R::Light, &[I::BuildXtask]),
            I::AuditDepsUi => spec("audit-deps-ui", S::Static, L::Audit, R::Light, &[I::BuildXtask]),
            // cargo tree reads the lockfile and registry index, so it takes the Cargo slot.
            I::AuditDepsBudget => spec("audit-deps-budget", S::Static, L::Audit, R::Cargo, &[I::BuildXtask]),
            I::AuditRustSsot => spec("audit-rust-ssot", S::Static, L::Audit, R::Light, &[I::BuildXtask]),
            I::AuditContract => spec("audit-contract", S::Static, L::Audit, R::Light, &[]),
            I::Deadcode => spec("deadcode", S::Lanes, L::Ts, R::Light, &[I::PackagesBuild]),
            I::GenProtocolCheck => spec("gen-protocol-check", S::Static, L::Gen, R::Cargo, &[]),
            I::GenWorkbenchCheck => spec("gen-workbench-check", S::Static, L::Gen, R::Light, &[I::PackagesBuild]),
            I::GenCapabilitiesCheck => spec("gen-capabilities-check", S::Static, L::Gen, R::Light, &[]),
            I::GenPrimitivesCheck => spec("gen-primitives-check", S::Static, L::Gen, R::Light, &[]),
            I::GenIconsCheck => spec("gen-icons-check", S::Static, L::Gen, R::Light, &[]),
            I::GenRichCheck => spec("gen-rich-check", S::Static, L::Gen, R::Cargo, &[]),
            I::GenTokensCheck => spec("gen-tokens-check", S::Static, L::Gen, R::Light, &[]),
            I::GenI18nCheck => spec("gen-i18n-check", S::Static, L::Gen, R::Light, &[]),
            I::GenProtocol => spec("gen-protocol", S::Static, L::Gen, R::Cargo, &[]),
            // capabilities reads the endpoint table that gen-protocol writes.
            I::GenCapabilities => spec("gen-capabilities", S::Static, L::Gen, R::Light, &[I::GenProtocol]),
            I::GenPrimitives => spec("gen-primitives", S::Static, L::Gen, R::Light, &[]),
            I::GenIcons => spec("gen-icons", S::Static, L::Gen, R::Light, &[]),
            I::GenRich => spec("gen-rich", S::Static, L::Gen, R::Cargo, &[]),
            I::GenTokens => spec("gen-tokens", S::Static, L::Gen, R::Light, &[]),
            I::GenI18n => spec("gen-i18n", S::Static, L::Gen, R::Light, &[]),
            I::GenGoldens => spec("gen-goldens", S::Static, L::Gen, R::Cargo, &[]),
            I::GenScenarios => spec("gen-scenarios", S::Static, L::Gen, R::Cargo, &[]),
            // The workbench fixtures are written from TS that reads the generated contract, catalogs and scenarios.
            I::GenWorkbench => spec(
                "gen-workbench",
                S::Static,
                L::Gen,
                R::Light,
                &[I::PackagesBuild, I::GenProtocol, I::GenI18n, I::GenScenarios],
            ),
            I::GenFixturesFmt => spec("gen-fixtures-fmt", S::Static, L::Gen, R::Light, &[I::GenScenarios, I::GenWorkbench]),
            I::PackagesBuild => spec("packages-build", S::Static, L::Ts, R::Light, &[]),
            I::PackagesBuiltTypes => spec("packages-built-types", S::Static, L::Ts, R::Light, &[I::PackagesBuild]),
            I::PackagesTest => spec("packages-test", S::Lanes, L::Ts, R::Light, &[I::PackagesBuild]),
            // vp check reads workspace packages through the declarations packages-build writes.
            I::TsCheck => spec("ts-check", S::Static, L::Ts, R::Light, &[I::PackagesBuild]),
            I::VerifyServerTest => spec("verify-server-test", S::Lanes, L::Ts, R::Heavy, &[I::BuildServerFake, I::BuildCli]),
            I::ScriptsTest => spec("scripts-test", S::Lanes, L::Ts, R::Heavy, &[I::PackagesBuild]),
            I::DocsSkills => spec("docs-skills", S::Static, L::Docs, R::Light, &[]),
            I::DocsLinks => spec("docs-links", S::Static, L::Docs, R::Light, &[]),
            I::DocsStaleNames => spec("docs-stale-names", S::Static, L::Docs, R::Light, &[]),
            I::DocsGlossary => spec("docs-glossary", S::Static, L::Docs, R::Light, &[]),
            I::RustClippy => spec("rust-clippy", S::Lanes, L::Rust, R::Cargo, &[]),
            // After clippy, so a lint error fails before the test build starts.
            I::RustTests => spec("rust-tests", S::Lanes, L::Rust, R::Cargo, &[I::RustClippy]),
            I::RustDoctest => spec("rust-doctest", S::Lanes, L::Rust, R::Cargo, &[I::RustTests]),
            I::RustLoom => spec("rust-loom", S::Slow, L::Rust, R::Cargo, &[]),
            I::MacNshCheck => spec("mac-nsh-check", S::Lanes, L::Mac, R::Light, &[I::PackagesBuild]),
            I::MacBuildApp => spec("mac-build-app", S::Lanes, L::Mac, R::Light, &[I::MacNshCheck]),
            I::MacBuildShell => spec("mac-build-shell", S::Lanes, L::Mac, R::Light, &[I::MacNshCheck]),
            I::MacTests => spec("mac-tests", S::Lanes, L::Mac, R::Heavy, &[I::MacNshCheck]),
            I::MacUiTokens => spec("mac-ui-tokens", S::Lanes, L::Mac, R::Light, &[I::MacBuildApp, I::MacBuildShell]),
            I::MacLint => spec("mac-lint", S::Lanes, L::Mac, R::Light, &[I::MacNshCheck]),
            I::MobileNshCheck => spec("mobile-nsh-check", S::Lanes, L::Mobile, R::Light, &[I::PackagesBuild]),
            I::MobileBuild => spec("mobile-build", S::Lanes, L::Mobile, R::Light, &[I::MobileNshCheck]),
            I::MobileTests => spec("mobile-tests", S::Lanes, L::Mobile, R::Heavy, &[I::MobileBuild]),
            I::MobileLint => spec("mobile-lint", S::Lanes, L::Mobile, R::Light, &[I::MobileBuild]),
            I::SiteCheck => spec("site-check", S::Lanes, L::Site, R::Light, &[]),
            I::SiteBuild => spec("site-build", S::Lanes, L::Site, R::Light, &[I::SiteCheck]),
            I::FixRust => spec("fix-rust", S::Static, L::Fix, R::Light, &[]),
            I::FixTs => spec("fix-ts", S::Static, L::Fix, R::Light, &[I::PackagesBuild]),
        }
    }

    /// Steps that write files (the generators, the fixes): never reused from an earlier run.
    pub fn writes(self) -> bool {
        matches!(
            self,
            I::GenProtocol
                | I::GenCapabilities
                | I::GenPrimitives
                | I::GenIcons
                | I::GenRich
                | I::GenTokens
                | I::GenI18n
                | I::GenGoldens
                | I::GenScenarios
                | I::GenWorkbench
                | I::GenFixturesFmt
                | I::FixRust
                | I::FixTs
        )
    }

    /// Steps that run the nsh test runner, which a worktree installs with `just nsh-install` and CI does not have.
    pub fn needs_nsh(self) -> bool {
        matches!(self.spec().lane, Lane::Mac | Lane::Mobile) || matches!(self, I::GenWorkbench | I::GenWorkbenchCheck)
    }

    pub fn recipe(self) -> &'static str {
        self.spec().recipe
    }

    pub fn from_recipe(recipe: &str) -> Option<StepId> {
        ALL.iter().copied().find(|id| id.recipe() == recipe)
    }
}
