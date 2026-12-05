//! `ward tend` (保姆): declarative multi-stage task DAG scheduler, 1-shot Git snapshot ledger,
//! `.rmeta` `pub_sig` incremental `clippy` cutoff, dirty-file lint/fmt scoping, documentation
//! byte-budget & link integrity verification, and `ward.lock` shrink-only ratchet tightening.

use std::collections::{BTreeMap, BTreeSet, VecDeque};
use std::fs::{self, File};
use std::hash::{Hash, Hasher};
use std::io::IsTerminal;
use std::os::unix::process::CommandExt;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicBool, Ordering};
use std::thread;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use serde::{Deserialize, Serialize};

use crate::config::{TaskSpec, WardConfig, WardLock};
use crate::doctor::{evaluate_doctor, measured_battlefield_watermarks};
use crate::guard::{Violation, evaluate_guard};
use crate::index::{FileKind, WardIndex};
use crate::scan::{any_glob_matches, normalize_rel_path, rust_rmeta_surface_hash};

const TICK: Duration = Duration::from_millis(5);
const KILL_GRACE: Duration = Duration::from_secs(3);

static INTERRUPTED: AtomicBool = AtomicBool::new(false);

extern "C" fn on_sigint(_: libc::c_int) {
    INTERRUPTED.store(true, Ordering::SeqCst);
}

#[derive(Debug, Clone)]
pub struct RunOptions {
    pub view: String,
    pub only: Vec<String>,
    pub skip: Vec<String>,
    pub keep_going: bool,
    pub jobs: usize,
    pub json: bool,
    pub base: String,
    pub all: bool,
    pub fresh: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "kebab-case")]
pub enum TaskStatus {
    Passed,
    Reused { run: String },
    Failed { code: i32 },
    Skipped { reason: String },
}

impl TaskStatus {
    pub fn passed(&self) -> bool {
        matches!(self, Self::Passed | Self::Reused { .. })
    }
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct TaskReport {
    pub id: String,
    pub cmd: String,
    pub lane: String,
    pub stage: String,
    pub status: TaskStatus,
    pub secs: f64,
    pub log: PathBuf,
    pub why: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct FlowReport {
    pub run: String,
    pub view: String,
    pub passed: bool,
    pub wall_secs: f64,
    pub argv: Vec<String>,
    pub steps: Vec<TaskReport>,
}

#[derive(Default, Serialize, Deserialize)]
struct Ledger {
    passed: BTreeMap<String, (String, String)>,
}

impl Ledger {
    fn load(root: &Path) -> Self {
        fs::read_to_string(root.join(".ward/ledger.json"))
            .ok()
            .and_then(|s| serde_json::from_str(&s).ok())
            .unwrap_or_default()
    }
    fn save(&self, root: &Path) {
        let dir = root.join(".ward");
        let _ = fs::create_dir_all(&dir);
        if let Ok(s) = serde_json::to_string_pretty(self) {
            let _ = fs::write(dir.join("ledger.json"), s);
        }
    }
}

/// Captures git index + dirty working-tree hashes in a single batch (3 `git` calls total).
pub struct RepoSnapshot {
    blobs: BTreeMap<String, String>,
}

impl RepoSnapshot {
    pub fn capture(root: &Path) -> Result<Self, String> {
        let git = |args: &[&str]| -> Result<String, String> {
            let out = Command::new("git")
                .args(args)
                .current_dir(root)
                .output()
                .map_err(|e| format!("ward tend: git: {e}"))?;
            if !out.status.success() {
                return Err(format!("ward tend: git {} failed: {}", args.join(" "), String::from_utf8_lossy(&out.stderr)));
            }
            Ok(String::from_utf8_lossy(&out.stdout).into_owned())
        };
        let mut blobs = BTreeMap::new();
        for entry in git(&["ls-files", "--stage", "-z"])?.split('\0').filter(|e| !e.is_empty()) {
            if let Some((meta, path)) = entry.split_once('\t') {
                let blob = meta.split(' ').nth(1).unwrap_or_default();
                blobs.insert(path.to_owned(), blob.to_owned());
            }
        }
        let dirty = git(&["diff", "--name-only", "-z"])? + &git(&["ls-files", "--others", "--exclude-standard", "-z"])?;
        let dirty_set: BTreeSet<&str> = dirty.split('\0').filter(|p| !p.is_empty()).collect();
        let (present, deleted): (Vec<&str>, Vec<&str>) = dirty_set.into_iter().partition(|p| root.join(p).is_file());
        for p in deleted {
            blobs.remove(p);
        }
        if !present.is_empty() {
            let out = Command::new("git")
                .args(["hash-object", "--"])
                .args(&present)
                .current_dir(root)
                .output()
                .map_err(|e| e.to_string())?;
            if out.status.success() {
                for (p, b) in present.iter().zip(String::from_utf8_lossy(&out.stdout).lines()) {
                    blobs.insert((*p).to_owned(), b.to_owned());
                }
            }
        }
        Ok(Self { blobs })
    }

    pub fn fingerprint(&self, prefixes: &[String]) -> u64 {
        let mut hasher = std::collections::hash_map::DefaultHasher::new();
        if prefixes.is_empty() {
            self.blobs.hash(&mut hasher);
        } else {
            let matched: Vec<_> = self.blobs.iter().filter(|(path, _)| prefixes.iter().any(|p| covers(p, path))).collect();
            matched.len().hash(&mut hasher);
            for (k, v) in matched {
                k.hash(&mut hasher);
                v.hash(&mut hasher);
            }
        }
        hasher.finish()
    }
}

fn covers(prefix: &str, file: &str) -> bool {
    if prefix.ends_with('/') { file.starts_with(prefix) } else { file == prefix }
}

pub fn check_docs_steward(root: &Path, index: &WardIndex, cfg: &WardConfig) -> Vec<Violation> {
    let d = &cfg.tend.docs;
    let mut out = Vec::new();

    for (pattern, &max_bytes) in &d.byte_budgets {
        for f in &index.files {
            if (f.path == *pattern || any_glob_matches(std::slice::from_ref(pattern), &f.path)) && f.byte_len > max_bytes {
                out.push(Violation {
                    rule: "docs-byte-budget".to_owned(),
                    file: f.path.clone(),
                    line: 1,
                    message: format!("`{}` is {} bytes, exceeding context budget of {max_bytes} bytes", f.path, f.byte_len),
                    fix: "Trim redundant prose or move reference details into a leaf doc.".to_owned(),
                });
            }
        }
    }

    if let Some(ref skill_dir) = d.skill_dir {
        let prefix = format!("{}/", skill_dir.trim_end_matches('/'));
        let mut total_skill_bytes = 0usize;
        let mut total_desc_bytes = 0usize;
        for f in &index.files {
            if f.path.starts_with(&prefix) && f.kind == FileKind::Markdown {
                total_skill_bytes += f.byte_len;
                if f.path.ends_with("/SKILL.md")
                    && let Some(desc) = extract_frontmatter_desc(&f.raw)
                {
                    total_desc_bytes += desc.len();
                    if let Some(max_one) = d.skill_single_desc_bytes
                        && desc.len() > max_one
                    {
                        out.push(Violation {
                            rule: "docs-skill-desc-budget".to_owned(),
                            file: f.path.clone(),
                            line: 2,
                            message: format!("skill description is {}B (max {max_one}B)", desc.len()),
                            fix: "Keep skill frontmatter `description` concise.".to_owned(),
                        });
                    }
                }
            }
        }
        if let Some(max_tot) = d.skill_total_bytes
            && total_skill_bytes > max_tot
        {
            out.push(Violation {
                rule: "docs-skill-total-budget".to_owned(),
                file: skill_dir.clone(),
                line: 1,
                message: format!("skills directory totals {total_skill_bytes}B (max {max_tot}B)"),
                fix: "Trim verbose examples from skill files.".to_owned(),
            });
        }
        if let Some(max_desc) = d.skill_desc_total_bytes
            && total_desc_bytes > max_desc
        {
            out.push(Violation {
                rule: "docs-skill-desc-total-budget".to_owned(),
                file: skill_dir.clone(),
                line: 1,
                message: format!("skill descriptions total {total_desc_bytes}B (max {max_desc}B)"),
                fix: "Shorten skill frontmatter descriptions.".to_owned(),
            });
        }
    }

    for f in &index.files {
        if f.kind != FileKind::Markdown || !any_glob_matches(&d.check_links_in, &f.path) {
            continue;
        }
        let mut in_fence = false;
        for (i, line) in f.raw.lines().enumerate() {
            if line.trim_start().starts_with("```") {
                in_fence = !in_fence;
                continue;
            }
            if in_fence {
                continue;
            }
            for target in extract_md_links(line) {
                if target.starts_with("http://")
                    || target.starts_with("https://")
                    || target.starts_with('#')
                    || target.starts_with("mailto:")
                    || target.starts_with("file://")
                    || target.starts_with("conversation://")
                {
                    continue;
                }
                let path_part = target.split('#').next().unwrap_or("");
                if path_part.is_empty() || path_part.contains('<') || path_part.contains('*') {
                    continue;
                }
                let clean = normalize_rel_path(path_part);
                if !root.join(&clean).exists() {
                    let rel_dir = f.path.rfind('/').map_or("", |idx| &f.path[..idx]);
                    let rel_cand = normalize_rel_path(&format!("{rel_dir}/{path_part}"));
                    if !root.join(&rel_cand).exists() {
                        out.push(Violation {
                            rule: "docs-broken-link".to_owned(),
                            file: f.path.clone(),
                            line: i + 1,
                            message: format!("broken documentation link `{target}`"),
                            fix: "Point markdown links at an existing repo-root-relative path.".to_owned(),
                        });
                    }
                }
            }
        }
    }

    out
}

fn extract_frontmatter_desc(raw: &str) -> Option<&str> {
    let rest = raw.strip_prefix("---\n")?;
    let end = rest.find("\n---")?;
    for line in rest[..end].lines() {
        if let Some(d) = line.strip_prefix("description:") {
            return Some(d.trim());
        }
    }
    None
}

fn extract_md_links(line: &str) -> Vec<&str> {
    let mut out = Vec::new();
    let mut rest = line;
    while let Some(close_br) = rest.find("](") {
        let after = &rest[close_br + 2..];
        if let Some(end_p) = after.find(')') {
            let target = after[..end_p].trim();
            if !target.is_empty() {
                out.push(target);
            }
            rest = &after[end_p + 1..];
        } else {
            break;
        }
    }
    out
}

/// Tightens `ward.lock` monotonically (or initializes missing watermarks when `init_missing` is true).
pub fn tighten_lock(root: &Path, index: &WardIndex, cfg: &WardConfig, init_missing: bool) -> Result<(WardLock, usize), String> {
    let mut lock = WardLock::load(root)?;
    let mut changes = 0usize;

    let guard_out = evaluate_guard(root, index, cfg, &lock, true);
    for (k, measured) in guard_out.ratchet_counts {
        match lock.ratchets.get(&k).copied() {
            Some(prev) if measured < prev => {
                lock.ratchets.insert(k, measured);
                changes += 1;
            }
            None if init_missing => {
                lock.ratchets.insert(k, measured);
                changes += 1;
            }
            _ => {}
        }
    }

    let doc_out = evaluate_doctor(root, index, cfg, &lock, false);
    for (bf_id, wm) in measured_battlefield_watermarks(&doc_out) {
        match lock.battlefields.get(&bf_id).cloned() {
            Some(prev) => {
                let next_loc = wm.prod_loc.min(prev.prod_loc);
                let next_tok = wm.prod_tokens.min(prev.prod_tokens);
                if next_loc < prev.prod_loc || next_tok < prev.prod_tokens {
                    lock.battlefields.insert(
                        bf_id,
                        crate::config::BattlefieldWatermarks {
                            prod_loc: next_loc,
                            prod_tokens: next_tok,
                        },
                    );
                    changes += 1;
                }
            }
            None if init_missing => {
                lock.battlefields.insert(bf_id, wm);
                changes += 1;
            }
            _ => {}
        }
    }

    let prev_gf = lock.grandfather_files.clone();
    let mut next_gf = BTreeMap::new();
    for (file, loc) in doc_out.measured_grandfather {
        match prev_gf.get(&file).copied() {
            Some(prev) => {
                let tightened = loc.min(prev);
                if tightened < prev {
                    changes += 1;
                }
                next_gf.insert(file, tightened);
            }
            None if init_missing => {
                next_gf.insert(file, loc);
                changes += 1;
            }
            None => {}
        }
    }
    for old_file in prev_gf.keys() {
        if !next_gf.contains_key(old_file) {
            changes += 1;
        }
    }
    lock.grandfather_files = next_gf;

    if changes > 0 || !root.join(crate::config::LOCK_FILE).exists() {
        lock.save(root)?;
    }
    Ok((lock, changes))
}

fn collect_changed_files(root: &Path, base: &str) -> Result<Vec<String>, String> {
    let mut files = BTreeSet::new();
    let run = |args: &[&str]| -> Result<String, String> {
        let o = Command::new("git").args(args).current_dir(root).output().map_err(|e| e.to_string())?;
        if !o.status.success() {
            return Err(format!("git {} failed: {}", args.join(" "), String::from_utf8_lossy(&o.stderr)));
        }
        Ok(String::from_utf8_lossy(&o.stdout).into_owned())
    };
    let range = format!("{base}...HEAD");
    for out in [
        run(&["diff", "--name-only", &range])?,
        run(&["diff", "--name-only"])?,
        run(&["diff", "--name-only", "--cached"])?,
        run(&["ls-files", "--others", "--exclude-standard"])?,
    ] {
        for l in out.lines() {
            let t = l.trim();
            if !t.is_empty() {
                files.insert(t.to_owned());
            }
        }
    }
    Ok(files.into_iter().collect())
}

#[derive(Deserialize)]
struct CargoMeta {
    packages: Vec<CargoPkg>,
    workspace_members: Vec<String>,
}

#[derive(Deserialize)]
struct CargoPkg {
    id: String,
    name: String,
    manifest_path: String,
    dependencies: Vec<CargoDep>,
}

#[derive(Deserialize)]
struct CargoDep {
    name: String,
}

fn resolve_rust_packages(root: &Path, base: &str, changed: &[String], rmeta_cutoff: bool) -> Result<Option<Vec<String>>, String> {
    if changed
        .iter()
        .any(|f| matches!(f.as_str(), "Cargo.toml" | "Cargo.lock" | "rust-toolchain.toml") || f.starts_with(".cargo/"))
    {
        return Ok(None); // None => whole workspace
    }
    let out = Command::new("cargo")
        .args(["metadata", "--no-deps", "--format-version", "1"])
        .current_dir(root)
        .output()
        .map_err(|e| e.to_string())?;
    if !out.status.success() {
        return Ok(None);
    }
    let meta: CargoMeta = serde_json::from_slice(&out.stdout).map_err(|e| e.to_string())?;
    let mem_ids: BTreeSet<&str> = meta.workspace_members.iter().map(String::as_str).collect();
    let members: Vec<&CargoPkg> = meta.packages.iter().filter(|p| mem_ids.contains(p.id.as_str())).collect();
    let root_str = root.to_string_lossy().replace('\\', "/").trim_end_matches('/').to_owned();

    let mut dirs: Vec<(&str, String)> = members
        .iter()
        .filter_map(|p| {
            let mp = p.manifest_path.replace('\\', "/");
            let d = mp.strip_suffix("/Cargo.toml")?;
            let rel = d.strip_prefix(&format!("{root_str}/"))?;
            Some((p.name.as_str(), rel.to_owned()))
        })
        .collect();
    dirs.sort_by_key(|a| std::cmp::Reverse(a.1.len()));

    let mut by_crate: BTreeMap<String, (String, Vec<String>)> = BTreeMap::new();
    for f in changed {
        if f.starts_with("apps/mac/ui/") {
            continue;
        }
        for (name, dir) in &dirs {
            if f == dir || (f.starts_with(dir.as_str()) && f.as_bytes().get(dir.len()) == Some(&b'/')) {
                by_crate
                    .entry((*name).to_owned())
                    .or_insert_with(|| (dir.clone(), Vec::new()))
                    .1
                    .push(f.clone());
                break;
            }
        }
    }
    if by_crate.is_empty() {
        return Ok(Some(Vec::new()));
    }

    let ws_names: BTreeSet<&str> = members.iter().map(|p| p.name.as_str()).collect();
    let mut rdeps: BTreeMap<&str, BTreeSet<&str>> = BTreeMap::new();
    for p in &members {
        for d in &p.dependencies {
            if ws_names.contains(d.name.as_str()) && d.name != p.name {
                rdeps.entry(d.name.as_str()).or_default().insert(p.name.as_str());
            }
        }
    }

    let merge_base = rmeta_cutoff
        .then(|| {
            Command::new("git")
                .args(["merge-base", base, "HEAD"])
                .current_dir(root)
                .output()
                .ok()
                .filter(|o| o.status.success())
                .map(|o| String::from_utf8_lossy(&o.stdout).trim().to_owned())
        })
        .flatten();

    let mut affected: BTreeSet<String> = by_crate.keys().cloned().collect();
    let mut queue = VecDeque::new();
    for (pkg, (cdir, cfiles)) in &by_crate {
        let unchanged_rmeta = if let Some(ref mb) = merge_base {
            cfiles.iter().all(|f| file_rmeta_unchanged(root, mb, cdir, f))
        } else {
            false
        };
        if !unchanged_rmeta {
            queue.push_back(pkg.clone());
        }
    }
    while let Some(cur) = queue.pop_front() {
        if let Some(revs) = rdeps.get(cur.as_str()) {
            for &nxt in revs {
                if affected.insert(nxt.to_owned()) {
                    queue.push_back(nxt.to_owned());
                }
            }
        }
    }

    Ok(Some(affected.into_iter().collect()))
}

fn file_rmeta_unchanged(root: &Path, mb: &str, cdir: &str, rel_file: &str) -> bool {
    let Some(crel) = rel_file.strip_prefix(cdir).and_then(|s| s.strip_prefix('/')) else {
        return false;
    };
    if crel.starts_with("tests/") || crel.starts_with("benches/") || crel.starts_with("examples/") || crel == "src/main.rs" {
        return true;
    }
    if !crel.starts_with("src/") || !crel.ends_with(".rs") {
        return false;
    }
    let Ok(new_s) = fs::read_to_string(root.join(rel_file)) else { return false };
    let Ok(old_out) = Command::new("git").args(["show", &format!("{mb}:{rel_file}")]).current_dir(root).output() else {
        return false;
    };
    if !old_out.status.success() {
        return false;
    }
    let old_s = String::from_utf8_lossy(&old_out.stdout);
    matches!((rust_rmeta_surface_hash(&old_s), rust_rmeta_surface_hash(&new_s)), (Some(a), Some(b)) if a == b)
}

struct Planned {
    id: String,
    spec: TaskSpec,
    effective_cmd: String,
    why: String,
    reused_from: Option<String>,
}

fn expand_deps(selected: &BTreeSet<String>, tasks: &BTreeMap<String, TaskSpec>) -> BTreeSet<String> {
    let mut out = selected.clone();
    let mut stack: Vec<String> = out.iter().cloned().collect();
    while let Some(id) = stack.pop() {
        if let Some(spec) = tasks.get(&id) {
            for dep in &spec.deps {
                if tasks.contains_key(dep) && out.insert(dep.clone()) {
                    stack.push(dep.clone());
                }
            }
        }
    }
    out
}

struct BuiltPlan {
    planned: Vec<Planned>,
    left_out: usize,
    keys: BTreeMap<String, String>,
}

fn build_plan(root: &Path, cfg: &WardConfig, opts: &RunOptions) -> Result<BuiltPlan, String> {
    let view_list = cfg
        .tend
        .views
        .get(&opts.view)
        .ok_or_else(|| format!("ward tend: unknown view `{}` in ward.toml", opts.view))?;
    let mut chosen: BTreeSet<String> = expand_deps(&view_list.iter().cloned().collect(), &cfg.tend.tasks);

    let matches_filter = |id: &str, spec: &TaskSpec, names: &[String]| names.iter().any(|n| n == id || n == &spec.lane);
    if !opts.only.is_empty() {
        let filtered: BTreeSet<String> = chosen
            .iter()
            .filter(|id| cfg.tend.tasks.get(*id).is_some_and(|s| matches_filter(id, s, &opts.only)))
            .cloned()
            .collect();
        chosen = expand_deps(&filtered, &cfg.tend.tasks);
    }
    chosen.retain(|id| cfg.tend.tasks.get(id).is_none_or(|s| !matches_filter(id, s, &opts.skip)));

    let is_scoped = matches!(opts.view.as_str(), "check" | "pr") && !opts.all;
    let changed = if is_scoped { collect_changed_files(root, &opts.base)? } else { Vec::new() };
    let mut why_map: BTreeMap<String, String> = BTreeMap::new();

    if is_scoped {
        for id in &chosen {
            let spec = &cfg.tend.tasks[id];
            if spec.inputs.is_empty() {
                why_map.insert(id.clone(), "runs on every change".to_owned());
            } else if let Some(hit) = changed.iter().find(|f| spec.inputs.iter().any(|p| covers(p, f))) {
                why_map.insert(id.clone(), format!("{hit} changed"));
            }
        }
        let with_needed = expand_deps(&why_map.keys().cloned().collect(), &cfg.tend.tasks);
        for id in with_needed {
            if chosen.contains(&id) {
                why_map.entry(id).or_insert_with(|| "required by dependent task".to_owned());
            }
        }
    } else {
        for id in &chosen {
            why_map.insert(id.clone(), format!("view `{}`", opts.view));
        }
    }

    let left_out = chosen.len().saturating_sub(why_map.len());
    if why_map.keys().any(|id| cfg.tend.tasks[id].needs_nsh) && !root.join(".tools/bin/nsh").exists() {
        return Err("ward tend: native UI tasks require `.tools/bin/nsh` (`just nsh-install`)".to_owned());
    }

    let snapshot = RepoSnapshot::capture(root)?;
    let ledger = Ledger::load(root);
    let mut keys = BTreeMap::new();
    let mut planned = Vec::new();

    for (id, why) in why_map {
        let spec = cfg.tend.tasks[&id].clone();
        let effective_cmd = resolve_scoped_cmd(root, &spec, is_scoped, &opts.base, &changed)?;
        let reused_from = if spec.writes {
            None
        } else {
            let fp = snapshot.fingerprint(&spec.inputs);
            let mut h = std::collections::hash_map::DefaultHasher::new();
            (&id, &effective_cmd, fp).hash(&mut h);
            let key = format!("{:016x}", h.finish());
            let hit = (!opts.fresh)
                .then(|| ledger.passed.get(&id).and_then(|(k, run)| (k == &key).then(|| run.clone())))
                .flatten();
            keys.insert(id.clone(), key);
            hit
        };
        planned.push(Planned {
            id,
            spec,
            effective_cmd,
            why,
            reused_from,
        });
    }

    Ok(BuiltPlan { planned, left_out, keys })
}

fn resolve_scoped_cmd(root: &Path, spec: &TaskSpec, is_scoped: bool, base: &str, changed: &[String]) -> Result<String, String> {
    if !is_scoped || spec.scope.is_empty() {
        return Ok(spec.cmd.replace("{{args}}", "--workspace"));
    }
    match spec.scope.as_str() {
        "dirty_rs" => {
            if changed.iter().any(|f| f.ends_with("rustfmt.toml")) {
                return Ok("cargo fmt --all --check".to_owned());
            }
            let rs: Vec<&str> = changed
                .iter()
                .map(String::as_str)
                .filter(|f| f.ends_with(".rs") && !f.contains(' ') && root.join(f).is_file())
                .collect();
            Ok(if rs.is_empty() {
                "true".to_owned()
            } else {
                format!("rustfmt --edition 2024 --check {}", rs.join(" "))
            })
        }
        "dirty_mac_ts" | "dirty_mobile_ts" => {
            let prefix = if spec.scope == "dirty_mac_ts" { "apps/mac/ui/" } else { "apps/mobile/" };
            if changed
                .iter()
                .any(|f| matches!(f.as_str(), "vite.config.ts" | "package.json" | "pnpm-lock.yaml"))
            {
                return Ok(spec.cmd.clone());
            }
            let ts: Vec<&str> = changed
                .iter()
                .map(String::as_str)
                .filter(|f| f.starts_with(prefix) && (f.ends_with(".ts") || f.ends_with(".tsx")) && !f.contains(' ') && root.join(f).is_file())
                .collect();
            Ok(if ts.is_empty() {
                "true".to_owned()
            } else {
                format!("vp lint --deny-warnings {}", ts.join(" "))
            })
        }
        "rust_rmeta" | "rust_rdeps" => {
            let rmeta = spec.scope == "rust_rmeta";
            match resolve_rust_packages(root, base, changed, rmeta)? {
                None => Ok(spec.cmd.replace("{{args}}", "--workspace")),
                Some(pkgs) if pkgs.is_empty() => Ok("true".to_owned()),
                Some(pkgs) => {
                    let flags = pkgs.iter().map(|p| format!("-p {p}")).collect::<Vec<_>>().join(" ");
                    Ok(spec.cmd.replace("{{args}}", &flags))
                }
            }
        }
        _ => Ok(spec.cmd.clone()),
    }
}

fn stage_rank(s: &str) -> u8 {
    match s {
        "static" => 0,
        "lanes" => 1,
        _ => 2,
    }
}

pub fn print_plan(root: &Path, cfg: &WardConfig, opts: &RunOptions) -> Result<i32, String> {
    let BuiltPlan { planned, left_out, .. } = build_plan(root, cfg, opts)?;
    println!("ward tend plan `{}` · {} selected ({} left out)", opts.view, planned.len(), left_out);
    for p in &planned {
        let reuse = p.reused_from.as_deref().map_or(String::new(), |r| format!(" [reused from {r}]"));
        println!("  {:<22} {:<7} {:<8} {}{reuse}", p.id, p.spec.stage, p.spec.lane, p.why);
    }
    Ok(0)
}

#[allow(clippy::disallowed_methods, reason = "synchronous process-group scheduler inside CLI runner")]
pub fn run_view(root: &Path, cfg: &WardConfig, opts: &RunOptions, argv: Vec<String>) -> Result<i32, String> {
    unsafe {
        libc::signal(libc::SIGINT, on_sigint as *const () as libc::sighandler_t);
        libc::signal(libc::SIGTERM, on_sigint as *const () as libc::sighandler_t);
    }
    let BuiltPlan { planned, left_out, keys } = build_plan(root, cfg, opts)?;
    let stamp = SystemTime::now().duration_since(UNIX_EPOCH).map_or(0, |d| d.as_secs());
    let run_id = format!("{}-{stamp}", opts.view);
    let run_dir = root.join(".ward/runs").join(&run_id);
    fs::create_dir_all(&run_dir).map_err(|e| e.to_string())?;

    let to_run = planned.iter().filter(|p| p.reused_from.is_none()).count();
    eprintln!("ward tend {} · {} tasks ({} to run, {} scoped out)", opts.view, planned.len(), to_run, left_out);

    enum St {
        Pending,
        Running(Child, Instant),
        Done(TaskStatus, Duration),
    }

    let by_id: BTreeMap<String, &Planned> = planned.iter().map(|p| (p.id.clone(), p)).collect();
    let mut states: BTreeMap<String, St> = BTreeMap::new();
    for p in &planned {
        if let Some(ref r) = p.reused_from {
            eprintln!("  ↺ {} reused ({r})", p.id);
            states.insert(p.id.clone(), St::Done(TaskStatus::Reused { run: r.clone() }, Duration::ZERO));
        } else if p.effective_cmd == "true" {
            eprintln!("  ✔ {} 0.0s (no dirty targets)", p.id);
            states.insert(p.id.clone(), St::Done(TaskStatus::Passed, Duration::ZERO));
        } else {
            states.insert(p.id.clone(), St::Pending);
        }
    }

    let ward_bin = std::env::current_exe().unwrap_or_else(|_| root.join(".tools/bin/ward"));
    let started = Instant::now();
    let mut stop: Option<String> = None;
    let _tty = std::io::stderr().is_terminal();

    loop {
        if INTERRUPTED.load(Ordering::SeqCst) && stop.is_none() {
            stop = Some("interrupted".to_owned());
        }
        let ids: Vec<String> = states.keys().cloned().collect();
        for id in &ids {
            let Some(St::Running(child, t0)) = states.get_mut(id) else { continue };
            if let Ok(Some(exit)) = child.try_wait() {
                let took = t0.elapsed();
                let st = match exit.code() {
                    Some(0) => TaskStatus::Passed,
                    Some(c) => TaskStatus::Failed { code: c },
                    None => TaskStatus::Failed { code: -1 },
                };
                match &st {
                    TaskStatus::Passed => eprintln!("  ✔ {id} {:.1}s", took.as_secs_f64()),
                    TaskStatus::Failed { code } => {
                        eprintln!("  ✘ {id} {:.1}s (exit {code})", took.as_secs_f64());
                        if !opts.keep_going && stop.is_none() {
                            stop = Some(format!("{id} failed"));
                        }
                    }
                    _ => {}
                }
                states.insert(id.clone(), St::Done(st, took));
            }
        }

        if let Some(ref reason) = stop {
            for state in states.values_mut() {
                match state {
                    St::Running(child, t0) => {
                        kill_group(child);
                        *state = St::Done(TaskStatus::Skipped { reason: reason.clone() }, t0.elapsed());
                    }
                    St::Pending => {
                        *state = St::Done(TaskStatus::Skipped { reason: reason.clone() }, Duration::ZERO);
                    }
                    St::Done(..) => {}
                }
            }
        }

        let running_ids: Vec<&str> = states.iter().filter_map(|(k, v)| matches!(v, St::Running(..)).then_some(k.as_str())).collect();
        let mut cargo_busy = running_ids.iter().any(|&id| by_id[id].spec.resource == "cargo");
        let mut heavy_cnt = running_ids.iter().filter(|&&id| by_id[id].spec.resource == "heavy").count();
        let mut slots = opts.jobs.max(1).saturating_sub(running_ids.len());

        let ready: Vec<String> = states
            .iter()
            .filter_map(|(id, st)| {
                if !matches!(st, St::Pending) {
                    return None;
                }
                let p = by_id[id];
                let my_stage = stage_rank(&p.spec.stage);
                let deps_ok = p.spec.deps.iter().all(|d| match states.get(d) {
                    Some(St::Done(s, _)) => s.passed(),
                    Some(_) => false,
                    None => true,
                });
                let earlier_ok = states.iter().all(|(oid, ost)| {
                    if stage_rank(&by_id[oid].spec.stage) >= my_stage {
                        return true;
                    }
                    matches!(ost, St::Done(s, _) if s.passed())
                });
                (deps_ok && earlier_ok).then(|| id.clone())
            })
            .collect();

        for id in ready {
            if slots == 0 {
                break;
            }
            let p = by_id[&id];
            match p.spec.resource.as_str() {
                "cargo" if cargo_busy => continue,
                "heavy" if heavy_cnt >= 2 => continue,
                "cargo" => cargo_busy = true,
                "heavy" => heavy_cnt += 1,
                _ => {}
            }
            let log_path = run_dir.join(format!("{id}.log"));
            let file = File::create(&log_path).map_err(|e| e.to_string())?;
            let err = file.try_clone().map_err(|e| e.to_string())?;
            let cwd = p.spec.cwd.as_deref().map_or_else(|| root.to_path_buf(), |c| root.join(c));
            let child = Command::new("bash")
                .args(["-euo", "pipefail", "-c", &p.effective_cmd])
                .current_dir(cwd)
                .env("VV_WARD", &ward_bin)
                .stdin(Stdio::null())
                .stdout(file)
                .stderr(err)
                .process_group(0)
                .spawn()
                .map_err(|e| format!("ward tend: spawn `{id}`: {e}"))?;
            states.insert(id, St::Running(child, Instant::now()));
            slots -= 1;
        }

        if states.values().all(|s| matches!(s, St::Done(..))) {
            break;
        }
        thread::sleep(TICK);
    }

    let mut ledger = Ledger::load(root);
    let mut step_reports = Vec::new();
    for p in &planned {
        let St::Done(st, took) = &states[&p.id] else { unreachable!() };
        if matches!(st, TaskStatus::Passed)
            && let Some(k) = keys.get(&p.id)
        {
            ledger.passed.insert(p.id.clone(), (k.clone(), run_id.clone()));
        }
        let log_path = run_dir.join(format!("{}.log", p.id));
        if matches!(st, TaskStatus::Failed { .. })
            && let Ok(raw) = fs::read_to_string(&log_path)
        {
            let tail: Vec<&str> = raw.lines().rev().take(35).collect::<Vec<_>>().into_iter().rev().collect();
            eprintln!("\n── {} failed ({}) ──\n{}", p.id, log_path.display(), tail.join("\n"));
        }
        step_reports.push(TaskReport {
            id: p.id.clone(),
            cmd: p.effective_cmd.clone(),
            lane: p.spec.lane.clone(),
            stage: p.spec.stage.clone(),
            status: st.clone(),
            secs: took.as_secs_f64(),
            log: log_path,
            why: p.why.clone(),
        });
    }
    ledger.save(root);

    let passed = step_reports.iter().all(|s| s.status.passed());
    let wall = started.elapsed().as_secs_f64();
    let report = FlowReport {
        run: run_id.clone(),
        view: opts.view.clone(),
        passed,
        wall_secs: wall,
        argv,
        steps: step_reports,
    };
    if let Ok(json_s) = serde_json::to_string_pretty(&report) {
        let _ = fs::write(run_dir.join("report.json"), &json_s);
        let _ = fs::write(root.join(".ward/last.json"), &json_s);
        if opts.json {
            println!("{json_s}");
        }
    }
    eprintln!("\nward tend {} {} in {:.1}s", opts.view, if passed { "passed" } else { "FAILED" }, wall);
    Ok(if passed { 0 } else { 1 })
}

#[allow(clippy::disallowed_methods)]
fn kill_group(child: &mut Child) {
    let Ok(pid) = libc::pid_t::try_from(child.id()) else { return };
    unsafe { libc::killpg(pid, libc::SIGTERM) };
    let deadline = Instant::now() + KILL_GRACE;
    while Instant::now() < deadline {
        if matches!(child.try_wait(), Ok(Some(_))) {
            return;
        }
        thread::sleep(TICK);
    }
    unsafe { libc::killpg(pid, libc::SIGKILL) };
    let _ = child.wait();
}
