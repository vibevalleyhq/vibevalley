import { expect, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { Issue, Note } from "@vibevalley/protocol";

import { refsFor, typedRef } from "./mentions";

test("typedRef finds a # the caret can complete and leaves words, entities and headings' second # alone", () => {
  expect(typedRef("see #1", 6)).toEqual({ start: 4, query: "1" });
  expect(typedRef("#", 1)).toEqual({ start: 0, query: "" });
  expect(typedRef("a#b", 3)).toBeUndefined();
  expect(typedRef("&#38", 4)).toBeUndefined();
  expect(typedRef("##", 2)).toBeUndefined();
});

test("refsFor offers issues by number or title and notes by title, a note inserted as its wikilink", () => {
  setLocale("en");
  const issues = [
    { number: 12, title: "Fix login timeout", status: "in_progress" },
    { number: 31, title: "Write docs", status: "todo" },
  ] as unknown as Issue[];
  const notes = [{ id: "note_login", title: "Login flow" }] as unknown as Note[];
  const byNumber = refsFor(issues, notes, "1");
  expect(byNumber.map((r) => r.token)).toEqual(["#12"]);
  expect(byNumber[0]?.note).toBe(t("shared.status.in_progress"));
  const byWord = refsFor(issues, notes, "login");
  expect(byWord.map((r) => r.token)).toEqual(["#12", "[[note:note_login|Login flow]]"]);
  expect(byWord[1]?.label).toBe("Login flow");
});
