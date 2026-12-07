#!/usr/bin/env -S vp exec -- node
/**
 * Deterministic Producer <-> Consumer Data Convergence Scanner.
 *
 * Scans both sides of the desktop data architecture:
 * - Consumer (`apps/mac/ui/{features,workspace,app}/**`, excluding `infra/` and tests)
 * - Producer (`apps/mac/src/**`, `crates/server/src/**`, `v/gpui/src/**`, excluding tests)
 *
 * Usage:
 *   vpx scripts/audit/data-convergence.ts          # human table + top offenders
 *   vpx scripts/audit/data-convergence.ts --json   # machine-readable JSON
 *   vpx scripts/audit/data-convergence.ts --check  # fail if any metric exceeds its ceiling
 */

import { readdirSync, readFileSync } from "node:fs";
import { join, relative, resolve } from "node:path";

const ROOT = resolve(import.meta.dirname, "../..");

const SKIP_DIRS = new Set(["node_modules", "build", "build-shell", "dist", ".nsh", "target", ".git", ".ward"]);

interface MetricSpec {
  readonly id: string;
  readonly side: "consumer" | "producer";
  readonly description: string;
  readonly roots: readonly string[];
  readonly exts: readonly string[];
  readonly excludePrefixes?: readonly string[];
  readonly patterns: readonly RegExp[];
  readonly target: number;
  readonly ceiling: number;
}

interface MetricHit {
  readonly file: string;
  readonly count: number;
}

interface MetricResult {
  readonly id: string;
  readonly side: "consumer" | "producer";
  readonly description: string;
  readonly count: number;
  readonly target: number;
  readonly ceiling: number;
  readonly ok: boolean;
  readonly converged: boolean;
  readonly topOffenders: readonly MetricHit[];
}

const UI_CONSUMER_ROOTS = ["apps/mac/ui/features", "apps/mac/ui/workspace", "apps/mac/ui/app"] as const;

const CORE_BRIDGE_PROJECTION_PATTERNS = [
  /\bcoreBridge\s*\(\s*\)\?\.(?:projectSidebarTree|disambiguateRepoPaths|rankPaletteEntities|setIssueDirectory|foldChannelFeed|rankSwitchTargets|foldActivity|issueListIssues|baseCellText|baseCellNumber|baseCardShowsCell)\b/gu,
  /\bbridge\.(?:projectSidebarTree|disambiguateRepoPaths|rankPaletteEntities|setIssueDirectory|foldChannelFeed|rankSwitchTargets|foldActivity|issueListIssues|baseCellText|baseCellNumber|baseCardShowsCell)\b/gu,
] as const;

const METRICS: readonly MetricSpec[] = [
  // Consumer side metrics (apps/mac/ui).
  {
    id: "ui_raw_host_channel",
    side: "consumer",
    description: "Raw host.call / host.on / host.post outside infra/",
    roots: [...UI_CONSUMER_ROOTS, "apps/mac/ui/farm"],
    exts: [".ts", ".tsx"],
    patterns: [/\bhost\.(?:call|on|post)\s*[<(]/gu],
    target: 0,
    ceiling: 0,
  },
  {
    id: "ui_raw_host_frame",
    side: "consumer",
    description: 'Raw host frame("rail|files|git|palette") outside infra/',
    roots: [...UI_CONSUMER_ROOTS, "apps/mac/ui/farm"],
    exts: [".ts", ".tsx"],
    patterns: [/\bframe\s*\(\s*["'](?:rail|files|git|palette)["']/gu],
    target: 0,
    ceiling: 0,
  },
  {
    id: "ui_core_bridge_projection",
    side: "consumer",
    description: "JS->Rust->JS entity projection ping-pong via coreBridge()",
    roots: UI_CONSUMER_ROOTS,
    exts: [".ts", ".tsx"],
    patterns: CORE_BRIDGE_PROJECTION_PATTERNS,
    target: 0,
    ceiling: 7,
  },
  {
    id: "ui_scattered_query_defs",
    side: "consumer",
    description: "defineEndpointQuery / endpointQuery defined outside infra/query.ts",
    roots: UI_CONSUMER_ROOTS,
    exts: [".ts", ".tsx"],
    patterns: [/\b(?:defineEndpointQuery|endpointQuery)\s*\(/gu],
    target: 0,
    ceiling: 0,
  },
  {
    id: "ui_keyed_query",
    side: "consumer",
    description: "keyedQuery() creating orphaned cache keys per field mutation",
    roots: UI_CONSUMER_ROOTS,
    exts: [".ts", ".tsx"],
    patterns: [/\bkeyedQuery\s*\(/gu],
    target: 0,
    ceiling: 0,
  },
  {
    id: "ui_polling_timers",
    side: "consumer",
    description: "Polling interval queries & setInterval loops in UI",
    roots: UI_CONSUMER_ROOTS,
    exts: [".ts", ".tsx"],
    patterns: [/\binterval\s*:\s*\(\s*\)\s*=>/gu, /\bsetInterval\s*\(/gu],
    target: 0,
    ceiling: 0,
  },
  {
    id: "ui_manual_json_codec",
    side: "consumer",
    description: "Manual JSON.stringify / JSON.parse in UI features/workspace",
    roots: UI_CONSUMER_ROOTS,
    exts: [".ts", ".tsx"],
    patterns: [/\bJSON\.(?:stringify|parse)\s*\(/gu],
    target: 0,
    ceiling: 0,
  },
  {
    id: "ui_raw_slice_frame",
    side: "consumer",
    description: "Raw sliceFrame() bypassing unified activity-gated use*Slice()",
    roots: UI_CONSUMER_ROOTS,
    exts: [".ts", ".tsx"],
    patterns: [/\bsliceFrame\s*\(/gu],
    target: 0,
    ceiling: 0,
  },
  {
    id: "ui_manual_entity_maps",
    side: "consumer",
    description: "Manual new Map() index rebuilds inside UI features/workspace",
    roots: UI_CONSUMER_ROOTS,
    exts: [".ts", ".tsx"],
    patterns: [/\bnew\s+Map\s*[<(]/gu],
    target: 20,
    ceiling: 186,
  },
  {
    id: "ui_raw_window_size",
    side: "consumer",
    description: "Direct windowSize() reads inside UI components",
    roots: UI_CONSUMER_ROOTS,
    exts: [".ts", ".tsx"],
    patterns: [/\bwindowSize\s*\(\s*\)/gu],
    target: 0,
    ceiling: 0,
  },

  // Producer side metrics (Rust host, server, and v/gpui).
  {
    id: "gpui_adhoc_host_channel",
    side: "producer",
    description: "Ad-hoc HostChannel .handle()/.send() in v/gpui bypassing HostOp",
    roots: ["v/gpui/src"],
    exts: [".rs"],
    patterns: [/\.handle\s*\(\s*"/gu, /\.send\s*\(\s*(?:format!|"[a-z])/gu],
    target: 0,
    ceiling: 0,
  },
  {
    id: "mac_sync_fs_in_shell",
    side: "producer",
    description: "Synchronous std::fs:: / Command::new in apps/mac/src/{shell,hosted} UI/bridge paths",
    roots: ["apps/mac/src/shell", "apps/mac/src/hosted"],
    exts: [".rs"],
    excludePrefixes: ["apps/mac/src/hosted/bundle.rs", "apps/mac/src/hosted/applet/installer.rs"],
    patterns: [/\bstd::fs::[a-z_]+/gu, /\bCommand::new\b/gu],
    target: 0,
    ceiling: 21,
  },
  {
    id: "mac_scattered_push_sidebar",
    side: "producer",
    description: "Direct push_sidebar / push_sidebar_topics calls across shell",
    roots: ["apps/mac/src/shell"],
    exts: [".rs"],
    patterns: [/\bpush_sidebar(?:_topics)?\s*\(/gu],
    target: 5,
    ceiling: 35,
  },
  {
    id: "mac_scattered_feed_subs",
    side: "producer",
    description: "Scattered subscribe_slice / subscribe_typed across apps/mac/src",
    roots: ["apps/mac/src"],
    exts: [".rs"],
    patterns: [/\bsubscribe_(?:slice|typed)\b/gu],
    target: 6,
    ceiling: 3,
  },
  {
    id: "mac_json_roundtrips",
    side: "producer",
    description: "serde_json::{to,from}_{value,str,string} in apps/mac/src",
    roots: ["apps/mac/src"],
    exts: [".rs"],
    patterns: [/\bserde_json::(?:to_value|from_value|from_str|to_string)\b/gu],
    target: 20,
    ceiling: 31,
  },
  {
    id: "server_json_roundtrips",
    side: "producer",
    description: "serde_json::{to,from}_{value,str,string} in crates/server/src",
    roots: ["crates/server/src"],
    exts: [".rs"],
    patterns: [/\bserde_json::(?:to_value|from_value|from_str|to_string)\b/gu],
    target: 40,
    ceiling: 142,
  },
  {
    id: "mac_notify_sprawl",
    side: "producer",
    description: "Scattered cx.notify() calls in apps/mac/src/shell",
    roots: ["apps/mac/src/shell"],
    exts: [".rs"],
    patterns: [/\bcx\.notify\s*\(\s*\)/gu],
    target: 40,
    ceiling: 75,
  },
  {
    id: "server_slice_str_to_value",
    side: "producer",
    description: "In-process Bridge parsing StateFeed JSON string back into serde_json::Value",
    roots: ["crates/server/src/gateway/bridge"],
    exts: [".rs"],
    patterns: [/serde_json::from_str::<Value>\s*\(\s*json\s*\)/gu],
    target: 0,
    ceiling: 0,
  },
];

function isTestFile(relPath: string): boolean {
  return (
    relPath.includes(".test.") ||
    relPath.includes(".story.") ||
    relPath.endsWith("/tests.rs") ||
    relPath.endsWith("_tests.rs") ||
    relPath.includes("/fake/") ||
    relPath.endsWith("/fake.rs")
  );
}

function walkFiles(relRoot: string, exts: readonly string[]): string[] {
  const absRoot = resolve(ROOT, relRoot);
  const out: string[] = [];
  const visit = (dir: string) => {
    let entries;
    try {
      entries = readdirSync(dir, { withFileTypes: true });
    } catch {
      return;
    }
    for (const entry of entries) {
      if (entry.isDirectory()) {
        if (!SKIP_DIRS.has(entry.name)) visit(join(dir, entry.name));
        continue;
      }
      if (!entry.isFile()) continue;
      if (!exts.some((ext) => entry.name.endsWith(ext))) continue;
      const full = join(dir, entry.name);
      const rel = relative(ROOT, full).replaceAll("\\", "/");
      if (!isTestFile(rel)) out.push(rel);
    }
  };
  visit(absRoot);
  return out.toSorted();
}

function stripRustTests(source: string): string {
  const idx = source.indexOf("#[cfg(test)]");
  return idx >= 0 ? source.slice(0, idx) : source;
}

function scanMetric(spec: MetricSpec): MetricResult {
  const fileSet = new Set<string>();
  const excludes = spec.excludePrefixes ?? [];
  for (const r of spec.roots) {
    for (const f of walkFiles(r, spec.exts)) {
      if (excludes.some((p) => f.startsWith(p))) continue;
      fileSet.add(f);
    }
  }
  const hits: MetricHit[] = [];
  let total = 0;
  for (const rel of fileSet) {
    let content = readFileSync(resolve(ROOT, rel), "utf8");
    if (rel.endsWith(".rs")) content = stripRustTests(content);
    let count = 0;
    for (const pattern of spec.patterns) {
      pattern.lastIndex = 0;
      const matches = content.match(pattern);
      if (matches !== null) count += matches.length;
    }
    if (count > 0) {
      total += count;
      hits.push({ file: rel, count });
    }
  }
  const sortedHits = hits.toSorted((a, b) => (b.count !== a.count ? b.count - a.count : a.file.localeCompare(b.file)));
  return {
    id: spec.id,
    side: spec.side,
    description: spec.description,
    count: total,
    target: spec.target,
    ceiling: spec.ceiling,
    ok: total <= spec.ceiling,
    converged: total <= spec.target,
    topOffenders: sortedHits.slice(0, 5),
  };
}

const args = new Set(process.argv.slice(2));
const jsonMode = args.has("--json");
const checkMode = args.has("--check");

const results = METRICS.map(scanMetric);

if (jsonMode) {
  console.log(JSON.stringify({ generatedAt: new Date().toISOString(), metrics: results }, null, 2));
} else {
  const printSide = (side: "consumer" | "producer", title: string) => {
    console.log(`\n=== ${title} ===`);
    console.log(`${"Metric".padEnd(30)} ${"Count".padStart(7)} ${"Target".padStart(7)} ${"Ceil".padStart(7)}  Status`);
    console.log("-".repeat(66));
    for (const r of results.filter((m) => m.side === side)) {
      const badge = r.converged ? "CONVERGED" : r.ok ? "RATCHET_OK" : "EXCEEDED!";
      console.log(`${r.id.padEnd(30)} ${String(r.count).padStart(7)} ${String(r.target).padStart(7)} ${String(r.ceiling).padStart(7)}  ${badge}`);
    }
  };
  printSide("consumer", "CONSUMER CONVERGENCE (apps/mac/ui)");
  printSide("producer", "PRODUCER CONVERGENCE (Rust host + server + v/gpui)");
  const convergedCount = results.filter((r) => r.converged).length;
  const okCount = results.filter((r) => r.ok).length;
  console.log(`\nSummary: ${convergedCount}/${results.length} converged to target, ${okCount}/${results.length} within ratchet ceiling.`);
}

if (checkMode && results.some((r) => !r.ok)) {
  const failed = results.filter((r) => !r.ok);
  console.error(`\ndata-convergence check FAILED (${failed.length} metrics exceeded ceiling):`);
  for (const f of failed) {
    console.error(`  - ${f.id}: ${f.count} > ${f.ceiling} (top: ${f.topOffenders.map((o) => `${o.file}:${o.count}`).join(", ")})`);
  }
  process.exit(1);
}
