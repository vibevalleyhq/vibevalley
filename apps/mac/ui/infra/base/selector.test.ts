import { effect, signal } from "nsh";
import { expect, test } from "nsh/test";

import { createSelector } from "./selector";

test("createSelector wakes only the readers of the previous and next key", () => {
  const focused = signal<string | undefined>("a");
  const runs: Record<string, number> = { a: 0, b: 0, c: 0 };
  const seen: Record<string, boolean> = {};
  const alive = signal(true);
  effect(() => {
    if (!alive()) return;
    const isFocused = createSelector(() => focused());
    for (const key of ["a", "b", "c"]) {
      effect(() => {
        runs[key] = (runs[key] ?? 0) + 1;
        seen[key] = isFocused(key);
      });
    }
  });
  expect(seen).toEqual({ a: true, b: false, c: false });
  expect(runs).toEqual({ a: 1, b: 1, c: 1 });

  focused.set("b");
  expect(seen).toEqual({ a: false, b: true, c: false });
  expect(runs).toEqual({ a: 2, b: 2, c: 1 });

  focused.set(undefined);
  expect(seen).toEqual({ a: false, b: false, c: false });
  expect(runs).toEqual({ a: 2, b: 3, c: 1 });

  focused.set("c");
  expect(runs).toEqual({ a: 2, b: 3, c: 2 });
  expect(seen.c).toBe(true);
  alive.set(false);
});
