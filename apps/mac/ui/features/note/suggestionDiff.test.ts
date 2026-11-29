import { expect, test } from "nsh/test";

import { splitSuggestionDiff, suggestionDiffLines } from "./suggestionDiff";

test("splitSuggestionDiff isolates the changed middle and keeps shared prefix/suffix", () => {
  expect(splitSuggestionDiff("截单测。", "截单。")).toEqual({ pre: "截单", del: "测", ins: "", suf: "。" });
  expect(splitSuggestionDiff("协同?", "协同？")).toEqual({ pre: "协同", del: "?", ins: "？", suf: "" });
  expect(splitSuggestionDiff("same", "same")).toEqual({ pre: "same", del: "", ins: "", suf: "" });
  expect(splitSuggestionDiff("", "new")).toEqual({ pre: "", del: "", ins: "new", suf: "" });
});

test("suggestionDiffLines reads before → after: removed carries the old span, added the new one", () => {
  expect(suggestionDiffLines("截单测。", "截单。", false)).toEqual({
    removed: { pre: "截单", changed: "测", suf: "。" },
    added: { pre: "截单", changed: "", suf: "。" },
  });
  expect(suggestionDiffLines("", "new", false)).toEqual({ added: { pre: "", changed: "new", suf: "" } });
  expect(suggestionDiffLines("old", "", false)).toEqual({ removed: { pre: "", changed: "old", suf: "" } });
});

test("regression: suggestionDiffLines marks a whole-block delete as fully removed", () => {
  expect(suggestionDiffLines("整块删掉", "", true)).toEqual({ removed: { pre: "", changed: "整块删掉", suf: "" } });
  expect(suggestionDiffLines("", "", true)).toEqual({});
});
