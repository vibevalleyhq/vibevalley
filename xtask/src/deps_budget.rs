//! Dependency budget: how many third-party crates the macOS build compiles, and how many of them it compiles in more
//! than one version. Both are exact, shrink-only ceilings: going over fails, and so does coming in under without
//! lowering the ceiling, so a removed dependency stays removed.

use std::collections::BTreeMap;
use std::path::Path;
use std::process::Command;

/// Third-party crates (name and version) the workspace's normal and build dependencies compile for macOS.
pub const EXTERNAL_CRATES_CEILING: usize = 731;

/// Third-party crate names compiled in two or more versions.
pub const DUPLICATE_CRATES_CEILING: usize = 56;

const TARGET: &str = "aarch64-apple-darwin";

/// Each third-party crate name and the versions compiled.
fn compiled(root: &Path) -> Result<BTreeMap<String, Vec<String>>, String> {
    let out = Command::new("cargo")
        .args([
            "tree",
            "--workspace",
            "--locked",
            "-e",
            "normal,build",
            "--target",
            TARGET,
            "--prefix",
            "none",
            "--format",
            "{p}",
        ])
        .current_dir(root)
        .output()
        .map_err(|e| format!("deps-budget: cargo tree: {e}"))?;
    if !out.status.success() {
        return Err(format!("deps-budget: cargo tree failed:\n{}", String::from_utf8_lossy(&out.stderr)));
    }
    Ok(parse_tree(&String::from_utf8_lossy(&out.stdout)))
}

/// Reads `cargo tree --prefix none --format {p}` lines: `name vX.Y.Z`, with ` (path)` for workspace members and
/// ` (*)` / ` (proc-macro)` markers. Workspace members (they have a path) are not counted.
fn parse_tree(text: &str) -> BTreeMap<String, Vec<String>> {
    let mut crates: BTreeMap<String, Vec<String>> = BTreeMap::new();
    for line in text.lines() {
        let line = line.trim().trim_end_matches(" (*)").trim_end_matches(" (proc-macro)");
        let mut parts = line.splitn(3, ' ');
        let (Some(name), Some(version)) = (parts.next(), parts.next()) else {
            continue;
        };
        if parts.next().is_some_and(|rest| rest.starts_with("(/")) || !version.starts_with('v') {
            continue;
        }
        let versions = crates.entry(name.to_owned()).or_default();
        if !versions.iter().any(|v| v == version) {
            versions.push(version.to_owned());
        }
    }
    crates
}

/// What is wrong with the measured counts, if anything.
fn verdict(crates: &BTreeMap<String, Vec<String>>) -> Vec<String> {
    let total: usize = crates.values().map(Vec::len).sum();
    let duplicated: Vec<String> = crates
        .iter()
        .filter(|(_, v)| v.len() > 1)
        .map(|(name, v)| format!("{name} {}", v.join(" ")))
        .collect();
    let mut problems = Vec::new();
    if total > EXTERNAL_CRATES_CEILING {
        problems.push(format!(
            "the build compiles {total} third-party crates, over the budget of {EXTERNAL_CRATES_CEILING}: find what the change \
             added with `cargo tree -e normal,build -i <crate>`, and drop it, turn off a default feature, or reuse a crate \
             already in the build"
        ));
    }
    if duplicated.len() > DUPLICATE_CRATES_CEILING {
        problems.push(format!(
            "{} crates compile in more than one version, over the budget of {DUPLICATE_CRATES_CEILING}: align the new \
             duplicate's version with the one already in the build (`cargo tree -d`). Duplicated now:\n  {}",
            duplicated.len(),
            duplicated.join("\n  ")
        ));
    }
    if total < EXTERNAL_CRATES_CEILING || duplicated.len() < DUPLICATE_CRATES_CEILING {
        problems.push(format!(
            "the build is under budget: set EXTERNAL_CRATES_CEILING = {total} and DUPLICATE_CRATES_CEILING = {} in \
             xtask/src/deps_budget.rs, so the removed crates stay removed",
            duplicated.len()
        ));
    }
    problems
}

pub fn run(root: &Path) -> Result<i32, String> {
    let crates = compiled(root)?;
    let problems = verdict(&crates);
    let total: usize = crates.values().map(Vec::len).sum();
    let duplicated = crates.values().filter(|v| v.len() > 1).count();
    if problems.is_empty() {
        println!("deps-budget: {total} third-party crates, {duplicated} in more than one version (both at budget)");
        return Ok(0);
    }
    for problem in problems {
        eprintln!("deps-budget: {problem}");
    }
    Ok(1)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn members_and_markers_are_not_counted_and_versions_are_grouped() {
        let crates = parse_tree("vibevalley-core v0.1.0 (/repo/crates/core)\nserde v1.0.229\nserde v1.0.229 (*)\nsyn v1.0.109\nsyn v2.0.119 (proc-macro)\n\n");
        assert_eq!(crates.len(), 2);
        assert_eq!(crates["syn"], vec!["v1.0.109", "v2.0.119"]);
        assert_eq!(crates["serde"], vec!["v1.0.229"]);
    }

    #[test]
    fn a_new_duplicate_over_budget_names_every_duplicated_crate() {
        let mut crates = BTreeMap::new();
        for i in 0..=DUPLICATE_CRATES_CEILING {
            crates.insert(format!("c{i}"), vec!["v1.0.0".to_owned(), "v2.0.0".to_owned()]);
        }
        let problems = verdict(&crates);
        assert!(problems.iter().any(|p| p.contains("more than one version") && p.contains("c0 v1.0.0 v2.0.0")));
    }
}
