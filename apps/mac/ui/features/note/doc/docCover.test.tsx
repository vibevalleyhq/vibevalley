import "../../../infra/polyfill";
import { expect, open, test } from "nsh/test";

test("regression: switching notes closes an open cover picker", async () => {
  const app = await open("./docCover.story.tsx", { width: 800, height: 600, colorScheme: "light", platform: "macos", clock: { time: 0 } });

  await app.press("id:doc-cover-add");
  await app.waitFor("id:doc-cover-picker");

  const clock = app.clock;
  if (!clock) throw new Error("virtual clock required");
  await clock.fastForward(5_000);
  await app.waitUntil(() => app.count("id:doc-cover-picker") === 0);
  expect(app.count("id:doc-cover-picker")).toBe(0);
});
