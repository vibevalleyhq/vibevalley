//! Emits the endpoint surface from `crate::contract::{ENDPOINTS, SUBSCRIPTIONS}`, `crate::NATIVE_ENDPOINTS` and
//! `crate::{HOST_ENDPOINTS, HOST_FRAMES, HOST_EVENTS}`:
//! - `packages/protocol/src/endpoints.gen.ts`: the server's `Handlers` (op → its argument and answer) and `endpoints`
//!   (each op's callers, what it is about, its input and result codecs); `OpTypes` for every op a client can call
//!   (server, native and host); `subscriptions`; `HostFrameTypes` and `HostEventTypes`;
//! - `packages/protocol/src/client.gen.ts`: `VibeValleyApiMethods`, one method per callable op grouped by module and
//!   noun (`api.issue.status.update`, `api.host.readFile`), which the hand-written runtime in `client.ts` extends with
//!   how a call is made.

use std::collections::BTreeMap;

use crate::wire::Caller;

/// An endpoint's input or result as Rust names it: a contract type, wrapped in `Vec<…>` or `Option<…>`, or a primitive.
/// Names written by a macro's `stringify!` carry spaces (`Vec < X >`), which are ignored.
enum Wire<'a> {
    Named(&'a str),
    List(Box<Wire<'a>>),
    Maybe(Box<Wire<'a>>),
    Text,
    Number,
    Bool,
    Unit,
}

fn wire(name: &str) -> Wire<'_> {
    let name = name.trim();
    let wrapped = |outer: &str| {
        name.strip_prefix(outer)
            .map(str::trim_start)
            .and_then(|s| s.strip_prefix('<'))
            .and_then(|s| s.strip_suffix('>'))
    };
    match name {
        "String" => Wire::Text,
        "u8" | "u16" | "u32" | "u64" | "i32" | "i64" | "f32" | "f64" | "usize" => Wire::Number,
        "bool" => Wire::Bool,
        "()" => Wire::Unit,
        _ => {
            if let Some(inner) = wrapped("Vec") {
                Wire::List(Box::new(wire(inner)))
            } else if let Some(inner) = wrapped("Option") {
                Wire::Maybe(Box::new(wire(inner)))
            } else {
                Wire::Named(name)
            }
        }
    }
}

/// The TypeScript type of an input or result; `home` only checks that a named type is declared somewhere.
fn ts(home: &BTreeMap<&str, &str>, w: &Wire<'_>) -> String {
    match w {
        Wire::Text => "string".to_owned(),
        Wire::Number => "number".to_owned(),
        Wire::Bool => "boolean".to_owned(),
        Wire::Unit => "null".to_owned(),
        Wire::List(inner) => format!("{}[]", ts(home, inner)),
        Wire::Maybe(inner) => format!("{} | null", ts(home, inner)),
        Wire::Named(name) => {
            assert!(home.contains_key(name), "an endpoint names {name}, which no contract module declares");
            format!("T.{name}")
        }
    }
}

fn zod(w: &Wire<'_>) -> String {
    match w {
        Wire::Text => "z.string()".to_owned(),
        Wire::Number => "z.number()".to_owned(),
        Wire::Bool => "z.boolean()".to_owned(),
        Wire::Unit => "z.null()".to_owned(),
        Wire::List(inner) => format!("z.array({})", zod(inner)),
        Wire::Maybe(inner) => format!("{}.nullable()", zod(inner)),
        Wire::Named(name) => format!("S.{name}"),
    }
}

fn doc_comment(doc: &str, indent: &str) -> String {
    let doc = doc.trim();
    if doc.is_empty() {
        String::new()
    } else {
        format!("{indent}/** {} */\n", doc.replace("*/", "*\\/"))
    }
}

fn callers(can: &[Caller]) -> String {
    format!("[{}]", can.iter().map(|c| format!("\"{}\"", c.as_str())).collect::<Vec<_>>().join(", "))
}

fn strings(items: &[&str]) -> String {
    format!(
        "[{}]",
        items.iter().map(|s| serde_json::to_string(s).expect("string")).collect::<Vec<_>>().join(", ")
    )
}

const SHAPES_IMPORT: &str = "import type * as T from \"./shapes.gen\";
";

/// A module's methods: its own ops (`issue.create`), then its nouns' (`issue.status.update`).
type MethodGroup<'a> = (Vec<String>, BTreeMap<&'a str, Vec<String>>);

/// `endpoints.gen.ts` and `client.gen.ts`, as (path from the repository root, contents).
pub(crate) fn emit_api_files(home: &BTreeMap<&str, &str>, header: &str) -> Vec<(String, String)> {
    let mut handlers = String::from("/** One answer per op: what the server does with each. */\nexport interface Handlers {\n");
    let mut table = String::from("export const endpoints: readonly Endpoint[] = [\n");
    let mut methods: BTreeMap<&str, MethodGroup<'_>> = BTreeMap::new();
    for e in crate::contract::ENDPOINTS {
        let input = e.input.map(wire);
        let result = e.result.map(wire);
        let arg = input.as_ref().map(|w| ts(home, w));
        let answer = result.as_ref().map_or_else(|| "void".to_owned(), |w| ts(home, w));
        handlers.push_str(&doc_comment(e.doc, "  "));
        handlers.push_str(&format!(
            "  readonly \"{}\": ({}) => Promise<{answer}>;\n",
            e.op,
            arg.as_ref().map_or(String::new(), |a| format!("a: {a}"))
        ));
        let dry = e.dry_run.map_or(String::new(), |d| format!(", dryRun: \"{d}\""));
        table.push_str(&format!(
            "  {{ op: \"{}\", about: {}, input: {}, result: {}, can: {}{dry} }},\n",
            e.op,
            strings(e.about),
            input.as_ref().map_or_else(|| "undefined".to_owned(), zod),
            result.as_ref().map_or_else(|| "undefined".to_owned(), zod),
            callers(e.can),
        ));
    }
    handlers.push_str("}\n");
    table.push_str("];\n");
    // What a client can call: the server's ops, the ops only the native app serves, and the shell's host ops. The
    // server's own tables (`Handlers`, `endpoints`) list only the first.
    let callable = || crate::contract::ENDPOINTS.iter().chain(crate::NATIVE_ENDPOINTS).chain(crate::HOST_ENDPOINTS);
    for e in callable() {
        let input = e.input.map(wire);
        let arg = input.as_ref().map(|w| ts(home, w));
        let answer = e.result.map(wire).map_or_else(|| "void".to_owned(), |w| ts(home, &w));
        let mut parts = e.op.split('.');
        let module = parts.next().expect("op has a module");
        let rest: Vec<&str> = parts.collect();
        let name = rest.last().copied().expect("op has a name");
        let params = arg.as_ref().map_or(String::new(), |a| format!("a: {a}, "));
        let pass = if input.is_some() { "a" } else { "undefined" };
        let indent = if rest.len() == 1 { "    " } else { "      " };
        let method = format!(
            "{doc}{indent}{name}: ({params}options?: {{ signal?: AbortSignal }}): Promise<{answer}> => this.call(\"{op}\", {pass}, options),",
            doc = doc_comment(e.doc, indent),
            op = e.op,
        );
        let group = methods.entry(module).or_default();
        if rest.len() == 1 {
            group.0.push(method);
        } else {
            group.1.entry(rest[0]).or_default().push(method);
        }
    }

    let mut op_types =
        String::from("/** Each op's input and the data its success answers with (`undefined` where there is none). */\nexport interface OpTypes {\n");
    for e in callable() {
        let input = e.input.map(wire).map_or_else(|| "undefined".to_owned(), |w| ts(home, &w));
        let result = e.result.map(wire).map_or_else(|| "undefined".to_owned(), |w| ts(home, &w));
        op_types.push_str(&format!("  readonly \"{}\": {{ readonly input: {input}; readonly result: {result} }};\n", e.op));
    }
    op_types.push_str("}\n");

    let mut subs = String::from("export const subscriptions = {\n");
    for s in crate::contract::SUBSCRIPTIONS {
        subs.push_str(&doc_comment(s.doc, "  "));
        subs.push_str(&format!(
            "  \"{}\": {{ can: {}, payload: S.{}, event: S.{} }},\n",
            s.name,
            callers(s.can),
            s.payload,
            s.event
        ));
    }
    subs.push_str("} as const;\n\nexport type SubscriptionName = keyof typeof subscriptions;\n\n");
    subs.push_str("/** Each subscription's payload and the event it then sends. */\nexport interface SubscriptionTypes {\n");
    for s in crate::contract::SUBSCRIPTIONS {
        assert!(
            home.contains_key(s.payload) && home.contains_key(s.event),
            "subscription {} names an undeclared type",
            s.name
        );
        subs.push_str(&format!(
            "  readonly \"{}\": {{ readonly payload: T.{}; readonly event: T.{} }};\n",
            s.name, s.payload, s.event
        ));
    }
    subs.push_str("}\n");

    let pushes = |title: &str, doc: &str, specs: &[crate::HostPushSpec]| {
        let mut out = format!("/** {doc} */\nexport interface {title} {{\n");
        for p in specs {
            out.push_str(&doc_comment(p.doc, "  "));
            out.push_str(&format!("  readonly \"{}\": {};\n", p.name, ts(home, &wire(p.data))));
        }
        out.push_str("}\n");
        out
    };
    let host_pushes = format!(
        "{}\n{}",
        pushes(
            "HostFrameTypes",
            "Each frame the native shell pushes to a hosted view (read as `frame:<name>`) and its data.",
            crate::HOST_FRAMES
        ),
        pushes(
            "HostEventTypes",
            "Each event the native shell sends a hosted view, by name, and its data.",
            crate::HOST_EVENTS
        ),
    );

    let mut endpoints = String::from(header);
    endpoints.push_str("import { z } from \"zod\";\n\nimport type { Endpoint } from \"./endpoint\";\nimport * as S from \"./schema.gen\";\n");
    endpoints.push_str(SHAPES_IMPORT);
    endpoints.push('\n');
    endpoints.push_str(&handlers);
    endpoints.push('\n');
    endpoints.push_str(&op_types);
    endpoints.push('\n');
    endpoints.push_str(&table);
    endpoints.push('\n');
    endpoints.push_str(&subs);
    endpoints.push('\n');
    endpoints.push_str(&host_pushes);

    let mut client = String::from(header);
    client.push_str("import type { OpTypes } from \"./endpoints.gen\";\n");
    client.push_str(SHAPES_IMPORT);
    client.push_str(
        "\n/** Every op as a method, grouped by module and noun: `api.issue.status.update({ id, status })`. How a call is made is\n * the subclass's (`VibeValleyApi` in client.ts). */\nexport abstract class VibeValleyApiMethods {\n  protected abstract call<O extends keyof OpTypes>(op: O, input: OpTypes[O][\"input\"], options?: { signal?: AbortSignal }): Promise<OpTypes[O][\"result\"]>;\n",
    );
    for (module, (own, nouns)) in &methods {
        client.push_str(&format!("\n  readonly {module} = {{\n"));
        for m in own {
            client.push_str(m);
            client.push('\n');
        }
        for (noun, ms) in nouns {
            client.push_str(&format!("    {noun}: {{\n"));
            for m in ms {
                client.push_str(m);
                client.push('\n');
            }
            client.push_str("    },\n");
        }
        client.push_str("  };\n");
    }
    client.push_str("}\n");

    vec![
        ("packages/protocol/src/endpoints.gen.ts".to_owned(), endpoints),
        ("packages/protocol/src/client.gen.ts".to_owned(), client),
    ]
}
