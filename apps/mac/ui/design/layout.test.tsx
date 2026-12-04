import "../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { SCENARIO_NOW } from "../fixtures/scenarios";
import { resolveScrollContentClass } from "./layout";

test("Empty supports 4-state hierarchy, dual-layer microcopy, shortcut caps, secondary action, and 200ms anti-flash gate", async () => {
  const app = await open("./layout.story.tsx", {
    width: 900,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
  });
  const clock = app.clock;
  if (!clock) throw new Error("virtual clock required");

  expect(app.count("id:empty-first-run")).toBe(1);
  expect(app.count("id:empty-filtered")).toBe(1);
  expect(app.count("id:empty-unselected")).toBe(1);
  expect(app.count("id:empty-zero")).toBe(1);
  expect(app.count("id:empty-error")).toBe(1);
  expect(app.texts()).toContain("Start your first note");
  expect(app.texts()).toContain("Draft specs, tables, or diagrams in one place.");
  expect(app.texts()).toContain("⌘N");
  expect(app.texts()).toContain("⌘K");
  expect(app.texts()).toContain("All caught up");

  await app.press("id:empty-primary");
  await app.press("id:empty-secondary");
  expect(app.texts()).toContain("clicks:11");

  // Pending empty state stays hidden during fetch and during the 200ms anti-flash window.
  expect(app.count("id:empty-gated")).toBe(0);
  await app.press("id:settle-pending");
  await clock.fastForward(150);
  expect(app.count("id:empty-gated")).toBe(0);
  await clock.fastForward(60);
  expect(app.count("id:empty-gated")).toBe(1);
  expect(app.texts()).toContain("No issues yet");
});

test("PageHeader is one 44pt bar with its right-slot control centred on it; a long Tag stays inside its box", async () => {
  const app = await open("./layout.story.tsx", {
    width: 900,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
  });
  const bar = app.layout("id:page-header")!;
  expect(bar.height).toBe(44);
  const right = app.layout("id:page-header-right")!;
  const top = right.y - bar.y;
  const bottom = bar.y + bar.height - (right.y + right.height);
  expect(Math.abs(top - bottom)).toBeLessThanOrEqual(1);

  const box = app.layout("id:narrow-tag")!;
  const tag = app.layout("id:narrow-tag-pill")!;
  expect(tag.width).toBeGreaterThan(0);
  expect(tag.x + tag.width).toBeLessThanOrEqual(box.x + box.width);
});

test("A reading PageHeader's controls end on its page column's right edge", async () => {
  const app = await open("./layout.story.tsx", {
    width: 1440,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
  });
  const right = app.layout("id:page-header-column-right")!;
  const body = app.layout("id:page-column-body")!;
  expect(body.x).toBeGreaterThan(0);
  expect(Math.abs(right.x + right.width - (body.x + body.width))).toBeLessThanOrEqual(1);
});

test("regression: Split edge puts the list's heading on the same line as the detail card's top edge", async () => {
  const app = await open("./layout.story.tsx", {
    width: 900,
    height: 1400,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
  });
  const heading = app.layout("id:split-list >> text:Channels")!;
  const card = app.layout("id:split-card")!;
  expect(Math.abs(heading.y - card.y)).toBeLessThanOrEqual(1);
});

test("resolveScrollContentClass defaults horizontal scroll containers to flex-row", () => {
  expect(resolveScrollContentClass(undefined, undefined)).toBeUndefined();
  expect(resolveScrollContentClass(false, "gap-2")).toBe("gap-2");
  expect(resolveScrollContentClass(true, undefined)).toBe("flex-row");
  expect(resolveScrollContentClass(true, "gap-2")).toBe("flex-row gap-2");
  expect(resolveScrollContentClass(true, "min-w-full flex-row")).toBe("min-w-full flex-row");
  expect(resolveScrollContentClass(true, "flex-col gap-1")).toBe("flex-col gap-1");
});
