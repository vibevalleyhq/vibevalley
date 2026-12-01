import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";

test("CompareReviewer starts at the first pending row, switches modes and groups, and writes verdicts, evidence and findings by key", async () => {
  setLocale("en");
  const app = await open("./compareReview.story.tsx", { width: 1280, height: 860, colorScheme: "light", platform: "macos" });
  await app.waitFor("id:base-cell-compare-r2-c_compare");
  expect(app.texts()).toContain("+1");

  // A focused gallery card shows the before while Space is held.
  expect(app.count("id:base-gallery-compare-before-r2")).toBe(0);
  for (let i = 0; i < 6 && !app.shows("id:base-gallery-compare-focus-r2 >> :focus"); i++) await app.keyboard.press("tab");
  await app.keyboard.press("space");
  await app.waitFor("id:base-gallery-compare-before-r2");
  await app.wait(700);
  await app.waitFor("id:base-gallery-compare-before-r2", { state: "gone" });

  await app.press("id:bench-open");
  await app.waitFor("id:compare-reviewer");
  // Rows without shots are skipped; r1 passed already, so review starts at r2.
  expect(app.texts()).toContain("Dark borders");
  expect(app.texts()).toContain("2 / 2");
  expect(app.count("id:compare-review-side")).toBe(1);
  expect(app.count("id:compare-review-groups")).toBe(1);

  await app.press("id:compare-review-group-Dark");
  await app.keyboard.press("2");
  await app.waitFor("id:compare-review-slider");
  await app.keyboard.press("3");
  await app.waitFor("id:compare-review-toggle");
  await app.keyboard.press("4");
  await app.waitFor("id:compare-review-diff");

  await app.keyboard.press("p");
  await app.waitFor("text:set:r2:c_result=pass");

  await app.keyboard.press("n");
  await app.waitFor("id:compare-review-input");
  await app.type("id:compare-review-input", "checked in dark mode");
  await app.press("id:compare-review-input-save");
  await app.waitFor("text:set:r2:c_proof=checked in dark mode");

  // A draws a box on the after shot; the box becomes a 走查发现 row that the annotation points at.
  await app.keyboard.press("a");
  await app.waitFor("id:compare-review-annotate");
  await app.drag("id:media-annot-draw-layer-compare-review", { x: 120, y: 80 });
  await app.waitFor("id:compare-review-input");
  await app.type("id:compare-review-input", "Border too faint");
  await app.press("id:compare-review-input-save");
  await app.waitFor("text:add:Border too faint:compare");
  expect(app.texts().some((s) => s.startsWith("rows:") && s.includes(",f_"))).toBe(true);
  expect(app.texts()).toContain("linked:2");

  await app.keyboard.press("left");
  await app.waitFor("text:Card spacing");
  await app.keyboard.press("f");
  await app.waitFor("text:set:r1:c_result=fail");

  await app.keyboard.press("escape");
  await app.waitFor("id:compare-reviewer", { state: "gone" });
});
