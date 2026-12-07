//! Emits `packages/protocol/src/schema.gen.ts`: a Zod codec for every type the contract declares, read off the type
//! ts-rs wrote for it, so each codec matches its TypeScript type exactly (`satisfies Codec<T>` checks it). Brands,
//! unit enums, objects, discriminated and plain unions, maps, tuples, literals and recursive types are all covered;
//! a type this cannot read fails the generation with its name instead of falling back to a hand-written schema.
//!
//! Every codec lives in one file, ordered so each is defined before it is used; recursive types are `z.lazy`.

use std::collections::{BTreeMap, BTreeSet};

use crate::typescript::{Decl, Module};

/// Codecs written by hand in `packages/protocol/src/schemaHelpers.ts`, because their wire check is not a shape.
const HAND_CODECS: &[&str] = &["ParticipantId"];

const BRANDED_HELPER: &str = "\
/** A string read as one kind of id. The only place a plain string becomes a branded one without a check of its own. */
const branded = <B extends T.Branded<string>>(): z.ZodType<B, string> =>
  // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- a brand is a promise about where the string came from, not a shape to check
  z.string().transform((s) => s as B);
";

/// A TypeScript type as ts-rs writes it.
#[derive(Debug, Clone, PartialEq)]
enum Ty {
    String,
    Number,
    Boolean,
    Unknown,
    Null,
    Never,
    LitStr(String),
    LitNum(String),
    LitBool(bool),
    Array(Box<Ty>),
    Tuple(Vec<Ty>),
    /// `{ [key in K]: V }`, or with `?` when not every key need be there (a map keyed by an enum).
    Map {
        key: Box<Ty>,
        value: Box<Ty>,
        partial: bool,
    },
    Object(Vec<Field>),
    Union(Vec<Ty>),
    /// `A & B`: ts-rs writes a struct's flattened fields this way, e.g. shared fields `&` a tagged union.
    Intersection(Vec<Ty>),
    Ref(String),
}

#[derive(Debug, Clone, PartialEq)]
struct Field {
    name: String,
    optional: bool,
    ty: Ty,
}

#[derive(Debug, Clone)]
enum Kind {
    Brand,
    Enum,
    Hand,
    Type(Ty),
}

struct Entry {
    kind: Kind,
}

/// Typed error returned when contract declarations cannot be emitted into `schema.gen.ts`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum SchemaEmitError {
    UnreadableTypes(Vec<String>),
    UndeclaredRefs(Vec<String>),
}

impl std::fmt::Display for SchemaEmitError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::UnreadableTypes(names) => write!(f, "schema.gen.ts cannot read these contract types: {}", names.join(", ")),
            Self::UndeclaredRefs(missing) => write!(f, "schema.gen.ts types name types no contract module declares: {}", missing.join("; ")),
        }
    }
}

impl std::error::Error for SchemaEmitError {}

/// The one schema file, as (path from the repository root, contents); `Err` names the types it could not read.
pub(crate) fn emit_schema_file(modules: &[Module], header: &str, brand_names: &[&str]) -> Result<(String, String), SchemaEmitError> {
    let mut entries: BTreeMap<String, Entry> = BTreeMap::new();
    let mut order: Vec<String> = Vec::new();
    let mut unreadable = Vec::new();
    for m in modules {
        for d in &m.decls {
            let Some(kind) = kind_of(d, brand_names, &mut unreadable) else { continue };
            order.push(d.name.clone());
            entries.insert(d.name.clone(), Entry { kind });
        }
    }
    if !unreadable.is_empty() {
        return Err(SchemaEmitError::UnreadableTypes(unreadable));
    }

    let deps: BTreeMap<&str, BTreeSet<&str>> = entries
        .iter()
        .map(|(name, e)| {
            let mut refs = BTreeSet::new();
            if let Kind::Type(ty) = &e.kind {
                collect_refs(ty, &mut refs);
            }
            (name.as_str(), refs.into_iter().filter(|r| entries.contains_key(*r)).collect())
        })
        .collect();
    let missing: Vec<String> = entries
        .iter()
        .filter_map(|(name, e)| match &e.kind {
            Kind::Type(ty) => {
                let mut refs = BTreeSet::new();
                collect_refs(ty, &mut refs);
                let unknown: Vec<&str> = refs.into_iter().filter(|r| !entries.contains_key(*r)).collect();
                (!unknown.is_empty()).then(|| format!("{name} -> {}", unknown.join(", ")))
            }
            _ => None,
        })
        .collect();
    if !missing.is_empty() {
        return Err(SchemaEmitError::UndeclaredRefs(missing));
    }

    let (sorted, cyclic) = topo_order(&order, &deps);
    let codec_of = |name: &str| format!("Codec<T.{name}>");

    // The enums' `…Values` are read at run time, so `T` is a value import as soon as there is one.
    let mut has_enum = false;
    let mut body = String::new();
    for name in &sorted {
        match &entries[name.as_str()].kind {
            Kind::Hand => {}
            Kind::Brand => body.push_str(&format!("export const {name} = branded<T.{name}>();\n")),
            Kind::Enum => {
                has_enum = true;
                body.push_str(&format!("export const {name} = z.enum(T.{name}Values) satisfies {};\n", codec_of(name)));
            }
            Kind::Type(ty) => {
                let expr = render(ty, &entries, &cyclic);
                if cyclic.contains(name.as_str()) {
                    body.push_str(&format!(
                        "export const {name}: {codec} = z.lazy((): {codec} => {expr});\n",
                        codec = codec_of(name)
                    ));
                } else {
                    body.push_str(&format!("export const {name} = {expr} satisfies {};\n", codec_of(name)));
                }
            }
        }
    }

    let mut out = String::from(header);
    out.push_str("import { z } from \"zod\";\n\nimport type { Codec } from \"./codec\";\n");
    out.push_str(&format!("import {{ {} }} from \"./schemaHelpers\";\n", HAND_CODECS.join(", ")));
    out.push_str(if has_enum {
        "import * as T from \"./shapes.gen\";\n"
    } else {
        "import type * as T from \"./shapes.gen\";\n"
    });
    out.push('\n');
    out.push_str(BRANDED_HELPER);
    out.push('\n');
    out.push_str(&format!("export {{ {} }};\n\n", HAND_CODECS.join(", ")));
    out.push_str(&body);
    Ok(("packages/protocol/src/schema.gen.ts".to_owned(), out))
}

fn kind_of(d: &Decl, brand_names: &[&str], unreadable: &mut Vec<String>) -> Option<Kind> {
    if HAND_CODECS.contains(&d.name.as_str()) {
        return Some(Kind::Hand);
    }
    if brand_names.contains(&d.name.as_str()) {
        return Some(Kind::Brand);
    }
    if d.is_unit_enum {
        return Some(Kind::Enum);
    }
    let text = strip_block_comments(&d.text);
    let prefix = format!("export type {} = ", d.name);
    let (_, after) = text.split_once(&prefix)?;
    let rhs = normalize_ws(after.trim().strip_suffix(';').unwrap_or(after.trim()));
    match parse(&rhs) {
        Some(ty) => Some(Kind::Type(ty)),
        None => {
            unreadable.push(d.name.clone());
            None
        }
    }
}

fn parse(src: &str) -> Option<Ty> {
    let src = src.trim();
    if src.is_empty() || !balanced(src) {
        return None;
    }
    let parts = split_top(src, '|');
    if parts.len() > 1 {
        return parts.iter().map(|p| parse(p)).collect::<Option<Vec<_>>>().map(Ty::Union);
    }
    let parts = split_top(src, '&');
    if parts.len() > 1 {
        return parts.iter().map(|p| parse(p)).collect::<Option<Vec<_>>>().map(Ty::Intersection);
    }
    match src {
        "string" => return Some(Ty::String),
        "number" => return Some(Ty::Number),
        "boolean" => return Some(Ty::Boolean),
        "unknown" | "any" => return Some(Ty::Unknown),
        "null" => return Some(Ty::Null),
        "never" => return Some(Ty::Never),
        "true" => return Some(Ty::LitBool(true)),
        "false" => return Some(Ty::LitBool(false)),
        _ => {}
    }
    if let Some(lit) = src.strip_prefix('"').and_then(|s| s.strip_suffix('"')) {
        return (!lit.contains('"')).then(|| Ty::LitStr(lit.to_owned()));
    }
    if src.bytes().all(|b| b.is_ascii_digit() || b == b'-' || b == b'.') {
        return Some(Ty::LitNum(src.to_owned()));
    }
    if let Some(inner) = src.strip_prefix('(').and_then(|s| s.strip_suffix(')'))
        && balanced(inner)
    {
        return parse(inner);
    }
    if let Some(inner) = src.strip_prefix("Array<").and_then(|s| s.strip_suffix('>'))
        && balanced(inner)
    {
        return parse(inner).map(|t| Ty::Array(Box::new(t)));
    }
    if let Some(inner) = src.strip_prefix("Record<").and_then(|s| s.strip_suffix('>'))
        && balanced(inner)
    {
        let [key, value] = split_top(inner, ',')[..] else { return None };
        return Some(Ty::Map {
            key: Box::new(parse(key)?),
            value: Box::new(parse(value)?),
            partial: false,
        });
    }
    if let Some(inner) = src.strip_prefix('[').and_then(|s| s.strip_suffix(']'))
        && balanced(inner)
    {
        return split_top(inner, ',')
            .into_iter()
            .map(str::trim)
            .filter(|p| !p.is_empty())
            .map(parse)
            .collect::<Option<Vec<_>>>()
            .map(Ty::Tuple);
    }
    if let Some(inner) = src.strip_prefix('{').and_then(|s| s.strip_suffix('}'))
        && balanced(inner)
    {
        let inner = inner.trim();
        if let Some(rest) = inner.strip_prefix("[key in ") {
            let (key, partial, value) = match rest.split_once("]?:") {
                Some((key, value)) => (key, true, value),
                None => {
                    let (key, value) = rest.split_once("]:")?;
                    (key, false, value)
                }
            };
            let value = parse(value.trim().trim_end_matches(',').trim())?;
            return Some(Ty::Map {
                key: Box::new(parse(key)?),
                value: Box::new(value),
                partial,
            });
        }
        let mut fields = Vec::new();
        for part in split_top(inner, ',') {
            let part = part.trim();
            if part.is_empty() {
                continue;
            }
            let (raw_name, raw_ty) = split_field(part)?;
            let raw_name = raw_name.trim();
            let (name, optional) = match raw_name.strip_suffix('?') {
                Some(n) => (n.trim(), true),
                None => (raw_name, false),
            };
            let name = name.trim_matches('"');
            if name.is_empty() || !name.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'_' || b == b'$') {
                return None;
            }
            fields.push(Field {
                name: name.to_owned(),
                optional,
                ty: parse(raw_ty)?,
            });
        }
        return Some(Ty::Object(fields));
    }
    is_ident(src).then(|| Ty::Ref(src.to_owned()))
}

/// `name: Type` split at the first top-level `:`.
fn split_field(part: &str) -> Option<(&str, &str)> {
    let mut depth = 0usize;
    let mut in_str = false;
    for (i, ch) in part.char_indices() {
        match ch {
            '"' => in_str = !in_str,
            '<' | '[' | '{' | '(' if !in_str => depth += 1,
            '>' | ']' | '}' | ')' if !in_str => depth = depth.saturating_sub(1),
            ':' if depth == 0 && !in_str => return Some((&part[..i], &part[i + 1..])),
            _ => {}
        }
    }
    None
}

fn collect_refs<'a>(ty: &'a Ty, out: &mut BTreeSet<&'a str>) {
    match ty {
        Ty::Ref(name) => {
            out.insert(name);
        }
        Ty::Array(t) => collect_refs(t, out),
        Ty::Map { key, value, .. } => {
            collect_refs(key, out);
            collect_refs(value, out);
        }
        Ty::Tuple(ts) | Ty::Union(ts) | Ty::Intersection(ts) => ts.iter().for_each(|t| collect_refs(t, out)),
        Ty::Object(fields) => fields.iter().for_each(|f| collect_refs(&f.ty, out)),
        _ => {}
    }
}

/// Every name once, each after what it uses; names in a cycle come back in the second set and are emitted lazily.
fn topo_order<'a>(order: &'a [String], deps: &BTreeMap<&'a str, BTreeSet<&'a str>>) -> (Vec<String>, BTreeSet<&'a str>) {
    #[derive(Clone, Copy, PartialEq)]
    enum Mark {
        Visiting,
        Done,
    }
    fn visit<'a>(
        name: &'a str,
        deps: &BTreeMap<&'a str, BTreeSet<&'a str>>,
        marks: &mut BTreeMap<&'a str, Mark>,
        stack: &mut Vec<&'a str>,
        out: &mut Vec<String>,
        cyclic: &mut BTreeSet<&'a str>,
    ) {
        match marks.get(name) {
            Some(Mark::Done) => return,
            Some(Mark::Visiting) => {
                if let Some(at) = stack.iter().position(|n| *n == name) {
                    cyclic.extend(stack[at..].iter().copied());
                }
                return;
            }
            None => {}
        }
        marks.insert(name, Mark::Visiting);
        stack.push(name);
        for dep in deps.get(name).into_iter().flatten() {
            visit(dep, deps, marks, stack, out, cyclic);
        }
        stack.pop();
        marks.insert(name, Mark::Done);
        out.push(name.to_owned());
    }
    let mut marks = BTreeMap::new();
    let mut out = Vec::with_capacity(order.len());
    let mut cyclic = BTreeSet::new();
    for name in order {
        visit(name, deps, &mut marks, &mut Vec::new(), &mut out, &mut cyclic);
    }
    (out, cyclic)
}

fn render(ty: &Ty, entries: &BTreeMap<String, Entry>, cyclic: &BTreeSet<&str>) -> String {
    match ty {
        Ty::String => "z.string()".to_owned(),
        Ty::Number => "z.number()".to_owned(),
        Ty::Boolean => "z.boolean()".to_owned(),
        Ty::Unknown => "z.unknown()".to_owned(),
        Ty::Null => "z.null()".to_owned(),
        Ty::Never => "z.never()".to_owned(),
        Ty::LitStr(s) => format!("z.literal({})", serde_json::to_string(s).expect("literal")),
        Ty::LitNum(n) => format!("z.literal({n})"),
        Ty::LitBool(b) => format!("z.literal({b})"),
        Ty::Array(t) => format!("z.array({})", render(t, entries, cyclic)),
        Ty::Tuple(ts) => format!("z.tuple([{}])", ts.iter().map(|t| render(t, entries, cyclic)).collect::<Vec<_>>().join(", ")),
        Ty::Map { key, value, partial } => format!(
            "z.{}({}, {})",
            if *partial { "partialRecord" } else { "record" },
            render(key, entries, cyclic),
            render(value, entries, cyclic)
        ),
        Ty::Ref(name) => name.clone(),
        Ty::Object(fields) => render_object(fields, entries, cyclic),
        Ty::Intersection(parts) => parts
            .iter()
            .map(|p| render(p, entries, cyclic))
            .reduce(|a, b| format!("z.intersection({a}, {b})"))
            .unwrap_or_else(|| "z.never()".to_owned()),
        Ty::Union(members) => {
            let nullable = members.contains(&Ty::Null);
            let rest: Vec<&Ty> = members.iter().filter(|m| **m != Ty::Null).collect();
            let inner = match rest.as_slice() {
                [one] => render(one, entries, cyclic),
                _ => match discriminant(&rest, entries, cyclic) {
                    Some(key) => format!(
                        "z.discriminatedUnion({}, [{}])",
                        serde_json::to_string(&key).expect("key"),
                        rest.iter().map(|m| render(m, entries, cyclic)).collect::<Vec<_>>().join(", ")
                    ),
                    None => format!("z.union([{}])", rest.iter().map(|m| render(m, entries, cyclic)).collect::<Vec<_>>().join(", ")),
                },
            };
            if nullable { format!("{inner}.nullable()") } else { inner }
        }
    }
}

fn render_object(fields: &[Field], entries: &BTreeMap<String, Entry>, cyclic: &BTreeSet<&str>) -> String {
    if fields.is_empty() {
        return "z.object({})".to_owned();
    }
    let mut s = String::from("z.object({\n");
    for f in fields {
        let expr = render(&f.ty, entries, cyclic);
        let expr = if f.optional { format!("z.exactOptional({expr})") } else { expr };
        let key = if is_ident(&f.name) {
            f.name.clone()
        } else {
            serde_json::to_string(&f.name).expect("key")
        };
        s.push_str(&format!("  {key}: {expr},\n"));
    }
    s.push_str("})");
    s
}

/// The key every member of an object union pins to a distinct string literal, when there is one. Members must be
/// objects written out or named non-lazy object types, as `z.discriminatedUnion` reads their shape eagerly.
fn discriminant(members: &[&Ty], entries: &BTreeMap<String, Entry>, cyclic: &BTreeSet<&str>) -> Option<String> {
    let objects: Vec<&[Field]> = members
        .iter()
        .map(|m| match m {
            Ty::Object(fields) => Some(fields.as_slice()),
            Ty::Ref(name) if !cyclic.contains(name.as_str()) => match &entries.get(name)?.kind {
                Kind::Type(Ty::Object(fields)) => Some(fields.as_slice()),
                _ => None,
            },
            _ => None,
        })
        .collect::<Option<Vec<_>>>()?;
    let first = objects.first()?;
    first
        .iter()
        .filter(|f| !f.optional && matches!(f.ty, Ty::LitStr(_)))
        .map(|f| f.name.clone())
        .find(|key| {
            let mut seen = BTreeSet::new();
            objects.iter().all(|fields| {
                fields
                    .iter()
                    .find(|f| f.name == *key && !f.optional)
                    .and_then(|f| if let Ty::LitStr(v) = &f.ty { Some(v.clone()) } else { None })
                    .is_some_and(|v| seen.insert(v))
            })
        })
}

fn is_ident(s: &str) -> bool {
    let mut bytes = s.bytes();
    let Some(first) = bytes.next() else {
        return false;
    };
    (first.is_ascii_alphabetic() || first == b'_' || first == b'$') && bytes.all(|b| b.is_ascii_alphanumeric() || b == b'_' || b == b'$')
}

fn balanced(s: &str) -> bool {
    let mut depth: i32 = 0;
    let mut in_str = false;
    for ch in s.chars() {
        match ch {
            '"' => in_str = !in_str,
            '<' | '[' | '{' | '(' if !in_str => depth += 1,
            '>' | ']' | '}' | ')' if !in_str => {
                depth -= 1;
                if depth < 0 {
                    return false;
                }
            }
            _ => {}
        }
    }
    depth == 0 && !in_str
}

fn split_top(s: &str, sep: char) -> Vec<&str> {
    let mut parts = Vec::new();
    let mut depth: usize = 0;
    let mut in_str = false;
    let mut start = 0;
    for (idx, ch) in s.char_indices() {
        match ch {
            '"' => in_str = !in_str,
            '<' | '[' | '{' | '(' if !in_str => depth += 1,
            '>' | ']' | '}' | ')' if !in_str => depth = depth.saturating_sub(1),
            c if c == sep && depth == 0 && !in_str => {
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

    fn emit(modules: &[Module]) -> String {
        emit_schema_file(modules, "// hdr\n\n", &["IssueId"]).expect("emits").1
    }

    #[test]
    fn emits_every_kind_of_contract_type_in_dependency_order() {
        let common = Module {
            name: "common",
            decls: vec![
                decl("IssueId", "export type IssueId = Branded<\"IssueId\">;", false),
                decl(
                    "Locale",
                    "export const LocaleValues = [\"zh\", \"en\"] as const;\nexport type Locale = (typeof LocaleValues)[number];",
                    true,
                ),
                decl("ParticipantId", "export type ParticipantId = `user:${string}`;", false),
            ],
        };
        let demo = Module {
            name: "demo",
            decls: vec![
                decl(
                    "Outer",
                    "export type Outer = { inner: Inner, issue: IssueId, locale?: Locale, ranges: Array<[number, number]>, cell: Cell, };",
                    false,
                ),
                decl(
                    "Inner",
                    "/** doc */\nexport type Inner = { name: string, note: string | null, counts: { [key in string]: number }, ok: true, };",
                    false,
                ),
                decl(
                    "Cell",
                    "export type Cell = { \"_tag\": \"text\", value: string, } | { \"_tag\": \"number\", value: number, };",
                    false,
                ),
                decl("Tree", "export type Tree = { id: string, children?: Array<Tree>, };", false),
                decl("Either", "export type Either = Inner | Tree;", false),
                decl(
                    "Block",
                    "export type Block = { id: string, children?: Array<Block>, } & ({ \"type\": \"a\", text: string, } | { \"type\": \"b\", } );",
                    false,
                ),
                decl(
                    "Ready",
                    "export type Ready = { readiness: Record<Locale, boolean>, refused: { [key in Locale]?: string }, };",
                    false,
                ),
            ],
        };
        let out = emit(&[common, demo]);
        assert!(out.contains("import { ParticipantId } from \"./schemaHelpers\";"));
        assert!(out.contains("import * as T from \"./shapes.gen\";"));
        assert!(out.contains("export const IssueId = branded<T.IssueId>();"));
        assert!(out.contains("export const Locale = z.enum(T.LocaleValues) satisfies Codec<T.Locale>;"));
        assert!(out.find("export const Inner =").unwrap() < out.find("export const Outer =").unwrap());
        assert!(out.find("export const Cell =").unwrap() < out.find("export const Outer =").unwrap());
        assert!(out.contains("ranges: z.array(z.tuple([z.number(), z.number()])),"));
        assert!(out.contains("note: z.string().nullable(),"));
        assert!(out.contains("counts: z.record(z.string(), z.number()),"));
        assert!(out.contains("ok: z.literal(true),"));
        assert!(out.contains("locale: z.exactOptional(Locale),"));
        assert!(out.contains("z.discriminatedUnion(\"_tag\", [z.object({"));
        assert!(out.contains("export const Tree: Codec<T.Tree> = z.lazy((): Codec<T.Tree> => z.object({"));
        assert!(out.contains("export const Either = z.union([Inner, Tree]) satisfies Codec<T.Either>;"));
        assert!(out.contains("export const Block: Codec<T.Block> = z.lazy((): Codec<T.Block> => z.intersection(z.object({"));
        assert!(out.contains("readiness: z.record(Locale, z.boolean()),"));
        assert!(out.contains("refused: z.partialRecord(Locale, z.string()),"));
    }

    #[test]
    fn a_type_it_cannot_read_fails_the_generation_by_name() {
        let demo = Module {
            name: "demo",
            decls: vec![decl("Odd", "export type Odd = keyof Foo;", false)],
        };
        let err = emit_schema_file(&[demo], "", &[]).unwrap_err();
        assert!(err.contains("Odd"), "{err}");
    }
}
