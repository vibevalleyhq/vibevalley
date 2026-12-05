//! Incremental persistent codebase fact index (`.ward/index.v1`).
//!
//! Indexes Rust, TypeScript/TSX, TOML, JSON, and Markdown files once across CPU cores,
//! caching stripped surfaces, `prod_loc` / `prod_tokens`, `syn` cognitive complexity,
//! struct `LCOM4` cohesion, `.await`-across-lock hazards, and normalized AST clone shingles
//! keyed by `(rel_path, byte_len, sha256_128)`.

use std::collections::{BTreeSet, HashMap};
use std::fs;
use std::path::Path;
use std::time::Instant;

use serde::{Deserialize, Serialize};
use sha2::{Digest, Sha256};
use syn::visit::Visit;

use crate::config::WardConfig;
use crate::scan::{
    any_glob_matches, blank_in_place, is_excluded_by_cfg_test, is_ident_char, is_ident_start, is_test_file_path, par_map, strip_cfg_test,
    strip_rust_comments_and_literals, strip_ts_comments_keep_strings, tokenize_code,
};

const INDEX_DIR: &str = ".ward";
const INDEX_FILE: &str = "index.v1";
const INDEX_MAGIC: &[u8; 8] = b"WARDIDX1";

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
pub enum FileKind {
    Rust,
    Ts,
    Toml,
    Markdown,
    Json,
    Other,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct FnMetric {
    pub name: String,
    pub line: u32,
    pub cognitive: u32,
    pub is_async: bool,
    pub await_while_locked: bool,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct StructCohesion {
    pub name: String,
    pub line: u32,
    pub methods: u32,
    pub fields: u32,
    pub lcom4: u32,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
struct PersistedEntry {
    path: String,
    byte_len: u64,
    hash_lo: u64,
    hash_hi: u64,
    kind: FileKind,
    no_comments: String,
    cfg_ranges: Vec<(u32, u32)>,
    excluded_submodules: Vec<String>,
    prod_loc: u32,
    test_loc: u32,
    prod_tokens: u32,
    mutex_count: u32,
    rwlock_count: u32,
    fn_metrics: Vec<FnMetric>,
    struct_cohesion: Vec<StructCohesion>,
    shingles: Vec<(u64, u32)>,
}

pub struct IndexedFile {
    pub path: String,
    pub kind: FileKind,
    pub byte_len: usize,
    pub raw: String,
    pub no_comments: String,
    pub prod_code: String,
    pub is_cfg_test_excluded: bool,
    pub is_test_file: bool,
    pub is_generated: bool,
    pub is_exempt_data: bool,
    pub prod_loc: usize,
    pub test_loc: usize,
    pub prod_tokens: usize,
    pub mutex_count: usize,
    pub rwlock_count: usize,
    pub fn_metrics: Vec<FnMetric>,
    pub struct_cohesion: Vec<StructCohesion>,
    pub shingles: Vec<(u64, u32)>,
}

pub struct WardIndex {
    pub files: Vec<IndexedFile>,
    pub cache_hits: usize,
    pub reindexed: usize,
    pub elapsed_ms: f64,
}

impl WardIndex {
    pub fn load_or_build(root: &Path, cfg: &WardConfig) -> Result<Self, String> {
        let started = Instant::now();
        let rel_paths = collect_workspace_files(root, cfg)?;

        let index_path = root.join(INDEX_DIR).join(INDEX_FILE);
        let prev_map: HashMap<String, PersistedEntry> = fs::read(&index_path).ok().and_then(|bytes| decode_persisted(&bytes)).unwrap_or_default();

        let raw_files: Result<Vec<(String, String)>, String> = par_map(&rel_paths, 32, |rel| {
            let full = root.join(rel);
            fs::read_to_string(&full)
                .map(|raw| (rel.clone(), raw))
                .map_err(|e| format!("ward index: cannot read {}: {e}", full.display()))
        })
        .into_iter()
        .collect();
        let raw_files = raw_files?;

        let computed: Vec<(PersistedEntry, String, bool)> = par_map(&raw_files, 16, |(rel, raw)| {
            let (h_lo, h_hi) = sha256_128(raw.as_bytes());
            if let Some(hit) = prev_map.get(rel)
                && hit.byte_len == raw.len() as u64
                && hit.hash_lo == h_lo
                && hit.hash_hi == h_hi
            {
                return (hit.clone(), raw.clone(), true);
            }
            let built = analyze_file(rel, raw, h_lo, h_hi);
            (built, raw.clone(), false)
        });

        let mut cache_hits = 0usize;
        let mut reindexed = 0usize;
        let mut excluded_mods = BTreeSet::new();
        for (entry, _, was_hit) in &computed {
            if *was_hit {
                cache_hits += 1;
            } else {
                reindexed += 1;
            }
            for sub in &entry.excluded_submodules {
                excluded_mods.insert(sub.clone());
            }
        }

        if reindexed > 0 || prev_map.len() != computed.len() {
            let ward_dir = root.join(INDEX_DIR);
            if fs::create_dir_all(&ward_dir).is_ok() {
                let persisted: Vec<&PersistedEntry> = computed.iter().map(|(e, _, _)| e).collect();
                let encoded = encode_persisted(&persisted);
                let tmp = ward_dir.join(format!("{INDEX_FILE}.tmp.{}", std::process::id()));
                if fs::write(&tmp, encoded).is_ok() {
                    let _ = fs::rename(&tmp, index_path);
                }
            }
        }

        let files = par_map(&computed, 16, |(entry, raw, _)| {
            let is_cfg_excl = entry.kind == FileKind::Rust && is_excluded_by_cfg_test(&entry.path, &excluded_mods);
            let is_test = is_cfg_excl || is_test_file_path(&entry.path);
            let is_gen = is_generated_path(&entry.path);
            let is_exempt = any_glob_matches(&cfg.workspace.exempt_data, &entry.path);
            let prod_code = if entry.cfg_ranges.is_empty() {
                entry.no_comments.clone()
            } else {
                let mut buf = entry.no_comments.as_bytes().to_vec();
                for &(s, e) in &entry.cfg_ranges {
                    blank_in_place(&mut buf, s as usize, e as usize);
                }
                String::from_utf8(buf).expect("valid UTF-8")
            };
            let (prod_loc, test_loc, prod_tokens) = if is_test {
                (0, (entry.prod_loc + entry.test_loc) as usize, 0)
            } else if is_gen || is_exempt {
                (0, 0, 0)
            } else {
                (entry.prod_loc as usize, entry.test_loc as usize, entry.prod_tokens as usize)
            };
            IndexedFile {
                path: entry.path.clone(),
                kind: entry.kind,
                byte_len: raw.len(),
                raw: raw.clone(),
                no_comments: entry.no_comments.clone(),
                prod_code,
                is_cfg_test_excluded: is_cfg_excl,
                is_test_file: is_test,
                is_generated: is_gen,
                is_exempt_data: is_exempt,
                prod_loc,
                test_loc,
                prod_tokens,
                mutex_count: if is_test { 0 } else { entry.mutex_count as usize },
                rwlock_count: if is_test { 0 } else { entry.rwlock_count as usize },
                fn_metrics: if is_test || is_gen || is_exempt {
                    Vec::new()
                } else {
                    entry.fn_metrics.clone()
                },
                struct_cohesion: if is_test || is_gen || is_exempt {
                    Vec::new()
                } else {
                    entry.struct_cohesion.clone()
                },
                shingles: if is_test || is_gen || is_exempt { Vec::new() } else { entry.shingles.clone() },
            }
        });

        Ok(Self {
            files,
            cache_hits,
            reindexed,
            elapsed_ms: started.elapsed().as_secs_f64() * 1000.0,
        })
    }
}

fn is_generated_path(path: &str) -> bool {
    path.ends_with(".gen.ts")
        || path.ends_with(".gen.tsx")
        || path.ends_with(".d.ts")
        || path == "packages/i18n/src/catalogs.ts"
        || path == "packages/protocol/src/client.ts"
        || path.contains("/fixtures/")
        || path.ends_with(".story.tsx")
        || path.ends_with("/story.tsx")
        || path.contains("/stories/")
}

fn classify_kind(path: &str) -> Option<FileKind> {
    if path.ends_with(".rs") {
        Some(FileKind::Rust)
    } else if path.ends_with(".ts") || path.ends_with(".tsx") || path.ends_with(".mjs") || path.ends_with(".mts") {
        Some(FileKind::Ts)
    } else if path.ends_with("Cargo.toml") || path.ends_with(".toml") {
        Some(FileKind::Toml)
    } else if path.ends_with(".md") {
        Some(FileKind::Markdown)
    } else if path.ends_with("package.json") || path.ends_with("theme.json") || path.ends_with("tokens.json") {
        Some(FileKind::Json)
    } else {
        None
    }
}

fn collect_workspace_files(root: &Path, cfg: &WardConfig) -> Result<Vec<String>, String> {
    let mut out = BTreeSet::new();
    for top in ["Cargo.toml", "AGENTS.md", "README.md", "package.json", "vite.config.ts"] {
        if root.join(top).is_file() {
            out.insert(top.to_owned());
        }
    }
    for sub in &cfg.workspace.roots {
        let dir = root.join(sub);
        if dir.is_dir() {
            walk_dir(root, &dir, &cfg.workspace.ignore, &mut out)?;
        }
    }
    Ok(out.into_iter().collect())
}

fn walk_dir(root: &Path, dir: &Path, ignore: &[String], out: &mut BTreeSet<String>) -> Result<(), String> {
    let entries = fs::read_dir(dir).map_err(|e| format!("ward index: read_dir {}: {e}", dir.display()))?;
    for entry in entries {
        let entry = entry.map_err(|e| e.to_string())?;
        let name = entry.file_name();
        let name_s = name.to_string_lossy();
        if matches!(
            name_s.as_ref(),
            "target" | "node_modules" | ".git" | ".ward" | ".nsh" | "dist" | "build-shell" | ".build" | "coverage"
        ) {
            continue;
        }
        let path = entry.path();
        let rel = path.strip_prefix(root).map_err(|e| e.to_string())?.to_string_lossy().replace('\\', "/");
        let ft = entry.file_type().map_err(|e| e.to_string())?;
        if ft.is_dir() {
            if any_glob_matches(ignore, &format!("{rel}/x")) {
                continue;
            }
            walk_dir(root, &path, ignore, out)?;
        } else if ft.is_file() && classify_kind(&rel).is_some() && !any_glob_matches(ignore, &rel) {
            out.insert(rel);
        }
    }
    Ok(())
}

fn sha256_128(bytes: &[u8]) -> (u64, u64) {
    let digest = Sha256::digest(bytes);
    let lo = u64::from_le_bytes(digest[0..8].try_into().unwrap());
    let hi = u64::from_le_bytes(digest[8..16].try_into().unwrap());
    (lo, hi)
}

fn analyze_file(path: &str, raw: &str, hash_lo: u64, hash_hi: u64) -> PersistedEntry {
    let kind = classify_kind(path).unwrap_or(FileKind::Other);
    match kind {
        FileKind::Rust => {
            let no_comments = strip_rust_comments_and_literals(raw);
            let (prod_code, cfg_ranges, excluded_submodules) = strip_cfg_test(raw, &no_comments, path);
            let total_non_comment_loc = no_comments.lines().filter(|l| !l.trim().is_empty()).count() as u32;
            let prod_loc = prod_code.lines().filter(|l| !l.trim().is_empty()).count() as u32;
            let test_loc = total_non_comment_loc.saturating_sub(prod_loc);
            let toks = tokenize_code(&prod_code);
            let prod_tokens = toks.len() as u32;
            let (mutex_count, rwlock_count) = count_locks(&prod_code);
            let (fn_metrics, struct_cohesion) = analyze_rust_ast(&prod_code);
            let shingles = compute_shingles(&prod_code, true);
            PersistedEntry {
                path: path.to_owned(),
                byte_len: raw.len() as u64,
                hash_lo,
                hash_hi,
                kind,
                no_comments,
                cfg_ranges,
                excluded_submodules,
                prod_loc,
                test_loc,
                prod_tokens,
                mutex_count,
                rwlock_count,
                fn_metrics,
                struct_cohesion,
                shingles,
            }
        }
        FileKind::Ts => {
            let no_comments = strip_ts_comments_keep_strings(raw);
            let prod_loc = no_comments.lines().filter(|l| !l.trim().is_empty()).count() as u32;
            let prod_tokens = count_lexical_tokens(&no_comments) as u32;
            let shingles = compute_shingles(&no_comments, false);
            PersistedEntry {
                path: path.to_owned(),
                byte_len: raw.len() as u64,
                hash_lo,
                hash_hi,
                kind,
                no_comments,
                cfg_ranges: Vec::new(),
                excluded_submodules: Vec::new(),
                prod_loc,
                test_loc: 0,
                prod_tokens,
                mutex_count: 0,
                rwlock_count: 0,
                fn_metrics: Vec::new(),
                struct_cohesion: Vec::new(),
                shingles,
            }
        }
        _ => PersistedEntry {
            path: path.to_owned(),
            byte_len: raw.len() as u64,
            hash_lo,
            hash_hi,
            kind,
            no_comments: String::new(),
            cfg_ranges: Vec::new(),
            excluded_submodules: Vec::new(),
            prod_loc: 0,
            test_loc: 0,
            prod_tokens: 0,
            mutex_count: 0,
            rwlock_count: 0,
            fn_metrics: Vec::new(),
            struct_cohesion: Vec::new(),
            shingles: Vec::new(),
        },
    }
}

fn count_locks(prod_code: &str) -> (u32, u32) {
    let mut mutex = 0u32;
    let mut rwlock = 0u32;
    for line in prod_code.lines() {
        mutex += line.matches("Mutex<").count() as u32;
        rwlock += line.matches("RwLock<").count() as u32;
    }
    (mutex, rwlock)
}

fn count_lexical_tokens(code: &str) -> usize {
    let bytes = code.as_bytes();
    let mut count = 0usize;
    let mut i = 0usize;
    while i < bytes.len() {
        let b = bytes[i];
        if b.is_ascii_whitespace() {
            i += 1;
        } else if is_ident_start(b) || b.is_ascii_digit() {
            count += 1;
            i += 1;
            while i < bytes.len() && is_ident_char(bytes[i]) {
                i += 1;
            }
        } else if b == b'"' || b == b'\'' || b == b'`' {
            let q = b;
            count += 1;
            i += 1;
            while i < bytes.len() {
                if bytes[i] == b'\\' {
                    i = (i + 2).min(bytes.len());
                    continue;
                }
                let c = bytes[i];
                i += 1;
                if c == q {
                    break;
                }
            }
        } else {
            count += 1;
            i += 1;
        }
    }
    count
}

fn compute_shingles(code: &str, is_rust: bool) -> Vec<(u64, u32)> {
    const WINDOW: usize = 6;
    let mut norm_lines: Vec<(u64, u32, usize)> = Vec::new();
    for (idx, line) in code.lines().enumerate() {
        let t = line.trim();
        if t.is_empty() || t.starts_with("use ") || t.starts_with("import ") || t == "{" || t == "}" || t == "};" {
            continue;
        }
        let mut h: u64 = 0xcbf29ce484222325;
        let mut tok_count = 0usize;
        let bytes = t.as_bytes();
        let mut i = 0usize;
        while i < bytes.len() {
            if bytes[i].is_ascii_whitespace() {
                i += 1;
                continue;
            }
            if is_ident_start(bytes[i]) {
                let start = i;
                i += 1;
                while i < bytes.len() && is_ident_char(bytes[i]) {
                    i += 1;
                }
                let word = &t[start..i];
                let tag: &[u8] = if is_keyword(word, is_rust) { word.as_bytes() } else { b"$I" };
                for &b in tag {
                    h = (h ^ u64::from(b)).wrapping_mul(0x100000001b3);
                }
                tok_count += 1;
            } else {
                h = (h ^ u64::from(bytes[i])).wrapping_mul(0x100000001b3);
                tok_count += 1;
                i += 1;
            }
        }
        if tok_count >= 2 {
            norm_lines.push((h, (idx + 1) as u32, tok_count));
        }
    }
    if norm_lines.len() < WINDOW {
        return Vec::new();
    }
    let mut out = Vec::with_capacity(norm_lines.len() - WINDOW + 1);
    let lang_salt: u64 = if is_rust { 1 } else { 2 };
    for w in norm_lines.windows(WINDOW) {
        let total_toks: usize = w.iter().map(|x| x.2).sum();
        if total_toks < WINDOW * 4 {
            continue;
        }
        let mut sh: u64 = 0xcbf29ce484222325 ^ lang_salt;
        for &(lh, _, _) in w {
            sh = (sh ^ lh).wrapping_mul(0x100000001b3);
        }
        out.push((sh, w[0].1));
    }
    out
}

fn is_keyword(w: &str, is_rust: bool) -> bool {
    if is_rust {
        matches!(
            w,
            "fn" | "pub"
                | "async"
                | "await"
                | "let"
                | "mut"
                | "if"
                | "else"
                | "match"
                | "for"
                | "while"
                | "loop"
                | "return"
                | "struct"
                | "enum"
                | "impl"
                | "Some"
                | "None"
                | "Ok"
                | "Err"
        )
    } else {
        matches!(
            w,
            "function" | "const" | "let" | "if" | "else" | "switch" | "case" | "for" | "while" | "return" | "async" | "await" | "export" | "new"
        )
    }
}

fn analyze_rust_ast(prod_code: &str) -> (Vec<FnMetric>, Vec<StructCohesion>) {
    let Ok(ast) = syn::parse_file(prod_code) else {
        return (Vec::new(), Vec::new());
    };
    let line_idx = crate::scan::LineIndex::new(prod_code);
    let mut fns = Vec::new();
    let mut struct_fields: HashMap<String, (u32, BTreeSet<String>)> = HashMap::new();
    let mut struct_methods: HashMap<String, Vec<BTreeSet<String>>> = HashMap::new();

    for item in &ast.items {
        match item {
            syn::Item::Fn(f) => {
                fns.push(measure_fn(&f.sig, &f.block, &line_idx));
            }
            syn::Item::Struct(s) => {
                let mut fields = BTreeSet::new();
                for field in &s.fields {
                    if let Some(id) = &field.ident {
                        fields.insert(id.to_string());
                    }
                }
                if fields.len() >= 2 {
                    let line = approx_ident_line(prod_code, &s.ident.to_string(), &line_idx);
                    struct_fields.insert(s.ident.to_string(), (line, fields));
                }
            }
            syn::Item::Impl(imp) => {
                let self_name = if let syn::Type::Path(tp) = imp.self_ty.as_ref() {
                    tp.path.segments.last().map(|s| s.ident.to_string())
                } else {
                    None
                };
                for sub in &imp.items {
                    if let syn::ImplItem::Fn(m) = sub {
                        fns.push(measure_fn(&m.sig, &m.block, &line_idx));
                        if imp.trait_.is_none()
                            && let Some(ref sname) = self_name
                            && m.sig.receiver().is_some()
                        {
                            let mut accessed = SelfFieldVisitor::default();
                            accessed.visit_block(&m.block);
                            if !accessed.fields.is_empty() {
                                struct_methods.entry(sname.clone()).or_default().push(accessed.fields);
                            }
                        }
                    }
                }
            }
            _ => {}
        }
    }

    let mut cohesion = Vec::new();
    for (name, (line, fields)) in struct_fields {
        let Some(methods) = struct_methods.get(&name) else { continue };
        if methods.len() < 4 {
            continue;
        }
        let lcom4 = compute_lcom4(methods);
        if lcom4 >= 2 {
            cohesion.push(StructCohesion {
                name,
                line,
                methods: methods.len() as u32,
                fields: fields.len() as u32,
                lcom4: lcom4 as u32,
            });
        }
    }

    (fns, cohesion)
}

fn approx_ident_line(code: &str, name: &str, idx: &crate::scan::LineIndex<'_>) -> u32 {
    code.find(name).map_or(1, |off| idx.line_at(off) as u32)
}

fn measure_fn(sig: &syn::Signature, block: &syn::Block, idx: &crate::scan::LineIndex<'_>) -> FnMetric {
    struct CogVisitor {
        depth: u32,
        score: u32,
        saw_lock_guard: bool,
        await_while_locked: bool,
    }
    impl<'ast> Visit<'ast> for CogVisitor {
        fn visit_local(&mut self, node: &'ast syn::Local) {
            if let Some(init) = &node.init {
                let s = quote::ToTokens::to_token_stream(&init.expr).to_string();
                if (s.contains(". lock (") || s.contains(". read (") || s.contains(". write (")) && !matches!(node.pat, syn::Pat::Wild(_)) {
                    self.saw_lock_guard = true;
                }
            }
            syn::visit::visit_local(self, node);
        }
        fn visit_expr(&mut self, e: &'ast syn::Expr) {
            match e {
                syn::Expr::If(_) | syn::Expr::Match(_) | syn::Expr::ForLoop(_) | syn::Expr::While(_) | syn::Expr::Loop(_) => {
                    self.score += 1 + self.depth;
                    self.depth += 1;
                    syn::visit::visit_expr(self, e);
                    self.depth -= 1;
                }
                syn::Expr::Binary(b) if matches!(b.op, syn::BinOp::And(_) | syn::BinOp::Or(_)) => {
                    self.score += 1;
                    syn::visit::visit_expr(self, e);
                }
                syn::Expr::Await(_) => {
                    if self.saw_lock_guard {
                        self.await_while_locked = true;
                    }
                    syn::visit::visit_expr(self, e);
                }
                syn::Expr::Call(c) => {
                    if quote::ToTokens::to_token_stream(&c.func).to_string() == "drop" {
                        self.saw_lock_guard = false;
                    }
                    syn::visit::visit_expr(self, e);
                }
                _ => syn::visit::visit_expr(self, e),
            }
        }
    }
    let mut v = CogVisitor {
        depth: 0,
        score: 0,
        saw_lock_guard: false,
        await_while_locked: false,
    };
    v.visit_block(block);
    let name = sig.ident.to_string();
    FnMetric {
        line: approx_ident_line(idx.snippet_at(1), &name, idx).max(1),
        name,
        cognitive: v.score,
        is_async: sig.asyncness.is_some(),
        await_while_locked: sig.asyncness.is_some() && v.await_while_locked,
    }
}

#[derive(Default)]
struct SelfFieldVisitor {
    fields: BTreeSet<String>,
}

impl<'ast> Visit<'ast> for SelfFieldVisitor {
    fn visit_expr_field(&mut self, node: &'ast syn::ExprField) {
        if let syn::Expr::Path(p) = node.base.as_ref()
            && p.path.is_ident("self")
            && let syn::Member::Named(id) = &node.member
        {
            self.fields.insert(id.to_string());
        }
        syn::visit::visit_expr_field(self, node);
    }
}

fn compute_lcom4(methods: &[BTreeSet<String>]) -> usize {
    let n = methods.len();
    let mut visited = vec![false; n];
    let mut comps = 0usize;
    for i in 0..n {
        if visited[i] {
            continue;
        }
        comps += 1;
        let mut stack = vec![i];
        visited[i] = true;
        while let Some(u) = stack.pop() {
            for v in 0..n {
                if !visited[v] && !methods[u].is_disjoint(&methods[v]) {
                    visited[v] = true;
                    stack.push(v);
                }
            }
        }
    }
    comps
}

fn encode_persisted(entries: &[&PersistedEntry]) -> Vec<u8> {
    let json = serde_json::to_vec(entries).unwrap_or_default();
    let mut out = Vec::with_capacity(8 + json.len());
    out.extend_from_slice(INDEX_MAGIC);
    out.extend_from_slice(&json);
    out
}

fn decode_persisted(bytes: &[u8]) -> Option<HashMap<String, PersistedEntry>> {
    if bytes.len() < 8 || &bytes[..8] != INDEX_MAGIC {
        return None;
    }
    let list: Vec<PersistedEntry> = serde_json::from_slice(&bytes[8..]).ok()?;
    Some(list.into_iter().map(|e| (e.path.clone(), e)).collect())
}
