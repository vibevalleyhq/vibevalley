import { spawnSync } from "node:child_process";
import { copyFileSync, mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";

import { expect, test } from "vite-plus/test";

const ACCEPTANCE_SECTIONS = "## 什么时候用\n\n## 准备\n\n## 步骤\n\n## 证据\n\n## 出错时\n\n## 收拾\n";

function baseFiles(): Record<string, string> {
  return {
    ".agents/skills/README.md": "| [vv-acceptance](.agents/skills/vv-acceptance/SKILL.md) |\n",
    ".agents/skills/vv-acceptance/SKILL.md": `---\nname: vv-acceptance\ndescription: Short acceptance description.\n---\n\n${ACCEPTANCE_SECTIONS}`,
  };
}

function checkSkills(files: Record<string, string>) {
  const root = mkdtempSync(join(tmpdir(), "vibevalley-skills-"));
  try {
    mkdirSync(join(root, "scripts", "docs"), { recursive: true });
    mkdirSync(join(root, ".claude"), { recursive: true });
    const script = join(root, "scripts", "docs", "skills.ts");
    copyFileSync(join(import.meta.dirname, "skills.ts"), script);
    for (const [file, text] of Object.entries(files)) {
      const path = join(root, file);
      mkdirSync(dirname(path), { recursive: true });
      writeFileSync(path, text);
    }
    symlinkSync("../.agents/skills", join(root, ".claude", "skills"));
    return spawnSync(process.execPath, [script], { cwd: root, encoding: "utf8" });
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

test("compact valid skill tree passes all budget and structure checks", () => {
  const result = checkSkills(baseFiles());
  expect(result.error).toBeUndefined();
  expect(result.status).toBe(0);
  expect(result.stderr).toBe("");
});

test("skill description exceeding 300 bytes fails the check", () => {
  const files = baseFiles();
  files[".agents/skills/vv-acceptance/SKILL.md"] = `---\nname: vv-acceptance\ndescription: ${"描".repeat(105)}\n---\n\n${ACCEPTANCE_SECTIONS}`;
  const result = checkSkills(files);
  expect(result.status).toBe(1);
  expect(result.stderr).toContain("exceeds 300-byte L1 description ceiling");
  expect(result.stderr).toContain("Fix:");
});

test("SKILL.md exceeding 5000 bytes fails the check", () => {
  const files = baseFiles();
  files[".agents/skills/vv-acceptance/SKILL.md"] = `---\nname: vv-acceptance\ndescription: Short.\n---\n\n${ACCEPTANCE_SECTIONS}\n${"字".repeat(1700)}\n`;
  const result = checkSkills(files);
  expect(result.status).toBe(1);
  expect(result.stderr).toContain("exceeds 5000-byte L2 skill ceiling");
  expect(result.stderr).toContain("Fix:");
});

test("skill reference exceeding 6000 bytes fails the check", () => {
  const files = baseFiles();
  files[".agents/skills/vv-acceptance/SKILL.md"] =
    `---\nname: vv-acceptance\ndescription: Short.\n---\n\n## 什么时候用\n\n| a | [app.md](.agents/skills/vv-acceptance/references/app.md) |\n\n## 准备\n\n## 步骤\n\n## 证据\n\n## 出错时\n\n## 收拾\n`;
  files[".agents/skills/vv-acceptance/references/app.md"] = `${ACCEPTANCE_SECTIONS}\n${"参".repeat(2050)}\n`;
  const result = checkSkills(files);
  expect(result.status).toBe(1);
  expect(result.stderr).toContain("exceeds 6000-byte L2 reference ceiling");
  expect(result.stderr).toContain("Fix:");
});

test("aggregate skill descriptions exceeding 3000 bytes fails the check", () => {
  const files = baseFiles();
  const rows = ["| [vv-acceptance](.agents/skills/vv-acceptance/SKILL.md) |"];
  for (let i = 1; i <= 12; i++) {
    const name = `demo-${i}`;
    rows.push(`| [${name}](.agents/skills/${name}/SKILL.md) |`);
    files[`.agents/skills/${name}/SKILL.md`] = `---\nname: ${name}\ndescription: ${"x".repeat(280)}\n---\n\n# ${name}\n`;
  }
  files[".agents/skills/README.md"] = `${rows.join("\n")}\n`;
  const result = checkSkills(files);
  expect(result.status).toBe(1);
  expect(result.stderr).toContain("exceeds 3000-byte L1 aggregate ceiling");
});

test("aggregate skills directory exceeding 65000 bytes fails the check", () => {
  const files = baseFiles();
  const rows = ["| [vv-acceptance](.agents/skills/vv-acceptance/SKILL.md) |"];
  for (let i = 1; i <= 15; i++) {
    const name = `demo-${i}`;
    rows.push(`| [${name}](.agents/skills/${name}/SKILL.md) |`);
    files[`.agents/skills/${name}/SKILL.md`] = `---\nname: ${name}\ndescription: short\n---\n\n${"a".repeat(4500)}\n`;
  }
  files[".agents/skills/README.md"] = `${rows.join("\n")}\n`;
  const result = checkSkills(files);
  expect(result.status).toBe(1);
  expect(result.stderr).toContain("exceeds 65000-byte L2 aggregate ceiling");
});
