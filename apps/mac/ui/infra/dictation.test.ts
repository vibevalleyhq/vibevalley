import "./polyfill";
import { expect, test } from "nsh/test";

import { formatDictateElapsed, joinDictated, spliceDictated } from "./dictation";

test("formatDictateElapsed shows whole minutes and zero-padded seconds, never below zero", () => {
  expect(formatDictateElapsed(0)).toBe("0:00");
  expect(formatDictateElapsed(999)).toBe("0:00");
  expect(formatDictateElapsed(2_000)).toBe("0:02");
  expect(formatDictateElapsed(61_500)).toBe("1:01");
  expect(formatDictateElapsed(600_000)).toBe("10:00");
  expect(formatDictateElapsed(-5_000)).toBe("0:00");
});

test("joinDictated puts a space only between two Latin words", () => {
  expect(joinDictated("", "")).toBe("");
  expect(joinDictated("  Check ", "")).toBe("Check");
  expect(joinDictated("", " the logs ")).toBe("the logs");
  expect(joinDictated("Check", "the logs")).toBe("Check the logs");
  expect(joinDictated("Check,", "the logs")).toBe("Check,the logs");
  expect(joinDictated("我想", "看一下日志")).toBe("我想看一下日志");
  expect(joinDictated("v2", "build")).toBe("v2 build");
});

test("spliceDictated replaces the selection and puts the caret after the words", () => {
  expect(spliceDictated("", "", "")).toEqual({ next: "", caret: 0 });
  expect(spliceDictated("Hi ", "", " there")).toEqual({ next: "Hi  there", caret: 3 });
  expect(spliceDictated("", "Check", "")).toEqual({ next: "Check", caret: 5 });
  expect(spliceDictated("备注：", "看日志", "")).toEqual({ next: "备注：看日志", caret: 6 });
  expect(spliceDictated("Note:", "check logs", " — done")).toEqual({ next: "Note: check logs — done", caret: 16 });
  expect(spliceDictated("Note: ", "check", "")).toEqual({ next: "Note: check", caret: 11 });
  expect(spliceDictated("Note", "，好的", "")).toEqual({ next: "Note，好的", caret: 7 });
});
