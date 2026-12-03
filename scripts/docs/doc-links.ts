import { execFileSync } from "node:child_process";
import { existsSync, lstatSync, readdirSync, readFileSync, realpathSync } from "node:fs";
import { dirname, relative, resolve } from "node:path";

const root = resolve(import.meta.dirname, "../..");

/** Hard UTF-8 byte ceiling on root `AGENTS.md` to prevent L1 always-on context bloat. */
const AGENTS_MD_MAX_BYTES = 10_000;
/** Hard UTF-8 byte ceiling on subdirectory `AGENTS.md` files (L1.5 directory rules). */
const SUBDIR_AGENTS_MD_MAX_BYTES = 5_000;
/** Soft UTF-8 byte warning threshold on `docs/subsystems/*.md` (advisory only). */
const SUBSYSTEM_DOC_WARN_BYTES = 8_000;
/** Soft UTF-8 byte warning threshold on other L3 deep reference docs (advisory only). */
const L3_DOC_WARN_BYTES = 15_000;

const LINK = /\]\(([^)\s]+)\)/gu;

/** A path with a folder and a source file's extension; files in the user's home (`orchestrator/orchestrator.jsonl`) have none of these. */
const CODE_PATH = /`((?:\.\.?\/)*[\w-][\w.-]*\/[\w./-]+\.(?:ts|tsx|css|swift|sql|json|yaml|sh|py|gz|rs|toml))`/gu;

/** A repository-rooted file or directory path in inline code (`crates/server/src/gateway/http`). */
const REPO_PATH = /`((?:crates|apps|packages|scripts|xtask|docs|\.agents)\/[\w./-]+)`/gu;
const BUILD_DIR_PATH = /\/(?:build|build-shell|dist|node_modules)\/?$/u;

/** A script a command block runs (`vpx scripts/release/verify-server.ts …`): from the root, or from inside a package. */
const RUN_PATH = /\bvpx\s+((?:[\w-][\w.-]*\/)+[\w.-]+\.ts)\b/gu;

/** Tracked and new files: a path may be written from the repository root or from inside a package (`src/infra/db.ts`). */
const repoFiles = execFileSync("git", ["ls-files", "--cached", "--others", "--exclude-standard"], { cwd: root, encoding: "utf8" }).split("\n");
const inRepo = (path: string) => repoFiles.some((f) => (f === path || f.endsWith(`/${path}`)) && existsSync(resolve(root, f)));

/** Every tracked Markdown file except symlinks (.claude/skills points into .agents/skills). */
const files = execFileSync("git", ["ls-files", "--cached", "--others", "--exclude-standard", "*.md"], { cwd: root, encoding: "utf8" })
  .split("\n")
  .filter((f) => f !== "" && existsSync(resolve(root, f)) && !lstatSync(resolve(root, f)).isSymbolicLink())
  .toSorted();
function indexCoverageErrors(documents: ReadonlyMap<string, string>): string[] {
  const index = documents.get("docs/README.md");
  if (index === undefined) return ["docs/README.md: missing document map"];
  const linked = new Set([...index.matchAll(LINK)].map((match) => decodeURIComponent((match[1] ?? "").split("#")[0] ?? "")));
  return [...documents.keys()]
    .filter((file) => file !== "docs/README.md" && !linked.has(file))
    .toSorted()
    .map((file) => `${file}: missing from docs/README.md`);
}

const broken: string[] = [];
for (const file of files) {
  let fenced = false;
  for (const [i, line] of readFileSync(resolve(root, file), "utf8").split("\n").entries()) {
    if (line.startsWith("```")) fenced = !fenced;
    if (fenced) {
      // A command block is copied and run as it is: a script it names that moved fails whoever runs it.
      for (const match of line.matchAll(RUN_PATH)) {
        const path = match[1] ?? "";
        if (!inRepo(path)) broken.push(`${file}:${i + 1}: \`vpx ${path}\` runs a script that is not in the repository`);
      }
      continue;
    }
    // Links inside `inline code` are examples, not links.
    for (const match of line.replace(/`[^`]*`/gu, "").matchAll(LINK)) {
      const target = match[1] ?? "";
      if (/^[a-z]+:/u.test(target) || target.startsWith("#")) continue;
      const path = decodeURIComponent(target.split("#")[0] ?? "");
      // One spelling per target, whatever file links to it: a moved file is found with one search. A leading slash reads
      // as an absolute path on disk to agents and tools.
      if (/^(\.\.?\/|\/)/u.test(path)) {
        broken.push(`${file}:${i + 1}: ${target} (write it from the repository root: ${relative(root, resolve(dirname(resolve(root, file)), path))})`);
        continue;
      }
      const full = resolve(root, path);
      if (!existsSync(full)) broken.push(`${file}:${i + 1}: ${target}`);
      // macOS and Windows find a file whatever the case; Linux and git do not. agents.md is not AGENTS.md.
      else if (realpathSync.native(full) !== realpathSync(full)) broken.push(`${file}:${i + 1}: ${target} (the file is ${realpathSync.native(full)})`);
    }
    // Note primitive guides and agent/orchestrator skills describe virtual per-note directory paths (`structure/*.json`).
    if (file.startsWith("crates/server/assets/note/types/")) continue;
    for (const match of line.matchAll(CODE_PATH)) {
      const path = match[1] ?? "";
      if (file.startsWith("crates/server/assets/") && path.startsWith("structure/")) continue;
      if (!inRepo(path.replace(/^(\.\.?\/)+/u, "")) && !existsSync(resolve(dirname(resolve(root, file)), path)))
        broken.push(`${file}:${i + 1}: \`${path}\` is not in the repository`);
    }
    for (const match of line.matchAll(REPO_PATH)) {
      const raw = match[1] ?? "";
      const path = raw.replace(/\/+$/u, "");
      if (BUILD_DIR_PATH.test(raw)) continue;
      if (!existsSync(resolve(root, path))) {
        broken.push(`${file}:${i + 1}: \`${raw}\` is not in the repository`);
      }
    }
  }
}
function agentsDirectoryTreeErrors(): string[] {
  const errors: string[] = [];
  const agentsPath = resolve(root, "AGENTS.md");
  if (!existsSync(agentsPath)) {
    const hasWorkspaceRootDirs = ["crates", "apps", "packages"].some((p) => existsSync(resolve(root, p)));
    return hasWorkspaceRootDirs ? ["AGENTS.md: missing file"] : [];
  }
  const text = readFileSync(agentsPath, "utf8");
  const bytes = Buffer.byteLength(text, "utf8");
  if (bytes > AGENTS_MD_MAX_BYTES) {
    errors.push(
      `AGENTS.md: ${bytes} bytes exceeds ${AGENTS_MD_MAX_BYTES}-byte L1 context ceiling. Fix: do not trim words around the limit — read the whole file and rewrite via vv-docs, sinking directory details into crates/AGENTS.md, apps/AGENTS.md, or docs/, and deleting rules already enforced by static checks. See docs/AGENTS.md`,
    );
  }
  const match = /^## 目录\s*\n+```[^\n]*\n([\s\S]*?)\n```/mu.exec(text);
  if (!match?.[1]) return ["AGENTS.md: missing fenced directory tree under `## 目录`"];

  const documented = new Set<string>();
  for (const rawLine of match[1].split("\n")) {
    if (rawLine === "" || /^\s/u.test(rawLine)) continue;
    const head = rawLine.split(/\s{2,}/u)[0]?.trim() ?? "";
    if (head === "") continue;
    if (head.includes("·")) {
      const [firstRaw, ...rest] = head.split("·").map((s) => s.trim());
      if (firstRaw) {
        const cleanFirst = firstRaw.replace(/\/+$/u, "");
        documented.add(cleanFirst);
        const parentDir = cleanFirst.includes("/") ? cleanFirst.slice(0, cleanFirst.lastIndexOf("/") + 1) : "";
        for (const extra of rest) {
          const cleanExtra = `${parentDir}${extra.replace(/\/+$/u, "")}`;
          if (cleanExtra !== "") documented.add(cleanExtra);
        }
      }
    } else {
      documented.add(head.replace(/\/+$/u, ""));
    }
  }

  for (const relPath of documented) {
    const absPath = resolve(root, relPath);
    if (!existsSync(absPath) || !lstatSync(absPath).isDirectory()) {
      errors.push(`AGENTS.md: directory entry \`${relPath}/\` does not exist on disk`);
    }
  }

  for (const parent of ["crates", "apps", "packages"]) {
    const parentAbs = resolve(root, parent);
    if (!existsSync(parentAbs)) continue;
    for (const entry of readdirSync(parentAbs, { withFileTypes: true })) {
      if (!entry.isDirectory()) continue;
      const rel = `${parent}/${entry.name}`;
      const abs = resolve(root, rel);
      const isPkg = existsSync(resolve(abs, "Cargo.toml")) || existsSync(resolve(abs, "package.json"));
      if (isPkg && !documented.has(rel)) {
        errors.push(`AGENTS.md: workspace directory \`${rel}/\` exists on disk (has Cargo.toml/package.json) but is missing from \`## 目录\``);
      }
    }
  }
  if (existsSync(resolve(root, "xtask/Cargo.toml")) && !documented.has("xtask")) {
    errors.push("AGENTS.md: workspace directory `xtask/` exists on disk but is missing from `## 目录`");
  }

  return errors;
}

function docBudgetCheck(trackedFiles: readonly string[]): { errors: string[]; warnings: string[] } {
  const errors: string[] = [];
  const warnings: string[] = [];
  for (const file of trackedFiles) {
    const bytes = Buffer.byteLength(readFileSync(resolve(root, file), "utf8"), "utf8");
    if (file.endsWith("/AGENTS.md")) {
      if (bytes > SUBDIR_AGENTS_MD_MAX_BYTES) {
        errors.push(
          `${file}: ${bytes} bytes exceeds ${SUBDIR_AGENTS_MD_MAX_BYTES}-byte L1.5 directory ceiling. Fix: do not trim words around the limit — read the whole file and rewrite via vv-docs, removing machine-checked rules. See docs/AGENTS.md`,
        );
      }
    } else if (file.startsWith("docs/subsystems/") && bytes > SUBSYSTEM_DOC_WARN_BYTES) {
      warnings.push(
        `doc budget warn: ${file} is ${bytes} bytes (> ${SUBSYSTEM_DOC_WARN_BYTES}-byte subsystem soft threshold; consider whole-doc rewrite via vv-docs)`,
      );
    } else if (
      file.startsWith("docs/") &&
      file !== "docs/README.md" &&
      !file.startsWith("docs/subsystems/") &&
      !file.startsWith("docs/reference/") &&
      !file.startsWith("docs/upstream/") &&
      bytes > L3_DOC_WARN_BYTES
    ) {
      warnings.push(`doc budget warn: ${file} is ${bytes} bytes (> ${L3_DOC_WARN_BYTES}-byte L3 soft threshold; consider whole-doc rewrite via vv-docs)`);
    }
  }
  return { errors, warnings };
}

const documents = new Map<string, string>(files.filter((file) => file.startsWith("docs/")).map((file) => [file, readFileSync(resolve(root, file), "utf8")]));
broken.push(...indexCoverageErrors(documents));
broken.push(...agentsDirectoryTreeErrors());
const budget = docBudgetCheck(files);
broken.push(...budget.errors);
for (const w of budget.warnings) console.warn(w);
for (const b of broken) console.error(`doc links: broken ${b}`);
if (broken.length > 0) process.exit(1);
console.log(`doc links: ${files.length} files ok`);
