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

interface BlastNode {
  node: string;
  transitiveDependents: number;
  reachPct: number;
}

interface GraphHealth {
  nodes: number;
  edges: number;
  propagationCostPct: number;
  cyclicSccs: readonly (readonly string[])[];
  topBlastNodes: readonly BlastNode[];
}

interface ChangeEntropyMetrics {
  commitsAnalyzed: number;
  subsystemsTouched: number;
  shannonEntropyBits: number;
  normalizedEntropy: number;
  avgSubsystemsPerCommit: number;
  p90SubsystemsPerCommit: number;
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

/**
 * Computes MacCormack Propagation Cost (transitive blast-radius %) and Tarjan Strongly
 * Connected Components (cyclic dependency clusters) for a directed dependency graph `u -> v`
 * meaning "`u` depends on `v`".
 */
function analyzeDependencyGraph(edges: ReadonlyMap<string, ReadonlySet<string>>): GraphHealth {
  const nodeSet = new Set<string>();
  let edgeCount = 0;
  for (const [u, targets] of edges) {
    nodeSet.add(u);
    for (const v of targets) {
      nodeSet.add(v);
      edgeCount += 1;
    }
  }
  const nodes = [...nodeSet].toSorted();
  const n = nodes.length;
  if (n === 0) {
    return { nodes: 0, edges: 0, propagationCostPct: 0, cyclicSccs: [], topBlastNodes: [] };
  }

  // Reverse adjacency: `v -> u` means "changing `v` impacts `u`".
  const rev = new Map<string, string[]>();
  for (const u of nodes) rev.set(u, []);
  for (const [u, targets] of edges) {
    for (const v of targets) {
      rev.get(v)?.push(u);
    }
  }

  // Propagation Cost: average fraction of nodes transitively impacted by changing a node (including itself).
  let totalReach = 0;
  const blastNodes: BlastNode[] = [];
  for (const start of nodes) {
    const visited = new Set<string>([start]);
    const stack: string[] = [start];
    while (stack.length > 0) {
      const cur = stack.pop();
      if (cur === undefined) break;
      for (const next of rev.get(cur) ?? []) {
        if (!visited.has(next)) {
          visited.add(next);
          stack.push(next);
        }
      }
    }
    totalReach += visited.size;
    const dependents = visited.size - 1;
    if (dependents > 0) {
      blastNodes.push({
        node: start,
        transitiveDependents: dependents,
        reachPct: Number(((visited.size / n) * 100).toFixed(1)),
      });
    }
  }

  // Tarjan's SCC algorithm in O(V + E) to surface all cyclic dependency clusters.
  let nextIndex = 0;
  const indexMap = new Map<string, number>();
  const lowlink = new Map<string, number>();
  const onStack = new Set<string>();
  const tarjanStack: string[] = [];
  const cyclicSccs: string[][] = [];

  function strongConnect(v: string): void {
    indexMap.set(v, nextIndex);
    lowlink.set(v, nextIndex);
    nextIndex += 1;
    tarjanStack.push(v);
    onStack.add(v);

    for (const w of edges.get(v) ?? []) {
      const wIdx = indexMap.get(w);
      if (wIdx === undefined) {
        strongConnect(w);
        lowlink.set(v, Math.min(lowlink.get(v) ?? 0, lowlink.get(w) ?? 0));
      } else if (onStack.has(w)) {
        lowlink.set(v, Math.min(lowlink.get(v) ?? 0, wIdx));
      }
    }

    if (lowlink.get(v) === indexMap.get(v)) {
      const scc: string[] = [];
      while (tarjanStack.length > 0) {
        const w = tarjanStack.pop();
        if (w === undefined) break;
        onStack.delete(w);
        scc.push(w);
        if (w === v) break;
      }
      if (scc.length > 1) {
        cyclicSccs.push(scc.toSorted());
      }
    }
  }

  for (const v of nodes) {
    if (!indexMap.has(v)) strongConnect(v);
  }

  return {
    nodes: n,
    edges: edgeCount,
    propagationCostPct: Number(((totalReach / (n * n)) * 100).toFixed(1)),
    cyclicSccs: cyclicSccs.toSorted((a, b) => b.length - a.length),
    topBlastNodes: blastNodes.toSorted((a, b) => b.transitiveDependents - a.transitiveDependents),
  };
}

/** Maps a repository-relative source path to its architectural subsystem bucket for entropy analysis. */
function subsystemOf(rel: string): string {
  if (rel.startsWith("crates/server/src/")) {
    const seg = rel.slice("crates/server/src/".length).split("/")[0] ?? "root";
    return `server/${seg.replace(/\.rs$/u, "")}`;
  }
  if (rel.startsWith("v/")) {
    const seg = rel.slice("v/".length).split("/")[0] ?? "v";
    return `v/${seg}`;
  }
  if (rel.startsWith("crates/")) {
    const seg = rel.slice("crates/".length).split("/")[0] ?? "crate";
    return `crate/${seg}`;
  }
  if (rel.startsWith("apps/mac/ui/features/")) {
    const seg = rel.slice("apps/mac/ui/features/".length).split("/")[0] ?? "feature";
    return `ui/features/${seg}`;
  }
  if (rel.startsWith("apps/mac/ui/")) {
    const seg = rel.slice("apps/mac/ui/".length).split("/")[0] ?? "root";
    return `ui/${seg.replace(/\.tsx?$/u, "")}`;
  }
  return dirname(rel);
}

/** Resolves relative TS imports within apps/mac/ui to compute file-level Fan-In / Fan-Out and graph health. */
function computeTsCoupling(tsFiles: readonly string[]): { hubs: CouplingHub[]; graph: GraphHealth } {
  const fileSet = new Set(tsFiles);
  const fanIn = new Map<string, number>();
  const fanOut = new Map<string, number>();
  const edges = new Map<string, Set<string>>();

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

    edges.set(rel, targets);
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
  return {
    hubs: hubs.toSorted((a, b) => (b.product !== a.product ? b.product - a.product : b.fanIn - a.fanIn)),
    graph: analyzeDependencyGraph(edges),
  };
}

/** Computes subsystem-level Fan-In / Fan-Out and graph health inside crates/server/src/<subsystem>. */
function computeRustServerCoupling(rustFiles: readonly string[]): { hubs: CouplingHub[]; graph: GraphHealth } {
  const edges = new Map<string, Set<string>>();
  const useRe = /\buse\s+crate::([a-z_][a-z0-9_]*)(?:::([a-z_][a-z0-9_]*))?\b/gu;
  const agentLayerSubs = new Set(["runtime", "machine", "profile", "memory"]);

  const bucketOf = (first: string, second: string | undefined): string => {
    const cleanFirst = first.replace(/\.rs$/u, "");
    const cleanSecond = second?.replace(/\.rs$/u, "");
    if (cleanFirst === "agent" && cleanSecond !== undefined && agentLayerSubs.has(cleanSecond)) {
      return `agent/${cleanSecond}`;
    }
    return cleanFirst;
  };

  for (const rel of rustFiles) {
    if (!rel.startsWith("crates/server/src/")) continue;
    const parts = rel.slice("crates/server/src/".length).split("/");
    const firstSeg = parts[0];
    if (firstSeg === undefined) continue;
    const sub = bucketOf(firstSeg, parts[1]);
    const raw = trimRustCfgTest(readFileSync(join(ROOT, rel), "utf8"));
    let outSet = edges.get(sub);
    if (!outSet) {
      outSet = new Set<string>();
      edges.set(sub, outSet);
    }
    for (const m of raw.matchAll(useRe)) {
      const targetFirst = m[1];
      if (targetFirst === undefined) continue;
      const target = bucketOf(targetFirst, m[2]);
      if (target !== sub) outSet.add(target);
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
  return {
    hubs: hubs.toSorted((a, b) => (b.product !== a.product ? b.product - a.product : b.fanIn - a.fanIn)),
    graph: analyzeDependencyGraph(edges),
  };
}

/** Parses recent Git history for per-file churn, Change Shannon Entropy, and cross-directory co-change pairs. */
function readGitChurnAndCoChange(
  days: number,
  trackedFiles: ReadonlySet<string>,
): {
  churn: Map<string, number>;
  coChanges: CoChangePair[];
  entropy: ChangeEntropyMetrics;
} {
  const churn = new Map<string, number>();
  const pairCounts = new Map<string, number>();
  const subsystemHits = new Map<string, number>();
  const subsystemsPerCommit: number[] = [];

  let raw = "";
  try {
    raw = execFileSync("git", ["-c", "diff.renames=false", "log", `--since=${days}.days`, "--no-merges", "--name-only", "--pretty=format:---COMMIT---"], {
      cwd: ROOT,
      encoding: "utf8",
      maxBuffer: 32 * 1024 * 1024,
    });
  } catch {
    return {
      churn,
      coChanges: [],
      entropy: {
        commitsAnalyzed: 0,
        subsystemsTouched: 0,
        shannonEntropyBits: 0,
        normalizedEntropy: 0,
        avgSubsystemsPerCommit: 0,
        p90SubsystemsPerCommit: 0,
      },
    };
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
    if (files.length <= 25) {
      const commitSubsystems = new Set(files.map(subsystemOf));
      subsystemsPerCommit.push(commitSubsystems.size);
      for (const sub of commitSubsystems) {
        subsystemHits.set(sub, (subsystemHits.get(sub) ?? 0) + 1);
      }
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

  // Hassan (ICSE 2009) Change Shannon Entropy across architectural subsystems.
  let totalSubHits = 0;
  for (const hits of subsystemHits.values()) totalSubHits += hits;
  let shannon = 0;
  if (totalSubHits > 0) {
    for (const hits of subsystemHits.values()) {
      const p = hits / totalSubHits;
      shannon -= p * Math.log2(p);
    }
  }
  const k = subsystemHits.size;
  const maxEntropy = k > 1 ? Math.log2(k) : 1;
  const sortedSpread = subsystemsPerCommit.toSorted((a, b) => a - b);
  const avgSpread = subsystemsPerCommit.length > 0 ? subsystemsPerCommit.reduce((acc, v) => acc + v, 0) / subsystemsPerCommit.length : 0;
  const p90Idx = sortedSpread.length > 0 ? Math.min(sortedSpread.length - 1, Math.floor(sortedSpread.length * 0.9)) : 0;
  const p90Spread = sortedSpread[p90Idx] ?? 0;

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
  return {
    churn,
    coChanges,
    entropy: {
      commitsAnalyzed: subsystemsPerCommit.length,
      subsystemsTouched: k,
      shannonEntropyBits: Number(shannon.toFixed(2)),
      normalizedEntropy: Number((shannon / maxEntropy).toFixed(3)),
      avgSubsystemsPerCommit: Number(avgSpread.toFixed(2)),
      p90SubsystemsPerCommit: p90Spread,
    },
  };
}

function main(): void {
  const opts = parseArgs(process.argv.slice(2));

  const rustFiles: string[] = [];
  walkFiles(join(ROOT, "v"), new Set([".rs"]), rustFiles);
  walkFiles(join(ROOT, "crates"), new Set([".rs"]), rustFiles);

  const tsFiles: string[] = [];
  walkFiles(join(ROOT, "apps/mac/ui"), new Set([".ts", ".tsx"]), tsFiles);

  const allTracked = new Set<string>([...rustFiles, ...tsFiles]);
  const { churn, coChanges, entropy } = readGitChurnAndCoChange(opts.days, allTracked);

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
  const { hubs: serverHubs, graph: serverGraph } = computeRustServerCoupling(rustFiles);
  const { hubs: uiHubs, graph: uiGraph } = computeTsCoupling(tsFiles);

  if (opts.json) {
    console.log(
      JSON.stringify(
        {
          scanned: { rustFiles: rustFiles.length, tsFiles: tsFiles.length, days: opts.days },
          architectureHealth: {
            serverGraph: { ...serverGraph, topBlastNodes: serverGraph.topBlastNodes.slice(0, opts.top) },
            uiGraph: { ...uiGraph, topBlastNodes: uiGraph.topBlastNodes.slice(0, opts.top) },
            changeEntropy: entropy,
          },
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

  console.log(`\n=== VibeValley Architectural Health & Hotspot Scan (${rustFiles.length} Rust + ${tsFiles.length} TS files, last ${opts.days}d) ===\n`);

  console.log(`0. Quantitative Architecture Health (MacCormack Propagation Cost · Tarjan SCC · Hassan Change Entropy)`);
  console.log(
    `   crates/server graph : nodes=${serverGraph.nodes}  edges=${serverGraph.edges}  PropagationCost=${serverGraph.propagationCostPct}%  cyclicSCCs=${serverGraph.cyclicSccs.length}`,
  );
  for (const scc of serverGraph.cyclicSccs) {
    console.log(`     [CYCLE size=${scc.length}] ${scc.join(" <-> ")}`);
  }
  console.log(
    `   apps/mac/ui graph   : nodes=${uiGraph.nodes}  edges=${uiGraph.edges}  PropagationCost=${uiGraph.propagationCostPct}%  cyclicSCCs=${uiGraph.cyclicSccs.length}`,
  );
  for (const scc of uiGraph.cyclicSccs.slice(0, 5)) {
    console.log(`     [CYCLE size=${scc.length}] ${scc.join(" <-> ")}`);
  }
  console.log(
    `   Change Entropy (${opts.days}d): commits=${entropy.commitsAnalyzed}  subsystems=${entropy.subsystemsTouched}  H=${entropy.shannonEntropyBits} bits (norm=${entropy.normalizedEntropy})  spread(avg=${entropy.avgSubsystemsPerCommit}, p90=${entropy.p90SubsystemsPerCommit} subsystems/commit)`,
  );

  console.log(`\n1. Rust State-Explosion Suspects (dense bool/Option struct fields, Top ${opts.top})`);
  for (const s of rustStructs.slice(0, opts.top)) {
    const bits = s.bools + s.options;
    console.log(
      `   score=${String(s.score).padStart(2)}  bits=${String(bits).padStart(2)} (2^${bits})  bools=${s.bools}  opts=${String(s.options).padStart(2)}  fields=${String(s.fields).padStart(2)}  ${s.name}  (${s.file}:${s.line})`,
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
