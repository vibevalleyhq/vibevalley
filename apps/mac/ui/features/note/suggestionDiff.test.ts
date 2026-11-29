import { expect, test } from "nsh/test";

import { splitSuggestionDiff } from "./suggestionDiff";

test("splitSuggestionDiff isolates the changed middle and keeps shared prefix/suffix", () => {
  expect(splitSuggestionDiff("截单测。", "截单。")).toEqual({ pre: "截单", del: "测", ins: "", suf: "。" });
  expect(splitSuggestionDiff("协同?", "协同？")).toEqual({ pre: "协同", del: "?", ins: "？", suf: "" });
  expect(splitSuggestionDiff("same", "same")).toEqual({ pre: "same", del: "", ins: "", suf: "" });
  expect(splitSuggestionDiff("", "new")).toEqual({ pre: "", del: "", ins: "new", suf: "" });
});
