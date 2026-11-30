// Acceptance for the Rust-first contract (docs/subsystems/foundation.md): every shape, endpoint, host op and frame is
// declared once in Rust and reaches TypeScript only as generated code; the desktop bridge is trusted and never decoded
// again; Zod runs only where a value comes from outside the process. Each rule below either holds at zero or is a
// ratchet that may only go down. `vpx scripts/audit/ssot.ts` prints the report; `--json` prints it as JSON; `--full`
// also runs the generators' --check so a stale generated file fails here too.
import { execFileSync } from "node:child_process";
import { existsSync, globSync, readFileSync } from "node:fs";
import { relative, resolve } from "node:path";

const root = resolve(import.meta.dirname, "../..");

/** Where code above the transport lives: the desktop's pages and the phone's. */
const APP_GLOBS = ["apps/mac/ui/**/*.{ts,tsx}", "apps/mobile/src/**/*.{ts,tsx}"];
/** Hand-written protocol code: everything in the package that is not generated. */
const PROTOCOL_GLOBS = ["packages/protocol/src/**/*.ts"];

const isGenerated = (path: string) => path.endsWith(".gen.ts");
const isTest = (path: string) => /\.(test|story)\.tsx?$|\/fixtures?\/|\/test\//u.test(path);
const isVendored = (path: string) => /\/(node_modules|\.nsh|dist)\//u.test(path);

export interface Hit {
  readonly file: string;
  readonly line: number;
  readonly text: string;
}

export interface Rule {
  readonly id: string;
  /** What must hold. */
  readonly holds: string;
  /** What to do when it does not. */
  readonly fix: string;
  /** The most hits allowed: 0 for an invariant, the current count for a ratchet. */
  readonly budget: number;
  readonly scan: (files: readonly SourceFile[]) => Hit[];
}

export interface SourceFile {
  readonly path: string;
  readonly text: string;
}

function files(globs: readonly string[], keep: (path: string) => boolean = () => true): SourceFile[] {
  return globs
    .flatMap((g) => globSync(g, { cwd: root }))
    .filter((p) => !isVendored(p) && keep(p))
    .toSorted()
    .map((path) => ({ path, text: readFileSync(resolve(root, path), "utf8") }));
}

/** Every line of `files` matching `pattern`, skipping comment lines. */
export function grep(files: readonly SourceFile[], pattern: RegExp): Hit[] {
  const hits: Hit[] = [];
  for (const f of files) {
    f.text.split("\n").forEach((text, i) => {
      const code = text.trimStart();
      if (code.startsWith("//") || code.startsWith("*") || code.startsWith("/*")) return;
      if (pattern.test(text)) hits.push({ file: f.path, line: i + 1, text: text.trim() });
    });
  }
  return hits;
}

/** The type names the Rust contract generates (`export type X =` and `export const XValues` in each shapes.gen.ts). */
export function generatedTypeNames(): ReadonlySet<string> {
  const names = new Set<string>();
  for (const f of files(["packages/protocol/src/**/shapes.gen.ts"])) {
    for (const m of f.text.matchAll(/^export (?:type|interface) (\w+)/gmu)) if (m[1]) names.add(m[1]);
  }
  return names;
}

/** Hand-written declarations of a type the contract already generates: a mirror that can drift. */
export function mirrorsIn(files: readonly SourceFile[], generated: ReadonlySet<string>): Hit[] {
  const declaration = /^\s*(?:export\s+)?(?:declare\s+)?(?:interface\s+(\w+)|type\s+(\w+)\s*(?:<[^=]*>)?\s*=|const\s+(\w+)\s*(?::[^=]+)?=\s*z\.)/u;
  const hits: Hit[] = [];
  for (const f of files) {
    f.text.split("\n").forEach((text, i) => {
      const m = declaration.exec(text);
      const name = m?.[1] ?? m?.[2] ?? m?.[3];
      if (name !== undefined && generated.has(name)) hits.push({ file: f.path, line: i + 1, text: text.trim() });
    });
  }
  return hits;
}

/** The names a file imports from the generated codecs, other than the id minters (`issueId("…")`), which decode nothing. */
const MINTERS = new Set(["issueId", "sessionId", "noteId", "messageId", "ParticipantId"]);
export function codecImportsIn(files: readonly SourceFile[]): Hit[] {
  const hits: Hit[] = [];
  for (const f of files) {
    for (const m of f.text.matchAll(/import\s*\{([^}]*)\}\s*from\s*"@vibevalley\/protocol\/schema"/gu)) {
      const names = (m[1] ?? "")
        .split(",")
        .map((s) => s.trim().replace(/^type\s+/u, ""))
        .filter((s) => s !== "")
        .map((s) => s.split(/\s+as\s+/u)[0] ?? s)
        .filter((n) => !MINTERS.has(n));
      if (names.length === 0) continue;
      const line = f.text.slice(0, m.index).split("\n").length;
      hits.push({ file: f.path, line, text: `imports ${names.join(", ")}` });
    }
  }
  return hits;
}

const app = () => files(APP_GLOBS, (p) => !isGenerated(p));
const appCode = () => files(APP_GLOBS, (p) => !isGenerated(p) && !isTest(p));
const handProtocol = () => files(PROTOCOL_GLOBS, (p) => !isGenerated(p) && !isTest(p));

export const RULES: readonly Rule[] = [
  {
    id: "hand-protocol-module",
    holds: "packages/protocol has no hand-written per-module schema.ts or api.ts, and no hand decoder tables",
    fix: "declare the shape or endpoint in crates/protocol/src/contract and run `make protocol-write`; delete the hand file",
    budget: 0,
    scan: () =>
      [
        ...globSync("packages/protocol/src/*/{schema,api}.ts", { cwd: root }),
        ...["packages/protocol/src/sliceDecoders.ts", "scripts/gen/api-client.ts"].filter((p) => existsSync(resolve(root, p))),
      ].map((file) => ({ file, line: 1, text: "hand-written contract module" })),
  },
  {
    id: "mirror-of-generated",
    holds: "no hand-written TypeScript declares a type, interface or Zod codec named like a generated contract type",
    fix: "import the generated type (`@vibevalley/protocol`) or codec (`@vibevalley/protocol/schema`) instead; a missing one goes into the Rust contract",
    budget: 0,
    // schemaHelpers.ts holds the codecs of branded ids, which are not shapes and so are not generated.
    scan: () =>
      mirrorsIn([...app().filter((f) => !isTest(f.path)), ...handProtocol().filter((f) => !f.path.endsWith("/schemaHelpers.ts"))], generatedTypeNames()),
  },
  {
    id: "string-op-call",
    holds: "pages call ops only through the generated client (`api.<module>.<op>`), never by an op string",
    fix: "use `api.<module>.<op>(input)` from infra/api.ts (desktop) or `session.api` (phone); a host op is `api.host.<op>`",
    budget: 0,
    scan: () =>
      grep(
        // BridgeProbe is the bridge's own wire self-test: it sends raw and malformed calls on purpose.
        appCode().filter((f) => !/apps\/mac\/ui\/(infra\/(api|transport|bridge|bridged)\.ts|workspace\/BridgeProbe\.tsx)$/u.test(f.path)),
        /\b(?:transport|link)\(\)\.call\(|\bcall\(\s*"(?:host|attachment|media|session|issue|note|channel|runtime)\.[\w.]+"/u,
      ),
  },
  {
    id: "decoded-bridge",
    holds: "the desktop bridge is trusted: no per-call decoders, decoder-taking frames or trust guards",
    fix: "read typed values from `api.*`, `transport().slice/subscribe` or `frame(name)`; types come from the generated tables",
    budget: 0,
    scan: () => grep(appCode(), /\bcallDecoded\b|\bhostApi\b|\bisTrusted\w*\(|\btrusted(?:Event|Live)\b|\bframe\(\s*["'][^"']+["']\s*,/u),
  },
  {
    id: "contract-codec-in-app",
    holds: "pages do not import generated Zod codecs: everything they read is already typed (ratchet, untrusted inputs only)",
    fix: "drop the decode and use the typed value; for an input from outside the process (a dropped file, storage), keep it and say why",
    budget: 19,
    scan: () => codecImportsIn(appCode()),
  },
  {
    id: "hand-zod-object",
    holds: "pages write no Zod object shapes of their own (ratchet)",
    fix: "a server shape is generated; a local persisted state can stay, everything else is a type",
    budget: 54,
    scan: () => grep(appCode(), /\bz\.object\(/u),
  },
  {
    id: "unknown-above-transport",
    holds: "code above the transport rarely sees `unknown` (ratchet: caught errors and outside inputs only)",
    fix: "type the value at its source: the generated contract, a typed host op, or a decoder at the outside-process boundary",
    budget: 247,
    scan: () => grep(appCode(), /\bunknown\b/u),
  },
];

export interface Verdict {
  readonly id: string;
  readonly holds: string;
  readonly fix: string;
  readonly budget: number;
  readonly count: number;
  readonly ok: boolean;
  readonly hits: readonly Hit[];
}

export function judge(rules: readonly Rule[] = RULES): Verdict[] {
  return rules.map((rule) => {
    const hits = rule.scan([]);
    return { id: rule.id, holds: rule.holds, fix: rule.fix, budget: rule.budget, count: hits.length, ok: hits.length <= rule.budget, hits };
  });
}

/** How much is generated: the measure that the refactor moved the contract into Rust. */
export function coverage() {
  const read = (p: string) => (existsSync(resolve(root, p)) ? readFileSync(resolve(root, p), "utf8") : "");
  const schema = read("packages/protocol/src/schema.gen.ts");
  const endpoints = read("packages/protocol/src/endpoints.gen.ts");
  const opTypes = /export interface OpTypes \{([\s\S]*?)\n\}/u.exec(endpoints)?.[1] ?? "";
  return {
    generatedTypes: generatedTypeNames().size,
    generatedCodecs: (schema.match(/satisfies Codec</gu) ?? []).length,
    typedOps: (opTypes.match(/^ {2}readonly "[\w.]+": \{/gmu) ?? []).length,
    typedHostOps: (opTypes.match(/^ {2}readonly "host\.[\w.]+": \{/gmu) ?? []).length,
    handProtocolFiles: handProtocol().length,
  };
}

const GENERATOR_CHECKS: readonly (readonly [string, readonly string[]])[] = [
  ["cargo", ["xtask", "protocol", "--skip-goldens"]],
  ["vpx", ["scripts/gen/i18n.ts", "check"]],
  ["vpx", ["scripts/gen/primitives.ts", "--check"]],
  ["vpx", ["scripts/gen/capabilities.ts", "--check"]],
];

function main(argv: readonly string[]) {
  const verdicts = judge();
  const stale: string[] = [];
  if (argv.includes("--full")) {
    for (const [cmd, args] of GENERATOR_CHECKS) {
      try {
        execFileSync(cmd, args, { cwd: root, stdio: "pipe" });
      } catch {
        stale.push(`${cmd} ${args.join(" ")}`);
      }
    }
  }
  const report = { verdicts, coverage: coverage(), stale };
  if (argv.includes("--json")) {
    console.log(JSON.stringify(report, null, 2));
  } else {
    for (const v of verdicts) {
      const mark = v.ok ? "ok  " : "FAIL";
      const tail = v.budget === 0 ? `${v.count}` : `${v.count} / budget ${v.budget}${v.count < v.budget ? " (lower the budget)" : ""}`;
      console.log(`${mark} ${v.id}: ${tail}\n     ${v.holds}`);
      if (!v.ok) {
        for (const h of v.hits.slice(0, 40)) console.log(`     ${relative(root, resolve(root, h.file))}:${h.line}  ${h.text}`);
        console.log(`     fix: ${v.fix}`);
      }
    }
    const c = report.coverage;
    console.log(
      `\ngenerated from Rust: ${c.generatedTypes} types, ${c.generatedCodecs} codecs, ${c.typedOps} typed ops (${c.typedHostOps} host); hand-written protocol files: ${c.handProtocolFiles}`,
    );
    for (const s of stale) console.log(`FAIL generated files are stale: ${s}`);
  }
  if (verdicts.some((v) => !v.ok) || stale.length > 0) process.exitCode = 1;
}

if (import.meta.main) main(process.argv.slice(2));
