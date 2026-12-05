#!/usr/bin/env node
/**
 * VibeValley LOC & AST Token Numerical Management Ledger (`just loc-ledger`).
 *
 * Separates handwritten production code from tests, generated files, and embedded engines,
 * tracks both Non-Blank/Non-Comment LOC and Lexical Token Count (anti-gaming),
 * partitions the codebase into 5 architectural battlefields with -25% reduction quotas,
 * and breaks down reclaimable code fat:
 *   1. Monolith files (>= 800 prod LOC)
 *   2. Cross-file structural clones (6-line normalized shingle hash, incl. mac vs mobile)
 *   3. Branch-heavy / match-forest files
 *   4. Shallow wrapper / forwarding files
 *   5. Boilerplate tax markers (`impl From<`, `#[allow(clippy::too_many_arguments)]`, `_with_`)
 *
 * Usage:
 *   vpx scripts/audit/loc-ledger.ts [--top N] [--json] [--compare <baseline.json>]
 */

import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const ROOT = resolve(import.meta.dirname, "../..");

type BattlefieldId = "ui" | "native_visual" | "server_contract" | "agent_realtime" | "foundation_domain";

interface BattlefieldMeta {
  readonly id: BattlefieldId;
  readonly label: string;
  readonly targetCutPct: number;
}

const BATTLEFIELDS: readonly BattlefieldMeta[] = [
  { id: "ui", label: "1. UI (apps/mac/ui + apps/mobile)", targetCutPct: 28 },
  { id: "native_visual", label: "2. Native & Visual (mac/rust + rich + whiteboard + raster + motion)", targetCutPct: 23 },
  { id: "server_contract", label: "3. Server & Contract (server + store-sql + protocol + cli)", targetCutPct: 22 },
  { id: "agent_realtime", label: "4. Agent & Realtime (agent/* + realtime)", targetCutPct: 25 },
  { id: "foundation_domain", label: "5. Foundation & Domain (kit + note + core + work + farm + media + ...)", targetCutPct: 20 },
];

interface BattlefieldStats {
  id: BattlefieldId;
  label: string;
  files: number;
  loc: number;
  tokens: number;
  targetCutPct: number;
  targetCutLoc: number;
}

interface FileMetrics {
  readonly path: string;
  readonly battlefield: BattlefieldId;
  readonly loc: number;
  readonly tokens: number;
  readonly branches: number;
  readonly isShallowWrapper: boolean;
  readonly boilerplateHits: number;
}

interface CloneCluster {
  readonly signature: string;
  readonly lines: number;
  readonly occurrences: number;
  readonly reclaimableLoc: number;
  readonly files: string[];
  readonly sample: string;
}

interface LedgerReport {
  readonly generatedAt: string;
  readonly handwrittenProd: {
    readonly files: number;
    readonly loc: number;
    readonly tokens: number;
    readonly targetCutLoc: number;
  };
  readonly excluded: {
    readonly testFiles: number;
    readonly testLoc: number;
    readonly generatedFiles: number;
    readonly generatedLoc: number;
    readonly embeddedEngineFiles: number;
    readonly embeddedEngineLoc: number;
  };
  readonly battlefields: readonly BattlefieldStats[];
  readonly fat: {
    readonly monolithCount: number;
    readonly monolithLoc: number;
    readonly topMonoliths: readonly { path: string; loc: number; tokens: number; battlefield: BattlefieldId }[];
    readonly shallowWrapperCount: number;
    readonly shallowWrapperLoc: number;
    readonly cloneClusterCount: number;
    readonly cloneReclaimableLoc: number;
    readonly topCloneClusters: readonly CloneCluster[];
    readonly topBranchHeavy: readonly { path: string; branches: number; loc: number }[];
    readonly boilerplateTotalHits: number;
  };
}

function parseArgs(): { top: number; json: boolean; compare: string | null } {
  const args = process.argv.slice(2);
  let top = 10;
  let json = false;
  let compare: string | null = null;
  for (let i = 0; i < args.length; i++) {
    const a = args[i];
    if (a === "--json") json = true;
    else if (a === "--top" && args[i + 1] !== undefined) {
      const parsed = Number(args[++i]);
      if (Number.isFinite(parsed) && parsed >= 1) top = Math.floor(parsed);
    } else if (a === "--compare" && args[i + 1] !== undefined) compare = args[++i] ?? null;
  }
  return { top, json, compare };
}

function gitSourceFiles(): string[] {
  const out = execFileSync("git", ["ls-files", "-co", "--exclude-standard", "--", "v", "crates", "apps", "packages"], {
    cwd: ROOT,
    encoding: "utf8",
    maxBuffer: 16 * 1024 * 1024,
  });
  return out.split("\n").filter((f) => f.length > 0 && /\.(rs|ts|tsx)$/u.test(f) && existsSync(join(ROOT, f)));
}

function isGeneratedPath(rel: string): boolean {
  return rel.includes("/.nsh/") || rel.includes("/dist/") || rel.includes("/build/") || rel.includes(".gen.") || rel === "packages/i18n/src/catalogs.ts";
}

function isTestPath(rel: string): boolean {
  return (
    rel.includes("/tests/") ||
    rel.includes("/__tests__/") ||
    rel.endsWith("_tests.rs") ||
    rel.endsWith("_test.rs") ||
    rel.endsWith("/tests.rs") ||
    rel.endsWith(".test.ts") ||
    rel.endsWith(".test.tsx") ||
    rel.endsWith(".spec.ts") ||
    rel.endsWith(".spec.tsx") ||
    rel.endsWith(".story.tsx")
  );
}

function isEmbeddedEngine(rel: string): boolean {
  return rel.startsWith("v/pele/") || rel.startsWith("v/shiki/");
}

function classifyBattlefield(rel: string): BattlefieldId {
  if (
    rel.startsWith("apps/mac/ui/") ||
    rel.startsWith("apps/mobile/") ||
    rel.startsWith("apps/site/") ||
    rel.startsWith("apps/island/") ||
    rel.startsWith("packages/")
  ) {
    return "ui";
  }
  if (
    rel.startsWith("apps/mac/") ||
    rel.startsWith("v/gfx/") ||
    rel.startsWith("v/diorama/") ||
    rel.startsWith("crates/rich/") ||
    rel.startsWith("crates/whiteboard/") ||
    rel.startsWith("crates/workspace/")
  ) {
    return "native_visual";
  }
  if (rel.startsWith("crates/server/") || rel.startsWith("crates/store-sql/") || rel.startsWith("crates/protocol/") || rel.startsWith("crates/cli/")) {
    return "server_contract";
  }
  if (rel.startsWith("v/agent/") || rel.startsWith("v/oar/") || rel.startsWith("crates/agent/") || rel.startsWith("crates/media/")) {
    return "agent_realtime";
  }
  return "foundation_domain";
}

/** Strips block/line comments and string literals, returning non-empty code lines and lexical token count. */
function analyzeCode(src: string, isRust: boolean): { lines: string[]; tokens: number; branches: number; boilerplateHits: number } {
  const effectiveSrc = isRust ? trimRustCfgTest(src) : src;
  const codeLines: string[] = [];
  let inBlockComment = false;
  let tokens = 0;
  let branches = 0;
  let boilerplateHits = 0;

  const branchRe = isRust ? /\b(if|else\s+if|match|while|for)\b/gu : /\b(if|else\s+if|switch|while|for)\b/gu;
  const boilerRe = isRust ? /impl\s+From<|#\[allow\(clippy::too_many_arguments\)\]|\bunwrap_or_default\b/gu : /\bas\s+unknown\s+as\b|\bany\b/gu;

  for (const rawLine of effectiveSrc.split("\n")) {
    let line = rawLine;
    // Strip block comments cleanly per line
    let cleaned = "";
    let i = 0;
    while (i < line.length) {
      if (inBlockComment) {
        const end = line.indexOf("*/", i);
        if (end === -1) {
          i = line.length;
        } else {
          inBlockComment = false;
          i = end + 2;
        }
      } else if (line[i] === "/" && line[i + 1] === "/") {
        break;
      } else if (line[i] === "/" && line[i + 1] === "*") {
        inBlockComment = true;
        i += 2;
      } else {
        cleaned += line[i];
        i += 1;
      }
    }
    const trimmed = cleaned.trim();
    if (trimmed.length === 0) continue;
    codeLines.push(trimmed);

    // Strip string literals before counting lexical tokens so prose doesn't inflate token count.
    const noStrings = trimmed.replace(/"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|`(?:\\.|[^`\\])*`/gu, '""');
    const tokMatches = noStrings.match(/[A-Za-z_][A-Za-z0-9_]*|[0-9]+|==|!=|<=|>=|=>|->|::|&&|\|\||[{}()[\];,.<>:=+\-*/!?&|]/gu);
    if (tokMatches !== null) tokens += tokMatches.length;

    const br = noStrings.match(branchRe);
    if (br !== null) branches += br.length;

    const bl = noStrings.match(boilerRe);
    if (bl !== null) boilerplateHits += bl.length;
  }

  return { lines: codeLines, tokens, branches, boilerplateHits };
}

function trimRustCfgTest(src: string): string {
  const idx = src.search(/^#\[cfg\(test\)\]/mu);
  return idx === -1 ? src : src.slice(0, idx);
}

/** Normalizes a code line for structural clone shingling (collapses whitespace and string/number literals). */
function normalizeLine(line: string): string {
  return line
    .replace(/"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'/gu, "STR")
    .replace(/\b\d+(?:\.\d+)?\b/gu, "NUM")
    .replace(/\s+/gu, " ")
    .trim();
}

function isTrivialLine(norm: string): boolean {
  return (
    norm.length < 18 ||
    norm.startsWith("use ") ||
    norm.startsWith("import ") ||
    norm.startsWith("pub use ") ||
    norm.startsWith("export ") ||
    norm === "{" ||
    norm === "}" ||
    norm === "});" ||
    norm === "},"
  );
}

function buildReport(): LedgerReport {
  const allFiles = gitSourceFiles();

  const bfMap = new Map<BattlefieldId, BattlefieldStats>();
  for (const meta of BATTLEFIELDS) {
    bfMap.set(meta.id, {
      id: meta.id,
      label: meta.label,
      files: 0,
      loc: 0,
      tokens: 0,
      targetCutPct: meta.targetCutPct,
      targetCutLoc: 0,
    });
  }

  let testFiles = 0;
  let testLoc = 0;
  let generatedFiles = 0;
  let generatedLoc = 0;
  let embeddedEngineFiles = 0;
  let embeddedEngineLoc = 0;

  const prodMetrics: FileMetrics[] = [];
  // 6-line normalized shingle -> set of files + sample
  const SHINGLE_LEN = 6;
  const shingles = new Map<string, { files: Set<string>; sample: string }>();

  for (const rel of allFiles) {
    const src = readFileSync(join(ROOT, rel), "utf8");
    const isRust = rel.endsWith(".rs");

    if (isGeneratedPath(rel)) {
      generatedFiles += 1;
      generatedLoc += src.split("\n").filter((l) => l.trim().length > 0).length;
      continue;
    }
    if (isTestPath(rel)) {
      testFiles += 1;
      testLoc += src.split("\n").filter((l) => l.trim().length > 0 && !l.trim().startsWith("//")).length;
      continue;
    }
    if (isEmbeddedEngine(rel)) {
      embeddedEngineFiles += 1;
      embeddedEngineLoc += analyzeCode(src, isRust).lines.length;
      continue;
    }

    const { lines, tokens, branches, boilerplateHits } = analyzeCode(src, isRust);
    const loc = lines.length;
    const battlefield = classifyBattlefield(rel);

    const bf = bfMap.get(battlefield)!;
    bf.files += 1;
    bf.loc += loc;
    bf.tokens += tokens;

    const forwardingLines = lines.filter((l) => /^(?:pub\s+use|pub\s+mod|export\s+\{|export\s+\*)/u.test(l)).length;
    const isShallowWrapper = loc > 0 && loc <= 35 && forwardingLines / loc >= 0.6;

    prodMetrics.push({ path: rel, battlefield, loc, tokens, branches, isShallowWrapper, boilerplateHits });

    // Record 6-line non-trivial structural shingles for cross-file clone detection.
    const normLines = lines.map(normalizeLine);
    const seenInFile = new Set<string>();
    for (let i = 0; i + SHINGLE_LEN <= normLines.length; i++) {
      const slice = normLines.slice(i, i + SHINGLE_LEN);
      if (slice.filter((l) => !isTrivialLine(l)).length < 4) continue;
      const key = slice.join("\n");
      if (seenInFile.has(key)) continue;
      seenInFile.add(key);
      let entry = shingles.get(key);
      if (entry === undefined) {
        entry = { files: new Set<string>(), sample: slice[0] ?? "" };
        shingles.set(key, entry);
      }
      entry.files.add(rel);
    }
  }

  let totalLoc = 0;
  let totalTokens = 0;
  for (const bf of bfMap.values()) {
    bf.targetCutLoc = Math.round((bf.loc * bf.targetCutPct) / 100);
    totalLoc += bf.loc;
    totalTokens += bf.tokens;
  }

  const monoliths = prodMetrics.filter((m) => m.loc >= 800).toSorted((a, b) => b.loc - a.loc);
  const monolithLoc = monoliths.reduce((acc, m) => acc + m.loc, 0);

  const shallowWrappers = prodMetrics.filter((m) => m.isShallowWrapper);
  const shallowWrapperLoc = shallowWrappers.reduce((acc, m) => acc + m.loc, 0);

  // Aggregate duplicate shingles into file-group clone clusters (deduping overlapping shingles in the same file set).
  const byFileGroup = new Map<string, { files: string[]; shingles: number; sample: string }>();
  for (const { files, sample } of shingles.values()) {
    if (files.size < 2) continue;
    const sortedFiles = [...files].toSorted();
    const groupKey = sortedFiles.join("|");
    const existing = byFileGroup.get(groupKey);
    if (existing === undefined) {
      byFileGroup.set(groupKey, { files: sortedFiles, shingles: 1, sample });
    } else {
      existing.shingles += 1;
    }
  }

  const cloneClusters: CloneCluster[] = [];
  for (const [sig, g] of byFileGroup) {
    // Each overlapping shingle after the first adds ~1 line; approximate unique block size = SHINGLE_LEN + shingles - 1.
    const blockLines = SHINGLE_LEN + g.shingles - 1;
    const reclaimableLoc = blockLines * (g.files.length - 1);
    if (reclaimableLoc < 12) continue;
    cloneClusters.push({
      signature: sig.slice(0, 48),
      lines: blockLines,
      occurrences: g.files.length,
      reclaimableLoc,
      files: g.files,
      sample: g.sample.slice(0, 72),
    });
  }
  cloneClusters.sort((a, b) => b.reclaimableLoc - a.reclaimableLoc);
  const cloneReclaimableLoc = cloneClusters.reduce((acc, c) => acc + c.reclaimableLoc, 0);

  const topBranchHeavy = prodMetrics
    .toSorted((a, b) => b.branches - a.branches)
    .slice(0, 15)
    .map((m) => ({ path: m.path, branches: m.branches, loc: m.loc }));

  const boilerplateTotalHits = prodMetrics.reduce((acc, m) => acc + m.boilerplateHits, 0);

  return {
    generatedAt: new Date().toISOString(),
    handwrittenProd: {
      files: prodMetrics.length,
      loc: totalLoc,
      tokens: totalTokens,
      targetCutLoc: Math.round(totalLoc * 0.25),
    },
    excluded: {
      testFiles,
      testLoc,
      generatedFiles,
      generatedLoc,
      embeddedEngineFiles,
      embeddedEngineLoc,
    },
    battlefields: BATTLEFIELDS.map((b) => bfMap.get(b.id)!),
    fat: {
      monolithCount: monoliths.length,
      monolithLoc,
      topMonoliths: monoliths.slice(0, 15).map((m) => ({ path: m.path, loc: m.loc, tokens: m.tokens, battlefield: m.battlefield })),
      shallowWrapperCount: shallowWrappers.length,
      shallowWrapperLoc,
      cloneClusterCount: cloneClusters.length,
      cloneReclaimableLoc,
      topCloneClusters: cloneClusters.slice(0, 15),
      topBranchHeavy,
      boilerplateTotalHits,
    },
  };
}

function fmtDelta(cur: number, base: number): string {
  const diff = cur - base;
  const pct = base > 0 ? ((diff / base) * 100).toFixed(2) : "0.00";
  const sign = diff > 0 ? "+" : "";
  return `${sign}${diff.toLocaleString()} (${sign}${pct}%)`;
}

function main() {
  const { top, json, compare } = parseArgs();
  const report = buildReport();

  if (json) {
    console.log(JSON.stringify(report, null, 2));
    return;
  }

  const hp = report.handwrittenProd;
  const ex = report.excluded;
  console.log(`\n=== VibeValley Numerical Management LOC & Token Ledger ===\n`);
  console.log(`Handwritten Prod : ${hp.loc.toLocaleString()} LOC  |  ${hp.tokens.toLocaleString()} tokens  |  ${hp.files.toLocaleString()} files`);
  console.log(`Target (-25%)    : -${hp.targetCutLoc.toLocaleString()} LOC  ->  goal ${(hp.loc - hp.targetCutLoc).toLocaleString()} LOC`);
  console.log(
    `Excluded         : tests=${ex.testLoc.toLocaleString()} (${ex.testFiles}f)  engines=${ex.embeddedEngineLoc.toLocaleString()} (${ex.embeddedEngineFiles}f)  generated=${ex.generatedLoc.toLocaleString()} (${ex.generatedFiles}f)`,
  );

  if (compare !== null) {
    // oxlint-disable-next-line typescript/no-unsafe-type-assertion -- reading own JSON ledger format
    const base = JSON.parse(readFileSync(resolve(ROOT, compare), "utf8")) as LedgerReport;
    const saved = base.handwrittenProd.loc - hp.loc;
    const progressPct = base.handwrittenProd.targetCutLoc > 0 ? ((saved / base.handwrittenProd.targetCutLoc) * 100).toFixed(1) : "0.0";
    console.log(`\nDelta vs ${compare}:`);
    console.log(`  LOC    : ${fmtDelta(hp.loc, base.handwrittenProd.loc)}   (progress to -25%: ${progressPct}%)`);
    console.log(`  Tokens : ${fmtDelta(hp.tokens, base.handwrittenProd.tokens)}`);
  }

  console.log(`\n1. Five Battlefields Quota Allocation`);
  for (const bf of report.battlefields) {
    const share = hp.loc > 0 ? ((bf.loc / hp.loc) * 100).toFixed(1) : "0.0";
    console.log(
      `   ${bf.label.padEnd(68)}  LOC=${bf.loc.toLocaleString().padStart(8)} (${share.padStart(4)}%)  tokens=${bf.tokens.toLocaleString().padStart(10)}  quota=-${bf.targetCutPct}% (-${bf.targetCutLoc.toLocaleString()})`,
    );
  }

  console.log(`\n2. Reclaimable Fat Summary`);
  console.log(`   Monolith files (>=800 LOC)   : ${report.fat.monolithCount} files  (${report.fat.monolithLoc.toLocaleString()} LOC)`);
  console.log(
    `   Cross-file structural clones : ${report.fat.cloneClusterCount} clusters  (~${report.fat.cloneReclaimableLoc.toLocaleString()} reclaimable LOC)`,
  );
  console.log(`   Shallow forwarding wrappers  : ${report.fat.shallowWrapperCount} files  (${report.fat.shallowWrapperLoc.toLocaleString()} LOC)`);
  console.log(`   Boilerplate tax markers      : ${report.fat.boilerplateTotalHits.toLocaleString()} hits`);

  console.log(`\n3. Top ${top} Monolith Production Files`);
  for (const m of report.fat.topMonoliths.slice(0, top)) {
    console.log(`   LOC=${String(m.loc).padStart(5)}  tokens=${String(m.tokens).padStart(6)}  [${m.battlefield}]  ${m.path}`);
  }

  console.log(`\n4. Top ${top} Cross-File Structural Clone Clusters`);
  for (const c of report.fat.topCloneClusters.slice(0, top)) {
    const previewFiles = c.files.slice(0, 3).join(", ") + (c.files.length > 3 ? ` (+${c.files.length - 3})` : "");
    console.log(`   reclaim~${String(c.reclaimableLoc).padStart(4)} LOC  (${c.lines}L x ${c.occurrences} files)  [${previewFiles}]`);
  }

  console.log(`\n5. Top ${top} Branch-Heavy / Match-Forest Files`);
  for (const b of report.fat.topBranchHeavy.slice(0, top)) {
    console.log(`   branches=${String(b.branches).padStart(4)}  LOC=${String(b.loc).padStart(5)}  ${b.path}`);
  }
  console.log();
}

main();
