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
    ".config/",
    ".cargo/",
    "assets/",
    "apps/mac/ui/fixtures/",
];
/// Paths that are not a crate but change what every Rust test sees.
const RUST_SHARED: &[&str] = &[
    "Cargo.toml",
    "Cargo.lock",
    "rust-toolchain.toml",
    ".config/",
    ".cargo/",
    "assets/",
    "apps/mac/ui/fixtures/",
];
const NODE: &[&str] = &[
    "package.json",
    "pnpm-lock.yaml",
    "pnpm-workspace.yaml",
    "vite.config.ts",
    "tsconfig.json",
    "justfile",
];
const PACKAGES: &[&str] = &["packages/", "crates/protocol/golden/", "apps/mac/ui/"];
const PAGES: &[&str] = &["packages/", "design/", "assets/", "crates/i18n/locales/"];
const MAC: &[&str] = &["apps/mac/ui/"];
const MOBILE: &[&str] = &["apps/mobile/"];
const SITE: &[&str] = &["apps/site/", "assets/"];
const RELEASE: &[&str] = &["scripts/release/"];

impl StepId {
    pub fn inputs(self) -> Inputs {
        use Inputs::{Everything, Paths};
        match self {
            StepId::RustClippy | StepId::RustNextest | StepId::RustDoctest | StepId::RustLoom => Paths(&[RUST]),
            StepId::BuildServerFake | StepId::BuildCli | StepId::AuditDepsBudget => Paths(&[RUST]),
            StepId::VerifyServerTest => Paths(&[RUST, RELEASE, NODE]),
            StepId::PackagesTest => Paths(&[PACKAGES, NODE]),
            StepId::MacNshCheck
            | StepId::MacBuildApp
            | StepId::MacBuildShell
            | StepId::MacTests
            | StepId::MacUiTokens
            | StepId::MacLint
            | StepId::GenWorkbenchCheck => Paths(&[MAC, PAGES, NODE]),
            StepId::MobileNshCheck | StepId::MobileBuild | StepId::MobileTests | StepId::MobileLint => Paths(&[MOBILE, PAGES, NODE]),
            StepId::SiteCheck | StepId::SiteBuild => Paths(&[SITE, NODE]),
            StepId::RustFmt
            | StepId::BuildXtask
            | StepId::AuditBoundaries
            | StepId::AuditRatchets
            | StepId::AuditArch
            | StepId::AuditUml
            | StepId::AuditDepsUi
            | StepId::AuditRustSsot
            | StepId::AuditContract
            | StepId::Deadcode
            | StepId::GenProtocolCheck
            | StepId::GenCapabilitiesCheck
            | StepId::GenPrimitivesCheck
            | StepId::GenIconsCheck
            | StepId::GenRichCheck
            | StepId::GenTokensCheck
            | StepId::GenI18nCheck
            | StepId::GenProtocol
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
            | StepId::PackagesBuild
            | StepId::PackagesBuiltTypes
            | StepId::TsCheck
            | StepId::ScriptsTest
            | StepId::DocsSkills
            | StepId::DocsLinks
            | StepId::DocsStaleNames
            | StepId::DocsGlossary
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

/// The nextest filterset for a change: the changed crates and every crate that depends on them, or all tests when
/// the change reaches every crate (Cargo config, the toolchain, files the tests read outside the crates).
pub fn nextest_filter(root: &Path, changed: &[String]) -> Result<String, String> {
    if changed.iter().any(|f| RUST_SHARED.iter().any(|p| covers(p, f))) {
        return Ok("all()".to_owned());
    }
    let raw = changed::run_capture("cargo", &["metadata", "--no-deps", "--format-version", "1"], root)?;
    let metadata: changed::CargoMetadata = serde_json::from_str(&raw).map_err(|e| format!("flow: cannot read cargo metadata: {e}"))?;
    let result = changed::parse_changed_packages(&metadata, changed, &root.to_string_lossy());
    if result.all || result.packages.is_empty() {
        return Ok("all()".to_owned());
    }
    Ok(result.packages.iter().map(|p| format!("package({p})")).collect::<Vec<_>>().join(" | "))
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
        assert_eq!(reason(StepId::MacTests, &change), None);
        assert_eq!(reason(StepId::MobileTests, &change), None);
    }

    #[test]
    fn a_docs_change_runs_only_what_reads_everything() {
        let change = files(&["docs/subsystems/core.md"]);
        assert_eq!(reason(StepId::RustNextest, &change), None);
        assert_eq!(reason(StepId::MacTests, &change), None);
        assert!(reason(StepId::DocsLinks, &change).is_some());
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
