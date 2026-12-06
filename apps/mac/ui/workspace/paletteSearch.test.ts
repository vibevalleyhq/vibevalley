import "../infra/polyfill";
import { expect, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

import { buildCommandsPaletteEntries, MAX_RECENT, paletteTarget, rememberRecent, type RecentPaletteEntry } from "./paletteSearch";

setLocale("zh");

const baseItems = [
  { id: "nav.issues", label: "前往工单", detail: "/issues", group: "导航" },
  { id: "nav.dashboard.runs", label: "前往运行轨迹", detail: "/dashboard/runs", group: "导航" },
  { id: "issue.new", label: "新建工单…", detail: "/issues/new", group: "工单" },
  { id: "issue.next_reviewable", label: "跳转到下一条待审工单", detail: "reviewable", group: "工单" },
  { id: "cmd-farm", label: "Open farm", detail: "Switch view", group: "Navigation" },
];

const build = (query: string, recent: readonly RecentPaletteEntry[] = []) =>
  buildCommandsPaletteEntries({ baseItems, query, issues: [], notes: [], sessions: [], liveSessions: [], recent });

test("the empty palette lists recent first, then acts, then places, each with its own icon and no raw route", () => {
  const built = build("", [{ id: "issue:iss-7", label: "#7 Fix login", icon: "issues", route: "/issues/iss-7" }]);
  expect(built.items.map((i) => i.id)).toEqual(["recent:issue:iss-7", "issue.new", "issue.next_reviewable", "cmd-farm", "nav.issues", "nav.dashboard.runs"]);
  expect(built.items[0]?.group).toBe(t("web.shell.palette.groups.recent"));

  const recent = built.metaById.get("recent:issue:iss-7");
  expect(recent?.route).toBe("/issues/iss-7");
  expect(paletteTarget("recent:issue:iss-7", recent)).toBe("issue:iss-7");

  expect(built.metaById.get("nav.issues")).toEqual({ icon: "issues" });
  expect(built.metaById.get("nav.dashboard.runs")?.detail).toBeUndefined();
  expect(built.metaById.get("issue.next_reviewable")?.detail).toBeUndefined();
  expect(built.metaById.get("cmd-farm")?.detail).toBe("Switch view");
});

test("a query still matches routes it no longer shows, and leaves recent rows out", () => {
  const built = build("/dashboard/runs", [{ id: "nav.issues", label: "前往工单" }]);
  expect(built.items.map((i) => i.id)).toEqual(["nav.dashboard.runs"]);
});

test("remembering puts an entry first once and keeps the list short", () => {
  let list: readonly RecentPaletteEntry[] = [];
  for (let i = 0; i < MAX_RECENT + 2; i++) list = rememberRecent(list, { id: `note:${i}`, label: `n${i}` });
  list = rememberRecent(list, { id: "note:4", label: "n4" });
  expect(list.map((e) => e.id)).toEqual(["note:4", "note:6", "note:5", "note:3", "note:2"]);
});

test("regression: nav.code exposes diff icon and matches code/diff/git queries", () => {
  const built = buildCommandsPaletteEntries({
    baseItems: [{ id: "nav.code", label: "前往代码", detail: "/code", group: "导航" }],
    query: "diff",
    issues: [],
    notes: [],
    sessions: [],
    liveSessions: [],
  });
  expect(built.items.map((i) => i.id)).toEqual(["nav.code"]);
  expect(built.metaById.get("nav.code")).toEqual({ icon: "diff" });
});
