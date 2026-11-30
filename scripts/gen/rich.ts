import { mkdirSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";

const root = resolve(import.meta.dirname, "../..");

export const RICH_SRC = "crates/rich/src";
export const RICH_GEN_TS = "apps/mac/ui/infra/rich.gen.ts";
/** Where the types inside a `Wire<…>` come from: the contract generated from crates/protocol. */
const CONTRACT_MODULE = "@vibevalley/protocol";
export const RICH_GEN_HEADER = "// Generated from crates/rich/src (vpx scripts/gen/rich.ts). Do not edit.";

export interface RustSourceFile {
  readonly path: string;
  readonly source: string;
}

export interface RichField {
  readonly name: string;
  readonly rustType: string;
  readonly optional: boolean;
  readonly doc: readonly string[];
}

export interface RichStruct {
  readonly name: string;
  readonly doc: readonly string[];
  readonly fields: readonly RichField[];
}

export interface RichEventVariant {
  readonly name: string;
  /** Payload type of an `#[args(event)] Variant(Payload)` variant; undefined for a unit variant. */
  readonly payload: string | undefined;
  readonly doc: readonly string[];
}

export interface RichEventEnum {
  readonly name: string;
  readonly variants: readonly RichEventVariant[];
}

export interface RichPropEnum {
  readonly name: string;
  readonly doc: readonly string[];
  readonly values: readonly string[];
}

export interface RichComponent {
  readonly name: string;
  readonly props: string;
  readonly event: string | undefined;
}

export interface RichModuleParam {
  readonly name: string;
  readonly rustType: string;
}

export interface RichModuleFn {
  readonly name: string;
  readonly params: readonly RichModuleParam[];
  readonly ret: string | undefined;
  readonly doc: readonly string[];
}

export interface RichModule {
  readonly name: string;
  readonly doc: readonly string[];
  readonly fns: readonly RichModuleFn[];
}

export interface RichRegistry {
  readonly components: readonly string[];
  readonly modules: readonly string[];
}

export interface RichContract {
  readonly props: readonly RichStruct[];
  readonly objects: readonly RichStruct[];
  readonly events: readonly RichEventEnum[];
  readonly propEnums: readonly RichPropEnum[];
  readonly components: readonly RichComponent[];
  readonly modules: readonly RichModule[];
  readonly registry: RichRegistry;
}

/** nsh-supplied types the generated module imports instead of declaring. */
const EXTERNAL_TYPES: Readonly<Record<string, "nsh" | "nsh/base">> = {
  Modifiers: "nsh",
  TextViewClasses: "nsh/base",
  TextViewLinks: "nsh/base",
  TextViewStyles: "nsh/base",
};

const NUMBER_TYPES = new Set(["u8", "u16", "u32", "u64", "usize", "i8", "i16", "i32", "i64", "isize", "f32", "f64"]);
const STRING_TYPES = new Set(["SharedString", "String", "str"]);

/** snake_case → camelCase exactly as nsh-macros `camel` does (first char lowercased, `r#` stripped). */
export function camel(name: string): string {
  const bare = name.startsWith("r#") ? name.slice(2) : name;
  let out = "";
  let upper = false;
  for (const [i, ch] of [...bare].entries()) {
    if (ch === "_") upper = true;
    else if (i === 0) out += ch.toLowerCase();
    else if (upper) {
      out += ch.toUpperCase();
      upper = false;
    } else out += ch;
  }
  return out;
}

/**
 * Replaces comments and the contents of string/char literals with spaces (newlines kept), so brace
 * matching and regexes over the result see only code while offsets still index the original source.
 */
export function maskRust(source: string): string {
  const out = [...source];
  const blank = (from: number, to: number): void => {
    for (let k = from; k < to; k++) if (out[k] !== "\n") out[k] = " ";
  };
  let i = 0;
  while (i < source.length) {
    const ch = source[i];
    const next = source[i + 1];
    if (ch === "/" && next === "/") {
      const end = source.indexOf("\n", i);
      const stop = end === -1 ? source.length : end;
      blank(i, stop);
      i = stop;
      continue;
    }
    if (ch === "/" && next === "*") {
      let depth = 1;
      let k = i + 2;
      while (k < source.length && depth > 0) {
        if (source[k] === "/" && source[k + 1] === "*") {
          depth++;
          k += 2;
        } else if (source[k] === "*" && source[k + 1] === "/") {
          depth--;
          k += 2;
        } else k++;
      }
      blank(i, k);
      i = k;
      continue;
    }
    const raw = (ch === "r" || ch === "b") && !/\w/u.test(source[i - 1] ?? "") ? /^b?r(#*)"/u.exec(source.slice(i, i + 260)) : null;
    if (raw) {
      const hashes = raw[1] ?? "";
      const contentStart = i + raw[0].length;
      const close = source.indexOf(`"${hashes}`, contentStart);
      if (close === -1) throw new Error(`Unterminated raw string at offset ${i}`);
      blank(contentStart, close);
      i = close + 1 + hashes.length;
      continue;
    }
    if (ch === '"') {
      let k = i + 1;
      while (k < source.length && source[k] !== '"') k += source[k] === "\\" ? 2 : 1;
      blank(i + 1, k);
      i = k + 1;
      continue;
    }
    if (ch === "'") {
      // Char literal (`'a'`, `'\n'`, `'\u{1F600}'`); a lifetime (`'static`) has no closing quote nearby.
      const lit = /^'(?:\\(?:u\{[0-9a-fA-F_]+\}|x[0-9a-fA-F]{2}|.)|[^\\'])'/u.exec(source.slice(i, i + 16));
      if (lit) {
        blank(i + 1, i + lit[0].length - 1);
        i += lit[0].length;
        continue;
      }
    }
    i++;
  }
  return out.join("");
}

function matchClose(masked: string, open: number): number {
  const pairs: Record<string, string> = { "{": "}", "(": ")", "[": "]", "<": ">" };
  const opener = masked[open] ?? "";
  const closer = pairs[opener];
  if (!closer) throw new Error(`No bracket at offset ${open}`);
  let depth = 0;
  for (let k = open; k < masked.length; k++) {
    const c = masked[k];
    if (c === opener) depth++;
    else if (c === closer && !(closer === ">" && masked[k - 1] === "-")) {
      depth--;
      if (depth === 0) return k;
    }
  }
  throw new Error(`Unbalanced '${opener}' at offset ${open}`);
}

/** Splits `text` at commas outside any `()`, `[]`, `{}` or `<>` nesting; returns [start, end) ranges. */
function splitTopLevel(masked: string, from: number, to: number): [number, number][] {
  const ranges: [number, number][] = [];
  let depth = 0;
  let start = from;
  for (let k = from; k < to; k++) {
    const c = masked[k];
    if (c === "(" || c === "[" || c === "{" || c === "<") depth++;
    else if (c === ")" || c === "]" || c === "}" || (c === ">" && masked[k - 1] !== "-")) depth--;
    else if (c === "," && depth === 0) {
      ranges.push([start, k]);
      start = k + 1;
    }
  }
  ranges.push([start, to]);
  return ranges.filter(([a, b]) => masked.slice(a, b).trim().length > 0);
}

/** `///` lines inside `source[from, to)`. */
function docsIn(source: string, from: number, to: number): string[] {
  const docs: string[] = [];
  for (const line of source.slice(from, to).split("\n")) {
    const m = /^\s*\/\/\/ ?(.*?)\s*$/u.exec(line);
    if (m) docs.push(m[1] ?? "");
  }
  return docs;
}

/** `///` lines (and attributes) directly above the item starting at `at`. */
function docsAbove(source: string, at: number): string[] {
  const lines = source.slice(0, at).split("\n");
  lines.pop();
  const docs: string[] = [];
  for (let k = lines.length - 1; k >= 0; k--) {
    const line = (lines[k] ?? "").trim();
    const doc = /^\/\/\/ ?(.*)$/u.exec(line);
    if (doc) docs.unshift((doc[1] ?? "").trimEnd());
    else if (line.startsWith("#[") || line.startsWith("#![")) continue;
    else break;
  }
  return docs;
}

interface Attr {
  readonly name: string;
  readonly args: string;
}

/** Leading `#[name(args)]` attributes of a segment (args read from the unmasked source) and the rest. */
function takeAttrs(source: string, masked: string, from: number, to: number): { attrs: Attr[]; rest: string } {
  const attrs: Attr[] = [];
  let k = from;
  for (;;) {
    while (k < to && /\s/u.test(masked[k] ?? "")) k++;
    if (masked[k] !== "#" || masked[k + 1] !== "[") break;
    const close = matchClose(masked, k + 1);
    const body = source.slice(k + 2, close).trim();
    const m = /^([\w:]+)\s*(?:\(([\s\S]*)\))?$/u.exec(body);
    if (m) attrs.push({ name: m[1] ?? "", args: (m[2] ?? "").trim() });
    k = close + 1;
  }
  return { attrs, rest: masked.slice(k, to).trim() };
}

function normalizeType(ty: string): string {
  return ty
    .replaceAll(/\s+/gu, " ")
    .replaceAll(/\s*([<>,&])\s*/gu, "$1")
    .replaceAll(",", ", ")
    .trim();
}

/** Splits `Name<Inner>` (path-qualified allowed) into its last segment and the first generic argument. */
function genericOf(ty: string): { head: string; args: string[] } {
  const t = ty.trim();
  const open = t.indexOf("<");
  if (open === -1) return { head: t.split("::").pop() ?? t, args: [] };
  const close = matchClose(t, open);
  const head = t.slice(0, open).trim();
  const inner = t.slice(open + 1, close);
  return { head: head.split("::").pop() ?? head, args: splitTopLevel(inner, 0, inner.length).map(([a, b]) => inner.slice(a, b).trim()) };
}

function isOption(ty: string): boolean {
  return genericOf(ty).head === "Option";
}

function hasDefault(attrs: readonly Attr[]): boolean {
  return attrs.some((a) => a.name === "prop" && /(?:^|,)\s*default\b/u.test(a.args));
}

function propRename(attrs: readonly Attr[]): string | undefined {
  for (const a of attrs) {
    if (a.name !== "prop") continue;
    const m = /\brename\s*=\s*"([^"]*)"/u.exec(a.args);
    if (m) return m[1];
  }
  return undefined;
}

function derives(attrsText: string): string[] {
  return [...attrsText.matchAll(/#\[derive\(([^)]*)\)\]/gu)].flatMap((m) => (m[1] ?? "").split(",").map((s) => s.trim().split("::").pop() ?? ""));
}

interface Item {
  readonly kind: "struct" | "enum";
  readonly name: string;
  readonly derives: readonly string[];
  readonly doc: readonly string[];
  readonly bodyFrom: number;
  readonly bodyTo: number;
}

function findItems(source: string, masked: string): Item[] {
  const items: Item[] = [];
  const re = /((?:#\[[^\]]*\]\s*)+)pub(?:\([^)]*\))?\s+(struct|enum)\s+(\w+)[^{;(]*\{/gu;
  for (const m of masked.matchAll(re)) {
    const d = derives(m[1] ?? "");
    if (!d.some((x) => x === "Props" || x === "JsObject" || x === "Event" || x === "PropEnum")) continue;
    const open = (m.index ?? 0) + m[0].length - 1;
    items.push({
      kind: m[2] === "enum" ? "enum" : "struct",
      name: m[3] ?? "",
      derives: d,
      doc: docsAbove(source, m.index ?? 0),
      bodyFrom: open + 1,
      bodyTo: matchClose(masked, open),
    });
  }
  return items;
}

function parseFields(source: string, masked: string, item: Item, owner: string): RichField[] {
  return splitTopLevel(masked, item.bodyFrom, item.bodyTo).map(([a, b]) => {
    const { attrs, rest } = takeAttrs(source, masked, a, b);
    const m = /^(?:pub(?:\([^)]*\))?\s+)?(r#\w+|\w+)\s*:\s*([\s\S]+)$/u.exec(rest);
    if (!m) throw new Error(`${owner}: cannot parse field \`${rest}\``);
    const rawType = normalizeType(m[2] ?? "");
    const prop = genericOf(rawType);
    const rustType = prop.head === "Prop" && prop.args[0] ? prop.args[0] : rawType;
    return {
      name: propRename(attrs) ?? camel(m[1] ?? ""),
      rustType,
      optional: isOption(rustType) || hasDefault(attrs),
      doc: docsIn(source, a, b),
    };
  });
}

function parseVariants(source: string, masked: string, item: Item): { attrs: Attr[]; rest: string; doc: string[] }[] {
  return splitTopLevel(masked, item.bodyFrom, item.bodyTo).map(([a, b]) => ({ ...takeAttrs(source, masked, a, b), doc: docsIn(source, a, b) }));
}

function parseEvent(source: string, masked: string, item: Item): RichEventEnum {
  const variants = parseVariants(source, masked, item).map(({ attrs, rest, doc }) => {
    const unit = /^(\w+)$/u.exec(rest);
    if (unit) return { name: unit[1] ?? "", payload: undefined, doc };
    const tuple = /^(\w+)\s*\(([\s\S]+)\)$/u.exec(rest);
    const args = attrs.find((x) => x.name === "args")?.args;
    if (!tuple || args !== "event" || splitTopLevel(tuple[2] ?? "", 0, (tuple[2] ?? "").length).length !== 1) {
      throw new Error(`${item.name}: only unit variants and \`#[args(event)] Variant(Payload)\` are supported, got \`${rest}\``);
    }
    return { name: tuple[1] ?? "", payload: normalizeType(tuple[2] ?? ""), doc };
  });
  return { name: item.name, variants };
}

function parsePropEnum(source: string, masked: string, item: Item): RichPropEnum {
  const values = parseVariants(source, masked, item).flatMap(({ attrs, rest }) => {
    if (!/^\w+$/u.test(rest)) throw new Error(`${item.name}: PropEnum variants have no fields, got \`${rest}\``);
    const aliases = attrs.flatMap((a) => (a.name === "prop" ? [...a.args.matchAll(/\balias\s*=\s*"([^"]*)"/gu)].map((m) => m[1] ?? "") : []));
    return [propRename(attrs) ?? camel(rest), ...aliases];
  });
  return { name: item.name, doc: item.doc, values };
}

function parseComponents(masked: string): RichComponent[] {
  const re = /#\[component\]\s*pub\s+fn\s+(\w+)\s*\(\s*\w+\s*:\s*(\w+)\s*(?:,\s*\w+\s*:\s*Scope\s*(?:<\s*(\w+)\s*>)?\s*)?,?\s*\)/gu;
  return [...masked.matchAll(re)].map((m) => ({ name: m[1] ?? "", props: m[2] ?? "", event: m[3] }));
}

function parseModules(source: string, masked: string, path: string): RichModule[] {
  const modules: RichModule[] = [];
  for (const m of masked.matchAll(/#\[module(?:\(([^)]*)\))?\]\s*impl\s+(\w+)\s*\{/gu)) {
    const name = m[2] ?? "";
    if ((m[1] ?? "").trim() !== "flat") throw new Error(`${path}: \`#[module]\` impl ${name} must be \`#[module(flat)]\``);
    const open = (m.index ?? 0) + m[0].length - 1;
    const close = matchClose(masked, open);
    const structAt = masked.search(new RegExp(`#\\[module\\]\\s*pub\\s+struct\\s+${name}\\s*;`, "u"));
    const fns: RichModuleFn[] = [];
    let k = open + 1;
    while (k < close) {
      const c = masked[k];
      if (c === "{") {
        k = matchClose(masked, k) + 1;
        continue;
      }
      const fn = /^pub\s+(async\s+)?fn\s+(\w+)\s*\(/u.exec(masked.slice(k, k + 200));
      if (fn && /\W/u.test(masked[k - 1] ?? " ")) {
        if (fn[1]) throw new Error(`${path}: async module fn ${fn[2] ?? ""} is not supported`);
        const paren = k + fn[0].length - 1;
        const parenClose = matchClose(masked, paren);
        const bodyOpen = masked.indexOf("{", parenClose);
        const retText = masked.slice(parenClose + 1, bodyOpen).trim();
        const ret = retText.startsWith("->") ? normalizeType(retText.slice(2).replace(/\bwhere\b[\s\S]*$/u, "")) : undefined;
        const params = splitTopLevel(masked, paren + 1, parenClose).map(([a, b]) => {
          const p = /^(?:mut\s+)?(\w+)\s*:\s*([\s\S]+)$/u.exec(masked.slice(a, b).trim());
          if (!p) throw new Error(`${path}: cannot parse param \`${masked.slice(a, b).trim()}\` of ${fn[2] ?? ""}`);
          return { name: camel(p[1] ?? ""), rustType: normalizeType(p[2] ?? "") };
        });
        fns.push({ name: camel(fn[2] ?? ""), params, ret, doc: docsAbove(source, k) });
        k = bodyOpen;
        continue;
      }
      k++;
    }
    modules.push({ name, doc: structAt === -1 ? [] : docsAbove(source, structAt), fns });
  }
  return modules;
}

/** Component and module registration order from `pub fn registry()` in `lib.rs`. */
export function parseRegistry(libSource: string): RichRegistry {
  const masked = maskRust(libSource);
  const at = masked.search(/pub\s+fn\s+registry\s*\(\s*\)\s*->\s*Registry\s*\{/u);
  if (at === -1) throw new Error("crates/rich/src/lib.rs: `pub fn registry() -> Registry` not found");
  const open = masked.indexOf("{", at);
  const body = masked.slice(open, matchClose(masked, open));
  return {
    components: [...body.matchAll(/\.register::<(\w+)>\(\)/gu)].map((m) => m[1] ?? ""),
    modules: [...body.matchAll(/\.module::<(\w+)>\(\)/gu)].map((m) => m[1] ?? ""),
  };
}

/** Extracts the JS-facing contract (`Props`, `JsObject`, `Event`, `PropEnum`, components, flat modules) from Rust sources. */
export function parseRichContract(files: readonly RustSourceFile[]): RichContract {
  const props: RichStruct[] = [];
  const objects: RichStruct[] = [];
  const events: RichEventEnum[] = [];
  const propEnums: RichPropEnum[] = [];
  const components: RichComponent[] = [];
  const modules: RichModule[] = [];
  let registry: RichRegistry | undefined;
  for (const file of files) {
    const masked = maskRust(file.source);
    for (const item of findItems(file.source, masked)) {
      if (item.derives.includes("Props")) props.push({ name: item.name, doc: item.doc, fields: parseFields(file.source, masked, item, item.name) });
      if (item.derives.includes("JsObject")) objects.push({ name: item.name, doc: item.doc, fields: parseFields(file.source, masked, item, item.name) });
      if (item.derives.includes("Event")) events.push(parseEvent(file.source, masked, item));
      if (item.derives.includes("PropEnum")) propEnums.push(parsePropEnum(file.source, masked, item));
    }
    components.push(...parseComponents(masked));
    modules.push(...parseModules(file.source, masked, file.path));
    if (file.path.endsWith("lib.rs") && /pub\s+fn\s+registry\s*\(/u.test(masked)) registry = parseRegistry(file.source);
  }
  if (!registry) throw new Error("No `pub fn registry()` found in the Rust sources");
  return { props, objects, events, propEnums, components, modules, registry };
}

function cleanDoc(line: string): string {
  return line
    .replaceAll(/\[`(?:(?:crate|self|super)::)*([\w:]+)`\](?:\([^)]*\))?/gu, "`$1`")
    .replaceAll("*/", "*\\/")
    .trimEnd();
}

function jsdoc(doc: readonly string[], indent: string): string[] {
  const lines = doc.map(cleanDoc);
  while (lines.length > 0 && lines.at(-1) === "") lines.pop();
  if (lines.length === 0) return [];
  if (lines.length === 1) return [`${indent}/** ${lines[0] ?? ""} */`];
  return [`${indent}/**`, ...lines.map((l) => (l ? `${indent} * ${l}` : `${indent} *`)), `${indent} */`];
}

class TypeMapper {
  readonly imports = new Map<string, Set<string>>();

  private readonly local: ReadonlySet<string>;

  constructor(local: ReadonlySet<string>) {
    this.local = local;
  }

  /** `contract`: inside `Wire<…>`, where a named type is the generated contract type of the same name. */
  ts(rustType: string, where: string, contract = false): string {
    const ty = rustType.trim().replace(/^&(?:'\w+\s*)?/u, "");
    const { head, args } = genericOf(ty);
    const arg = (k: number): string => {
      const a = args[k];
      if (a === undefined) throw new Error(`${where}: \`${rustType}\` is missing a type argument`);
      return a;
    };
    if (head === "Wire") return this.ts(arg(0), where, true);
    if (head === "JsonObject") return "Readonly<Record<string, unknown>>";
    if (head === "Option") return `${this.ts(arg(0), where, contract)} | null`;
    if (head === "Vec" || ty.startsWith("[")) {
      const inner = this.ts(head === "Vec" ? arg(0) : ty.slice(1, -1), where, contract);
      return /[|&]/u.test(inner) ? `(${inner})[]` : `${inner}[]`;
    }
    if (head === "Result") return this.ts(arg(0), where, contract);
    if (args.length > 0) throw new Error(`${where}: unsupported generic Rust type \`${rustType}\``);
    if (STRING_TYPES.has(head)) return "string";
    if (head === "bool") return "boolean";
    if (head === "()") return "void";
    if (NUMBER_TYPES.has(head)) return "number";
    const external = EXTERNAL_TYPES[head];
    if (external) {
      const set = this.imports.get(external) ?? new Set<string>();
      set.add(head);
      this.imports.set(external, set);
      return head;
    }
    if (this.local.has(head)) return head;
    if (contract) {
      this.use(CONTRACT_MODULE, head);
      return head;
    }
    throw new Error(`${where}: unsupported Rust type \`${rustType}\` (add it to EXTERNAL_TYPES or derive JsObject/PropEnum)`);
  }

  use(module: string, name: string): void {
    const set = this.imports.get(module) ?? new Set<string>();
    set.add(name);
    this.imports.set(module, set);
  }
}

function byCodeUnit(a: string, b: string): number {
  if (a === b) return 0;
  return a < b ? -1 : 1;
}

function byName<T extends { readonly name: string }>(list: readonly T[], kind: string): Map<string, T> {
  const map = new Map<string, T>();
  for (const x of list) {
    if (map.has(x.name)) throw new Error(`Duplicate ${kind} \`${x.name}\``);
    map.set(x.name, x);
  }
  return map;
}

function field(name: string, optional: boolean, type: string): string {
  return `${name}${optional ? "?" : ""}: ${type};`;
}

/** Renders `apps/mac/ui/infra/rich.gen.ts` from a parsed contract. */
export function renderRichGenTs(contract: RichContract): string {
  const sorted = <T extends { readonly name: string }>(list: readonly T[]): T[] => list.toSorted((a, b) => byCodeUnit(a.name, b.name));
  const objects = sorted(contract.objects);
  const propEnums = sorted(contract.propEnums);
  const types = new TypeMapper(new Set([...objects.map((o) => o.name), ...propEnums.map((e) => e.name)]));
  const propsByName = byName(contract.props, "Props struct");
  const eventsByName = byName(contract.events, "Event enum");
  const componentsByName = byName(contract.components, "#[component]");
  const modulesByName = byName(contract.modules, "#[module]");
  types.use("nsh", "ComponentHostProps");
  types.use("nsh", "JSX");

  const body: string[] = [];
  for (const e of propEnums) {
    body.push(...jsdoc(e.doc, ""), `export type ${e.name} = ${e.values.map((v) => JSON.stringify(v)).join(" | ")};`, "");
  }
  for (const o of objects) {
    body.push(...jsdoc(o.doc, ""), `export interface ${o.name} {`);
    for (const f of o.fields) body.push(...jsdoc(f.doc, "  "), `  ${field(f.name, f.optional, types.ts(f.rustType, `${o.name}.${f.name}`))}`);
    body.push("}", "");
  }
  const componentLines: string[] = [];
  for (const name of contract.registry.components) {
    const component = componentsByName.get(name);
    if (!component) throw new Error(`Registered component \`${name}\` has no \`#[component] pub fn ${name}\``);
    const props = propsByName.get(component.props);
    if (!props) throw new Error(`Component \`${name}\` takes \`${component.props}\`, which does not derive Props`);
    const iface = `${name}Props`;
    body.push(...jsdoc(props.doc, ""), `export interface ${iface} extends ComponentHostProps {`);
    for (const f of props.fields) body.push(...jsdoc(f.doc, "  "), `  ${field(f.name, f.optional, types.ts(f.rustType, `${props.name}.${f.name}`))}`);
    if (component.event) {
      const ev = eventsByName.get(component.event);
      if (!ev) throw new Error(`Component \`${name}\` emits \`${component.event}\`, which does not derive Event`);
      for (const v of ev.variants) {
        const handler = v.payload ? `(event: ${types.ts(v.payload, `${ev.name}::${v.name}`)}) => void` : "() => void";
        body.push(...jsdoc(v.doc, "  "), `  on${v.name}?: ${handler};`);
      }
    }
    body.push("}", "");
    componentLines.push(`  ${name}: (props: ${iface}) => JSX.Element;`);
  }
  body.push(
    "/** Native components registered on `vibevalley/rich` by `crates/rich/src/lib.rs` `registry()`. */",
    "export interface VvRichComponents {",
    ...componentLines,
    "}",
    "",
  );
  for (const name of contract.registry.modules) {
    const mod = modulesByName.get(name);
    if (!mod) throw new Error(`Registered module \`${name}\` has no \`#[module(flat)] impl ${name}\``);
    body.push(...jsdoc(mod.doc, ""), `export interface ${name}Module {`);
    for (const fn of mod.fns) {
      // nsh: an `Option` parameter is optional when every parameter after it is an `Option` too.
      let trailing = fn.params.length;
      while (trailing > 0 && isOption(fn.params[trailing - 1]?.rustType ?? "")) trailing--;
      const params = fn.params.map((p, k) => {
        const where = `${name}::${fn.name}(${p.name})`;
        if (k >= trailing) return `${p.name}?: ${types.ts(p.rustType, where)}`;
        const ts = types.ts(p.rustType, where);
        return `${p.name}: ${isOption(p.rustType) ? `${ts} | undefined` : ts}`;
      });
      const ret = fn.ret ? types.ts(fn.ret, `${name}::${fn.name}`) : "void";
      body.push(...jsdoc(fn.doc, "  "), `  ${fn.name}: (${params.join(", ")}) => ${ret};`);
    }
    body.push("}", "");
  }

  const header = [RICH_GEN_HEADER, "/* oxlint-disable vibevalley/one-absent -- Rust Option<T> native props accept either null or omission from JS */"];
  for (const module of ["nsh", "nsh/base", CONTRACT_MODULE]) {
    const names = types.imports.get(module);
    if (names && names.size > 0) header.push(`import type { ${[...names].toSorted(byCodeUnit).join(", ")} } from "${module}";`);
  }
  while (body.at(-1) === "") body.pop();
  return [...header, "", ...body, ""].join("\n");
}

function listRustFiles(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true })
    .toSorted((a, b) => byCodeUnit(a.name, b.name))
    .flatMap((entry) => {
      const path = join(dir, entry.name);
      if (entry.isDirectory()) return listRustFiles(path);
      return entry.name.endsWith(".rs") ? [path] : [];
    });
}

export function readRichSources(rootDir = root): RustSourceFile[] {
  const srcDir = resolve(rootDir, RICH_SRC);
  return listRustFiles(srcDir).map((path) => ({ path: relative(rootDir, path), source: readFileSync(path, "utf8") }));
}

export function generateRichGenTs(rootDir = root): string {
  return renderRichGenTs(parseRichContract(readRichSources(rootDir)));
}

function readOptional(path: string): string | undefined {
  try {
    return readFileSync(path, "utf8");
  } catch (err) {
    if (err instanceof Error && "code" in err && err.code === "ENOENT") return undefined;
    throw err;
  }
}

/** Writes (or with `checkOnly` only compares) `rich.gen.ts`; returns the drifted paths. */
export function runRichGen(checkOnly: boolean, rootDir = root): string[] {
  const path = resolve(rootDir, RICH_GEN_TS);
  const content = generateRichGenTs(rootDir);
  if (readOptional(path) === content) return [];
  if (!checkOnly) {
    mkdirSync(dirname(path), { recursive: true });
    writeFileSync(path, content, "utf8");
  }
  return [path];
}

if (import.meta.main) {
  const checkOnly = process.argv.includes("--check");
  const drifted = runRichGen(checkOnly);
  if (checkOnly && drifted.length > 0) {
    console.error(`${RICH_GEN_TS} is out of sync with ${RICH_SRC}.`);
    console.error("Fix: vpx scripts/gen/rich.ts");
    process.exit(1);
  }
}
