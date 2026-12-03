import { existsSync, lstatSync, readdirSync, readFileSync, readlinkSync } from "node:fs";
import { resolve } from "node:path";

const root = resolve(import.meta.dirname, "../..");
const dir = resolve(root, ".agents/skills");

const SECTIONS = ["## 什么时候用", "## 准备", "## 步骤", "## 证据", "## 出错时", "## 收拾"];
const ACCEPTANCE = "vv-acceptance";

/** L1 always-on skill description byte ceilings (injected into every turn). */
const SKILL_DESC_MAX_BYTES = 300;
const SKILL_DESC_TOTAL_MAX_BYTES = 3_000;
/** L2 on-demand skill file & aggregate byte ceilings (prevents bloat and file-splitting). */
const SKILL_MD_MAX_BYTES = 5_000;
const SKILL_REF_MAX_BYTES = 6_000;
const SKILLS_TOTAL_MAX_BYTES = 65_000;
const BUDGET_FIX =
  "Fix: read the whole file and rewrite/compact via vv-docs (do not trim words around the limit or split files to dodge caps). See docs/AGENTS.md";

const errors: string[] = [];

const sectioned = (file: string, text: string) => {
  const headings = new Set(text.split("\n").filter((line) => line.startsWith("## ")));
  for (const section of SECTIONS) if (!headings.has(section)) errors.push(`${file}: missing section "${section}"`);
};

const link = resolve(root, ".claude/skills");
if (!existsSync(link) || !lstatSync(link).isSymbolicLink() || readlinkSync(link) !== "../.agents/skills") {
  errors.push(".claude/skills should be a symlink to ../.agents/skills");
}

const skills = readdirSync(dir, { withFileTypes: true })
  .filter((e) => e.isDirectory())
  .map((e) => e.name)
  .toSorted();

let totalDescBytes = 0;
let totalSkillsBytes = 0;

for (const name of skills) {
  const file = `.agents/skills/${name}/SKILL.md`;
  if (!existsSync(resolve(root, file))) {
    errors.push(`${file} is missing`);
    continue;
  }
  const text = readFileSync(resolve(root, file), "utf8");
  const skillBytes = Buffer.byteLength(text, "utf8");
  totalSkillsBytes += skillBytes;
  if (skillBytes > SKILL_MD_MAX_BYTES) {
    errors.push(`${file}: ${skillBytes} bytes exceeds ${SKILL_MD_MAX_BYTES}-byte L2 skill ceiling. ${BUDGET_FIX}`);
  }
  const front = /^---\n([\s\S]*?)\n---\n/u.exec(text)?.[1];
  if (front === undefined) {
    errors.push(`${file}: no frontmatter`);
    continue;
  }
  const field = (key: string) => new RegExp(`^${key}:\\s*(.*)$`, "mu").exec(front)?.[1]?.trim() ?? "";
  if (field("name") !== name) errors.push(`${file}: name should be ${name}, is "${field("name")}"`);
  const desc = field("description");
  if (desc === "") {
    errors.push(`${file}: description is empty`);
  } else {
    const descBytes = Buffer.byteLength(desc, "utf8");
    totalDescBytes += descBytes;
    if (descBytes > SKILL_DESC_MAX_BYTES) {
      errors.push(`${file}: description is ${descBytes} bytes, exceeds ${SKILL_DESC_MAX_BYTES}-byte L1 description ceiling. ${BUDGET_FIX}`);
    }
  }
  for (const loose of readdirSync(resolve(dir, name)).filter((f) => f.endsWith(".md") && f !== "SKILL.md"))
    errors.push(`.agents/skills/${name}/${loose}: what a skill reads besides SKILL.md goes under references/`);

  const references = resolve(dir, name, "references");
  const parts = existsSync(references)
    ? readdirSync(references)
        .filter((f) => f.endsWith(".md"))
        .toSorted()
    : [];
  for (const part of parts) {
    const refFile = `.agents/skills/${name}/references/${part}`;
    const refText = readFileSync(resolve(references, part), "utf8");
    const refBytes = Buffer.byteLength(refText, "utf8");
    totalSkillsBytes += refBytes;
    if (refBytes > SKILL_REF_MAX_BYTES) {
      errors.push(`${refFile}: ${refBytes} bytes exceeds ${SKILL_REF_MAX_BYTES}-byte L2 reference ceiling. ${BUDGET_FIX}`);
    }
    if (name === ACCEPTANCE) sectioned(refFile, refText);
  }

  if (name === ACCEPTANCE) {
    sectioned(file, text);
    // Only the table's rows route: a part linked from prose elsewhere in the entry is not in the table for it.
    const rows = text
      .split("\n")
      .filter((line) => line.startsWith("|"))
      .join("\n");
    const routed = [...rows.matchAll(/\]\(\.agents\/skills\/vv-acceptance\/references\/([\w-]+\.md)\)/gu)].map((m) => m[1] ?? "");
    for (const part of parts) if (!routed.includes(part)) errors.push(`${file} does not route to ${part}`);
    for (const part of routed) if (!parts.includes(part)) errors.push(`${file} routes to ${part}, which is not there`);
  }
}
if (!skills.includes(ACCEPTANCE)) errors.push(`.agents/skills/${ACCEPTANCE} is missing`);

const readme = readFileSync(resolve(dir, "README.md"), "utf8");
totalSkillsBytes += Buffer.byteLength(readme, "utf8");
const listed = [...readme.matchAll(/\]\(\.agents\/skills\/([\w-]+)\/SKILL\.md\)/gu)].map((m) => m[1] ?? "");
for (const name of skills) if (!listed.includes(name)) errors.push(`.agents/skills/README.md does not list ${name}`);
for (const name of listed) if (!skills.includes(name)) errors.push(`.agents/skills/README.md lists ${name}, which has no folder`);

if (totalDescBytes > SKILL_DESC_TOTAL_MAX_BYTES) {
  errors.push(
    `.agents/skills: total skill descriptions ${totalDescBytes} bytes exceeds ${SKILL_DESC_TOTAL_MAX_BYTES}-byte L1 aggregate ceiling. ${BUDGET_FIX}`,
  );
}
if (totalSkillsBytes > SKILLS_TOTAL_MAX_BYTES) {
  errors.push(`.agents/skills: total size ${totalSkillsBytes} bytes exceeds ${SKILLS_TOTAL_MAX_BYTES}-byte L2 aggregate ceiling. ${BUDGET_FIX}`);
}

for (const e of errors) console.error(`skills: ${e}`);
if (errors.length > 0) process.exit(1);
console.log(
  `skills: ${skills.length} skills ok (descriptions ${totalDescBytes}/${SKILL_DESC_TOTAL_MAX_BYTES} B, total ${totalSkillsBytes}/${SKILLS_TOTAL_MAX_BYTES} B)`,
);
