// Synchronous search helpers (`base/search.ts`): direct case-insensitive substring matching,
// multi-word filtering, ordering helpers, and clean fallback when native `vibevalley/rich` is absent.
import "../polyfill";
import { expect, test } from "nsh/test";

import { compareStrings, matches, or, spelled } from "./search";

test("spelled matches ASCII, Hanzi substrings, and native Rust Hanyu Pinyin initials", () => {
  expect(spelled("VibeValley 工单", "")).toBe(true);
  expect(spelled("VibeValley 工单", "vibe")).toBe(true);
  expect(spelled("VibeValley 工单", "VALLEY")).toBe(true);
  expect(spelled("VibeValley 工单", "工单")).toBe(true);
  expect(spelled("VibeValley 工单", "missing")).toBe(false);
  // Native `vibevalley/rich` (`VvPinyin`) matches Hanyu Pinyin initials directly in headless tests.
  expect(spelled("工单", "gd")).toBe(true);
});

test("matches requires every whitespace-separated word across the candidate texts", () => {
  expect(matches("", ["工单"])).toBe(true);
  expect(matches("   ", ["工单"])).toBe(true);
  expect(matches("ai 帮工", [undefined, "", "AI 编码", "本地帮工"])).toBe(true);
  expect(matches("ai 不存在", ["AI 编码", "本地帮工"])).toBe(false);
});

test("compareStrings and or preserve deterministic sort order", () => {
  expect(compareStrings("a", "b")).toBe(-1);
  expect(compareStrings("b", "a")).toBe(1);
  expect(compareStrings("a", "a")).toBe(0);
  expect(or(0, 0, -1, 1)).toBe(-1);
  expect(or(0, 0)).toBe(0);
});
