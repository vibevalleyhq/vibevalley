//! What each step reads. One table answers both questions the flow asks of a change: does `just check` need this
//! step (scoping), and did anything the step reads change since it last passed (resume). A step that reads little
//! and runs in seconds reads `Everything`, so it can never be wrongly skipped.

use std::collections::{BTreeMap, BTreeSet};
use std::hash::{Hash, Hasher};
use std::path::Path;
use std::process::Command;

use super::step::StepId;
use crate::changed;

/// A path prefix ending in `/` covers a directory; anything else is one file.
type Paths = &'static [&'static [&'static str]];

pub enum Inputs {
    Everything,
    Paths(Paths),
}

/// What Rust builds and tests read: the crates, the toolchain and Cargo config, and the files the tests open
/// outside the crates (`assets/`, the page fixtures that `vibevalley-core` checks).
const RUST: &[&str] = &[
    "crates/",
    "apps/mac/src/",
    "apps/mac/crates/",
    "apps/mac/build.rs",
    "apps/mac/Cargo.toml",
    "xtask/",
    "Cargo.toml",
    "Cargo.lock",
    "rust-toolchain.toml",
    ".cargo/",
    "assets/",
    "apps/mac/ui/fixtures/",
];
/// Paths that are not a crate but change what every Rust test sees.
const RUST_SHARED: &[&str] = &["Cargo.toml", "Cargo.lock", "rust-toolchain.toml", ".cargo/", "assets/", "apps/mac/ui/fixtures/"];
const NODE: &[&str] = &[
    "package.json",
    "pnpm-lock.yaml",
    "pnpm-workspace.yaml",
    "vite.config.ts",
    "tsconfig.json",
    "tsconfig.base.json",
];
const XTASK: &[&str] = &["xtask/", "Cargo.toml", "Cargo.lock", "rust-toolchain.toml", ".cargo/"];
const PACKAGES: &[&str] = &["packages/", "crates/protocol/golden/", "apps/mac/ui/"];
const PAGES: &[&str] = &["packages/", "design/", "assets/", "crates/i18n/locales/"];
const MAC: &[&str] = &["apps/mac/ui/"];
const MOBILE: &[&str] = &["apps/mobile/"];
const SITE: &[&str] = &["apps/site/", "assets/"];
const RELEASE: &[&str] = &["scripts/release/"];
const TS_WORKSPACES: &[&str] = &["scripts/", "packages/", "apps/mac/ui/", "apps/mobile/", "apps/site/"];
const SCRIPTS_TEST: &[&str] = &[
    "scripts/",
    "packages/",
    "design/",
    "docs/style/code.md",
    "crates/protocol/src/contract/note.rs",
    "crates/server/assets/",
    "apps/mac/ui/nsh.json",
    "apps/mac/ui/design/theme.json",
    "apps/mobile/nsh.json",
    "apps/mobile/design/theme.json",
    "apps/site/src/ui/global.css",
];
const AUDIT_RUST_CODE: &[&str] = &[
    "crates/",
    "apps/mac/src/",
    "apps/mac/crates/",
    "apps/mac/Cargo.toml",
    "xtask/",
    "Cargo.toml",
    "Cargo.lock",
];
const AUDIT_SSOT_RUST: &[&str] = &[
    "crates/",
    "apps/mac/",
    "apps/mobile/",
    "packages/i18n/src/catalogs.ts",
    "packages/protocol/src/client.ts",
    "scripts/",
    "xtask/",
];
const AUDIT_CONTRACT: &[&str] = &[
    "apps/mac/ui/",
    "apps/mobile/src/",
    "packages/protocol/",
    "scripts/audit/ssot.ts",
    "scripts/gen/api-client.ts",
];
const DEADCODE: &[&str] = &["knip.ts", "scripts/", "packages/", "apps/mac/ui/", "apps/mobile/", "apps/site/"];
const GEN_PROTOCOL: &[&str] = &[
    "crates/protocol/",
    "packages/protocol/",
    "xtask/src/main.rs",
    "Cargo.toml",
    "Cargo.lock",
    "rust-toolchain.toml",
];
const GEN_CAPABILITIES: &[&str] = &[
    "scripts/gen/capabilities.ts",
    "scripts/gen/capabilities-zh.json",
    "packages/protocol/src/api.ts",
    "docs/reference/capabilities.md",
];
const GEN_PRIMITIVES: &[&str] = &[
    "scripts/gen/primitives.ts",
    "packages/protocol/src/ui/",
    "apps/mac/ui/infra/",
    "docs/reference/primitives.md",
];
const GEN_ICONS: &[&str] = &[
    "scripts/gen/icons.ts",
    "crates/rich/src/icon.rs",
    "apps/mac/ui/design/icons.ts",
    "apps/mac/ui/design/iconPaths.gen.ts",
    "apps/mobile/design/",
];
const GEN_RICH: &[&str] = &[
    "crates/rich/",
    "scripts/gen/rich.ts",
    "apps/mac/ui/infra/rich.gen.ts",
    "xtask/src/main.rs",
    "Cargo.toml",
    "Cargo.lock",
];
const GEN_TOKENS: &[&str] = &[
    "scripts/gen/tokens.ts",
    "design/tokens.json",
    "apps/mac/ui/design/theme.json",
    "apps/mac/ui/nsh.json",
    "apps/mac/src/theme_tokens.rs",
    "apps/site/src/ui/global.css",
    "apps/mobile/nsh.json",
    "apps/mobile/design/theme.json",
];
const GEN_I18N: &[&str] = &[
    "scripts/gen/i18n.ts",
    "scripts/gen/i18n-uses.ts",
    "crates/i18n/",
    "packages/i18n/",
    "docs/README.md",
    "apps/mac/ui/",
    "apps/mobile/",
    "packages/protocol/",
];
const DOCS_SKILLS: &[&str] = &[".agents/skills/", ".claude/", "scripts/docs/skills.ts"];
const DOCS_LINKS: &[&str] = &["docs/", "AGENTS.md", "README.md", ".agents/", "scripts/docs/doc-links.ts"];
const DOCS_GLOSSARY: &[&str] = &["docs/README.md", "crates/i18n/", "scripts/docs/glossary.ts"];

impl StepId {
    pub fn inputs(self) -> Inputs {
        use Inputs::{Everything, Paths};
        match self {
            StepId::RustFmt | StepId::RustClippy | StepId::RustDoctest | StepId::RustLoom => Paths(&[RUST]),
            StepId::RustNextest => Paths(&[RUST, &[".config/nextest.toml"]]),
            StepId::BuildXtask => Paths(&[XTASK]),
            StepId::BuildServerFake | StepId::BuildCli | StepId::AuditDepsBudget => Paths(&[RUST]),
            StepId::VerifyServerTest => Paths(&[RUST, RELEASE, NODE]),
            StepId::AuditBoundaries | StepId::AuditRatchets | StepId::AuditArch => Paths(&[AUDIT_RUST_CODE]),
            StepId::AuditUml => Paths(&[AUDIT_RUST_CODE, MAC, &["packages/"]]),
            StepId::AuditDepsUi => Paths(&[MAC, &["xtask/"]]),
            StepId::AuditRustSsot => Paths(&[AUDIT_SSOT_RUST]),
            StepId::AuditContract => Paths(&[AUDIT_CONTRACT, NODE]),
            StepId::Deadcode => Paths(&[DEADCODE, NODE]),
            StepId::GenProtocolCheck => Paths(&[GEN_PROTOCOL]),
            StepId::GenCapabilitiesCheck => Paths(&[GEN_CAPABILITIES, NODE]),
            StepId::GenPrimitivesCheck => Paths(&[GEN_PRIMITIVES, NODE]),
            StepId::GenIconsCheck => Paths(&[GEN_ICONS, NODE]),
            StepId::GenRichCheck => Paths(&[GEN_RICH, NODE]),
            StepId::GenTokensCheck => Paths(&[GEN_TOKENS, NODE]),
            StepId::GenI18nCheck => Paths(&[GEN_I18N, NODE]),
            StepId::PackagesBuild | StepId::PackagesBuiltTypes => Paths(&[&["packages/", "scripts/audit/built-types.ts"], NODE]),
            StepId::PackagesTest => Paths(&[PACKAGES, NODE]),
            StepId::TsCheck => Paths(&[TS_WORKSPACES, NODE]),
            StepId::ScriptsTest => Paths(&[SCRIPTS_TEST, NODE]),
            StepId::MacNshCheck
            | StepId::MacBuildApp
            | StepId::MacBuildShell
            | StepId::MacTests
            | StepId::MacUiTokens
            | StepId::MacLint
            | StepId::GenWorkbenchCheck => Paths(&[MAC, PAGES, NODE]),
            StepId::MobileNshCheck | StepId::MobileBuild | StepId::MobileTests | StepId::MobileLint => Paths(&[MOBILE, PAGES, NODE]),
            StepId::SiteCheck | StepId::SiteBuild => Paths(&[SITE, NODE]),
            StepId::DocsSkills => Paths(&[DOCS_SKILLS, NODE]),
            StepId::DocsLinks => Paths(&[DOCS_LINKS, NODE]),
            StepId::DocsGlossary => Paths(&[DOCS_GLOSSARY, NODE]),
            StepId::GenProtocol
            | StepId::GenCapabilities
            | StepId::GenPrimitives
            | StepId::GenIcons
            | StepId::GenRich
            | StepId::GenTokens
            | StepId::GenI18n
            | StepId::GenGoldens
            | StepId::GenScenarios
            | StepId::GenWorkbench
            | StepId::GenFixturesFmt
            | StepId::DocsStaleNames
            | StepId::FixRust
            | StepId::FixTs => Everything,
        }
    }
}

fn covers(prefix: &str, file: &str) -> bool {
    if prefix.ends_with('/') { file.starts_with(prefix) } else { file == prefix }
}

/// The first changed file a step reads, which is why `just check` runs it; `None` when the change does not touch it.
pub fn reason(id: StepId, changed: &[String]) -> Option<String> {
    match id.inputs() {
        Inputs::Everything => Some("runs on every change".to_owned()),
        Inputs::Paths(groups) => changed
            .iter()
            .find(|f| groups.iter().flat_map(|g| g.iter()).any(|p| covers(p, f)))
            .map(|f| format!("{f} changed")),
    }
}

/// Files changed since `base` (committed on this branch, staged, unstaged, or untracked).
pub fn changed_files(root: &Path, base: &str) -> Result<Vec<String>, String> {
    changed::collect_changed_files(root, base)
}

/// The changed workspace crates and their transitive reverse dependents, or `all: true` when a shared file
/// (Cargo config, the toolchain, files the tests read outside the crates) changed.
pub fn changed_rust_packages(root: &Path, changed: &[String]) -> Result<changed::ChangedPackagesResult, String> {
    if changed.iter().any(|f| RUST_SHARED.iter().any(|p| covers(p, f))) {
        return Ok(changed::ChangedPackagesResult {
            all: true,
            packages: Vec::new(),
        });
    }
    let raw = changed::run_capture("cargo", &["metadata", "--no-deps", "--format-version", "1"], root)?;
    let metadata: changed::CargoMetadata = serde_json::from_str(&raw).map_err(|e| format!("flow: cannot read cargo metadata: {e}"))?;
    Ok(changed::parse_changed_packages(&metadata, changed, &root.to_string_lossy()))
}

/// The nextest filterset for a resolved `ChangedPackagesResult`.
pub fn nextest_filter_from(result: &changed::ChangedPackagesResult) -> String {
    if result.all || result.packages.is_empty() {
        return "all()".to_owned();
    }
    result.packages.iter().map(|p| format!("package({p})")).collect::<Vec<_>>().join(" | ")
}

/// A fingerprint of what a step reads as it is on disk now: each file's path and git blob id, with the ids of files
/// that differ from the index or are untracked taken from the working tree (`git hash-object`). A file hashes the
/// same before and after it is committed, so committing alone does not make a step run again.
pub fn fingerprint(root: &Path, inputs: &Inputs) -> Result<u64, String> {
    let specs: Vec<&str> = match inputs {
        Inputs::Everything => Vec::new(),
        Inputs::Paths(groups) => groups.iter().flat_map(|g| g.iter().copied()).collect::<BTreeSet<_>>().into_iter().collect(),
    };
    let git = |args: &[&str]| -> Result<String, String> {
        let mut all: Vec<&str> = args.to_vec();
        if !specs.is_empty() {
            all.push("--");
            all.extend(&specs);
        }
        let out = Command::new("git")
            .args(&all)
            .current_dir(root)
            .output()
            .map_err(|e| format!("flow: git: {e}"))?;
        if !out.status.success() {
            return Err(format!("flow: git {} failed: {}", args.join(" "), String::from_utf8_lossy(&out.stderr)));
        }
        Ok(String::from_utf8_lossy(&out.stdout).into_owned())
    };
    // `-z` keeps paths raw, so `git hash-object` reads the same names back.
    let mut blobs: BTreeMap<String, String> = BTreeMap::new();
    for entry in git(&["ls-files", "--stage", "-z"])?.split('\0').filter(|e| !e.is_empty()) {
        let (meta, path) = entry.split_once('\t').ok_or_else(|| format!("flow: unexpected git ls-files line {entry:?}"))?;
        let blob = meta.split(' ').nth(1).unwrap_or_default();
        blobs.insert(path.to_owned(), blob.to_owned());
    }
    let dirty = git(&["diff", "--name-only", "-z"])? + &git(&["ls-files", "--others", "--exclude-standard", "-z"])?;
    let dirty: Vec<&str> = dirty.split('\0').filter(|p| !p.is_empty()).collect();
    let (present, deleted): (Vec<&str>, Vec<&str>) = dirty.iter().partition(|p| root.join(p).is_file());
    for path in deleted {
        blobs.remove(path);
    }
    if !present.is_empty() {
        let out = Command::new("git")
            .args(["hash-object", "--"])
            .args(&present)
            .current_dir(root)
            .output()
            .map_err(|e| format!("flow: git hash-object: {e}"))?;
        if !out.status.success() {
            return Err(format!("flow: git hash-object failed: {}", String::from_utf8_lossy(&out.stderr)));
        }
        for (path, blob) in present.iter().zip(String::from_utf8_lossy(&out.stdout).lines()) {
            blobs.insert((*path).to_owned(), blob.to_owned());
        }
    }
    let mut hasher = std::collections::hash_map::DefaultHasher::new();
    blobs.hash(&mut hasher);
    Ok(hasher.finish())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn files(list: &[&str]) -> Vec<String> {
        list.iter().map(|s| (*s).to_owned()).collect()
    }

    #[test]
    fn a_rust_change_runs_rust_and_not_the_pages() {
        let change = files(&["crates/core/src/status.rs"]);
        assert_eq!(reason(StepId::RustNextest, &change).as_deref(), Some("crates/core/src/status.rs changed"));
        assert!(reason(StepId::RustFmt, &change).is_some());
        assert!(reason(StepId::RustClippy, &change).is_some());
        assert!(reason(StepId::AuditBoundaries, &change).is_some());
        assert_eq!(reason(StepId::MacTests, &change), None);
        assert_eq!(reason(StepId::MobileTests, &change), None);
        assert_eq!(reason(StepId::TsCheck, &change), None);
        assert_eq!(reason(StepId::ScriptsTest, &change), None);
        assert_eq!(reason(StepId::Deadcode, &change), None);
        assert_eq!(reason(StepId::DocsLinks, &change), None);
    }

    #[test]
    fn a_mac_ui_change_skips_rust_mobile_and_docs() {
        let change = files(&["apps/mac/ui/features/issue/IssuePage.tsx"]);
        assert!(reason(StepId::MacTests, &change).is_some());
        assert!(reason(StepId::TsCheck, &change).is_some());
        assert!(reason(StepId::Deadcode, &change).is_some());
        assert_eq!(reason(StepId::RustNextest, &change), None);
        assert_eq!(reason(StepId::RustClippy, &change), None);
        assert_eq!(reason(StepId::RustFmt, &change), None);
        assert_eq!(reason(StepId::MobileTests, &change), None);
        assert_eq!(reason(StepId::ScriptsTest, &change), None);
        assert_eq!(reason(StepId::DocsLinks, &change), None);
    }

    #[test]
    fn flow_and_justfile_edits_do_not_trigger_generators_or_pages() {
        let flow_change = files(&["xtask/src/flow/mod.rs"]);
        assert_eq!(reason(StepId::GenProtocolCheck, &flow_change), None);
        assert_eq!(reason(StepId::GenRichCheck, &flow_change), None);
        assert_eq!(reason(StepId::MacTests, &flow_change), None);
        assert_eq!(reason(StepId::MobileTests, &flow_change), None);

        let just_change = files(&["justfile"]);
        assert_eq!(reason(StepId::GenProtocolCheck, &just_change), None);
        assert_eq!(reason(StepId::GenRichCheck, &just_change), None);
        assert_eq!(reason(StepId::MacTests, &just_change), None);
        assert_eq!(reason(StepId::MobileTests, &just_change), None);
        assert_eq!(reason(StepId::PackagesBuild, &just_change), None);

        let release_script_change = files(&["scripts/release/build.ts", "scripts/release/release.ts"]);
        assert!(reason(StepId::TsCheck, &release_script_change).is_some());
        assert!(reason(StepId::ScriptsTest, &release_script_change).is_some());
        assert_eq!(reason(StepId::MacTests, &release_script_change), None);
        assert_eq!(reason(StepId::MobileTests, &release_script_change), None);
        assert_eq!(reason(StepId::RustClippy, &release_script_change), None);
        assert_eq!(reason(StepId::RustNextest, &release_script_change), None);
    }

    #[test]
    fn a_docs_change_runs_only_docs_and_everything_steps() {
        let change = files(&["docs/subsystems/core.md"]);
        assert_eq!(reason(StepId::RustNextest, &change), None);
        assert_eq!(reason(StepId::RustClippy, &change), None);
        assert_eq!(reason(StepId::MacTests, &change), None);
        assert_eq!(reason(StepId::MobileTests, &change), None);
        assert_eq!(reason(StepId::TsCheck, &change), None);
        assert_eq!(reason(StepId::ScriptsTest, &change), None);
        assert!(reason(StepId::DocsLinks, &change).is_some());
        assert!(reason(StepId::DocsStaleNames, &change).is_some());
    }

    #[test]
    fn page_fixtures_are_read_by_rust_tests_too() {
        let change = files(&["apps/mac/ui/fixtures/workbench/state.json"]);
        assert!(reason(StepId::RustNextest, &change).is_some());
        assert!(reason(StepId::MacTests, &change).is_some());
    }

    #[test]
    fn committing_unchanged_files_keeps_the_fingerprint_and_an_edit_changes_it() {
        let dir = std::env::temp_dir().join(format!("flow-fingerprint-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&dir);
        std::fs::create_dir_all(&dir).unwrap();
        let git = |args: &[&str]| {
            let ok = Command::new("git")
                .args(["-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"])
                .args(args)
                .current_dir(&dir)
                .output()
                .unwrap()
                .status
                .success();
            assert!(ok, "git {args:?}");
        };
        git(&["init", "-q"]);
        std::fs::write(dir.join("a.txt"), "one").unwrap();
        git(&["add", "a.txt"]);
        git(&["commit", "-q", "--no-verify", "-m", "a"]);
        std::fs::write(dir.join("a.txt"), "two").unwrap();
        std::fs::write(dir.join("b.txt"), "new").unwrap();
        let dirty = fingerprint(&dir, &Inputs::Everything).unwrap();

        git(&["add", "-A"]);
        git(&["commit", "-q", "--no-verify", "-m", "b"]);
        assert_eq!(fingerprint(&dir, &Inputs::Everything).unwrap(), dirty);

        std::fs::write(dir.join("b.txt"), "edited").unwrap();
        assert_ne!(fingerprint(&dir, &Inputs::Everything).unwrap(), dirty);
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn a_file_prefix_does_not_cover_a_longer_name() {
        assert!(covers("Cargo.toml", "Cargo.toml"));
        assert!(!covers("Cargo.toml", "crates/x/Cargo.toml"));
        assert!(covers("crates/", "crates/x/Cargo.toml"));
    }
}
