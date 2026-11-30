import { expect, it } from "vite-plus/test";

import { codecImportsIn, generatedTypeNames, judge, mirrorsIn } from "./ssot.ts";

it("the repository holds every Rust-first contract rule within its budget", () => {
  const failing = judge()
    .filter((v) => !v.ok)
    .map((v) => `${v.id}: ${v.count} > ${v.budget}\n${v.hits.map((h) => `  ${h.file}:${h.line} ${h.text}`).join("\n")}\n  fix: ${v.fix}`);
  expect(failing).toEqual([]);
});

it("finds hand mirrors of generated types but not imports, aliases of other names or uses", () => {
  const generated = new Set(["Issue", "QrMatrix"]);
  const file = (text: string) => [{ path: "apps/mac/ui/x.ts", text }];
  expect(mirrorsIn(file("export interface QrMatrix {\n  size: number;\n}"), generated)).toHaveLength(1);
  expect(mirrorsIn(file("type Issue = { id: string };\nconst Issue = z.object({});"), generated)).toHaveLength(2);
  expect(mirrorsIn(file('import type { Issue } from "@vibevalley/protocol";\ntype Card = Issue["checks"];'), generated)).toEqual([]);
  expect(generatedTypeNames().has("Issue")).toBe(true);
});

it("counts generated codec imports in pages, leaving the id minters alone", () => {
  const file = (text: string) => [{ path: "apps/mac/ui/x.ts", text }];
  expect(codecImportsIn(file('import { issueId, noteId } from "@vibevalley/protocol/schema";'))).toEqual([]);
  expect(codecImportsIn(file('import { IssueStatus, noteId } from "@vibevalley/protocol/schema";'))[0]?.text).toBe("imports IssueStatus");
});
