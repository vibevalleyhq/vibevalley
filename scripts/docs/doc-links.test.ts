import { execFileSync, spawnSync } from "node:child_process";
import { copyFileSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";

import { expect, test } from "vite-plus/test";

function checkDocs(files: Record<string, string>) {
  const root = mkdtempSync(join(tmpdir(), "vibevalley-doc-links-"));
  try {
    mkdirSync(join(root, "scripts", "docs"), { recursive: true });
    const script = join(root, "scripts", "docs", "doc-links.ts");
    copyFileSync(join(import.meta.dirname, "doc-links.ts"), script);
    for (const [file, text] of Object.entries(files)) {
      const path = join(root, file);
      mkdirSync(dirname(path), { recursive: true });
      writeFileSync(path, text);
    }
    execFileSync("git", ["init", "-q"], { cwd: root });
    execFileSync("git", ["add", "."], { cwd: root });
    return spawnSync(process.execPath, [script], { cwd: root, encoding: "utf8" });
  } finally {
    rmSync(root, { recursive: true, force: true });
  }
}

test("a maintained doc missing from the document map fails the check", () => {
  const result = checkDocs({
    "docs/README.md": "[架构](docs/architecture.md)\n",
    "docs/architecture.md": "# 架构\n",
    "docs/subsystems/notice.md": "# 通知\n",
  });
  expect(result.error).toBeUndefined();
  expect(result.status).toBe(1);
  expect(result.stderr).toContain("docs/subsystems/notice.md");
  expect(result.stderr).toContain("docs/README.md");
});

test("a maintained doc linked with an anchor passes the check", () => {
  const result = checkDocs({
    "docs/README.md": "[写法](docs/subsystems/README.md#一篇怎么写)\n",
    "docs/subsystems/README.md": "# 子系统\n\n## 一篇怎么写\n",
  });
  expect(result.error).toBeUndefined();
  expect(result.status).toBe(0);
  expect(result.stderr).toBe("");
});

test("a command block that runs a script no longer there fails the check", () => {
  const result = checkDocs({
    "docs/README.md": "[开发](docs/development.md)\n",
    "docs/development.md": "# 开发\n\n```bash\nvpx scripts/release/verify-server.ts\nvpx scripts/verify-server.ts\n```\n",
    "scripts/release/verify-server.ts": "",
  });
  expect(result.status).toBe(1);
  expect(result.stderr).toContain("docs/development.md:5: `vpx scripts/verify-server.ts`");
  expect(result.stderr).not.toContain("release/verify-server.ts`");
});

test("AGENTS.md directory tree check catches missing directories and undocumented crates", () => {
  const result = checkDocs({
    "docs/README.md": "",
    "AGENTS.md": "# AGENTS\n\n## 目录\n\n```\ncrates/ghost/   missing\n```\n",
    "crates/real/Cargo.toml": '[package]\nname = "real"\nversion = "0.1.0"\n',
  });
  expect(result.status).toBe(1);
  expect(result.stderr).toContain("`crates/ghost/` does not exist on disk");
  expect(result.stderr).toContain("`crates/real/` exists on disk");
});

test("a backticked repository directory path that does not exist fails the check", () => {
  const result = checkDocs({
    "docs/README.md": "[架构](docs/architecture.md)\n",
    "docs/architecture.md": "# 架构\n\nSee `crates/server/src/gateway/http` and `crates/server/src/transport/http`.\n",
    "crates/server/src/gateway/http/mod.rs": "",
  });
  expect(result.status).toBe(1);
  expect(result.stderr).toContain("docs/architecture.md:3: `crates/server/src/transport/http`");
  expect(result.stderr).not.toContain("gateway/http");
});

test("root AGENTS.md exceeding the 10 KB L1 context ceiling fails the check", () => {
  const padding = "规".repeat(3500);
  const result = checkDocs({
    "docs/README.md": "",
    "AGENTS.md": `# AGENTS\n\n## 目录\n\n\`\`\`\ncrates/real/   real crate\n\`\`\`\n\n${padding}\n`,
    "crates/real/Cargo.toml": '[package]\nname = "real"\nversion = "0.1.0"\n',
  });
  expect(result.status).toBe(1);
  expect(result.stderr).toContain("exceeds 10000-byte L1 context ceiling");
  expect(result.stderr).toContain("Fix:");
});

test("compact root AGENTS.md under the 10 KB ceiling passes the check", () => {
  const result = checkDocs({
    "docs/README.md": "",
    "AGENTS.md": "# AGENTS\n\n## 目录\n\n```\ncrates/real/   real crate\n```\n",
    "crates/real/Cargo.toml": '[package]\nname = "real"\nversion = "0.1.0"\n',
  });
  expect(result.status).toBe(0);
  expect(result.stderr).toBe("");
});

test("subdirectory AGENTS.md exceeding the 5 KB L1.5 ceiling fails the check", () => {
  const padding = "规".repeat(1700);
  const result = checkDocs({
    "docs/README.md": "[规矩](docs/AGENTS.md)\n",
    "docs/AGENTS.md": `# AGENTS\n\n${padding}\n`,
  });
  expect(result.status).toBe(1);
  expect(result.stderr).toContain("exceeds 5000-byte L1.5 directory ceiling");
  expect(result.stderr).toContain("Fix:");
});

test("subsystem doc exceeding 8 KB emits a soft warning without failing", () => {
  const padding = "文".repeat(2800);
  const result = checkDocs({
    "docs/README.md": "[大子系统](docs/subsystems/big.md)\n",
    "docs/subsystems/big.md": `# 大子系统\n\n${padding}\n`,
  });
  expect(result.status).toBe(0);
  expect(result.stderr).toContain("doc budget warn: docs/subsystems/big.md");
  expect(result.stderr).toContain("8000-byte subsystem soft threshold");
});

test("other L3 reference doc exceeding 15 KB emits a soft warning without failing", () => {
  const padding = "文".repeat(5200);
  const result = checkDocs({
    "docs/README.md": "[大规范](docs/style/big.md)\n",
    "docs/style/big.md": `# 大规范\n\n${padding}\n`,
  });
  expect(result.status).toBe(0);
  expect(result.stderr).toContain("doc budget warn: docs/style/big.md");
  expect(result.stderr).toContain("15000-byte L3 soft threshold");
});
