//! Local build artifact and flow cache cleaner (`cargo xtask clean-cache`).
//!
//! Removes only known ephemeral workspace build outputs (`apps/mac/dist`,
//! `target/flow`, `apps/mac/ui/dist`, `apps/site/dist`) without touching
//! source files or user data.

use std::fs;
use std::path::{Path, PathBuf};

const CACHE_TARGETS: [&str; 4] = ["apps/mac/dist", "target/flow", "apps/mac/ui/dist", "apps/site/dist"];

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CleanEntry {
    pub path: PathBuf,
    pub bytes: u64,
    pub removed: bool,
}

fn dir_bytes(path: &Path) -> u64 {
    let Ok(meta) = fs::symlink_metadata(path) else {
        return 0;
    };
    if meta.is_file() {
        return meta.len();
    }
    if !meta.is_dir() {
        return 0;
    }
    let Ok(entries) = fs::read_dir(path) else {
        return 0;
    };
    entries.flatten().map(|e| dir_bytes(&e.path())).sum()
}

pub fn clean_workspace_caches(root: &Path, dry_run: bool) -> Result<Vec<CleanEntry>, String> {
    let mut results = Vec::new();
    for rel in CACHE_TARGETS {
        let path = root.join(rel);
        if !path.exists() {
            continue;
        }
        let bytes = dir_bytes(&path);
        let removed = if dry_run {
            false
        } else {
            fs::remove_dir_all(&path).map_err(|e| format!("failed to remove {}: {e}", path.display()))?;
            true
        };
        results.push(CleanEntry { path, bytes, removed });
    }
    Ok(results)
}

pub fn run(root: &Path, dry_run: bool) -> Result<i32, String> {
    let entries = clean_workspace_caches(root, dry_run)?;
    if entries.is_empty() {
        println!("clean-cache: nothing to clean");
        return Ok(0);
    }
    let mut total: u64 = 0;
    for entry in &entries {
        total += entry.bytes;
        let mb = entry.bytes as f64 / (1024.0 * 1024.0);
        let verb = if dry_run { "would remove" } else { "removed" };
        let rel = entry.path.strip_prefix(root).unwrap_or(&entry.path);
        println!("clean-cache: {verb} {} ({mb:.2} MB)", rel.display());
    }
    let total_mb = total as f64 / (1024.0 * 1024.0);
    let summary = if dry_run { "reclaimable" } else { "reclaimed" };
    println!("clean-cache: total {summary} {total_mb:.2} MB");
    Ok(0)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn dry_run_reports_without_deleting_and_clean_removes_only_targets() {
        let root = std::env::temp_dir().join(format!("vv-clean-cache-test-{}", std::process::id()));
        let _ = fs::remove_dir_all(&root);
        let dist = root.join("apps/mac/dist");
        let flow = root.join("target/flow");
        let src = root.join("crates/core/src");
        fs::create_dir_all(&dist).unwrap();
        fs::create_dir_all(&flow).unwrap();
        fs::create_dir_all(&src).unwrap();
        fs::write(dist.join("alpha.dmg"), vec![1u8; 2048]).unwrap();
        fs::write(flow.join("report.json"), vec![2u8; 512]).unwrap();
        fs::write(src.join("lib.rs"), b"pub fn keep() {}").unwrap();

        let preview = clean_workspace_caches(&root, true).unwrap();
        assert_eq!(preview.len(), 2);
        assert!(preview.iter().all(|e| !e.removed));
        assert_eq!(preview.iter().map(|e| e.bytes).sum::<u64>(), 2560);
        assert!(dist.exists() && flow.exists());

        let cleaned = clean_workspace_caches(&root, false).unwrap();
        assert_eq!(cleaned.len(), 2);
        assert!(cleaned.iter().all(|e| e.removed));
        assert!(!dist.exists() && !flow.exists());
        assert!(src.join("lib.rs").exists());
        let _ = fs::remove_dir_all(&root);
    }
}
