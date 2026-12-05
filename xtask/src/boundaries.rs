//! Static module boundary enforcement for `crates/server` and `apps/mac`.

use std::collections::{BTreeMap, BTreeSet};
use std::path::Path;

use crate::codegraph::{
    LineIndex, RustPathRef as PathRef, SourceFile, extract_cycles_from_scc as cg_extract_cycles, extract_rust_path_refs, extract_sql_table_names,
    is_excluded_by_cfg_test, is_ident_char, is_snake_case_module_name, server_file_module_path as cg_server_file_module_path,
    strip_cfg_test_and_collect_excluded, strip_rust_comments_and_literals, strip_rust_comments_keep_strings as strip_comments_keep_strings, tarjan_scc,
    tokenize_rust, walk_matching_files,
};

const TOPOLOGY_DOC: &str = "docs/architecture.md";

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
pub enum BoundaryRule {
    SpineNoModuleImport,
    MacNoServerModuleImport,
    MacModulesAcyclic,
    ServerLayerDag,
    ServerModulesAcyclic,
    SeaOrmBoundary,
    ServerDbBoundary,
    OneTableOneEntityFile,
    LegacyServerDirs,
    NoContextPortPatch,
    KitZeroProductImport,
    KitZeroOrmEntity,
    KitNoGlobalState,
    CorePurity,
    NoEntityShadowCache,
    NoDirectReqwest,
    NoDirectAxum,
    NoDirectTokioTungstenite,
    NoDirectParkingLot,
    NoDirectArcSwap,
    NoDirectTokioStream,
    NoDirectRustls,
    NoDirectSha2,
    NoDirectHex,
    NoDirectSubtle,
    NoDirectTokioUtil,
}

impl BoundaryRule {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::SpineNoModuleImport => "spine-no-module-import",
            Self::MacNoServerModuleImport => "mac-no-server-module-import",
            Self::MacModulesAcyclic => "mac-modules-acyclic",
            Self::ServerLayerDag => "server-layer-dag",
            Self::ServerModulesAcyclic => "server-modules-acyclic",
            Self::SeaOrmBoundary => "no-sea-orm-outside-service",
            Self::ServerDbBoundary => "no-db-outside-service",
            Self::OneTableOneEntityFile => "one-table-one-entity-file",
            Self::LegacyServerDirs => "no-legacy-dirs",
            Self::NoContextPortPatch => "no-context-port-patch",
            Self::KitZeroProductImport => "kit-zero-product-import",
            Self::KitZeroOrmEntity => "kit-zero-orm-entity",
            Self::KitNoGlobalState => "kit-no-global-state",
            Self::CorePurity => "core-purity",
            Self::NoEntityShadowCache => "no-entity-shadow-cache",
            Self::NoDirectReqwest => "no-direct-reqwest",
            Self::NoDirectAxum => "no-direct-axum",
            Self::NoDirectTokioTungstenite => "no-direct-tokio-tungstenite",
            Self::NoDirectParkingLot => "no-direct-parking-lot",
            Self::NoDirectArcSwap => "no-direct-arc-swap",
            Self::NoDirectTokioStream => "no-direct-tokio-stream",
            Self::NoDirectRustls => "no-direct-rustls",
            Self::NoDirectSha2 => "no-direct-sha2",
            Self::NoDirectHex => "no-direct-hex",
            Self::NoDirectSubtle => "no-direct-subtle",
            Self::NoDirectTokioUtil => "no-direct-tokio-util",
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct BoundaryViolation {
    pub rule: BoundaryRule,
    pub file: String,
    pub line: usize,
    pub message: String,
    pub fix: String,
    pub details: Vec<String>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Layer {
    L1,
    L2,
    L3,
    L4,
}

impl Layer {
    fn as_str(self) -> &'static str {
        match self {
            Self::L1 => "L1",
            Self::L2 => "L2",
            Self::L3 => "L3",
            Self::L4 => "L4",
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum PeerDomain {
    Issue,
    Note,
    Memory,
    Connector,
    Voice,
    Cron,
    Game,
}

impl PeerDomain {
    fn as_str(self) -> &'static str {
        match self {
            Self::Issue => "issue",
            Self::Note => "note",
            Self::Memory => "agent/memory",
            Self::Connector => "connector",
            Self::Voice => "voice",
            Self::Cron => "cron",
            Self::Game => "game",
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct ModuleClassification {
    pub layer: Layer,
    pub peer_domain: Option<PeerDomain>,
}

#[derive(Debug, Clone)]
struct EdgeOccurrence {
    file: String,
    line: usize,
    snippet: String,
}

pub struct AuditBoundariesResult {
    pub files_scanned: usize,
    pub violations: Vec<BoundaryViolation>,
}

fn is_known_domain(domain: &str) -> bool {
    matches!(
        domain,
        "setting"
            | "provider"
            | "repo"
            | "storage"
            | "debug"
            | "machine"
            | "runtime"
            | "channel"
            | "connector"
            | "voice"
            | "note"
            | "issue"
            | "agent"
            | "cron"
            | "game"
            | "orchestration"
    )
}

fn is_server_internal_module(name: &str) -> bool {
    is_known_domain(name) || matches!(name, "db" | "service" | "context" | "log" | "fake")
}

pub fn classify_server_module(module_id: &str) -> Option<ModuleClassification> {
    match module_id {
        "setting" | "provider" | "repo" | "storage" | "debug" | "machine" | "runtime" | "channel" | "agent/profile" | "agent/runtime" | "agent/machine" => {
            Some(ModuleClassification {
                layer: Layer::L1,
                peer_domain: None,
            })
        }
        "issue" => Some(ModuleClassification {
            layer: Layer::L2,
            peer_domain: Some(PeerDomain::Issue),
        }),
        "note" => Some(ModuleClassification {
            layer: Layer::L2,
            peer_domain: Some(PeerDomain::Note),
        }),
        "agent/memory" => Some(ModuleClassification {
            layer: Layer::L2,
            peer_domain: Some(PeerDomain::Memory),
        }),
        "connector" => Some(ModuleClassification {
            layer: Layer::L2,
            peer_domain: Some(PeerDomain::Connector),
        }),
        "voice" => Some(ModuleClassification {
            layer: Layer::L2,
            peer_domain: Some(PeerDomain::Voice),
        }),
        "cron" => Some(ModuleClassification {
            layer: Layer::L2,
            peer_domain: Some(PeerDomain::Cron),
        }),
        "game" => Some(ModuleClassification {
            layer: Layer::L2,
            peer_domain: Some(PeerDomain::Game),
        }),
        "agent" | "agent/drive" | "agent/tool" | "agent/mcp" | "agent/orchestrator" => Some(ModuleClassification {
            layer: Layer::L3,
            peer_domain: None,
        }),
        "orchestration" => Some(ModuleClassification {
            layer: Layer::L4,
            peer_domain: None,
        }),
        _ => None,
    }
}

fn server_file_module_path(file_path: &str) -> Option<Vec<String>> {
    let parts = cg_server_file_module_path(file_path)?;
    let domain = parts.first()?;
    is_known_domain(domain).then_some(parts)
}

fn server_module_id_of_file(file_path: &str) -> Option<String> {
    let mod_path = server_file_module_path(file_path)?;
    let first = mod_path.first()?;
    if first == "agent" {
        return match mod_path.get(1) {
            Some(sub) => Some(format!("agent/{sub}")),
            None => Some("agent".to_owned()),
        };
    }
    Some(first.clone())
}

fn is_spine_file(file_path: &str) -> bool {
    file_path == "crates/server/src/lib.rs"
        || (file_path.starts_with("crates/server/src/log/") && file_path.ends_with(".rs"))
        || (file_path.starts_with("crates/server/src/db/") && file_path.ends_with(".rs"))
        || (file_path.starts_with("crates/server/src/service/") && file_path.ends_with(".rs"))
        || (file_path.starts_with("crates/server/src/context/") && file_path.ends_with(".rs"))
        || (file_path.starts_with("crates/server/src/gateway/") && file_path.ends_with(".rs"))
}

fn spine_target_domain_path(file_path: &str, path_ref: &PathRef) -> Option<String> {
    let segs = &path_ref.segments;
    if segs.first().is_some_and(|s| s == "crate") && segs.get(1).is_some_and(|s| is_known_domain(s)) {
        return Some(segs.join("::"));
    }
    if file_path == "crates/server/src/lib.rs"
        && ((segs.first().is_some_and(|s| s == "self") && segs.get(1).is_some_and(|s| is_known_domain(s))) || segs.first().is_some_and(|s| is_known_domain(s)))
    {
        return Some(segs.join("::"));
    }
    if segs.first().is_some_and(|s| s == "super")
        && let Some(rest) = file_path.strip_prefix("crates/server/src/").and_then(|r| r.strip_suffix(".rs"))
    {
        let mut base: Vec<String> = rest.split('/').map(str::to_owned).collect();
        if base.last().is_some_and(|p| p == "mod") {
            base.pop();
        }
        base.extend(path_ref.inline_mods.iter().cloned());
        let mut idx = 0usize;
        while segs.get(idx).is_some_and(|s| s == "super") {
            base.pop()?;
            idx += 1;
        }
        base.extend(segs[idx..].iter().cloned());
        if base.first().is_some_and(|s| is_known_domain(s)) {
            return Some(segs.join("::"));
        }
    }
    None
}

fn is_mac_source_file(file_path: &str) -> bool {
    file_path.starts_with("apps/mac/src/") && file_path.ends_with(".rs")
}

enum TargetResolution {
    Module(String),
    WildcardDomain(String),
}

fn resolve_target_server_module(path_ref: &PathRef, file_mod_path: &[String]) -> Option<TargetResolution> {
    let segs = &path_ref.segments;
    let resolved: Vec<String> = if segs.first().is_some_and(|s| s == "crate") {
        segs[1..].to_vec()
    } else if segs.first().is_some_and(|s| s == "super") {
        let mut base = file_mod_path.to_vec();
        base.extend(path_ref.inline_mods.iter().cloned());
        let mut idx = 0usize;
        while segs.get(idx).is_some_and(|s| s == "super") {
            base.pop()?;
            idx += 1;
        }
        base.extend(segs[idx..].iter().cloned());
        base
    } else {
        return None;
    };

    let domain = resolved.first()?;
    if !is_known_domain(domain) {
        return None;
    }
    let next = resolved.get(1);
    if next.is_some_and(|s| s == "*") {
        return Some(TargetResolution::WildcardDomain(domain.clone()));
    }
    if domain == "agent" {
        if let Some(sub) = next
            && is_snake_case_module_name(sub)
            && matches!(
                sub.as_str(),
                "profile" | "memory" | "drive" | "tool" | "mcp" | "orchestrator" | "runtime" | "machine"
            )
        {
            return Some(TargetResolution::Module(format!("agent/{sub}")));
        }
        return Some(TargetResolution::Module("agent".to_owned()));
    }
    Some(TargetResolution::Module(domain.clone()))
}

const LEGACY_SERVER_DIRS: &[&str] = &[
    "app/",
    "infra/",
    "content/",
    "collab/",
    "team/",
    "work/",
    "skin/",
    "transport/",
    "fakes/",
    "db/entities/",
];

const FORBIDDEN_KIT_WORKSPACE_CRATES: &[&str] = &[
    "vibevalley-protocol",
    "vibevalley_protocol",
    "vibevalley-env",
    "vibevalley_env",
    "vibevalley-core",
    "vibevalley_core",
    "vibevalley-note",
    "vibevalley_note",
    "vibevalley-media",
    "vibevalley_media",
    "vibevalley-store-sql",
    "vibevalley_store_sql",
    "vibevalley-server",
    "vibevalley_server",
    "vibevalley-agent",
    "vibevalley_agent",
    "vibevalley-rich",
    "vibevalley_rich",
    "vibevalley-whiteboard",
    "vibevalley_whiteboard",
    "vibevalley-workspace",
    "vibevalley_workspace",
    "vibevalley-cli",
    "vibevalley_cli",
    "vibevalley-mac",
    "vibevalley_mac",
];

fn check_kit_cargo_toml(file_path: &str, raw: &str, violations: &mut Vec<BoundaryViolation>) {
    let index = LineIndex::new(raw);
    for (idx, line) in raw.lines().enumerate() {
        let trimmed = line.trim_start();
        if trimmed.starts_with('#') {
            continue;
        }
        let code_part = trimmed.split('#').next().unwrap_or("");
        for forbidden in FORBIDDEN_KIT_WORKSPACE_CRATES {
            if code_part.contains(forbidden) {
                violations.push(BoundaryViolation {
                    rule: BoundaryRule::KitZeroProductImport,
                    file: file_path.to_owned(),
                    line: idx + 1,
                    message: format!("Ring 0 `crates/kit` depends on workspace crate `{forbidden}` ({})", index.snippet_at(idx + 1)),
                    fix: "Keep vibevalley-kit domain-agnostic at Ring 0 with zero workspace crate dependencies; inject domain behavior via generic traits."
                        .to_owned(),
                    details: Vec::new(),
                });
                break;
            }
        }
        if code_part.contains("sea-orm") {
            violations.push(BoundaryViolation {
                rule: BoundaryRule::KitZeroOrmEntity,
                file: file_path.to_owned(),
                line: idx + 1,
                message: format!("`crates/kit` must not depend on `sea-orm` ({})", index.snippet_at(idx + 1)),
                fix: "Use parameterized SQL / SeaQuery in vibevalley-kit; ORM entities belong only in host apps.".to_owned(),
                details: Vec::new(),
            });
        }
    }
}

fn check_kit_source_file(file_path: &str, code: &str, index: &LineIndex, violations: &mut Vec<BoundaryViolation>) {
    let bytes = code.as_bytes();
    let mut seen_product = BTreeSet::new();
    for forbidden in FORBIDDEN_KIT_WORKSPACE_CRATES {
        let mut cursor = 0usize;
        while let Some(rel) = code[cursor..].find(forbidden) {
            let start = cursor + rel;
            let end = start + forbidden.len();
            cursor = end;
            if !has_ident_boundaries(bytes, start, end) {
                continue;
            }
            let line = index.line_at(start);
            if seen_product.insert(line) {
                violations.push(BoundaryViolation {
                    rule: BoundaryRule::KitZeroProductImport,
                    file: file_path.to_owned(),
                    line,
                    message: format!("Ring 0 `crates/kit` imports `{forbidden}` ({})", index.snippet_at(line)),
                    fix: "Keep vibevalley-kit domain-agnostic; inject domain behavior via generic traits.".to_owned(),
                    details: Vec::new(),
                });
            }
        }
    }

    let mut seen_orm = BTreeSet::new();
    for needle in ["DeriveEntityModel", "sea_orm::entity", "sea_orm::"] {
        let mut cursor = 0usize;
        while let Some(rel) = code[cursor..].find(needle) {
            let start = cursor + rel;
            let end = start + needle.len();
            cursor = end;
            let ok = if needle.ends_with("::") {
                start == 0 || !is_ident_char(bytes[start - 1])
            } else {
                has_ident_boundaries(bytes, start, end)
            };
            if !ok {
                continue;
            }
            let line = index.line_at(start);
            if seen_orm.insert(line) {
                violations.push(BoundaryViolation {
                    rule: BoundaryRule::KitZeroOrmEntity,
                    file: file_path.to_owned(),
                    line,
                    message: format!("ORM entity reference `{needle}` is forbidden in `crates/kit` ({})", index.snippet_at(line)),
                    fix: "Use parameterized SQL / SeaQuery in vibevalley-kit; ORM entities belong only in host apps.".to_owned(),
                    details: Vec::new(),
                });
            }
        }
    }

    if file_path.starts_with("v/oar/src/") {
        return;
    }
    let mut seen_global = BTreeSet::new();
    for pattern in [
        "OnceLock<Mutex<",
        "OnceLock<RwLock<",
        "OnceLock<parking_lot::Mutex<",
        "OnceLock<parking_lot::RwLock<",
        "OnceLock<std::sync::Mutex<",
        "OnceLock<std::sync::RwLock<",
        "OnceLock<tokio::sync::Mutex<",
        "OnceLock<tokio::sync::RwLock<",
        "LazyLock<Mutex<",
        "LazyLock<RwLock<",
        "LazyLock<parking_lot::Mutex<",
        "LazyLock<parking_lot::RwLock<",
        "LazyLock<std::sync::Mutex<",
        "LazyLock<std::sync::RwLock<",
        "LazyLock<tokio::sync::Mutex<",
        "LazyLock<tokio::sync::RwLock<",
    ] {
        for (line_idx, line) in code.lines().enumerate() {
            let stripped_line: String = line.chars().filter(|c| !matches!(c, ' ' | '\t')).collect();
            if stripped_line.contains(pattern) && seen_global.insert(line_idx + 1) {
                violations.push(BoundaryViolation {
                    rule: BoundaryRule::KitNoGlobalState,
                    file: file_path.to_owned(),
                    line: line_idx + 1,
                    message: format!(
                        "mutable process-global state `{pattern}...>` is forbidden in `crates/kit` ({})",
                        index.snippet_at(line_idx + 1)
                    ),
                    fix: "Pass explicit handles (Arc<Kit>, SharedClock) instead of process-global state.".to_owned(),
                    details: Vec::new(),
                });
            }
        }
    }
    let mut cursor = 0usize;
    while let Some(rel) = code[cursor..].find("static") {
        let start = cursor + rel;
        let end = start + "static".len();
        cursor = end;
        if !has_ident_boundaries(bytes, start, end) {
            continue;
        }
        let mut p = end;
        while p < bytes.len() && bytes[p].is_ascii_whitespace() {
            p += 1;
        }
        if code[p..].starts_with("mut") && has_ident_boundaries(bytes, p, p + 3) {
            let line = index.line_at(start);
            if seen_global.insert(line) {
                violations.push(BoundaryViolation {
                    rule: BoundaryRule::KitNoGlobalState,
                    file: file_path.to_owned(),
                    line,
                    message: format!("`static mut` global state is forbidden in `crates/kit` ({})", index.snippet_at(line)),
                    fix: "Pass explicit handles (Arc<Kit>, SharedClock) instead of process-global state.".to_owned(),
                    details: Vec::new(),
                });
            }
        }
    }
}

fn is_pure_state_machine_file(file_path: &str) -> bool {
    (file_path.starts_with("crates/core/src/") && file_path.ends_with(".rs"))
        || (file_path.starts_with("crates/protocol/src/") && file_path.ends_with(".rs"))
        || matches!(
            file_path,
            "crates/media/src/state.rs" | "crates/rich/src/engine/genui/runtime/state.rs" | "crates/server/src/channel/dispatch.rs"
        )
}

fn check_core_purity_cargo_toml(file_path: &str, raw: &str, violations: &mut Vec<BoundaryViolation>) {
    if !matches!(file_path, "crates/core/Cargo.toml" | "crates/protocol/Cargo.toml") {
        return;
    }
    let index = LineIndex::new(raw);
    let mut in_dev_deps = false;
    for (idx, line) in raw.lines().enumerate() {
        let trimmed = line.trim();
        if trimmed.starts_with('#') || trimmed.is_empty() {
            continue;
        }
        if trimmed.starts_with('[') {
            in_dev_deps = trimmed.starts_with("[dev-dependencies") || trimmed.starts_with("[build-dependencies");
            continue;
        }
        if in_dev_deps {
            continue;
        }
        let code_part = trimmed.split('#').next().unwrap_or("");
        let dep_key = code_part.split_once('=').map(|(k, _)| k.trim());
        for forbidden in [
            "tokio",
            "sqlx",
            "sea-orm",
            "reqwest",
            "axum",
            "v-core",
            "v-net",
            "v-db",
            "vibevalley-store-sql",
            "vibevalley-server",
        ] {
            if dep_key == Some(forbidden) {
                violations.push(BoundaryViolation {
                    rule: BoundaryRule::CorePurity,
                    file: file_path.to_owned(),
                    line: idx + 1,
                    message: format!(
                        "pure L0 crate `{file_path}` depends on runtime/IO crate `{forbidden}` ({})",
                        index.snippet_at(idx + 1)
                    ),
                    fix: "Keep `crates/protocol` and `crates/core` 100% synchronous and deterministic with zero async/DB/network dependencies.".to_owned(),
                    details: Vec::new(),
                });
            }
        }
    }
}

fn check_core_purity_source_file(file_path: &str, code: &str, index: &LineIndex, violations: &mut Vec<BoundaryViolation>) {
    if !is_pure_state_machine_file(file_path) {
        return;
    }
    let bytes = code.as_bytes();
    let mut seen_lines = BTreeSet::new();

    let mut cursor = 0usize;
    while let Some(rel) = code[cursor..].find(".await") {
        let start = cursor + rel;
        let end = start + ".await".len();
        cursor = end;
        if end < bytes.len() && is_ident_char(bytes[end]) {
            continue;
        }
        let line = index.line_at(start);
        if seen_lines.insert((line, ".await")) {
            violations.push(BoundaryViolation {
                rule: BoundaryRule::CorePurity,
                file: file_path.to_owned(),
                line,
                message: format!(
                    "async `.await` is forbidden in pure deterministic module `{file_path}` ({})",
                    index.snippet_at(line)
                ),
                fix: "Keep L0 `crates/core`, `crates/protocol`, and pure state machines 100% synchronous (`(State, Input) -> (State, Effects)`).".to_owned(),
                details: Vec::new(),
            });
        }
    }

    let allow_locale_rwlock = file_path == "crates/core/src/i18n.rs";
    for &(needle, ident_bounded) in &[
        ("tokio::", false),
        ("sqlx::", false),
        ("sea_orm::", false),
        ("std::fs::", false),
        ("std::net::", false),
        ("std::process::", false),
        ("SystemTime", true),
        ("Instant", true),
        ("SystemClock", true),
        ("Mutex", true),
        ("RwLock", true),
    ] {
        if allow_locale_rwlock && needle == "RwLock" {
            continue;
        }
        let mut pos = 0usize;
        while let Some(rel) = code[pos..].find(needle) {
            let start = pos + rel;
            let end = start + needle.len();
            pos = end;
            let ok = if ident_bounded {
                has_ident_boundaries(bytes, start, end)
            } else {
                start == 0 || !is_ident_char(bytes[start - 1])
            };
            if !ok {
                continue;
            }
            let line = index.line_at(start);
            if seen_lines.insert((line, needle)) {
                violations.push(BoundaryViolation {
                    rule: BoundaryRule::CorePurity,
                    file: file_path.to_owned(),
                    line,
                    message: format!("impure runtime/IO/lock symbol `{needle}` in `{file_path}` ({})", index.snippet_at(line)),
                    fix: "Inject timestamps/data as plain values and keep pure domain/state modules free of IO, wall clocks, and locks.".to_owned(),
                    details: Vec::new(),
                });
            }
        }
    }
}

fn check_no_legacy_dirs(file_path: &str, violations: &mut Vec<BoundaryViolation>) {
    let Some(rel) = file_path.strip_prefix("crates/server/src/") else {
        return;
    };
    if let Some(dir) = LEGACY_SERVER_DIRS.iter().find(|prefix| rel.starts_with(*prefix)) {
        violations.push(BoundaryViolation {
            rule: BoundaryRule::LegacyServerDirs,
            file: file_path.to_owned(),
            line: 1,
            message: format!("legacy nested/plural directory `{dir}` is forbidden under `crates/server/src/`"),
            fix: format!("Place server modules flat and singular under `crates/server/src/`. See {TOPOLOGY_DOC}."),
            details: Vec::new(),
        });
    }
}

fn has_ident_boundaries(bytes: &[u8], start: usize, end: usize) -> bool {
    let before = start == 0 || !is_ident_char(bytes[start - 1]);
    let after = end >= bytes.len() || !is_ident_char(bytes[end]);
    before && after
}

fn check_no_direct_third_party_cargo_toml(file_path: &str, raw: &str, violations: &mut Vec<BoundaryViolation>) {
    if !file_path.ends_with("/Cargo.toml") || file_path.starts_with("v/") {
        return;
    }
    if !(file_path.starts_with("crates/") || file_path.starts_with("apps/")) {
        return;
    }
    const FORBIDDEN_DEPS: &[(BoundaryRule, &str, &str)] = &[
        (
            BoundaryRule::NoDirectReqwest,
            "reqwest",
            "Use `vibevalley_kit::http` (`features = [\"net\"]`) instead of depending on `reqwest` directly.",
        ),
        (
            BoundaryRule::NoDirectAxum,
            "axum",
            "Use `vibevalley_kit::web` (`features = [\"net\"]`) instead of depending on `axum` directly.",
        ),
        (
            BoundaryRule::NoDirectTokioTungstenite,
            "tokio-tungstenite",
            "Use `vibevalley_kit::ws` or `vibevalley_kit::web::ws` (`features = [\"net\"]`) instead of depending on `tokio-tungstenite` directly.",
        ),
        (
            BoundaryRule::NoDirectParkingLot,
            "parking_lot",
            "Use `vibevalley_kit::sync::{Mutex, RwLock}` instead of depending on `parking_lot` directly.",
        ),
        (
            BoundaryRule::NoDirectArcSwap,
            "arc-swap",
            "Use `vibevalley_kit::sync::Snapshot` instead of depending on `arc-swap` directly.",
        ),
        (
            BoundaryRule::NoDirectTokioStream,
            "tokio-stream",
            "Use `vibevalley_kit::web::sse` (`features = [\"net\"]`) or `vibevalley_kit::stream` instead of depending on `tokio-stream` directly.",
        ),
        (
            BoundaryRule::NoDirectRustls,
            "rustls",
            "Use `vibevalley_kit::net::install_default_tls()` instead of depending on `rustls` directly.",
        ),
        (
            BoundaryRule::NoDirectSha2,
            "sha2",
            "Use `vibevalley_kit::crypt` (`sha256_hex`, `Sha256`, `Sha512`, `Digest`) instead of depending on `sha2` directly.",
        ),
        (
            BoundaryRule::NoDirectHex,
            "hex",
            "Use `vibevalley_kit::crypt::{hex_encode, hex_decode}` instead of depending on `hex` directly.",
        ),
        (
            BoundaryRule::NoDirectSubtle,
            "subtle",
            "Use `vibevalley_kit::crypt::constant_time_eq` instead of depending on `subtle` directly.",
        ),
        (
            BoundaryRule::NoDirectTokioUtil,
            "tokio-util",
            "Use `vibevalley_kit::sync::CancellationToken` or `vibevalley_kit::stream::{StreamReader, SyncIoBridge, FramedRead, LinesCodec}` instead of depending on `tokio-util` directly.",
        ),
    ];
    let index = LineIndex::new(raw);
    for (idx, line) in raw.lines().enumerate() {
        let trimmed = line.trim_start();
        if trimmed.starts_with('#') {
            continue;
        }
        let code_part = trimmed.split('#').next().unwrap_or("");
        let dep_key = code_part.split_once('=').map(|(k, _)| k.trim());
        for &(rule, crate_name, fix) in FORBIDDEN_DEPS {
            let dot_prefix = format!("{crate_name}.");
            let dep_feat = format!("dep:{crate_name}");
            let quoted_exact = format!("\"{crate_name}\"");
            let quoted_slash = format!("\"{crate_name}/");
            let pkg_spaced = format!("package = \"{crate_name}\"");
            let pkg_tight = format!("package=\"{crate_name}\"");
            let is_dep = dep_key.is_some_and(|k| k == crate_name || k.starts_with(&dot_prefix))
                || code_part.contains(&dep_feat)
                || code_part.contains(&quoted_exact)
                || code_part.contains(&quoted_slash)
                || code_part.contains(&pkg_spaced)
                || code_part.contains(&pkg_tight);
            if is_dep {
                violations.push(BoundaryViolation {
                    rule,
                    file: file_path.to_owned(),
                    line: idx + 1,
                    message: format!("direct `{crate_name}` dependency is forbidden in `{file_path}` ({})", index.snippet_at(idx + 1)),
                    fix: fix.to_owned(),
                    details: Vec::new(),
                });
            }
        }
    }
}

fn check_no_sea_orm_outside_service(file_path: &str, code: &str, index: &LineIndex, violations: &mut Vec<BoundaryViolation>) {
    let rel = if let Some(r) = file_path.strip_prefix("crates/server/src/") {
        r
    } else if let Some(r) = file_path.strip_prefix("crates/store-sql/src/") {
        r
    } else {
        return;
    };
    if !rel.ends_with(".rs") || rel.starts_with("db/") {
        return;
    }
    if rel.starts_with("service/") {
        let mut cursor = 0usize;
        let bytes = code.as_bytes();
        let needle = "durable::entities";
        let mut seen = BTreeSet::new();
        while let Some(rel_idx) = code[cursor..].find(needle) {
            let start = cursor + rel_idx;
            let end = start + needle.len();
            cursor = end;
            if !has_ident_boundaries(bytes, start, end) {
                continue;
            }
            let line = index.line_at(start);
            if seen.insert(line) {
                violations.push(BoundaryViolation {
                    rule: BoundaryRule::SeaOrmBoundary,
                    file: file_path.to_owned(),
                    line,
                    message: format!(
                        "`durable::entities` referenced inside `crates/server/src/service/` ({})",
                        index.snippet_at(line)
                    ),
                    fix:
                        "Do not read or join runtime durable tables directly from `crates/server/src/service/`; persist server state in server tables instead."
                            .to_owned(),
                    details: Vec::new(),
                });
            }
        }
        return;
    }

    let bytes = code.as_bytes();
    let mut seen_lines = BTreeSet::new();
    for needle in ["sea_orm::", "sea_orm_migration::", "db::entity"] {
        let mut cursor = 0usize;
        while let Some(rel_idx) = code[cursor..].find(needle) {
            let start = cursor + rel_idx;
            let end = start + needle.len();
            cursor = end;
            let boundary_ok = if needle.ends_with("::") {
                start == 0 || !is_ident_char(bytes[start - 1])
            } else {
                has_ident_boundaries(bytes, start, end)
            };
            if !boundary_ok {
                continue;
            }
            let line = index.line_at(start);
            if seen_lines.insert(line) {
                violations.push(BoundaryViolation {
                    rule: BoundaryRule::SeaOrmBoundary,
                    file: file_path.to_owned(),
                    line,
                    message: format!("`{needle}` referenced outside `crates/server/src/{{db,service}}/` ({})", index.snippet_at(line)),
                    fix: "Move SeaORM / `db::entity` queries into `crates/server/src/service/` and call `ctx.db.*` methods instead.".to_owned(),
                    details: Vec::new(),
                });
            }
        }
    }
}

fn server_db_target_path(file_path: &str, path_ref: &PathRef) -> Option<String> {
    let segs = &path_ref.segments;
    if segs.first().is_some_and(|s| s == "crate") && segs.get(1).is_some_and(|s| s == "db") {
        // `db::entity` is already reported with a dedicated SeaORM message by `SeaOrmBoundary`.
        if segs.get(2).is_some_and(|s| s == "entity") {
            return None;
        }
        return Some(segs.join("::"));
    }
    if file_path == "crates/server/src/lib.rs" {
        if segs.first().is_some_and(|s| s == "self") && segs.get(1).is_some_and(|s| s == "db") {
            if segs.get(2).is_some_and(|s| s == "entity") {
                return None;
            }
            return Some(segs.join("::"));
        }
        if segs.first().is_some_and(|s| s == "db") {
            if segs.get(1).is_some_and(|s| s == "entity") {
                return None;
            }
            return Some(segs.join("::"));
        }
    }
    if segs.first().is_some_and(|s| s == "super")
        && let Some(rest) = file_path.strip_prefix("crates/server/src/").and_then(|r| r.strip_suffix(".rs"))
    {
        let mut base: Vec<String> = rest.split('/').map(str::to_owned).collect();
        if base.last().is_some_and(|p| p == "mod") {
            base.pop();
        }
        base.extend(path_ref.inline_mods.iter().cloned());
        let mut idx = 0usize;
        while segs.get(idx).is_some_and(|s| s == "super") {
            base.pop()?;
            idx += 1;
        }
        base.extend(segs[idx..].iter().cloned());
        if base.first().is_some_and(|s| s == "db") {
            if base.get(1).is_some_and(|s| s == "entity") {
                return None;
            }
            return Some(segs.join("::"));
        }
    }
    None
}

fn check_no_db_outside_service(file_path: &str, refs: &[PathRef], index: &LineIndex, violations: &mut Vec<BoundaryViolation>) {
    let Some(rel) = file_path.strip_prefix("crates/server/src/") else {
        return;
    };
    if !rel.ends_with(".rs") || rel.starts_with("db/") || rel.starts_with("service/") {
        return;
    }

    let mut seen_lines = BTreeSet::new();
    for path_ref in refs {
        let Some(target) = server_db_target_path(file_path, path_ref) else {
            continue;
        };
        let line = index.line_at(path_ref.offset);
        if seen_lines.insert(line) {
            violations.push(BoundaryViolation {
                rule: BoundaryRule::ServerDbBoundary,
                file: file_path.to_owned(),
                line,
                message: format!(
                    "direct `crate::db` import `{target}` outside `crates/server/src/{{db,service}}/` ({})",
                    index.snippet_at(line)
                ),
                fix: "Import `DbError`, `Tx`, `DatabaseConfig`, or `internal_db` from `crate::service::` instead of `crate::db::`.".to_owned(),
                details: Vec::new(),
            });
        }
    }
}

fn check_one_table_one_entity_file(file_path: &str, raw: &str, index: &LineIndex, violations: &mut Vec<BoundaryViolation>) {
    let file_name = if let Some(f) = file_path.strip_prefix("crates/server/src/db/entity/") {
        f
    } else if let Some(f) = file_path.strip_prefix("crates/store-sql/src/db/entity/") {
        f
    } else {
        return;
    };
    if !file_name.ends_with(".rs") || file_name == "mod.rs" || file_name.contains('/') {
        return;
    }
    let stem = file_name.trim_end_matches(".rs");
    let stripped = strip_comments_keep_strings(raw);
    let tables = extract_sql_table_names(&stripped, &stripped, index);

    if tables.len() != 1 {
        let line = tables.first().map_or(1, |(l, _)| *l);
        violations.push(BoundaryViolation {
            rule: BoundaryRule::OneTableOneEntityFile,
            file: file_path.to_owned(),
            line,
            message: format!(
                "entity file `{file_name}` declares {} `sql_table!` table(s), expected exactly 1 (`{stem}`)",
                tables.len()
            ),
            fix: format!("Keep one `sql_table! {{ pub cols (\"{stem}\") -> Row {{ ... }} }}` in `db/entity/{file_name}`."),
            details: Vec::new(),
        });
    } else if tables[0].1 != stem {
        violations.push(BoundaryViolation {
            rule: BoundaryRule::OneTableOneEntityFile,
            file: file_path.to_owned(),
            line: tables[0].0,
            message: format!(
                "entity file `{file_name}` declares `sql_table!` table `\"{}\"` instead of `\"{stem}\"`",
                tables[0].1
            ),
            fix: format!("Rename the file or update the `sql_table!` table name so `db/entity/{stem}.rs` owns table `{stem}`."),
            details: Vec::new(),
        });
    }
}

type ModuleGraph = BTreeMap<String, BTreeMap<String, Vec<EdgeOccurrence>>>;

fn graph_adj(graph: &ModuleGraph) -> BTreeMap<String, BTreeSet<String>> {
    graph.iter().map(|(k, v)| (k.clone(), v.keys().cloned().collect())).collect()
}

fn find_strongly_connected_components(graph: &ModuleGraph) -> Vec<Vec<String>> {
    tarjan_scc(&graph_adj(graph))
}

fn extract_cycles_from_scc(scc: &[String], graph: &ModuleGraph) -> Vec<Vec<String>> {
    let mut cycles = cg_extract_cycles(scc, &graph_adj(graph));
    cycles.sort_by_key(|a| a.join(" -> "));
    cycles
}

pub fn audit_files(files: &[SourceFile]) -> Vec<BoundaryViolation> {
    let mut sorted: Vec<SourceFile> = files
        .iter()
        .map(|f| SourceFile {
            path: f.path.replace('\\', "/"),
            text: f.text.clone(),
        })
        .collect();
    sorted.sort_by(|a, b| a.path.cmp(&b.path));

    let mut preprocessed: BTreeMap<String, (String, String)> = BTreeMap::new();
    let mut excluded_targets = BTreeSet::new();

    for file in &sorted {
        if !file.path.ends_with(".rs") {
            continue;
        }
        let no_comments = strip_rust_comments_and_literals(&file.text);
        let stripped = strip_cfg_test_and_collect_excluded(&file.text, &no_comments, &file.path);
        for target in stripped.excluded_submodules {
            excluded_targets.insert(target);
        }
        preprocessed.insert(file.path.clone(), (stripped.code, file.text.clone()));
    }

    let mut violations = Vec::new();
    let mut graph: ModuleGraph = BTreeMap::new();
    let mut mac_graph: ModuleGraph = BTreeMap::new();

    for file in &sorted {
        if file.path.starts_with("v/") && file.path.ends_with("/Cargo.toml") {
            check_kit_cargo_toml(&file.path, &file.text, &mut violations);
            continue;
        }
        check_core_purity_cargo_toml(&file.path, &file.text, &mut violations);
        check_no_direct_third_party_cargo_toml(&file.path, &file.text, &mut violations);
        if let Some(self_crate) = match file.path.as_str() {
            "crates/note/Cargo.toml" => Some("vibevalley-note"),
            "crates/media/Cargo.toml" => Some("vibevalley-media"),
            "crates/agent/Cargo.toml" => Some("vibevalley-agent"),
            _ => None,
        } {
            for forbidden in [
                "sea-orm",
                "sqlx",
                "vibevalley-server",
                "vibevalley-store-sql",
                "vibevalley-note",
                "vibevalley-media",
                "vibevalley-agent",
            ] {
                if forbidden != self_crate && file.text.contains(forbidden) {
                    violations.push(BoundaryViolation {
                        rule: BoundaryRule::SeaOrmBoundary,
                        file: file.path.clone(),
                        line: 1,
                        message: format!("L1 domain crate `{}` depends on forbidden crate `{forbidden}`", file.path),
                        fix: format!(
                            "Keep L1 domain crates (`note`, `farm`, `media`, `work`, `execution`) decoupled from `{forbidden}` and each other; invert persistence/cross-domain calls via narrow port traits or `crates/core`. See {TOPOLOGY_DOC}."
                        ),
                        details: Vec::new(),
                    });
                }
            }
            continue;
        }
        if file.path == "crates/store-sql/Cargo.toml" {
            if file.text.contains("vibevalley-server") {
                violations.push(BoundaryViolation {
                    rule: BoundaryRule::SpineNoModuleImport,
                    file: file.path.clone(),
                    line: 1,
                    message: "`crates/store-sql` depends upward on `vibevalley-server`".to_owned(),
                    fix: format!("Keep L2 `crates/store-sql` below `crates/server`. See {TOPOLOGY_DOC}."),
                    details: Vec::new(),
                });
            }
            continue;
        }
        if (file.path.starts_with("apps/mac/crates/") || file.path == "crates/workspace/Cargo.toml") && file.path.ends_with("/Cargo.toml") {
            if file.text.contains("vibevalley-server") {
                violations.push(BoundaryViolation {
                    rule: BoundaryRule::MacNoServerModuleImport,
                    file: file.path.clone(),
                    line: 1,
                    message: "desktop support crate depends on `vibevalley-server`".to_owned(),
                    fix: format!("Keep `apps/mac/crates/*` isolated from `vibevalley-server`. See {TOPOLOGY_DOC} Section 3.4."),
                    details: Vec::new(),
                });
            }
            continue;
        }

        if is_excluded_by_cfg_test(&file.path, &excluded_targets) {
            continue;
        }
        let Some((code, raw)) = preprocessed.get(&file.path) else {
            continue;
        };
        let index = LineIndex::new(raw);
        check_core_purity_source_file(&file.path, code, &index, &mut violations);
        if file.path.starts_with("v/") && file.path.contains("/src/") {
            check_kit_source_file(&file.path, code, &index, &mut violations);
            continue;
        }
        let tokens = tokenize_rust(code);
        let refs = extract_rust_path_refs(&tokens, Some("vibevalley_server"), false);

        check_no_legacy_dirs(&file.path, &mut violations);
        if file.path == "crates/server/src/context/port.rs" {
            violations.push(BoundaryViolation {
                rule: BoundaryRule::NoContextPortPatch,
                file: file.path.clone(),
                line: 1,
                message: "cycle-breaking `crates/server/src/context/port.rs` is forbidden; all cross-domain workflows belong in `orchestration/`".to_owned(),
                fix: format!("Delete `crates/server/src/context/port.rs` and lift cross-domain orchestration into `crates/server/src/orchestration/`. See {TOPOLOGY_DOC}."),
                details: Vec::new(),
            });
        }
        check_no_sea_orm_outside_service(&file.path, code, &index, &mut violations);
        check_no_db_outside_service(&file.path, &refs, &index, &mut violations);
        check_one_table_one_entity_file(&file.path, raw, &index, &mut violations);

        if is_spine_file(&file.path) {
            let mut seen_lines = BTreeSet::new();
            for path_ref in &refs {
                let Some(target) = spine_target_domain_path(&file.path, path_ref) else {
                    continue;
                };
                let line = index.line_at(path_ref.offset);
                if !seen_lines.insert(line) {
                    continue;
                }
                violations.push(BoundaryViolation {
                    rule: BoundaryRule::SpineNoModuleImport,
                    file: file.path.clone(),
                    line,
                    message: format!("server spine/gateway imports concrete module `{target}` ({})", index.snippet_at(line)),
                    fix: format!(
                        "Move the narrow port trait into `crates/server/src/context/port.rs` or `crates/server/src/gateway/api/` and wire implementations in `app.rs`. See {TOPOLOGY_DOC}."
                    ),
                    details: Vec::new(),
                });
            }
            continue;
        }

        if is_mac_source_file(&file.path) {
            let mut seen_lines = BTreeSet::new();
            let mac_source_mod = file.path.strip_prefix("apps/mac/src/").and_then(|rel| {
                if rel == "main.rs" || rel == "lib.rs" {
                    return None;
                }
                let first = rel.split('/').next()?;
                let name = first.strip_suffix(".rs").unwrap_or(first);
                is_snake_case_module_name(name).then(|| name.to_owned())
            });
            if let Some(ref src_mod) = mac_source_mod {
                mac_graph.entry(src_mod.clone()).or_default();
            }
            let mut seen_mac_edge = BTreeSet::new();
            for path_ref in &refs {
                if let Some(ref src_mod) = mac_source_mod
                    && path_ref.segments.first().is_some_and(|s| s == "crate")
                    && let Some(target_mod) = path_ref.segments.get(1)
                    && target_mod != src_mod
                    && is_snake_case_module_name(target_mod)
                {
                    let line = index.line_at(path_ref.offset);
                    if seen_mac_edge.insert((target_mod.clone(), line)) {
                        mac_graph
                            .entry(src_mod.clone())
                            .or_default()
                            .entry(target_mod.clone())
                            .or_default()
                            .push(EdgeOccurrence {
                                file: file.path.clone(),
                                line,
                                snippet: index.snippet_at(line).to_owned(),
                            });
                    }
                }
                if path_ref.segments.first().is_none_or(|s| s != "vibevalley_server") || path_ref.segments.get(1).is_none_or(|s| !is_server_internal_module(s))
                {
                    continue;
                }
                let line = index.line_at(path_ref.offset);
                if !seen_lines.insert(line) {
                    continue;
                }
                violations.push(BoundaryViolation {
                    rule: BoundaryRule::MacNoServerModuleImport,
                    file: file.path.clone(),
                    line,
                    message: format!(
                        "desktop host imports server internal module `{}` ({})",
                        path_ref.segments.join("::"),
                        index.snippet_at(line)
                    ),
                    fix: format!(
                        "Consume narrow ports from `vibevalley_server::gateway::api` or protocol types from `vibevalley_protocol` instead of `vibevalley_server::<domain>::*`. See {TOPOLOGY_DOC}."
                    ),
                    details: Vec::new(),
                });
            }
            continue;
        }

        let Some(source_module) = server_module_id_of_file(&file.path) else {
            continue;
        };
        let Some(file_mod_path) = server_file_module_path(&file.path) else {
            continue;
        };

        graph.entry(source_module.clone()).or_default();
        let Some(source_class) = classify_server_module(&source_module) else {
            violations.push(BoundaryViolation {
                rule: BoundaryRule::ServerLayerDag,
                file: file.path.clone(),
                line: 1,
                message: format!("server module `{source_module}` is not classified in the L1-L3 architecture layers"),
                fix: format!("Classify `{source_module}` in xtask/src/boundaries.rs and document its layer in {TOPOLOGY_DOC} Section 3.2."),
                details: Vec::new(),
            });
            continue;
        };

        let mut seen_edge_on_line = BTreeSet::new();
        for path_ref in &refs {
            let Some(resolved) = resolve_target_server_module(path_ref, &file_mod_path) else {
                continue;
            };
            let line = index.line_at(path_ref.offset);
            let snippet = index.snippet_at(line).to_owned();

            match resolved {
                TargetResolution::WildcardDomain(wildcard_domain) => {
                    let key = format!("*:{wildcard_domain}:{line}");
                    if !seen_edge_on_line.insert(key) {
                        continue;
                    }
                    let source_domain = source_module.split('/').next().unwrap_or("");
                    if wildcard_domain != source_domain {
                        violations.push(BoundaryViolation {
                            rule: BoundaryRule::ServerLayerDag,
                            file: file.path.clone(),
                            line,
                            message: format!(
                                "`{source_module}` ({}) uses wildcard import from domain `{wildcard_domain}` ({snippet})",
                                source_class.layer.as_str()
                            ),
                            fix: format!(
                                "Replace wildcard domain imports with explicit L1 or same-domain imports, or route cross-domain calls through App / SliceProjector / app/port.rs. See {TOPOLOGY_DOC} Section 3.2.1."
                            ),
                            details: Vec::new(),
                        });
                    }
                }
                TargetResolution::Module(target_module) => {
                    if target_module == source_module {
                        continue;
                    }
                    let dedup_key = format!("{target_module}:{line}");
                    if !seen_edge_on_line.insert(dedup_key) {
                        continue;
                    }

                    graph
                        .entry(source_module.clone())
                        .or_default()
                        .entry(target_module.clone())
                        .or_default()
                        .push(EdgeOccurrence {
                            file: file.path.clone(),
                            line,
                            snippet: snippet.clone(),
                        });
                    graph.entry(target_module.clone()).or_default();

                    let Some(target_class) = classify_server_module(&target_module) else {
                        violations.push(BoundaryViolation {
                            rule: BoundaryRule::ServerLayerDag,
                            file: file.path.clone(),
                            line,
                            message: format!("`{source_module}` imports unclassified server module `{target_module}` ({snippet})"),
                            fix: format!("Classify `{target_module}` in xtask/src/boundaries.rs and {TOPOLOGY_DOC} Section 3.2."),
                            details: Vec::new(),
                        });
                        continue;
                    };

                    if source_class.layer == Layer::L1 && matches!(target_class.layer, Layer::L2 | Layer::L3 | Layer::L4) {
                        violations.push(BoundaryViolation {
                            rule: BoundaryRule::ServerLayerDag,
                            file: file.path.clone(),
                            line,
                            message: format!(
                                "L1 module `{source_module}` imports {} module `{target_module}` ({snippet})",
                                target_class.layer.as_str()
                            ),
                            fix: format!(
                                "L1 modules must have zero upward dependencies; lift cross-domain orchestration into `crates/server/src/orchestration/` or mark slices dirty via StateFeed. See {TOPOLOGY_DOC}."
                            ),
                            details: Vec::new(),
                        });
                    } else if source_class.layer == Layer::L2 && matches!(target_class.layer, Layer::L3 | Layer::L4) {
                        violations.push(BoundaryViolation {
                            rule: BoundaryRule::ServerLayerDag,
                            file: file.path.clone(),
                            line,
                            message: format!(
                                "L2 module `{source_module}` imports {} module `{target_module}` ({snippet})",
                                target_class.layer.as_str()
                            ),
                            fix: format!(
                                "L2 deep domain modules must not import L3/L4 modules; lift cross-domain coordination into `crates/server/src/orchestration/`. See {TOPOLOGY_DOC}."
                            ),
                            details: Vec::new(),
                        });
                    } else if source_class.layer == Layer::L3 && target_class.layer == Layer::L4 {
                        violations.push(BoundaryViolation {
                            rule: BoundaryRule::ServerLayerDag,
                            file: file.path.clone(),
                            line,
                            message: format!("L3 module `{source_module}` imports L4 orchestration `{target_module}` ({snippet})"),
                            fix: format!(
                                "L3 agent modules must not import L4 `orchestration/`; keep orchestration strictly above deep domains. See {TOPOLOGY_DOC}."
                            ),
                            details: Vec::new(),
                        });
                    } else if source_class.layer == Layer::L2
                        && target_class.layer == Layer::L2
                        && let (Some(src_peer), Some(dst_peer)) = (source_class.peer_domain, target_class.peer_domain)
                        && src_peer != dst_peer
                    {
                        violations.push(BoundaryViolation {
                            rule: BoundaryRule::ServerLayerDag,
                            file: file.path.clone(),
                            line,
                            message: format!(
                                "L2 cross-domain import `{source_module}` ({}) -> `{target_module}` ({}) ({snippet})",
                                src_peer.as_str(),
                                dst_peer.as_str()
                            ),
                            fix: format!(
                                "L2 peer domains (`issue`, `note`, `agent/memory`, `connector`, `voice`, `cron`, `game`) must not import each other directly; coordinate them from `crates/server/src/orchestration/`. See {TOPOLOGY_DOC}."
                            ),
                            details: Vec::new(),
                        });
                    }
                }
            }
        }
    }

    let sccs = find_strongly_connected_components(&graph);
    for scc in sccs {
        let cycles = extract_cycles_from_scc(&scc, &graph);
        for cycle in cycles {
            let mut hops = Vec::with_capacity(cycle.len());
            let mut primary_file = "crates/server/src/lib.rs".to_owned();
            let mut primary_line = 1usize;
            for i in 0..cycle.len() {
                let from = &cycle[i];
                let to = &cycle[(i + 1) % cycle.len()];
                let occ = graph.get(from).and_then(|m| m.get(to)).and_then(|v| v.first());
                if i == 0
                    && let Some(first) = occ
                {
                    primary_file = first.file.clone();
                    primary_line = first.line;
                }
                let where_str = occ.map_or_else(|| "<unknown>".to_owned(), |o| format!("{}:{}: {}", o.file, o.line, o.snippet));
                hops.push(format!("{from} -> {to} ({where_str})"));
            }
            let cycle_label = format!("{} -> {}", cycle.join(" -> "), cycle[0]);
            violations.push(BoundaryViolation {
                rule: BoundaryRule::ServerModulesAcyclic,
                file: primary_file,
                line: primary_line,
                message: format!("directed cycle in server modules: {cycle_label}"),
                fix: format!(
                    "Break the module cycle by extracting shared data/ports downward or routing writes via App / Outbox / SliceProjector so crates/server/src/ domain modules form a strict DAG. See {TOPOLOGY_DOC} Section 3.2.2."
                ),
                details: hops,
            });
        }
    }

    let mac_modules: BTreeSet<String> = mac_graph.keys().cloned().collect();
    for edges in mac_graph.values_mut() {
        edges.retain(|target, _| mac_modules.contains(target));
    }
    for scc in find_strongly_connected_components(&mac_graph) {
        let cycles = extract_cycles_from_scc(&scc, &mac_graph);
        for cycle in cycles {
            let mut hops = Vec::with_capacity(cycle.len());
            let mut primary_file = "apps/mac/src/main.rs".to_owned();
            let mut primary_line = 1usize;
            for i in 0..cycle.len() {
                let from = &cycle[i];
                let to = &cycle[(i + 1) % cycle.len()];
                let occ = mac_graph.get(from).and_then(|m| m.get(to)).and_then(|v| v.first());
                if i == 0
                    && let Some(first) = occ
                {
                    primary_file = first.file.clone();
                    primary_line = first.line;
                }
                let where_str = occ.map_or_else(|| "<unknown>".to_owned(), |o| format!("{}:{}: {}", o.file, o.line, o.snippet));
                hops.push(format!("{from} -> {to} ({where_str})"));
            }
            let cycle_label = format!("{} -> {}", cycle.join(" -> "), cycle[0]);
            violations.push(BoundaryViolation {
                rule: BoundaryRule::MacModulesAcyclic,
                file: primary_file,
                line: primary_line,
                message: format!("directed cycle in desktop host modules: {cycle_label}"),
                fix: "Break the module cycle by extracting shared types/env/bus helpers into zero-dep leaf modules (`env`, `host_types`, `vdp_bus`) or wiring callbacks from `main.rs`/`shell` so `apps/mac/src/` forms a strict DAG.".to_owned(),
                details: hops,
            });
        }
    }

    // Rule: no in-memory entity shadow caches (`Mutex<Vec<Entity>>`) outside the SQL service layer.
    const SHADOW_ENTITIES: &[&str] = &[
        "Attachment",
        "Channel",
        "ChannelMessage",
        "ConnectorAccount",
        "Cron",
        "Issue",
        "MediaJob",
        "MediaLibraryItem",
        "Memory",
        "Note",
        "Pull",
        "RemoteDevice",
        "Session",
    ];
    for file in files {
        let in_domain_crate = file.path.ends_with(".rs")
            && (file.path.starts_with("crates/server/src/")
                || file.path.starts_with("crates/agent/src/")
                || file.path.starts_with("crates/note/src/")
                || file.path.starts_with("crates/media/src/"));
        if !in_domain_crate || file.path.starts_with("crates/store-sql/src/service/") || file.path.ends_with("_tests.rs") {
            continue;
        }
        let no_comments = strip_rust_comments_and_literals(&file.text);
        let stripped = strip_cfg_test_and_collect_excluded(&file.text, &no_comments, &file.path);
        for (idx, line) in stripped.code.lines().enumerate() {
            let compact: String = line.chars().filter(|c| !c.is_whitespace()).collect();
            for entity in SHADOW_ENTITIES {
                let needle = format!("Mutex<Vec<{entity}>>");
                if compact.contains(&needle) {
                    violations.push(BoundaryViolation {
                        rule: BoundaryRule::NoEntityShadowCache,
                        file: file.path.clone(),
                        line: idx + 1,
                        message: format!("in-memory entity shadow cache `{needle}` is forbidden outside the SQL service layer"),
                        fix: "Query the database directly via the domain service / host port instead of maintaining a `Mutex<Vec<Entity>>` shadow copy."
                            .to_owned(),
                        details: Vec::new(),
                    });
                }
            }
        }
    }

    violations
}

pub fn audit_workspace(root: &Path) -> Result<AuditBoundariesResult, String> {
    let files = walk_matching_files(
        root,
        &[
            "v",
            "crates/protocol",
            "crates/core",
            "crates/note",
            "crates/media",
            "crates/agent",
            "crates/store-sql",
            "crates/rich/src/engine/genui/runtime",
            "crates/server/src",
            "crates/workspace",
            "apps/mac/src",
        ],
        |rel| {
            matches!(
                rel,
                "crates/protocol/Cargo.toml"
                    | "crates/core/Cargo.toml"
                    | "crates/note/Cargo.toml"
                    | "crates/media/Cargo.toml"
                    | "crates/agent/Cargo.toml"
                    | "crates/store-sql/Cargo.toml"
                    | "crates/rich/src/engine/genui/runtime/state.rs"
            ) || (rel.starts_with("v/") && (rel.ends_with("/Cargo.toml") || (rel.contains("/src/") && rel.ends_with(".rs"))))
                || (rel.starts_with("crates/protocol/src/") && rel.ends_with(".rs"))
                || (rel.starts_with("crates/core/src/") && rel.ends_with(".rs"))
                || (rel.starts_with("crates/note/src/") && rel.ends_with(".rs"))
                || (rel.starts_with("crates/media/src/") && rel.ends_with(".rs"))
                || (rel.starts_with("crates/agent/src/") && rel.ends_with(".rs"))
                || (rel.starts_with("crates/store-sql/src/") && rel.ends_with(".rs"))
                || (rel.starts_with("crates/server/src/") && rel.ends_with(".rs"))
                || (rel.starts_with("apps/mac/src/") && rel.ends_with(".rs"))
                || (rel.starts_with("crates/workspace/") && (rel.ends_with(".rs") || rel.ends_with("/Cargo.toml")))
        },
    )?;
    let files_scanned = files.len();
    let violations = audit_files(&files);
    Ok(AuditBoundariesResult { files_scanned, violations })
}

pub fn format_violations(violations: &[BoundaryViolation]) -> String {
    let mut lines = Vec::new();
    for v in violations {
        lines.push(format!("[{}] {}:{}: {}", v.rule.as_str(), v.file, v.line, v.message));
        for detail in &v.details {
            lines.push(format!("  edge: {detail}"));
        }
        lines.push(format!("  Fix: {}", v.fix));
    }
    lines.join("\n")
}

pub fn run(root: &Path) -> Result<i32, String> {
    let result = audit_workspace(root)?;
    if !result.violations.is_empty() {
        let mut by_rule: BTreeMap<&str, usize> = BTreeMap::new();
        for v in &result.violations {
            *by_rule.entry(v.rule.as_str()).or_insert(0) += 1;
        }
        let summary = by_rule.iter().map(|(rule, count)| format!("{rule}={count}")).collect::<Vec<_>>().join(", ");
        eprintln!(
            "module boundaries: {} violation(s) ({summary})\n\n{}",
            result.violations.len(),
            format_violations(&result.violations)
        );
        return Ok(1);
    }
    println!(
        "module boundaries: {} files ok (kit Ring-0, spine, mac, L0-L3 DAG, acyclic, service/entity, flat layout)",
        result.files_scanned
    );
    Ok(0)
}

#[cfg(test)]
mod tests {
    use std::fs;
    use std::path::PathBuf;
    use std::sync::atomic::{AtomicU64, Ordering};

    use super::*;

    static NEXT_TEMP: AtomicU64 = AtomicU64::new(1);

    struct TempDir(PathBuf);

    impl TempDir {
        fn new(prefix: &str) -> Self {
            let n = NEXT_TEMP.fetch_add(1, Ordering::Relaxed);
            let dir = std::env::temp_dir().join(format!("{prefix}-{}-{n}", std::process::id()));
            fs::create_dir_all(&dir).unwrap();
            Self(dir)
        }

        fn write(&self, rel: &str, content: &str) {
            let full = self.0.join(rel);
            if let Some(parent) = full.parent() {
                fs::create_dir_all(parent).unwrap();
            }
            fs::write(full, content).unwrap();
        }
    }

    impl Drop for TempDir {
        fn drop(&mut self) {
            let _ = fs::remove_dir_all(&self.0);
        }
    }

    fn sf(path: &str, text: &str) -> SourceFile {
        SourceFile {
            path: path.to_owned(),
            text: text.to_owned(),
        }
    }

    #[test]
    fn classifies_l1_l2_peer_domains_and_l3_modules() {
        for l1 in [
            "setting",
            "provider",
            "repo",
            "storage",
            "debug",
            "machine",
            "runtime",
            "channel",
            "agent/profile",
        ] {
            assert_eq!(
                classify_server_module(l1),
                Some(ModuleClassification {
                    layer: Layer::L1,
                    peer_domain: None
                })
            );
        }

        assert_eq!(
            classify_server_module("issue"),
            Some(ModuleClassification {
                layer: Layer::L2,
                peer_domain: Some(PeerDomain::Issue)
            })
        );
        assert_eq!(
            classify_server_module("note"),
            Some(ModuleClassification {
                layer: Layer::L2,
                peer_domain: Some(PeerDomain::Note)
            })
        );
        assert_eq!(
            classify_server_module("agent/memory"),
            Some(ModuleClassification {
                layer: Layer::L2,
                peer_domain: Some(PeerDomain::Memory)
            })
        );
        assert_eq!(
            classify_server_module("connector"),
            Some(ModuleClassification {
                layer: Layer::L2,
                peer_domain: Some(PeerDomain::Connector)
            })
        );
        assert_eq!(
            classify_server_module("voice"),
            Some(ModuleClassification {
                layer: Layer::L2,
                peer_domain: Some(PeerDomain::Voice)
            })
        );

        assert_eq!(
            classify_server_module("cron"),
            Some(ModuleClassification {
                layer: Layer::L2,
                peer_domain: Some(PeerDomain::Cron)
            })
        );
        assert_eq!(
            classify_server_module("game"),
            Some(ModuleClassification {
                layer: Layer::L2,
                peer_domain: Some(PeerDomain::Game)
            })
        );

        for l3 in ["agent", "agent/drive", "agent/tool", "agent/mcp", "agent/orchestrator"] {
            assert_eq!(
                classify_server_module(l3),
                Some(ModuleClassification {
                    layer: Layer::L3,
                    peer_domain: None
                })
            );
        }
        assert_eq!(
            classify_server_module("orchestration"),
            Some(ModuleClassification {
                layer: Layer::L4,
                peer_domain: None
            })
        );
    }

    #[test]
    fn spine_no_module_import_fails_on_lib_context_db_service_and_gateway() {
        let files = vec![
            sf("crates/server/src/lib.rs", "use crate::voice::Voice;\npub struct Server;"),
            sf(
                "crates/server/src/context/api.rs",
                "pub trait Recall { fn x(&self) -> crate::agent::memory::Note; }",
            ),
            sf("crates/server/src/service/issue.rs", "use crate::issue::Board;\n"),
            sf("crates/server/src/app.rs", "use crate::issue::Board;\n"),
            sf("crates/server/src/router.rs", "use crate::note::Manager;\n"),
            sf("crates/server/src/db/mod.rs", "pub fn bad() -> crate::runtime::Runtime { todo!() }"),
            sf(
                "crates/server/src/gateway/api/mod.rs",
                "pub trait Server {\n    fn voice(&self) -> Option<Arc<crate::voice::Voice>>;\n}",
            ),
        ];

        let violations = audit_files(&files);
        let tags: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(
            tags,
            vec![
                "spine-no-module-import@crates/server/src/context/api.rs:1",
                "spine-no-module-import@crates/server/src/db/mod.rs:1",
                "spine-no-module-import@crates/server/src/gateway/api/mod.rs:2",
                "spine-no-module-import@crates/server/src/lib.rs:1",
                "spine-no-module-import@crates/server/src/service/issue.rs:1",
            ]
        );
        assert!(format_violations(&violations).contains("docs/architecture.md"));
    }

    #[test]
    fn spine_ignores_cfg_test_inline_and_external_submodules() {
        let files = vec![
            sf("crates/server/src/gateway/http/mod.rs", "use crate::Router;\n#[cfg(test)]\nmod tests;"),
            sf("crates/server/src/gateway/http/tests.rs", "use crate::storage::Storage;\n"),
            sf(
                "crates/server/src/lib.rs",
                "pub mod context;\n#[cfg(test)]\nmod tests { use crate::setting::Setting; }",
            ),
        ];
        assert!(audit_files(&files).is_empty());
    }

    #[test]
    fn mac_no_server_module_import_catches_use_and_inline_paths() {
        let files = vec![
            sf("apps/mac/src/live_voice.rs", "use vibevalley_server::voice::Voice;\n"),
            sf(
                "apps/mac/src/hosted/late.rs",
                "impl Server for LateServer {\n    fn voice(&self) -> Option<Arc<vibevalley_server::db::Database>> { None }\n}",
            ),
        ];
        let violations = audit_files(&files);
        let tags: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(
            tags,
            vec![
                "mac-no-server-module-import@apps/mac/src/hosted/late.rs:2",
                "mac-no-server-module-import@apps/mac/src/live_voice.rs:1",
            ]
        );
    }

    #[test]
    fn mac_allows_gateway_api_and_ignores_comments() {
        let files = vec![
            sf(
                "apps/mac/src/live_voice.rs",
                "use vibevalley_server::gateway::api::SharedLiveVoice;\n// doc comment mentioning vibevalley_server::voice::Voice\npub fn start(_voice: SharedLiveVoice) {}",
            ),
            sf(
                "apps/mac/src/hosted/late.rs",
                "fn voice(&self) -> Option<vibevalley_server::gateway::api::SharedLiveVoice> { None }",
            ),
        ];
        assert!(audit_files(&files).is_empty());
    }

    #[test]
    fn server_layer_dag_fails_on_upward_and_cross_domain_imports() {
        let files = vec![
            sf("crates/server/src/agent/profile/mod.rs", "use crate::agent::memory::Memory;\n"),
            sf("crates/server/src/setting.rs", "use crate::agent::orchestrator::Orchestrator;\n"),
            sf("crates/server/src/voice/mod.rs", "use crate::agent::orchestrator::Orchestrator;\n"),
            sf("crates/server/src/note/mod.rs", "use crate::issue::Board;\n"),
            sf("crates/server/src/issue/board.rs", "use crate::connector::Connector;\n"),
        ];
        let violations: Vec<String> = audit_files(&files)
            .into_iter()
            .filter(|v| v.rule == BoundaryRule::ServerLayerDag)
            .map(|v| format!("{}:{}", v.file, v.line))
            .collect();
        assert_eq!(
            violations,
            vec![
                "crates/server/src/agent/profile/mod.rs:1",
                "crates/server/src/issue/board.rs:1",
                "crates/server/src/note/mod.rs:1",
                "crates/server/src/setting.rs:1",
                "crates/server/src/voice/mod.rs:1",
            ]
        );
    }

    #[test]
    fn resolves_relative_super_imports_and_grouped_use_trees() {
        let files = vec![
            sf("crates/server/src/runtime/session/mod.rs", "use super::super::cron::Scheduler;\n"),
            sf("crates/server/src/storage/mod.rs", "use super::{note::Manager, issue::Board};\n"),
        ];
        let violations = audit_files(&files);
        assert_eq!(violations.len(), 3);
        assert!(violations.iter().all(|v| v.rule == BoundaryRule::ServerLayerDag));
    }

    #[test]
    fn passes_valid_l0_to_l3_dag_and_excluded_cfg_test_files() {
        let files = vec![
            sf("crates/server/src/setting.rs", "pub struct Setting;\n"),
            sf("crates/server/src/provider.rs", "use crate::setting::Setting;\n"),
            sf("crates/server/src/storage/mod.rs", "pub struct Storage;\n"),
            sf("crates/server/src/agent/profile/mod.rs", "use crate::runtime::Runtime;\n"),
            sf("crates/server/src/runtime/mod.rs", "use crate::storage::Storage;\n"),
            sf("crates/server/src/channel/mod.rs", "use crate::storage::Storage;\n"),
            sf(
                "crates/server/src/issue/board.rs",
                "use crate::channel::Chat;\nuse crate::repo::Repo;\nuse crate::runtime::Runtime;\n",
            ),
            sf("crates/server/src/note/mod.rs", "use crate::setting::Setting;\nuse crate::storage::Storage;\n"),
            sf(
                "crates/server/src/connector/bridge.rs",
                "use crate::channel::Chat;\n#[cfg(test)]\n#[path = \"bridge_test.rs\"]\nmod tests;",
            ),
            sf("crates/server/src/connector/bridge_test.rs", "use crate::issue::Board;\n"),
            sf("crates/server/src/agent/tool/mod.rs", "use crate::agent::profile::Profile;\n"),
            sf("crates/server/src/agent/orchestrator/mod.rs", "use crate::agent::tool::ToolRegistry;\n"),
            sf("crates/server/src/agent/mcp/mod.rs", "use crate::context::api::Mcp;\n"),
            sf("crates/server/src/game.rs", "use crate::repo::Repo;\n"),
            sf("crates/server/src/cron/mod.rs", "use crate::context::Context;\n"),
            sf(
                "crates/server/src/orchestration/cron.rs",
                "use crate::cron::Scheduler;\nuse crate::issue::Board;\nuse crate::agent::Orchestrator;\n",
            ),
        ];
        assert!(audit_files(&files).is_empty());

        let forbidden_port = vec![sf("crates/server/src/context/port.rs", "pub trait Patch {}\n")];
        assert_eq!(
            audit_files(&forbidden_port).iter().map(|v| v.rule).collect::<Vec<_>>(),
            vec![BoundaryRule::NoContextPortPatch]
        );
        let reverse_orch = vec![sf("crates/server/src/agent/tool/plan.rs", "use crate::orchestration::CronWorkflow;\n")];
        assert_eq!(
            audit_files(&reverse_orch).iter().map(|v| v.rule).collect::<Vec<_>>(),
            vec![BoundaryRule::ServerLayerDag]
        );
    }

    #[test]
    fn detects_2_node_and_3_node_module_cycles() {
        let two_node = vec![
            sf("crates/server/src/issue/mod.rs", "use crate::runtime::Runtime;\n"),
            sf("crates/server/src/runtime/mod.rs", "use crate::issue::Board;\n"),
        ];
        let violations: Vec<_> = audit_files(&two_node)
            .into_iter()
            .filter(|v| v.rule == BoundaryRule::ServerModulesAcyclic)
            .collect();
        assert_eq!(violations.len(), 1);
        assert!(violations[0].message.contains("issue -> runtime -> issue"));
        let formatted = format_violations(&violations);
        assert!(formatted.contains("crates/server/src/issue/mod.rs:1"));
        assert!(formatted.contains("crates/server/src/runtime/mod.rs:1"));

        let three_node = vec![
            sf("crates/server/src/agent/orchestrator/mod.rs", "use crate::agent::tool::ToolRegistry;\n"),
            sf("crates/server/src/agent/tool/mod.rs", "use crate::agent::mcp::Resource;\n"),
            sf("crates/server/src/agent/mcp/mod.rs", "use crate::agent::orchestrator::Orchestrator;\n"),
        ];
        let violations = audit_files(&three_node);
        assert_eq!(violations.len(), 1);
        assert_eq!(violations[0].rule, BoundaryRule::ServerModulesAcyclic);
        assert!(violations[0].message.contains("agent/mcp -> agent/orchestrator -> agent/tool -> agent/mcp"));
    }

    #[test]
    fn enforces_sea_orm_boundary_one_table_per_entity_and_no_legacy_dirs() {
        let files = vec![
            sf(
                "crates/server/src/service/issue.rs",
                "use sea_orm::EntityTrait;\nuse crate::db::entity::issue;\n",
            ),
            sf("crates/server/src/issue/board.rs", "use sea_orm::EntityTrait;\nuse crate::db::entity::issue;\n"),
            sf("crates/server/src/db/mod.rs", "#[cfg(test)]\nmod tests { use crate::db::entity::channel; }\n"),
            sf(
                "crates/server/src/db/entity/issue.rs",
                "v_db::sql_table! { pub cols (\"issue\") -> Row { pub id: String } }",
            ),
            sf(
                "crates/server/src/db/entity/wrong_name.rs",
                "v_db::sql_table! { pub cols (\"other\") -> Row { pub id: String } }",
            ),
            sf("crates/server/src/work/old.rs", "pub struct Old;\n"),
        ];
        let violations = audit_files(&files);
        let tags: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(
            tags,
            vec![
                "one-table-one-entity-file@crates/server/src/db/entity/wrong_name.rs:1",
                "no-sea-orm-outside-service@crates/server/src/issue/board.rs:1",
                "no-sea-orm-outside-service@crates/server/src/issue/board.rs:2",
                "no-legacy-dirs@crates/server/src/work/old.rs:1",
            ]
        );
    }

    #[test]
    fn enforces_server_db_boundary_outside_service() {
        let files = vec![
            sf("crates/server/src/service/mod.rs", "pub(crate) use crate::db::{DatabaseConfig, DbError, Tx};\n"),
            sf("crates/server/src/db/mod.rs", "use crate::db::DbError;\n"),
            sf(
                "crates/server/src/agent/memory/mod.rs",
                "#[cfg(test)]\nmod tests {\n    use crate::db::DbBackend;\n}\n",
            ),
            sf("crates/server/src/issue/board.rs", "use crate::db::DbError;\n"),
            sf(
                "crates/server/src/runtime/mod.rs",
                "use super::db::Tx;\npub fn bad() { let _ = crate::db::DatabaseConfig::default(); }\n",
            ),
            sf("crates/server/src/context/mod.rs", "use crate::db::error::internal_db;\n"),
        ];
        let violations = audit_files(&files);
        let tags: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(
            tags,
            vec![
                "no-db-outside-service@crates/server/src/context/mod.rs:1",
                "no-db-outside-service@crates/server/src/issue/board.rs:1",
                "no-db-outside-service@crates/server/src/runtime/mod.rs:1",
                "no-db-outside-service@crates/server/src/runtime/mod.rs:2",
            ]
        );
        assert!(format_violations(&violations).contains("crate::service::"));
    }

    #[test]
    fn audits_workspace_from_disk() {
        let dir = TempDir::new("vv-boundaries");
        dir.write("crates/server/src/lib.rs", "pub mod context;\n");
        dir.write("crates/server/src/context/api.rs", "pub trait LiveVoicePort {}\n");
        dir.write("crates/server/src/gateway/api/mod.rs", "pub trait Server {}\n");
        dir.write("crates/server/src/setting.rs", "pub struct Setting;\n");
        dir.write("crates/server/src/repo/mod.rs", "use crate::context::Context;\n");
        dir.write("apps/mac/src/live_voice.rs", "use vibevalley_server::gateway::api::SharedLiveVoice;\n");

        let clean = audit_workspace(&dir.0).unwrap();
        assert_eq!(clean.files_scanned, 6);
        assert!(clean.violations.is_empty());

        dir.write(
            "apps/mac/src/hosted/late.rs",
            "fn voice(&self) -> Option<vibevalley_server::voice::Voice> { None }\n",
        );
        let dirty = audit_workspace(&dir.0).unwrap();
        assert_eq!(
            dirty.violations.iter().map(|v| v.rule).collect::<Vec<_>>(),
            vec![BoundaryRule::MacNoServerModuleImport]
        );
    }

    #[test]
    fn enforces_mac_modules_acyclic_dag() {
        let acyclic = vec![
            sf("apps/mac/src/env.rs", "pub fn version() -> &'static str { \"1\" }\n"),
            sf("apps/mac/src/hosted/mod.rs", "pub fn ver() -> &'static str { crate::env::version() }\n"),
            sf("apps/mac/src/shell/mod.rs", "pub fn run() { let _ = crate::hosted::ver(); }\n"),
            sf("apps/mac/src/main.rs", "fn main() { crate::shell::run(); }\n"),
        ];
        assert!(audit_files(&acyclic).is_empty());

        let cyclic = vec![
            sf("apps/mac/src/hosted/view.rs", "pub fn f() { crate::shell::g(); }\n"),
            sf("apps/mac/src/shell/mod.rs", "pub fn g() { crate::hosted::view::f(); }\n"),
        ];
        let violations = audit_files(&cyclic);
        assert_eq!(violations.len(), 1);
        assert_eq!(violations[0].rule, BoundaryRule::MacModulesAcyclic);
        assert!(violations[0].message.contains("hosted -> shell -> hosted"));
    }

    #[test]
    fn enforces_ring0_kit_product_orm_and_global_state_boundaries() {
        let clean = vec![
            sf("v/core/Cargo.toml", "[dependencies]\ntokio = { workspace = true }\n"),
            sf("v/core/src/rt/runtime.rs", "static RUNTIME: OnceLock<Runtime> = OnceLock::new();\n"),
        ];
        assert!(audit_files(&clean).is_empty());

        let dirty = vec![
            sf(
                "v/core/Cargo.toml",
                "[dependencies]\nvibevalley-protocol = { path = \"../protocol\" }\nsea-orm = { workspace = true }\n",
            ),
            sf(
                "v/core/src/bad.rs",
                "use vibevalley_core::Clock;\n#[derive(DeriveEntityModel)]\npub struct Model;\nstatic BAD: OnceLock<Mutex<Vec<u8>>> = OnceLock::new();\nstatic mut MUT_GLOBAL: usize = 0;\n",
            ),
        ];
        let violations = audit_files(&dirty);
        let tags: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(
            tags,
            vec![
                "kit-zero-product-import@v/core/Cargo.toml:2",
                "kit-zero-orm-entity@v/core/Cargo.toml:3",
                "kit-zero-product-import@v/core/src/bad.rs:1",
                "kit-zero-orm-entity@v/core/src/bad.rs:2",
                "kit-no-global-state@v/core/src/bad.rs:4",
                "kit-no-global-state@v/core/src/bad.rs:5",
            ]
        );
    }

    #[test]
    fn zero_trust_canary_negative_and_empty_scan() {
        let empty = TempDir::new("vv-bound-canary-empty");
        let empty_res = audit_workspace(&empty.0).unwrap();
        assert_eq!(empty_res.files_scanned, 0);

        let dirty = TempDir::new("vv-bound-canary-dirty");
        dirty.write("crates/server/src/context/leak.rs", "use crate::issue::Board;\n");
        let dirty_res = audit_workspace(&dirty.0).unwrap();
        assert_eq!(dirty_res.files_scanned, 1);
        assert_eq!(dirty_res.violations.len(), 1);
        assert_eq!(dirty_res.violations[0].rule, BoundaryRule::SpineNoModuleImport);
        assert_eq!(run(&dirty.0), Ok(1));
    }

    #[test]
    fn enforces_no_entity_shadow_cache_outside_service() {
        let clean = vec![sf("crates/server/src/cron/service.rs", "pub struct Scheduler { host: Arc<dyn CronHost> }\n")];
        assert!(audit_files(&clean).is_empty());

        let dirty = vec![
            sf("crates/server/src/cron/service.rs", "pub struct Scheduler { crons: Mutex<Vec<Cron>> }\n"),
            sf("crates/server/src/issue/board.rs", "pub struct Board { cache: Mutex<Vec<Issue>> }\n"),
        ];
        let violations = audit_files(&dirty);
        assert_eq!(violations.len(), 2);
        assert!(violations.iter().all(|v| v.rule == BoundaryRule::NoEntityShadowCache));
    }

    #[test]
    fn enforces_tla_grade_core_and_state_machine_purity() {
        let clean = vec![
            sf(
                "crates/core/Cargo.toml",
                "[dependencies]\nserde = { workspace = true }\n[dev-dependencies]\nproptest = { workspace = true }\n",
            ),
            sf("crates/core/src/rules.rs", "pub fn step(state: i64, now_ms: i64) -> i64 { state + now_ms }\n"),
            sf(
                "crates/core/src/i18n.rs",
                "use std::sync::{OnceLock, RwLock};\nstatic L: OnceLock<RwLock<String>> = OnceLock::new();\n",
            ),
            sf("crates/media/src/state.rs", "pub fn transition(x: u8) -> u8 { x + 1 }\n"),
        ];
        assert!(audit_files(&clean).is_empty());

        let dirty = vec![
            sf("crates/core/Cargo.toml", "[dependencies]\ntokio = { workspace = true }\n"),
            sf(
                "crates/core/src/rules.rs",
                "pub async fn bad() { let _ = std::fs::read(\"x\"); fut().await; let _ = SystemTime::now(); }\n",
            ),
            sf("crates/media/src/state.rs", "pub struct Impure { lock: Mutex<u8> }\n"),
        ];
        let violations = audit_files(&dirty);
        assert_eq!(violations.len(), 5);
        assert!(violations.iter().all(|v| v.rule == BoundaryRule::CorePurity));
    }

    #[test]
    fn enforces_no_direct_kit_owned_third_party_deps_outside_kit() {
        let clean = vec![
            sf(
                "v/core/Cargo.toml",
                "[dependencies]\naxum = { workspace = true, optional = true }\nreqwest = { workspace = true, optional = true }\ntokio-tungstenite = { workspace = true, optional = true }\nparking_lot = { workspace = true }\narc-swap = { workspace = true }\ntokio-stream = { workspace = true, optional = true }\nrustls = { workspace = true }\n",
            ),
            sf(
                "crates/agent/brain/Cargo.toml",
                "[dependencies]\nrmcp = { version = \"3.12.0\", features = [\"transport-streamable-http-client-reqwest\", \"reqwest-tls-no-provider\"] }\nvibevalley-kit = { workspace = true, features = [\"net\"] }\n",
            ),
            sf(
                "crates/server/Cargo.toml",
                "[dependencies]\nvibevalley-kit = { workspace = true, features = [\"net\"] }\n",
            ),
            sf(
                "apps/mac/Cargo.toml",
                "[dependencies]\nvibevalley-kit = { workspace = true, features = [\"net\"] }\n",
            ),
        ];
        assert!(audit_files(&clean).is_empty());

        let dirty = vec![
            sf(
                "crates/note/Cargo.toml",
                "[features]\nservice = [\"dep:reqwest\"]\n[dependencies]\nreqwest = { workspace = true, optional = true }\narc-swap = { workspace = true }\n",
            ),
            sf(
                "crates/server/Cargo.toml",
                "[dependencies]\naxum = { workspace = true }\ntokio-stream = { workspace = true }\nrustls = { workspace = true }\nsha2 = { workspace = true }\nhex = { workspace = true }\nsubtle = { workspace = true }\ntokio-util = { workspace = true }\n",
            ),
            sf(
                "apps/mac/Cargo.toml",
                "[dependencies]\nreqwest = { workspace = true }\naxum = { workspace = true }\ntokio-tungstenite = { workspace = true }\nparking_lot = { workspace = true }\n",
            ),
        ];
        let violations = audit_files(&dirty);
        let tags: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(
            tags,
            vec![
                "no-direct-reqwest@apps/mac/Cargo.toml:2",
                "no-direct-axum@apps/mac/Cargo.toml:3",
                "no-direct-tokio-tungstenite@apps/mac/Cargo.toml:4",
                "no-direct-parking-lot@apps/mac/Cargo.toml:5",
                "no-direct-reqwest@crates/note/Cargo.toml:2",
                "no-direct-reqwest@crates/note/Cargo.toml:4",
                "no-direct-arc-swap@crates/note/Cargo.toml:5",
                "no-direct-axum@crates/server/Cargo.toml:2",
                "no-direct-tokio-stream@crates/server/Cargo.toml:3",
                "no-direct-rustls@crates/server/Cargo.toml:4",
                "no-direct-sha2@crates/server/Cargo.toml:5",
                "no-direct-hex@crates/server/Cargo.toml:6",
                "no-direct-subtle@crates/server/Cargo.toml:7",
                "no-direct-tokio-util@crates/server/Cargo.toml:8",
            ]
        );
    }
}
