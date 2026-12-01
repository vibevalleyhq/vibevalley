import "../infra/polyfill";
import { expect, open, test } from "nsh/test";

const story = { width: 900, height: 500, colorScheme: "light", platform: "macos" } as const;

test("a press outside an open popover closes it and does not reach the view under it", async () => {
  const app = await open("./Layer.story.tsx", story);
  await app.press("id:popover-trigger");
  await app.waitFor("id:popover-content");
  expect(app.texts().join(" ")).toContain("layers:story-popover");
  await app.press("id:layer-backdrop-story-popover");
  await app.waitFor("id:popover-content", { state: "gone" });
  expect(app.texts().join(" ")).toContain("behind:0");
  expect(app.texts().join(" ").endsWith("layers:")).toBe(true);
});

test("Escape closes an open menu and the stack forgets it", async () => {
  const app = await open("./Layer.story.tsx", story);
  await app.press("id:menu-trigger");
  await app.waitFor("id:menu-item");
  await app.keyboard.press("escape");
  await app.waitFor("id:menu-item", { state: "gone" });
  expect(app.texts().join(" ").endsWith("layers:")).toBe(true);
});

test("an inline edit commits on a press outside it and cancels on Escape", async () => {
  const app = await open("./Layer.story.tsx", story);
  await app.press("id:title");
  await app.waitFor("id:title-input");
  await app.type("id:title-input", " two");
  await app.press("id:behind");
  await app.waitFor("id:title-input", { state: "gone" });
  expect(app.texts().join(" ")).toContain("committed:Draft two");
  expect(app.texts().join(" ")).toContain("behind:1");

  await app.press("id:title");
  await app.type("id:title-input", " three");
  await app.keyboard.press("escape");
  await app.waitFor("id:title-input", { state: "gone" });
  expect(app.texts().join(" ")).toContain("committed:Draft two");
});

test("a selection clears on a press outside its region, one layer at a time", async () => {
  const app = await open("./Layer.story.tsx", story);
  await app.press("id:cell");
  await app.waitFor("text:/selected:true/");
  await app.press("id:title");
  await app.waitFor("id:title-input");
  expect(app.texts().join(" ")).toContain("layers:story-cells,story-title");
  // The first press outside commits the edit only; the selection stays until the next one.
  await app.press("id:behind");
  await app.waitFor("id:title-input", { state: "gone" });
  expect(app.texts().join(" ")).toContain("selected:true");
  await app.press("id:behind");
  await app.waitFor("text:/selected:false/");
});
