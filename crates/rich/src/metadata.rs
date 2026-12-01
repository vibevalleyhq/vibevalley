//! Compiler-derived metadata exporter for `"vibevalley/rich"`.
//!
//! Reads the live `nsh_core::element::Registry` constructed by [`crate::registry`] so
//! `apps/mac/ui/infra/rich.gen.ts` is generated from Rust's own macro-emitted specs rather than
//! regex-scraping `.rs` source files.

use std::collections::BTreeSet;

use serde::Serialize;

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct RichPropMeta {
    pub name: String,
    pub ts_type: String,
    pub optional: bool,
    pub doc: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct RichEventMeta {
    pub name: String,
    pub arg: String,
    pub data_ts_type: String,
    pub doc: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct RichComponentMeta {
    pub name: String,
    pub doc: String,
    pub props: Vec<RichPropMeta>,
    pub events: Vec<RichEventMeta>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct RichParamMeta {
    pub name: String,
    pub ts_type: String,
    pub optional: bool,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct RichFnMeta {
    pub name: String,
    pub doc: String,
    pub params: Vec<RichParamMeta>,
    pub returns: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct RichModuleMeta {
    pub name: String,
    pub doc: String,
    pub flat: bool,
    pub functions: Vec<RichFnMeta>,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct RichMetadata {
    pub specifier: String,
    /// Named `JsObject` interfaces and `PropEnum` union declarations emitted by `nsh-macros`.
    pub type_declarations: Vec<String>,
    pub components: Vec<RichComponentMeta>,
    pub modules: Vec<RichModuleMeta>,
}

/// Extracts named type declarations (`JsObject` / `PropEnum`) emitted at the top of
/// `nsh_core::element::declarations`, excluding any `nsh` / `nsh/base` external types that are
/// imported rather than re-declared.
fn extract_named_type_declarations(dts: &str, component_exports: &BTreeSet<String>) -> Vec<String> {
    let cutoff = component_exports
        .iter()
        .filter_map(|name| {
            let marker = format!("export interface {name}Props");
            dts.find(&marker)
        })
        .min()
        .unwrap_or(dts.len());
    let head = dts[..cutoff].trim();
    if head.is_empty() {
        return Vec::new();
    }
    head.split("\n\n")
        .map(str::trim)
        .filter(|block| !block.is_empty())
        .map(ToOwned::to_owned)
        .collect()
}

/// Collects the complete JS-facing metadata of [`crate::registry`] from Rust's compiled nsh specs.
pub fn rich_metadata() -> RichMetadata {
    let set = crate::registry();
    let specs = set.specs();
    let modules = set.module_specs();
    let dts = nsh_core::element::declarations(&set, &[]);

    let component_exports: BTreeSet<String> = specs.iter().map(|s| s.export.clone()).collect();
    let type_declarations = extract_named_type_declarations(&dts, &component_exports);

    let components = specs
        .iter()
        .map(|spec| RichComponentMeta {
            name: spec.export.clone(),
            doc: spec.doc.to_owned(),
            props: spec
                .props
                .iter()
                .map(|p| RichPropMeta {
                    name: p.name.to_owned(),
                    ts_type: p.ts.clone(),
                    optional: p.optional,
                    doc: p.doc.to_owned(),
                })
                .collect(),
            events: spec
                .events
                .iter()
                .map(|e| RichEventMeta {
                    name: e.name.to_owned(),
                    arg: e.arg.to_owned(),
                    data_ts_type: e.data.clone(),
                    doc: e.doc.to_owned(),
                })
                .collect(),
        })
        .collect();

    let modules = modules
        .iter()
        .map(|m| RichModuleMeta {
            name: m.name.to_owned(),
            doc: m.doc.to_owned(),
            flat: m.flat,
            functions: m
                .functions
                .iter()
                .map(|f| RichFnMeta {
                    name: f.name.to_owned(),
                    doc: f.doc.to_owned(),
                    params: f
                        .params
                        .iter()
                        .map(|(name, ts_type, optional)| RichParamMeta {
                            name: (*name).to_owned(),
                            ts_type: ts_type.clone(),
                            optional: *optional,
                        })
                        .collect(),
                    returns: if f.promises() {
                        Some(format!("Promise<{}>", f.returns.as_deref().unwrap_or("void")))
                    } else {
                        f.returns.clone()
                    },
                })
                .collect(),
        })
        .collect();

    RichMetadata {
        specifier: set.specifier().unwrap_or(crate::SPECIFIER).to_owned(),
        type_declarations,
        components,
        modules,
    }
}
