//! AST-based mathematical anti-adapter governance detectors for `ward guard`:
//! - `single_impl_trait_methods` ($U_{\text{trait}}$): counts methods on non-trivial traits ($m(T) \ge 4$)
//!   that have only a single production implementation ($k_{\text{prod}}(T) = 1$), penalizing speculative
//!   `*Port` / `*Host` / `*Adapter` indirection layers.
//! - `isomorphic_struct_pairs` ($K_{\text{iso}}$): detects cross-crate mirror DTO structs ($\ge 4$ named
//!   fields) whose normalized `(field_name, canonical_type)` Jaccard similarity satisfies $J(A, B) \ge 0.80$.

use std::collections::{BTreeMap, BTreeSet};

use crate::index::{FileKind, IndexedFile};
use crate::scan::{LineIndex, par_map};

const MIN_TRAIT_METHODS: usize = 4;
const MIN_ISO_STRUCT_FIELDS: usize = 4;

#[derive(Clone)]
struct TraitDecl {
    file: String,
    line: usize,
    name: String,
    total_methods: usize,
}

#[derive(Clone)]
struct TraitImpl {
    trait_name: String,
    self_ty: String,
}

#[derive(Clone)]
struct StructSig {
    file: String,
    crate_key: String,
    line: usize,
    name: String,
    fields: BTreeSet<String>,
}

pub(crate) fn count_single_impl_trait_methods(files: &[&IndexedFile]) -> Vec<(String, usize, String)> {
    let rust_files: Vec<&&IndexedFile> = files.iter().filter(|f| f.kind == FileKind::Rust && !f.is_exempt_data).collect();

    let extracted = par_map(&rust_files, 16, |file| {
        let mut decls = Vec::new();
        let mut impls = Vec::new();
        if let Ok(ast) = syn::parse_file(&file.prod_code) {
            let idx = LineIndex::new(&file.prod_code);
            collect_traits_and_impls(&ast.items, &file.path, &file.prod_code, &idx, &mut decls, &mut impls);
        }
        (decls, impls)
    });

    let mut decls_by_name: BTreeMap<String, Vec<TraitDecl>> = BTreeMap::new();
    let mut impls_by_name: BTreeMap<String, BTreeSet<String>> = BTreeMap::new();
    for (decls, impls) in extracted {
        for d in decls {
            decls_by_name.entry(d.name.clone()).or_default().push(d);
        }
        for imp in impls {
            impls_by_name.entry(imp.trait_name).or_default().insert(imp.self_ty);
        }
    }

    let mut sites = Vec::new();
    for (name, decls) in decls_by_name {
        if decls.len() != 1 {
            continue;
        }
        let decl = &decls[0];
        let Some(prod_impls) = impls_by_name.get(&name) else {
            continue;
        };
        if prod_impls.len() == 1
            && let Some(only_impl) = prod_impls.iter().next()
        {
            for idx in 0..decl.total_methods {
                sites.push((
                    decl.file.clone(),
                    decl.line,
                    format!("trait {} [method {}/{}] (1 prod impl `{}`)", decl.name, idx + 1, decl.total_methods, only_impl),
                ));
            }
        }
    }
    sites.sort();
    sites
}

pub(crate) fn count_isomorphic_struct_pairs(files: &[&IndexedFile]) -> Vec<(String, usize, String)> {
    let rust_files: Vec<&&IndexedFile> = files.iter().filter(|f| f.kind == FileKind::Rust && !f.is_exempt_data).collect();

    let mut structs: Vec<StructSig> = par_map(&rust_files, 16, |file| {
        let mut out = Vec::new();
        if let Ok(ast) = syn::parse_file(&file.prod_code) {
            let idx = LineIndex::new(&file.prod_code);
            let crate_key = crate_root_of(&file.path);
            collect_structs(&ast.items, &file.path, &crate_key, &file.prod_code, &idx, &mut out);
        }
        out
    })
    .into_iter()
    .flatten()
    .collect();

    structs.sort_by(|a, b| a.file.cmp(&b.file).then_with(|| a.line.cmp(&b.line)).then_with(|| a.name.cmp(&b.name)));

    let mut inverted: BTreeMap<&str, Vec<usize>> = BTreeMap::new();
    for (i, s) in structs.iter().enumerate() {
        for f in &s.fields {
            inverted.entry(f.as_str()).or_default().push(i);
        }
    }

    let mut shared_counts: BTreeMap<(usize, usize), usize> = BTreeMap::new();
    for postings in inverted.values() {
        if postings.len() > 64 {
            // Ultra-common generic fields (`id:String`) alone cannot form a unique 80% 4-field match without rarer siblings,
            // but still count them when postings are reasonable; even above 64, check pairwise only up to 256 to bound work.
            if postings.len() > 256 {
                continue;
            }
        }
        for (pos, &i) in postings.iter().enumerate() {
            for &j in &postings[pos + 1..] {
                if structs[i].crate_key != structs[j].crate_key {
                    *shared_counts.entry((i, j)).or_insert(0) += 1;
                }
            }
        }
    }

    let mut sites = Vec::new();
    for ((i, j), approx_shared) in shared_counts {
        if approx_shared + 1 < MIN_ISO_STRUCT_FIELDS {
            continue;
        }
        let a = &structs[i];
        let b = &structs[j];
        let inter = a.fields.intersection(&b.fields).count();
        if inter < MIN_ISO_STRUCT_FIELDS {
            continue;
        }
        let union = a.fields.len() + b.fields.len() - inter;
        // Exact integer predicate for Jaccard(A, B) = inter / union >= 0.80.
        if 5 * inter >= 4 * union {
            sites.push((
                b.file.clone(),
                b.line,
                format!("struct {} ~= {}::{} ({}/{})", b.name, a.file, a.name, inter, union),
            ));
        }
    }
    sites.sort();
    sites
}

fn collect_traits_and_impls(items: &[syn::Item], file_path: &str, code: &str, idx: &LineIndex<'_>, decls: &mut Vec<TraitDecl>, impls: &mut Vec<TraitImpl>) {
    for item in items {
        match item {
            syn::Item::Trait(tr) => {
                let mut total_methods = 0usize;
                let mut required_methods = 0usize;
                for ti in &tr.items {
                    if let syn::TraitItem::Fn(f) = ti {
                        total_methods += 1;
                        if f.default.is_none() {
                            required_methods += 1;
                        }
                    }
                }
                if total_methods >= MIN_TRAIT_METHODS && required_methods > 0 {
                    let name = tr.ident.to_string();
                    let line = find_decl_line(code, "trait ", &name, idx);
                    decls.push(TraitDecl {
                        file: file_path.to_owned(),
                        line,
                        name,
                        total_methods,
                    });
                }
            }
            syn::Item::Impl(imp) => {
                let Some((_, trait_path, _)) = &imp.trait_ else { continue };
                let Some(trait_seg) = trait_path.segments.last() else { continue };
                let trait_name = trait_seg.ident.to_string();
                let generic_params: BTreeSet<String> = imp.generics.type_params().map(|tp| tp.ident.to_string()).collect();
                if let Some(self_ty) = concrete_impl_target(&imp.self_ty, &generic_params)
                    && !is_test_double_ident(&self_ty)
                {
                    impls.push(TraitImpl { trait_name, self_ty });
                }
            }
            syn::Item::Mod(m) => {
                if let Some((_, sub_items)) = &m.content {
                    collect_traits_and_impls(sub_items, file_path, code, idx, decls, impls);
                }
            }
            _ => {}
        }
    }
}

fn concrete_impl_target(ty: &syn::Type, generic_params: &BTreeSet<String>) -> Option<String> {
    match ty {
        syn::Type::Reference(_) => None,
        syn::Type::Path(tp) => {
            let last = tp.path.segments.last()?;
            let ident = last.ident.to_string();
            if generic_params.contains(&ident) || matches!(ident.as_str(), "Arc" | "Box" | "Rc" | "Pin" | "Mutex" | "RwLock") {
                return None;
            }
            Some(ident)
        }
        _ => None,
    }
}

fn is_test_double_ident(name: &str) -> bool {
    const PREFIXES: &[&str] = &["Fake", "Mock", "Stub", "Noop", "Dummy", "Null", "Empty", "Test", "Scripted", "Recording"];
    const SUFFIXES: &[&str] = &["Fake", "Mock", "Stub", "Double"];
    PREFIXES.iter().any(|p| name.starts_with(p)) || SUFFIXES.iter().any(|s| name.ends_with(s))
}

fn collect_structs(items: &[syn::Item], file_path: &str, crate_key: &str, code: &str, idx: &LineIndex<'_>, out: &mut Vec<StructSig>) {
    for item in items {
        match item {
            syn::Item::Struct(st) => {
                let syn::Fields::Named(named) = &st.fields else { continue };
                if named.named.len() < MIN_ISO_STRUCT_FIELDS {
                    continue;
                }
                let mut fields = BTreeSet::new();
                for f in &named.named {
                    if let Some(ident) = &f.ident {
                        let fname = ident.to_string().trim_start_matches("r#").to_owned();
                        let fty = canonical_field_type(&f.ty);
                        fields.insert(format!("{fname}:{fty}"));
                    }
                }
                if fields.len() >= MIN_ISO_STRUCT_FIELDS {
                    let name = st.ident.to_string();
                    let line = find_decl_line(code, "struct ", &name, idx);
                    out.push(StructSig {
                        file: file_path.to_owned(),
                        crate_key: crate_key.to_owned(),
                        line,
                        name,
                        fields,
                    });
                }
            }
            syn::Item::Mod(m) => {
                if let Some((_, sub_items)) = &m.content {
                    collect_structs(sub_items, file_path, crate_key, code, idx, out);
                }
            }
            syn::Item::Macro(m) => {
                if m.mac.path.segments.last().is_some_and(|s| s.ident == "wire_struct")
                    && let Ok(parsed) = syn::parse_file(&m.mac.tokens.to_string())
                {
                    collect_structs(&parsed.items, file_path, crate_key, code, idx, out);
                }
            }
            _ => {}
        }
    }
}

fn canonical_field_type(ty: &syn::Type) -> String {
    match ty {
        syn::Type::Reference(r) => canonical_field_type(&r.elem),
        syn::Type::Slice(s) => canonical_field_type(&s.elem),
        syn::Type::Paren(p) => canonical_field_type(&p.elem),
        syn::Type::Path(tp) => {
            let Some(last) = tp.path.segments.last() else {
                return "unknown".to_owned();
            };
            let ident = last.ident.to_string();
            if matches!(
                ident.as_str(),
                "Option" | "Vec" | "Box" | "Arc" | "Rc" | "Cow" | "BTreeSet" | "HashSet" | "SmallVec"
            ) && let syn::PathArguments::AngleBracketed(ab) = &last.arguments
                && let Some(inner) = ab.args.iter().find_map(|a| match a {
                    syn::GenericArgument::Type(t) => Some(t),
                    _ => None,
                })
            {
                return canonical_field_type(inner);
            }
            match ident.as_str() {
                "JsNumber" | "f32" => "f64".to_owned(),
                "str" | "Cow" | "NoteId" | "IssueId" | "SessionId" | "AgentId" | "ChannelId" | "AttachmentId" | "RepoId" => "String".to_owned(),
                "u32" | "u64" | "usize" | "i32" | "isize" => "i64".to_owned(),
                _ => ident,
            }
        }
        _ => "other".to_owned(),
    }
}

fn crate_root_of(path: &str) -> String {
    let mut parts = path.split('/');
    match (parts.next(), parts.next()) {
        (Some(a), Some(b)) => format!("{a}/{b}"),
        (Some(a), None) => a.to_owned(),
        _ => String::new(),
    }
}

fn find_decl_line(code: &str, keyword: &str, name: &str, idx: &LineIndex<'_>) -> usize {
    let needle = format!("{keyword}{name}");
    code.find(&needle).or_else(|| code.find(name)).map_or(1, |off| idx.line_at(off))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn fake_rust_file(path: &str, code: &str) -> IndexedFile {
        IndexedFile {
            path: path.to_owned(),
            kind: FileKind::Rust,
            byte_len: code.len(),
            raw: code.to_owned(),
            no_comments: code.to_owned(),
            prod_code: code.to_owned(),
            is_cfg_test_excluded: false,
            is_test_file: false,
            is_generated: false,
            is_exempt_data: false,
            prod_loc: code.lines().count(),
            test_loc: 0,
            prod_tokens: 0,
            mutex_count: 0,
            rwlock_count: 0,
            fn_metrics: Vec::new(),
            struct_cohesion: Vec::new(),
            shingles: Vec::new(),
        }
    }

    #[test]
    fn single_impl_trait_methods_flags_single_prod_impl_and_ignores_multi_impl_and_fakes() {
        let f1 = fake_rust_file(
            "crates/server/src/host.rs",
            r#"
            pub trait VoiceAgentHost {
                fn a(&self);
                fn b(&self);
                fn c(&self);
                fn d(&self);
            }
            pub trait MultiBackend {
                fn a(&self);
                fn b(&self);
                fn c(&self);
                fn d(&self);
            }
            "#,
        );
        let f2 = fake_rust_file(
            "crates/server/src/impls.rs",
            r#"
            struct RealHost;
            struct FakeHost;
            impl VoiceAgentHost for RealHost {
                fn a(&self) {}
                fn b(&self) {}
                fn c(&self) {}
                fn d(&self) {}
            }
            impl VoiceAgentHost for FakeHost {
                fn a(&self) {}
                fn b(&self) {}
                fn c(&self) {}
                fn d(&self) {}
            }
            struct SqliteBackend;
            struct PostgresBackend;
            impl MultiBackend for SqliteBackend {
                fn a(&self) {}
                fn b(&self) {}
                fn c(&self) {}
                fn d(&self) {}
            }
            impl MultiBackend for PostgresBackend {
                fn a(&self) {}
                fn b(&self) {}
                fn c(&self) {}
                fn d(&self) {}
            }
            "#,
        );
        let refs = vec![&f1, &f2];
        let sites = count_single_impl_trait_methods(&refs);
        assert_eq!(sites.len(), 4);
        assert!(sites.iter().all(|(_, _, msg)| msg.contains("VoiceAgentHost")));
    }

    #[test]
    fn isomorphic_struct_pairs_catches_cross_crate_mirror_dtos_including_wire_struct() {
        let f1 = fake_rust_file(
            "crates/protocol/src/contract/note.rs",
            r#"
            crate::wire_struct! {
                pub struct ViewportRect {
                    pub x: JsNumber,
                    pub y: JsNumber,
                    pub w: JsNumber,
                    pub h: JsNumber,
                    pub zoom: Option<JsNumber>,
                }
            }
            "#,
        );
        let f2 = fake_rust_file(
            "v/gpui/src/whiteboard.rs",
            r#"
            pub struct WhiteboardViewportSnapshot {
                pub x: f64,
                pub y: f64,
                pub w: f64,
                pub h: f64,
                pub zoom: f64,
            }
            "#,
        );
        let refs = vec![&f1, &f2];
        let sites = count_isomorphic_struct_pairs(&refs);
        assert_eq!(sites.len(), 1);
        assert!(sites[0].2.contains("WhiteboardViewportSnapshot"));
        assert!(sites[0].2.contains("ViewportRect (5/5)"));
    }
}
