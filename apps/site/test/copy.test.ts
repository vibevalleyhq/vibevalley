import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { expect, test } from "vite-plus/test";

import { en } from "../src/i18n/en";
import { zh, type Copy } from "../src/i18n/zh";

const BANNED_PATTERN = /\b(tickets?|plans?|planners?|planning|planned|playbooks?)\b/iu;

function flattenStrings(value: unknown): string[] {
  if (typeof value === "string") return [value];
  if (Array.isArray(value)) return value.flatMap(flattenStrings);
  if (value !== null && typeof value === "object") return Object.values(value).flatMap(flattenStrings);
  return [];
}

test("zh and en copy keep 3-pillar parity, core slogan, stability warning, and Idea-first contribute copy", () => {
  const locales: readonly Copy[] = [zh, en];
  for (const copy of locales) {
    expect(copy.features.items).toHaveLength(3);
    expect(copy.how.steps).toHaveLength(4);
    expect(copy.screens.items).toHaveLength(4);
    expect(copy.safety.wip).toContain("0.1–0.4");
    expect(copy.devices.shot).toMatch(/Mac/u);
    expect(copy.contribute.ideaText).toContain("Idea Contributors");
  }
  expect(zh.hero.tagline).toBe("写代码，如收菜。");
  expect(en.hero.tagline).toBe("Coding, like harvest time.");
  expect(zh.hero.lead).toContain("共同大脑");
  expect(zh.hero.lead).toContain("3 分钟可视化收成台");
  expect(en.hero.lead.toLowerCase()).toContain("shared brain");
  expect(en.hero.lead.toLowerCase()).toContain("3-minute visual harvest");
});

test("site i18n copy and README obey banned-word rules", () => {
  for (const text of [...flattenStrings(zh), ...flattenStrings(en)]) {
    expect(text).not.toMatch(BANNED_PATTERN);
  }
  const readme = readFileSync(resolve(import.meta.dirname, "../../../README.md"), "utf8");
  expect(readme).not.toMatch(BANNED_PATTERN);
  expect(readme).toContain("0.1`–`0.4");
  expect(readme).toContain("Idea-first");
  expect(readme).toContain("写代码，如收菜");
});
