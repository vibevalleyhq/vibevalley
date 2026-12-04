/**
 * Advisory architectural health & refactoring-target scanner (`just audit-hotspots`).
 *
 * Surfaces four objective static + Git signals without gating routine commits:
 *   1. State Explosion Suspects   — Rust structs with dense bool/Option flag clusters & TS signal clusters
 *   2. Cognitive Complexity       — nesting-weighted control-flow complexity across Rust & TS files
 *   3. Blast Radius (Fan-In/Out)  — high fan-in × fan-out coupling hubs in apps/mac/ui & crates/server
 *   4. Hotspots & Co-Change Pairs — recent Git churn × complexity + cross-folder temporal coupling
 *
 * Usage:
 *   vpx scripts/audit/hotspots.ts [--top 10] [--days 60] [--json]
 */

import { execFileSync } from "node:child_process";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { dirname, extname, join, relative, resolve } from "node:path";

const ROOT = resolve(import.meta.dirname, "../..");

interface CliOptions {
  top: number;
  days: number;
  json: boolean;
}

interface StructStateSuspect {
  file: string;
  line: number;
  name: string;
  bools: number;
  options: number;
  fields: number;
  score: number;
}

interface TsStateSuspect {
  file: string;
  signals: number;
  boolSignals: number;
  lines: number;
}

interface ComplexityEntry {
  file: string;
  lines: number;
  cognitive: number;
  maxNesting: number;
  churn: number;
  hotspotScore: number;
}

interface CouplingHub {
  module: string;
  fanIn: number;
  fanOut: number;
  product: number;
  instability: number;
}

interface CoChangePair {
  a: string;
  b: string;
  coChanges: number;
  ratio: number;
}

function parseArgs(argv: readonly string[]): CliOptions {
  let top = 10;
  let days = 60;
  let json = false;
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    const next = argv[i + 1];
    if (arg === "--json") {
      json = true;
    } else if (arg === "--top" && next !== undefined) {
      const n = Number.parseInt(next, 10);
      if (Number.isFinite(n) && n > 0) top = n;
      i += 1;
    } else if (arg === "--days" && next !== undefined) {
      const n = Number.parseInt(next, 10);
      if (Number.isFinite(n) && n > 0) days = n;
      i += 1;
    }
  }
  return { top, days, json };
}

const IGNORED_DIRS = new Set(["target", "node_modules", "dist", "build", "build-shell", ".nsh", ".git", "generated"]);

function isSkippedSource(rel: string): boolean {
  if (rel.includes(".gen.") || rel.includes(".test.") || rel.includes(".spec.") || rel.includes(".story.") || rel.includes(".stories.")) {
    return true;
  }
  if (rel.endsWith("_tests.rs") || rel.endsWith("/tests.rs") || rel.includes("/tests/") || rel.includes("/fake/")) {
    return true;
  }
  return false;
}

function walkFiles(dir: string, exts: ReadonlySet<string>, out: string[]): void {
  if (!existsSync(dir)) return;
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    if (entry.isDirectory()) {
      if (!IGNORED_DIRS.has(entry.name)) walkFiles(join(dir, entry.name), exts, out);
      continue;
    }
    if (!entry.isFile()) continue;
    if (!exts.has(extname(entry.name))) continue;
    const full = join(dir, entry.name);
    const rel = relative(ROOT, full).replaceAll("\\", "/");
    if (!isSkippedSource(rel)) out.push(rel);
  }
}

/** Strips line/block comments and string literals while preserving line count and brace structure. */
function stripCommentsAndStrings(src: string): string {
  let out = "";
  let i = 0;
  const n = src.length;
  while (i < n) {
    const ch = src[i] ?? "";
    const next = i + 1 < n ? (src[i + 1] ?? "") : "";
    if (ch === "/" && next === "/") {
      while (i < n && src[i] !== "\n") {
        out += " ";
        i += 1;
      }
      continue;
    }
    if (ch === "/" && next === "*") {
      out += "  ";
      i += 2;
      let depth = 1;
      while (i < n && depth > 0) {
        if (src[i] === "/" && src[i + 1] === "*") {
          depth += 1;
          out += "  ";
          i += 2;
        } else if (src[i] === "*" && src[i + 1] === "/") {
          depth -= 1;
          out += "  ";
          i += 2;
        } else {
          out += src[i] === "\n" ? "\n" : " ";
          i += 1;
        }
      }
      continue;
    }
    if (ch === '"' || ch === "`") {
      const quote = ch;
      out += " ";
      i += 1;
      while (i < n && src[i] !== quote) {
        if (src[i] === "\\" && i + 1 < n) {
          out += "  ";
          i += 2;
          continue;
        }
        out += src[i] === "\n" ? "\n" : " ";
        i += 1;
      }
      if (i < n) {
        out += " ";
        i += 1;
      }
      continue;
    }
    out += ch;
    i += 1;
  }
  return out;
}

/** Drops trailing `#[cfg(test)] mod tests { ... }` section in Rust files so test code is excluded. */
function trimRustCfgTest(src: string): string {
  const idx = src.search(/#\[cfg\(test\)\]/u);
  return idx === -1 ? src : src.slice(0, idx);
}

/** Computes Sonar-inspired nesting-weighted cognitive complexity and max control nesting depth. */
function measureCognitiveComplexity(cleanSrc: string, isRust: boolean): { cognitive: number; maxNesting: number } {
  const controlRe = isRust ? /\b(if|else\s+if|match|for|while|loop)\b/gu : /\b(if|else\s+if|switch|for|while|catch)\b/gu;
  const logicalRe = /&&|\|\|/gu;

  let cognitive = 0;
  let maxNesting = 0;
  let braceDepth = 0;
  const controlBraceStack: number[] = [];

  for (const line of cleanSrc.split("\n")) {
    const trimmed = line.trim();
    if (trimmed.length === 0) continue;

    let closeBeforeControl = 0;
    for (const ch of trimmed) {
      if (ch === "}") closeBeforeControl += 1;
      else break;
    }
    for (let c = 0; c < closeBeforeControl; c += 1) {
      if (controlBraceStack.length > 0 && controlBraceStack[controlBraceStack.length - 1] === braceDepth) {
        controlBraceStack.pop();
      }
      braceDepth = Math.max(0, braceDepth - 1);
    }

    const nesting = controlBraceStack.length;
    const ctrlMatches = trimmed.match(controlRe);
    if (ctrlMatches !== null) {
      for (const m of ctrlMatches) {
        const isElseIf = m.startsWith("else");
        cognitive += 1 + (isElseIf ? 0 : nesting);
        const effectiveDepth = isElseIf ? nesting : nesting + 1;
        if (effectiveDepth > maxNesting) maxNesting = effectiveDepth;
      }
    }

    const logicalMatches = trimmed.match(logicalRe);
    if (logicalMatches !== null) {
      cognitive += logicalMatches.length;
    }

    const rest = trimmed.slice(closeBeforeControl);
    let openedControlOnLine = ctrlMatches !== null;
    for (const ch of rest) {
      if (ch === "{") {
        braceDepth += 1;
        if (openedControlOnLine) {
          controlBraceStack.push(braceDepth);
          openedControlOnLine = false;
        }
      } else if (ch === "}") {
        if (controlBraceStack.length > 0 && controlBraceStack[controlBraceStack.length - 1] === braceDepth) {
          controlBraceStack.pop();
        }
        braceDepth = Math.max(0, braceDepth - 1);
      }
    }
  }

  return { cognitive, maxNesting };
}

/** Scans Rust structs for bool/Option flag clusters indicative of implicit state machines. */
function scanRustStructStates(file: string, cleanSrc: string, out: StructStateSuspect[]): void {
  const lines = cleanSrc.split("\n");
  for (let i = 0; i < lines.length; i += 1) {
    const header = lines[i] ?? "";
    const match = /\bstruct\s+([A-Z][A-Za-z0-9_]*)[^{;]*\{/u.exec(header);
    const name = match?.[1];
    if (name === undefined) continue;
    const startLine = i + 1;
    let depth = 0;
    let bools = 0;
    let options = 0;
    let fields = 0;

    for (let j = i; j < lines.length; j += 1) {
      const line = lines[j] ?? "";
      if (j > i && depth === 1) {
        const fieldMatch = /^\s*(?:pub(?:\([^)]*\))?\s+)?[a-z_][a-z0-9_]*\s*:\s*([^,]+),?/u.exec(line);
        const rawTy = fieldMatch?.[1];
        if (rawTy !== undefined) {
          fields += 1;
          const ty = rawTy.trim();
          if (ty === "bool" || ty === "AtomicBool") bools += 1;
          else if (ty.startsWith("Option<")) options += 1;
        }
      }
      for (const ch of line) {
        if (ch === "{") depth += 1;
        else if (ch === "}") depth -= 1;
      }
      if (depth <= 0 && j >= i) {
        i = j;
        break;
      }
    }

    const score = bools * 3 + options;
    if (bools >= 2 || (bools >= 1 && options >= 4) || options >= 7) {
      out.push({ file, line: startLine, name, bools, options, fields, score });
    }
  }
}

/** Scans TS/TSX files for dense local reactive signal/useState clusters. */
function scanTsStateClusters(file: string, cleanSrc: string, lineCount: number, out: TsStateSuspect[]): void {
  const allSignals = cleanSrc.match(/\b(?:signal|useState)\s*(?:<[^>]+>)?\s*\(/gu) ?? [];
  const boolSignals = cleanSrc.match(/\b(?:signal|useState)\s*(?:<\s*boolean\s*>)?\s*\(\s*(?:true|false)\s*\)/gu) ?? [];
  if (allSignals.length >= 6 || boolSignals.length >= 3) {
    out.push({ file, signals: allSignals.length, boolSignals: boolSignals.length, lines: lineCount });
  }
}

/** Resolves relative TS imports within apps/mac/ui to compute file-level Fan-In / Fan-Out. */
function computeTsCoupling(tsFiles: readonly string[]): CouplingHub[] {
  const fileSet = new Set(tsFiles);
  const fanIn = new Map<string, number>();
  const fanOut = new Map<string, number>();

  const importRe = /\b(?:import|export)\s+(?:type\s+)?(?:[\s\S]*?\s+from\s+)?["'](\.[^"']+)["']/gu;

  for (const rel of tsFiles) {
    if (!rel.startsWith("apps/mac/ui/")) continue;
    const raw = readFileSync(join(ROOT, rel), "utf8");
    const baseDir = dirname(rel);
    const targets = new Set<string>();

    for (const m of raw.matchAll(importRe)) {
      const spec = m[1];
      if (spec === undefined) continue;
      const joined = relative(ROOT, resolve(ROOT, baseDir, spec)).replaceAll("\\", "/");
      const candidates = [joined, `${joined}.ts`, `${joined}.tsx`, `${joined}/index.ts`, `${joined}/index.tsx`];
      const hit = candidates.find((c) => fileSet.has(c));
      if (hit !== undefined && hit !== rel) targets.add(hit);
    }

    fanOut.set(rel, targets.size);
    for (const t of targets) {
      fanIn.set(t, (fanIn.get(t) ?? 0) + 1);
    }
  }

  const hubs: CouplingHub[] = [];
  for (const rel of tsFiles) {
    if (!rel.startsWith("apps/mac/ui/")) continue;
    const fi = fanIn.get(rel) ?? 0;
    const fo = fanOut.get(rel) ?? 0;
    if (fi >= 3 && fo >= 3) {
      hubs.push({
        module: rel,
        fanIn: fi,
        fanOut: fo,
        product: fi * fo,
        instability: Number((fo / (fi + fo)).toFixed(2)),
      });
    }
  }
  return hubs.toSorted((a, b) => (b.product !== a.product ? b.product - a.product : b.fanIn - a.fanIn));
}

/** Computes subsystem-level Fan-In / Fan-Out inside crates/server/src/<subsystem>. */
function computeRustServerCoupling(rustFiles: readonly string[]): CouplingHub[] {
  const edges = new Map<string, Set<string>>();
  const useRe = /\buse\s+crate::([a-z_][a-z0-9_]*)\b/gu;

  for (const rel of rustFiles) {
    if (!rel.startsWith("crates/server/src/")) continue;
    const firstSeg = rel.slice("crates/server/src/".length).split("/")[0];
    if (firstSeg === undefined) continue;
    const sub = firstSeg.replace(/\.rs$/u, "");
    const raw = trimRustCfgTest(readFileSync(join(ROOT, rel), "utf8"));
    let outSet = edges.get(sub);
    if (!outSet) {
      outSet = new Set<string>();
      edges.set(sub, outSet);
    }
    for (const m of raw.matchAll(useRe)) {
      const target = m[1];
      if (target !== undefined && target !== sub) outSet.add(target);
    }
  }

  const fanIn = new Map<string, number>();
  for (const targets of edges.values()) {
    for (const t of targets) fanIn.set(t, (fanIn.get(t) ?? 0) + 1);
  }

  const hubs: CouplingHub[] = [];
  for (const [sub, targets] of edges) {
    const fi = fanIn.get(sub) ?? 0;
    const fo = targets.size;
    if (fi + fo > 0) {
      hubs.push({
        module: `crates/server/src/${sub}`,
        fanIn: fi,
        fanOut: fo,
        product: fi * fo,
        instability: Number((fo / (fi + fo)).toFixed(2)),
      });
    }
  }
  return hubs.toSorted((a, b) => (b.product !== a.product ? b.product - a.product : b.fanIn - a.fanIn));
}

/** Parses recent Git history for per-file churn and cross-directory co-change pairs. */
function readGitChurnAndCoChange(
  days: number,
  trackedFiles: ReadonlySet<string>,
): {
  churn: Map<string, number>;
  coChanges: CoChangePair[];
} {
  const churn = new Map<string, number>();
  const pairCounts = new Map<string, number>();

  let raw = "";
  try {
    raw = execFileSync("git", ["-c", "diff.renames=false", "log", `--since=${days}.days`, "--no-merges", "--name-only", "--pretty=format:---COMMIT---"], {
      cwd: ROOT,
      encoding: "utf8",
      maxBuffer: 32 * 1024 * 1024,
    });
  } catch {
    return { churn, coChanges: [] };
  }

  for (const block of raw.split("---COMMIT---")) {
    const files = [
      ...new Set(
        block
          .split("\n")
          .map((l) => l.trim())
          .filter((l) => trackedFiles.has(l)),
      ),
    ];
    if (files.length === 0) continue;
    for (const f of files) {
      churn.set(f, (churn.get(f) ?? 0) + 1);
    }
    if (files.length < 2 || files.length > 20) continue;
    files.sort();
    for (let i = 0; i < files.length; i += 1) {
      const fileA = files[i];
      if (fileA === undefined) continue;
      const dirA = dirname(fileA);
      for (let j = i + 1; j < files.length; j += 1) {
        const fileB = files[j];
        if (fileB === undefined || dirA === dirname(fileB)) continue;
        const key = `${fileA}\0${fileB}`;
        pairCounts.set(key, (pairCounts.get(key) ?? 0) + 1);
      }
    }
  }

  const coChanges: CoChangePair[] = [];
  for (const [key, count] of pairCounts) {
    if (count < 3) continue;
    const [a, b] = key.split("\0");
    if (a === undefined || b === undefined) continue;
    const minChurn = Math.min(churn.get(a) ?? count, churn.get(b) ?? count);
    const ratio = minChurn > 0 ? count / minChurn : 0;
    if (ratio >= 0.4) {
      coChanges.push({ a, b, coChanges: count, ratio: Number(ratio.toFixed(2)) });
    }
  }
  coChanges.sort((x, y) => (y.coChanges !== x.coChanges ? y.coChanges - x.coChanges : y.ratio - x.ratio));
  return { churn, coChanges };
}

function main(): void {
  const opts = parseArgs(process.argv.slice(2));

  const rustFiles: string[] = [];
  walkFiles(join(ROOT, "crates"), new Set([".rs"]), rustFiles);

  const tsFiles: string[] = [];
  walkFiles(join(ROOT, "apps/mac/ui"), new Set([".ts", ".tsx"]), tsFiles);

  const allTracked = new Set<string>([...rustFiles, ...tsFiles]);
  const { churn, coChanges } = readGitChurnAndCoChange(opts.days, allTracked);

  const rustStructs: StructStateSuspect[] = [];
  const tsStates: TsStateSuspect[] = [];
  const complexity: ComplexityEntry[] = [];

  for (const rel of rustFiles) {
    const full = join(ROOT, rel);
    if (statSync(full).size > 512 * 1024) continue;
    const raw = trimRustCfgTest(readFileSync(full, "utf8"));
    const clean = stripCommentsAndStrings(raw);
    const lines = raw.split("\n").length;
    scanRustStructStates(rel, clean, rustStructs);
    const { cognitive, maxNesting } = measureCognitiveComplexity(clean, true);
    const fileChurn = churn.get(rel) ?? 0;
    complexity.push({ file: rel, lines, cognitive, maxNesting, churn: fileChurn, hotspotScore: cognitive * fileChurn });
  }

  for (const rel of tsFiles) {
    const full = join(ROOT, rel);
    if (statSync(full).size > 512 * 1024) continue;
    const raw = readFileSync(full, "utf8");
    const clean = stripCommentsAndStrings(raw);
    const lines = raw.split("\n").length;
    scanTsStateClusters(rel, clean, lines, tsStates);
    const { cognitive, maxNesting } = measureCognitiveComplexity(clean, false);
    const fileChurn = churn.get(rel) ?? 0;
    complexity.push({ file: rel, lines, cognitive, maxNesting, churn: fileChurn, hotspotScore: cognitive * fileChurn });
  }

  rustStructs.sort((a, b) => (b.score !== a.score ? b.score - a.score : b.bools - a.bools));
  tsStates.sort((a, b) => b.boolSignals * 3 + b.signals - (a.boolSignals * 3 + a.signals));

  const topHotspots = complexity.filter((c) => c.hotspotScore > 0).toSorted((a, b) => b.hotspotScore - a.hotspotScore);
  const topComplexity = complexity.toSorted((a, b) => b.cognitive - a.cognitive);
  const serverHubs = computeRustServerCoupling(rustFiles);
  const uiHubs = computeTsCoupling(tsFiles);

  if (opts.json) {
    console.log(
      JSON.stringify(
        {
          scanned: { rustFiles: rustFiles.length, tsFiles: tsFiles.length, days: opts.days },
          rustStateExplosion: rustStructs.slice(0, opts.top),
          tsStateClusters: tsStates.slice(0, opts.top),
          hotspots: topHotspots.slice(0, opts.top),
          cognitiveComplexity: topComplexity.slice(0, opts.top),
          serverBlastRadius: serverHubs.slice(0, opts.top),
          uiBlastRadius: uiHubs.slice(0, opts.top),
          crossDirCoChange: coChanges.slice(0, opts.top),
        },
        null,
        2,
      ),
    );
    return;
  }

  console.log(`\n=== VibeValley Architectural Hotspot Scan (${rustFiles.length} Rust + ${tsFiles.length} TS files, last ${opts.days}d) ===\n`);

  console.log(`1. Rust State-Explosion Suspects (dense bool/Option struct fields, Top ${opts.top})`);
  for (const s of rustStructs.slice(0, opts.top)) {
    console.log(
      `   score=${String(s.score).padStart(2)}  bools=${s.bools}  opts=${String(s.options).padStart(2)}  fields=${String(s.fields).padStart(2)}  ${s.name}  (${s.file}:${s.line})`,
    );
  }

  console.log(`\n2. UI Reactive State Clusters (apps/mac/ui signal/useState density, Top ${opts.top})`);
  for (const s of tsStates.slice(0, opts.top)) {
    console.log(`   signals=${String(s.signals).padStart(2)}  bools=${String(s.boolSignals).padStart(2)}  lines=${String(s.lines).padStart(4)}  ${s.file}`);
  }

  console.log(`\n3. Refactoring Hotspots (Git churn × cognitive complexity, last ${opts.days}d, Top ${opts.top})`);
  for (const h of topHotspots.slice(0, opts.top)) {
    console.log(
      `   hotspot=${String(h.hotspotScore).padStart(6)}  churn=${String(h.churn).padStart(2)}  cog=${String(h.cognitive).padStart(4)}  nest=${h.maxNesting}  lines=${String(h.lines).padStart(4)}  ${h.file}`,
    );
  }

  console.log(`\n4a. Blast Radius — crates/server Subsystems (Fan-In × Fan-Out, Top ${opts.top})`);
  for (const h of serverHubs.slice(0, opts.top)) {
    console.log(
      `   in*out=${String(h.product).padStart(3)}  in=${String(h.fanIn).padStart(2)}  out=${String(h.fanOut).padStart(2)}  I=${h.instability.toFixed(2)}  ${h.module}`,
    );
  }

  console.log(`\n4b. Blast Radius — apps/mac/ui Modules (Fan-In × Fan-Out, Top ${opts.top})`);
  for (const h of uiHubs.slice(0, opts.top)) {
    console.log(
      `   in*out=${String(h.product).padStart(4)}  in=${String(h.fanIn).padStart(2)}  out=${String(h.fanOut).padStart(2)}  I=${h.instability.toFixed(2)}  ${h.module}`,
    );
  }

  console.log(`\n5. Implicit Dual-Track Suspects (Cross-dir Git Co-Change ≥ 3 commits & ≥ 40% coupling, Top ${opts.top})`);
  if (coChanges.length === 0) {
    console.log("   (none above threshold)");
  } else {
    for (const p of coChanges.slice(0, opts.top)) {
      console.log(`   co=${String(p.coChanges).padStart(2)}  ratio=${Math.round(p.ratio * 100)}%  ${p.a}  <->  ${p.b}`);
    }
  }
  console.log("");
}

main();
