//! Emits reusable building-block Zod codecs into `packages/protocol/src/<module>/schema.gen.ts`:
//! - Branded ID codecs in `common/schema.gen.ts`
//! - Unit enum codecs (`z.enum(T.<Name>Values)`)
//! - Non-recursive plain struct codecs (`z.object({ ... }) satisfies Codec<T.<Name>>`) in topological order,
//!   referencing same-module codecs and `common` building blocks (`IssueId`, `NoteId`, `Locale`, `Spent`, …).

use std::collections::BTreeSet;

use crate::typescript::{Decl, Module};

const BRANDED_HELPER: &str = "\
/** A string read as one kind of id. The only place a plain string becomes a branded one without a check of its own. */
const branded = <B extends T.Branded<string>>(): z.ZodType<B, string> =>
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- a brand is a promise about where the string came from, not a shape to check
  z.string().transform((s) => s as B);
";

#[derive(Debug, Clone)]
struct FieldSpec {
    name: String,
    optional: bool,
    ty: String,
}

#[derive(Debug, Clone)]
struct EmittedStruct {
    name: String,
    fields: Vec<FieldSpec>,
}

/// Emits `(path, contents)` for every module that has generated building-block schemas.
pub(crate) fn emit_schema_files(modules: &[Module], header: &str, brand_names: &[&str]) -> Vec<(String, String)> {
    let common_mod = modules.iter().find(|m| m.name == "common");
    let common_codecs: BTreeSet<String> = match common_mod {
        Some(m) => {
            let empty = BTreeSet::new();
            let (_, emitted) = resolve_module_structs(m, &empty, brand_names);
            let mut names: BTreeSet<String> = brand_names.iter().map(|s| (*s).to_owned()).collect();
            for d in &m.decls {
                if d.is_unit_enum {
                    names.insert(d.name.clone());
                }
            }
            for s in emitted {
                names.insert(s.name);
            }
            names
        }
        None => BTreeSet::new(),
    };

    let mut out = Vec::new();
    for m in modules {
        let is_common = m.name == "common";
        let allowed_common = if is_common { BTreeSet::new() } else { common_codecs.clone() };
        let brands: &[&str] = if is_common { brand_names } else { &[] };
        let enums: Vec<&str> = m.decls.iter().filter(|d| d.is_unit_enum).map(|d| d.name.as_str()).collect();
        let (used_common, structs) = resolve_module_structs(m, &allowed_common, brands);

        if brands.is_empty() && enums.is_empty() && structs.is_empty() {
            continue;
        }

        let mut schema = String::from(header);
        schema.push_str("import { z } from \"zod\";\n\nimport type { Codec } from \"../codec\";\n");
        if !used_common.is_empty() {
            let joined = used_common.iter().cloned().collect::<Vec<_>>().join(", ");
            schema.push_str(&format!("import {{ {joined} }} from \"../common/schema.gen\";\n"));
        }
        if !enums.is_empty() {
            schema.push_str("import * as T from \"./shapes.gen\";\n\n");
        } else {
            schema.push_str("import type * as T from \"./shapes.gen\";\n\n");
        }

        if !brands.is_empty() {
            schema.push_str(BRANDED_HELPER);
            schema.push('\n');
            for name in brands {
                schema.push_str(&format!("export const {name} = branded<T.{name}>();\n"));
            }
            if !enums.is_empty() || !structs.is_empty() {
                schema.push('\n');
            }
        }

        for name in &enums {
            schema.push_str(&format!("export const {name} = z.enum(T.{name}Values) satisfies Codec<T.{name}>;\n"));
        }

        if !enums.is_empty() && !structs.is_empty() {
            schema.push('\n');
        }

        let own_set: BTreeSet<String> = brands
            .iter()
            .map(|s| (*s).to_owned())
            .chain(enums.iter().map(|s| (*s).to_owned()))
            .chain(structs.iter().map(|s| s.name.clone()))
            .collect();

        for (idx, st) in structs.iter().enumerate() {
            if idx > 0 {
                schema.push('\n');
            }
            schema.push_str(&format!("export const {} = z.object({{\n", st.name));
            for field in &st.fields {
                let mut refs = BTreeSet::new();
                let expr = render_type(&field.ty, &own_set, &allowed_common, &mut refs).expect("validated struct field must render");
                let rhs = if field.optional { format!("z.exactOptional({expr})") } else { expr };
                schema.push_str(&format!("  {}: {rhs},\n", field.name));
            }
            schema.push_str(&format!("}}) satisfies Codec<T.{}>;\n", st.name));
        }

        out.push((format!("packages/protocol/src/{}/schema.gen.ts", m.name), schema));
    }
    out
}

/// Resolves all non-recursive plain object structs in `m` whose fields only reference primitives,
/// arrays, tuples, nullables, same-module enums/brands/structs, and `allowed_common` codecs.
/// Returns `(referenced_common_names, topologically_sorted_structs)`.
fn resolve_module_structs(m: &Module, allowed_common: &BTreeSet<String>, brands: &[&str]) -> (BTreeSet<String>, Vec<EmittedStruct>) {
    let mut base_ready: BTreeSet<String> = brands.iter().map(|s| (*s).to_owned()).collect();
    for d in &m.decls {
        if d.is_unit_enum {
            base_ready.insert(d.name.clone());
        }
    }

    let mut candidates: Vec<(String, Vec<FieldSpec>)> = Vec::new();
    for d in &m.decls {
        if d.is_unit_enum {
            continue;
        }
        if let Some(fields) = parse_plain_struct(d) {
            candidates.push((d.name.clone(), fields));
        }
    }

    // Iteratively emit structs whose dependencies are all satisfied (natural topological sort;
    // excludes self-recursive and mutually recursive structs automatically).
    let mut ready = base_ready;
    let mut emitted: Vec<EmittedStruct> = Vec::new();
    let mut emitted_names: BTreeSet<String> = BTreeSet::new();
    let mut used_common: BTreeSet<String> = BTreeSet::new();

    loop {
        let mut progressed = false;
        for (name, fields) in &candidates {
            if emitted_names.contains(name) {
                continue;
            }
            let mut field_common = BTreeSet::new();
            let all_ok = fields.iter().all(|f| render_type(&f.ty, &ready, allowed_common, &mut field_common).is_some());
            if all_ok {
                ready.insert(name.clone());
                emitted_names.insert(name.clone());
                used_common.extend(field_common);
                emitted.push(EmittedStruct {
                    name: name.clone(),
                    fields: fields.clone(),
                });
                progressed = true;
            }
        }
        if !progressed {
            break;
        }
    }

    (used_common, emitted)
}

/// Parses `export type Name = { field: Type, opt?: Type, };` (ignoring JSDoc comments).
/// Returns `None` for unions, intersections, index signatures, or nested inline object literals.
fn parse_plain_struct(decl: &Decl) -> Option<Vec<FieldSpec>> {
    let stripped = strip_block_comments(&decl.text);
    let prefix = format!("export type {} = ", decl.name);
    let (_, after) = stripped.split_once(&prefix)?;
    let body = after.trim().strip_suffix(';')?.trim();
    let inner = body.strip_prefix('{')?.strip_suffix('}')?.trim();
    if inner.contains('{') || inner.contains('}') {
        return None;
    }
    let mut fields = Vec::new();
    for part in split_top_level(inner, ',') {
        let part = part.trim();
        if part.is_empty() {
            continue;
        }
        let (raw_name, raw_ty) = part.split_once(':')?;
        let raw_name = raw_name.trim();
        let (name, optional) = match raw_name.strip_suffix('?') {
            Some(n) => (n.trim(), true),
            None => (raw_name, false),
        };
        if name.is_empty() || !name.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'_') {
            return None;
        }
        let ty = normalize_ws(raw_ty);
        if ty.is_empty() {
            return None;
        }
        fields.push(FieldSpec {
            name: name.to_owned(),
            optional,
            ty,
        });
    }
    Some(fields)
}

fn render_type(ty: &str, own_ready: &BTreeSet<String>, allowed_common: &BTreeSet<String>, used_common: &mut BTreeSet<String>) -> Option<String> {
    let ty = ty.trim();

    // Check top-level union: only `<T> | null` is handled here.
    let union_parts = split_top_level(ty, '|');
    if union_parts.len() > 1 {
        if union_parts.len() == 2 && union_parts[1].trim() == "null" {
            let inner = render_type(union_parts[0].trim(), own_ready, allowed_common, used_common)?;
            return Some(format!("{inner}.nullable()"));
        }
        return None;
    }

    match ty {
        "string" => return Some("z.string()".to_owned()),
        "number" => return Some("z.number()".to_owned()),
        "boolean" => return Some("z.boolean()".to_owned()),
        "unknown" => return Some("z.unknown()".to_owned()),
        _ => {}
    }

    if let Some(inner) = ty.strip_prefix("Array<").and_then(|s| s.strip_suffix('>'))
        && has_balanced_delims(inner)
    {
        let inner_codec = render_type(inner.trim(), own_ready, allowed_common, used_common)?;
        return Some(format!("z.array({inner_codec})"));
    }

    if let Some(inner) = ty.strip_prefix('[').and_then(|s| s.strip_suffix(']'))
        && has_balanced_delims(inner)
    {
        let parts = split_top_level(inner, ',');
        if !parts.is_empty() {
            let mut rendered = Vec::with_capacity(parts.len());
            for p in parts {
                let p = p.trim();
                if p.is_empty() {
                    return None;
                }
                rendered.push(render_type(p, own_ready, allowed_common, used_common)?);
            }
            return Some(format!("z.tuple([{}])", rendered.join(", ")));
        }
    }

    if is_ident(ty) {
        if own_ready.contains(ty) {
            return Some(ty.to_owned());
        }
        if allowed_common.contains(ty) {
            used_common.insert(ty.to_owned());
            return Some(ty.to_owned());
        }
    }

    None
}

fn is_ident(s: &str) -> bool {
    let mut bytes = s.bytes();
    let Some(first) = bytes.next() else {
        return false;
    };
    (first.is_ascii_alphabetic() || first == b'_') && bytes.all(|b| b.is_ascii_alphanumeric() || b == b'_')
}

fn has_balanced_delims(s: &str) -> bool {
    let mut depth: i32 = 0;
    for ch in s.chars() {
        match ch {
            '<' | '[' | '{' | '(' => depth += 1,
            '>' | ']' | '}' | ')' => {
                depth -= 1;
                if depth < 0 {
                    return false;
                }
            }
            _ => {}
        }
    }
    depth == 0
}

fn split_top_level(s: &str, sep: char) -> Vec<&str> {
    let mut parts = Vec::new();
    let mut depth: usize = 0;
    let mut start = 0;
    for (idx, ch) in s.char_indices() {
        match ch {
            '<' | '[' | '{' | '(' => depth += 1,
            '>' | ']' | '}' | ')' => depth = depth.saturating_sub(1),
            c if c == sep && depth == 0 => {
                parts.push(&s[start..idx]);
                start = idx + ch.len_utf8();
            }
            _ => {}
        }
    }
    parts.push(&s[start..]);
    parts
}

fn strip_block_comments(text: &str) -> String {
    let mut out = String::with_capacity(text.len());
    let mut rest = text;
    while let Some(start) = rest.find("/*") {
        out.push_str(&rest[..start]);
        let after = &rest[start + 2..];
        match after.find("*/") {
            Some(end) => rest = &after[end + 2..],
            None => return out,
        }
    }
    out.push_str(rest);
    out
}

fn normalize_ws(s: &str) -> String {
    s.split_whitespace().collect::<Vec<_>>().join(" ")
}

#[cfg(test)]
mod tests {
    use super::*;

    fn decl(name: &str, text: &str, is_unit_enum: bool) -> Decl {
        Decl {
            name: name.to_owned(),
            text: text.to_owned(),
            is_unit_enum,
        }
    }

    #[test]
    fn emits_brands_enums_and_topologically_sorted_structs() {
        let common = Module {
            name: "common",
            decls: vec![
                decl("IssueId", "export type IssueId = Branded<\"IssueId\">;", false),
                decl(
                    "Locale",
                    "export const LocaleValues = [\"zh\", \"en\"] as const;\nexport type Locale = (typeof LocaleValues)[number];",
                    true,
                ),
                decl("Spent", "export type Spent = { tokens: number, usd?: number, };", false),
            ],
        };
        let demo = Module {
            name: "demo",
            decls: vec![
                decl(
                    "Outer",
                    "export type Outer = { inner: Inner, issue: IssueId, locale?: Locale, ranges: Array<[number, number]>, };",
                    false,
                ),
                decl("Inner", "export type Inner = { name: string, note: string | null, };", false),
                decl("Recursive", "export type Recursive = { id: string, children?: Array<Recursive>, };", false),
            ],
        };

        let files = emit_schema_files(&[common, demo], "// hdr\n\n", &["IssueId"]);
        let common_out = &files.iter().find(|(p, _)| p.ends_with("common/schema.gen.ts")).unwrap().1;
        assert!(common_out.contains("export const IssueId = branded<T.IssueId>();"));
        assert!(common_out.contains("export const Locale = z.enum(T.LocaleValues) satisfies Codec<T.Locale>;"));
        assert!(common_out.contains("export const Spent = z.object({"));

        let demo_out = &files.iter().find(|(p, _)| p.ends_with("demo/schema.gen.ts")).unwrap().1;
        assert!(demo_out.contains("import { IssueId, Locale } from \"../common/schema.gen\";"));
        assert!(demo_out.contains("import type * as T from \"./shapes.gen\";"));
        let inner_pos = demo_out.find("export const Inner =").unwrap();
        let outer_pos = demo_out.find("export const Outer =").unwrap();
        assert!(inner_pos < outer_pos, "Inner must be emitted before Outer");
        assert!(demo_out.contains("ranges: z.array(z.tuple([z.number(), z.number()])),"));
        assert!(!demo_out.contains("export const Recursive ="));
    }
}
