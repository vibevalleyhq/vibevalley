//! Declarative schema for `ward.toml` (rules, layers, budgets, task graph)
//! and `ward.lock` (shrink-only numerical ratchets and battlefield ledgers).

use std::collections::BTreeMap;
use std::fmt::Write as _;
use std::fs;
use std::path::Path;

use serde::{Deserialize, Serialize};

use crate::toml_lite::parse_toml_to_json;

pub const CONFIG_FILE: &str = "ward.toml";
pub const LOCK_FILE: &str = "ward.lock";

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct WardConfig {
    pub workspace: WorkspaceConfig,
    pub guard: GuardConfig,
    pub doctor: DoctorConfig,
    pub clean: CleanConfig,
    pub tend: TendConfig,
}

#[derive(Debug, Clone, Deserialize, Serialize)]
#[serde(default)]
pub struct WorkspaceConfig {
    pub roots: Vec<String>,
    pub ignore: Vec<String>,
    pub exempt_data: Vec<String>,
}

impl Default for WorkspaceConfig {
    fn default() -> Self {
        Self {
            roots: vec![
                "v".to_owned(),
                "crates".to_owned(),
                "apps".to_owned(),
                "packages".to_owned(),
                "scripts".to_owned(),
                "docs".to_owned(),
                ".agents".to_owned(),
            ],
            ignore: vec![
                "**/target/**".to_owned(),
                "**/node_modules/**".to_owned(),
                "**/.git/**".to_owned(),
                "**/.nsh/**".to_owned(),
                "**/dist/**".to_owned(),
                "**/build-shell/**".to_owned(),
                "apps/mac/ui/build/**".to_owned(),
                "apps/mobile/build/**".to_owned(),
                "**/.build/**".to_owned(),
                "**/coverage/**".to_owned(),
            ],
            exempt_data: Vec::new(),
        }
    }
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct GuardConfig {
    pub kit_prefix: Option<String>,
    pub product_crate_prefix: Option<String>,
    pub forbid_deps: Vec<ForbidDepRule>,
    pub crate_layer_bans: Vec<CrateLayerBan>,
    pub crate_budget: Option<CrateBudgetRule>,
    pub module_dags: Vec<ModuleDagRule>,
    pub rules: Vec<PatternRule>,
    pub ratchets: Vec<RatchetRule>,
    pub secret_fields: Option<SecretFieldRule>,
    pub gpui_tokio_io: Option<GpuiTokioIoRule>,
    pub entity_tables: Vec<EntityTableRule>,
    pub queue_reconcile: Option<QueueReconcileRule>,
    pub ssot: Option<SsotRuleSet>,
    pub ts_rules: Option<TsRulesConfig>,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct ForbidDepRule {
    pub id: String,
    #[serde(rename = "in")]
    pub in_globs: Vec<String>,
    pub exclude: Vec<String>,
    pub crates: Vec<String>,
    pub fix: String,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct CrateLayerBan {
    pub manifest: String,
    pub forbid: Vec<String>,
    pub fix: String,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct CrateBudgetRule {
    pub target: String,
    pub lock_total_key: String,
    pub lock_dup_key: String,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct ModuleDagRule {
    pub id: String,
    pub src_root: String,
    pub crate_alias: Option<String>,
    pub spine_files: Vec<String>,
    pub spine_allowed_targets: Vec<String>,
    pub layers: Vec<String>,
    pub module_layers: BTreeMap<String, String>,
    pub peer_domains: Vec<String>,
    pub forbid_edges: Vec<[String; 2]>,
    pub check_cycles: bool,
    pub ignore_cycle_modules: Vec<String>,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct PatternRule {
    pub id: String,
    #[serde(rename = "in")]
    pub in_globs: Vec<String>,
    pub exclude: Vec<String>,
    /// `"prod"` (default: comments/literals/cfg(test) stripped for Rust, comments stripped for TS),
    /// `"no_comments"` (comments/literals stripped, keeps cfg(test)), or `"raw"` (raw non-test lines).
    pub surface: String,
    pub patterns: Vec<String>,
    pub word_boundary: bool,
    pub skip_tests: bool,
    pub allow_comment_marker: Option<String>,
    pub message: String,
    pub fix: String,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct RatchetRule {
    pub id: String,
    #[serde(rename = "in")]
    pub in_globs: Vec<String>,
    pub exclude: Vec<String>,
    /// `"pattern"`, `"cjk_literal"`, `"mirror_enum_branch"`, `"redundant_async_suffix"`, `"raw_path_join"`
    pub detector: String,
    /// `"code"` (default: stripped comments & string literals) or `"raw"` (comments stripped, string literals preserved)
    pub surface: String,
    pub patterns: Vec<String>,
    pub message: String,
    pub fix: String,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct SecretFieldRule {
    #[serde(rename = "in")]
    pub in_globs: Vec<String>,
    pub suffixes: Vec<String>,
    pub forbid_types: Vec<String>,
    pub fix: String,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct GpuiTokioIoRule {
    #[serde(rename = "in")]
    pub in_globs: Vec<String>,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct EntityTableRule {
    pub dir: String,
    pub macro_name: String,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct QueueReconcileRule {
    pub enums_file: String,
    pub entity_dir: String,
    pub verify_file: String,
    pub reconcile_file: String,
    pub app_file: String,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct SsotRuleSet {
    pub contract_dir: String,
    pub ts_dirs: Vec<String>,
    pub host_dto_dir: String,
    pub host_dto_allowlist: Vec<[String; 2]>,
    pub env_registry_file: String,
    pub doc_blocks_rust_dirs: Vec<String>,
    pub doc_blocks_ts_dirs: Vec<String>,
    pub doc_blocks_allowlist: Vec<String>,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct TsRulesConfig {
    pub cjk_in: Vec<String>,
    pub cjk_exclude: Vec<String>,
    pub locales_zh_dir: Option<String>,
    pub style_attrs_in: Vec<String>,
    pub style_attrs_exclude: Vec<String>,
    pub ui_root: Option<String>,
    pub no_react_isms_in: Vec<String>,
    pub no_test_sleep_in: Vec<String>,
    pub no_cargo_spawn_in: Vec<String>,
    pub no_cargo_spawn_exclude: Vec<String>,
    pub child_process_forbid_in: Vec<String>,
    pub child_process_exclude: Vec<String>,
    pub ui_tokens_in: Vec<String>,
    pub ui_tokens_exclude: Vec<String>,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct DoctorConfig {
    pub budgets: SizeBudgets,
    pub battlefields: BTreeMap<String, BattlefieldSpec>,
}

#[derive(Debug, Clone, Deserialize, Serialize)]
#[serde(default)]
pub struct SizeBudgets {
    pub mod_rs_lines: usize,
    pub default_rust_warn: usize,
    pub default_rust_deny: usize,
    pub default_ts_warn: usize,
    pub default_ts_deny: usize,
    pub crate_ceilings: BTreeMap<String, usize>,
    pub file_overrides: BTreeMap<String, usize>,
    pub max_cognitive_complexity: usize,
    pub max_lcom4: usize,
}

impl Default for SizeBudgets {
    fn default() -> Self {
        Self {
            mod_rs_lines: 200,
            default_rust_warn: 600,
            default_rust_deny: 1200,
            default_ts_warn: 500,
            default_ts_deny: 1000,
            crate_ceilings: BTreeMap::new(),
            file_overrides: BTreeMap::new(),
            max_cognitive_complexity: 25,
            max_lcom4: 2,
        }
    }
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct BattlefieldSpec {
    pub label: String,
    pub globs: Vec<String>,
    pub target_cut_pct: usize,
}

#[derive(Debug, Clone, Deserialize, Serialize)]
#[serde(default)]
pub struct CleanConfig {
    pub clone_min_lines: usize,
    pub clone_similarity: f64,
    pub relic_words: Vec<String>,
    pub relic_exclude: Vec<String>,
    pub gc_paths: Vec<String>,
}

impl Default for CleanConfig {
    fn default() -> Self {
        Self {
            clone_min_lines: 25,
            clone_similarity: 0.80,
            relic_words: Vec::new(),
            relic_exclude: Vec::new(),
            gc_paths: vec!["target/flow".to_owned(), "target/ward/runs".to_owned()],
        }
    }
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct TendConfig {
    pub loom_packages: Vec<String>,
    pub docs: DocsTendConfig,
    pub views: BTreeMap<String, Vec<String>>,
    pub tasks: BTreeMap<String, TaskSpec>,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct DocsTendConfig {
    pub byte_budgets: BTreeMap<String, usize>,
    pub skill_dir: Option<String>,
    pub skill_total_bytes: Option<usize>,
    pub skill_desc_total_bytes: Option<usize>,
    pub skill_single_desc_bytes: Option<usize>,
    pub check_links_in: Vec<String>,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize)]
#[serde(default)]
pub struct TaskSpec {
    pub cmd: String,
    pub cwd: Option<String>,
    /// `"static"` | `"lanes"` | `"slow"`
    pub stage: String,
    pub lane: String,
    /// `"light"` | `"cargo"` | `"heavy"`
    pub resource: String,
    pub deps: Vec<String>,
    pub inputs: Vec<String>,
    /// `""` | `"rust_rmeta"` | `"rust_rdeps"` | `"dirty_rs"` | `"dirty_mac_ts"` | `"dirty_mobile_ts"`
    pub scope: String,
    pub writes: bool,
    pub needs_nsh: bool,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize, PartialEq, Eq)]
#[serde(default)]
pub struct BattlefieldWatermarks {
    pub prod_loc: usize,
    pub prod_tokens: usize,
}

#[derive(Debug, Clone, Default, Deserialize, Serialize, PartialEq, Eq)]
#[serde(default)]
pub struct WardLock {
    pub ratchets: BTreeMap<String, usize>,
    pub battlefields: BTreeMap<String, BattlefieldWatermarks>,
    pub grandfather_files: BTreeMap<String, usize>,
}

impl WardConfig {
    pub fn load(root: &Path) -> Result<Self, String> {
        let path = root.join(CONFIG_FILE);
        if !path.is_file() {
            return Ok(Self::default());
        }
        let raw = fs::read_to_string(&path).map_err(|e| format!("ward: failed to read {}: {e}", path.display()))?;
        Self::parse(&raw).map_err(|e| format!("ward: {}: {e}", path.display()))
    }

    pub fn parse(raw: &str) -> Result<Self, String> {
        let json = parse_toml_to_json(raw)?;
        serde_json::from_value(json).map_err(|e| format!("schema error: {e}"))
    }
}

impl WardLock {
    pub fn load(root: &Path) -> Result<Self, String> {
        let path = root.join(LOCK_FILE);
        if !path.is_file() {
            return Ok(Self::default());
        }
        let raw = fs::read_to_string(&path).map_err(|e| format!("ward: failed to read {}: {e}", path.display()))?;
        let json = parse_toml_to_json(&raw).map_err(|e| format!("ward: {}: {e}", path.display()))?;
        serde_json::from_value(json).map_err(|e| format!("ward: {}: {e}", path.display()))
    }

    pub fn save(&self, root: &Path) -> Result<(), String> {
        let mut out = String::from("# Auto-maintained numerical governance ledger (`ward tend tighten`).\n");
        out.push_str("# Shrink-only watermarks: lowering is automatic; raising fails `ward guard` / `ward doctor --strict`.\n\n");

        out.push_str("[ratchets]\n");
        for (k, v) in &self.ratchets {
            let _ = writeln!(out, "{k} = {v}");
        }

        out.push_str("\n[battlefields]\n");
        for (k, bm) in &self.battlefields {
            let _ = writeln!(out, "{k} = {{ prod_loc = {}, prod_tokens = {} }}", bm.prod_loc, bm.prod_tokens);
        }

        out.push_str("\n[grandfather_files]\n");
        for (path, loc) in &self.grandfather_files {
            let _ = writeln!(out, "\"{path}\" = {loc}");
        }

        let dest = root.join(LOCK_FILE);
        fs::write(&dest, out).map_err(|e| format!("ward: failed to write {}: {e}", dest.display()))
    }
}
