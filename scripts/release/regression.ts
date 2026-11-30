import { execFileSync } from "node:child_process";
import { parseArgs } from "node:util";

import { parseSync } from "vite";

/** A test's name starts with this when it holds a fix in place. */
export const prefix = "regression: ";

/** The body's section that names each regression test the pull request changed, and why. */
export const section = "## Regression";

const testFile = /\.(test|spec)\.tsx?$|\.rs$/u;
const runners = new Set(["it", "test"]);

type Node = { readonly type?: unknown; readonly start?: number; readonly end?: number; readonly [key: string]: unknown };
const nodeOf = (v: unknown): Node => (typeof v === "object" && v !== null ? Object.fromEntries(Object.entries(v)) : {});

/** The test's runner: it(…), test(…), and their members (it.effect, test.skip, it.each(…)(…)). */
function isRunner(callee: Node): boolean {
  if (callee.type === "Identifier") return runners.has(String(callee.name));
  if (callee.type === "MemberExpression") return isRunner(nodeOf(callee.object));
  if (callee.type === "CallExpression") return isRunner(nodeOf(callee.callee));
  return false;
}

function nameOf(arg: Node): string | undefined {
  if (arg.type === "Literal" && typeof arg.value === "string") return arg.value;
  const quasis = Array.isArray(arg.quasis) ? arg.quasis.map(nodeOf) : [];
  if (arg.type === "TemplateLiteral" && quasis.length === 1) return String(nodeOf(quasis[0]?.value).cooked);
  return undefined;
}

/** Balanced `{ ... }` slice starting at `openBrace`, skipping Rust comments and string literals. */
function rustBlockEnd(text: string, openBrace: number): number {
  let depth = 0;
  let i = openBrace;
  while (i < text.length) {
    const ch = text[i];
    const next = text[i + 1];
    if (ch === "/" && next === "/") {
      const nl = text.indexOf("\n", i + 2);
      i = nl < 0 ? text.length : nl + 1;
      continue;
    }
    if (ch === "/" && next === "*") {
      const close = text.indexOf("*/", i + 2);
      i = close < 0 ? text.length : close + 2;
      continue;
    }
    if (ch === '"') {
      i++;
      while (i < text.length && text[i] !== '"') {
        if (text[i] === "\\") i++;
        i++;
      }
      i++;
      continue;
    }
    if (ch === "{") depth++;
    else if (ch === "}") {
      depth--;
      if (depth === 0) return i + 1;
    }
    i++;
  }
  return text.length;
}

function rustRegressionTestsIn(text: string): Map<string, string> {
  const found = new Map<string, string>();
  const re = /#\[(?:\w+::)*test(?:\([^\]]*\))?\]\s*(?:#\[[^\]]*\]\s*)*(?:async\s+)?fn\s+(regression_\w+)\s*\([^)]*\)(?:\s*->\s*[^{]+)?\s*\{/gu;
  let match: RegExpExecArray | null;
  while ((match = re.exec(text)) !== null) {
    const name = match[1]!;
    const openBrace = match.index + match[0].length - 1;
    const end = rustBlockEnd(text, openBrace);
    found.set(name, text.slice(match.index, end));
  }
  return found;
}

/** Each regression test in a file: its name, and its whole call's text (the runner, its options and its body). */
export function regressionTestsIn(path: string, text: string): Map<string, string> {
  if (path.endsWith(".rs")) return rustRegressionTestsIn(text);
  const found = new Map<string, string>();
  const visit = (value: unknown): void => {
    if (Array.isArray(value)) return value.forEach(visit);
    if (typeof value !== "object" || value === null) return;
    const node = nodeOf(value);
    if (node.type === "CallExpression" && isRunner(nodeOf(node.callee))) {
      const [first] = Array.isArray(node.arguments) ? node.arguments.map(nodeOf) : [];
      const name = first ? nameOf(first) : undefined;
      if (name !== undefined && name.startsWith(prefix)) found.set(name, text.slice(node.start, node.end));
    }
    for (const key in node) if (key !== "parent") visit(node[key]);
  };
  visit(parseSync(path, text, { lang: path.endsWith(".tsx") ? "tsx" : "ts" }).program);
  return found;
}

/** The text of the body's Regression section, up to the next heading. */
function sectionOf(body: string): string | undefined {
  const lines = body.split(/\r?\n/u);
  const at = lines.findIndex((l) => l.trim() === section);
  if (at < 0) return undefined;
  const end = lines.findIndex((l, i) => i > at && l.startsWith("## "));
  return lines.slice(at + 1, end < 0 ? undefined : end).join("\n");
}

/**
 * How a regression test holds its fix: each kind of check it makes, counted (in TS the matcher, `toBe`, `not.toThrow`;
 * in Rust the macro, `assert_eq!`), and whether it runs at all. Renaming what goes into a check keeps it; dropping a
 * check, or loosening its matcher (`toBe` to `toBeDefined`), does not.
 */
export interface Strength {
  readonly checks: ReadonlyMap<string, number>;
  readonly skipped: boolean;
}

const tsCheck = /\.((?:not\.)?(?:to[A-Z]\w*|rejects|resolves))\b|\b(assert(?:\.\w+)?)\s*\(/gu;
const rustCheck = /\b((?:debug_)?assert(?:_eq|_ne|_matches)?)!\s*[([]/gu;

/** The strength of one test's text (`regressionTestsIn` gives it). */
export function strengthOf(call: string): Strength {
  const rust = /^\s*#\[/u.test(call);
  const checks = new Map<string, number>();
  for (const m of call.matchAll(rust ? rustCheck : tsCheck)) {
    const kind = m[1] ?? m[2] ?? "";
    checks.set(kind, (checks.get(kind) ?? 0) + 1);
  }
  return {
    checks,
    skipped: rust ? /#\[ignore\b/u.test(call) : /^\s*(?:it|test)(?:\.\w+)*\.(?:skip|todo)\b/u.test(call),
  };
}

/** What a test lost between two versions: the checks it makes fewer of, or that it stopped running. */
function lostOf(was: Strength, is: Strength): string | undefined {
  if (is.skipped && !was.skipped) return "no longer runs";
  const fewer = [...was.checks].filter(([kind, n]) => (is.checks.get(kind) ?? 0) < n).map(([kind, n]) => `${kind} ${n}→${is.checks.get(kind) ?? 0}`);
  return fewer.length > 0 ? `checks less (${fewer.join(", ")})` : undefined;
}

/** What is wrong with a pull request's regression tests (empty when nothing). */
export function regressionProblems(a: {
  readonly before: ReadonlyMap<string, string>;
  readonly after: ReadonlyMap<string, string>;
  readonly branch: string;
  readonly body: string;
}): string[] {
  // Only what can let a fixed bug back counts: a test gone, one that no longer runs, or one asserting less. Edits that
  // keep every assertion (a renamed import, a new field, a fixture's new shape) pass without a word in the body.
  const weakened = [...a.before].flatMap(([name, call]) => {
    const now = a.after.get(name);
    if (now === undefined) return [`"${name}" is gone`];
    const lost = lostOf(strengthOf(call), strengthOf(now));
    return lost === undefined ? [] : [`"${name}" ${lost}`];
  });
  const added = [...a.after.keys()].filter((name) => !a.before.has(name));
  const said = sectionOf(a.body);
  const problems: string[] = [];
  const unsaid = weakened.filter((what) => said === undefined || !said.includes(what.slice(1, what.indexOf('"', 1))));
  if (unsaid.length > 0)
    problems.push(
      `this pull request weakens regression tests: ${unsaid.join("; ")}. A regression test holds a fix in place, and weakening it lets the bug back. ` +
        `Fix: put the assertions back and change the code instead; if the behaviour it holds changed on purpose (or the test moved under a new name), add a "${section}" section to the body naming each test and why. ` +
        "See docs/development.md",
    );
  if (a.branch.startsWith("fix/") && added.length === 0 && said === undefined)
    problems.push(
      `a fix/ branch adds no test named "${prefix}…", so nothing stops the bug coming back. ` +
        `Fix: add one that fails before the fix and passes after it, named "${prefix}<what stays fixed>"; if no test can hold it (a look checked by a screenshot, packaging, an outside service), add a "${section}" section saying why. ` +
        "See docs/development.md",
    );
  return problems;
}

/** The pull request's body as it is now: a body edited after the run started counts on a re-run. */
function currentBody(fallback: string): string {
  const pr = process.env["PR_NUMBER"];
  const repo = process.env["GITHUB_REPOSITORY"];
  if (pr === undefined || pr === "" || repo === undefined) return fallback;
  try {
    return execFileSync("gh", ["api", `repos/${repo}/pulls/${pr}`, "--jq", '.body // ""'], { encoding: "utf8" });
  } catch {
    return fallback;
  }
}

/** The regression tests in the test files a diff touched, read at one revision. */
function testsAt(rev: string, paths: readonly string[]): Map<string, string> {
  const all = new Map<string, string>();
  for (const path of paths) {
    let text: string;
    try {
      text = execFileSync("git", ["show", `${rev}:${path}`], { encoding: "utf8", maxBuffer: 64 << 20, stdio: ["ignore", "pipe", "ignore"] });
    } catch {
      // Not there at this revision: added or deleted by the pull request.
      continue;
    }
    for (const [name, call] of regressionTestsIn(path, text)) all.set(name, call);
  }
  return all;
}

if (import.meta.main) {
  const { values } = parseArgs({ options: { base: { type: "string" }, branch: { type: "string" }, body: { type: "string" } } });
  if (values.base === undefined || values.branch === undefined || values.body === undefined)
    throw new Error("usage: regression.ts --base <commit> --branch <name> --body <text>");
  const paths = execFileSync("git", ["diff", "--name-only", values.base, "HEAD"], { encoding: "utf8" })
    .split("\n")
    .filter((p) => testFile.test(p));
  const problems = regressionProblems({
    before: testsAt(values.base, paths),
    after: testsAt("HEAD", paths),
    branch: values.branch,
    body: currentBody(values.body),
  });
  for (const p of problems) console.error("regression: " + p);
  if (problems.length > 0) process.exit(1);
}
