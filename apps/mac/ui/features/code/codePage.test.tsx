import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { HostFileTreeFrame, HostGitPanelFrame, HostRailFrame } from "@vibevalley/protocol";

import { fakeHost } from "../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";
import { filterBranches, filterCommits, flattenChanges, mergeRepoOptions, splitFilePath } from "./model";

function sampleGitFrame(extraChanges = 0): HostGitPanelFrame {
  const changes = [
    { path: "apps/mac/src/diff.rs", code: "M", tone: "modified" },
    { path: "apps/mac/ui/features/code/CodePage.tsx", code: "A", tone: "added" },
    { path: "apps/mac/ui/old_panel.tsx", code: "D", tone: "deleted" },
    ...Array.from({ length: extraChanges }, (_, i) => ({
      path: `crates/core/src/file_${i + 1}.rs`,
      code: "M",
      tone: "modified",
    })),
  ];
  return {
    repo: true,
    branch: "feat/code-page",
    head: "a1b2c3d4",
    upstream: "origin/feat/code-page",
    ahead: 2,
    behind: 1,
    staged: [{ path: "crates/git/src/repo.rs", code: "M", tone: "modified" }],
    changes,
    conflicts: [],
    branches: [
      { name: "feat/code-page", head: true, upstream: "origin/feat/code-page" },
      { name: "main", head: false, upstream: "origin/main" },
    ],
    worktrees: [
      {
        path: "/Users/farmer/code/vibevalley",
        branch: "main",
        main: true,
        locked: false,
        current: false,
        changed: 0,
        conflicts: 0,
        ahead: 0,
        behind: 0,
      },
      {
        path: "/Users/farmer/code/.worktrees/vibevalley-code-page",
        branch: "feat/code-page",
        main: false,
        locked: false,
        current: true,
        changed: changes.length + 1,
        conflicts: 0,
        ahead: 2,
        behind: 1,
      },
    ],
    log: [
      { id: "abc1234567890", short: "abc1234", summary: "Add Code page 3-zone layout", author: "Lucas", time: Math.floor((SCENARIO_NOW - 300_000) / 1000) },
      {
        id: "def9876543210",
        short: "def9876",
        summary: "Enhance DiffView syntax highlight",
        author: "Alice",
        time: Math.floor((SCENARIO_NOW - 7_200_000) / 1000),
      },
    ],
    added: 142,
    removed: 28,
    lastFetchedAt: SCENARIO_NOW - 120_000,
    busy: false,
  };
}

function sampleFilesFrame(): HostFileTreeFrame {
  return {
    root: "/Users/farmer/code/.worktrees/vibevalley-code-page",
    name: "vibevalley-code-page",
    expanded: ["apps"],
    items: [
      {
        id: "apps",
        label: "apps",
        tone: "normal",
        children: [
          { id: "apps/mac/src/diff.rs", label: "diff.rs", tone: "modified" },
          { id: "apps/mac/ui/app/places.ts", label: "places.ts", tone: "normal" },
        ],
      },
      { id: "README.md", label: "README.md", tone: "normal" },
    ],
  };
}

function sampleRailFrame(): HostRailFrame {
  return {
    panel: "git",
    projects: [
      {
        id: 1,
        name: "vibevalley",
        path: "/Users/farmer/code/.worktrees/vibevalley-code-page",
        mainRoot: "/Users/farmer/code/vibevalley",
        initials: "VV",
        active: true,
        attention: false,
        terminals: 1,
        branch: "feat/code-page",
      },
    ],
  };
}

test("code model flattens 150+ changes, filters by status and query, and merges repos", () => {
  const frame = sampleGitFrame(150);
  const all = flattenChanges(frame, "", "all");
  expect(all.length).toBe(154);

  const added = flattenChanges(frame, "", "added");
  expect(added.map((c) => c.path)).toEqual(["apps/mac/ui/features/code/CodePage.tsx"]);

  const staged = flattenChanges(frame, "", "staged");
  expect(staged.map((c) => c.path)).toEqual(["crates/git/src/repo.rs"]);

  const queried = flattenChanges(frame, "file_120", "all");
  expect(queried.map((c) => c.path)).toEqual(["crates/core/src/file_120.rs"]);

  expect(filterCommits(frame.log, "syntax").length).toBe(1);
  expect(filterBranches(frame.branches, "main").map((b) => b.name)).toEqual(["main"]);
  expect(splitFilePath("apps/mac/src/diff.rs")).toEqual({ dir: "apps/mac/src", name: "diff.rs" });

  const merged = mergeRepoOptions(sampleRailFrame().projects, [
    {
      name: "vibevalley",
      path: "/Users/farmer/code/vibevalley",
      git: true,
      external: false,
      last: SCENARIO_NOW,
      maxSessions: 2,
      pullRequest: { available: true, reason: "" },
    },
    {
      name: "other-repo",
      path: "/Users/farmer/code/other-repo",
      git: true,
      external: false,
      last: SCENARIO_NOW,
      maxSessions: 1,
      pullRequest: { available: false, reason: "" },
    },
  ]);
  expect(merged.length).toBe(2);
  expect(merged[0]?.active).toBe(true);
});

test("CodePage renders 4-slot top bar, virtualized 120+ Changes, History commits, Files search, and emits host actions", async () => {
  setLocale("en");
  const fake = fakeHost(scenarios.typical, { route: "/code", globalShell: false });
  fake.respond("host.codeCommitFiles", () => [
    { path: "apps/mac/src/diff.rs", code: "M", tone: "modified" },
    { path: "crates/git/src/repo.rs", code: "M", tone: "modified" },
  ]);
  fake.respond("host.codeSearchFiles", () => [{ id: "apps/mac/src/diff.rs", label: "diff.rs", detail: "apps/mac/src", indices: [0, 1, 2, 3] }]);

  const app = await open("../../app/main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });

  await fake.pumpUntil(app, () => app.count("id:code-page") === 1);
  expect(app.count("id:place-code")).toBe(1);
  expect(app.count("id:place-workspace")).toBe(1);

  // Push git, files, and rail frames into the workbench view
  await app.host.send("frame:rail", { rev: 1, data: sampleRailFrame() });
  await app.host.send("frame:git", { rev: 1, data: sampleGitFrame(120) });
  await app.host.send("frame:files", { rev: 1, data: sampleFilesFrame() });

  await fake.pumpUntil(app, () => app.count("id:code-focused-path") === 1);

  // 4-slot top bar visible with Fetch and Pull buttons
  expect(app.count("id:code-slot-repo")).toBe(1);
  expect(app.count("id:code-slot-worktree")).toBe(1);
  expect(app.count("id:code-slot-branch")).toBe(1);
  expect(app.count("id:code-slot-sync")).toBe(1);
  expect(app.count("id:code-fetch-btn")).toBe(1);
  expect(app.count("id:code-pull-btn")).toBe(1);

  // Trigger Fetch and Pull actions
  await app.press("id:code-fetch-btn");
  await app.press("id:code-pull-btn");
  expect(fake.acts.some((a) => a.type === "fetch_git")).toBe(true);
  expect(fake.acts.some((a) => a.type === "pull_git")).toBe(true);

  // Filter changes to Added only
  await app.press("id:code-filter-added");
  await fake.pumpUntil(app, () => app.count("id:code-change-apps/mac/ui/features/code/CodePage.tsx") === 1);
  await app.press("id:code-change-apps/mac/ui/features/code/CodePage.tsx");

  // Toggle Split mode and View Source
  await app.press("id:code-mode-split");
  await app.press("id:code-toggle-source-btn");
  expect(fake.acts.some((a) => a.type === "code_viewport" && a.mode === "split")).toBe(true);
  expect(fake.acts.some((a) => a.type === "code_viewport" && a.kind === "file")).toBe(true);

  // Switch to History tab and select a commit
  await app.press("id:code-tab-history");
  await fake.pumpUntil(app, () => app.count("id:code-commit-abc1234") === 1);
  await app.press("id:code-commit-abc1234");
  await fake.pumpUntil(app, () => app.count("id:code-commit-file-apps/mac/src/diff.rs") === 1);
  await app.press("id:code-commit-file-apps/mac/src/diff.rs");
  expect(fake.acts.some((a) => a.type === "code_viewport" && a.commit_id === "abc1234567890" && a.path === "apps/mac/src/diff.rs")).toBe(true);

  // Switch to Files tab and open a file
  await app.press("id:code-tab-files");
  await fake.pumpUntil(app, () => app.count("id:code-files-search") === 1);
  await app.type("id:code-files-search", "diff");
  await fake.pumpUntil(app, () => app.count("id:code-search-file-apps/mac/src/diff.rs") === 1);
  await app.press("id:code-search-file-apps/mac/src/diff.rs");
  expect(fake.acts.some((a) => a.type === "code_viewport" && a.kind === "file" && a.path === "apps/mac/src/diff.rs")).toBe(true);
});
