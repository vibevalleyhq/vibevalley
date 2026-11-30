import { expect, open, test } from "nsh/test";

import { emptyKeepAlive, type KeepAlive, showKept } from "./keepAlive";

test("showKept keeps the newest routes in first-shown order and drops the least recently shown", () => {
  let state: KeepAlive<string> = showKept(emptyKeepAlive, "issues", 3);
  state = showKept(state, "chat", 3);
  state = showKept(state, "notes", 3);
  expect(state).toEqual({ mounted: ["issues", "chat", "notes"], recency: ["notes", "chat", "issues"] });

  const same = showKept(state, "notes", 3);
  expect(same).toBe(state);

  state = showKept(state, "issues", 3);
  expect(state).toEqual({ mounted: ["issues", "chat", "notes"], recency: ["issues", "notes", "chat"] });

  state = showKept(state, "library", 3);
  expect(state).toEqual({ mounted: ["issues", "notes", "library"], recency: ["library", "issues", "notes"] });

  expect(showKept(emptyKeepAlive, "solo", 0)).toEqual({ mounted: ["solo"], recency: ["solo"] });
});

test("an outlet with keepAlive keeps recent routes mounted, frozen and inactive while hidden", async () => {
  const app = await open("./fixture/main.tsx", { clock: {} });
  await app.press("text:go a");
  await app.waitFor("text:a mounted 1");
  expect(app.texts()).toContain("a active true at /a");

  await app.press("text:go a deep");
  expect(app.texts()).toContain("a active true at /a/deep");

  await app.wait(3000);
  expect(app.texts()).toContain("a ticks 3");
  const polledBeforeHide = Number(
    app
      .texts()
      .find((t) => t.startsWith("a polls "))
      ?.slice("a polls ".length),
  );
  expect(polledBeforeHide).toBeGreaterThan(1);

  await app.press("text:go b");
  await app.waitFor("text:b mounted 1");
  expect(app.shows("id:page-a")).toBe(false);
  // a's interval stops while b shows.
  await app.wait(5000);
  expect(app.shows("id:page-b")).toBe(true);

  // The newest binding of a kept route wins only while it shows: b is bound last, a re-binds when shown again.
  await app.keyboard.press("mod+j");
  expect(app.texts()).toContain("key b");

  await app.press("text:go a");
  expect(app.texts()).toContain("a mounted 1");
  expect(app.texts()).toContain("a active true at /a");
  expect(app.texts()).toContain("a ticks 3");
  // a's polled query stopped while hidden too.
  expect(app.texts()).toContain(`a polls ${polledBeforeHide}`);
  await app.keyboard.press("mod+j");
  expect(app.texts()).toContain("key a");

  // A third kept route evicts the least recently shown one (b); a comes back without mounting again.
  await app.press("text:go c");
  await app.waitFor("text:c mounted 1");
  await app.press("text:go b");
  await app.waitFor("text:b mounted 2");
  await app.press("text:go a");
  await app.waitFor("text:a mounted 2");

  // A route without meta.keepAlive mounts every time it shows and leaves the kept ones as they are.
  await app.press("text:go t");
  await app.waitFor("text:t mounted 1");
  await app.press("text:go a");
  expect(app.texts()).toContain("a mounted 2");
  await app.press("text:go t");
  await app.waitFor("text:t mounted 2");
});
