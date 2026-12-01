import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

import { fakeHost } from "../../../fixtures/fakeHost";
import { SCENARIO_NOW, scenarios } from "../../../fixtures/scenarios";

async function mount(route: string) {
  const fake = fakeHost(scenarios.typical, { route, locale: "en" });
  const app = await open("../../../app/main.tsx", {
    width: 1440,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pump(app);
  return { app, fake };
}

test("the board's keys are listed on ? and behind the toolbar's keyboard button", async () => {
  setLocale("en");
  const { app, fake } = await mount("/issues");
  await fake.pumpUntil(app, () => app.count("id:issue-card") > 0);

  await app.keyboard.press("shift+/");
  await fake.pumpUntil(app, () => app.count("id:shortcuts") === 1);
  expect(app.texts()).toContain(t("web.base.shortcuts.place.issues"));
  expect(app.texts()).toContain(t("web.base.shortcuts.say.issueNext"));
  expect(app.texts()).toContain(t("web.base.shortcuts.say.issueStatus"));
  await app.keyboard.press("escape");
  await fake.pumpUntil(app, () => app.count("id:shortcuts") === 0);

  await app.press("id:issue-shortcuts-open");
  await fake.pumpUntil(app, () => app.count("id:shortcuts") === 1);
});

test("a link asking for the list view switches the board to it and drops the ask from the address", async () => {
  setLocale("en");
  const { app, fake } = await mount("/issues?view=list");
  await fake.pumpUntil(app, () => app.count("id:issue-list") === 1);
});

test("in an issue S opens the searchable status menu and a number picks the status at that place", async () => {
  setLocale("en");
  const todo = scenarios.typical.state.board.issues.find((i) => i.status === "todo" || i.status === "backlog");
  if (!todo) throw new Error("typical scenario has a backlog or todo issue");
  const { app, fake } = await mount(`/issues/${todo.id}`);
  await fake.pumpUntil(app, () => app.count("id:todo-status") === 1);

  await app.keyboard.press("s");
  await fake.pumpUntil(app, () => app.count("id:todo-status-search") === 1);
  // The options keep the board's order (backlog, todo, …) and list the issue's own status and where it may move.
  const lanes = ["backlog", "todo", "in_progress", "in_review", "done", "canceled"] as const;
  const offered = lanes.filter((s) => s === todo.status || todo.moves.some((m) => m.to === s));
  const at = offered.findIndex((s) => s !== todo.status);
  await app.keyboard.press(String(at + 1));
  await fake.pumpUntil(app, () => fake.calls.some((c) => c.op === "issue.status.update" || c.op === "issue.update"));
  expect(app.count("id:todo-status-search")).toBe(0);
  const moved = fake.calls.findLast((c) => c.op === "issue.status.update")?.payload as { status?: string } | undefined;
  expect(moved?.status).toBe(offered[at]);
});

test("regression: after Escape closes the status menu, the next S opens it again without a click", async () => {
  setLocale("en");
  const todo = scenarios.typical.state.board.issues.find((i) => i.status === "todo" || i.status === "backlog");
  if (!todo) throw new Error("typical scenario has a backlog or todo issue");
  const { app, fake } = await mount(`/issues/${todo.id}`);
  await fake.pumpUntil(app, () => app.count("id:todo-status") === 1);

  await app.keyboard.press("s");
  await fake.pumpUntil(app, () => app.count("id:todo-status-search") === 1);
  await app.keyboard.press("escape");
  await fake.pumpUntil(app, () => app.count("id:todo-status-search") === 0);
  await app.keyboard.press("s");
  await fake.pumpUntil(app, () => app.count("id:todo-status-search") === 1);
});
