import { expect, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { Agent, Issue, Note } from "@vibevalley/protocol";

import { nameables, namesPerson, refsFor, spelledOut, typedRef } from "./mentions";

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

test("regression: a teammate picked from @ reads as their name in the draft and goes out as their id", () => {
  setLocale("zh");
  const teammate = { id: "ext-arch", name: "沈括", role: "worker", code: "W7", runtime: "claude" } as unknown as Agent;
  const row = nameables([], [], "orchestrator", 0, [teammate]).find((n) => n.teammate !== undefined);
  if (row?.shown === undefined) throw new Error("the teammate is offered with a name to show");
  expect(row.shown).toBe("@沈括");
  expect(namesPerson(row)).toBe(true);
  const picked = [{ shown: row.shown, token: row.token }];
  expect(spelledOut("@沈括 看看这个", picked)).toBe("@agent:ext-arch 看看这个");
  expect(spelledOut("请 @沈括", picked)).toBe("请 @agent:ext-arch");
  expect(spelledOut("@沈括，帮我看下：@沈括。", picked)).toBe("@agent:ext-arch，帮我看下：@沈括。");
  expect(spelledOut("问下 @沈括: 这个怎么修？", picked)).toBe("问下 @agent:ext-arch: 这个怎么修？");
  expect(spelledOut("@沈 看看", picked)).toBe("@沈 看看");
});
