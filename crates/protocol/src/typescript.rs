//! The contract in TypeScript: every type in `contract/` written to
//! `packages/protocol/src/<module>/shapes.gen.ts` by `ts-rs`, one file per
//! module, importing what it names from the others. `tests/typescript.rs`
//! fails when the files differ from these; `vp run protocol:ts` writes them.
//!
//! Each `contract/<module>.rs` ends with [`module!`] listing what it declares:
//! a type left out fails the render when another type names it. A unit enum
//! becomes `XValues` (its strings, in order) and `type X = (typeof XValues)[number]`.
//!
//! Ids are plain `String`s in Rust and branded strings in TypeScript: a
//! field holding one says so with `#[ts(as = "crate::typescript::IssueId")]`
//! (`Option<…>`, `Vec<…>` around it as the field has).

use std::collections::BTreeMap;

use ts_rs::{Config, TS};

#[path = "typescript_api.rs"]
mod api;
#[path = "typescript_zod.rs"]
mod zod;

/// One declaration in a module's file, with its doc comment.
pub struct Decl {
    pub name: String,
    pub text: String,
    pub is_unit_enum: bool,
}

/// What one `contract/<module>.rs` declares.
pub struct Module {
    pub name: &'static str,
    pub decls: Vec<Decl>,
}

/// Lists a contract module's types (deriving `TS`) and type aliases for its TypeScript file.
macro_rules! module {
    ($name:literal; types: [$($t:ident),* $(,)?]; aliases: [$($a:ident),* $(,)?];) => {
        pub(crate) fn ts_module(cfg: &ts_rs::Config) -> $crate::typescript::Module {
            $crate::typescript::Module {
                name: $name,
                decls: vec![
                    $($crate::typescript::declare::<$t>(cfg),)*
                    $($crate::typescript::alias::<$a>(stringify!($a), cfg),)*
                ],
            }
        }
    };
}
pub(crate) use module;

macro_rules! brands {
    ($($(#[doc = $doc:literal])* $name:ident),* $(,)?) => {
        $(
            $(#[doc = $doc])*
            pub struct $name;

            impl TS for $name {
                type WithoutGenerics = Self;
                type OptionInnerType = Self;

                fn name(_: &Config) -> String {
                    stringify!($name).to_owned()
                }

                fn inline(cfg: &Config) -> String {
                    Self::name(cfg)
                }

                fn docs() -> Option<String> {
                    let lines: &[&str] = &[$($doc),*];
                    (!lines.is_empty()).then(|| format!("/**{} */\n", lines.join("\n *")))
                }

                fn decl(_: &Config) -> String {
                    format!("type {0} = Branded<\"{0}\">;", stringify!($name))
                }
            }
        )*

        const BRAND_NAMES: &[&str] = &[$(stringify!($name)),*];

        fn brand_decls(cfg: &Config) -> Vec<Decl> {
            vec![$(declare::<$name>(cfg)),*]
        }
    };
}

brands! {
    /// An issue's id (not its number).
    IssueId,
    /// A session's id: w1, w2…, for the whole life of the farm.
    SessionId,
    /// A note's id.
    NoteId,
    /// A suggested change to a note file.
    SuggestionId,
    MessageId,
}

const BRANDED: &str = "declare const brand: unique symbol;\n\
/** A string that is one kind of id: two kinds do not mix, and a plain string becomes one only where the kind is known (schema.ts). */\n\
export type Branded<K extends string> = string & { readonly [brand]: K };";

pub fn declare<T: TS + ?Sized>(cfg: &Config) -> Decl {
    let name = T::ident(cfg);
    let docs = T::docs().unwrap_or_default();
    let decl = T::decl(cfg);
    let unit = string_union(&decl);
    let is_unit_enum = unit.is_some();
    let text = match unit {
        Some(values) => format!(
            "{docs}export const {name}Values = [{}] as const;\n{docs}export type {name} = (typeof {name}Values)[number];",
            values.join(", ")
        ),
        None => format!("{docs}export {decl}"),
    };
    Decl { name, text, is_unit_enum }
}

pub fn alias<T: TS + ?Sized>(name: &str, cfg: &Config) -> Decl {
    Decl {
        name: name.to_owned(),
        text: format!("export type {name} = {};", T::inline(cfg)),
        is_unit_enum: false,
    }
}

fn note_types_decl() -> Decl {
    let names = crate::contract::all_type_specs()
        .iter()
        .map(|spec| serde_json::to_string(spec.note_type.as_str()).expect("serialize note type"))
        .collect::<Vec<_>>()
        .join(", ");
    Decl {
        name: "NOTE_TYPES".to_owned(),
        text: format!("export const NOTE_TYPES = [{names}] as const;"),
        is_unit_enum: false,
    }
}

fn base_date_range_separators_decl() -> Decl {
    let names = crate::contract::BASE_DATE_RANGE_SEPARATORS
        .iter()
        .map(|s| serde_json::to_string(s).expect("serialize separator"))
        .collect::<Vec<_>>()
        .join(", ");
    Decl {
        name: "BASE_DATE_RANGE_SEPARATORS".to_owned(),
        text: format!("export const BASE_DATE_RANGE_SEPARATORS = [{names}] as const;"),
        is_unit_enum: false,
    }
}

fn biz_code_decls() -> Vec<Decl> {
    use crate::envelope::BizCode;
    let mut object = String::from(
        "/** Six-digit business error codes grouped by subsystem (100xxx..700xxx), with 0 reserved for success. */\nexport const BizCode = {\n  \"Ok\": 0,\n",
    );
    let mut meta = String::from(
        "/** HTTP status, semantic kind and retryability of every business error code. */\nexport const BIZ_CODE_META: Readonly<Record<BizErrorCode, { readonly status: number; readonly kind: ApiErrorKind; readonly retryable: boolean }>> = {\n",
    );
    for code in BizCode::ALL {
        object.push_str(&format!("  \"{}\": {},\n", code.name(), code.code()));
        let m = code.meta();
        let kind = serde_json::to_string(&m.kind).expect("serialize kind");
        meta.push_str(&format!(
            "  {}: {{ status: {}, kind: {kind}, retryable: {} }},\n",
            code.code(),
            m.status,
            m.retryable
        ));
    }
    object.push_str("} as const;");
    meta.push_str("};");
    let union = BizCode::ALL.iter().map(|c| c.code().to_string()).collect::<Vec<_>>().join(" | ");
    vec![
        Decl {
            name: "BizCode".to_owned(),
            text: object,
            is_unit_enum: false,
        },
        Decl {
            name: "BizErrorCode".to_owned(),
            text: format!("/** A business error code (any but 0). */\nexport type BizErrorCode = {union};"),
            is_unit_enum: false,
        },
        Decl {
            name: "BIZ_CODE_META".to_owned(),
            text: meta,
            is_unit_enum: false,
        },
    ]
}

fn note_type_specs_decl() -> Decl {
    let mut text = String::from("export const NOTE_TYPE_SPECS: Readonly<Record<NoteType, NoteTypeSpec>> = {\n");
    for spec in crate::contract::all_type_specs() {
        let key = serde_json::to_string(spec.note_type.as_str()).expect("serialize note type");
        let slug = serde_json::to_string(spec.slug).expect("serialize slug");
        let entry_path = serde_json::to_string(spec.entry_path).expect("serialize entryPath");
        let entry_mime = serde_json::to_string(spec.entry_mime).expect("serialize entryMime");
        let default_dirs = serde_json::to_string(spec.default_dirs).expect("serialize defaultDirs");
        let export_suffix = serde_json::to_string(spec.export_suffix).expect("serialize exportSuffix");
        text.push_str(&format!(
            "  {key}: {{ noteType: {key}, slug: {slug}, entryPath: {entry_path}, entryMime: {entry_mime}, defaultDirs: {default_dirs}, exportSuffix: {export_suffix} }},\n"
        ));
    }
    text.push_str("};");
    Decl {
        name: "NOTE_TYPE_SPECS".to_owned(),
        text,
        is_unit_enum: false,
    }
}

fn issue_closed_statuses_decl() -> Decl {
    let names = crate::contract::ISSUE_CLOSED_STATUSES
        .iter()
        .map(|s| serde_json::to_string(s.as_str()).expect("serialize issue status"))
        .collect::<Vec<_>>()
        .join(", ");
    Decl {
        name: "ISSUE_CLOSED_STATUSES".to_owned(),
        text: format!("export const ISSUE_CLOSED_STATUSES = [{names}] as const;"),
        is_unit_enum: false,
    }
}

fn issue_status_order_decl() -> Decl {
    let names = crate::contract::ISSUE_STATUS_ORDER
        .iter()
        .map(|s| serde_json::to_string(s.as_str()).expect("serialize issue status"))
        .collect::<Vec<_>>()
        .join(", ");
    Decl {
        name: "ISSUE_STATUS_ORDER".to_owned(),
        text: format!("export const ISSUE_STATUS_ORDER = [{names}] as const;"),
        is_unit_enum: false,
    }
}

fn phase_tones_decl() -> Decl {
    let mut text = String::from("export const PHASE_TONES: Readonly<Record<PhaseKind, PhaseTone>> = {\n");
    for spec in crate::contract::all_phase_specs() {
        let key = serde_json::to_string(spec.kind.as_str()).expect("serialize phase kind");
        let tone = serde_json::to_string(spec.tone.as_str()).expect("serialize phase tone");
        text.push_str(&format!("  {key}: {tone},\n"));
    }
    text.push_str("};");
    Decl {
        name: "PHASE_TONES".to_owned(),
        text,
        is_unit_enum: false,
    }
}

fn phase_specs_decl() -> Decl {
    let mut text = String::from("export const PHASE_SPECS: Readonly<Record<PhaseKind, PhaseSpec>> = {\n");
    for spec in crate::contract::all_phase_specs() {
        let key = serde_json::to_string(spec.kind.as_str()).expect("serialize phase kind");
        let tone = serde_json::to_string(spec.tone.as_str()).expect("serialize phase tone");
        let icon = serde_json::to_string(spec.icon).expect("serialize phase icon");
        let i18n_key = serde_json::to_string(spec.i18n_key).expect("serialize phase i18n key");
        text.push_str(&format!("  {key}: {{ kind: {key}, tone: {tone}, icon: {icon}, i18nKey: {i18n_key} }},\n"));
    }
    text.push_str("};");
    Decl {
        name: "PHASE_SPECS".to_owned(),
        text,
        is_unit_enum: false,
    }
}

fn issue_status_tones_decl() -> Decl {
    let mut text = String::from("export const ISSUE_STATUS_TONES: Readonly<Record<IssueStatus, IssueStatusTone>> = {\n");
    for spec in crate::contract::all_issue_status_specs() {
        let key = serde_json::to_string(spec.status.as_str()).expect("serialize issue status");
        let tone = serde_json::to_string(spec.tone.as_str()).expect("serialize issue status tone");
        text.push_str(&format!("  {key}: {tone},\n"));
    }
    text.push_str("};");
    Decl {
        name: "ISSUE_STATUS_TONES".to_owned(),
        text,
        is_unit_enum: false,
    }
}

fn issue_status_specs_decl() -> Decl {
    let mut text = String::from("export const ISSUE_STATUS_SPECS: Readonly<Record<IssueStatus, IssueStatusSpec>> = {\n");
    for spec in crate::contract::all_issue_status_specs() {
        let key = serde_json::to_string(spec.status.as_str()).expect("serialize issue status");
        let tone = serde_json::to_string(spec.tone.as_str()).expect("serialize issue status tone");
        text.push_str(&format!(
            "  {key}: {{ status: {key}, closed: {}, order: {}, tone: {tone} }},\n",
            spec.closed, spec.order
        ));
    }
    text.push_str("};");
    Decl {
        name: "ISSUE_STATUS_SPECS".to_owned(),
        text,
        is_unit_enum: false,
    }
}

fn issue_scope_statuses_decl() -> Decl {
    let mut text = String::from("export const ISSUE_SCOPE_STATUSES: Readonly<Record<IssueScope, readonly IssueStatus[]>> = {\n");
    for scope in crate::contract::IssueScope::ALL {
        let key = serde_json::to_string(scope.as_str()).expect("serialize issue scope");
        let statuses = scope
            .statuses()
            .into_iter()
            .map(|s| serde_json::to_string(s.as_str()).expect("serialize issue status"))
            .collect::<Vec<_>>()
            .join(", ");
        text.push_str(&format!("  {key}: [{statuses}],\n"));
    }
    text.push_str("};");
    Decl {
        name: "ISSUE_SCOPE_STATUSES".to_owned(),
        text,
        is_unit_enum: false,
    }
}

fn is_closed_issue_status_decl() -> Decl {
    Decl {
        name: "isClosedIssueStatus".to_owned(),
        text: "/** Whether `status` closes an issue (`IssueStatus::is_closed`). */\nexport const isClosedIssueStatus = (status: IssueStatus): boolean => ISSUE_STATUS_SPECS[status].closed;"
            .to_owned(),
        is_unit_enum: false,
    }
}

fn issue_stage_wants_user_decl() -> Decl {
    let mut text = String::from(
        "/** Whether a stage questions the user for something: the page leads with it, the board flags it (`IssueStageKind::wants_user`). */\nexport const ISSUE_STAGE_WANTS_USER: Readonly<Record<IssueStageKind, boolean>> = {\n",
    );
    for kind in crate::contract::IssueStageKind::ALL {
        let key = serde_json::to_string(kind.as_str()).expect("serialize issue stage");
        text.push_str(&format!("  {key}: {},\n", kind.wants_user()));
    }
    text.push_str("};");
    Decl {
        name: "ISSUE_STAGE_WANTS_USER".to_owned(),
        text,
        is_unit_enum: false,
    }
}

fn provider_default_base_urls_decl() -> Decl {
    let mut text = String::from("export const PROVIDER_DEFAULT_BASE_URLS: Readonly<Record<ProviderConnectionAdapter, string>> = {\n");
    for adapter in crate::contract::ProviderConnectionAdapter::ALL {
        let key = serde_json::to_string(adapter.as_str()).expect("serialize provider adapter");
        let url = serde_json::to_string(adapter.default_base_url()).expect("serialize provider default base url");
        text.push_str(&format!("  {key}: {url},\n"));
    }
    text.push_str("};");
    Decl {
        name: "PROVIDER_DEFAULT_BASE_URLS".to_owned(),
        text,
        is_unit_enum: false,
    }
}

/// The strings of `type X = "a" | "b";`, when that is all it is.
fn string_union(decl: &str) -> Option<Vec<&str>> {
    let body = decl.split_once(" = ")?.1.strip_suffix(';')?;
    let values: Vec<&str> = body.split(" | ").collect();
    values
        .iter()
        .all(|v| v.len() >= 2 && v.starts_with('"') && v.ends_with('"') && !v[1..v.len() - 1].contains('"'))
        .then_some(values)
}

const BUILTIN: &[&str] = &["Array", "Record", "Partial", "Branded", "Readonly"];

/// Every `shapes.gen.ts`, and `schema.gen.ts`, `endpoints.gen.ts` and `client.gen.ts`, as (path from the repository root, contents).
pub fn files() -> Vec<(String, String)> {
    shape_and_schema_files()
}

const HEADER: &str = "// Generated from crates/protocol/src/contract (vp run protocol:ts). Do not edit.\n\n";

fn shape_and_schema_files() -> Vec<(String, String)> {
    let cfg = Config::new().with_large_int("number");
    let mut modules = crate::contract::ts_modules(&cfg);
    for m in &mut modules {
        if m.name == "common" {
            let mut decls = brand_decls(&cfg);
            decls.append(&mut m.decls);
            m.decls = decls;
            for (name, value) in crate::ext::ts_constants() {
                // A list keeps its literal members, so a list of enum values types as those values.
                let as_const = if value.is_array() { " as const" } else { "" };
                let value = serde_json::to_string(&value).expect("serialize constant");
                m.decls.push(Decl {
                    name: name.to_owned(),
                    text: format!("export const {name} = {value}{as_const};"),
                    is_unit_enum: false,
                });
            }
        }
        if m.name == "session" {
            let specs_pos = m.decls.iter().position(|d| d.name == "PhaseSpec").map_or(m.decls.len(), |i| i + 1);
            m.decls.insert(specs_pos, phase_tones_decl());
            m.decls.insert(specs_pos + 1, phase_specs_decl());
        }
        if m.name == "issue" {
            let specs_pos = m.decls.iter().position(|d| d.name == "IssueStatusSpec").map_or(m.decls.len(), |i| i + 1);
            m.decls.insert(specs_pos, issue_closed_statuses_decl());
            m.decls.insert(specs_pos + 1, issue_status_order_decl());
            m.decls.insert(specs_pos + 2, issue_status_tones_decl());
            m.decls.insert(specs_pos + 3, issue_status_specs_decl());
            m.decls.insert(specs_pos + 4, is_closed_issue_status_decl());
            m.decls.push(issue_stage_wants_user_decl());
            let scope_pos = m.decls.iter().position(|d| d.name == "IssueScope").map_or(m.decls.len(), |i| i + 1);
            m.decls.insert(scope_pos, issue_scope_statuses_decl());
        }
        if m.name == "envelope" {
            m.decls.extend(biz_code_decls());
        }
        if m.name == "note" {
            let specs_pos = m.decls.iter().position(|d| d.name == "NoteTypeSpec").map_or(m.decls.len(), |i| i + 1);
            m.decls.insert(specs_pos, note_types_decl());
            m.decls.insert(specs_pos + 1, note_type_specs_decl());
            m.decls.push(base_date_range_separators_decl());
        }
        if m.name == "provider" {
            let pos = m
                .decls
                .iter()
                .position(|d| d.name == "ProviderConnectionAdapter")
                .map_or(m.decls.len(), |i| i + 1);
            m.decls.insert(pos, provider_default_base_urls_decl());
        }
    }
    fold_tags(&mut modules);
    let mut home: BTreeMap<&str, &str> = BTreeMap::new();
    for m in &modules {
        for d in &m.decls {
            if let Some(other) = home.insert(&d.name, m.name) {
                panic!("{} is declared in both {other} and {}", d.name, m.name);
            }
        }
    }
    let mut out_files = Vec::with_capacity(modules.len() * 2);
    for m in &modules {
        let mut imports: BTreeMap<&str, Vec<&str>> = BTreeMap::new();
        let mut unknown = Vec::new();
        let own: Vec<&str> = m.decls.iter().map(|d| d.name.as_str()).collect();
        let mut named: Vec<&str> = m.decls.iter().flat_map(|d| type_names(&d.text)).collect();
        named.sort_unstable();
        named.dedup();
        for n in named {
            if own.contains(&n) || BUILTIN.contains(&n) || n.ends_with("Values") && own.contains(&&n[..n.len() - 6]) {
                continue;
            }
            match home.get(n) {
                Some(from) => imports.entry(from).or_default().push(n),
                None => unknown.push(n),
            }
        }
        assert!(
            unknown.is_empty(),
            "contract/{}.rs names {unknown:?}, which no contract module lists in its typescript::module!",
            m.name
        );
        let mut out = String::from(HEADER);
        for (from, names) in &imports {
            out.push_str(&format!("import type {{ {} }} from \"../{from}/shapes.gen\";\n", names.join(", ")));
        }
        if !imports.is_empty() {
            out.push('\n');
        }
        if m.name == "common" {
            out.push_str(BRANDED);
            out.push_str("\n\n");
        }
        for (i, decl) in m.decls.iter().enumerate() {
            if i > 0 {
                out.push('\n');
            }
            for line in decl.text.lines() {
                out.push_str(line.trim_end());
                out.push('\n');
            }
        }
        out_files.push((format!("packages/protocol/src/{}/shapes.gen.ts", m.name), out));
    }
    out_files.push(zod::emit_schema_file(&modules, HEADER, BRAND_NAMES).unwrap_or_else(|e| panic!("{e}")));
    out_files.extend(api::emit_api_files(&home, HEADER));
    let mut barrel = String::from(HEADER);
    for m in &modules {
        barrel.push_str(&format!("export * from \"./{}/shapes.gen\";\n", m.name));
    }
    out_files.push(("packages/protocol/src/shapes.gen.ts".to_owned(), barrel));
    out_files
}

/// A tagged union's member written `{ "kind": "once" } & CronWhenOnce` becomes
/// `CronWhenOnce`, its declaration carrying `"kind": "once"` (or every value
/// it is tagged with, `"kind": "opened" | "split"`): the views name a member by
/// its type and read the tag off it. A member under two tag keys keeps the
/// intersection.
fn fold_tags(modules: &mut [Module]) {
    let mut tags: BTreeMap<String, (String, Vec<String>)> = BTreeMap::new();
    let mut mixed = Vec::new();
    for d in modules.iter().flat_map(|m| &m.decls) {
        for (key, value, member) in tagged_members(&d.text) {
            let (k, values) = tags.entry(member.to_owned()).or_insert_with(|| (key.to_owned(), Vec::new()));
            if k != key {
                mixed.push(member.to_owned());
            } else if !values.iter().any(|v| v == value) {
                values.push(value.to_owned());
            }
        }
    }
    let object =
        |d: &Decl| d.text.contains(&format!("export type {} = {{ ", d.name)) || d.text.contains(&format!("export type {} = Record<symbol, never>;", d.name));
    tags.retain(|member, _| !mixed.contains(member) && modules.iter().flat_map(|m| &m.decls).any(|d| d.name == *member && object(d)));
    for d in modules.iter_mut().flat_map(|m| &mut m.decls) {
        for (member, (key, values)) in &tags {
            for value in values {
                d.text = d.text.replace(&format!("{{ \"{key}\": \"{value}\" }} & {member}"), member);
            }
        }
        if let Some((key, values)) = tags.get(&d.name) {
            let tag = format!("\"{key}\": {}", values.iter().map(|v| format!("\"{v}\"")).collect::<Vec<_>>().join(" | "));
            let empty = format!("export type {} = Record<symbol, never>;", d.name);
            let open = format!("export type {} = {{ ", d.name);
            d.text = if d.text.contains(&empty) {
                d.text.replace(&empty, &format!("{open}{tag}, }};"))
            } else {
                d.text.replacen(&open, &format!("{open}{tag}, "), 1)
            };
        }
    }
    // The member's own union now repeats it once per tag value.
    for d in modules.iter_mut().flat_map(|m| &mut m.decls) {
        for (member, (_, values)) in &tags {
            if values.len() > 1 {
                let twice = format!("{member} | {member}");
                while d.text.contains(&twice) {
                    d.text = d.text.replace(&twice, member);
                }
            }
        }
    }
}

/// Every `{ "key": "value" } & Member` in `text`.
fn tagged_members(text: &str) -> Vec<(&str, &str, &str)> {
    let mut out = Vec::new();
    let mut rest = text;
    while let Some(i) = rest.find("{ \"") {
        rest = &rest[i + 3..];
        let Some((key, after)) = rest.split_once("\": \"") else { break };
        let Some((value, after)) = after.split_once("\" } & ") else { continue };
        let end = after.find(|c: char| !c.is_ascii_alphanumeric() && c != '_').unwrap_or(after.len());
        if !key.contains('"') && !value.contains('"') && end > 0 {
            out.push((key, value, &after[..end]));
        }
    }
    out
}

/// The capitalized names `text` uses outside its comments and string literals.
fn type_names(text: &str) -> Vec<&str> {
    let bytes = text.as_bytes();
    let mut out = Vec::new();
    let mut i = 0;
    while i < bytes.len() {
        match bytes[i] {
            b'/' if text[i..].starts_with("/**") || text[i..].starts_with("/*") => {
                i += text[i..].find("*/").map_or(bytes.len() - i, |e| e + 2);
            }
            b'"' => {
                i += 1;
                while i < bytes.len() && bytes[i] != b'"' {
                    i += if bytes[i] == b'\\' { 2 } else { 1 };
                }
                i += 1;
            }
            c if c.is_ascii_alphabetic() || c == b'_' => {
                let start = i;
                while i < bytes.len() && (bytes[i].is_ascii_alphanumeric() || bytes[i] == b'_') {
                    i += 1;
                }
                if c.is_ascii_uppercase() {
                    out.push(&text[start..i]);
                }
            }
            _ => i += 1,
        }
    }
    out
}
