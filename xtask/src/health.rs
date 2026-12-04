//! VibeValley Rust AST System Health Checkup (`cargo xtask health` / `just rust-health`).
//!
//! Uses `syn` AST parsing across `crates/` (excluding `#[cfg(test)]` items/files) to produce
//! a system-wide medical checkup tailored to recurring VibeValley architecture diseases:
//!   1. Locked & Bloated State Machines + LCOM4 field-cluster decomposition
//!   2. High-Risk Async / Multi-Lock / Deep-Nesting Functions (fn-level)
//!   3. Single-Impl & Zero-Impl Production Traits
//!   4. Swallowed Async Errors (`let _ = ..await`) & Non-Edge `serde_json::Value` Signatures
//!   5. Single-Writer Multiplicity (Outbox Topic Multi-Registration / Overwrite Suspects)
//!   6. Implicit State Invariants (Struct Bool/Option Co-Occurrence Jaccard Coupling)

use std::collections::{BTreeMap, BTreeSet, HashMap, HashSet};
use std::fs;
use std::path::Path;

use serde::Serialize;
use syn::visit::{self, Visit};
use syn::{
    Attribute, BinOp, Expr, ExprAwait, ExprBinary, ExprField, ExprForLoop, ExprIf, ExprLoop, ExprMatch, ExprMethodCall, ExprWhile, Field, Fields,
    GenericArgument, ImplItem, ImplItemFn, Item, ItemFn, ItemImpl, ItemMod, ItemStruct, ItemTrait, Local, Member, Pat, PathArguments, ReturnType, Stmt, Type,
    TypePath,
};

#[derive(Debug, Clone)]
pub struct HealthOptions {
    pub top: usize,
    pub json: bool,
    pub crate_filter: Option<String>,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct HealthReport {
    pub summary: HealthSummary,
    pub state_machines: Vec<StateMachineFinding>,
    pub risky_functions: Vec<FunctionFinding>,
    pub single_impl_traits: Vec<TraitFinding>,
    pub swallowed_error_files: Vec<SwallowedErrorFile>,
    pub value_boundary_leaks: Vec<ValueLeakFinding>,
    pub multi_writer_topics: Vec<MultiWriterFinding>,
    pub implicit_invariants: Vec<ImplicitInvariantFinding>,
    pub bloated_boundary_fns: Vec<BoundaryFnFinding>,
    pub variant_clusters: Vec<VariantClusterFinding>,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct HealthSummary {
    pub files_parsed: usize,
    pub parse_errors: usize,
    pub total_structs: usize,
    pub total_functions: usize,
    pub total_traits: usize,
    pub locked_or_bloated_structs: usize,
    pub risky_functions: usize,
    pub single_or_zero_impl_traits: usize,
    pub total_swallowed_awaits: usize,
    pub non_edge_value_signatures: usize,
    pub multi_writer_topics: usize,
    pub implicit_invariant_pairs: usize,
    pub bloated_boundary_fns: usize,
    pub variant_clusters: usize,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct StateMachineFinding {
    pub file: String,
    pub name: String,
    pub locked: bool,
    pub fields: usize,
    pub bools: usize,
    pub options: usize,
    pub state_bits: usize,
    pub lcom4_clusters: usize,
    pub clusters: Vec<Vec<String>>,
    pub score: usize,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct FunctionFinding {
    pub file: String,
    pub name: String,
    pub is_async: bool,
    pub cognitive: usize,
    pub max_nesting: usize,
    pub awaits: usize,
    pub locks: usize,
    pub swallowed_awaits: usize,
    pub risk_score: usize,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct TraitFinding {
    pub file: String,
    pub name: String,
    pub prod_impls: usize,
    pub test_impls: usize,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct SwallowedErrorFile {
    pub file: String,
    pub swallowed_awaits: usize,
    pub unwrap_or_defaults: usize,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ValueLeakFinding {
    pub file: String,
    pub function: String,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct MultiWriterFinding {
    pub topic: String,
    pub files: Vec<String>,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ImplicitInvariantFinding {
    pub file: String,
    pub struct_name: String,
    pub field_a: String,
    pub field_b: String,
    pub co_occur: usize,
    pub union_methods: usize,
    pub jaccard_pct: usize,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct BoundaryFnFinding {
    pub file: String,
    pub name: String,
    pub params: usize,
    pub bools: usize,
    pub options: usize,
    pub score: usize,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct VariantClusterFinding {
    pub file: String,
    pub base: String,
    pub variants: Vec<String>,
}

fn has_cfg_test(attrs: &[Attribute]) -> bool {
    attrs.iter().any(|attr| {
        if !attr.path().is_ident("cfg") {
            return false;
        }
        let mut found = false;
        let _ = attr.parse_nested_meta(|meta| {
            if meta.path.is_ident("test") {
                found = true;
            }
            Ok(())
        });
        found
    })
}

fn has_serde_derive(attrs: &[Attribute]) -> bool {
    attrs.iter().any(|attr| {
        if !attr.path().is_ident("derive") {
            return false;
        }
        let mut found = false;
        let _ = attr.parse_nested_meta(|meta| {
            if meta.path.is_ident("Serialize") || meta.path.is_ident("Deserialize") {
                found = true;
            }
            Ok(())
        });
        found
    })
}

fn is_skipped_path(rel: &str) -> bool {
    rel.contains("/tests/")
        || rel.ends_with("/tests.rs")
        || rel.ends_with("_tests.rs")
        || rel.contains("/benches/")
        || rel.contains("/examples/")
        || rel.contains("/fake/")
        || rel.contains("/fixtures/")
}

fn collect_rust_files(root: &Path, dir: &Path, crate_filter: Option<&str>, out: &mut Vec<String>) {
    let Ok(entries) = fs::read_dir(dir) else { return };
    let mut entries: Vec<_> = entries.filter_map(Result::ok).collect();
    entries.sort_by_key(|e| e.file_name());
    for entry in entries {
        let path = entry.path();
        let name = entry.file_name();
        let name_str = name.to_string_lossy();
        if path.is_dir() {
            if matches!(name_str.as_ref(), "target" | ".git" | "node_modules" | "generated") {
                continue;
            }
            collect_rust_files(root, &path, crate_filter, out);
        } else if path.extension().and_then(|e| e.to_str()) == Some("rs") {
            let rel = path.strip_prefix(root).unwrap_or(&path).to_string_lossy().replace('\\', "/");
            if is_skipped_path(&rel) {
                continue;
            }
            if let Some(cf) = crate_filter {
                let prefix = format!("crates/{cf}/");
                if !rel.starts_with(&prefix) {
                    continue;
                }
            }
            out.push(rel);
        }
    }
}

fn last_type_ident(ty: &Type) -> Option<String> {
    match ty {
        Type::Path(tp) => tp.path.segments.last().map(|s| s.ident.to_string()),
        Type::Reference(r) => last_type_ident(&r.elem),
        _ => None,
    }
}

fn extract_locked_inner_types(ty: &Type, out: &mut HashSet<String>) {
    if let Type::Path(TypePath { path, .. }) = ty {
        for seg in &path.segments {
            let ident = seg.ident.to_string();
            if let PathArguments::AngleBracketed(args) = &seg.arguments {
                let is_lock = matches!(ident.as_str(), "Mutex" | "RwLock" | "AsyncMutex" | "AsyncRwLock");
                for arg in &args.args {
                    if let GenericArgument::Type(inner) = arg {
                        if is_lock && let Some(inner_name) = last_type_ident(inner) {
                            out.insert(inner_name);
                        }
                        extract_locked_inner_types(inner, out);
                    }
                }
            }
        }
    }
}

fn type_contains_json_value(ty: &Type) -> bool {
    match ty {
        Type::Path(tp) => {
            let segs: Vec<String> = tp.path.segments.iter().map(|s| s.ident.to_string()).collect();
            if segs.ends_with(&["serde_json".to_string(), "Value".to_string()]) || (segs.len() == 1 && segs[0] == "Value") {
                return true;
            }
            tp.path.segments.iter().any(|seg| match &seg.arguments {
                PathArguments::AngleBracketed(args) => args.args.iter().any(|a| match a {
                    GenericArgument::Type(inner) => type_contains_json_value(inner),
                    _ => false,
                }),
                _ => false,
            })
        }
        Type::Reference(r) => type_contains_json_value(&r.elem),
        Type::Slice(s) => type_contains_json_value(&s.elem),
        Type::Tuple(t) => t.elems.iter().any(type_contains_json_value),
        _ => false,
    }
}

fn is_json_value_edge_file(rel: &str) -> bool {
    rel.starts_with("crates/protocol/")
        || rel.starts_with("crates/cli/")
        || rel.starts_with("crates/server/src/router/")
        || rel.starts_with("crates/server/src/debug/")
        || rel.starts_with("crates/server/src/agent/tool/")
        || rel.starts_with("crates/mcp/")
        || rel.starts_with("crates/agent/oar/")
        || rel.starts_with("crates/engines/")
}

struct StructInfo {
    file: String,
    name: String,
    field_names: Vec<String>,
    state_field_names: Vec<String>,
    bools: usize,
    options: usize,
    is_serde_dto: bool,
}

struct FnVisitor {
    nesting: usize,
    max_nesting: usize,
    cognitive: usize,
    awaits: usize,
    locks: usize,
    swallowed_awaits: usize,
    unwrap_or_defaults: usize,
    accessed_fields: BTreeSet<String>,
    outbox_topics: Vec<String>,
}

impl FnVisitor {
    fn new() -> Self {
        Self {
            nesting: 0,
            max_nesting: 0,
            cognitive: 0,
            awaits: 0,
            locks: 0,
            swallowed_awaits: 0,
            unwrap_or_defaults: 0,
            accessed_fields: BTreeSet::new(),
            outbox_topics: Vec::new(),
        }
    }

    fn enter_branch(&mut self) {
        self.cognitive += 1 + self.nesting;
        self.nesting += 1;
        if self.nesting > self.max_nesting {
            self.max_nesting = self.nesting;
        }
    }

    fn exit_branch(&mut self) {
        self.nesting = self.nesting.saturating_sub(1);
    }
}

fn expr_mentions_outbox(expr: &Expr) -> bool {
    match expr {
        Expr::Field(ExprField { member: Member::Named(id), .. }) => id == "outbox",
        Expr::Path(p) => p.path.segments.last().is_some_and(|s| s.ident == "outbox"),
        Expr::Reference(r) => expr_mentions_outbox(&r.expr),
        _ => false,
    }
}

fn extract_topic_name(expr: &Expr) -> Option<String> {
    match expr {
        Expr::Path(p) => p.path.segments.last().map(|s| s.ident.to_string()),
        Expr::Lit(syn::ExprLit { lit: syn::Lit::Str(s), .. }) => Some(s.value()),
        _ => None,
    }
}

fn expr_contains_await(expr: &Expr) -> bool {
    struct AwaitFinder(bool);
    impl<'ast> Visit<'ast> for AwaitFinder {
        fn visit_expr_await(&mut self, _: &'ast ExprAwait) {
            self.0 = true;
        }
    }
    let mut f = AwaitFinder(false);
    f.visit_expr(expr);
    f.0
}

impl<'ast> Visit<'ast> for FnVisitor {
    fn visit_expr_if(&mut self, node: &'ast ExprIf) {
        self.enter_branch();
        self.visit_expr(&node.cond);
        self.visit_block(&node.then_branch);
        self.exit_branch();
        if let Some((_, else_expr)) = &node.else_branch {
            match else_expr.as_ref() {
                Expr::If(else_if) => {
                    // `else if` adds +1 without extra nesting penalty.
                    self.cognitive += 1;
                    self.visit_expr(&else_if.cond);
                    self.nesting += 1;
                    if self.nesting > self.max_nesting {
                        self.max_nesting = self.nesting;
                    }
                    self.visit_block(&else_if.then_branch);
                    self.exit_branch();
                    if let Some((_, next_else)) = &else_if.else_branch {
                        self.visit_expr(next_else);
                    }
                }
                other => {
                    self.visit_expr(other);
                }
            }
        }
    }

    fn visit_expr_match(&mut self, node: &'ast ExprMatch) {
        self.enter_branch();
        self.visit_expr(&node.expr);
        for arm in &node.arms {
            if let Some((_, guard)) = &arm.guard {
                self.cognitive += 1;
                self.visit_expr(guard);
            }
            self.visit_expr(&arm.body);
        }
        self.exit_branch();
    }

    fn visit_expr_for_loop(&mut self, node: &'ast ExprForLoop) {
        self.enter_branch();
        self.visit_expr(&node.expr);
        self.visit_block(&node.body);
        self.exit_branch();
    }

    fn visit_expr_while(&mut self, node: &'ast ExprWhile) {
        self.enter_branch();
        self.visit_expr(&node.cond);
        self.visit_block(&node.body);
        self.exit_branch();
    }

    fn visit_expr_loop(&mut self, node: &'ast ExprLoop) {
        self.enter_branch();
        self.visit_block(&node.body);
        self.exit_branch();
    }

    fn visit_expr_binary(&mut self, node: &'ast ExprBinary) {
        if matches!(node.op, BinOp::And(_) | BinOp::Or(_)) {
            self.cognitive += 1;
        }
        visit::visit_expr_binary(self, node);
    }

    fn visit_expr_await(&mut self, node: &'ast ExprAwait) {
        self.awaits += 1;
        visit::visit_expr_await(self, node);
    }

    fn visit_expr_method_call(&mut self, node: &'ast ExprMethodCall) {
        let name = node.method.to_string();
        if matches!(name.as_str(), "lock" | "read" | "write" | "try_lock") {
            self.locks += 1;
        } else if matches!(name.as_str(), "unwrap_or_default") {
            self.unwrap_or_defaults += 1;
        } else if name == "register"
            && expr_mentions_outbox(&node.receiver)
            && let Some(first_arg) = node.args.first()
            && let Some(topic) = extract_topic_name(first_arg)
        {
            self.outbox_topics.push(topic);
        }
        visit::visit_expr_method_call(self, node);
    }

    fn visit_expr_field(&mut self, node: &'ast ExprField) {
        if let Member::Named(ident) = &node.member {
            self.accessed_fields.insert(ident.to_string());
        }
        visit::visit_expr_field(self, node);
    }

    fn visit_stmt(&mut self, stmt: &'ast Stmt) {
        if let Stmt::Local(Local {
            pat: Pat::Wild(_),
            init: Some(init),
            ..
        }) = stmt
            && expr_contains_await(&init.expr)
        {
            self.swallowed_awaits += 1;
        }
        visit::visit_stmt(self, stmt);
    }
}

struct FileCollector<'a> {
    rel: &'a str,
    in_test_mod: bool,
    structs: Vec<StructInfo>,
    locked_types: HashSet<String>,
    traits: Vec<(String, String)>,
    trait_impls: Vec<(String, bool)>,
    functions: Vec<FunctionFinding>,
    file_fn_field_sets: Vec<BTreeSet<String>>,
    swallowed_awaits: usize,
    unwrap_or_defaults: usize,
    value_leaks: Vec<ValueLeakFinding>,
    outbox_topics: Vec<String>,
    boundary_fns: Vec<BoundaryFnFinding>,
    pub_fn_names: Vec<String>,
}

impl<'a> FileCollector<'a> {
    fn new(rel: &'a str) -> Self {
        Self {
            rel,
            in_test_mod: false,
            structs: Vec::new(),
            locked_types: HashSet::new(),
            traits: Vec::new(),
            trait_impls: Vec::new(),
            functions: Vec::new(),
            file_fn_field_sets: Vec::new(),
            swallowed_awaits: 0,
            unwrap_or_defaults: 0,
            value_leaks: Vec::new(),
            outbox_topics: Vec::new(),
            boundary_fns: Vec::new(),
            pub_fn_names: Vec::new(),
        }
    }

    fn inspect_fn(&mut self, name: String, is_pub: bool, sig: &syn::Signature, block: &syn::Block) {
        if self.in_test_mod {
            return;
        }
        if is_pub && !self.rel.starts_with("crates/engines/") {
            self.pub_fn_names.push(name.clone());
            let mut params = 0usize;
            let mut bools = 0usize;
            let mut options = 0usize;
            for arg in &sig.inputs {
                if let syn::FnArg::Typed(pt) = arg {
                    params += 1;
                    if let Some(ty_name) = last_type_ident(&pt.ty) {
                        if matches!(ty_name.as_str(), "bool" | "AtomicBool") {
                            bools += 1;
                        } else if ty_name == "Option" {
                            options += 1;
                        }
                    }
                }
            }
            let bits = bools + options;
            if params >= 6 || bits >= 3 {
                let score = params * 2 + bools * 5 + options * 3;
                self.boundary_fns.push(BoundaryFnFinding {
                    file: self.rel.to_string(),
                    name: name.clone(),
                    params,
                    bools,
                    options,
                    score,
                });
            }
        }
        if !is_json_value_edge_file(self.rel) {
            let has_value_input = sig.inputs.iter().any(|arg| match arg {
                syn::FnArg::Typed(pt) => type_contains_json_value(&pt.ty),
                syn::FnArg::Receiver(_) => false,
            });
            let has_value_ret = match &sig.output {
                ReturnType::Default => false,
                ReturnType::Type(_, ty) => type_contains_json_value(ty),
            };
            if has_value_input || has_value_ret {
                self.value_leaks.push(ValueLeakFinding {
                    file: self.rel.to_string(),
                    function: name.clone(),
                });
            }
        }

        let mut fv = FnVisitor::new();
        fv.visit_block(block);
        self.swallowed_awaits += fv.swallowed_awaits;
        self.unwrap_or_defaults += fv.unwrap_or_defaults;
        self.outbox_topics.extend(fv.outbox_topics);
        if !fv.accessed_fields.is_empty() {
            self.file_fn_field_sets.push(fv.accessed_fields);
        }

        let is_async = sig.asyncness.is_some();
        let risk_score = fv.cognitive + fv.awaits * 6 + fv.locks * 10 + fv.max_nesting.saturating_sub(3) * 12;
        self.functions.push(FunctionFinding {
            file: self.rel.to_string(),
            name,
            is_async,
            cognitive: fv.cognitive,
            max_nesting: fv.max_nesting,
            awaits: fv.awaits,
            locks: fv.locks,
            swallowed_awaits: fv.swallowed_awaits,
            risk_score,
        });
    }
}

impl<'ast> Visit<'ast> for FileCollector<'_> {
    fn visit_item_mod(&mut self, node: &'ast ItemMod) {
        let was_test = self.in_test_mod;
        if has_cfg_test(&node.attrs) {
            self.in_test_mod = true;
        }
        visit::visit_item_mod(self, node);
        self.in_test_mod = was_test;
    }

    fn visit_item_struct(&mut self, node: &'ast ItemStruct) {
        if self.in_test_mod || has_cfg_test(&node.attrs) {
            return;
        }
        let mut field_names = Vec::new();
        let mut state_field_names = Vec::new();
        let mut bools = 0;
        let mut options = 0;
        if let Fields::Named(named) = &node.fields {
            for Field { ident, ty, .. } in &named.named {
                extract_locked_inner_types(ty, &mut self.locked_types);
                let field_name = ident.as_ref().map(ToString::to_string);
                if let Some(ref name) = field_name {
                    field_names.push(name.clone());
                }
                if let Some(ty_name) = last_type_ident(ty) {
                    if matches!(ty_name.as_str(), "bool" | "AtomicBool") {
                        bools += 1;
                        if let Some(name) = field_name {
                            state_field_names.push(name);
                        }
                    } else if ty_name == "Option" {
                        options += 1;
                        if let Some(name) = field_name {
                            state_field_names.push(name);
                        }
                    }
                }
            }
        }
        self.structs.push(StructInfo {
            file: self.rel.to_string(),
            name: node.ident.to_string(),
            field_names,
            state_field_names,
            bools,
            options,
            is_serde_dto: has_serde_derive(&node.attrs),
        });
    }

    fn visit_item_trait(&mut self, node: &'ast ItemTrait) {
        if self.in_test_mod || has_cfg_test(&node.attrs) {
            return;
        }
        self.traits.push((self.rel.to_string(), node.ident.to_string()));
    }

    fn visit_item_impl(&mut self, node: &'ast ItemImpl) {
        let is_test = self.in_test_mod || has_cfg_test(&node.attrs);
        if let Some((_, trait_path, _)) = &node.trait_
            && let Some(seg) = trait_path.segments.last()
        {
            self.trait_impls.push((seg.ident.to_string(), !is_test));
        }
        if is_test {
            return;
        }
        let owner = last_type_ident(&node.self_ty).unwrap_or_else(|| "impl".to_string());
        for item in &node.items {
            if let ImplItem::Fn(ImplItemFn { attrs, vis, sig, block, .. }) = item {
                if has_cfg_test(attrs) {
                    continue;
                }
                let is_pub = !matches!(vis, syn::Visibility::Inherited);
                self.inspect_fn(format!("{owner}::{}", sig.ident), is_pub, sig, block);
                visit::visit_block(self, block);
            }
        }
    }

    fn visit_item_fn(&mut self, node: &'ast ItemFn) {
        if self.in_test_mod || has_cfg_test(&node.attrs) {
            return;
        }
        let is_pub = !matches!(node.vis, syn::Visibility::Inherited);
        self.inspect_fn(node.sig.ident.to_string(), is_pub, &node.sig, &node.block);
        // Recurse into block so local `impl Trait for LocalStruct` items are counted.
        visit::visit_block(self, &node.block);
    }

    fn visit_item(&mut self, item: &'ast Item) {
        visit::visit_item(self, item);
    }
}

/// Computes LCOM4 field-cluster decomposition for a struct's fields given the per-method
/// field access sets in the same file. Methods touching >70% of all fields (constructors /
/// full resets) are excluded so they do not spuriously glue unrelated subsystems together.
fn compute_lcom4_clusters(field_names: &[String], fn_field_sets: &[BTreeSet<String>]) -> Vec<Vec<String>> {
    if field_names.is_empty() {
        return Vec::new();
    }
    let known: HashSet<&str> = field_names.iter().map(String::as_str).collect();
    let mut adj: BTreeMap<&str, BTreeSet<&str>> = BTreeMap::new();
    for f in field_names {
        adj.insert(f.as_str(), BTreeSet::new());
    }
    let max_method_fields = ((field_names.len() as f64) * 0.7).ceil() as usize;

    for accessed in fn_field_sets {
        let relevant: Vec<&str> = accessed.iter().map(String::as_str).filter(|f| known.contains(f)).collect();
        if relevant.len() < 2 || relevant.len() > max_method_fields {
            continue;
        }
        for i in 0..relevant.len() {
            for j in (i + 1)..relevant.len() {
                let a = relevant[i];
                let b = relevant[j];
                if let Some(set) = adj.get_mut(a) {
                    set.insert(b);
                }
                if let Some(set) = adj.get_mut(b) {
                    set.insert(a);
                }
            }
        }
    }

    let mut visited: HashSet<&str> = HashSet::new();
    let mut clusters: Vec<Vec<String>> = Vec::new();
    for f in field_names {
        let start = f.as_str();
        if !visited.insert(start) {
            continue;
        }
        let mut stack = vec![start];
        let mut comp = Vec::new();
        while let Some(cur) = stack.pop() {
            comp.push(cur.to_string());
            if let Some(neighbors) = adj.get(cur) {
                for &next in neighbors {
                    if visited.insert(next) {
                        stack.push(next);
                    }
                }
            }
        }
        comp.sort();
        clusters.push(comp);
    }
    clusters.sort_by(|a, b| b.len().cmp(&a.len()).then_with(|| a.cmp(b)));
    clusters
}

pub fn analyze(root: &Path, opts: &HealthOptions) -> HealthReport {
    let mut rust_files = Vec::new();
    collect_rust_files(root, &root.join("crates"), opts.crate_filter.as_deref(), &mut rust_files);
    // When scanning the full workspace, also collect trait impls from `apps/` so host-side
    // implementations (e.g. `apps/mac` implementing `HostDebugBridge` / `Outlet`) are counted.
    let mut app_rust_files = Vec::new();
    if opts.crate_filter.is_none() {
        collect_rust_files(root, &root.join("apps"), None, &mut app_rust_files);
    }

    let mut files_parsed = 0usize;
    let mut parse_errors = 0usize;
    let mut all_structs: Vec<(StructInfo, Vec<BTreeSet<String>>)> = Vec::new();
    let mut locked_types: HashSet<String> = HashSet::new();
    let mut all_traits: Vec<(String, String)> = Vec::new();
    let mut trait_prod_impls: HashMap<String, usize> = HashMap::new();
    let mut trait_test_impls: HashMap<String, usize> = HashMap::new();
    let mut all_functions: Vec<FunctionFinding> = Vec::new();
    let mut swallowed_files: Vec<SwallowedErrorFile> = Vec::new();
    let mut total_swallowed_awaits = 0usize;
    let mut value_leaks: Vec<ValueLeakFinding> = Vec::new();
    let mut outbox_topic_files: BTreeMap<String, BTreeSet<String>> = BTreeMap::new();
    let mut bloated_boundary_fns: Vec<BoundaryFnFinding> = Vec::new();
    let mut variant_clusters: Vec<VariantClusterFinding> = Vec::new();

    for rel in &rust_files {
        let Ok(src) = fs::read_to_string(root.join(rel)) else { continue };
        let Ok(parsed) = syn::parse_file(&src) else {
            parse_errors += 1;
            continue;
        };
        files_parsed += 1;
        let mut collector = FileCollector::new(rel);
        collector.visit_file(&parsed);

        locked_types.extend(collector.locked_types);
        all_traits.extend(collector.traits);
        for (trait_name, is_prod) in collector.trait_impls {
            if is_prod {
                *trait_prod_impls.entry(trait_name).or_insert(0) += 1;
            } else {
                *trait_test_impls.entry(trait_name).or_insert(0) += 1;
            }
        }
        for st in collector.structs {
            all_structs.push((st, collector.file_fn_field_sets.clone()));
        }
        total_swallowed_awaits += collector.swallowed_awaits;
        if collector.swallowed_awaits > 0 {
            swallowed_files.push(SwallowedErrorFile {
                file: rel.clone(),
                swallowed_awaits: collector.swallowed_awaits,
                unwrap_or_defaults: collector.unwrap_or_defaults,
            });
        }
        all_functions.extend(collector.functions);
        value_leaks.extend(collector.value_leaks);
        bloated_boundary_fns.extend(collector.boundary_fns);
        for topic in collector.outbox_topics {
            outbox_topic_files.entry(topic).or_default().insert(rel.clone());
        }
        // Group pub fns in the same file by base name before `_with_` to spot variant explosion.
        let mut by_base: BTreeMap<String, BTreeSet<String>> = BTreeMap::new();
        for fn_name in &collector.pub_fn_names {
            if let Some((base, _)) = fn_name.split_once("_with_") {
                by_base.entry(base.to_string()).or_default().insert(fn_name.clone());
            }
        }
        for (base, mut vars) in by_base {
            if collector.pub_fn_names.iter().any(|n| n == &base) {
                vars.insert(base.clone());
            }
            if vars.len() >= 3 {
                variant_clusters.push(VariantClusterFinding {
                    file: rel.clone(),
                    base,
                    variants: vars.into_iter().collect(),
                });
            }
        }
    }

    for rel in &app_rust_files {
        let Ok(src) = fs::read_to_string(root.join(rel)) else { continue };
        let Ok(parsed) = syn::parse_file(&src) else { continue };
        let mut collector = FileCollector::new(rel);
        collector.visit_file(&parsed);
        for (trait_name, is_prod) in collector.trait_impls {
            if is_prod {
                *trait_prod_impls.entry(trait_name).or_insert(0) += 1;
            } else {
                *trait_test_impls.entry(trait_name).or_insert(0) += 1;
            }
        }
    }

    let total_structs = all_structs.len();
    let total_functions = all_functions.len();
    let total_traits = all_traits.len();

    let mut state_machines = Vec::new();
    let mut implicit_invariants = Vec::new();
    let mut seen_invariants: HashSet<(String, String, String, String)> = HashSet::new();
    for (st, fn_sets) in all_structs {
        let is_locked = locked_types.contains(&st.name);
        let state_bits = st.bools + st.options;
        let is_dto_or_engine = st.is_serde_dto || st.file.starts_with("crates/protocol/") || st.file.starts_with("crates/engines/");
        // Implicit State Invariants: Bool/Option field co-occurrence Jaccard matrix.
        if !is_dto_or_engine && st.state_field_names.len() >= 2 && fn_sets.len() >= 2 {
            let mut field_methods: BTreeMap<&str, BTreeSet<usize>> = BTreeMap::new();
            for (idx, touched) in fn_sets.iter().enumerate() {
                for f in &st.state_field_names {
                    if touched.contains(f) {
                        field_methods.entry(f.as_str()).or_default().insert(idx);
                    }
                }
            }
            let active: Vec<(&str, &BTreeSet<usize>)> = field_methods.iter().filter(|(_, m)| m.len() >= 2).map(|(&k, v)| (k, v)).collect();
            for i in 0..active.len() {
                for j in (i + 1)..active.len() {
                    let (fa, ma) = active[i];
                    let (fb, mb) = active[j];
                    let inter = ma.intersection(mb).count();
                    if inter < 2 {
                        continue;
                    }
                    let union = ma.union(mb).count();
                    let jaccard_pct = (inter * 100) / union.max(1);
                    if jaccard_pct >= 60 && seen_invariants.insert((st.file.clone(), st.name.clone(), fa.to_string(), fb.to_string())) {
                        implicit_invariants.push(ImplicitInvariantFinding {
                            file: st.file.clone(),
                            struct_name: st.name.clone(),
                            field_a: fa.to_string(),
                            field_b: fb.to_string(),
                            co_occur: inter,
                            union_methods: union,
                            jaccard_pct,
                        });
                    }
                }
            }
        }
        let flagged = (is_locked && (st.field_names.len() >= 8 || state_bits >= 4))
            || (!is_dto_or_engine && st.field_names.len() >= 10 && (st.bools >= 2 || state_bits >= 6));
        if !flagged {
            continue;
        }
        let clusters = compute_lcom4_clusters(&st.field_names, &fn_sets);
        let lcom4 = clusters.len();
        let score = (if is_locked { 30 } else { 0 }) + st.bools * 4 + st.options * 2 + st.field_names.len() + lcom4.saturating_sub(1) * 2;
        state_machines.push(StateMachineFinding {
            file: st.file,
            name: st.name,
            locked: is_locked,
            fields: st.field_names.len(),
            bools: st.bools,
            options: st.options,
            state_bits,
            lcom4_clusters: lcom4,
            clusters,
            score,
        });
    }
    state_machines.sort_by(|a, b| b.score.cmp(&a.score).then_with(|| b.fields.cmp(&a.fields)));

    let mut risky_functions: Vec<FunctionFinding> = all_functions
        .into_iter()
        .filter(|f| !f.file.starts_with("crates/engines/"))
        .filter(|f| f.cognitive >= 25 || (f.awaits >= 4 && f.locks >= 2) || f.max_nesting >= 6)
        .collect();
    risky_functions.sort_by(|a, b| b.risk_score.cmp(&a.risk_score).then_with(|| b.cognitive.cmp(&a.cognitive)));

    let mut single_impl_traits: Vec<TraitFinding> = all_traits
        .into_iter()
        .filter(|(file, _)| !file.starts_with("crates/engines/"))
        .filter_map(|(file, name)| {
            let prod_impls = *trait_prod_impls.get(&name).unwrap_or(&0);
            let test_impls = *trait_test_impls.get(&name).unwrap_or(&0);
            (prod_impls <= 1).then_some(TraitFinding {
                file,
                name,
                prod_impls,
                test_impls,
            })
        })
        .collect();
    single_impl_traits.sort_by(|a, b| a.prod_impls.cmp(&b.prod_impls).then_with(|| a.file.cmp(&b.file)));

    swallowed_files.sort_by(|a, b| b.swallowed_awaits.cmp(&a.swallowed_awaits).then_with(|| a.file.cmp(&b.file)));
    value_leaks.sort_by(|a, b| a.file.cmp(&b.file).then_with(|| a.function.cmp(&b.function)));
    let mut multi_writer_topics: Vec<MultiWriterFinding> = outbox_topic_files
        .into_iter()
        .filter(|(_, files)| files.len() >= 2)
        .map(|(topic, files)| MultiWriterFinding {
            topic,
            files: files.into_iter().collect(),
        })
        .collect();
    multi_writer_topics.sort_by(|a, b| b.files.len().cmp(&a.files.len()).then_with(|| a.topic.cmp(&b.topic)));
    implicit_invariants.sort_by(|a, b| {
        b.jaccard_pct
            .cmp(&a.jaccard_pct)
            .then_with(|| b.co_occur.cmp(&a.co_occur))
            .then_with(|| a.file.cmp(&b.file))
    });
    bloated_boundary_fns.sort_by(|a, b| b.score.cmp(&a.score).then_with(|| b.params.cmp(&a.params)));
    variant_clusters.sort_by(|a, b| b.variants.len().cmp(&a.variants.len()).then_with(|| a.file.cmp(&b.file)));

    let summary = HealthSummary {
        files_parsed,
        parse_errors,
        total_structs,
        total_functions,
        total_traits,
        locked_or_bloated_structs: state_machines.len(),
        risky_functions: risky_functions.len(),
        single_or_zero_impl_traits: single_impl_traits.len(),
        total_swallowed_awaits,
        non_edge_value_signatures: value_leaks.len(),
        multi_writer_topics: multi_writer_topics.len(),
        implicit_invariant_pairs: implicit_invariants.len(),
        bloated_boundary_fns: bloated_boundary_fns.len(),
        variant_clusters: variant_clusters.len(),
    };

    HealthReport {
        summary,
        state_machines,
        risky_functions,
        single_impl_traits,
        swallowed_error_files: swallowed_files,
        value_boundary_leaks: value_leaks,
        multi_writer_topics,
        implicit_invariants,
        bloated_boundary_fns,
        variant_clusters,
    }
}

fn badge(val: usize, warn_at: usize, high_at: usize) -> &'static str {
    if val >= high_at {
        "[HIGH]"
    } else if val >= warn_at {
        "[WARN]"
    } else {
        "[ OK ]"
    }
}

pub fn run(root: &Path, args: &[String]) -> i32 {
    let mut opts = HealthOptions {
        top: 10,
        json: false,
        crate_filter: None,
    };
    let mut i = 0;
    while i < args.len() {
        match args[i].as_str() {
            "--json" => opts.json = true,
            "--top" if i + 1 < args.len() => {
                if let Ok(n) = args[i + 1].parse::<usize>()
                    && n > 0
                {
                    opts.top = n;
                }
                i += 1;
            }
            "--crate" if i + 1 < args.len() => {
                opts.crate_filter = Some(args[i + 1].clone());
                i += 1;
            }
            _ => {}
        }
        i += 1;
    }

    let report = analyze(root, &opts);
    if opts.json {
        println!("{}", serde_json::to_string_pretty(&report).unwrap_or_default());
        return 0;
    }

    let s = &report.summary;
    println!(
        "\n=== VibeValley Rust AST System Health Checkup ({} files, {} structs, {} fns, {} traits) ===\n",
        s.files_parsed, s.total_structs, s.total_functions, s.total_traits
    );
    println!("System Vitals:");
    println!(
        "  {} Locked / Bloated State Structs : {:>4}",
        badge(s.locked_or_bloated_structs, 5, 15),
        s.locked_or_bloated_structs
    );
    println!(
        "  {} High-Risk Async / Complex Fns  : {:>4}",
        badge(s.risky_functions, 20, 60),
        s.risky_functions
    );
    println!(
        "  {} Single / Zero-Impl Prod Traits : {:>4}",
        badge(s.single_or_zero_impl_traits, 5, 15),
        s.single_or_zero_impl_traits
    );
    println!(
        "  {} Swallowed Async Errors (.await): {:>4}",
        badge(s.total_swallowed_awaits, 20, 60),
        s.total_swallowed_awaits
    );
    println!(
        "  {} Non-Edge serde_json::Value Fns : {:>4}",
        badge(s.non_edge_value_signatures, 5, 20),
        s.non_edge_value_signatures
    );
    println!(
        "  {} Multi-Writer Outbox Topics     : {:>4}",
        badge(s.multi_writer_topics, 1, 2),
        s.multi_writer_topics
    );
    println!(
        "  {} Implicit State Invariant Pairs : {:>4}",
        badge(s.implicit_invariant_pairs, 10, 30),
        s.implicit_invariant_pairs
    );
    println!(
        "  {} High-Cardinality Boundary Fns  : {:>4}",
        badge(s.bloated_boundary_fns, 15, 50),
        s.bloated_boundary_fns
    );
    println!(
        "  {} API `_with_*` Variant Clusters : {:>4}",
        badge(s.variant_clusters, 3, 10),
        s.variant_clusters
    );

    println!("\n1. Locked & Bloated State Machines + LCOM4 Field Clusters (Top {})", opts.top);
    for st in report.state_machines.iter().take(opts.top) {
        let lock_tag = if st.locked { "LOCKED" } else { "PLAIN " };
        println!(
            "   score={:>3}  {lock_tag}  fields={:>2}  bits={:>2} (bools={}, opts={:>2})  LCOM4={:>2}  {}  ({})",
            st.score, st.fields, st.state_bits, st.bools, st.options, st.lcom4_clusters, st.name, st.file
        );
        let multi: Vec<String> = st
            .clusters
            .iter()
            .filter(|c| c.len() >= 2)
            .take(4)
            .map(|c| format!("[{}]", c.join(", ")))
            .collect();
        if !multi.is_empty() {
            println!("      clusters: {}", multi.join("  "));
        }
    }

    println!("\n2. High-Risk Async / Multi-Lock / Deep-Nesting Functions (Top {})", opts.top);
    for f in report.risky_functions.iter().take(opts.top) {
        let kind = if f.is_async { "async" } else { "sync " };
        println!(
            "   risk={:>3}  {kind}  cog={:>3}  nest={}  awaits={:>2}  locks={:>2}  {}  ({})",
            f.risk_score, f.cognitive, f.max_nesting, f.awaits, f.locks, f.name, f.file
        );
    }

    println!("\n3. Single-Impl & Zero-Impl Production Traits (Top {})", opts.top);
    for tr in report.single_impl_traits.iter().take(opts.top) {
        println!(
            "   prod_impls={}  test_impls={}  trait {}  ({})",
            tr.prod_impls, tr.test_impls, tr.name, tr.file
        );
    }

    println!("\n4. Swallowed Async Errors (`let _ = ..await`, Top {})", opts.top);
    for sf in report.swallowed_error_files.iter().take(opts.top) {
        println!(
            "   swallowed_awaits={:>2}  unwrap_or_default={:>2}  {}",
            sf.swallowed_awaits, sf.unwrap_or_defaults, sf.file
        );
    }

    if !report.value_boundary_leaks.is_empty() {
        println!("\n5. Non-Edge `serde_json::Value` Signatures (Top {})", opts.top);
        for vl in report.value_boundary_leaks.iter().take(opts.top) {
            println!("   {}  ({})", vl.function, vl.file);
        }
    }

    println!("\n6. Single-Writer Multiplicity — Multi-Site Outbox Registrations");
    if report.multi_writer_topics.is_empty() {
        println!("   (clean: every outbox topic has at most 1 production registration)");
    } else {
        for mw in report.multi_writer_topics.iter().take(opts.top) {
            println!("   writers={}  topic={}  [{}]", mw.files.len(), mw.topic, mw.files.join(", "));
        }
    }

    println!(
        "\n7. Implicit State Invariants — Coupled Bool/Option Field Pairs (Jaccard >= 60%, Top {})",
        opts.top
    );
    for inv in report.implicit_invariants.iter().take(opts.top) {
        println!(
            "   J={:>3}%  co={:>2}/{:<2}  {}::({} <-> {})  ({})",
            inv.jaccard_pct, inv.co_occur, inv.union_methods, inv.struct_name, inv.field_a, inv.field_b, inv.file
        );
    }

    println!("\n8a. High-Cardinality / Wide Boundary `pub fn`s (Top {})", opts.top);
    for bf in report.bloated_boundary_fns.iter().take(opts.top) {
        println!(
            "   score={:>2}  params={:>2}  bits={:>2} (bools={}, opts={:>2})  {}  ({})",
            bf.score,
            bf.params,
            bf.bools + bf.options,
            bf.bools,
            bf.options,
            bf.name,
            bf.file
        );
    }

    println!("\n8b. API `_with_*` Variant Explosion Clusters (Top {})", opts.top);
    for vc in report.variant_clusters.iter().take(opts.top) {
        println!(
            "   count={:>2}  base={}  [{}]  ({})",
            vc.variants.len(),
            vc.base,
            vc.variants.join(", "),
            vc.file
        );
    }
    println!();
    0
}
