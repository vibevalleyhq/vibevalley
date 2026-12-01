import { expect, test } from "vite-plus/test";

import { nextLocalAlpha } from "./alpha.ts";

test("the first local alpha is the repo's version, and each later one follows the last build", () => {
  expect(nextLocalAlpha("0.0.1-alpha.1", undefined)).toBe("0.0.1-alpha.1");
  expect(nextLocalAlpha("0.0.1-alpha.1", "0.0.1-alpha.1")).toBe("0.0.1-alpha.2");
  expect(nextLocalAlpha("0.0.1-alpha.1", "0.0.1-alpha.7")).toBe("0.0.1-alpha.8");
  expect(nextLocalAlpha("0.0.2-alpha.1", "0.0.1-alpha.7")).toBe("0.0.2-alpha.1");
  expect(nextLocalAlpha("0.0.1-beta.1", undefined)).toBe("0.0.2-alpha.1");
});
