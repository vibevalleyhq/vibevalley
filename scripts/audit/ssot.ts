// Acceptance for the Rust-first contract (docs/subsystems/foundation.md): every shape, endpoint, host op and frame is
// declared once in Rust and reaches TypeScript only as generated code; the desktop bridge is trusted and never decoded
// again; Zod runs only where a value comes from outside the process. Each rule below either holds at zero or is a
// ratchet that may only go down. `vpx scripts/audit/ssot.ts` prints the report; `--json` prints it as JSON. Whether
// generated files are current is the gen-*-check atoms' job (justfile), not this audit's.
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

function assertGlobBaseExists(globPattern: string): void {
  const base = globPattern.split("*")[0]?.replace(/\/+$/u, "");
  if (base && !existsSync(resolve(root, base))) {
    throw new Error(`ssot: expected directory prefix does not exist: ${base} (from glob "${globPattern}")`);
  }
}

function files(globs: readonly string[], keep: (path: string) => boolean = () => true): SourceFile[] {
  for (const g of globs) assertGlobBaseExists(g);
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

/** camelCase names of the `pub fn`s in crates/core and crates/rich: the domain rules Rust owns. */
export function rustRuleNames(): ReadonlySet<string> {
  const names = new Set<string>();
  for (const f of files(["crates/core/src/**/*.rs", "crates/rich/src/**/*.rs"])) {
    for (const m of f.text.matchAll(/pub(?:\(crate\))? fn ([a-z][a-z0-9]*(?:_[a-z0-9]+)+)/gu)) {
      const [head = "", ...rest] = (m[1] ?? "").split("_");
      names.add(head + rest.map((w) => w.charAt(0).toUpperCase() + w.slice(1)).join(""));
    }
  }
  return names;
}

/** TS twins of a Rust function that are meant to exist, each pinned to Rust by a shared golden. */
const SANCTIONED_TWINS: ReadonlyMap<string, string> = new Map([
  ["applyChatDelta", "the client half of the chat fold; crates/protocol/golden/chat_watch.json pins it to crates/core chat_watch"],
  ["mergeChannelMessages", "the client half of a channel follower's merge; crates/protocol/golden/channel_messages.json pins it to crates/core channel"],
]);

/** Blanks out the contents of multi-line template literals (preserving newlines) so embedded scripts are not scanned as TS declarations. */
function maskTemplateLiterals(source: string): string {
  const out = [...source];
  let i = 0;
  while (i < source.length) {
    const ch = source[i];
    const next = source[i + 1];
    if (ch === "/" && next === "/") {
      const nl = source.indexOf("\n", i);
      i = nl === -1 ? source.length : nl + 1;
      continue;
    }
    if (ch === "/" && next === "*") {
      const end = source.indexOf("*/", i + 2);
      i = end === -1 ? source.length : end + 2;
      continue;
    }
    if (ch === "'" || ch === '"') {
      i++;
      while (i < source.length && source[i] !== ch) i += source[i] === "\\" ? 2 : 1;
      i++;
      continue;
    }
    if (ch === "`") {
      i++;
      while (i < source.length && source[i] !== "`") {
        if (source[i] === "\\") {
          if (out[i] !== "\n") out[i] = " ";
          if (i + 1 < out.length && out[i + 1] !== "\n") out[i + 1] = " ";
          i += 2;
          continue;
        }
        if (out[i] !== "\n") out[i] = " ";
        i++;
      }
      i++;
      continue;
    }
    i++;
  }
  return out.join("");
}

/**
 * TS functions named like a Rust rule: a hand copy that can drift. A binding that calls the native module
 * (`coreBridge()`, `richNative()`, `getDesignCoreBridge()`) within its first lines is the sanctioned form, not a copy.
 */
export function rustMirrorsIn(files: readonly SourceFile[], rules: ReadonlySet<string>): Hit[] {
  // Module-level declarations only: a local helper inside a component is not a rule.
  const declaration = /^(?:export\s+)?(?:async\s+)?function\s+(\w+)|^(?:export\s+)?const\s+(\w+)\s*=\s*(?:<[^>]*>)?\(/u;
  const hits: Hit[] = [];
  for (const f of files) {
    const lines = maskTemplateLiterals(f.text).split("\n");
    lines.forEach((text, i) => {
      const m = declaration.exec(text);
      const name = m?.[1] ?? m?.[2];
      if (name === undefined || !rules.has(name) || SANCTIONED_TWINS.has(name)) return;
      const body = lines.slice(i, i + 8).join("\n");
      if (/\b(?:coreBridge|richNative|getDesignCoreBridge)\(\)/u.test(body)) return;
      hits.push({ file: f.path, line: i + 1, text: text.trim() });
    });
  }
  return hits;
}

/** Lines of hand-written domain modules: page model files that Rust should own. */
const domainModules = () => files(["apps/mac/ui/features/**/model/*.ts", "apps/mobile/src/**/model/*.ts"], (p) => !isTest(p));

export const RULES: readonly Rule[] = [
  {
    id: "hand-protocol-module",
    holds: "packages/protocol has no hand-written per-module schema.ts or api.ts, and no hand decoder tables",
    fix: "declare the shape or endpoint in crates/protocol/src/contract and run `just gen-protocol`; delete the hand file",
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
    // 4: 1 external-process WebSocket boundary (`devtools/remoteVdpModel.ts` decoding `host.vdpCall`) + 3 in `features/issue/model/*`.
    budget: 4,
    scan: () => codecImportsIn(appCode()),
  },
  {
    id: "hand-zod-object",
    holds: "pages write no Zod object shapes of their own (ratchet)",
    fix: "a server shape is generated; a local persisted state can stay, everything else is a type",
    // 14: 8 untrusted client boundaries (Workbench route params x2, router/search.ts, prefs.ts, Palette.tsx recent,
    // skill-form.ts, SettingsForm.tsx, mobile/storage.ts) + 6 excluded (`channel/model/composing.ts` x2, `issue/model/display.ts` x2, `TypstBlockView.tsx` x2).
    budget: 12,
    scan: () => grep(appCode(), /\bz\.object\(/u),
  },
  // Where logic lives (#256): domain rules, projections and query/mutation wiring belong to Rust and to generated code.
  // Each is a ratchet at today's count; the issue sets the target.
  {
    id: "rust-mirror-fn",
    holds: "no hand TS function is named like a Rust domain rule unless it is a binding to the native module",
    fix: "serve the value from Rust (a slice field, an endpoint result, or a `vibevalley/rich` binding) and delete the copy",
    budget: 0,
    scan: () => rustMirrorsIn([...appCode(), ...handProtocol()], rustRuleNames()),
  },
  {
    id: "wikilink-regex",
    holds: "no TS module matches [[...]] wikilinks with a regex (except richInlineCodec.ts, the single editor tokenizer)",
    fix: "call wikilinkSegments(text) from infra/rich (or getDesignCoreBridge()?.wikilinkSegments in design/)",
    budget: 0,
    scan: () =>
      grep(
        appCode().filter((f) => f.path !== "apps/mac/ui/features/note/doc/richInlineCodec.ts"),
        /\/[^/\n]*\\\[\\\[[^/\n]*\\\]\\\][^/\n]*\//u,
      ),
  },
  {
    id: "domain-module-lines",
    holds: "hand-written domain modules (features/*/model) only shrink (ratchet, lines)",
    fix: "move the rule to crates/core and send its result; keep only view state and wording in the page",
    budget: 4173,
    scan: () =>
      domainModules().flatMap((f) =>
        f.text
          .split("\n")
          .map((text, i) => ({ file: f.path, line: i + 1, text }))
          .filter((h) => h.text.trim() !== ""),
      ),
  },
  {
    id: "protocol-rules-import",
    holds: "pages import no TS-side rules from @vibevalley/protocol/rules",
    fix: "use the field Rust computes for it, a generated helper, or @vibevalley/protocol/ui for client-only UI utilities",
    budget: 0,
    scan: () => grep(appCode(), /from "@vibevalley\/protocol\/rules"/u),
  },
  {
    id: "hand-query",
    holds: "queries come from the generated query table, not hand `defineQuery` (ratchet; target 0 with #256)",
    fix: "read through the generated `useApi.<module>.<op>`",
    // 43: `issue.github.list` (issue detail GitHub cards) has no generated query yet.
    budget: 43,
    scan: () => grep(appCode(), /\bdefineQuery\(/u),
  },
  {
    id: "hand-invalidate",
    holds: "pages do not invalidate cache keys by hand (ratchet; target 0 with #256: invalidation is declared in Rust)",
    fix: "declare what the op writes in its endpoint row (`writes`) and let the generated mutation invalidate",
    budget: 81,
    scan: () => grep(appCode(), /\bqueries\.invalidate\(/u),
  },
  {
    id: "hand-mutation",
    holds: "writes go through generated mutations, not hand `createAct` + try/catch + error signals (ratchet)",
    fix: "use the generated `mutate.<module>.<op>` (busy, error and last result included)",
    budget: 223,
    scan: () => grep(appCode(), /\bcreateAct\(|\berror\.set\(/u),
  },
  {
    id: "stale-response-guard",
    holds: "no hand stale-response counters: the query cache keys by input (ratchet; target 0)",
    fix: "read through a query keyed by its input",
    budget: 22,
    scan: () => grep(appCode(), /\b(?:fetchSeq|loadSeq|requestSeq)\b/u),
  },
  {
    id: "rust-twin-comment",
    holds: "no TS code says it matches a Rust function: a twin to keep in step is a copy (ratchet)",
    fix: "use the Rust result (slice field, endpoint result, native binding) and delete the twin",
    budget: 0,
    scan: () =>
      grep(
        appCode().concat(handProtocol()),
        /\/\/.*\b(?:vibevalley_core::|matching (?:the )?Rust|mirrors? (?:the )?Rust)|\* .*\b(?:vibevalley_core::|matching (?:the )?Rust)/u,
      ),
  },
  {
    id: "server-text-localizer",
    holds: "pages do not read meaning out of server text (a `localize…(raw: string)` that pattern-matches English)",
    fix: "add the code or field to the contract (an `ApiErrorKind`, a `bizCode`, a typed `fix: Missing`, or localized server text) and word it from that",
    budget: 0,
    scan: () => grep(appCode(), /^export function localize\w*\(\s*\w+: string\b/u),
  },
  {
    id: "status-literal",
    holds: "pages branch on issue status through the generated tables, not string literals",
    fix: "read the status spec (ISSUE_STATUS_SPECS, isClosedIssueStatus, moves) or a server-computed field",
    budget: 0,
    scan: () => grep(appCode(), /\.status\s*[!=]==\s*"(?:backlog|todo|in_progress|in_review|done|canceled)"/u),
  },
  {
    id: "unknown-above-transport",
    holds: "code above the transport rarely sees `unknown` (ratchet: caught errors and outside inputs only)",
    fix: "type the value at its source: the generated contract, a typed host op, or a decoder at the outside-process boundary",
    budget: 197,
    scan: () => grep(appCode(), /\bunknown\b/u),
  },
  {
    id: "no-z-object-in-vdp-scripts",
    holds: "VDP scripts use typed protocol RPCs (`v.rpc`) instead of hand-written `z.object` schemas",
    fix: "remove the `z.object` schema and rely on `v.rpc<K extends Op>`",
    budget: 0,
    scan: () =>
      grep(
        files(["scripts/vdp/**/*.{ts,tsx}"], (p) => !isVendored(p)),
        /\bz\.object\b/u,
      ),
  },
  {
    id: "no-untyped-fixture-responses",
    holds: "UI fixture response tables are typed as `FixtureResponses` instead of `Record<string, unknown>`",
    fix: "type `responses: FixtureResponses` from `apps/mac/ui/infra/fixtures.ts`",
    budget: 0,
    scan: () =>
      grep(
        files(["apps/mac/ui/fixtures/**/*.{ts,tsx}"], (p) => !isVendored(p)),
        /responses\s*:\s*Record<\s*string\s*,\s*unknown\s*>/u,
      ),
  },
  {
    id: "vdp-scenario-ids-registered",
    holds: "every literal VDP id used in `scripts/vdp/scenarios/` exists as a UI `testID` or `VdpAnchor`/`useVdpNode` in `apps/mac/ui/`",
    fix: "add `testID` on an auto-registering primitive (`Button`, `Pressable`, `Scroll`, etc.) or a non-interactive `<VdpAnchor>`",
    budget: 0,
    scan: () => scanUnregisteredVdpScenarioIds(),
  },
];

function scanUnregisteredVdpScenarioIds(): Hit[] {
  const uiFiles = files(["apps/mac/ui/**/*.{ts,tsx}"], (p) => !isTest(p) && !isVendored(p));
  const exactIds = new Set<string>();
  const prefixes: string[] = [];

  for (const f of uiFiles) {
    for (const m of f.text.matchAll(/(?:testID|testid|triggerTestId|toggleTestID|testId)\s*(?:=|:)\s*["']([^"']+)["']/gu)) {
      if (m[1]) {
        exactIds.add(m[1]);
        if (m[0].startsWith("testid")) prefixes.push(`${m[1]}-`);
      }
    }
    for (const m of f.text.matchAll(/testIdPrefix\s*(?:=|:)\s*["']([^"']+)["']/gu)) {
      if (m[1]) prefixes.push(`${m[1]}-`);
    }
    for (const m of f.text.matchAll(/`([a-z0-9][a-z0-9-]*-)\$\{/gu)) {
      if (m[1]) prefixes.push(m[1]);
    }
  }

  const scenarioFiles = files(["scripts/vdp/scenarios/**/*.ts"], (p) => !isVendored(p));
  const hits: Hit[] = [];
  for (const f of scenarioFiles) {
    f.text.split("\n").forEach((text, i) => {
      const code = text.trimStart();
      if (code.startsWith("//") || code.startsWith("*")) return;
      for (const m of text.matchAll(/\bv\.(?:press|wait|clickTestId)\(\s*["']([^"']+)["']/gu)) {
        const id = m[1];
        if (id && !exactIds.has(id) && !prefixes.some((p) => id.startsWith(p))) {
          hits.push({ file: f.path, line: i + 1, text: `unregistered VDP id "${id}"` });
        }
      }
      for (const m of text.matchAll(/\bv\.query\(\s*\{\s*testId\s*:\s*["']([^"']+)["']/gu)) {
        const id = m[1];
        if (id && !exactIds.has(id) && !prefixes.some((p) => id.startsWith(p))) {
          hits.push({ file: f.path, line: i + 1, text: `unregistered VDP id "${id}"` });
        }
      }
    });
  }
  return hits;
}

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

function main(argv: readonly string[]) {
  const verdicts = judge();
  const report = { verdicts, coverage: coverage() };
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
  }
  if (verdicts.some((v) => !v.ok)) process.exitCode = 1;
}

if (import.meta.main) main(process.argv.slice(2));
