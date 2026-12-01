import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

const SCENARIO_TIME = 1_700_000_200_000;

async function openBench() {
  setLocale("en");
  const app = await open("./collabMarks.story.tsx", {
    width: 1100,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_TIME },
  });
  await app.waitFor("id:doc-presence-badge-agent:frontend");
  return app;
}

test("your own pending suggestion reads as yours; a collaborator's keeps the collab label and author", async () => {
  const app = await openBench();

  const own = "id:doc-block-suggestion-sug-own";
  const peer = "id:doc-block-suggestion-sug-peer";
  expect(app.count(`${own} >> text:${t("web.note.doc.suggestionYours")}`)).toBe(1);
  expect(app.accessibility("id:doc-suggestion-reject-sug-own")?.name).toBe(t("web.note.doc.suggestionWithdraw"));
  expect(app.count(`${own} >> text:${t("web.note.doc.suggestionDiffLabel")}`)).toBe(0);

  expect(app.count(`${peer} >> text:${t("web.note.doc.suggestionDiffLabel")}`)).toBe(1);
  expect(app.count(`${peer} >> text:frontend`)).toBe(1);
  expect(app.accessibility("id:doc-suggestion-reject-sug-peer")?.name).toBe(t("web.note.doc.suggestionReject"));
});

test("suggestion diff runs before → after: red row holds the removed span, green row the added one", async () => {
  const app = await openBench();

  expect(app.count("id:doc-suggestion-del-sug-own >> text:Ship the beta on Friday.")).toBe(1);
  expect(app.count("id:doc-suggestion-add-sug-own >> text:Ship the beta on Monday.")).toBe(1);
  expect(app.layout("id:doc-suggestion-del-sug-own")!.y).toBeLessThan(app.layout("id:doc-suggestion-add-sug-own")!.y);
});

test("a remote caret label sits above the caret and settles into a thin bar after the caret stops moving", async () => {
  const app = await openBench();
  const clock = app.clock;
  if (!clock) throw new Error("caret label idle test requires a manual virtual clock");

  const caret = app.layout("id:doc-presence-caret-agent:frontend")!;
  const label = app.layout("id:doc-presence-badge-agent:frontend")!;
  expect(label.y + label.height).toBeLessThanOrEqual(caret.y);
  expect(Math.abs(label.x - caret.x)).toBeLessThanOrEqual(4);
  expect(app.viewStyle("id:doc-presence-badge-agent:frontend")?.opacity ?? 1).toBeGreaterThan(0.9);

  await clock.fastForward(3_500);
  await app.waitUntil(() => (app.viewStyle("id:doc-presence-badge-agent:frontend")?.opacity ?? 1) < 0.1);
  expect(app.viewStyle("id:doc-presence-badge-bar-agent:frontend")?.opacity ?? 0).toBeGreaterThan(0.9);

  await app.press("id:bench-move-caret");
  await app.waitUntil(() => (app.viewStyle("id:doc-presence-badge-agent:frontend")?.opacity ?? 0) > 0.9);
});

test("regression: a collaborator's name label steps aside while a local slash menu is open", async () => {
  const app = await openBench();
  await app.press("id:doc-block-input-b_peer");
  await app.keyboard.press("end");
  await app.type("id:doc-block-input-b_peer", " /");
  await app.waitFor("id:doc-slash-menu-b_peer");
  await app.waitFor("id:doc-presence-badge-agent:frontend", { state: "gone" });
  expect(app.count("id:doc-presence-caret-agent:frontend")).toBe(1);

  await app.keyboard.press("escape");
  await app.waitFor("id:doc-slash-menu-b_peer", { state: "gone" });
  await app.waitFor("id:doc-presence-badge-agent:frontend");
});
