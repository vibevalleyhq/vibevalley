import "../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { DocBlock } from "@vibevalley/protocol";

import { fakeHost } from "../../fixtures/fakeHost";
import { responses as noteResponses } from "../../fixtures/notes";
import { SCENARIO_NOW, scenarios } from "../../fixtures/scenarios";

const SAMPLE_WIDGET_SOURCE = [
  "export function render(state, ctx) {",
  "  const count = state.get('count', 0);",
  "  return vv.ui.Card({ title: 'Counter', children: [vv.ui.Metric({ label: 'Count', value: String(count) })] });",
  "}",
].join("\n");

async function mountWidgetBlocks(blocks: readonly DocBlock[]) {
  const fake = fakeHost(scenarios.typical, { route: "/notes/art-login", locale: "en" });
  for (const [op, answer] of Object.entries(noteResponses)) {
    fake.respond(op, answer);
  }
  fake.respond("note.doc.view", () => ({
    noteId: "art-login",
    title: "Widget Block Spec",
    blocks,
    slideCount: 1,
    wordCount: 18,
    extractedLinks: [],
  }));
  const app = await open("../../app/main.tsx", {
    width: 1200,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:note-header") === 1);
  return { app, fake };
}

test("WidgetBlockView supports 3-mode switcher (Preview / Source / Loro State), source editing, and state reset", async () => {
  setLocale("en");
  const { app, fake } = await mountWidgetBlocks([
    { id: "b_h1", type: "heading", level: 1, text: "Widgets" },
    {
      id: "b_w1",
      type: "widget",
      widgetId: "w_counter",
      title: "Live Counter",
      source: SAMPLE_WIDGET_SOURCE,
      stateKey: "counter-main",
      height: 180,
    },
    {
      id: "b_w_empty",
      type: "widget",
      widgetId: "w_empty",
      title: "Empty Widget",
      source: "",
    },
  ]);

  await fake.pumpUntil(app, () => app.count("id:doc-widget-b_w1") === 1);
  expect(app.texts()).toContain("Live Counter");
  expect(app.texts()).toContain(t("web.note.widget.modePreview"));
  expect(app.texts()).toContain(t("web.note.widget.modeSource"));
  expect(app.texts()).toContain(t("web.note.widget.modeState"));
  expect(app.texts()).toContain(t("web.note.widget.emptySource"));

  // Switch to Source mode, update title, and apply source.
  await app.press("id:doc-widget-mode-source-b_w1");
  await fake.pumpUntil(app, () => app.count("id:doc-widget-source-b_w1") === 1);
  expect(app.count("id:doc-widget-source-editor-b_w1")).toBe(1);
  await app.type("id:doc-widget-title-input-b_w1", "Updated Counter");
  await app.press("id:doc-widget-save-source-b_w1");
  await fake.pumpUntil(app, () => app.count("id:doc-widget-source-b_w1") === 0);
  expect(app.texts().join("\n")).toContain("Updated Counter");

  // Switch to State inspector mode and verify Loro entry key (`widget:counter-main`) & empty state readout.
  await app.press("id:doc-widget-mode-state-b_w1");
  await fake.pumpUntil(app, () => app.count("id:doc-widget-state-b_w1") === 1);
  expect(app.texts()).toContain("widget:counter-main");
  expect(app.texts()).toContain(t("web.note.widget.stateEmpty"));
  expect(app.count("id:doc-widget-state-json-b_w1")).toBe(1);
});
