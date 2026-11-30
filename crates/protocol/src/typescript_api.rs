//! Emits the endpoint surface from `crate::contract::{ENDPOINTS, SUBSCRIPTIONS}`:
//! - `packages/protocol/src/endpoints.gen.ts`: `Handlers` (op → its argument and answer), `endpoints` (each op's
//!   callers, what it is about, its input and result codecs) and `subscriptions`;
//! - `packages/protocol/src/client.gen.ts`: `VibeValleyApiMethods`, one method per op grouped by module and noun
//!   (`api.issue.status.update`), which the hand-written runtime in `client.ts` extends with how a call is made.

use std::collections::{BTreeMap, BTreeSet};

use crate::wire::Caller;

/// An endpoint's input or result as Rust names it: a contract type, wrapped in `Vec<…>` or `Option<…>`, or `String`.
enum Wire<'a> {
    Named(&'a str),
    List(Box<Wire<'a>>),
    Maybe(Box<Wire<'a>>),
    Text,
}

fn wire(name: &str) -> Wire<'_> {
    if name == "String" {
        Wire::Text
    } else if let Some(inner) = name.strip_prefix("Vec<").and_then(|s| s.strip_suffix('>')) {
        Wire::List(Box::new(wire(inner)))
    } else if let Some(inner) = name.strip_prefix("Option<").and_then(|s| s.strip_suffix('>')) {
        Wire::Maybe(Box::new(wire(inner)))
    } else {
        Wire::Named(name)
    }
}

struct Names<'a> {
    home: &'a BTreeMap<&'a str, &'a str>,
    used: BTreeSet<&'a str>,
}

impl<'a> Names<'a> {
    fn ts(&mut self, w: &Wire<'a>) -> String {
        match w {
            Wire::Text => "string".to_owned(),
            Wire::List(inner) => format!("{}[]", self.ts(inner)),
            Wire::Maybe(inner) => format!("{} | null", self.ts(inner)),
            Wire::Named(name) => {
                let module = self
                    .home
                    .get(name)
                    .unwrap_or_else(|| panic!("an endpoint names {name}, which no contract module declares"));
                self.used.insert(module);
                format!("{module}Shapes.{name}")
            }
        }
    }
}

fn zod(w: &Wire<'_>) -> String {
    match w {
        Wire::Text => "z.string()".to_owned(),
        Wire::List(inner) => format!("z.array({})", zod(inner)),
        Wire::Maybe(inner) => format!("{}.nullable()", zod(inner)),
        Wire::Named(name) => format!("S.{name}"),
    }
}

fn doc_comment(doc: &str, indent: &str) -> String {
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

fn shape_imports(used: &BTreeSet<&str>) -> String {
    used.iter()
        .map(|m| format!("import type * as {m}Shapes from \"./{m}/shapes.gen\";\n"))
        .collect()
}

/// A module's methods: its own ops (`issue.create`), then its nouns' (`issue.status.update`).
type MethodGroup<'a> = (Vec<String>, BTreeMap<&'a str, Vec<String>>);

/// `endpoints.gen.ts` and `client.gen.ts`, as (path from the repository root, contents).
pub(crate) fn emit_api_files(home: &BTreeMap<&str, &str>, header: &str) -> Vec<(String, String)> {
    let mut names = Names { home, used: BTreeSet::new() };
    let mut handlers = String::from("/** One answer per op: what the server does with each. */\nexport interface Handlers {\n");
    let mut table = String::from("export const endpoints: readonly Endpoint[] = [\n");
    let mut methods: BTreeMap<&str, MethodGroup<'_>> = BTreeMap::new();
    for e in crate::contract::ENDPOINTS {
        let input = e.input.map(wire);
        let result = e.result.map(wire);
        let arg = input.as_ref().map(|w| names.ts(w));
        let answer = result.as_ref().map_or_else(|| "void".to_owned(), |w| names.ts(w));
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

        let path = format!("/api/v1/{}", e.op.replace('.', "/"));
        let mut parts = e.op.split('.');
        let module = parts.next().expect("op has a module");
        let rest: Vec<&str> = parts.collect();
        let name = rest.last().copied().expect("op has a name");
        let params = arg.as_ref().map_or(String::new(), |a| format!("a: {a}, "));
        let pass = if input.is_some() { "a" } else { "undefined" };
        let indent = if rest.len() == 1 { "    " } else { "      " };
        let method = format!(
            "{doc}{indent}{name}: ({params}options?: {{ signal?: AbortSignal }}): Promise<{answer}> => this.call<{answer}>(\"{op}\", \"{path}\", {pass}, options),",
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
    handlers.push_str("}\n");
    table.push_str("];\n");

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
    subs.push_str("} as const;\n\nexport type SubscriptionName = keyof typeof subscriptions;\n");

    let mut endpoints = String::from(header);
    endpoints.push_str("import { z } from \"zod\";\n\nimport type { Endpoint } from \"./endpoint\";\nimport * as S from \"./schema.gen\";\n");
    endpoints.push_str(&shape_imports(&names.used));
    endpoints.push('\n');
    endpoints.push_str(&handlers);
    endpoints.push('\n');
    endpoints.push_str(&table);
    endpoints.push('\n');
    endpoints.push_str(&subs);

    let mut client = String::from(header);
    client.push_str(&shape_imports(&names.used));
    client.push_str(
        "\n/** Every op as a method, grouped by module and noun: `api.issue.status.update({ id, status })`. How a call is made is\n * the subclass's (`VibeValleyApi` in client.ts). */\nexport abstract class VibeValleyApiMethods {\n  protected abstract call<R>(op: string, path: string, input: unknown, options?: { signal?: AbortSignal }): Promise<R>;\n",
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
