import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";

const root = resolve(import.meta.dirname, "../..");

export const RICH_GEN_TS = "apps/mac/ui/infra/rich.gen.ts";
/** Where the types inside a `Wire<…>` come from: the contract generated from crates/protocol. */
const CONTRACT_MODULE = "@vibevalley/protocol";
export const RICH_GEN_HEADER = "// Generated from crates/rich via Rust registry metadata (just gen-rich). Do not edit.";

/** nsh-supplied types imported from `nsh` / `nsh/base` rather than re-declared locally. */
const EXTERNAL_TYPES: Readonly<Record<string, "nsh" | "nsh/base">> = {
  Modifiers: "nsh",
  TextViewClasses: "nsh/base",
  TextViewLinks: "nsh/base",
  TextViewStyles: "nsh/base",
};

/** Built-in / nsh ambient identifiers that must never be imported from `@vibevalley/protocol`. */
const AMBIENT_TYPE_NAMES = new Set(["ComponentHostProps", "JSX", "Omit", "Promise", "Readonly", "Record", "Uint8Array"]);

export interface RichPropMeta {
  readonly name: string;
  readonly tsType: string;
  readonly optional: boolean;
  readonly doc: string;
}

export interface RichEventMeta {
  readonly name: string;
  readonly arg: string;
  readonly dataTsType: string;
  readonly doc: string;
}

export interface RichComponentMeta {
  readonly name: string;
  readonly doc: string;
  readonly props: readonly RichPropMeta[];
  readonly events: readonly RichEventMeta[];
}

export interface RichParamMeta {
  readonly name: string;
  readonly tsType: string;
  readonly optional: boolean;
}

export interface RichFnMeta {
  readonly name: string;
  readonly doc: string;
  readonly params: readonly RichParamMeta[];
  readonly returns: string | null;
}

export interface RichModuleMeta {
  readonly name: string;
  readonly doc: string;
  readonly flat: boolean;
  readonly functions: readonly RichFnMeta[];
}

export interface RichMetadata {
  readonly specifier: string;
  readonly typeDeclarations: readonly string[];
  readonly components: readonly RichComponentMeta[];
  readonly modules: readonly RichModuleMeta[];
}

function asRecord(value: unknown, where: string): Record<string, unknown> {
  if (typeof value !== "object" || value === null || Array.isArray(value)) throw new Error(`${where}: expected object`);
  return Object.fromEntries(Object.entries(value));
}

function asString(value: unknown, where: string): string {
  if (typeof value !== "string") throw new Error(`${where}: expected string`);
  return value;
}

function asBool(value: unknown, where: string): boolean {
  if (typeof value !== "boolean") throw new Error(`${where}: expected boolean`);
  return value;
}

function asArray(value: unknown, where: string): unknown[] {
  if (!Array.isArray(value)) throw new Error(`${where}: expected array`);
  return value;
}

export function parseRichMetadata(rawJson: string): RichMetadata {
  const obj = asRecord(JSON.parse(rawJson), "RichMetadata");
  return {
    specifier: asString(obj.specifier, "RichMetadata.specifier"),
    typeDeclarations: asArray(obj.typeDeclarations, "RichMetadata.typeDeclarations").map((v, i) => asString(v, `typeDeclarations[${i}]`)),
    components: asArray(obj.components, "RichMetadata.components").map((raw, i) => {
      const c = asRecord(raw, `components[${i}]`);
      return {
        name: asString(c.name, `components[${i}].name`),
        doc: asString(c.doc, `components[${i}].doc`),
        props: asArray(c.props, `components[${i}].props`).map((pRaw, j) => {
          const p = asRecord(pRaw, `components[${i}].props[${j}]`);
          return {
            name: asString(p.name, `components[${i}].props[${j}].name`),
            tsType: asString(p.tsType, `components[${i}].props[${j}].tsType`),
            optional: asBool(p.optional, `components[${i}].props[${j}].optional`),
            doc: asString(p.doc, `components[${i}].props[${j}].doc`),
          };
        }),
        events: asArray(c.events, `components[${i}].events`).map((eRaw, j) => {
          const e = asRecord(eRaw, `components[${i}].events[${j}]`);
          return {
            name: asString(e.name, `components[${i}].events[${j}].name`),
            arg: asString(e.arg, `components[${i}].events[${j}].arg`),
            dataTsType: asString(e.dataTsType, `components[${i}].events[${j}].dataTsType`),
            doc: asString(e.doc, `components[${i}].events[${j}].doc`),
          };
        }),
      };
    }),
    modules: asArray(obj.modules, "RichMetadata.modules").map((raw, i) => {
      const m = asRecord(raw, `modules[${i}]`);
      return {
        name: asString(m.name, `modules[${i}].name`),
        doc: asString(m.doc, `modules[${i}].doc`),
        flat: asBool(m.flat, `modules[${i}].flat`),
        functions: asArray(m.functions, `modules[${i}].functions`).map((fRaw, j) => {
          const f = asRecord(fRaw, `modules[${i}].functions[${j}]`);
          const ret = f.returns;
          if (ret !== null && typeof ret !== "string") throw new Error(`modules[${i}].functions[${j}].returns: expected string | null`);
          return {
            name: asString(f.name, `modules[${i}].functions[${j}].name`),
            doc: asString(f.doc, `modules[${i}].functions[${j}].doc`),
            params: asArray(f.params, `modules[${i}].functions[${j}].params`).map((pRaw, k) => {
              const p = asRecord(pRaw, `modules[${i}].functions[${j}].params[${k}]`);
              return {
                name: asString(p.name, `modules[${i}].functions[${j}].params[${k}].name`),
                tsType: asString(p.tsType, `modules[${i}].functions[${j}].params[${k}].tsType`),
                optional: asBool(p.optional, `modules[${i}].functions[${j}].params[${k}].optional`),
              };
            }),
            returns: ret,
          };
        }),
      };
    }),
  };
}

function byCodeUnit(a: string, b: string): number {
  if (a === b) return 0;
  return a < b ? -1 : 1;
}

function cleanDoc(doc: string): string {
  return doc
    .replaceAll(/\[`(?:(?:crate|self|super)::)*([\w:]+)`\](?:\([^)]*\))?/gu, "`$1`")
    .replaceAll(/`(?:(?:crate|self|super)::)+([\w:]+)`/gu, "`$1`")
    .replaceAll("*/", "*\\/")
    .trim();
}

function jsdoc(doc: string, indent: string): string[] {
  const cleaned = cleanDoc(doc);
  if (cleaned === "") return [];
  const lines = cleaned.split("\n").map((l) => l.trimEnd());
  if (lines.length === 1) return [`${indent}/** ${lines[0] ?? ""} */`];
  return [`${indent}/**`, ...lines.map((l) => (l ? `${indent} * ${l}` : `${indent} *`)), `${indent} */`];
}

/** Simplifies nsh-core's `(Ident)[]` array syntax to `Ident[]` while keeping union arrays parenthesized. */
function simplifyArraySyntax(ts: string): string {
  return ts.replaceAll(/\(([A-Za-z_]\w*)\)\[\]/gu, "$1[]");
}

function normalizeTsType(tsType: string): string {
  return simplifyArraySyntax(tsType).trim();
}

/** Converts an `nsh` event name (`press`, `nodePress`) to its JSX handler name (`onPress`, `onNodePress`). */
function handlerName(eventName: string): string {
  const first = eventName[0];
  if (!first) return "on";
  return `on${first.toUpperCase()}${eventName.slice(1)}`;
}

/** Extracts the declared identifier of a `JsObject` interface or `PropEnum` union block. */
function declaredTypeName(block: string): string | undefined {
  return /^export (?:interface|type) (\w+)/mu.exec(block)?.[1];
}

/** Collects PascalCase type identifiers referenced in a TS type expression outside string literals. */
function referencedTypeNames(tsType: string): string[] {
  const stripped = tsType.replaceAll(/"(?:\\.|[^"\\])*"/gu, " ").replaceAll(/'(?:\\.|[^'\\])*'/gu, " ");
  return [...stripped.matchAll(/\b([A-Z][A-Za-z0-9_]*)\b/gu)].map((m) => m[1] ?? "").filter(Boolean);
}

/** Renders `apps/mac/ui/infra/rich.gen.ts` from Rust-emitted `RichMetadata`. */
export function renderRichGenTs(meta: RichMetadata): string {
  const imports = new Map<string, Set<string>>();
  const use = (mod: string, name: string): void => {
    const set = imports.get(mod) ?? new Set<string>();
    set.add(name);
    imports.set(mod, set);
  };
  use("nsh", "ComponentHostProps");
  use("nsh", "JSX");

  const localDecls: { name: string; text: string }[] = [];
  const localNames = new Set<string>();
  for (const raw of meta.typeDeclarations) {
    const name = declaredTypeName(raw);
    if (!name || Object.hasOwn(EXTERNAL_TYPES, name)) continue;
    localNames.add(name);
    const cleaned = raw
      .split("\n")
      .map((line) => {
        const trimmed = line.trimStart();
        if (trimmed.startsWith("/**") || trimmed.startsWith("*")) {
          return line.replaceAll(/`(?:(?:crate|self|super)::)+([\w:]+)`/gu, "`$1`");
        }
        return simplifyArraySyntax(line);
      })
      .join("\n");
    localDecls.push({ name, text: cleaned });
  }
  localDecls.sort((a, b) => byCodeUnit(a.name, b.name));

  const recordRefs = (tsType: string): void => {
    for (const name of referencedTypeNames(tsType)) {
      if (AMBIENT_TYPE_NAMES.has(name) || localNames.has(name)) continue;
      const external = EXTERNAL_TYPES[name];
      if (external) use(external, name);
      else use(CONTRACT_MODULE, name);
    }
  };

  for (const decl of localDecls) {
    for (const line of decl.text.split("\n")) {
      const trimmed = line.trimStart();
      if (trimmed.startsWith("/**") || trimmed.startsWith("*") || trimmed.startsWith("export ")) continue;
      const colon = line.indexOf(":");
      if (colon !== -1) recordRefs(line.slice(colon + 1));
    }
  }

  const body: string[] = [];
  for (const decl of localDecls) {
    body.push(decl.text, "");
  }

  const componentLines: string[] = [];
  for (const component of meta.components) {
    const iface = `${component.name}Props`;
    body.push(...jsdoc(component.doc, ""), `export interface ${iface} extends ComponentHostProps {`);
    for (const p of component.props) {
      const ts = normalizeTsType(p.tsType);
      recordRefs(ts);
      body.push(...jsdoc(p.doc, "  "), `  ${p.name}${p.optional ? "?" : ""}: ${ts};`);
    }
    for (const ev of component.events) {
      const data = normalizeTsType(ev.dataTsType);
      const handler = data === "void" ? "() => void" : `(${ev.arg}: ${data}) => void`;
      if (data !== "void") recordRefs(data);
      body.push(...jsdoc(ev.doc, "  "), `  ${handlerName(ev.name)}?: ${handler};`);
    }
    body.push("}", "");
    componentLines.push(`  ${component.name}: (props: ${iface}) => JSX.Element;`);
  }

  body.push(
    "/** Native components registered on `vibevalley/rich` by `crates/rich/src/lib.rs` `registry()`. */",
    "export interface VvRichComponents {",
    ...componentLines,
    "}",
    "",
  );

  for (const mod of meta.modules) {
    if (!mod.flat) throw new Error(`Registered module \`${mod.name}\` must be flat`);
    body.push(...jsdoc(mod.doc, ""), `export interface ${mod.name}Module {`);
    for (const fn of mod.functions) {
      const params = fn.params.map((p) => {
        const ts = normalizeTsType(p.tsType);
        recordRefs(ts);
        if (p.optional) return `${p.name}?: ${ts}`;
        return `${p.name}: ${ts.endsWith(" | null") ? `${ts} | undefined` : ts}`;
      });
      const ret = fn.returns ? normalizeTsType(fn.returns) : "void";
      if (ret !== "void") recordRefs(ret);
      body.push(...jsdoc(fn.doc, "  "), `  ${fn.name}: (${params.join(", ")}) => ${ret};`);
    }
    body.push("}", "");
  }

  const header = [RICH_GEN_HEADER, "/* oxlint-disable vibevalley/one-absent -- Rust Option<T> native props accept either null or omission from JS */"];
  for (const module of ["nsh", "nsh/base", CONTRACT_MODULE]) {
    const names = imports.get(module);
    if (names && names.size > 0) header.push(`import type { ${[...names].toSorted(byCodeUnit).join(", ")} } from "${module}";`);
  }
  while (body.at(-1) === "") body.pop();
  return [...header, "", ...body, ""].join("\n");
}

function readOptional(path: string): string | undefined {
  try {
    return readFileSync(path, "utf8");
  } catch (err) {
    if (err instanceof Error && "code" in err && err.code === "ENOENT") return undefined;
    throw err;
  }
}

/** Writes (or with `checkOnly` only compares) `rich.gen.ts` from Rust metadata; returns the drifted paths. */
export function runRichGen(meta: RichMetadata, checkOnly: boolean, rootDir = root): string[] {
  const path = resolve(rootDir, RICH_GEN_TS);
  const content = renderRichGenTs(meta);
  if (readOptional(path) === content) return [];
  if (!checkOnly) {
    mkdirSync(dirname(path), { recursive: true });
    writeFileSync(path, content, "utf8");
  }
  return [path];
}

function readMetadataInput(argv: readonly string[]): string {
  const inputIdx = argv.indexOf("--input");
  if (inputIdx !== -1) {
    const inputPath = argv[inputIdx + 1];
    if (!inputPath) throw new Error("--input requires a JSON file path");
    return readFileSync(inputPath, "utf8");
  }
  if (argv.includes("--stdin") || !process.stdin.isTTY) {
    return readFileSync(0, "utf8");
  }
  throw new Error("Expected Rust metadata JSON on stdin (`just gen-rich`) or via `--input <path>`.");
}

if (import.meta.main) {
  const argv = process.argv.slice(2);
  const checkOnly = argv.includes("--check");
  const meta = parseRichMetadata(readMetadataInput(argv));
  const drifted = runRichGen(meta, checkOnly);
  if (checkOnly && drifted.length > 0) {
    console.error(`${RICH_GEN_TS} is out of sync with crates/rich metadata.`);
    console.error("Fix: just gen-rich");
    process.exit(1);
  }
}
